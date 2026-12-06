package skinc

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/skins"
)

// effects.json's checks that no fixture shows one at a time: each made-up file fails with the rule named (and no
// other); a good one passes.
func TestCheckEffects(t *testing.T) {
	const ok = `{"events": [
		{"event": "a_hit", "def": "k_x_hit", "look": "fire", "dark": "redflame",
		 "effects": [{"from": "a_hit", "name": "k_x_hit_fx", "donor": "b_fx", "rate": 0.2}]},
		{"event": "a_hit2", "def": "k_x_hit2", "look": "fire", "dark": "redflame",
		 "effects": [{"from": "a_hit", "name": "k_x_hit_fx", "donor": "b_fx", "rate": 0.2}]},
		{"event": "a_smoke", "def": "k_x_smoke", "look": "own",
		 "recolor": {"hue": [258, 300], "to": [357, 352], "sat_min": 0.9, "value": 1.25, "black": 0.02, "dark": [352, 0.9, 0.03]},
		 "effects": [{"from": "a_smoke", "name": "k_x_smoke"}]},
		{"event": "a_glow", "def": "k_x_glow", "look": "donor", "effects": [{"from": "a_glow", "name": "k_x_glow_fx", "donor": "c_fx"}]}],
	 "fire": {"recolor": {"hue": [75, 378], "chroma": [0.04, 0.1], "stops": [{"v": 0, "hue": 24}, {"v": 1, "hue": 40}],
	   "red_flame": {"hue": [0, 12], "sat": 0.97, "value": [0.8, 0.95]}},
	   "textures": [{"archive": "textures.snap", "path": "textures/effects/a.dds"}], "models": ["Heroes/A/shared/models/m.bmdl"],
	   "red_flame_textures": ["textures/effects/a.dds"], "red_flame_only": ["textures/effects/a.dds"], "model_dark": "redflame"}}`
	check := func(src string) []string {
		var e Effects
		if err := StrictJSON([]byte(src), &e); err != nil {
			return []string{RuleJSONStrict}
		}
		return errorRules(&Skin{Findings: checkEffects("k_x", &e)})
	}
	if got := check(ok); len(got) != 0 {
		t.Fatalf("the good file: %v", got)
	}
	for _, c := range []struct{ rule, from, to string }{
		{RuleEffectsNames, `"def": "k_x_hit2"`, `"def": "k_x_hit"`},                                 // a def twice
		{RuleEffectsNames, `"event": "a_hit2"`, `"event": "a_hit"`},                                 // an event twice
		{RuleEffectsNames, `"name": "k_x_glow_fx"`, `"name": "glow_fx"`},                            // not the skin's own
		{RuleEffectsNames, `"name": "k_x_glow_fx"`, `"name": "k_x_glow fx"`},                        // the syntax
		{RuleEffectsNames, `"name": "k_x_glow_fx"`, `"name": "k_x_hit_fx"`},                         // one name made two ways
		{RuleEffectsLook, `"look": "donor"`, `"look": "borrowed"`},                                  // an unknown look
		{RuleEffectsLook, `"c_fx"}]}]`, `""}]}]`},                                                   // a donor without its donor
		{RuleEffectsLook, `"look": "own",`, `"look": "own", "dark": "steam",`},                      // dark on an own event
		{RuleEffectsLook, `"dark": "redflame",`, `"dark": "smoke",`},                                // an unknown style
		{RuleEffectsLook, `"model_dark": "redflame"`, `"model_dark": "fog"`},                        // an unknown model style
		{RuleEffectsLook, `"name": "k_x_smoke"}`, `"name": "k_x_smoke", "rate": 0.5}`},              // a rate on an own event
		{RuleEffectsLook, `"effects": [{"from": "a_smoke", "name": "k_x_smoke"}]`, `"effects": []`}, // no effect
		{RuleEffectsRange, `"value": 1.25`, `"value": 9`},
		{RuleEffectsRange, `"rate": 0.2`, `"rate": 11`},
		{RuleEffectsRange, `{"v": 1, "hue": 40}`, `{"v": 0, "hue": 40}`}, // stops not rising
		{RuleEffectsRange, `"hue": [75, 378]`, `"hue": [75, 500]`},       // more than a turn
		{RuleEffectsRange, `"sat": 0.97`, `"sat": 2`},
		{RuleEffectsFiles, `"archive": "textures.snap"`, `"archive": "../textures.snap"`},
		{RuleEffectsFiles, `"path": "textures/effects/a.dds"`, `"path": "textures/effects/a.png"`},
		{RuleEffectsFiles, `"models": ["Heroes/A/shared/models/m.bmdl"]`, `"models": ["/Heroes/m.bmdl"]`},
		{RuleEffectsFiles, `"red_flame_only": ["textures/effects/a.dds"]`, `"red_flame_only": ["textures/effects/b.dds"]`},
		{RuleJSONStrict, `"hue": [75, 378]`, `"hue": [75]`},                // a Go array's length
		{RuleJSONStrict, `"dark": [352, 0.9, 0.03]`, `"dark": [352, 0.9]`}, // the same, nested
		{RuleJSONStrict, `"model_dark"`, `"hero": "Heroes/A", "model_dark"`},
	} {
		src := strings.ReplaceAll(ok, c.from, c.to) // both events of a shared effect name
		if src == ok {
			t.Fatalf("%s: %q isn't in the file", c.rule, c.from)
		}
		if got := check(src); len(got) != 1 || got[0] != c.rule {
			t.Errorf("%s -> %s: %v, want %s", c.from, c.to, got, c.rule)
		}
	}
	// fire without a fire event, fire events without fire
	if got := check(`{"events": [{"event": "a", "def": "k_x_a", "look": "donor", "effects": [{"from": "a", "name": "k_x_b", "donor": "c"}]}],
		"fire": {"recolor": {"hue": [1, 2], "chroma": [0, 1], "stops": [{"v": 0, "hue": 1}]}}}`); len(got) != 1 || got[0] != RuleEffectsLook {
		t.Errorf("fire without a fire event: %v", got)
	}
	if got := check(`{"events": [{"event": "a", "def": "k_x_a", "look": "fire", "effects": [{"from": "a", "name": "k_x_b"}]}]}`); len(got) != 1 || got[0] != RuleEffectsLook {
		t.Errorf("a fire event without fire: %v", got)
	}
	if got := check(`{"events": []}`); len(got) != 1 || got[0] != RuleEffectsLook {
		t.Errorf("no event: %v", got)
	}
}

// Build 854: the effects fixture (an own mantle and a fire copy two events share) builds; its build has the effect
// package with nine effect names (the mantle's eight and the one fire copy), its defs among the files, the hero
// folder the shaper's; the version covers the effects (another rate, another version).
func TestFxGame(t *testing.T) {
	g := game(t)
	dir := filepath.Join(fixtureDir(t), "good", "kindra_fx")
	s := checkOne(t, g, dir)
	if s.Skin.Fire == nil || s.Skin.Fire.Hero != "Heroes/ShadowAssassin" || len(s.Skin.Events) != 3 || s.Skin.Art == nil {
		t.Fatalf("%+v", s.Skin)
	}
	b, files := buildFiles(t, g, s)
	if b.Effects == nil || skins.EffectCount(b.Skins) != 9 {
		t.Fatalf("effects: %d bytes, %d names", len(b.Effects), skins.EffectCount(b.Skins))
	}
	for _, d := range []string{"kindra_fx_mantle_smoke_effect", "kindra_fx_basic_hit_effect", "kindra_fx_W_minion_impact_effect"} {
		if files["AssetData/Binary/"+d+".ServerEventDef.bin"] == nil {
			t.Errorf("no def %s", d)
		}
	}
	out := t.TempDir()
	if err := b.Write(filepath.Join(out, "b"), nil); err != nil {
		t.Fatal(err)
	}
	if w, err := os.ReadFile(filepath.Join(out, "b", skins.EffectsFile)); err != nil || !bytes.Equal(w, b.Effects) {
		t.Errorf("the written effect package: %v", err)
	}
	// another rate: another version
	other := filepath.Join(t.TempDir(), "kindra_fx")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, EffectsFile))
	if err := os.WriteFile(filepath.Join(other, EffectsFile), bytes.ReplaceAll(raw, []byte(`"rate": 0.5`), []byte(`"rate": 0.4`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if o := checkOne(t, g, other); o.Version == s.Version {
		t.Error("the version doesn't cover the effects")
	}
	// an event the shaper hasn't: the build fails
	bad := filepath.Join(t.TempDir(), "kindra_fx")
	if err := os.Mkdir(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, EffectsFile), bytes.ReplaceAll(raw, []byte(`"shadow_assassin_basic_hit_effect"`), []byte(`"shadow_assassin_no_such_effect"`)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := errorRules(Check([]string{bad}, g)[0]); len(got) != 1 || got[0] != RuleBuild {
		t.Errorf("an unknown event and effect: %v", got)
	}
}

// A skins folder's packages: its sub-folders by name, not its files or dot folders.
func TestSetDirs(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"kindra_b", "kindra_a", ".git"} {
		if err := os.Mkdir(filepath.Join(d, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SetDirs(d)
	if err != nil || len(got) != 2 || filepath.Base(got[0]) != "kindra_a" || filepath.Base(got[1]) != "kindra_b" {
		t.Errorf("%v %v", got, err)
	}
	if _, err := SetDirs(filepath.Join(d, "none")); err == nil {
		t.Error("a missing folder")
	}
}

// Build 854 (the content made from its files): the server's view of the good fixtures is the compiler's (name, shaper,
// catalog id, title); a package that fails a rule is refused with it; a shaper's sixth skin is left out in the order of the folders given (SKINDIST2); a name
// with no shaper's prefix is refused.
func TestServerSkinsGame(t *testing.T) {
	g := game(t)
	var dirs []string
	for _, n := range []string{"kindra_kit", "kindra_swap"} {
		dirs = append(dirs, filepath.Join(fixtureDir(t), "good", n))
	}
	list, set := ServerSkins(dirs, g.Content)
	want := OKSkins(Check(dirs, g))
	if len(list) != 2 || len(set) != 2 {
		t.Fatalf("%d skins of %d", len(list), len(set))
	}
	for i, s := range list {
		w := want[i]
		if s.Name != w.Name || s.Shaper != w.Shaper || s.CatalogID != w.CatalogID || s.Title != w.Title {
			t.Errorf("%+v, the compiler's %s %s %#x %q", s, w.Name, w.Shaper, w.CatalogID, w.Title)
		}
		if _, shipped := g.Content.Item(s.CatalogID); shipped {
			t.Errorf("%s: its catalog id is a shipped item's", s.Name)
		}
	}
	bad := filepath.Join(fixtureDir(t), "bad", "tint.range")
	bd, _ := SetDirs(bad)
	if l, set := ServerSkins(bd, g.Content); len(l) != 0 || errorRules(set[0])[0] != RuleTintRange {
		t.Errorf("a failing package: %v %v", l, set[0].Findings)
	}
	var three []string
	for _, n := range []string{"kindra_c", "kindra_a", "kindra_b", "nobody_x", "kindra_named"} {
		three = append(three, emptyPackage(t, n))
	}
	if err := os.WriteFile(filepath.Join(three[4], "skin.json"), []byte(`{"shaper": "shadowassassin", "title": "Named"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	l, set := ServerSkins(three, g.Content)
	var names []string
	for _, s := range l {
		names = append(names, s.Name)
	}
	if strings.Join(names, ",") != "kindra_c,kindra_a" || !set[2].Skipped || !set[4].Skipped || errorRules(set[3])[0] != RuleNameShaper {
		t.Errorf("offered %v; %v; %v", names, set[0].Findings, set[3].Findings)
	}
	if set[4].Skin.Title != "Named" || set[4].Skin.Shaper != "PC_ShadowAssassin" {
		t.Errorf("skin.json's shaper: %+v", set[4].Skin)
	}
}
