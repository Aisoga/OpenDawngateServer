package launcher

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/web"
)

// The login without a form (M38): in launcher mode the launcher page checks the login before
// the game starts (CheckLogin, the server's web.LauncherLoginPath through the tunnel), Start-Client keeps the run's
// name and password in memory (LauncherLogin.SetCredentials), the login movie's own LOGIN is pressed by our cover
// (client_ui/loginauto) and the front swaps the run's credentials into whatever login the game sends (swapLogin), to the
// preselected server. The login's outcome, a logout and the end of the game's Blaze connection go back to Start-Client
// (Report). Without Front.Launcher nothing here runs: the front is the picker's, byte for byte.

// The front's launcher-mode refusals (after FrontErrAdded; the game's LOGIN ERROR panel, under the cover, shows
// "*** [00ED0001]": the locale package has no line for them, the cover says "see the launcher").
const (
	// FrontErrLoggedOut: launcher mode, the game logs in again after its own logout (the player logged out in it, or
	// the AFK kick did; a game that quits sends the logout too but no login after it), or Start-Client holds no
	// login: the login is refused, Start-Client closes the game and the page shows its Log in form.
	FrontErrLoggedOut uint16 = 0x00ED
	// FrontErrRelogins: launcher mode, MaxRelogins automatic logins within ReloginWindow already: refused, so a server
	// that ends every session meets no endless loop; the page explains.
	FrontErrRelogins uint16 = 0x00EE
)

// LoginHoldFlag is Start-Client's test hook that holds each game's first login in launcher mode (LauncherLogin.Hold).
const LoginHoldFlag = "test-login-hold"

// LoginCoverOffFlag is Start-Client's test hook for a control run: in launcher mode the cover's status file stays off, so
// the game shows its own login form and nothing logs in (LAUNCH4b's capture series with and without the cover).
const LoginCoverOffFlag = "test-login-cover-off"

// LoginNotesFlag is Start-Client's test hook that makes the cover note its facts in the game's log (LAUNCH4b's
// off-screen evidence: loads of files that don't exist, each a FileDepot.cpp 138 assert line). Never for a player:
// a normal Play's status file has no notes line (moviepatch.LoginStatus).
const LoginNotesFlag = "test-login-notes"

// MaxRelogins automatic logins (every login of a run after its first: after a kick or a dropped connection the game
// comes back to its login screen and the cover presses LOGIN again) are let through within ReloginWindow.
const (
	MaxRelogins   = 3
	ReloginWindow = 5 * time.Minute
)

// LauncherEventKind names what a LauncherEvent reports.
type LauncherEventKind string

const (
	// LauncherLoggedIn: the server answered the game's login (the game leaves the login screen).
	LauncherLoggedIn LauncherEventKind = "ok"
	// LauncherRefused: the login was refused, by the server (its Authentication code) or by the front (Front true: its
	// own code, FrontErr*); Start-Client closes the game and the page shows the code's text.
	LauncherRefused LauncherEventKind = "refused"
	// LauncherLogout: the game sent Authentication::logout: its Quit (the process ends next), or the player's Log out
	// or the AFK kick's own logout (the game logs in again next, which the front refuses: FrontErrLoggedOut).
	LauncherLogout LauncherEventKind = "logout"
	// LauncherEnded: the game's Blaze connection of a login that passed has ended (the game closed or crashed, or the
	// connection dropped: the game then reconnects and its next login is a re-login).
	LauncherEnded LauncherEventKind = "ended"
)

// LauncherEvent is one report to Start-Client.
type LauncherEvent struct {
	Kind   LauncherEventKind
	Code   uint16 // LauncherRefused: the error code
	Front  bool   // LauncherRefused: the front's own refusal
	Server string // the server's tag ("" when the login never got that far)
	// Kept: the login was by the kept login (LAUNCH5, SetToken). A LauncherRefused of the server's with Kept means the
	// token is dead: the front has deleted its file already (keptLoginDead), the page asks for the password. Not so at
	// the banned code (NP7): the file stays, the launcher's next check says whether the ban has an end.
	Kept bool
}

// LauncherLogin is the front's launcher mode (Front.Launcher). Its zero value holds no login: every login is refused
// with FrontErrLoggedOut until SetCredentials.
type LauncherLogin struct {
	// Report gets the events (nil: none). It is called from the front's goroutines with no lock held and must not block.
	Report func(LauncherEvent)
	// Now is the clock of the re-login cap (nil: time.Now).
	Now func() time.Time
	// Hold is a test hook (--test-login-hold): the first login after SetCredentials waits this long before it is passed
	// on, so the login screen's cover stays up for a picture (0: none).
	Hold time.Duration

	mu        sync.Mutex
	name, pw  string
	tok       string // the kept login's token (SetToken; memory only): sent as TOKN with PASS empty
	set       bool
	loggedOut bool
	logins    int         // logins let through since SetCredentials
	relogins  []time.Time // the re-logins let through within ReloginWindow
}

// SetCredentials sets the run's login (the page's checked name and password; with local trust any password), and
// starts the run's count afresh: the next login is a first one.
func (l *LauncherLogin) SetCredentials(name, password string) {
	l.mu.Lock()
	l.name, l.pw, l.tok, l.set, l.loggedOut, l.logins, l.relogins = name, password, "", true, false, 0, nil
	l.mu.Unlock()
}

// SetToken sets the run's login to a kept login (LAUNCH5: Front.UseKeptLogin, Start-Client's restart without typing):
// the game's logins carry the token in TOKN and PASS empty. Otherwise as SetCredentials.
func (l *LauncherLogin) SetToken(name, token string) {
	l.mu.Lock()
	l.name, l.pw, l.tok, l.set, l.loggedOut, l.logins, l.relogins = name, "", token, true, false, 0, nil
	l.mu.Unlock()
}

// Forget drops the run's login (the page's Log out): the next login is refused with FrontErrLoggedOut.
func (l *LauncherLogin) Forget() {
	l.mu.Lock()
	l.name, l.pw, l.tok, l.set = "", "", "", false
	l.mu.Unlock()
}

// Kept reports whether the run's login is a kept login (SetToken).
func (l *LauncherLogin) Kept() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.set && l.tok != ""
}

// Name is the run's login name ("" without one).
func (l *LauncherLogin) Name() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.name
}

func (l *LauncherLogin) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

// admit lets one login of the game through, with the run's credentials, or refuses it: no login set, a logout in this
// run (FrontErrLoggedOut), or MaxRelogins re-logins within ReloginWindow (FrontErrRelogins).
func (l *LauncherLogin) admit() (name, password, token string, fe *frontError) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case !l.set:
		return "", "", "", frontErr(FrontErrLoggedOut, "launcher mode: no login from the launcher (log in on its page)")
	case l.loggedOut:
		return "", "", "", frontErr(FrontErrLoggedOut, "launcher mode: the player logged out in the game; the launcher logs in again")
	}
	if l.logins > 0 {
		now := l.now()
		kept := l.relogins[:0]
		for _, at := range l.relogins {
			if now.Sub(at) < ReloginWindow {
				kept = append(kept, at)
			}
		}
		l.relogins = kept
		if len(kept) >= MaxRelogins {
			return "", "", "", frontErr(FrontErrRelogins, "launcher mode: %d logins again within %s already: refused (the launcher says why)",
				len(kept), ReloginWindow)
		}
		l.relogins = append(l.relogins, now)
	}
	l.logins++
	return l.name, l.pw, l.tok, nil
}

// hold is the wait before a login is passed on: Hold for a run's first login, else none.
func (l *LauncherLogin) hold() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.logins == 1 {
		return l.Hold
	}
	return 0
}

// loggedOutNow notes the game's logout: the next login is refused.
func (l *LauncherLogin) loggedOutNow() {
	l.mu.Lock()
	l.loggedOut = true
	l.mu.Unlock()
}

func (l *LauncherLogin) report(ev LauncherEvent) {
	if l != nil && l.Report != nil {
		l.Report(ev)
	}
}

// launcherConn is a Blaze connection's launcher-mode state.
type launcherConn struct {
	in atomic.Bool // a login on it passed and no logout since: its end is reported
}

// launcherLogin is Authentication::login in launcher mode: the tag, the typed name and the typed password are ignored;
// the run's credentials go to the preselected server (resolve's untagged login), through the same switch as the
// picker's logins.
func (bc *blazeConn) launcherLogin(fr fire.Frame, raw []byte) {
	f := bc.f
	name, pw, tok, fe := f.Launcher.admit()
	if fe != nil {
		bc.errorReply(fr, fe)
		return
	}
	if d := f.Launcher.hold(); d > 0 {
		f.logf("launcher mode: the game's first login held %s (--%s)", d, LoginHoldFlag)
		time.Sleep(d)
	}
	typed, out, err := swapLoginToken(raw, name, pw, tok)
	if err != nil {
		bc.errorReply(fr, frontErr(FrontErrServer, "the login request: %v", err))
		return
	}
	b, err := f.resolve("")
	if err != nil {
		bc.errorReply(fr, asFrontError(err))
		return
	}
	how := " (launcher mode: the launcher's login)"
	if tok != "" {
		how = " (launcher mode: the kept login)"
	}
	bc.switchLogin(fr, b, out, name, typed, how)
}

// swapLogin is a login request with MAIL and PASS replaced by name and password (launcher mode): the header kept but
// its length, every other member as sent. Like cleanLogin it refuses a payload that doesn't encode again to its own
// bytes, and one without MAIL or PASS. typed is MAIL as the game sent it (for the log; never PASS).
func swapLogin(raw []byte, name, password string) (typed string, out []byte, err error) {
	return swapLoginToken(raw, name, password, "")
}

// swapLoginToken is swapLogin, and with a token (the kept login, LAUNCH5) also TOKN replaced by it and PASS by "" (the
// request must have a TOKN string; the game's always has, empty). Without a token TOKN stays as sent.
func swapLoginToken(raw []byte, name, password, token string) (typed string, out []byte, err error) {
	if token != "" {
		password = ""
	}
	payload := fire.Payload(raw)
	st, err := tdf.Decode(payload)
	if err != nil {
		return "", nil, fmt.Errorf("doesn't decode: %v", err)
	}
	typed, _ = st.Str("MAIL")
	if !bytes.Equal(tdf.Encode(st), payload) {
		return typed, nil, errors.New("doesn't encode again as sent")
	}
	var mail, pass bool
	tokn := token == ""
	for i := range st.Fields {
		switch st.Fields[i].Label {
		case "TOKN":
			if _, ok := st.Fields[i].Value.(string); ok && token != "" {
				st.Fields[i].Value, tokn = token, true
			}
		case "MAIL":
			if _, ok := st.Fields[i].Value.(string); ok {
				st.Fields[i].Value, mail = name, true
			}
		case "PASS":
			if _, ok := st.Fields[i].Value.(string); ok {
				st.Fields[i].Value, pass = password, true
			}
		}
	}
	if !mail || !pass || !tokn {
		return typed, nil, errors.New("no MAIL, PASS or TOKN string")
	}
	out, err = fire.WithPayload(raw, tdf.Encode(st))
	return typed, out, err
}

// LoginCheck is the launcher page's login check (CheckLogin): the server's answer, or why none was asked.
type LoginCheck struct {
	OK      bool
	Persona string // the account's persona name (OK, or refused with a Ban)
	// Code is the refusal's code: the server's Authentication code (the game's login would get it), or the front's
	// (FrontErrUnreachable, FrontErrNoGateway, FrontErrKeyChanged, FrontErrNewKey: the page shows the key to confirm,
	// FrontErrVersion, FrontErrServer)
	Code uint16
	// Skipped says why no check ran and the game's own login decides (OK is then true): SkippedLocal, SkippedThisPC,
	// SkippedOlder.
	Skipped string
	// Kept (LAUNCH5): Start-Client keeps a login for the server (CheckLoginStay wrote it, CheckKeptLogin found it
	// still kept); Days is the server's lifetime from the last use.
	Kept bool
	Days int
	// Ban is a refused account's ban (NP7; nil: none said, as by an older server), Warning a warning its player hasn't
	// read yet (OK; nil: none).
	Ban     *LoginBan
	Warning *LoginWarning

	token string // the server's token of a check with stay: never leaves the front (CheckLoginStay keeps it)
}

// LoginBan is why and until when an account is banned, as the server's check said it.
type LoginBan struct {
	Until   time.Time // zero: no end
	Reason  string    // "": set by hand
	Strikes int       // the strike's number, 1 to 3 (0: set by hand)
}

// LoginWarning is a warning the account's player hasn't confirmed.
type LoginWarning struct {
	ID      int64
	Reason  string
	Strikes int // 1 to 3
}

// Why CheckLogin asked no server.
const (
	SkippedLocal  = "local"   // This PC without passwords: any name logs in
	SkippedThisPC = "this-pc" // This PC isn't running yet (the game's login starts it)
	SkippedOlder  = "older"   // the server has no check (a release before it answers 404)
)

// loginCheckTimeout bounds the check's request through the tunnel (a login hashes once: well under a second).
const loginCheckTimeout = 20 * time.Second

// CheckLogin asks server b whether name and password would log in (the page's Log in, before the game starts): through
// the current session's tunnel when it is b's, else through a short tunnel session of its own (the sign-up pages'
// precedent, front_pages.go), which never trusts a key: a new one is FrontErrNewKey (the page confirms it), a changed
// one FrontErrKeyChanged. This PC without passwords is skipped. The password goes only into the request's body.
func (f *Front) CheckLogin(b Bookmark, name, password string) LoginCheck {
	c := f.launcherCheck(b, web.LauncherLoginRequest{Name: name, Password: password})
	c.token = ""
	return c
}

// launcherCheck sends one ask of the check (web.LauncherLoginRequest: a password, with stay, by a kept login's token, or
// its Log out) as CheckLogin describes; its answer's token, if any, is in the unexported field.
func (f *Front) launcherCheck(b Bookmark, q web.LauncherLoginRequest) LoginCheck {
	if b.Tag == ThisPCTag && f.ThisPC != nil {
		if f.ThisPC.signupMode() == signupLocal {
			return LoginCheck{OK: true, Skipped: SkippedLocal}
		}
		if st, _ := f.ThisPC.status(); st != "" {
			return LoginCheck{OK: true, Skipped: SkippedThisPC}
		}
		if tb, ok := f.Bookmarks.ThisPC(); ok {
			b = tb
		}
	}
	open, code := f.launcherDial(b, "launcher login check")
	if code != 0 {
		return LoginCheck{Code: code}
	}
	start := time.Now()
	up, done, err := open()
	if err != nil {
		f.logf("launcher login check for %s: no stream: %v", b.Tag, err)
		return LoginCheck{Code: FrontErrUnreachable}
	}
	defer done()
	defer up.Close()
	c, err := postLoginCheck(up, q)
	switch {
	case err != nil:
		f.logf("launcher login check for %s: %v", b.Tag, err)
		return LoginCheck{Code: FrontErrServer}
	case c.Skipped != "":
		f.logf("launcher login check for %s: the server has none (a release before it): the game's login decides", b.Tag)
	case c.OK:
		f.logf("launcher login check for %s: the login would pass (persona %q, %s)", b.Tag, c.Persona, time.Since(start).Round(time.Millisecond))
	default:
		f.logf("launcher login check for %s: the server would refuse the login (error %#04x)", b.Tag, c.Code)
	}
	return c
}

// launcherDial is how the launcher reaches server b's HTTP port: through the current session's tunnel when it is b's,
// else through a short tunnel session of its own, for which b is probed first (its key, its version). code is the
// front's own refusal (0: open works); what names the asker in the log. open's second result ends the session.
func (f *Front) launcherDial(b Bookmark, what string) (open func() (net.Conn, func(), error), code uint16) {
	src := &net.TCPAddr{IP: f.TunnelIP, Port: 1}
	if s := f.current(); s != nil && s.b.Tag == b.Tag && s.b.Gateway() == b.Gateway() && s.c.Up() {
		open = func() (net.Conn, func(), error) {
			up, err := s.c.OpenStream(s.serverPort(f, f.Ports.HTTP), src)
			return up, func() {}, err
		}
	} else {
		start, code := f.launcherTunnel(b, what)
		if code != 0 {
			return nil, code
		}
		open = func() (net.Conn, func(), error) {
			tc, err := start()
			if err != nil {
				return nil, nil, err
			}
			up, err := tc.OpenStream(f.Ports.HTTP, src)
			if err != nil {
				tc.Close()
				return nil, nil, err
			}
			return up, tc.Close, nil
		}
	}
	return open, 0
}

// launcherTunnel gets a tunnel session of the launcher's own to server b ready (the login check's, or the one it listens
// for calls through: listen.go): start opens it. It never trusts a key: the code says why there is none (0: there is).
func (f *Front) launcherTunnel(b Bookmark, what string) (start func() (*tunnel.Client, error), code uint16) {
	info, err := tunnel.ProbeInfo(b.Gateway(), f.ConnectTimeout, f.dialerFor(b.Address))
	if err != nil {
		p := f.classifyDial(b, err, f.ConnectTimeout)
		f.logf("%s for %s: %v", what, b.Tag, p)
		return nil, p.code
	}
	r := probeResult{reachable: true, pin: info.Pin, version: info.Version, versionErr: info.VersionErr}
	if err := f.checkVersion(b, r); err != nil {
		f.logf("%s for %s: %v", what, b.Tag, err)
		return nil, asFrontError(err).code
	}
	switch state, known := f.pinState(b, info.Pin); state {
	case "changed":
		f.logf("%s for %s: its key changed (%s, trusted %s)", what, b.Tag, info.Pin.Fingerprint(), known.Fingerprint())
		return nil, FrontErrKeyChanged
	case "new":
		f.logf("%s for %s: its key %s isn't trusted yet", what, b.Tag, info.Pin.Fingerprint())
		return nil, FrontErrNewKey
	}
	return func() (*tunnel.Client, error) {
		tc := &tunnel.Client{Log: f.Log, Gateway: b.Gateway(), Pin: info.Pin, TunnelIP: f.TunnelIP, External: true,
			DialTimeout: f.ConnectTimeout, Release: f.releaseFor(b, info.Version), Maps: f.installedMaps()}
		if err := tc.Start(); err != nil {
			return nil, err
		}
		return tc, nil
	}, 0
}

// postLoginCheck sends the check on a stream to the server's HTTP port and reads its answer.
func postLoginCheck(up net.Conn, q web.LauncherLoginRequest) (LoginCheck, error) {
	body, _ := json.Marshal(q)
	up.SetDeadline(time.Now().Add(loginCheckTimeout))
	req := fmt.Sprintf("POST %s HTTP/1.1\r\nHost: dawngate\r\nContent-Type: application/json\r\nContent-Length: %d\r\n"+
		"Connection: close\r\n\r\n", web.LauncherLoginPath, len(body))
	if _, err := up.Write(append([]byte(req), body...)); err != nil {
		return LoginCheck{}, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(up, 64<<10)), nil)
	if err != nil {
		return LoginCheck{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return LoginCheck{OK: true, Skipped: SkippedOlder}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return LoginCheck{}, fmt.Errorf("the server answered %s", resp.Status)
	}
	var a web.LauncherLoginAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&a); err != nil {
		return LoginCheck{}, fmt.Errorf("the answer: %v", err)
	}
	if !a.OK && a.Code == 0 {
		return LoginCheck{}, errors.New("the answer has neither ok nor a code")
	}
	if a.Token != "" && !accounts.IsToken(a.Token) {
		return LoginCheck{}, errors.New("the answer's token isn't one")
	}
	c := LoginCheck{OK: a.OK, Persona: cleanLine(a.Persona), Code: a.Code, Days: a.Days, token: a.Token}
	if a.OK {
		c.Warning = readWarning(a.Warning)
	} else if c.Ban, err = readBan(a.Ban); err != nil {
		return LoginCheck{}, fmt.Errorf("the answer: %v", err)
	}
	return c, nil
}

// launcherAnswered reports the server's answer to a login passed on (code 0: it passed).
func (bc *blazeConn) launcherAnswered(s *frontSession, code uint16) {
	l := bc.f.Launcher
	if l == nil {
		return
	}
	kept := l.Kept()
	if code == 0 {
		bc.lc.in.Store(true)
		l.report(LauncherEvent{Kind: LauncherLoggedIn, Server: s.b.Tag, Kept: kept})
		return
	}
	if kept && code == accounts.CodeBanned { // with or without an end: the game's login doesn't say, the launcher's next check does
		bc.f.logf("launcher mode: %s refused the kept login (error %#04x, banned): kept until the launcher's next check", s.b.Tag, code)
	} else if kept && keptLoginDead(code) { // the kept login ended on the server (expired, logged out elsewhere, a new password)
		if err := deleteKeptLogin(KeptLoginPath(bc.f.Layout, s.b.Address)); err != nil {
			bc.f.logf("launcher mode: the kept login for %s: %v", s.b.Tag, err)
		}
		bc.f.logf("launcher mode: %s refused the kept login (error %#04x): deleted; the launcher asks for the password", s.b.Tag, code)
		l.Forget()
	}
	l.report(LauncherEvent{Kind: LauncherRefused, Code: code, Server: s.b.Tag, Kept: kept})
}

// launcherLogout notes the game's logout: the next login is refused (FrontErrLoggedOut), and the connection's end after
// it isn't reported as well.
func (bc *blazeConn) launcherLogout() {
	l := bc.f.Launcher
	if l == nil {
		return
	}
	l.loggedOutNow()
	bc.lc.in.Store(false)
	tag := ""
	if _, s := bc.upstreamOf(); s != nil {
		tag = s.b.Tag
	}
	bc.f.logf("launcher mode: the game logged out of %s: a game that ends now was quit and keeps its login; a login after "+
		"this is refused and ends it", tag)
	l.report(LauncherEvent{Kind: LauncherLogout, Server: tag})
}

// launcherEnded reports the end of a connection whose login passed (and wasn't logged out of).
func (bc *blazeConn) launcherEnded() {
	if l := bc.f.Launcher; l != nil && bc.lc.in.Swap(false) {
		l.report(LauncherEvent{Kind: LauncherEnded})
	}
}
