"""Connection routing for the Telegram client, independent of the local Go bridge."""
from dataclasses import dataclass, field
from urllib.parse import unquote, urlsplit
from urllib.request import getproxies


@dataclass(frozen=True)
class Route:
    mode: str = "direct"
    host: str = ""
    port: str = ""
    user: str = ""
    password: str = field(default="", repr=False)

    def telethon_proxy(self, system=None):
        if self.mode == "direct":
            return None
        if self.mode == "system":
            return system_route(getproxies() if system is None else system).telethon_proxy()
        if self.mode not in ("socks5", "http"):
            raise ValueError("نوع پروکسی پشتیبانی نمی‌شود.")
        try:
            port = int(self.port)
        except ValueError:
            port = 0
        host = self.host.strip().strip("[]")
        if not host or any(c.isspace() or c in "/?#@" for c in host) or not 1 <= port <= 65535:
            raise ValueError("آدرس سرور و پورت پروکسی را درست وارد کن.")
        return {"proxy_type": self.mode, "addr": host, "port": port, "rdns": True,
                "username": self.user or None, "password": self.password or None}

    @property
    def label(self):
        return {"direct": "مستقیم", "system": "پروکسی سیستم", "socks5": "SOCKS5",
                "http": "HTTP"}.get(self.mode, self.mode)


def system_route(proxies):
    for key in ("https", "http", "all", "socks"):
        value = proxies.get(key)
        if not value:
            continue
        implied = "socks5" if key == "socks" else "http"
        try:
            proxy = urlsplit(value if "://" in value else f"{implied}://{value}")
            scheme = {"socks5h": "socks5"}.get(proxy.scheme, proxy.scheme)
            if scheme in ("http", "socks5") and proxy.hostname:
                port = proxy.port if proxy.port is not None else (80 if scheme == "http" else 1080)
                return Route(scheme, proxy.hostname, str(port),
                             unquote(proxy.username or ""), unquote(proxy.password or ""))
        except ValueError:
            continue
    raise ValueError("پروکسی HTTP یا SOCKS5 در سیستم پیدا نشد. آدرس و پورت را دستی وارد کن.")


def default_route():
    try:
        system_route(getproxies()).telethon_proxy()
    except ValueError:
        return Route()
    return Route("system")


def failure_text(route):
    if route.mode == "direct":
        return "اتصال مستقیم به تلگرام برقرار نشد. در «تنظیمات اتصال» پروکسی سیستم یا SOCKS5 / HTTP را انتخاب کن."
    return f"اتصال به تلگرام از مسیر {route.label} برقرار نشد. روشن بودن پروکسی و آدرس، پورت و رمز آن را بررسی کن."
