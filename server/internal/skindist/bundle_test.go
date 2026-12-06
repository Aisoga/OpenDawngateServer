package skindist

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinc"
)

// fixture is a skin package of server/testdata/skins (good/<name> or bad/<rule>/<name>).
func fixture(rel string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "skins", filepath.FromSlash(rel))
}

// copyDir copies a folder into dst (made).
func copyDir(t *testing.T, src, dst string) string {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func bundleOf(t *testing.T, dir string) []byte {
	t.Helper()
	p, ok := FolderPackage(dir)
	if !ok {
		t.Fatalf("%s fails a rule", dir)
	}
	var b bytes.Buffer
	if _, err := p.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestBundleRoundTrip: kindra_kit as a bundle (the format's bytes: "DGSK", 1, the count, the files in byte order of
// their names), unpacked into a new folder: the same files, hash and size; it bundles to the same bytes again. An
// empty package is a bundle of no file.
func TestBundleRoundTrip(t *testing.T) {
	src := fixture("good/kindra_kit")
	b := bundleOf(t, src)
	names := []string{"card.png", "paint/knife.json", "paint/stripes.png", "parts/parts.json", "parts/tag.json",
		"parts/tag_d.png", "parts/tag_s.png", "skin.json"}
	want := []byte("DGSK\x01")
	want = binary.BigEndian.AppendUint16(want, uint16(len(names)))
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join(src, filepath.FromSlash(n)))
		if err != nil {
			t.Fatal(err)
		}
		want = binary.BigEndian.AppendUint16(want, uint16(len(n)))
		want = append(want, n...)
		want = binary.BigEndian.AppendUint32(want, uint32(len(data)))
		want = append(want, data...)
	}
	if !bytes.Equal(b, want) {
		t.Fatalf("the bundle's bytes (%d) aren't the format's (%d)", len(b), len(want))
	}
	p, _ := FolderPackage(src)
	sum, n, err := p.Hash()
	if err != nil || sum != sha256.Sum256(b) || n != int64(len(b)) || p.Size() != n {
		t.Fatalf("Hash %x %d %v, Size %d", sum[:4], n, err, p.Size())
	}
	dir := filepath.Join(t.TempDir(), "kindra_kit")
	u, err := Unpack(bytes.NewReader(b), dir, DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(u.Files, ",") != strings.Join(names, ",") || u.SHA256 != sum || u.Size != n {
		t.Errorf("unpacked %+v", u)
	}
	if again := bundleOf(t, dir); !bytes.Equal(again, b) {
		t.Error("the unpacked package bundles to other bytes")
	}
	empty := &Package{Name: "kindra_plain", Files: map[string][]byte{}}
	var eb bytes.Buffer
	empty.WriteTo(&eb)
	if eb.String() != "DGSK\x01\x00\x00" {
		t.Errorf("the empty bundle %q", eb.String())
	}
	if u, err := Unpack(bytes.NewReader(eb.Bytes()), filepath.Join(t.TempDir(), "kindra_plain"), DefaultLimits()); err != nil ||
		len(u.Files) != 0 {
		t.Errorf("the empty bundle: %+v %v", u, err)
	}
}

// fakeBundle writes a bundle of the given files as the format says, without any check (the attacker's side).
func fakeBundle(magic string, version byte, files ...[2]string) []byte {
	b := []byte(magic)
	b = append(b, version)
	b = binary.BigEndian.AppendUint16(b, uint16(len(files)))
	for _, f := range files {
		b = binary.BigEndian.AppendUint16(b, uint16(len(f[0])))
		b = append(b, f[0]...)
		b = binary.BigEndian.AppendUint32(b, uint32(len(f[1])))
		b = append(b, f[1]...)
	}
	return b
}

// pngHeadOf is a PNG's first 24 bytes for a w x h picture (enough for Unpack's check) plus some bytes.
func pngHeadOf(w, h uint32) string {
	b := append([]byte(nil), pkgdist.PNGSignature...)
	b = append(b, 0, 0, 0, 13)
	b = append(b, "IHDR"...)
	b = binary.BigEndian.AppendUint32(b, w)
	b = binary.BigEndian.AppendUint32(b, h)
	return string(append(b, "rest of the picture"...))
}

// TestUnpackRefuses: every refusal of the map delivery's Unpack test, in the skin format, and the skins' own (the
// kinds and folders a package may not hold, the marker, a map bundle): each refused with ErrBundle, nothing written
// outside the folder; a cut package is an error, not a refusal.
func TestUnpackRefuses(t *testing.T) {
	js := [2]string{"skin.json", `{"format": 1}`}
	okPNG := pngHeadOf(16, 16)
	lim := DefaultLimits()
	small := lim
	small.JSON, small.File, small.Total, small.Files = 64, 100, 300, 3
	many := []([2]string){js}
	for i := 0; i < 64; i++ {
		many = append(many, [2]string{"t" + hex.EncodeToString([]byte{byte(i)}) + ".png", okPNG})
	}
	cases := []struct {
		name string
		b    []byte
		lim  pkgdist.Limits
		why  string
	}{
		{"magic", fakeBundle("PK\x03\x04", 1, js), lim, "not a skin package"},
		{"a map bundle", fakeBundle("DGMP", 1, [2]string{"map.json", "{}"}), lim, "not a skin package"},
		{"version", fakeBundle(Magic, 2, js), lim, "format 2"},
		{"too many files", fakeBundle(Magic, 1, many...), lim, "65 files"},
		{"parent", fakeBundle(Magic, 1, js, [2]string{"../evil.png", okPNG}), lim, "ending with a dot"},
		{"deep parent", fakeBundle(Magic, 1, js, [2]string{"paint/../../evil.png", okPNG}), lim, "ending with a dot"},
		{"backslash", fakeBundle(Magic, 1, js, [2]string{`paint\..\..\evil.png`, okPNG}), lim, "files.name"},
		{"absolute", fakeBundle(Magic, 1, js, [2]string{"/evil.png", okPNG}), lim, "files.name"},
		{"drive", fakeBundle(Magic, 1, js, [2]string{"C:/evil.png", okPNG}), lim, "files.name"},
		{"device", fakeBundle(Magic, 1, js, [2]string{"paint/CON.png", okPNG}), lim, "device"},
		{"device com", fakeBundle(Magic, 1, js, [2]string{"com1.png", okPNG}), lim, "device"},
		{"dot file", fakeBundle(Magic, 1, js, [2]string{".hidden.png", okPNG}), lim, "files.name"},
		{"trailing dot", fakeBundle(Magic, 1, js, [2]string{"paint./a.png", okPNG}), lim, "ending with a dot"},
		{"too deep", fakeBundle(Magic, 1, js, [2]string{"paint/b/c.png", okPNG}), lim, "files.unknown"},
		{"an exe", fakeBundle(Magic, 1, js, [2]string{"run.exe", okPNG}), lim, "files.unknown"},
		{"a dll in paint", fakeBundle(Magic, 1, js, [2]string{"paint/x.dll", okPNG}), lim, "files.unknown"},
		{"a glb that isn't one", fakeBundle(Magic, 1, js, [2]string{"parts/piece.glb", okPNG}), lim, "not the file kind"},
		{"a cut glb", fakeBundle(Magic, 1, js, [2]string{"parts/piece.glb", "glTF"}), lim, "too short"},
		{"json in effects", fakeBundle(Magic, 1, js, [2]string{"effects/fire.json", "{}"}), lim, "files.unknown"},
		{"another folder", fakeBundle(Magic, 1, js, [2]string{"other/a.png", okPNG}), lim, "files.unknown"},
		{"another json", fakeBundle(Magic, 1, js, [2]string{"layout.json", "{}"}), lim, "files.unknown"},
		{"the marker", fakeBundle(Magic, 1, js, [2]string{"delivered.txt", "format 1"}), lim, "marker"},
		{"a long name", fakeBundle(Magic, 1, [2]string{strings.Repeat("a", 61) + ".png", okPNG}), lim, "files.name"},
		{"twice ignoring case", fakeBundle(Magic, 1, js, [2]string{"a.png", okPNG}, [2]string{"A.png", okPNG}), lim, "twice"},
		{"skin.json twice", fakeBundle(Magic, 1, js, js), lim, "twice"},
		{"json too big", fakeBundle(Magic, 1, [2]string{"skin.json", strings.Repeat(" ", 65)}), small, "skin.json: 65 bytes"},
		{"png too big", fakeBundle(Magic, 1, js, [2]string{"a.png", okPNG + strings.Repeat("x", 100)}), small, "at most 100"},
		{"total", fakeBundle(Magic, 1, js, [2]string{"a.png", okPNG}, [2]string{"b.png", okPNG + strings.Repeat("x", 50)},
			[2]string{"c.png", okPNG}), pkgdist.Limits{Files: 4, JSON: 64, File: 100, Total: 200, Side: 4096}, "more than 200 bytes"},
		{"not a png", fakeBundle(Magic, 1, js, [2]string{"a.png", "MZ" + strings.Repeat("\x00", 40)}), lim, "not a PNG"},
		{"png too short", fakeBundle(Magic, 1, js, [2]string{"a.png", "\x89PNG"}), lim, "not a PNG"},
		{"png too wide", fakeBundle(Magic, 1, js, [2]string{"a.png", pngHeadOf(4097, 16)}), lim, "4097 x 16"},
		{"png empty", fakeBundle(Magic, 1, js, [2]string{"a.png", pngHeadOf(0, 16)}), lim, "0 x 16"},
		{"bytes after", append(fakeBundle(Magic, 1, js), "more"...), lim, "bytes after the last file"},
	}
	for _, c := range cases {
		root := t.TempDir()
		dir := filepath.Join(root, "pkg")
		_, err := Unpack(bytes.NewReader(c.b), dir, c.lim)
		if !errors.Is(err, ErrBundle) || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s: %v, want ErrBundle with %q", c.name, err, c.why)
		}
		if ents, _ := os.ReadDir(root); len(ents) > 1 || (len(ents) == 1 && ents[0].Name() != "pkg") {
			t.Errorf("%s: wrote outside the folder: %v", c.name, ents)
		}
	}
	for _, cut := range []int{3, 9, 20} {
		b := fakeBundle(Magic, 1, js, [2]string{"a.png", okPNG})
		if _, err := Unpack(bytes.NewReader(b[:len(b)-cut]), filepath.Join(t.TempDir(), "pkg"), lim); err == nil ||
			errors.Is(err, ErrBundle) || !strings.Contains(err.Error(), "ends early") {
			t.Errorf("cut %d: %v", cut, err)
		}
	}
	if _, err := Unpack(bytes.NewReader(fakeBundle(Magic, 1, js)), t.TempDir(), lim); err == nil { // the folder exists
		t.Error("unpacked into an existing folder")
	}
}

// TestCheckName: names a skin package may have, and not.
func TestCheckName(t *testing.T) {
	for _, n := range []string{"skin.json", "effects.json", "card.png", "Shadow_Assassin_D.png", "knife.delta.png",
		"Shadow_Assassin_D.delta.png", "paint/knife.json", "paint/stripes.png", "parts/parts.json", "parts/tag_d.png", "effects/vfx_bubble.png",
		"console.png", "com10.png", "a-b_c.d.png"} {
		if err := CheckName(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"", "map.json", "delivered.txt", "a b.png", "-a.png", "_a.png", "paint", "paint/",
		"paint/a.txt", "a.glb", "effects/a.json", "effects/sub/a.png", "paint/sub/a.png", "nul.png", "aux.tar.png",
		"lpt9.png", "a:b.png", "a.png.", strings.Repeat("a", 61) + ".png", "paint/" + strings.Repeat("a", 61) + ".json",
		// SKINSEC: the format's own names and extensions in lower case only
		"diffuse.PNG", "Skin.json", "EFFECTS.json", "Card.png", "Paint/x.png", "parts/A.GLB", "Effects/a.png", "a.Delta.png"} {
		if CheckName(n) == nil {
			t.Errorf("%q passed", n)
		}
	}
}

// TestCheckNameIsTheCompilers: the bundle's name rule is skinc's own (skinc.CheckFile, which Load applies): for each
// path, CheckName accepts it exactly when skinc.Load reads a folder holding that file without a files.* finding,
// but for the marker, which skinc skips rather than refuses (the disk's other two rules, a part ending with a dot and
// a device name, are the compiler's own since SKINSEC; the bundle keeps them for its own messages).
func TestCheckNameIsTheCompilers(t *testing.T) {
	png := []byte(pngHeadOf(1, 1))
	for _, n := range []string{"skin.json", "Skin.json", "effects.json", "card.png", "knife.delta.png", "diffuse.PNG",
		"paint/knife.json", "Paint/x.png", "parts/tag.json", "parts/a.glb", "effects/vfx_bubble.png", "effects/a.json",
		"other/a.png", "layout.json", "run.exe", "a.txt", "paint/a.txt", "_a.png", strings.Repeat("a", 61) + ".png",
		"aux.png", "a.png.", "delivered.txt", "Effects/a.png", "parts/a.GLB", "Card.png"} {
		dir := filepath.Join(t.TempDir(), "kindra_x")
		full := filepath.Join(dir, filepath.FromSlash(n))
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, png, 0o644)
		_, fs := skinc.Load(dir)
		compiler := true
		for _, f := range fs {
			if strings.HasPrefix(f.Rule, "files.") {
				compiler = false
			}
		}
		if n == "delivered.txt" { // skinc skips the marker rather than refusing it
			compiler = false
		}
		disk := pkgdist.DeviceName(n) || strings.HasSuffix(n, ".") || n == "delivered.txt"
		if got, want := CheckName(n) == nil, compiler && !disk; got != want {
			t.Errorf("%q: CheckName %v, the compiler %v (the disk's rules %v)", n, got, compiler, disk)
		}
	}
}

// TestBundleEffectsRules: SKINFX's rule-form effects (good/kindra_fxrules: effects.json and effects/vfx_bubble.png)
// travel: bundled, unpacked and read by the compiler without a finding, and delivered.
func TestBundleEffectsRules(t *testing.T) {
	src := fixture("good/kindra_fxrules")
	b := bundleOf(t, src)
	dir := filepath.Join(t.TempDir(), "kindra_fxrules")
	u, err := Unpack(bytes.NewReader(b), dir, DefaultLimits())
	if err != nil || strings.Join(u.Files, ",") != "effects.json,effects/vfx_bubble.png" {
		t.Fatalf("%+v %v", u, err)
	}
	if _, fs := skinc.Load(dir); skinc.Errors(fs) != 0 {
		t.Errorf("the compiler refuses the unpacked package: %v", fs)
	}
	_, _, s := server(t, "kindra_fxrules")
	skins := t.TempDir()
	if _, rs, err := newDelivery(skins, &servedGetter{s: s}).Run(); err != nil || rs[0].Status != Installed {
		t.Fatalf("%v %+v", err, rs)
	}
	if _, err := os.Stat(filepath.Join(skins, "kindra_fxrules", "effects", "vfx_bubble.png")); err != nil {
		t.Error("effects/vfx_bubble.png not delivered")
	}
}

// TestBundleGeometry (SKINGEO): a package with a .glb (the public fixture good/kindra_geo: our own box, its own
// image) travels: the bundle carries parts/box.glb under the .glb kind's bound and head check, the unpacked folder is
// one the compiler takes, and the delivery installs it byte for byte. A .glb over the bound, or without glTF's head,
// is refused before a byte is written (TestUnpackRefuses).
func TestBundleGeometry(t *testing.T) {
	src := fixture("good/kindra_geo")
	b := bundleOf(t, src)
	dir := filepath.Join(t.TempDir(), "kindra_geo")
	u, err := Unpack(bytes.NewReader(b), dir, DefaultLimits())
	if err != nil || strings.Join(u.Files, ",") != "parts/box.glb" {
		t.Fatalf("%+v %v", u, err)
	}
	if _, fs := skinc.Load(dir); skinc.Errors(fs) != 0 {
		t.Errorf("the compiler refuses the unpacked package: %v", fs)
	}
	_, _, s := server(t, "kindra_geo")
	skins := t.TempDir()
	if _, rs, err := newDelivery(skins, &servedGetter{s: s}).Run(); err != nil || rs[0].Status != Installed {
		t.Fatalf("%v %+v", err, rs)
	}
	got, err := os.ReadFile(filepath.Join(skins, "kindra_geo", "parts", "box.glb"))
	want, _ := os.ReadFile(filepath.Join(src, "parts", "box.glb"))
	if err != nil || !bytes.Equal(got, want) {
		t.Error("parts/box.glb not delivered as it is")
	}
	// the .glb kind's bound is the compiler's (16 MB), below the bundle's file bound
	big := &Package{Name: "kindra_geo", Files: map[string][]byte{"parts/big.glb": append(append([]byte(nil), glbHead...), make([]byte, 16<<20)...)}}
	if err := big.Check(DefaultLimits()); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Errorf("a .glb over 16 MB: %v", err)
	}
}

// TestManifest: the text both ways, in the server's order; malformed lines refused.
func TestManifest(t *testing.T) {
	v := strings.Repeat("ab", 32)
	es := []Entry{{Name: "kindra_kit", Size: 1234, SHA256: sha256.Sum256([]byte("k")), Version: v},
		{Name: "kindra_fx", Size: 99, SHA256: sha256.Sum256([]byte("f")), Version: v}}
	text := FormatManifest(es)
	if !strings.HasPrefix(text, "kindra_kit 1234 ") || strings.Count(text, "\n") != 2 {
		t.Errorf("the text %q", text)
	}
	got, err := ParseManifest(text + "\n")
	if err != nil || len(got) != 2 || got[0] != es[0] || got[1] != es[1] {
		t.Errorf("parsed %v %v", got, err)
	}
	h := hex.EncodeToString(es[0].SHA256[:])
	line := "kindra_kit 12 " + h + " " + v
	var many []string
	for i := 0; i <= MaxSkins; i++ {
		many = append(many, "kindra_k"+strings.Repeat("x", i)+" 1 "+h+" "+v)
	}
	for _, bad := range []string{"kindra_kit 12 " + h[:60] + " " + v, "Kindra_kit 12 " + h + " " + v,
		"../x 12 " + h + " " + v, "kindra_kit -1 " + h + " " + v, "kindra_kit 12 " + h, "kindra_kit 12 " + h + " " + v[:60],
		"kindra_kit 12 " + h + " " + strings.ToUpper(v), line + "\n" + line, "kindra_kit\x07 12 " + h + " " + v,
		strings.Join(many, "\n")} {
		if _, err := ParseManifest(bad); err == nil {
			t.Errorf("%.60q passed", bad)
		}
	}
}
