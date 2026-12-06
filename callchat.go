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

	// Over a busy roster, locate the edges of Telegram's translucent
	// message plate before looking at individual text and portrait pixels.
	if r, ok := f.bubbleOverList(bottom, left, right, u); ok && overlapsRoster(r, people) {
		return r, true
	}

	// Locate the sender first. The invite control or a reaction animation
	// can extend far outside a one-line message's actual bounds.
	if top := bottom - s(24); top >= s(50) {
		for x := left + s(2); x < center-s(14); x++ {
			r := image.Rect(x-s(2), top, 2*center-x+s(2), bottom)
			if r.Max.X > right {
				continue
			}
			cy := top + s(12)
			// Both mid-height edges must belong to the same small photo.
			// A partial photo against a list row can satisfy interior samples
			// but would shift the inferred message bounds sideways.
			if distance(f.at(x+s(2), cy), f.at(x-s(1), cy)) < 12 ||
				distance(f.at(x+s(17), cy), f.at(x+s(20), cy)) < 12 {
				continue
			}
			if f.smallPortrait(x, top+s(2), u) && f.messageEnds(r, u) && !overlapsRoster(r, people) {
				return r, true
			}
		}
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
			if !overlapsRoster(r, people) && r.Dx() > s(32) && r.Dy() >= s(19) && f.messageEnds(r, u) {
				return r, true
			}
		}
	}
	return image.Rectangle{}, false
}

func overlapsRoster(r image.Rectangle, people []participant) bool {
	for _, p := range people {
		if r.Overlaps(p.avatar) || r.Overlaps(p.name) {
			return true
		}
	}
	return false
}

// White sender glyphs follow the portrait; the longest text line ends
// just before Telegram's right padding. Dark list labels are not messages.
func (f callFrame) messageEnds(r image.Rectangle, u float64) bool {
	s := func(n int) int { return scaled(n, u) }
	if r.Dx() < s(39) {
		return false
	}
	name, tail := 0, 0
	for y := r.Min.Y + s(3); y < r.Max.Y-s(2); y++ {
		for x := r.Min.X + s(25); x < min(r.Min.X+s(45), r.Max.X-s(5)) && y < r.Min.Y+s(22); x++ {
			c := f.at(x, y)
			if min(c.R, c.G, c.B) > 165 {
				name++
			}
		}
		for x := max(r.Min.X+s(26), r.Max.X-s(21)); x < r.Max.X-s(4); x++ {
			c := f.at(x, y)
			if max(c.R, c.G, c.B) > 172 {
				tail++
			}
		}
		if name >= s(4) && tail >= s(4) {
			return true
		}
	}
	return false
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

// Over the member list Telegram paints a centered dark rounded plate.
// Read both edges on the same scanline. A face match alone can select a
// full-size roster photo and include several unrelated rows in a message.
func (f callFrame) bubbleOverList(bottom, left, right int, u float64) (image.Rectangle, bool) {
	s := func(n int) int { return scaled(n, u) }
	center := f.size.X / 2
	panel := f.at(center, f.size.Y-1-s(4))
	for lines := 1; lines <= 8; lines++ {
		for _, font := range []int{16, 17, 15, 18} {
			top := bottom - max(s(24), s(5+lines*font))
			if top < s(50) {
				continue
			}
			y := top + s(12)
			for x := left + s(3); x < center-s(18); x++ {
				end := 2*center - x
				if end+s(3) >= right {
					continue
				}
				boundary := 0
				for _, dy := range []int{-5, 0, 5} {
					yy := y + s(dy)
					l, r := f.at(x+s(1), yy), f.at(end-s(1), yy)
					outL, outR := f.at(x-s(2), yy), f.at(end+s(2), yy)
					if distance(l, r) <= 8 && distance(l, panel) < 16 &&
						distance(outL, l) > 8 && distance(outL, l) < 45 &&
						distance(outR, r) > 8 && distance(outR, r) < 45 {
						boundary++
					}
				}
				if boundary < 2 || !f.smallPortrait(x+s(2), top+s(2), u) {
					continue
				}
				// The last text line must actually extend down to this bubble.
				ink := 0
				for yy := bottom - s(17); yy < bottom-s(3); yy++ {
					for xx := x + s(25); xx < end-s(5); xx++ {
						c := f.at(xx, yy)
						if max(c.R, c.G, c.B) > 155 {
							ink++
						}
					}
				}
				if ink >= s(6) && f.messageEnds(image.Rect(x, top, end, bottom), u) {
					return image.Rect(x, top, end, bottom), true
				}
			}
			if lines == 1 {
				break
			}
		}
	}
	return image.Rectangle{}, false
}

// Draw the actual sender + message together. This keeps RTL, emoji and custom
// emoji frames intact and never attributes a text to the currently speaking row.
func callOverlayImage(f callFrame, rows []participant, chat []image.Rectangle, dpi, w, h int, left bool, unit float64) *image.RGBA {
	if len(chat) == 0 {
		return badgeImage(f, rows, dpi, w, h, left)
	}
	zoom := 1.15 * float64(dpi) / 96 / unit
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
		sourceWidth := float64(r.Dx()) / unit
		photoColumn := min(24, sourceWidth)
		radius := min(9*zoom*unit, float64(sz.Y)/2, float64(sz.X)/2)
		for yy := 0; yy < sz.Y; yy++ {
			for xx := 0; xx < sz.X; xx++ {
				u, v := (float64(xx)+0.5)/float64(sz.X), (float64(yy)+0.5)/float64(sz.Y)
				sx := u * sourceWidth
				if !left {
					// Move the portrait column to the right while keeping both
					// the profile photo and text oriented as drawn by Telegram.
					sx = math.Mod(sx+photoColumn, sourceWidth)
				}
				c := f.sample(r, sx/sourceWidth, v)
				// Redraw the message on one consistent rounded surface. Keep
				// the sender portrait and coloured glyphs, suppress dim UI
				// showing through Telegram's translucent bubble.
				px, py := float64(xx)+0.5, float64(yy)+0.5
				dx := px - max(radius, min(px, float64(sz.X)-radius))
				dy := py - max(radius, min(py, float64(sz.Y)-radius))
				if dx*dx+dy*dy > radius*radius {
					continue
				}
				sy := v * float64(r.Dy()) / unit
				photo := (sx-12)*(sx-12)+(sy-12)*(sy-12) <= 100
				out := color.RGBA{23, 41, 65, 255}
				if photo || (sx >= 24 && max(c.R, c.G, c.B) > 78) {
					out = color.RGBA(c)
				}
				dst.SetRGBA(x0+xx, y+yy, out)
			}
		}
		y += sz.Y
	}
	return dst
}
