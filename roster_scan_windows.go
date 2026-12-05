package main

import (
	"fmt"
	"slices"
	"time"
	"unsafe"
)

const (
	scanRosterID     = 126
	nextRosterID     = 127
	nextRosterHotkey = 3
)

var snapshot rosterSnapshot
var scanRosterButton uintptr

func startRosterScan() {
	if snapshot.scanner.phase != 0 {
		finishRosterScan(false)
		return
	}
	if !sourceValid() || stream == nil || !gotFrame || len(displayed) == 0 {
		status("اول پنجرهٔ تماس و فهرست اعضا را انتخاب کن.")
		return
	}
	// Qt dispatches wheel events using the window under those screen
	// coordinates. Bring the call forward for this explicitly started scan.
	if background.active {
		background.leave(true)
	}
	user32.NewProc("SetForegroundWindow").Call(source.handle)
	now := time.Now()
	snapshot.scanner = rosterScan{phase: 1, until: now.Add(rosterObservationTimeout), next: now.Add(400 * time.Millisecond)}
	setText(scanRosterButton, "توقف خواندن فهرست")
	rosterStatus()
}

func finishRosterScan(complete bool) {
	if complete {
		snapshot.members = snapshot.scanner.found
	} else {
		for _, member := range snapshot.scanner.found {
			if !slices.ContainsFunc(snapshot.members, func(previous savedMember) bool { return member.key.similar(previous.key) }) {
				snapshot.members = append(snapshot.members, member)
			}
		}
		if stream != nil && gotFrame {
			snapshot.members = collectMembers(snapshot.members, callFrame{stream.pixels, stream.size}, displayed)
		}
	}
	snapshot.complete = complete
	snapshot.offset = 0
	snapshot.scanner = rosterScan{}
	setText(scanRosterButton, "خواندن همهٔ اعضا")
	redrawLast()
	if complete && len(snapshot.members) > 0 {
		rosterStatus()
	} else {
		status(fmt.Sprintf("پیمایش کامل نشد. اعضای خوانده‌شده: %d", len(snapshot.members)))
	}
}

func nextRosterPage() {
	if len(snapshot.members) == 0 || snapshot.pageSize == 0 {
		return
	}
	snapshot.offset += snapshot.pageSize
	if snapshot.offset >= len(snapshot.members) {
		snapshot.offset = 0
	}
	redrawLast()
	rosterStatus()
}

func tickRosterScan(now time.Time) {
	if snapshot.scanner.phase == 0 || stream == nil || !gotFrame {
		return
	}
	wheel, done := snapshot.scanner.advance(now, callFrame{stream.pixels, stream.size}, displayed)
	if done {
		finishRosterScan(snapshot.scanner.phase == 4 && snapshot.scanner.movedDown)
		return
	}
	if wheel == 0 {
		return
	}
	if !postRosterWheel(wheel) {
		finishRosterScan(false)
	}
}

// Send the wheel directly to the selected call HWND over a verified member
// row, without moving the pointer or scrolling the active game.
func postRosterWheel(delta int16) bool {
	if !sourceValid() || len(displayed) == 0 {
		return false
	}
	var r rect
	hr, _, _ := dwmBounds.Call(source.handle, 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r))
	if int32(hr) < 0 {
		if ok, _, _ := getWindowRect.Call(source.handle, uintptr(unsafe.Pointer(&r))); ok == 0 {
			return false
		}
	}
	p := displayed[len(displayed)/2]
	x := r.left + int32((p.avatar.Min.X+p.avatar.Max.X)/2)*(r.right-r.left)/int32(stream.size.X)
	y := r.top + int32(p.centerY)*(r.bottom-r.top)/int32(stream.size.Y)
	packed := uintptr(uint32(x)) | uintptr(uint32(y))<<32
	under, _, _ := user32.NewProc("WindowFromPoint").Call(packed)
	root, _, _ := user32.NewProc("GetAncestor").Call(under, 2)
	return postRosterWheelMessage(source.handle, root, delta, x, y)
}

func postRosterWheelMessage(sourceHWND, targetRoot uintptr, delta int16, x, y int32) bool {
	if sourceHWND == 0 || targetRoot != sourceHWND {
		return false
	}
	l := uintptr(uint16(x)) | uintptr(uint16(y))<<16
	ok, _, _ := postFrame.Call(sourceHWND, 0x020A, uintptr(uint16(delta))<<16, l) // WM_MOUSEWHEEL
	return ok != 0
}
