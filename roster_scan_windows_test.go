package main

import (
	"image"
	"runtime"
	"testing"
	"unsafe"
)

func TestRosterWheelRoutesToSelectedWindow(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := gameTestWindow(t, "OverlayRosterWheelSource", defWindowProc.Addr(), 0)
	setWindowPos.Call(h, ^uintptr(0), 50, 50, 380, 520, 0x0050) // topmost, show, no activate
	priorSource, priorStream, priorRows := source, stream, displayed
	defer func() { source, stream, displayed = priorSource, priorStream, priorRows }()
	source = identity(h)
	stream = &capture{size: image.Pt(380, 520)}
	displayed = []participant{{avatar: image.Rect(25, 63, 65, 103), centerY: 83}}
	var before, after point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&before)))
	spinDesktop(t, func() bool { return postRosterWheel(-40) })
	var posted message
	ok, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&posted)), h, 0x020A, 0x020A, 1)
	if ok == 0 || int16(posted.wParam>>16) != -40 {
		t.Fatalf("unexpected wheel message: %+v", posted)
	}
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&after)))
	if before != after {
		t.Fatalf("cursor moved: %v -> %v", before, after)
	}

	cover := gameTestWindow(t, "OverlayRosterWheelCover", defWindowProc.Addr(), 0)
	setWindowPos.Call(cover, ^uintptr(0), 50, 50, 380, 520, 0x0050)
	spinDesktop(t, func() bool {
		w, _, _ := user32.NewProc("WindowFromPoint").Call(95 | 133<<32)
		return w == cover
	})
	if !sourceValid() || cover == 0 {
		t.Fatal("test fixture not ready")
	}
	if postRosterWheel(-40) {
		t.Fatal("sent wheel through an overlying window")
	}
}
