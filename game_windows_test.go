package main

import (
	"image"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A real windowed DXGI flip-model swap chain covering the entire monitor.
// WARP also runs on Windows CI hosts without a physical graphics adapter.
type testSwapChainDesc struct {
	width, height, rateNumerator, rateDenominator, format, scanline, scaling uint32
	samples, quality, usage, count                                           uint32
	window                                                                   uintptr
	windowed, effect, flags                                                  uint32
}

func gameSwapChain(t *testing.T, hwnd uintptr, area image.Rectangle) func() {
	t.Helper()
	desc := testSwapChainDesc{width: uint32(area.Dx()), height: uint32(area.Dy()), format: 28, samples: 1, usage: 0x20, count: 2, window: hwnd, windowed: 1, effect: 4}
	var chain, device, ctx, buffer, target *com
	create := syscall.NewLazyDLL("d3d11.dll").NewProc("D3D11CreateDeviceAndSwapChain")
	hr, _, _ := create.Call(0, 5, 0, 0, 0, 0, 7, uintptr(unsafe.Pointer(&desc)), uintptr(unsafe.Pointer(&chain)), uintptr(unsafe.Pointer(&device)), 0, uintptr(unsafe.Pointer(&ctx)))
	if err := checked("D3D11CreateDeviceAndSwapChain", hr); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { target.release(); buffer.release(); ctx.release(); device.release(); chain.release() })
	if err := checked("GetBuffer", chain.call(9, 0, uintptr(unsafe.Pointer(iid("6F15AAF2-D208-4E89-9AB4-489535D34F9C"))), uintptr(unsafe.Pointer(&buffer)))); err != nil {
		t.Fatal(err)
	}
	if err := checked("CreateRenderTargetView", device.call(9, uintptr(unsafe.Pointer(buffer)), 0, uintptr(unsafe.Pointer(&target)))); err != nil {
		t.Fatal(err)
	}
	return func() {
		clear := [4]float32{0.06, 0.12, 0.32, 1}
		ctx.call(50, uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(&clear[0])))
		if err := checked("Present", chain.call(8, 1, 0)); err != nil {
			t.Fatal(err)
		}
	}
}

func gameTestWindow(t *testing.T, class string, proc, ex uintptr) uintptr {
	t.Helper()
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	name := utf16(class)
	wc := windowClass{proc: proc, instance: instance, name: name}
	ok, _, err := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	if ok == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(name)), instance) })
	h, _, err := createWindow.Call(ex, uintptr(unsafe.Pointer(name)), 0, 0x80000000, 50, 50, 380, 520, 0, 0, instance, 0)
	if h == 0 {
		t.Fatal(err)
	}
	t.Cleanup(func() { user32.NewProc("DestroyWindow").Call(h) })
	return h
}

var testBadgeProc = syscall.NewCallback(badgeProc)

func TestNativeBorderlessGame(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	controller := testWindow(t, 0x90CA0000, 0, 380, 520)
	game := gameTestWindow(t, "OverlayTestDirect3D", defWindowProc.Addr(), 0)
	mainWindow = controller
	badge = gameTestWindow(t, "OverlayTestLayeredHUD", testBadgeProc, 0x080800A0)
	// Dispatch the actual app foreground-event path, with no capture ticks or
	// new source frames during game launch and Alt+Tab.
	old, _, _ := user32.NewProc("SetWindowLongPtrW").Call(controller, ^uintptr(3), testGameProc)
	if old == 0 {
		t.Fatal("could not subclass controller")
	}
	hook := watchForeground()
	if hook == 0 {
		t.Fatal("could not register foreground event")
	}
	defer func() {
		user32.NewProc("UnhookWinEvent").Call(hook)
		user32.NewProc("SetWindowLongPtrW").Call(controller, ^uintptr(3), old)
		resetFrames()
		surface.close()
		source = targetWindow{}
		mainWindow = 0
		badge = 0
	}()
	f := callFixture(1, 1, false)
	source = identity(controller)
	stream = &capture{size: f.size, pixels: f.pixels}
	gotFrame = true
	prefs = preferences{Percent: 100}
	layoutUnit = 1
	displayed = detector.members(f, image.Pt(82, 83), 96, time.Now())
	if len(displayed) != 2 {
		t.Fatal("missing roster")
	}
	user32.NewProc("SetForegroundWindow").Call(controller)
	if !showBadge(f, displayed) {
		t.Fatal("initial overlay")
	}

	var mi monitorInfo
	mi.size = uint32(unsafe.Sizeof(mi))
	monitor, _, _ := monitorFromWindow.Call(game, 2)
	ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&mi)))
	if ok == 0 {
		t.Fatal("monitor unavailable")
	}
	area := image.Rect(int(mi.bounds.left), int(mi.bounds.top), int(mi.bounds.right), int(mi.bounds.bottom))
	setWindowPos.Call(game, ^uintptr(0), uintptr(area.Min.X), uintptr(area.Min.Y), uintptr(area.Dx()), uintptr(area.Dy()), 0x0040)
	user32.NewProc("SetForegroundWindow").Call(game)
	present := gameSwapChain(t, game, area)
	present()
	spinDesktop(t, func() bool {
		return gameView.screen.active == game && gameView.screen.area == area && !gameAboveBadge(game)
	})
	// Hit testing on a fully opaque avatar must still reach the game.
	var r rect
	getWindowRect.Call(badge, uintptr(unsafe.Pointer(&r)))
	x, y := r.right-int32(21*gameView.screen.dpi/96), r.top+int32(21*gameView.screen.dpi/96)
	hit, _, _ := user32.NewProc("WindowFromPoint").Call(uintptr(uint32(x)) | uintptr(uint32(y))<<32)
	fg, _, _ := getForeground.Call()
	if hit != game || fg != game {
		t.Fatalf("game hit test at (%d,%d): hit=%x foreground=%x game=%x badge=%x controller=%x bounds=%v", x, y, hit, fg, game, badge, controller, r)
	}
	// Verify composited pixels as well as the window order. The underlying
	// Direct3D surface is dark blue and the simulated first avatar is red.
	present()
	syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmFlush").Call()
	screen, _, _ := user32.NewProc("GetDC").Call(0)
	defer user32.NewProc("ReleaseDC").Call(0, screen)
	dc, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(screen)
	defer gdi32.NewProc("DeleteDC").Call(dc)
	bm, _, _ := gdi32.NewProc("CreateCompatibleBitmap").Call(screen, 1, 1)
	defer gdi32.NewProc("DeleteObject").Call(bm)
	obj, _, _ := gdi32.NewProc("SelectObject").Call(dc, bm)
	defer gdi32.NewProc("SelectObject").Call(dc, obj)
	spinDesktop(t, func() bool {
		ok, _, _ := gdi32.NewProc("BitBlt").Call(dc, 0, 0, 1, 1, screen, uintptr(x), uintptr(y), 0x40cc0020)
		c, _, _ := gdi32.NewProc("GetPixel").Call(dc, 0, 0)
		return ok != 0 && c != 0xffffffff && int(c&255) > int((c>>16)&255)+60
	})
	// A game may re-assert topmost even without a new foreground event.
	setWindowPos.Call(game, ^uintptr(0), 0, 0, 0, 0, 0x0013)
	if !gameAboveBadge(game) {
		t.Fatal("test did not cover the badge")
	}
	updateGameView(time.Now().Add(placementInterval), false)
	if gameAboveBadge(game) {
		t.Fatal("overlay stayed behind game")
	}
	setWindowPos.Call(game, ^uintptr(1), 0, 0, 0, 0, 0x0013)
	user32.NewProc("SetForegroundWindow").Call(controller)
	spinDesktop(t, func() bool { return gameView.screen.active == controller })
}

var testGameProc = syscall.NewCallback(func(hwnd, msg, w, l uintptr) uintptr {
	if msg == wmGameChanged {
		return windowProc(hwnd, msg, w, l)
	}
	r, _, _ := defWindowProc.Call(hwnd, msg, w, l)
	return r
})
