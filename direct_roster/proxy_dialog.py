from tkinter import messagebox, simpledialog, ttk

from network import Route
from settings_theme import BASE

MODES = {"مستقیم": "direct", "پروکسی سیستم": "system", "SOCKS5": "socks5", "HTTP": "http"}


class ProxyDialog(simpledialog.Dialog):
    def __init__(self, parent, route):
        self.route = route
        super().__init__(parent, "تنظیمات اتصال تلگرام")

    def body(self, frame):
        self.configure(background=BASE)
        frame.configure(background=BASE)
        labels = {mode: label for label, mode in MODES.items()}
        self.mode = ttk.Combobox(frame, values=tuple(MODES), state="readonly")
        self.mode.set(labels[self.route.mode])
        self.mode.grid(row=0, column=0, sticky="ew", padx=8, pady=4)
        self.mode.bind("<<ComboboxSelected>>", self.update_fields)
        ttk.Label(frame, text="روش اتصال").grid(row=0, column=1, sticky="e", padx=8)
        self.fields = []
        values = (self.route.host, self.route.port, self.route.user, self.route.password)
        for i, (label, value) in enumerate(zip(("سرور", "پورت", "نام کاربری (اختیاری)", "رمز (اختیاری)"), values), 1):
            entry = ttk.Entry(frame, width=30, show="•" if i == 4 else "")
            entry.insert(0, value)
            entry.grid(row=i, column=0, sticky="ew", padx=8, pady=4)
            self.fields.append(entry)
            ttk.Label(frame, text=label).grid(row=i, column=1, sticky="e", padx=8)
        self.update_fields()
        return self.mode

    def buttonbox(self):
        box = ttk.Frame(self)
        ttk.Button(box, text="اعمال", command=self.ok).pack(side="right", padx=6)
        ttk.Button(box, text="لغو", command=self.cancel).pack(side="left", padx=6)
        self.bind("<Return>", self.ok)
        self.bind("<Escape>", self.cancel)
        box.pack(pady=8)

    def update_fields(self, _=None):
        state = "normal" if MODES[self.mode.get()] in ("socks5", "http") else "disabled"
        for field in self.fields:
            field.configure(state=state)

    def validate(self):
        value = Route(MODES[self.mode.get()], *(entry.get() for entry in self.fields))
        try:
            value.telethon_proxy()
        except ValueError as exc:
            messagebox.showwarning("تنظیمات اتصال", str(exc), parent=self)
            return False
        self.result = value
        return True
