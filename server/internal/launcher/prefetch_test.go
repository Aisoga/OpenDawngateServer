package launcher

import (
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/dgserver"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/mapdist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/certs"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/skindist"
	"dawngate/server/internal/tunnel"
)

// The start's fetch's tests bind these loopback addresses.
const (
	prefetchServerAddr = "127.0.9.170" // the server (dgserver with the tunnel)
	prefetchLocal      = "127.0.9.171" // the tunnel address the fetch dials from
	prefetchDead       = "127.0.9.172" // nothing, or a listener that never answers
	prefetchRunServer  = "127.0.9.173" // RunClient's server
	prefetchRunLocal   = "127.0.9.174" // RunClient's tunnel address
)

// servePrefetch starts a dgserver with the tunnel on address that hands out one skin (kindra_kit) and one map (CM_Ring,
// a custom map) from a made-up host copy (no game files): its skin record holds kindra_kit (testSkinVersion), its
// archive of the ring is "host CM_Ring" (hostVersion). Its log goes into logDir. It returns the gateway and its pin.
func servePrefetch(t *testing.T, address, logDir string, extra ...string) (string, tunnel.Pin) {
	t.Helper()
	orig := blaze.PlayableLevels
	t.Cleanup(func() { blaze.PlayableLevels = orig })
	skins, maps := t.TempDir(), t.TempDir()
	copyTree(t, skinFixture("kindra_kit"), filepath.Join(skins, "kindra_kit"))
	copyFixture(t, "CM_Ring", maps)
	host := filepath.Join(t.TempDir(), "Dawngate")
	data := filepath.Join(host, "game", "Data")
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), nil, 0o644)
	os.WriteFile(filepath.Join(data, mapc.File("CM_Ring")), []byte("host CM_Ring"), 0o644)
	if err := skinset.WriteCopy(host, skinset.Set{Skins: []skinset.Skin{{Name: "kindra_kit",
		Version: testSkinVersion("kindra_kit")}}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "certs")
	if _, err := certs.Make(dir, address); err != nil {
		t.Fatal(err)
	}
	stop, started, done := make(chan struct{}), make(chan dgserver.Info, 1), make(chan int, 1)
	go func() {
		done <- dgserver.Run(append([]string{"--bind", address, "--certs", dir, "--log", logDir, "--data", "",
			"--broadcast-file", "", "--tunnel", "on", "--gateway-port", "0", "--skins", skins, "--maps", maps,
			"--custom-maps", "CM_Ring", "--gms-dir", host, "--gms-control-bind", address}, extra...),
			dgserver.Hooks{Stop: stop, Started: func(i dgserver.Info) { started <- i },
				StartFailed: func(error) { started <- dgserver.Info{} }})
	}()
	info := <-started
	if info.GatewayPort == 0 {
		t.Fatal("dgserver didn't start with a gateway")
	}
	t.Cleanup(func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("dgserver didn't stop")
		}
	})
	pin, err := tunnel.PinFromCertFile(filepath.Join(dir, "gateway_cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	return net.JoinHostPort(address, strconv.Itoa(info.GatewayPort)), pin
}

// serverLog is everything dgserver wrote into logDir so far.
func serverLog(t *testing.T, logDir string) string {
	t.Helper()
	var sb strings.Builder
	files, _ := filepath.Glob(filepath.Join(logDir, "*.log"))
	for _, f := range files {
		b, _ := os.ReadFile(f)
		sb.Write(b)
	}
	return sb.String()
}

var sessionOpened = regexp.MustCompile(`session \d+ from `)

// prefetchFixture is a player's side for the fetch: a setup folder whose list has the server gw as its last used one
// (its key trusted when pin isn't zero), an empty player copy, and the skins and maps folders.
type prefetchFixture struct {
	l           setup.Layout
	bm          *Bookmarks
	skins, maps string
	out         *syncBuffer
	log         *syncBuffer
}

func newPrefetchFixture(t *testing.T, gw string, pin tunnel.Pin) *prefetchFixture {
	t.Helper()
	fx := &prefetchFixture{l: setup.Layout{Root: t.TempDir()}, skins: t.TempDir(), maps: t.TempDir(), out: &syncBuffer{},
		log: &syncBuffer{}}
	os.MkdirAll(filepath.Join(fx.l.ClientCopy(), "game", "Data"), 0o755)
	bm, err := LoadBookmarks(BookmarksPath(fx.l))
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := net.SplitHostPort(gw)
	p, _ := strconv.Atoi(port)
	b, err := bm.Add(Bookmark{Tag: "srv", Address: host, GatewayPort: p})
	if err != nil {
		t.Fatal(err)
	}
	if err := bm.Used(b.Tag, time.Now()); err != nil {
		t.Fatal(err)
	}
	fx.bm = bm
	if pin != (tunnel.Pin{}) {
		store := TrustedGateway(fx.l, host)
		os.MkdirAll(filepath.Dir(store), 0o755)
		os.WriteFile(store, []byte(pin.String()+"\n"), 0o644)
	}
	return fx
}

// config is the fetch's configuration with both deliveries on (the test verifiers, the lines into out).
func (fx *prefetchFixture) config() prefetchConfig {
	notify := func(prefix string) func(string) {
		return func(l string) { fx.out.Write([]byte("  " + prefix + l + "\n")) }
	}
	pkgs, _ := mapc.ReadFolder(fx.maps)
	return prefetchConfig{Layout: fx.l, Bookmarks: fx.bm, TunnelIP: net.ParseIP(prefetchLocal),
		Maps: setup.DialogMaps(pkgs), Out: fx.out, Log: logging.New(fx.log),
		Map: &MapDownload{Dir: fx.maps, Limits: mapdist.DefaultLimits(), Verify: hostVersion, Notify: notify("maps     ")},
		Skin: &SkinDownload{Dir: fx.skins, Limits: skindist.DefaultLimits(), Verify: skinVerifier,
			Notify: notify("skins    ")}}
}

// TestPrefetch: a returning player's start fetches the last server's skin and map before the game starts (no line
// asks for a restart; changed), and once the copy holds both, nothing is fetched and nothing changes; the session is
// closed when the fetch returns. A server the list doesn't name as last used, This PC, both deliveries off, a key not
// trusted yet, another key and another release open no session.
func TestPrefetch(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.170's ports")
	}
	lockAddresses(t)
	logDir := t.TempDir()
	gw, pin := servePrefetch(t, prefetchServerAddr, logDir)
	fx := newPrefetchFixture(t, gw, pin)
	if !prefetch(fx.config()) {
		t.Fatalf("nothing changed\n%s\n%s", fx.out, fx.log)
	}
	out := fx.out.String()
	for _, want := range []string{"  fetch    asking srv (" + gw + ") for its skins and maps before the game starts",
		"  skins    Fixture Kindra (kindra_kit) from srv: downloaded and checked into " + filepath.Join(fx.skins, "kindra_kit") +
			"; installing it now, before the game starts",
		"  maps     Test Ring from srv: downloaded and checked into " + filepath.Join(fx.maps, "CM_Ring") +
			"; installing it now, before the game starts"} {
		if !strings.Contains(out, want) {
			t.Errorf("no line %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "start Start-Client.exe again") || strings.Contains(out, "tried again at the login") {
		t.Errorf("a restart or a skip line:\n%s", out)
	}
	if m, ok, _ := skinset.Delivered(filepath.Join(fx.skins, "kindra_kit")); !ok || m.Version != testSkinVersion("kindra_kit") {
		t.Errorf("the skin isn't delivered (%+v)", m)
	}
	if !mapdist.Delivered(filepath.Join(fx.maps, "CM_Ring")) {
		t.Error("the map isn't delivered")
	}
	if last, ok, _ := skinset.ReadServer(fx.skins); !ok || strings.Join(last.Names(), ",") != "kindra_kit" {
		t.Errorf("last_server.txt %+v", last)
	}
	if !strings.Contains(fx.log.String(), "fetch") {
		t.Errorf("the front's log has no fetch lines:\n%s", fx.log)
	}

	// the setup installed both (the copy's record, the ring's archive): the next start fetches nothing
	last, _, _ := skinset.ReadServer(fx.skins)
	skinset.WriteCopy(fx.l.ClientCopy(), skinset.Set{Server: last.Server, Skins: last.Skins})
	os.WriteFile(filepath.Join(fx.l.ClientCopy(), "game", "Data", mapc.File("CM_Ring")), []byte("host CM_Ring"), 0o644)
	fx.out = &syncBuffer{}
	if prefetch(fx.config()) {
		t.Errorf("changed again\n%s\n%s", fx.out, fx.log)
	}
	if out := fx.out.String(); strings.Count(out, "\n") != 1 || !strings.Contains(out, "asking srv") {
		t.Errorf("the copy holds both:\n%s", out)
	}
	// both sessions end with the fetch: the gateway sees the control connection go (and ends it after its grace)
	deadline := time.Now().Add(5 * time.Second)
	for {
		slog := serverLog(t, logDir)
		if n := len(sessionOpened.FindAllString(slog, -1)); n != 2 {
			t.Fatalf("%d sessions opened, want 2:\n%s", n, slog)
		}
		if strings.Count(slog, "control connection lost") >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the sessions weren't closed:\n%s", slog)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// no session in these cases (the server's log counts them)
	other := t.TempDir()
	tunnel.WriteIdentity(other)
	otherPin, _ := tunnel.PinFromCertFile(filepath.Join(other, tunnel.CertFile))
	cases := []struct {
		name string
		edit func(fx *prefetchFixture, c *prefetchConfig)
		line string // the window's line ("": none at all)
	}{
		{"both off", func(_ *prefetchFixture, c *prefetchConfig) { c.Map, c.Skin = nil, nil }, ""},
		{"no key", func(fx *prefetchFixture, _ *prefetchConfig) { os.Remove(TrustedGateway(fx.l, prefetchServerAddr)) }, ""},
		{"another key", func(fx *prefetchFixture, _ *prefetchConfig) {
			os.WriteFile(TrustedGateway(fx.l, prefetchServerAddr), []byte(otherPin.String()+"\n"), 0o644)
		}, "presents another tunnel key"},
		{"another release", func(_ *prefetchFixture, c *prefetchConfig) { c.Version = "0.0.1" }, "runs version "},
		{"This PC", func(fx *prefetchFixture, _ *prefetchConfig) {
			fx.bm.SetThisPC(prefetchServerAddr, 0)
			fx.bm.Used(ThisPCTag, time.Now().Add(time.Hour))
		}, ""},
		{"This PC preselected", func(_ *prefetchFixture, c *prefetchConfig) { c.Preselect = ThisPCTag }, ""},
		{"never used", func(fx *prefetchFixture, _ *prefetchConfig) {
			bm, _ := LoadBookmarks(filepath.Join(t.TempDir(), "none.json"))
			host, port, _ := net.SplitHostPort(gw)
			p, _ := strconv.Atoi(port)
			bm.Add(Bookmark{Tag: "srv", Address: host, GatewayPort: p})
			fx.bm = bm
		}, ""},
	}
	for _, tc := range cases {
		fx := newPrefetchFixture(t, gw, pin)
		c := fx.config()
		tc.edit(fx, &c)
		c.Bookmarks = fx.bm
		if prefetch(c) {
			t.Errorf("%s: changed", tc.name)
		}
		out := fx.out.String()
		switch {
		case tc.line == "" && out != "":
			t.Errorf("%s: lines\n%s", tc.name, out)
		case tc.line != "" && (!strings.Contains(out, tc.line) ||
			!strings.Contains(out, "; the game starts now, tried again at the login")):
			t.Errorf("%s: no line %q in\n%s", tc.name, tc.line, out)
		}
		if n := len(sessionOpened.FindAllString(serverLog(t, logDir), -1)); n != 2 {
			t.Errorf("%s: a session opened (%d in all)", tc.name, n)
		}
		if entries, _ := os.ReadDir(fx.skins); len(entries) != 0 {
			t.Errorf("%s: the skins folder has %d entries", tc.name, len(entries))
		}
	}
}

// TestPrefetchBounds: a server that doesn't answer (nothing at its port, or a port that takes the connection and
// never speaks) costs at most the probe's time and changes nothing; a fetch over its time limit is cut (its session
// closed, the deliveries waited for) with one line, and the game starts.
func TestPrefetchBounds(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.170's and 127.0.9.172's ports")
	}
	lockAddresses(t)
	var pin tunnel.Pin
	pin[0] = 1
	for _, silent := range []bool{false, true} {
		addr := net.JoinHostPort(prefetchDead, "42999")
		if silent {
			ln, err := net.Listen("tcp", net.JoinHostPort(prefetchDead, "0"))
			if err != nil {
				t.Fatal(err)
			}
			held := make(chan net.Conn, 16)
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						close(held)
						return
					}
					held <- c // never answers
				}
			}()
			t.Cleanup(func() {
				ln.Close()
				for c := range held {
					c.Close()
				}
			})
			addr = ln.Addr().String()
		}
		fx := newPrefetchFixture(t, addr, pin)
		c := fx.config()
		c.Probe = 500 * time.Millisecond
		start := time.Now()
		if prefetch(c) {
			t.Errorf("silent %v: changed", silent)
		}
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("silent %v: took %s", silent, d)
		}
		if out := fx.out.String(); !strings.Contains(out, "srv: no answer from "+addr) ||
			!strings.Contains(out, "the game starts now, tried again at the login") {
			t.Errorf("silent %v:\n%s", silent, out)
		}
	}

	// the time limit: the skin's check takes longer than the fetch may
	gw, gwPin := servePrefetch(t, prefetchServerAddr, t.TempDir())
	fx := newPrefetchFixture(t, gw, gwPin)
	c := fx.config()
	c.Limit = 300 * time.Millisecond
	slow := *c.Skin
	slow.Verify = func(copy string) skindist.Verifier {
		v := skinVerifier(copy)
		return func(dir string) (skindist.Checked, error) {
			time.Sleep(time.Second)
			return v(dir)
		}
	}
	c.Skin = &slow
	start := time.Now()
	prefetch(c)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("the limit: took %s", d)
	}
	if out := fx.out.String(); !strings.Contains(out, "srv: its skins and maps took longer than 300ms; the game starts now, "+
		"tried again at the login") {
		t.Errorf("the limit:\n%s", out)
	}
}

// TestRunClientPrefetch: Start-Client's start says nothing of a fetch when no server was used yet; with a last used
// server whose key is trusted it asks it before the game (here the deliveries' own checks refuse both packages: the
// release's synthetic copy has no game files to build them with), and the start goes on.
func TestRunClientPrefetch(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.173's ports")
	}
	lockAddresses(t)
	dir := release(t)
	args := []string{"--non-interactive", "--setup-only", "--picker", "on", "--tunnel-address", prefetchRunLocal}
	code, out := run(t, RunClient, dir, args...)
	if code != 0 || strings.Contains(out, "  fetch ") {
		t.Fatalf("no server yet: exit %d\n%s", code, out)
	}

	gw, pin := servePrefetch(t, prefetchRunServer, t.TempDir())
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(gw)
	p, _ := strconv.Atoi(port)
	b, err := bm.Add(Bookmark{Tag: "srv", Address: prefetchRunServer, GatewayPort: p})
	if err != nil {
		t.Fatal(err)
	}
	code, out = run(t, RunClient, dir, args...)
	if code != 0 || strings.Contains(out, "  fetch ") {
		t.Fatalf("a server never logged in to: exit %d\n%s", code, out)
	}
	bm.Used(b.Tag, time.Now())
	store := TrustedGateway(l, prefetchRunServer)
	os.MkdirAll(filepath.Dir(store), 0o755)
	os.WriteFile(store, []byte(pin.String()+"\n"), 0o644)
	code, out = run(t, RunClient, dir, args...)
	if code != 0 || !strings.Contains(out, "  fetch    asking srv ("+gw+") for its skins, maps and mods before the game starts") ||
		!strings.Contains(out, "kindra_kit from srv: not installed: ") || !strings.Contains(out, "Test Ring from srv: not installed: ") ||
		strings.Contains(out, "Installing them into the game copy") {
		t.Fatalf("a last server: exit %d\n%s", code, out)
	}
	code, out = run(t, RunClient, dir, append(args, "--skin-download", "off", "--map-download", "off")...)
	if code != 0 || !strings.Contains(out, "  fetch    asking srv ("+gw+") for its mods before the game starts") {
		t.Fatalf("both off (MOD6: the mods are still asked for): exit %d\n%s", code, out)
	}
}
