package main

import (
	"image"
	"math"
	"time"
)

// Inspect the column even when everyone is silent. New rows appear on their
// first painted frame and departed rows are never retained as members.
func (v *voiceDetector) members(f callFrame, anchor image.Point, dpi int, now time.Time) []participant {
	if f.size.X < 80 || f.size.Y < 24 || !anchor.In(image.Rectangle{Max: f.size}) {
		return nil
	}
	start := 0
	if v.column.unit > 0 {
		if rows := f.scanColumn(v.column, start, true, true); len(rows) > 0 {
			return rows
		}
	}
	// The initial inactive mic still has the same outline. Use the user's
	// Telegram zoom if learned; otherwise try the OS scale and Telegram's
	// independent compact-panel scale, including borderless RTL windows.
	u := float64(dpi) / 96
	for _, unit := range []float64{u, float64(f.size.X) / 380, u * 1.25, u * 0.8} {
		if unit < 0.6 || unit > 4 {
			continue
		}
		inset := int(math.Round(44 * unit))
		for _, x := range []int{f.size.X - inset, inset} {
			col := micColumn{x, unit}
			if rows := f.scanColumn(col, start, true, true); len(rows) > 0 {
				v.column = col
				return rows
			}
		}
	}
	// Full discovery can recover an unusual column position or Telegram zoom.
	rows := v.detect(f, anchor, dpi, now)
	if len(rows) > 0 && v.column.unit > 0 {
		if all := f.scanColumn(v.column, start, true, true); len(all) >= len(rows) {
			return all
		}
	}
	for i := range rows {
		rows[i].idle = false
	}
	return rows
}

// A centered in-call message can cover the trailing part of a name band.
// Keep the visible name prefix on the avatar side of the message.
func (f callFrame) trimCoveredNames(rows []participant, chat []image.Rectangle) {
	for i, p := range rows {
		r := p.name
		for _, bubble := range chat {
			if !r.Overlaps(bubble) {
				continue
			}
			if p.avatar.Min.X < f.size.X/2 {
				r.Max.X = min(r.Max.X, bubble.Min.X)
			} else {
				r.Min.X = max(r.Min.X, bubble.Max.X)
			}
		}
		if r == p.name {
			continue
		}
		var ink image.Rectangle
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if distance(f.at(x, y), p.background) > 26 {
					ink = ink.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if !ink.Empty() {
			rows[i].name = ink.Inset(-1).Intersect(r)
		} else {
			// A fully obscured name has no readable glyphs. Sample one row
			// background pixel so the avatar and speaking ring remain visible.
			pt := image.Pt(p.avatar.Min.X, p.avatar.Min.Y)
			rows[i].name = image.Rectangle{Min: pt, Max: pt.Add(image.Pt(1, 1))}
			rows[i].background = f.at(pt.X, pt.Y)
		}
	}
}
