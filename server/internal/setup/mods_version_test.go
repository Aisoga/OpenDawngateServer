package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/snap"
)

// madeUpRecord is a record of the made-up copy's kinds written as the game's (assetdata's embedded types).
func madeUpRecord(t *testing.T, ts *assetdata.Types, name string, kv ...any) snap.File {
	t.Helper()
	o := assetdata.NewObject()
	for i := 0; i < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	b, err := ts.Write(ts.Type(name[strings.LastIndex(name, ".")+1:]), o, assetdata.WriteOptions{})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return snap.File{Name: mapc.AssetEntry(name), Data: b}
}

// TestModVerifierVersionWithFolderMapsAndSkins is MOD6FIX's R5 on the made-up copy: the version the delivery's verifier
// computes for a mod (a bare Setup: no Maps, no Skins, as launcher.defaultModVerifier's) equals the version the full
// setup computes for the same mod (customMods, the build that goes into the copy) with a folder map and a package skin
// installed. MOD2's rule: the version covers the mod's own records for the shipped and bundled content only; a folder
// map's or a package skin's variants are versioned on their own. The full setup's map and skin are made-up products
// (the made-up copy has no map sources or skin assets to build them from), put where the setup keeps its builds; the
// mods' builds show they were used (tm_ranks' variant of the folder map's Level, of the package skin's Noun).
func TestModVerifierVersionWithFolderMapsAndSkins(t *testing.T) {
	copyDir, m := modsCopy(t)
	mods := t.TempDir()
	ids := []string{"tm_ranks", "tm_rules"}
	for _, n := range ids {
		copyModFixture(t, mods, n)
	}
	maps := t.TempDir()
	b, err := os.ReadFile(filepath.Join(repoMaps, "CM_Ring", mapc.FileName))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(maps, "CM_Ring"), 0o755)
	os.WriteFile(filepath.Join(maps, "CM_Ring", mapc.FileName), b, 0o644)
	ts, err := assetdata.Embedded()
	if err != nil {
		t.Fatal(err)
	}

	full := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, Maps: maps, Skins: t.TempDir()}
	fm := full.mapsRead()
	if len(fm.pkgs) != 1 || fm.pkgs[0].Map.Name != "CM_Ring" {
		t.Fatalf("the maps folder: %+v %v", fm.pkgs, fm.left)
	}
	f := func(v float64) any { return float32(v) }
	full.maps.built["CM_Ring"] = snap.Pack([]snap.File{
		madeUpRecord(t, ts, "CM_Ring.Level", "levelSize", []any{f(500), f(500)}, "navMeshPathPlayer",
			"levels/CM_Ring/CM_Ring_Player.bfx", "tagMap", "images/32bit/CM_Ring_Tags.tga", "activeItems", "Made_Up.ItemSet",
			"levelUpTuning", "Tuning.LevelUpTuning", "rewardsTuning", "Tuning.RewardsTuning", "gameplayTuning",
			"Tuning.LevelGameplayTuning"),
		{Name: "images/32bit/CM_Ring_Tags.tga", Data: []byte("CM_Ring's tag image")}})
	noun := madeUpRecord(t, ts, "alpha_tm.Noun", "nounType", "creature", "playerClassData", "PC_Alpha.PlayerClass",
		"classAttributeData", "PC_Alpha.ClassAttributes", "collectionItem", "alpha_tm.CollectionItem", "skinName", "alpha_tm",
		"parentNoun", "PC_Alpha.Noun", "modelPath", "Heroes/made/made.bmdl")
	ghost := madeUpRecord(t, ts, "alpha_tm_DollGhost.Noun", "nounType", "creature", "modelPath", "Heroes/made/ghost9.bmdl")
	item := madeUpRecord(t, ts, "alpha_tm.CollectionItem", "type", "shaper skin", "catalogID", uint64(0x14000001),
		"parentAsset", "alpha_tm.Noun", "longName", "alpha_tm!0x00000001")
	full.skinBuilds = map[string]*skinBuild{copyDir: {built: &skinProducts{Names: []string{"alpha_tm"},
		Source: botprofiles.CatalogSource{Name: "custom skins", Files: []snap.File{noun, item, ghost},
			Entries: []botprofiles.CatalogEntry{{Name: "alpha_tm.Noun", Source: "Heroes/alpha/tm/models/alpha_tm.Noun",
				Tags: []string{"pc", "creature", "skin"}}, {Name: "alpha_tm.CollectionItem",
				Source: "Heroes/alpha/tm/models/alpha_tm.CollectionItem"}, {Name: "alpha_tm_DollGhost.Noun",
				Tags: []string{"creature", "npc"}}}}}}}

	built := full.customMods(copyDir)
	if built.err != nil || len(built.built) != len(ids) {
		t.Fatalf("the full setup's build: %v, left %+v", built.err, built.left)
	}
	want := map[string]string{}
	for _, bm := range built.built {
		want[bm.ID] = bm.Version
		if bm.ID != "tm_ranks" {
			continue
		}
		folderLevel, skin := false, false
		for _, l := range bm.Levels {
			folderLevel = folderLevel || l.Base == "CM_Ring"
		}
		for _, n := range bm.Nouns {
			skin = skin || n.Base == "alpha_tm"
		}
		if !folderLevel || !skin {
			t.Fatalf("the full setup's build didn't use the folder map (%v) or the package skin (%v): %+v %+v", folderLevel,
				skin, bm.Levels, bm.Nouns)
		}
	}
	verifierBuilds(t, &Setup{Out: &bytes.Buffer{}, Manifest: m}, copyDir, mods, ids, want)
	t.Logf("versions %v", want)
}
