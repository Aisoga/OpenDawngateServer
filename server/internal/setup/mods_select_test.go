package setup

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/exepatch"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/testgame"
)

// copyModFixture copies a test mod's whole folder (server/testdata/mods/<name>) into the mods folder dir.
func copyModFixture(t *testing.T, dir, name string) {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "mods", name)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, name, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, name, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestModSetSelects is R3 (MOD6): a ModSet builds only the mods it names out of the mods folder, the step's line says
// the selection, and a mod the copy held that the set leaves out is taken out again; nil builds every one.
func TestModSetSelects(t *testing.T) {
	copyDir, m := modsCopy(t)
	mods := modsFolder(t, "tm_ranks", "tm_rules")
	s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, ModSet: &ModSelection{IDs: []string{"tm_rules"}}}
	if err := s.MapSteps(copyDir, false); err != nil {
		t.Fatalf("%v\n%s", err, s.Out.(*bytes.Buffer))
	}
	recs, _, _ := modc.ReadInstalled(copyDir)
	if len(recs) != 1 || recs[0].ID != "tm_rules" {
		t.Fatalf("installed %+v", recs)
	}
	found := false
	for _, l := range s.Lines() {
		if l.Step == "host mods" && strings.Contains(l.Detail, "(switched on: tm_rules)") {
			found = true
		}
	}
	if !found {
		t.Errorf("no selection in the mods line: %v", s.Lines())
	}
	s = &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, ModSet: &ModSelection{IDs: []string{}}}
	if err := s.MapSteps(copyDir, false); err != nil {
		t.Fatal(err)
	}
	if recs, ok, _ := modc.ReadInstalled(copyDir); ok || len(recs) != 0 {
		t.Errorf("a switched-off mod stayed in the copy: %+v", recs)
	}
	runModSteps(t, copyDir, m, mods)
	if recs, _, _ := modc.ReadInstalled(copyDir); len(recs) != 2 {
		t.Errorf("without a selection: %+v", recs)
	}
}

// TestModGameVerifierSameVersion is R2's verifier against the setup (MOD6): building a mod with the setup's own game
// (ModGame, ModScripts and modc.BuildMod, what Start-Client's delivery runs) gives the version the setup installs
// into the copy, for a mod with rules only (tm_rules) and one with abilities (tm_ranks); LeftMods names nothing for
// them. tm_maps (a bundled map) needs the real game's map inputs: TestRealModGameVerifierSameVersion.
func TestModGameVerifierSameVersion(t *testing.T) {
	copyDir, m := modsCopy(t)
	mods := t.TempDir()
	ids := []string{"tm_ranks", "tm_rules"}
	for _, n := range ids {
		copyModFixture(t, mods, n)
	}
	s := runModSteps(t, copyDir, m, mods)
	if left := s.LeftMods(copyDir); len(left) != 0 {
		t.Fatalf("left out: %+v", left)
	}
	recs, _, _ := modc.ReadInstalled(copyDir)
	installed := map[string]string{}
	for _, r := range recs {
		installed[r.ID] = r.Version
	}
	verifierBuilds(t, &Setup{Out: &bytes.Buffer{}, Manifest: m}, copyDir, mods, ids, installed)
}

// TestRealModGameVerifierSameVersion is TestModGameVerifierSameVersion for tm_maps on the untouched build (testgame,
// only read; skipped without it): the setup's build for a copy (customMods, in memory) and the verifier's give one
// version, the bundled map built by the setup's own map builder in both.
func TestRealModGameVerifierSameVersion(t *testing.T) {
	dir := testgame.Dir(t)
	mods := t.TempDir()
	copyModFixture(t, mods, "tm_maps")
	s := &Setup{Out: &bytes.Buffer{}, Mods: mods}
	b := s.customMods(dir)
	if b.err != nil || len(b.built) != 1 {
		t.Fatalf("the setup's build: %v %+v", b.err, b.left)
	}
	verifierBuilds(t, &Setup{Out: &bytes.Buffer{}}, dir, mods, []string{"tm_maps"},
		map[string]string{"tm_maps": b.built[0].Version})
	t.Logf("tm_maps: version %s", b.built[0].Version)
}

// verifierBuilds builds each mod of mods with v's ModGame (and ModScripts when it has abilities) as the delivery's
// verifier does, and compares the versions with want.
func verifierBuilds(t *testing.T, v *Setup, copyDir, mods string, ids []string, want map[string]string) {
	t.Helper()
	g, err := v.ModGame(copyDir)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	for _, n := range ids {
		r, mod := modc.Check(filepath.Join(mods, n))
		if r.Errors() > 0 {
			t.Fatalf("%s: %v", n, r.Findings)
		}
		var gs *modc.GameScripts
		if modc.NeedsScripts(mod) {
			if gs, err = v.ModScripts(copyDir); err != nil {
				t.Fatal(err)
			}
		}
		b, _, err := modc.BuildMod(mod, g, gs)
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if b.Version == "" || b.Version != want[n] {
			t.Errorf("%s: the verifier's build %s, the setup's %s", n, b.Version, want[n])
		}
	}
}

// TestCopyHasRankGate is R3's seam with MOD5a's check (MOD6): a copy whose exe exepatch patched (the synthetic exe the
// exepatch tests use) has rankgate, the same exe patched with NoRankGate hasn't, and a missing exe says no without an
// error; the variable stands in for the check in other tests.
func TestCopyHasRankGate(t *testing.T) {
	mod := make([]byte, 128)
	for i := range mod {
		mod[i] = byte(i)
	}
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	exe := filepath.Join(copyDir, "game", "Dawngate.exe")
	with, _, err := exepatch.Patch(exepatch.SyntheticExe(), mod, exepatch.Options{})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, with, 0o644)
	if !CopyHasRankGate(copyDir) {
		t.Error("a patched exe has no rankgate")
	}
	without, _, err := exepatch.Patch(exepatch.SyntheticExe(), mod, exepatch.Options{NoRankGate: true})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(exe, without, 0o644)
	if CopyHasRankGate(copyDir) {
		t.Error("an exe patched with NoRankGate has rankgate")
	}
	if CopyHasRankGate(t.TempDir()) {
		t.Error("a copy without an exe has rankgate")
	}
	old := rankGateOf
	t.Cleanup(func() { rankGateOf = old })
	rankGateOf = func(exe []byte) bool { return true }
	if !CopyHasRankGate(copyDir) {
		t.Error("the stand-in's yes wasn't passed on")
	}
}
