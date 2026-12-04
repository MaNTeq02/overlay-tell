package main

import (
	"image"
	"testing"
)

// Use the compact participant-list geometry, including the green call
// controls below it. A user can speak in either row and both can speak at once.
func TestSpeakingChanges(t *testing.T) {
	for _, d := range []int{1, 2} {
		for _, rtl := range []bool{false, true} {
			size := image.Pt(380*d, 520*d)
			pixels := make([]byte, size.X*size.Y*4)
			dot := func(x, y int, green bool) {
				if rtl {
					x = 379 - x
				}
				for yy := y * d; yy < (y+1)*d; yy++ {
					for xx := x * d; xx < (x+1)*d; xx++ {
						i := (yy*size.X + xx) * 4
						pixels[i], pixels[i+1], pixels[i+2] = 148, 148, 148
						if green {
							pixels[i], pixels[i+1], pixels[i+2] = 143, 239, 133
						}
					}
				}
			}
			for _, mask := range []int{0, 2, 3, 1, 0} {
				for i, cy := range []int{83, 135} {
					active := mask&(1<<i) != 0
					for y := -8; y <= 8; y++ {
						dot(335, cy+y, active)
						dot(339, cy+y, active)
					}
					for x := 80; x < 123; x += 3 {
						dot(x, cy+10, active)
					}
					for y := cy - 15; y < cy+15; y++ {
						dot(43, y, true)
					}
				}
				for y := 380; y < 422; y++ {
					for x := 320; x < 355; x++ {
						dot(x, y, true)
					}
				}
				x := 337
				if rtl {
					x = 379 - x
				}
				rows := speakerRows(pixels, size, image.Pt(x*d, 83*d), 96*d)
				expected := 0
				for i, cy := range []int{83, 135} {
					if mask&(1<<i) == 0 {
						continue
					}
					nameX := 85
					if rtl {
						nameX = 379 - nameX
					}
					if expected >= len(rows) || !image.Pt(nameX*d, (cy-9)*d).In(rows[expected]) {
						t.Fatalf("missing speaker %d for mask %d scale %d rtl %v: %v", i, mask, d, rtl, rows)
					}
					expected++
				}
				if len(rows) != expected {
					t.Fatalf("mask %d: unexpected rows %v", mask, rows)
				}
			}
		}
	}
}
