package main

import "image"

// The anchor is the centre of the first participant's microphone. Scan only
// this column. The second check looks for Telegram's green speaking status
// beside the avatar so green controls below the list cannot light up a tile.
func speakerRows(pixels []byte, size, anchor image.Point, dpi int) []image.Rectangle {
	if size.X < 80 || size.Y < 24 || len(pixels)/4/size.X < size.Y ||
		!anchor.In(image.Rectangle{Max: size}) {
		return nil
	}
	scale := func(n int) int { return max(1, n*dpi/96) }
	isGreen := func(x, y int) bool {
		i := (y*size.X + x) * 4
		b, g, r := int(pixels[i]), int(pixels[i+1]), int(pixels[i+2])
		return g > 105 && g-r > 28 && g-b > 18
	}
	left := max(0, anchor.X-scale(16))
	right := min(size.X, anchor.X+scale(16)+1)
	onRight := anchor.X > size.X/2
	var result []image.Rectangle
	start, last, greenCount, x0, x1 := -1, 0, 0, right, left
	finish := func() {
		if start < 0 {
			return
		}
		h, w := last-start+1, x1-x0+1
		if h < scale(6) || h > scale(40) || w < scale(3) || w > h*2 || greenCount*100 > 88*w*h {
			return
		}
		// In the compact call layout a row is about three microphone heights.
		center := (start + last) / 2
		half := min(scale(60), max(scale(15), h*14/10))
		// Require green in the name/status area, skipping both avatars and mics.
		tx0, tx1 := scale(57), left-scale(8)
		if !onRight {
			tx0, tx1 = right+scale(8), size.X-scale(57)
		}
		tx0 = max(0, tx0)
		tx1 = min(size.X, tx1)
		textPixels := 0
		for y := center; y < min(size.Y, center+half); y++ {
			for x := tx0; x < tx1; x++ {
				if isGreen(x, y) {
					textPixels++
				}
			}
			if textPixels >= scale(8) {
				break
			}
		}
		if textPixels < scale(8) {
			return
		}
		// Keep the avatar and original name glyphs, including custom emoji and RTL text.
		row := image.Rect(0, max(0, center-half), size.X, min(size.Y, center+half+1))
		if onRight {
			row.Max.X = left
		} else {
			row.Min.X = right
		}
		if !row.Empty() {
			result = append(result, row)
		}
	}
	for y := max(0, anchor.Y-scale(28)); y < size.Y; y++ {
		count := 0
		for x := left; x < right; x++ {
			if isGreen(x, y) {
				count++
				x0 = min(x0, x)
				x1 = max(x1, x)
			}
		}
		if count > 0 {
			if start < 0 {
				start = y
			}
			last = y
			greenCount += count
		} else if start >= 0 && y-last > scale(2) {
			finish()
			start = -1
			greenCount = 0
			x0 = right
			x1 = left
		}
	}
	finish()
	return result
}
