import argparse
import asyncio
import ctypes
from ctypes import wintypes
from pathlib import Path
import os
import sys
from queue import Empty, SimpleQueue
import threading
import time
import traceback
import tkinter as tk
from tkinter import simpledialog, ttk

import qrcode
from PIL import Image
from python_socks import ProxyError, ProxyConnectionError, ProxyTimeoutError
from telethon import TelegramClient, errors, events, types

from call_data import CallMessage, LiveRoster, Member, Roster, call_for, incoming_call_message, read_groups, read_roster
from cards import KEY, IDLE, SPEAKING, SIZES, CompactCards, native_window
from credentials import load_credentials, parse_credentials, save_credentials
from hybrid import decode_portrait, listen_to_capture, match_voice
from network import default_route, failure_text
from proxy_dialog import ProxyDialog
from settings_theme import BASE, install_theme, section


SESSION_DIR = Path(os.environ.get("LOCALAPPDATA", Path.home())) / "TelegramRosterAPI"
OPACITY_PATH = SESSION_DIR / "background-opacity.txt"
CALL_MESSAGE_LIMIT = 6
CALL_MESSAGE_SECONDS = 25


def load_opacity():
    try:
        return min(100, max(0, int(OPACITY_PATH.read_text(encoding="utf-8"))))
    except (OSError, ValueError):
        return 100


class TelegramSource:
    def __init__(self, events):
        self.events = events
        self.loop = asyncio.new_event_loop()
        self.client = None
        self.groups = []
        self.connect_task = None
        self.group_task = None
        self.watch_task = None
        self.generation = 0
        self.worker = threading.Thread(target=self.run_loop, daemon=True)
        self.worker.start()

    def run_loop(self):
        try:
            self.loop.run_forever()
        finally:
            self.loop.close()

    def submit(self, coro):
        future = asyncio.run_coroutine_threadsafe(coro, self.loop)
        future.add_done_callback(self.report_error)

    def report_error(self, future):
        if not future.cancelled() and future.exception() is not None:
            self.events.put(("error", str(future.exception())))

    async def connect(self, api_id, api_hash, route):
        if self.connect_task is not None or self.client is not None:
            return
        self.connect_task = asyncio.current_task()
        client = None
        notice = None
        try:
            proxy = route.telethon_proxy()
            SESSION_DIR.mkdir(parents=True, exist_ok=True)
            client = TelegramClient(
                str(SESSION_DIR / "roster"), api_id, api_hash, proxy=proxy,
                device_model="Telegram Roster Overlay", flood_sleep_threshold=0,
                timeout=8, connection_retries=1,
            )
            await asyncio.wait_for(client.connect(), timeout=22)
            self.events.put(("connection_note", "ارتباط برقرار شد. در حال بررسی ورود…"))
            if not await asyncio.wait_for(client.is_user_authorized(), timeout=20):
                await self.login(client)
            self.client = client
        except asyncio.CancelledError:
            notice = "ورود لغو شد."
        except (OSError, ProxyError, ProxyConnectionError, ProxyTimeoutError):
            notice = failure_text(route)
        except errors.ApiIdInvalidError:
            notice = "تلگرام API ID یا API Hash را نپذیرفت. مقادیر صفحهٔ توسعهٔ API را بررسی کن."
        finally:
            try:
                if client is not None and self.client is not client:
                    await client.disconnect()
            finally:
                self.connect_task = None
        if notice is not None:
            self.events.put(("error", notice))
            return
        self.events.put(("connected", save_credentials(api_id, api_hash)))
        await self.refresh_groups()

    def cancel_connect(self):
        if self.connect_task is not None:
            self.connect_task.cancel()

    async def login(self, client):
        qr = await asyncio.wait_for(client.qr_login(), timeout=20)
        for attempt in range(3):
            self.events.put(("qr", qr.url))
            try:
                await qr.wait()
                self.events.put(("close_qr", None))
                return
            except asyncio.TimeoutError:
                if attempt < 2:
                    await asyncio.wait_for(qr.recreate(), timeout=20)
            except errors.SessionPasswordNeededError:
                answer = self.loop.create_future()
                self.events.put(("password", answer))
                password = await answer
                if not password:
                    raise RuntimeError("ورود لغو شد.")
                await asyncio.wait_for(client.sign_in(password=password), timeout=20)
                return
        raise RuntimeError("زمان ورود با QR تمام شد.")

    async def refresh_groups(self):
        if self.client is None or self.group_task is not None:
            return
        self.group_task = asyncio.current_task()
        self.events.put(("groups_busy", True))

        def report_wait(seconds):
            notice = (f"تلگرام موقتاً فهرست را محدود کرد. تلاش دوباره پس از {seconds} ثانیه."
                      if seconds else "در حال گرفتن فهرست گروه‌ها…")
            self.events.put(("groups_note", notice))

        try:
            report_wait(0)
            self.groups = await read_groups(self.client, report_wait)
            self.events.put(("groups", [(peer, f"{'● ' if active else ''}{name}  ({peer})")
                                       for active, name, peer, _ in self.groups]))
        except (OSError, errors.RPCError) as exc:
            self.events.put(("groups_note", f"فهرست گروه‌ها تازه نشد. {exc}"))
        finally:
            self.group_task = None
            self.events.put(("groups_busy", False))

    async def select(self, peer_id):
        selected = next((group for group in self.groups if group[2] == peer_id), None)
        if selected is None:
            return
        self.generation += 1
        generation = self.generation
        if self.watch_task:
            self.watch_task.cancel()
        _, name, _, entity = selected
        self.events.put(("call_changed", (generation, None, name)))
        self.watch_task = asyncio.create_task(self.watch(generation, name, entity))

    async def load_portraits(self, client, entities, generation, call_id, cache):
        for peer, entity in entities.items():
            photo_id = getattr(getattr(entity, "photo", None), "photo_id", None)
            if peer in cache and cache[peer] == photo_id:
                continue
            try:
                blob = await asyncio.wait_for(
                    client.download_profile_photo(entity, file=bytes, download_big=False), timeout=8,
                ) if photo_id is not None else None
                signature, square = decode_portrait(blob) if blob else (None, None)
            except errors.FloodWaitError as exc:
                await asyncio.sleep(max(1, exc.seconds))
                return
            except (OSError, ValueError, Image.DecompressionBombError, errors.RPCError):
                continue
            cache[peer] = photo_id
            self.events.put(("portrait", (generation, call_id, peer, signature, square)))

    async def watch(self, generation, name, entity):
        client = self.client
        call = None
        state = None
        refresh = asyncio.Event()
        portrait_job = None
        portrait_cache = {}
        listener = events.Raw(types=types.UpdateGroupCallParticipants)

        async def change_call(new_call):
            nonlocal call, state, portrait_job
            call = new_call
            call_id = call.id if call is not None else None
            state = LiveRoster(call_id) if call_id is not None else None
            self.events.put(("call_changed", (generation, call_id, name)))
            if portrait_job is not None:
                portrait_job.cancel()
                await asyncio.gather(portrait_job, return_exceptions=True)
                portrait_job = None
            portrait_cache.clear()

        async def on_participants(update):
            if state is None or generation != self.generation:
                return
            previous = state.roster
            if state.receive(update):
                refresh.set()
            if state.roster != previous:
                self.events.put(("roster", (generation, state.call_id, state.roster)))

        client.add_event_handler(on_participants, listener)

        async def on_message(update):
            if call is None or state is None or generation != self.generation or update.call.id != call.id:
                return
            if isinstance(update, types.UpdateDeleteGroupCallMessages):
                self.events.put(("delete_call_messages", (generation, call.id, update.messages)))
                return
            message = incoming_call_message(call, update, state.roster.members)
            if message:
                self.events.put(("call_message", (generation, call.id, message)))

        client.add_event_handler(on_message, events.Raw(types=(
            types.UpdateGroupCallMessage, types.UpdateDeleteGroupCallMessages,
        )))
        try:
            while True:
                try:
                    if call is None:
                        discovered = await call_for(client, entity)
                        if discovered is not None:
                            await change_call(discovered)
                    if state is None:
                        self.events.put(("note", (generation, "در این گروه تماس فعالی پیدا نشد.")))
                        await asyncio.sleep(6)
                        continue

                    refresh.clear()
                    state.begin_refresh()
                    try:
                        roster = await read_roster(client, call)
                    except BaseException:
                        state.refresh_updates = None
                        raise
                    # Updates applied during paging must survive a reply that
                    # contains an older mute flag.
                    if state.finish_refresh(roster):
                        refresh.set()
                    self.events.put(("roster", (generation, call.id, state.roster)))
                    if portrait_job is None or portrait_job.done():
                        portrait_job = asyncio.create_task(self.load_portraits(
                            client, state.roster.portrait_entities, generation, call.id, portrait_cache,
                        ))
                    try:
                        await asyncio.wait_for(refresh.wait(), 8 if roster.reported_count > 100 else 3)
                        # Coalesce joins/leaves and give missing versions a
                        # moment to arrive. Mute changes are already drawn.
                        await asyncio.sleep(1)
                    except asyncio.TimeoutError:
                        pass
                except errors.GroupcallInvalidError:
                    await change_call(None)
                    self.events.put(("note", (generation, "تماس فعلی پایان یافت. در انتظار تماس تازه…")))
                    await asyncio.sleep(3)
                except errors.FloodWaitError as exc:
                    self.events.put(("note", (generation, f"تلگرام درخواست بعدی را تا {exc.seconds} ثانیه محدود کرده.")))
                    await asyncio.sleep(max(1, exc.seconds))
                except (OSError, errors.RPCError) as exc:
                    self.events.put(("note", (generation, f"فهرست تازه نشد. {exc}")))
                    await asyncio.sleep(8)
                except Exception as exc:
                    self.events.put(("note", (generation, f"خواندن تماس متوقف شد. {exc}")))
                    return
        finally:
            if portrait_job:
                portrait_job.cancel()
                await asyncio.gather(portrait_job, return_exceptions=True)
            client.remove_event_handler(on_participants, listener)
            client.remove_event_handler(on_message)

    async def shutdown(self):
        tasks = [task for task in (self.connect_task, self.group_task, self.watch_task) if task is not None]
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)
        if self.client:
            await self.client.disconnect()


class App:
    def __init__(self, root, port=None, token=None, hybrid=False):
        self.root = root
        self.events = SimpleQueue()
        self.hybrid = hybrid
        self.startup_ready = port is None
        self.source = TelegramSource(self.events)
        self.portraits = {}
        self.avatar_photos = {}
        self.manual = {}
        self.manual_peer = None
        self.voice_epoch = None
        self.selected_group = None
        self.capture_socket = None
        self.ignored_epoch = None
        self.last_pick = 0
        self.local_rows = []
        self.voice_note = tk.StringVar(value="گروه را انتخاب کن، سپس همان تماس را در اورلی Go انتخاب کن.")
        self.generation = 0
        self.roster = Roster()
        self.call_id = None
        self.call_name = ""
        self.call_messages = {}
        self.message_timer = None
        self.offset = 0
        self.page_size = 1
        self.qr_window = None
        self.qr_image = None
        self.poll_id = None
        self.closing = False
        root.title("اورلی ترکیبی تماس تلگرام" if self.hybrid else "فهرست مستقیم تماس تلگرام")
        root.minsize(520, 460)
        root.protocol("WM_DELETE_WINDOW", self.close)
        self.route = default_route()
        self.side = tk.StringVar(value="راست")
        self.size = tk.StringVar(value="کوچک")
        self.initial_opacity = load_opacity()
        self.opacity_text = tk.StringVar(value=f"{self.initial_opacity}٪")
        self.count = tk.StringVar()
        self.groups_note = tk.StringVar()
        self.note = tk.StringVar(value="برای اتصال، API ID و API Hash برنامهٔ تلگرام خودت را وارد کن.")
        install_theme(root)
        panel = ttk.Frame(root, padding=(18, 12))
        panel.pack(fill="both", expand=True)
        header = ttk.Frame(panel)
        header.pack(fill="x", pady=(0, 10))
        ttk.Label(header, text="حالت ترکیبی" if self.hybrid else "فهرست مستقیم",
                  style="Title.TLabel", anchor="e").pack(side="right")
        ttk.Label(header, text="Telegram Speaker Overlay", style="Brand.TLabel").pack(side="left")

        connection = section(panel, "اتصال به تلگرام")
        for column in (0, 1):
            connection.columnconfigure(column, weight=1, uniform="api_fields")
        ttk.Label(connection, text="API ID", style="Panel.TLabel").grid(row=0, column=0, sticky="w")
        ttk.Label(connection, text="API Hash", style="Panel.TLabel").grid(row=0, column=1, sticky="w", padx=(8, 0))
        self.api_id = ttk.Entry(connection, width=20)
        self.api_id.grid(row=1, column=0, sticky="ew", pady=(2, 6))
        self.api_hash = ttk.Entry(connection, width=26, show="•")
        self.api_hash.grid(row=1, column=1, sticky="ew", padx=(8, 0), pady=(2, 6))
        saved = load_credentials()
        if saved is not None:
            api_id, api_hash = saved
            self.api_id.insert(0, str(api_id))
            self.api_hash.insert(0, api_hash)
            self.note.set("کلیدهای ذخیره‌شده آماده‌اند. برای ادامه «اتصال با QR» را بزن.")
        self.route_button = ttk.Button(connection, text=self.route_caption(), command=self.choose_route)
        self.route_button.grid(row=2, column=0, sticky="ew")
        self.connect_button = ttk.Button(connection, text="اتصال با QR", command=self.connect,
                                         style="Primary.TButton")
        self.connect_button.grid(row=2, column=1, sticky="ew", padx=(8, 0))

        call = section(panel, "گروه تماس")
        call.columnconfigure(1, weight=1)
        self.group_ids = []
        self.groups = ttk.Combobox(call, state="readonly", width=28)
        self.groups.grid(row=0, column=1, sticky="ew", padx=(8, 0))
        self.groups.bind("<<ComboboxSelected>>", self.select)
        self.refresh_button = ttk.Button(call, text="تازه‌سازی گروه‌ها", state="disabled",
                                         command=lambda: self.source.submit(self.source.refresh_groups()))
        self.refresh_button.grid(row=0, column=0, sticky="w")
        ttk.Label(call, textvariable=self.groups_note, style="Hint.TLabel", anchor="e", wraplength=480,
                  justify="right").grid(row=1, column=0, columnspan=2, sticky="ew", pady=(3, 0))

        appearance = section(panel, "نمایش روی صفحه")
        appearance.columnconfigure(1, weight=1)
        side = ttk.Combobox(appearance, textvariable=self.side, values=("راست", "چپ"), state="readonly", width=9)
        ttk.Label(appearance, text="جای کارت", style="Panel.TLabel").grid(row=0, column=3, sticky="e")
        side.grid(row=0, column=2, sticky="e", padx=(12, 6))
        side.bind("<<ComboboxSelected>>", lambda _: self.draw())
        size = ttk.Combobox(appearance, textvariable=self.size, values=tuple(SIZES), state="readonly", width=9)
        ttk.Label(appearance, text="اندازه", style="Panel.TLabel").grid(row=0, column=1, sticky="e", padx=(6, 0))
        size.grid(row=0, column=0, sticky="ew")
        size.bind("<<ComboboxSelected>>", lambda _: self.draw())
        ttk.Label(appearance, text="پس‌زمینهٔ نام‌ها", style="Panel.TLabel").grid(row=1, column=3, sticky="e", pady=(8, 0))
        ttk.Label(appearance, textvariable=self.opacity_text, style="Value.TLabel", width=5,
                  anchor="w").grid(row=1, column=0, sticky="w", pady=(8, 0))
        self.opacity_slider = ttk.Scale(appearance, from_=0, to=100)
        self.opacity_slider.set(self.initial_opacity)
        self.opacity_slider.configure(command=self.change_opacity)
        self.opacity_slider.grid(row=1, column=1, columnspan=2, sticky="ew", padx=(4, 6), pady=(8, 0))
        paging = ttk.Frame(appearance, style="Panel.TFrame")
        paging.grid(row=2, column=0, columnspan=4, sticky="ew", pady=(8, 0))
        ttk.Button(paging, text="صفحهٔ بعد", command=lambda: self.page(1)).pack(side="right")
        ttk.Button(paging, text="صفحهٔ قبل", command=lambda: self.page(-1)).pack(side="right", padx=6)
        ttk.Label(paging, textvariable=self.count, style="Hint.TLabel", wraplength=270, anchor="e",
                  justify="right").pack(side="left", fill="x", expand=True)

        if self.hybrid:
            voice = section(panel, "تشخیص گوینده")
            voice.columnconfigure(1, weight=1)
            self.capture_button = ttk.Button(voice, text="انتخاب پنجرهٔ تماس (۴ ثانیه)",
                                             command=self.request_capture, state="disabled", style="Primary.TButton")
            self.capture_button.grid(row=0, column=0, columnspan=2, sticky="ew", pady=(0, 5))
            self.manual_ids = []
            self.manual_choices = ttk.Combobox(voice, state="readonly", width=28)
            self.manual_choices.grid(row=1, column=1, sticky="ew", padx=(8, 0))
            ttk.Button(voice, text="تطبیق دستی", command=self.arm_manual).grid(row=1, column=0, sticky="w")
            ttk.Label(voice, textvariable=self.voice_note, style="Hint.TLabel", wraplength=480,
                      justify="right", anchor="e").grid(row=2, column=0, columnspan=2, sticky="ew", pady=(3, 0))
        ttk.Label(panel, textvariable=self.note, style="Status.TLabel", wraplength=490,
                  justify="right", anchor="e").pack(fill="x")
        self.overlay = tk.Toplevel(root)
        self.cards = CompactCards(self.overlay)
        self.cards.set_opacity(self.initial_opacity)
        self.poll()
        if port is not None:
            self.root.after_idle(self.announce_startup, port, token)

    def announce_startup(self, port, token):
        self.root.lift()
        self.root.attributes("-topmost", True)
        self.root.after(800, lambda: self.root.attributes("-topmost", False))
        threading.Thread(target=listen_to_capture, args=(port, token, self.events, self.hybrid),
                         daemon=True).start()

    def change_opacity(self, value):
        percent = round(float(value))
        self.opacity_text.set(f"{percent}٪")
        self.cards.set_opacity(percent)

    def route_caption(self):
        return f"تنظیمات اتصال • {self.route.label}"

    def choose_route(self):
        choice = ProxyDialog(self.root, self.route).result
        if choice is not None:
            self.route = choice
            self.route_button.configure(text=self.route_caption())
            self.note.set("مسیر اتصال انتخاب شد. برای ادامه «اتصال با QR» را بزن.")

    def connect(self):
        try:
            api_id, api_hash = parse_credentials(self.api_id.get(), self.api_hash.get())
        except ValueError:
            self.note.set("API ID و API Hash معتبر را از my.telegram.org وارد کن.")
            return
        self.connect_button.state(["disabled"])
        self.route_button.state(["disabled"])
        self.note.set(f"در حال اتصال به تلگرام از مسیر {self.route.label}…")
        self.source.submit(self.source.connect(api_id, api_hash, self.route))

    def select(self, _):
        index = self.groups.current()
        if index >= 0:
            peer = self.group_ids[index]
            self.note.set("در حال خواندن تماس…")
            if self.hybrid and self.selected_group is not None and peer != self.selected_group:
                # A switch of API groups needs a new Windows call selection.
                # The first group may use a call already selected in Go.
                self.ignored_epoch = self.voice_epoch
                self.manual.clear()
                self.manual_peer = None
                self.local_rows = []
                self.refresh_voice()
            self.selected_group = peer
            self.source.submit(self.source.select(peer))

    def request_capture(self):
        stream = self.capture_socket
        if stream is None:
            return
        self.voice_note.set("۴ ثانیه فرصت داری ماوس را روی عکس یکی از اعضای همان تماس ببری.")
        def send():
            try:
                stream.sendall(b"SELECT\n")
            except OSError:
                self.events.put(("launcher_closed", None))
        threading.Thread(target=send, daemon=True).start()

    def arm_manual(self):
        index = self.manual_choices.current()
        if 0 <= index < len(self.manual_ids):
            self.manual_peer = self.manual_ids[index]
            self.voice_note.set("ماوس را روی ردیف همین عضو در تلگرام ببر و Ctrl + Alt + J را بزن.")

    def receive_voice(self, data):
        epoch = data["epoch"]
        if epoch != self.voice_epoch:
            self.manual.clear()
            self.voice_epoch = epoch
            self.last_pick = 0
        if epoch == self.ignored_epoch:
            return
        had_rows = bool(self.local_rows)
        self.local_rows = data.get("rows") or []
        if had_rows and not self.local_rows and self.manual_peer is None:
            self.voice_note.set("برای تشخیص صحبت، پنجرهٔ تماس باید باز باشد.")
        if data.get("pick") and data["pick_serial"] > self.last_pick:
            self.last_pick = data["pick_serial"]
            if self.manual_peer is not None:
                self.manual[self.manual_peer] = data["pick"]
                self.manual_peer = None
        self.refresh_voice()

    def refresh_voice(self):
        if not self.hybrid:
            return
        member_ids = {m.peer_id for m in self.roster.members}
        match = match_voice(member_ids, self.portraits, self.manual, self.local_rows)
        self.cards.set_levels(match)
        if self.manual_peer is None and self.local_rows:
            if match:
                self.voice_note.set(f"Go به {len(match)} عضو وصل است.")
            else:
                self.voice_note.set(f"Go {len(self.local_rows)} ردیف دارد • در انتظار تطبیق")

    def show_qr(self, url):
        self.close_qr()
        code = qrcode.QRCode(box_size=1, border=4)
        code.add_data(url)
        code.make(fit=True)
        matrix = code.get_matrix()
        image = tk.PhotoImage(width=len(matrix), height=len(matrix))
        image.put(" ".join("{" + " ".join("#000000" if bit else "#ffffff" for bit in row) + "}"
                           for row in matrix))
        self.qr_image = image.zoom(6, 6)
        self.qr_window = tk.Toplevel(self.root, background=BASE)
        self.qr_window.title("ورود به تلگرام")
        self.qr_window.transient(self.root)
        self.qr_window.protocol("WM_DELETE_WINDOW", self.cancel_login)
        ttk.Label(self.qr_window, text="در تلگرام موبایل، Settings ← Devices ← Link Desktop Device را باز کن.",
                  padding=12).pack()
        ttk.Label(self.qr_window, image=self.qr_image, padding=12).pack()
        self.qr_window.lift()

    def cancel_login(self):
        self.close_qr()
        self.source.loop.call_soon_threadsafe(self.source.cancel_connect)

    def close_qr(self):
        if self.qr_window and self.qr_window.winfo_exists():
            self.qr_window.destroy()
        self.qr_window = None
        self.qr_image = None

    def poll(self):
        portraits_changed = messages_changed = False
        try:
            while True:
                kind, data = self.events.get_nowait()
                if kind == "launcher_ready":
                    self.startup_ready = True
                    if self.hybrid:
                        self.capture_socket = data
                        self.capture_button.state(["!disabled"])
                elif kind in ("launcher_failed", "launcher_closed"):
                    self.root.after_idle(self.close)
                    return
                elif kind == "voice":
                    self.receive_voice(data)
                elif kind == "portrait":
                    generation, call_id, peer, signature, square = data
                    if (generation, call_id) == (self.generation, self.call_id):
                        if square is None:
                            self.portraits.pop(peer, None)
                            self.avatar_photos.pop(peer, None)
                        else:
                            self.portraits[peer] = signature
                            self.avatar_photos[peer] = square
                        self.cards.set_photo(peer, square)
                        portraits_changed = True
                elif kind == "qr":
                    self.show_qr(data)
                elif kind == "close_qr":
                    self.close_qr()
                elif kind == "password":
                    self.close_qr()
                    password = simpledialog.askstring("تلگرام", "رمز دومرحله‌ای تلگرام", show="•", parent=self.root)
                    if self.closing:
                        return
                    self.source.loop.call_soon_threadsafe(set_password, data, password)
                elif kind == "connection_note":
                    self.note.set(data)
                elif kind == "error":
                    self.close_qr()
                    self.connect_button.state(["!disabled"])
                    self.route_button.state(["!disabled"])
                    self.note.set(data)
                elif kind == "connected":
                    self.close_qr()
                    self.api_hash.delete(0, "end")
                    self.note.set("" if data else "وصل شد، اما ویندوز نتوانست کلیدهای API را ذخیره کند.")
                elif kind == "groups_busy":
                    self.refresh_button.state(["disabled" if data else "!disabled"])
                elif kind == "groups_note":
                    self.groups_note.set(data)
                elif kind == "groups":
                    self.group_ids = [peer for peer, _ in data]
                    self.groups["values"] = [label for _, label in data]
                    if self.selected_group in self.group_ids:
                        self.groups.current(self.group_ids.index(self.selected_group))
                    else:
                        self.groups.set("")
                    self.groups_note.set("گروه تماس را انتخاب کن." if data else "گروهی برای نمایش پیدا نشد.")
                elif kind == "call_message":
                    generation, call_id, message = data
                    if call_id is not None and (generation, call_id) == (self.generation, self.call_id):
                        previous, expires = self.call_messages.get(
                            message.message_id, (None, time.monotonic() + CALL_MESSAGE_SECONDS),
                        )
                        if message != previous:
                            self.call_messages[message.message_id] = (message, expires)
                            if len(self.call_messages) > CALL_MESSAGE_LIMIT:
                                self.call_messages.pop(next(iter(self.call_messages)))
                            messages_changed = True
                elif kind == "delete_call_messages":
                    generation, call_id, deleted = data
                    if (generation, call_id) == (self.generation, self.call_id):
                        for message_id in deleted:
                            if self.call_messages.pop(message_id, None) is not None:
                                messages_changed = True
                elif kind == "note":
                    generation, notice = data
                    if generation == self.generation:
                        self.note.set(notice)
                elif kind == "call_changed":
                    generation, call_id, name = data
                    if generation < self.generation:
                        continue
                    self.generation, self.call_id, self.call_name = generation, call_id, name
                    if self.call_messages:
                        self.call_messages.clear()
                        messages_changed = True
                    self.offset = 0
                    self.manual.clear()
                    self.manual_peer = None
                    self.portraits.clear()
                    self.avatar_photos.clear()
                    self.roster = Roster()
                    self.draw()
                elif kind == "roster":
                    generation, call_id, roster = data
                    if (generation, call_id) != (self.generation, self.call_id):
                        continue
                    if roster != self.roster:
                        self.roster = roster
                        self.draw()
                    self.note.set("تلگرام بخشی از فهرست را محدود کرده یا هنوز برنگردانده."
                                  if roster.listeners_hidden or roster.incomplete else "")
        except Empty:
            pass
        if messages_changed:
            self.refresh_messages()
        elif portraits_changed:
            self.refresh_voice()
        interval = 8 if self.capture_socket is not None or self.selected_group is not None else 35
        self.poll_id = self.root.after(interval, self.poll)

    def refresh_messages(self):
        if self.message_timer is not None:
            self.root.after_cancel(self.message_timer)
            self.message_timer = None
        now = time.monotonic()
        while self.call_messages:
            first = next(iter(self.call_messages))
            _, expires = self.call_messages[first]
            if expires > now:
                self.message_timer = self.root.after(
                    max(1, round((expires - now) * 1000)), self.expire_messages,
                )
                break
            self.call_messages.pop(first)
        self.draw()

    def expire_messages(self):
        self.message_timer = None
        self.refresh_messages()

    def page(self, direction):
        if self.roster.members:
            self.offset += direction * self.page_size
            if self.offset >= len(self.roster.members):
                self.offset = 0
            if self.offset < 0:
                self.offset = ((len(self.roster.members)-1) // self.page_size) * self.page_size
            self.draw()

    def draw(self):
        members = self.roster.members
        if self.hybrid:
            selected = self.manual_choices.get()
            self.manual_ids = [member.peer_id for member in members]
            self.manual_choices["values"] = [f"{m.name} ({m.peer_id})" for m in members]
            if selected not in self.manual_choices["values"]:
                self.manual_choices.set("")
        if not members and not self.call_messages:
            self.cards.clear()
            self.cards.hide()
            self.count.set("عضوی برای نمایش دریافت نشده.")
            return
        scale = SIZES[self.size.get()]
        screen_h, screen_w = self.root.winfo_screenheight(), self.root.winfo_screenwidth()
        # Fix the page capacity for a given screen and scale so a burst
        # of chat messages does not move the roster to a different page.
        self.cards.set_scale(scale)
        pitch = self.cards.pitch(scale)
        available = max(pitch, screen_h - 68)
        capacity = max(0, min(CALL_MESSAGE_LIMIT, (available - pitch) // self.cards.message_pitch(scale)))
        self.page_size = max(1, (available - capacity * self.cards.message_pitch(scale)) // pitch)
        self.offset = min(self.offset, max(0, len(members) - 1)) // self.page_size * self.page_size
        visible = members[self.offset:self.offset+self.page_size]
        total = self.roster.reported_count
        label = f"{len(members)} عضو" + (f" از {total}" if total > len(members) else "")
        self.count.set(f"{self.call_name} • {label} • {self.offset+1} تا {self.offset+len(visible)}"
                       if members else "عضوی برای نمایش دریافت نشده.")
        side = self.side.get()
        messages = [message for message, _ in self.call_messages.values()]
        width, height = self.cards.paint(visible, self.avatar_photos, side, scale,
                                         live_voice=self.hybrid, messages=messages[-capacity:] if capacity else ())
        x = screen_w - width - 16 if side == "راست" else 16
        self.cards.place(f"{width}x{height}+{x}+20")
        self.refresh_voice()

    def close(self):
        if self.closing:
            return
        self.closing = True
        if self.cards.opacity != self.initial_opacity:
            try:
                SESSION_DIR.mkdir(parents=True, exist_ok=True)
                OPACITY_PATH.write_text(str(self.cards.opacity), encoding="utf-8")
            except OSError:
                pass
        if self.poll_id:
            self.root.after_cancel(self.poll_id)
        if self.message_timer is not None:
            self.root.after_cancel(self.message_timer)
        future = asyncio.run_coroutine_threadsafe(self.source.shutdown(), self.source.loop)
        try:
            future.result(timeout=2)
        except (TimeoutError, OSError):
            pass
        self.source.loop.call_soon_threadsafe(self.source.loop.stop)
        self.root.destroy()


def set_password(answer, password):
    if not answer.done():
        answer.set_result(password)


def smoke_test(root, app):
    app.call_name = "Windows smoke test"
    members = [Member(0, "علی", False), Member(1, "یک نام طولانی‌تر برای آزمون", False)]
    members.extend(Member(i, f"عضو {i}", False) for i in range(2, 100))
    fixture = Roster(tuple(members), 100)
    app.events.put(("call_changed", (1, 5, app.call_name)))
    app.events.put(("roster", (1, 5, fixture)))
    root.update()
    deadline = time.monotonic() + 10
    while (not app.startup_ready or app.roster != fixture) and time.monotonic() < deadline:
        root.update()
        time.sleep(0.01)
    if not app.startup_ready:
        raise RuntimeError("The launcher's readiness check did not succeed")
    if not app.overlay.winfo_ismapped():
        raise RuntimeError("Overlay did not appear")
    app.events.put(("note", (1, "Simulated temporary API rate limit")))
    deadline = time.monotonic() + 2
    while app.note.get() != "Simulated temporary API rate limit" and time.monotonic() < deadline:
        root.update()
        time.sleep(0.01)
    if app.note.get() != "Simulated temporary API rate limit" or not app.overlay.winfo_ismapped():
        raise RuntimeError("A temporary API error hid the last available roster")
    if os.name == "nt":
        color = app.overlay.attributes("-transparentcolor")
        if app.overlay.winfo_rgb(color) != app.overlay.winfo_rgb(KEY):
            raise RuntimeError(f"The canvas transparency color is {color!r}")
    cards = app.cards
    app.opacity_slider.set(37)
    root.update()
    if not cards.background.winfo_ismapped() or cards.opacity != 37 or app.opacity_text.get() != "37٪":
        raise RuntimeError("The name background did not respond to the opacity slider")
    if os.name == "nt":
        user32 = ctypes.WinDLL("user32", use_last_error=True)
        user32.GetLayeredWindowAttributes.argtypes = [
            wintypes.HWND, ctypes.POINTER(wintypes.COLORREF),
            ctypes.POINTER(wintypes.BYTE), ctypes.POINTER(wintypes.DWORD),
        ]
        user32.GetLayeredWindowAttributes.restype = wintypes.BOOL
        opacity, flags = wintypes.BYTE(), wintypes.DWORD()
        behind = native_window(user32, cards.background)
        front = native_window(user32, app.overlay)
        if (not user32.GetLayeredWindowAttributes(behind, None, ctypes.byref(opacity), ctypes.byref(flags))
                or flags.value & 3 != 3 or abs(opacity.value - 94) > 1):
            raise RuntimeError(f"Windows background alpha flags={flags.value} opacity={opacity.value}")
        if (not user32.GetLayeredWindowAttributes(front, None, ctypes.byref(opacity), ctypes.byref(flags))
                or not flags.value & 1 or (flags.value & 2 and opacity.value != 255)):
            raise RuntimeError("The name and avatar layer was faded")
        user32.GetWindow.argtypes = [wintypes.HWND, wintypes.UINT]
        user32.GetWindow.restype = wintypes.HWND
        # Other topmost windows can appear during startup. Only the relative
        # order of these two windows is significant.
        layer = user32.GetWindow(behind, 3)  # GW_HWNDPREV
        while layer and layer != front:
            layer = user32.GetWindow(layer, 3)
        if layer != front:
            raise RuntimeError("The name background was placed above the name layer")
    app.opacity_slider.set(0)
    root.update()
    if cards.background.winfo_ismapped() or not app.overlay.winfo_ismapped():
        raise RuntimeError("Turning off the name background also hid the overlay")
    app.opacity_slider.set(37)
    initial_page_size = app.page_size
    messages = [CallMessage(i, 0, "علی", f"پیام {i} 👋") for i in range(1, 7)]
    for message in (*messages, messages[-1]):
        app.events.put(("call_message", (1, 5, message)))
    deadline = time.monotonic() + 2
    while len(app.call_messages) < 6 and time.monotonic() < deadline:
        root.update()
        time.sleep(0.01)
    rendered = [cards.canvas.itemcget(item, "text") for item in cards.canvas.find_withtag("message_text")]
    if rendered != [message.text for message in messages] or app.page_size != initial_page_size:
        raise RuntimeError(f"Burst of call messages was dropped, reordered, or moved the roster: {rendered}")
    right_avatar = cards.canvas.coords(cards.cards[0].photo)[0]
    right_message_avatar = cards.canvas.coords(cards.avatars[0][1].photo)[0]
    app.side.set("چپ")
    app.draw()
    if (cards.canvas.coords(cards.cards[0].photo)[0] >= right_avatar
            or cards.canvas.coords(cards.avatars[0][1].photo)[0] >= right_message_avatar):
        raise RuntimeError("The member and message avatars did not move to the left side of their cards")
    app.side.set("راست")
    app.draw()
    if (cards.canvas.coords(cards.cards[0].photo)[0] != right_avatar
            or cards.canvas.coords(cards.avatars[0][1].photo)[0] != right_message_avatar):
        raise RuntimeError("The member and message avatars did not return to the right side")
    app.events.put(("delete_call_messages", (1, 5, [3])))
    deadline = time.monotonic() + 2
    while 3 in app.call_messages and time.monotonic() < deadline:
        root.update()
        time.sleep(0.01)
    if list(app.call_messages) != [1, 2, 4, 5, 6]:
        raise RuntimeError("Deleting a message removed the wrong entries")
    app.call_messages[1] = (messages[0], time.monotonic() - 1)
    app.refresh_messages()
    if list(app.call_messages) != [2, 4, 5, 6]:
        raise RuntimeError("An expired message cleared other live messages")
    app.call_messages.clear()
    app.refresh_messages()
    card = cards.cards[0]
    cards.set_photo(0, Image.new("RGB", (72, 72), "#c34f29"))
    if not cards.canvas.itemcget(card.photo, "image"):
        raise RuntimeError("The member photo did not reach its card")
    if cards.canvas.itemcget(card.ring, "outline") != IDLE:
        raise RuntimeError("An unmatched member was shown as speaking")
    if app.hybrid:
        cards.set_levels({0: 3})
        if cards.canvas.itemcget(card.ring, "outline") != SPEAKING:
            raise RuntimeError("Speaking did not light the avatar ring")
        cards.set_levels({})
        if cards.canvas.itemcget(card.ring, "outline") != IDLE:
            raise RuntimeError("The avatar ring stayed active after speech")
    normal_width = app.overlay.winfo_width()
    app.side.set("چپ")
    app.size.set("بزرگ")
    app.draw()
    deadline = time.monotonic() + 2
    while time.monotonic() < deadline:
        root.update()
        if (app.overlay.geometry().endswith("+16+20") and app.overlay.winfo_width() > normal_width
                and cards.background.geometry() == app.overlay.geometry()):
            break
        time.sleep(0.01)
    else:
        raise RuntimeError(f"Card geometry {app.overlay.geometry()} after resizing from width {normal_width}")
    app.page(1)
    if app.offset == 0:
        raise RuntimeError("Second page is inaccessible")
    root.iconify()
    root.update()
    if not app.overlay.winfo_ismapped() or not cards.background.winfo_ismapped():
        raise RuntimeError("Minimizing settings hid an overlay layer")
    app.events.put(("call_changed", (1, 6, app.call_name)))
    app.events.put(("roster", (1, 5, fixture)))
    app.events.put(("call_message", (1, 5, CallMessage(11, 0, "Old caller", "Message from an ended call"))))
    deadline = time.monotonic() + 2
    while app.call_id != 6 and time.monotonic() < deadline:
        root.update()
        time.sleep(0.01)
    if app.call_id != 6 or app.overlay.winfo_ismapped() or app.call_messages or app.roster.members:
        raise RuntimeError("An ended call leaked its roster or message into the next call")
    app.opacity_slider.set(app.initial_opacity)
    app.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--visual-port", type=int)
    parser.add_argument("--visual-token")
    parser.add_argument("--ready-port", type=int)
    parser.add_argument("--ready-token")
    parser.add_argument("--self-test", type=Path)
    args = parser.parse_args()
    try:
        root = tk.Tk()
        app = App(root, args.visual_port or args.ready_port, args.visual_token or args.ready_token,
                  hybrid=args.visual_port is not None)
        if args.self_test:
            smoke_test(root, app)
        else:
            root.mainloop()
    except Exception:
        if not args.self_test:
            raise
        args.self_test.write_text(traceback.format_exc(), encoding="utf-8")
        raise SystemExit(1)
