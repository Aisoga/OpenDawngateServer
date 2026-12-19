package modc

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc/modctest"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// madeUpCopy writes modctest's made-up copy into a new folder.
func madeUpCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := modctest.Write(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// madeUpGame is the made-up copy as Build reads it.
func madeUpGame(t *testing.T) *Game {
	t.Helper()
	g, err := OpenCopy(madeUpCopy(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return g
}

// tempMod writes a mod folder with mod.json and checks it (it must pass).
func tempMod(t *testing.T, id, modJSON string) *Mod {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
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

func build(t *testing.T, m *Mod, g *Game, opt Options) *Built {
	t.Helper()
	b, err := Build(m, g, opt)
	if err != nil {
		t.Fatal(err)
	}
	if Errors(b.Findings) > 0 {
		t.Fatalf("%s: %v", m.ID, b.Findings)
	}
	return b
}

// record is a built record read back with its class's table.
func record(t *testing.T, b *Built, asset string) *assetdata.Object {
	t.Helper()
	for _, f := range b.Source.Files {
		if strings.EqualFold(f.Name, mapc.AssetEntry(asset)) {
			ts, _ := assetdata.Embedded()
			o, err := ts.ParseExact(ts.Type(classOf(asset)), f.Data)
			if err != nil {
				t.Fatalf("%s: %v", asset, err)
			}
			return o
		}
	}
	t.Fatalf("the build has no %s", asset)
	return nil
}

func hasFile(b *Built, name string) bool {
	for _, f := range b.Source.Files {
		if strings.EqualFold(f.Name, name) {
			return true
		}
	}
	return false
}

func entry(b *Built, name string) (botprofiles.CatalogEntry, bool) {
	for _, e := range b.Source.Entries {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return botprofiles.CatalogEntry{}, false
}

func f32(o *assetdata.Object, k string) float64 { return assetdata.Num(mustGet(o, k)) }

// TestBuildLevelsMadeUp is R1 (a): tm_ranks' variant Level of SM_Map_v5 (the copy has no MM_Map_v3): its record
// keeps the base's file paths and names its own LevelUpTuning with the levelling block (6 and 4 ranks, rankgate's
// words, the points), the other tunings stay the base's, and it carries copies of the tag files.
func TestBuildLevelsMadeUp(t *testing.T) {
	b := build(t, checkGood(t, "tm_ranks"), madeUpGame(t), Options{})
	if len(b.Levels) != 1 || b.Levels[0].Variant != "SM_Map_v5_mod_tm_ranks" || b.Levels[0].Scope != ScopeMod ||
		b.Levels[0].LevelID != LevelID("SM_Map_v5_mod_tm_ranks") {
		t.Fatalf("levels %+v", b.Levels)
	}
	lv := record(t, b, "SM_Map_v5_mod_tm_ranks.Level")
	for k, want := range map[string]string{"levelUpTuning": "SM_Map_v5_mod_tm_ranks.LevelUpTuning",
		"gameplayTuning": "Tuning.LevelGameplayTuning", "rewardsTuning": "Tuning.RewardsTuning",
		"tagMap": "images/32bit/SM_Map_v5_Tags.tga", "navMeshPathPlayer": "levels/SM_Map_v5/SM_Map_v5_Player.bfx"} {
		if got := text(lv, k); got != want {
			t.Errorf("the variant Level's %s is %q, want %q", k, got, want)
		}
	}
	tu := record(t, b, "SM_Map_v5_mod_tm_ranks.LevelUpTuning")
	for k, want := range map[string]float64{"maxAbilityRank": 6, "maxUltimateRank": 4, "abilityRankFrequency": 0x20002,
		"ultimateRankFrequency": 0x10005} {
		if got := f32(tu, k); got != want {
			t.Errorf("LevelUpTuning %s = %v, want %v", k, got, want)
		}
	}
	levels := mustGet(tu, "Level").([]any)
	for lv := 1; lv <= 20; lv++ {
		want := 1.0
		if lv == 1 || lv%5 == 0 {
			want = 0
		}
		e := levels[lv].(*assetdata.Object)
		if got := f32(e, "abilityPointsGranted"); got != want {
			t.Errorf("level %d: %v points, want %v", lv, got, want)
		}
		if got := f32(e, "xpRequired"); got != float64(lv*100) {
			t.Errorf("level %d: xp %v changed", lv, got)
		}
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{"images/32bit/SM_Map_v5_mod_tm_ranks_Tags.tga", modctest.TagImage}, {"levels/SM_Map_v5_mod_tm_ranks/SM_Map_v5_mod_tm_ranks.tags", modctest.Tags}} {
		found := false
		for _, x := range b.Source.Files {
			if x.Name == f.name {
				found = bytes.Equal(x.Data, f.data)
			}
		}
		if !found {
			t.Errorf("no copy of the tag file %s", f.name)
		}
	}
	if hasFile(b, "levels/SM_Map_v5_mod_tm_ranks/SM_Map_v5_mod_tm_ranks.bpvs") {
		t.Errorf("a .bpvs the base hasn't")
	}
	e, ok := entry(b, "SM_Map_v5_mod_tm_ranks.Level")
	if !ok || e.Source != "Levels/SM_Map_v5/SM_Map_v5_mod_tm_ranks.Level" || e.Base != "" {
		t.Errorf("the Level's catalog entry %+v", e)
	}
}

// TestBuildNounsMadeUp is R1 (b) and (c): every shaper a player picks gets a variant PlayerClass (tm_ranks has an
// abilities block) and ClassAttributes (the health rule, then the edits), each of its Nouns a variant naming them,
// the ghost's copy where the base has one and a hidden collection item; the testing-only shaper none.
func TestBuildNounsMadeUp(t *testing.T) {
	b := build(t, checkGood(t, "tm_ranks"), madeUpGame(t), Options{})
	var got []string
	for _, n := range b.Nouns {
		got = append(got, n.Base+">"+n.Variant+":"+n.Scope)
	}
	want := "alpha>alpha_mod_tm_ranks:mod alpha_nine>alpha_nine_mod_tm_ranks:mod doll>doll_mod_tm_ranks:mod"
	if strings.Join(got, " ") != want {
		t.Fatalf("nouns %v, want %s", got, want)
	}
	c := b.Counts
	if c.PlayerClasses != 2 || c.ClassAttributes != 2 || c.Nouns != 3 || c.Ghosts != 2 || c.Items != 3 {
		t.Errorf("counts %+v", c)
	}
	ca := record(t, b, "PC_Alpha_mod_tm_ranks.ClassAttributes")
	base, per := 1.2*modctest.AlphaBaseHealth, modctest.AlphaPerLevel-0.2*modctest.AlphaBaseHealth/19.0
	if math.Abs(f32(ca, "baseHealth")-base) > 1e-3 || math.Abs(f32(ca, "healthPerLevel")-per) > 1e-3 {
		t.Errorf("alpha's health %v + %v, want %v + %v", f32(ca, "baseHealth"), f32(ca, "healthPerLevel"), base, per)
	}
	if lv20 := f32(ca, "baseHealth") + 19*f32(ca, "healthPerLevel"); math.Abs(lv20-(modctest.AlphaBaseHealth+19*modctest.AlphaPerLevel)) > 1e-2 {
		t.Errorf("alpha's level-20 health %v isn't classic's", lv20)
	}
	if f32(ca, "basePower") != 10 || math.Abs(f32(ca, "baseMovementSpeed")-modctest.AlphaSpeed*1.05) > 1e-5 {
		t.Errorf("alpha's edits: power %v, speed %v", f32(ca, "basePower"), f32(ca, "baseMovementSpeed"))
	}
	dca := record(t, b, "PC_Doll_mod_tm_ranks.ClassAttributes")
	if f32(dca, "basePower") != 10 || math.Abs(f32(dca, "baseHealth")-1.2*modctest.DollBaseHealth) > 1e-3 {
		t.Errorf("doll's attributes %v %v", f32(dca, "basePower"), f32(dca, "baseHealth"))
	}
	pc := record(t, b, "PC_Alpha_mod_tm_ranks.PlayerClass")
	if text(pc, "specialAbility1") != "ability_Alpha_Q" {
		t.Errorf("without the hook the keys stay the base's: %q", text(pc, "specialAbility1"))
	}
	for _, n := range []string{"alpha_mod_tm_ranks", "alpha_nine_mod_tm_ranks"} {
		o := record(t, b, n+".Noun")
		if text(o, "playerClassData") != "PC_Alpha_mod_tm_ranks.PlayerClass" ||
			text(o, "classAttributeData") != "PC_Alpha_mod_tm_ranks.ClassAttributes" || text(o, "parentNoun") != "PC_Alpha.Noun" {
			t.Errorf("%s: %s %s %s", n, text(o, "playerClassData"), text(o, "classAttributeData"), text(o, "parentNoun"))
		}
		it := record(t, b, n+".CollectionItem")
		if uint32(f32(it, "catalogID")) != VariantCatalogID(n) || text(it, "parentAsset") != n+".Noun" ||
			mustGet(it, "type") != "shaper skin" || !strings.HasPrefix(text(it, "longName"), n+"!") {
			t.Errorf("%s's item: %v", n, assetdata.AppendJSON(nil, it))
		}
		if !hasFile(b, mapc.AssetEntry(n+GhostSuffix+".Noun")) {
			t.Errorf("%s has no ghost", n)
		}
		e, _ := entry(b, n+".Noun")
		if strings.Join(e.Tags, ",") != "pc,creature,skin" || !strings.HasSuffix(e.Source, "/"+n+".Noun") {
			t.Errorf("%s's entry %+v", n, e)
		}
	}
	if hasFile(b, mapc.AssetEntry("doll_mod_tm_ranks"+GhostSuffix+".Noun")) {
		t.Errorf("a ghost for doll, whose base has none")
	}
	// doll has no skin item of its own: its hidden item copies the build's newest (alpha_nine's layout)
	if it := record(t, b, "doll_mod_tm_ranks.CollectionItem"); text(it, "parentAsset") != "doll_mod_tm_ranks.Noun" {
		t.Errorf("doll's item %v", assetdata.AppendJSON(nil, it))
	}
	for _, f := range b.Source.Files {
		if strings.Contains(strings.ToLower(f.Name), "proto") {
			t.Errorf("a variant of the testing-only shaper: %s", f.Name)
		}
	}
}

// TestScriptHook is R2: the hook's variant keys in the variant PlayerClass; a shaper whose scripts have no variant
// keeps the base PlayerClass (no abilities block), and without the hook nothing changes.
func TestScriptHook(t *testing.T) {
	g := madeUpGame(t)
	m := tempMod(t, "tm_hook", `{"format": 1, "id": "tm_hook", "title": "Hook", "shapers": {"edits": [{"shapers": ["alpha"], "member": "basePower", "set": 7}]}}`)
	hook := func(base string) (string, bool) {
		if base == "ability_Alpha_Q" || base == "modifier_Alpha_Passive" {
			return VariantName(base, "tm_hook"), true
		}
		return "", false
	}
	b := build(t, m, g, Options{Scripts: hook})
	pc := record(t, b, "PC_Alpha_mod_tm_hook.PlayerClass")
	if text(pc, "specialAbility1") != "ability_Alpha_Q_mod_tm_hook" || text(pc, "passiveAbility") != "modifier_Alpha_Passive_mod_tm_hook" ||
		text(pc, "specialAbility2") != "ability_Alpha_W" || text(pc, "basicAbility") != "ability_Alpha_Basic" {
		t.Errorf("the variant PlayerClass: %v", assetdata.AppendJSON(nil, pc))
	}
	if b.Counts.ScriptKeys != 2 || b.Counts.PlayerClasses != 1 || b.Counts.ClassAttributes != 1 {
		t.Errorf("counts %+v", b.Counts)
	}
	if len(b.Nouns) != 2 { // alpha's two; doll changes nothing (its edit selects alpha only, no variant script)
		t.Errorf("nouns %+v", b.Nouns)
	}
	// without the hook: the variant ClassAttributes only, the Nouns name the base PlayerClass
	b = build(t, m, madeUpGame(t), Options{})
	if b.Counts.PlayerClasses != 0 || b.Counts.ClassAttributes != 1 {
		t.Errorf("without the hook: %+v", b.Counts)
	}
	if n := record(t, b, "alpha_mod_tm_hook.Noun"); text(n, "playerClassData") != "PC_Alpha.PlayerClass" ||
		text(n, "classAttributeData") != "PC_Alpha_mod_tm_hook.ClassAttributes" {
		t.Errorf("the Noun names %s, %s", text(n, "playerClassData"), text(n, "classAttributeData"))
	}
	// a hook that gives the base's own key changes nothing
	b = build(t, tempMod(t, "tm_hook2", `{"format": 1, "id": "tm_hook2", "title": "Hook"}`), madeUpGame(t),
		Options{Scripts: func(base string) (string, bool) { return base, true }})
	if len(b.Nouns) != 0 || b.Counts.PlayerClasses != 0 {
		t.Errorf("a hook of no variants built %+v", b.Counts)
	}
}

// TestRulesOnly is R3: a rules-only mod builds Levels only (its tunings), and a mod whose rules change no tuning
// (a victory) builds no Level variant: the manifest's level line has none.
func TestRulesOnly(t *testing.T) {
	b := build(t, checkGood(t, "tm_rules"), madeUpGame(t), Options{})
	if len(b.Nouns) != 0 || b.Counts.PlayerClasses+b.Counts.ClassAttributes+b.Counts.Items != 0 {
		t.Errorf("a rules-only mod built shaper records: %+v", b.Counts)
	}
	if len(b.Levels) != 1 || b.Levels[0].Variant == "" || b.Counts.Tunings != 2 {
		t.Fatalf("levels %+v, counts %+v", b.Levels, b.Counts)
	}
	lv := record(t, b, "SM_Map_v5_mod_tm_rules.Level")
	if text(lv, "rewardsTuning") != "Tuning.RewardsTuning" || text(lv, "gameplayTuning") != "SM_Map_v5_mod_tm_rules.LevelGameplayTuning" {
		t.Errorf("the variant names %s, %s", text(lv, "rewardsTuning"), text(lv, "gameplayTuning"))
	}
	if gt := record(t, b, "SM_Map_v5_mod_tm_rules.LevelGameplayTuning"); f32(gt, "deathTimeBase") != 8 || f32(gt, "minionSpawnDelay1") != 60 {
		t.Errorf("gameplay %v", assetdata.AppendJSON(nil, gt))
	}
	tu := record(t, b, "SM_Map_v5_mod_tm_rules.LevelUpTuning")
	if xp := f32(mustGet(tu, "Level").([]any)[3].(*assetdata.Object), "xpRequired"); xp != 200 { // 300 / 1.5
		t.Errorf("xp %v", xp)
	}
	if f32(tu, "maxAbilityRank") != 5 || f32(tu, "abilityRankFrequency") != 2 {
		t.Errorf("a rules-only mod changed the ranks")
	}
	v := build(t, tempMod(t, "tm_win", `{"format": 1, "id": "tm_win", "title": "Win", "rules": {"victory": {"kills": 15}}}`),
		madeUpGame(t), Options{})
	if len(v.Levels) != 1 || v.Levels[0].Variant != "" || len(v.Source.Files) != 0 {
		t.Errorf("a victory-only mod built %+v, %d files", v.Levels, len(v.Source.Files))
	}
	if !strings.Contains(string(ManifestText([]Installed{v.Record()})), "level SM_Map_v5 - - -\n") {
		t.Errorf("the manifest:\n%s", ManifestText([]Installed{v.Record()}))
	}
}

// madeUpFolderMap is a folder map's archive for the made-up copy: a Level like SM_Map_v5's named CM_Made with its
// own tag image, on SM_Map_v5's tuning with the map's own respawn.
func madeUpFolderMap(t *testing.T, g *Game) FolderMap {
	t.Helper()
	if err := g.load(); err != nil {
		t.Fatal(err)
	}
	lv, _, err := g.shipped("SM_Map_v5.Level")
	if err != nil {
		t.Fatal(err)
	}
	lv.Set("tagMap", "images/32bit/CM_Made_Tags.tga")
	lvBin, err := g.write("CM_Made.Level", lv, nil)
	if err != nil {
		t.Fatal(err)
	}
	base := 4.0
	m := &mapc.Map{Name: "CM_Made", Tag: "made", Tuning: "SM_Map_v5", Environment: "SM_Map_v5",
		Rules: &mapc.Rules{Respawn: &mapc.RespawnRules{Base: &base}}}
	gt, _, _ := g.shipped("Tuning.LevelGameplayTuning")
	_ = mapc.ApplyRules(g.ts.Type("LevelGameplayTuning"), gt, m.Rules)
	gtBin, err := g.write("CM_Made.LevelGameplayTuning", gt, nil)
	if err != nil {
		t.Fatal(err)
	}
	lv.Set("gameplayTuning", "CM_Made.LevelGameplayTuning")
	if lvBin, err = g.write("CM_Made.Level", lv, nil); err != nil {
		t.Fatal(err)
	}
	arch := snap.Pack([]snap.File{{Name: mapc.AssetEntry("CM_Made.Level"), Data: lvBin},
		{Name: mapc.AssetEntry("CM_Made.LevelGameplayTuning"), Data: gtBin},
		{Name: "images/32bit/CM_Made_Tags.tga", Data: []byte("CM_Made's tag image")}})
	return FolderMap{Map: m, Archive: arch}
}

// madeUpSkins is a package skin of alpha as the setup's skins build gives it: its Noun, ghost and item.
func madeUpSkins(t *testing.T, g *Game) *botprofiles.CatalogSource {
	t.Helper()
	if err := g.load(); err != nil {
		t.Fatal(err)
	}
	n, nb, _ := g.shipped("alpha_nine.Noun")
	n.Set("skinName", "alpha_tm")
	nBin, err := g.write("alpha_tm.Noun", n, nb)
	if err != nil {
		t.Fatal(err)
	}
	_, ghost, _ := g.shipped("alpha_nine_DollGhost.Noun")
	it, ib, _ := g.shipped("alpha_nine.CollectionItem")
	it.Set("catalogID", uint64(0x14000001))
	it.Set("parentAsset", "alpha_tm.Noun")
	iBin, err := g.write("alpha_tm.CollectionItem", it, ib)
	if err != nil {
		t.Fatal(err)
	}
	return &botprofiles.CatalogSource{Name: "custom skins", Files: []snap.File{
		{Name: mapc.AssetEntry("alpha_tm.Noun"), Data: nBin}, {Name: mapc.AssetEntry("alpha_tm.CollectionItem"), Data: iBin},
		{Name: mapc.AssetEntry("alpha_tm_DollGhost.Noun"), Data: ghost}},
		Entries: []botprofiles.CatalogEntry{{Name: "alpha_tm.Noun", Source: "Heroes/alpha/tm/models/alpha_tm.Noun",
			Tags: []string{"pc", "creature", "skin"}}, {Name: "alpha_tm.CollectionItem", Source: "Heroes/alpha/tm/models/alpha_tm.CollectionItem"},
			{Name: "alpha_tm_DollGhost.Noun", Tags: []string{"creature", "npc"}}}}
}

// TestFolderMapsAndSkins is R1's folder maps and package skins with R5's rule: their variants are versioned on their
// own (the manifest line's SHA-256) and the mod's version is the same with or without them.
func TestFolderMapsAndSkins(t *testing.T) {
	m := checkGood(t, "tm_ranks")
	plain := build(t, m, madeUpGame(t), Options{})
	g := madeUpGame(t)
	g.Maps = []FolderMap{madeUpFolderMap(t, g)}
	g.Skins = madeUpSkins(t, g)
	b := build(t, m, g, Options{})
	if b.Version != plain.Version {
		t.Errorf("the version changes with a folder map and a package skin: %s, %s", b.Version, plain.Version)
	}
	if len(b.Levels) != 2 || b.Levels[1].Base != "CM_Made" || b.Levels[1].Kind != LevelFolder || !sumRE.MatchString(b.Levels[1].Scope) {
		t.Fatalf("levels %+v", b.Levels)
	}
	lv := record(t, b, "CM_Made_mod_tm_ranks.Level")
	if text(lv, "gameplayTuning") != "CM_Made.LevelGameplayTuning" || text(lv, "levelUpTuning") != "CM_Made_mod_tm_ranks.LevelUpTuning" {
		t.Errorf("the folder map's variant names %s, %s", text(lv, "gameplayTuning"), text(lv, "levelUpTuning"))
	}
	if !hasFile(b, "images/32bit/CM_Made_mod_tm_ranks_Tags.tga") {
		t.Errorf("no copy of the folder map's tag image")
	}
	e, _ := entry(b, "CM_Made_mod_tm_ranks.Level")
	if e.Source != "Levels/CM_Made/CM_Made_mod_tm_ranks.Level" {
		t.Errorf("entry %+v", e)
	}
	var skin *NounVariant
	for i, n := range b.Nouns {
		if n.Base == "alpha_tm" {
			skin = &b.Nouns[i]
		}
	}
	if skin == nil || skin.Variant != "alpha_tm_mod_tm_ranks" || !sumRE.MatchString(skin.Scope) {
		t.Fatalf("the package skin's variant: %+v", b.Nouns)
	}
	if o := record(t, b, "alpha_tm_mod_tm_ranks.Noun"); text(o, "playerClassData") != "PC_Alpha_mod_tm_ranks.PlayerClass" {
		t.Errorf("the skin's variant names %s", text(o, "playerClassData"))
	}
	if !hasFile(b, mapc.AssetEntry("alpha_tm_mod_tm_ranks_DollGhost.Noun")) {
		t.Errorf("the skin's variant has no ghost")
	}
	// a folder map whose tunings the mod doesn't change (rules on another member) and the map's own rules: merged
	r := build(t, tempMod(t, "tm_gold", `{"format": 1, "id": "tm_gold", "title": "Gold", "rules": {"gold": {"start": 900}}}`), g, Options{})
	if len(r.Levels) != 2 || r.Levels[1].Variant == "" {
		t.Fatalf("levels %+v", r.Levels)
	}
	cm := record(t, r, "CM_Made_mod_tm_gold.Level")
	if text(cm, "gameplayTuning") != "CM_Made.LevelGameplayTuning" || text(cm, "rewardsTuning") != "CM_Made_mod_tm_gold.RewardsTuning" {
		t.Errorf("the merged rules: %s %s", text(cm, "gameplayTuning"), text(cm, "rewardsTuning"))
	}
	// maps "own" plays on no map of this copy
	if o, err := Build(tempMod(t, "tm_list", `{"format": 1, "id": "tm_list", "title": "List", "maps": ["made"], "rules": {"gold": {"start": 900}}}`), g, Options{}); err != nil || len(o.Levels) != 1 || o.Levels[0].Base != "CM_Made" {
		t.Errorf("a list of one map's tag: %v %+v", err, o.Levels)
	}
}

// TestBuildDeterministic is R5 (A3): a mod's build is byte for byte the same twice on one copy and on a second copy
// with the same files, and so is its version.
func TestBuildDeterministic(t *testing.T) {
	m := checkGood(t, "tm_ranks")
	g := madeUpGame(t)
	first := build(t, m, g, Options{})
	second := build(t, m, g, Options{})
	other := build(t, checkGood(t, "tm_ranks"), madeUpGame(t), Options{})
	for _, b := range []*Built{second, other} {
		if b.Version != first.Version {
			t.Errorf("version %s, the first build's %s", b.Version, first.Version)
		}
		x, _ := json.Marshal(first.Source)
		y, _ := json.Marshal(b.Source)
		if !bytes.Equal(x, y) {
			t.Errorf("the builds differ")
		}
	}
	if !sumRE.MatchString(first.Version) {
		t.Errorf("version %q", first.Version)
	}
	// the version follows the mod and the extra files
	extra := Options{Extra: []ExtraFile{{Rel: "game/Data/DG_Mod_tm_ranks.package", Data: []byte("made-up scripts")}}}
	if b := build(t, m, g, extra); b.Version == first.Version {
		t.Errorf("an extra file doesn't change the version")
	}
	m2 := checkGood(t, "tm_ranks")
	m2.Title = "Other"
	if b := build(t, m2, g, Options{}); b.Version == first.Version {
		t.Errorf("another mod.json gives the same version")
	}
}

// TestSafety is R7: a build refuses an output a shipped archive holds, a shipped name in the mod's suffix, an extra
// file outside the mod's prefix; BuildSet leaves out a mod whose variants' catalog ids collide with an earlier mod's
// or a package skin's.
func TestSafety(t *testing.T) {
	m := checkGood(t, "tm_ranks")
	withShipped := func(files ...testgame.SnapFile) *Game {
		dir := madeUpCopy(t)
		if err := os.WriteFile(filepath.Join(dir, "game", "Data", "Extra.snap"), testgame.Snap(files), 0o644); err != nil {
			t.Fatal(err)
		}
		g, err := OpenCopy(dir, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { g.Close() })
		return g
	}
	rules := func(b *Built) string {
		var out []string
		for _, f := range b.Findings {
			if f.Severity == Error {
				out = append(out, f.Rule)
			}
		}
		return strings.Join(out, ",")
	}
	for _, c := range []struct {
		name string
		file string
		want string
	}{
		{"an output path", "images/32bit/SM_Map_v5_mod_tm_ranks_Tags.tga", RuleBuildShipped},
		{"a shipped name in the suffix", "textures/stone_mod_tm_ranks.dds", RuleBuildSuffix},
		{"a shipped record", "AssetData/Binary/alpha_mod_tm_ranks.Noun.bin", RuleBuildShipped + "," + RuleBuildSuffix},
	} {
		b, err := Build(m, withShipped(testgame.SnapFile{Name: c.file, Data: []byte("x")}), Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := rules(b); got != c.want || b.Version != "" || len(b.Source.Files) != 0 {
			t.Errorf("%s: findings %s, want %s (version %q)", c.name, got, c.want, b.Version)
		}
	}
	for _, rel := range []string{"game/Data/DG_Mod_other.package", "game/Data/Scripts.package", "game/DG_Mod_tm_ranks.package",
		"game/Data/DG_Mod_tm_ranks_x.package", "game/Data/DG_Mod_tm_ranks.snap"} {
		b, err := Build(m, madeUpGame(t), Options{Extra: []ExtraFile{{Rel: rel, Data: []byte("x")}}})
		if err != nil {
			t.Fatal(err)
		}
		if rules(b) != RuleBuildExtra {
			t.Errorf("extra file %s: %s", rel, rules(b))
		}
	}
	for _, rel := range []string{"game/Data/DG_Mod_tm_ranks.package", "game/Data/DG_Mod_tm_ranks-lua.package"} {
		build(t, m, madeUpGame(t), Options{Extra: []ExtraFile{{Rel: rel, Data: []byte("x")}}})
	}
	// two mods whose variant Nouns share a catalog id (found by a search: alpha_mod_tm_c3226 and alpha_mod_tm_c23400)
	mk := func(id string) Package {
		return Package{Mod: tempMod(t, id, `{"format": 1, "id": "`+id+`", "title": "C", "shapers": {"health": {"level1": 1.1}}}`)}
	}
	built, left, err := BuildSet([]Package{mk("tm_c23400"), mk("tm_c3226")}, madeUpGame(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != "tm_c23400" || len(left) != 1 || left[0].ID != "tm_c3226" ||
		!strings.Contains(left[0].Why, "share catalog id") {
		t.Errorf("built %d, left %+v", len(built), left)
	}
	// a package skin whose item has a variant's id
	g := madeUpGame(t)
	g.Skins = madeUpSkins(t, g)
	g2 := *g
	it, ib, _ := g.shipped("alpha_nine.CollectionItem")
	it.Set("catalogID", uint64(VariantCatalogID("alpha_mod_tm_ranks")))
	bin, _ := g.write("alpha_tm.CollectionItem", it, ib)
	skins := *g.Skins
	skins.Files = append([]snap.File(nil), skins.Files...)
	skins.Files[1].Data = bin
	g2.Skins = &skins
	built, left, err = BuildSet([]Package{{Mod: m}}, &g2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 0 || len(left) != 1 || !strings.Contains(left[0].Why, "alpha_tm.CollectionItem") {
		t.Errorf("a skin's id: built %d, left %+v", len(built), left)
	}
}

// TestLimits is R7's limits: each one refuses a build above it.
func TestLimits(t *testing.T) {
	for _, c := range []Counts{{Levels: MaxLevels + 1}, {Levels: MaxLevels, BundledMaps: 1}, {Nouns: MaxNouns + 1},
		{Bytes: MaxBuildBytes + 1}} {
		b := &builder{m: &Mod{ID: "tm_x"}, g: &Game{}, counts: c}
		b.checks(&part{})
		if Errors(b.fs) != 1 || b.fs[0].Rule != RuleBuildLimit {
			t.Errorf("%+v: %v", c, b.fs)
		}
	}
	b := &builder{m: &Mod{ID: "tm_x"}, g: &Game{}, counts: Counts{Levels: MaxLevels, Nouns: MaxNouns, Bytes: MaxBuildBytes}}
	b.checks(&part{})
	if len(b.fs) != 0 {
		t.Errorf("at the limits: %v", b.fs)
	}
	m := checkGood(t, "tm_ranks")
	big := Options{Extra: []ExtraFile{{Rel: "game/Data/DG_Mod_tm_ranks.package", Data: make([]byte, MaxExtraBytes+1)}}}
	if r, err := Build(m, madeUpGame(t), big); err != nil || Errors(r.Findings) != 1 || r.Findings[0].Rule != RuleBuildLimit {
		t.Errorf("a big extra file: %v %v", err, r.Findings)
	}
	var many []ExtraFile
	for i := 0; i <= MaxExtraFiles; i++ {
		many = append(many, ExtraFile{Rel: "game/Data/DG_Mod_tm_ranks-p" + strings.Repeat("x", i%20) + string(rune('a'+i%26)) + ".package", Data: []byte{1}})
	}
	if r, err := Build(m, madeUpGame(t), Options{Extra: many}); err != nil || Errors(r.Findings) == 0 {
		t.Errorf("%d extra files: %v", len(many), err)
	}
	var pkgs []Package
	for i := 0; i <= MaxInstalledMods; i++ {
		id := "tm_n" + string(rune('a'+i))
		pkgs = append(pkgs, Package{Mod: tempMod(t, id, `{"format": 1, "id": "`+id+`", "title": "N", "rules": {"gold": {"start": 600}}}`)})
	}
	built, left, err := BuildSet(pkgs, madeUpGame(t), nil)
	if err != nil || len(built) != MaxInstalledMods || len(left) != 1 {
		t.Errorf("%d mods: built %d, left %+v, %v", len(pkgs), len(built), left, err)
	}
}

// TestBundledSkinsWarning: a mod that bundles skins builds with a warning (mod.skins-unbuilt), the skins left out.
func TestBundledSkinsWarning(t *testing.T) {
	m := checkGood(t, "tm_maps")
	m.Bundled.Maps = nil // the made-up copy can't build maps: only the skins' warning here (TestRealBundled builds it)
	m.Maps = &MapSet{Mode: MapsAll}
	b := build(t, m, madeUpGame(t), Options{})
	if len(b.Findings) != 1 || b.Findings[0].Rule != RuleSkinsUnbuilt || b.Findings[0].Severity != Warning {
		t.Errorf("findings %v", b.Findings)
	}
}

// TestShapersUnknown: an edit naming a shaper the copy doesn't have is an error.
func TestShapersUnknown(t *testing.T) {
	m := tempMod(t, "tm_who", `{"format": 1, "id": "tm_who", "title": "Who", "shapers": {"edits": [{"shapers": ["alpha", "nobody"], "member": "basePower", "scale": 2}]}}`)
	b, err := Build(m, madeUpGame(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if Errors(b.Findings) != 1 || b.Findings[0].Rule != RuleShapersUnknown || !strings.Contains(b.Findings[0].Message, "nobody") {
		t.Errorf("findings %v", b.Findings)
	}
}
