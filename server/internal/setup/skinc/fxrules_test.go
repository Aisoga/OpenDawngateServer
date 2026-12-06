package skinc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skins"
)

// writePackage makes a package folder with the given files.
func writePackage(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	for rel, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func findingRules(s *Skin, sev string) []string {
	var out []string
	for _, f := range s.Findings {
		if f.Severity == sev {
			out = append(out, f.Rule)
		}
	}
	return out
}

// The rule form's advice: warnings, not errors (a bright smoke, a warm smoke of low saturation, a warm target of low
// saturation, a strong lift); a careful rule gets none.
func TestFxAdvice(t *testing.T) {
	for _, c := range []struct {
		rules string
		n     int
	}{
		{`{"format": 2, "smoke": {"hue": 36, "sat": 0.08, "value": [0.5, 0.6]}}`, 1},
		{`{"format": 2, "smoke": {"hue": 36, "sat": 0.4, "value": [0.1, 0.15]}}`, 1},
		{`{"format": 2, "recolor": [{"hue": [240, 330], "to": [30, 40], "sat_scale": 0.4}]}`, 1},
		{`{"format": 2, "recolor": [{"hue": [240, 330], "to": [170, 195], "lift": 3}]}`, 1},
		{`{"format": 2, "recolor": [{"hue": [240, 330], "to": [170, 195]}], "smoke": {"hue": 190, "sat": 0.1, "value": [0.08, 0.15]}}`, 0},
	} {
		s := Check([]string{writePackage(t, "kindra_advice", map[string]string{EffectsFile: c.rules})}, nil)[0]
		if w := findingRules(s, Warning); len(w) != c.n || Errors(s.Findings) != 0 || (c.n > 0 && w[0] != RuleEffectsAdvice) {
			t.Errorf("%s: %v", c.rules, s.Findings)
		}
	}
}

// effects.json's format: 1 (or none) the events written out, 2 the rules, another refused; effects/ only with the rule
// form; the rule form's shape (an override naming one target, keep alone, something to do).
func TestEffectsFormat(t *testing.T) {
	for _, c := range []struct {
		files map[string]string
		rule  string
	}{
		{map[string]string{EffectsFile: `{"format": 3, "recolor": []}`}, RuleFormatVersion},
		{map[string]string{EffectsFile: `{"format": 2, "Recolor": []}`}, RuleJSONStrict},
		{map[string]string{EffectsFile: `{"format": 2, "events": []}`}, RuleJSONStrict},
		{map[string]string{EffectsFile: `{"format": 2}`}, RuleEffectsLook},
		{map[string]string{EffectsFile: `{"format": 2, "recolor": [{"hue": [0, 400], "to": [1, 2]}]}`}, RuleEffectsRange},
		{map[string]string{EffectsFile: `{"format": 2, "smoke": {"hue": 1, "sat": 0.1, "value": [0.1]}}`}, RuleEffectsRange},
		{map[string]string{EffectsFile: `{"format": 2, "recolor": [{"hue": [1, 2], "to": [1, 2]}], "overrides": [{"ability": "q", "effect": "x", "keep": true}]}`}, RuleEffectsLook},
		{map[string]string{EffectsFile: `{"format": 2, "recolor": [{"hue": [1, 2], "to": [1, 2]}], "overrides": [{"ability": "z", "keep": true}]}`}, RuleEffectsLook},
		{map[string]string{EffectsFile: `{"format": 2, "recolor": [{"hue": [1, 2], "to": [1, 2]}], "overrides": [{"ability": "q", "keep": true, "no_smoke": true}]}`}, RuleEffectsLook},
		{map[string]string{EffectsFile: `{"format": 2, "recolor": [{"hue": [1, 2], "to": [1, 2]}], "overrides": [{"ability": "q"}]}`}, RuleEffectsLook},
		{map[string]string{"effects/vfx_bubble.png": "x"}, RulePNGDecode},
		{map[string]string{"effects/notes.txt": "x"}, RuleFilesUnknown},
	} {
		s := Check([]string{writePackage(t, "kindra_format", c.files)}, nil)[0]
		if got := errorRules(s); len(got) == 0 || got[0] != c.rule {
			t.Errorf("%v: %v", c.files, s.Findings)
		}
	}
	s := Check([]string{filepath.Join(fixtureDir(t), "good", "kindra_fx")}, nil)[0]
	if len(s.Findings) != 0 || s.Package.Effects == nil || s.Package.Rules != nil {
		t.Errorf("format 1: %v", s.Findings)
	}
	s = Check([]string{filepath.Join(fixtureDir(t), "good", "kindra_fxrules")}, nil)[0]
	if len(s.Findings) != 0 || s.Package.Rules == nil || s.Package.Effects != nil {
		t.Errorf("format 2: %v", s.Findings)
	}
}

// Build 854, Kindra's effect inventory: her 38 skinned events with the default's defs; the Q's events by its script;
// the R's in and out effects exported by no directory; every event, effect and source effect the public format 1
// fixture names is in it; the shapers without skinned lists refused with the reason, the others not.
func TestFxInventoryGame(t *testing.T) {
	g := game(t)
	sh, _ := g.Shaper("kindra")
	inv, err := g.Inventory(sh, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Events) != 38 || inv.Refused != "" || len(inv.Effects) < 30 {
		t.Fatalf("%d events, %d effects, refused %q", len(inv.Events), len(inv.Effects), inv.Refused)
	}
	events := map[string]skins.FxEvent{}
	for _, ev := range inv.Events {
		events[ev.Event] = ev
	}
	for _, e := range []string{"shadow_assassin_forward_spike_effect", "shadow_assassin_return_spike_effect",
		"shadow_assassin_spike_hit_effect", "shadow_assassin_Q_return_gatherFX"} {
		if ev := events[e]; ev.Ability != "q" || ev.AbilityBy != "script" {
			t.Errorf("%s: ability %q by %q", e, ev.Ability, ev.AbilityBy)
		}
	}
	if ev := events["shadow_assassin_mantle_smoke_effect"]; ev.Ability != "passive" {
		t.Errorf("the mantle: %q by %q", ev.Ability, ev.AbilityBy)
	}
	if ev := events["shadow_assassin_R_in_effect"]; len(ev.Effects) != 1 || ev.Effects[0].Drawn {
		t.Errorf("R_in: %+v", ev)
	}
	checkInventoryHas(t, inv, nil, filepath.Join(fixtureDir(t), "good", "kindra_fx"))
	for _, s := range g.Shapers {
		if s.Why != "" {
			continue
		}
		inv, err := g.Inventory(s, false)
		if err != nil {
			t.Fatalf("%s: %v", s.Key, err)
		}
		if (len(inv.Events) == 0) != (inv.Refused != "") || (inv.Refused != "" && !strings.Contains(inv.Refused, "no skinned event lists")) {
			t.Errorf("%s: %d events, refused %q", s.Key, len(inv.Events), inv.Refused)
		}
	}
}

// checkInventoryHas checks that a format 1 package's events, defs' events, source effects and fire models are in the
// inventory; its fire textures too, but those in allowed (lower case) and those a donor's tree draws.
func checkInventoryHas(t *testing.T, inv *skins.FxInventory, allowed map[string]bool, dir string) {
	t.Helper()
	p, fs := Load(dir)
	if Errors(fs) > 0 || p.Effects == nil {
		t.Fatalf("%s: %v", dir, fs)
	}
	events, effects, textures, models := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, ev := range inv.Events {
		events[strings.ToLower(ev.Event)] = true
	}
	for _, e := range inv.Effects {
		effects[strings.ToLower(e.Name)] = true
	}
	for _, x := range inv.Textures {
		textures[strings.ToLower(x.Path)] = true
	}
	for _, m := range inv.Models {
		models[strings.ToLower(m.Path)] = true
	}
	for _, ev := range p.Effects.Events {
		if !events[strings.ToLower(ev.Event)] {
			t.Errorf("%s: event %s not in the inventory", p.Name, ev.Event)
		}
		for _, a := range ev.Effects {
			if !effects[strings.ToLower(a.From)] {
				t.Errorf("%s: effect %s not in the inventory", p.Name, a.From)
			}
		}
	}
	if f := p.Effects.Fire; f != nil {
		for _, x := range f.Textures {
			if !textures[strings.ToLower(x.Path)] && !allowed[strings.ToLower(x.Path)] {
				t.Errorf("%s: texture %s not in the inventory", p.Name, x.Path)
			}
		}
		for _, m := range f.Models {
			if !models[strings.ToLower(m)] {
				t.Errorf("%s: model %s not in the inventory", p.Name, m)
			}
		}
	}
}

// Build 854, the rule-form fixtures: Kindra (a teal mapping with a grey-teal smoke, the Q in green, the heal kept, her
// own bubble) and Basko (his fire blue) check and build; their events are map events with the default's defs'
// effects renamed (the Q's in its own map), the heal left the default's; every directory of the effect package
// passes the index check; the bubble's copy is the fixture's ring over the shipped texture; the build is the same
// twice.
func TestFxRulesGame(t *testing.T) {
	g := game(t)
	dirs := []string{filepath.Join(fixtureDir(t), "good", "kindra_fxrules"), filepath.Join(fixtureDir(t), "good", "basko_fxrules")}
	set := Check(dirs, g)
	for _, s := range set {
		if !s.OK() {
			t.Fatalf("%s: %v", s.Name, s.Findings)
		}
	}
	k := set[0].Skin
	if k.Fire == nil || len(k.Fire.Maps) != 2 || len(k.Events) < 30 {
		t.Fatalf("kindra: %d events, fire %v", len(k.Events), k.Fire != nil)
	}
	inv, _ := g.Inventory(mustShaper(t, g, "kindra"), false)
	abilities := map[string]string{}
	for _, ev := range inv.Events {
		abilities[ev.Event] = ev.Ability
	}
	for _, ev := range k.Events {
		if ev.Look != content.LookMap || !strings.HasPrefix(ev.Def, k.Name+"_") {
			t.Errorf("%s: look %q def %s", ev.Event, ev.Look, ev.Def)
		}
		if strings.Contains(ev.Event, "heal_buff") {
			t.Errorf("the heal was kept by its override, its event %s is the skin's", ev.Event)
		}
		for _, a := range ev.Effects {
			wantMap := 0
			if abilities[ev.Event] == "q" {
				wantMap = 1
			}
			if a.Map != wantMap || (wantMap == 1) != strings.Contains(a.Name, "_fx1_") {
				t.Errorf("%s: %s in map %d (%s)", ev.Event, a.From, a.Map, a.Name)
			}
		}
	}
	// Basko's six passive buffs are a colour-coded family (one colour per stat): kept, with the advice
	bi, _ := g.Inventory(mustShaper(t, g, "basko"), false)
	fam := 0
	for _, e := range bi.Effects {
		if e.Family != "" && strings.Contains(strings.ToLower(e.Name), "passive_buff") {
			fam++
		}
	}
	if fam != 6 {
		t.Errorf("Basko's buff family: %d members", fam)
	}
	for _, ev := range set[1].Skin.Events {
		for _, a := range ev.Effects {
			if strings.Contains(strings.ToLower(a.From), "passive_buff") {
				t.Errorf("%s: the cue %s recoloured", ev.Event, a.From)
			}
		}
	}
	if w := findingRules(set[1], Warning); len(w) != 1 || w[0] != RuleEffectsAdvice {
		t.Errorf("basko: warnings %v", set[1].Findings)
	}
	m0 := k.Fire.Maps[0]
	bubble := ""
	for _, f := range m0.Textures {
		if strings.HasSuffix(f.Path, "vfx_bubble.dds") {
			bubble = f.Copy
		}
	}
	if bubble == "" || len(m0.Drops) != 1 || m0.Smoke == nil {
		t.Fatalf("map 0: textures %v, drops %v", m0.Textures, m0.Drops)
	}
	b, err := BuildSet(g, OKSkins(set))
	if err != nil {
		t.Fatal(err)
	}
	if err := skins.CheckEffectsPackage(b.Effects); err != nil {
		t.Error(err)
	}
	if n := skins.EffectCount(OKSkins(set)); n < 40 {
		t.Errorf("%d effect copies", n)
	}
	var ring []byte
	for _, f := range b.Source.Files {
		if f.Name == bubble {
			ring = f.Data
		}
	}
	if ring == nil {
		t.Fatalf("no file %s", bubble)
	}
	_, _, px, err := dds.Decode(ring)
	if err != nil {
		t.Fatal(err)
	}
	if o := (13*128 + 63) * 4; absDiff(px[o], 40) > 12 || absDiff(px[o+1], 220) > 12 || absDiff(px[o+2], 200) > 12 {
		t.Errorf("the ring's texel: %v", px[o:o+4])
	}
	eff, art, err := FxSizes(g, b)
	t.Logf("kindra and basko: %d effect copies, %d bytes added to the effect package, %d bytes of art", skins.EffectCount(OKSkins(set)), eff, art)
	if err != nil || eff <= 0 || art <= 0 {
		t.Errorf("sizes %d, %d: %v", eff, art, err)
	}
	again := Check(dirs, g)
	for i := range set {
		if again[i].Version != set[i].Version {
			t.Errorf("%s: version %s, again %s", set[i].Name, set[i].Version, again[i].Version)
		}
	}
}

func absDiff(a byte, b int) int {
	if int(a) > b {
		return int(a) - b
	}
	return b - int(a)
}

func mustShaper(t *testing.T, g *Game, name string) Shaper {
	t.Helper()
	s, ok := g.Shaper(name)
	if !ok {
		t.Fatalf("no shaper %s", name)
	}
	return s
}

// Build 854, every shaper skinc accepts: a rule-form skin that recolours everything (every hue onto 120-180, with a
// smoke) checks and builds, or is refused by effects.shaper (the shapers without skinned event lists) and nothing
// else; every built effect package passes the index check in all four directories; what each adds is within the
// limits (logged: the numbers behind MaxFxBytes and the copies' bounds).
func TestFxEveryShaperGame(t *testing.T) {
	g := game(t)
	rules := `{"format": 2, "recolor": [{"hue": [0, 360], "to": [120, 180]}], "smoke": {"hue": 150, "sat": 0.1, "value": [0.08, 0.15]}}`
	built, refused := 0, 0
	maxEff, maxArt, maxCopies := 0, 0, 0
	for _, sh := range g.Shapers {
		if sh.Why != "" || sh.Room() == 0 { // no room: Freia ships five skins
			continue
		}
		dir := writePackage(t, sh.Key+"_fxall", map[string]string{EffectsFile: rules})
		s := Check([]string{dir}, g)[0]
		if rs := errorRules(s); len(rs) > 0 {
			if len(rs) != 1 || rs[0] != RuleEffectsShaper {
				t.Errorf("%s: %v", sh.Key, s.Findings)
			}
			refused++
			continue
		}
		if !s.OK() {
			t.Errorf("%s: not OK: %v", sh.Key, s.Findings)
			continue
		}
		b, err := BuildSet(g, []content.CustomSkin{s.Skin})
		if err != nil {
			t.Fatalf("%s: %v", sh.Key, err)
		}
		if err := skins.CheckEffectsPackage(b.Effects); err != nil {
			t.Errorf("%s: %v", sh.Key, err)
		}
		eff, art, err := FxSizes(g, b)
		if err != nil {
			t.Fatal(err)
		}
		copies := skins.EffectCount([]content.CustomSkin{s.Skin})
		nt, nm := 0, 0
		for _, m := range s.Skin.Fire.Maps {
			nt += len(m.Textures)
			nm += len(m.Models)
		}
		t.Logf("%-18s %3d events, %3d effect copies, %3d textures, %2d models, +%7d effect bytes, %8d art bytes",
			sh.Key, len(s.Skin.Events), copies, nt, nm, eff, art)
		maxEff, maxArt, maxCopies = max(maxEff, eff), max(maxArt, art), max(maxCopies, copies)
		built++
	}
	t.Logf("%d built, %d refused; the most: %d effect copies, %d effect bytes, %d art bytes", built, refused, maxCopies, maxEff, maxArt)
	if built < 20 || refused > 10 {
		t.Errorf("%d built, %d refused", built, refused)
	}
}

// effects.limits: a build that adds more than MaxFxBytes is refused (the real ones add far less: the padding stands
// for a bigger one).
func TestFxLimitsGame(t *testing.T) {
	g := game(t)
	s := Check([]string{filepath.Join(fixtureDir(t), "good", "basko_fxrules")}, g)[0]
	if !s.OK() {
		t.Fatal(s.Findings)
	}
	b, err := BuildSet(g, []content.CustomSkin{s.Skin})
	if err != nil {
		t.Fatal(err)
	}
	if fs := fxLimits(g, s.Name, b); len(fs) != 0 {
		t.Fatalf("the fixture: %v", fs)
	}
	b.Effects = append(b.Effects, make([]byte, MaxFxBytes+1)...)
	if fs := fxLimits(g, s.Name, b); len(fs) != 1 || fs[0].Rule != RuleEffectsLimits {
		t.Errorf("padded: %v", fs)
	}
}

// effects.refs (build 854): Basko's power buff recoloured by an effect override names the texture 0xb41bc6f9, which
// no archive holds and the shipped buffs name too: a warning, the skin still builds; the same build without its own
// texture and model copies (the art files dropped) names references that resolve nowhere: errors.
func TestFxRefsGame(t *testing.T) {
	g := game(t)
	dir := writePackage(t, "basko_fxrefs", map[string]string{EffectsFile: `{"format": 2,
		"recolor": [{"hue": [0, 75], "to": [200, 230]}],
		"overrides": [{"effect": "Enforcer_passive_buff_power_effect", "recolor": [{"hue": [90, 150], "to": [200, 230]}]}]}`})
	s := Check([]string{dir}, g)[0]
	if !s.OK() {
		t.Fatalf("%v", s.Findings)
	}
	found := false
	for _, f := range s.Findings {
		if f.Rule == RuleEffectsRefs && f.Severity == Warning && strings.Contains(f.Message, "0xb41bc6f9") {
			found = true
		}
	}
	if !found {
		t.Errorf("no warning for 0xb41bc6f9: %v", s.Findings)
	}
	b, err := BuildSet(g, []content.CustomSkin{s.Skin})
	if err != nil {
		t.Fatal(err)
	}
	kept := b.Source.Files[:0:0]
	for _, f := range b.Source.Files {
		if !fxArtRE.MatchString(f.Name) {
			kept = append(kept, f)
		}
	}
	b.Source.Files = kept
	fs := refsCheck(g, s.Name, b)
	if Errors(fs) == 0 {
		t.Errorf("without its copies: %v", fs)
	}
	for _, f := range fs {
		if f.Severity == Error && f.Rule != RuleEffectsRefs {
			t.Errorf("%v", f)
		}
	}
}
