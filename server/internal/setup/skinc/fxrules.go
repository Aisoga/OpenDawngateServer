package skinc

// SKINFX: effects.json's rule form (format 2). Instead of every event and effect written out (format 1), a maker
// gives colour rules, and the compiler applies them to the shaper's effect inventory (skins.Inventory, derived from the
// player's own game files) and compiles them to today's structures: a content.SkinEvent of look content.LookMap per
// skinned event, each effect renamed to a copy, and content.SkinFire.Maps, one content.FxMap per distinct mapping with
// the textures and models it changes. Format 1 stays readable as it is.
//
//	{"format": 2,
//	 "recolor": [{"hue": [255, 320], "to": [20, 40], ...}, ...],   the body's recolour (skin.json), up to 8 windows
//	 "smoke": {"hue": 36, "sat": 0.08, "value": [0.09, 0.17], "below": 0.42},   optional: dark smoke's colour
//	 "overrides": [{"ability": "q", "recolor": [...]}, {"effect": "<effect name>", "keep": true}, ...]}
//
// effects/<texture>.png: a texture the effects draw replaced (its file name without .dds; its size; laid over the
// shipped texture by its alpha, as a skin's texture drop).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"math"
	"path"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/skins"
)

// FormatRules is effects.json's rule form.
const FormatRules = 2

// EffectsDir is the rule form's own textures' folder.
const EffectsDir = "effects"

// The rule form's bounds.
const (
	MaxFxWindows   = skinlimit.FxWindows   // hue windows of one recolour
	MaxFxOverrides = skinlimit.FxOverrides // overrides
	MaxFxEffects   = skinlimit.FxEffects   // effect copies of one skin (all mappings)
	MaxFxTextures  = skinlimit.FxTextures  // texture copies of one skin (all mappings, the models' textures included)
	MaxFxModels    = skinlimit.FxModels    // model copies of one skin
	// MaxFxBytes bounds what one skin adds to the effect package (its copies in the four directories) and to its
	// art (the texture and model copies), each.
	MaxFxBytes = skinlimit.FxBytes
	// The default of smoke.below (SKIN2h's dark band ends at 0.42).
	defaultSmokeBelow = 0.42
)

// EffectsRules is effects.json format 2.
type EffectsRules struct {
	Format    int           `json:"format"`
	Recolor   []SpecRecolor `json:"recolor,omitempty"`
	Smoke     *SpecSmoke    `json:"smoke,omitempty"`
	Overrides []FxOverride  `json:"overrides,omitempty"`
}

// SpecSmoke is a dark smoke's colour (content.FxSmoke): a key below below (0..1, default 0.42) of a component that
// draws dark becomes hue, sat and value[0] (black) to value[1] (at below).
type SpecSmoke struct {
	Hue   float64   `json:"hue"`
	Sat   float64   `json:"sat"`
	Value []float64 `json:"value"`
	Below *float64  `json:"below,omitempty"`
}

// FxOverride changes the mapping of one ability's events (ability: an id of skinc effects' abilities) or of one
// effect (effect: its name) wherever it plays: keep leaves them the default's; recolor and smoke replace the global
// ones (each when given), no_smoke drops the smoke. An effect's override wins over its ability's.
type FxOverride struct {
	Ability string        `json:"ability,omitempty"`
	Effect  string        `json:"effect,omitempty"`
	Keep    bool          `json:"keep,omitempty"`
	Recolor []SpecRecolor `json:"recolor,omitempty"`
	Smoke   *SpecSmoke    `json:"smoke,omitempty"`
	NoSmoke bool          `json:"no_smoke,omitempty"`
}

// effectsFormat is the format effects.json names (a lenient read; the strict one follows): 1 when it names none.
func effectsFormat(b []byte) int {
	var v struct {
		Format json.RawMessage `json:"format"`
	}
	if json.Unmarshal(b, &v) != nil || len(v.Format) == 0 {
		return 1
	}
	var n int
	if json.Unmarshal(v.Format, &n) != nil {
		return 1
	}
	return n
}

// checkRules is the rule form's rules that need no game: the numbers (effects.range), the overrides' shape
// (effects.look), the own textures' folder (effects.textures) and the advice (effects.advice, warnings).
func checkRules(p *Package, r *EffectsRules) []Finding {
	var out []Finding
	add := func(rule, sev, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: sev, Skin: p.Name, File: EffectsFile, Message: fmt.Sprintf(format, a...)})
	}
	windows := func(at string, list []SpecRecolor) {
		if len(list) > MaxFxWindows {
			add(RuleEffectsRange, Error, "%s: %d windows; at most %d", at, len(list), MaxFxWindows)
		}
		for i := range list {
			if msg := checkRecolor(&list[i]); msg != "" {
				add(RuleEffectsRange, Error, "%s[%d]: %s", at, i, msg)
				continue
			}
			w := list[i]
			// advice: a warm target of low saturation reads as khaki or tan over the grass (SKIN2h run 3)
			lowSat := (w.SatScale != nil && *w.SatScale < 0.75) || w.SatAdd < -0.1
			warm := (w.To[0] >= 15 && w.To[0] <= 75) || (w.To[1] >= 15 && w.To[1] <= 75)
			if warm && lowSat {
				add(RuleEffectsAdvice, Warning, "%s[%d]: a warm hue of low saturation blends to khaki or tan over the green grass; keep it saturated or neutral", at, i)
			}
			if jump := hueJump(w); w.Feather > 5 && jump > 90 {
				add(RuleEffectsAdvice, Warning, "%s[%d]: a feather over a %.0f-degree jump blends the old and new colour in between (red to blue gives violet): keep the feather at 5 or less", at, i, jump)
			}
			if w.Lift != nil && *w.Lift > 1.5 {
				add(RuleEffectsAdvice, Warning, "%s[%d]: lift %v: the game draws effect colours brighter than their values; a lifted smoke turns into a fog", at, i, *w.Lift)
			}
		}
	}
	smoke := func(at string, s *SpecSmoke) {
		if s == nil {
			return
		}
		switch {
		case !in(s.Hue, 0, 360) || !in(s.Sat, 0, 1):
			add(RuleEffectsRange, Error, "%s: hue %v (0..360), sat %v (0..1)", at, s.Hue, s.Sat)
		case len(s.Value) != 2 || !in(s.Value[0], 0, 1) || !in(s.Value[1], 0, 1):
			add(RuleEffectsRange, Error, "%s: value is two numbers 0..1", at)
		case s.Below != nil && !in(*s.Below, 0.05, 1):
			add(RuleEffectsRange, Error, "%s: below %v: 0.05..1", at, *s.Below)
		default:
			if s.Value[0] > 0.25 || s.Value[1] > 0.25 {
				add(RuleEffectsAdvice, Warning, "%s: value %v: the game draws a smoke key far brighter than its value (a grey steam is 0.09 to 0.17); above 0.25 it reads as a white fog that hides the shaper", at, s.Value)
			}
			if s.Sat >= 0.15 && s.Sat < 0.6 && s.Hue >= 15 && s.Hue <= 75 {
				add(RuleEffectsAdvice, Warning, "%s: a translucent warm smoke of low saturation blends to khaki over the grass; keep it saturated or neutral (sat under 0.15)", at)
			}
		}
	}
	if r.Format != FormatRules {
		add(RuleFormatVersion, Error, "format %d; the rule form is format %d", r.Format, FormatRules)
	}
	windows("recolor", r.Recolor)
	smoke("smoke", r.Smoke)
	if len(r.Overrides) > MaxFxOverrides {
		add(RuleEffectsLook, Error, "%d overrides; at most %d", len(r.Overrides), MaxFxOverrides)
	}
	something := len(r.Recolor) > 0 || r.Smoke != nil
	seen := map[string]bool{}
	for i, o := range r.Overrides {
		at := fmt.Sprintf("overrides[%d]", i)
		switch {
		case (o.Ability == "") == (o.Effect == ""):
			add(RuleEffectsLook, Error, "%s: names one ability or one effect", at)
		case o.Ability != "" && !containsFold(skins.AbilityIDs(), o.Ability):
			add(RuleEffectsLook, Error, "%s: ability %q; one of %s", at, o.Ability, strings.Join(skins.AbilityIDs(), ", "))
		case o.Effect != "" && (len(o.Effect) > MaxEffectNameLen || !effectNameRE.MatchString(o.Effect)):
			add(RuleEffectsNames, Error, "%s: effect %q: A-Z, a-z, 0-9 and _, at most %d characters", at, o.Effect, MaxEffectNameLen)
		}
		key := strings.ToLower("a:" + o.Ability + "|e:" + o.Effect)
		if seen[key] {
			add(RuleEffectsLook, Error, "%s: %s%s has an override already", at, o.Ability, o.Effect)
		}
		seen[key] = true
		switch {
		case o.Keep && (o.Recolor != nil || o.Smoke != nil || o.NoSmoke):
			add(RuleEffectsLook, Error, "%s: keep leaves the effects the default's: no recolor, smoke or no_smoke with it", at)
		case !o.Keep && o.Recolor == nil && o.Smoke == nil && !o.NoSmoke:
			add(RuleEffectsLook, Error, "%s: keep, recolor, smoke or no_smoke", at)
		case o.Smoke != nil && o.NoSmoke:
			add(RuleEffectsLook, Error, "%s: smoke or no_smoke, not both", at)
		}
		windows(at+".recolor", o.Recolor)
		smoke(at+".smoke", o.Smoke)
		something = something || len(o.Recolor) > 0 || o.Smoke != nil
	}
	if !something && !hasEffectsDir(p) {
		add(RuleEffectsLook, Error, "the rules change nothing: give recolor, smoke, an override with either, or a texture in effects/")
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func hasEffectsDir(p *Package) bool {
	for f := range p.Files {
		if strings.HasPrefix(f, EffectsDir+"/") {
			return true
		}
	}
	return false
}

func specRecolors(list []SpecRecolor) []content.Recolor {
	out := make([]content.Recolor, 0, len(list))
	for i := range list {
		out = append(out, recolor(&list[i]))
	}
	return out
}

func specSmoke(s *SpecSmoke) *content.FxSmoke {
	if s == nil {
		return nil
	}
	below := defaultSmokeBelow
	if s.Below != nil {
		below = *s.Below
	}
	return &content.FxSmoke{Hue: s.Hue, Sat: s.Sat, Below: below, Value: [2]float64{s.Value[0], s.Value[1]}}
}

// fxLook is one mapping before its files are planned.
type fxLook struct {
	recolor []content.Recolor
	smoke   *content.FxSmoke
	effects []string // the source effects copied in it (lower case)
}

func (l fxLook) key() string { return fmt.Sprintf("%v|%+v", l.recolor, l.smoke) }

func (l fxLook) empty() bool { return len(l.recolor) == 0 && l.smoke == nil }

// resolveRules compiles the rule form against the shaper's inventory into the skin's events and fire (SKINFX). The
// findings: effects.shaper (the shaper's effects can't be recoloured safely), effects.target (an override names no
// ability or effect of the shaper), effects.textures (an own texture), effects.limits, build.fail.
func resolveRules(p *Package, g *Game, sh Shaper, s *content.CustomSkin, ts []skins.BaseTexture) []Finding {
	var out []Finding
	add := func(rule, file, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: Error, Skin: p.Name, File: file, Message: fmt.Sprintf(format, a...)})
	}
	r := p.Rules
	inv, err := g.Inventory(sh, false)
	if err != nil {
		add(RuleBuild, EffectsFile, "the effect inventory: %v", err)
		return out
	}
	if inv.Refused != "" {
		add(RuleEffectsShaper, EffectsFile, "%s's ability effects can't be recoloured safely: %s (a skin without effects.json is allowed)", sh.Title, inv.Refused)
		return out
	}
	// the overrides' targets
	abilities, effects := map[string]bool{}, map[string]string{}
	for _, ev := range inv.Events {
		abilities[ev.Ability] = true
	}
	family := map[string]string{}
	for _, e := range inv.Effects {
		effects[strings.ToLower(e.Name)] = e.Name
		if e.Family != "" {
			family[strings.ToLower(e.Name)] = e.Family
		}
	}
	byAbility, byEffect := map[string]FxOverride{}, map[string]FxOverride{}
	for i, o := range r.Overrides {
		switch {
		case o.Ability != "" && !abilities[strings.ToLower(o.Ability)]:
			add(RuleEffectsTarget, EffectsFile, "overrides[%d]: %s has no event of ability %s (skinc effects %s lists them)", i, sh.Title, o.Ability, sh.Key)
		case o.Effect != "" && effects[strings.ToLower(o.Effect)] == "":
			add(RuleEffectsTarget, EffectsFile, "overrides[%d]: %s plays no effect %s (skinc effects %s lists them)", i, sh.Title, o.Effect, sh.Key)
		case o.Ability != "":
			byAbility[strings.ToLower(o.Ability)] = o
		default:
			byEffect[strings.ToLower(o.Effect)] = o
		}
	}
	global := fxLook{recolor: specRecolors(r.Recolor), smoke: specSmoke(r.Smoke)}
	lookOf := func(o FxOverride) (fxLook, bool) {
		if o.Keep {
			return fxLook{}, false
		}
		l := global
		if o.Recolor != nil {
			l.recolor = specRecolors(o.Recolor)
		}
		switch {
		case o.Smoke != nil:
			l.smoke = specSmoke(o.Smoke)
		case o.NoSmoke:
			l.smoke = nil
		}
		return l, true
	}
	var looks []fxLook
	index := map[string]int{}
	lookIndex := func(l fxLook) int {
		k := l.key()
		if i, ok := index[k]; ok {
			return i
		}
		index[k] = len(looks)
		looks = append(looks, l)
		return len(looks) - 1
	}
	if !global.empty() {
		lookIndex(global)
	}
	// own textures: effects/<file name>.png, each a texture some effect of the shaper draws
	drops := map[string]content.TextureDrop{} // texture path (lower case) -> drop
	byStem := map[string][]string{}
	addStem := func(p string) {
		stem := strings.ToLower(strings.TrimSuffix(path.Base(p), path.Ext(p)))
		if !containsFold(byStem[stem], p) {
			byStem[stem] = append(byStem[stem], p)
		}
	}
	for _, t := range inv.Textures {
		if t.Path != "" {
			addStem(t.Path)
		}
	}
	for _, m := range inv.Models { // a copied model's textures below the hero's folder
		if m.InHero {
			for _, t := range m.Textures {
				if strings.HasPrefix(strings.ToLower(t), strings.ToLower(heroOf(sh.ModelPath))+"/") {
					addStem(t)
				}
			}
		}
	}
	var files []string
	for f := range p.Files {
		if strings.HasPrefix(f, EffectsDir+"/") {
			files = append(files, f)
		}
	}
	sort.Strings(files)
	paths := g.TexturePaths()
	for _, f := range files {
		stem := strings.ToLower(strings.TrimSuffix(path.Base(f), ".png"))
		list := byStem[stem]
		switch {
		case !strings.HasSuffix(strings.ToLower(f), ".png") || strings.HasSuffix(strings.ToLower(f), ".delta.png"):
			add(RuleEffectsTextures, f, "an own effect texture is a whole PNG, <texture name>.png")
			continue
		case len(list) == 0:
			add(RuleEffectsTextures, f, "names no texture %s's effects draw (skinc effects %s --json lists them)", sh.Title, sh.Key)
			continue
		case len(list) > 1:
			add(RuleEffectsTextures, f, "the effects draw %d textures of that name (%s): not taken", len(list), strings.Join(list, ", "))
			continue
		}
		ff := paths[uint64(bmdl.FNV1(list[0]))]
		raw, err := g.Archive(ff.Archive)
		var info dds.Info
		if err == nil {
			var b []byte
			if b, err = skins.ReadHeroFile(raw, ff.Path); err == nil {
				if info, err = dds.ReadInfo(b); err == nil {
					_, _, _, err = dds.Decode(b) // a format the codec reads (DXT1, DXT5, A8R8G8B8)
				}
			}
		}
		if err != nil {
			add(RuleBuild, f, "%s: %v", list[0], err)
			continue
		}
		cfg, cerr := png.DecodeConfig(bytes.NewReader(p.Files[f]))
		if cerr != nil || cfg.Width != info.W || cfg.Height != info.H {
			add(RuleTextureSize, f, "%d x %d; %s is %d x %d", cfg.Width, cfg.Height, list[0], info.W, info.H)
			continue
		}
		drops[strings.ToLower(list[0])] = content.TextureDrop{Texture: ff.Path, File: f}
	}
	if len(drops) > 0 && global.empty() { // a drop alone: the effects drawing it are copied with no recolour
		lookIndex(global)
	}
	// the events: each entry's effect in its look, or kept
	type copyKey struct {
		look int
		from string
	}
	names := map[copyKey]string{}
	keptFamilies := map[string]bool{}
	for _, ev := range inv.Events {
		se := content.SkinEvent{Event: ev.Event, Def: p.Name + "_" + ev.Event, Look: content.LookMap}
		viewerKept := map[string]bool{}
		for _, e := range ev.Effects {
			if len(e.Viewer) > 0 || !e.Drawn {
				viewerKept[strings.ToLower(e.Name)] = true
			}
		}
		done := map[string]bool{}
		for _, e := range ev.Effects {
			low := strings.ToLower(e.Name)
			if done[low] {
				continue
			}
			done[low] = true
			if viewerKept[low] {
				se.Keep = append(se.Keep, e.Name)
				continue
			}
			l, ok := global, !global.empty() || len(drops) > 0
			if o, has := byAbility[strings.ToLower(ev.Ability)]; has {
				l, ok = lookOf(o)
			}
			if f := family[low]; f != "" { // a colour-coded cue: only an effect override recolours it
				ok = false
				keptFamilies[f] = true
			}
			if o, has := byEffect[low]; has {
				l, ok = lookOf(o)
			}
			if !ok || (l.empty() && !drawsAny(inv, e.Name, drops)) {
				se.Keep = append(se.Keep, e.Name)
				continue
			}
			k := lookIndex(l)
			ck := copyKey{k, low}
			name, ok := names[ck]
			if !ok {
				name = p.Name + "_" + e.Name
				if k > 0 {
					name = fmt.Sprintf("%s_fx%d_%s", p.Name, k, e.Name)
				}
				names[ck] = name
				looks[k].effects = append(looks[k].effects, low)
			}
			se.Effects = append(se.Effects, content.EffectAlias{From: e.Name, Name: name, Map: k})
		}
		if len(se.Effects) > 0 {
			s.Events = append(s.Events, se)
		}
	}
	var dropPaths []string
	for low := range drops {
		dropPaths = append(dropPaths, low)
	}
	sort.Strings(dropPaths)
	for _, low := range dropPaths {
		if !drawnBy(inv, low, looks) {
			add(RuleEffectsTextures, drops[low].File, "%s is drawn by no effect the rules copy", drops[low].Texture)
		}
	}
	var kept []string
	for f := range keptFamilies {
		kept = append(kept, f)
	}
	sort.Strings(kept)
	for _, f := range kept {
		out = append(out, Finding{Rule: RuleEffectsAdvice, Severity: Warning, Skin: p.Name, File: EffectsFile, Message: fmt.Sprintf(
			"the colour-coded effects of %s's family (alike but for their colours: a cue the player reads by its colour) keep their colours; an effect override recolours one (skinc effects %s lists the family)", f, sh.Key)})
	}
	if len(s.Events) == 0 {
		add(RuleEffectsLook, EffectsFile, "the rules keep every effect of %s: nothing to build (leave effects.json out)", sh.Title)
		return out
	}
	if len(names) > MaxFxEffects {
		add(RuleEffectsLimits, EffectsFile, "%d effect copies; at most %d", len(names), MaxFxEffects)
	}
	// the files each look changes
	fire := &content.SkinFire{Hero: heroOf(sh.ModelPath)}
	tmp := content.CustomSkin{Name: s.Name, Art: &content.SkinArt{Folder: Folder(p.Name, sh)}, Fire: fire}
	var heroRaw []byte
	if heroRaw, err = g.Archive(sh.Archive); err != nil {
		add(RuleBuild, EffectsFile, "%s: %v", sh.Archive, err)
		return out
	}
	var basePaths []string
	for _, t := range ts {
		basePaths = append(basePaths, t.Path)
	}
	nTex, nModels := 0, 0
	for k, l := range looks {
		m := content.FxMap{Recolor: l.recolor, Smoke: l.smoke, FS: p.FS()}
		for _, d := range drops {
			m.Drops = append(m.Drops, d)
		}
		sort.Slice(m.Drops, func(i, j int) bool { return m.Drops[i].Texture < m.Drops[j].Texture })
		texs, models := lookFiles(inv, l.effects)
		taken := map[string]bool{}
		for _, tp := range texs {
			ff, ok := paths[uint64(bmdl.FNV1(tp))]
			if !ok {
				continue
			}
			raw, err := g.Archive(ff.Archive)
			var b []byte
			if err == nil {
				b, err = skins.ReadHeroFile(raw, ff.Path)
			}
			var changes bool
			if err == nil {
				changes, err = skins.MapChanges(b, m, ff.Path)
			}
			if err != nil {
				add(RuleBuild, EffectsFile, "%s: %v", tp, err)
				continue
			}
			if changes {
				ff.Copy = skins.FxTextureName(tmp, k, ff.Path, taken)
				m.Textures = append(m.Textures, ff)
			}
		}
		for _, mp := range models {
			changes, n, err := skins.MapModelChanges(tmp, m, heroRaw, mp, basePaths)
			if err != nil {
				add(RuleBuild, EffectsFile, "%s: %v", mp, err)
				continue
			}
			if changes {
				m.Models = append(m.Models, mp)
				nTex += n
			}
		}
		nTex += len(m.Textures)
		nModels += len(m.Models)
		fire.Maps = append(fire.Maps, m)
	}
	if nTex > MaxFxTextures || nModels > MaxFxModels {
		add(RuleEffectsLimits, EffectsFile, "%d texture and %d model copies; at most %d and %d", nTex, nModels, MaxFxTextures, MaxFxModels)
	}
	s.Fire = fire
	return out
}

// drawsAny says whether an effect draws one of the dropped textures (a mapping that changes no colour copies only
// those).
func drawsAny(inv *skins.FxInventory, effect string, drops map[string]content.TextureDrop) bool {
	for _, e := range inv.Effects {
		if strings.EqualFold(e.Name, effect) {
			for _, t := range effectTextures(inv, e) {
				if _, ok := drops[strings.ToLower(t)]; ok {
					return true
				}
			}
		}
	}
	return false
}

// effectTextures are the textures an effect draws: its components' and its models'.
func effectTextures(inv *skins.FxInventory, e skins.FxEffectInfo) []string {
	out := append([]string(nil), e.Textures...)
	for _, m := range inv.Models {
		if containsFold(e.Models, m.Path) {
			out = append(out, m.Textures...)
		}
	}
	return out
}

// drawnBy says whether a texture (lower-case path) is drawn by an effect some look copies.
func drawnBy(inv *skins.FxInventory, low string, looks []fxLook) bool {
	for _, l := range looks {
		for _, e := range inv.Effects {
			if !containsFold(l.effects, e.Name) {
				continue
			}
			for _, t := range effectTextures(inv, e) {
				if strings.ToLower(t) == low {
					return true
				}
			}
		}
	}
	return false
}

// lookFiles are the texture paths (known paths only) and the hero archive's models the effects of a look draw,
// sorted.
func lookFiles(inv *skins.FxInventory, effects []string) (texs, models []string) {
	want := map[string]bool{}
	for _, e := range effects {
		want[e] = true
	}
	inHero := map[string]bool{}
	for _, m := range inv.Models {
		inHero[strings.ToLower(m.Path)] = m.InHero
	}
	seenT, seenM := map[string]bool{}, map[string]bool{}
	for _, e := range inv.Effects {
		if !want[strings.ToLower(e.Name)] {
			continue
		}
		for _, t := range e.Textures {
			if !strings.HasPrefix(t, "0x") && !seenT[strings.ToLower(t)] {
				seenT[strings.ToLower(t)] = true
				texs = append(texs, t)
			}
		}
		for _, m := range e.Models {
			if inHero[strings.ToLower(m)] && !seenM[strings.ToLower(m)] {
				seenM[strings.ToLower(m)] = true
				models = append(models, m)
			}
		}
	}
	sort.Slice(texs, func(i, j int) bool { return strings.ToLower(texs[i]) < strings.ToLower(texs[j]) })
	sort.Slice(models, func(i, j int) bool { return strings.ToLower(models[i]) < strings.ToLower(models[j]) })
	return texs, models
}

// fxArtRE matches the rule form's art files (a map's texture and model copies).
var fxArtRE = regexp.MustCompile(`/(textures|models)/fx\d+_`)

// FxSizes are what a skin's rule form adds: bytes to the effect package (its copies in the four directories) and
// bytes of art (the texture and model copies).
func FxSizes(g *Game, b *Built) (effects, art int, err error) {
	if b.Effects != nil {
		eff, err := g.Archive(path.Base(skins.EffectsSource))
		if err != nil {
			return 0, 0, err
		}
		base, err := skins.ShippedEffectsSize(eff)
		if err != nil {
			return 0, 0, err
		}
		effects = len(b.Effects) - base
	}
	for _, f := range b.Source.Files {
		if fxArtRE.MatchString(f.Name) {
			art += len(f.Data)
		}
	}
	return effects, art, nil
}

// fxLimits is effects.limits on a built skin: the bytes its rule form adds.
func fxLimits(g *Game, name string, b *Built) []Finding {
	eff, art, err := FxSizes(g, b)
	if err != nil {
		return []Finding{{Rule: RuleBuild, Severity: Error, Skin: name, File: EffectsFile, Message: err.Error()}}
	}
	if eff > MaxFxBytes || art > MaxFxBytes {
		return []Finding{{Rule: RuleEffectsLimits, Severity: Error, Skin: name, File: EffectsFile, Message: fmt.Sprintf(
			"the effects add %d bytes to the effect package and %d bytes of art; at most %d each", eff, art, MaxFxBytes)}}
	}
	return nil
}

// hueJump is how far a window moves its hues (the windows' middles, around the circle).
func hueJump(w SpecRecolor) float64 {
	d := math.Mod(math.Abs((w.Hue[0]+w.Hue[1])/2-(w.To[0]+w.To[1])/2), 360)
	return math.Min(d, 360-d)
}
