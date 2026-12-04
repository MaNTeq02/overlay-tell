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
	start := max(0, anchor.Y-35*dpi/96)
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
	for i := range rows {
		rows[i].idle = false
	}
	return rows
}

// Keep the release grace for a speaking indicator, never for membership.
// Re-read the current name before applying a previous row's colour.
func rosterActivity(f callFrame, previous []seenSpeaker, rows []participant, now time.Time) []seenSpeaker {
	var next []seenSpeaker
	for i, p := range rows {
		if !p.idle {
			next = append(next, seenSpeaker{p, nameInk(f, p), now})
			continue
		}
		for _, old := range previous {
			if now.Sub(old.at) < 90*time.Millisecond && old.ink != 0 && abs(p.centerY-old.row.centerY) <= int(3*p.unit) && old.ink == nameInk(f, p) {
				rows[i].idle = false
				next = append(next, old)
				break
			}
		}
	}
	return next
}
