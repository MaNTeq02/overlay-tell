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
	if rows, recognized := v.centeredMembers(f, anchor, float64(dpi)/96); recognized {
		return rows
	}
	if !v.centered.Empty() {
		v.centered = image.Rectangle{}
		v.column = micColumn{}
	}
	// Compare the roster geometry across columns. A preview can contain a
	// valid-looking mic and portrait, including a copy of the overlay itself.
	var best []participant
	var bestColumn micColumn
	u := float64(dpi) / 96
	columns := [9]micColumn{v.column}
	for i, unit := range []float64{u, float64(f.size.X) / 380, u * 1.25, u * 0.8} {
		inset := int(math.Round(44 * unit))
		columns[1+2*i] = micColumn{f.size.X - inset, unit}
		columns[2+2*i] = micColumn{inset, unit}
	}
	// The compact panel paints a rounded roster below its video viewport.
	// Find that boundary before treating any icon as a participant.
	for _, unit := range []float64{u, float64(f.size.X) / 380} {
		if top, ok := f.rosterPanelTop(unit); ok {
			return v.panelMembers(f, columns, top, unit, anchor)
		}
	}
	for i, col := range columns {
		if col.unit < 0.6 || col.unit > 4 || (i != 0 && col == v.column) {
			continue
		}
		rows := compactRowGrid(f.scanColumn(col, 0, true, true))
		if len(rows) >= 2 {
			v.column = col
			return rows
		}
		if len(rows) > len(best) {
			best, bestColumn = rows, col
		}
	}
	if len(best) > 0 {
		v.column = bestColumn
		return best
	}
	rows := v.detect(f, anchor, dpi, now)
	for i := range rows {
		rows[i].idle = false
	}
	return compactRowGrid(rows)
}

// Use the repeating 52-unit row geometry of the compact member list.
// An interrupted row (for example during scroll) may leave a gap in the grid.
// When two grids tie, prefer the lower one, below the video viewport.
func compactRowGrid(rows []participant) []participant {
	if len(rows) < 3 {
		return rows
	}
	step := scaled(52, rows[0].unit)
	tolerance := scaled(4, rows[0].unit)
	matches := func(a, b int) bool {
		delta := abs(a-b) % step
		return min(delta, step-delta) <= tolerance
	}
	center, best := 0, 1
	for _, row := range rows {
		count := 0
		for _, other := range rows {
			if matches(row.centerY, other.centerY) {
				count++
			}
		}
		if count >= best {
			center, best = row.centerY, count
		}
	}
	if best == 1 || best == len(rows) {
		return rows
	}
	first := center
	for _, row := range rows {
		if matches(row.centerY, center) {
			first = min(first, row.centerY)
		}
	}
	keep := rows[:0]
	for _, row := range rows {
		if row.centerY >= first {
			keep = append(keep, row)
		}
	}
	return keep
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
