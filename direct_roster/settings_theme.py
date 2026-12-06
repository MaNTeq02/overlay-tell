"""Dark settings controls shared by the direct and hybrid roster windows."""
import os
from tkinter import ttk

from cards import CARD, CARD_BORDER, SPEAKING, TEXT


BASE = "#0c1523"
FIELD = "#0f1b2c"
MUTED = "#aac0d7"
ACCENT = "#76e5c4"
PRIMARY = "#185548"


def install_theme(root):
    root.configure(background=BASE)
    style = ttk.Style(root)
    style.theme_use("clam")
    family = "Segoe UI" if os.name == "nt" else "DejaVu Sans"
    font = (family, 10)
    style.configure(".", font=font, background=BASE, foreground=TEXT,
                    bordercolor=CARD_BORDER, lightcolor=CARD_BORDER, darkcolor=CARD_BORDER,
                    focuscolor=ACCENT, troughcolor=FIELD, selectbackground=PRIMARY, selectforeground=TEXT)
    style.configure("TFrame", background=BASE)
    style.configure("Panel.TFrame", background=CARD, bordercolor=CARD_BORDER,
                    lightcolor=CARD_BORDER, darkcolor=CARD_BORDER)
    style.configure("Title.TLabel", font=(family, 18, "bold"), background=BASE, foreground=TEXT)
    style.configure("Header.TLabel", font=(family, 11, "bold"), background=CARD, foreground=ACCENT)
    style.configure("Panel.TLabel", background=CARD, foreground=TEXT)
    style.configure("Hint.TLabel", background=CARD, foreground=MUTED, padding=(0, 0))
    style.configure("Brand.TLabel", background=BASE, foreground=MUTED)
    style.configure("Status.TLabel", background=BASE, foreground=MUTED)
    style.configure("Value.TLabel", background=CARD, foreground=SPEAKING, font=(family, 10, "bold"))
    style.configure("TEntry", padding=(7, 5), fieldbackground=FIELD, foreground=TEXT, insertcolor=TEXT)
    style.configure("TCombobox", padding=(6, 4), fieldbackground=FIELD, background=FIELD,
                    foreground=TEXT, arrowcolor=ACCENT, arrowsize=11)
    style.map("TCombobox", fieldbackground=[("disabled", BASE), ("readonly", FIELD)],
              foreground=[("disabled", MUTED), ("readonly", TEXT)], bordercolor=[("focus", ACCENT)])
    style.map("TEntry", bordercolor=[("focus", ACCENT)], foreground=[("disabled", MUTED)])
    style.configure("TButton", padding=(9, 5), background="#223650", foreground=TEXT,
                    bordercolor="#35516e", lightcolor="#35516e", darkcolor="#35516e")
    style.configure("Primary.TButton", font=(family, 10, "bold"), background=PRIMARY,
                    foreground=TEXT, bordercolor="#327765", lightcolor="#327765", darkcolor="#327765")
    style.map("TButton", background=[("disabled", CARD), ("pressed", "#1a2e45"), ("active", "#2d4766")],
              foreground=[("disabled", "#8399b1")], bordercolor=[("focus", ACCENT)])
    style.map("Primary.TButton", background=[("disabled", CARD), ("pressed", "#144939"), ("active", "#236a59")],
              foreground=[("disabled", "#8399b1")], bordercolor=[("focus", ACCENT)])
    style.configure("Horizontal.TScale", background=CARD, troughcolor=FIELD,
                    sliderlength=16, sliderthickness=14)
    root.option_add("*TCombobox*Listbox.background", FIELD)
    root.option_add("*TCombobox*Listbox.foreground", TEXT)
    root.option_add("*TCombobox*Listbox.selectBackground", PRIMARY)
    root.option_add("*TCombobox*Listbox.selectForeground", TEXT)


def section(parent, title):
    panel = ttk.Frame(parent, style="Panel.TFrame", padding=(13, 9), relief="solid", borderwidth=1)
    panel.pack(fill="x", pady=(0, 8))
    ttk.Label(panel, text=title, style="Header.TLabel", anchor="e").pack(fill="x", pady=(0, 5))
    body = ttk.Frame(panel, style="Panel.TFrame")
    body.pack(fill="x")
    return body
