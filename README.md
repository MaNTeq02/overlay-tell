# Telegram Speaker Overlay

وقتی کسی در ویس‌چت گروهی Telegram Desktop حرف می‌زند، عکس و نامش در گوشهٔ بالای سمت راست صفحه ظاهر می‌شود. اگر چند نفر هم‌زمان صحبت کنند، ردیف‌هایشان زیر هم می‌آید. با پایان صحبت، کارت‌ها پنهان می‌شوند. کلیک و کیبورد به بازی یا برنامه‌ای که باز کرده‌اید می‌رسند.

کارت هر گوینده یک عکس دایره‌ای با حاشیهٔ سبز و یک برچسب کوتاه برای نام دارد. فضای اطراف کارت شفاف است. نمونهٔ زیر از خروجی برنامه با دو شرکت‌کنندهٔ فرضی ساخته شده است.

![دو کارت شناور با نام و تصویر گویندگان](media/speakers.png)

## راه‌اندازی در ویندوز

1. نسخهٔ قبلی Overlay را ببندید. برای ویندوز Intel/AMD، [فایل ۶۴ بیتی](https://raw.githubusercontent.com/MaNTeq02/overlay-tell/main/downloads/TelegramCallOverlay.exe) و برای Windows on ARM، [فایل ARM64](https://raw.githubusercontent.com/MaNTeq02/overlay-tell/main/downloads/TelegramCallOverlay-arm64.exe) را اجرا کنید. عنوان برنامهٔ جدید **Telegram Speaker Overlay** است.
2. در Telegram Desktop پنجرهٔ ویس‌چت گروهی را در حالت فهرست اعضا باز کنید. نشانگر ماوس را روی **اسم یا عکس اولین نفر** قرار دهید و **Ctrl + Alt + T** را بزنید. آن شخص می‌تواند ساکت باشد. پس از نمایش اولین کارت، پنجرهٔ تنظیمات خودکار کوچک می‌شود. از نوار وظیفه می‌توانید دوباره آن را باز کنید.
3. به برنامه یا بازی برگردید. پنجرهٔ تماس می‌تواند پشت آن باشد، ولی باید باز بماند. برای بازی از حالت پنجره‌ای یا تمام‌صفحهٔ بدون حاشیه استفاده کنید.
4. برای توقف، دوباره **Ctrl + Alt + T** را بزنید. اگر میان‌بر در دسترس نبود، دکمهٔ «انتخاب تماس با ماوس» چهار ثانیه فرصت می‌دهد که ماوس را روی ردیف نفر اول ببرید.

## سازگاری و تشخیص

این نسخه برای Windows 10 از نسخهٔ 1903 به بعد و Windows 11، در نمای فشردهٔ تماس گروهی با میکروفون و وضعیت سبز گوینده ساخته شده است. برنامه با Windows Graphics Capture تصویر همان پنجره را در حافظه می‌خواند و ردیف‌های گویندگان قابل‌مشاهده در فهرست را نمایش می‌دهد. نام و عکس مستقیماً از ردیف تلگرام می‌آیند. پردازش روی دستگاه انجام می‌شود.

اگر کسی حرف می‌زند ولی کارتی نمی‌بینید، بررسی کنید که کنار نام او در خود تلگرام میکروفون و وضعیت سبز دیده می‌شود. پنجرهٔ تماس را از حالت Minimize خارج کنید. پس از تغییر اندازه، چیدمان یا مقیاس پنجره، ردیف نفر اول را دوباره انتخاب کنید. نمای ویدیویی، تم‌هایی با نشانگر غیرسبز و بازی‌های تمام‌صفحهٔ انحصاری پوشش داده نشده‌اند.

[رسم نشانگر گوینده در Telegram Desktop](https://github.com/telegramdesktop/tdesktop/blob/dev/Telegram/SourceFiles/calls/group/calls_group_members.cpp) · [دریافت تصویر یک پنجره در Windows](https://learn.microsoft.com/en-us/windows/win32/api/windows.graphics.capture.interop/nf-windows-graphics-capture-interop-igraphicscaptureiteminterop-createforwindow)

## Build

On 64-bit Windows with Go 1.25 or newer:

```powershell
go test ./...
go build -trimpath -ldflags="-s -w -H=windowsgui" -o TelegramCallOverlay.exe .
```
