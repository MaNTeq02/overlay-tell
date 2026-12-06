package main

import (
	"image"
	"runtime"
	"testing"
	"unsafe"
)

func TestCaptureBoundsUseMatchingOuterRect(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := testWindow(t, 0x90CA0000, 0, 380, 520)
	var outer rect
	getWindowRect.Call(h, uintptr(unsafe.Pointer(&outer)))
	size := image.Pt(int(outer.right-outer.left), int(outer.bottom-outer.top))
	bounds, ok := captureWindowBounds(h, size)
	if !ok || bounds != outer {
		t.Fatalf("capture bounds=%+v valid=%v, expected %+v", bounds, ok, outer)
	}
}

func TestHybridKeepsPreviouslySelectedCall(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	h := testWindow(t, 0x80000000, 0, 380, 520)
	oldSource, oldStream, oldDisplay, oldDetector := source, stream, displayed, detector
	oldHaveFrame, oldBridge, oldStatus := gotFrame, hybridBridge, stateText
	oldSnapshot := snapshot
	defer func() {
		source, stream, displayed, detector = oldSource, oldStream, oldDisplay, oldDetector
		gotFrame, hybridBridge, stateText = oldHaveFrame, oldBridge, oldStatus
		snapshot = oldSnapshot
	}()
	frame := callFixture(1, 0, false)
	source = identity(h)
	capture := &capture{size: frame.size, pixels: frame.pixels}
	stream, gotFrame, displayed, detector = capture, true, nil, voiceDetector{}
	bridge := &voiceBridge{queue: make(chan voiceFrame, 1)}
	activateHybrid(bridge)
	if hybridBridge != bridge || source.handle != h || stream != capture || !gotFrame {
		t.Fatal("opening hybrid settings stopped the already selected call")
	}
}
