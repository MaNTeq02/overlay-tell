//go:build windows

package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user32                   = syscall.NewLazyDLL("user32.dll")
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	gdi32                    = syscall.NewLazyDLL("gdi32.dll")
	createWindow             = user32.NewProc("CreateWindowExW")
	defWindowProc            = user32.NewProc("DefWindowProcW")
	getForeground            = user32.NewProc("GetForegroundWindow")
	getWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	getWindowLong            = user32.NewProc("GetWindowLongW")
	setWindowPos             = user32.NewProc("SetWindowPos")
	setWindowText            = user32.NewProc("SetWindowTextW")
)

const (
	wmDestroy = 0x0002
	wmClose   = 0x0010
	wmCommand = 0x0111
	wmTimer   = 0x0113
	wmHotkey  = 0x0312
	hotkeyID  = 1
	buttonID  = 100
)

type windowClass struct {
	style                              uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
}

type point struct{ x, y int32 }

type message struct {
	window         uintptr
	id             uint32
	wParam, lParam uintptr
	time           uint32
	position       point
	private        uint32
}

type targetWindow struct {
	handle, thread uintptr
	pid            uint32
}

var (
	pinned                    targetWindow
	alreadyTopmost            bool
	lastTelegram              targetWindow
	statusLabel, toggleButton uintptr
	shortcutOK                bool
)

func utf16(s string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(s)
	return value
}

func identity(handle uintptr) targetWindow {
	var pid uint32
	thread, _, _ := getWindowThreadProcessID.Call(handle, uintptr(unsafe.Pointer(&pid)))
	return targetWindow{handle, thread, pid}
}

func telegramWindow(handle uintptr) targetWindow {
	if handle == 0 {
		return targetWindow{}
	}
	target := identity(handle)
	if target.pid == 0 {
		return targetWindow{}
	}
	process, _, _ := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(target.pid))
	if process == 0 {
		return targetWindow{}
	}
	defer kernel32.NewProc("CloseHandle").Call(process)
	var path [32768]uint16
	size := uint32(len(path))
	ok, _, _ := kernel32.NewProc("QueryFullProcessImageNameW").Call(process, 0,
		uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || !strings.EqualFold(filepath.Base(syscall.UTF16ToString(path[:size])), "Telegram.exe") {
		return targetWindow{}
	}
	return target
}

func updateStatus(status string) {
	setWindowText.Call(statusLabel, uintptr(unsafe.Pointer(utf16(status))))
	button := "Pin last Telegram window"
	if pinned.handle != 0 {
		button = "Unpin Telegram window"
	}
	setWindowText.Call(toggleButton, uintptr(unsafe.Pointer(utf16(button))))
}

func isCurrent(target targetWindow) bool {
	return target.handle != 0 && target.thread != 0 && identity(target.handle) == target
}

func setTopmost(handle uintptr, enabled bool) bool {
	order := ^uintptr(0) // HWND_TOPMOST
	if !enabled {
		order = ^uintptr(1) // HWND_NOTOPMOST
	}
	// Keep the window's size, position, and focus.
	const flags = 0x0001 | 0x0002 | 0x0010
	ok, _, _ := setWindowPos.Call(handle, order, 0, 0, 0, 0, flags)
	return ok != 0
}

func unpin() bool {
	if isCurrent(pinned) && !alreadyTopmost && !setTopmost(pinned.handle, false) {
		updateStatus("Windows could not unpin the window. Try again.")
		return false
	}
	pinned = targetWindow{}
	updateStatus("Ready to pin a Telegram window.")
	return true
}

func toggle(target targetWindow) {
	if pinned.handle != 0 {
		unpin()
		return
	}
	if !isCurrent(target) {
		updateStatus("Bring the Telegram call window to the front first.")
		return
	}
	const exStyleIndex = ^uintptr(19) // GWL_EXSTYLE (-20)
	style, _, _ := getWindowLong.Call(target.handle, exStyleIndex)
	alreadyTopmost = style&0x00000008 != 0
	if !alreadyTopmost && !setTopmost(target.handle, true) {
		updateStatus("Windows could not pin the selected window.")
		return
	}
	pinned = target
	updateStatus("Pinned. Use the controls in the Telegram window.")
}

func observeForeground() {
	if pinned.handle != 0 && !isCurrent(pinned) {
		pinned = targetWindow{}
		updateStatus("The pinned Telegram window closed.")
	}
	foreground, _, _ := getForeground.Call()
	if isCurrent(lastTelegram) && lastTelegram.handle == foreground {
		return
	}
	if target := telegramWindow(foreground); target.handle != 0 {
		lastTelegram = target
	}
}

func windowProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmTimer:
		observeForeground()
		return 0
	case wmHotkey:
		if wParam == hotkeyID {
			foreground, _, _ := getForeground.Call()
			toggle(telegramWindow(foreground))
		}
		return 0
	case wmCommand:
		if wParam&0xffff == buttonID {
			toggle(lastTelegram)
		}
		return 0
	case wmClose:
		if unpin() {
			user32.NewProc("DestroyWindow").Call(hwnd)
		}
		return 0
	case wmDestroy:
		user32.NewProc("KillTimer").Call(hwnd, 1)
		if shortcutOK {
			user32.NewProc("UnregisterHotKey").Call(hwnd, hotkeyID)
		}
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, msg, wParam, lParam)
	return result
}

func addControl(parent, instance uintptr, class, title string, style, x, y, width, height, id uintptr) uintptr {
	const childVisible = 0x50000000
	handle, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(title))), childVisible|style,
		x, y, width, height, parent, id, instance, 0)
	font, _, _ := gdi32.NewProc("GetStockObject").Call(17) // DEFAULT_GUI_FONT
	user32.NewProc("SendMessageW").Call(handle, 0x0030, font, 1)
	return handle
}

func fail() {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(utf16("Windows could not open the overlay."))),
		uintptr(unsafe.Pointer(utf16("Telegram Call Overlay"))), 0x10)
}

func main() {
	runtime.LockOSThread()
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	class := utf16("TelegramCallOverlayWindow")
	wc := windowClass{
		proc: syscall.NewCallback(windowProc), instance: instance, cursor: cursor,
		background: 16, name: class, // COLOR_BTNFACE + 1
	}
	registered, _, _ := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	if registered == 0 {
		fail()
		return
	}
	const useDefault = 0x80000000
	const captionSystemMenuMinimize = 0x00CA0000
	hwnd, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(utf16("Telegram Call Overlay"))),
		captionSystemMenuMinimize, useDefault, useDefault, 470, 204, 0, 0, instance, 0)
	if hwnd == 0 {
		fail()
		return
	}
	ok, _, _ := user32.NewProc("RegisterHotKey").Call(hwnd, hotkeyID, 0x4003, 'T')
	shortcutOK = ok != 0
	instructions := "Focus the Telegram call and press Ctrl + Alt + T."
	if !shortcutOK {
		instructions = "Shortcut unavailable. Focus Telegram, then use the button below."
	}
	addControl(hwnd, instance, "STATIC", instructions, 0, 20, 20, 415, 22, 0)
	addControl(hwnd, instance, "STATIC", "The pinned window stays above other apps.", 0, 20, 46, 415, 22, 0)
	toggleButton = addControl(hwnd, instance, "BUTTON", "Pin last Telegram window", 0x00010000,
		20, 77, 228, 34, buttonID)
	statusLabel = addControl(hwnd, instance, "STATIC", "Ready to pin a Telegram window.", 0,
		20, 126, 415, 24, 0)
	observeForeground()
	user32.NewProc("SetTimer").Call(hwnd, 1, 300, 0)
	user32.NewProc("ShowWindow").Call(hwnd, 1)
	var msg message
	for {
		result, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(result) <= 0 {
			unpin()
			return
		}
		handled, _, _ := user32.NewProc("IsDialogMessageW").Call(hwnd, uintptr(unsafe.Pointer(&msg)))
		if handled == 0 {
			user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
			user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}
