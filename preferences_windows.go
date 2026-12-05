package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"
)

const (
	sideID          = 111
	sizeID          = 112
	backgroundID    = 113
	gameDisplayHint = "برای بازی، حالت تصویر را روی Borderless Fullscreen یا Windowed بگذار."
)

var (
	positionBox, sizeSlider, sizeText, settingsWarning, backgroundButton uintptr
	prefs                                                                preferences
	settingsPath                                                         string
	saveAfter                                                            time.Time
)

//go:uintptrescapes
func sendControl(hwnd uintptr, msg, w, l uintptr) uintptr {
	r, _, _ := user32.NewProc("SendMessageW").Call(hwnd, msg, w, l)
	return r
}
func addSettings(hwnd, instance uintptr) {
	if root, err := os.UserConfigDir(); err == nil {
		settingsPath = filepath.Join(root, "TelegramSpeakerOverlay", "settings.json")
	}
	prefs = readPreferences(settingsPath)
	addControl(hwnd, instance, "STATIC", "جای کارت", 2, 414, 139, 88, 21, 0)
	positionBox = addControl(hwnd, instance, "COMBOBOX", "", 0x00210003, 238, 135, 162, 100, sideID)
	for _, s := range []string{"بالا سمت راست", "بالا سمت چپ"} {
		sendControl(positionBox, 0x143, 0, uintptr(unsafe.Pointer(utf16(s))))
	}
	var side uintptr
	if prefs.Left {
		side = 1
	}
	sendControl(positionBox, 0x14e, side, 0)
	sizeText = addControl(hwnd, instance, "STATIC", "", 2, 365, 182, 138, 22, 0)
	init := [2]uint32{8, 4} // ICC_BAR_CLASSES
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx").Call(uintptr(unsafe.Pointer(&init[0])))
	sizeSlider = addControl(hwnd, instance, "msctls_trackbar32", "", 0x10001, 25, 176, 327, 38, sizeID)
	sendControl(sizeSlider, 0x406, 1, uintptr(50|200<<16)) // TBM_SETRANGE
	sendControl(sizeSlider, 0x414, 25, 0)
	sendControl(sizeSlider, 0x417, 0, 5)
	sendControl(sizeSlider, 0x405, 1, uintptr(prefs.Percent))
	setText(sizeText, fmt.Sprintf("اندازه  %d%%", prefs.Percent))
	settingsWarning = addControl(hwnd, instance, "STATIC", gameDisplayHint, 2, 12, 303, 490, 24, 0)
}
func changedSettings() {
	prefs.Left = sendControl(positionBox, 0x147, 0, 0) == 1
	prefs.Percent = int(sendControl(sizeSlider, 0x400, 0, 0))
	prefs = prefs.valid()
	setText(sizeText, fmt.Sprintf("اندازه  %d%%", prefs.Percent))
	saveAfter = time.Now().Add(400 * time.Millisecond)
	redrawLast()
}
func saveSettings() {
	if saveAfter.IsZero() {
		return
	}
	saveAfter = time.Time{}
	if err := writePreferences(settingsPath, prefs); err != nil {
		setText(settingsWarning, "تنظیمات اعمال شد؛ ذخیره روی دیسک ممکن نشد.")
	} else {
		setText(settingsWarning, gameDisplayHint)
	}
}
