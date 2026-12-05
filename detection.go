package main

import (
	"image"
	"image/color"
	"math"
	"time"
)

func emergingGreen(c color.NRGBA) bool {
	return c.G >= 82 && int(c.G)-int(c.R) >= 11 && int(c.G)-int(c.B) >= 6
}

type micColumn struct {
	x    int
	unit float64
}
type voiceDetector struct {
	column        micColumn
	centered      image.Rectangle
	lastDiscovery time.Time
}

// Once calibrated, read the mic column by contrast against the background on
// each scanline. This retains the full silhouette during Telegram's animated
// gray-to-green transition, when its green pixels can be disconnected.
func (f callFrame) columnSpeakers(col micColumn, start int, learned bool) []participant {
	return f.scanColumn(col, start, learned, false)
}

func (f callFrame) scanColumn(col micColumn, start int, learned, all bool) []participant {
	s := func(n int) int { return max(1, int(math.Round(float64(n)*col.unit))) }
	cx := col.x
	left, right := cx-s(14), cx+s(14)
	scanLeft, scanRight := cx-s(10), cx+s(10)
	join := s(2)
	if left < 0 || right >= f.size.X {
		return nil
	}
	var result []participant
	top, last := -1, 0
	lowX, highX := f.size.X, 0
	ink, tint, strong, white := 0, 0, 0, 0
	finish := func() {
		h, w := last-top+1, highX-lowX+1
		if h < s(12) || h > s(24) || w < s(7) || w > s(23) || ink*10 > h*w*8 {
			return
		}
		// A video caption uses a white microphone over a dark scrim.
		// Compact roster microphones are gray or tinted with speaking activity.
		if white*2 > ink || abs(lowX+highX-2*cx) > s(9) {
			return
		}
		// In a known column a distinctly green mic is enough while the text
		// changes. Otherwise require separate green ink in the status line.
		// The microphone is a uniformly tinted glyph. Accept the early,
		// faint colour only when it spans most of the recognized glyph.
		micActive := strong >= max(s(6), ink/4) || tint >= max(s(8), (ink+1)/2)
		requiresStatus := !learned || !micActive
		// Exclude red/slashed mute icons when searching via status alone.
		if !all && tint == 0 && w > h {
			return
		}
		p, ok := f.readParticipant((lowX+highX)/2, (top+last)/2, col.unit, !all && requiresStatus)
		if !ok {
			return
		}
		// Under the compact layout the name begins about 11 units from the
		// portrait. This guards against an avatar at the opposite edge.
		// A screen-share tile can contain miniature microphone-like shapes.
		// Real compact-list rows have an even background on either side of
		// the action icon, including when a vertical fade covers the row.
		matching := 0
		for _, dy := range []int{-6, -2, 2, 6} {
			y := p.centerY + scaled(dy, col.unit)
			if distance(f.at(left, y), f.at(right, y)) < 12 &&
				distance(f.at(left, y), f.at(left+s(2), y)) < 12 {
				matching++
			}
		}
		if matching < 3 {
			return
		}
		gap := p.name.Min.X - p.avatar.Max.X
		if cx < f.size.X/2 {
			gap = p.avatar.Min.X - p.name.Max.X
		}
		if gap < 0 || gap > s(33) {
			return
		}
		if all {
			// Telegram's invited-person icon has two feet at opposite ends.
			// A muted/unmuted mic ends in a stalk; a raised hand has a compact base.
			lo, hi := f.size.X, -1
			for y := last - s(1) + 1; y <= last; y++ {
				b := f.at(cx+s(14), y)
				for x := lowX; x <= highX; x++ {
					if distance(f.at(x, y), b) >= 27 {
						lo = min(lo, x)
						hi = max(hi, x)
					}
				}
			}
			if hi-lo+1 > s(10) {
				return
			}
		}
		p.haloLevel = f.voiceHalo(p)
		p.idle = p.idle && requiresStatus && p.haloLevel == 0
		result = append(result, p)
	}
	for y := max(0, start); y < f.size.Y; y++ {
		if top < 0 && f.flatLine(left, right+1, y) {
			continue
		}
		bg := f.at(right, y)
		opposite := f.at(left, y)
		found := false
		for x := scanLeft; x <= scanRight; x++ {
			c := f.at(x, y)
			if distance(c, bg) < 27 || distance(c, opposite) < 27 || (!all && int(c.R)-int(c.G) > 26) {
				continue
			}
			found = true
			ink++
			if min(c.R, c.G, c.B) > 205 && max(c.R, c.G, c.B)-min(c.R, c.G, c.B) < 12 {
				white++
			}
			lowX = min(lowX, x)
			highX = max(highX, x)
			if emergingGreen(c) {
				tint++
			}
			if green(c) {
				strong++
			}
		}
		if found {
			if top < 0 {
				top = y
			}
			last = y
		} else if top >= 0 && y-last > join {
			finish()
			top = -1
			lowX = f.size.X
			highX = 0
			ink = 0
			tint = 0
			strong = 0
			white = 0
		}
	}
	if top >= 0 {
		finish()
	}
	return result
}
func (v *voiceDetector) detect(f callFrame, anchor image.Point, dpi int, now time.Time) []participant {
	start := 0
	var fast []participant
	if v.column.unit > 0 {
		fast = f.columnSpeakers(v.column, start, true)
	}
	fullSearch := now.Sub(v.lastDiscovery) >= 300*time.Millisecond
	if !fullSearch && v.column.unit > 0 {
		return fast
	}
	// Periodically rediscover geometry, including other simultaneous speakers,
	// even if the calibrated column is already reporting one person.
	var rows []participant
	if fullSearch {
		rows = f.speakers(anchor, dpi)
		v.lastDiscovery = now
	}
	if len(rows) > 0 {
		p := rows[0]
		ax := (p.avatar.Min.X + p.avatar.Max.X) / 2
		offset := int(math.Round(4 * p.unit))
		if ax > f.size.X/2 {
			offset = -offset
		}
		v.column = micColumn{f.size.X - 1 - ax + offset, p.unit}
		// Include overlapping speakers whose mic is still animating.
		other := f.columnSpeakers(v.column, start, true)
		for _, q := range other {
			missing := true
			for _, p := range rows {
				if abs(p.centerY-q.centerY) < int(12*p.unit) {
					missing = false
					break
				}
			}
			if missing {
				rows = append(rows, q)
			}
		}
		return rows
	}
	if len(fast) > 0 {
		return fast
	}
	// Bootstrap from the green status even if the first speaker's microphone
	// is still neutral. Keep strict shape discovery available for other zooms.
	unit := float64(dpi) / 96
	inset := int(math.Round(44 * unit))
	for _, x := range []int{f.size.X - inset, inset} {
		col := micColumn{x, unit}
		if candidates := f.columnSpeakers(col, start, false); len(candidates) > 0 {
			v.column = col
			return candidates
		}
	}
	return nil
}

// Inspect the speaking halo outside the original portrait. Requiring
// separated arcs keeps green photos and adjacent bio emoji out of the vote.
func (f callFrame) voiceHalo(p participant) int {
	cx, cy := (p.avatar.Min.X+p.avatar.Max.X)/2, p.centerY
	var arcs [3]int
	for _, v := range [8]image.Point{{100, 0}, {71, 71}, {0, 100}, {-71, 71}, {-100, 0}, {-71, -71}, {0, -100}, {71, -71}} {
		for i, r := range [3]int{22, 24, 27} {
			// Compare the candidate arc with the same direction outside the
			// ring. A green block from a photo or preview has no outer edge.
			bounds := image.Rectangle{Max: f.size}
			sample := func(radius int) image.Point {
				return image.Pt(cx+scaled(radius*v.X, p.unit/100), cy+scaled(radius*v.Y, p.unit/100))
			}
			outer := sample(r + 5)
			if !outer.In(bounds) {
				continue
			}
			bg := f.at(outer.X, outer.Y)
			for _, radius := range []int{r, r - 1, r + 1} {
				pt := sample(radius)
				if !pt.In(bounds) {
					continue
				}
				c := f.at(pt.X, pt.Y)
				if emergingGreen(c) && int(c.G)-int(p.background.G) > 15 &&
					int(c.G)-int(bg.G) >= 10 {
					arcs[i]++
					break
				}
			}
		}
	}
	for i := len(arcs) - 1; i >= 0; i-- {
		if arcs[i] >= 4 {
			return i + 1
		}
	}
	return 0
}
