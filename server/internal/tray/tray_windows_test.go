package tray

import (
	"sync"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// fakeShell stands in for the taskbar: the tests show nothing on the desktop.
type fakeShell struct {
	mu    sync.Mutex
	calls []uint32
	data  []notifyIconData
	deny  bool
}

func (f *fakeShell) notify(what uint32, d *notifyIconData) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls, f.data = append(f.calls, what), append(f.data, *d)
	return !f.deny
}

func (f *fakeShell) last(t *testing.T, what uint32) notifyIconData {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.calls) - 1; i >= 0; i-- {
		if f.calls[i] == what {
			return f.data[i]
		}
	}
	t.Fatalf("no call %d of the shell in %v", what, f.calls)
	return notifyIconData{}
}

func (f *fakeShell) count(what uint32) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == what {
			n++
		}
	}
	return n
}

func withShell(t *testing.T) *fakeShell {
	f := &fakeShell{}
	was, wasMenu := shellNotify, trackMenu
	shellNotify = f.notify
	trackMenu = func(uintptr, int32, int32, uintptr) int { return 0 }
	t.Cleanup(func() { shellNotify, trackMenu = was, wasMenu })
	return f
}

func send(tr *Tray, msg uint32, w, l uintptr) { procPostMessageW.Call(tr.hwnd, uintptr(msg), w, l) }

func wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("not within 5 s: %s", what)
}

func TestStructSize(t *testing.T) {
	want := uintptr(976) // NOTIFYICONDATAW of shellapi.h for x64; the shell refuses any other
	if unsafe.Sizeof(uintptr(0)) == 4 {
		want = 956
	}
	if got := unsafe.Sizeof(notifyIconData{}); got != want {
		t.Fatalf("NOTIFYICONDATAW is %d bytes, not %d", got, want)
	}
}

func TestIcon(t *testing.T) {
	f := withShell(t)
	opened, notes := make(chan struct{}, 4), make(chan string, 4)
	tr, err := Start(Options{Tip: "OpenDawngate", Open: func() { opened <- struct{}{} }, NoteClick: func(id string) { notes <- id }})
	if err != nil {
		t.Fatal(err)
	}
	if d := f.last(t, nimAdd); syscall.UTF16ToString(d.tip[:]) != "OpenDawngate" || d.callbackMessage != wmIcon || d.icon == 0 {
		t.Fatalf("the icon went to the shell wrongly: tip %q, message %#x, icon %#x", syscall.UTF16ToString(d.tip[:]), d.callbackMessage, d.icon)
	}
	if d := f.last(t, nimSetVersion); d.version != iconVersion4 {
		t.Fatalf("version %d", d.version)
	}
	send(tr, wmIcon, 0, ninSelect)
	select {
	case <-opened:
	case <-time.After(5 * time.Second):
		t.Fatal("a click on the icon opened nothing")
	}

	// a click without a notification shown says nothing; with one, its id
	send(tr, wmIcon, 0, ninBalloonUserClick)
	if err := tr.Notify(Note{ID: "a", Title: "Players wanted", Text: "Kara calls", Silent: true}); err != nil {
		t.Fatal(err)
	}
	d := f.last(t, nimModify)
	if syscall.UTF16ToString(d.infoTitle[:]) != "Players wanted" || syscall.UTF16ToString(d.info[:]) != "Kara calls" ||
		d.infoFlags&niifNoSound == 0 || d.infoFlags&niifRespectQuietTime == 0 {
		t.Fatalf("the notification went to the shell wrongly: %+v", d.infoFlags)
	}
	send(tr, wmIcon, 0, ninBalloonUserClick)
	select {
	case id := <-notes:
		if id != "a" {
			t.Fatalf("clicked %q", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a click on the notification said nothing")
	}
	if len(notes) != 0 {
		t.Fatal("a click without a notification was passed on")
	}

	// cleared: an older id does nothing, the shown one goes, and a click then says nothing
	n := f.count(nimModify)
	tr.Clear("older")
	tr.Clear("a")
	wait(t, "the notification cleared", func() bool { return f.count(nimModify) == n+1 })
	if d := f.last(t, nimModify); d.flags != nifInfo || d.info[0] != 0 {
		t.Fatal("clearing sends an empty text")
	}

	// a new taskbar gets the icon again, with the tooltip as it is now
	tr.SetTip("Playing")
	send(tr, tr.taskbarCreated, 0, 0)
	wait(t, "the icon added again", func() bool { return f.count(nimAdd) == 2 })
	if d := f.last(t, nimAdd); syscall.UTF16ToString(d.tip[:]) != "Playing" {
		t.Fatalf("tooltip %q", syscall.UTF16ToString(d.tip[:]))
	}
	tr.Close()
	if f.count(nimDelete) != 1 {
		t.Fatal("the icon stays after Close")
	}
	select {
	case <-tr.over:
	default:
		t.Fatal("the thread still runs")
	}
	if err := tr.Notify(Note{ID: "b"}); err == nil {
		t.Fatal("a notification after Close")
	}
	tr.Close() // twice is no harm
}

// TestClicks: one click is one click, a double click only opens (its two halves come as clicks too), Enter opens.
func TestClicks(t *testing.T) {
	f := withShell(t)
	got := make(chan string, 8)
	tr, err := Start(Options{Click: func() { got <- "click" }, Open: func() { got <- "open" }})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	plain := f.last(t, nimAdd).icon
	marked := func(what string, want bool) {
		t.Helper()
		if d := f.last(t, nimModify); (d.icon != plain) != want {
			t.Errorf("%s: the mark is there: %v", what, !want)
		}
	}
	ms, _, _ := procGetDoubleClickTime.Call()
	double := time.Duration(ms) * time.Millisecond
	expect := func(what string, want ...string) {
		t.Helper()
		for _, w := range want {
			select {
			case g := <-got:
				if g != w {
					t.Fatalf("%s: %s, not %s", what, g, w)
				}
			case <-time.After(5 * time.Second):
				t.Fatalf("%s: no %s", what, w)
			}
		}
		select {
		case g := <-got:
			t.Fatalf("%s: %s too many", what, g)
		case <-time.After(double + 200*time.Millisecond):
		}
	}
	send(tr, wmIcon, 0, ninSelect)
	wait(t, "the mark right at the click", func() bool { return f.count(nimModify) == 1 })
	if len(got) != 0 {
		t.Error("the click counted before it could be told from a double click")
	}
	expect("a click", "click")
	marked("a click", true)
	for _, m := range []uintptr{ninSelect, wmDoubleClick, ninSelect} {
		send(tr, wmIcon, 0, m)
	}
	expect("a double click", "open")
	marked("a double click", true) // as before it
	send(tr, wmIcon, 0, ninKeySelect)
	expect("Enter", "open")
	send(tr, wmIcon, 0, ninSelect)
	expect("a click after it", "click")
	marked("a click after it", false)
	send(tr, wmIcon, 0, ninSelect)
	send(tr, wmIcon, 0, ninSelect) // the pointer moved between them: no double click
	expect("two clicks", "click", "click")
	marked("two clicks", false)
}

// TestMuted: the mark is another icon of the same size, made once; a new taskbar gets it as it is.
func TestMuted(t *testing.T) {
	f := withShell(t)
	tr, err := Start(Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	plain := f.last(t, nimAdd).icon
	tr.SetMuted(true)
	tr.SetMuted(true)
	wait(t, "the mark on", func() bool { return f.count(nimModify) == 1 })
	d := f.last(t, nimModify)
	if d.flags != nifIcon || d.icon == plain || d.icon == 0 {
		t.Fatalf("the icon with the mark: flags %#x, icon %#x (plain %#x)", d.flags, d.icon, plain)
	}
	a, b := iconPicture(plain), iconPicture(d.icon)
	if a == nil || b == nil || a.Bounds() != b.Bounds() {
		t.Fatalf("the pictures: %v %v", a, b)
	}
	w := a.Bounds().Dx()
	if a.NRGBAAt(1, 1) != b.NRGBAAt(1, 1) {
		t.Error("the upper left corner changed")
	}
	drawMuted(a)
	if x, y := w-w/4, w-w/4; a.NRGBAAt(x, y) != b.NRGBAAt(x, y) {
		t.Errorf("in the mark: %v, not %v", b.NRGBAAt(x, y), a.NRGBAAt(x, y))
	}
	send(tr, tr.taskbarCreated, 0, 0)
	wait(t, "the icon added again", func() bool { return f.count(nimAdd) == 2 })
	if got := f.last(t, nimAdd).icon; got != d.icon {
		t.Errorf("a new taskbar gets icon %#x, not %#x", got, d.icon)
	}
	tr.SetMuted(false)
	wait(t, "the mark off", func() bool { return f.last(t, nimModify).icon == plain })
}

// TestNoTaskbar: a start with Windows, before the taskbar is there: no error, no notification, and the icon comes.
func TestNoTaskbar(t *testing.T) {
	f := withShell(t)
	f.deny = true
	tr, err := Start(Options{Tip: "x"})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	if err := tr.Notify(Note{ID: "a", Text: "x"}); err == nil {
		t.Fatal("a notification without an icon")
	}
	f.mu.Lock()
	f.deny = false
	f.mu.Unlock()
	send(tr, tr.taskbarCreated, 0, 0)
	wait(t, "the icon there", func() bool { return tr.Notify(Note{ID: "a", Text: "x"}) == nil })
}

func TestMenu(t *testing.T) {
	withShell(t)
	getCount, getID, getState := user32.NewProc("GetMenuItemCount"), user32.NewProc("GetMenuItemID"), user32.NewProc("GetMenuState")
	type line struct {
		id    int
		state uint32
	}
	var seen []line
	var at point
	trackMenu = func(m uintptr, x, y int32, _ uintptr) int {
		at = point{x, y}
		n, _, _ := getCount.Call(m)
		for i := uintptr(0); i < n; i++ {
			id, _, _ := getID.Call(m, i)
			st, _, _ := getState.Call(m, i, 0x400) // MF_BYPOSITION
			seen = append(seen, line{int(int32(id)), uint32(st)})
		}
		return 7
	}
	picked := make(chan int, 1)
	tr, err := Start(Options{Pick: func(id int) { picked <- id }, Menu: func() []Item {
		return []Item{{ID: 5, Text: "Open", Default: true}, {Separator: true}, {ID: 6, Text: "Play", Disabled: true},
			{Text: "Pause", Sub: []Item{{ID: 7, Text: "For an hour", Checked: true}}}}
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	send(tr, wmIcon, uintptr(uint32(0xFFF0)|uint32(20)<<16), wmContextMenu) // x = -16 (a second screen on the left), y = 20
	select {
	case id := <-picked:
		if id != 7 {
			t.Fatalf("picked %d", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no pick")
	}
	if at != (point{-16, 20}) {
		t.Fatalf("the menu opened at %v", at)
	}
	if len(seen) != 4 || seen[0].id != 5 || seen[0].state&0x1000 == 0 || seen[1].state&mfSeparator == 0 ||
		seen[2].id != 6 || seen[2].state&mfGrayed == 0 || seen[3].id != -1 || seen[3].state&mfPopup == 0 {
		t.Fatalf("the menu's lines: %+v", seen)
	}
}

func TestCut(t *testing.T) {
	var f [4]uint16
	put(f[:], "ab😀") // the pair doesn't fit whole
	if got := syscall.UTF16ToString(f[:]); got != "ab" {
		t.Fatalf("%q", got)
	}
	put(f[:], "abcdef")
	if f[3] != 0 {
		t.Fatal("no zero at the end")
	}
}
