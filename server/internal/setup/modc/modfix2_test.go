package modc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/mapc"
)

// MODFIX2: the compiler against a hostile package (safety.go).

// fnvSearch finds a middle text (7 of a-z and 0-9) such that FNV-1 (32 bit, of the lower-cased text, as
// content.AssetID and ScriptKey hash) of prefix + middle + suffix is target: a meet in the middle, 3 characters
// forward from prefix's state and 4 backward from target through suffix (FNV-1's multiply is invertible). The
// reviewer's "FNV-1 is reversible; seconds of search".
func fnvSearch(t *testing.T, prefix, suffix string, target uint32) string {
	t.Helper()
	const p, alpha = uint32(0x01000193), "abcdefghijklmnopqrstuvwxyz0123456789"
	inv := p // p's inverse mod 2^32 (Newton)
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
					// middle = x y z + a b c d: back from end through d, c, b, a
					h := back(back(back(back(end, d), c), b), a)
					if x, ok := fwd[h]; ok {
						return x + string([]byte{a, b, c, d})
					}
				}
			}
		}
	}
	t.Fatalf("no text found for %08X", target)
	return ""
}

const levelRules = `"rules": {"respawn": {"base": 8}}`

// modJSON is a mod.json with the given blocks (comma-separated JSON members, may be "").
func modJSON(id, title, blocks string) string {
	if blocks != "" {
		blocks = ", " + blocks
	}
	return fmt.Sprintf(`{"format": 1, "id": %q, "title": %q%s}`, id, title, blocks)
}

func hasRule(fs []Finding, rule string) bool {
	for _, f := range fs {
		if f.Rule == rule && f.Severity == Error {
			return true
		}
	}
	return false
}

// TestIDCollisionShipped (R1, the review's F1): a mod whose id is searched so that its SM_Map_v5 variant's asset id is
// SM_Map_v5.Level's own (0x946D41FE, the id the client's custom-game dialog sends) passes Check and is refused by its
// build with build.id-collision, naming both names. Before MODFIX2 it built.
func TestIDCollisionShipped(t *testing.T) {
	target := content.AssetID("SM_Map_v5.Level")
	if target != 0x946D41FE {
		t.Fatalf("SM_Map_v5.Level's id %08X", target)
	}
	id := "tm" + fnvSearch(t, "SM_Map_v5_mod_tm", ".Level", target)
	if got := LevelID(VariantName("SM_Map_v5", id)); got != target {
		t.Fatalf("the search: %s gives %08X", id, got)
	}
	g := madeUpGame(t)
	m := tempMod(t, id, modJSON(id, "Hostile", levelRules))
	b, err := Build(m, g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasRule(b.Findings, RuleBuildIDCollision) {
		t.Fatalf("mod %s: not refused: %v", id, b.Findings)
	}
	for _, f := range b.Findings {
		if f.Rule == RuleBuildIDCollision && !(strings.Contains(f.Message, "SM_Map_v5_mod_"+id+".Level") &&
			strings.Contains(f.Message, "SM_Map_v5.Level")) {
			t.Errorf("the message doesn't name both: %s", f.Message)
		}
	}
	t.Logf("mod %s: %v", id, b.Findings)
}

// TestIDCollisionBundledMap (R1): a bundled map whose name is searched so that its Level has SM_Map_v5.Level's id is
// refused the same way.
func TestIDCollisionBundledMap(t *testing.T) {
	name := "TM_" + fnvSearch(t, "TM_", ".Level", 0x946D41FE)
	if LevelID(name) != 0x946D41FE {
		t.Fatalf("the search: %s", name)
	}
	g := madeUpGame(t)
	g.BuildMap = madeUpBundledBuild(t, g)
	m := modWithMap(t, "tm_idmap", modJSON("tm_idmap", "Id Map", `"maps": "own"`), name, "tmidmap")
	b, err := Build(m, g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasRule(b.Findings, RuleBuildIDCollision) {
		t.Fatalf("the map %s: not refused: %v", name, b.Findings)
	}
}

// mergeOK says whether the made-up copy's shared archive's catalog merges with the sources (the classic archive's
// step: botprofiles.Build's merge with the bot profiles first).
func mergeOK(t *testing.T, g *Game, srcs ...botprofiles.CatalogSource) error {
	t.Helper()
	cat, err := g.assetFile(botprofiles.Catalog)
	if err != nil {
		t.Fatal(err)
	}
	_, err = botprofiles.MergeCatalog(cat, botprofiles.SortSources(append([]botprofiles.CatalogSource{
		botprofiles.ProfileEntries()}, srcs...)))
	return err
}

// TestIDCollisionTwoMods (R1, addition 3): two mods whose SM_Map_v5 variants share an asset id: the later is left out
// with build.id-collision and a reason that names the earlier by its title; the earlier and classic build.
func TestIDCollisionTwoMods(t *testing.T) {
	first := "tm_first"
	later := "tm" + fnvSearch(t, "SM_Map_v5_mod_tm", ".Level", LevelID(VariantName("SM_Map_v5", first)))
	g := madeUpGame(t)
	pkgs := []Package{{Mod: tempMod(t, first, modJSON(first, "Honest Mod", levelRules))},
		{Mod: tempMod(t, later, modJSON(later, "Hostile", levelRules))}}
	built, left, err := BuildSet(pkgs, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != first || len(left) != 1 || left[0].ID != later {
		t.Fatalf("built %d, left %+v", len(built), left)
	}
	if title, ok := TogetherWith(left[0].Why); !ok || title != "Honest Mod" {
		t.Errorf("the reason doesn't name the other mod: %q", left[0].Why)
	}
	if err := mergeOK(t, g, built[0].Source); err != nil {
		t.Errorf("classic with the earlier mod: %v", err)
	}
	// MergeCatalog itself refuses the two together (the backstop for every source)
	b2, err := Build(pkgs[1].Mod, g, Options{})
	if err != nil || Errors(b2.Findings) > 0 {
		t.Fatalf("the later alone: %v %v", err, b2.Findings)
	}
	if err := mergeOK(t, g, built[0].Source, b2.Source); err == nil || !strings.Contains(err.Error(), "asset id") {
		t.Errorf("MergeCatalog took two entries with one id: %v", err)
	}
}

// TestIDCollisionOtherSources (R1): a mod's asset id equal to one of the copy's other sources' (Game.Others: here a
// folder map's entry) is refused at the set's build.
func TestIDCollisionOtherSources(t *testing.T) {
	g := madeUpGame(t)
	id := "tm_other"
	clash := "TM_" + fnvSearch(t, "TM_", ".Level", LevelID(VariantName("SM_Map_v5", id)))
	g.Others = []botprofiles.CatalogSource{{Name: clash, Entries: []botprofiles.CatalogEntry{{Name: clash + ".Level"}}}}
	_, left, err := BuildSet([]Package{{Mod: tempMod(t, id, modJSON(id, "Other", levelRules))}}, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || !strings.Contains(left[0].Why, clash+".Level") {
		t.Fatalf("left %+v", left)
	}
}

// TestScriptKeyTwoMods (R2, the review's F4): two mods whose ability variants share a script package key: the later
// is left out with build.script-key naming the earlier by its title.
func TestScriptKeyTwoMods(t *testing.T) {
	g, gs := madeUpWhole(t)
	src, err := os.ReadFile(filepath.Join(modsDir, "tm_ranks", FileName))
	if err != nil {
		t.Fatal(err)
	}
	first := "tm_keys"
	base := "ability_Alpha_Q" // a variant of the made-up game's scripts
	later := "tm" + fnvSearch(t, base+VariantSep+"tm", "", ScriptKey(VariantName(base, first)))
	mk := func(id, title string) *Mod {
		j := strings.Replace(string(src), `"id": "tm_ranks"`, `"id": "`+id+`"`, 1)
		j = strings.Replace(j, `"title": "Test Ranks"`, `"title": "`+title+`"`, 1)
		return tempMod(t, id, j)
	}
	pkgs := []Package{{Mod: mk(first, "Keys One")}, {Mod: mk(later, "Keys Two")}}
	built, left, err := BuildModSet(pkgs, g, gs)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != first || len(left) != 1 || left[0].ID != later {
		t.Fatalf("built %d, left %+v", len(built), left)
	}
	if title, ok := TogetherWith(left[0].Why); !ok || title != "Keys One" || !strings.Contains(left[0].Why, "key") {
		t.Errorf("the reason: %q", left[0].Why)
	}
}

// TestScriptKeyLeftover (R6, the review's F4/F6): a DG_Mod_*.package on disk that belongs to no mod of the set (a
// leftover) is compared too: a mod whose keys it holds is left out.
func TestScriptKeyLeftover(t *testing.T) {
	dir := madeUpCopy(t)
	g, err := OpenCopy(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	gs, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := checkGood(t, "tm_ranks")
	b, _, err := BuildMod(m, g, gs)
	if err != nil || len(b.Extra) != 1 {
		t.Fatalf("%v %v", err, b.Extra)
	}
	// the same keys under another owner's name, as a leftover of an earlier setup
	if err := os.WriteFile(filepath.Join(dir, "game", "Data", "DG_Mod_gone.package"), b.Extra[0].Data, 0o644); err != nil {
		t.Fatal(err)
	}
	gs2, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, left, err := BuildModSet([]Package{{Mod: m}}, g, gs2)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 || !strings.Contains(left[0].Why, "DG_Mod_gone.package") {
		t.Fatalf("left %+v", left)
	}
	// its own package from an earlier setup is no leftover
	if err := os.Rename(filepath.Join(dir, "game", "Data", "DG_Mod_gone.package"),
		filepath.Join(dir, "game", "Data", ScriptPackageName("tm_ranks"))); err != nil {
		t.Fatal(err)
	}
	gs3, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if built, left, err := BuildModSet([]Package{{Mod: m}}, g, gs3); err != nil || len(built) != 1 {
		t.Fatalf("its own package: %v %+v", err, left)
	}
}

// TestBundledVariantName (R3, the review's F3): mod tm_a and mod tm_b bundling a map named SM_Map_v5_mod_tm_a: b is
// refused (Check's maps.reserved; built without Check, the set's id check), a is kept, the shared archive builds.
func TestBundledVariantName(t *testing.T) {
	g := madeUpGame(t)
	g.BuildMap = madeUpBundledBuild(t, g)
	a := tempMod(t, "tm_a", modJSON("tm_a", "Mod A", levelRules))
	// b's folder: Check refuses it
	dir := filepath.Join(t.TempDir(), "tm_b")
	src, err := os.ReadFile(filepath.Join(modsDir, "tm_maps", MapsDir, "TM_ModMap", mapc.FileName))
	if err != nil {
		t.Fatal(err)
	}
	name := VariantName("SM_Map_v5", "tm_a")
	mj := strings.Replace(string(src), `"name": "TM_ModMap"`, `"name": "`+name+`"`, 1)
	os.MkdirAll(filepath.Join(dir, MapsDir, name), 0o755)
	os.WriteFile(filepath.Join(dir, MapsDir, name, mapc.FileName), []byte(mj), 0o644)
	os.WriteFile(filepath.Join(dir, FileName), []byte(modJSON("tm_b", "Mod B", `"maps": "own"`)), 0o644)
	r, _ := Check(dir)
	if r.OK || !hasRule(r.Findings, RuleMapsReserved) {
		t.Fatalf("b's check: %v", r.Findings)
	}
	b, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	built, left, err := BuildSet([]Package{{Mod: a}, {Mod: b}}, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != "tm_a" || len(left) != 1 || left[0].ID != "tm_b" {
		t.Fatalf("built %d, left %+v", len(built), left)
	}
	if err := mergeOK(t, g, built[0].Source); err != nil {
		t.Errorf("the shared archive: %v", err)
	}
}

// TestNounCollisionKeepsEarlier (R3): the 24-bit Noun catalog rule leaves the later mod out, names the earlier by its
// title, and the earlier and classic build.
func TestNounCollisionKeepsEarlier(t *testing.T) {
	g := madeUpGame(t)
	var pkgs []Package
	for _, id := range []string{"tm_c23400", "tm_c3226"} { // TestSafety's pair
		pkgs = append(pkgs, Package{Mod: tempMod(t, id, modJSON(id, "Title "+id, `"shapers": {"health": {"level1": 1.1}}`))})
	}
	built, left, err := BuildSet(pkgs, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != "tm_c23400" || len(left) != 1 || left[0].ID != "tm_c3226" {
		t.Fatalf("built %d, left %+v", len(built), left)
	}
	if title, ok := TogetherWith(left[0].Why); !ok || title != "Title tm_c23400" {
		t.Errorf("the reason: %q", left[0].Why)
	}
	if err := mergeOK(t, g, built[0].Source); err != nil {
		t.Errorf("classic with the earlier mod: %v", err)
	}
}

// loadUnchecked writes a mod folder and loads it without Check (a build must hold even for a Mod Check would refuse:
// the defence in depth of R4).
func loadUnchecked(t *testing.T, id, j string) *Mod {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(j), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestOneBadModLeavesOthers (R4, the review's F2): for each known case a mod's content can cause, a set of one good
// and one bad mod builds the good one and leaves the bad one out with a finding (no error for the set).
func TestOneBadModLeavesOthers(t *testing.T) {
	g, gs := madeUpWhole(t)
	good := checkGood(t, "tm_rules")
	src, err := os.ReadFile(filepath.Join(modsDir, "tm_ranks", FileName))
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, bad *Mod, rule string) {
		t.Helper()
		built, left, err := BuildModSet([]Package{{Mod: bad}, {Mod: good}}, g, gs)
		if err != nil {
			t.Errorf("%s: the set fails: %v", name, err)
			return
		}
		if len(built) != 1 || built[0].ID != "tm_rules" || len(left) != 1 || left[0].ID != bad.ID ||
			!strings.Contains(left[0].Why, rule) {
			t.Errorf("%s: built %d, left %+v", name, len(built), left)
		}
	}
	// an exception value outside float32 (Check's mod.number refuses it; built anyway, the chunk writer's refusal)
	j := strings.Replace(string(src), `"id": "tm_ranks"`, `"id": "tm_big"`, 1)
	j = strings.Replace(j, "60,\n          100,", "1e39,\n          100,", 1)
	j = strings.Replace(j, `"script": "ability_Alpha_Q_SoulTear"`, `"script": "ability_Alpha_Q"`, 1) // the made-up game's
	if r, _ := Check(writeRaw(t, "tm_big", j)); !hasRule(r.Findings, RuleNumber) {
		t.Errorf("Check takes 1e39: %v", r.Findings)
	}
	run("a number a chunk can't hold", loadUnchecked(t, "tm_big", j), RuleBuildFailed)
	// a bundled map that fails mapc's build
	g.BuildMap = func(m *mapc.Map, _ []mapc.Other) ([]byte, error) { return nil, errors.New("the lanes cross") }
	run("a bundled map's build", modWithMap(t, "tm_badmap", modJSON("tm_badmap", "Bad Map", `"maps": "own"`), "TM_BadMap",
		"tmbadmap"), RuleBuildFailed)
	g.BuildMap = nil
	// the rules on a tuning (ApplyRules over merged rules; the seam fails for this mod's rules only)
	old := applyRulesTo
	t.Cleanup(func() { applyRulesTo = old })
	marker := 7.25
	applyRulesTo = func(tp *assetdata.Type, o *assetdata.Object, r *mapc.Rules) error {
		if r != nil && r.Respawn != nil && r.Respawn.Base != nil && *r.Respawn.Base == marker {
			return errors.New("respawn.base: no number member")
		}
		return old(tp, o, r)
	}
	run("the rules on a tuning", tempMod(t, "tm_rulesbad", modJSON("tm_rulesbad", "Rules Bad",
		`"rules": {"respawn": {"base": 7.25}}`)), RuleBuildFailed)
}

// writeRaw writes a mod folder with the mod.json text (unchecked) and returns it.
func writeRaw(t *testing.T, id, j string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(j), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestLimitsBeforeWork (R5, the review's F5): a mod with 200 minimal bundled maps is refused by Check before any map is
// read, by Load, and by Build before any bundled map is built (the BuildMap counter stays 0); the installed-mods limit
// counts mods before building them (failing ones too); the 64 Levels are counted before building.
func TestLimitsBeforeWork(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tm_many")
	src, err := os.ReadFile(filepath.Join(modsDir, "tm_maps", MapsDir, "TM_ModMap", mapc.FileName))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for i := 0; i < 200; i++ {
		n := fmt.Sprintf("TM_M%03d", i)
		names = append(names, n)
		mj := strings.Replace(string(src), `"name": "TM_ModMap"`, `"name": "`+n+`"`, 1)
		mj = strings.Replace(mj, `"tag": "tmmod"`, fmt.Sprintf(`"tag": "tm%03d"`, i), 1)
		os.MkdirAll(filepath.Join(dir, MapsDir, n), 0o755)
		os.WriteFile(filepath.Join(dir, MapsDir, n, mapc.FileName), []byte(mj), 0o644)
	}
	os.WriteFile(filepath.Join(dir, FileName), []byte(modJSON("tm_many", "Many", `"maps": "own"`)), 0o644)
	r, m := Check(dir)
	if r.OK || !hasRule(r.Findings, RuleLimit) || m != nil {
		t.Fatalf("Check: %v (mod read: %v)", r.Findings, m != nil)
	}
	if _, err := Load(dir); err == nil {
		t.Errorf("Load reads 200 bundled maps")
	}
	g := madeUpGame(t)
	calls := 0
	g.BuildMap = func(mp *mapc.Map, o []mapc.Other) ([]byte, error) {
		calls++
		return madeUpBundledBuild(t, g)(mp, o)
	}
	bm := &Mod{ID: "tm_many", Title: "Many", Maps: &MapSet{Mode: MapsOwn}, Dir: dir, Bundled: Bundled{Maps: names}}
	b, err := Build(bm, g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasRule(b.Findings, RuleBuildLimit) || calls != 0 {
		t.Errorf("Build: %v, %d bundled maps built", b.Findings, calls)
	}
	// the installed-mods limit counts every mod it tries
	var pkgs []Package
	for i := 0; i <= MaxInstalledMods; i++ {
		id := fmt.Sprintf("tm_n%02d", i)
		j := modJSON(id, "N", levelRules)
		if i == 0 {
			j = modJSON(id, "N", `"shapers": {"edits": [{"shapers": ["nobody"], "member": "basePower", "set": 1}]}`)
		}
		pkgs = append(pkgs, Package{Mod: tempMod(t, id, j)})
	}
	tried := 0
	built, left, err := buildSet(pkgs, g, nil, func(m *Mod) (*Built, error) {
		tried++
		return Build(m, g, Options{})
	})
	if err != nil {
		t.Fatal(err)
	}
	if tried != MaxInstalledMods || len(built) != MaxInstalledMods-1 || len(left) != 2 {
		t.Errorf("tried %d, built %d, left %+v", tried, len(built), left)
	}
	// the Levels from the counts: 70 folder maps (stand-ins) with rules: refused before a variant is made
	many := madeUpGame(t)
	fm := madeUpFolderMap(t, many)
	for i := 0; i < 70; i++ {
		many.Maps = append(many.Maps, fm)
	}
	b, err = Build(tempMod(t, "tm_lv", modJSON("tm_lv", "Lv", levelRules)), many, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasRule(b.Findings, RuleBuildLimit) || b.Counts.Levels != 0 {
		t.Errorf("70 folder maps: %v, %d variant Levels made", b.Findings, b.Counts.Levels)
	}
}

// TestShaperRanges (R8): a value a working shaper can't have is refused at Check with the member's name; tm_ranks'
// edits pass (its version is unchanged: TestRealCopy and the private test).
func TestShaperRanges(t *testing.T) {
	for _, c := range []struct{ name, block, member string }{
		{"base health 0", `{"member": "baseHealth", "set": 0}`, "baseHealth"},
		{"negative speed", `{"member": "baseMovementSpeed", "set": -1}`, "baseMovementSpeed"},
		{"speed scaled to near 0", `{"member": "baseMovementSpeed", "scale": 0.1}`, "baseMovementSpeed"},
		{"speed set huge", `{"member": "baseMovementSpeed", "set": 1000}`, "baseMovementSpeed"},
		{"growth negative", `{"member": "healthPerLevel", "set": -5}`, "healthPerLevel"},
		{"an all-zero member", `{"member": "baseHaste", "set": 0.2}`, "baseHaste"},
		{"power above its range", `{"member": "basePower", "set": 400}`, "basePower"},
	} {
		r, _ := Check(writeRaw(t, "tm_range", modJSON("tm_range", "Range", `"shapers": {"edits": [`+c.block+`]}`)))
		ok := false
		for _, f := range r.Findings {
			if f.Rule == RuleShapersRange && strings.Contains(f.Message, c.member) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("%s: %v", c.name, r.Findings)
		}
	}
	// the health block: 3x at level 1 and classic's at level 2 leaves a shaper with less than nothing at level 20
	r, _ := Check(writeRaw(t, "tm_range", modJSON("tm_range", "Range", `"shapers": {"health": {"level1": 3, "sameAt": 2}}`)))
	if !hasRule(r.Findings, RuleShapersRange) {
		t.Errorf("the health block: %v", r.Findings)
	}
	for _, ok := range []string{`{"member": "basePower", "set": 10}`, `{"member": "baseMovementSpeed", "scale": 1.05}`,
		`{"member": "baseHaste", "set": 0}`, `{"member": "healthBarOffset", "set": -20}`} {
		if r, _ := Check(writeRaw(t, "tm_range", modJSON("tm_range", "Range", `"shapers": {"edits": [`+ok+`]}`))); !r.OK {
			t.Errorf("%s refused: %v", ok, r.Findings)
		}
	}
	if len(MemberRanges) != len(ClassAttributesNumbers) {
		t.Fatalf("%d ranges for %d members", len(MemberRanges), len(ClassAttributesNumbers))
	}
	for i, r := range MemberRanges {
		if r.Member != ClassAttributesNumbers[i] || (!r.ZeroEverywhere && r.Min >= r.Max) {
			t.Errorf("range %d: %+v", i, r)
		}
		if r.Positive && r.Min <= 0 {
			t.Errorf("%s: a positive member's floor %v", r.Member, r.Min)
		}
	}
}

// TestRealShaperRanges (R8): the ranges' references are build 854's own: the 37 shapers' lowest and highest value of
// every member, and the highest over all shipped ClassAttributes where every shaper has 0. Skips without the game.
func TestRealShaperRanges(t *testing.T) {
	g := realGame(t)
	if err := g.load(); err != nil {
		t.Fatal(err)
	}
	if len(g.shapers) != 37 {
		t.Errorf("%d shapers", len(g.shapers))
	}
	all := g.assetsOf("ClassAttributes")
	for _, r := range MemberRanges {
		mn, mx, other := float32(1e30), float32(-1e30), float32(0)
		for _, s := range g.shapers {
			o, _, err := g.shipped(s.Attributes)
			if err != nil {
				t.Fatal(err)
			}
			v := float32(assetdata.Num(mustGet(o, r.Member)))
			mn, mx = min(mn, v), max(mx, v)
		}
		if mn == 0 && mx == 0 {
			for _, n := range all {
				o, _, err := g.shipped(n)
				if err != nil {
					t.Fatal(err)
				}
				other = max(other, float32(assetdata.Num(mustGet(o, r.Member))))
			}
		}
		if float32(r.ShippedMin) != mn || float32(r.ShippedMax) != mx || float32(r.OthersMax) != other {
			t.Errorf("%s: the table %v..%v (others %v), the game %v..%v (others %v)", r.Member, r.ShippedMin,
				r.ShippedMax, r.OthersMax, mn, mx, other)
		}
	}
}

// TestNumbers (R4): every number of mod.json is finite and fits a float32 (mod.number), wherever it is.
func TestNumbers(t *testing.T) {
	for _, block := range []string{
		`"abilities": {"exceptions": [{"script": "ability_Alpha_Q_SoulTear", "table": "damage", "values": [1, 4e38]}]}`,
		`"shapers": {"edits": [{"member": "basePower", "set": -1e39}]}`,
	} {
		r, _ := Check(writeRaw(t, "tm_num", modJSON("tm_num", "Num", block)))
		if !hasRule(r.Findings, RuleNumber) {
			t.Errorf("%s: %v", block, r.Findings)
		}
	}
}
