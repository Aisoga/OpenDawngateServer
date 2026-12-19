package moddist

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/modc"
)

// The fixes of the two reviews of MOD6's delivery (MOD6FIX: delivery, the launcher and the
// hello): a non-canonical bundle (F1), a crash between the install's steps (F2), a panic in the verifier's checks (F3).

// pathGetter answers from fixed bodies by path (404 for any other), as the server's HTTP port does.
type pathGetter map[string][]byte

func (g pathGetter) get(p string) (io.ReadCloser, int64, int, error) {
	b, ok := g[p]
	if !ok {
		return io.NopCloser(strings.NewReader("404")), 3, 404, nil
	}
	return io.NopCloser(bytes.NewReader(b)), int64(len(b)), 200, nil
}

// hostileMaps is tm_maps with a card as a hostile server bundles it: every file a bundle may carry, but card.png after
// maps/... (not the bundler's byte order); its entry has the hand-built bytes' real SHA-256 and size.
func hostileMaps(t *testing.T) (Entry, []byte) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tm_maps")
	copyTree(t, filepath.Join(fixtures(), "tm_maps"), dir)
	if err := os.WriteFile(filepath.Join(dir, modc.CardName), cardPNG(64, 64), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := FolderPackage(dir, "tm_maps")
	if err != nil {
		t.Fatal(err)
	}
	var card pkgdist.Source
	var files []pkgdist.Source
	for _, f := range p.Files {
		if f.Name == modc.CardName {
			card = f
			continue
		}
		files = append(files, f)
		if strings.HasPrefix(f.Name, "maps/") && card.Name != "" {
			files = append(files, card) // right after the first of maps/...
			card.Name = "placed"
		}
	}
	if card.Name != "placed" || files[0].Name != modc.FileName || files[1].Name == modc.CardName || files[2].Name != modc.CardName {
		t.Fatalf("the hostile order: %v", files)
	}
	var b bytes.Buffer
	if _, err := pkgdist.WriteBundle(&b, Magic, Version, files); err != nil {
		t.Fatal(err)
	}
	return Entry{ID: "tm_maps", Size: int64(b.Len()), SHA256: sha256.Sum256(b.Bytes()), Version: versionOf(t, dir),
		Title: "Test Maps"}, b.Bytes()
}

// TestDeliverNonCanonicalBundle (F1): a bundle with tm_maps' files in another order than the bundler's, its real hash
// and size in the list, is refused before anything is installed (it would have unpacked to a folder that bundles to
// another SHA-256: the player's own, outside the limits). Limits.ServerPackages = 1: the next new mod is kept, the one
// after it is still limited. Nothing of tm_maps is left in the mods folder or .incoming.
func TestDeliverNonCanonicalBundle(t *testing.T) {
	_, s := server(t, "tm_rules", "tm_ranks")
	bad, body := hostileMaps(t)
	g := pathGetter{PackagePrefix + bad.ID: body}
	list := []Entry{bad}
	for _, e := range s.Entries() {
		_, write, _ := s.Package(e.ID)
		var b bytes.Buffer
		if err := write(&b); err != nil {
			t.Fatal(err)
		}
		g[PackagePrefix+e.ID] = b.Bytes()
		list = append(list, e)
	}
	g[ManifestPath] = []byte(FormatManifest(list))
	mods := t.TempDir()
	d := &Delivery{ModsDir: mods, Server: testServer, Limits: DefaultLimits(), Get: g.get, Verify: fakeVersion,
		Now: func() time.Time { return timeZero }}
	d.Limits.ServerPackages = 1
	_, rs, err := d.Run()
	if err != nil || len(rs) != 3 {
		t.Fatalf("%+v %v", rs, err)
	}
	if rs[0].ID != "tm_maps" || rs[0].Status != Refused || !errors.Is(rs[0].Err, ErrBundle) {
		t.Errorf("the hostile bundle: %+v", rs[0])
	}
	if rs[1].Status != Installed {
		t.Errorf("the next new mod: %+v", rs[1])
	}
	if rs[2].Status != Refused || !strings.Contains(rs[2].Err.Error(), "as many as one server may leave there") {
		t.Errorf("the one after it, still limited: %+v", rs[2])
	}
	for _, p := range []string{filepath.Join(mods, "tm_maps"), MarkerPath(mods, "tm_maps"), filepath.Join(mods, IncomingDir)} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("left: %s", p)
		}
	}
	onlyUnder(t, mods, filepath.Join(mods, rs[1].ID), filepath.Join(mods, MarkerDir))
	t.Logf("the hostile bundle: %v", rs[0].Err)

	// belt and braces: with Unpack's order check off, the install's own check (the folder's hash against the list's)
	// refuses it all the same
	defer func(f pkgdist.Format) { Format = f }(Format)
	Format.Canonical = false
	mods = t.TempDir()
	d.ModsDir, d.Limits = mods, DefaultLimits()
	d.Want = func(id string) bool { return id == bad.ID }
	_, rs, _ = d.Run()
	if len(rs) != 1 || rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "don't bundle again") {
		t.Errorf("the install's check: %+v", rs)
	}
	onlyUnder(t, mods, filepath.Join(mods, MarkerDir))
}

// TestUnpackRefusesNonCanonical (F1): Unpack refuses a name out of the bundler's order and two paths that differ only
// in case at any level (a folder's: "maps/Foo/…" and "maps/foo/…", which one folder on Windows would hold); the
// bundler's own order unpacks.
func TestUnpackRefusesNonCanonical(t *testing.T) {
	js := `{"format": 1, "id": "tm_fuzz", "title": "F"}`
	mapJSON := `{"format": 1}`
	cases := []struct {
		name  string
		files [][2]string
		want  string
	}{
		{"order", [][2]string{{"mod.json", js}, {"maps/Foo/map.json", mapJSON}, {"card.png", string(cardPNG(8, 8))}},
			"not in the order"},
		{"a folder in two cases", [][2]string{{"mod.json", js}, {"maps/Foo/map.json", mapJSON},
			{"maps/foo/tile.png", pngHeadOf(8, 8)}}, "alike ignoring case"},
		{"a deeper folder in two cases", [][2]string{{"mod.json", js}, {"maps/Foo/Pics/a.png", pngHeadOf(8, 8)},
			{"maps/Foo/pics/b.png", pngHeadOf(8, 8)}}, "alike ignoring case"},
	}
	for _, c := range cases {
		dir := filepath.Join(t.TempDir(), "tm_fuzz")
		_, err := Unpack(bytes.NewReader(fakeBundle(Magic, Version, c.files...)), dir, DefaultLimits())
		if err == nil || !errors.Is(err, ErrBundle) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	ok := [][2]string{{"mod.json", js}, {"card.png", string(cardPNG(8, 8))}, {"maps/Foo/map.json", mapJSON},
		{"maps/Foo/tile.png", pngHeadOf(8, 8)}}
	if _, err := Unpack(bytes.NewReader(fakeBundle(Magic, Version, ok...)), filepath.Join(t.TempDir(), "tm_fuzz"),
		DefaultLimits()); err != nil {
		t.Errorf("the bundler's order: %v", err)
	}
}

// noneOwn fails when a mod folder in mods doesn't count as delivered (it would be the player's own).
func noneOwn(t *testing.T, mods, when string) {
	t.Helper()
	ents, _ := os.ReadDir(mods)
	for _, e := range ents {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			if _, ok := Delivered(mods, e.Name()); !ok {
				t.Errorf("%s: %s counts as the player's own", when, e.Name())
			}
		}
	}
}

// TestDeliverCrashMidInstall (F2): a crash between the install's steps (crashAt) never leaves a server's mod that
// counts as the player's own. Crashed after the folder was moved in, before its marker was final: a fresh delivery
// finds it delivered (Present, inside the limits: the next new mod is refused with ServerPackages = 1); the next
// start's Leftovers removes it and its marker, and the delivery after installs it again. The same with a replaced
// version (the old one aside, or the new one in) and before the folder was moved.
func TestDeliverCrashMidInstall(t *testing.T) {
	defer func() { crashAt = nil }()
	_, s := server(t, "tm_rules", "tm_ranks")
	g := &servedGetter{s: s}
	only := func(id string) func(string) bool { return func(x string) bool { return x == id } }
	crash := func(mods, step string) Result {
		t.Helper()
		crashAt = func(s string) bool { return s == step }
		d := newDelivery(mods, g)
		d.Want = only("tm_rules")
		_, rs, _ := d.Run()
		crashAt = nil
		if len(rs) != 1 || rs[0].Status == Installed {
			t.Fatalf("%s: the crashed run %+v", step, rs)
		}
		return rs[0]
	}

	// after the move, before the final marker
	mods := t.TempDir()
	crash(mods, "moved")
	noneOwn(t, mods, "moved")
	d := newDelivery(mods, g)
	d.Limits.ServerPackages = 1
	_, rs, _ := d.Run()
	if rs[0].Status != Present || rs[1].Status != Refused || !strings.Contains(rs[1].Err.Error(), "as many as one server may leave there") {
		t.Errorf("moved: a fresh delivery %+v", rs)
	}
	if err := Leftovers(mods); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(mods, "tm_rules"), MarkerPath(mods, "tm_rules"), filepath.Join(mods, IncomingDir)} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("moved: left after the start's cleanup: %s", p)
		}
	}
	d.Want = only("tm_rules")
	if _, rs, _ = d.Run(); rs[0].Status != Installed {
		t.Errorf("moved: after the cleanup %+v", rs[0])
	}
	if m, ok := Delivered(mods, "tm_rules"); !ok || m.Installing {
		t.Errorf("moved: the marker after a whole install %+v %v", m, ok)
	}

	// after the "installing" marker, before the move: no folder; the cleanup takes the marker
	mods = t.TempDir()
	crash(mods, "marked")
	noneOwn(t, mods, "marked")
	if err := Leftovers(mods); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(MarkerPath(mods, "tm_rules")); err == nil {
		t.Error("marked: the marker is left")
	}

	// a replaced version: the old one aside, or the new one in
	for _, step := range []string{"aside", "marked", "moved"} {
		mods = t.TempDir()
		dir, s := server(t, "tm_rules")
		if _, rs, _ := newDelivery(mods, &servedGetter{s: s}).Run(); rs[0].Status != Installed {
			t.Fatalf("%+v", rs)
		}
		p := filepath.Join(dir, "tm_rules", modc.FileName)
		b, _ := os.ReadFile(p)
		os.WriteFile(p, []byte(strings.Replace(string(b), `"kills": 20`, `"kills": 25`, 1)), 0o644)
		s2, _ := NewServed(dir, []Offer{{"tm_rules", versionOf(t, filepath.Join(dir, "tm_rules"))}}, DefaultLimits())
		g2 := &servedGetter{s: s2}
		crashAt = func(s string) bool { return s == step }
		_, rs, _ := newDelivery(mods, g2).Run()
		crashAt = nil
		if rs[0].Status == Installed {
			t.Fatalf("replace %s: %+v", step, rs[0])
		}
		noneOwn(t, mods, "replace "+step)
		if err := Leftovers(mods); err != nil {
			t.Fatal(err)
		}
		noneOwn(t, mods, "replace "+step+", cleaned")
		if _, err := os.Stat(filepath.Join(mods, IncomingDir)); err == nil {
			t.Errorf("replace %s: .incoming left", step)
		}
		if _, rs, _ = newDelivery(mods, g2).Run(); rs[0].Status != Installed && rs[0].Status != Present {
			t.Errorf("replace %s: after the cleanup %+v", step, rs[0])
		}
		if m, ok := Delivered(mods, "tm_rules"); !ok || m.Version != s2.Entries()[0].Version {
			t.Errorf("replace %s: %+v %v", step, m, ok)
		}
	}
}

// TestLeftoversKeepsOwn (F2): an "installing" marker whose folder isn't the marker's package (the player's, made since
// the crash) leaves the folder alone; only the marker goes.
func TestLeftoversKeepsOwn(t *testing.T) {
	mods := modsFolder(t, "tm_rules")
	m := Marker{Server: testServer, ID: "tm_rules", Version: strings.Repeat("a", 64), Installing: true}
	m.Package[0] = 1
	if err := WriteMarker(mods, m, timeZero); err != nil {
		t.Fatal(err)
	}
	if got, ok := ReadMarker(mods, "tm_rules"); !ok || !got.Installing {
		t.Fatalf("read back %+v %v", got, ok)
	}
	if err := Leftovers(mods); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(mods, "tm_rules", modc.FileName)); err != nil {
		t.Error("the player's own folder was removed")
	}
	if _, err := os.Stat(MarkerPath(mods, "tm_rules")); err == nil {
		t.Error("the marker is left")
	}
}

// TestVerifierPanicInCheck (F3): a panic in modc.Check (the verifier's first step) is that mod's refusal with a plain
// reason, through the delivery too; never the end of Start-Client.
func TestVerifierPanicInCheck(t *testing.T) {
	defer func(old func(string) (*modc.Report, *modc.Mod)) { checkMod = old }(checkMod)
	checkMod = func(string) (*modc.Report, *modc.Mod) {
		var m map[string]int
		m["a bundled map's check"]++
		return nil, nil
	}
	v, done := BuildVerifier(Game{Game: func() (*modc.Game, error) { return nil, errors.New("no game here") }})
	defer done()
	_, s := server(t, "tm_rules")
	d := newDelivery(t.TempDir(), &servedGetter{s: s})
	d.Verify = v
	_, rs, err := d.Run()
	if err != nil || len(rs) != 1 || rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "the mod compiler failed on it") {
		t.Fatalf("%+v %v", rs, err)
	}
	t.Logf("%v", rs[0].Err)
}
