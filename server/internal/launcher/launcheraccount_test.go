package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeLogins is a server list with the front's login side (launcherLogins).
type fakeLogins struct {
	*fakeLauncherServers
	mu       sync.Mutex
	checks   []string // name/password pairs checked
	answer   LoginCheck
	set      []string
	forgets  int
	linkErr  error
	loginsOn bool
}

func (f *fakeLogins) launcherLoginOn() bool { return f.loginsOn }
func (f *fakeLogins) launcherCheckLogin(tag, name, password string) LoginCheck {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.checks = append(f.checks, tag+" "+name+" "+password)
	return f.answer
}
func (f *fakeLogins) launcherSetLogin(name, password string) {
	f.mu.Lock()
	f.set = append(f.set, name+" "+password)
	f.mu.Unlock()
}
func (f *fakeLogins) launcherForgetLogin() { f.mu.Lock(); f.forgets++; f.mu.Unlock() }
func (f *fakeLogins) launcherLinkURL(tag, page string) (string, error) {
	return "http://127.0.9.192:18080/dawngate/pick/0/" + page, f.linkErr
}

// loginRig is newLauncherRig's app with the login: the cover's status writes, the browser and the console kept.
type loginRig struct {
	*launcherRig
	logins  *fakeLogins
	mu      sync.Mutex
	status  []string
	opened  []string
	console strings.Builder
}

func newLoginRig(t *testing.T) *loginRig {
	servers := fakeServerList()
	for i := range servers.sts {
		switch servers.sts[i].Tag {
		case "a":
			servers.sts[i].Signup = signupOpen
		case "d":
			servers.sts[i].Signup = signupClosed
		case ThisPCTag:
			servers.sts[i].Signup = signupLocal
		}
	}
	fl := &fakeLogins{fakeLauncherServers: servers, loginsOn: true, answer: LoginCheck{OK: true, Persona: "Kara"}}
	r := &loginRig{launcherRig: &launcherRig{t: t, servers: servers}, logins: fl}
	r.app = newLauncherApp(fl, launcherGame{park: true,
		prepare: func(tag string, out io.Writer) error { return nil },
		start: func() (gameProcess, error) {
			r.launcherRig.mu.Lock()
			defer r.launcherRig.mu.Unlock()
			g := newFakeProcess(400 + len(r.games))
			r.games = append(r.games, g)
			return g, nil
		},
		loginStatus: func(on bool, server, name string) error {
			r.mu.Lock()
			r.status = append(r.status, fmt.Sprintf("%v %s %s", on, server, name))
			r.mu.Unlock()
			return nil
		},
		openURL: func(u string) error { r.mu.Lock(); r.opened = append(r.opened, u); r.mu.Unlock(); return nil },
		logf: func(format string, a ...any) {
			r.mu.Lock()
			fmt.Fprintf(&r.console, format+"\n", a...)
			r.mu.Unlock()
		},
	}, "a")
	r.app.Probe()
	t.Cleanup(func() { r.app.Quit("the test's end") })
	return r
}

func (r *loginRig) lastStatus() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.status) == 0 {
		return ""
	}
	return r.status[len(r.status)-1]
}

// play logs in on a and starts a game; it returns the game.
func (r *loginRig) play(pw string) *fakeProcess {
	r.t.Helper()
	if err := r.app.Login("a", "kara", pw, false); err != nil {
		r.t.Fatal(err)
	}
	if err := r.app.Play(); err != nil {
		r.t.Fatal(err)
	}
	st := r.waitState(launcherInGame)
	r.launcherRig.mu.Lock()
	g := r.games[len(r.games)-1]
	r.launcherRig.mu.Unlock()
	if st.Game == nil || st.Game.Pid != g.pid {
		r.t.Fatalf("ingame: %+v", st)
	}
	return g
}

// The page's login: the check before any game, the account per server, Play's hand-over to the front and the cover,
// the front's reports (passed, refused, logout, ended) and the page's texts; the password never in the state or a log.
func TestLauncherLogin(t *testing.T) {
	const pw = "made-up-pw-4b"
	r := newLoginRig(t)
	st := r.app.State()
	if !st.Login || st.Account != nil {
		t.Fatalf("the start: %+v", st)
	}
	if err := r.app.Play(); err == nil || !strings.Contains(err.Error(), "Log in to Server a first") {
		t.Errorf("Play before a login: %v", err)
	}
	// refused before the check: a new key, no name, no password
	for _, c := range []struct{ tag, name, pw, want string }{
		{"b", "kara", pw, "review it first"}, {"a", " ", pw, "Type your login name"}, {"a", "kara", "", "Type your password"},
		{"a", "ka\nra", pw, "line breaks"}, {"zz", "kara", pw, "No server"},
	} {
		if err := r.app.Login(c.tag, c.name, c.pw, false); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("login %+v: %v", c, err)
		}
	}
	if len(r.logins.checks) != 0 {
		t.Errorf("checked: %q", r.logins.checks)
	}
	// a wrong password: the server's code as the page's words, no game
	r.logins.answer = LoginCheck{Code: 0x000C}
	if err := r.app.Login("a", "kara", "wrong-"+pw, false); err == nil || err.Error() != "The login name or password is wrong." {
		t.Errorf("a wrong password: %v", err)
	}
	if st := r.app.State(); st.Account != nil || st.Error != "The login name or password is wrong." || st.State != launcherMain {
		t.Errorf("after a wrong password: %+v", st)
	}
	// This PC without passwords: the name only
	r.logins.answer = LoginCheck{OK: true, Skipped: SkippedLocal}
	if err := r.app.Login(ThisPCTag, "kara", "", false); err != nil {
		t.Errorf("This PC: %v", err)
	}
	r.logins.answer = LoginCheck{OK: true, Persona: "Kara"}
	g := r.play(pw)
	st = r.app.State()
	if !strings.Contains(st.Message, "Logging in to Server a as kara") || r.lastStatus() != "true Server a kara" {
		t.Errorf("the game's start: %q, cover %q", st.Message, r.lastStatus())
	}
	if r.logins.set[len(r.logins.set)-1] != "kara "+pw {
		t.Errorf("the front's login: %q", r.logins.set)
	}
	r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn, Server: "a"})
	if st := r.app.State(); st.Message != "Playing on Server a" {
		t.Errorf("after the login: %q", st.Message)
	}
	oldWait := endedWait
	endedWait = 50 * time.Millisecond
	t.Cleanup(func() { endedWait = oldWait })
	r.app.loginEvent(LauncherEvent{Kind: LauncherEnded})
	if st := r.app.State(); st.Message != textEnded("Server a") || st.State != launcherInGame {
		t.Errorf("after the connection's end: %+v", st)
	}
	time.Sleep(200 * time.Millisecond)
	if st := r.app.State(); st.Message != textEndedWait("Server a") {
		t.Errorf("a while after the connection's end: %q", st.Message)
	}
	// a re-login that passes in time keeps the page's line at Playing on
	r.app.loginEvent(LauncherEvent{Kind: LauncherEnded})
	r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn, Server: "a"})
	time.Sleep(200 * time.Millisecond)
	if st := r.app.State(); st.Message != "Playing on Server a" {
		t.Errorf("after a re-login: %q", st.Message)
	}
	// a kick: the re-login refused with the account's code; the page says why, the game is closed, the login forgotten
	r.app.loginEvent(LauncherEvent{Kind: LauncherRefused, Code: 0x0065, Server: "a"})
	st = r.waitState(launcherMain)
	if st.Error != "This account has been disabled by the server's operator." || st.Exit != "The game was closed: its login was refused." ||
		st.Account != nil || g.closes != 1 {
		t.Errorf("after the refusal: %+v (closes %d)", st, g.closes)
	}
	if r.lastStatus() != "false  " {
		t.Errorf("the cover after the game: %q", r.lastStatus())
	}
	// the in-game Log out: the game's logout alone ends nothing (a quit sends it too); the cover's press after it,
	// refused by the front, does: closed, the page's Log in form with no error
	g = r.play(pw)
	r.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn, Server: "a"})
	r.app.loginEvent(LauncherEvent{Kind: LauncherLogout, Server: "a"})
	if st := r.app.State(); st.Account == nil || st.State != launcherInGame {
		t.Errorf("after the logout: %+v", st)
	}
	r.app.loginEvent(LauncherEvent{Kind: LauncherRefused, Code: FrontErrLoggedOut, Front: true})
	st = r.waitState(launcherMain)
	if st.Error != "" || st.Exit != textLoggedOut || st.Account != nil {
		t.Errorf("after the logout's refusal: %+v", st)
	}
	// a logout with neither the game's end nor a login after it (the game hangs): closed after the grace, and the
	// login stays, as after a quit (TestLauncherQuitKeepsLogin has the cases)
	old := relogoutGrace
	relogoutGrace = 50 * time.Millisecond
	t.Cleanup(func() { relogoutGrace = old })
	g = r.play(pw)
	r.app.loginEvent(LauncherEvent{Kind: LauncherLogout, Server: "a"})
	if st := r.waitState(launcherMain); st.Exit != "The game was closed." || g.closes != 1 || st.Account == nil {
		t.Errorf("a logout without a refusal: %+v", st)
	}
	// the re-login cap, and a front refusal at the first login (the server gone)
	for _, c := range []struct {
		code uint16
		want string
	}{{FrontErrRelogins, "three times within five minutes"}, {FrontErrUnreachable, "Server a doesn't answer."}} {
		r.play(pw)
		r.app.loginEvent(LauncherEvent{Kind: LauncherRefused, Code: c.code, Front: true})
		if st := r.waitState(launcherMain); !strings.Contains(st.Error, c.want) {
			t.Errorf("code %#x: %+v", c.code, st)
		}
	}
	// a crash is told as one, whatever the login said
	g = r.play(pw)
	r.app.loginEvent(LauncherEvent{Kind: LauncherLogout, Server: "a"})
	g.end(0xC0000005)
	if st := r.waitState(launcherMain); st.Exit != "The game crashed (code 0xC0000005)." {
		t.Errorf("a crash after a logout: %q", st.Exit)
	}
	// the page's Log out; an event with no game is only logged
	if err := r.app.Login("a", "kara", pw, false); err != nil {
		t.Fatal(err)
	}
	if err := r.app.Logout("a"); err != nil || r.app.State().Account != nil || r.logins.forgets != 1 {
		t.Errorf("Log out: %v %+v", err, r.app.State())
	}
	r.app.loginEvent(LauncherEvent{Kind: LauncherRefused, Code: 0x000C})
	if st := r.app.State(); st.Error != "" {
		t.Errorf("an event without a game: %+v", st)
	}
	// the links: as the sign-up mode allows
	if u, err := r.app.Link("a", "signup"); err != nil || !strings.HasSuffix(u, "/pick/0/signup") || len(r.opened) != 1 {
		t.Errorf("a's sign-up: %q %v", u, err)
	}
	for _, c := range []struct{ tag, page, want string }{
		{"d", "signup", "takes no new accounts"}, {ThisPCTag, "password", "needs no account"}, {"a", "terms", "No such page"},
	} {
		if _, err := r.app.Link(c.tag, c.page); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("link %+v: %v", c, err)
		}
	}
	if _, err := r.app.Link("d", "password"); err != nil {
		t.Errorf("d's password page: %v", err)
	}
	// the password: in no state and in no console line
	raw, _ := json.Marshal(r.app.State())
	r.mu.Lock()
	console := r.console.String()
	r.mu.Unlock()
	if strings.Contains(string(raw), pw) || strings.Contains(console, pw) {
		t.Errorf("the password leaked:\n%s\n%s", raw, console)
	}
	if !strings.Contains(console, "logged in on the page for a as kara (persona Kara; checked)") {
		t.Errorf("console:\n%s", console)
	}
}

// Without the front's launcher mode (LAUNCH1's servers) the page has no login: Play as before, the calls 501.
func TestLauncherLoginOff(t *testing.T) {
	r := newLauncherRig(t)
	if st := r.app.State(); st.Login || st.Account != nil {
		t.Errorf("the state: %+v", st)
	}
	fl := &fakeLogins{fakeLauncherServers: fakeServerList()}
	if a := newLauncherApp(fl, launcherGame{}, "a"); a.logins != nil {
		t.Error("a front without launcher mode logs in")
	}
	for _, err := range []error{r.app.Login("a", "kara", "x", false), r.app.Logout("a")} {
		var ce *launcherCallError
		if !asCallErr(err, &ce) || ce.code != http.StatusNotImplemented {
			t.Errorf("without the login: %v", err)
		}
	}
}

func asCallErr(err error, ce **launcherCallError) bool {
	c, ok := err.(*launcherCallError)
	*ce = c
	return ok
}

// The texts: plain words, no code as the main text but for an unknown code.
func TestLoginCodeText(t *testing.T) {
	for code, want := range map[uint16]string{
		0x000B: "The login name or password is wrong.", 0x002B: "This account has been banned.",
		0x4072: "Too many logins from this PC: wait a minute, then try again.", FrontErrNewKey: "S shows a key you haven't trusted yet: review it first.",
		FrontErrLoggedOut: textLoggedOut, 0x1234: "S refused the login (code 0x1234).",
	} {
		if got := loginCodeText(code, "S"); got != want {
			t.Errorf("%#x: %q, want %q", code, got, want)
		}
	}
}

// --test-login-hold: only a run's first login waits.
func TestLauncherLoginHold(t *testing.T) {
	l := &LauncherLogin{Hold: 3 * time.Second}
	l.SetCredentials("kara", "x")
	if _, _, _, fe := l.admit(); fe != nil || l.hold() != 3*time.Second {
		t.Fatalf("the first login: %v %v", fe, l.hold())
	}
	if _, _, _, fe := l.admit(); fe != nil || l.hold() != 0 {
		t.Errorf("a re-login: %v %v", fe, l.hold())
	}
	l.SetCredentials("kara", "x")
	if l.admit(); l.hold() != 3*time.Second {
		t.Errorf("the next Play's first login: %v", l.hold())
	}
}
