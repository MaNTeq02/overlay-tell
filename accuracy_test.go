package main

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestTransitionalSpeakingSignals(t *testing.T) {
	for _, d := range []int{1, 2} {
		for _, rtl := range []bool{false, true} {
			var detector voiceDetector
			anchor := image.Pt(84*d, 84*d)
			now := time.Unix(100, 0)
			f := callFixture(d, 3, rtl)
			// Status ink changes while the microphone on the second row is
			// still gray. It must appear on the first frame with the other row.
			for y := 125 * d; y < 147*d; y++ {
				for x := 325 * d; x < 350*d; x++ {
					xx := x
					if rtl {
						xx = f.size.X - 1 - x
					}
					i := (y*f.size.X + xx) * 4
					if green(f.at(xx, y)) {
						f.pixels[i], f.pixels[i+1], f.pixels[i+2] = 148, 148, 148
					}
				}
			}
			if n := len(detector.detect(f, anchor, 96*d, now)); n != 2 {
				t.Fatalf("first frame d=%d rtl=%t got %d", d, rtl, n)
			}
			// On the second frame the first mic is green but its status has
			// momentarily lost all colour, while the other mic has stopped.
			f = callFixture(d, 1, rtl)
			for y := 87 * d; y < 100*d; y++ {
				for x := 72 * d; x < 179*d; x++ {
					xx := x
					if rtl {
						xx = f.size.X - 1 - x
					}
					i := (y*f.size.X + xx) * 4
					f.pixels[i], f.pixels[i+1], f.pixels[i+2] = 59, 50, 44
				}
			}
			if ps := detector.detect(f, anchor, 96*d, now.Add(25*time.Millisecond)); len(ps) != 1 || ps[0].centerY > 100*d {
				t.Fatal("missed animated mic", ps)
			}
			if ps := detector.detect(callFixture(d, 0, rtl), anchor, 96*d, now.Add(50*time.Millisecond)); len(ps) != 0 {
				t.Fatal("false speaker in silence", ps)
			}
		}
	}
}

func TestReleaseAndRowReplacement(t *testing.T) {
	f := callFixture(1, 1, false)
	now := time.Unix(100, 0)
	var d voiceDetector
	anchor := image.Pt(80, 83)
	rows := d.members(f, anchor, 96, now)
	if len(rows) != 2 || rows[0].idle {
		t.Fatal(rows)
	}
	quiet := callFixture(1, 0, false)
	fillFrame(quiet, image.Rect(80, 89, 83, 94), color.NRGBA{115, 220, 116, 255})
	rows = d.members(quiet, anchor, 96, now.Add(time.Millisecond))
	if len(rows) != 2 || !rows[0].idle {
		t.Fatal("listening row held active by coloured pixels", rows)
	}
}

func TestPositionAndSize(t *testing.T) {
	p := preferences{true, 150}
	work := image.Rect(-1920, -120, 0, 960)
	if pos := p.origin(work, 220, 16); pos != image.Pt(-1904, -104) {
		t.Fatal(pos)
	}
	p.Left = false
	if pos := p.origin(work, 220, 16); pos != image.Pt(-236, -104) {
		t.Fatal(pos)
	}
	path := filepath.Join(t.TempDir(), "settings", "settings.json")
	if got := readPreferences(path); got.Percent != 100 {
		t.Fatal(got)
	}
	if err := writePreferences(path, p); err != nil {
		t.Fatal(err)
	}
	p = preferences{true, 75}
	if err := writePreferences(path, p); err != nil {
		t.Fatal(err)
	}
	if got := readPreferences(path); got != p {
		t.Fatal(got)
	}
	os.WriteFile(path, []byte("{"), 0600)
	if got := readPreferences(path); got.Percent != 100 {
		t.Fatal(got)
	}
	f := callFixture(1, 3, false)
	people := f.speakers(image.Pt(80, 83), 96)
	for _, percent := range []int{50, 75, 100, 150, 200} {
		im := badgeImage(f, people, 96*percent/100, 1000, 1000, true)
		if im == nil || im.RGBAAt(5, int(21*percent/100)).A == 0 {
			t.Fatal("left edges", percent)
		}
		if h := im.Bounds().Dy(); abs(h-89*percent/100) > 2 {
			t.Fatal("height", percent, h)
		}
	}
}

func TestOneFrameQuietSpeaker(t *testing.T) {
	for _, rtl := range []bool{false, true} {
		for _, scale := range []int{1, 2} {
			var detector voiceDetector
			now := time.Now()
			pick := func(f callFrame) []participant {
				now = now.Add(8 * time.Millisecond)
				return detector.members(f, image.Pt(82*scale, 83*scale), 96*scale, now)
			}
			quiet := callFixture(scale, 0, rtl)
			rows := pick(quiet)
			if len(rows) != 2 || !rows[0].idle {
				t.Fatal("quiet roster", rows)
			}
			p := rows[0]
			weak := color.NRGBA{133, 148, 140, 255}
			// A green photograph on a silent participant is not a voice halo.
			cx := (p.avatar.Min.X + p.avatar.Max.X) / 2
			circle(quiet, cx, p.centerY, 17*scale, weak)
			if !pick(quiet)[0].idle {
				t.Fatal("photo marked active")
			}
			halo := callFrame{pixels: append([]byte(nil), quiet.pixels...), size: quiet.size}
			for _, v := range []image.Point{{22, 0}, {-22, 0}, {0, 22}, {0, -22}} {
				circle(halo, cx+v.X*scale, p.centerY+v.Y*scale, scale, weak)
			}
			if pick(halo)[0].idle || !pick(quiet)[0].idle {
				t.Fatal("missed one-frame halo")
			}
			mic := callFrame{pixels: append([]byte(nil), quiet.pixels...), size: quiet.size}
			for y := 74 * scale; y < 94*scale; y++ {
				for x := 328 * scale; x < 346*scale; x++ {
					xx := x
					if rtl {
						xx = mic.size.X - 1 - x
					}
					if mic.at(xx, y).R == 145 {
						fillFrame(mic, image.Rect(xx, y, xx+1, y+1), weak)
					}
				}
			}
			got := pick(mic)
			if got[0].idle || !got[1].idle || !pick(quiet)[0].idle {
				t.Fatal("missed faint mic or held stale colour", got)
			}
		}
	}
}

func TestHaloRequiresOuterEdge(t *testing.T) {
	f := callFixture(1, 0, false)
	var detector voiceDetector
	at := image.Pt(82, 83)
	now := time.Now()
	rows := detector.members(f, at, 96, now)
	p := rows[0]
	cx := (p.avatar.Min.X + p.avatar.Max.X) / 2
	green := color.NRGBA{109, 163, 120, 255}
	for _, d := range []image.Point{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		for r := 20; r <= 33; r++ {
			circle(f, cx+r*d.X, p.centerY+r*d.Y, 1, green)
		}
	}
	if rows = detector.members(f, at, 96, now); len(rows) != 2 || !rows[0].idle {
		t.Fatalf("a broad green patch activated a silent member: %v", rows)
	}
	// A one-frame faint ring at an intermediate radius is still a pulse.
	f = callFixture(1, 0, false)
	for _, d := range []image.Point{{1, 0}, {0, 1}, {-1, 0}, {0, -1}} {
		circle(f, cx+23*d.X, p.centerY+23*d.Y, 1, green)
	}
	if rows = detector.members(f, at, 96, now); len(rows) != 2 || rows[0].idle {
		t.Fatalf("missed a brief ring: %v", rows)
	}
}
