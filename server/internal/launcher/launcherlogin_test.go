package launcher

import (
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/fire"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/web"
)

// The launcher-mode tests' addresses (no lane, no other test uses them): the server, the player's tunnel address.
const (
	launchServer = "127.0.9.146"
	launchLocal  = "127.0.9.147"
)

// Made-up credentials (never a real one in a test's data).
const (
	launchName = "kara"
	launchPass = "made-up-pass-7"
)

// The swap's golden frame: the real client's login request of TestSplitTagAndCleanLogin (typed alex#a, PASS
// dawngate1) with the launcher's made-up name and password in MAIL and PASS, the header's other bytes as sent; the
// form's empty login and a remembered e-mail the same way; a payload that doesn't encode again, or lacks PASS, is
// refused (FrontErrServer at the login).
func TestSwapLoginGolden(t *testing.T) {
	real, _ := hex.DecodeString("002600010028000000000003b61a6c0107616c6578236100c21cf3010a6461776e676174653100d2faee010100d39c250000")
	want, _ := hex.DecodeString("002900010028000000000003" + "b61a6c01056b61726100" + "c21cf3010f6d6164652d75702d706173732d3700" +
		"d2faee010100" + "d39c250000")
	typed, out, err := swapLogin(real, launchName, launchPass)
	if err != nil || typed != "alex#a" || string(out) != string(want) {
		t.Fatalf("swapLogin: %q %v\n got %x\nwant %x", typed, err, out, want)
	}
	// the form as the game shows it in launcher mode: empty, or the remembered e-mail; the header bits kept
	for _, mail := range []string{"", "player@example.com"} {
		in, _ := fire.Encode(fire.Frame{Component: 1, Command: 0x28, Type: fire.Request, ID: 2,
			Payload: tdf.NewWriter().String("MAIL", mail).String("PASS", "").String("TOKN", "").Int("TYPE", 0).Bytes()})
		in[9] |= 0x40
		exp, _ := fire.Encode(fire.Frame{Component: 1, Command: 0x28, Type: fire.Request, ID: 2,
			Payload: tdf.NewWriter().String("MAIL", launchName).String("PASS", launchPass).String("TOKN", "").Int("TYPE", 0).Bytes()})
		exp[9] |= 0x40
		if typed, out, err := swapLogin(in, launchName, launchPass); err != nil || typed != mail || string(out) != string(exp) {
			t.Errorf("the form with %q: %q %v\n got %x\nwant %x", mail, typed, err, out, exp)
		}
	}
	noPass, _ := fire.Encode(fire.Frame{Component: 1, Command: 0x28, Type: fire.Request, Payload: tdf.NewWriter().String("MAIL", "").Bytes()})
	if _, _, err := swapLogin(noPass, launchName, launchPass); err == nil {
		t.Error("a login without PASS swapped")
	}
	// a string with a length prefix longer than needed decodes, but doesn't encode to its own bytes again
	odd, _ := hex.DecodeString("001200010028000000000003" + "b61a6c01810000" + "c21cf3010100" + "d39c250000")
	if _, _, err := swapLogin(odd, launchName, launchPass); err == nil || !strings.Contains(err.Error(), "encode again") {
		t.Errorf("a payload that doesn't encode again: %v", err)
	}
	// cleanLogin's bytes are as before (TestSplitTagAndCleanLogin pins them; the shared header rewrite here)
	if _, _, _, out, err := cleanLogin(real); err != nil || hex.EncodeToString(out) !=
		"002400010028000000000003b61a6c0105616c657800c21cf3010a6461776e676174653100d2faee010100d39c250000" {
		t.Errorf("cleanLogin changed: %x %v", out, err)
	}
}

// The run's login: refused without one and after a logout (FrontErrLoggedOut), the first login and MaxRelogins
// re-logins within ReloginWindow let through, the next refused (FrontErrRelogins), one again once the window has moved
// on; SetCredentials starts afresh, Forget ends it.
func TestLauncherLoginAdmit(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	l := &LauncherLogin{Now: func() time.Time { return now }}
	code := func(fe *frontError) uint16 {
		if fe == nil {
			return 0
		}
		return fe.code
	}
	if _, _, _, fe := l.admit(); code(fe) != FrontErrLoggedOut {
		t.Fatalf("without a login: %v", fe)
	}
	l.SetCredentials(launchName, launchPass)
	for i := 0; i <= MaxRelogins; i++ { // the first login, then three re-logins a minute apart
		if name, pw, _, fe := l.admit(); fe != nil || name != launchName || pw != launchPass {
			t.Fatalf("login %d: %q %v", i, name, fe)
		}
		now = now.Add(time.Minute)
	}
	if _, _, _, fe := l.admit(); code(fe) != FrontErrRelogins {
		t.Fatalf("a 4th re-login within 5 minutes: %v", fe)
	}
	now = now.Add(2 * time.Minute) // the first re-login (12:01) is now 5 minutes old
	if _, _, _, fe := l.admit(); fe != nil {
		t.Fatalf("after the window moved on: %v", fe)
	}
	if _, _, _, fe := l.admit(); code(fe) != FrontErrRelogins {
		t.Fatalf("again at once: %v", fe)
	}
	l.loggedOutNow()
	l.SetCredentials(launchName, launchPass) // the page's Log in again: a new run
	if _, _, _, fe := l.admit(); fe != nil {
		t.Fatalf("after SetCredentials: %v", fe)
	}
	l.loggedOutNow()
	if _, _, _, fe := l.admit(); code(fe) != FrontErrLoggedOut {
		t.Fatalf("after a logout: %v", fe)
	}
	l.SetCredentials(launchName, launchPass)
	l.Forget()
	if _, _, _, fe := l.admit(); code(fe) != FrontErrLoggedOut || l.Name() != "" {
		t.Fatalf("after Forget: %v %q", fe, l.Name())
	}
}

// eventLog collects a front's launcher events.
type eventLog struct {
	mu  sync.Mutex
	evs []LauncherEvent
}

func (e *eventLog) add(ev LauncherEvent) {
	e.mu.Lock()
	e.evs = append(e.evs, ev)
	e.mu.Unlock()
}

// wait returns the events once there are n (it fails the test after 5 s).
func (e *eventLog) wait(t *testing.T, n int) []LauncherEvent {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.mu.Lock()
		evs := append([]LauncherEvent(nil), e.evs...)
		e.mu.Unlock()
		if len(evs) >= n || time.Now().After(deadline) {
			if len(evs) != n {
				t.Fatalf("launcher events %+v, want %d", evs, n)
			}
			return evs
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Launcher mode end to end, through a real server's tunnel: the page's check (ok with the persona, a wrong password's
// code, a key not trusted yet), the check's path refused on the server's plain HTTP port; the game's empty login carries
// the run's credentials to the preselected server (the server's log shows the name, never the password); the events ok,
// logout and refused; a logout refuses the next login (FrontErrLoggedOut); a wrong password's refusal by the server.
func TestFrontLauncherMode(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.146-147's ports")
	}
	lockAddresses(t)
	port, logS := serveTunnelLogged(t, launchServer, "--signup", "open")
	l := setup.Layout{Root: t.TempDir()}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	b, err := bm.Add(Bookmark{Name: "Kara's Server", Address: launchServer, GatewayPort: port})
	if err != nil {
		t.Fatal(err)
	}
	_, tlsCfg, err := tunnelCertSet(l, launchLocal, false)
	if err != nil {
		t.Fatal(err)
	}
	logDir := t.TempDir()
	lf, err := os.Create(filepath.Join(logDir, "front.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer lf.Close()
	events := &eventLog{}
	f := &Front{Log: logging.New(lf), Layout: l, Bookmarks: bm, TunnelIP: net.ParseIP(launchLocal), RedirectorTLS: tlsCfg,
		ConnectTimeout: 3 * time.Second, Default: b.Tag, Launcher: &LauncherLogin{Report: events.add}}
	if err := f.Start(); err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	g := fakeGame{t: t, ip: launchLocal}

	// the page's check before the key is trusted: refused with the front's code, nothing trusted
	if c := f.CheckLogin(b, launchName, launchPass); c.Code != FrontErrNewKey || c.OK {
		t.Fatalf("the check with a new key: %+v", c)
	}
	if _, err := os.Stat(TrustedGateway(l, launchServer)); err == nil {
		t.Fatal("the check trusted the key")
	}
	pin, err := tunnel.ProbePin(b.Gateway(), 3*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(TrustedGateway(l, launchServer)), 0o755)
	os.WriteFile(TrustedGateway(l, launchServer), []byte(pin.String()+"\n"), 0o644)
	// through a short session: the account made (open sign-up), then a wrong password's code
	if c := f.CheckLogin(b, launchName, launchPass); !c.OK || c.Persona != launchName || c.Code != 0 || c.Skipped != "" {
		t.Fatalf("the check: %+v\n%s", c, readLogs(t, logDir))
	}
	if c := f.CheckLogin(b, launchName, "wrong-pass-7"); c.OK || c.Code != 0x000C {
		t.Fatalf("the check with a wrong password: %+v", c)
	}
	if _, ok := f.Current(); ok {
		t.Error("the check made a current session")
	}
	// the server's plain HTTP port refuses the check's path
	pc, err := net.Dial("tcp4", net.JoinHostPort(launchServer, strconv.Itoa(HTTPPort)))
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"name":%q,"password":%q}`, launchName, launchPass)
	fmt.Fprintf(pc, "POST %s HTTP/1.1\r\nContent-Length: %d\r\n\r\n%s", web.LauncherLoginPath, len(body), body)
	pc.SetReadDeadline(time.Now().Add(5 * time.Second))
	plain, _ := io.ReadAll(pc)
	pc.Close()
	if !strings.HasPrefix(string(plain), "HTTP/1.1 403 Forbidden\r\n") {
		t.Errorf("the plain port answered %q", plain)
	}

	// the game: no login set yet -> refused, then the page's login set
	c1 := g.dial(DefaultFrontPorts.Blaze)
	g.start(c1)
	empty := tdf.NewWriter().String("MAIL", "").String("PASS", "").String("TOKN", "").Int("TYPE", 0).Bytes()
	if rep := g.call(c1, 1, 0x28, 2, empty); rep.Type != fire.ErrorReply || rep.Error != FrontErrLoggedOut {
		t.Fatalf("a login without the launcher's: %v %#x", rep.Type, rep.Error)
	}
	f.Launcher.SetCredentials(launchName, launchPass)
	if rep := g.call(c1, 1, 0x28, 3, empty); rep.Type != fire.Reply {
		t.Fatalf("the game's empty login: %v %#x\n%s", rep.Type, rep.Error, readLogs(t, logDir))
	}
	text := waitLog(t, logS, "    MAIL: '"+launchName+"'\n", 1)
	if strings.Contains(text, launchPass) || strings.Contains(readLogs(t, logDir), launchPass) {
		t.Error("a log shows the password")
	}
	if !strings.Contains(readLogs(t, logDir), `login as "kara" (typed "") to a (`+b.Gateway()+`) (launcher mode: the launcher's login)`) {
		t.Errorf("the front's log:\n%s", readLogs(t, logDir))
	}
	evs := events.wait(t, 2)
	if evs[0] != (LauncherEvent{Kind: LauncherRefused, Code: FrontErrLoggedOut, Front: true}) ||
		evs[1] != (LauncherEvent{Kind: LauncherLoggedIn, Server: "a"}) {
		t.Fatalf("events %+v", evs)
	}
	// the check through the current session now
	if c := f.CheckLogin(b, launchName, launchPass); !c.OK || c.Persona != launchName {
		t.Fatalf("the check through the session: %+v", c)
	}
	// logout: reported; the game's next login refused, the connection's end not reported after it
	if lo := g.call(c1, 1, 0x46, 4, nil); lo.Type != fire.Reply {
		t.Fatalf("logout: %v", lo.Type)
	}
	c1.Close()
	c2 := g.dial(DefaultFrontPorts.Blaze)
	g.start(c2)
	if rep := g.call(c2, 1, 0x28, 2, empty); rep.Type != fire.ErrorReply || rep.Error != FrontErrLoggedOut {
		t.Fatalf("the login after a logout: %v %#x", rep.Type, rep.Error)
	}
	evs = events.wait(t, 4)
	if evs[2] != (LauncherEvent{Kind: LauncherLogout, Server: "a"}) || evs[3] != (LauncherEvent{Kind: LauncherRefused, Code: FrontErrLoggedOut, Front: true}) {
		t.Fatalf("events after the logout %+v", evs[2:])
	}
	// the page's Log in with a password the server refuses (a password changed meanwhile): the server's code
	f.Launcher.SetCredentials(launchName, "wrong-pass-7")
	if rep := g.call(c2, 1, 0x28, 3, empty); rep.Type != fire.ErrorReply || rep.Error != 0x000C {
		t.Fatalf("a refused password: %v %#x", rep.Type, rep.Error)
	}
	if evs = events.wait(t, 5); evs[4] != (LauncherEvent{Kind: LauncherRefused, Code: 0x000C, Server: "a"}) {
		t.Fatalf("the server's refusal: %+v", evs[4])
	}
	// the right one again, then the connection drops: ended
	f.Launcher.SetCredentials(launchName, launchPass)
	if rep := g.call(c2, 1, 0x28, 4, empty); rep.Type != fire.Reply {
		t.Fatalf("the login again: %v %#x", rep.Type, rep.Error)
	}
	c2.Close()
	if evs = events.wait(t, 7); evs[5].Kind != LauncherLoggedIn || evs[6] != (LauncherEvent{Kind: LauncherEnded}) {
		t.Fatalf("events at the end %+v", evs[5:])
	}
}
