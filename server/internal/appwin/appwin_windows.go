//go:build windows

package appwin

import (
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procRegisterClassExW              = user32.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32.NewProc("DefWindowProcW")
	procDestroyWindow                 = user32.NewProc("DestroyWindow")
	procPostQuitMessage               = user32.NewProc("PostQuitMessage")
	procGetMessageW                   = user32.NewProc("GetMessageW")
	procTranslateMessage              = user32.NewProc("TranslateMessage")
	procDispatchMessageW              = user32.NewProc("DispatchMessageW")
	procPostMessageW                  = user32.NewProc("PostMessageW")
	procShowWindow                    = user32.NewProc("ShowWindow")
	procUpdateWindow                  = user32.NewProc("UpdateWindow")
	procSetWindowPos                  = user32.NewProc("SetWindowPos")
	procLoadIconW                     = user32.NewProc("LoadIconW")
	procLoadImageW                    = user32.NewProc("LoadImageW")
	procLoadCursorW                   = user32.NewProc("LoadCursorW")
	procReleaseCapture                = user32.NewProc("ReleaseCapture")
	procSetForegroundWindow           = user32.NewProc("SetForegroundWindow")
	procIsIconic                      = user32.NewProc("IsIconic")
	procGetCursorPos                  = user32.NewProc("GetCursorPos")
	procMonitorFromPoint              = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procFlashWindow                   = user32.NewProc("FlashWindow")
	procGetForegroundWindow           = user32.NewProc("GetForegroundWindow")
	procAllowSetForegroundWindow      = user32.NewProc("AllowSetForegroundWindow")
	procIsWindow                      = user32.NewProc("IsWindow")
	procGetModuleHandleW              = kernel32.NewProc("GetModuleHandleW")
	procCreateSolidBrush              = gdi32.NewProc("CreateSolidBrush")
	procDwmExtendFrameIntoClientArea  = dwmapi.NewProc("DwmExtendFrameIntoClientArea")
	procDwmSetWindowAttribute         = dwmapi.NewProc("DwmSetWindowAttribute")
	shcore                            = syscall.NewLazyDLL("shcore.dll")
	procGetDpiForMonitor              = shcore.NewProc("GetDpiForMonitor")
)

const (
	wsPopup       = 0x80000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsThickFrame  = 0x00040000
	wsMinimizeBox = 0x00020000
	wsClipChild   = 0x02000000

	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmNCCalcSize    = 0x0083
	wmNCHitTest     = 0x0084
	wmNCLButtonDown = 0x00A1
	wmMoving        = 0x0216
	wmDpiChanged    = 0x02E0
	wmApp           = 0x8000
	wmAppCommand    = wmApp + 1 // a Command waits in the channel
	wmAppPage       = wmApp + 2 // the page's message: wParam is one of the page* values

	htClient  = 1
	htCaption = 2

	swHide            = 0
	swShow            = 5
	swMinimize        = 6
	swShowNoActivate  = 4
	swRestore         = 9
	swShowMinNoActive = 7

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	sizeMinimized = 1

	pageDrag  = 1
	pageMin   = 2
	pageClose = 3
	pageShown = 4

	// revealWait is how long the window waits, hidden behind the loading logo, for the page to say it has drawn
	// itself; then it shows whatever there is (milliseconds).
	revealWait = 10000
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type point struct{ x, y int32 }
type rect struct{ left, top, right, bottom int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type monitorInfo struct {
	size    uint32
	monitor rect
	work    rect
	flags   uint32
}

type minMaxInfo struct {
	reserved, maxSize, maxPosition, minTrack, maxTrack point
}

// Available says whether this PC has a WebView2 runtime, and its version.
func Available() (string, bool) {
	v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString("")
	return v, err == nil && v != ""
}

// window is the one window of the process (its window procedure has no other way to find it).
var window struct {
	hwnd     uintptr
	chromium *edge.Chromium
	opt      Options
	cmds     <-chan Command
	emit     func(Event)
	w, h     int32 // the size it keeps, in pixels
	shown    bool  // the page said it has drawn itself
	revealed bool  // the window is on the screen (before: cloaked, the loading logo in its place)
}

// className is the window's class: the launcher's unless the options name another.
func className(opt Options) string {
	if opt.Class != "" {
		return opt.Class
	}
	return "OpenDawngateLauncher"
}

// ptr is a message's pointer argument (Windows owns what it points to).
func ptr(u uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&u)) }

func bgr(rgb uint32) uintptr { return uintptr(rgb>>16&0xFF | rgb&0xFF00 | rgb&0xFF<<16) }

// placement is the window's rectangle on the monitor under the mouse: the canvas times that monitor's scale, made
// smaller in the same shape when the work area is smaller, in its middle.
func placement(cw, ch int) (x, y, w, h int32, scale float64) {
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	mon, _, _ := procMonitorFromPoint.Call(uintptr(*(*int64)(unsafe.Pointer(&pt))), 2) // MONITOR_DEFAULTTONEAREST
	mi := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	procGetMonitorInfoW.Call(mon, uintptr(unsafe.Pointer(&mi)))
	dpi := uint32(96)
	if procGetDpiForMonitor.Find() == nil {
		var dx, dy uint32
		if r, _, _ := procGetDpiForMonitor.Call(mon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy))); r == 0 && dx >= 96 {
			dpi = dx
		}
	}
	scale = float64(dpi) / 96
	ww, wh := float64(mi.work.right-mi.work.left), float64(mi.work.bottom-mi.work.top)
	if ww <= 0 || wh <= 0 {
		ww, wh = 1280, 720
	}
	fw, fh := float64(cw)*scale, float64(ch)*scale
	if m := 0.94; fw > ww*m || fh > wh*m { // a small screen: the same shape, smaller
		k := ww * m / fw
		if k2 := wh * m / fh; k2 < k {
			k = k2
		}
		fw, fh = fw*k, fh*k
	}
	w, h = int32(fw+0.5), int32(fh+0.5)
	x = mi.work.left + (int32(ww)-w)/2
	y = mi.work.top + (int32(wh)-h)/2
	return
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	w := &window
	if w.opt.Resizable {
		if r, done := frameProc(hwnd, m, wp, lp); done {
			return r
		}
	}
	switch m {
	case wmNCCalcSize:
		if wp != 0 { // the client area is the whole window: no title bar, no frame (the shadow stays)
			return 0
		}
	case wmNCHitTest:
		return htClient // nothing to grab at the edges: the size is fixed
	case wmGetMinMaxInfo:
		if w.w > 0 {
			mm := (*minMaxInfo)(ptr(lp))
			mm.minTrack, mm.maxTrack = point{w.w, w.h}, point{w.w, w.h}
			return 0
		}
	case wmSize:
		if w.chromium != nil && wp != sizeMinimized {
			w.chromium.Resize()
		}
	case wmMove, wmMoving:
		if w.chromium != nil {
			w.chromium.NotifyParentWindowPositionChanged()
		}
	case wmSetFocus:
		if w.chromium != nil && w.chromium.GetController() != nil {
			w.chromium.Focus()
		}
	case wmDpiChanged: // moved to a monitor of another scale: Windows suggests the new rectangle
		r := (*rect)(ptr(lp))
		w.w, w.h = r.right-r.left, r.bottom-r.top
		procSetWindowPos.Call(hwnd, 0, uintptr(r.left), uintptr(r.top), uintptr(w.w), uintptr(w.h), swpNoZOrder|swpNoActivate)
		return 0
	case wmAppCommand:
		for {
			select {
			case c := <-w.cmds:
				command(c)
				continue
			default:
			}
			break
		}
		return 0
	case wmAppPage:
		switch wp {
		case pageDrag:
			procReleaseCapture.Call()
			procPostMessageW.Call(hwnd, wmNCLButtonDown, htCaption, 0)
		case pageMin:
			procShowWindow.Call(hwnd, swMinimize)
		case pageClose:
			procPostMessageW.Call(hwnd, wmClose, 0, 0)
		case pageShown:
			reveal()
			if w.opt.Resizable {
				tellMax() // the page hears it from now on, however the window came up
			}
		}
		return 0
	case wmTimer:
		if wp == timerReveal {
			reveal() // the page never said it drew itself: better a window than none
			return 0
		}
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wp, lp)
	return r
}

// cloak takes the window off the screen without hiding it (DWMWA_CLOAK): for Windows and for the browser engine it
// shows, so the page loads and draws as in a window one can see (in a hidden window the engine draws no frame), but
// nothing of it is on the screen. false: Windows refused.
func cloak(hwnd uintptr, on bool) bool {
	v := int32(0)
	if on {
		v = 1
	}
	r, _, _ := procDwmSetWindowAttribute.Call(hwnd, 13, uintptr(unsafe.Pointer(&v)), 4) // DWMWA_CLOAK
	return r == 0
}

// present shows the window as Windows knows it: in front with the keyboard, or (NoActivate) behind the others.
func present() {
	w := &window
	if w.opt.NoActivate {
		procSetWindowPos.Call(w.hwnd, 1, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate) // HWND_BOTTOM
		how := uintptr(swShowNoActivate)
		if frame.max {
			how = swShowNA // as it is: maximised
		}
		procShowWindow.Call(w.hwnd, how)
	} else {
		procShowWindow.Call(w.hwnd, swShow)
		procSetForegroundWindow.Call(w.hwnd)
	}
	procUpdateWindow.Call(w.hwnd)
}

// comeUp presents the new window. It stays off the screen until the page has drawn itself (reveal); the loading logo
// (logo shows it) stands in its place. Without the logo (none asked for, or it can't be shown) the window is there at
// once, in its colour, as before.
func comeUp(logo func() bool) {
	w := &window
	if w.opt.Splash && cloak(w.hwnd, true) {
		if logo() {
			procSetTimer.Call(w.hwnd, timerReveal, revealWait, 0)
		} else {
			cloak(w.hwnd, false)
			w.revealed = true
		}
	} else {
		w.revealed = true
	}
	present()
	frame.presented = true
	w.emit(Event{Event: "ready", HWND: uint64(w.hwnd)})
	if w.revealed && w.opt.Resizable {
		w.emit(Event{Event: "revealed"}) // there already: reveal has nothing left to do
	}
}

// reveal puts the window on the screen (once): until the page has drawn itself it is cloaked and the loading logo
// stands in its place, so the first thing seen of the launcher is the whole launcher. The logo fades out over it.
func reveal() {
	w := &window
	if w.revealed || w.hwnd == 0 {
		return
	}
	w.revealed = true
	procKillTimer.Call(w.hwnd, timerReveal)
	cloak(w.hwnd, false)
	if !w.opt.NoActivate {
		procSetForegroundWindow.Call(w.hwnd)
	}
	leaveSplash()
	if w.opt.Resizable {
		w.emit(Event{Event: "revealed"})
	}
}

// command is one of the parent's commands (on the window's thread).
func command(c Command) {
	w := &window
	switch c.Cmd {
	case "focus":
		if !w.revealed {
			return // still loading: the window has the foreground already and comes on the screen by itself
		}
		iconic, _, _ := procIsIconic.Call(w.hwnd)
		if w.opt.NoActivate {
			if iconic != 0 {
				procShowWindow.Call(w.hwnd, swShowNoActivate)
			}
			return
		}
		if iconic != 0 {
			procShowWindow.Call(w.hwnd, swRestore)
		} else {
			procShowWindow.Call(w.hwnd, swShow)
		}
		if ok, _, _ := procSetForegroundWindow.Call(w.hwnd); ok == 0 {
			procFlashWindow.Call(w.hwnd, 1) // Windows keeps the foreground with another program: the taskbar button flashes
		}
	case "close":
		procPostMessageW.Call(w.hwnd, wmClose, 0, 0)
	case "min": // the mod editor's window takes this one's place: no other window is activated
		procShowWindow.Call(w.hwnd, swShowMinNoActive)
	case "yield":
		// the game is started by Start-Client, not by this process, which has the foreground: without this its
		// window would open behind the launcher's
		if !w.opt.NoActivate && c.PID != 0 {
			procAllowSetForegroundWindow.Call(uintptr(c.PID))
		}
	case "front":
		// only while the launcher's own window has the foreground: a window the player switched to meanwhile keeps it
		if w.opt.NoActivate || c.HWND == 0 {
			return
		}
		if ok, _, _ := procIsWindow.Call(uintptr(c.HWND)); ok == 0 {
			return
		}
		if fg, _, _ := procGetForegroundWindow.Call(); fg == w.hwnd {
			procSetForegroundWindow.Call(uintptr(c.HWND))
		}
	}
}

func run(opt Options, splash []byte, cmds <-chan Command, gone <-chan struct{}, emit func(Event)) int {
	runtime.LockOSThread()
	log.SetOutput(io.Discard) // the binding's own lines
	if _, ok := Available(); !ok {
		emit(Event{Event: "failed", Text: "no WebView2 runtime on this PC"})
		return ExitNoRuntime
	}
	if opt.Width <= 0 || opt.Height <= 0 {
		opt.Width, opt.Height = 1280, 720
	}
	if opt.Title == "" {
		opt.Title = "OpenDawngate"
	}
	procSetProcessDpiAwarenessContext.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)

	inst, _, _ := procGetModuleHandleW.Call(0)
	class, _ := syscall.UTF16PtrFromString(className(opt))
	title, _ := syscall.UTF16PtrFromString(opt.Title)
	icon, _, _ := procLoadIconW.Call(inst, 1) // the program's icon (winres.GroupID)
	small, _, _ := procLoadImageW.Call(inst, 1, 1, 16, 16, 0)
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	brush, _, _ := procCreateSolidBrush.Call(bgr(opt.Background))
	wc := wndClassEx{wndProc: syscall.NewCallback(wndProc), instance: inst, icon: icon, iconSm: small, cursor: cursor,
		background: brush, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		emit(Event{Event: "failed", Text: fmt.Sprintf("the window class: %v", err)})
		return ExitFailed
	}
	w := &window
	var x, y, ww, wh int32
	var scale float64
	style := uintptr(wsPopup | wsCaption | wsThickFrame | wsSysMenu | wsMinimizeBox | wsClipChild)
	var wx, wy, wcx, wcy int32 // the window's rectangle (a resizable one's borders lie outside the page)
	if opt.Resizable {
		b, s, maximised := framePlacement(opt)
		x, y, ww, wh, scale = int32(b.X), int32(b.Y), int32(b.W), int32(b.H), s.Scale
		f := borderWidth(uint32(scale*96 + 0.5))
		wx, wy, wcx, wcy = x-f, y, ww+2*f, wh+f
		style |= wsMaximizeBox
		frame.normal, frame.scale, frame.max, frame.on = b, scale, maximised, s
		if maximised {
			style |= wsMaximize
			x, y, ww, wh = int32(s.Work.X), int32(s.Work.Y), int32(s.Work.W), int32(s.Work.H) // the logo's middle
		}
		w.opt, w.cmds, w.emit = opt, pending, emit
	} else {
		x, y, ww, wh, scale = placement(opt.Width, opt.Height)
		wx, wy, wcx, wcy = x, y, ww, wh
		w.opt, w.cmds, w.emit, w.w, w.h = opt, pending, emit, ww, wh
	}
	// a caption and a thick frame give the window its shadow, its minimise animation and its place in the taskbar;
	// WM_NCCALCSIZE takes both away from what is drawn
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		style, uintptr(wx), uintptr(wy), uintptr(wcx), uintptr(wcy), 0, 0, inst, 0)
	if hwnd == 0 {
		emit(Event{Event: "failed", Text: fmt.Sprintf("the window: %v", err)})
		return ExitFailed
	}
	w.hwnd = hwnd
	margins := [4]int32{0, 0, 0, 1}
	if opt.Resizable {
		margins = [4]int32{0, 0, 1, 0} // its other borders are Windows' own
	}
	procDwmExtendFrameIntoClientArea.Call(hwnd, uintptr(unsafe.Pointer(&margins)))
	dark := int32(1)
	procDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4) // DWMWA_USE_IMMERSIVE_DARK_MODE
	border := uint32(bgr(0x3a3440))
	procDwmSetWindowAttribute.Call(hwnd, 34, uintptr(unsafe.Pointer(&border)), 4) // DWMWA_BORDER_COLOR (Windows 11)
	procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged)
	comeUp(func() bool { return showSplash(splash, inst, x, y, ww, wh, scale, !opt.NoActivate) })

	go func() { // the parent's commands reach the window's thread as a message; the parent's end closes the window
		for {
			select {
			case <-gone:
				if opt.Resizable {
					procPostMessageW.Call(hwnd, wmAppPage, parentGone, 0)
				} else {
					procPostMessageW.Call(hwnd, wmClose, 0, 0)
				}
				return
			case c := <-cmds:
				pending <- c
				procPostMessageW.Call(hwnd, wmAppCommand, 0, 0)
			}
		}
	}()

	c := edge.NewChromium()
	c.DataPath = opt.Data
	// the engine's arguments: none of Edge's background traffic; the login music (the page's) may start without a click
	c.AdditionalBrowserArgs = []string{"--disable-features=msSmartScreenProtection,msEdgeTranslate,AutofillServerCommunication",
		"--disable-background-networking", "--disable-component-update", "--disable-sync", "--no-pings", "--no-first-run",
		"--autoplay-policy=no-user-gesture-required"}
	c.SetErrorCallback(func(err error) {
		emit(Event{Event: "failed", Text: err.Error()})
		os.Exit(ExitFailed)
	})
	c.MessageCallback = func(m string, _ *edge.ICoreWebView2, _ *edge.ICoreWebView2WebMessageReceivedEventArgs) {
		switch m {
		case "drag":
			procPostMessageW.Call(hwnd, wmAppPage, pageDrag, 0)
		case "min":
			procPostMessageW.Call(hwnd, wmAppPage, pageMin, 0)
		case "close":
			procPostMessageW.Call(hwnd, wmAppPage, pageClose, 0)
		case "shown":
			if !w.shown {
				w.shown = true
				procPostMessageW.Call(hwnd, wmAppPage, pageShown, 0)
				emit(Event{Event: "shown"})
			}
		default:
			if n := frameMessages[m]; n != 0 && opt.Resizable {
				procPostMessageW.Call(hwnd, wmAppPage, n, 0)
			}
		}
	}
	c.Embed(hwnd)
	w.chromium = c
	c.SetBackgroundColour(uint8(opt.Background>>16), uint8(opt.Background>>8), uint8(opt.Background), 255)
	c.Resize()
	if s, err := c.GetSettings(); err == nil {
		s.PutAreDefaultContextMenusEnabled(opt.DevTools)
		s.PutAreDevToolsEnabled(opt.DevTools)
		s.PutIsStatusBarEnabled(false)
		s.PutIsZoomControlEnabled(false)
		s.PutIsBuiltInErrorPageEnabled(false)
		s.PutAreBrowserAcceleratorKeysEnabled(opt.DevTools) // no reload, find, print, zoom or view-source keys
		s.PutIsPinchZoomEnabled(false)
		s.PutIsSwipeNavigationEnabled(false)
	}
	c.PutIsGeneralAutofillEnabled(false)
	c.PutIsPasswordAutosaveEnabled(false)
	c.Navigate(opt.URL)
	if !opt.NoActivate {
		c.Focus()
	}

	var mm msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&mm)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&mm)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&mm)))
	}
	c.ShuttingDown()
	emit(Event{Event: "closed"})
	return ExitClosed
}

// pending carries the parent's commands to the window's thread.
var pending = make(chan Command, 8)
