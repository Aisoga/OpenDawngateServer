package dgserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/store"
)

// MODMAPS: a mod's own maps in dgserver.

// mapsHostCopy is a host copy whose manifest holds tm_maps' build with its bundled map (version v).
func mapsHostCopy(t *testing.T, v string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "game", "Dawngate.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := modc.WriteManifest(dir, []modc.Installed{{ID: "tm_maps", Version: v, Title: "Test Own Maps",
		Levels: []modc.LevelVariant{{Base: "TM_ModMap"}}}}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// R1, R5: the host copy built tm_maps with its map: the mod is offered with it, the map is a level the server knows by
// its display name and prefix, but only with the mod: --map and --custom-maps refuse it, the server's map offer
// leaves it out; the start-up line says so; the history's head names it by its display name.
func TestModMapsOffered(t *testing.T) {
	t.Cleanup(func() { _ = blaze.ReplaceModLevels() })
	v := strings.Repeat("d4", 32)
	src, _ := newModSources(mapsHostCopy(t, v))
	offered, _, notes, err := offerMods(modsDir(), mods.Selection{All: true}, "", "", nil, "", src)
	if err != nil {
		t.Fatal(err)
	}
	var pm *mods.PlayableMod
	for _, p := range offered {
		if p.ID == "tm_maps" {
			pm = p
		}
	}
	if pm == nil || pm.Version != v || len(pm.OwnMaps) != 1 || strings.Join(pm.MapNames(), ",") != "TM_ModMap" {
		t.Fatalf("offered %s", mods.Describe(offered))
	}
	l, ok := blaze.FindLevel("tm_modmap")
	if !ok || l.Mod != "tm_maps" || l.Display != "Mod Map" || l.Label != "[Mod] " || l.Tag != "tmmod" || l.Archive != "" {
		t.Errorf("the level %+v %v", l, ok)
	}
	if blaze.LevelDisplay("TM_ModMap") != "Mod Map" {
		t.Errorf("LevelDisplay %q", blaze.LevelDisplay("TM_ModMap"))
	}
	for _, s := range []string{"TM_ModMap", "tmmod"} {
		if _, err := blaze.ParseLevel(s); err == nil {
			t.Errorf("--map %s taken", s)
		}
	}
	if got := blaze.OfferedMapTags("", []string{"TM_ModMap"}); len(got) != 0 {
		t.Errorf("the server's map offer %v", got)
	}
	if !strings.Contains(strings.Join(notes, "\n"), `mod tm_maps brings the map(s) TM_ModMap ("Mod Map"): played only with the mod`) {
		t.Errorf("notes %q", notes)
	}
	h := &history{}
	if hd := h.head(store.Match{Level: "TM_ModMap", Started: time.Unix(1, 0), Ended: time.Unix(2, 0)}); hd.Map != "Mod Map" {
		t.Errorf("the history's map %q", hd.Map)
	}
	// a second read in one process (This PC again) replaces the mods' maps; without --mods none is left
	if _, err := addFolderMaps(""); err != nil {
		t.Fatal(err)
	}
	if _, ok := blaze.FindLevel("TM_ModMap"); ok {
		t.Error("the mod's map is still a level without the mod")
	}
}

// R1: the host copy's build without the bundled map (it didn't build there): tm_maps isn't offered and its map is no
// level.
func TestModMapsNotBuilt(t *testing.T) {
	t.Cleanup(func() { _ = blaze.ReplaceModLevels() })
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "game"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "game", "Dawngate.exe"), nil, 0o644)
	if err := modc.WriteManifest(dir, []modc.Installed{{ID: "tm_maps", Version: strings.Repeat("d5", 32),
		Title: "Test Own Maps", Levels: []modc.LevelVariant{{Base: "SM_Map_v5"}}}}); err != nil {
		t.Fatal(err)
	}
	src, _ := newModSources(dir)
	offered, _, notes, err := offerMods(modsDir(), mods.Selection{All: true}, "", "", nil, "", src)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range offered {
		if p.ID == "tm_maps" {
			t.Errorf("tm_maps offered: %s", mods.Describe(offered))
		}
	}
	if _, ok := blaze.FindLevel("TM_ModMap"); ok {
		t.Error("TM_ModMap is a level")
	}
	if !strings.Contains(strings.Join(notes, "\n"), `WARNING: mod tm_maps ("Test Own Maps"): none of this server's maps`) {
		t.Errorf("notes %q", notes)
	}
}
