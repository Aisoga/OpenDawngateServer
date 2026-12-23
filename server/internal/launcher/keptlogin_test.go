package launcher

import (
	"bytes"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/fire"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
)

// The kept-login tests' addresses (no lane, no other test uses them): the server, the player's tunnel address.
const (
	keptServer = "127.0.9.148"
	keptLocal  = "127.0.9.149"
)

// madeUpToken has a kept login's shape; it was never issued by anything.
const madeUpToken = "dgt1.AAAAmadeUpTokenForTestsOnlyAAAAAAAAAAAAAAAA"

// LAUNCH5: the swap in kept-login mode: MAIL the kept login's name, PASS empty, TOKN the token, the rest as sent (the
// golden frame of TestSwapLoginGolden); a request without TOKN is refused; password mode leaves TOKN as sent.
func TestSwapLoginToken(t *testing.T) {
	real, _ := hex.DecodeString("002600010028000000000003b61a6c0107616c6578236100c21cf3010a6461776e676174653100d2faee010100d39c250000")
	want, _ := hex.DecodeString("004b00010028000000000003" + "b61a6c01056b61726100" + "c21cf3010100" +
		"d2faee0131" + hex.EncodeToString([]byte(madeUpToken)) + "00" + "d39c250000")
	typed, out, err := swapLoginToken(real, launchName, "ignored-pass-1", madeUpToken)
	if err != nil || typed != "alex#a" || !bytes.Equal(out, want) {
		t.Fatalf("swapLoginToken: %q %v\n got %x\nwant %x", typed, err, out, want)
	}
	noTokn, _ := fire.Encode(fire.Frame{Component: 1, Command: 0x28, Type: fire.Request,
		Payload: tdf.NewWriter().String("MAIL", "").String("PASS", "").Int("TYPE", 0).Bytes()})
	if _, _, err := swapLoginToken(noTokn, launchName, "", madeUpToken); err == nil {
		t.Error("a login without TOKN swapped in kept-login mode")
	}
	if _, _, err := swapLoginToken(noTokn, launchName, launchPass, ""); err != nil {
		t.Errorf("password mode needs no TOKN: %v", err)
	}
}

// The kept-login file: DPAPI-encrypted (the token isn't in the file's bytes), read back under the same tunnel key;
// deleted unread under another key, when damaged, or when it isn't this format; none is no error.
func TestKeptLoginFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		if err := saveKeptLogin(filepath.Join(t.TempDir(), KeptLoginFile), keptLogin{Name: "kara", Token: madeUpToken}); err == nil {
			t.Fatal("kept without DPAPI")
		}
		t.Skip("DPAPI is Windows' only")
	}
	l := setup.Layout{Root: t.TempDir()}
	path := KeptLoginPath(l, "203.0.113.40")
	if filepath.Base(filepath.Dir(path)) != "203.0.113.40" || filepath.Base(path) != "login.token" {
		t.Errorf("path %s", path)
	}
	var pin, other tunnel.Pin
	pin[0], other[0] = 1, 2
	if _, ok, why := loadKeptLogin(path, pin); ok || why != "" {
		t.Errorf("none: %v %q", ok, why)
	}
	k := keptLogin{Name: "kara", Token: madeUpToken, Pin: pin.String(), Days: 90, Saved: time.Unix(1_800_000_000, 0).UTC()}
	if err := saveKeptLogin(path, k); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte(madeUpToken)) || bytes.Contains(raw, []byte(madeUpToken[5:])) || bytes.Contains(raw, []byte("kara")) {
		t.Error("the file holds the token or the name in the clear")
	}
	got, ok, why := loadKeptLogin(path, pin)
	k.V = keptLoginVersion
	if !ok || got != k || why != "" {
		t.Fatalf("read back: %+v %v %q", got, ok, why)
	}
	// under another key: deleted unread
	if _, ok, why := loadKeptLogin(path, other); ok || !strings.Contains(why, "another tunnel key") {
		t.Errorf("another key: %v %q", ok, why)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("not deleted under another key")
	}
	// damaged (a byte flipped), plain text, empty: deleted
	for what, b := range map[string][]byte{"flipped": append(append([]byte(nil), raw[:len(raw)-1]...), raw[len(raw)-1]^1),
		"plain": []byte(`{"v":1,"name":"kara","token":"` + madeUpToken + `"}`), "empty": nil} {
		os.WriteFile(path, b, 0o600)
		if _, ok, why := loadKeptLogin(path, pin); ok || !strings.Contains(why, "decrypt") {
			t.Errorf("%s: %v %q", what, ok, why)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s: not deleted", what)
		}
	}
	// another format inside the encryption: deleted
	sealed, _ := protect([]byte(`{"v":2,"name":"kara","token":"` + madeUpToken + `"}`))
	os.WriteFile(path, sealed, 0o600)
	if _, ok, why := loadKeptLogin(path, pin); ok || !strings.Contains(why, "version") {
		t.Errorf("another version: %v %q", ok, why)
	}
	if err := deleteKeptLogin(path); err != nil {
		t.Errorf("deleting none: %v", err)
	}
}

// End to end through a real server's tunnel: the page's Log in with "Stay logged in" keeps a login; a new front (a
// restart of Start-Client) finds it, checks it with the server and plays with it (the game's empty login logs in
// by TOKN); the page's Log out ends it on the server and here; a kept login the server ended meanwhile is refused at
// the game's login like a wrong password, and the front deletes its file. Neither the token nor the password is in a
// log.
func TestFrontKeptLogin(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.148-149's ports")
	}
	lockAddresses(t)
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows' only")
	}
	port, logS := serveTunnelLogged(t, keptServer, "--signup", "open")
	l := setup.Layout{Root: t.TempDir()}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	b, err := bm.Add(Bookmark{Name: "Kara's Server", Address: keptServer, GatewayPort: port})
	if err != nil {
		t.Fatal(err)
	}
	_, tlsCfg, err := tunnelCertSet(l, keptLocal, false)
	if err != nil {
		t.Fatal(err)
	}
	logDir := t.TempDir()
	events := &eventLog{}
	newFront := func(name string) *Front {
		lf, err := os.Create(filepath.Join(logDir, name+".log"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { lf.Close() })
		f := &Front{Log: logging.New(lf), Layout: l, Bookmarks: bm, TunnelIP: net.ParseIP(keptLocal), RedirectorTLS: tlsCfg,
			ConnectTimeout: 3 * time.Second, Default: b.Tag, Launcher: &LauncherLogin{Report: events.add}}
		if err := f.Start(); err != nil {
			t.Fatal(err)
		}
		return f
	}
	pin, err := tunnel.ProbePin(b.Gateway(), 3*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(TrustedGateway(l, keptServer)), 0o755)
	os.WriteFile(TrustedGateway(l, keptServer), []byte(pin.String()+"\n"), 0o644)
	path := KeptLoginPath(l, keptServer)

	// the page's Log in with Stay logged in (the account made by it: open sign-up)
	f := newFront("front1")
	if _, ok := f.KeptLogin(b); ok {
		t.Fatal("a kept login before any")
	}
	c := f.CheckLoginStay(b, launchName, launchPass, "Desk PC")
	if !c.OK || !c.Kept || c.Days != 30 || c.Persona != launchName || c.token != "" { // accounts.DefaultTokenDays (the user's 30 days)
		t.Fatalf("stay: %+v\n%s", c, readLogs(t, logDir))
	}
	if name, ok := f.KeptLogin(b); !ok || name != launchName {
		t.Fatalf("kept: %q %v", name, ok)
	}
	f.Close()

	// a restart: a new front, nothing typed
	f = newFront("front2")
	defer f.Close()
	if c := f.CheckKeptLogin(b); !c.OK || !c.Kept || c.Persona != launchName {
		t.Fatalf("the kept login's check: %+v\n%s", c, readLogs(t, logDir))
	}
	if !f.UseKeptLogin(b) || !f.Launcher.Kept() || f.Launcher.Name() != launchName {
		t.Fatal("UseKeptLogin")
	}
	g := fakeGame{t: t, ip: keptLocal}
	c1 := g.dial(DefaultFrontPorts.Blaze)
	g.start(c1)
	empty := tdf.NewWriter().String("MAIL", "").String("PASS", "").String("TOKN", "").Int("TYPE", 0).Bytes()
	if rep := g.call(c1, 1, 0x28, 2, empty); rep.Type != fire.Reply {
		t.Fatalf("the game's login by the kept login: %v %#x\n%s", rep.Type, rep.Error, readLogs(t, logDir))
	}
	waitLog(t, logS, "logged in by its kept login", 2) // the check, then the game's login
	if evs := events.wait(t, 1); evs[0] != (LauncherEvent{Kind: LauncherLoggedIn, Server: "a", Kept: true}) {
		t.Fatalf("events %+v", evs)
	}
	c1.Close()
	events.wait(t, 2) // ended

	// keep a copy of the file, then Log out: ended on the server, the file gone, the run's login forgotten
	saved, _ := os.ReadFile(path)
	if c := f.LogOutKept(b); !c.OK {
		t.Errorf("log out: %+v", c)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the file stays after the Log out")
	}
	if f.Launcher.Kept() || f.Launcher.Name() != "" {
		t.Error("the run's login stays after the Log out")
	}
	// the copy put back (as if the server had ended it otherwise, e.g. a password change): the check deletes it
	os.WriteFile(path, saved, 0o600)
	if c := f.CheckKeptLogin(b); c.OK || c.Kept || c.Code != 0x000C {
		t.Errorf("the check of an ended kept login: %+v", c)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the check left a dead kept login")
	}
	// and at the game's login: refused like a wrong password, reported as the kept login's, the file deleted
	os.WriteFile(path, saved, 0o600)
	if !f.UseKeptLogin(b) {
		t.Fatal("UseKeptLogin with the copy")
	}
	c2 := g.dial(DefaultFrontPorts.Blaze)
	g.start(c2)
	if rep := g.call(c2, 1, 0x28, 2, empty); rep.Type != fire.ErrorReply || rep.Error != 0x000C {
		t.Fatalf("the game's login by an ended kept login: %v %#x", rep.Type, rep.Error)
	}
	if evs := events.wait(t, 3); evs[2] != (LauncherEvent{Kind: LauncherRefused, Code: 0x000C, Server: "a", Kept: true}) {
		t.Fatalf("events %+v", evs[2:])
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("the game's refusal left a dead kept login")
	}
	if f.Launcher.Kept() {
		t.Error("the run still holds the dead kept login")
	}
	c2.Close()

	logs := readLogs(t, logDir) + readLogs(t, logS)
	if strings.Contains(logs, launchPass) || strings.Contains(logs, "dgt1.") {
		t.Errorf("a log holds the password or a token")
	}
	if !strings.Contains(logs, "(launcher mode: the kept login)") {
		t.Errorf("the front's log lacks the kept login's line")
	}
}
