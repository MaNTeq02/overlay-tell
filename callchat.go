package main

import (
	"image"
	"image/color"
	"image/draw"
	"math"
)

type callControls struct {
	leave image.Rectangle
	unit  float64
}

func scaled(n int, u float64) int { return int(math.Round(float64(n) * u)) }

// The input field moves the compact toolbar up. Locate its red Leave circle
// anew rather than treating draft text or the reaction selector as messages.
func (f callFrame) controls(unit float64) (callControls, bool) {
	if unit <= 0 {
		return callControls{}, false
	}
	s := func(n int) int { return scaled(n, unit) }
	for _, sign := range []int{1, -1} {
		// 3/4/5-button layouts place Leave at different distances from centre.
		for _, offset := range []int{150, 122, 105, 90} {
			cx := f.size.X/2 + sign*s(offset)
			lo, hi := max(0, cx-s(22)), min(f.size.X, cx+s(22))
			if hi-lo < s(24) {
				continue
			}
			minY := max(0, f.size.Y-s(220))
			bottom := -1
			x0, x1 := hi, lo
			for y := f.size.Y - 1; y >= minY; y-- {
				n := 0
				for x := lo; x < hi; x++ {
					c := f.at(x, y)
					if c.R >= 90 && int(c.R)-int(c.G) > 38 && int(c.R)-int(c.B) > 25 {
						n++
						x0 = min(x0, x)
						x1 = max(x1, x)
					}
				}
				if n >= max(2, s(2)) {
					if bottom < 0 {
						bottom = y
					}
					continue
				}
				if bottom >= 0 {
					h := bottom - y
					if h >= s(35) && h <= s(49) && x1-x0 >= s(33) {
						return callControls{image.Rect(x0, y+1, x1+1, bottom+1), unit}, true
					}
				}
				bottom = -1
				x0, x1 = hi, lo
			}
		}
	}
	return callControls{}, false
}

// Recognize the compact speech bubble before opening Message. The red
// hang-up control is only a scale/location reference and is never clicked.
func (f callFrame) messageButton(c callControls) (image.Point, bool) {
	u := c.unit
	s := func(n int) int { return scaled(n, u) }
	cy := (c.leave.Min.Y + c.leave.Max.Y) / 2
	rcx := (c.leave.Min.X + c.leave.Max.X) / 2
	dir := 1
	if rcx < f.size.X/2 {
		dir = -1
	}
	for delta := s(54); delta <= s(100); delta++ {
		x := rcx - dir*delta
		if x-s(14) < 0 || x+s(14) >= f.size.X || cy-s(14) < 0 || cy+s(14) >= f.size.Y {
			continue
		}
		bright := func(dx, dy int) bool { v := f.at(x+s(dx), cy+s(dy)); return min(v.R, v.G, v.B) > 195 }
		if !bright(0, -5) || !bright(-5, -1) || !bright(5, 1) || !bright(0, 4) || bright(-10, -8) || bright(10, 8) {
			continue
		}
		// Both writing lines have white ink on each side and a white row
		// between them. A video or microphone icon can have a single gap.
		cuts := 0
		inCut := false
		for off := -4; off <= 3; off++ {
			cut := !bright(0, off) && !bright(-1, off) && bright(-5, off) && bright(6, off)
			if cut && !inCut {
				cuts++
			}
			inCut = cut
		}
		if cuts == 2 {
			return image.Pt(x, cy), true
		}
	}
	return image.Point{}, false
}

// Telegram centres each message, with a circular 20-unit sender picture,
// four units before the name/text and eight units after the text. A sent
// emoji is part of that same surface. Work only above the identified controls.
func (f callFrame) messageBubbles(c callControls, people []participant) []image.Rectangle {
	u := c.unit
	s := func(n int) int { return scaled(n, u) }
	bottom := c.leave.Min.Y - s(30)
	var newest []image.Rectangle
	for bottom > s(62) && len(newest) < 5 {
		r, ok := f.lastBubble(bottom, u, people)
		if !ok {
			break
		}
		newest = append(newest, r)
		bottom = r.Min.Y - s(8)
	}
	for i, j := 0, len(newest)-1; i < j; i, j = i+1, j-1 {
		newest[i], newest[j] = newest[j], newest[i]
	}
	return newest
}

func (f callFrame) lastBubble(bottom int, u float64, people []participant) (image.Rectangle, bool) {
	s := func(n int) int { return scaled(n, u) }
	center := f.size.X / 2
	left, right := max(0, center-s(174)), min(f.size.X, center+s(174))
	bottom = min(f.size.Y, bottom)
	if bottom <= 0 || right <= left {
		return image.Rectangle{}, false
	}

	// Start at the text/portrait nearest the bottom. Blank lines between
	// Telegram bubbles include the 8-unit widget spacing. Keep wrapped text.
	minX, maxX := right, left
	top, lastInk, blank := bottom, -1, 0
	for y := bottom - 1; y >= max(s(50), bottom-s(260)); y-- {
		if f.flatLine(left, right, y) {
			blank++
			if (lastInk < 0 && blank > s(8)) || (lastInk >= 0 && blank > s(6)) {
				break
			}
			continue
		}
		bg := f.at(left, y)
		// Select the majority of five widely spaced samples on this line.
		samples := [5]color.NRGBA{bg, f.at(right-1, y), f.at(center, y), f.at((left+center)/2, y), f.at((right+center)/2, y)}
		best := 0
		for _, a := range samples {
			n := 0
			for _, b := range samples {
				if distance(a, b) < 5 {
					n++
				}
			}
			if n > best {
				bg = a
				best = n
			}
		}
		a, b := right, left-1
		for x := left; x < right; x++ {
			if distance(f.at(x, y), bg) > 11 {
				a = min(a, x)
				b = max(b, x)
			}
		}
		if b < a {
			blank++
			if (lastInk < 0 && blank > s(8)) || (lastInk >= 0 && blank > s(6)) {
				break
			}
			continue
		}
		blank = 0
		if lastInk < 0 {
			lastInk = y
		}
		minX = min(minX, a)
		maxX = max(maxX, b)
		top = y
	}
	if lastInk < 0 {
		return image.Rectangle{}, false
	}
	if lastInk-top >= s(12) && abs(minX+maxX-(2*center-s(6))) <= s(12) {
		// The portrait is at the start of the first line. Unlike the large
		// participant avatar, a message photo is only 20 logical pixels high.
		x := minX
		y := top
		if f.smallPortrait(x, y, u) {
			r := image.Rect(max(left, x-s(3)), max(0, y-s(3)), min(right, 2*center-x+s(3)), bottom)
			if r.Dx() > s(32) && r.Dy() >= s(19) {
				return r, true
			}
		}
	}
	// A bubble may overlap the member list. In that case the outermost ink
	// belongs to other widgets. Match the bubble's small sender portrait to
	// a member picture and reconstruct its symmetric bounds from that anchor.
	return f.bubbleOverList(bottom, left, right, u, people)
}
func (f callFrame) smallPortrait(x, y int, u float64) bool {
	s := func(n int) int { return scaled(n, u) }
	r := image.Rect(x, y, x+s(20), y+s(20))
	if !r.In(image.Rectangle{Max: f.size}) {
		return false
	}
	bg := f.at(max(0, x-s(2)), min(f.size.Y-1, y+s(10)))
	inside, corners := 0, 0
	for _, p := range []image.Point{{4, 9}, {7, 5}, {10, 3}, {14, 7}, {16, 11}, {11, 16}, {6, 14}, {9, 10}} {
		if distance(f.at(x+s(p.X), y+s(p.Y)), bg) > 9 {
			inside++
		}
	}
	for _, p := range []image.Point{{0, 0}, {18, 0}, {0, 18}, {18, 18}} {
		if distance(f.at(x+s(p.X), y+s(p.Y)), bg) < 18 {
			corners++
		}
	}
	return inside >= 4 && corners >= 2
}
func (f callFrame) bubbleOverList(bottom, left, right int, u float64, people []participant) (image.Rectangle, bool) {
	s := func(n int) int { return scaled(n, u) }
	if len(people) == 0 {
		return image.Rectangle{}, false
	}
	// Candidate tops from the source layout: 24 for a short message, and
	// padding plus N text lines for longer or administrator messages.
	bounds := image.Rectangle{Max: f.size}
	center := f.size.X / 2
	best := 18
	var found image.Rectangle
	// Match a few representative portrait pixels before doing a full check.
	type signature struct{ c [9]color.NRGBA }
	points := [9]image.Point{{7, 6}, {13, 13}, {6, 12}, {12, 5}, {10, 10}, {15, 9}, {9, 15}, {7, 8}, {12, 11}}
	refs := make([]signature, 0, len(people))
	for _, p := range people {
		var ref signature
		for i, pt := range points {
			ref.c[i] = f.sample(p.avatar, float64(pt.X)/20, float64(pt.Y)/20)
		}
		refs = append(refs, ref)
	}
	tried := map[int]bool{}
	for lines := 1; lines <= 8; lines++ {
		for _, font := range []int{16, 17, 15, 18} {
			y := bottom - max(s(24), s(5+font*lines)) + s(2)
			if y < s(51) || tried[y] {
				continue
			}
			tried[y] = true
			for x := left + s(2); x < center-s(13); x += max(1, s(1)) {
				r := image.Rect(x-s(2), y-s(2), 2*center-x+s(2), bottom)
				if !r.In(bounds) || r.Max.X > right || r.Dx() < s(38) {
					continue
				}
				for _, ref := range refs {
					err := 0
					for i, pt := range points {
						err += distance(f.at(x+s(pt.X), y+s(pt.Y)), ref.c[i])
						if err > best*len(points) || (i == 1 && err > best*4) {
							break
						}
						if i == len(points)-1 && err/len(points) < best && f.smallPortrait(x, y, u) {
							// Require sender/text ink inside the expected message body.
							white := 0
							for yy := y; yy < min(bottom, y+s(20)); yy += 2 {
								for xx := x + s(24); xx < r.Max.X-s(4); xx += 2 {
									c := f.at(xx, yy)
									if min(c.R, c.G, c.B) > 156 {
										white++
									}
								}
							}
							if white >= 3 {
								best = err / len(points)
								found = r
							}
						}
					}
				}
			}
		}
	}
	return found, !found.Empty()
}

// Draw the actual sender + message together. This keeps RTL, emoji and custom
// emoji frames intact and never attributes a text to the currently speaking row.
func callOverlayImage(f callFrame, rows []participant, chat []image.Rectangle, dpi, w, h int, left bool, unit float64) *image.RGBA {
	if len(chat) == 0 {
		return badgeImage(f, rows, dpi, w, h, left)
	}
	zoom := float64(dpi) / 96 / unit
	gap := max(2, scaled(5, float64(dpi)/96))
	var dims []image.Point
	available := h
	if len(rows) > 0 {
		available = max(0, h-max(scaled(42, float64(dpi)/96)+gap, h/2))
	}
	cw, ch := 0, 0
	for i := len(chat) - 1; i >= 0; i-- {
		r := chat[i]
		ratio := min(zoom, float64(w)/float64(r.Dx()), float64(available)/float64(r.Dy()))
		sz := image.Pt(max(1, scaled(r.Dx(), ratio)), max(1, scaled(r.Dy(), ratio)))
		if ch+sz.Y+gap > available {
			break
		}
		dims = append(dims, sz)
		ch += sz.Y + gap
		cw = max(cw, sz.X)
	}
	list := badgeImage(f, rows, dpi, w, h-ch, left)
	if len(dims) == 0 {
		return list
	}
	lw, lh := 0, 0
	if list != nil {
		lw, lh = list.Bounds().Dx(), list.Bounds().Dy()
	}
	total := max(lw, cw)
	dst := image.NewRGBA(image.Rect(0, 0, total, lh+ch))
	edge := func(width int) int {
		if left {
			return 0
		}
		return total - width
	}
	if list != nil {
		draw.Draw(dst, list.Bounds().Add(image.Pt(edge(lw), 0)), list, image.Point{}, draw.Src)
	}
	y := lh
	for k := len(dims) - 1; k >= 0; k-- {
		sz := dims[k]
		r := chat[len(chat)-1-k]
		x0 := edge(sz.X)
		y += gap
		for yy := 0; yy < sz.Y; yy++ {
			for xx := 0; xx < sz.X; xx++ {
				c := f.sample(r, (float64(xx)+0.5)/float64(sz.X), (float64(yy)+0.5)/float64(sz.Y))
				dst.SetRGBA(x0+xx, y+yy, color.RGBA(c))
			}
		}
		y += sz.Y
	}
	return dst
}
