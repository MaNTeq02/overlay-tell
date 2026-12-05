package main

import (
	"image"
	"unsafe"
)

const hybridRosterID = 129
const hybridPickHotkey = 4
const hybridRosterLabel = "حالت ترکیبی (فهرست API + تشخیص صحبت)"

var hybridButton uintptr
var hybridBridge *voiceBridge
var hybridEpoch uint64

func publishVoice(frame callFrame, rows []participant) {
	if hybridBridge == nil {
		return
	}
	verified := frame.rowsForSnapshot(rows, detector.column)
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
	frame := callFrame{stream.pixels, stream.size}
	for _, row := range frame.rowsForSnapshot(displayed, detector.column) {
		if pt.Y >= row.avatar.Min.Y && pt.Y < row.avatar.Max.Y && (pt.In(row.avatar) || pt.In(row.name.Inset(-5))) {
			hybridBridge.pick(voiceSignature(frame, row))
			return
		}
	}
}
