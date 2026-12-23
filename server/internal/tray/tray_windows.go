package tray

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procRegisterClassExW                     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW                      = user32.NewProc("CreateWindowExW")
	procDestroyWindow                        = user32.NewProc("DestroyWindow")
	procDefWindowProcW                       = user32.NewProc("DefWindowProcW")
	procGetMessageW                          = user32.NewProc("GetMessageW")
	procTranslateMessage                     = user32.NewProc("TranslateMessage")
	procDispatchMessageW                     = user32.NewProc("DispatchMessageW")
	procPostMessageW                         = user32.NewProc("PostMessageW")
	procPostQuitMessage                      = user32.NewProc("PostQuitMessage")
	procRegisterWindowMessageW               = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu                      = user32.NewProc("CreatePopupMenu")
	procAppendMenuW                          = user32.NewProc("AppendMenuW")
	procSetMenuDefaultItem                   = user32.NewProc("SetMenuDefaultItem")
	procDestroyMenu                          = user32.NewProc("DestroyMenu")
	procTrackPopupMenuEx                     = user32.NewProc("TrackPopupMenuEx")
	procEndMenu                              = user32.NewProc("EndMenu")
	procSetForegroundWindow                  = user32.NewProc("SetForegroundWindow")
	procLoadImageW                           = user32.NewProc("LoadImageW")
	procDestroyIcon                          = user32.NewProc("DestroyIcon")
	procGetSystemMetrics                     = user32.NewProc("GetSystemMetrics")
	procSetTimer                             = user32.NewProc("SetTimer")
	procKillTimer                            = user32.NewProc("KillTimer")
	procGetDoubleClickTime                   = user32.NewProc("GetDoubleClickTime")
	procSetThreadDpiAwarenessContext         = user32.NewProc("SetThreadDpiAwarenessContext")
	procGetModuleHandleW                     = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW                     = shell32.NewProc("Shell_NotifyIconW")
	perMonitorAwareV2                uintptr = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
)

const (
	wmDestroy     = 0x0002
	wmNull        = 0x0000
	wmContextMenu = 0x007B
	wmTimer       = 0x0113
	wmDoubleClick = 0x0203
	wmApp         = 0x8000
	wmIcon        = wmApp + 1 // the shell's messages about the icon
	wmDo          = wmApp + 2 // the functions other goroutines left (Tray.do)

	nimAdd        = 0
	nimModify     = 1
	nimDelete     = 2
	nimSetVersion = 4

	nifMessage = 0x01
	nifIcon    = 0x02
	nifTip     = 0x04
	nifInfo    = 0x10
	nifShowTip = 0x80

	niifUser             = 0x04
	niifNoSound          = 0x10
	niifLargeIcon        = 0x20
	niifRespectQuietTime = 0x80

	ninSelect           = 0x0400 // a click (WM_USER)
	ninKeySelect        = 0x0401 // Enter or the space bar on the icon
	ninBalloonUserClick = 0x0405

	mfSeparator = 0x0800
	mfPopup     = 0x0010
	mfGrayed    = 0x0001
	mfChecked   = 0x0008

	tpmRightButton = 0x0002
	tpmNoNotify    = 0x0080
	tpmReturnCmd   = 0x0100

	iconVersion4 = 4
	programIcon  = 1 // the program's icon (winres.GroupID)
	iconID       = 1
	clickTimer   = 1
)

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	size            uint32
	hwnd            uintptr
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32 // a union with uTimeout
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            [16]byte
	balloonIcon     uintptr
}

type wndClassEx struct {
	size, style                        uint32
	wndProc                            uintptr
	clsExtra, wndExtra                 int32
	instance, icon, cursor, background uintptr
	menuName, className                *uint16
	iconSm                             uintptr
}

type point struct{ x, y int32 }

type message struct {
	hwnd           uintptr
	message        uint32
	wParam, lParam uintptr
	time           uint32
	pt             point
	private        uint32
}

// shellNotify is Shell_NotifyIconW and trackMenu the menu's run (the tests' stand-ins show nothing on the desktop).
var (
	shellNotify = func(what uint32, d *notifyIconData) bool {
		r, _, _ := procShellNotifyIconW.Call(uintptr(what), uintptr(unsafe.Pointer(d)))
		return r != 0
	}
	trackMenu = func(menu uintptr, x, y int32, hwnd uintptr) int {
		// the menu closes at a click beside it only while its window has the foreground; the empty message afterwards
		// makes the next one open at the first click (both from the function's documentation)
		procSetForegroundWindow.Call(hwnd)
		r, _, _ := procTrackPopupMenuEx.Call(menu, tpmRightButton|tpmNoNotify|tpmReturnCmd, uintptr(x), uintptr(y), hwnd, 0)
		procPostMessageW.Call(hwnd, wmNull, 0, 0)
		return int(r)
	}
)

// Tray is the icon.
type Tray struct {
	o    Options
	hwnd uintptr
	over chan struct{} // closed when its thread has ended

	mu   sync.Mutex
	todo []func()
	shut bool

	// the thread's own
	small, large   uintptr
	crossed        uintptr // small with the mute mark (0: not made yet)
	muted          bool
	clicked        bool      // a click that may still turn into a double click
	doubleAt       time.Time // the last double click
	taskbarCreated uint32
	tip            string
	last           string // the last notification shown
	there          bool   // the shell has the icon
	menuOpen       bool
}

// the class's window procedure is one for the process (a callback is never freed); the windows are looked up here
var (
	windowsMu sync.Mutex
	windows   = map[uintptr]*Tray{}
	wndProcCB = sync.OnceValue(func() uintptr { return syscall.NewCallback(wndProc) })
	className = sync.OnceValue(func() *uint16 { p, _ := syscall.UTF16PtrFromString("OpenDawngateTray"); return p })
)

// Start shows the icon. The shell may not be there yet (a start with Windows): the icon then comes when it is.
func Start(o Options) (*Tray, error) {
	t := &Tray{o: o, over: make(chan struct{}), tip: o.Tip, muted: o.Muted}
	up := make(chan error, 1)
	go t.run(up)
	if err := <-up; err != nil {
		return nil, err
	}
	return t, nil
}

func (t *Tray) run(up chan<- error) {
	runtime.LockOSThread() // the window's messages come to this thread; it ends with the goroutine
	defer close(t.over)
	if procSetThreadDpiAwarenessContext.Find() == nil {
		procSetThreadDpiAwarenessContext.Call(perMonitorAwareV2) // a sharp icon and menu, whatever the program itself is
	}
	inst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassEx{wndProc: wndProcCB(), instance: inst, className: className()}
	wc.size = uint32(unsafe.Sizeof(wc))
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))) // registered already: the window below tells
	// an ordinary hidden window, not a message-only one: those don't get the shell's TaskbarCreated
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className())), 0, 0, 0, 0, 0, 0, 0, 0, inst, 0)
	if hwnd == 0 {
		up <- fmt.Errorf("the icon's window wasn't made: %v", err)
		return
	}
	t.hwnd = hwnd
	name, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
	t.taskbarCreated = uint32(r)
	t.small, t.large = loadIcon(inst, 49, 50), loadIcon(inst, 11, 12) // SM_CXSMICON, SM_CXICON
	windowsMu.Lock()
	windows[hwnd] = t
	windowsMu.Unlock()
	t.add()
	up <- nil
	var m message
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	windowsMu.Lock()
	delete(windows, hwnd)
	windowsMu.Unlock()
	for _, h := range []uintptr{t.small, t.large, t.crossed} {
		if h != 0 {
			procDestroyIcon.Call(h)
		}
	}
}

// loadIcon is the program's icon in the size the two metrics name (Windows' own for a program without one: a test).
func loadIcon(inst uintptr, cx, cy int) uintptr {
	w, _, _ := procGetSystemMetrics.Call(uintptr(cx))
	h, _, _ := procGetSystemMetrics.Call(uintptr(cy))
	if r, _, _ := procLoadImageW.Call(inst, programIcon, 1, w, h, 0); r != 0 { // IMAGE_ICON
		return r
	}
	r, _, _ := procLoadImageW.Call(0, 32512, 1, w, h, 0x8000) // IDI_APPLICATION, LR_SHARED
	return r
}

func (t *Tray) data(flags uint32) *notifyIconData {
	d := &notifyIconData{hwnd: t.hwnd, id: iconID, flags: flags}
	d.size = uint32(unsafe.Sizeof(*d))
	return d
}

// put writes s into a field of the shell's, cut to it with its ending zero.
func put(dst []uint16, s string) {
	copy(dst, cut(utf16.Encode([]rune(strings.ReplaceAll(s, "\x00", ""))), len(dst)-1))
}

// add gives the shell the icon (at the start, and again when a new Explorer made a new taskbar).
func (t *Tray) add() {
	d := t.data(nifMessage | nifIcon | nifTip | nifShowTip)
	d.callbackMessage, d.icon = wmIcon, t.icon()
	put(d.tip[:], t.tip)
	if t.there = shellNotify(nimAdd, d); !t.there {
		// a shell that is busy may have taken it although it answered no: then it can be changed
		if t.there = shellNotify(nimModify, d); !t.there {
			t.o.logf("the taskbar takes no icon now: it comes when the taskbar is there")
			return
		}
	}
	v := t.data(0)
	v.version = iconVersion4
	shellNotify(nimSetVersion, v)
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	windowsMu.Lock()
	t := windows[hwnd]
	windowsMu.Unlock()
	if t != nil && t.message(msg, wParam, lParam) {
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

// message handles a message of the icon's window (true: done).
func (t *Tray) message(msg uint32, wParam, lParam uintptr) bool {
	switch {
	case msg == wmDo:
		t.mu.Lock()
		todo := t.todo
		t.todo = nil
		t.mu.Unlock()
		for _, f := range todo {
			f()
		}
	case msg == t.taskbarCreated && msg != 0:
		t.add()
	case msg == wmDestroy:
		if t.there {
			shellNotify(nimDelete, t.data(0))
		}
		procPostQuitMessage.Call(0)
	case msg == wmTimer && wParam == clickTimer:
		t.clickDone()
	case msg == wmIcon:
		switch uint32(lParam & 0xFFFF) { // version 4: the event; the place is in wParam
		case ninSelect:
			t.click()
		case wmDoubleClick:
			if t.clicked {
				procKillTimer.Call(t.hwnd, clickTimer)
				t.clicked = false
				t.mark(!t.muted)
			}
			t.doubleAt = time.Now()
			t.open()
		case ninKeySelect:
			t.open()
		case wmContextMenu:
			t.menu(int32(int16(wParam)), int32(int16(wParam>>16)))
		case ninBalloonUserClick:
			if t.o.NoteClick != nil && t.last != "" {
				t.o.NoteClick(t.last)
			}
		}
	default:
		return false
	}
	return true
}

// click is a click on the icon. The mute mark switches at once; the click itself counts only when it can't be the first
// half of a double click any more. That one's second half comes as a click of its own too, after the double click.
func (t *Tray) click() {
	if t.o.Click == nil {
		t.open()
		return
	}
	ms, _, _ := procGetDoubleClickTime.Call()
	if time.Since(t.doubleAt) <= time.Duration(ms)*time.Millisecond {
		return
	}
	t.clickDone() // two clicks too far apart for a double one
	t.clicked = true
	t.mark(!t.muted)
	procSetTimer.Call(t.hwnd, clickTimer, ms, 0)
}

func (t *Tray) clickDone() {
	procKillTimer.Call(t.hwnd, clickTimer)
	if t.clicked {
		t.clicked = false
		t.o.Click()
	}
}

func (t *Tray) open() {
	if t.o.Open != nil {
		t.o.Open()
	}
}

// menu shows the menu at the icon and passes the line picked on.
func (t *Tray) menu(x, y int32) {
	if t.menuOpen || t.o.Menu == nil {
		return
	}
	m := buildMenu(t.o.Menu())
	if m == 0 {
		return
	}
	defer procDestroyMenu.Call(m)
	t.menuOpen = true
	id := trackMenu(m, x, y, t.hwnd)
	t.menuOpen = false
	if id != 0 && t.o.Pick != nil {
		t.o.Pick(id)
	}
}

// buildMenu is the shell's menu for items (0: none).
func buildMenu(items []Item) uintptr {
	m, _, _ := procCreatePopupMenu.Call()
	if m == 0 {
		return 0
	}
	for _, it := range items {
		if it.Separator {
			procAppendMenuW.Call(m, mfSeparator, 0, 0)
			continue
		}
		text, err := syscall.UTF16PtrFromString(strings.ReplaceAll(it.Text, "&", "&&"))
		if err != nil {
			continue
		}
		flags, id := uintptr(0), uintptr(it.ID)
		if it.Disabled {
			flags |= mfGrayed
		}
		if it.Checked {
			flags |= mfChecked
		}
		if len(it.Sub) > 0 {
			sub := buildMenu(it.Sub)
			if sub == 0 {
				continue
			}
			flags, id = flags|mfPopup, sub // destroyed with its menu
		}
		procAppendMenuW.Call(m, flags, id, uintptr(unsafe.Pointer(text)))
		if it.Default && it.ID != 0 {
			procSetMenuDefaultItem.Call(m, uintptr(it.ID), 0)
		}
	}
	return m
}

// do runs f on the icon's thread (false: the icon is gone).
func (t *Tray) do(f func()) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.shut {
		return false
	}
	t.todo = append(t.todo, f)
	r, _, _ := procPostMessageW.Call(t.hwnd, wmDo, 0, 0)
	return r != 0
}

// Notify shows a notification in place of the one before. Windows keeps it away from the screen itself in its focus
// assist and during a full-screen program.
func (t *Tray) Notify(n Note) error {
	if t == nil {
		return ErrUnsupported
	}
	res := make(chan error, 1)
	if !t.do(func() {
		d := t.data(nifInfo)
		put(d.info[:], n.Text)
		put(d.infoTitle[:], n.Title)
		d.infoFlags = niifUser | niifLargeIcon | niifRespectQuietTime
		d.balloonIcon = t.large
		if n.Silent {
			d.infoFlags |= niifNoSound
		}
		if !t.there || !shellNotify(nimModify, d) {
			res <- errors.New("the taskbar took no notification")
			return
		}
		t.last = n.ID
		res <- nil
	}) {
		return errors.New("the tray icon is gone")
	}
	select {
	case err := <-res:
		return err
	case <-t.over:
		return errors.New("the tray icon is gone")
	case <-time.After(5 * time.Second):
		return errors.New("the taskbar didn't answer")
	}
}

// Clear takes the notification id away when it is still the last one shown.
func (t *Tray) Clear(id string) {
	if t == nil {
		return
	}
	t.do(func() {
		if id == "" || t.last != id {
			return
		}
		t.last = ""
		if t.there {
			shellNotify(nimModify, t.data(nifInfo)) // an empty text takes it away
		}
	})
}

// SetTip changes the icon's tooltip.
func (t *Tray) SetTip(tip string) {
	if t == nil {
		return
	}
	t.do(func() {
		if t.tip == tip {
			return
		}
		t.tip = tip
		if t.there {
			d := t.data(nifTip | nifShowTip)
			put(d.tip[:], tip)
			shellNotify(nimModify, d)
		}
	})
}

// icon is the icon as it is now (on the icon's thread).
func (t *Tray) icon() uintptr {
	if !t.muted {
		return t.small
	}
	if t.crossed == 0 {
		t.crossed = mutedIcon(t.small)
	}
	if t.crossed == 0 {
		return t.small
	}
	return t.crossed
}

// SetMuted puts the mute mark on the icon, or takes it off.
func (t *Tray) SetMuted(muted bool) {
	if t == nil {
		return
	}
	t.do(func() { t.mark(muted) })
}

func (t *Tray) mark(muted bool) {
	if t.muted == muted {
		return
	}
	t.muted = muted
	if t.there {
		d := t.data(nifIcon)
		d.icon = t.icon()
		shellNotify(nimModify, d)
	}
}

// Close takes the icon away and waits for its thread. It must not be called from a callback.
func (t *Tray) Close() {
	if t == nil {
		return
	}
	t.do(func() {
		if t.menuOpen {
			procEndMenu.Call()
		}
		procDestroyWindow.Call(t.hwnd)
	})
	t.mu.Lock()
	t.shut = true
	t.mu.Unlock()
	select {
	case <-t.over:
	case <-time.After(3 * time.Second): // a shell that hangs: the process's end takes the icon away
	}
}
