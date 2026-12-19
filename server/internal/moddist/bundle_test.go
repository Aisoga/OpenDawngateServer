package moddist

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/modc"
)

// TestBundleRoundTrip (R1): a mod folder with mod.json, a card and a bundled map and skin (tm_maps plus a card)
// bundles with mod.json first and the rest in byte order, unpacks to the same files, and its hash is the unpacked
// one's; the same folder bundles to the same bytes twice.
func TestBundleRoundTrip(t *testing.T) {
	mods := modsFolder(t, "tm_maps")
	dir := filepath.Join(mods, "tm_maps")
	os.WriteFile(filepath.Join(dir, modc.CardName), cardPNG(64, 64), 0o644)
	p, err := FolderPackage(dir, "tm_maps")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"mod.json", "card.png", "maps/TM_ModMap/map.json", "skins/kindra_tmmod/skin.json"}
	if got := p.Names(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("names %v, want %v", got, want)
	}
	if err := p.Check(DefaultLimits()); err != nil {
		t.Fatal(err)
	}
	var b, again bytes.Buffer
	p.WriteTo(&b)
	p.WriteTo(&again)
	if !bytes.Equal(b.Bytes(), again.Bytes()) || !bytes.HasPrefix(b.Bytes(), []byte("DGMD\x01")) {
		t.Fatalf("not deterministic or no head: %q", b.Bytes()[:8])
	}
	out := filepath.Join(t.TempDir(), "tm_maps")
	u, err := Unpack(bytes.NewReader(b.Bytes()), out, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	sum, size, _ := p.Hash()
	if u.SHA256 != sum || u.Size != size || size != p.Size() || int64(b.Len()) != size {
		t.Errorf("hash %x/%x, size %d/%d/%d", u.SHA256[:4], sum[:4], u.Size, size, b.Len())
	}
	for _, n := range want {
		x, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		y, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(n)))
		if err != nil || !bytes.Equal(x, y) {
			t.Errorf("%s differs after the round trip (%v)", n, err)
		}
	}
	if r, _ := modc.Check(out); r.Errors() != 0 {
		t.Errorf("the unpacked mod fails a check: %v", r.Findings)
	}
}

// TestCheckName (R7): the names a mod bundle may carry, and the ones refused: other files (code of any kind), paths
// that leave the folder, Windows device names, parts ending with a dot, too long or too deep, a bundled package's file
// its own format doesn't know, the skin delivery's marker.
func TestCheckName(t *testing.T) {
	ok := []string{"mod.json", "card.png", "maps/TM_ModMap/map.json", "maps/TM_ModMap/ground/tile_0_0.png",
		"skins/kindra_tmmod/skin.json", "skins/kindra_tmmod/card.png", "skins/kindra_tmmod/parts/a.glb"}
	for _, n := range ok {
		if err := CheckName(n); err != nil {
			t.Errorf("%q refused: %v", n, err)
		}
	}
	bad := []string{"", "x.json", "mod.lua", "run.exe", "maps/X/run.exe", "skins/kindra_tmmod/x.dll", "scripts/a.lua",
		"maps", "maps/X", "maps/../mod.json", "../mod.json", "/mod.json", "C:/mod.json", `maps\X\map.json`,
		"maps/X/../../x.png", "./mod.json", "maps/a b/map.json", "maps/X./map.json", "maps/CON/map.json",
		"skins/nul/skin.json", "skins/kindra_tmmod/delivered.txt", "skins/Kindra/skin.json", "maps/X/map.json.",
		"maps/" + strings.Repeat("A", 65) + "/map.json", "maps/X/a/b/c/d/e.png", strings.Repeat("a", MaxNameLen+1),
		"card.png/x", "mod.json/x", "maps/X/map.json:stream"}
	for _, n := range bad {
		if err := CheckName(n); err == nil {
			t.Errorf("%q passed", n)
		}
	}
}

// TestUnpackRefuses (R7): each bound of a mod bundle refused before the bytes it governs are written, with ErrBundle,
// and nothing written outside the new folder: the head, the format, the file count, mod.json first and once, a name,
// two names alike, mod.json over 1 MB, the card over 512 KB, not a PNG or over 1024 a side, a map's PNG over its side,
// a skin's .glb without its head, the whole over the limit, bytes after the last file. A cut bundle is an error, not a
// refusal.
func TestUnpackRefuses(t *testing.T) {
	js := [2]string{"mod.json", `{"format": 1, "id": "tm_x", "title": "X"}`}
	small := DefaultLimits()
	small.Total = 1 << 20
	cases := []struct {
		what string
		b    []byte
		lim  *pkgdist.Limits
		want string
	}{
		{"another magic", fakeBundle("DGSK", 1, js), nil, "not a mod package"},
		{"another format", fakeBundle(Magic, 2, js), nil, "format 2"},
		{"no files", fakeBundle(Magic, 1), nil, "0 files"},
		{"mod.json not first", fakeBundle(Magic, 1, [2]string{"card.png", pngHeadOf(64, 64)}, js), nil, "must come first"},
		{"mod.json twice", fakeBundle(Magic, 1, js, js), nil, "must come first"},
		{"a path out", fakeBundle(Magic, 1, js, [2]string{"maps/../../evil.png", pngHeadOf(8, 8)}), nil, "not a clean path"},
		{"code", fakeBundle(Magic, 1, js, [2]string{"mod.lua", "os.execute()"}), nil, "no other file travels"},
		{"a device", fakeBundle(Magic, 1, js, [2]string{"maps/X/CON.png", pngHeadOf(8, 8)}), nil, "device"},
		{"alike", fakeBundle(Magic, 1, js, [2]string{"maps/X/a.png", pngHeadOf(8, 8)}, [2]string{"maps/X/A.png", pngHeadOf(8, 8)}), nil, "twice"},
		{"mod.json over 1 MB", fakeBundle(Magic, 1, [2]string{"mod.json", strings.Repeat(" ", modc.MaxJSONBytes+1)}), nil, "mod.json: 1048577 bytes, at most 1048576"},
		{"card over 512 KB", fakeBundle(Magic, 1, js, [2]string{"card.png", pngHeadOf(64, 64) + strings.Repeat("x", modc.MaxCardBytes)}), nil, "card.png:"},
		{"card not a PNG", fakeBundle(Magic, 1, js, [2]string{"card.png", "GIF89a" + strings.Repeat("x", 40)}), nil, "card.png: not a PNG"},
		{"card too wide", fakeBundle(Magic, 1, js, [2]string{"card.png", pngHeadOf(2000, 64)}), nil, "each side 1 to 1024"},
		{"map picture too wide", fakeBundle(Magic, 1, js, [2]string{"maps/X/a.png", pngHeadOf(5000, 8)}), nil, "each side 1 to 4096"},
		{"a glb without its head", fakeBundle(Magic, 1, js, [2]string{"skins/kindra_x/parts/a.glb", "notglTF!" + strings.Repeat("x", 16)}), nil, "not the file kind"},
		{"the whole", fakeBundle(Magic, 1, js, [2]string{"maps/X/a.png", pngHeadOf(8, 8) + strings.Repeat("x", 1<<20)}), &small, "more than"},
		{"after the last file", append(fakeBundle(Magic, 1, js), 'x'), nil, "bytes after the last file"},
	}
	many := [][2]string{js}
	for i := 0; i < MaxFiles; i++ {
		many = append(many, [2]string{"maps/X/p" + strings.Repeat("0", 4-len(itoa(i))) + itoa(i) + ".png", pngHeadOf(8, 8)})
	}
	cases = append(cases, struct {
		what string
		b    []byte
		lim  *pkgdist.Limits
		want string
	}{"too many files", fakeBundle(Magic, 1, many...), nil, "1025 files, at most 1024"})
	for _, c := range cases {
		root := t.TempDir()
		dir := filepath.Join(root, "tm_x")
		lim := DefaultLimits()
		if c.lim != nil {
			lim = *c.lim
		}
		_, err := Unpack(bytes.NewReader(c.b), dir, lim)
		if !errors.Is(err, ErrBundle) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v (want %q)", c.what, err, c.want)
		}
		onlyUnder(t, root, dir)
	}
	full := fakeBundle(Magic, 1, js, [2]string{"card.png", pngHeadOf(64, 64)})
	if _, err := Unpack(bytes.NewReader(full[:len(full)-3]), filepath.Join(t.TempDir(), "tm_x"), DefaultLimits()); err == nil ||
		errors.Is(err, ErrBundle) || !strings.Contains(err.Error(), "ends early") {
		t.Errorf("a cut bundle: %v", err)
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for ; i > 0; i /= 10 {
		b = append([]byte{byte('0' + i%10)}, b...)
	}
	return string(b)
}

// TestUnpackedRefusedByTheCompiler (R7): what passes the bundle's bounds is judged by the mod compiler before it is
// kept (the verifier runs modc.Check first): a mod.json that isn't strict, a card that only starts like a PNG or is
// too small, a bundled map or skin folder its own compiler refuses (maps.check, mod.skins), a folder named otherwise
// than the id.
func TestUnpackedRefusedByTheCompiler(t *testing.T) {
	good := `{"format": 1, "id": "tm_x", "title": "X"}`
	cases := []struct {
		what  string
		files [][2]string
		rule  string
	}{
		{"not strict", [][2]string{{"mod.json", `{"format": 1, "id": "tm_x", "title": "X", "run": "calc.exe"}`}}, modc.RuleJSON},
		{"two values", [][2]string{{"mod.json", good + good}}, modc.RuleJSON},
		{"a card that only starts like a PNG", [][2]string{{"mod.json", good}, {"card.png", pngHeadOf(64, 64)}}, modc.RuleCard},
		{"a small card", [][2]string{{"mod.json", good}, {"card.png", string(cardPNG(8, 8))}}, modc.RuleCard},
		{"a bad bundled map", [][2]string{{"mod.json", `{"format": 1, "id": "tm_x", "title": "X", "maps": "own"}`},
			{"maps/TM_Bad/map.json", `{"format": 1}`}}, "maps.check"},
		{"a bad bundled skin", [][2]string{{"mod.json", good}, {"skins/kindra_bad/skin.json", `{"format": 9}`}}, "mod.skins"},
	}
	for _, c := range cases {
		dir := filepath.Join(t.TempDir(), "tm_x")
		if _, err := Unpack(bytes.NewReader(fakeBundle(Magic, 1, c.files...)), dir, DefaultLimits()); err != nil {
			t.Errorf("%s: the bundle itself: %v", c.what, err)
			continue
		}
		r, _ := modc.Check(dir)
		found := false
		for _, f := range r.Findings {
			found = found || (f.Severity == modc.Error && f.Rule == c.rule)
		}
		if !found {
			t.Errorf("%s: no %s error in %v", c.what, c.rule, r.Findings)
		}
		if _, err := fakeVersion(dir); err == nil {
			t.Errorf("%s: verified", c.what)
		}
	}
	wrong := filepath.Join(t.TempDir(), "tm_y")
	Unpack(bytes.NewReader(fakeBundle(Magic, 1, [2]string{"mod.json", good})), wrong, DefaultLimits())
	if r, _ := modc.Check(wrong); r.Errors() == 0 {
		t.Error("a mod unpacked under another id passed")
	}
}

// TestServedRefuses (R1, R7): the server hands out an offered mod with the host copy's version; not a delivered one
// (its marker), one without a version, one whose folder holds a file a bundle can't carry, one whose bundled skin has
// a whole texture, or one over the limits; each with a WARNING line.
func TestServedRefuses(t *testing.T) {
	mods := modsFolder(t, "tm_rules", "tm_ranks", "tm_maps")
	v := strings.Repeat("ab", 32)
	os.WriteFile(filepath.Join(mods, "tm_ranks", "notes.txt"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(mods, "tm_maps", "skins", "kindra_tmmod", "kindra_body_d.png"), cardPNG(8, 8), 0o644)
	s, notes := NewServed(mods, []Offer{{"tm_rules", v}, {"tm_ranks", v}, {"tm_maps", v}, {"tm_none", ""}}, DefaultLimits())
	if got := s.Entries(); len(got) != 1 || got[0].ID != "tm_rules" || got[0].Version != v {
		t.Fatalf("served %+v", got)
	}
	all := strings.Join(notes, "\n")
	for _, want := range []string{"mod delivery: hands out tm_rules (", "WARNING: mod delivery: tm_ranks isn't handed out: " +
		"file name \"notes.txt\"", "WARNING: mod delivery: tm_maps isn't handed out: its bundled skin kindra_tmmod has the " +
		"whole texture", "WARNING: mod delivery: tm_none isn't handed out: no build of it in the host copy"} {
		if !strings.Contains(all, want) {
			t.Errorf("no line %q in\n%s", want, all)
		}
	}
	if string(s.Manifest()) != FormatManifest(s.Entries()) {
		t.Errorf("the list %q", s.Manifest())
	}
	if _, _, ok := s.Package("tm_ranks"); ok {
		t.Error("a refused mod is handed out")
	}
	// a delivered mod (its marker names the folder's bundle) is not the operator's
	p, _ := FolderPackage(filepath.Join(mods, "tm_rules"), "tm_rules")
	sum, _, _ := p.Hash()
	WriteMarker(mods, Marker{Server: "elsewhere", ID: "tm_rules", Package: sum, Version: v}, timeZero)
	s, notes = NewServed(mods, []Offer{{"tm_rules", v}}, DefaultLimits())
	if len(s.Entries()) != 0 || !strings.Contains(strings.Join(notes, "\n"), "is a delivered mod") {
		t.Errorf("a delivered mod: %+v %q", s.Entries(), notes)
	}
	// over the limits
	lim := DefaultLimits()
	lim.Total = 10
	os.Remove(MarkerPath(mods, "tm_rules"))
	if s, notes = NewServed(mods, []Offer{{"tm_rules", v}}, lim); len(s.Entries()) != 0 || !strings.Contains(notes[0], "at most 10") {
		t.Errorf("over the limit: %q", notes)
	}
}
