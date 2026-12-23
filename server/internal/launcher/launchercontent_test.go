package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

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

// The content column's tests (LAUNCH2b) bind these loopback addresses.
const (
	ctServerAddr = "127.0.9.230" // the server: two maps and kindra_kit
	ctLocal      = "127.0.9.231" // the tunnel address the launcher dials from
)

// hostSum is the made-up version of a map in the tests' host copy (hostVersion's build).
func hostSum(name string) [32]byte { return sha256.Sum256([]byte("host " + name)) }

// writeMapMarker marks a map package as delivered in a version.
func writeMapMarker(t *testing.T, dir string, version [32]byte) {
	t.Helper()
	text := "This map package was downloaded by Start-Client from the server srv (x) on 2026-12-15 10:00 UTC.\n" +
		"map X\ntag x\npackage 00\nversion " + hex.EncodeToString(version[:]) + "\n"
	if err := os.WriteFile(filepath.Join(dir, mapdist.MarkerFile), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeSkinMarker marks a skin package as delivered in a version.
func writeSkinMarker(t *testing.T, dir, version string) {
	t.Helper()
	m := skinset.MarkerText(skinset.Marker{Server: "srv (x)", Skin: filepath.Base(dir), Package: strings.Repeat("0", 64),
		Version: version}, time.Now())
	if err := os.WriteFile(filepath.Join(dir, skinset.MarkerFile), m, 0o644); err != nil {
		t.Fatal(err)
	}
}

func itemByName(items []pageItem, name string) pageItem {
	for _, it := range items {
		if strings.EqualFold(it.Name, name) {
			return it
		}
	}
	return pageItem{}
}

// TestBuildContent: the rows of a server's column from its facts and lists, the folders and the switches: every map
// state (installed, update, download, own, off, refused), the game's own maps without a row, every skin state, the
// skins counted until the account is known and named by the account's rule, the player's own skins locked on,
// skin_download = off, and This PC's column (the maps folder's packages).
func TestBuildContent(t *testing.T) {
	maps, skins, copy := t.TempDir(), t.TempDir(), t.TempDir()
	for _, n := range []string{"CM_Ring", "CM_Grove", "CM_Marsh", "CM_Pass"} {
		copyFixture(t, n, maps)
	}
	writeMapMarker(t, filepath.Join(maps, "CM_Ring"), hostSum("CM_Ring"))            // delivered, the server's version
	writeMapMarker(t, filepath.Join(maps, "CM_Marsh"), sha256.Sum256([]byte("old"))) // delivered, another version
	data := filepath.Join(copy, "game", "Data")
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, mapc.File("CM_Pass")), []byte("own pass"), 0o644) // own, another version
	folder, errs := mapc.ReadFolder(maps)
	if len(errs) > 0 || len(folder) != 4 {
		t.Fatalf("folder %d %v", len(folder), errs)
	}
	copyTree(t, skinFixture("kindra_kit"), filepath.Join(skins, "kindra_kit"))
	writeSkinMarker(t, filepath.Join(skins, "kindra_kit"), testSkinVersion("v1"))
	copyTree(t, skinFixture("kindra_fx"), filepath.Join(skins, "kindra_fx"))
	writeSkinMarker(t, filepath.Join(skins, "kindra_fx"), testSkinVersion("v0"))
	copyTree(t, skinFixture("kindra_geo"), filepath.Join(skins, "kindra_geo"))       // own, named by the server
	copyTree(t, skinFixture("basko_fxrules"), filepath.Join(skins, "basko_fxrules")) // own, not named
	copyTree(t, skinFixture("kindra_swap"), filepath.Join(skins, "kindra_swap"))
	writeSkinMarker(t, filepath.Join(skins, "kindra_swap"), testSkinVersion("v9")) // another server's: no row
	hx := func(b [32]byte) string { return hex.EncodeToString(b[:]) }
	facts := map[string]string{tunnel.FactMaps: "mm+ring+grove+marsh+pass+water+stand+dress",
		"version.ring": hx(hostSum("CM_Ring")), "version.grove": hx(hostSum("CM_Grove")),
		"version.marsh": hx(hostSum("CM_Marsh")), "version.pass": hx(hostSum("CM_Pass")),
		"version.water": hx(hostSum("CM_Water")), "version.stand": hx(hostSum("CM_Stand")),
		"version.dress": hx(hostSum("CM_Dress"))}
	list := map[string]mapdist.Entry{"ring": {Tag: "ring", Name: "CM_Ring", Size: 4000}, "marsh": {Tag: "marsh",
		Name: "CM_Marsh", Size: 5000}, "water": {Tag: "water", Name: "CM_Water", Size: 3 << 20},
		"stand": {Tag: "stand", Name: "CM_Stand", Size: 10}, "dress": {Tag: "dress", Name: "CM_Dress", Size: 11}}
	srvSkins := []skindist.Entry{{Name: "kindra_kit", Size: 100, Version: testSkinVersion("v1")}, {Name: "kindra_fx", Size: 200, Version: testSkinVersion("v1")},
		{Name: "kindra_geo", Size: 300, Version: testSkinVersion("v1")}, {Name: "kindra_fxrules", Size: 400, Version: testSkinVersion("v1")},
		{Name: "basko_held", Size: 500, Version: testSkinVersion("v1")}}
	choice := ContentChoice{Maps: map[string]bool{"cm_stand": false}, Skins: map[string]bool{"basko_held": false},
		NewItems: true}
	v := contentView{facts: facts, maps: list, mapsServed: true, skins: srvSkins, skinsServed: true, folder: folder,
		skinsDir: skins, copy: copy, choice: choice,
		refused: map[string]string{"map:cm_dress": "the package doesn't compile"}}
	ms, ss, counted := buildContent(v)
	want := []struct{ name, state, title string }{{"CM_Ring", itemInstalled, "Test Ring"}, {"CM_Grove", itemOwn, "Test Grove"},
		{"CM_Marsh", itemUpdate, "Marsh"}, {"CM_Pass", itemOwn, ""}, {"CM_Water", itemDownload, "CM_Water"},
		{"CM_Stand", itemOff, "CM_Stand"}, {"CM_Dress", itemRefused, "CM_Dress"}}
	if len(ms) != len(want) {
		t.Fatalf("%d maps: %+v", len(ms), ms)
	}
	for i, w := range want {
		it := ms[i]
		if it.Name != w.name || it.State != w.state || (w.title != "" && it.Title != w.title) || it.Kind != "map" {
			t.Errorf("map %d: %+v, want %+v", i, it, w)
		}
	}
	if it := itemByName(ms, "CM_Pass"); !strings.Contains(it.Why, "another version") {
		t.Errorf("own pass: %+v", it)
	}
	if it := itemByName(ms, "CM_Water"); it.Size != 3<<20 || !it.On || it.About != "Not in your maps folder yet" {
		t.Errorf("water: %+v", it)
	}
	if it := itemByName(ms, "CM_Dress"); it.Why != "the package doesn't compile" {
		t.Errorf("dress: %+v", it)
	}
	if itemByName(ms, "mm").Name != "" {
		t.Error("the game's map has a row")
	}
	// skins: no account known: the server's skins are counted, the player's own named
	wantS := []struct {
		name, state   string
		named, locked bool
	}{{"kindra_kit", itemInstalled, false, false}, {"kindra_fx", itemUpdate, false, false},
		{"kindra_geo", itemOwn, true, false}, {"kindra_fxrules", itemDownload, false, false},
		{"basko_held", itemOff, false, false}, {"basko_fxrules", itemOwn, true, true}}
	if len(ss) != len(wantS) || counted != 4 {
		t.Fatalf("%d skins, %d counted: %+v", len(ss), counted, ss)
	}
	for i, w := range wantS {
		it := ss[i]
		if it.Name != w.name || it.State != w.state || it.Named != w.named || it.Locked != w.locked {
			t.Errorf("skin %d: %+v, want %+v", i, it, w)
		}
		if !it.Named && it.Title != "" {
			t.Errorf("skin %s counted with its title %q", it.Name, it.Title)
		}
	}
	if it := ss[5]; !it.On || it.About != "Your own skin package: always in your game" {
		t.Errorf("own unlisted: %+v", it)
	}
	// the account's rule names a skin
	v.named = func(name string) bool { return name == "kindra_kit" }
	_, ss, counted = buildContent(v)
	if it := ss[0]; !it.Named || it.Title != "Fixture Kindra" || it.About != "Fixture" || counted != 3 {
		t.Errorf("named: %+v (%d counted)", it, counted)
	}
	// skin_download = off: a server's skins off and locked, the player's own as before; map_download = off
	v.skinsOff, v.mapsOff = true, true
	ms, ss, _ = buildContent(v)
	for _, n := range []string{"kindra_kit", "kindra_fx", "kindra_fxrules", "basko_held"} {
		if it := itemByName(ss, n); it.On || !it.Locked || it.State != itemOff {
			t.Errorf("downloads off: %+v", it)
		}
	}
	if it := itemByName(ss, "kindra_geo"); it.Locked || it.State != itemOwn || !it.On {
		t.Errorf("downloads off, own: %+v", it)
	}
	if it := itemByName(ms, "CM_Water"); it.State != itemRefused || !strings.Contains(it.Why, "map_download = off") {
		t.Errorf("map downloads off: %+v", it)
	}
	if it := itemByName(ms, "CM_Marsh"); it.State != itemRefused {
		t.Errorf("map downloads off, update: %+v", it)
	}
	// a server that hands out no maps: a map without a package can't come
	v = contentView{facts: facts, folder: folder, skinsDir: t.TempDir(), copy: copy, choice: DefaultContentChoice()}
	ms, ss, _ = buildContent(v)
	if it := itemByName(ms, "water"); it.State != itemRefused || !strings.Contains(it.Why, "doesn't hand it out") {
		t.Errorf("not served: %+v", it)
	}
	if len(ss) != 0 {
		t.Errorf("skins %+v", ss)
	}
	// This PC: the maps folder's packages, each with its switch
	v = contentView{thisPC: true, folder: folder, skinsDir: skins, copy: copy,
		choice: ContentChoice{Maps: map[string]bool{"CM_Grove": false}, NewItems: true}}
	ms, ss, counted = buildContent(v)
	if len(ms) != 4 || itemByName(ms, "CM_Grove").State != itemOff || itemByName(ms, "CM_Pass").State != itemOwn ||
		itemByName(ms, "CM_Ring").State != itemInstalled || !strings.Contains(itemByName(ms, "CM_Ring").About, "from srv (x)") {
		t.Errorf("This PC's maps: %+v", ms)
	}
	if len(ss) != 2 || counted != 0 || itemByName(ss, "kindra_geo").State != itemOwn {
		t.Errorf("This PC's skins: %+v", ss)
	}
}

// serveContent starts a dgserver with the tunnel on address that hands out two maps (CM_Ring, CM_Grove) and the skin
// kindra_kit from a made-up host copy (no game files; the archives' bytes are hostVersion's builds).
func serveContent(t *testing.T, address, logDir string) (string, tunnel.Pin) {
	t.Helper()
	skins, maps := t.TempDir(), t.TempDir()
	copyTree(t, skinFixture("kindra_kit"), filepath.Join(skins, "kindra_kit"))
	copyFixture(t, "CM_Ring", maps)
	copyFixture(t, "CM_Grove", maps)
	host := filepath.Join(t.TempDir(), "Dawngate")
	data := filepath.Join(host, "game", "Data")
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), nil, 0o644)
	for _, n := range []string{"CM_Ring", "CM_Grove"} {
		os.WriteFile(filepath.Join(data, mapc.File(n)), []byte("host "+n), 0o644)
	}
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
		done <- dgserver.Run([]string{"--bind", address, "--certs", dir, "--log", logDir, "--data", "",
			"--broadcast-file", "", "--tunnel", "on", "--gateway-port", "0", "--skins", skins, "--maps", maps,
			"--custom-maps", "CM_Ring,CM_Grove", "--gms-dir", host, "--gms-control-bind", address},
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

// contentRig is a player's side for the content engine: a setup folder whose list has the server (its key trusted), a
// Start-Client folder with empty maps and skins folders, the engine with both deliveries (the test verifiers).
type contentRig struct {
	fx   *prefetchFixture
	exe  string
	e    *contentEngine
	b    Bookmark
	out  *syncBuffer
	room int
}

func newContentRig(t *testing.T, gw string, pin tunnel.Pin) *contentRig {
	t.Helper()
	r := &contentRig{fx: newPrefetchFixture(t, gw, pin), exe: t.TempDir(), out: &syncBuffer{}, room: 19}
	r.b, _ = r.fx.bm.Find("srv")
	r.e = &contentEngine{l: r.fx.l, exeDir: r.exe, bm: r.fx.bm, tunnelIP: net.ParseIP(ctLocal), log: logging.New(r.fx.log),
		md:   &MapDownload{Dir: MapsDir(r.exe), Limits: mapdist.DefaultLimits(), Verify: hostVersion},
		sd:   &SkinDownload{Dir: SkinsDir(r.exe), Limits: skindist.DefaultLimits(), Verify: skinVerifier},
		room: func() (int, int, error) { return 128 - 2 - r.room, r.room, nil }}
	return r
}

// srv is the server as the page lists it (reachable, its key trusted, this version).
func (r *contentRig) srv() pageServer {
	return pageServer{Tag: "srv", Name: "srv", Status: "ok", Key: "ok", VersionState: versionSame}
}

// waitReady waits for the server's column.
func (r *contentRig) waitReady(t *testing.T) *pageContent {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		pc := r.e.page(r.srv())
		if pc.State == contentReady || pc.State == contentFailed {
			return pc
		}
		if time.Now().After(deadline) {
			t.Fatalf("the column: %+v", pc)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestContentEnginePlay: the column of a real server through its own session (both maps to download, the skin
// counted, the meter); one map switched off and stored in launcher.json; Play downloads only the other map and the
// skin with per-item progress and returns the setup's selection without the off map; the column then shows both
// installed and the off one off; a skin switched off is never downloaded and stays out of the selection; a set of maps
// over the copy's room is refused with the numbers before anything is downloaded; Cancel ends Play's downloads.
func TestContentEnginePlay(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.230's ports")
	}
	lockAddresses(t)
	gw, pin := serveContent(t, ctServerAddr, t.TempDir())
	r := newContentRig(t, gw, pin)
	pc := r.waitReady(t)
	if pc.State != contentReady || len(pc.Maps) != 2 || len(pc.Skins) != 1 || pc.Counted != 1 {
		t.Fatalf("the column: %+v", pc)
	}
	for _, it := range pc.Maps {
		if it.State != itemDownload || it.Size == 0 || !it.On {
			t.Errorf("map %+v", it)
		}
	}
	if it := pc.Skins[0]; it.Name != "kindra_kit" || it.State != itemDownload || it.Named || it.Title != "" {
		t.Errorf("skin %+v", it)
	}
	if pc.Room == nil || pc.Room.Used != 2 || pc.Room.Room != 19 {
		t.Errorf("room %+v", pc.Room)
	}
	if err := r.e.Switch("srv", "map", "CM_Grove", false); err != nil {
		t.Fatal(err)
	}
	if c, _ := LoadContentChoice(r.fx.l, ctServerAddr); c.MapOn("CM_Grove") || !c.MapOn("CM_Ring") {
		t.Errorf("launcher.json: %+v", c)
	}
	pc = r.e.page(r.srv())
	if itemByName(pc.Maps, "CM_Grove").State != itemOff || pc.Room.Used != 1 {
		t.Errorf("after the switch: %+v", pc)
	}

	cs, err := r.e.play(r.b, r.out)
	if err != nil {
		t.Fatalf("Play: %v\n%s", err, r.out)
	}
	if !mapdist.Delivered(filepath.Join(MapsDir(r.exe), "CM_Ring")) || exists(filepath.Join(MapsDir(r.exe), "CM_Grove")) {
		t.Errorf("the maps folder:\n%s", r.out)
	}
	if _, ok, _ := skinset.Delivered(filepath.Join(SkinsDir(r.exe), "kindra_kit")); !ok {
		t.Errorf("the skin isn't delivered:\n%s", r.out)
	}
	if cs.MapSet == nil || strings.Join(cs.MapSet.Names, ",") != "CM_Ring" || cs.MapSet.Server != "srv ("+gw+")" {
		t.Errorf("the map set %+v", cs.MapSet)
	}
	if cs.SkinSet == nil || contentDirNames(cs.SkinSet.Dirs) != "kindra_kit" {
		t.Errorf("the skin set %+v", cs.SkinSet)
	}
	pc = r.e.page(r.srv())
	if len(pc.Downloads) != 2 {
		t.Fatalf("downloads %+v", pc.Downloads)
	}
	for _, d := range pc.Downloads {
		if d.State != "done" || d.Size == 0 || d.Done != d.Size {
			t.Errorf("download %+v", d)
		}
	}
	d := pc.Downloads[1]
	if d.Kind != "skin" { // the map and the skin are downloaded side by side: either starts first
		d = pc.Downloads[0]
	}
	if d.Kind != "skin" || d.Title != "A custom skin" {
		t.Errorf("a counted skin's download is named: %+v", d)
	}
	if pc.Cancel {
		t.Error("Cancel offered after Play's downloads")
	}
	if itemByName(pc.Maps, "CM_Ring").State != itemInstalled || itemByName(pc.Maps, "CM_Grove").State != itemOff ||
		itemByName(pc.Skins, "kindra_kit").State != itemInstalled {
		t.Errorf("after Play: %+v", pc)
	}
	out := r.out.String()
	if !strings.Contains(out, "Asking "+ctServerAddr+" for its maps and skins:") || !strings.Contains(out, "Test Ring from srv: downloaded") {
		t.Errorf("Play's lines:\n%s", out)
	}
	if err := r.e.Cancel(); err == nil {
		t.Error("Cancel without downloads")
	}

	// a skin switched off: not downloaded, not in the set
	r2 := newContentRig(t, gw, pin)
	if err := r2.e.Switch("srv", "skin", "kindra_kit", false); err != nil {
		t.Fatal(err)
	}
	cs, err = r2.e.play(r2.b, r2.out)
	if err != nil {
		t.Fatalf("Play: %v\n%s", err, r2.out)
	}
	if exists(filepath.Join(SkinsDir(r2.exe), "kindra_kit")) || contentDirNames(cs.SkinSet.Dirs) != "" {
		t.Errorf("an off skin downloaded or in the set: %+v", cs.SkinSet)
	}
	if strings.Join(cs.MapSet.Names, ",") != "CM_Grove,CM_Ring" {
		t.Errorf("maps %+v", cs.MapSet)
	}

	// over the room: refused with the numbers, nothing downloaded
	r3 := newContentRig(t, gw, pin)
	r3.room = 1
	_, err = r3.e.play(r3.b, r3.out)
	if err == nil || !strings.Contains(err.Error(), "2 maps are switched on for "+ctServerAddr+", but your game has room for 1: switch 1 off") {
		t.Errorf("over the room: %v", err)
	}
	if ents, _ := os.ReadDir(MapsDir(r3.exe)); len(ents) != 0 {
		t.Errorf("downloaded over the room: %d", len(ents))
	}
	if exists(SkinsDir(r3.exe)) {
		if ents, _ := os.ReadDir(SkinsDir(r3.exe)); len(ents) != 0 {
			t.Errorf("a skin downloaded over the room")
		}
	}

	// Cancel while Play's downloads run (pressed once, while the first package is checked; two can be at the same time)
	r4 := newContentRig(t, gw, pin)
	var press sync.Once
	r4.e.md.Verify = func(copy string) mapdist.Verifier {
		return func(m *mapc.Map, o []mapc.Other) ([32]byte, error) {
			press.Do(func() {
				if err := r4.e.Cancel(); err != nil {
					t.Errorf("Cancel: %v", err)
				}
			})
			return hostVersion(copy)(m, o)
		}
	}
	if _, err := r4.e.play(r4.b, r4.out); !errors.Is(err, errPlayCancelled) {
		t.Errorf("Play after Cancel: %v", err)
	}
	if pc := r4.e.page(r4.srv()); pc.Cancel {
		t.Error("Cancel still offered")
	}
}

// TestContentEngineThisPC: This PC's column is the maps folder's packages; Play needs no server and selects the
// switched-on ones.
func TestContentEngineThisPC(t *testing.T) {
	exe := t.TempDir()
	copyFixture(t, "CM_Ring", MapsDir(exe))
	copyFixture(t, "CM_Grove", MapsDir(exe))
	l := setup.Layout{Root: t.TempDir()}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	bm.SetThisPC("127.0.9.232", 0)
	e := &contentEngine{l: l, exeDir: exe, bm: bm, room: func() (int, int, error) { return 107, 19, nil }}
	pc := e.page(pageServer{Tag: ThisPCTag, Fixed: true})
	deadline := time.Now().Add(5 * time.Second)
	for pc.State != contentReady && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		pc = e.page(pageServer{Tag: ThisPCTag, Fixed: true})
	}
	if len(pc.Maps) != 2 || pc.Room == nil || pc.Room.Used != 2 || pc.Note != "" || !pc.SkinsOff || !pc.MapsOff {
		t.Fatalf("This PC's column: %+v", pc)
	}
	if err := e.Switch(ThisPCTag, "map", "CM_Ring", false); err != nil {
		t.Fatal(err)
	}
	b, _ := bm.Find(ThisPCTag)
	cs, err := e.play(b, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(cs.MapSet.Names, ",") != "CM_Grove" || cs.MapSet.Server != ThisPCName {
		t.Errorf("This PC's set %+v", cs.MapSet)
	}
	if _, err := os.Stat(filepath.Join(l.Root, "servers", "127.0.9.232", LauncherFile)); err != nil {
		t.Errorf("This PC's launcher.json: %v", err)
	}
}

// TestLauncherContentCalls: POST /api/switch, /api/content/refresh and /api/play/cancel through the page (the token,
// the checks, the stored switch) and the state's content; without the engine the calls answer 501.
func TestLauncherContentCalls(t *testing.T) {
	r := newLauncherRig(t)
	l := setup.Layout{Root: t.TempDir()}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bm.Add(Bookmark{Tag: "a", Address: "a.example", GatewayPort: 42128}); err != nil {
		t.Fatal(err)
	}
	page := newLauncherPage("127.0.0.1:17880", strings.Repeat("ab", 32), r.app, nil)
	post := func(path, body string) (int, string) {
		w := httptest.NewRecorder()
		page.ServeHTTP(w, launcherRequest("POST", "127.0.0.1:17880", path, strings.Repeat("ab", 32), body))
		return w.Code, w.Body.String()
	}
	if code, _ := post("/api/switch", `{"tag":"a","kind":"map","name":"CM_Ring","on":false}`); code != http.StatusNotImplemented {
		t.Errorf("no engine: %d", code)
	}
	if code, _ := post("/api/content/refresh", `{"tag":"a"}`); code != http.StatusNotImplemented {
		t.Errorf("no engine, refresh: %d", code)
	}
	if st := r.app.State(); st.Content != nil {
		t.Errorf("content without the engine: %+v", st.Content)
	}
	e := &contentEngine{l: l, exeDir: t.TempDir(), bm: bm, md: &MapDownload{}}
	e.servers = map[string]*serverContent{"a": {}} // fetched already (nothing is dialled)
	r.app.game.content = e
	for _, c := range []struct {
		body string
		code int
	}{
		{`{"tag":"a","kind":"map","name":"CM_Ring","on":false}`, 200},
		{`{"tag":"a","kind":"map","name":"cm_ring","on":true}`, 200},
		{`{"tag":"a","kind":"map","name":"CM_Grove","on":false}`, 200},
		{`{"tag":"a","kind":"mod","name":"CM_Ring","on":false}`, 400},
		{`{"tag":"a","kind":"map","name":"../x","on":false}`, 400},
		{`{"tag":"a","kind":"map","name":"CM_Ring"}`, 400},
		{`{"tag":"zz","kind":"map","name":"CM_Ring","on":false}`, 404},
		{`{"tag":"a","kind":"skin","name":"kindra_kit","on":true}`, 409}, // skin_download = off
	} {
		if code, body := post("/api/switch", c.body); code != c.code {
			t.Errorf("%s: %d %s", c.body, code, body)
		}
	}
	choice, _ := LoadContentChoice(l, "a.example")
	if !choice.MapOn("CM_Ring") || choice.MapOn("CM_Grove") || len(choice.Maps) != 2 {
		t.Errorf("launcher.json %+v", choice)
	}
	if code, body := post("/api/content/refresh", `{"tag":"b"}`); code != http.StatusConflict || !strings.Contains(body, "Review") {
		t.Errorf("refresh with a new key: %d %s", code, body)
	}
	if code, _ := post("/api/play/cancel", `{}`); code != http.StatusConflict {
		t.Errorf("cancel without Play: %d", code)
	}
	st := r.app.State()
	pc, ok := st.Content.(*pageContent)
	if !ok || pc.Server != "a" || !pc.SkinsOff || pc.MapsOff {
		t.Errorf("the state's content: %#v", st.Content)
	}
}

// chunkReader hands out at most n bytes per Read (a package arriving in pieces).
type chunkReader struct {
	r io.Reader
	n int
}

func (c chunkReader) Read(p []byte) (int, error) {
	if len(p) > c.n {
		p = p[:c.n]
	}
	return c.r.Read(p)
}

// The page's per-item progress has values in between (not only n/n): a 64 KiB map package and a 32 KiB skin package
// read 4 KiB at a time through the getter Play's downloads use (progressGetter, the engine's Progress hooks as play
// sets them) show on the page as downloading with done < size after each piece, then done at size; another path
// (the lists) and a refused package report nothing.
func TestContentProgressInBetween(t *testing.T) {
	const piece = 4 << 10
	bodies := map[string][]byte{
		mapdist.PackagePrefix + "CM_Ring":     make([]byte, 64<<10),
		skindist.PackagePrefix + "kindra_kit": make([]byte, 32<<10),
		mapdist.ManifestPath:                  []byte("ring CM_Ring 65536 00\n"),
	}
	get := func(path string) (io.ReadCloser, int64, int, error) {
		b, ok := bodies[path]
		if !ok {
			return io.NopCloser(strings.NewReader("")), 0, http.StatusNotFound, nil
		}
		return io.NopCloser(chunkReader{strings.NewReader(string(b)), piece}), int64(len(b)), http.StatusOK, nil
	}
	e := &contentEngine{servers: map[string]*serverContent{"a": {}}}
	titles := map[string]string{"map:CM_Ring": "Test Ring", "skin:kindra_kit": "Kindra Kit"}
	mapGet := progressGetter(get, mapdist.PackagePrefix, func(tag string, done, size int64) {
		e.progress("map", tag, tag, titles["map:"+tag], done, size)
	})
	skinGet := progressGetter(get, skindist.PackagePrefix, func(skin string, done, size int64) {
		e.progress("skin", skin, skin, titles["skin:"+skin], done, size)
	})
	shown := func(kind string) pageDownload {
		t.Helper()
		for _, d := range e.page(pageServer{Tag: "a", Fixed: true}).Downloads {
			if d.Kind == kind {
				return d
			}
		}
		t.Fatalf("no %s download on the page", kind)
		return pageDownload{}
	}
	for _, c := range []struct {
		kind, path string
		get        mapdist.Getter
		size       int64
	}{
		{"map", mapdist.PackagePrefix + "CM_Ring", mapGet, 64 << 10},
		{"skin", skindist.PackagePrefix + "kindra_kit", skinGet, 32 << 10},
	} {
		body, size, status, err := c.get(c.path)
		if err != nil || status != http.StatusOK || size != c.size {
			t.Fatalf("%s: %d %d %v", c.path, size, status, err)
		}
		if d := shown(c.kind); d.Done != 0 || d.Size != c.size || d.State != "downloading" {
			t.Errorf("%s before the first piece: %+v", c.kind, d)
		}
		buf := make([]byte, 64<<10)
		var read int64
		inBetween := 0
		for {
			k, err := body.Read(buf)
			read += int64(k)
			if k > 0 {
				d := shown(c.kind)
				if d.Done != read || d.Size != c.size {
					t.Fatalf("%s after %d bytes: the page shows %d/%d", c.kind, read, d.Done, d.Size)
				}
				if d.Done < d.Size && d.State == "downloading" {
					inBetween++
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		body.Close()
		if want := int(c.size/piece) - 1; inBetween != want {
			t.Errorf("%s: %d values in between, want %d", c.kind, inBetween, want)
		}
		e.result(c.kind, strings.TrimPrefix(strings.TrimPrefix(c.path, mapdist.PackagePrefix), skindist.PackagePrefix),
			strings.TrimPrefix(strings.TrimPrefix(c.path, mapdist.PackagePrefix), skindist.PackagePrefix), true, "")
		if d := shown(c.kind); d.Done != c.size || d.State != "done" {
			t.Errorf("%s at the end: %+v", c.kind, d)
		}
	}
	if d := e.page(pageServer{Tag: "a", Fixed: true}).Downloads; len(d) != 2 || d[0].Title != "Test Ring" || d[1].Title != "Kindra Kit" {
		t.Errorf("the page's downloads: %+v", d)
	}
	// the list's path and a refused package: no download row
	mapGet(mapdist.ManifestPath)
	mapGet(mapdist.PackagePrefix + "CM_Gone")
	if d := e.page(pageServer{Tag: "a", Fixed: true}).Downloads; len(d) != 2 {
		t.Errorf("a list or a refused package made a row: %+v", d)
	}
}
