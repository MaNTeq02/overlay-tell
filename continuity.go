package main

import (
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
