package main

import (
	"time"
	"unsafe"
)

type backgroundCall struct {
	active, minimized, hidden, wasTopmost bool
	parked, sawOtherForeground            bool
	original                              rect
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
		b.parked = false
		b.sawOtherForeground = false
		user32.NewProc("ShowWindowAsync").Call(source.handle, 4) // SW_SHOWNOACTIVATE
	}
	setWindowPos.Call(source.handle, 1, 0, 0, 0, 0, 0x4053) // show at bottom without activation
	b.retryAfter = time.Now().Add(350 * time.Millisecond)
	setText(backgroundButton, "بازگرداندن پنجرهٔ تماس")
}

// Leave a narrow on-screen edge so the compositor can continue to capture
// the full window. Save the real normal bounds only after iconic recovery.
func (b *backgroundCall) park() {
	if !b.active || b.parked {
		return
	}
	h := source.handle
	if zoomed, _, _ := user32.NewProc("IsZoomed").Call(h); zoomed != 0 {
		return
	}
	var r rect
	ok, _, _ := getWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
	if ok == 0 || r.right <= r.left || r.bottom <= r.top {
		return
	}
	metric := user32.NewProc("GetSystemMetrics")
	left, _, _ := metric.Call(76)
	w, _, _ := metric.Call(78)
	if int32(w) <= 0 {
		return
	}
	x := int32(left) + int32(w) - 2
	// Pick a point on the outermost monitor, including staggered layouts.
	pt := uint64(uint32(x)) | uint64(uint32(r.top))<<32
	monitor, _, _ := user32.NewProc("MonitorFromPoint").Call(uintptr(pt), 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return
	}
	y := max(info.bounds.top, min(r.top, info.bounds.bottom-32))
	if b.original == (rect{}) {
		b.original = r
	}
	ok, _, _ = setWindowPos.Call(h, 1, uintptr(x), uintptr(y), 0, 0, 0x4011)
	b.parked = ok != 0
}

func (b *backgroundCall) leave(activate bool) {
	if b.active && sourceValid() {
		h := source.handle
		if b.original != (rect{}) {
			setWindowPos.Call(h, 0, uintptr(b.original.left), uintptr(b.original.top), 0, 0, 0x4015)
		}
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
	b.park()
}
