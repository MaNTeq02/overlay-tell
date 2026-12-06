package main

import "time"

type backgroundCall struct {
	active, minimized, hidden, wasTopmost bool
	paused                                bool
	sawOtherForeground                    bool
	retryAfter                            time.Time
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
	visible, _, _ := isWindowVisible.Call(source.handle)
	b.hidden = b.hidden || visible == 0
	b.minimized = b.minimized || minimized
	if minimized || visible == 0 {
		b.sawOtherForeground = false
		user32.NewProc("ShowWindowAsync").Call(source.handle, 4) // SW_SHOWNOACTIVATE
	}
	setWindowPos.Call(source.handle, 1, 0, 0, 0, 0, 0x4053) // show at bottom without activation
	b.retryAfter = time.Now().Add(350 * time.Millisecond)
	setText(backgroundButton, "بازگرداندن پنجرهٔ تماس")
}

func (b *backgroundCall) leave(activate bool) {
	if b.paused && activate && sourceValid() {
		user32.NewProc("ShowWindowAsync").Call(source.handle, 9) // SW_RESTORE
		user32.NewProc("SetForegroundWindow").Call(source.handle)
	}
	if b.active && sourceValid() {
		h := source.handle
		if b.wasTopmost {
			setWindowPos.Call(h, ^uintptr(0), 0, 0, 0, 0, 0x4013)
		}
		if activate {
			user32.NewProc("ShowWindowAsync").Call(h, 4)
			user32.NewProc("SetForegroundWindow").Call(h)
		} else if b.hidden {
			user32.NewProc("ShowWindowAsync").Call(h, 0)
		} else if b.minimized {
			user32.NewProc("ShowWindowAsync").Call(h, 7)
		}
	}
	*b = backgroundCall{}
	setText(backgroundButton, "تماس در پس‌زمینه")
}

func (b *backgroundCall) checkForeground(now time.Time) {
	if !b.active {
		return
	}
	fg, _, _ := getForeground.Call()
	if fg != 0 && fg != source.handle {
		b.sawOtherForeground = true
	}
	if b.sawOtherForeground && fg == source.handle && !now.Before(b.retryAfter) {
		b.minimized = false
		b.hidden = false
		b.leave(false)
		return
	}
}
