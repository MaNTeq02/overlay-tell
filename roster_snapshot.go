package main

import (
	"image"
	"math/bits"
	"slices"
	"time"
)

type rosterIdentity struct {
	photo, name uint64
	nameWidth   int
}

func rosterKey(f callFrame, p participant) rosterIdentity {
	var key rosterIdentity
	inkThreshold := 30
	if p.faded {
		inkThreshold = 16
	}
	for y := 0; y < 8; y++ {
		v := (float64(y) + 0.5) / 8
		for x := 0; x < 8; x++ {
			u := (float64(x) + 0.5) / 9
			a, b := f.sample(p.avatar, u, v), f.sample(p.avatar, u+1.0/9, v)
			key.photo <<= 1
			if int(a.R)+int(a.G)+int(a.B) > int(b.R)+int(b.G)+int(b.B) {
				key.photo |= 1
			}
			key.name <<= 1
			c := f.sample(p.name, (float64(x)+0.5)/8, v)
			if distance(c, p.background) > inkThreshold {
				key.name |= 1
			}
		}
	}
	key.nameWidth = scaled(p.name.Dx(), 1/p.unit)
	return key
}

func (k rosterIdentity) similar(other rosterIdentity) bool {
	return abs(k.nameWidth-other.nameWidth) <= 5 && bits.OnesCount64(k.name^other.name) <= 14 &&
		bits.OnesCount64(k.photo^other.photo) <= 10
}

type savedMember struct {
	key   rosterIdentity
	frame callFrame
	row   participant
}

func saveMember(f callFrame, p participant, key rosterIdentity) savedMember {
	bounds := p.avatar.Union(p.name)
	size := bounds.Size()
	out := callFrame{make([]byte, size.X*size.Y*4), size}
	copyFrame(out, f, bounds, image.Point{})
	p.avatar = p.avatar.Sub(bounds.Min)
	p.name = p.name.Sub(bounds.Min)
	p.idle, p.haloLevel, p.unobserved = true, 0, true
	return savedMember{key, out, p}
}

func copyFrame(dst, src callFrame, r image.Rectangle, at image.Point) {
	for y := 0; y < r.Dy(); y++ {
		from := ((r.Min.Y+y)*src.size.X + r.Min.X) * 4
		to := ((at.Y+y)*dst.size.X + at.X) * 4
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
	for _, row := range rows {
		key := rosterKey(frame, row)
		index := slices.IndexFunc(members, func(member savedMember) bool { return key.similar(member.key) })
		if index < 0 {
			members = append(members, saveMember(frame, row, key))
		} else if members[index].row.faded && !row.faded {
			members[index] = saveMember(frame, row, key)
		}
	}
	return members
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
	atlas := callFrame{s.atlas.pixels[:length], image.Pt(width, height)}
	copyFrame(atlas, f, image.Rectangle{Max: f.size}, image.Point{})
	out := make([]participant, 0, len(selected))
	y := f.size.Y
	for _, m := range selected {
		j := slices.IndexFunc(keys, func(k rosterIdentity) bool { return k.similar(m.key) })
		if j >= 0 {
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
