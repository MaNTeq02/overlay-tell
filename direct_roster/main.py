import asyncio
import ctypes
from ctypes import wintypes
from pathlib import Path
import os
import sys
from queue import Empty, SimpleQueue
import threading
import tkinter as tk
from tkinter import simpledialog, ttk

import qrcode
from telethon import TelegramClient, errors, events, types

from call_data import LiveRoster, Member, Roster, call_for, read_roster


SESSION_DIR = Path(os.environ.get("LOCALAPPDATA", Path.home())) / "TelegramRosterAPI"
BG, CARD, TEXT, DIM = "#141923", "#232d3e", "#f0f3f8", "#a4aec0"


def click_through(window):
    if os.name != "nt":
        return
    user32 = ctypes.WinDLL("user32", use_last_error=True)
    user32.GetParent.argtypes = [wintypes.HWND]
    user32.GetParent.restype = wintypes.HWND
    user32.GetWindowLongW.argtypes = [wintypes.HWND, ctypes.c_int]
    user32.GetWindowLongW.restype = ctypes.c_long
    user32.SetWindowLongW.argtypes = [wintypes.HWND, ctypes.c_int, ctypes.c_long]
    user32.SetWindowLongW.restype = ctypes.c_long
    hwnd = user32.GetParent(window.winfo_id()) or window.winfo_id()
    style = user32.GetWindowLongW(hwnd, -20)
    # WS_EX_NOACTIVATE | WS_EX_LAYERED | WS_EX_TOOLWINDOW | WS_EX_TRANSPARENT
    user32.SetWindowLongW(hwnd, -20, style | 0x080800A0)


class TelegramSource:
    def __init__(self, events):
        self.events = events
        self.loop = asyncio.new_event_loop()
        self.client = None
        self.groups = []
        self.watch_task = None
        self.generation = 0
        threading.Thread(target=self.loop.run_forever, daemon=True).start()

    def submit(self, coro):
        future = asyncio.run_coroutine_threadsafe(coro, self.loop)
        future.add_done_callback(self.report_error)

    def report_error(self, future):
        if not future.cancelled() and future.exception() is not None:
            self.events.put(("error", str(future.exception())))

    async def connect(self, api_id, api_hash):
        if self.client:
            await self.client.disconnect()
        SESSION_DIR.mkdir(parents=True, exist_ok=True)
        self.client = TelegramClient(
            str(SESSION_DIR / "roster"), api_id, api_hash,
            device_model="Telegram Roster Overlay", flood_sleep_threshold=0,
        )
        await self.client.connect()
        if not await self.client.is_user_authorized():
            await self.login()
        self.events.put(("connected", None))
        await self.refresh_groups()

    async def login(self):
        qr = await self.client.qr_login()
        for attempt in range(3):
            self.events.put(("qr", qr.url))
            try:
                await qr.wait()
                self.events.put(("close_qr", None))
                return
            except asyncio.TimeoutError:
                if attempt < 2:
                    await qr.recreate()
            except errors.SessionPasswordNeededError:
                answer = self.loop.create_future()
                self.events.put(("password", answer))
                password = await answer
                if not password:
                    raise RuntimeError("ورود لغو شد.")
                await self.client.sign_in(password=password)
                return
        raise RuntimeError("زمان ورود با QR تمام شد.")

    async def refresh_groups(self):
        if self.client is None or not await self.client.is_user_authorized():
            return
        groups = []
        async for dialog in self.client.iter_dialogs():
            entity = dialog.entity
            if isinstance(entity, (types.Channel, types.Chat)) and not entity.left:
                groups.append((bool(entity.call_active), dialog.name, dialog.id, entity))
        self.groups = sorted(groups, key=lambda g: (not g[0], g[1].casefold(), g[2]))
        self.events.put(("groups", [(peer, f"{'● ' if active else ''}{name}  ({peer})")
                                   for active, name, peer, _ in self.groups]))

    async def select(self, peer_id):
        selected = next((group for group in self.groups if group[2] == peer_id), None)
        if selected is None:
            return
        self.generation += 1
        generation = self.generation
        if self.watch_task:
            self.watch_task.cancel()
        _, name, _, entity = selected
        self.events.put(("roster", (generation, name, Roster())))
        self.watch_task = asyncio.create_task(self.watch(generation, name, entity))

    async def watch(self, generation, name, entity):
        client = self.client
        call = None
        state = None
        refresh = asyncio.Event()
        listener = events.Raw(types=types.UpdateGroupCallParticipants)

        async def on_participants(update):
            if state is None or generation != self.generation:
                return
            previous = state.roster
            if state.receive(update):
                refresh.set()
            if state.roster != previous:
                self.events.put(("roster", (generation, name, state.roster)))

        client.add_event_handler(on_participants, listener)
        try:
            while True:
                try:
                    if call is None:
                        call = await call_for(client, entity)
                        state = LiveRoster(call.id) if call is not None else None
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
                    self.events.put(("roster", (generation, name, state.roster)))
                    if state.roster.reported_count == 0 and not state.roster.members:
                        call = None
                        state = None
                    try:
                        await asyncio.wait_for(refresh.wait(), 8 if roster.reported_count > 100 else 3)
                        # Coalesce joins/leaves and give missing versions a
                        # moment to arrive. Mute changes are already drawn.
                        await asyncio.sleep(1)
                    except asyncio.TimeoutError:
                        pass
                except errors.GroupcallInvalidError:
                    call = None
                    state = None
                    self.events.put(("roster", (generation, name, Roster())))
                    await asyncio.sleep(3)
                except errors.FloodWaitError as exc:
                    self.events.put(("note", (generation, f"تلگرام درخواست بعدی را تا {exc.seconds} ثانیه محدود کرده.")))
                    await asyncio.sleep(max(1, exc.seconds))
                except (OSError, errors.RPCError) as exc:
                    self.events.put(("note", (generation, f"فهرست تازه نشد. {exc}")))
                    call = None
                    state = None
                    await asyncio.sleep(8)
                except Exception as exc:
                    self.events.put(("note", (generation, f"خواندن تماس متوقف شد. {exc}")))
                    return
        finally:
            client.remove_event_handler(on_participants, listener)

    async def shutdown(self):
        if self.watch_task:
            self.watch_task.cancel()
        if self.client:
            await self.client.disconnect()


class App:
    def __init__(self, root):
        self.root = root
        self.events = SimpleQueue()
        self.source = TelegramSource(self.events)
        self.generation = 0
        self.roster = Roster()
        self.call_name = ""
        self.offset = 0
        self.page_size = 1
        self.qr_window = None
        self.qr_image = None
        self.poll_id = None
        root.title("فهرست مستقیم تماس تلگرام")
        root.minsize(515, 310)
        root.protocol("WM_DELETE_WINDOW", self.close)
        self.side = tk.StringVar(value="راست")
        self.count = tk.StringVar()
        self.note = tk.StringVar(value="برای اتصال، API ID و API Hash برنامهٔ تلگرام خودت را وارد کن.")
        panel = ttk.Frame(root, padding=18)
        panel.pack(fill="both", expand=True)
        panel.columnconfigure(1, weight=1)
        ttk.Label(panel, text="API ID").grid(row=0, column=0, sticky="w", pady=4)
        self.api_id = ttk.Entry(panel)
        self.api_id.grid(row=0, column=1, columnspan=2, sticky="ew", padx=(12, 0))
        ttk.Label(panel, text="API Hash").grid(row=1, column=0, sticky="w", pady=4)
        self.api_hash = ttk.Entry(panel, show="•")
        self.api_hash.grid(row=1, column=1, columnspan=2, sticky="ew", padx=(12, 0))
        self.connect_button = ttk.Button(panel, text="اتصال با QR", command=self.connect)
        self.connect_button.grid(row=2, column=2, sticky="e", pady=8)
        self.group_ids = []
        self.groups = ttk.Combobox(panel, state="readonly", width=40)
        self.groups.grid(row=3, column=0, columnspan=2, sticky="ew")
        self.groups.bind("<<ComboboxSelected>>", self.select)
        self.refresh_button = ttk.Button(panel, text="تازه‌سازی گروه‌ها", state="disabled",
                                         command=lambda: self.source.submit(self.source.refresh_groups()))
        self.refresh_button.grid(row=3, column=2, padx=(8, 0))
        bar = ttk.Frame(panel)
        bar.grid(row=4, column=0, columnspan=3, sticky="ew", pady=12)
        ttk.Label(bar, text="جای نمایش").pack(side="right", padx=6)
        side = ttk.Combobox(bar, textvariable=self.side, values=("راست", "چپ"), state="readonly", width=6)
        side.pack(side="right")
        side.bind("<<ComboboxSelected>>", lambda _: self.draw())
        ttk.Button(bar, text="صفحهٔ بعد", command=lambda: self.page(1)).pack(side="left")
        ttk.Button(bar, text="صفحهٔ قبل", command=lambda: self.page(-1)).pack(side="left", padx=6)
        ttk.Label(panel, textvariable=self.count, anchor="e").grid(row=5, column=0, columnspan=3, sticky="ew")
        ttk.Label(panel, textvariable=self.note, wraplength=500, justify="right", anchor="e").grid(
            row=6, column=0, columnspan=3, sticky="ew", pady=4,
        )
        self.overlay = tk.Toplevel(root)
        self.overlay.withdraw()
        self.overlay.overrideredirect(True)
        self.overlay.configure(bg=BG)
        self.overlay.attributes("-topmost", True)
        self.overlay.attributes("-alpha", 0.94)
        self.overlay.update_idletasks()
        click_through(self.overlay)
        self.poll()

    def connect(self):
        raw_id, api_hash = self.api_id.get().strip(), self.api_hash.get().strip()
        try:
            api_id = int(raw_id)
            if api_id <= 0 or len(api_hash) != 32:
                raise ValueError
            bytes.fromhex(api_hash)
        except ValueError:
            self.note.set("API ID و API Hash معتبر را از my.telegram.org وارد کن.")
            return
        self.connect_button.state(["disabled"])
        self.note.set("در حال اتصال به تلگرام…")
        self.source.submit(self.source.connect(api_id, api_hash))

    def select(self, _):
        index = self.groups.current()
        if index >= 0:
            self.note.set("در حال خواندن تماس…")
            self.source.submit(self.source.select(self.group_ids[index]))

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
        self.qr_window = tk.Toplevel(self.root)
        self.qr_window.title("ورود به تلگرام")
        self.qr_window.transient(self.root)
        ttk.Label(self.qr_window, text="در تلگرام موبایل، Settings ← Devices ← Link Desktop Device را باز کن.",
                  padding=12).pack()
        ttk.Label(self.qr_window, image=self.qr_image, padding=12).pack()
        self.qr_window.lift()

    def close_qr(self):
        if self.qr_window and self.qr_window.winfo_exists():
            self.qr_window.destroy()
        self.qr_window = None
        self.qr_image = None

    def poll(self):
        try:
            while True:
                kind, data = self.events.get_nowait()
                if kind == "qr":
                    self.show_qr(data)
                elif kind == "close_qr":
                    self.close_qr()
                elif kind == "password":
                    self.close_qr()
                    password = simpledialog.askstring("تلگرام", "رمز دومرحله‌ای تلگرام", show="•", parent=self.root)
                    self.source.loop.call_soon_threadsafe(data.set_result, password)
                elif kind == "error":
                    self.close_qr()
                    self.connect_button.state(["!disabled"])
                    self.note.set(data)
                elif kind == "connected":
                    self.close_qr()
                    self.api_hash.delete(0, "end")
                    self.refresh_button.state(["!disabled"])
                    self.note.set("حساب وصل شد. یک گروه یا کانال را انتخاب کن.")
                elif kind == "groups":
                    self.group_ids = [peer for peer, _ in data]
                    self.groups["values"] = [label for _, label in data]
                    self.groups.set("")
                elif kind == "note":
                    generation, notice = data
                    if generation >= self.generation:
                        self.note.set(notice)
                        self.overlay.withdraw()
                elif kind == "roster":
                    generation, name, roster = data
                    if generation < self.generation:
                        continue
                    if generation != self.generation:
                        self.offset = 0
                        self.generation = generation
                    if (name, roster) != (self.call_name, self.roster) or (roster.members and not self.overlay.winfo_ismapped()):
                        self.call_name, self.roster = name, roster
                        self.draw()
                    self.note.set("تلگرام بخشی از فهرست را محدود کرده یا هنوز برنگردانده."
                                  if roster.listeners_hidden or roster.incomplete else "")
        except Empty:
            pass
        self.poll_id = self.root.after(35, self.poll)

    def page(self, direction):
        if self.roster.members:
            self.offset += direction * self.page_size
            if self.offset >= len(self.roster.members):
                self.offset = 0
            if self.offset < 0:
                self.offset = ((len(self.roster.members)-1) // self.page_size) * self.page_size
            self.draw()

    def draw(self):
        for child in self.overlay.winfo_children():
            child.destroy()
        members = self.roster.members
        if not members:
            self.overlay.withdraw()
            self.count.set("عضوی برای نمایش دریافت نشده.")
            return
        width, row_height = 272, 32
        screen_h, screen_w = self.root.winfo_screenheight(), self.root.winfo_screenwidth()
        self.page_size = max(1, (screen_h - 150) // row_height)
        self.offset = min(self.offset, ((len(members)-1)//self.page_size)*self.page_size)
        visible = members[self.offset:self.offset+self.page_size]
        total = self.roster.reported_count
        label = f"{len(members)} عضو" + (f" از {total}" if total > len(members) else "")
        self.count.set(f"{self.call_name} • {label} • {self.offset+1} تا {self.offset+len(visible)}")
        tk.Label(self.overlay, text=label, bg=BG, fg=DIM, anchor="e", padx=10,
                 font=("Segoe UI", 9)).pack(fill="x", pady=(5, 3))
        for member in visible:
            name = member.name if len(member.name) < 32 else member.name[:31] + "…"
            frame = tk.Frame(self.overlay, bg=CARD, height=row_height-3)
            frame.pack(fill="x", padx=5, pady=(0, 3))
            frame.pack_propagate(False)
            title = "●" if not member.muted else "⊘"
            tk.Label(frame, text=title, bg=CARD, fg=DIM, width=3).pack(side="right", fill="y")
            tk.Label(frame, text=name, bg=CARD, fg=TEXT, anchor="e",
                     font=("Segoe UI", 10)).pack(side="right", fill="both", expand=True)
        x = screen_w - width - 16 if self.side.get() == "راست" else 16
        height = 32 + len(visible) * row_height
        self.overlay.geometry(f"{width}x{height}+{x}+20")
        self.overlay.deiconify()
        self.overlay.lift()
        click_through(self.overlay)

    def close(self):
        if self.poll_id:
            self.root.after_cancel(self.poll_id)
        future = asyncio.run_coroutine_threadsafe(self.source.shutdown(), self.source.loop)
        try:
            future.result(timeout=2)
        except (TimeoutError, OSError):
            pass
        self.source.loop.call_soon_threadsafe(self.source.loop.stop)
        self.root.destroy()


def smoke_test(root, app):
    app.call_name = "Windows smoke test"
    app.roster = Roster(tuple(Member(i, f"عضو {i}", False) for i in range(100)), 100)
    app.draw()
    root.update()
    if not app.overlay.winfo_ismapped():
        raise RuntimeError("Overlay did not appear")
    app.page(1)
    if app.offset == 0:
        raise RuntimeError("Second page is inaccessible")
    root.iconify()
    root.update()
    if not app.overlay.winfo_ismapped():
        raise RuntimeError("Minimizing settings hid the overlay")
    app.close()


if __name__ == "__main__":
    root = tk.Tk()
    app = App(root)
    if "--self-test" in sys.argv[1:]:
        smoke_test(root, app)
    else:
        root.mainloop()
