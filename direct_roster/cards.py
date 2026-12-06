"""Compact, click-through participant cards for the Windows overlay."""
import ctypes
from ctypes import wintypes
from dataclasses import dataclass
import os
import tkinter as tk
from tkinter import font as tkfont

from PIL import Image, ImageDraw, ImageOps, ImageTk

KEY = "#010203"
CARD = "#132033"
CARD_BORDER = "#2a3c55"
MESSAGE = "#172941"
MESSAGE_BORDER = "#34506d"
TEXT = "#f4f8ff"
SENDER = "#98d9fa"
IDLE = "#73869d"
SPEAKING = "#59e5ab"
AVATAR_COLORS = ("#2b5574", "#245d62", "#5a487a", "#784760", "#354c77")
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
class Avatar:
    photo: int
    initial: int
    diameter: int
    image: ImageTk.PhotoImage | None = None


@dataclass
class Card:
    photo: int
    ring: int
    bars: tuple[int, ...]
    level: int = 0


def rounded(canvas, left, top, right, bottom, radius, fill, outline, tags=()):
    points = (
        left + radius, top, right - radius, top, right - radius, top,
        right, top, right, top + radius, right, top + radius,
        right, bottom - radius, right, bottom - radius, right, bottom,
        right - radius, bottom, right - radius, bottom,
        left + radius, bottom, left + radius, bottom, left, bottom,
        left, bottom - radius, left, bottom - radius,
        left, top + radius, left, top + radius, left, top,
    )
    canvas.create_polygon(points, smooth=True, fill=fill, outline=outline, width=1, tags=tags)


class CompactCards:
    def __init__(self, window):
        self.window = window
        self.background = tk.Toplevel(window.master)
        self.background_shapes = self.make_layer(self.background)
        self.canvas = self.make_layer(window)
        self.name_font = tkfont.Font(self.canvas, family="Segoe UI", weight="bold")
        self.sender_font = tkfont.Font(self.canvas, family="Segoe UI", weight="bold")
        self.body_font = tkfont.Font(self.canvas, family="Segoe UI")
        self.cards = {}
        self.avatars = {}
        self.scale = None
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

    def set_scale(self, scale):
        if scale != self.scale:
            self.name_font.configure(size=-round(14 * scale / 100))
            self.sender_font.configure(size=-round(11 * scale / 100))
            self.body_font.configure(size=-round(14 * scale / 100))
            self.scale = scale

    @staticmethod
    def pitch(scale):
        return round(43 * scale / 100)

    def message_pitch(self, scale):
        return self.message_height(scale, 2) + round(5 * scale / 100)

    def message_height(self, scale, line_count):
        text_height = self.sender_font.metrics("linespace") + line_count * self.body_font.metrics("linespace")
        return max(round(34 * scale / 100), text_height + round(14 * scale / 100))

    def paint(self, members, photos, side, scale, *, live_voice, messages=()):
        self.clear()
        self.set_scale(scale)
        pitch = self.pitch(scale)
        height = pitch - round(5 * scale / 100)
        mirror = side == "چپ"
        names = [fit_text(self.name_font, member.name, round(155 * scale / 100)) for member in members]
        widths = [height + round(38 * scale / 100) + self.name_font.measure(name) for name in names]
        chat = [self.measure_message(message, scale) for message in messages]
        width = max(max(widths, default=1), max((bubble[2] for bubble in chat), default=1))

        for index, (member, name, card_width) in enumerate(zip(members, names, widths)):
            left = 0 if mirror else width - card_width
            right = left + card_width
            top = index * pitch
            center_y = top + height / 2
            center_x = left + height / 2 if mirror else right - height / 2
            rounded(self.background_shapes, left + 1, top + 1, right - 1, top + height,
                    height * 0.35, CARD, CARD_BORDER)
            photo, ring = self.draw_avatar(member.peer_id, name, center_x, center_y, height - 10, IDLE)
            inset = height + round(5 * scale / 100)
            self.canvas.create_text(
                left + inset if mirror else right - inset, center_y, text=name,
                anchor="w" if mirror else "e", fill=TEXT, font=self.name_font,
            )
            # The meter moves to the inner edge. Glyphs and portraits keep
            # their natural orientation when the card changes sides.
            meter_edge = right if mirror else left
            sign = -1 if mirror else 1
            bar_x = [meter_edge + sign * round(offset * scale / 100) for offset in (10, 15, 20)]
            bars = tuple(self.canvas.create_line(x, center_y - 1, x, center_y + 1,
                                                 fill=IDLE, width=2)
                         for x in bar_x)
            if not live_voice and member.muted:
                for bar in bars:
                    self.canvas.itemconfigure(bar, state="hidden")
                self.canvas.create_line(bar_x[0], center_y + 4, bar_x[-1], center_y - 4,
                                        fill="#f3a5b1", width=2)
            self.cards[member.peer_id] = Card(photo, ring, bars)

        top = len(members) * pitch
        gap = round(5 * scale / 100)
        if members and chat:
            top += gap
        for message, (sender, lines, bubble_width, bubble_height) in zip(messages, chat):
            left = 0 if mirror else width - bubble_width
            right = left + bubble_width
            self.paint_message(message, sender, lines, left, right, top, bubble_height, mirror, scale)
            top += bubble_height + gap
        for peer, square in photos.items():
            self.set_photo(peer, square)
        if not members:
            self.background.withdraw()
        total_height = max(1, top - gap if chat else top)
        self.canvas.configure(width=width, height=total_height)
        return width, total_height

    def measure_message(self, message, scale):
        inset = round(40 * scale / 100)
        text_limit = round(306 * scale / 100)
        sender = fit_text(self.sender_font, message.sender, text_limit)
        lines = wrap_message(self.body_font, message.text, text_limit)
        text_width = max(self.sender_font.measure(sender), *(self.body_font.measure(line) for line in lines))
        width = max(round(116 * scale / 100), text_width + inset + round(10 * scale / 100))
        return sender, lines, width, self.message_height(scale, len(lines))

    def paint_message(self, message, sender, lines, left, right, top, height, mirror, scale):
        rounded(self.canvas, left + 1, top + 1, right - 1, top + height,
                round(11 * scale / 100), MESSAGE, MESSAGE_BORDER, ("message_background",))
        offset = round(18 * scale / 100)
        center_x = left + offset if mirror else right - offset
        self.draw_avatar(message.peer_id, sender, center_x, top + height / 2,
                         round(22 * scale / 100), MESSAGE_BORDER)
        inset = round(40 * scale / 100)
        x = left + inset if mirror else right - inset
        anchor = "nw" if mirror else "ne"
        y = top + round(6 * scale / 100)
        self.canvas.create_text(x, y, text=sender, anchor=anchor, fill=SENDER, font=self.sender_font)
        y += self.sender_font.metrics("linespace")
        for line in lines:
            self.canvas.create_text(x, y, text=line, anchor=anchor, fill=TEXT, font=self.body_font,
                                    tags=("message_text",))
            y += self.body_font.metrics("linespace")

    def draw_avatar(self, peer, name, x, y, diameter, color):
        radius = diameter / 2 + 1
        ring = self.canvas.create_oval(
            x - radius, y - radius, x + radius, y + radius,
            fill=AVATAR_COLORS[peer % len(AVATAR_COLORS)], outline=color, width=1,
        )
        photo = self.canvas.create_image(x, y)
        initial = self.canvas.create_text(x, y, text=name[:1].upper(), fill=TEXT, font=self.sender_font)
        self.avatars.setdefault(peer, []).append(Avatar(photo, initial, diameter))
        return photo, ring

    def clear(self):
        self.canvas.delete("all")
        self.background_shapes.delete("all")
        self.cards.clear()
        self.avatars.clear()

    def set_photo(self, peer, square):
        images = {}
        for avatar in self.avatars.get(peer, ()):
            if square is None:
                self.canvas.itemconfigure(avatar.photo, image="")
                self.canvas.itemconfigure(avatar.initial, state="normal")
                avatar.image = None
                continue
            diameter = avatar.diameter
            if diameter not in images:
                size = diameter * 3
                mask = Image.new("L", (size, size))
                ImageDraw.Draw(mask).ellipse((0, 0, size - 1, size - 1), fill=255)
                photo = ImageOps.fit(square, (diameter, diameter), Image.Resampling.LANCZOS)
                photo.putalpha(mask.resize(photo.size, Image.Resampling.LANCZOS))
                images[diameter] = ImageTk.PhotoImage(photo, master=self.canvas)
            avatar.image = images[diameter]
            self.canvas.itemconfigure(avatar.photo, image=avatar.image)
            self.canvas.itemconfigure(avatar.initial, state="hidden")

    def set_levels(self, levels):
        for peer, card in self.cards.items():
            level = levels.get(peer, 0)
            if level == card.level:
                continue
            card.level = level
            color = SPEAKING if level else IDLE
            self.canvas.itemconfigure(card.ring, outline=color, width=2 if level else 1)
            for index, bar in enumerate(card.bars):
                x, top, _, bottom = self.canvas.coords(bar)
                center = (top + bottom) / 2
                height = round(BAR_HEIGHTS[level - 1][index] * self.scale / 100) if level else 2
                self.canvas.coords(bar, x, center - height / 2, x, center + height / 2)
                self.canvas.itemconfigure(bar, fill=color)


def fit_text(font, value, limit):
    value = " ".join(value.split()) or "؟"
    if font.measure(value) <= limit:
        return value
    return value[:fitting_prefix(font, value, limit - font.measure("…"))].rstrip() + "…"


def fitting_prefix(font, value, limit):
    left, right = 0, len(value)
    while left < right:
        middle = (left + right + 1) // 2
        if font.measure(value[:middle]) <= limit:
            left = middle
        else:
            right = middle - 1
    return left


def wrap_message(font, value, limit):
    value = " ".join(value.split()) or "؟"
    if font.measure(value) <= limit:
        return (value,)
    end = max(1, fitting_prefix(font, value, limit))
    word_end = value.rfind(" ", 0, end + 1)
    if word_end >= end // 2 and word_end > 0:
        end = word_end
    rest = value[end:].lstrip()
    return (value[:end].rstrip(), fit_text(font, rest, limit)) if rest else (value[:end].rstrip(),)
