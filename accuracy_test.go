package main

import (
	"image"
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
	rows := f.speakers(image.Pt(80, 83), 96)
	seen, out := updateSpeakers(f, nil, rows, now)
	if len(out) != 1 {
		t.Fatal(out)
	}
	quiet := callFixture(1, 0, false)
	_, out = updateSpeakers(quiet, seen, nil, now.Add(80*time.Millisecond))
	if len(out) != 1 {
		t.Fatal("single missing frame flickered")
	}
	_, out = updateSpeakers(quiet, seen, nil, now.Add(150*time.Millisecond))
	if len(out) != 0 {
		t.Fatal("release did not expire")
	}
	// If another name replaces this row during the hold time, drop it.
	r := rows[0].name
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			i := (y*quiet.size.X + x) * 4
			quiet.pixels[i], quiet.pixels[i+1], quiet.pixels[i+2] = 59, 50, 44
		}
	}
	_, out = updateSpeakers(quiet, seen, nil, now.Add(30*time.Millisecond))
	if len(out) != 0 {
		t.Fatal("stale speaker after reorder")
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
