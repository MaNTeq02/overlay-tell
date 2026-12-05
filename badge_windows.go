package main

import (
	"image"
	"unsafe"
)

// UpdateLayeredWindow consumes a single top-down bitmap. No desktop DC
// origin, source-window offset, or WM_PAINT clipping enters the composition.
type layeredBitmap struct {
	dc, bitmap, old uintptr
	data            unsafe.Pointer
	size            image.Point
}

func (b *layeredBitmap) close() {
	if b.old != 0 {
		gdi32.NewProc("SelectObject").Call(b.dc, b.old)
	}
	if b.bitmap != 0 {
		gdi32.NewProc("DeleteObject").Call(b.bitmap)
	}
	if b.dc != 0 {
		gdi32.NewProc("DeleteDC").Call(b.dc)
	}
	*b = layeredBitmap{}
}
func (b *layeredBitmap) resize(size image.Point) bool {
	if b.size == size {
		return true
	}
	b.close()
	b.dc, _, _ = gdi32.NewProc("CreateCompatibleDC").Call(0)
	if b.dc == 0 {
		return false
	}
	header := bitmapHeader{size: 40, width: int32(size.X), height: -int32(size.Y), planes: 1, depth: 32}
	b.bitmap, _, _ = gdi32.NewProc("CreateDIBSection").Call(b.dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&b.data)), 0, 0)
	if b.bitmap == 0 || b.data == nil {
		b.close()
		return false
	}
	b.old, _, _ = gdi32.NewProc("SelectObject").Call(b.dc, b.bitmap)
	if b.old == 0 {
		b.close()
		return false
	}
	b.size = size
	return true
}
func (b *layeredBitmap) upload(hwnd uintptr, img *image.RGBA) bool {
	size := img.Bounds().Size()
	if !b.resize(size) {
		return false
	}
	dst := unsafe.Slice((*byte)(b.data), len(img.Pix))
	for i := 0; i < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = img.Pix[i+2], img.Pix[i+1], img.Pix[i], img.Pix[i+3]
	}
	dim := point{int32(size.X), int32(size.Y)}
	origin := point{}
	blendFn := [4]byte{0, 0, 255, 1} // AC_SRC_OVER, constant alpha, AC_SRC_ALPHA
	ok, _, _ := user32.NewProc("UpdateLayeredWindow").Call(hwnd, 0, 0, uintptr(unsafe.Pointer(&dim)),
		b.dc, uintptr(unsafe.Pointer(&origin)), 0, uintptr(unsafe.Pointer(&blendFn[0])), 2)
	return ok != 0
}
