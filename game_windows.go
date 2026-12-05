package main

import (
	"image"
	"syscall"
	"time"
	"unsafe"
)

const wmGameChanged = wmFrameReady + 1
const placementInterval = 200 * time.Millisecond

var (
	monitorFromWindow = user32.NewProc("MonitorFromWindow")
	getMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	getMonitorDPI     = syscall.NewLazyDLL("shcore.dll").NewProc("GetDpiForMonitor")
	getWindow         = user32.NewProc("GetWindow")
	getWindowRect     = user32.NewProc("GetWindowRect")
	isWindowVisible   = user32.NewProc("IsWindowVisible")
	gameView          overlayView
)

type screenTarget struct {
	active uintptr
	area   image.Rectangle
	dpi    int
}

func screenFor(active uintptr) (screenTarget, bool) {
	if active == 0 {
		return screenTarget{}, false
	}
	monitor, _, _ := monitorFromWindow.Call(active, 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return screenTarget{}, false
	}
	area := info.work
	var r rect
	ok, _, _ := getWindowRect.Call(active, uintptr(unsafe.Pointer(&r)))
	if ok != 0 && r.left <= info.bounds.left && r.top <= info.bounds.top && r.right >= info.bounds.right && r.bottom >= info.bounds.bottom {
		area = info.bounds
	}
	// A DPI-unaware game may report 96 even on a scaled monitor.
	var dx, dy uint32
	if hr, _, _ := getMonitorDPI.Call(monitor, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); int32(hr) < 0 || dx == 0 {
		d, _, _ := user32.NewProc("GetDpiForWindow").Call(active)
		dx = uint32(d)
	}
	return screenTarget{active, image.Rect(int(area.left), int(area.top), int(area.right), int(area.bottom)), max(96, int(dx))}, true
}

type overlayView struct {
	screen    screenTarget
	renderer  badgeCompositor
	nextCheck time.Time
	retry     bool
}

// Out-of-context WinEvents arrive on the UI thread's message loop. The
// callback only posts a message so it never changes another window's focus.
func watchForeground() uintptr {
	hook, _, _ := user32.NewProc("SetWinEventHook").Call(3, 3, 0, foregroundCallback, 0, 0, 0)
	return hook
}

var foregroundCallback = syscall.NewCallback(func(hook, event, hwnd, object, child, thread, when uintptr) uintptr {
	if mainWindow != 0 && hwnd != badge {
		postFrame.Call(mainWindow, wmGameChanged, 0, 0)
	}
	return 0
})

// A borderless game can bring its topmost window above existing overlays
// again while the foreground HWND stays the same.
func gameAboveBadge(active uintptr) bool {
	if active == 0 || active == badge {
		return false
	}
	style, _, _ := user32.NewProc("GetWindowLongW").Call(active, ^uintptr(19))
	if style&8 == 0 {
		return false
	}
	w, _, _ := getWindow.Call(badge, 3) // GW_HWNDPREV
	for i := 0; i < 256 && w != 0; i++ {
		if w == active {
			return true
		}
		w, _, _ = getWindow.Call(w, 3)
	}
	return false
}

func updateGameView(now time.Time, force bool) {
	if stream == nil || !gotFrame || len(displayed)+len(messages)+len(snapshot.members) == 0 {
		return
	}
	if !force && now.Before(gameView.nextCheck) {
		return
	}
	gameView.nextCheck = now.Add(placementInterval)
	active, _, _ := getForeground.Call()
	screen, ok := screenFor(active)
	if !ok {
		return
	} // Windows may have no foreground window mid-transition.
	changed := gameView.screen != screen
	gameView.screen = screen
	if changed || gameView.retry {
		gameView.retry = true
		redrawLast()
	} else if visible, _, _ := isWindowVisible.Call(badge); force || visible == 0 || gameAboveBadge(active) {
		gameView.retry = !positionBadge()
	}
}

func positionBadge() bool {
	if surface.size.X == 0 {
		return false
	}
	target := gameView.screen
	pos := prefs.origin(target.area, surface.size.X, 16*target.dpi/96)
	// HWND_TOPMOST | SWP_NOACTIVATE | SWP_NOSIZE | SWP_SHOWWINDOW.
	ok, _, _ := setWindowPos.Call(badge, ^uintptr(0), uintptr(pos.X), uintptr(pos.Y), 0, 0, 0x0051)
	return ok != 0
}
