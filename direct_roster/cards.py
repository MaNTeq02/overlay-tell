"""Compact, click-through participant cards for the Windows overlay."""
import ctypes
from ctypes import wintypes
from dataclasses import dataclass
import os
import tkinter as tk
from tkinter import font as tkfont

from PIL import Image, ImageDraw, ImageOps, ImageTk

KEY = "#010203"
CARD = "#151e2a"
IDLE = "#606d7a"
SPEAKING = "#48dc9b"
SIZES = {"کوچک": 85, "معمولی": 100, "بزرگ": 120}
BAR_HEIGHTS = ((3, 6, 4), (5, 9, 6), (7, 12, 9))


def native_window(user32, window):
    user32.GetParent.argtypes = [wintypes.HWND]
    user32.GetParent.restype = wintypes.HWND
    hwnd = window.winfo_id()
    return user32.GetParent(hwnd) or hwnd


def click_through(window):
    if os.name != "nt":
        return
    user32 = ctypes.WinDLL("user32", use_last_error=True)
    user32.GetWindowLongW.argtypes = [wintypes.HWND, ctypes.c_int]
    user32.GetWindowLongW.restype = ctypes.c_long
    user32.SetWindowLongW.argtypes = [wintypes.HWND, ctypes.c_int, ctypes.c_long]
    user32.SetWindowLongW.restype = ctypes.c_long
    hwnd = native_window(user32, window)
    style = user32.GetWindowLongW(hwnd, -20)
    # WS_EX_NOACTIVATE | WS_EX_LAYERED | WS_EX_TOOLWINDOW | WS_EX_TRANSPARENT
    user32.SetWindowLongW(hwnd, -20, style | 0x080800A0)


@dataclass
class Card:
    photo: int
    initial: int
    ring: int
    bars: tuple[int, ...]
    microphone: tuple[int, int]
    image: ImageTk.PhotoImage | None = None
    level: int = 0


class CompactCards:
    def __init__(self, window):
        self.window = window
        self.background = tk.Toplevel(window.master)
        self.background_shapes = self.make_layer(self.background)
        self.canvas = self.make_layer(window)
        self.name_font = tkfont.Font(self.canvas, family="Segoe UI", weight="bold")
        self.cards = {}
        self.diameter = 0
        self.opacity = 100

    @staticmethod
    def make_layer(window):
        window.withdraw()
        window.overrideredirect(True)
        window.configure(bg=KEY)
        window.attributes("-topmost", True)
        if os.name == "nt":
            window.attributes("-transparentcolor", KEY)
        canvas = tk.Canvas(window, bg=KEY, highlightthickness=0, borderwidth=0)
        canvas.pack(fill="both", expand=True)
        window.update_idletasks()
        click_through(window)
        return canvas

    def place(self, geometry):
        self.window.geometry(geometry)
        self.background.geometry(geometry)
        if not self.window.winfo_ismapped():
            self.window.deiconify()
            self.window.lift()
            click_through(self.window)
        self.show_background()

    def show_background(self):
        if self.opacity and self.cards and self.window.winfo_ismapped() and not self.background.winfo_ismapped():
            self.background.deiconify()
            click_through(self.background)
            if os.name == "nt":
                # Stack the Win32 wrappers. Tk's relative lowering can put
                # override-redirect windows in different topmost positions.
                user32 = ctypes.WinDLL("user32", use_last_error=True)
                user32.SetWindowPos.argtypes = [wintypes.HWND, wintypes.HWND,
                                               ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_int,
                                               wintypes.UINT]
                user32.SetWindowPos.restype = wintypes.BOOL
                front = native_window(user32, self.window)
                behind = native_window(user32, self.background)
                # SWP_NOSIZE | SWP_NOMOVE | SWP_NOACTIVATE
                user32.SetWindowPos(front, wintypes.HWND(-1), 0, 0, 0, 0, 0x13)
                user32.SetWindowPos(behind, front, 0, 0, 0, 0, 0x13)
            else:
                self.background.lower(self.window)

    def hide(self):
        self.window.withdraw()
        self.background.withdraw()

    def set_opacity(self, percent):
        self.opacity = percent
        self.background.attributes("-alpha", percent / 100)
        if percent == 0:
            self.background.withdraw()
        else:
            self.show_background()

    @staticmethod
    def pitch(scale):
        return round(39 * scale / 100)

    def paint(self, members, photos, side, scale, *, live_voice, message=None):
        self.clear()
        self.name_font.configure(size=-round(13 * scale / 100))
        pitch = self.pitch(scale)
        height = pitch - round(4 * scale / 100)
        self.diameter = height - 8
        max_name = round(138 * scale / 100)
        names = [self.fit_name(member.name, max_name) for member in members]
        widths = [height + 28 + self.name_font.measure(name) for name in names]
        message_width = message_height = 0
        if message:
            padding = max(4, round(7 * scale / 100))
            line_height = self.name_font.metrics("linespace")
            max_text = round(280 * scale / 100) - 2 * padding
            sender, body = (self.fit_name(part, max_text) for part in message)
            message_width = max(self.name_font.measure(sender), self.name_font.measure(body)) + 2 * padding
            message_height = 2 * line_height + 2 * padding
        width = max(message_width, max(widths, default=1))
        total_height = max(1, pitch * len(members) + message_height)
        self.canvas.configure(width=width, height=total_height)
        for index, (member, name, card_width) in enumerate(zip(members, names, widths)):
            left = width - card_width if side == "راست" else 0
            right = left + card_width
            top = index * pitch
            radius = height / 2
            center_y = top + radius
            center_x = right - radius
            self.background_shapes.create_oval(left, top, left + height, top + height, fill=CARD, width=0)
            self.background_shapes.create_oval(right - height, top, right, top + height, fill=CARD, width=0)
            self.background_shapes.create_rectangle(left + radius, top, center_x, top + height, fill=CARD, width=0)

            outline = self.diameter / 2 + 1
            ring = self.canvas.create_oval(
                center_x - outline, center_y - outline, center_x + outline, center_y + outline,
                fill="#344659", outline=IDLE, width=1,
            )
            photo = self.canvas.create_image(center_x, center_y)
            initial = self.canvas.create_text(
                center_x, center_y, text=name[:1].upper(), fill="#e1e9f2", font=self.name_font,
            )
            self.canvas.create_text(right - height - 4, center_y, text=name, anchor="e",
                                    fill="#f3f6fa", font=self.name_font)
            bars = tuple(self.canvas.create_line(left + x, center_y, left + x, center_y,
                                                 fill=SPEAKING, width=2, state="hidden")
                         for x in (8, 12, 16))
            if not live_voice and member.muted:
                self.canvas.create_line(left + 8, center_y + 3, left + 16, center_y - 3,
                                        fill=IDLE, width=2)
            self.cards[member.peer_id] = Card(photo, initial, ring, bars, (left + 8, center_y))
            self.set_photo(member.peer_id, photos.get(member.peer_id))
        if message:
            left = width - message_width if side == "راست" else 0
            right = left + message_width
            top = len(members) * pitch
            self.canvas.create_rectangle(left, top, right, total_height, fill=CARD, width=0,
                                         tags=("message_background",))
            first_line = top + padding + line_height / 2
            for value, color, y in ((sender, SPEAKING, first_line),
                                    (body, "#f3f6fa", first_line + line_height)):
                self.canvas.create_text(right - padding, y, text=value, anchor="e",
                                        fill=color, font=self.name_font)
        if not members:
            self.background.withdraw()
        return width, total_height

    def clear(self):
        self.canvas.delete("all")
        self.background_shapes.delete("all")
        self.cards.clear()

    def fit_name(self, name, limit):
        name = " ".join(name.split()) or "؟"
        cropped = name[:80]
        if len(name) <= 80 and self.name_font.measure(cropped) <= limit:
            return cropped
        while cropped and self.name_font.measure(cropped + "…") > limit:
            cropped = cropped[:-1]
        return cropped.rstrip() + "…"

    def set_photo(self, peer, square):
        card = self.cards.get(peer)
        if card is None:
            return
        if square is None:
            self.canvas.itemconfigure(card.photo, image="")
            self.canvas.itemconfigure(card.initial, state="normal")
            card.image = None
            return
        diameter = self.diameter
        size = diameter * 3
        mask = Image.new("L", (size, size))
        ImageDraw.Draw(mask).ellipse((0, 0, size - 1, size - 1), fill=255)
        photo = ImageOps.fit(square, (diameter, diameter), Image.Resampling.LANCZOS)
        photo.putalpha(mask.resize(photo.size, Image.Resampling.LANCZOS))
        image = ImageTk.PhotoImage(photo, master=self.canvas)
        self.canvas.itemconfigure(card.photo, image=image)
        self.canvas.itemconfigure(card.initial, state="hidden")
        card.image = image

    def set_levels(self, levels):
        for peer, card in self.cards.items():
            level = levels.get(peer, 0)
            if level == card.level:
                continue
            card.level = level
            self.canvas.itemconfigure(card.ring, outline=SPEAKING if level else IDLE,
                                      width=2 if level else 1)
            for index, bar in enumerate(card.bars):
                if level:
                    height = BAR_HEIGHTS[level - 1][index]
                    left, center = card.microphone
                    x = left + index * 4
                    self.canvas.coords(bar, x, center - height / 2, x, center + height / 2)
                self.canvas.itemconfigure(bar, state="normal" if level else "hidden")
