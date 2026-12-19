package moddist

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
)

const testServer = "test (127.0.0.1:42128)"

var timeZero = time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)

// server is a mods folder with the named fixtures, each offered with fakeVersion's version.
func server(t *testing.T, ids ...string) (string, *Served) {
	t.Helper()
	dir := modsFolder(t, ids...)
	var offer []Offer
	for _, id := range ids {
		offer = append(offer, Offer{ID: id, Version: versionOf(t, filepath.Join(dir, id))})
	}
	s, notes := NewServed(dir, offer, DefaultLimits())
	if len(s.Entries()) != len(ids) {
		t.Fatalf("served %+v: %q", s.Entries(), notes)
	}
	return dir, s
}

func newDelivery(modsDir string, g *servedGetter) *Delivery {
	return &Delivery{ModsDir: modsDir, Server: testServer, Limits: DefaultLimits(), Get: g.get, Verify: fakeVersion,
		Now: func() time.Time { return timeZero }}
}

// TestDeliver (R2): both mods arrive, each with its marker outside its folder (.delivered), the folder bundling to
// the server's bytes; the last server's list is recorded; again: Present, no download; nothing is written outside the
// mods' own folders and .delivered; .incoming is gone.
func TestDeliver(t *testing.T) {
	_, s := server(t, "tm_rules", "tm_ranks")
	g := &servedGetter{s: s}
	mods := t.TempDir()
	list, rs, err := newDelivery(mods, g).Run()
	if err != nil || len(list) != 2 || len(rs) != 2 {
		t.Fatalf("%v %v %v", list, rs, err)
	}
	for i, r := range rs {
		if r.Status != Installed || r.Err != nil || r.Title == "" || len(r.Lines) == 0 {
			t.Errorf("%s: %+v", r.ID, r)
		}
		m, ok := Delivered(mods, r.ID)
		if !ok || m.Version != list[i].Version || m.Package != list[i].SHA256 || m.Server != testServer {
			t.Errorf("%s's marker %+v %v", r.ID, m, ok)
		}
	}
	last, ok := ReadServer(mods)
	if !ok || last.Server != testServer || len(last.Mods) != 2 || last.Mods[0].ID != "tm_rules" {
		t.Errorf("last server %+v %v", last, ok)
	}
	onlyUnder(t, mods, filepath.Join(mods, "tm_rules"), filepath.Join(mods, "tm_ranks"), filepath.Join(mods, MarkerDir))
	g.packages = 0
	_, rs, _ = newDelivery(mods, g).Run()
	if g.packages != 0 || rs[0].Status != Present || rs[1].Status != Present {
		t.Errorf("again: %d downloads, %+v", g.packages, rs)
	}
	// the launcher's switch: a mod not wanted is neither fetched nor in the results, the record names it all the same
	d := newDelivery(t.TempDir(), g)
	d.Want = func(id string) bool { return id == "tm_ranks" }
	_, rs, _ = d.Run()
	if len(rs) != 1 || rs[0].ID != "tm_ranks" {
		t.Errorf("want: %+v", rs)
	}
	if last, _ := ReadServer(d.ModsDir); len(last.Mods) != 2 {
		t.Errorf("want: the record %+v", last)
	}
	if _, err := os.Stat(filepath.Join(d.ModsDir, "tm_rules")); err == nil {
		t.Error("a switched-off mod was fetched")
	}
}

// TestDeliverOwnNeverReplaced (R2): a folder of the player's own (no marker), and a delivered one the player changed
// since (its files no longer the marker's bundle), are never replaced: refused with a line that says so.
func TestDeliverOwnNeverReplaced(t *testing.T) {
	_, s := server(t, "tm_rules")
	g := &servedGetter{s: s}
	mods := modsFolder(t, "tm_rules")
	own := filepath.Join(mods, "tm_rules", modc.FileName)
	b, _ := os.ReadFile(own)
	changed := strings.Replace(string(b), "Test Rules", "My Rules", 1)
	os.WriteFile(own, []byte(changed), 0o644)
	_, rs, _ := newDelivery(mods, g).Run()
	if rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "never replaces a mod you made") {
		t.Errorf("own: %+v", rs[0])
	}
	if got, _ := os.ReadFile(own); string(got) != changed {
		t.Error("the player's own mod was changed")
	}
	// delivered, then changed by the player: their own from then on
	mods2 := t.TempDir()
	newDelivery(mods2, g).Run()
	p := filepath.Join(mods2, "tm_rules", modc.FileName)
	os.WriteFile(p, []byte(changed), 0o644)
	_, rs, _ = newDelivery(mods2, g).Run()
	if rs[0].Status != Refused {
		t.Errorf("changed after delivery: %+v", rs[0])
	}
	if got, _ := os.ReadFile(p); string(got) != changed {
		t.Error("a changed delivered mod was replaced")
	}
}

// TestDeliverRefuses (R2, R7): a changed byte on the way (the list's SHA-256), a build that gives another version than
// the server's, a mod the compiler refuses, a bundle over the limit, a server without mods; nothing is kept and a
// refused bundle isn't fetched again in this run.
func TestDeliverRefuses(t *testing.T) {
	_, s := server(t, "tm_rules")
	tampered := &servedGetter{s: s, tamper: func(b []byte) []byte {
		c := append([]byte(nil), b...)
		c[len(c)-2] ^= 1
		return c
	}}
	mods := t.TempDir()
	_, rs, _ := newDelivery(mods, tampered).Run()
	if rs[0].Status != Refused || !errors.Is(rs[0].Err, ErrBundle) || !strings.Contains(rs[0].Err.Error(), "isn't the package the server announced") {
		t.Errorf("a changed byte: %+v", rs[0])
	}
	if _, err := os.Stat(filepath.Join(mods, "tm_rules")); err == nil {
		t.Error("a changed bundle was kept")
	}
	if _, err := os.Stat(filepath.Join(mods, IncomingDir)); err == nil {
		t.Error(".incoming is left")
	}
	// another version: the server's list names a version the build doesn't give
	other := strings.Replace(string(s.Manifest()), s.Entries()[0].Version, strings.Repeat("0", 64), 1)
	g := &servedGetter{s: s, list: &other}
	_, rs, _ = newDelivery(mods, g).Run()
	if rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "not the server's 0000000000000000") {
		t.Errorf("another version: %+v", rs[0])
	}
	// the compiler refuses it
	d := newDelivery(mods, &servedGetter{s: s})
	d.Verify = func(string) (Checked, error) { return Checked{}, errors.New("shapers.unknown") }
	refused := map[[32]byte]bool{}
	d.Skip = func(sum [32]byte) bool { return refused[sum] }
	_, rs, _ = d.Run()
	if rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "shapers.unknown") {
		t.Errorf("compiler: %+v", rs[0])
	}
	refused[rs[0].Package] = true
	if _, rs, _ = d.Run(); !strings.Contains(rs[0].Err.Error(), "refused before") {
		t.Errorf("again: %+v", rs[0])
	}
	// over the limit
	d = newDelivery(mods, &servedGetter{s: s})
	d.Limits.Total = 10
	if _, rs, _ = d.Run(); rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "more than a mod may be") {
		t.Errorf("limit: %+v", rs[0])
	}
	// a server without the list
	if _, _, err := newDelivery(mods, &servedGetter{s: s, noList: true}).Run(); !errors.Is(err, ErrNoDelivery) {
		t.Errorf("no list: %v", err)
	}
	onlyUnder(t, mods, filepath.Join(mods, MarkerDir))
}

// TestDeliverReplace (R2): a delivered mod in another version is replaced by the server's, its marker rewritten; the
// room a server's mods may take is kept (pkgdist.Room).
func TestDeliverReplace(t *testing.T) {
	dir, s := server(t, "tm_rules")
	mods := t.TempDir()
	newDelivery(mods, &servedGetter{s: s}).Run()
	p := filepath.Join(dir, "tm_rules", modc.FileName)
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.Replace(string(b), `"kills": 20`, `"kills": 25`, 1)), 0o644)
	s2, _ := NewServed(dir, []Offer{{"tm_rules", versionOf(t, filepath.Join(dir, "tm_rules"))}}, DefaultLimits())
	_, rs, _ := newDelivery(mods, &servedGetter{s: s2}).Run()
	if rs[0].Status != Installed {
		t.Fatalf("%+v", rs[0])
	}
	if m, ok := Delivered(mods, "tm_rules"); !ok || m.Version != s2.Entries()[0].Version {
		t.Errorf("marker %+v", m)
	}
	got, _ := os.ReadFile(filepath.Join(mods, "tm_rules", modc.FileName))
	if !strings.Contains(string(got), `"kills": 25`) {
		t.Error("not replaced")
	}
	d := newDelivery(t.TempDir(), &servedGetter{s: s2}) // s streams the folder as it is now: not its announced bundle
	d.Limits.ServerPackages = 1
	if _, rs, _ := d.Run(); rs[0].Status != Installed {
		t.Fatalf("room's first: %+v", rs[0])
	}
	_, rs, _ = (&Delivery{ModsDir: d.ModsDir, Server: testServer, Limits: d.Limits, Get: (&servedGetter{s: mustServe(t, "tm_ranks")}).get,
		Verify: fakeVersion}).Run()
	if rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "as many as one server may leave there") {
		t.Errorf("room: %+v", rs[0])
	}
}

func mustServe(t *testing.T, ids ...string) *Served {
	_, s := server(t, ids...)
	return s
}

// TestBuildVerifier (R2): the real verifier on a made-up game copy (modctest; modc.OpenCopy as the game): tm_rules
// builds to the version modc.BuildMod gives there, a mod naming a shaper the copy lacks is refused with the build's
// rule, and the game is opened once.
func TestBuildVerifier(t *testing.T) {
	copyDir := t.TempDir()
	if err := modctest.Write(copyDir); err != nil {
		t.Fatal(err)
	}
	opened := 0
	v, done := BuildVerifier(Game{Game: func() (*modc.Game, error) { opened++; return modc.OpenCopy(copyDir, nil) },
		Scripts: func() (*modc.GameScripts, error) { return modc.OpenGameScripts(copyDir) }})
	defer done()
	mods := modsFolder(t, "tm_rules", "tm_ranks")
	g, _ := modc.OpenCopy(copyDir, nil)
	defer g.Close()
	for _, id := range []string{"tm_rules", "tm_ranks"} {
		c, err := v(filepath.Join(mods, id))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		_, m := modc.Check(filepath.Join(mods, id))
		gs, _ := modc.OpenGameScripts(copyDir)
		b, _, err := modc.BuildMod(m, g, gs)
		if err != nil || c.Version != b.Version || c.Title != m.Title || len(c.Lines) == 0 {
			t.Errorf("%s: %+v, BuildMod %v %v", id, c, b.Version, err)
		}
	}
	bad := filepath.Join(t.TempDir(), "tm_bad")
	os.MkdirAll(bad, 0o755)
	os.WriteFile(filepath.Join(bad, modc.FileName), []byte(`{"format": 1, "id": "tm_bad", "title": "Bad", "shapers": {"edits": [{"shapers": ["nobody"], "member": "basePower", "set": 1}]}}`), 0o644)
	if _, err := v(bad); err == nil || !strings.Contains(err.Error(), modc.RuleShapersUnknown) {
		t.Errorf("a shaper the copy lacks: %v", err)
	}
	if opened != 1 {
		t.Errorf("the game was opened %d times", opened)
	}
}

// TestNoPanic: a panic in the compiler on a delivered mod is that mod's refusal.
func TestNoPanic(t *testing.T) {
	_, err := noPanic(func() (Checked, error) {
		var m map[string]int
		m["x"]++
		return Checked{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "the mod compiler failed on it") {
		t.Fatalf("%v", err)
	}
}

// TestMarkerAndServerRecord: the marker and the last server's list read back; a broken or foreign marker makes the
// folder the player's own.
func TestMarkerAndServerRecord(t *testing.T) {
	mods := t.TempDir()
	m := Marker{Server: "srv (1.2.3.4:42128)", ID: "tm_rules", Version: strings.Repeat("a", 64)}
	m.Package[0] = 7
	if err := WriteMarker(mods, m, timeZero); err != nil {
		t.Fatal(err)
	}
	if got, ok := ReadMarker(mods, "tm_rules"); !ok || got != m {
		t.Errorf("read back %+v %v", got, ok)
	}
	if _, ok := ReadMarker(mods, "tm_ranks"); ok {
		t.Error("a marker of another mod")
	}
	os.WriteFile(MarkerPath(mods, "tm_rules"), []byte("format 1\nserver x\nmod tm_rules\nversion zz\n"), 0o644)
	if _, ok := ReadMarker(mods, "tm_rules"); ok {
		t.Error("a broken marker read")
	}
	if err := WriteServer(mods, LastServer{Server: "srv", Mods: []Entry{{ID: "tm_rules", Version: m.Version}}}); err != nil {
		t.Fatal(err)
	}
	if s, ok := ReadServer(mods); !ok || s.Server != "srv" || len(s.Mods) != 1 || s.Mods[0].ID != "tm_rules" {
		t.Errorf("server %+v %v", s, ok)
	}
	if err := WriteServer(mods, LastServer{Server: "a\nb"}); err == nil {
		t.Error("a server name of two lines")
	}
}
