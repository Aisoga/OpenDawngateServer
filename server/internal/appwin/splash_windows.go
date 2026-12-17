//go:build windows

package appwin

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	procUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	procSetTimer            = user32.NewProc("SetTimer")
	procKillTimer           = user32.NewProc("KillTimer")
	procGetDC               = user32.NewProc("GetDC")
	procReleaseDC           = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	procSelectObject        = gdi32.NewProc("SelectObject")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procDeleteDC            = gdi32.NewProc("DeleteDC")
)

const (
	wsExTopmost     = 0x00000008
	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	wmTimer = 0x0113

	timerSplash = 1 // the logo's opacity
	timerReveal = 2 // the window shows at the latest (the page never said it drew itself)

	splashTick = 33 // milliseconds between two opacities
)

type bitmapInfoHeader struct {
	size          uint32
	width, height int32
	planes, bits  uint16
	compression   uint32
	sizeImage     uint32
	xPPM, yPPM    int32
	used, needed  uint32
}

// logo is the loading logo's window (the window's thread only).
var logo struct {
	hwnd    uintptr
	dc, bmp uintptr
	old     uintptr
	x, y    int32
	w, h    int32
	born    time.Time
	leaving time.Time // set: fading out
	from    byte      // the opacity the fade out began at
	alpha   byte
}

// showSplash shows the logo in the middle of the rectangle the launcher's window will take (false: no picture, or
// Windows refused; the launcher's window then just shows when it is ready). top keeps it above the other windows;
// without it (a test run on a desktop somebody works at) it goes behind them.
func showSplash(png []byte, inst uintptr, x, y, w, h int32, scale float64, top bool) bool {
	if len(png) == 0 || logo.hwnd != 0 {
		return false
	}
	lw, lh := splashSize(scale, 2*splashW, 2*splashH)
	pix, err := splashPixels(png, lw, lh)
	if err != nil {
		return false
	}
	bi := bitmapInfoHeader{width: int32(lw), height: -int32(lh), planes: 1, bits: 32} // top row first
	bi.size = uint32(unsafe.Sizeof(bi))
	var bits unsafe.Pointer
	dc, _, _ := procCreateCompatibleDC.Call(0)
	bmp, _, _ := procCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dc == 0 || bmp == 0 || bits == nil {
		return false
	}
	copy(unsafe.Slice((*byte)(bits), len(pix)), pix)
	old, _, _ := procSelectObject.Call(dc, bmp)

	class, _ := syscall.UTF16PtrFromString("OpenDawngateLoading")
	wc := wndClassEx{wndProc: syscall.NewCallback(splashProc), instance: inst, className: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	// layered: drawn from the picture with its own transparency; a tool window without activation: no taskbar
	// button, never the keyboard; transparent: clicks go through it
	ex := uintptr(wsExLayered | wsExToolWindow | wsExNoActivate | wsExTransparent)
	if top {
		ex |= wsExTopmost
	}
	l := &logo
	l.x, l.y, l.w, l.h = x+(w-int32(lw))/2, y+(h-int32(lh))/2, int32(lw), int32(lh)
	hwnd, _, _ := procCreateWindowExW.Call(ex, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), wsPopup,
		uintptr(l.x), uintptr(l.y), uintptr(l.w), uintptr(l.h), 0, 0, inst, 0)
	if hwnd == 0 {
		procSelectObject.Call(dc, old)
		procDeleteObject.Call(bmp)
		procDeleteDC.Call(dc)
		return false
	}
	l.hwnd, l.dc, l.bmp, l.old, l.born = hwnd, dc, bmp, old, time.Now()
	paintSplash(0)
	if !top {
		procSetWindowPos.Call(hwnd, 1, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate) // HWND_BOTTOM
	}
	procShowWindow.Call(hwnd, swShowNoActivate)
	procSetTimer.Call(hwnd, timerSplash, splashTick, 0)
	return true
}

// paintSplash draws the logo at an opacity.
func paintSplash(alpha byte) {
	l := &logo
	l.alpha = alpha
	pos, size, zero := point{l.x, l.y}, point{l.w, l.h}, point{}
	blend := [4]byte{0, 0, alpha, 1} // AC_SRC_OVER, 0, the opacity, AC_SRC_ALPHA
	screen, _, _ := procGetDC.Call(0)
	procUpdateLayeredWindow.Call(l.hwnd, screen, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&size)), l.dc,
		uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&blend)), 2) // ULW_ALPHA
	procReleaseDC.Call(0, screen)
}

// leaveSplash begins the logo's fade out (the launcher's window shows under it).
func leaveSplash() {
	if l := &logo; l.hwnd != 0 && l.leaving.IsZero() {
		l.leaving, l.from = time.Now(), l.alpha
	}
}

func splashProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	l := &logo
	switch m {
	case wmTimer:
		if wp == timerSplash && hwnd == l.hwnd {
			if l.leaving.IsZero() {
				paintSplash(splashAlpha(int(time.Since(l.born).Milliseconds())))
			} else if a := splashLeaving(l.from, int(time.Since(l.leaving).Milliseconds())); a > 0 {
				paintSplash(a)
			} else {
				procDestroyWindow.Call(hwnd)
			}
			return 0
		}
	case wmDestroy:
		if hwnd == l.hwnd {
			procKillTimer.Call(hwnd, timerSplash)
			procSelectObject.Call(l.dc, l.old)
			procDeleteObject.Call(l.bmp)
			procDeleteDC.Call(l.dc)
			l.hwnd, l.dc, l.bmp = 0, 0, 0
		}
		return 0 // not the program's end: that is the launcher's window's
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wp, lp)
	return r
}
