package main

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestRosterWheelRoutesToSelectedWindow(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := testWindow(t, 0x80000000, 0, 380, 520)
	cover := testWindow(t, 0x80000000, 0, 380, 520)

	// The runner may have no input desktop available. Exercise the real
	// window message queue with both possible hit-test results.
	var before, after point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&before)))
	if postRosterWheelMessage(h, cover, -40, 95, 133) {
		t.Fatal("sent wheel through an overlying window")
	}
	if !postRosterWheelMessage(h, h, -40, 95, 133) {
		t.Fatal("could not send a wheel message to the selected window")
	}
	var posted message
	ok, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&posted)), h, 0x020A, 0x020A, 1)
	if ok == 0 || int16(posted.wParam>>16) != -40 || posted.lParam != 95|133<<16 {
		t.Fatalf("unexpected wheel message: %+v", posted)
	}
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&after)))
	if before != after {
		t.Fatalf("cursor moved: %v -> %v", before, after)
	}
}
