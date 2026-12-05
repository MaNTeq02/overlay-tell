package main

import (
	"image"
	"image/color"
	"testing"
	"time"
)

func fillFrame(f callFrame, r image.Rectangle, c color.NRGBA) {
	r = r.Intersect(image.Rectangle{Max: f.size})
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			i := (y*f.size.X + x) * 4
			f.pixels[i], f.pixels[i+1], f.pixels[i+2] = c.B, c.G, c.R
		}
	}
}
func circle(f callFrame, x, y, r int, c color.NRGBA) {
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			if dx*dx+dy*dy <= r*r {
				fillFrame(f, image.Rect(x+dx, y+dy, x+dx+1, y+dy+1), c)
			}
		}
	}
}
func TestLiveRoster(t *testing.T) {
	for _, rtl := range []bool{false, true} {
		var d voiceDetector
		now := time.Now()
		for _, step := range []struct{ count, mask int }{{1, 0}, {2, 0}, {2, 1}, {2, 3}, {2, 2}, {1, 0}} {
			f := callFixture(1, step.mask, rtl)
			if step.count == 1 {
				fillFrame(f, image.Rect(0, 109, 380, 162), color.NRGBA{44, 50, 59, 255})
			}
			rows := d.members(f, image.Pt(82, 83), 96, now)
			if len(rows) != step.count {
				t.Fatalf("expected %d, got %v", step.count, rows)
			}
			for i, p := range rows {
				if p.idle != (step.mask&(1<<i) == 0) {
					t.Fatalf("mask %d: participant %d wrong colour", step.mask, i)
				}
			}
			now = now.Add(150 * time.Millisecond)
		}
	}
}
func chatFixture(open bool) (callFrame, int) {
	f := callFixture(1, 0, false)
	cy := 440
	bg := color.NRGBA{25, 32, 38, 255}
	fillFrame(f, image.Rect(0, 180, 380, 520), bg)
	if open {
		cy -= 42
	}
	circle(f, 340, cy, 22, color.NRGBA{132, 60, 67, 255})
	circle(f, 265, cy, 22, color.NRGBA{31, 100, 150, 255})
	if open {
		for i := 0; i < 5; i++ {
			circle(f, 120+i*29, cy+4, 8, color.NRGBA{250, 160, 20, 255})
		}
		fillFrame(f, image.Rect(17, 456, 364, 498), color.NRGBA{44, 50, 59, 255})
		fillFrame(f, image.Rect(225, 474, 258, 481), color.NRGBA{238, 238, 238, 255})
	}
	return f, cy - 22 - 30
}
func paintedMessage(f callFrame, bottom int, emoji bool) image.Rectangle {
	r := image.Rect(133, bottom-24, 247, bottom)
	circle(f, 145, r.Min.Y+12, 9, color.NRGBA{112, 131, 152, 255})
	for x := 159; x < 207; x += 3 {
		fillFrame(f, image.Rect(x, r.Min.Y+7, x+2, r.Min.Y+16), color.NRGBA{238, 238, 238, 255})
	}
	if emoji {
		circle(f, 232, r.Min.Y+12, 7, color.NRGBA{253, 185, 30, 255})
	} else {
		fillFrame(f, image.Rect(214, r.Min.Y+9, 239, r.Min.Y+16), color.NRGBA{225, 225, 225, 255})
	}
	return r
}
func TestEmojiAndCallMessages(t *testing.T) {
	for _, open := range []bool{false, true} {
		f, bottom := chatFixture(open)
		c, ok := f.controls(1)
		if !ok {
			t.Fatal("toolbar missing", open)
		}
		var d voiceDetector
		rows := d.members(f, image.Pt(84, 84), 96, time.Now())
		if chat := f.messageBubbles(c, rows); len(chat) != 0 {
			t.Fatal("draft or controls leaked", chat)
		}
		first := paintedMessage(f, bottom-32, false)
		last := paintedMessage(f, bottom, true)
		chat := f.messageBubbles(c, rows)
		if len(chat) != 2 || !image.Pt(170, first.Min.Y+9).In(chat[0]) || !image.Pt(232, last.Min.Y+12).In(chat[1]) {
			t.Fatal("missing sender or emoji", open, chat)
		}
		img := callOverlayImage(f, rows, chat, 96, 450, 700, false, 1)
		colored := 0
		for y := 89; y < img.Bounds().Dy(); y++ {
			for x := 0; x < img.Bounds().Dx(); x++ {
				c := img.RGBAAt(x, y)
				if c.R == 253 && c.G == 185 && c.B == 30 {
					colored++
				}
			}
		}
		if colored < 20 {
			t.Fatal("lost emoji colour or clipped message", colored)
		}
	}
}

func TestEmojiPickerTarget(t *testing.T) {
	f, _ := chatFixture(false)
	controls, ok := f.controls(1)
	if !ok {
		t.Fatal("missing call controls")
	}
	white := color.NRGBA{255, 255, 255, 255}
	bg := f.at(265, 440)
	circle(f, 265, 440, 9, white)
	fillFrame(f, image.Rect(261, 438, 270, 439), bg)
	if _, ok := f.messageButton(controls); ok {
		t.Fatal("clicked an icon with a single gap")
	}
	fillFrame(f, image.Rect(261, 441, 268, 442), bg)
	p, ok := f.messageButton(controls)
	if !ok || !image.Pt(p.X, p.Y).In(image.Rect(259, 437, 271, 444)) {
		t.Fatal("missed Message", p)
	}
}

func TestMessagesOverDenseListeningRoster(t *testing.T) {
	f, bottom := chatFixture(false)
	bg := color.NRGBA{44, 50, 59, 255}
	fillFrame(f, image.Rect(16, 54, 364, 410), bg)
	src := callFixture(1, 0, false)
	for row := 0; row < 6; row++ {
		for y := 0; y < 52; y++ {
			dest := ((57+row*52+y)*380 + 16) * 4
			start := ((57+y)*380 + 16) * 4
			copy(f.pixels[dest:dest+348*4], src.pixels[start:start+348*4])
		}
	}
	var d voiceDetector
	rows := d.members(f, image.Pt(80, 83), 96, time.Now())
	c, ok := f.controls(1)
	if len(rows) != 6 || !ok {
		t.Fatal("fixture", rows, c)
	}
	for _, p := range rows {
		if !p.idle {
			t.Fatal("listening row marked active")
		}
	}
	if m := f.messageBubbles(c, rows); len(m) != 0 {
		t.Fatal("roster copied as chat", m)
	}
	r := image.Rect(133, bottom-24, 247, bottom)
	fillFrame(f, r, color.NRGBA{29, 36, 42, 255})
	paintedMessage(f, bottom, true)
	m := f.messageBubbles(c, rows)
	if len(m) != 1 || !image.Pt(232, bottom-12).In(m[0]) || m[0].Dx() > 120 || m[0].Dy() > 27 {
		t.Fatal("incorrect message crop", m)
	}
}

func TestFiveMembersAboveSelection(t *testing.T) {
	f := callFixture(1, 2, false)
	for i := 2; i < 5; i++ {
		copy(f.pixels[(57+i*52)*380*4:], f.pixels[57*380*4:109*380*4])
	}
	var d voiceDetector
	for _, y := range []int{135, 291, 83} {
		rows := d.members(f, image.Pt(84, y), 96, time.Now())
		if len(rows) != 5 || !rows[0].idle || rows[1].idle {
			t.Fatal("missing or misclassified row", y, rows)
		}
	}
}

func TestMessageAcrossName(t *testing.T) {
	f, bottom := chatFixture(false)
	row := callFixture(1, 0, false)
	copy(f.pixels[(bottom-35)*380*4:], row.pixels[57*380*4:109*380*4])
	bubble := paintedMessage(f, bottom, true)
	var d voiceDetector
	rows := d.members(f, image.Pt(82, 83), 96, time.Now())
	f.trimCoveredNames(rows, []image.Rectangle{bubble})
	p := rows[len(rows)-1]
	if p.centerY < bottom-30 || p.name.Overlaps(bubble) || !image.Pt(82, p.centerY-10).In(p.name) {
		t.Fatal("message leaked into name", p)
	}
}

func TestChatWithInviteAndFlyingEmoji(t *testing.T) {
	f, bottom := chatFixture(false)
	c, _ := f.controls(1)
	invite := image.Rect(16, bottom-64, 364, bottom-18)
	fillFrame(f, invite, color.NRGBA{44, 50, 59, 255})
	for x := 36; x < 125; x += 4 {
		fillFrame(f, image.Rect(x, bottom-48, x+2, bottom-39), color.NRGBA{110, 132, 150, 255})
	}
	if m := f.messageBubbles(c, nil); len(m) != 0 {
		t.Fatal("invite treated as message", m)
	}
	for _, b := range []int{bottom - 32, bottom} {
		r := image.Rect(133, b-24, 247, b)
		fillFrame(f, r, color.NRGBA{27, 33, 40, 255})
		paintedMessage(f, b, true)
	}
	circle(f, 256, bottom-4, 6, color.NRGBA{255, 210, 50, 255})
	m := f.messageBubbles(c, nil)
	if len(m) != 2 {
		t.Fatal("expected two sent messages", m)
	}
	for _, r := range m {
		if r.Min.X < 129 || r.Max.X > 251 || r.Dy() > 27 {
			t.Fatal("included toolbar or flying effect", r)
		}
	}
	img := callOverlayImage(f, nil, m, 96, 400, 300, true, 1)
	if img == nil || img.RGBAAt(0, 5).A != 0 {
		t.Fatal("missing rounded message cards")
	}
}

// A camera tile can paint a genuine mic exactly in the roster column. Keep
// the icon, name and status geometry but replace the name area with video.
func TestCameraTileAboveMembers(t *testing.T) {
	for _, scale := range []int{1, 2} {
		for _, rtl := range []bool{false, true} {
			var d voiceDetector
			anchor := image.Pt(83*scale, 83*scale)
			if rtl {
				anchor.X = 379*scale - anchor.X
			}
			now := time.Now()
			for _, camera := range []bool{false, true, true, false} {
				f := callFixture(scale, 3, rtl)
				if camera {
					for y := 55 * scale; y < 86*scale; y++ {
						for x := 67 * scale; x < 319*scale; x++ {
							xx := x
							if rtl {
								xx = f.size.X - 1 - x
							}
							i := (y*f.size.X + xx) * 4
							f.pixels[i] = byte(80 + x/scale%80)
							f.pixels[i+1] = byte(48 + y/scale)
							f.pixels[i+2] = byte(90 + x/scale%90)
						}
					}
				}
				rows := d.members(f, anchor, 96*scale, now)
				want := 2
				if camera {
					want = 1
				}
				if len(rows) != want || abs(rows[len(rows)-1].centerY-135*scale) > 2*scale || rows[len(rows)-1].idle {
					t.Fatalf("camera=%t rtl=%t scale=%d: %+v", camera, rtl, scale, rows)
				}
				now = now.Add(time.Second)
			}
		}
	}
}

// A two-column video grid occupies the space above the compact roster.
func TestFiveSixCameraGrid(t *testing.T) {
	for _, rtl := range []bool{false, true} {
		var detector voiceDetector
		for frame, count := range []int{0, 5, 6, 6, 5, 0} {
			mask := 1 << (frame % 2)
			src := callFixture(1, mask, rtl)
			offset := ((count + 1) / 2) * 68
			f := callFrame{pixels: make([]byte, 380*(520+offset)*4), size: image.Pt(380, 520+offset)}
			stride := 380 * 4
			copy(f.pixels, src.pixels[:50*stride])
			copy(f.pixels[(50+offset)*stride:], src.pixels[50*stride:])
			for tile := 0; tile < count; tile++ {
				left, top := 16+(tile%2)*174, 50+(tile/2)*68
				for y := 0; y < 66; y++ {
					for x := 0; x < 172; x++ {
						i := ((top+y)*380 + left + x) * 4
						f.pixels[i] = byte(x + frame*13)
						f.pixels[i+1] = byte(y*2 + tile*17)
						f.pixels[i+2] = byte(x/2 + y)
					}
				}
				// Copy a real microphone silhouette into the corner of each tile.
				for y := 0; y < 20; y++ {
					for x := 0; x < 16; x++ {
						sx := 330 + x
						if rtl {
							sx = 379 - sx
						}
						from := ((74+y)*380 + sx) * 4
						to := ((top+45+y)*380 + left + 141 + x) * 4
						copy(f.pixels[to:to+4], src.pixels[from:from+4])
					}
				}
			}
			rows := detector.members(f, image.Pt(83, 83), 96, time.Now())
			if len(rows) != 2 {
				t.Fatalf("frame %d cameras %d RTL %t: %v", frame, count, rtl, rows)
			}
			for i, row := range rows {
				if abs(row.centerY-(83+offset+52*i)) > 2 || row.idle != (mask&(1<<i) == 0) {
					t.Fatalf("frame %d cameras %d row %d: %v", frame, count, i, row)
				}
			}
		}
	}
}

func TestSharedDesktopCaption(t *testing.T) {
	f := callFixture(1, 2, false)
	// A rectangular application preview beside caption text on a flat desktop.
	fillFrame(f, image.Rect(26, 62, 68, 104), color.NRGBA{75, 81, 98, 255})
	var d voiceDetector
	rows := d.members(f, image.Pt(82, 135), 96, time.Now())
	if len(rows) != 1 || abs(rows[0].centerY-135) > 2 || rows[0].idle {
		t.Fatalf("caption leaked into roster: %v", rows)
	}
}

func TestSharedPreviewWithValidLookingRoster(t *testing.T) {
	f := callFixture(1, 0, false)
	real := callFixture(1, 2, false)
	stride := f.size.X * 4
	copy(f.pixels[109*stride:], f.pixels[170*stride:]) // blank out the second original row
	copy(f.pixels[198*stride:302*stride], real.pixels[57*stride:161*stride])
	var detector voiceDetector
	rows := detector.members(f, image.Pt(82, 224), 96, time.Now())
	if len(rows) != 2 || !rows[0].idle || rows[1].idle || abs(rows[0].centerY-224) > 2 {
		t.Fatalf("shared preview produced a member: %+v", rows)
	}
}

// Recreate the report: a video caption exactly one row above the real
// roster, and a third member whose microphone disappears into the fade.
func TestVideoCaptionAndFadedMember(t *testing.T) {
	for _, rtl := range []bool{false, true} {
		for _, scale := range []int{1, 2} {
			f := callFixture(scale, 0, rtl)
			panel := color.NRGBA{25, 32, 38, 255}
			bg := color.NRGBA{44, 50, 59, 255}
			rect := func(x0, y0, x1, y1 int) image.Rectangle { return image.Rect(x0*scale, y0*scale, x1*scale, y1*scale) }
			fillFrame(f, image.Rectangle{Max: f.size}, panel)
			fillFrame(f, rect(16, 50, 364, 247), color.NRGBA{33, 38, 78, 255})
			fillFrame(f, rect(16, 247, 364, 251), panel)
			fillFrame(f, rect(16, 251, 364, 428), bg)
			source := callFixture(scale, 1, rtl)
			stride := f.size.X * 4
			paint := func(center, original int) {
				for y := -21 * scale; y <= 21*scale; y++ {
					from := (original*scale+y)*stride + 20*scale*4
					to := (center*scale+y)*stride + 20*scale*4
					copy(f.pixels[to:to+340*scale*4], source.pixels[from:from+340*scale*4])
				}
			}
			paint(225, 135)
			paint(277, 83)
			paint(329, 135)
			paint(381, 135)
			// Simulate the toolbar fade over the entire bottom row.
			for y := 360 * scale; y < 403*scale; y++ {
				for x := 24 * scale; x < 356*scale; x++ {
					c := f.at(x, y)
					fade := func(value, background uint8) uint8 {
						return uint8((int(value) + 3*int(background)) / 4)
					}
					fillFrame(f, image.Rect(x, y, x+1, y+1), color.NRGBA{
						fade(c.R, bg.R), fade(c.G, bg.G), fade(c.B, bg.B), 255,
					})
				}
			}
			circle(f, 340*scale, 441*scale, 22*scale, color.NRGBA{132, 60, 67, 255})
			var detector voiceDetector
			anchor := image.Pt(82*scale, 277*scale)
			if rtl {
				anchor.X = f.size.X - 1 - anchor.X
			}
			micX := f.size.X - 44*scale
			if rtl {
				micX = 44 * scale
			}
			unbounded := f.scanColumn(micColumn{micX, float64(scale)}, 0, true, true)
			if len(unbounded) < 3 || abs(unbounded[0].centerY-225*scale) > 2*scale {
				t.Fatalf("fixture did not produce a convincing video caption: %+v", unbounded)
			}
			if _, ok := f.rosterPanelTop(float64(scale)); !ok {
				t.Fatal("roster panel seam missed")
			}
			rows := detector.members(f, anchor, 96*scale, time.Now())
			if len(rows) != 3 || abs(rows[0].centerY-277*scale) > 2*scale || rows[0].idle ||
				abs(rows[2].centerY-381*scale) > 2*scale || !rows[2].idle || !rows[2].faded {
				t.Fatalf("scale %d RTL %t: roster %+v", scale, rtl, rows)
			}
			fillFrame(f, rect(16, 294, 364, 428), bg)
			rows = detector.members(f, anchor, 96*scale, time.Now())
			if len(rows) != 1 || abs(rows[0].centerY-277*scale) > 2*scale {
				t.Fatalf("caption leaked with one roster member: %+v", rows)
			}
		}
	}
}
