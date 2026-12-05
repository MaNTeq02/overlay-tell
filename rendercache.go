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
}

func badgeDigest(seed maphash.Seed, f callFrame, rows []participant, chat []image.Rectangle) uint64 {
	var h maphash.Hash
	h.SetSeed(seed)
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
	return h.Sum64()
}
func (s *badgeSnapshot) matches(sum uint64, rows []participant, chat []image.Rectangle, layout badgeLayout) bool {
	return s.valid && s.pixels == sum && s.layout == layout && slices.Equal(s.rows, rows) && slices.Equal(s.chat, chat)
}
func (s *badgeSnapshot) store(sum uint64, rows []participant, chat []image.Rectangle, layout badgeLayout) {
	s.pixels, s.layout, s.valid = sum, layout, true
	s.rows = append(s.rows[:0], rows...)
	s.chat = append(s.chat[:0], chat...)
}

// Keep one alternate composition for rapid speaking/silence transitions.
// The source digest includes sender photos, names and message pixels.
type badgeCompositor struct {
	seed               maphash.Seed
	current, alternate badgeSnapshot
	image, other       *image.RGBA
}

func (c *badgeCompositor) render(f callFrame, rows []participant, chat []image.Rectangle, layout badgeLayout) (*image.RGBA, bool) {
	// Fill the spare snapshot only after comparing the current frame. Save
	// metadata in independent backing slices before the next update.
	if c.seed == (maphash.Seed{}) {
		c.seed = maphash.MakeSeed()
	}
	sum := badgeDigest(c.seed, f, rows, chat)
	if c.current.matches(sum, rows, chat, layout) {
		return c.image, false
	}
	hit := c.alternate.matches(sum, rows, chat, layout)
	c.current, c.alternate = c.alternate, c.current
	c.image, c.other = c.other, c.image
	if !hit {
		c.current.store(sum, rows, chat, layout)
		c.image = callOverlayImage(f, rows, chat, layout.dpi, layout.width, layout.height, layout.left, layout.unit)
	}
	return c.image, true
}
