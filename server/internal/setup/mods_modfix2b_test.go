package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// MODFIX2-GO round 2: the review MODFIX2-GO-f52601f3's F1 (every source id-checked before the merge, the one at fault
// left out alone), F2 (the manifest never claims what the copy doesn't hold) and F3 (the archive paths).

// fnvMiddle finds 7 characters (a-z, 0-9) such that FNV-1 of the lower-cased prefix + them + suffix is target (modc's
// fnvSearch: a meet in the middle).
func fnvMiddle(t *testing.T, prefix, suffix string, target uint32) string {
	t.Helper()
	const p, alpha = uint32(0x01000193), "abcdefghijklmnopqrstuvwxyz0123456789"
	inv := p
	for i := 0; i < 5; i++ {
		inv *= 2 - p*inv
	}
	step := func(h uint32, c byte) uint32 { return (h * p) ^ uint32(c) }
	back := func(h uint32, c byte) uint32 { return (h ^ uint32(c)) * inv }
	h0 := uint32(0x811C9DC5)
	for _, c := range []byte(strings.ToLower(prefix)) {
		h0 = step(h0, c)
	}
	end := target
	suf := []byte(strings.ToLower(suffix))
	for i := len(suf) - 1; i >= 0; i-- {
		end = back(end, suf[i])
	}
	fwd := map[uint32]string{}
	for _, a := range []byte(alpha) {
		for _, b := range []byte(alpha) {
			for _, c := range []byte(alpha) {
				fwd[step(step(step(h0, a), b), c)] = string([]byte{a, b, c})
			}
		}
	}
	for _, a := range []byte(alpha) {
		for _, b := range []byte(alpha) {
			for _, c := range []byte(alpha) {
				for _, d := range []byte(alpha) {
					if x, ok := fwd[back(back(back(back(end, d), c), b), a)]; ok {
						return x + string([]byte{a, b, c, d})
					}
				}
			}
		}
	}
	t.Fatalf("no text for %08X", target)
	return ""
}

// hostileMap writes a maps folder with the repository's CM_Ring renamed to name (tag "hostile").
func hostileMap(t *testing.T, name string) string {
	t.Helper()
	ring, err := os.ReadFile(filepath.Join(repoMaps, "CM_Ring", mapc.FileName))
	if err != nil {
		t.Fatal(err)
	}
	j := strings.Replace(string(ring), `"name": "CM_Ring"`, `"name": "`+name+`"`, 1)
	j = strings.Replace(j, `"tag": "ring"`, `"tag": "hostile"`, 1)
	if j == string(ring) {
		t.Fatal("CM_Ring's map.json changed its form")
	}
	maps := t.TempDir()
	if err := os.MkdirAll(filepath.Join(maps, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(maps, name, mapc.FileName), []byte(j), 0o644); err != nil {
		t.Fatal(err)
	}
	return maps
}

// TestHostileFolderMap (F1, the review's check): a folder map whose name is searched so that its Level has
// SM_Map_v5.Level's asset id (0x946D41FE) is left out alone with a SKIPPED line naming it; the shared archive is built,
// the setup doesn't fail, and the installed mod is kept and not blamed. Before, MergeCatalog refused the archive and
// the setup failed.
func TestHostileFolderMap(t *testing.T) {
	name := "CM_" + fnvMiddle(t, "CM_", ".Level", 0x946D41FE)
	if content.AssetID(name+".Level") != 0x946D41FE {
		t.Fatalf("the search: %s", name)
	}
	copyDir, m := modsCopy(t)
	s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: modsFolder(t, "tm_rules"), Maps: hostileMap(t, name)}
	if err := s.MapSteps(copyDir, false); err != nil {
		t.Fatalf("%v\n%s", err, s.Out.(*bytes.Buffer))
	}
	if s.Failed() {
		t.Fatalf("the setup failed: %v", s.Bad())
	}
	skipped := false
	for _, l := range s.Lines() {
		if l.Status == Skipped && strings.Contains(l.Detail, name) && strings.Contains(l.Detail, "asset id") {
			skipped = true
		}
		if l.Step == "host mods" && l.Status == Skipped {
			t.Errorf("a mod blamed: %s", l)
		}
	}
	if !skipped {
		t.Errorf("no SKIPPED line for the map: %v", s.Lines())
	}
	if got := s.InstalledMods(copyDir); len(got) != 1 || got[0].ID != "tm_rules" {
		t.Errorf("the mods: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel))); err != nil {
		t.Errorf("the shared archive: %v", err)
	}
}

// TestHostileSkin (F1): a custom skin whose name is searched so that its Noun has the asset id of one of the release's
// own entries (the match rules' first text) is left out alone (set.unique, the skins compiler's check), and the shared
// archive's sources merge. Before, the skin was built and MergeCatalog refused the archive. Needs the game.
func TestHostileSkin(t *testing.T) {
	game := testgame.Dir(t)
	fixed, err := botprofiles.FixedSources()
	if err != nil {
		t.Fatal(err)
	}
	target := fixed[1].Entries[0].Name // the match rules' first ClientFeedbackDef
	name := "kindra_" + fnvMiddle(t, "kindra_", ".Noun", content.AssetID(target))
	skinsDir := t.TempDir()
	copyTree(t, filepath.Join("..", "..", "testdata", "skins", "good", "kindra_kit"), filepath.Join(skinsDir, "kindra_kit"))
	copyTree(t, filepath.Join("..", "..", "testdata", "skins", "good", "kindra_kit"), filepath.Join(skinsDir, name))
	s := &Setup{Out: &bytes.Buffer{}, Skins: skinsDir}
	b := s.customSkins(game)
	if b.err != nil {
		t.Fatal(b.err)
	}
	if len(b.built.Names) != 1 || b.built.Names[0] != "kindra_kit" {
		t.Fatalf("built %v, left %+v", b.built.Names, b.left)
	}
	if len(b.left) != 1 || b.left[0].Name != name || !strings.Contains(b.left[0].Why, target) {
		t.Errorf("left %+v", b.left)
	}
	ad := testgame.Read(t, "AssetData.snap")
	shared, err := s.sharedSources(game, ad)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := botprofiles.Build(ad, shared.srcs...); err != nil {
		t.Errorf("the shared archive: %v", err)
	}
}

// consistentMods fails when the copy's manifest names a mod whose files aren't on disk with their recorded SHA-256 or
// whose Level variants the shared archive on disk doesn't list (F2).
func consistentMods(t *testing.T, copyDir, when string) {
	t.Helper()
	recs, had, err := modc.ReadInstalled(copyDir)
	if err != nil || !had {
		return // no claim
	}
	arch, err := os.ReadFile(filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel)))
	if err != nil {
		t.Errorf("%s: a manifest without the shared archive", when)
		return
	}
	cat, _ := catalogEntries(t, arch)
	all := strings.Join(cat, "\n")
	for _, r := range recs {
		for _, f := range r.Files {
			b, err := os.ReadFile(filepath.Join(copyDir, filepath.FromSlash(f.Rel)))
			if err != nil || digest(b) != f.SHA256 {
				t.Errorf("%s: the manifest names %s's %s, which the copy doesn't hold as recorded", when, r.ID, f.Rel)
			}
		}
		for _, l := range r.Levels {
			if l.Variant != "" && !strings.Contains(all, l.Variant+".Level") {
				t.Errorf("%s: the manifest names %s's %s, which the shared archive doesn't list", when, r.ID, l.Variant)
			}
		}
	}
}

// TestModsManifestConsistent (F2): every later step failing in turn (the shared archive's build, the archive refusing
// the mods, a mod's file write, the manifest's write) leaves either the old complete state or a copy whose manifest
// claims nothing it doesn't hold.
func TestModsManifestConsistent(t *testing.T) {
	oldBP, oldWrite, oldMan := botProfilesBuild, modFileWrite, modsManifestWrite
	t.Cleanup(func() { botProfilesBuild, modFileWrite, modsManifestWrite = oldBP, oldWrite, oldMan })
	reset := func() { botProfilesBuild, modFileWrite, modsManifestWrite = oldBP, oldWrite, oldMan }
	fail := errors.New("a failure")
	cases := []struct {
		name   string
		arm    func()
		damage bool // the package on disk spoiled first, so the files step must write it again
	}{
		{"the shared archive's build fails", func() {
			botProfilesBuild = func([]byte, ...botprofiles.CatalogSource) ([]byte, error) { return nil, fail }
		}, false},
		{"the shared archive refuses the mods", func() {
			botProfilesBuild = func(d []byte, srcs ...botprofiles.CatalogSource) ([]byte, error) {
				for _, s := range srcs {
					if strings.HasPrefix(s.Name, "mod ") {
						return nil, fail
					}
				}
				return oldBP(d, srcs...)
			}
		}, false},
		{"a mod's file write fails", func() {
			modFileWrite = func(string, []byte) error { return fail }
		}, true},
		{"the manifest's write fails", func() {
			modsManifestWrite = func(string, []modc.Installed) error { return fail }
		}, true},
	}
	for _, c := range cases {
		copyDir, m := modsCopy(t)
		mods := modsFolder(t, "tm_ranks", "tm_rules")
		runModSteps(t, copyDir, m, mods)
		consistentMods(t, copyDir, c.name+", installed")
		if c.damage {
			if err := os.WriteFile(filepath.Join(copyDir, "game", "Data", modc.ScriptPackageName("tm_ranks")), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		c.arm()
		s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods}
		s.MapSteps(copyDir, false)
		reset()
		consistentMods(t, copyDir, c.name)
		// and the next setup puts everything back
		runModSteps(t, copyDir, m, mods)
		if recs, had, _ := modc.ReadInstalled(copyDir); !had || len(recs) != 2 {
			t.Errorf("%s: the next setup: %d mods", c.name, len(recs))
		}
		consistentMods(t, copyDir, c.name+", again")
	}
}

// TestAddedArchiveFiles (F3): the mods' build compares a mod's file paths with the copy's other added archives on disk
// (the release's own zz_*.snap), by the depot's key.
func TestAddedArchiveFiles(t *testing.T) {
	copyDir, m := modsCopy(t)
	runModSteps(t, copyDir, m, "")
	extra := snap.Pack([]snap.File{{Name: "UI/Scaleform/Test/added.gfx", Data: []byte("a movie")}})
	if err := os.WriteFile(filepath.Join(copyDir, "game", "Data", "zz_TestAdded.snap"), extra, 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: modsFolder(t, "tm_rules")}
	g, err := s.modGame(copyDir)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	if p, ok := g.AddedFiles[modc.PathKey("ui/scaleform/test/ADDED.gfx")]; !ok || !strings.Contains(p, "zz_TestAdded.snap") {
		t.Errorf("AddedFiles %v", g.AddedFiles)
	}
	if _, ok := g.AddedFiles[modc.PathKey(botprofiles.Catalog)]; ok {
		t.Errorf("the shared archive's own files are no other archive's")
	}
}
