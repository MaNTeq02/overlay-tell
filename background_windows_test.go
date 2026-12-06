package main

import (
	"image"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func testWindow(t *testing.T, style, ex, width, height uintptr) uintptr {
	t.Helper()
	h, _, err := createWindow.Call(ex, uintptr(unsafe.Pointer(utf16("STATIC"))), 0, style, 50, 50, width, height, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { user32.NewProc("DestroyWindow").Call(h) })
	return h
}
func spinDesktop(t *testing.T, check func() bool) {
	t.Helper()
	until := time.Now().Add(6 * time.Second)
	for time.Now().Before(until) {
		var m message
		for {
			ok, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
			if ok == 0 {
				break
			}
			user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
		if check() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("Windows desktop transition timed out (status %q)", stateText)
}

func TestNativeBackgroundMinimizeRestore(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := testWindow(t, 0x90CA0000, 0, 380, 520)
	source = identity(h)
	defer func() { source = targetWindow{}; background = backgroundCall{} }()
	user32.NewProc("ShowWindow").Call(h, 6)
	isMin := func() bool { r, _, _ := user32.NewProc("IsIconic").Call(h); return r != 0 }
	if !isMin() {
		t.Fatal("test window was not minimized")
	}
	background.enter(true)
	spinDesktop(t, func() bool { return !isMin() })
	if !background.active {
		t.Fatal("background mode inactive")
	}
	background.leave(false)
	spinDesktop(t, isMin)
}

func TestHybridMinimizeStaysMinimized(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := testWindow(t, 0x90CA0000, 0, 380, 520)
	source = identity(h)
	hybridBridge = &voiceBridge{latest: voiceFrame{Epoch: hybridEpoch}}
	defer func() {
		hybridBridge = nil
		source = targetWindow{}
		background = backgroundCall{}
	}()
	isMinimized := func() bool {
		result, _, _ := user32.NewProc("IsIconic").Call(h)
		return result != 0
	}
	user32.NewProc("ShowWindow").Call(h, 6)
	tick()
	if !background.paused || stream != nil || !isMinimized() {
		t.Fatal("hybrid capture reopened a minimized call")
	}
	background.leave(true)
	spinDesktop(t, func() bool { return !isMinimized() })
	user32.NewProc("ShowWindow").Call(h, 0)
	tick()
	visible, _, _ := isWindowVisible.Call(h)
	if !background.paused || visible != 0 {
		t.Fatal("hybrid capture reopened a hidden call")
	}
}

// Exercise the real GPU readback, Win32 minimize recovery, and switching to a
// different speaker after restoring behind a covering window. Requires DWM.
func TestNativeCaptureAfterMinimize(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	hr, _, _ := combase.NewProc("RoInitialize").Call(1)
	if err := checked("RoInitialize", hr); err != nil {
		t.Skip(err)
	}
	defer combase.NewProc("RoUninitialize").Call()
	h := testWindow(t, 0x9000000E, 0, 380, 520) // WS_POPUP | WS_VISIBLE | SS_BITMAP
	mainWindow = testWindow(t, 0x90CA0000, 0, 540, 350)
	badge = testWindow(t, 0x80000000, 0x080800A0, 1, 1)
	defer func() {
		resetFrames()
		background.leave(false)
		surface.close()
		source = targetWindow{}
		mainWindow = 0
		badge = 0
	}()
	setFrame := func(mask int) {
		f := callFixture(1, mask, false)
		chat, bottom := chatFixture(false)
		offset := 180 * f.size.X * 4
		copy(f.pixels[offset:], chat.pixels[offset:])
		if mask == 2 {
			paintedMessage(f, bottom, true)
		}
		var data unsafe.Pointer
		hdr := bitmapHeader{size: 40, width: 380, height: -520, planes: 1, depth: 32}
		bm, _, err := gdi32.NewProc("CreateDIBSection").Call(0, uintptr(unsafe.Pointer(&hdr)), 0, uintptr(unsafe.Pointer(&data)), 0, 0)
		if bm == 0 {
			t.Fatal(err)
		}
		copy(unsafe.Slice((*byte)(data), len(f.pixels)), f.pixels)
		sendControl(h, 0x0172, 0, bm) // STM_SETIMAGE
		t.Cleanup(func() { gdi32.NewProc("DeleteObject").Call(bm) })
		user32.NewProc("RedrawWindow").Call(h, 0, 0, 0x0101)
	}
	setFrame(1)
	s, err := startCapture(h)
	if err != nil {
		t.Skipf("WGC unavailable on this desktop: %v", err)
	}
	stream = s
	if !s.subscribed {
		t.Fatal("FrameArrived subscription failed")
	}
	// The production window handles this message immediately; intercept it
	// here because the simulated controller uses the system STATIC class.
	var m message
	eventDeadline := time.Now().Add(5 * time.Second)
	for {
		ok, _, _ := user32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), mainWindow, wmFrameReady, wmFrameReady, 1)
		if ok != 0 {
			break
		}
		if time.Now().After(eventDeadline) {
			t.Fatal("no FrameArrived notification delivered")
		}
		time.Sleep(5 * time.Millisecond)
	}
	frameQueued.Store(false)
	source = identity(h)
	anchor = image.Pt(82, 83)
	referenceAnchor = anchor
	referenceSize = s.size
	referenceDPI = 96
	captureDPI = 96
	prefs = preferences{Percent: 100}
	lastFrame = time.Now()
	spinDesktop(t, func() bool { tick(); return len(displayed) == 2 && !displayed[0].idle && displayed[1].idle })
	testWindow(t, 0x90000000, 0, 410, 550) // another app covers the selected call
	user32.NewProc("ShowWindow").Call(mainWindow, 6)
	user32.NewProc("ShowWindow").Call(h, 6)
	tick()
	if !background.active {
		t.Fatal("minimize detached the call")
	}
	spinDesktop(t, func() bool { tick(); return stream != nil && gotFrame })
	setFrame(2)
	spinDesktop(t, func() bool {
		tick()
		return len(displayed) == 2 && displayed[0].idle && !displayed[1].idle && len(messages) == 1
	})
	// Telegram may also hide its call panel. The same HWND must produce
	// fresh frames while the controller remains minimized.
	user32.NewProc("ShowWindow").Call(h, 0)
	tick()
	spinDesktop(t, func() bool {
		tick()
		v, _, _ := isWindowVisible.Call(h)
		return background.hidden && v != 0 && stream != nil && gotFrame
	})
	if iconic, _, _ := user32.NewProc("IsIconic").Call(mainWindow); iconic == 0 {
		t.Fatal("capture restored the overlay settings")
	}
	setFrame(1)
	spinDesktop(t, func() bool {
		tick()
		return len(displayed) == 2 && !displayed[0].idle && displayed[1].idle && len(messages) == 0
	})
	background.leave(true)
	spinDesktop(t, func() bool {
		var r rect
		getWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
		visible, _, _ := isWindowVisible.Call(h)
		return r.left == 50 && r.top == 50 && visible != 0
	})

}
