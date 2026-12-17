package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/tunnel"
)

// testDefault is the default server in these tests: a name that never resolves (nothing here dials it: its key
// isn't trusted, so the start's fetch skips it, and no front runs with --setup-only).
const testDefault = "play.example.invalid"

func withDefault(t *testing.T, address string) {
	t.Helper()
	withDefaultPin(t, address, "") // no key of the release for it: withDefaultPin sets one
}

// withDefaultPin sets the default server and the key the release trusts for it ("" for none).
func withDefaultPin(t *testing.T, address, pin string) {
	t.Helper()
	old, oldPin := DefaultServer, DefaultServerPin
	DefaultServer, DefaultServerPin = address, pin
	t.Cleanup(func() { DefaultServer, DefaultServerPin = old, oldPin })
}

// The release's key for the default server (DEFSERVER2): the first start stores it as the address's trusted key and
// says so, so the first login doesn't stop at "New server key"; a second start says nothing; --check stores nothing;
// a key trusted before stays, and the server's key then meets that one.
func TestDefaultServerPin(t *testing.T) {
	pin := strings.Repeat("5e", 32)
	withDefaultPin(t, testDefault, pin)
	dir := release(t)
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	store := TrustedGateway(l, testDefault)
	trusted := testDefault + "'s tunnel key 5e5e5e5e5e5e5e5e trusted (this release's key for the project's public server)"
	args := []string{"--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off"}

	run(t, RunClient, dir, "--non-interactive", "--check", "--tunnel-address", frontLocal)
	if _, err := os.Stat(store); err == nil {
		t.Fatal("--check stored the release's key")
	}
	code, out := run(t, RunClient, dir, args...)
	if b, _ := os.ReadFile(store); code != 0 || string(b) != pin+"\n" || !strings.Contains(out, trusted) {
		t.Fatalf("first start: exit %d, stored %q\n%s", code, b, out)
	}
	if code, out = run(t, RunClient, dir, args...); code != 0 || strings.Contains(out, "trusted (") {
		t.Errorf("second start: exit %d\n%s", code, out)
	}

	// the front: the release's key is the trusted one, so the server's own key passes without the confirming login
	// and another key is refused as changed, never offered as a new one
	f := &Front{Layout: l}
	b := Bookmark{Address: testDefault, GatewayPort: 42128}
	want, _ := tunnel.ParsePin(pin)
	other, _ := tunnel.ParsePin(strings.Repeat("a1", 32))
	if err := f.trustKey(b, want); err != nil {
		t.Errorf("the server's key: %v", err)
	}
	if err := f.trustKey(b, other); asFrontError(err).code != FrontErrKeyChanged {
		t.Errorf("another key: %v", err)
	}

	// a server added in a run (the login screen's ADD SERVER, the launcher's page): stored at the first look
	if err := os.Remove(store); err != nil {
		t.Fatal(err)
	}
	if known, ok := f.trustedPin(b); !ok || !tunnel.SamePin(known, want) {
		t.Errorf("the key of a default server added in a run: %v %v", known.Fingerprint(), ok)
	}
	if err := f.trustKey(b, other); asFrontError(err).code != FrontErrKeyChanged {
		t.Errorf("another key after the add: %v", err)
	}
	if _, ok := f.trustedPin(Bookmark{Address: "203.0.113.31", GatewayPort: 42128}); ok {
		t.Error("a server that isn't the default got a key")
	}

	// a key trusted before (a login, --gateway-pin, the ini's gateway_pin) stays
	if err := os.WriteFile(store, []byte(other.String()+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out = run(t, RunClient, dir, args...)
	if b, _ := os.ReadFile(store); code != 0 || string(b) != other.String()+"\n" || strings.Contains(out, "trusted (") {
		t.Errorf("a key trusted before: exit %d, stored %q\n%s", code, b, out)
	}
	if err := f.trustKey(b, other); err != nil {
		t.Errorf("the key trusted before: %v", err)
	}
	if err := f.trustKey(b, want); asFrontError(err).code != FrontErrKeyChanged {
		t.Errorf("the release's key against the one trusted before: %v", err)
	}

	// no key of the release: nothing is stored (the tests' other default servers)
	withDefaultPin(t, testDefault, "")
	os.Remove(store)
	if _, ok := f.trustedPin(b); ok {
		t.Error("a key without one in the release")
	}
}

// The release's key is a tunnel key (64 hex digits) and belongs to the release's default server.
func TestReleaseDefaultServerPin(t *testing.T) {
	p, err := tunnel.ParsePin(ReleaseDefaultServerPin)
	if err != nil || p.String() != ReleaseDefaultServerPin || p.IsZero() {
		t.Fatalf("ReleaseDefaultServerPin %q: %v", ReleaseDefaultServerPin, err)
	}
	withDefaultPin(t, ReleaseDefaultServer, ReleaseDefaultServerPin)
	if got, ok := releasePin("OpenDawngate.com"); !ok || !tunnel.SamePin(got, p) {
		t.Errorf("releasePin for the default server: %v", ok)
	}
	if _, ok := releasePin("example.org"); ok {
		t.Error("releasePin for another server")
	}
}

// The release's default server at a first start without Start-Client.ini: put into the new list and selected, the
// one line says so and how to pick another, no Start-Client.ini is written; a second start doesn't add it again and
// still selects it while no login used a server; after a login elsewhere it isn't selected; removed from the list it
// doesn't come back.
func TestDefaultServerFirstStart(t *testing.T) {
	withDefault(t, testDefault)
	dir := release(t)
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	ini := filepath.Join(dir, ClientConfigName)
	added := testDefault + ":42128 added to the server list as a (the project's public server, this release's default)"
	line := defaultServerLine(testDefault)

	code, out := run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off")
	if code != 0 || !strings.Contains(out, added) || !strings.Contains(out, line) {
		t.Fatalf("first start: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(ini); err == nil {
		t.Errorf("the first start wrote %s", ClientConfigName)
	}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := bm.Find(testDefault); !ok || b.Tag != "a" || b.GatewayPort != 42128 || !bm.DefaultOffered(testDefault) {
		t.Fatalf("the list after the first start: %+v %v offered %v", b, ok, bm.DefaultOffered(testDefault))
	}

	// a second start before any login: not added again, still selected
	code, out = run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off")
	if code != 0 || strings.Contains(out, "added to the server list") || !strings.Contains(out, line) {
		t.Errorf("second start: exit %d\n%s", code, out)
	}

	// a login to This PC: the list's last one is selected from then on, and the line isn't printed
	bm.SetThisPC(frontLocal, 0)
	if err := bm.Used(ThisPCTag, time.Now()); err != nil {
		t.Fatal(err)
	}
	code, out = run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off")
	if code != 0 || strings.Contains(out, line) {
		t.Errorf("after a login to This PC: exit %d\n%s", code, out)
	}

	// removed (REMOVE in the list): it doesn't come back, though the list is empty again
	if _, err := bm.Remove(testDefault); err != nil {
		t.Fatal(err)
	}
	code, out = run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off")
	if code != 0 || strings.Contains(out, "added to the server list") || strings.Contains(out, testDefault) {
		t.Errorf("after REMOVE: exit %d\n%s", code, out)
	}
	if bm, _ = LoadBookmarks(BookmarksPath(l)); len(bm.List()) != 0 || !bm.DefaultOffered(testDefault) {
		t.Errorf("the list after REMOVE and a start: %+v", bm.List())
	}
}

// Start-Client.ini keeps its server: an operator's client package (server and key) or an address the player set gets
// no default, and the file stays byte for byte; the template's empty server = (a fresh ini) gets the default as no
// file does.
func TestDefaultServerIni(t *testing.T) {
	withDefault(t, testDefault)
	pin := strings.Repeat("cd", 32)
	for _, tc := range []struct {
		name, text, server string
	}{
		{"package", string(PackageClientIni("203.0.113.12", 0, pin)), "203.0.113.12"},
		{"address set", "server = 198.51.100.7\r\n", "198.51.100.7"},
		{"fresh ini", strings.ReplaceAll(ClientConfigText, "\n", "\r\n"), testDefault},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := release(t)
			ini := filepath.Join(dir, ClientConfigName)
			os.WriteFile(ini, []byte(tc.text), 0o644)
			code, out := run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off")
			if code != 0 || !strings.Contains(out, tc.server+":42128 added to the server list as a (") {
				t.Fatalf("exit %d\n%s", code, out)
			}
			if b, _ := os.ReadFile(ini); string(b) != tc.text {
				t.Errorf("%s changed:\n%s", ClientConfigName, b)
			}
			bm, err := LoadBookmarks(BookmarksPath(setup.Layout{Root: filepath.Join(dir, DefaultFolder)}))
			if err != nil {
				t.Fatal(err)
			}
			_, listed := bm.Find(testDefault)
			if want := tc.server == testDefault; listed != want || bm.DefaultOffered(testDefault) != want ||
				strings.Contains(out, defaultServerLine(testDefault)) != want {
				t.Errorf("default listed %v, offered %v, want %v\n%s", listed, bm.DefaultOffered(testDefault), want, out)
			}
		})
	}
}

// A player's list with a server of their own gets no default (an earlier release's player keeps their list as it
// is); --check changes nothing; a folder with a Start-Server.ini gets the default but This PC stays selected; a test
// run and an ini that names a server get none.
func TestDefaultServerKeepsLists(t *testing.T) {
	withDefault(t, testDefault)
	dir := release(t)
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}

	run(t, RunClient, dir, "--non-interactive", "--check", "--tunnel-address", frontLocal)
	if bm, err := LoadBookmarks(BookmarksPath(l)); err != nil || len(bm.List()) != 0 || bm.DefaultOffered(testDefault) {
		t.Fatalf("--check changed the list: %v", err)
	}

	bm, _ := LoadBookmarks(BookmarksPath(l))
	if _, err := bm.Add(Bookmark{Address: "203.0.113.30", GatewayPort: 42128}); err != nil {
		t.Fatal(err)
	}
	code, out := run(t, RunClient, dir, "--non-interactive", "--setup-only", "--tunnel-address", frontLocal, "--skin-download", "off", "--map-download", "off")
	if code != 0 || strings.Contains(out, testDefault) {
		t.Errorf("a list with a server: exit %d\n%s", code, out)
	}
	if bm, _ = LoadBookmarks(BookmarksPath(l)); len(bm.List()) != 1 || bm.DefaultOffered(testDefault) {
		t.Errorf("a list with a server changed: %+v", bm.List())
	}

	// this folder's Start-Server.ini (This PC is the operator's server): listed, This PC stays selected
	l2 := setup.Layout{Root: t.TempDir()}
	var sb strings.Builder
	c, err := chooseServer(IO{Out: &sb}, nil, filepath.Join(l2.Root, ClientConfigName), l2, nil, Config{}, "", PickerAuto,
		TunnelAuto, 42128, defaultServerFor(nil, false))
	if err != nil || !c.picker || c.defaultFirst {
		t.Fatalf("choice %+v %v", c, err)
	}
	c.bm.SetThisPC(frontLocal, 0) // as Start-Client's picker does before
	pre, err := pickerBookmarks(IO{Out: &sb}, l2, c, "", false, nil)
	if _, ok := c.bm.Find(testDefault); err != nil || pre != "" || !ok || strings.Contains(sb.String(), defaultServerLine(testDefault)) {
		t.Errorf("beside a Start-Server.ini: preselect %q %v\n%s", pre, err, sb.String())
	}

	for _, tc := range []struct {
		ccfg Config
		test bool
		want string
	}{
		{nil, false, testDefault},
		{Config{"server": ""}, false, testDefault},
		{Config{"server": " "}, false, testDefault},
		{Config{"server": "203.0.113.12"}, false, ""},
		{Config{"server": testDefault}, false, ""}, // the ini's server: its own rules (gateway_pin)
		{nil, true, ""},
	} {
		if got := defaultServerFor(tc.ccfg, tc.test); got != tc.want {
			t.Errorf("defaultServerFor(%v, %v) = %q, want %q", tc.ccfg, tc.test, got, tc.want)
		}
	}
}

// The release's default is the project's public server, named in Start-Client.ini's comment and in the help; the
// package's ini replaces the template's empty server with its own.
func TestReleaseDefaultServer(t *testing.T) {
	if ReleaseDefaultServer != "opendawngate.com" || ValidServerAddress(ReleaseDefaultServer) != nil {
		t.Fatalf("ReleaseDefaultServer %q", ReleaseDefaultServer)
	}
	if !strings.Contains(ClientConfigText, "public server "+ReleaseDefaultServer+" once") ||
		!strings.Contains(ClientConfigText, "\nserver =\n") {
		t.Errorf("Start-Client.ini's template doesn't name the default server")
	}
	if c, err := ParseConfig(strings.NewReader(string(PackageClientIni("play.example.org", 0, strings.Repeat("ab", 32)))), "x"); err != nil ||
		c["server"] != "play.example.org" {
		t.Errorf("the package's server: %q %v", c["server"], err)
	}
}
