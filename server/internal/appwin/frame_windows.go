//go:build windows

package appwin

import (
	"encoding/json"
	"syscall"
	"time"
	"unsafe"
)

// The resizable window (Options.Resizable: the mod editor's). Like the launcher's it has no title bar: the page draws
// the strip. Windows keeps its own invisible resize borders outside the page at the left, the right and the bottom,
// so resizing, snapping (Win+arrows, a drag to the screen's edge) and the shadow are Windows' own; the top border is
// the page's (it says "size-top..." when the mouse goes down there), since the strip reaches the window's edge.

var (
	procGetSystemMetricsForDpi = user32.NewProc("GetSystemMetricsForDpi")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procGetDpiForWindow        = user32.NewProc("GetDpiForWindow")
	procGetClientRect          = user32.NewProc("GetClientRect")
	procClientToScreen         = user32.NewProc("ClientToScreen")
	procIsZoomed               = user32.NewProc("IsZoomed")
	procMonitorFromRect        = user32.NewProc("MonitorFromRect")
	procMonitorFromWindow      = user32.NewProc("MonitorFromWindow")
	procGetDoubleClickTime     = user32.NewProc("GetDoubleClickTime")
	procGetWindowLongW         = user32.NewProc("GetWindowLongW")
	procSetWindowLongW         = user32.NewProc("SetWindowLongW")
	shell32                    = syscall.NewLazyDLL("shell32.dll")
	procSHAppBarMessage        = shell32.NewProc("SHAppBarMessage")
)

const (
	wsMaximizeBox = 0x00010000
	wsMaximize    = 0x01000000

	wmEndSession        = 0x0016
	wmWindowPosChanging = 0x0046

	htTop      = 12
	htTopLeft  = 13
	htTopRight = 14

	swMaximize = 3
	swShowNA   = 8

	sizeRestored  = 0
	sizeMaximized = 2

	// the page's further messages (wmAppPage)
	pageMax          = 5
	pageSizeTop      = 6
	pageSizeTopLeft  = 7
	pageSizeTopRight = 8
	pageYes          = 9
	pageNo           = 10
	parentGone       = 11 // not the page's: Start-Client is gone, the final close

	timerClose = 3 // the page's time to answer a close
)

// frameMessages are the page's messages of a resizable window.
var frameMessages = map[string]uintptr{"max": pageMax, "size-top": pageSizeTop, "size-topleft": pageSizeTopLeft,
	"size-topright": pageSizeTopRight, "close-yes": pageYes, "close-no": pageNo}

// frame is the resizable window's state (the window's thread only).
var frame struct {
	normal    box     // the page's rectangle while neither maximised nor minimised
	scale     float64 // the scale it was measured at
	max       bool
	on        screen // the screen the window is on while maximised
	close     closing
	presented bool // it has its place among the other windows
	pressed   time.Time
	pressedAt point
}

type windowPos struct {
	hwnd, after  uintptr
	x, y, cx, cy int32
	flags        uint32
}

// monitorScreen is a monitor's work area and scale.
func monitorScreen(mon uintptr) screen {
	mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	s := screen{Work: box{int(mi.work.left), int(mi.work.top), int(mi.work.right - mi.work.left), int(mi.work.bottom - mi.work.top)}, Scale: 1}
	if procGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if r, _, _ := procGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx >= 96 {
			s.Scale = float64(dx) / 96
		}
	}
	if s.Work.W <= 0 || s.Work.H <= 0 {
		s.Work = box{0, 0, 1280, 720}
	}
	return s
}

// framePlacement is where the window opens: the kept place when a screen is there, else the first size on the screen
// under the mouse.
func framePlacement(opt Options) (b box, s screen, maximised bool) {
	p, kept := readPlace(opt.Place)
	if kept {
		// the monitor that holds most of the title strip; none: that screen is gone
		r := rect{int32(p.X), int32(p.Y), int32(p.X + p.W), int32(p.Y + 32)}
		if mon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 0); mon != 0 { // MONITOR_DEFAULTTONULL
			s = monitorScreen(mon)
			return keptBox(p, s, opt.MinWidth, opt.MinHeight), s, p.Max
		}
	}
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	mon, _, _ := procMonitorFromPoint.Call(uintptr(*(*int64)(unsafe.Pointer(&pt))), 2) // MONITOR_DEFAULTTONEAREST
	s = monitorScreen(mon)
	if kept { // its screen is gone: the size stays, in this screen's middle
		return keptBox(Place{X: s.Work.X - 1<<20, W: p.W, H: p.H}, s, opt.MinWidth, opt.MinHeight), s, p.Max
	}
	return firstBox(s, opt.Width, opt.Height), s, false
}

// borderWidth is Windows' resize border at a dpi, in pixels: invisible, outside the page.
func borderWidth(dpi uint32) int32 {
	metric := func(i uintptr) int32 {
		if procGetSystemMetricsForDpi.Find() == nil {
			r, _, _ := procGetSystemMetricsForDpi.Call(i, uintptr(dpi))
			return int32(r)
		}
		r, _, _ := procGetSystemMetrics.Call(i)
		return int32(r)
	}
	return metric(32) + metric(92) // SM_CXSIZEFRAME, SM_CXPADDEDBORDER
}

func windowDPI(hwnd uintptr) uint32 {
	if procGetDpiForWindow.Find() == nil {
		if r, _, _ := procGetDpiForWindow.Call(hwnd); r >= 96 {
			return uint32(r)
		}
	}
	return 96
}

func zoomed(hwnd uintptr) bool { r, _, _ := procIsZoomed.Call(hwnd); return r != 0 }
func iconic(hwnd uintptr) bool { r, _, _ := procIsIconic.Call(hwnd); return r != 0 }

// taskbarHides says whether the taskbar hides itself: a maximised window then leaves it an edge to come up at.
func taskbarHides() bool {
	d := struct {
		size     uint32
		hwnd     uintptr
		callback uint32
		edge     uint32
		rc       rect
		lParam   uintptr
	}{}
	d.size = uint32(unsafe.Sizeof(d))
	r, _, _ := procSHAppBarMessage.Call(4, uintptr(unsafe.Pointer(&d))) // ABM_GETSTATE
	return r&1 != 0                                                     // ABS_AUTOHIDE
}

// cursorParam is the mouse's place as a mouse message carries it.
func cursorParam() (point, uintptr) {
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return pt, uintptr(uint32(uint16(int16(pt.x))) | uint32(uint16(int16(pt.y)))<<16)
}

// tellPage calls the page's window.appWindowEvent with an event (the tests listen in its place).
var tellPage = func(v map[string]any) {
	if c := window.chromium; c != nil {
		b, _ := json.Marshal(v)
		c.Eval("window.appWindowEvent&&window.appWindowEvent(" + string(b) + ")")
	}
}

func tellMax() { tellPage(map[string]any{"event": "max", "on": frame.max}) }

// noteFrame keeps the window's rectangle and its maximised state as they are now.
func noteFrame(hwnd uintptr) {
	if iconic(hwnd) {
		return
	}
	f := &frame
	if m := zoomed(hwnd); m != f.max {
		f.max = m
		tellMax()
	}
	if f.max {
		mon, _, _ := procMonitorFromWindow.Call(hwnd, 2)
		f.on = monitorScreen(mon)
		return
	}
	var r rect
	var pt point
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	procClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	if r.right > 0 && r.bottom > 0 {
		f.normal, f.scale = box{int(pt.x), int(pt.y), int(r.right), int(r.bottom)}, float64(windowDPI(hwnd))/96
	}
}

// leaveFrame closes the window: its place kept, the foreground free for whoever Start-Client brings forward next.
func leaveFrame(hwnd uintptr) {
	f := &frame
	if f.scale > 0 {
		b := f.normal
		if f.max { // moved to another screen while maximised (Win+Shift+arrow): it opens there again
			r := rect{int32(b.X), int32(b.Y), int32(b.X + b.W), int32(b.Y + 32)}
			mon, _, _ := procMonitorFromRect.Call(uintptr(unsafe.Pointer(&r)), 2)
			if s := monitorScreen(mon); s.Work != f.on.Work {
				b = onScreen(b, s, f.on)
			}
		}
		p := Place{X: b.X, Y: b.Y, W: scaled(b.W, 1/f.scale), H: scaled(b.H, 1/f.scale), Max: f.max}
		if err := writePlace(window.opt.Place, p); err != nil {
			window.emit(Event{Event: "close", Text: "its place isn't kept: " + err.Error()})
		}
	}
	if fg, _, _ := procGetForegroundWindow.Call(); fg == hwnd && !window.opt.NoActivate {
		procAllowSetForegroundWindow.Call(^uintptr(0)) // ASFW_ANY
	}
	procDestroyWindow.Call(hwnd)
}

// closeStep does what a step of a close asks for.
func closeStep(hwnd uintptr, step int, why string) {
	switch step {
	case closeAsk:
		text := "the page is asked"
		if frame.close.final {
			text = "Start-Client is gone: the page has a moment to keep a draft"
		}
		window.emit(Event{Event: "close", Text: text})
		procSetTimer.Call(hwnd, timerClose, closeWait, 0)
		tellPage(map[string]any{"event": "close", "final": frame.close.final})
	case closeStay:
		procKillTimer.Call(hwnd, timerClose)
		window.emit(Event{Event: "close", Text: "the page stays"})
	case closeGo:
		procKillTimer.Call(hwnd, timerClose)
		window.emit(Event{Event: "close", Text: why})
		leaveFrame(hwnd)
	}
}

// frameProc is the resizable window's part of the window procedure (false: the launcher's part goes on).
func frameProc(hwnd uintptr, m uint32, wp, lp uintptr) (uintptr, bool) {
	w, f := &window, &frame
	switch m {
	case wmNCCalcSize:
		if wp == 0 {
			return 0, false
		}
		r := (*rect)(ptr(lp)) // the window's new rectangle in, the page's out
		b := borderWidth(windowDPI(hwnd))
		r.left, r.right, r.bottom = r.left+b, r.right-b, r.bottom-b
		if zoomed(hwnd) { // a maximised window reaches over the work area by its borders, also at the top
			r.top += b
			if taskbarHides() {
				r.bottom -= 2
			}
		}
		return 0, true
	case wmNCHitTest:
		h, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wp, lp)
		if h >= 10 && h <= 17 { // the borders and corners (HTLEFT to HTBOTTOMRIGHT)
			return h, true
		}
		return htClient, true
	case wmGetMinMaxInfo:
		mon, _, _ := procMonitorFromWindow.Call(hwnd, 2)
		s := monitorScreen(mon)
		s.Scale = float64(windowDPI(hwnd)) / 96
		mw, mh := smallest(s, w.opt.MinWidth, w.opt.MinHeight)
		b := borderWidth(windowDPI(hwnd))
		(*minMaxInfo)(ptr(lp)).minTrack = point{int32(mw) + 2*b, int32(mh) + b}
		return 0, true
	case wmWindowPosChanging:
		if w.opt.NoActivate { // a test's window: never in front, whatever is done to it
			p := (*windowPos)(ptr(lp))
			p.flags |= swpNoActivate
			if f.presented {
				p.flags |= swpNoZOrder
			}
		}
	case wmSize, wmMove:
		if w.hwnd != 0 {
			noteFrame(hwnd)
		}
	case wmDpiChanged: // a screen of another scale: Windows' rectangle keeps the size to the eye
		r := (*rect)(ptr(lp))
		procSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(r.right-r.left), uintptr(r.bottom-r.top), swpNoZOrder|swpNoActivate)
		return 0, true
	case wmAppPage:
		switch wp {
		case pageDrag:
			pt, at := cursorParam()
			limit, _, _ := procGetDoubleClickTime.Call()
			dw, _, _ := procGetSystemMetrics.Call(36) // SM_CXDOUBLECLK
			dh, _, _ := procGetSystemMetrics.Call(37)
			since := time.Since(f.pressed).Milliseconds()
			if !f.pressed.IsZero() && doubleClick(since, int64(limit), int(pt.x-f.pressedAt.x), int(pt.y-f.pressedAt.y), int(dw), int(dh)) {
				f.pressed = time.Time{}
				procReleaseCapture.Call()
				toggleMax(hwnd)
				return 0, true
			}
			f.pressed, f.pressedAt = time.Now(), pt
			procReleaseCapture.Call()
			procPostMessageW.Call(hwnd, wmNCLButtonDown, htCaption, at)
		case pageMax:
			toggleMax(hwnd)
		case pageSizeTop, pageSizeTopLeft, pageSizeTopRight:
			if !zoomed(hwnd) {
				_, at := cursorParam()
				procReleaseCapture.Call()
				procPostMessageW.Call(hwnd, wmNCLButtonDown, htTop+(wp-pageSizeTop), at)
			}
		case pageYes:
			closeStep(hwnd, f.close.answer(true), "the page lets it go")
		case pageNo:
			closeStep(hwnd, f.close.answer(false), "")
		case parentGone:
			closeStep(hwnd, f.close.want(w.shown && w.opt.AskClose, true), "Start-Client is gone")
		default:
			return 0, false
		}
		return 0, true
	case wmTimer:
		if wp == timerClose {
			closeStep(hwnd, f.close.late(), "the page didn't answer")
			return 0, true
		}
	case wmClose:
		closeStep(hwnd, f.close.want(w.shown && w.opt.AskClose, false), "closed")
		return 0, true
	case wmEndSession:
		if wp != 0 { // Windows shuts down (it was told yes at WM_QUERYENDSESSION): no question, no wait
			leaveFrame(hwnd)
			return 0, true
		}
	}
	return 0, false
}

func toggleMax(hwnd uintptr) {
	switch on := !zoomed(hwnd); {
	case window.opt.NoActivate:
		quietMax(hwnd, on)
	case on:
		procShowWindow.Call(hwnd, swMaximize)
	default:
		procShowWindow.Call(hwnd, swRestore)
	}
}

// quietMax maximises or restores a test's window without ShowWindow, which would give it the foreground.
func quietMax(hwnd uintptr, on bool) {
	mon, _, _ := procMonitorFromWindow.Call(hwnd, 2)
	b, f := frame.normal, borderWidth(windowDPI(hwnd))
	x, y, w, h := int32(b.X)-f, int32(b.Y), int32(b.W)+2*f, int32(b.H)+f
	style, _, _ := procGetWindowLongW.Call(hwnd, ^uintptr(15)) // GWL_STYLE
	style &^= wsMaximize
	if on {
		style |= wsMaximize
		b = monitorScreen(mon).Work
		x, y, w, h = int32(b.X)-f, int32(b.Y)-f, int32(b.W)+2*f, int32(b.H)+2*f
	}
	procSetWindowLongW.Call(hwnd, ^uintptr(15), style)
	procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate|swpFrameChanged)
}
