package main

import (
	"image"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNativeSettingsControls(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	root := t.TempDir()
	t.Setenv("APPDATA", root)
	h := testWindow(t, 0x80CA0000, 0, 540, 350)
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	addSettings(h, instance)
	if positionBox == 0 || sizeSlider == 0 {
		t.Fatal("position or scale control missing")
	}
	sendControl(positionBox, 0x14e, 1, 0)  // CB_SETCURSEL
	sendControl(sizeSlider, 0x405, 1, 175) // TBM_SETPOS
	windowProc(h, 0x0114, 0, sizeSlider)
	saveSettings()
	want := preferences{Left: true, Percent: 175}
	path := filepath.Join(root, "TelegramSpeakerOverlay", "settings.json")
	if got := readPreferences(path); got != want {
		t.Fatalf("saved %#v, want %#v", got, want)
	}
}

func TestSettingsThemePaintsNativeButton(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := testWindow(t, settingsStyle, 0, settingsWidth, settingsHeight)
	theme := createSettingsTheme(h)
	theme.dark = true
	mainTheme = theme
	defer func() {
		mainTheme = nil
		theme.close()
	}()
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	button := addControl(h, instance, "BUTTON", hybridRosterLabel, 0x10000, 32, 110, 472, 34, hybridRosterID)
	style, _, _ := user32.NewProc("GetWindowLongW").Call(button, ^uintptr(15)) // GWL_STYLE
	if button == 0 || style&0xf != 0xb {
		t.Fatal("the primary action is missing its native owner-drawn button")
	}

	work := rect{0, 0, 1920, 720}
	if dpi := settingsDensity(144, work); dpi >= 144 || logicalPixels(settingsHeight, dpi) >= work.bottom {
		t.Fatalf("the settings panel would not fit a short high-DPI screen at %d DPI", dpi)
	}

	var target layeredBitmap
	defer target.close()
	if !target.resize(image.Pt(260, 48)) {
		t.Fatal("could not create device context for the settings paint test")
	}
	item := drawItem{controlType: 4, controlID: hybridRosterID, item: button,
		dc: target.dc, bounds: rect{0, 0, 260, 48}}
	getPixel := gdi32.NewProc("GetPixel")
	theme.drawButton(&item)
	if color, _, _ := getPixel.Call(item.dc, 9, 24); color != primaryColor {
		t.Fatalf("primary button background = %#x", color)
	}
	item.state = 4 // ODS_DISABLED
	theme.drawButton(&item)
	if color, _, _ := getPixel.Call(item.dc, 9, 24); color != panelColor {
		t.Fatalf("disabled button background = %#x", color)
	}
}
