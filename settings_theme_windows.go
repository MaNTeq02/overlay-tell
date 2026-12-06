package main

import (
	"syscall"
	"unsafe"
)

const (
	settingsWidth  = 536
	settingsHeight = 552
	settingsStyle  = 0x02CA0000 // caption, system menu, minimize and clipped children

	baseColor    = 0x23150c // COLORREF values are BGR.
	panelColor   = 0x332013
	borderColor  = 0x553c2a
	textColor    = 0xfff8f4
	mutedColor   = 0xd7c0aa
	accentColor  = 0xc4e576
	buttonColor  = 0x503622
	primaryColor = 0x485518
)

var mainTheme *settingsTheme

type settingsControl struct {
	handle uintptr
	bounds rect
	font   int
}

type settingsTheme struct {
	window    uintptr
	dpi       int32
	nativeDPI int32
	dark      bool
	controls  []settingsControl
	brushes   map[uintptr]uintptr
	pens      map[uintptr]uintptr
	fonts     [3]uintptr
}

type drawItem struct {
	controlType, controlID, itemID, action, state uint32
	item, dc                                      uintptr
	bounds                                        rect
	data                                          uintptr
}

type paintInfo struct {
	dc        uintptr
	erase     int32
	bounds    rect
	restore   int32
	incUpdate int32
	reserved  [32]byte
}

var settingsSections = []rect{
	{20, 72, 516, 230},
	{20, 241, 516, 352},
	{20, 363, 516, 488},
	{20, 500, 516, 545},
}

func logicalPixels(value, dpi int32) int32 {
	return (value*dpi + 48) / 96
}

func (theme *settingsTheme) pixels(bounds rect) rect {
	return rect{
		logicalPixels(bounds.left, theme.dpi), logicalPixels(bounds.top, theme.dpi),
		logicalPixels(bounds.right, theme.dpi), logicalPixels(bounds.bottom, theme.dpi),
	}
}

func createSettingsTheme(hwnd uintptr) *settingsTheme {
	dpi := uintptr(96)
	if getDPI := user32.NewProc("GetDpiForWindow"); getDPI.Find() == nil {
		if value, _, _ := getDPI.Call(hwnd); value != 0 {
			dpi = value
		}
	}
	contrast := struct {
		size, flags uint32
		scheme      *uint16
	}{}
	contrast.size = uint32(unsafe.Sizeof(contrast))
	user32.NewProc("SystemParametersInfoW").Call(0x0042, uintptr(contrast.size),
		uintptr(unsafe.Pointer(&contrast)), 0) // SPI_GETHIGHCONTRAST
	theme := &settingsTheme{
		window: hwnd, nativeDPI: int32(dpi), dark: contrast.flags&1 == 0,
		brushes: make(map[uintptr]uintptr), pens: make(map[uintptr]uintptr),
	}
	if theme.dark {
		setAttribute := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
		if setAttribute.Find() == nil {
			dark := int32(1)
			if result, _, _ := setAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4); result != 0 {
				setAttribute.Call(hwnd, 19, uintptr(unsafe.Pointer(&dark)), 4)
			}
		}
	}
	work := settingsWorkArea(hwnd, nil)
	theme.dpi = settingsDensity(theme.nativeDPI, work)
	theme.updateFonts()
	theme.resize(nil, work)
	return theme
}

func (theme *settingsTheme) updateFonts() {
	for role, size := range []int32{14, 17, 23} {
		weight := uintptr(400)
		if role > 0 {
			weight = 600
		}
		height := -logicalPixels(size, theme.dpi)
		theme.fonts[role], _, _ = gdi32.NewProc("CreateFontW").Call(uintptr(height), 0, 0, 0, weight,
			0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(utf16("Segoe UI"))))
	}
}

func (theme *settingsTheme) font(role int) uintptr {
	if font := theme.fonts[role]; font != 0 {
		return font
	}
	font, _, _ := gdi32.NewProc("GetStockObject").Call(17)
	return font
}

func settingsWorkArea(hwnd uintptr, suggested *rect) rect {
	monitor, _, _ := monitorFromWindow.Call(hwnd, 2)
	if suggested != nil {
		monitor, _, _ = user32.NewProc("MonitorFromRect").Call(uintptr(unsafe.Pointer(suggested)), 2)
	}
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return rect{}
	}
	return info.work
}

func settingsDensity(dpi int32, work rect) int32 {
	if work.right <= work.left || work.bottom <= work.top {
		return dpi
	}
	// Leave room for the native title bar and frame on short displays.
	width := (work.right - work.left - logicalPixels(20, dpi)) * 96 / settingsWidth
	height := (work.bottom - work.top - logicalPixels(48, dpi)) * 96 / settingsHeight
	return max(64, min(dpi, width, height))
}

func (theme *settingsTheme) resize(suggested *rect, work rect) {
	bounds := theme.pixels(rect{0, 0, settingsWidth, settingsHeight})
	adjust := user32.NewProc("AdjustWindowRectExForDpi")
	if adjust.Find() == nil {
		adjust.Call(uintptr(unsafe.Pointer(&bounds)), settingsStyle, 0, 0, uintptr(theme.nativeDPI))
	} else {
		user32.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&bounds)), settingsStyle, 0, 0)
	}
	flags := uintptr(0x14) // SWP_NOZORDER | SWP_NOACTIVATE
	var current rect
	if suggested == nil {
		user32.NewProc("GetWindowRect").Call(theme.window, uintptr(unsafe.Pointer(&current)))
		suggested = &current
	}
	x, y := suggested.left, suggested.top
	width, height := bounds.right-bounds.left, bounds.bottom-bounds.top
	if work.right > work.left && work.bottom > work.top {
		x = max(work.left, min(x, work.right-width))
		y = max(work.top, min(y, work.bottom-height))
	}
	setWindowPos.Call(theme.window, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), flags)
}

func (theme *settingsTheme) changeDPI(dpi int32, suggested *rect) {
	if dpi == 0 || dpi == theme.nativeDPI {
		return
	}
	theme.nativeDPI = dpi
	work := settingsWorkArea(theme.window, suggested)
	theme.dpi = settingsDensity(dpi, work)
	oldFonts := theme.fonts
	theme.updateFonts()
	theme.resize(suggested, work)
	for _, control := range theme.controls {
		bounds := theme.pixels(control.bounds)
		user32.NewProc("MoveWindow").Call(control.handle, uintptr(bounds.left), uintptr(bounds.top),
			uintptr(bounds.right-bounds.left), uintptr(bounds.bottom-bounds.top), 1)
		sendControl(control.handle, 0x0030, theme.font(control.font), 1)
	}
	for _, font := range oldFonts {
		if font != 0 {
			gdi32.NewProc("DeleteObject").Call(font)
		}
	}
	user32.NewProc("InvalidateRect").Call(theme.window, 0, 1)
}

func (theme *settingsTheme) setFont(handle uintptr, role int) {
	for index := range theme.controls {
		if theme.controls[index].handle == handle {
			theme.controls[index].font = role
			sendControl(handle, 0x0030, theme.font(role), 1)
			return
		}
	}
}

func (theme *settingsTheme) close() {
	deleteObject := gdi32.NewProc("DeleteObject")
	for _, font := range theme.fonts {
		if font != 0 {
			deleteObject.Call(font)
		}
	}
	for _, brush := range theme.brushes {
		deleteObject.Call(brush)
	}
	for _, pen := range theme.pens {
		deleteObject.Call(pen)
	}
}

func (theme *settingsTheme) brush(color uintptr) uintptr {
	if theme.brushes[color] == 0 {
		theme.brushes[color], _, _ = gdi32.NewProc("CreateSolidBrush").Call(color)
	}
	return theme.brushes[color]
}

func (theme *settingsTheme) pen(color uintptr) uintptr {
	if theme.pens[color] == 0 {
		theme.pens[color], _, _ = gdi32.NewProc("CreatePen").Call(0, 1, color)
	}
	return theme.pens[color]
}

func (theme *settingsTheme) rounded(dc uintptr, bounds rect, radius int32, fill, border uintptr) {
	selectObject := gdi32.NewProc("SelectObject")
	oldBrush, _, _ := selectObject.Call(dc, theme.brush(fill))
	oldPen, _, _ := selectObject.Call(dc, theme.pen(border))
	corner := uintptr(logicalPixels(radius*2, theme.dpi))
	gdi32.NewProc("RoundRect").Call(dc, uintptr(bounds.left), uintptr(bounds.top),
		uintptr(bounds.right), uintptr(bounds.bottom), corner, corner)
	selectObject.Call(dc, oldPen)
	selectObject.Call(dc, oldBrush)
}

func fillRect(dc uintptr, bounds *rect, brush uintptr) {
	user32.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(bounds)), brush)
}

func (theme *settingsTheme) paint() {
	var client rect
	user32.NewProc("GetClientRect").Call(theme.window, uintptr(unsafe.Pointer(&client)))
	var info paintInfo
	dc, _, _ := user32.NewProc("BeginPaint").Call(theme.window, uintptr(unsafe.Pointer(&info)))
	fillRect(dc, &client, theme.brush(baseColor))
	for _, bounds := range settingsSections {
		theme.rounded(dc, theme.pixels(bounds), 12, panelColor, borderColor)
	}
	for _, bounds := range []rect{{508, 23, 512, 46}, {492, 518, 499, 525}} {
		bounds = theme.pixels(bounds)
		fillRect(dc, &bounds, theme.brush(accentColor))
	}
	user32.NewProc("EndPaint").Call(theme.window, uintptr(unsafe.Pointer(&info)))
}

func (theme *settingsTheme) drawButton(item *drawItem) {
	bounds := item.bounds
	boxBackground := uintptr(panelColor)
	if item.controlID == updateID {
		boxBackground = baseColor
	}
	fillRect(item.dc, &bounds, theme.brush(boxBackground))
	fill, border, ink := uintptr(buttonColor), uintptr(borderColor), uintptr(textColor)
	if item.controlID == hybridRosterID {
		fill, border = primaryColor, 0x669340
	}
	if item.state&0x0001 != 0 { // ODS_SELECTED
		fill = 0x453222
	} else if item.state&0x0040 != 0 { // ODS_HOTLIGHT
		fill = 0x63442c
	}
	if item.state&0x0010 != 0 { // ODS_FOCUS
		border = accentColor
	}
	if item.state&0x0004 != 0 { // ODS_DISABLED
		fill, border, ink = panelColor, borderColor, 0xaf967e
	}
	theme.rounded(item.dc, bounds, 7, fill, border)

	var label [256]uint16
	user32.NewProc("GetWindowTextW").Call(item.item, uintptr(unsafe.Pointer(&label[0])), uintptr(len(label)))
	inset := logicalPixels(7, theme.dpi)
	bounds.left += inset
	bounds.right -= inset
	selectObject := gdi32.NewProc("SelectObject")
	oldFont, _, _ := selectObject.Call(item.dc, theme.font(0))
	gdi32.NewProc("SetBkMode").Call(item.dc, 1)
	gdi32.NewProc("SetTextColor").Call(item.dc, ink)
	// Center, single line, end ellipsis, and literal ampersands.
	user32.NewProc("DrawTextW").Call(item.dc, uintptr(unsafe.Pointer(&label[0])), ^uintptr(0),
		uintptr(unsafe.Pointer(&bounds)), 0x28825)
	selectObject.Call(item.dc, oldFont)
}

func (theme *settingsTheme) controlColors(dc, child uintptr, msg uintptr) uintptr {
	color, ink := uintptr(panelColor), uintptr(textColor)
	if msg != 0x0138 { // edit or combo list
		color = 0x2c1b10
	}
	for _, control := range theme.controls {
		if control.handle != child {
			continue
		}
		if control.bounds.top < settingsSections[0].top {
			color = baseColor
		}
		if control.font == 1 {
			ink = accentColor
		} else if child == statusLabel || child == settingsWarning {
			ink = mutedColor
		}
		break
	}
	gdi32.NewProc("SetBkMode").Call(dc, 1)
	gdi32.NewProc("SetBkColor").Call(dc, color)
	gdi32.NewProc("SetTextColor").Call(dc, ink)
	return theme.brush(color)
}

func (theme *settingsTheme) handle(msg, w, l uintptr) (uintptr, bool) {
	if !theme.dark {
		return 0, false
	}
	switch msg {
	case 0x000f: // WM_PAINT
		theme.paint()
		return 0, true
	case 0x0014: // WM_ERASEBKGND
		return 1, true
	case 0x002b: // WM_DRAWITEM
		item := (*drawItem)(unsafe.Pointer(l))
		if item != nil && item.controlType == 4 { // ODT_BUTTON
			theme.drawButton(item)
			return 1, true
		}
	case 0x0133, 0x0134, 0x0138: // WM_CTLCOLOR for edit, list and static controls
		return theme.controlColors(w, l, msg), true
	}
	return 0, false
}
