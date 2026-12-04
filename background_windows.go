package main

import "time"

// WGC normally stops producing live frames for an iconic HWND. Leave the
// selected call at its original screen coordinates behind other apps so Qt
// continues painting. Never activate or unhide a closed/tray-hidden call.
type backgroundCall struct {
	active, minimized, wasTopmost bool
	retryAfter                    time.Time
}

var background backgroundCall

func sourceValid() bool { return source.handle != 0 && identity(source.handle) == source }
func (b *backgroundCall) enter(minimized bool) {
	if !sourceValid() {
		return
	}
	if !b.active {
		style, _, _ := user32.NewProc("GetWindowLongW").Call(source.handle, ^uintptr(19))
		b.wasTopmost = style&8 != 0
		b.active = true
	}
	b.minimized = b.minimized || minimized
	if minimized {
		user32.NewProc("ShowWindowAsync").Call(source.handle, 4)
	} // SW_SHOWNOACTIVATE
	// HWND_BOTTOM also removes TOPMOST. Queue both operations on the target
	// thread so a slow Telegram window cannot block the overlay message loop.
	setWindowPos.Call(source.handle, 1, 0, 0, 0, 0, 0x4013)
	b.retryAfter = time.Now().Add(300 * time.Millisecond)
	setText(backgroundButton, "بازگرداندن پنجرهٔ تماس")
}
func (b *backgroundCall) leave(activate bool) {
	if b.active && sourceValid() {
		if b.wasTopmost {
			setWindowPos.Call(source.handle, ^uintptr(0), 0, 0, 0, 0, 0x4013)
		}
		if activate {
			user32.NewProc("ShowWindowAsync").Call(source.handle, 4)
			user32.NewProc("SetForegroundWindow").Call(source.handle)
		} else if visible, _, _ := user32.NewProc("IsWindowVisible").Call(source.handle); b.minimized && visible != 0 {
			user32.NewProc("ShowWindowAsync").Call(source.handle, 7)
		}
	}
	*b = backgroundCall{}
	setText(backgroundButton, "تماس در پس‌زمینه")
}

// If the user opened the call from the taskbar, relinquish background mode.
func (b *backgroundCall) checkForeground(now time.Time) {
	if !b.active || now.Before(b.retryAfter) {
		return
	}
	fg, _, _ := getForeground.Call()
	if fg == source.handle {
		b.minimized = false
		b.leave(false)
	}
}
