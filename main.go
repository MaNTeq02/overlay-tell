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

	dwmBounds     = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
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
	bounds := rect{int32(x), int32(y), int32(x + width), int32(y + height)}
	native := bounds
	theme := mainTheme
	styled := theme != nil && theme.window == parent
	var font uintptr
	if styled {
		native = theme.pixels(bounds)
		font = theme.font(0)
		if theme.dark && class == "BUTTON" {
			style = style&^0xf | 0xb // BS_OWNERDRAW keeps native keyboard and mouse handling.
		}
	} else {
		font, _, _ = gdi32.NewProc("GetStockObject").Call(17)
	}
	handle, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(title))),
		childVisible|style, uintptr(native.left), uintptr(native.top),
		uintptr(native.right-native.left), uintptr(native.bottom-native.top), parent, id, instance, 0)
	sendControl(handle, 0x0030, font, 1)
	if styled {
		theme.controls = append(theme.controls, settingsControl{handle: handle, bounds: bounds})
	}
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

var (
	source                                       targetWindow
	stream                                       *capture
	mainWindow, badge, statusLabel, toggleButton uintptr
	anchor                                       image.Point
	captureDPI                                   int
	surface                                      layeredBitmap
	deadline, lastFrame                          time.Time
	gotFrame                                     bool
	minimizeOnFirstCard                          bool

	stateText                      string
	detector                       voiceDetector
	displayed                      []participant
	nextOpen                       time.Time
	referenceSize, referenceAnchor image.Point
	referenceDPI                   int
)

var messages []image.Rectangle
var layoutUnit float64

func setText(hwnd uintptr, text string) {
	setWindowText.Call(hwnd, uintptr(unsafe.Pointer(utf16(text))))
}
func status(text string) {
	if text != stateText {
		setText(statusLabel, text)
		stateText = text
	}
}
func hideBadge() {
	user32.NewProc("ShowWindow").Call(badge, 0)
	gameView = overlayView{}
}
func resetFrames() {
	if hybridBridge != nil {
		hybridBridge.observe(hybridEpoch, nil)
	}
	if stream != nil {
		stream.close()
		stream = nil
	}
	displayed = nil
	messages = nil
	detector = voiceDetector{}
	gotFrame = false
	hideBadge()
}
func stop(text string) {
	snapshot = rosterSnapshot{}
	setText(scanRosterButton, "خواندن همهٔ اعضا")
	resetFrames()
	background.leave(false)
	source = targetWindow{}
	deadline = time.Time{}
	user32.NewProc("EnableWindow").Call(backgroundButton, 0)
	user32.NewProc("SetTimer").Call(mainWindow, 1, 160, 0)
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
		stop("ماوس را روی ردیف یکی از اعضا در پنجرهٔ Telegram Desktop ببر و دوباره امتحان کن.")
		return
	}
	s, err := startCapture(window)
	if err != nil {
		stop("شروع دریافت تصویر ممکن نشد. " + err.Error())
		return
	}
	stream = s
	minimizeOnFirstCard = true
	source = selected
	hybridEpoch++
	bounds, ok := captureWindowBounds(window, s.size)
	if !ok {
		stop("محدودهٔ پنجره پیدا نشد.")
		return
	}
	w, h := bounds.right-bounds.left, bounds.bottom-bounds.top
	anchor = image.Pt(int(pos.x-bounds.left)*s.size.X/int(w), int(pos.y-bounds.top)*s.size.Y/int(h))
	dpi, _, _ := user32.NewProc("GetDpiForWindow").Call(window)
	captureDPI = max(96, int(dpi))
	referenceSize, referenceAnchor, referenceDPI = s.size, anchor, captureDPI
	nextOpen = time.Time{}
	user32.NewProc("EnableWindow").Call(backgroundButton, 1)
	user32.NewProc("SetTimer").Call(mainWindow, 1, 16, 0)
	lastFrame = time.Now()
	gotFrame = false
	setText(toggleButton, "توقف اورلی")
	status("در حال دریافت تصویر تماس…")
}

func captureWindowBounds(window uintptr, size image.Point) (rect, bool) {
	var bounds, outer rect
	getWindowRect.Call(window, uintptr(unsafe.Pointer(&outer)))
	hr, _, _ := dwmBounds.Call(window, 9, uintptr(unsafe.Pointer(&bounds)), unsafe.Sizeof(bounds))
	// Most WGC captures use DWM's frame bounds. Qt can include the outer
	// borders, so prefer the outer bounds when they match the captured image.
	if int32(hr) < 0 || (int(outer.right-outer.left) == size.X && int(outer.bottom-outer.top) == size.Y) {
		bounds = outer
	}
	return bounds, bounds.right > bounds.left && bounds.bottom > bounds.top
}

func tick() {
	now := time.Now()
	if !saveAfter.IsZero() && now.After(saveAfter) {
		saveSettings()
	}
	if !deadline.IsZero() && now.After(deadline) {
		selectCall()
	}
	if source.handle == 0 {
		return
	}
	if !sourceValid() {
		stop("پنجرهٔ تماس بسته شد.")
		return
	}
	iconic, _, _ := user32.NewProc("IsIconic").Call(source.handle)
	visible, _, _ := user32.NewProc("IsWindowVisible").Call(source.handle)
	if (iconic != 0 || visible == 0) && (hybridBridge != nil || background.paused) {
		if !background.paused {
			resetFrames()
			background.paused = true
			setText(backgroundButton, "بازگرداندن پنجرهٔ تماس")
			status("تماس مینی‌مایز است. تشخیص تصویری صحبت پس از بازگرداندن ادامه می‌یابد.")
		}
		return
	}
	if background.paused {
		background.paused = false
		setText(backgroundButton, "تماس در پس‌زمینه")
	}
	if iconic != 0 || visible == 0 {
		if !background.active || now.After(background.retryAfter) {
			resetFrames()
			background.enter(iconic != 0)
			// Wait for DWM to recompose the restored window before opening a
			// fresh capture session. Live frames still use FrameArrived.
			nextOpen = now.Add(160 * time.Millisecond)
			status("در حال انتقال تماس به پس‌زمینه…")
		}
		return
	}
	background.checkForeground(now)
	updateGameView(now, false)
	if stream == nil {
		if now.Before(nextOpen) {
			return
		}
		s, err := startCapture(source.handle)
		if err != nil {
			nextOpen = now.Add(time.Second)
			status("در انتظار تصویر تماس • " + err.Error())
			return
		}
		stream = s
		dpi, _, _ := user32.NewProc("GetDpiForWindow").Call(source.handle)
		captureDPI = max(96, int(dpi))
		anchor = image.Pt(min(s.size.X-1, referenceAnchor.X*s.size.X/referenceSize.X),
			min(s.size.Y-1, referenceAnchor.Y*captureDPI/referenceDPI))
		lastFrame = now
	}
	pixels, err := stream.next()
	if err != nil {
		resetFrames()
		nextOpen = now.Add(200 * time.Millisecond)
		status("در حال اتصال دوباره به تصویر تماس • " + err.Error())
		return
	}
	if pixels == nil {
		tickRosterScan(now)
		// WGC can coalesce identical frames. A static speaking row stays
		// visible until Telegram changes its status or the window disappears.
		if now.Sub(lastFrame) > 4*time.Second && !gotFrame {
			resetFrames()
			nextOpen = now.Add(100 * time.Millisecond)
			status("در حال تازه‌سازی تصویر تماس…")
		}
		return
	}
	gotFrame = true
	lastFrame = time.Now()
	frame := callFrame{pixels: pixels, size: stream.size}
	displayed = detector.members(frame, anchor, captureDPI, now)
	layoutUnit = detector.column.unit
	if layoutUnit <= 0 {
		layoutUnit = float64(captureDPI) / 96
	}
	messages = nil
	if controls, ok := frame.controls(layoutUnit); ok {
		messages = frame.messageBubbles(controls, displayed)
		frame.trimCoveredNames(displayed, messages)
	}
	tickRosterScan(now)
	publishVoice(frame, displayed)
	if len(displayed) == 0 && len(messages) == 0 && len(snapshot.members) == 0 {
		hideBadge()
		status("منتظر فهرست اعضای تماس…")
		return
	}
	if !showBadge(frame, displayed) {
		status("در انتظار آماده شدن نمایشگر بازی…")
		return
	}
	if minimizeOnFirstCard {
		user32.NewProc("ShowWindow").Call(mainWindow, 7) // SW_SHOWMINNOACTIVE
		minimizeOnFirstCard = false
	}
	rosterStatus()
}
func countSpeaking(rows []participant) int {
	n := 0
	for _, p := range rows {
		if !p.idle {
			n++
		}
	}
	return n
}
func rosterStatus() {
	if snapshot.scanner.phase != 0 {
		status(fmt.Sprintf("در حال خواندن فهرست تماس… %d عضو", len(snapshot.scanner.found)))
		return
	}
	if len(snapshot.members) > 0 {
		caption := "اعضای خوانده‌شده تا اینجا"
		if snapshot.complete {
			caption = "فهرست ذخیره‌شده"
		}
		status(fmt.Sprintf("%s: %d عضو • %d تا %d", caption, len(snapshot.members), snapshot.offset+1, min(snapshot.offset+snapshot.pageSize, len(snapshot.members))))
		return
	}
	status(fmt.Sprintf("اعضای قابل‌مشاهده: %d    •    در حال صحبت: %d", len(displayed), countSpeaking(displayed)))
}
func redrawLast() {
	if stream != nil && (len(displayed) > 0 || len(messages) > 0 || len(snapshot.members) > 0) {
		showBadge(callFrame{pixels: stream.pixels, size: stream.size}, displayed)
	}
}
func showBadge(frame callFrame, people []participant) bool {
	if hybridBridge != nil {
		return true
	}
	if gameView.screen.active == 0 {
		active, _, _ := getForeground.Call()
		if active == 0 {
			active = source.handle
		}
		target, ok := screenFor(active)
		if !ok {
			gameView.retry = true
			return false
		}
		gameView.screen = target
	}
	target := gameView.screen
	margin := 16 * target.dpi / 96
	layout := badgeLayout{target.dpi * prefs.Percent / 100, target.area.Dx() - 2*margin, target.area.Dy() - 2*margin, prefs.Left, layoutUnit}
	if len(snapshot.members) > 0 {
		people = detector.snapshotRows(frame, people)
		frame, people = snapshot.page(frame, people, rosterPageCapacity(layout.dpi, layout.height, len(messages) > 0))
	}
	img, changed := gameView.renderer.render(frame, people, messages, layout)
	if changed || gameView.retry {
		if img == nil || !surface.upload(badge, img) {
			gameView.retry = true
			return false
		}
	} else if !gameView.retry {
		return true
	}
	gameView.retry = !positionBadge()
	return !gameView.retry
}
func badgeProc(hwnd, msg, w, l uintptr) uintptr {
	if msg == 0x0084 {
		return ^uintptr(0)
	} // HTTRANSPARENT
	r, _, _ := defWindowProc.Call(hwnd, msg, w, l)
	return r
}
func windowProc(hwnd, msg, w, l uintptr) uintptr {
	if theme := mainTheme; theme != nil && theme.window == hwnd {
		if result, handled := theme.handle(msg, w, l); handled {
			return result
		}
		if msg == 0x02e0 && l != 0 { // WM_DPICHANGED
			theme.changeDPI(int32(w&0xffff), (*rect)(unsafe.Pointer(l)))
		}
	}
	switch msg {
	case wmGameChanged, 0x007e, 0x001a, 0x02e0: // foreground, display, work area or DPI change
		updateGameView(time.Now(), true)
		return 0
	case wmHybridSelect:
		chooseHybridCall()
		return 0
	case wmRosterAPIProgress:
		switch w {
		case rosterWaiting:
			setText(rosterAPIChosen, "در انتظار باز شدن پنجرهٔ ورود…")
		case rosterVerifying, 100:
			setText(rosterAPIChosen, "در حال بررسی فایل فهرست…")
		default:
			setText(rosterAPIChosen, fmt.Sprintf("در حال دانلود ابزار فهرست… %d%%", w))
		}
		return 0
	case wmRosterAPILaunched:
		select {
		case event := <-rosterAPIResult:
			if event.finished || event.err != nil {
				setText(rosterAPIButton, rosterAPILabel)
				setText(hybridButton, hybridRosterLabel)
				user32.NewProc("EnableWindow").Call(rosterAPIButton, 1)
				user32.NewProc("EnableWindow").Call(hybridButton, 1)
			}
			if event.finished {
				rosterBridge = nil
				if event.bridge == hybridBridge {
					hybridBridge = nil
					user32.NewProc("EnableWindow").Call(scanRosterButton, 1)
					redrawLast()
				}
			}
			if event.err != nil {
				updateDialog(hwnd, "اجرای فهرست مستقیم با خطا روبه‌رو شد.\n"+event.err.Error())
			} else if !event.finished {
				rosterBridge = event.bridge
				setText(rosterAPIChosen, "پنجرهٔ فهرست باز است")
				if event.hybrid {
					setText(hybridButton, "حالت ترکیبی باز است")
					activateHybrid(event.bridge)
				} else {
					stop("فهرست مستقیم باز شد. گروه تماس را در آن انتخاب کن.")
				}
			}
		default:
		}
		return 0
	case wmUpdateProgress:
		if w < 100 {
			setText(updateButton, fmt.Sprintf("در حال دانلود… %d%%", w))
		} else {
			setText(updateButton, "در حال بررسی فایل…")
		}
		return 0
	case wmUpdateReady:
		var result updateStatus
		select {
		case result = <-updateResult:
		default:
			return 0
		}
		if result.restart {
			user32.NewProc("DestroyWindow").Call(hwnd)
		} else {
			setText(updateButton, result.label)
			user32.NewProc("EnableWindow").Call(updateButton, 1)
		}
		return 0
	case wmFrameReady:
		frameQueued.Store(false)
		if stream != nil {
			tick()
		}
		return 0
	case wmTimer:
		tick()
		return 0
	case wmHotkey:
		if w == hybridPickHotkey {
			pickHybridMember()
			return 0
		}
		if w == nextRosterHotkey {
			nextRosterPage()
			return 0
		}
		if w == emojiHotkey {
			openEmojiPicker()
			return 0
		}
		if w == hotkeyID {
			if source.handle != 0 {
				stop("نمایش متوقف شد.")
			} else {
				selectCall()
			}
		}
		return 0
	case 0x0114: // WM_HSCROLL from the size trackbar
		if l == sizeSlider {
			changedSettings()
		}
		return 0
	case wmCommand:
		switch w & 0xffff {
		case hybridRosterID:
			openRosterAPI(true)
			return 0
		case rosterAPIID:
			openRosterAPI(false)
			return 0
		case scanRosterID:
			startRosterScan()
			return 0
		case nextRosterID:
			nextRosterPage()
			return 0
		case updateID:
			startUpdate()
			return 0
		case emojiID:
			openEmojiPicker()
			return 0
		case sideID:
			if w>>16 == 1 {
				changedSettings()
			}
			return 0
		case backgroundID:
			if sourceValid() {
				if background.paused || background.active {
					background.leave(true)
				} else if hybridBridge != nil {
					user32.NewProc("ShowWindowAsync").Call(source.handle, 7) // SW_SHOWMINNOACTIVE
				} else {
					background.enter(false)
				}
			}
			return 0
		}
		if w&0xffff == buttonID {
			if source.handle != 0 {
				stop("نمایش متوقف شد.")
			} else {
				deadline = time.Now().Add(4 * time.Second)
				status("حالا ماوس را روی اسم یکی از اعضا در فهرست تماس نگه دار.")
			}
		}
		return 0
	case wmDestroy:
		if rosterBridge != nil {
			rosterBridge.cancel()
		}
		user32.NewProc("UnregisterHotKey").Call(hwnd, hybridPickHotkey)
		saveSettings()
		background.leave(false)
		user32.NewProc("KillTimer").Call(hwnd, 1)
		user32.NewProc("UnregisterHotKey").Call(hwnd, hotkeyID)
		user32.NewProc("UnregisterHotKey").Call(hwnd, emojiHotkey)
		user32.NewProc("UnregisterHotKey").Call(hwnd, nextRosterHotkey)
		if stream != nil {
			stream.close()
			stream = nil
		}
		surface.close()
		if theme := mainTheme; theme != nil && theme.window == hwnd {
			mainTheme = nil
			theme.close()
		}
		user32.NewProc("DestroyWindow").Call(badge)
		user32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, msg, w, l)
	return r
}
func main() {
	if updateArgs() {
		return
	}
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
	mainWindow, _, _ = createWindow.Call(0, uintptr(unsafe.Pointer(utf16("TelegramSpeakerControl"))), uintptr(unsafe.Pointer(utf16("Telegram Speaker Overlay "+appVersion))),
		settingsStyle, 0x80000000, 0x80000000, settingsWidth, settingsHeight, 0, 0, instance, 0)
	// WS_EX_LAYERED | TRANSPARENT | NOACTIVATE | TOOLWINDOW: mouse and
	// keyboard input continue to go to the app underneath the speaker badges.
	badge, _, _ = createWindow.Call(0x080800A0, uintptr(unsafe.Pointer(utf16("TelegramSpeakerBadge"))), 0, 0x80000000, 0, 0, 1, 1, 0, 0, instance, 0)
	if mainWindow == 0 || badge == 0 {
		fail()
		return
	}

	if hook := watchForeground(); hook != 0 {
		defer user32.NewProc("UnhookWinEvent").Call(hook)
	}

	mainTheme = createSettingsTheme(mainWindow)
	label := func(title string, x, y, width, height uintptr, font int) uintptr {
		h := addControl(mainWindow, instance, "STATIC", title, 2, x, y, width, height, 0)
		mainTheme.setFont(h, font)
		return h
	}
	label("اورلی تماس تلگرام", 207, 16, 290, 40, 2)
	updateButton = addControl(mainWindow, instance, "BUTTON", "به‌روزرسانی از گیت‌هاب", 0x10000, 20, 18, 176, 34, updateID)

	label("راه‌اندازی تماس", 33, 82, 470, 24, 1)
	hybridButton = addControl(mainWindow, instance, "BUTTON", hybridRosterLabel, 0x10000, 32, 110, 472, 34, hybridRosterID)
	toggleButton = addControl(mainWindow, instance, "BUTTON", "انتخاب تماس با ماوس (۴ ثانیه)", 0x10000, 273, 152, 231, 34, buttonID)
	rosterAPIButton = addControl(mainWindow, instance, "BUTTON", rosterAPILabel, 0x10000, 32, 152, 231, 34, rosterAPIID)
	hint := "برای انتخاب تصویری، نشانگر را روی عضو ببر و Ctrl + Alt + T را بزن."
	if ok, _, _ := user32.NewProc("RegisterHotKey").Call(mainWindow, hotkeyID, 0x4003, 'T'); ok == 0 {
		hint = "برای انتخاب تصویری، از دکمهٔ «انتخاب تماس با ماوس» استفاده کن."
	}
	label(hint, 33, 191, 470, 32, 0)

	label("ظاهر روی صفحه", 33, 248, 470, 24, 1)
	addSettings(mainWindow, instance)

	label("کنترل‌های تماس", 33, 370, 470, 24, 1)
	backgroundButton = addControl(mainWindow, instance, "BUTTON", "تماس در پس‌زمینه", 0x10000, 273, 396, 231, 34, backgroundID)
	user32.NewProc("EnableWindow").Call(backgroundButton, 0)
	emojiCaption := "پیام و ایموجی تماس"
	if ok, _, _ := user32.NewProc("RegisterHotKey").Call(mainWindow, emojiHotkey, 0x4003, 'E'); ok != 0 {
		emojiCaption += "  (Ctrl + Alt + E)"
	}
	addControl(mainWindow, instance, "BUTTON", emojiCaption, 0x10000, 32, 396, 231, 34, emojiID)
	scanRosterButton = addControl(mainWindow, instance, "BUTTON", "خواندن همهٔ اعضا", 0x10000, 32, 438, 231, 34, scanRosterID)
	nextLabel := "صفحهٔ بعد اعضا"
	if ok, _, _ := user32.NewProc("RegisterHotKey").Call(mainWindow, nextRosterHotkey, 0x4003, 'N'); ok != 0 {
		nextLabel += " (Ctrl + Alt + N)"
	}
	addControl(mainWindow, instance, "BUTTON", nextLabel, 0x10000, 273, 438, 231, 34, nextRosterID)
	user32.NewProc("RegisterHotKey").Call(mainWindow, hybridPickHotkey, 0x4003, 'J')
	statusLabel = label("آمادهٔ انتخاب تماس", 33, 507, 449, 34, 0)
	user32.NewProc("SetTimer").Call(mainWindow, 1, 160, 0)
	user32.NewProc("ShowWindow").Call(mainWindow, 1)
	var msg message
	for {
		ret, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			return
		}
		if msg.id >= 0x0100 && msg.id <= 0x0109 {
			handled, _, _ := user32.NewProc("IsDialogMessageW").Call(mainWindow, uintptr(unsafe.Pointer(&msg)))
			if handled != 0 {
				continue
			}
		}
		user32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}
