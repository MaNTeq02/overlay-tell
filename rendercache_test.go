package main

import (
	"image"
	"testing"
	"time"
)

func TestBadgeSnapshotInvalidation(t *testing.T) {
	f, bottom := chatFixture(false)
	r := paintedMessage(f, bottom, true)
	var d voiceDetector
	rows := d.members(f, image.Pt(82, 83), 96, time.Now())
	chat := []image.Rectangle{r}
	if len(rows) != 2 {
		t.Fatal("fixture row count")
	}
	var s badgeSnapshot
	layout := badgeLayout{96, 1200, 600, false, 1}
	changed := func() bool { return s.changed(f, rows, chat, layout) }
	toggle := func(p image.Point) { f.pixels[(p.Y*f.size.X+p.X)*4] ^= 0x7f }
	if !changed() || changed() {
		t.Fatal("first frame or unchanged image")
	}
	toggle(image.Pt(340, 440))
	if changed() {
		t.Fatal("footer caused a badge redraw")
	}
	for _, p := range []image.Point{rows[0].avatar.Min, rows[1].name.Min, r.Min} {
		toggle(p)
		if !changed() {
			t.Fatal("lost updated source pixel", p)
		}
	}
	rows[0].idle = !rows[0].idle
	if !changed() {
		t.Fatal("missed speaker")
	}
	rows = rows[1:]
	if !changed() {
		t.Fatal("missed departure")
	}
	layout.left = true
	if !changed() {
		t.Fatal("missed settings change")
	}
	chat = nil
	if !changed() {
		t.Fatal("stale message")
	}
}

// Measures the CPU work after a 380x520 call frame arrives, before Win32
// uploads it. Both scenarios still process membership and in-call messages.
func BenchmarkGameOverlay(b *testing.B) {
	for _, mode := range []string{"SpeakerChanged", "UnrelatedAnimation"} {
		b.Run(mode, func(b *testing.B) {
			f, bottom := chatFixture(false)
			paintedMessage(f, bottom, true)
			talking := callFixture(1, 1, false)
			copy(talking.pixels[180*380*4:], f.pixels[180*380*4:])
			var d voiceDetector
			var s badgeSnapshot
			layout := badgeLayout{96, 1920, 1080, false, 1}
			var seen []seenSpeaker
			now := time.Now()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				frame := f
				if mode == "SpeakerChanged" && i%2 == 1 {
					frame = talking
				}
				frame.pixels[(480*380+20)*4] ^= 1
				now = now.Add(100 * time.Millisecond)
				rows := d.members(frame, image.Pt(82, 83), 96, now)
				seen = rosterActivity(frame, seen, rows, now)
				ctrl, _ := frame.controls(1)
				chat := frame.messageBubbles(ctrl, rows)
				if s.changed(frame, rows, chat, layout) {
					callOverlayImage(frame, rows, chat, layout.dpi, layout.width, layout.height, layout.left, layout.unit)
				}
			}
		})
	}
}
