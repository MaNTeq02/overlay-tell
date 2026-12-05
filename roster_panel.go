package main

import (
	"image"
	"slices"
)

// A resized Telegram call caps the centered roster at 480 logical pixels.
// Include the normal 16-pixel gutters so the compact detector can work in a
// zero-copy view and then hand the renderer full-frame coordinates.
func (v *voiceDetector) centeredMembers(f callFrame, anchor image.Point, dpiUnit float64) ([]participant, bool) {
	var recognized bool
	for _, unit := range []float64{dpiUnit, dpiUnit * 1.25, dpiUnit * .8, dpiUnit * 1.5, dpiUnit * 2} {
		width := scaled(512, unit)
		if f.size.X < width+scaled(12, unit) {
			continue
		}
		left := (f.size.X - width) / 2
		bounds := image.Rect(left, 0, left+width, f.size.Y)
		view := f.columns(bounds.Min.X, bounds.Max.X)
		top, ok := view.rosterPanelTop(unit)
		if !ok {
			continue
		}
		recognized = true
		inset := scaled(44, unit)
		columns := [9]micColumn{{}, {width - inset, unit}, {inset, unit}}
		if v.centered.Min.X == left && v.centered.Dx() == width {
			columns[0] = v.column
		}
		rows := v.panelMembers(view, columns, top, unit, anchor.Sub(bounds.Min))
		if len(rows) > 0 {
			v.centered = bounds
			shiftParticipantColumns(rows, bounds.Min.X)
			return rows, true
		}
	}
	return nil, recognized
}

func shiftParticipantColumns(rows []participant, x int) {
	p := image.Pt(x, 0)
	for i := range rows {
		rows[i].name = rows[i].name.Add(p)
		rows[i].avatar = rows[i].avatar.Add(p)
	}
}

func (v *voiceDetector) snapshotRows(f callFrame, rows []participant) []participant {
	if v.centered.Empty() {
		return f.rowsForSnapshot(rows, v.column)
	}
	left, right := v.centered.Min.X, v.centered.Max.X
	local := slices.Clone(rows)
	shiftParticipantColumns(local, -left)
	verified := f.columns(left, right).rowsForSnapshot(local, v.column)
	shiftParticipantColumns(verified, left)
	return verified
}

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

// Only persist rows in a recognized roster with the toolbar visible.
// In particular, the text and avatars behind an in-call dialog are not
// samples from the same surface, even when the side gutters survive.
func (f callFrame) rowsForSnapshot(rows []participant, col micColumn) []participant {
	if len(rows) == 0 {
		return nil
	}
	top, ok := f.rosterPanelTop(col.unit)
	if !ok {
		return nil
	}
	footer, ok := f.rosterFooterTop(col.unit)
	if !ok {
		return nil
	}
	s := func(n int) int { return scaled(n, col.unit) }
	// Use the microphone scan as independent evidence before trusting
	// a row recovered by the live overlay's more permissive fallback.
	mics := f.scanColumn(col, top, true, true)
	var result []participant
	for _, row := range rows {
		if row.avatar.Min.Y < top || row.avatar.Max.Y > footer ||
			row.name.Dx() > f.size.X-s(122) ||
			!slices.ContainsFunc(mics, func(p participant) bool { return abs(p.centerY-row.centerY) <= s(3) }) {
			continue
		}
		// The strip just above the name is blank across a roster row.
		// A popup paints its own field there, often with different colour
		// from the gutters. Check several lines to allow accidental glyphs.
		lines := 0
		for _, offset := range []int{19, 21, 23} {
			y := row.centerY - s(offset)
			if y < top {
				continue
			}
			reference := f.at(f.size.X-s(24), y)
			if distance(reference, f.at(s(24), y)) > 12 {
				continue
			}
			same := 0
			for i := 1; i <= 7; i++ {
				if distance(reference, f.at(f.size.X*i/8, y)) <= 16 {
					same++
				}
			}
			if same >= 6 {
				lines++
			}
		}
		if lines < 2 {
			continue
		}
		body := 0
		for _, offset := range []int{9, 14, 17} {
			y := row.centerY - s(offset)
			reference := f.at(f.size.X-s(24), y)
			background := 0
			for x := 1; x <= 12; x++ {
				if distance(reference, f.at(s(75)+x*(f.size.X-s(150))/13, y)) <= 18 {
					background++
				}
			}
			if background >= 6 {
				body++
			}
		}
		if body >= 2 {
			result = append(result, row)
		}
	}
	return result
}

// Capture-only verification also accepts a recolored toolbar. Require the
// round buttons on both sides and another in the same row. The emoji picker
// still uses the stricter red control before it sends any click.
func (f callFrame) rosterFooterTop(unit float64) (int, bool) {
	if controls, ok := f.controls(unit); ok {
		return controls.leave.Min.Y, true
	}
	s := func(n int) int { return scaled(n, unit) }
	center := f.size.X / 2
	for cy := f.size.Y - s(70); cy >= max(s(30), f.size.Y-s(155)); cy -= max(1, s(2)) {
		round := func(cx int) bool {
			if cx < s(27) || cx+s(27) >= f.size.X {
				return false
			}
			color := f.at(cx, cy-s(14))
			edges := 0
			for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}} {
				in, out := s(15), s(27)
				if d.X != 0 && d.Y != 0 {
					in, out = s(11), s(19)
				}
				inside, outside := f.at(cx+in*d.X, cy+in*d.Y), f.at(cx+out*d.X, cy+out*d.Y)
				if distance(inside, color) <= 25 && distance(inside, outside) >= 12 {
					edges++
				}
			}
			return edges >= 6
		}
		for _, offset := range []int{150, 122, 105, 90} {
			dx := s(offset)
			if round(center-dx) && round(center+dx) && (round(center) || round(center+dx/2)) {
				return cy - s(22), true
			}
		}
	}
	return 0, false
}
