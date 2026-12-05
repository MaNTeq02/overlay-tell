package main

import (
	"image"
	"image/color"
	"testing"
	"time"
)

func TestCenteredRosterInWideCall(t *testing.T) {
	for _, scale := range []int{1, 2} {
		for _, rtl := range []bool{false, true} {
			const w, h = 960, 744
			f := callFrame{pixels: make([]byte, w*h*scale*scale*4), size: image.Pt(w*scale, h*scale)}
			rect := func(l, t, r, b int) image.Rectangle { return image.Rect(l*scale, t*scale, r*scale, b*scale) }
			bg := color.NRGBA{44, 50, 59, 255}
			fillFrame(f, rect(0, 0, w, h), color.NRGBA{25, 32, 38, 255})
			fillFrame(f, rect(240, 51, 720, 416), bg)
			quiet, talking := callFixture(scale, 0, rtl), callFixture(scale, 1, rtl)
			for i := range 6 {
				src := quiet
				if i == 1 {
					src = talking
				}
				cy := 83 + i*52
				// Widen the gap between text and mic by 132px.
				left, right := rect(16, 60, 220, 105), rect(307, 60, 364, 105)
				if rtl {
					left, right = rect(16, 60, 73, 105), rect(161, 60, 364, 105)
				}
				for _, section := range []struct {
					source image.Rectangle
					dx     int
				}{{left, 224}, {right, 356}} {
					copyFrame(f, src, section.source, image.Pt(section.source.Min.X+section.dx*scale, (cy-23)*scale))
				}
			}
			if rtl {
				for _, x := range []int{330, 405, 480, 555, 630} {
					circle(f, x*scale, 665*scale, 22*scale, color.NRGBA{35, 70, 95, 255})
				}
			} else {
				circle(f, 630*scale, 665*scale, 22*scale, color.NRGBA{132, 60, 67, 255})
			}
			var detector voiceDetector
			anchor := image.Pt(305*scale, 83*scale)
			if rtl {
				anchor.X = (w - 305) * scale
			}
			rows := detector.members(f, anchor, 96*scale, time.Now())
			if len(rows) != 6 || rows[1].idle {
				t.Fatalf("scale %d RTL %t: wrong wide roster %+v", scale, rtl, rows)
			}
			for i, row := range rows {
				if row.idle != (i != 1) || !row.avatar.In(rect(240, 51, 720, 416)) {
					t.Fatalf("bad row %d: %+v", i, row)
				}
			}
			if verified := detector.snapshotRows(f, rows); len(verified) != 6 || verified[0].avatar != rows[0].avatar {
				t.Fatalf("wrong verified hybrid rows: %+v", verified)
			}
			if normal := detector.members(quiet, image.Pt(83*scale, 83*scale), 96*scale, time.Now()); len(normal) != 2 || !detector.centered.Empty() {
				t.Fatal("resizing back to compact lost the roster", normal)
			}
		}
	}
}
