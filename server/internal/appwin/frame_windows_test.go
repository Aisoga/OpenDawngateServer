package appwin

import (
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// The resizable window's messages on a real window that is never shown and has no page: its frame, its smallest size,
// a screen of another scale, the place it keeps.
func TestFrameMessages(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := syscall.UTF16PtrFromString("OpenDawngateFrameTest")
	wc := wndClassEx{wndProc: syscall.NewCallback(wndProc), className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), 0)
	place := filepath.Join(t.TempDir(), "place.json")
	window.opt = Options{Resizable: true, MinWidth: 500, MinHeight: 320, NoActivate: true, Place: place}
	window.emit = func(Event) {}
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)),
		wsPopup|wsCaption|wsThickFrame|wsSysMenu|wsMinimizeBox|wsMaximizeBox, 100, 90, 700, 400, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	window.hwnd = hwnd
	defer func() { window.hwnd, window.opt, window.emit = 0, Options{}, nil }()
	set := func(x, y, w, h int32) {
		procSetWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
	dpi := windowDPI(hwnd)
	b, scale := borderWidth(dpi), float64(dpi)/96
	set(100, 90, 900, 600)
	if want := (box{int(100 + b), 90, int(900 - 2*b), int(600 - b)}); frame.normal != want || frame.scale != scale {
		t.Errorf("the page's rectangle %+v at %v, want %+v at %v", frame.normal, frame.scale, want, scale)
	}
	set(100, 90, 200, 100)
	if frame.normal.W != scaled(500, scale) || frame.normal.H != scaled(320, scale) {
		t.Errorf("the smallest size: %+v", frame.normal)
	}
	// a screen of 150 %: the window takes the rectangle Windows suggests (one that fits on a screen of 1024 x 768: Windows
	// makes no window larger than the screen)
	r := rect{120, 80, 120 + 960, 80 + 700}
	wndProc(hwnd, wmDpiChanged, 144<<16|144, uintptr(unsafe.Pointer(&r)))
	if want := (box{int(120 + b), 80, int(960 - 2*b), int(700 - b)}); frame.normal != want {
		t.Errorf("after the change of scale: %+v, want %+v", frame.normal, want)
	}
	normal := frame.normal
	quietMax(hwnd, true)
	if !frame.max || frame.normal != normal {
		t.Errorf("maximised %v, the normal rectangle %+v", frame.max, frame.normal)
	}
	wndProc(hwnd, wmEndSession, 1, 0) // Windows' shutdown: gone at once, the place kept
	if ok, _, _ := procIsWindow.Call(hwnd); ok != 0 {
		t.Error("still there after WM_ENDSESSION")
	}
	if p, ok := readPlace(place); !ok || p != (Place{X: normal.X, Y: normal.Y, W: scaled(normal.W, 1/scale), H: scaled(normal.H, 1/scale), Max: true}) {
		t.Errorf("the place kept: %+v %v", p, ok)
	}
}

// testWindow is a resizable window on a desktop of its own, so nothing of it is ever on the user's screen. The test's
// thread belongs to that desktop and ends with it.
func testWindow(t *testing.T, opt Options, f func(hwnd uintptr, events func() []string)) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread() // never unlocked: the thread ends here
		name, _ := syscall.UTF16PtrFromString("OpenDawngateTest")
		desk, _, err := user32.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(name)), 0, 0, 0, 0x10000000, 0)
		if desk == 0 {
			t.Errorf("no desktop: %v", err)
			return
		}
		if r, _, err := user32.NewProc("SetThreadDesktop").Call(desk); r == 0 {
			t.Errorf("the test's desktop: %v", err)
			return
		}
		class, _ := syscall.UTF16PtrFromString("OpenDawngateShowTest")
		wc := wndClassEx{wndProc: syscall.NewCallback(wndProc), className: class}
		wc.size = uint32(unsafe.Sizeof(wc))
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(class)), 0)
		var said []string
		window.opt, window.revealed, window.shown = opt, false, false
		window.emit = func(e Event) { said = append(said, e.Event) }
		hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)),
			wsPopup|wsCaption|wsThickFrame|wsSysMenu|wsMinimizeBox|wsMaximizeBox, 100, 90, 700, 400, 0, 0, 0, 0)
		if hwnd == 0 {
			t.Errorf("no window: %v", err)
			return
		}
		window.hwnd = hwnd
		f(hwnd, func() []string { return append([]string(nil), said...) })
		procDestroyWindow.Call(hwnd)
		window.hwnd, window.opt, window.emit, window.revealed, window.shown = 0, Options{}, nil, false, false
		frame.presented = false
	}()
	<-done
}

// "revealed" comes exactly once in each way the window can come up: with the logo, without one, and when the logo
// can't be shown; and the page hears the maximise state again when it has drawn itself. The launcher's window says
// nothing of it.
func TestRevealedOnce(t *testing.T) {
	orig := tellPage
	defer func() { tellPage = orig }()
	for _, c := range []struct {
		what                    string
		splash, logo, resizable bool
	}{{"the logo", true, true, true}, {"the logo fails", true, false, true}, {"no logo", false, false, true}, {"the launcher's", true, false, false}} {
		told := 0
		tellPage = func(v map[string]any) {
			if v["event"] == "max" {
				told++
			}
		}
		opt := Options{Resizable: c.resizable, Splash: c.splash, MinWidth: 500, MinHeight: 320, NoActivate: true}
		testWindow(t, opt, func(hwnd uintptr, events func() []string) {
			comeUp(func() bool { return c.logo })
			if c.logo && len(events()) != 1 {
				t.Errorf("%s: before the page: %v", c.what, events())
			}
			told = 0 // whatever was said before the page was there reached nobody
			wndProc(hwnd, wmAppPage, pageShown, 0)
			wndProc(hwnd, wmTimer, timerReveal, 0)
			want := "ready revealed"
			if !c.resizable {
				want = "ready"
			}
			if got := strings.Join(events(), " "); got != want {
				t.Errorf("%s: %q, want %q", c.what, got, want)
			}
			if (told > 0) != c.resizable {
				t.Errorf("%s: the page heard the maximise state %d times", c.what, told)
			}
		})
	}
}

// A maximised window moved to another screen (Win+Shift+arrow) keeps that screen.
func TestMaximisedOnAnotherScreen(t *testing.T) {
	left, right := screen{Work: box{-1920, 0, 1920, 1040}, Scale: 1}, screen{Work: box{0, 0, 2880, 1560}, Scale: 1.5}
	if b := onScreen(box{-1800, 100, 1200, 800}, left, right); b != (box{180, 150, 1200, 800}) {
		t.Errorf("moved to the right screen: %+v", b)
	}
	if b := onScreen(box{180, 150, 1200, 800}, right, left); b != (box{-1800, 100, 1200, 800}) {
		t.Errorf("and back: %+v", b)
	}
	at := func(x, y int32) (uintptr, screen) {
		pt := point{x, y}
		mon, _, _ := procMonitorFromPoint.Call(uintptr(*(*int64)(unsafe.Pointer(&pt))), 0)
		if mon == 0 {
			return 0, screen{}
		}
		return mon, monitorScreen(mon)
	}
	first, s1 := at(1, 1)
	other, s2 := at(int32(s1.Work.X+s1.Work.W+100), 100)
	if other == 0 || other == first {
		other, s2 = at(-100, 100)
	}
	if other == 0 {
		t.Skip("one screen")
	}
	place := filepath.Join(t.TempDir(), "place.json")
	testWindow(t, Options{Resizable: true, MinWidth: 500, MinHeight: 320, NoActivate: true, Place: place}, func(hwnd uintptr, _ func() []string) {
		quietMax(hwnd, true)
		b := borderWidth(windowDPI(hwnd))
		procSetWindowPos.Call(hwnd, 0, uintptr(int32(s2.Work.X)-b), uintptr(int32(s2.Work.Y)-b), uintptr(int32(s2.Work.W)+2*b), uintptr(int32(s2.Work.H)+2*b), swpNoZOrder|swpNoActivate)
		wndProc(hwnd, wmEndSession, 1, 0)
	})
	p, ok := readPlace(place)
	b, s, maximised := framePlacement(Options{Place: place, MinWidth: 500, MinHeight: 320})
	if !ok || !maximised || s.Work != s2.Work {
		t.Errorf("opens again on %+v (maximised %v), it was on %+v (kept %+v, %+v)", s.Work, maximised, s2.Work, p, b)
	}
}
