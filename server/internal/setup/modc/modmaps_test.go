package modc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/snap"
)

// MODMAPS: a mod's own maps.

// madeUpBundledBuild is a BuildMap for the made-up copy (which has none of mapc's inputs): a Level like SM_Map_v5's
// under the map's name, naming SM_Map_v5's tunings, with a tag image of its own.
func madeUpBundledBuild(t *testing.T, g *Game) func(m *mapc.Map, others []mapc.Other) ([]byte, error) {
	return func(m *mapc.Map, _ []mapc.Other) ([]byte, error) {
		if err := g.load(); err != nil {
			return nil, err
		}
		lv, _, err := g.shipped("SM_Map_v5.Level")
		if err != nil {
			return nil, err
		}
		lv.Set("tagMap", "images/32bit/"+m.Name+"_Tags.tga")
		lvBin, err := g.write(m.Name+".Level", lv, nil)
		if err != nil {
			return nil, err
		}
		return snap.Pack([]snap.File{{Name: mapc.AssetEntry(m.Name + ".Level"), Data: lvBin},
			{Name: "images/32bit/" + m.Name + "_Tags.tga", Data: []byte(m.Name + "'s tag image")}}), nil
	}
}

// modWithMap writes a mod folder with mod.json and tm_maps' bundled map (renamed when name isn't TM_ModMap), checks it.
func modWithMap(t *testing.T, id, modJSON, name, tag string) *Mod {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	src, err := os.ReadFile(filepath.Join(modsDir, "tm_maps", MapsDir, "TM_ModMap", mapc.FileName))
	if err != nil {
		t.Fatal(err)
	}
	mj := strings.Replace(string(src), `"name": "TM_ModMap"`, `"name": "`+name+`"`, 1)
	mj = strings.Replace(mj, `"tag": "tmmod"`, `"tag": "`+tag+`"`, 1)
	if err := os.MkdirAll(filepath.Join(dir, MapsDir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, MapsDir, name, mapc.FileName), []byte(mj), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(modJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	r, m := Check(dir)
	for _, f := range r.Findings {
		if f.Severity == Error {
			t.Fatalf("%s: %s", id, f)
		}
	}
	return m
}

// TestBundledMapBuilt: an "own" mod's bundled map is one of its levels (the manifest's level line without a variant,
// the map's files and catalog entry in the mod's own part, part of its version); a mod with rules gets a variant of it.
func TestBundledMapBuilt(t *testing.T) {
	g := madeUpGame(t)
	g.BuildMap = madeUpBundledBuild(t, g)
	m := modWithMap(t, "tm_own", `{"format": 1, "id": "tm_own", "title": "Own", "maps": "own"}`, "TM_Own", "tmown")
	b := build(t, m, g, Options{})
	if len(b.Levels) != 1 || b.Levels[0].Base != "TM_Own" || b.Levels[0].Kind != LevelBundled || b.Levels[0].Variant != "" {
		t.Fatalf("levels %+v", b.Levels)
	}
	if !strings.Contains(string(ManifestText([]Installed{b.Record()})), "level TM_Own - - -\n") {
		t.Errorf("the manifest:\n%s", ManifestText([]Installed{b.Record()}))
	}
	have := map[string]bool{}
	for _, f := range b.Source.Files {
		have[strings.ToLower(f.Name)] = true
	}
	if !have[strings.ToLower(mapc.AssetEntry("TM_Own.Level"))] || !have["images/32bit/tm_own_tags.tga"] {
		t.Errorf("the map's files aren't in the mod's part: %v", have)
	}
	entry := false
	for _, e := range b.Source.Entries {
		entry = entry || strings.EqualFold(e.Name, "TM_Own.Level")
	}
	if !entry {
		t.Errorf("no catalog entry for TM_Own.Level")
	}
	if b.Counts.BundledMaps != 1 {
		t.Errorf("counts %+v", b.Counts)
	}

	r := modWithMap(t, "tm_ownr", `{"format": 1, "id": "tm_ownr", "title": "Own Rules", "maps": "own",
		"rules": {"gold": {"start": 900}}}`, "TM_Own", "tmown")
	rb := build(t, r, g, Options{})
	if len(rb.Levels) != 1 || rb.Levels[0].Variant != "TM_Own_mod_tm_ownr" || rb.Levels[0].Scope != ScopeMod {
		t.Errorf("the rules mod's levels %+v", rb.Levels)
	}
}

// TestBundledMapNameClash: two mods bundling a map of one name can't both be in a copy (the merged catalog would hold
// two TM_Same.Level): the later mod (id order) is left out with a line naming the map and the other mod.
func TestBundledMapNameClash(t *testing.T) {
	g := madeUpGame(t)
	g.BuildMap = madeUpBundledBuild(t, g)
	a := modWithMap(t, "tm_a", `{"format": 1, "id": "tm_a", "title": "A", "maps": "own"}`, "TM_Same", "same")
	b := modWithMap(t, "tm_b", `{"format": 1, "id": "tm_b", "title": "B", "maps": "own"}`, "TM_Same", "sametoo")
	built, left, err := BuildSet([]Package{{Mod: a}, {Mod: b}}, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != "tm_a" || len(left) != 1 || left[0].ID != "tm_b" ||
		!strings.Contains(left[0].Why, "TM_Same") || !strings.Contains(left[0].Why, "tm_a") {
		t.Errorf("built %d, left %+v", len(built), left)
	}
}

// TestBundledMapShippedName: a bundled map named like one of the game's own levels can never be told apart from it:
// modc's check refuses the mod (maps.check, mapc's names.shipped in plain words).
func TestBundledMapShippedName(t *testing.T) {
	for _, name := range []string{"SM_Map_v5", "MM_Map_v3"} {
		dir := filepath.Join(t.TempDir(), "tm_ship")
		if err := os.MkdirAll(filepath.Join(dir, MapsDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile(filepath.Join(modsDir, "tm_maps", MapsDir, "TM_ModMap", mapc.FileName))
		if err != nil {
			t.Fatal(err)
		}
		mj := strings.Replace(string(src), `"name": "TM_ModMap"`, `"name": "`+name+`"`, 1)
		_ = os.WriteFile(filepath.Join(dir, MapsDir, name, mapc.FileName), []byte(mj), 0o644)
		_ = os.WriteFile(filepath.Join(dir, FileName), []byte(`{"format": 1, "id": "tm_ship", "title": "Ship", "maps": "own"}`), 0o644)
		r, _ := Check(dir)
		found := false
		for _, f := range r.Findings {
			if f.Rule == RuleMapsCheck && f.Severity == Error && strings.Contains(f.Message, "shipped level") {
				found = true
			}
		}
		if r.OK || !found {
			t.Errorf("%s: %+v", name, r.Findings)
		}
	}
}
