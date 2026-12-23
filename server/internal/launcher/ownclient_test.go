package launcher

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/mapctool"
	"dawngate/server/internal/modctool"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/exepatch"
)

// runTests runs the package's tests away from what a Start-Client on this PC uses: its run lock and the user's AppData
// folder (the game's settings).
func runTests(m *testing.M) int {
	claimRun = func() (func(), error) { return func() {}, nil }
	startClientRunning = func() bool { return false }
	dir, err := os.MkdirTemp("", "launcher-appdata-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	os.Setenv("APPDATA", dir)                       // os.UserConfigDir on Windows
	os.Setenv("XDG_CONFIG_HOME", dir)               // and elsewhere
	if len(os.Args) > 2 && os.Args[1] == "--modc" { // the mod editor's compiler is the program itself (modtest_test.go)
		return modctool.Run(os.Args[2:], os.Stdin, os.Stdout, os.Stderr)
	}
	if len(os.Args) > 2 && os.Args[1] == "--mapc" { // and the map editor's
		return mapctool.Run(os.Args[2:], os.Stdout, os.Stderr)
	}
	if spec := os.Getenv(testClientEnv); spec != "" {
		return clientChild(spec)
	}
	return m.Run()
}

// The address: the copy's own when it is free, else the first free one; a start that only looks keeps the copy's.
func TestChooseTunnelAddress(t *testing.T) {
	dir := release(t)
	if code, out := run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", "127.0.0.22"); code != 0 {
		t.Fatalf("setup: %d\n%s", code, out)
	}
	copy := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}.ClientCopy()
	if a := copyTunnelAddress(copy); a != "127.0.0.22" {
		t.Fatalf("the copy's address %q", a)
	}
	none := filepath.Join(dir, "none")
	addrs := []string{"127.0.0.21", "127.0.0.22", "127.0.0.23"}
	busy := func(held ...string) func(string) error {
		return func(ip string) error {
			for _, h := range held {
				if h == ip {
					return errors.New("port on " + ip)
				}
			}
			return nil
		}
	}
	for _, c := range []struct {
		name, copy string
		keep       bool
		held       []string
		want       string
	}{
		{"a first start", none, false, nil, "127.0.0.21"},
		{"the first held", none, false, []string{"127.0.0.21"}, "127.0.0.22"},
		{"the copy's stays", copy, false, nil, "127.0.0.22"},
		{"the copy's held", copy, false, []string{"127.0.0.22"}, "127.0.0.21"},
		{"two held", copy, false, []string{"127.0.0.21", "127.0.0.22"}, "127.0.0.23"},
		{"a look at the copy", copy, true, addrs, "127.0.0.22"},
		{"a look without a copy", none, true, addrs, "127.0.0.21"},
	} {
		if a, err := chooseTunnelAddress(c.copy, addrs, c.keep, busy(c.held...)); a != c.want || err != nil {
			t.Errorf("%s: %q %v, want %s", c.name, a, err, c.want)
		}
	}
	// a copy patched for an address that isn't Start-Client's (an earlier release's 127.0.0.1) moves to the first
	if a, _ := chooseTunnelAddress(copy, []string{"127.0.0.31", "127.0.0.32"}, true, nil); a != "127.0.0.31" {
		t.Errorf("another address's copy: %q", a)
	}
	_, err := chooseTunnelAddress(copy, addrs, false, busy(addrs...))
	if err == nil || !strings.Contains(err.Error(), "127.0.0.22") {
		t.Errorf("all held: %v", err)
	}
	if e := errNoTunnelAddress(addrs, err).Error(); !strings.Contains(e, "any address from 127.0.0.21 to 127.0.0.23") {
		t.Errorf("all held: %s", e)
	}
}

// holdFrontPorts listens on the game's ports of ip, as another client's program does.
func holdFrontPorts(t *testing.T, ip string) {
	t.Helper()
	for _, p := range DefaultFrontPorts.TCP() {
		ln, err := net.Listen("tcp4", net.JoinHostPort(ip, strconv.Itoa(p)))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { ln.Close() })
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip), Port: DefaultFrontPorts.QoS})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
}

// Another program's ports on one address don't reach the next one.
func TestFrontPortsFree(t *testing.T) {
	lockAddresses(t)
	const held, next = "127.0.9.81", "127.0.9.82"
	if err := frontPortsFree(held); err != nil {
		t.Fatal(err)
	}
	holdFrontPorts(t, held)
	if err := frontPortsFree(held); err == nil || !strings.Contains(err.Error(), held) {
		t.Errorf("held ports: %v", err)
	}
	if err := frontPortsFree(next); err != nil {
		t.Errorf("the next address: %v", err)
	}
}

// A player's copy connects to Start-Client's own address and has per-user folders of its own; the options of the
// shipped folder are copied into it once. This PC keeps its folder and certificates whatever the address is.
func TestOwnClientSetup(t *testing.T) {
	dir := release(t)
	data := t.TempDir()
	t.Setenv("APPDATA", data)
	t.Setenv("XDG_CONFIG_HOME", data)
	old, own := filepath.Join(data, "DawngateData", "Preferences"), filepath.Join(data, "DawngateData"+OwnDataSuffix, "Preferences")
	os.MkdirAll(old, 0o755)
	os.WriteFile(filepath.Join(old, "Preferences.prop"), []byte("mine"), 0o644)
	code, out := run(t, RunClient, dir, "--non-interactive", "--setup-only")
	if code != 0 || !strings.Contains(out, "the game connects to 127.0.0.21 on this PC") {
		t.Fatalf("setup: %d\n%s", code, out)
	}
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	exe, err := os.ReadFile(filepath.Join(l.ClientCopy(), "game", "Dawngate.exe"))
	if err != nil {
		t.Fatal(err)
	}
	d, _ := exepatch.Describe(exe)
	for k, want := range map[string]string{"redirector": "127.0.0.21", "bind": "127.0.0.21", "raknet_loopback": "127.0.0.21",
		"appdata": "DawngateData1", "documents": "Dawngate1"} {
		if d[k] != want {
			t.Errorf("the copy's %s %q, want %q", k, d[k], want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(own, "Preferences.prop")); string(b) != "mine" {
		t.Errorf("the options weren't copied: %q\n%s", b, out)
	}
	os.WriteFile(filepath.Join(own, "Preferences.prop"), []byte("changed in the game"), 0o644)
	if code, out = run(t, RunClient, dir, "--non-interactive", "--setup-only"); code != 0 || strings.Contains(out, "[done]") {
		t.Errorf("a second setup: %d\n%s", code, out)
	}
	if b, _ := os.ReadFile(filepath.Join(own, "Preferences.prop")); string(b) != "changed in the game" {
		t.Errorf("the options written over: %q", b)
	}
	for _, front := range OwnTunnelAddresses {
		pc := ThisPCAddress(front)
		if p := TrustedGateway(l, pc); p != filepath.Join(l.Root, "servers", "127.0.1.11", GatewayPinFile) {
			t.Errorf("This PC on %s: its key in %s", pc, p)
		}
		if p, err := LauncherChoicePath(l, pc); err != nil || filepath.Dir(p) != filepath.Dir(KeptLoginPath(l, pc)) ||
			filepath.Base(filepath.Dir(p)) != "127.0.1.11" {
			t.Errorf("This PC on %s: its switches in %s %v", pc, p, err)
		}
		if p := newThisPC(IO{}, l, front, "", nil, &Bookmarks{}, true, true); p.address != pc || p.certsAddr != "127.0.1.11" {
			t.Errorf("a front on %s: This PC on %s with the certificates of %s", front, p.address, p.certsAddr)
		}
	}
	for _, s := range []string{"198.51.100.7", "127.0.4.11", "dawngate.example.org"} {
		if serverFolder(s) != s {
			t.Errorf("%s's folder is %s", s, serverFolder(s))
		}
	}
}

// Another client's program holds the first address's ports: the launcher starts on the next one, its copy with it.
func TestStartBesideAnotherClient(t *testing.T) {
	lockAddresses(t)
	const held, next = "127.0.9.83", "127.0.9.84"
	orig := OwnTunnelAddresses
	OwnTunnelAddresses = []string{held, next}
	defer func() { OwnTunnelAddresses = orig }()
	holdFrontPorts(t, held)
	r := newStartRig(t)
	run := r.start(true, "--tunnel-address", "")
	run.wait(launcherMain)
	if out := run.out.String(); !strings.Contains(out, "the game connects to "+next+" on this PC") {
		t.Errorf("not on %s:\n%s", next, out)
	}
	if a := copyTunnelAddress(setup.Layout{Root: filepath.Join(r.dir, DefaultFolder)}.ClientCopy()); a != next {
		t.Errorf("the copy connects to %q, want %s", a, next)
	}
	if err := frontPortsFree(next); err == nil {
		t.Errorf("nothing listens on %s", next)
	}
	r.closeWindow()
	if code := run.exit(); code != 0 {
		t.Fatalf("exit %d\n%s", code, run.out.String())
	}
	if err := frontPortsFree(next); err != nil {
		t.Errorf("after the quit: %v", err)
	}
}

// Another project's launcher on the page's port, with whatever answer: a start goes on and serves its page on another
// port. Only while a Start-Client runs does a second start ask the launcher there for its window and end.
func TestAnotherLauncherOnThePort(t *testing.T) {
	lockAddresses(t)
	asked := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/focus" {
			asked++
		}
		launcherReply(w, http.StatusOK, map[string]any{"ok": true, "launcher": launcherMarker})
	}))
	defer other.Close()
	addr := strings.TrimPrefix(other.URL, "http://")
	r := newStartRig(t)
	run := r.start(true, "--launcher-addr", addr)
	run.wait(launcherMain)
	if asked != 0 || strings.HasSuffix(run.base, addr) {
		t.Errorf("the other launcher asked %d times, our page at %s", asked, run.base)
	}
	r.closeWindow()
	if code := run.exit(); code != 0 {
		t.Fatalf("exit %d\n%s", code, run.out.String())
	}
	orig := startClientRunning
	startClientRunning = func() bool { return true }
	defer func() { startClientRunning = orig }()
	var out syncBuffer
	code := RunClient([]string{"--launcher", "on", "--launcher-addr", addr}, IO{Out: &out, In: strings.NewReader(""), ExeDir: r.dir})
	if code != 0 || asked != 1 || !strings.Contains(out.String(), "The launcher runs already") {
		t.Errorf("a second start: exit %d, asked %d times\n%s", code, asked, out.String())
	}
	// a launcher from before MODED3a doesn't know the mod editor: the second start says that it didn't open
	out = syncBuffer{}
	code = RunClient([]string{"--launcher", "on", "--launcher-addr", addr, "--mod-editor"}, IO{Out: &out, In: strings.NewReader(""), ExeDir: r.dir})
	if code != 0 || asked != 2 || !strings.Contains(out.String(), "The mod editor didn't open: the running launcher is an older version") {
		t.Errorf("a second start with --mod-editor: exit %d, asked %d times\n%s", code, asked, out.String())
	}
}

// The run lock: a start waits for one that ends, gives way to a launcher that answers, is refused by one that stays,
// and the Start-Client an update started goes on beside the one that waits for it.
func TestTakeRun(t *testing.T) {
	origClaim, origWait := claimRun, runLockWait
	defer func() { claimRun, runLockWait = origClaim, origWait }()
	runLockWait = 500 * time.Millisecond
	released, heldFor := 0, 0
	claimRun = func() (func(), error) {
		rel := func() { released++ }
		if heldFor > 0 {
			heldFor--
			return rel, errMutexHeld
		}
		return rel, nil
	}
	if rel, focused, err := takeRun(nil); rel == nil || focused || err != nil || released != 0 {
		t.Errorf("free: %v %v, %d released", focused, err, released)
	}
	heldFor = 2
	if rel, focused, err := takeRun(nil); rel == nil || focused || err != nil || released != 2 {
		t.Errorf("held for a moment: %v %v, %d released", focused, err, released)
	}
	heldFor = 1 << 20
	if _, focused, err := takeRun(nil); focused || !errors.Is(err, errMutexHeld) {
		t.Errorf("held: %v %v", focused, err)
	}
	if _, focused, err := takeRun(func() bool { return true }); !focused || err != nil {
		t.Errorf("its launcher answers: %v %v", focused, err)
	}
	claimRun = func() (func(), error) { return func() {}, errors.ErrUnsupported }
	if rel, focused, err := takeRun(nil); rel == nil || focused || err != nil {
		t.Errorf("no locks here: %v %v", focused, err)
	}
	claimRun = func() (func(), error) { return func() {}, errMutexHeld }
	t.Setenv(UpdatedFromEnv, "v1.0")
	if rel, focused, err := takeRun(nil); rel == nil || focused || err != nil {
		t.Errorf("started by an update: %v %v", focused, err)
	}
}

// A second Start-Client from another folder, or with the launcher off, is refused while the first runs, before it
// changes anything; --setup-only isn't.
func TestSecondStartClientRefused(t *testing.T) {
	dir := release(t)
	origClaim, origWait := claimRun, runLockWait
	defer func() { claimRun, runLockWait = origClaim, origWait }()
	runLockWait = 0
	claimRun = func() (func(), error) { return func() {}, errMutexHeld }
	code, out := run(t, RunClient, dir, "--non-interactive", "203.0.113.5")
	if code != 1 || !strings.Contains(out, "Start-Client is already running") {
		t.Fatalf("%d\n%s", code, out)
	}
	if exists(filepath.Join(dir, ClientConfigName)) || exists(filepath.Join(dir, DefaultFolder)) {
		t.Error("the refused start wrote files")
	}
	if code, out = run(t, RunClient, dir, "--non-interactive", "--setup-only"); code != 0 {
		t.Errorf("--setup-only: %d\n%s", code, out)
	}
}
