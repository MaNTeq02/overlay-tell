package main

import (
	"math"
	"unsafe"
)

const emojiID = 124
const emojiHotkey = 2

func openEmojiPicker() {
	if !sourceValid() {
		status("اول پنجرهٔ تماس را انتخاب کن.")
		return
	}
	status("در پنجرهٔ تماس، Message را بزن و ایموجی را انتخاب کن.")
	if background.active {
		background.leave(true)
	}
	user32.NewProc("ShowWindowAsync").Call(source.handle, 4)
	user32.NewProc("SetForegroundWindow").Call(source.handle)
	if stream == nil || len(stream.pixels) == 0 {
		return
	}
	f := callFrame{pixels: stream.pixels, size: stream.size}
	unit := float64(captureDPI) / 96
	if detector.column.unit > 0 {
		unit = detector.column.unit
	}
	controls, ok := f.controls(unit)
	if !ok {
		return
	}
	// The Message field is already open if the toolbar moved up its height.
	if float64(f.size.Y-controls.leave.Max.Y) > 80*unit {
		return
	}
	pos, ok := f.messageButton(controls)
	if !ok {
		return
	}
	var bounds rect
	hr, _, _ := dwmBounds.Call(source.handle, 9, uintptr(unsafe.Pointer(&bounds)), unsafe.Sizeof(bounds))
	if int32(hr) < 0 {
		return
	}
	pt := point{bounds.left + int32(math.Round(float64(pos.X)*float64(bounds.right-bounds.left)/float64(f.size.X))), bounds.top + int32(math.Round(float64(pos.Y)*float64(bounds.bottom-bounds.top)/float64(f.size.Y)))}
	under, _, _ := user32.NewProc("WindowFromPoint").Call(uintptr(uint32(pt.x)) | uintptr(uint32(pt.y))<<32)
	root, _, _ := user32.NewProc("GetAncestor").Call(under, 2)
	fg, _, _ := getForeground.Call()
	if root != source.handle || fg != source.handle {
		return
	}
	user32.NewProc("ScreenToClient").Call(under, uintptr(unsafe.Pointer(&pt)))
	posWord := uintptr(uint16(pt.x)) | uintptr(uint16(pt.y))<<16
	user32.NewProc("PostMessageW").Call(under, 0x0201, 1, posWord)
	user32.NewProc("PostMessageW").Call(under, 0x0202, 0, posWord)
}
