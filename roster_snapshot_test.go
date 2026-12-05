package main

import (
	"image"
	"image/color"
	"testing"
	"time"
)

func snapshotFixture(t *testing.T, first, mask int) (callFrame, []participant) {
	t.Helper()
	f := callFixture(1, mask, false)
	var detector voiceDetector
	rows := detector.members(f, image.Pt(82, 83), 96, time.Now())
	if len(rows) != 2 {
		t.Fatal("bad roster fixture", rows)
	}
	for i, p := range rows {
		identity := first + i
		for y := p.avatar.Min.Y; y < p.avatar.Max.Y; y++ {
			for x := p.avatar.Min.X; x < p.avatar.Max.X; x++ {
				col := color.NRGBA{45, 65, 75, 255}
				switch identity {
				case 0:
					col.R = uint8(5 * (x - p.avatar.Min.X))
				case 1:
					col.R = uint8(230 - 5*(x-p.avatar.Min.X))
				case 2:
					col.R = uint8(5 * ((x - p.avatar.Min.X) ^ ((y - p.avatar.Min.Y) % 32)))
				case 3:
					col.R = uint8(230 - 5*((x-p.avatar.Min.X)^((y-p.avatar.Min.Y)%32)))
				}
				fillFrame(f, image.Rect(x, y, x+1, y+1), col)
			}
		}
		// Keep name identity constant when the row changes its screen position.
		n := image.Rect(81, p.centerY-14, 81+18+identity*13, p.centerY-6)
		fillFrame(f, n, color.NRGBA{245, 245, 245, 255})
		rows[i].name = n
	}
	return f, rows
}

func TestRosterScanAcrossPages(t *testing.T) {
	now := time.Now()
	scan := rosterScan{phase: 1, until: now.Add(time.Minute)}
	proceed := func(first, mask int) (int16, bool) {
		f, rows := snapshotFixture(t, first, mask)
		wheel, done := scan.advance(now, f, rows)
		now = now.Add(time.Second)
		return wheel, done
	}
	for _, first := range []int{2, 0, 0} {
		if wheel, done := proceed(first, 0); wheel <= 0 || done {
			t.Fatalf("seeking top: %d %v", wheel, done)
		}
	}
	if wheel, done := proceed(0, 0); wheel >= 0 || done {
		t.Fatalf("collecting: %d %v", wheel, done)
	}
	proceed(1, 0)
	proceed(2, 0)
	for range 2 {
		proceed(2, 0)
	}
	if wheel, done := proceed(2, 0); wheel <= 0 || done {
		t.Fatalf("returning to top: %d %v", wheel, done)
	}
	proceed(0, 0)
	proceed(0, 0)
	if _, done := proceed(0, 0); !done || len(scan.found) != 4 {
		t.Fatalf("scan done=%t members=%d", done, len(scan.found))
	}

	saved := rosterSnapshot{members: scan.found, offset: 1}
	live, rows := snapshotFixture(t, 0, 2)
	frame, page := saved.page(live, rows, 2)
	if len(page) != 2 || page[0].unobserved || page[0].idle || !page[1].unobserved || !page[1].idle {
		t.Fatalf("expected live speaker and cached member: %+v", page)
	}
	if frame.at(page[1].avatar.Min.X, page[1].avatar.Min.Y) != scan.found[2].frame.at(scan.found[2].row.avatar.Min.X, scan.found[2].row.avatar.Min.Y) {
		t.Fatal("cached portrait replaced by unrelated pixels")
	}
	if img := badgeImage(frame, page, 96, 480, 180, true); img == nil || img.Bounds().Dy() != 89 {
		t.Fatal("saved cards not rendered")
	}
}
