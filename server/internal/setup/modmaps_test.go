package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// MODMAPS: a mod's own maps in the setup.

// madeUpBundledMaps puts a stand-in for the bundled maps' builder while the test runs: the made-up copy has none of
// mapc's inputs, so a bundled map is its SM_Map_v5.Level record under the map's name, with a tag image of its own.
func madeUpBundledMaps(t *testing.T) {
	t.Helper()
	old := bundledMapBuild
	t.Cleanup(func() { bundledMapBuild = old })
	bundledMapBuild = func(s *Setup, copy string, m *mapc.Map, _ []mapc.Other) ([]byte, error) {
		a, err := snap.Open(filepath.Join(copy, "game", "Data", "AssetData.snap"))
		if err != nil {
			return nil, err
		}
		for _, e := range a.Entries {
			if strings.EqualFold(e.Name, mapc.AssetEntry("SM_Map_v5.Level")) {
				lv, err := a.Read(e)
				if err != nil {
					return nil, err
				}
				return snap.Pack([]snap.File{{Name: mapc.AssetEntry(m.Name + ".Level"), Data: lv},
					{Name: "images/32bit/" + m.Name + "_Tags.tga", Data: []byte(m.Name + "'s tag image")}}), nil
			}
		}
		t.Fatal("the made-up copy has no SM_Map_v5.Level")
		return nil, nil
	}
}

// TestModMapsInstall is R2: tm_maps (maps "own", its one bundled map) installed into a made-up copy through
// mapsetup's steps: the manifest names the map as the mod's level (no variant: the mod has no rules), the map's
// catalog entry and files are in the shared archive (zz_BotProfiles.snap), no archive of its own is written, so the
// copy's archive-slot room (MapRoom) is what it was; the locale lines name the map; switched off, the map goes again.
func TestModMapsInstall(t *testing.T) {
	madeUpBundledMaps(t)
	copyDir, m := modsCopy(t)
	mods := t.TempDir()
	copyModFixture(t, mods, "tm_maps")
	runModSteps(t, copyDir, m, "")
	base0, room0 := (&Setup{Manifest: m}).MapRoom(copyDir)
	data0, _ := os.ReadDir(filepath.Join(copyDir, "game", "Data"))

	s := runModSteps(t, copyDir, m, mods)
	recs, _, _ := modc.ReadInstalled(copyDir)
	if len(recs) != 1 || recs[0].ID != "tm_maps" || len(recs[0].Levels) != 1 || recs[0].Levels[0].Base != "TM_ModMap" ||
		recs[0].Levels[0].Variant != "" {
		t.Fatalf("installed %+v\n%s", recs, s.Out.(*bytes.Buffer))
	}
	bots, err := os.ReadFile(filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel)))
	if err != nil {
		t.Fatal(err)
	}
	names, files := catalogEntries(t, bots)
	if !containsName(names, "TM_ModMap.Level") {
		t.Errorf("the shared archive's catalog lacks TM_ModMap.Level")
	}
	if _, ok := files[mapc.AssetEntry("TM_ModMap.Level")]; !ok {
		t.Errorf("the shared archive lacks the map's Level")
	}
	data1, _ := os.ReadDir(filepath.Join(copyDir, "game", "Data"))
	if len(data1) != len(data0) {
		t.Errorf("game\\Data had %d entries, now %d (a bundled map has no archive of its own)", len(data0), len(data1))
	}
	if base1, room1 := (&Setup{Manifest: m}).MapRoom(copyDir); base1 != base0 || room1 != room0 {
		t.Errorf("MapRoom %d/%d before, %d/%d with tm_maps", base0, room0, base1, room1)
	}
	if got := (&Setup{Mods: mods}).lobbyMaps(); len(got) != 1 || got[0] != (localepatch.Map{Name: "TM_ModMap", Display: "Mod Map"}) {
		t.Errorf("the locale lines %+v", got)
	}

	// switched off: the map leaves the copy and the locale lines
	off := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, ModSet: &ModSelection{IDs: []string{}}}
	if err := off.MapSteps(copyDir, false); err != nil {
		t.Fatal(err)
	}
	if recs, ok, _ := modc.ReadInstalled(copyDir); ok || len(recs) != 0 {
		t.Errorf("a switched-off mod stayed: %+v", recs)
	}
	bots, _ = os.ReadFile(filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel)))
	if names, _ := catalogEntries(t, bots); containsName(names, "TM_ModMap.Level") {
		t.Error("the switched-off mod's map stayed in the catalog")
	}
	if got := off.lobbyMaps(); len(got) != 0 {
		t.Errorf("the switched-off mod's locale lines %+v", got)
	}
}

// TestModLobbyMapsOrder: the mods' maps follow the folder maps' lines; a name a line already has (a folder map's, an
// earlier mod's) gets none again, as the build leaves such a mod out.
func TestModLobbyMapsOrder(t *testing.T) {
	mods := t.TempDir()
	copyModFixture(t, mods, "tm_maps")
	got := (&Setup{Mods: mods}).modLobbyMaps([]localepatch.Map{{Name: "CM_Ring", Display: "Test Ring"}})
	if len(got) != 1 || got[0].Name != "TM_ModMap" {
		t.Errorf("%+v", got)
	}
	if got := (&Setup{Mods: mods}).modLobbyMaps([]localepatch.Map{{Name: "tm_modmap", Display: "Other"}}); len(got) != 0 {
		t.Errorf("a taken name got a line again: %+v", got)
	}
	if got := (&Setup{}).modLobbyMaps(nil); got != nil {
		t.Errorf("without mods: %+v", got)
	}
}

// TestRealModMapsVersionCoversMap is R3 on the untouched build (testgame, only read; skipped without it): the
// version of tm_maps covers its bundled map: one changed shape of the map gives another version (no separate version
// for a bundled map), and the build is the same twice.
func TestRealModMapsVersionCoversMap(t *testing.T) {
	dir := testgame.Dir(t)
	versionOf := func(mods string) string {
		s := &Setup{Out: &bytes.Buffer{}, Mods: mods}
		b := s.customMods(dir)
		if b.err != nil || len(b.built) != 1 {
			t.Fatalf("the setup's build: %v %+v", b.err, b.left)
		}
		return b.built[0].Version
	}
	a := t.TempDir()
	copyModFixture(t, a, "tm_maps")
	v1 := versionOf(a)
	if again := versionOf(a); again != v1 {
		t.Errorf("two builds: %s, %s", v1, again)
	}
	b := t.TempDir()
	copyModFixture(t, b, "tm_maps")
	mj := filepath.Join(b, "tm_maps", "maps", "TM_ModMap", "map.json")
	src, err := os.ReadFile(mj)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(src), `"circle": [-36, -36], "r": 12`, `"circle": [-36, -36], "r": 14`, 1)
	if changed == string(src) {
		t.Fatal("the map.json's shape to change isn't there")
	}
	if err := os.WriteFile(mj, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	if v2 := versionOf(b); v2 == v1 {
		t.Errorf("a changed bundled map kept the version %s", v1)
	}
	t.Logf("tm_maps: version %s", v1)
}

// containsName: one of the catalog's entries (catalogEntries' JSON) is the asset n.
func containsName(entries []string, n string) bool {
	for _, x := range entries {
		if strings.Contains(strings.ToLower(x), `"`+strings.ToLower(n)+`"`) {
			return true
		}
	}
	return false
}
