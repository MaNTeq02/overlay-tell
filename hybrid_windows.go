package main

import (
	"image"
	"time"
	"unsafe"
)

const hybridRosterID = 129
const wmHybridSelect = wmRosterAPIProgress + 1
const hybridPickHotkey = 4
const hybridRosterLabel = "حالت ترکیبی (فهرست API + تشخیص صحبت)"

var hybridButton uintptr
var hybridBridge *voiceBridge
var hybridEpoch uint64

func activateHybrid(bridge *voiceBridge) {
	hybridBridge = bridge
	snapshot.scanner = rosterScan{}
	setText(scanRosterButton, "خواندن همهٔ اعضا")
	user32.NewProc("EnableWindow").Call(scanRosterButton, 0)
	hideBadge()
	if stream != nil && gotFrame {
		publishVoice(callFrame{pixels: stream.pixels, size: stream.size}, displayed)
	}
	status("همان گروه را در فهرست API و پنجرهٔ تماس تلگرام انتخاب کن.")
}

func chooseHybridCall() {
	if hybridBridge == nil {
		return
	}
	background.leave(true)
	stop("۴ ثانیه فرصت داری ماوس را روی عکس یکی از اعضای تماس بگذاری.")
	deadline = time.Now().Add(4 * time.Second)
}

func publishVoice(frame callFrame, rows []participant) {
	if hybridBridge == nil {
		return
	}
	verified := detector.snapshotRows(frame, rows)
	voice := make([]voiceRow, 0, len(verified))
	for _, row := range verified {
		voice = append(voice, voiceSignature(frame, row))
	}
	hybridBridge.observe(hybridEpoch, voice)
}

func pickHybridMember() {
	if hybridBridge == nil || stream == nil || !gotFrame || !sourceValid() {
		return
	}
	var cursor point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cursor)))
	packed := uintptr(uint32(cursor.x)) | uintptr(uint32(cursor.y))<<32
	under, _, _ := user32.NewProc("WindowFromPoint").Call(packed)
	root, _, _ := user32.NewProc("GetAncestor").Call(under, 2)
	if root != source.handle {
		return
	}
	var bounds rect
	hr, _, _ := dwmBounds.Call(source.handle, 9, uintptr(unsafe.Pointer(&bounds)), unsafe.Sizeof(bounds))
	if int32(hr) < 0 {
		return
	}
	width, height := bounds.right-bounds.left, bounds.bottom-bounds.top
	if width <= 0 || height <= 0 {
		return
	}
	pt := image.Pt(int(cursor.x-bounds.left)*stream.size.X/int(width), int(cursor.y-bounds.top)*stream.size.Y/int(height))
	frame := callFrame{pixels: stream.pixels, size: stream.size}
	for _, row := range detector.snapshotRows(frame, displayed) {
		if pt.Y >= row.avatar.Min.Y && pt.Y < row.avatar.Max.Y && (pt.In(row.avatar) || pt.In(row.name.Inset(-5))) {
			hybridBridge.pick(voiceSignature(frame, row))
			return
		}
	}
}
