package main

import (
	"sync/atomic"
	"syscall"
	"unsafe"
)

const wmFrameReady = 0x8000 + 91

var frameWindow atomic.Uintptr
var frameQueued atomic.Bool
var postFrame = user32.NewProc("PostMessageW")

// Static WinRT delegate. Callbacks on the frame pool's worker thread only
// enqueue a coalesced message; all D3D reads and drawing stay on the UI thread.
var arrivalVtable = [4]uintptr{
	syscall.NewCallback(arrivalQuery),
	syscall.NewCallback(func(this uintptr) uintptr { return 2 }),
	syscall.NewCallback(func(this uintptr) uintptr { return 1 }),
	syscall.NewCallback(func(this, sender, args uintptr) uintptr {
		if h := frameWindow.Load(); h != 0 && frameQueued.CompareAndSwap(false, true) {
			if ok, _, _ := postFrame.Call(h, wmFrameReady, 0, 0); ok == 0 {
				frameQueued.Store(false)
			}
		}
		return 0
	}),
}
var arrivalObject = struct{ vt *[4]uintptr }{&arrivalVtable}
var arrivalIDs = []*guid{
	iid("00000000-0000-0000-C000-000000000046"), // IUnknown
	iid("94EA2B94-E9CC-49E0-C0FF-EE64CA8F5B90"), // IAgileObject
	iid("22b13f8b-3f9e-5df5-b4cf-2e7e027db43f"),
}

func arrivalQuery(this uintptr, id *guid, out *uintptr) uintptr {
	if out == nil || id == nil {
		return 0x80004003
	}
	*out = 0
	for _, supported := range arrivalIDs {
		if *id == *supported {
			*out = this
			return 0
		}
	}
	return 0x80004002
}
func (c *capture) subscribe() {
	if mainWindow == 0 {
		return
	}
	frameWindow.Store(mainWindow)
	r := c.pool.call(8, uintptr(unsafe.Pointer(&arrivalObject)), uintptr(unsafe.Pointer(&c.arrivalToken)))
	c.subscribed = int32(r) >= 0
}
