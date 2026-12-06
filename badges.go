package main

import (
	"image"
	"image/color"
	"math"
)

// badgeImage is also used in pixel tests. Its canvas is transparent and each
// nameplate is sized to its own glyphs. All output uses premultiplied RGBA.
func badgeImage(f callFrame, people []participant, dpi, maxWidth, maxHeight int, leftEdge bool) *image.RGBA {
	if len(people) == 0 || maxWidth < 64 || maxHeight < 32 {
		return nil
	}
	scale := float64(dpi) / 96
	dp := func(x float64) int { return max(1, int(math.Round(x*scale))) }
	height, gap := dp(42), dp(5)
	if maxWidth <= height+dp(32) || maxHeight < height {
		return nil
	}
	people = people[:min(len(people), (maxHeight+gap)/(height+gap))]
	type layout struct{ width, nameW, nameH int }
	sizes := make([]layout, len(people))
	width := 0
	for i, p := range people {
		zoom := 1.13 * scale / p.unit
		zoom = min(zoom, float64(maxWidth-height-dp(31))/float64(p.name.Dx()), float64(dp(30))/float64(p.name.Dy()))
		w, h := max(1, int(math.Round(float64(p.name.Dx())*zoom))), max(1, int(math.Round(float64(p.name.Dy())*zoom)))
		sizes[i] = layout{height + dp(31) + w, w, h}
		width = max(width, sizes[i].width)
	}
	dst := image.NewRGBA(image.Rect(0, 0, width, (height+gap)*len(people)-gap))
	for i, p := range people {
		l := sizes[i]
		top, left := i*(height+gap), width-l.width
		if leftEdge {
			left = 0
		}
		cx, cy := float64(left+l.width)-float64(height)/2, float64(top)+float64(height)/2
		if leftEdge {
			cx = float64(left) + float64(height)/2
		}
		photoRadius := float64(dp(16))
		plate := color.NRGBA{19, 32, 51, 246}
		border := color.NRGBA{42, 60, 85, 250}
		ring, bars := color.NRGBA{89, 229, 171, 255}, color.NRGBA{118, 229, 196, 255}
		if p.idle {
			ring = color.NRGBA{115, 134, 157, 255}
			bars = color.NRGBA{145, 161, 181, 255}
		}
		rad := float64(dp(9))
		topEdge, bottomEdge := float64(top+dp(4))+rad, float64(top+height-dp(4))-rad
		plateLeft, plateRight := float64(left)+rad, cx
		if leftEdge {
			plateLeft, plateRight = cx, float64(left+l.width)-rad
		}
		for y := top; y < top+height; y++ {
			for x := left; x < left+l.width; x++ {
				px, py := float64(x)+0.5, float64(y)+0.5
				// A short rounded label meets an independently outlined photo.
				dx := px - max(plateLeft, min(px, plateRight))
				dy := py - max(topEdge, min(py, bottomEdge))
				distance := math.Sqrt(dx*dx + dy*dy)
				blend(dst, x, y, border, clamp01(rad+0.5-distance))
				blend(dst, x, y, plate, clamp01(rad-0.5-distance))
				dx, dy = px-cx, py-cy
				if math.Abs(dx) > photoRadius+3*scale+1 {
					continue
				}
				dist := math.Sqrt(dx*dx + dy*dy)
				blend(dst, x, y, ring, clamp01(photoRadius+2.5*scale+0.5-dist))
				blend(dst, x, y, color.NRGBA{14, 29, 39, 255}, clamp01(photoRadius+1*scale+0.5-dist))
				if dist < photoRadius+0.5 {
					u := (px - cx + photoRadius) / (2 * photoRadius)
					v := (py - cy + photoRadius) / (2 * photoRadius)
					blend(dst, x, y, f.sample(p.avatar, u, v), clamp01(photoRadius+0.5-dist))
				}
			}
		}
		levels := [3]float64{5, 12, 8}
		if p.haloLevel > 0 {
			pulse := float64(p.haloLevel)
			levels = [3]float64{4 + pulse, 6 + 3*pulse, 4 + 2*pulse}
		}
		if p.idle {
			levels = [3]float64{3, 3, 3}
		}
		for k, bar := range levels {
			if p.unobserved {
				break
			}
			h := dp(bar)
			x := left + dp(8) + k*dp(3)
			if leftEdge {
				x = left + l.width - dp(9) - k*dp(3)
			}
			for y := (height - h) / 2; y < (height-h)/2+h; y++ {
				for xx := x; xx < x+dp(1.5); xx++ {
					blend(dst, xx, top+y, bars, 1)
				}
			}
		}
		x0, y0 := left+dp(23), top+(height-l.nameH)/2
		if leftEdge {
			x0 = left + height + dp(8)
		}
		opacityScale, inkThreshold := 174.0, 5.0
		if p.faded {
			opacityScale, inkThreshold = 75, 10
		}
		for y := 0; y < l.nameH; y++ {
			for x := 0; x < l.nameW; x++ {
				c := f.sample(p.name, (float64(x)+0.5)/float64(l.nameW), (float64(y)+0.5)/float64(l.nameH))
				// Recover an ink mask from Telegram's background; keep coloured
				// emoji, and render ordinary light or dark text in high contrast.
				d := float64(distance(c, p.background))
				if d < inkThreshold {
					continue
				}
				ink := color.NRGBA{248, 250, 255, 255}
				if int(max(c.R, c.G, c.B))-int(min(c.R, c.G, c.B)) > 68 && d > 85 {
					ink = c
				}
				blend(dst, x0+x, y0+y, ink, clamp01(d/opacityScale))
			}
		}
	}
	return dst
}

func clamp01(v float64) float64 { return min(1, max(0, v)) }

func (f callFrame) sample(r image.Rectangle, u, v float64) color.NRGBA {
	sx := max(float64(r.Min.X), min(float64(r.Max.X-1), float64(r.Min.X)+u*float64(r.Dx())-0.5))
	sy := max(float64(r.Min.Y), min(float64(r.Max.Y-1), float64(r.Min.Y)+v*float64(r.Dy())-0.5))
	x, y := int(sx), int(sy)
	dx, dy := sx-float64(x), sy-float64(y)
	c0, c1 := f.at(x, y), f.at(min(x+1, r.Max.X-1), y)
	c2, c3 := f.at(x, min(y+1, r.Max.Y-1)), f.at(min(x+1, r.Max.X-1), min(y+1, r.Max.Y-1))
	mix := func(a, b, c, d uint8) uint8 {
		return uint8((float64(a)*(1-dx)+float64(b)*dx)*(1-dy) + (float64(c)*(1-dx)+float64(d)*dx)*dy + 0.5)
	}
	return color.NRGBA{mix(c0.R, c1.R, c2.R, c3.R), mix(c0.G, c1.G, c2.G, c3.G), mix(c0.B, c1.B, c2.B, c3.B), 255}
}

func blend(dst *image.RGBA, x, y int, c color.NRGBA, coverage float64) {
	a := uint32(float64(c.A)*coverage + 0.5)
	if a == 0 {
		return
	}
	i := dst.PixOffset(x, y)
	p := dst.Pix[i : i+4]
	p[0] = uint8((uint32(c.R)*a + uint32(p[0])*(255-a) + 127) / 255)
	p[1] = uint8((uint32(c.G)*a + uint32(p[1])*(255-a) + 127) / 255)
	p[2] = uint8((uint32(c.B)*a + uint32(p[2])*(255-a) + 127) / 255)
	p[3] = uint8(a + (uint32(p[3])*(255-a)+127)/255)
}

// Reserve the same space for chat as the card compositor, so advancing a
// page never silently skips members hidden below the edge of the display.
func rosterPageCapacity(dpi, height int, hasChat bool) int {
	scale := float64(dpi) / 96
	gap := max(1, scaled(5, scale))
	card := max(1, scaled(42, scale))
	if hasChat {
		height = max(card+gap, height/2)
	}
	return max(1, (height+gap)/(card+gap))
}
