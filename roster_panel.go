package main

import (
	"image"
	"slices"
)

// Identify the top of the lowest compact card with a full-width top edge
// and both inset side gutters. The separator between video and members
// has the same background as the gutters on both sides of the card.
func (f callFrame) rosterPanelTop(unit float64) (int, bool) {
	if unit < 0.6 || unit > 4 {
		return 0, false
	}
	s := func(n int) int { return scaled(n, unit) }
	width := f.size.X
	outer, inner := s(8), s(23)
	if width < inner*4 {
		return 0, false
	}
	for y := f.size.Y - s(105); y >= s(38); y-- {
		panel := f.at(outer, y-2)
		fill := f.at(inner, y+s(6))
		if distance(panel, fill) < 9 || distance(fill, f.at(width-1-inner, y+s(6))) > 5 {
			continue
		}
		edges := 0
		for _, dy := range []int{8, 20, 32} {
			yy := y + s(dy)
			l, r := f.at(inner, yy), f.at(width-1-inner, yy)
			if distance(l, r) <= 7 &&
				distance(l, f.at(outer, yy)) >= 7 &&
				distance(r, f.at(width-1-outer, yy)) >= 7 {
				edges++
			}
		}
		if edges < 2 {
			continue
		}
		header := 0
		for i := 1; i <= 7; i++ {
			x := width * i / 8
			if distance(f.at(x, y-2), panel) <= 6 && distance(f.at(x, y+s(5)), fill) <= 7 {
				header++
			}
		}
		if header >= 6 {
			return y, true
		}
	}
	return 0, false
}

func (v *voiceDetector) panelMembers(f callFrame, columns [9]micColumn, top int, unit float64, anchor image.Point) []participant {
	var rows []participant
	col := micColumn{f.size.X - scaled(44, unit), unit}
	if anchor.X > f.size.X/2 {
		col.x = scaled(44, unit)
	}
	for _, candidate := range columns {
		if candidate.unit < 0.6 || candidate.unit > 4 {
			continue
		}
		found := f.scanColumn(candidate, top, true, true)
		if len(found) > len(rows) {
			rows, col = found, candidate
		}
		if len(rows) >= 2 {
			break
		}
	}
	v.column = col
	// The bottom fade can reduce a microphone below the detection threshold.
	// Recover the portrait and name at slots derived from the detected row
	// spacing, including when all the microphones in view are too dim.
	step := scaled(52, col.unit)
	first := top + scaled(32, col.unit)
	if len(rows) > 0 {
		first = rows[0].centerY
		for first-step >= top+scaled(19, col.unit) {
			first -= step
		}
	}
	bottom := f.size.Y - scaled(70, col.unit)
	if controls, ok := f.controls(col.unit); ok {
		bottom = min(bottom, controls.leave.Min.Y)
	}
	rows = slices.DeleteFunc(rows, func(p participant) bool {
		return p.centerY < top+scaled(17, col.unit) || p.centerY >= bottom
	})
	for center := first; center < bottom; center += step {
		if slices.ContainsFunc(rows, func(p participant) bool { return abs(p.centerY-center) <= scaled(5, col.unit) }) {
			continue
		}
		if row, ok := f.readParticipantSurface(col.x, center, col.unit, false, true); ok {
			row.haloLevel = f.voiceHalo(row)
			row.idle = row.idle && row.haloLevel == 0
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b participant) int { return a.centerY - b.centerY })
	return rows
}
