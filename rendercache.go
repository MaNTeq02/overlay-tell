package main

import (
	"hash/maphash"
	"image"
	"slices"
)

type badgeLayout struct {
	dpi, width, height int
	left               bool
	unit               float64
}

// A changing microphone level or an animation in the footer often produces a
// new capture with identical badges. Hash exactly the pixels sampled by the
// renderer. The cached DIB stays usable when only the game position changes.
type badgeSnapshot struct {
	valid  bool
	layout badgeLayout
	rows   []participant
	chat   []image.Rectangle
	pixels uint64
	seed   maphash.Seed
}

func (s *badgeSnapshot) changed(f callFrame, rows []participant, chat []image.Rectangle, layout badgeLayout) bool {
	if s.seed == (maphash.Seed{}) {
		s.seed = maphash.MakeSeed()
	}
	var h maphash.Hash
	h.SetSeed(s.seed)
	addRect := func(r image.Rectangle) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			row := y * f.size.X
			h.Write(f.pixels[(row+r.Min.X)*4 : (row+r.Max.X)*4])
		}
	}
	for _, p := range rows {
		addRect(p.avatar)
		addRect(p.name)
	}
	for _, r := range chat {
		addRect(r)
	}
	sum := h.Sum64()
	if s.valid && s.pixels == sum && s.layout == layout && slices.Equal(s.rows, rows) && slices.Equal(s.chat, chat) {
		return false
	}
	s.pixels, s.layout, s.valid = sum, layout, true
	s.rows = append(s.rows[:0], rows...)
	s.chat = append(s.chat[:0], chat...)
	return true
}
