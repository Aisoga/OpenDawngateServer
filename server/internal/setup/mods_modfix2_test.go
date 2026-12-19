package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/modc"
)

// TestModsLeftoversByName (MODFIX2 R6, the review's F6): a game\Data\DG_Mod_*.package that no manifest names (an
// interrupted setup, a broken manifest) is removed by name at the next setup, also with no mods at all; a check
// reports it and removes nothing.
func TestModsLeftoversByName(t *testing.T) {
	copyDir, m := modsCopy(t)
	data := filepath.Join(copyDir, "game", "Data")
	old := filepath.Join(data, "DG_Mod_old.package")
	odd := filepath.Join(data, "dg_mod_Old-Lua.PACKAGE") // any case, a name no mod writes today
	for _, p := range []string{old, odd} {
		if err := os.WriteFile(p, []byte("a mod's scripts"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// a broken manifest beside them
	if err := os.WriteFile(modc.ManifestPath(copyDir), []byte("not a manifest\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := &Setup{Out: &bytes.Buffer{}, Manifest: m, Check: true}
	check.MapSteps(copyDir, false)
	if statusOf(check, "host mods' files") != Stale {
		t.Errorf("a check: %s", statusOf(check, "host mods' files"))
	}
	runModSteps(t, copyDir, m, "")
	for _, p := range []string{old, odd} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still there", filepath.Base(p))
		}
	}
	if _, err := os.Stat(filepath.Join(data, "AssetData.snap")); err != nil {
		t.Errorf("the shipped files: %v", err)
	}
	// with a mod: its own package stays, the leftover goes
	if err := os.WriteFile(old, []byte("a mod's scripts"), 0o644); err != nil {
		t.Fatal(err)
	}
	runModSteps(t, copyDir, m, modsFolder(t, "tm_ranks"))
	if _, err := os.Stat(old); err == nil {
		t.Errorf("the leftover beside tm_ranks is still there")
	}
	if _, err := os.Stat(filepath.Join(data, modc.ScriptPackageName("tm_ranks"))); err != nil {
		t.Errorf("tm_ranks' own package: %v", err)
	}
}

// TestModsSetFailsArchiveBuilt (MODFIX2 R4, the last line of defence): when the mods' build fails as a whole, or the
// shared archive refuses the mods' records, every mod is left out with a SKIPPED line, the shared archive is built
// without them (the bot profiles and classic keep working), the copy holds no manifest and no mod file, the setup
// doesn't fail (Play goes on) and ModsFailed says why (the launcher's line).
func TestModsSetFailsArchiveBuilt(t *testing.T) {
	copyDir, m := modsCopy(t)
	runModSteps(t, copyDir, m, "")
	classic := mustRead(t, filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel)))
	mods := modsFolder(t, "tm_ranks", "tm_rules")
	runModSteps(t, copyDir, m, mods) // installed: a manifest and tm_ranks' package

	old := modBuildSet
	t.Cleanup(func() { modBuildSet = old })
	modBuildSet = func(p []modc.Package, g *modc.Game, gs *modc.GameScripts) ([]*modc.Built, []modc.Left, error) {
		return nil, nil, errors.New("a fault of this code")
	}
	s := runModSteps(t, copyDir, m, mods)
	assertNoMods(t, s, copyDir, classic, "a fault of this code")

	// the archive refuses the mods' records (a clash the mods' build didn't see)
	modBuildSet = old
	runModSteps(t, copyDir, m, mods)
	oldBP := botProfilesBuild
	t.Cleanup(func() { botProfilesBuild = oldBP })
	botProfilesBuild = func(d []byte, srcs ...botprofiles.CatalogSource) ([]byte, error) {
		for _, src := range srcs {
			if strings.HasPrefix(src.Name, "mod ") {
				return nil, errors.New("botprofiles: catalog: a clash")
			}
		}
		return oldBP(d, srcs...)
	}
	s = runModSteps(t, copyDir, m, mods)
	assertNoMods(t, s, copyDir, classic, "a clash")
}

func assertNoMods(t *testing.T, s *Setup, copyDir string, classic []byte, why string) {
	t.Helper()
	if s.Failed() {
		t.Errorf("the setup failed: %v", s.Bad())
	}
	if got := mustRead(t, filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel))); !bytes.Equal(got, classic) {
		t.Errorf("the shared archive isn't the one without mods")
	}
	if _, err := os.Stat(modc.ManifestPath(copyDir)); err == nil {
		t.Errorf("the copy still has a manifest")
	}
	if left := leftoverModFiles(copyDir, nil); len(left) != 0 {
		t.Errorf("mod files left: %v", left)
	}
	if f := s.ModsFailed(copyDir); !strings.Contains(f, why) {
		t.Errorf("ModsFailed %q", f)
	}
	skipped := 0
	for _, l := range s.Lines() {
		if l.Step == "host mods" && l.Status == Skipped && strings.Contains(l.Detail, why) {
			skipped++
		}
	}
	if skipped != 2 {
		t.Errorf("%d SKIPPED lines for the two mods: %v", skipped, s.Lines())
	}
	if len(s.InstalledMods(copyDir)) != 0 {
		t.Errorf("InstalledMods %v", s.InstalledMods(copyDir))
	}
}
