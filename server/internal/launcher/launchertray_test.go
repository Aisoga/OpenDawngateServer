package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/tray"
)

// No test shows an icon on this PC's desktop: a launcher in the tests has none unless its test makes one (newTrayRig,
// or --test-tray's stand-in).
func init() { trayPossible = func() bool { return false } }

// fakeIcon is an icon that keeps what it was given.
type fakeIcon struct {
	o     tray.Options
	mu    sync.Mutex
	notes []tray.Note
	tips  []string
	muted []bool // each change of the mute mark
	ended bool
}

func (f *fakeIcon) Notify(n tray.Note) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.notes = append(f.notes, n)
	return nil
}
func (f *fakeIcon) SetTip(s string) { f.mu.Lock(); f.tips = append(f.tips, s); f.mu.Unlock() }
func (f *fakeIcon) SetMuted(m bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if n := len(f.muted); n == 0 && m || n > 0 && f.muted[n-1] != m {
		f.muted = append(f.muted, m)
	}
}

// mark is the icon as it is: with the mute mark or not, and its tooltip.
func (f *fakeIcon) mark() (muted bool, tip string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.muted) > 0 && f.muted[len(f.muted)-1], f.tips[len(f.tips)-1]
}
func (f *fakeIcon) Close() { f.mu.Lock(); f.ended = true; f.mu.Unlock() }
func (f *fakeIcon) shown() []tray.Note {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.notes)
}

// line is the menu's line with the id (nil: not there).
func (f *fakeIcon) line(id int) *tray.Item {
	var find func([]tray.Item) *tray.Item
	find = func(items []tray.Item) *tray.Item {
		for _, it := range items {
			if it.ID == id && !it.Separator {
				return &it
			}
			if s := find(it.Sub); s != nil {
				return s
			}
		}
		return nil
	}
	return find(f.o.Menu())
}

// trayRig is a launcher with an icon, logged in on server a, and windows and games that do nothing.
type trayRig struct {
	*launcherRig
	icon     *fakeIcon
	settings *launcherSettings
	winMu    sync.Mutex
	wins     []*appWindow
	prep     error
	joined   []playerCallJoin
	dropped  int
	focused  []int
	busy     bool
	front    bool
}

func newTrayRig(t *testing.T) *trayRig {
	t.Helper()
	fl := &fakeLogins{fakeLauncherServers: fakeServerList(), loginsOn: true, answer: LoginCheck{OK: true, Persona: "Kara"}}
	r := &trayRig{launcherRig: &launcherRig{t: t, servers: fl.fakeLauncherServers}, icon: &fakeIcon{},
		settings: newLauncherSettings(filepath.Join(t.TempDir(), launcherSettingsFile), nil)}
	win := &launcherWindows{}
	r.app = newLauncherApp(fl, launcherGame{focus: win.show,
		prepare: func(tag string, out io.Writer) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.tags = append(r.tags, tag)
			return r.prep
		},
		start: func() (gameProcess, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			g := newFakeProcess(500 + len(r.games))
			r.games = append(r.games, g)
			return g, nil
		},
		closeGame: func(g gameProcess, _ bool) { g.Close() },
	}, "a")
	r.app.windows, win.closed = win, r.app.WindowClosed
	oldPossible, oldStart := trayPossible, startTray
	trayPossible = func() bool { return true }
	startTray = func(o tray.Options) (trayIcon, error) { r.icon.o = o; return r.icon, nil }
	end := r.app.withTray(launcherRun{settings: r.settings, window: true}, r.open)
	trayPossible, startTray = oldPossible, oldStart
	r.app.playing = func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.busy }
	r.app.notes.playing = r.app.playing
	r.app.gameFront = func(int) bool { r.mu.Lock(); defer r.mu.Unlock(); return r.front }
	r.app.gameFocus = func(pid int) { r.mu.Lock(); r.focused = append(r.focused, pid); r.mu.Unlock() }
	r.app.joinCall = func(c playerCallJoin) { r.mu.Lock(); r.joined = append(r.joined, c); r.mu.Unlock() }
	r.app.dropCall = func() { r.mu.Lock(); r.dropped++; r.mu.Unlock() }
	win.adopt(r.open())
	r.app.Probe()
	if err := r.app.Login("a", "kara", "pw-of-kara", false); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.app.Quit("the test's end"); end() })
	return r
}

func (r *trayRig) open() *appWindow {
	w := &appWindow{how: "window", closed: make(chan struct{})}
	r.winMu.Lock()
	r.wins = append(r.wins, w)
	r.winMu.Unlock()
	return w
}

func (r *trayRig) opened() int { r.winMu.Lock(); defer r.winMu.Unlock(); return len(r.wins) }

// x closes the newest window as the player does.
func (r *trayRig) x() {
	r.winMu.Lock()
	w := r.wins[len(r.wins)-1]
	r.winMu.Unlock()
	close(w.closed)
}

func (r *trayRig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); !ok(); time.Sleep(2 * time.Millisecond) {
		if time.Now().After(end) {
			r.t.Fatalf("not within 5 s: %s (state %+v)", what, r.app.State().State)
		}
	}
}

func (r *trayRig) gone() bool { return r.app.windows.get() == nil }
func (r *trayRig) quits() bool {
	select {
	case <-r.app.Quitting():
		return true
	default:
		return false
	}
}

func (r *trayRig) set(c settingsChange) {
	r.t.Helper()
	if err := r.app.SetSettings(c); err != nil {
		r.t.Fatal(err)
	}
}

// play starts a game and logs it in.
func (r *trayRig) play() *fakeProcess {
	r.t.Helper()
	n := len(r.games)
	if err := r.app.Play(); err != nil {
		r.t.Fatal(err)
	}
	r.waitState(launcherInGame)
	g := r.game(n)
	r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn})
	return g
}

func ptr[T any](v T) *T { return &v }

// The window's X: it quits until the player has answered, then does what they chose, and during a game it is only the
// window that goes, whatever they chose.
func TestTrayX(t *testing.T) {
	for _, c := range []struct {
		close string
		quits bool
	}{{"", true}, {closeQuits, true}, {closeToTray, false}} {
		t.Run("close="+c.close, func(t *testing.T) {
			r := newTrayRig(t)
			if c.close != "" {
				r.set(settingsChange{Close: &c.close})
			}
			r.x()
			if c.quits {
				r.until("the launcher quits", r.quits)
				return
			}
			r.until("the window is gone", r.gone)
			time.Sleep(30 * time.Millisecond)
			if r.quits() || r.app.State().State != launcherMain {
				t.Fatalf("the launcher didn't stay: %+v", r.app.State())
			}
			if r.app.watched() {
				t.Error("the list is still probed with no window")
			}
			r.icon.o.Open()
			r.until("the icon opens a window", func() bool { return !r.gone() && r.opened() == 2 })
		})
	}
	for _, c := range []string{"", closeQuits, closeToTray} {
		t.Run("in a game, close="+c, func(t *testing.T) {
			r := newTrayRig(t)
			if c != "" {
				r.set(settingsChange{Close: &c})
			}
			if err := r.app.Play(); err != nil {
				t.Fatal(err)
			}
			r.waitState(launcherInGame)
			r.x() // before the login: the window is still there
			r.until("the window is gone", r.gone)
			g := r.game(0)
			g.end(0)
			r.until("the game's end opens a window", func() bool { return !r.gone() && r.opened() == 2 })
			if r.quits() {
				t.Error("the launcher quit after the game")
			}
		})
	}
}

// The window goes at the game's login and comes back at its end, a crash too; its own close is never taken for the X.
func TestTrayWindowDuringAGame(t *testing.T) {
	r := newTrayRig(t)
	for i, code := range []uint32{0, 0xC0000005} {
		if err := r.app.Play(); err != nil {
			t.Fatal(err)
		}
		r.waitState(launcherInGame)
		if r.gone() {
			t.Fatal("the window went before the login: a refused login would show nowhere")
		}
		r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn})
		r.until("the login closes the window", r.gone)
		r.x() // its process has ended
		r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn})
		time.Sleep(20 * time.Millisecond)
		if r.quits() {
			t.Fatal("the closed window counted as the X")
		}
		r.game(i).end(code)
		r.until("the game's end opens it", func() bool { return !r.gone() && r.opened() == i+2 })
	}
	if st := r.app.State(); !strings.Contains(st.Exit, "crashed") {
		t.Errorf("the page after the crash: %q", st.Exit)
	}
}

// An editor's Test leaves the launcher's window alone.
func TestTrayWindowAtATest(t *testing.T) {
	r := newTrayRig(t)
	r.app.mu.Lock()
	r.app.test, r.app.gameTest = &editorTest{editor: "mod-editor"}, true
	r.app.mu.Unlock()
	r.app.hideForGame()
	time.Sleep(20 * time.Millisecond)
	if r.gone() {
		t.Error("the window went at a Test's login")
	}
	r.app.mu.Lock()
	r.app.test, r.app.gameTest = nil, false
	r.app.mu.Unlock()
}

// What went wrong is never said to nobody: with the window closed meanwhile, a failed Play opens one.
func TestTrayFailureIsShown(t *testing.T) {
	r := newTrayRig(t)
	r.set(settingsChange{Close: ptr(closeToTray)})
	r.x()
	r.until("the window is gone", r.gone)
	r.mu.Lock()
	r.prep = errors.New("no room on the disk")
	r.mu.Unlock()
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.until("a window opens", func() bool { return !r.gone() })
	if st := r.app.State(); !strings.Contains(st.Error, "no room on the disk") {
		t.Errorf("the page says %q", st.Error)
	}
}

// A second start opens the window that is gone.
func TestTraySecondStart(t *testing.T) {
	r := newTrayRig(t)
	r.set(settingsChange{Close: ptr(closeToTray)})
	r.x()
	r.until("the window is gone", r.gone)
	r.app.Focus()
	r.until("a window opens", func() bool { return !r.gone() && r.opened() == 2 })
}

// Without an icon the launcher behaves as before it: nothing hides, the X quits, no settings on the page.
func TestNoTray(t *testing.T) {
	r := newLoginRig(t)
	win := &launcherWindows{closed: func() {}}
	r.app.windows = win
	win.adopt(&appWindow{how: "window", closed: make(chan struct{})})
	r.play("pw-of-kara")
	r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn})
	time.Sleep(20 * time.Millisecond)
	if win.get() == nil {
		t.Error("the window went")
	}
	if st := r.app.State(); st.Settings != nil {
		t.Errorf("settings without an icon: %+v", st.Settings)
	}
	r.app.WindowClosed()
	r.app.mu.Lock()
	after := r.app.quitAfter
	r.app.mu.Unlock()
	if !after {
		t.Error("the X during a game doesn't end the launcher after it")
	}
	r.app.Focus() // a second start changes nothing about that
	r.app.mu.Lock()
	after = r.app.quitAfter
	r.app.mu.Unlock()
	if !after {
		t.Error("a second start took the end back, with no window to show")
	}
}

// The menu's lines: Play only when it can, Close the game while one runs, the pause.
func TestTrayMenu(t *testing.T) {
	r := newTrayRig(t)
	if p := r.icon.line(trayPlay); p == nil || p.Disabled || p.Text != "Play on Server a" {
		t.Errorf("Play: %+v", p)
	}
	if r.icon.line(trayCloseGame) != nil || !r.icon.line(trayOpen).Default {
		t.Error("the menu without a game")
	}
	r.icon.o.Pick(trayPlay)
	r.waitState(launcherInGame)
	if r.icon.line(trayPlay) != nil || r.icon.line(trayCloseGame) == nil || r.icon.line(trayQuit).Text != "Quit and close the game" {
		t.Error("the menu during a game")
	}
	r.icon.o.Pick(trayCloseGame)
	r.waitState(launcherMain)

	r.icon.o.Pick(trayPauseHour)
	r.until("paused", func() bool { return r.icon.line(trayResume) != nil })
	if r.icon.line(trayPauseHour) != nil || r.app.State().Settings.Paused == "" {
		t.Error("the menu and the page while paused")
	}
	r.icon.o.Pick(trayResume)
	r.until("resumed", func() bool { return r.icon.line(trayPauseHour) != nil })

	r.icon.o.Pick(traySettings)
	r.until("the page opens the settings", func() bool { return r.app.State().Show == "settings" })
	r.app.Shown()
	if r.app.State().Show != "" {
		t.Error("the settings open again and again")
	}

	if err := r.app.Logout("a"); err != nil {
		t.Fatal(err)
	}
	if p := r.icon.line(trayPlay); p == nil || !p.Disabled {
		t.Errorf("Play without a login: %+v", p)
	}
	r.icon.o.Pick(trayQuit)
	r.until("Quit", r.quits)
}

// One click on the icon turns every notification off, the next one on again; the mute mark shows while none is shown,
// whatever the reason, and goes by itself when a pause runs out.
func TestTrayMuted(t *testing.T) {
	r := newTrayRig(t)
	at := time.Now()
	var clock sync.Mutex
	r.settings.now = func() time.Time { clock.Lock(); defer clock.Unlock(); return at }
	is := func(what string, muted bool, says string) {
		t.Helper()
		r.until(what, func() bool {
			m, tip := r.icon.mark()
			return m == muted && strings.Contains(tip, says) && (muted || !strings.Contains(tip, "Notifications")) && r.icon.line(trayNotes).Checked != muted
		})
	}
	is("the start", false, "")
	r.icon.o.Click()
	is("a click", true, "Notifications are off. Click to turn them on.")
	if r.settings.get().notesOn() || r.opened() != 1 {
		t.Error("they stay on, or a window opened")
	}
	r.icon.o.Click()
	is("the next click", false, "")

	r.icon.o.Pick(trayPauseHour)
	is("paused", true, "Notifications are paused")
	r.icon.o.Click()
	is("a click while paused", false, "")
	if _, paused := r.settings.get().pausedUntil(at); paused || !r.settings.get().notesOn() {
		t.Error("the pause stays")
	}

	// the pause runs out: the mark goes without anybody doing anything
	r.settings.change(func(p *launcherPrefs) { p.Paused = at.Add(time.Second).Unix() })
	r.app.tip()
	is("a short pause", true, "paused")
	clock.Lock()
	at = at.Add(time.Minute)
	clock.Unlock()
	is("the pause is over", false, "")

	// every kind off: nothing is shown either, and a click leads to the switches
	off := map[string]bool{}
	for _, k := range noteKinds {
		off[k.ID] = false
	}
	r.set(settingsChange{Kinds: off})
	is("every kind off", true, "Notifications are off")
	r.icon.o.Click()
	r.until("the settings open", func() bool { return r.app.State().Show == "settings" })
	is("still nothing to show", true, "Notifications are off")
	r.set(settingsChange{Kinds: map[string]bool{noteQueue: true}})
	is("one kind on", false, "")
	r.icon.o.Pick(trayNotes)
	is("the menu's line", true, "Notifications are off")
}

// What a server sends is off until the player asks for it; the answer at the first X sets it.
func TestNotificationsOptIn(t *testing.T) {
	r := newTrayRig(t)
	if k := r.app.wantedCalls(); k != nil {
		t.Errorf("without the player's choice it listens for %v", k)
	}
	var asked []string
	for _, k := range r.app.State().Settings.Kinds {
		if k.Calls {
			asked = append(asked, k.ID)
			if k.On {
				t.Errorf("%s is on", k.ID)
			}
		}
	}
	if strings.Join(asked, " ") != "custom queue" {
		t.Errorf("the question offers %v", asked)
	}
	var c settingsChange
	if err := json.Unmarshal([]byte(`{"close":"tray","kinds":{"queue":true,"custom":false}}`), &c); err != nil {
		t.Fatal(err)
	}
	r.set(c)
	if k := r.app.wantedCalls(); strings.Join(k, " ") != "queue" || r.settings.get().Close != closeToTray {
		t.Errorf("after the answer: %v, %+v", k, r.settings.get())
	}
	if err := r.app.SetSettings(settingsChange{Kinds: map[string]bool{"custom": true, "another": true}}); err == nil {
		t.Error("an unknown kind was taken")
	}
	if k := r.app.wantedCalls(); strings.Join(k, " ") != "queue" {
		t.Errorf("a refused change was kept in part: %v", k)
	}
}

// Every setting is kept over a restart; what was never set isn't written, and a broken file counts as none.
func TestSettingsKept(t *testing.T) {
	r := newTrayRig(t)
	r.set(settingsChange{Close: ptr(closeToTray)})
	b, _ := os.ReadFile(r.settings.file)
	if s := string(b); strings.Contains(s, "sound") || strings.Contains(s, "kinds") || strings.Contains(s, "notifications") {
		t.Errorf("the file holds what was never set: %s", s)
	}
	r.set(settingsChange{Notes: ptr(false), Sound: ptr(false), Pause: ptr("hour")})
	for _, k := range noteKinds {
		var c settingsChange
		json.Unmarshal([]byte(fmt.Sprintf(`{"kind":{"id":%q,"on":%v}}`, k.ID, !k.On)), &c)
		r.set(c)
	}
	var c settingsChange
	json.Unmarshal([]byte(`{"server":{"tag":"a","on":false}}`), &c)
	r.set(c)

	again := newLauncherSettings(r.settings.file, nil).get()
	if _, paused := again.pausedUntil(time.Now()); again.Close != closeToTray || again.notesOn() || again.soundOn() || !again.muted("A.example") || !paused {
		t.Errorf("after a restart: %+v", again)
	}
	for _, k := range noteKinds {
		if again.kindOn(k) == k.On {
			t.Errorf("%s isn't kept", k.ID)
		}
	}
	for body, want := range map[string]int{`{"close":"hide"}`: 400, `{"kind":{"id":"nope","on":true}}`: 404,
		`{"server":{"tag":"zz","on":true}}`: 404, `{"pause":"forever"}`: 400, `{"autostart":true}`: 409} {
		var c settingsChange
		json.Unmarshal([]byte(body), &c)
		var ce *launcherCallError
		if err := r.app.SetSettings(c); !errors.As(err, &ce) || ce.code != want {
			t.Errorf("%s: %v, want %d", body, err, want)
		}
	}
	os.WriteFile(r.settings.file, []byte("{broken"), 0o600)
	if p := newLauncherSettings(r.settings.file, nil).get(); p.Close != "" || !p.notesOn() {
		t.Errorf("a broken file: %+v", p)
	}
}

func TestPauseUntilTomorrow(t *testing.T) {
	at := func(d, h int) time.Time { return time.Date(2026, 12, d, h, 30, 0, 0, time.Local) }
	for _, c := range []struct{ now, want time.Time }{{at(23, 20), at(24, 6).Add(-30 * time.Minute)}, {at(24, 2), at(24, 6).Add(-30 * time.Minute)}} {
		if got, ok := pauseTime("tomorrow", c.now); !ok || !got.Equal(c.want) {
			t.Errorf("at %s: until %s, want %s", c.now, got, c.want)
		}
	}
}

// The start with Windows is a value in the registry, and Windows' own switch for it counts.
func TestAutostart(t *testing.T) {
	reg := &memRegistry{}
	old := autostartRegistry
	autostartRegistry = reg
	defer func() { autostartRegistry = old }()
	s := newAutostart(`C:\Games\Start-Client.exe`, false)
	if s.on() {
		t.Error("on without a value")
	}
	if err := s.set(true); err != nil || !s.on() {
		t.Fatalf("on: %v %v", err, s.on())
	}
	if v, _ := reg.Get(autostartRoot, autostartName); v != `"C:\Games\Start-Client.exe" --tray` {
		t.Errorf("the value %q", v)
	}
	reg.Set(autostartMarks, autostartName, "\x03")
	if s.on() {
		t.Error("on although it is switched off in Windows")
	}
	if s.set(true); !s.on() {
		t.Error("the launcher's switch doesn't bring it back")
	}
	other := newAutostart(`D:\Other\Start-Client.exe`, false)
	if other.on() {
		t.Error("another folder's launcher counts as this one")
	}
	other.set(false)
	if !s.on() {
		t.Error("another folder's launcher switched this one off")
	}
	if s.set(false); s.on() {
		t.Error("it isn't off")
	}
	newAutostart(`C:\t.exe`, true).set(true)
	if _, ok := reg.Get(autostartRoot, autostartName); ok {
		t.Error("a test lane wrote into the player's own key")
	}
}

// Every kind of notification obeys every switch.
func TestNotificationSwitches(t *testing.T) {
	now := time.Date(2026, 12, 23, 20, 0, 0, 0, time.Local)
	for _, k := range noteKinds {
		for _, c := range []struct {
			what string
			set  func(p *launcherPrefs, n *launcherNotes)
			show bool
		}{
			{"nothing set", func(p *launcherPrefs, _ *launcherNotes) { p.Kinds = nil }, k.On},
			{"its switch on", func(p *launcherPrefs, _ *launcherNotes) { p.Kinds = map[string]bool{k.ID: true} }, true},
			{"its switch off", func(p *launcherPrefs, _ *launcherNotes) { p.Kinds = map[string]bool{k.ID: false} }, false},
			{"all off", func(p *launcherPrefs, _ *launcherNotes) { p.Notes = ptr(false) }, false},
			{"paused", func(p *launcherPrefs, _ *launcherNotes) { p.Paused = now.Add(time.Minute).Unix() }, false},
			{"the pause over", func(p *launcherPrefs, _ *launcherNotes) { p.Paused = now.Add(-time.Minute).Unix() }, true},
			{"the game in front", func(_ *launcherPrefs, n *launcherNotes) { n.front = func() bool { return true } }, false},
			{"the server muted", func(p *launcherPrefs, _ *launcherNotes) { p.Muted = []string{"A.Example"} }, !k.Calls},
			{"a match running", func(_ *launcherPrefs, n *launcherNotes) { n.playing = func() bool { return true } }, !k.Calls},
			{"no sound", func(p *launcherPrefs, _ *launcherNotes) { p.Sound = ptr(false) }, true},
		} {
			s := newLauncherSettings(filepath.Join(t.TempDir(), "s.json"), nil)
			s.now = func() time.Time { return now }
			icon := &fakeIcon{}
			n := &launcherNotes{settings: s, out: icon.Notify, logf: t.Logf}
			s.change(func(p *launcherPrefs) { p.Kinds = map[string]bool{k.ID: true}; c.set(p, n) })
			if got := n.show(k.ID, "a.example", "title", "text", nil); got != c.show || (len(icon.shown()) == 1) != c.show {
				t.Errorf("%s, %s: shown %v, want %v", k.ID, c.what, got, c.show)
			}
			if got := icon.shown(); c.show && got[0].Silent != (c.what == "no sound") {
				t.Errorf("%s, %s: silent %v", k.ID, c.what, got[0].Silent)
			}
		}
	}
	n := &launcherNotes{settings: newLauncherSettings(filepath.Join(t.TempDir(), "s.json"), nil), out: (&fakeIcon{}).Notify, logf: t.Logf}
	if n.show("a kind without a switch", "", "t", "x", nil) {
		t.Error("a kind that isn't in the table was shown")
	}
}

// Two calls are at least callEvery apart, and a notification's click works once.
func TestNotificationCallsAndClick(t *testing.T) {
	now := time.Now()
	s := newLauncherSettings(filepath.Join(t.TempDir(), "s.json"), nil)
	s.now = func() time.Time { return now }
	s.change(func(p *launcherPrefs) { p.Kinds = map[string]bool{noteCustom: true} })
	icon := &fakeIcon{}
	n := &launcherNotes{settings: s, out: icon.Notify, logf: t.Logf}
	clicks := make(chan string, 4)
	if !n.show(noteCustom, "a.example", "1", "", func() { clicks <- "1" }) || n.show(noteCustom, "b.example", "2", "", nil) {
		t.Fatal("the first call shows, the second right after it doesn't")
	}
	if !n.show(noteMatch, "", "m", "", func() { clicks <- "m" }) {
		t.Error("a match's start waits for the calls")
	}
	now = now.Add(callEvery)
	if !n.show(noteCustom, "b.example", "3", "", func() { clicks <- "3" }) {
		t.Error("the next call doesn't show")
	}
	got := icon.shown()
	n.clicked(got[0].ID) // an old one in Windows' list
	n.clicked(got[2].ID)
	n.clicked(got[2].ID)
	if c := <-clicks; c != "3" {
		t.Errorf("click %s", c)
	}
	select {
	case c := <-clicks:
		t.Errorf("a second click: %s", c)
	case <-time.After(30 * time.Millisecond):
	}
}

// The match the player waits for: one notification, whose click brings the game forward; none while they look at it.
func TestTrayMatchStarting(t *testing.T) {
	r := newTrayRig(t)
	g := r.play()
	r.app.gameMoved(psMenu, psQueue)
	r.app.gameMoved(psQueue, psSetup)
	r.app.gameMoved(psSetup, psMatch)
	notes := r.icon.shown()
	if len(notes) != 1 || notes[0].Title != "Your match is starting" {
		t.Fatalf("notifications: %+v", notes)
	}
	r.icon.o.NoteClick(notes[0].ID)
	r.until("the game comes forward", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.focused) == 1 && r.focused[0] == g.pid })
	r.mu.Lock()
	r.front = true
	r.mu.Unlock()
	r.app.gameMoved(psQueue, psSetup)
	if len(r.icon.shown()) != 1 {
		t.Error("a notification while the game is in front")
	}
}

// The tracker tells of each change once.
func TestTrackerMoved(t *testing.T) {
	tr := newPresenceTracker(nil)
	got := make(chan string, 8)
	tr.onMoved(func(from, to presenceState) { got <- fmt.Sprint(from, ">", to) })
	tr.atLogin(false)
	if s := <-got; s != fmt.Sprint(psLogin, ">", psMenu) {
		t.Error(s)
	}
	tr.mu.Lock()
	tr.publish()
	tr.publish()
	tr.mu.Unlock()
	select {
	case s := <-got:
		t.Errorf("told again without a change: %s", s)
	case <-time.After(30 * time.Millisecond):
	}
}

// --tray starts without a window when the copy is there; the icon's menu opens one, and its X goes back to the icon.
func TestTrayStart(t *testing.T) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	r := newStartRig(t)
	first := r.start(false, "--"+TrayFlag) // the copy isn't there yet: a window shows how it is made, and without an icon stays
	first.wait(launcherMain)
	if n := r.windows(); n != 1 {
		t.Fatalf("%d windows opened for the first setup\n%s", n, first.out.String())
	}
	r.closeWindow()
	first.exit()
	r.wins = nil

	hook := filepath.Join(t.TempDir(), "tray.txt")
	run := r.start(false, "--"+TrayFlag, "--"+TrayTestFlag, hook)
	run.wait(launcherMain)
	if n := r.windows(); n != 0 {
		t.Fatalf("%d windows opened\n%s", n, run.out.String())
	}
	if code, _, raw := run.post("/api/tray", fmt.Sprintf(`{"pick":%d}`, trayOpen)); code != http.StatusOK {
		t.Fatalf("the hook's pick: %d %s", code, raw)
	}
	for end := time.Now().Add(5 * time.Second); r.windows() == 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("no window\n%s", run.out.String())
		}
	}
	if code, _, raw := run.post("/api/settings", `{"close":"tray"}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, raw)
	}
	time.Sleep(50 * time.Millisecond) // the window is the launcher's now
	r.closeWindow()
	select {
	case code := <-run.done:
		t.Fatalf("the X ended the launcher (%d)\n%s", code, run.out.String())
	case <-time.After(300 * time.Millisecond):
	}
	run.post("/api/tray", fmt.Sprintf(`{"pick":%d}`, trayQuit))
	if code := run.exit(); code != 0 {
		t.Fatalf("exit %d\n%s", code, run.out.String())
	}
	if b, _ := os.ReadFile(hook); !strings.Contains(string(b), `"closed":true`) {
		t.Errorf("the icon stayed: %s", b)
	}
}

func (run *startRun) post(path, body string) (int, map[string]any, string) {
	run.rig.t.Helper()
	req, _ := http.NewRequest("POST", run.base+path, strings.NewReader(body))
	req.Header.Set(launcherTokenHeader, run.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var m map[string]any
	json.Unmarshal(raw, &m)
	return resp.StatusCode, m, string(raw)
}
