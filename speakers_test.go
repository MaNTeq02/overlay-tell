package main

import (
	"image"
	"image/color"
	"testing"
)

// Recreate the compact call geometry including a separate green volume icon,
// percentage line, profile photos and the call controls under the list.
func callFixture(d, mask int, rtl bool) callFrame {
	size := image.Pt(380*d, 520*d)
	f := callFrame{pixels: make([]byte, size.X*size.Y*4), size: size}
	bg := color.NRGBA{44, 50, 59, 255}
	gray := color.NRGBA{145, 152, 162, 255}
	active := color.NRGBA{134, 239, 144, 255}
	for i := 0; i < len(f.pixels); i += 4 {
		f.pixels[i], f.pixels[i+1], f.pixels[i+2] = bg.B, bg.G, bg.R
	}
	dot := func(x, y int, c color.NRGBA) {
		if rtl {
			x = 379 - x
		}
		for yy := y * d; yy < (y+1)*d; yy++ {
			for xx := x * d; xx < (x+1)*d; xx++ {
				i := (yy*size.X + xx) * 4
				f.pixels[i], f.pixels[i+1], f.pixels[i+2] = c.B, c.G, c.R
			}
		}
	}
	for i, cy := range []int{83, 135} {
		mic := gray
		if mask&(1<<i) != 0 {
			mic = active
		}
		for y := -19; y <= 19; y++ {
			for x := -19; x <= 19; x++ {
				if x*x+y*y < 400 {
					dot(47+x, cy+y, color.NRGBA{199, 72, uint8(60 + i*96), 255})
				}
			}
		}
		for y := -8; y <= 2; y++ {
			dot(335, cy+y, mic)
			dot(339, cy+y, mic)
		}
		for x := 335; x <= 339; x++ {
			dot(x, cy-8, mic)
			dot(x, cy+2, mic)
		}
		for y := 0; y <= 4; y++ {
			dot(331, cy+y, mic)
			dot(343, cy+y, mic)
		}
		for x := 331; x <= 343; x++ {
			dot(x, cy+5, mic)
		}
		for y := 6; y <= 9; y++ {
			dot(337, cy+y, mic)
		}
		for x := 81; x < 107+i*83; x += 3 {
			for y := cy - 15; y <= cy-6; y++ {
				dot(x, y, color.NRGBA{248, 248, 249, 255})
			}
		}
		for x := 80; x < 176; x += 2 {
			for y := cy + 6; y < cy+14; y++ {
				dot(x, y, mic)
			}
		}
	}
	for x := 315; x < 356; x++ {
		for y := 380; y < 422; y++ {
			dot(x, y, active)
		}
	}
	return f
}

func TestSpeakingChanges(t *testing.T) {
	for _, d := range []int{1, 2} {
		for _, rtl := range []bool{false, true} {
			for _, mask := range []int{0, 2, 3, 1, 0} {
				f := callFixture(d, mask, rtl)
				for _, x := range []int{47, 83, 337} {
					a := image.Pt(x*d, 83*d)
					if rtl {
						a.X = (379 - x) * d
					}
					ps := f.speakers(a, 96*d)
					j := 0
					for i, cy := range []int{83, 135} {
						if mask&(1<<i) == 0 {
							continue
						}
						nx, ax := 81, 47
						if rtl {
							nx, ax = 379-nx, 379-ax
						}
						if j >= len(ps) || !image.Pt(nx*d, (cy-9)*d).In(ps[j].name) || !image.Pt(ax*d, cy*d).In(ps[j].avatar) {
							t.Fatalf("scale %d RTL %t mask %d pointer %v: %v", d, rtl, mask, a, ps)
						}
						if ps[j].name.Max.Y > cy*d {
							t.Fatal("status line inside name", ps[j])
						}
						j++
					}
					if len(ps) != j {
						t.Fatal("extra speaker", ps)
					}
				}
			}
		}
	}
}

func TestTransparentNameplates(t *testing.T) {
	f := callFixture(1, 3, false)
	ps := f.speakers(image.Pt(82, 83), 96)
	img := badgeImage(f, ps, 96, 400, 200, false)
	if img == nil || img.Bounds().Dy() != 89 {
		t.Fatal("two rows did not render")
	}
	if img.RGBAAt(0, 0).A != 0 || img.RGBAAt(0, 45).A != 0 {
		t.Fatal("corners/gaps must be transparent")
	}
	if img.RGBAAt(12, 21).A != 0 {
		t.Fatal("short nameplate must not fill long row")
	}
	for i := range ps {
		c := img.RGBAAt(img.Bounds().Dx()-21, 21+i*47)
		if c.R != 199 || c.G != 72 || c.B != uint8(60+i*96) {
			t.Fatal("wrong portrait", i, c)
		}
	}
	white := 0
	for y := 0; y < 42; y++ {
		for x := 0; x < img.Bounds().Dx()-42; x++ {
			c := img.RGBAAt(x, y)
			if c.R > 225 && c.G > 225 && c.B > 225 {
				white++
			}
		}
	}
	if white < 12 {
		t.Fatal("speaker name not visible")
	}
	leftImage := badgeImage(f, ps, 96, 400, 200, true)
	for i := range ps {
		c := leftImage.RGBAAt(21, 21+i*47)
		if c.R != 199 || c.G != 72 || c.B != uint8(60+i*96) {
			t.Fatal("the left-aligned card did not move its portrait", i, c)
		}
	}
	if badgeImage(f, nil, 96, 400, 200, false) != nil {
		t.Fatal("unexpected output while silent")
	}
	small := badgeImage(f, ps, 96, 100, 50, false)
	if small == nil || small.Bounds().Dx() > 100 || small.Bounds().Dy() > 50 {
		t.Fatal("monitor clamp")
	}
}
