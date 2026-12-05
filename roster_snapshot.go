package main

import (
	"image"
	"math/bits"
	"time"
)

type rosterIdentity struct {
	photo     uint64
	name      [64]uint8
	nameWidth int
}

func rosterKey(f callFrame, p participant) rosterIdentity {
	var key rosterIdentity
	// Ignore the animated border. Sample the center with short averages
	// so a one-pixel change in the microphone bounds cannot shift the hash.
	for y := 0; y < 8; y++ {
		v := 0.21 + (float64(y)+0.5)*0.58/8
		for x := 0; x < 8; x++ {
			u := 0.21 + (float64(x)+0.5)*0.58/9
			level := func(x float64) int {
				total := 0
				for _, dy := range []float64{-0.035, 0, 0.035} {
					c := f.sample(p.avatar, x, v+dy)
					total += int(c.R) + int(c.G) + int(c.B)
				}
				return total
			}
			key.photo <<= 1
			if level(u) > level(u+0.58/9) {
				key.photo |= 1
			}
		}
	}
	key.name, key.nameWidth = rosterNameKey(f, p)
	return key
}

func rosterNameKey(f callFrame, p participant) ([64]uint8, int) {
	var signature [64]uint8
	threshold := 30
	if p.faded {
		threshold = 16
	}
	// Integrate glyph coverage, so tiny text or a changed crop boundary
	// cannot alias into a completely different pattern.
	var ink, area [64]int
	for y := p.name.Min.Y; y < p.name.Max.Y; y++ {
		row := 8 * ((y - p.name.Min.Y) * 8 / p.name.Dy())
		for x := p.name.Min.X; x < p.name.Max.X; x++ {
			i := row + (x-p.name.Min.X)*8/p.name.Dx()
			area[i]++
			if distance(f.at(x, y), p.background) > threshold {
				ink[i]++
			}
		}
	}
	for i, n := range area {
		if n > 0 {
			signature[i] = uint8(16 * ink[i] / n)
		}
	}

	return signature, scaled(p.name.Dx(), 1/p.unit)
}

// Match the best candidate using both regions. Tolerate a wider text crop
// only when the central portrait and the name strokes both agree.
func (k rosterIdentity) match(other rosterIdentity) (int, bool) {
	width := abs(k.nameWidth - other.nameWidth)
	name := 0
	for i, n := range k.name {
		name += abs(int(n) - int(other.name[i]))
	}
	photo := bits.OnesCount64(k.photo ^ other.photo)
	ok := (width <= 6 && name <= 170 && photo <= 20) ||
		(width <= 5 && name <= 75 && photo <= 30) ||
		(width <= min(15, 6+min(k.nameWidth, other.nameWidth)/8) && name <= 200 && photo <= 9)
	return width*4 + name/2 + photo*2, ok
}

func (k rosterIdentity) similar(other rosterIdentity) bool {
	_, ok := k.match(other)
	return ok
}

type savedMember struct {
	key   rosterIdentity
	frame callFrame
	row   participant
}

func saveMember(f callFrame, p participant, key rosterIdentity) savedMember {
	bounds := p.avatar.Union(p.name)
	size := bounds.Size()
	out := callFrame{pixels: make([]byte, size.X*size.Y*4), size: size}
	copyFrame(out, f, bounds, image.Point{})
	p.avatar = p.avatar.Sub(bounds.Min)
	p.name = p.name.Sub(bounds.Min)
	p.idle, p.haloLevel, p.unobserved = true, 0, true
	return savedMember{key, out, p}
}

func copyFrame(dst, src callFrame, r image.Rectangle, at image.Point) {
	for y := 0; y < r.Dy(); y++ {
		from := src.pixelOffset(r.Min.X, r.Min.Y+y)
		to := dst.pixelOffset(at.X, at.Y+y)
		copy(dst.pixels[to:to+r.Dx()*4], src.pixels[from:from+r.Dx()*4])
	}
}

type rosterSnapshot struct {
	members          []savedMember
	offset, pageSize int
	scanner          rosterScan
	atlas            callFrame
	complete         bool
}

type rosterMark struct {
	key rosterIdentity
	y   int
}

const rosterObservationTimeout = 8 * time.Second

type rosterScan struct {
	phase       int // 1: seek top, 2: collect downward, 3: return to top
	until, next time.Time
	unchanged   int
	movedDown   bool
	last        []rosterMark
	found       []savedMember
}

func (s *rosterScan) advance(now time.Time, f callFrame, rows []participant) (wheel int16, done bool) {
	if s.phase == 0 || now.Before(s.next) {
		return 0, false
	}
	if !now.Before(s.until) {
		return 0, true
	}
	if len(rows) == 0 {
		return 0, false
	}
	s.until = now.Add(rosterObservationTimeout)
	marks := make([]rosterMark, len(rows))
	for i, p := range rows {
		marks[i] = rosterMark{rosterKey(f, p), p.centerY}
	}
	same := len(marks) == len(s.last)
	if same {
		for i, m := range marks {
			if abs(m.y-s.last[i].y) > 2 || !m.key.similar(s.last[i].key) {
				same = false
				break
			}
		}
	}
	s.last = marks
	if same {
		s.unchanged++
	} else {
		s.unchanged = 0
	}
	if s.phase == 1 && s.unchanged >= 2 {
		s.phase = 2
		s.unchanged = 0
	}
	if s.phase == 2 {
		s.movedDown = s.movedDown || !same
		s.found = collectMembers(s.found, f, rows)
		if s.unchanged >= 3 {
			s.phase = 3
			s.unchanged = 0
		}
	} else if s.phase == 3 && s.unchanged >= 2 {
		s.phase = 4
		return 0, true
	}
	wait := 240 * time.Millisecond
	wheel = 480
	if s.phase == 2 {
		wheel = -40
		if same {
			wait = 430 * time.Millisecond
		}
	}
	s.next = now.Add(wait)
	return wheel, false
}

func collectMembers(members []savedMember, frame callFrame, rows []participant) []savedMember {
	keys := make([]rosterIdentity, len(members))
	for i, member := range members {
		keys[i] = member.key
	}
	used := make([]bool, len(keys))
	for _, row := range rows {
		key := rosterKey(frame, row)
		index := bestRosterMatch(key, keys, used)
		if index < 0 {
			members = append(members, saveMember(frame, row, key))
			continue
		}
		used[index] = true
		if members[index].row.faded && !row.faded {
			members[index] = saveMember(frame, row, key)
		}
	}
	return members
}

func bestRosterMatch(key rosterIdentity, candidates []rosterIdentity, used []bool) int {
	index, best := -1, 512
	for i, candidate := range candidates {
		if score, ok := key.match(candidate); !used[i] && ok && score < best {
			index, best = i, score
		}
	}
	return index
}

// Append only the selected snapshot page to the current capture. The
// existing renderer can then draw saved portraits and live rows together.
func (s *rosterSnapshot) page(f callFrame, live []participant, size int) (callFrame, []participant) {
	if len(s.members) == 0 {
		return f, live
	}
	s.pageSize = size
	s.offset = min(s.offset, len(s.members)-1)
	start, end := s.offset, min(s.offset+size, len(s.members))
	keys := make([]rosterIdentity, len(live))
	for i, p := range live {
		keys[i] = rosterKey(f, p)
	}
	width, height := f.size.X, f.size.Y
	selected := s.members[start:end]
	for _, m := range selected {
		width = max(width, m.frame.size.X)
		height += m.frame.size.Y
	}
	length := width * height * 4
	if cap(s.atlas.pixels) < length {
		s.atlas.pixels = make([]byte, length)
	}
	atlas := callFrame{pixels: s.atlas.pixels[:length], size: image.Pt(width, height)}
	copyFrame(atlas, f, image.Rectangle{Max: f.size}, image.Point{})
	out := make([]participant, 0, len(selected))
	y := f.size.Y
	used := make([]bool, len(keys))
	for _, m := range selected {
		j := bestRosterMatch(m.key, keys, used)
		if j >= 0 {
			used[j] = true
			out = append(out, live[j])
			continue
		}
		copyFrame(atlas, m.frame, image.Rectangle{Max: m.frame.size}, image.Pt(0, y))
		row := m.row
		row.avatar = row.avatar.Add(image.Pt(0, y))
		row.name = row.name.Add(image.Pt(0, y))
		out = append(out, row)
		y += m.frame.size.Y
	}
	return atlas, out
}
