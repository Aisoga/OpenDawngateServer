package launcher

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/dgserver"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/setup/certs"
	"dawngate/server/internal/setup/exepatch"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
	"dawngate/server/internal/tunnel"
)

// modFixture is a test mod of server/testdata/mods.
func modFixture(id string) string {
	return filepath.Join(filepath.Dir(skinFixture("x")), "..", "..", "mods", id)
}

// madeUpCopy is modctest's made-up game copy with the manifest of its files (the setup's check of the game files).
func madeUpCopy(t *testing.T) (string, *archive.Manifest) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Dawngate")
	if err := modctest.Write(dir); err != nil {
		t.Fatal(err)
	}
	m, err := modctest.Manifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, m
}

// serveModsFrom starts a dgserver with the tunnel on address, the mods folder mods (offered to custom games) and a
// made-up host copy whose manifest holds each of recs; it returns the gateway and its pin.
func serveModsFrom(t *testing.T, address, mods string, recs []modc.Installed) (string, tunnel.Pin) {
	t.Helper()
	host := filepath.Join(t.TempDir(), "Dawngate")
	os.MkdirAll(filepath.Join(host, "game"), 0o755)
	os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), nil, 0o644)
	if err := modc.WriteManifest(host, recs); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "certs")
	if _, err := certs.Make(dir, address); err != nil {
		t.Fatal(err)
	}
	stop, started, done := make(chan struct{}), make(chan dgserver.Info, 1), make(chan int, 1)
	go func() {
		done <- dgserver.Run([]string{"--bind", address, "--certs", dir, "--log", t.TempDir(), "--data", "",
			"--broadcast-file", "", "--tunnel", "on", "--gateway-port", "0", "--mods", mods, "--custom-mods", "all",
			"--gms-dir", host, "--gms-control-bind", address}, dgserver.Hooks{Stop: stop,
			Started: func(i dgserver.Info) { started <- i }, StartFailed: func(error) { started <- dgserver.Info{} }})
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

// deliverModsOnce runs the front's mod delivery for a session to gw (tag) and waits for it.
func deliverModsOnce(t *testing.T, f *Front, gw, tag string, pin tunnel.Pin) {
	t.Helper()
	c := &tunnel.Client{Gateway: gw, Pin: pin, TunnelIP: net.ParseIP("127.0.0.1"), External: true,
		Deliver: func(int, *net.UDPAddr, []byte) {}}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	host, port, _ := net.SplitHostPort(gw)
	p, _ := strconv.Atoi(port)
	f.deliverMods(&frontSession{b: Bookmark{Tag: tag, Address: host, GatewayPort: p}, c: c})
	f.WaitModDelivery()
}

// TestModDeliveryEndToEnd is A4 (R1, R2): a real dgserver with the fixture mods folder (tm_rules, tm_ranks) and a
// made-up host copy whose manifest holds their builds serves the list and the bundles through its tunnel; a front with
// a made-up player copy downloads tm_rules, builds it with the setup's own game of that copy (modc.BuildMod) to the
// server's version and installs it with its marker (the start's fetch: installed at once), and the setup then builds
// it into the copy at that version, which the session hello names; a bundle with one byte changed (the server's
// folder edited after its start) is refused and nothing of it is kept.
func TestModDeliveryEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.97's ports")
	}
	lockAddresses(t)
	player, m := madeUpCopy(t)
	newSetup := func() *setup.Setup { return &setup.Setup{Out: &bytes.Buffer{}, Manifest: m} }
	// the host copy's builds: the same made-up game files, so the same versions
	g, err := newSetup().ModGame(player)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := newSetup().ModScripts(player)
	if err != nil {
		t.Fatal(err)
	}
	serverMods := t.TempDir()
	var recs []modc.Installed
	for _, id := range []string{"tm_ranks", "tm_rules"} {
		copyTree(t, modFixture(id), filepath.Join(serverMods, id))
		_, mod := modc.Check(filepath.Join(serverMods, id))
		b, _, err := modc.BuildMod(mod, g, gs)
		if err != nil {
			t.Fatal(err)
		}
		recs = append(recs, b.Record())
	}
	g.Close()
	gw, pin := serveModsFrom(t, "127.0.9.97", serverMods, recs)

	modsDir := filepath.Join(t.TempDir(), "mods")
	var mu sync.Mutex
	var lines []string
	var log bytes.Buffer
	f := &Front{Log: logging.New(&log), listCopy: player, Ports: DefaultFrontPorts, TunnelIP: net.ParseIP("127.0.0.1"),
		ModDownload: &ModDownload{Dir: modsDir, Limits: moddist.DefaultLimits(), BeforeStart: true,
			Want:   func(id string) bool { return id == "tm_rules" },
			Verify: func(copy string) (moddist.Verifier, func()) { return setupVerifier(newSetup(), copy) },
			Notify: func(l string) { mu.Lock(); lines = append(lines, l); mu.Unlock() }}}
	deliverModsOnce(t, f, gw, "srv", pin)
	mk, ok := moddist.Delivered(modsDir, "tm_rules")
	if !ok || mk.Version != recs[1].Version || !strings.HasPrefix(mk.Server, "srv (") {
		t.Fatalf("tm_rules not delivered (%+v)\n%s\n%s", mk, strings.Join(lines, "\n"), log.String())
	}
	if _, err := os.Stat(filepath.Join(modsDir, "tm_ranks")); err == nil {
		t.Error("a mod not wanted was delivered")
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, "Test Rules (tm_rules) from srv: downloaded and built from your game's files into "+
		filepath.Join(modsDir, "tm_rules")+"; installing it now, before the game starts") {
		t.Errorf("the lines:\n%s", all)
	}
	if last, ok := moddist.ReadServer(modsDir); !ok || len(last.Mods) != 2 {
		t.Errorf("the last server's list %+v", last)
	}
	// the setup builds the switched-on mod into the copy at the server's version; the hello names it
	s := newSetup()
	s.Mods, s.ModSet = modsDir, PlayerModChoice(filepath.Dir(modsDir), moddist.LastServer{Server: mk.Server,
		Mods: []moddist.Entry{{ID: "tm_rules", Version: mk.Version}}}, DefaultContentChoice())
	if err := s.MapSteps(player, false); err != nil {
		t.Fatalf("%v\n%s", err, s.Out.(*bytes.Buffer))
	}
	if hello := InstalledMods(player); len(hello) != 1 || hello[0].ID != "tm_rules" || hello[0].Hex() != recs[1].Version {
		t.Errorf("the hello's list %+v", hello)
	}

	// one byte changed: the server's folder edited after its start (same size, other bytes)
	p := filepath.Join(serverMods, "tm_rules", modc.FileName)
	b, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(b, []byte(`"kills": 20`), []byte(`"kills": 25`), 1), 0o644)
	other := filepath.Join(t.TempDir(), "mods")
	f.ModDownload.Dir = other
	lines = nil
	deliverModsOnce(t, f, gw, "srv", pin)
	if _, err := os.Stat(filepath.Join(other, "tm_rules")); err == nil {
		t.Error("a changed bundle was kept")
	}
	if all := strings.Join(lines, "\n"); !strings.Contains(all, "tm_rules from srv: not installed: the mod is refused: it isn't "+
		"the package the server announced") {
		t.Errorf("the changed byte's lines:\n%s", all)
	}
}

// TestPlayerModChoice (R3): the launcher's mods for a server: its delivered mods in its version and the player's own,
// each only when switched on; another server's delivered mod never; without the launcher (PlayerModSet) the last
// server's and the player's own, and at the launcher's start the ones the copy's manifest holds.
func TestPlayerModChoice(t *testing.T) {
	exe := t.TempDir()
	dir := ModsDir(exe)
	for _, id := range []string{"tm_rules", "tm_ranks", "tm_maps"} {
		copyTree(t, modFixture(id), filepath.Join(dir, id))
	}
	mark := func(id, server, version string) {
		p, _ := moddist.FolderPackage(filepath.Join(dir, id), id)
		sum, _, _ := p.Hash()
		moddist.WriteMarker(dir, moddist.Marker{Server: server, ID: id, Package: sum, Version: version}, time.Now())
	}
	v := strings.Repeat("ab", 32)
	mark("tm_rules", "srv", v)   // this server's
	mark("tm_ranks", "other", v) // another server's; tm_maps is the player's own
	srv := moddist.LastServer{Server: "srv", Mods: []moddist.Entry{{ID: "tm_rules", Version: v}}}
	if got := PlayerModChoice(exe, srv, DefaultContentChoice()); strings.Join(got.IDs, ",") != "tm_maps,tm_rules" {
		t.Errorf("all on: %v", got.IDs)
	}
	off := DefaultContentChoice()
	off.Mods = map[string]bool{"tm_rules": false}
	if got := PlayerModChoice(exe, srv, off); strings.Join(got.IDs, ",") != "tm_maps" {
		t.Errorf("tm_rules off: %v", got.IDs)
	}
	srv.Mods[0].Version = strings.Repeat("cd", 32)
	if got := PlayerModChoice(exe, srv, DefaultContentChoice()); strings.Join(got.IDs, ",") != "tm_maps" {
		t.Errorf("another version listed: %v", got.IDs)
	}
	moddist.WriteServer(dir, moddist.LastServer{Server: "other", Mods: []moddist.Entry{{ID: "tm_ranks", Version: v}}})
	if got := PlayerModSet(exe, "", false); strings.Join(got.IDs, ",") != "tm_maps,tm_ranks" {
		t.Errorf("without the launcher: %v", got.IDs)
	}
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	modc.WriteManifest(copyDir, []modc.Installed{{ID: "tm_gone", Version: v, Title: "Gone"},
		{ID: "tm_rules", Version: v, Title: "Test Rules"}}) // the manifest is in id order
	if got := PlayerModSet(exe, copyDir, true); strings.Join(got.IDs, ",") != "tm_rules" {
		t.Errorf("the launcher's start keeps the copy's: %v", got.IDs)
	}
}

// TestModRows (R4): the Mods group's rows: the server's mods with their switch, title, description line and card,
// their state (to download, installed, update, off, refused with the reason; since MODTEXT no note on the build) and
// the player's own mods; another server's delivered mod isn't shown.
func TestModRows(t *testing.T) {
	exe := t.TempDir()
	dir := ModsDir(exe)
	copyTree(t, modFixture("tm_rules"), filepath.Join(dir, "tm_rules"))
	copyTree(t, modFixture("tm_maps"), filepath.Join(dir, "tm_maps"))
	copyTree(t, modFixture("tm_ranks"), filepath.Join(dir, "tm_ranks"))
	os.WriteFile(filepath.Join(dir, "tm_rules", modc.CardName), []byte("card"), 0o644)
	v := strings.Repeat("ab", 32)
	p, _ := moddist.FolderPackage(filepath.Join(dir, "tm_rules"), "tm_rules")
	sum, _, _ := p.Hash()
	moddist.WriteMarker(dir, moddist.Marker{Server: "srv", ID: "tm_rules", Package: sum, Version: v}, time.Now())
	p, _ = moddist.FolderPackage(filepath.Join(dir, "tm_ranks"), "tm_ranks")
	sum, _, _ = p.Hash()
	moddist.WriteMarker(dir, moddist.Marker{Server: "other", ID: "tm_ranks", Package: sum, Version: v}, time.Now())
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	list := []moddist.Entry{{ID: "tm_rules", Size: 300, Version: v}, {ID: "tm_new", Size: 200, Version: v}}
	rows := buildMods(false, list, dir, copyDir, DefaultContentChoice(), map[string]string{})
	byID := map[string]pageItem{}
	var order []string
	for _, r := range rows {
		byID[r.Name] = r
		order = append(order, r.Name)
	}
	if strings.Join(order, ",") != "tm_rules,tm_new,tm_maps" {
		t.Fatalf("rows %v", order)
	}
	r := byID["tm_rules"]
	if r.Kind != "mod" || r.Title != "Test Rules" || r.State != itemInstalled || !r.Card || len(r.Lines) != 0 ||
		r.Why != "" || r.About != "" || !r.On {
		t.Errorf("tm_rules %+v", r)
	}
	if r := byID["tm_new"]; r.State != itemDownload || r.Size != 200 || r.Title != "tm_new" {
		t.Errorf("tm_new %+v", r)
	}
	if r := byID["tm_maps"]; r.State != itemOwn || r.Title == "tm_maps" || r.Card {
		t.Errorf("tm_maps %+v", r)
	}
	modc.WriteManifest(copyDir, []modc.Installed{{ID: "tm_rules", Version: v, Title: "Test Rules"}})
	off := DefaultContentChoice()
	off.Mods = map[string]bool{"tm_maps": false}
	rows = buildMods(false, list, dir, copyDir, off, map[string]string{"mod:tm_new": setupWhyText[setupWhyRules]})
	for _, r := range rows {
		switch r.Name {
		case "tm_rules":
			if r.State != itemInstalled || r.Why != "" || r.About != "" {
				t.Errorf("built: %+v", r)
			}
		case "tm_new":
			if r.State != itemRefused || r.Why != setupWhyText[setupWhyRules] {
				t.Errorf("refused: %+v", r)
			}
		case "tm_maps":
			if r.State != itemOff || r.On {
				t.Errorf("off: %+v", r)
			}
		}
	}
	if rows := buildMods(true, nil, dir, copyDir, DefaultContentChoice(), nil); len(rows) != 3 {
		t.Errorf("This PC: %d rows", len(rows))
	}
}

// TestInstalledModsHello (R5): the hello's list is the copy's manifest (what is built), in id order, never nil; a
// broken manifest names an empty list.
func TestInstalledModsHello(t *testing.T) {
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	if got := InstalledMods(copyDir); got == nil || len(got) != 0 {
		t.Errorf("no manifest: %#v", got)
	}
	v := strings.Repeat("ab", 32)
	modc.WriteManifest(copyDir, []modc.Installed{{ID: "tm_ranks", Version: v, Title: "R"}, {ID: "tm_rules", Version: v, Title: "T"}})
	if got := InstalledMods(copyDir); len(got) != 2 || got[0].ID != "tm_ranks" || got[1].Hex() != v {
		t.Errorf("the manifest: %+v", got)
	}
	os.WriteFile(modc.ManifestPath(copyDir), []byte("broken\n"), 0o644)
	if got := InstalledMods(copyDir); got == nil || len(got) != 0 {
		t.Errorf("a broken manifest: %#v", got)
	}
}

// TestContentSwitchMod (R4): a mod's switch is stored in the server's launcher.json beside maps and skins, and read
// back; a name that is no mod id is refused.
func TestContentSwitchMod(t *testing.T) {
	l := setup.Layout{Root: t.TempDir()}
	c := ContentChoice{Mods: map[string]bool{"tm_rules": false}, NewItems: true}
	if err := SaveContentChoice(l, "play.example.org", c); err != nil {
		t.Fatal(err)
	}
	back, err := LoadContentChoice(l, "play.example.org")
	if err != nil || back.ModOn("tm_rules") || !back.ModOn("tm_new") {
		t.Errorf("read back %+v %v", back, err)
	}
	raw, _ := os.ReadFile(filepath.Join(l.Root, "servers", "play.example.org", LauncherFile))
	if !strings.Contains(string(raw), `"mods": {`) || !strings.Contains(string(raw), `"tm_rules": false`) {
		t.Errorf("the file:\n%s", raw)
	}
	bm, _ := LoadBookmarks(BookmarksPath(l))
	bm.Add(Bookmark{Tag: "srv", Address: "play.example.org", GatewayPort: 42128})
	e := &contentEngine{l: l, bm: bm, exeDir: t.TempDir()}
	if err := e.Switch("srv", "mod", "tm_rules", true); err != nil {
		t.Fatal(err)
	}
	if back, _ := LoadContentChoice(l, "play.example.org"); !back.ModOn("tm_rules") {
		t.Error("the switch wasn't stored")
	}
	if err := e.Switch("srv", "mod", "Not_A_Mod", true); err == nil {
		t.Error("a name that is no mod id was taken")
	}
}

// TestModCardArt (R4): a mod's card for its row is the front's own encoding of the folder's card.png at
// /art/mods/<id>.png (up to modc's 1024 a side); a mod without one, a name that is no mod id, or a card that isn't a
// PNG is 404.
func TestModCardArt(t *testing.T) {
	_, p, a, _ := artRig(t)
	mods := t.TempDir()
	a.withMods(mods) // before the copy's art is extracted: the mods' cards are the mods folder's
	os.MkdirAll(filepath.Join(mods, "tm_rules"), 0o755)
	os.WriteFile(filepath.Join(mods, "tm_rules", modc.CardName), append(pngOf(t, 1024, 512), "trailing"...), 0o644)
	os.MkdirAll(filepath.Join(mods, "tm_bad"), 0o755)
	os.WriteFile(filepath.Join(mods, "tm_bad", modc.CardName), []byte("GIF89a"), 0o644)
	w := artGet(p, "/art/mods/tm_rules.png")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || bytes.Contains(w.Body.Bytes(), []byte("trailing")) {
		t.Errorf("the card: %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	for _, path := range []string{"/art/mods/tm_bad.png", "/art/mods/tm_none.png", "/art/mods/..%2Ftm_rules.png", "/art/mods/Tm_Rules.png"} {
		if w := artGet(p, path); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
}

// TestFrontHelloRankGate (R5 with MOD5a): the login's hello says rankgate from the player copy's real exe: patched by
// exepatch yes, patched with NoRankGate no, no copy no.
func TestFrontHelloRankGate(t *testing.T) {
	mod := make([]byte, 128)
	for i := range mod {
		mod[i] = byte(i)
	}
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	f := &Front{listCopy: copyDir}
	for _, c := range []struct {
		opt  exepatch.Options
		want bool
	}{{exepatch.Options{}, true}, {exepatch.Options{NoRankGate: true}, false}} {
		exe, _, err := exepatch.Patch(exepatch.SyntheticExe(), mod, c.opt)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(copyDir, "game", "Dawngate.exe"), exe, 0o644)
		if got := f.rankGate(); got != c.want {
			t.Errorf("NoRankGate %v: rankgate %v", c.opt.NoRankGate, got)
		}
	}
	if (&Front{}).rankGate() {
		t.Error("no copy: rankgate")
	}
}
