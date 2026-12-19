package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
	"dawngate/server/internal/setup/snap"
)

// modsCopy is modctest's made-up copy with the manifest of its files (every one the build's).
func modsCopy(t *testing.T) (string, *archive.Manifest) {
	t.Helper()
	copyDir := t.TempDir()
	if err := modctest.Write(copyDir); err != nil {
		t.Fatal(err)
	}
	var files []archive.File
	err := filepath.WalkDir(copyDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(copyDir, p)
		h := sha256.Sum256(b)
		files = append(files, archive.File{Path: archive.Top + "/" + filepath.ToSlash(rel), Size: int64(len(b)),
			SHA256: hex.EncodeToString(h[:])})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return copyDir, archive.NewManifest(files)
}

// modsFolder is a mods folder holding the repository's test mods named.
func modsFolder(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mods", n, modc.FileName))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, n), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, n, modc.FileName), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// treeOf is every file of a folder by its path, with its bytes.
func treeOf(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// catalogEntries are a shared archive's catalog entries as JSON, in order, and its files by name.
func catalogEntries(t *testing.T, arch []byte) ([]string, map[string][]byte) {
	t.Helper()
	a, err := snap.Parse(arch)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, e := range a.Entries {
		b, err := a.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		files[e.Name] = b
	}
	ts, _ := assetdata.Embedded()
	obj, bad, err := ts.Parse(ts.Type("Catalog"), files[botprofiles.Catalog], nil)
	if err != nil || len(bad) > 0 {
		t.Fatalf("the catalog doesn't parse: %v %v", err, bad)
	}
	v, _ := obj.Get("entries")
	var out []string
	for _, e := range v.([]any) {
		out = append(out, string(assetdata.AppendJSON(nil, e)))
	}
	return out, files
}

func runModSteps(t *testing.T, copyDir string, m *archive.Manifest, mods string) *Setup {
	t.Helper()
	s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods}
	if err := s.MapSteps(copyDir, false); err != nil {
		t.Fatalf("%v\n%s", err, s.Out.(*bytes.Buffer))
	}
	return s
}

// TestModsClassicUnchanged is R8 (A3): tm_ranks installed into a made-up copy through mapsetup's steps leaves every
// shipped file byte for byte as it was and every entry of the copy's catalog before it (the shipped ones and the bot
// profiles') as it was, adds only names of the mod's own, and taking it out again gives back the copy's bytes. Since
// MODGLUE the install is the whole build: the mod's script package game\Data\DG_Mod_tm_ranks.package with its
// manifest line, the scripts' warnings in the setup's output, and the package removed with the mod.
func TestModsClassicUnchanged(t *testing.T) {
	copyDir, m := modsCopy(t)
	shipped := treeOf(t, copyDir)
	runModSteps(t, copyDir, m, "") // the copy without mods: the bot profiles' archive
	before := treeOf(t, copyDir)
	bots := filepath.ToSlash(filepath.FromSlash(botprofiles.Rel))
	beforeCat, beforeFiles := catalogEntries(t, before[bots])

	s := runModSteps(t, copyDir, m, modsFolder(t, "tm_ranks"))
	after := treeOf(t, copyDir)
	for p, b := range shipped {
		if !bytes.Equal(after[p], b) {
			t.Errorf("the shipped file %s changed", p)
		}
	}
	extraRel := "game/Data/" + modc.ScriptPackageName("tm_ranks") // MODGLUE: the mod's script package
	for p := range after {
		if _, ok := before[p]; !ok && p != modc.ManifestRel && p != extraRel {
			t.Errorf("a new file %s besides the manifest and the mod's script package", p)
		}
	}
	if after[extraRel] == nil {
		t.Errorf("no %s", extraRel)
	}
	afterCat, afterFiles := catalogEntries(t, after[bots])
	if len(afterCat) <= len(beforeCat) {
		t.Fatalf("the catalog has %d entries, before %d", len(afterCat), len(beforeCat))
	}
	for i, e := range beforeCat {
		if afterCat[i] != e {
			t.Errorf("catalog entry %d changed:\n%s\n%s", i, e, afterCat[i])
		}
	}
	for _, e := range afterCat[len(beforeCat):] {
		if !strings.Contains(e, "_mod_tm_ranks") {
			t.Errorf("an added entry not of the mod: %s", e)
		}
	}
	for name, b := range beforeFiles {
		if name != botprofiles.Catalog && !bytes.Equal(afterFiles[name], b) {
			t.Errorf("the shared archive's %s changed", name)
		}
	}
	for name := range afterFiles {
		if _, ok := beforeFiles[name]; !ok && !strings.Contains(name, "_mod_tm_ranks") {
			t.Errorf("an added file not of the mod: %s", name)
		}
	}
	recs, ok, err := modc.ReadInstalled(copyDir)
	if err != nil || !ok || len(recs) != 1 || recs[0].ID != "tm_ranks" || len(recs[0].Nouns) != 3 || len(recs[0].Levels) != 1 {
		t.Fatalf("the manifest: %v %v %+v", ok, err, recs)
	}
	if f := recs[0].Files; len(f) != 1 || f[0].Rel != extraRel || f[0].SHA256 != digest(after[extraRel]) {
		t.Errorf("the manifest's file lines %+v", f)
	}
	// R2 (MODGLUE): the scripts' warnings are logged (tm_ranks' exceptions name scripts the made-up game hasn't, and
	// a made-up condition names Fenmore's Q from outside)
	out := s.Out.(*bytes.Buffer).String()
	for _, want := range []string{"    tm_ranks: warning " + modc.RuleExceptionUnknown + " (abilities.exceptions[0])",
		"    tm_ranks: warning " + modc.RuleOutsideReference + " (condition_Alpha_QReady)"} {
		if !strings.Contains(out, want) {
			t.Errorf("the setup's output lacks %q:\n%s", want, out)
		}
	}
	if got := s.InstalledMods(copyDir); len(got) != 1 || got[0].Version != recs[0].Version {
		t.Errorf("InstalledMods %+v", got)
	}
	t.Logf("tm_ranks: %d catalog entries added, version %s", len(afterCat)-len(beforeCat), recs[0].Version)

	// again: nothing to do
	s = runModSteps(t, copyDir, m, modsFolder(t, "tm_ranks"))
	for _, l := range s.Lines() {
		if l.Status != OK && l.Status != Skipped {
			t.Errorf("a second run: %s", l)
		}
	}
	// taken out: the copy's bytes as before
	runModSteps(t, copyDir, m, "")
	gone := treeOf(t, copyDir)
	if len(gone) != len(before) {
		t.Errorf("%d files, before %d", len(gone), len(before))
	}
	for p, b := range before {
		if !bytes.Equal(gone[p], b) {
			t.Errorf("%s isn't as before the mod", p)
		}
	}
}

// TestModsSteps: a mod that left the folder takes its extra files and its manifest lines with it; a mod that fails
// its build is left out with a SKIPPED line; a check reports a stale manifest and writes nothing; the build record
// keeps a build (a second setup with the record doesn't build again).
func TestModsSteps(t *testing.T) {
	copyDir, m := modsCopy(t)
	mods := modsFolder(t, "tm_ranks", "tm_rules")
	runModSteps(t, copyDir, m, mods)
	recs, _, _ := modc.ReadInstalled(copyDir)
	if len(recs) != 2 {
		t.Fatalf("%d mods installed", len(recs))
	}
	// an extra file the manifest names (as MOD3's package would be), then tm_rules leaves the folder
	extra := filepath.Join(copyDir, "game", "Data", "DG_Mod_tm_rules.package")
	if err := os.WriteFile(extra, []byte("scripts"), 0o644); err != nil {
		t.Fatal(err)
	}
	recs[1].Files = []modc.InstalledFile{{Rel: "game/Data/DG_Mod_tm_rules.package", SHA256: strings.Repeat("0", 64)}}
	if err := modc.WriteManifest(copyDir, recs); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(mods, "tm_rules")); err != nil {
		t.Fatal(err)
	}
	check := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, Check: true}
	check.MapSteps(copyDir, false)
	if statusOf(check, "host mods") != Stale {
		t.Errorf("a check: host mods %s", statusOf(check, "host mods"))
	}
	if _, err := os.Stat(extra); err != nil {
		t.Errorf("a check removed the extra file")
	}
	s := runModSteps(t, copyDir, m, mods)
	if statusOf(s, "host mods") != Done || statusOf(s, "host mods' files") != Done || statusOf(s, "host mods manifest") != Done {
		t.Errorf("steps: %v", s.Lines())
	}
	if _, err := os.Stat(extra); err == nil {
		t.Errorf("the extra file of the mod that left is still there")
	}
	recs, _, _ = modc.ReadInstalled(copyDir)
	if len(recs) != 1 || recs[0].ID != "tm_ranks" {
		t.Errorf("installed %+v", recs)
	}
	// a mod whose build fails (an edit of a shaper the copy hasn't): SKIPPED, the others go in
	bad := filepath.Join(mods, "tm_bad")
	os.MkdirAll(bad, 0o755)
	os.WriteFile(filepath.Join(bad, modc.FileName), []byte(`{"format": 1, "id": "tm_bad", "title": "Bad", "shapers": {"edits": [{"shapers": ["nobody"], "member": "basePower", "set": 1}]}}`), 0o644)
	s = runModSteps(t, copyDir, m, mods)
	skipped := false
	for _, l := range s.Lines() {
		if l.Step == "host mods" && l.Status == Skipped && strings.Contains(l.Detail, "tm_bad") && strings.Contains(l.Detail, modc.RuleShapersUnknown) {
			skipped = true
		}
	}
	if !skipped {
		t.Errorf("no SKIPPED line for tm_bad: %v", s.Lines())
	}
	// the build record
	useBuildID(t, "mods-test")
	root := t.TempDir()
	calls := 0
	old := modBuildSet
	modBuildSet = func(p []modc.Package, g *modc.Game, gs *modc.GameScripts) ([]*modc.Built, []modc.Left, error) {
		calls++
		return old(p, g, gs)
	}
	t.Cleanup(func() { modBuildSet = old })
	for i := 0; i < 2; i++ {
		s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, Layout: Layout{Root: root}}
		if err := s.MapSteps(copyDir, false); err != nil {
			t.Fatalf("%v %v", err, s.Lines())
		}
		if i == 1 && !s.modBuilds[copyDir].kept {
			t.Errorf("the second setup didn't take the kept build")
		}
	}
	if calls != 1 {
		t.Errorf("%d builds in two setups with the record", calls)
	}
}
