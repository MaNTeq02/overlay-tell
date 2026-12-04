# Telegram Call Overlay

برنامهٔ ویندوز برای نگه داشتن پنجرهٔ تماس Telegram Desktop روی برنامه‌های دیگر. با شناور شدن خود پنجرهٔ تماس، دکمه‌های میکروفون و قطع تماس همچنان از داخل تلگرام در دسترس‌اند.

## دانلود و اجرا

1. برای ویندوز ۶۴ بیتی Intel/AMD، [TelegramCallOverlay.exe](../../raw/main/downloads/TelegramCallOverlay.exe) را دانلود و اجرا کنید. برای Windows on ARM، [TelegramCallOverlay-arm64.exe](../../raw/main/downloads/TelegramCallOverlay-arm64.exe) را بگیرید.
2. تماس را در Telegram Desktop باز کنید و روی پنجرهٔ تماس کلیک کنید.
3. کلیدهای **Ctrl + Alt + T** را بزنید. پنجرهٔ انتخاب‌شده بالای پنجره‌های عادی ویندوز می‌ماند. جای پنجره و اندازه‌اش را با امکانات خود تلگرام تنظیم کنید.
4. برای برداشتن حالت شناور، همان میان‌بر را دوباره بزنید یا برنامهٔ Overlay را ببندید.

اگر میان‌بر در دسترس نبود، پنجرهٔ تماس را برای لحظه‌ای فعال کنید، به Overlay برگردید و **Pin last Telegram window** را بزنید. اگر تماس در پنجرهٔ اصلی تلگرام باز شده باشد، همان پنجره شناور می‌شود. بازی در حالت تمام‌صفحهٔ انحصاری ممکن است پنجرهٔ شناور را بپوشاند. حالت پنجره‌ای یا تمام‌صفحهٔ بدون حاشیه با پنجره‌های ویندوز سازگارتر است.

برنامه مستقل و قابل‌حمل است و با API پنجره‌های ویندوز کار می‌کند. برای اجرا به ورود مجدد به تلگرام، دسترسی مدیر یا نصب Go نیاز ندارد.

## Build from source

Use Go 1.25 or newer. From PowerShell:

```powershell
go build -trimpath -ldflags="-s -w -H=windowsgui" -o TelegramCallOverlay.exe .
```

The build produces a native Windows executable. The app pins the Telegram Desktop window selected by the user. It does not record calls or read Telegram messages.
