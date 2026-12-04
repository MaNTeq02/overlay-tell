package main

import (
	"math/bits"
	"sort"
	"time"
)

type seenSpeaker struct {
	row participant
	ink uint64
	at  time.Time
}

// A short release delay bridges an animation or a single bad frame. Check
// the name in the current image before retaining a badge: rows can reorder.
func nameInk(f callFrame, p participant) uint64 {
	var sig uint64
	for j := 0; j < 8; j++ {
		for i := 0; i < 8; i++ {
			x := p.name.Min.X + (2*i+1)*p.name.Dx()/16
			y := p.name.Min.Y + (2*j+1)*p.name.Dy()/16
			if distance(f.at(x, y), p.background) > 46 {
				sig |= 1 << uint(8*j+i)
			}
		}
	}
	return sig
}

func updateSpeakers(f callFrame, previous []seenSpeaker, found []participant, now time.Time) ([]seenSpeaker, []participant) {
	next := make([]seenSpeaker, 0, len(found)+len(previous))
	for _, p := range found {
		next = append(next, seenSpeaker{p, nameInk(f, p), now})
	}
	for _, s := range previous {
		if now.Sub(s.at) >= 145*time.Millisecond {
			continue
		}
		sameRow := false
		for _, p := range found {
			if abs(s.row.centerY-p.centerY) <= int(20*p.unit) {
				sameRow = true
				break
			}
		}
		if !sameRow && s.ink != 0 && bits.OnesCount64(s.ink^nameInk(f, s.row)) <= 3 {
			next = append(next, s)
		}
	}
	sort.SliceStable(next, func(i, j int) bool { return next[i].row.centerY < next[j].row.centerY })
	rows := make([]participant, len(next))
	for i, s := range next {
		rows[i] = s.row
	}
	return next, rows
}
