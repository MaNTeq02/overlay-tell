package main

import (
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
