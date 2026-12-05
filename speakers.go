package main

import (
	"bytes"
	"image"
	"image/color"
	"math"
)

type callFrame struct {
	pixels []byte // BGRA from Windows Graphics Capture
	size   image.Point
	stride int // pixels per row for a horizontal view, zero for packed frames
}

func (f callFrame) pixelOffset(x, y int) int {
	return (y*max(f.size.X, f.stride) + x) * 4
}

func (f callFrame) columns(left, right int) callFrame {
	return callFrame{pixels: f.pixels[left*4:], size: image.Pt(right-left, f.size.Y), stride: max(f.size.X, f.stride)}
}

func (f callFrame) at(x, y int) color.NRGBA {
	i := f.pixelOffset(x, y)
	return color.NRGBA{f.pixels[i+2], f.pixels[i+1], f.pixels[i], 255}
}

// The capture consists mostly of flat Qt backgrounds. Compare full BGRA
// pixels with the adjacent pixels using the runtime's vectorized equality.
func (f callFrame) flatLine(left, right, y int) bool {
	row := f.pixels[f.pixelOffset(left, y):f.pixelOffset(right, y)]
	return len(row) < 8 || bytes.Equal(row[4:], row[:len(row)-4])
}

func green(c color.NRGBA) bool {
	return c.G > 105 && int(c.G)-int(c.R) > 28 && int(c.G)-int(c.B) > 18
}

type participant struct {
	avatar, name            image.Rectangle
	background              color.NRGBA
	centerY                 int
	unit                    float64 // Telegram UI scale inferred from the painted mic
	idle, faded, unobserved bool
	haloLevel               int // Visible halo extent (0-3); not an audio amplitude.
}

func distance(a, b color.NRGBA) int {
	return max(abs(int(a.R)-int(b.R)), abs(int(a.G)-int(b.G)), abs(int(a.B)-int(b.B)))
}
func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// The compact Telegram layout uses a 40-unit avatar and a 52-unit row.
// Read just the name above the mic centre, then trim the solid row background.
// Preserve the rendered glyphs, including Persian shaping and emoji.
func (f callFrame) participantAt(mic image.Rectangle) (participant, bool) {
	cy := (mic.Min.Y + mic.Max.Y) / 2
	cx := (mic.Min.X + mic.Max.X) / 2
	unit := float64(mic.Dy()) / 18
	return f.readParticipant(cx, cy, unit, true)
}

func (f callFrame) readParticipant(cx, cy int, unit float64, requireStatus bool) (participant, bool) {
	return f.readParticipantSurface(cx, cy, unit, requireStatus, false)
}

func (f callFrame) readParticipantSurface(cx, cy int, unit float64, requireStatus, faded bool) (participant, bool) {
	s := func(n int) int { return int(math.Round(float64(n) * unit)) }
	leftAvatar := cx > f.size.X/2
	ax := f.size.X - 1 - cx
	if leftAvatar {
		ax += s(4)
	} else {
		ax -= s(4)
	}
	r := s(20)
	avatar := image.Rect(ax-r, cy-r, ax+r, cy+r)
	list := image.Rectangle{Max: f.size}
	if !avatar.In(list) {
		return participant{}, false
	}
	x0, x1 := ax+r+s(2), cx-s(16)
	if !leftAvatar {
		x0, x1 = cx+s(16), ax-r-s(2)
	}
	if x1 <= x0 {
		return participant{}, false
	}
	line := image.Rect(x0, cy-s(23), x1, cy).Intersect(list)
	if line.Empty() {
		return participant{}, false
	}
	// Video tiles also draw a mic in a lower corner. A real member row
	// has clear horizontal space above its name and around its round photo.
	if !f.memberSurface(avatar, line, leftAvatar, unit) {
		return participant{}, false
	}
	// The speaking status is on the baseline below the name in both layouts.
	// Count the dominant text colour. Windows text smoothing and bio emoji
	// can put isolated green pixels inside an otherwise blue listening label.
	statusLine := line
	if leftAvatar {
		statusLine.Max.X = min(line.Max.X, line.Min.X+s(112))
	} else {
		statusLine.Min.X = max(line.Min.X, line.Max.X-s(112))
	}
	hits, other := 0, 0
	first, last := line.Max.X, line.Min.X
	for y := cy + 1; y < min(f.size.Y, cy+s(22)); y++ {
		if f.flatLine(statusLine.Min.X, statusLine.Max.X, y) {
			continue
		}
		for x := statusLine.Min.X; x < statusLine.Max.X; x++ {
			c := f.at(x, y)
			if green(c) {
				hits++
				first = min(first, x)
				last = max(last, x)
			} else if max(c.R, c.G, c.B) > 110 {
				other++
			}
		}
	}
	activeStatus := hits >= max(4, s(8)) && hits > other && last-first >= s(12)
	if requireStatus && !activeStatus {
		return participant{}, false
	}
	// The solid row background occupies a majority of the name band.
	// Select it in one pass without allocating a histogram per member.
	balance := 0
	var bg color.NRGBA
	for y := line.Min.Y; y < line.Max.Y; y += 2 {
		for x := line.Min.X; x < line.Max.X; x += 3 {
			c := f.at(x, y)
			if balance == 0 {
				bg = c
			}
			if c == bg {
				balance++
			} else {
				balance--
			}
		}
	}
	ink := image.Rectangle{Min: line.Max, Max: line.Min}
	threshold := 26
	if faded {
		threshold = 12
	}
	for y := line.Min.Y; y < line.Max.Y; y++ {
		rowBG := bg
		if faded {
			ref := avatar.Min.X - s(3)
			if !leftAvatar {
				ref = avatar.Max.X + s(3)
			}
			rowBG = f.at(ref, y)
		}
		if f.at(line.Min.X, y) == rowBG && f.flatLine(line.Min.X, line.Max.X, y) {
			continue
		}
		for x := line.Min.X; x < line.Max.X; x++ {
			if distance(f.at(x, y), rowBG) > threshold {
				ink.Min.X = min(ink.Min.X, x)
				ink.Max.X = max(ink.Max.X, x+1)
				ink.Min.Y = min(ink.Min.Y, y)
				ink.Max.Y = y + 1
			}
		}
	}
	if ink.Empty() {
		return participant{}, false
	}
	return participant{avatar: avatar, name: ink.Inset(-1).Intersect(line), background: bg, centerY: cy, unit: unit, idle: !activeStatus, faded: faded}, true
}

func (f callFrame) memberSurface(photo, line image.Rectangle, photoLeft bool, unit float64) bool {
	refX := photo.Min.X - scaled(3, unit)
	if !photoLeft {
		refX = photo.Max.X + scaled(3, unit)
	}
	if refX < 0 || refX >= f.size.X {
		return false
	}
	clearLines := 0
	for y := line.Min.Y; y < min(line.Max.Y, line.Min.Y+max(3, scaled(7, unit))); y++ {
		bg := f.at(refX, y)
		matches := 0
		for i := 0; i < 16; i++ {
			x := line.Min.X + (2*i+1)*line.Dx()/32
			if distance(f.at(x, y), bg) <= 14 {
				matches++
			}
		}
		if matches >= 14 {
			clearLines++
		}
	}
	if clearLines < 2 {
		return false
	}
	// A shared desktop can have flat scanlines and a real mic caption.
	// Check that the surrounding row is visible in the portrait corners.
	corners := 0
	inset := max(1, scaled(2, unit))
	for _, y := range []int{photo.Min.Y + inset, photo.Max.Y - 1 - inset} {
		for _, x := range []int{photo.Min.X + inset, photo.Max.X - 1 - inset} {
			if distance(f.at(x, y), f.at(refX, y)) <= 18 {
				corners++
			}
		}
	}
	if corners < 3 {
		return false
	}
	// The photo must stand out from the row somewhere in its interior.
	ink := 0
	for j := 1; j <= 3; j++ {
		y := photo.Min.Y + j*photo.Dy()/4
		bg := f.at(refX, y)
		for i := 1; i <= 3; i++ {
			if distance(f.at(photo.Min.X+i*photo.Dx()/4, y), bg) > 10 {
				ink++
			}
		}
	}
	return ink >= 2
}

// Find individual green components at either edge of the member list. A mic
// has a narrow stem centred below a wider body. The second green mark in its
// status line distinguishes a speaker from decorative icons and call controls.
func (f callFrame) scanMics(area image.Rectangle, dpi int) []participant {
	w, h := area.Dx(), area.Dy()
	mask := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			mask[y*w+x] = green(f.at(x+area.Min.X, y+area.Min.Y))
		}
	}
	join := max(2, 3*dpi/96) // the capsule and cradle are separate strokes
	var out []participant
	var queue []int
	for i, lit := range mask {
		if !lit {
			continue
		}
		mask[i] = false
		queue = append(queue[:0], i)
		x0, y0, x1, y1 := i%w, i/w, i%w, i/w
		for head := 0; head < len(queue); head++ {
			p := queue[head]
			x, y := p%w, p/w
			x0 = min(x0, x)
			y0 = min(y0, y)
			x1 = max(x1, x)
			y1 = max(y1, y)
			for ny := max(0, y-join); ny <= min(h-1, y+join); ny++ {
				for nx := max(0, x-join); nx <= min(w-1, x+join); nx++ {
					j := ny*w + nx
					if mask[j] {
						mask[j] = false
						queue = append(queue, j)
					}
				}
			}
		}
		mw, mh := x1-x0+1, y1-y0+1
		if mh < max(7, 7*dpi/144) || mh > 48*dpi/96 || mw*10 < mh*5 || mw*10 > mh*11 || len(queue)*10 > mw*mh*8 {
			continue
		}
		end0, end1 := x1, x0
		for _, p := range queue {
			if p/w >= y1-max(0, mh/12-1) {
				end0 = min(end0, p%w)
				end1 = max(end1, p%w)
			}
		}
		if (end1-end0+1)*10 > mw*6 || abs(end0+end1-x0-x1) > mw/2 {
			continue
		}
		box := image.Rect(x0, y0, x1+1, y1+1).Add(area.Min)
		cx := (box.Min.X + box.Max.X) / 2
		inset := min(cx, f.size.X-1-cx)
		if inset < mh*3/2 || inset > mh*4 {
			continue
		}
		if p, ok := f.participantAt(box); ok {
			out = append(out, p)
		}
	}
	return out
}

func (f callFrame) speakers(anchor image.Point, dpi int) []participant {
	if f.size.X < 80 || f.size.Y < 24 || len(f.pixels) < f.pixelOffset(f.size.X, f.size.Y-1) || !anchor.In(image.Rectangle{Max: f.size}) {
		return nil
	}
	start := 0
	edge := min(f.size.X/3, 96*dpi/96)
	// The pointer selects the window and list start, not its handedness. A
	// green detail in a portrait can also look like a mic; on the real mic's
	// side the name starts beside the opposite avatar, as in Telegram's layout.
	right := f.scanMics(image.Rect(f.size.X-edge, start, f.size.X, f.size.Y), dpi)
	left := f.scanMics(image.Rect(0, start, edge, f.size.Y), dpi)
	if len(left) == 0 {
		return right
	}
	if len(right) == 0 {
		return left
	}
	alignment := func(ps []participant, avatarOnLeft bool) float64 {
		var sum float64
		for _, p := range ps {
			gap := p.avatar.Min.X - p.name.Max.X
			if avatarOnLeft {
				gap = p.name.Min.X - p.avatar.Max.X
			}
			sum += math.Abs(float64(gap)/p.unit - 11)
		}
		return sum / float64(len(ps))
	}
	if alignment(left, false) < alignment(right, true) {
		return left
	}
	return right
}
