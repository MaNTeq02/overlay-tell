//go:build windows

package main

import (
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32                   = syscall.NewLazyDLL("user32.dll")
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	gdi32                    = syscall.NewLazyDLL("gdi32.dll")
	createWindow             = user32.NewProc("CreateWindowExW")
	defWindowProc            = user32.NewProc("DefWindowProcW")
	getForeground            = user32.NewProc("GetForegroundWindow")
	getWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")

	setWindowPos  = user32.NewProc("SetWindowPos")
	setWindowText = user32.NewProc("SetWindowTextW")
)

const (
	wmDestroy = 0x0002
	wmClose   = 0x0010
	wmCommand = 0x0111
	wmTimer   = 0x0113
	wmHotkey  = 0x0312
	hotkeyID  = 1
	buttonID  = 100
)

type windowClass struct {
	style                              uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
}

type point struct{ x, y int32 }

type message struct {
	window         uintptr
	id             uint32
	wParam, lParam uintptr
	time           uint32
	position       point
	private        uint32
}

type targetWindow struct {
	handle, thread uintptr
	pid            uint32
}

func utf16(s string) *uint16 {
	value, _ := syscall.UTF16PtrFromString(s)
	return value
}

func identity(handle uintptr) targetWindow {
	var pid uint32
	thread, _, _ := getWindowThreadProcessID.Call(handle, uintptr(unsafe.Pointer(&pid)))
	return targetWindow{handle, thread, pid}
}

func telegramWindow(handle uintptr) targetWindow {
	if handle == 0 {
		return targetWindow{}
	}
	target := identity(handle)
	if target.pid == 0 {
		return targetWindow{}
	}
	process, _, _ := kernel32.NewProc("OpenProcess").Call(0x1000, 0, uintptr(target.pid))
	if process == 0 {
		return targetWindow{}
	}
	defer kernel32.NewProc("CloseHandle").Call(process)
	var path [32768]uint16
	size := uint32(len(path))
	ok, _, _ := kernel32.NewProc("QueryFullProcessImageNameW").Call(process, 0,
		uintptr(unsafe.Pointer(&path[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || !strings.EqualFold(filepath.Base(syscall.UTF16ToString(path[:size])), "Telegram.exe") {
		return targetWindow{}
	}
	return target
}

func addControl(parent, instance uintptr, class, title string, style, x, y, width, height, id uintptr) uintptr {
	const childVisible = 0x50000000
	handle, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(title))), childVisible|style,
		x, y, width, height, parent, id, instance, 0)
	font, _, _ := gdi32.NewProc("GetStockObject").Call(17) // DEFAULT_GUI_FONT
	user32.NewProc("SendMessageW").Call(handle, 0x0030, font, 1)
	return handle
}

func fail() {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(utf16("Windows could not open the overlay."))),
		uintptr(unsafe.Pointer(utf16("Telegram Call Overlay"))), 0x10)
}

type rect struct{ left, top, right, bottom int32 }
type monitorInfo struct {
	size         uint32
	bounds, work rect
	flags        uint32
}
type bitmapHeader struct {
	size                   uint32
	width, height          int32
	planes, depth          uint16
	compression, imageSize uint32
	xppm, yppm             int32
	used, important        uint32
}
type paintStruct struct {
	dc              uintptr
	erase           int32
	region          rect
	restore, update int32
	reserved        [32]byte
}

var (
	source                                       targetWindow
	stream                                       *capture
	mainWindow, badge, statusLabel, toggleButton uintptr
	anchor                                       image.Point
	captureDPI                                   int
	rows                                         []image.Rectangle
	deadline, lastFrame                          time.Time
	gotFrame                                     bool
	tileWidth, tileHeight                        int
	stateText                                    string
)

func setText(hwnd uintptr, text string) {
	setWindowText.Call(hwnd, uintptr(unsafe.Pointer(utf16(text))))
}
func status(text string) {
	if text != stateText {
		setText(statusLabel, text)
		stateText = text
	}
}
func hideBadge() { rows = nil; user32.NewProc("ShowWindow").Call(badge, 0) }
func stop(text string) {
	if stream != nil {
		stream.close()
		stream = nil
	}
	deadline = time.Time{}
	hideBadge()
	setText(toggleButton, "انتخاب تماس با ماوس (۴ ثانیه)")
	status(text)
}
func selectCall() {
	deadline = time.Time{}
	var pos point
	user32.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pos)))
	packed := uintptr(uint32(pos.x)) | uintptr(uint32(pos.y))<<32
	under, _, _ := user32.NewProc("WindowFromPoint").Call(packed)
	window, _, _ := user32.NewProc("GetAncestor").Call(under, 2)
	selected := telegramWindow(window)
	if selected.pid == 0 {
		stop("ماوس را روی میکروفونِ نفر اول در پنجرهٔ Telegram Desktop ببر و دوباره امتحان کن.")
		return
	}
	s, err := startCapture(window)
	if err != nil {
		stop("شروع دریافت تصویر ممکن نشد. " + err.Error())
		return
	}
	stream = s
	source = selected
	var bounds, outer rect
	user32.NewProc("GetWindowRect").Call(window, uintptr(unsafe.Pointer(&outer)))
	hr, _, _ := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute").Call(window, 9, uintptr(unsafe.Pointer(&bounds)), unsafe.Sizeof(bounds))
	// WGC normally uses the DWM extended frame bounds. Some versions of Qt
	// include non-client borders, in which case the outer bounds match instead.
	if int32(hr) < 0 || (int(outer.right-outer.left) == s.size.X && int(outer.bottom-outer.top) == s.size.Y) {
		bounds = outer
	}
	w, h := bounds.right-bounds.left, bounds.bottom-bounds.top
	if w <= 0 || h <= 0 {
		stop("محدودهٔ پنجره پیدا نشد.")
		return
	}
	anchor = image.Pt(int(pos.x-bounds.left)*s.size.X/int(w), int(pos.y-bounds.top)*s.size.Y/int(h))
	dpi, _, _ := user32.NewProc("GetDpiForWindow").Call(window)
	captureDPI = max(96, int(dpi))
	lastFrame = time.Now()
	gotFrame = false
	setText(toggleButton, "توقف نمایش گوینده")
	status("در حال دریافت تصویر تماس…")
}
func tick() {
	if !deadline.IsZero() && time.Now().After(deadline) {
		selectCall()
	}
	if stream == nil {
		return
	}
	if identity(source.handle) != source {
		stop("پنجرهٔ تماس بسته شد.")
		return
	}
	iconic, _, _ := user32.NewProc("IsIconic").Call(source.handle)
	visible, _, _ := user32.NewProc("IsWindowVisible").Call(source.handle)
	if iconic != 0 || visible == 0 {
		hideBadge()
		gotFrame = false
		status("برای ادامه، پنجرهٔ تماس را از حالت کوچک‌شده خارج کن.")
		lastFrame = time.Now()
		return
	}
	pixels, err := stream.next()
	if err != nil {
		stop(err.Error())
		return
	}
	if pixels == nil {
		// WGC can coalesce identical frames. A static speaking row stays
		// visible until Telegram changes its status or the window disappears.
		if !gotFrame && time.Since(lastFrame) > 2*time.Second {
			status("تصویری از تلگرام نرسید. پنجرهٔ تماس را باز کن و دوباره انتخاب کن.")
		}
		return
	}
	gotFrame = true
	lastFrame = time.Now()
	rows = speakerRows(pixels, stream.size, anchor, captureDPI)
	if len(rows) == 0 {
		hideBadge()
		status("فعال است؛ منتظر گوینده…")
		return
	}
	status(fmt.Sprintf("در حال صحبت • %d", len(rows)))
	showBadge()
}
func showBadge() {
	active, _, _ := getForeground.Call()
	monitor, _, _ := user32.NewProc("MonitorFromWindow").Call(active, 2)
	info := monitorInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user32.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return
	}
	tileWidth = min(320*captureDPI/96, int(info.work.right-info.work.left)-32)
	tileHeight = max(1, tileWidth*rows[0].Dy()/rows[0].Dx())
	gap := 3 * captureDPI / 96
	count := min(len(rows), max(1, (int(info.work.bottom-info.work.top)-44)/(tileHeight+gap)))
	rows = rows[:count]
	height := count*(tileHeight+gap) - gap
	setWindowPos.Call(badge, ^uintptr(0), uintptr(int(info.work.right)-tileWidth-16), uintptr(int(info.work.top)+40),
		uintptr(tileWidth), uintptr(height), 0x0010|0x0040)
	user32.NewProc("InvalidateRect").Call(badge, 0, 0)
}

// Present only the selected strip to GDI. This keeps the DIB origin at (0,0)
// and avoids passing a full-sized window bitmap for every small badge.
var cardPixels []byte

func paintCard(dc uintptr, row image.Rectangle, top int) {
	width, height := row.Dx(), row.Dy()
	n := width * height * 4
	if cap(cardPixels) < n {
		cardPixels = make([]byte, n)
	}
	cardPixels = cardPixels[:n]
	for y := 0; y < height; y++ {
		offset := ((row.Min.Y+y)*stream.size.X + row.Min.X) * 4
		copy(cardPixels[y*width*4:(y+1)*width*4], stream.pixels[offset:offset+width*4])
	}
	bm := bitmapHeader{size: 40, width: int32(width), height: -int32(height), planes: 1, depth: 32}
	gdi32.NewProc("StretchDIBits").Call(dc, 0, uintptr(top), uintptr(tileWidth), uintptr(tileHeight),
		0, 0, uintptr(width), uintptr(height), uintptr(unsafe.Pointer(&cardPixels[0])),
		uintptr(unsafe.Pointer(&bm)), 0, 0xCC0020)
}

func badgeProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x0084:
		return ^uintptr(0) // HTTRANSPARENT
	case 0x0014:
		return 1
	case 0x000F:
		var ps paintStruct
		dc, _, _ := user32.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		defer user32.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if stream == nil || len(rows) == 0 {
			return 0
		}
		black, _, _ := gdi32.NewProc("GetStockObject").Call(4)
		user32.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&ps.region)), black)
		gdi32.NewProc("SetStretchBltMode").Call(dc, 4)
		gap := 3 * captureDPI / 96
		for i, r := range rows {
			paintCard(dc, r, i*(tileHeight+gap))
		}
		return 0
	}
	result, _, _ := defWindowProc.Call(hwnd, msg, w, l)
	return result
}
func windowProc(hwnd, msg, w, l uintptr) uintptr {
	switch msg {
	case wmTimer:
		tick()
		return 0
	case wmHotkey:
		if w == hotkeyID {
			if stream != nil {
				stop("نمایش متوقف شد.")
			} else {
				selectCall()
			}
		}
		return 0
	case wmCommand:
		if w&0xffff == buttonID {
			if stream != nil {
				stop("نمایش متوقف شد.")
			} else {
				deadline = time.Now().Add(4 * time.Second)
				status("حالا ماوس را روی آیکون میکروفونِ اولین نفر نگه دار.")
			}
		}
		return 0
	case wmDestroy:
		user32.NewProc("KillTimer").Call(hwnd, 1)
		user32.NewProc("UnregisterHotKey").Call(hwnd, hotkeyID)
		if stream != nil {
			stream.close()
			stream = nil
		}
		user32.NewProc("DestroyWindow").Call(badge)
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, msg, w, l)
	return r
}
func main() {
	runtime.LockOSThread()
	// Use physical screen coordinates for matching the pointer to capture pixels.
	user32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3))
	hr, _, _ := combase.NewProc("RoInitialize").Call(1)
	if int32(hr) < 0 {
		fail()
		return
	}
	defer combase.NewProc("RoUninitialize").Call()
	instance, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := user32.NewProc("LoadCursorW").Call(0, 32512)
	for _, c := range []struct {
		name string
		proc uintptr
	}{{"TelegramSpeakerControl", syscall.NewCallback(windowProc)}, {"TelegramSpeakerBadge", syscall.NewCallback(badgeProc)}} {
		wc := windowClass{proc: c.proc, instance: instance, cursor: cursor, background: 16, name: utf16(c.name)}
		ok, _, _ := user32.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
		if ok == 0 {
			fail()
			return
		}
	}
	mainWindow, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(utf16("TelegramSpeakerControl"))), uintptr(unsafe.Pointer(utf16("Telegram Speaker Overlay"))),
		0x00CA0000, 0x80000000, 0x80000000, 540, 236, 0, 0, instance, 0)
	// WS_EX_LAYERED | TRANSPARENT | NOACTIVATE | TOOLWINDOW: mouse and
	// keyboard input continue to go to the app underneath the speaker badges.
	badge, _, _ = createWindow.Call(0x080800A0, uintptr(unsafe.Pointer(utf16("TelegramSpeakerBadge"))), 0, 0x80000000, 0, 0, 1, 1, 0, 0, instance, 0)
	if mainWindow == 0 || badge == 0 {
		fail()
		return
	}
	user32.NewProc("SetLayeredWindowAttributes").Call(badge, 0, 255, 2)
	ok, _, _ := user32.NewProc("RegisterHotKey").Call(mainWindow, hotkeyID, 0x4003, 'T')
	addControl(mainWindow, instance, "STATIC", "ماوس را روی آیکون میکروفونِ اولین نفر در فهرست تماس گروهی ببر.", 2, 12, 16, 490, 28, 0)
	hint := "همان‌جا Ctrl + Alt + T را بزن. برای توقف دوباره همین کلیدها را بزن."
	if ok == 0 {
		hint = "میان‌بر در دسترس نیست. از دکمهٔ انتخاب تماس استفاده کن."
	}
	addControl(mainWindow, instance, "STATIC", hint, 2, 12, 46, 490, 28, 0)
	toggleButton = addControl(mainWindow, instance, "BUTTON", "انتخاب تماس با ماوس (۴ ثانیه)", 0x10000, 235, 83, 268, 34, buttonID)
	statusLabel = addControl(mainWindow, instance, "STATIC", "آمادهٔ انتخاب تماس", 2, 12, 137, 490, 46, 0)
	user32.NewProc("SetTimer").Call(mainWindow, 1, 120, 0)
	user32.NewProc("ShowWindow").Call(mainWindow, 1)
	var msg message
	for {
		ret, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			return
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}
