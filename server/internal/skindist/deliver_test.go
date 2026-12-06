package skindist

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
)

// fakeVersion stands for the compiler's build without the game: the rules that need none (skinc.Load), then the
// SHA-256 of the package's bundle as its version.
func fakeVersion(dir string) (Checked, error) {
	p, fs := skinc.Load(dir)
	if f := firstError(fs); f != "" {
		return Checked{}, errors.New("the compiler refuses it: " + f)
	}
	pk := &Package{Name: p.Name, Files: p.Files}
	sum, _, err := pk.Hash()
	c := Checked{Version: hex.EncodeToString(sum[:]), Title: p.Spec.Title}
	for n := range p.Files {
		c.Files = append(c.Files, n)
	}
	return c, err
}

func versionOf(t *testing.T, dir string) string {
	t.Helper()
	c, err := fakeVersion(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c.Version
}

// servedGetter answers a Delivery's requests from a Served as the HTTP port does (status, size, body); tamper may
// change a package's bytes on the way, list replaces the list's text, and packages counts the package requests.
type servedGetter struct {
	s        *Served
	tamper   func([]byte) []byte
	list     *string
	noList   bool
	packages int
}

func (g *servedGetter) get(p string) (io.ReadCloser, int64, int, error) {
	body := func(b []byte, status int) (io.ReadCloser, int64, int, error) {
		return io.NopCloser(bytes.NewReader(b)), int64(len(b)), status, nil
	}
	if p == ManifestPath {
		switch {
		case g.noList:
			return body([]byte("404"), 404)
		case g.list != nil:
			return body([]byte(*g.list), 200)
		}
		return body(g.s.Manifest(), 200)
	}
	name, ok := strings.CutPrefix(p, PackagePrefix)
	if !ok {
		return body(nil, 404)
	}
	g.packages++
	size, write, ok := g.s.Package(name)
	if !ok {
		return body(nil, 404)
	}
	var b bytes.Buffer
	if err := write(&b); err != nil {
		return nil, 0, 0, err
	}
	out := b.Bytes()
	if g.tamper != nil {
		out = g.tamper(out)
	}
	rc, _, st, err := body(out, 200)
	return rc, size, st, err
}

// server is a skins folder with kindra_kit and kindra_fx, both in its record (fakeVersion's versions) and handed out
// without the game (neither has a whole texture).
func server(t *testing.T, names ...string) (dir string, rec skinset.Set, s *Served) {
	t.Helper()
	if len(names) == 0 {
		names = []string{"kindra_kit", "kindra_fx"}
	}
	dir = t.TempDir()
	for _, n := range names {
		copyDir(t, fixture("good/"+n), filepath.Join(dir, n))
		rec.Skins = append(rec.Skins, skinset.Skin{Name: n, Version: versionOf(t, filepath.Join(dir, n))})
	}
	s, notes := NewServed(dir, rec, nil, DefaultLimits())
	if len(notes) != 1 || !strings.Contains(notes[0], "skin delivery: hands out "+names[0]+" (") {
		t.Fatalf("the notes %q", notes)
	}
	return dir, rec, s
}

const testServer = "test (127.0.0.1:42128)"

var timeZero = time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)

func newDelivery(skinsDir string, g *servedGetter) *Delivery {
	return &Delivery{SkinsDir: skinsDir, Server: testServer, Limits: DefaultLimits(), Get: g.get, Verify: fakeVersion}
}

// noIncoming fails when the skins folder has an .incoming folder left.
func noIncoming(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, pkgdist.IncomingDir)); err == nil {
		t.Error(".incoming is left")
	}
}

// TestDeliver: both skins arrive with their markers, bundle to the server's bytes, and the folder's last server is
// the server with its list's order and versions; again: Present, no download.
func TestDeliver(t *testing.T) {
	srv, rec, s := server(t)
	if !strings.HasPrefix(string(s.Manifest()), "kindra_kit ") {
		t.Errorf("the list isn't in the record's order: %q", s.Manifest())
	}
	skins := t.TempDir()
	g := &servedGetter{s: s}
	list, rs, err := newDelivery(skins, g).Run()
	if err != nil || len(list) != 2 || len(rs) != 2 || rs[0].Status != Installed || rs[1].Status != Installed {
		t.Fatalf("%v %+v", err, rs)
	}
	if rs[0].Title != "Fixture Kindra" {
		t.Errorf("the title %q", rs[0].Title)
	}
	for i, n := range []string{"kindra_kit", "kindra_fx"} {
		m, delivered, err := skinset.Delivered(filepath.Join(skins, n))
		if !delivered || err != nil || m.Server != testServer || m.Skin != n || m.Version != rec.Skins[i].Version ||
			m.Package != hex.EncodeToString(list[i].SHA256[:]) {
			t.Errorf("%s: marker %+v %v %v", n, m, delivered, err)
		}
		if !bytes.Equal(bundleOf(t, filepath.Join(skins, n)), bundleOf(t, filepath.Join(srv, n))) {
			t.Errorf("%s isn't the server's package", n)
		}
	}
	last, ok, err := skinset.ReadServer(skins)
	if !ok || err != nil || last.Server != testServer || !last.Equal(rec) {
		t.Errorf("last_server.txt: %+v %v %v", last, ok, err)
	}
	noIncoming(t, skins)
	sel, err := skinset.ForPlayer(skins) // the next start's set: both, in the server's order, with its versions
	if err != nil || len(sel.Dirs) != 2 || filepath.Base(sel.Dirs[0]) != "kindra_kit" || sel.Want["kindra_fx"] != rec.Skins[1].Version {
		t.Errorf("ForPlayer %+v %v", sel, err)
	}

	g.packages = 0
	_, rs, _ = newDelivery(skins, g).Run()
	if rs[0].Status != Present || rs[1].Status != Present || g.packages != 0 {
		t.Errorf("again: %+v, %d downloads", rs, g.packages)
	}
}

// TestDeliverHashMismatch: a changed byte on the way is refused (not the announced package); a cut package fails
// (tried again); nothing is left in the skins folder.
func TestDeliverHashMismatch(t *testing.T) {
	_, _, s := server(t, "kindra_kit")
	for _, c := range []struct {
		name   string
		tamper func([]byte) []byte
		st     Status
		why    string
	}{
		{"one byte", func(b []byte) []byte {
			b = append([]byte(nil), b...)
			b[len(b)-3] ^= 1
			return b
		}, Refused, "isn't the package the server announced"},
		{"cut short", func(b []byte) []byte { return b[:len(b)-10] }, Failed, "ends early"},
	} {
		skins := t.TempDir()
		_, rs, _ := newDelivery(skins, &servedGetter{s: s, tamper: c.tamper}).Run()
		if rs[0].Status != c.st || !strings.Contains(rs[0].Err.Error(), c.why) {
			t.Errorf("%s: %+v", c.name, rs[0])
		}
		if _, err := os.Stat(filepath.Join(skins, "kindra_kit")); err == nil {
			t.Errorf("%s: a folder was installed", c.name)
		}
		noIncoming(t, skins)
	}
}

// TestDeliverSizeCap: the client's bound refuses a package before any download; the server's leaves a package out
// with a warning; a server's record of more than MaxSkins skins hands out MaxSkins.
func TestDeliverSizeCap(t *testing.T) {
	_, _, s := server(t, "kindra_kit")
	g := &servedGetter{s: s}
	d := newDelivery(t.TempDir(), g)
	d.Limits.Total = 1024
	if _, rs, _ := d.Run(); rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "more than a skin package may be") ||
		g.packages != 0 {
		t.Errorf("the client's cap: %+v, %d downloads", rs[0], g.packages)
	}
	srv, rec, _ := server(t, "kindra_kit")
	lim := DefaultLimits()
	lim.Total = 1024
	s2, notes := NewServed(srv, rec, nil, lim)
	if len(s2.Entries()) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "WARNING: skin delivery: kindra_kit isn't handed out") {
		t.Errorf("the server's cap: %v %q", s2.Entries(), notes)
	}
	var big skinset.Set
	for i := 0; i <= MaxSkins; i++ {
		big.Skins = append(big.Skins, rec.Skins[0])
	}
	if _, notes := NewServed(srv, big, nil, DefaultLimits()); !strings.Contains(strings.Join(notes, "\n"), "at most 32 skins") {
		t.Errorf("33 skins: %q", notes)
	}
}

// TestDeliverBrokenPackage: what the compiler refuses (an effects.json naming another skin's effects, a .glb the
// reader refuses, a package of another skin's), a build that isn't the server's version, a file the compiler
// didn't read, a list that doesn't parse: nothing installed, the package remembered as refused.
func TestDeliverBrokenPackage(t *testing.T) {
	// kindra_fx's package served as kindra_other: its effects name kindra_fx_..., not the skin's own
	srv := t.TempDir()
	copyDir(t, fixture("good/kindra_fx"), filepath.Join(srv, "kindra_other"))
	rec := skinset.Set{Skins: []skinset.Skin{{Name: "kindra_other", Version: strings.Repeat("0", 64)}}}
	s, _ := NewServed(srv, rec, nil, DefaultLimits())
	if len(s.Entries()) != 0 {
		t.Fatal("the server hands out a package its compiler refuses")
	}
	forged := func(name string, files map[string][]byte) *Served {
		p := &Package{Name: name, Files: files}
		var b bytes.Buffer
		p.WriteTo(&b)
		sum := sha256.Sum256(b.Bytes())
		e := Entry{Name: name, Size: int64(b.Len()), SHA256: sum, Version: strings.Repeat("1", 64)}
		return &Served{list: []Entry{e}, byName: map[string][]byte{name: b.Bytes()}, text: []byte(FormatManifest([]Entry{e}))}
	}
	fx, _ := os.ReadFile(filepath.Join(fixture("good/kindra_fx"), "effects.json"))
	badFx, _ := os.ReadFile(filepath.Join(fixture("bad/effects.names/kindra_fxnames"), "effects.json"))
	for _, c := range []struct {
		name   string
		s      *Served
		verify Verifier
		why    string
	}{
		{"another skin's effects", forged("kindra_other", map[string][]byte{"effects.json": fx}), fakeVersion, "effects.names"},
		{"effects.json refused", forged("kindra_fxnames", map[string][]byte{"effects.json": badFx}), fakeVersion, "effects.names"},
		{"not strict JSON", forged("kindra_json", map[string][]byte{"skin.json": []byte(`{"Title": "x"}`)}), fakeVersion, "json.strict"},
		{"a hostile glb", forged("kindra_glb", map[string][]byte{"parts/piece.glb": []byte("glTF\x02\x00\x00\x00\xff\xff\xff\x7f")}), fakeVersion, "glb.format"},
		{"another version", forged("kindra_plain", map[string][]byte{}), fakeVersion, "builds to version"},
		{"a file not read", forged("kindra_plain", map[string][]byte{}), func(dir string) (Checked, error) {
			c, err := fakeVersion(dir)
			c.Files, c.Version = []string{"skin.json"}, strings.Repeat("1", 64)
			return c, err
		}, "aren't the ones the compiler read"},
	} {
		skins := t.TempDir()
		refused := map[[32]byte]bool{}
		d := newDelivery(skins, &servedGetter{s: c.s})
		d.Verify = c.verify
		d.Skip = func(sum [32]byte) bool { return refused[sum] }
		_, rs, err := d.Run()
		if err != nil || len(rs) != 1 || rs[0].Status != Refused || !errors.Is(rs[0].Err, ErrBundle) ||
			!strings.Contains(rs[0].Err.Error(), c.why) {
			t.Errorf("%s: %v %+v", c.name, err, rs)
			continue
		}
		if ents, _ := os.ReadDir(skins); len(ents) != 1 || ents[0].Name() != skinset.ServerFile {
			t.Errorf("%s: the skins folder holds %v", c.name, ents)
		}
		refused[rs[0].Package] = true
		if _, rs, _ := d.Run(); rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "refused before") {
			t.Errorf("%s again: %+v", c.name, rs[0])
		}
	}
	bad := "kindra_kit 12 xyz"
	d := newDelivery(t.TempDir(), &servedGetter{s: s, list: &bad})
	if list, rs, err := d.Run(); err == nil || len(list) != 0 || len(rs) != 0 {
		t.Errorf("a bad list: %v %v %v", list, rs, err)
	}
}

// TestDeliverReplace: the player's own package is never replaced (nor is a file in the way); a delivered one of
// another version is, its old files gone.
func TestDeliverReplace(t *testing.T) {
	_, _, s := server(t, "kindra_kit")
	skins := t.TempDir()
	own := copyDir(t, fixture("good/kindra_kit"), filepath.Join(skins, "kindra_kit"))
	os.WriteFile(filepath.Join(own, "skin.json"), []byte(`{"title": "Mine"}`), 0o644)
	_, rs, _ := newDelivery(skins, &servedGetter{s: s}).Run()
	if rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "your own kindra_kit") {
		t.Errorf("own: %+v", rs[0])
	}
	if b, _ := os.ReadFile(filepath.Join(own, "skin.json")); string(b) != `{"title": "Mine"}` {
		t.Error("the player's own package was changed")
	}
	// delivered in another version: replaced
	os.WriteFile(filepath.Join(own, skinset.MarkerFile), skinset.MarkerText(skinset.Marker{Server: "old", Skin: "kindra_kit",
		Version: strings.Repeat("2", 64)}, timeZero), 0o644)
	os.WriteFile(filepath.Join(own, "extra.png"), []byte("stale"), 0o644)
	_, rs, _ = newDelivery(skins, &servedGetter{s: s}).Run()
	if rs[0].Status != Installed {
		t.Fatalf("replace: %+v", rs[0])
	}
	if _, err := os.Stat(filepath.Join(own, "extra.png")); err == nil {
		t.Error("the old version's file is left")
	}
	if m, _, _ := skinset.Delivered(own); m.Server != testServer {
		t.Errorf("the marker %+v", m)
	}
	noIncoming(t, skins)
	// a file in the way
	skins2 := t.TempDir()
	os.WriteFile(filepath.Join(skins2, "kindra_kit"), []byte("x"), 0o644)
	if _, rs, _ := newDelivery(skins2, &servedGetter{s: s}).Run(); rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "in the way") {
		t.Errorf("in the way: %+v", rs[0])
	}
}

// TestDeliverCaps: the kept packages per server and in all (pkgdist.Room): a full folder refuses a new one; a
// player's own packages and the one being replaced don't count.
func TestDeliverCaps(t *testing.T) {
	_, _, s := server(t)
	skins := t.TempDir()
	d := newDelivery(skins, &servedGetter{s: s})
	d.Limits.ServerPackages = 1
	_, rs, _ := d.Run()
	if rs[0].Status != Installed || rs[1].Status != Refused || !strings.Contains(rs[1].Err.Error(), "the skins folder already has 1 skins") {
		t.Errorf("per server: %+v", rs)
	}
	skins2 := t.TempDir()
	other := copyDir(t, fixture("good/kindra_swap"), filepath.Join(skins2, "kindra_swap"))
	os.WriteFile(filepath.Join(other, skinset.MarkerFile), skinset.MarkerText(skinset.Marker{Server: "elsewhere",
		Skin: "kindra_swap", Version: strings.Repeat("3", 64)}, timeZero), 0o644)
	copyDir(t, fixture("good/kindra_swap"), filepath.Join(skins2, "kindra_mine")) // own: not counted
	d = newDelivery(skins2, &servedGetter{s: s})
	d.Limits.FolderPackages = 2
	_, rs, _ = d.Run()
	if rs[0].Status != Installed || rs[1].Status != Refused || !strings.Contains(rs[1].Err.Error(), "2 downloaded skins") {
		t.Errorf("in all: %+v", rs)
	}
}

// TestDeliverNotServed: a server without the list (off, or a release before it) and one that offers none leave the
// last server's record as it is; a skin the list names but the server doesn't send.
func TestDeliverNotServed(t *testing.T) {
	_, _, s := server(t, "kindra_kit")
	skins := t.TempDir()
	if _, _, err := newDelivery(skins, &servedGetter{s: s, noList: true}).Run(); !errors.Is(err, ErrNoDelivery) {
		t.Errorf("no list: %v", err)
	}
	empty := ""
	if list, rs, err := newDelivery(skins, &servedGetter{s: s, list: &empty}).Run(); err != nil || len(list)+len(rs) != 0 {
		t.Errorf("an empty list: %v %v %v", list, rs, err)
	}
	if _, ok, _ := skinset.ReadServer(skins); ok {
		t.Error("a server without skins wrote last_server.txt")
	}
	gone := strings.Replace(string(s.Manifest()), "kindra_kit", "kindra_gone", 1)
	_, rs, _ := newDelivery(skins, &servedGetter{s: s, list: &gone}).Run()
	if rs[0].Status != Refused || !strings.Contains(rs[0].Err.Error(), "no longer hands out kindra_gone") {
		t.Errorf("not sent: %+v", rs[0])
	}
}

// TestLeftovers: an interrupted delivery's .incoming goes; nothing else.
func TestLeftovers(t *testing.T) {
	skins := t.TempDir()
	os.MkdirAll(filepath.Join(skins, pkgdist.IncomingDir, "kindra_kit-1234", "kindra_kit"), 0o755)
	os.MkdirAll(filepath.Join(skins, "kindra_mine"), 0o755)
	if err := Leftovers(skins); err != nil {
		t.Fatal(err)
	}
	if ents, _ := os.ReadDir(skins); len(ents) != 1 || ents[0].Name() != "kindra_mine" {
		t.Errorf("left %v", ents)
	}
}
