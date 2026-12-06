package skins

// SKINFX: a shaper's effect inventory, derived from the player's own game files, so a skin's effects can be written
// as rules for any shaper (and an editor can offer them):
//
//   - its skinned events: every ServerEventDef whose SkinnedEvent list names the shaper's default skin, the default's
//     def and the effects that def plays (each entry's names: name and the per-viewer names, friendlyName, enemyName,
//     selfName, ...: a team cue);
//   - each effect's tree in the effect directories (Effects.package, four quality groups), walked as the fire copier
//     walks it (fire.go): its components by type, their colour keys and blend, the textures they draw (directly or
//     through a material's texture parameters; by path where an archive has it) and the models;
//   - the abilities, where the data says so: the PlayerClass's ability scripts (basic, Q, W, E, R, passive, the
//     alternates, the emote) in ServerData.package and the modifier and projectile scripts they name (string
//     constants), each event an ability's whose script names "<event>.ServerEventDef"; an event no script names is
//     grouped by its name's tokens (marked "name");
//   - the safety: a dry run of the copier over every effect the rule form would copy, in every quality group (its
//     index check included): an error refuses the shaper's recolour (Refused), never a guess.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/snap"
)

// FxSource is what an inventory reads of the player's own game files (whole files, untouched).
type FxSource struct {
	AssetData, Effects, ServerData []byte
	Class, BaseSkin                string // the PlayerClass ("PC_ShadowAssassin") and the default skin's skinName
	Hero                           string // the hero folder ("Heroes/ShadowAssassin")
	HeroArchive                    string // the hero archive ("ShadowAssassin.snap")
	// Textures maps a texture path's key (FNV-1 of the lower-cased path) to its archive and path (every .dds of the
	// game's archives).
	Textures map[uint64]content.FxFile
	// Archive reads a shipped archive by name (the hero archive's models; with Details, the textures).
	Archive func(string) ([]byte, error)
	// Details: the textures' sizes and colours (decoded; skinc effects), not needed by the compiler.
	Details bool
}

// FxInventory is a shaper's effect inventory (skinc effects <shaper> --json).
type FxInventory struct {
	Class     string          `json:"class"`
	BaseSkin  string          `json:"base_skin"`
	Hero      string          `json:"hero"`
	Abilities []FxAbility     `json:"abilities"`
	Events    []FxEvent       `json:"events"`
	Effects   []FxEffectInfo  `json:"effects"`
	Textures  []FxTextureInfo `json:"textures"`
	Models    []FxModelInfo   `json:"models"`
	// Refused says why the rule form can't recolour this shaper's effects ("" when it can): the copier's dry run
	// failed.
	Refused string `json:"refused,omitempty"`
}

// FxAbility is one of the shaper's ability scripts and its id in the rules (basic, q, w, e, r, passive, emote,
// alt_basic, alt_q ...).
type FxAbility struct {
	ID     string `json:"id"`
	Script string `json:"script"`
}

// FxEvent is one skinned event: the default skin's def and its effect entries.
type FxEvent struct {
	Event     string        `json:"event"`
	Def       string        `json:"def"`
	Ability   string        `json:"ability,omitempty"`    // the ability id ("" none known)
	AbilityBy string        `json:"ability_by,omitempty"` // "script" (an ability's script names it) or "name" (its name's tokens)
	Effects   []FxDefEffect `json:"effects"`
}

// FxDefEffect is one effect entry of a def: its name, the per-viewer members set (a team cue: kept by the rule
// form) and whether every effect directory exports it (else it draws nothing and is kept).
type FxDefEffect struct {
	Name   string   `json:"name"`
	Viewer []string `json:"viewer,omitempty"`
	Drawn  bool     `json:"drawn"`
}

// FxEffectInfo is one effect's tree (in the quality group 0x40450202; the textures and models of all four).
type FxEffectInfo struct {
	Name       string              `json:"name"`
	Index      int                 `json:"index"`
	Events     []string            `json:"events"`
	Abilities  []string            `json:"abilities,omitempty"`
	Components map[string]int      `json:"components"` // by type: effects, particles, spawners, ribbons, models; shared types by name
	Colors     []FxComponentColors `json:"colors"`
	Textures   []string            `json:"textures,omitempty"` // paths; a key no archive names as "0x<key>"
	Models     []string            `json:"models,omitempty"`
	// Family names a colour-coded family the effect belongs to ("" none): three or more effects of the shaper built
	// alike (the same components and blends) whose colours differ (three or more hue bins): a cue a
	// player reads by its colour (Basko's six passive buffs, one colour per stat). The rule form keeps them unless an
	// effect override names one.
	Family string `json:"family,omitempty"`
}

// FxComponentColors are one component's colour keys (RGB, a key may pass 1) and how it draws: alpha, additive,
// mode 2, material (its shader decides) or tint (a spawner's, which multiplies what it spawns).
type FxComponentColors struct {
	Type  string       `json:"type"`
	Index int          `json:"index"`
	Blend string       `json:"blend"`
	Keys  [][3]float32 `json:"keys"`
}

// FxTextureInfo is a texture the effects draw.
type FxTextureInfo struct {
	Path      string   `json:"path,omitempty"`
	Archive   string   `json:"archive,omitempty"`
	Key       string   `json:"key"`
	Materials []string `json:"materials,omitempty"` // the materials it is drawn through ("0x<id>")
	Effects   []string `json:"effects"`
	W         int      `json:"w,omitempty"`
	H         int      `json:"h,omitempty"`
	Palette   bool     `json:"palette,omitempty"`  // one texel high or wide: a gradient a shader maps through
	Coloured  bool     `json:"coloured,omitempty"` // at least 1 % of its texels have chroma 0.1 or more
	Hues      []int    `json:"hues,omitempty"`     // the centres of the 30-degree bins with a tenth of its coloured texels or more
}

// FxModelInfo is a model the effects draw: in the hero's archive (so a copy can be made) or not (shared).
type FxModelInfo struct {
	Path     string   `json:"path"`
	InHero   bool     `json:"in_hero"`
	Textures []string `json:"textures,omitempty"`
	Effects  []string `json:"effects"`
}

// The effect directory group whose indexes the inventory reports (the docs' SKIN2b-2l numbers).
const fxMainGroup = 0x40450202

// The ServerData scripts (bufficons: type FNV-1 "lua").
const scriptType = 0x3681D755

// The PlayerClass members that name ability scripts, and their ids in the rules.
var abilityMembers = [][2]string{
	{"basic", "basicAbility"}, {"q", "specialAbility1"}, {"w", "specialAbility2"}, {"e", "specialAbility3"},
	{"r", "specialAbility4"}, {"passive", "passiveAbility"}, {"alt_basic", "alternateBasic"},
	{"alt_q", "alternateAbility1"}, {"alt_w", "alternateAbility2"}, {"alt_e", "alternateAbility3"},
	{"alt_r", "alternateAbility4"}, {"emote", "emoteAbility"},
}

// AbilityIDs are the ids an override may name.
func AbilityIDs() []string {
	out := make([]string, 0, len(abilityMembers))
	for _, a := range abilityMembers {
		out = append(out, a[0])
	}
	return out
}

// effdirs are an effect package's four directories, by group.
func effdirs(effects []byte) (map[uint32][]byte, []uint32, error) {
	pkg, err := dbpf.Parse(effects)
	if err != nil {
		return nil, nil, fmt.Errorf("skins: Effects.package: %w", err)
	}
	out := map[uint32][]byte{}
	var groups []uint32
	for _, e := range pkg.Entries {
		if e.Type != effdirType || e.Instance != effdirInstance {
			continue
		}
		d, err := pkg.Read(e)
		if err != nil {
			return nil, nil, err
		}
		out[e.Group] = d
		groups = append(groups, e.Group)
	}
	if len(groups) == 0 {
		return nil, nil, errors.New("skins: Effects.package has no effect directory")
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i] < groups[j] })
	return out, groups, nil
}

// Inventory derives a shaper's effect inventory.
func Inventory(src FxSource) (*FxInventory, error) {
	a, err := snap.Parse(src.AssetData)
	if err != nil {
		return nil, err
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		return nil, err
	}
	g := &game{a: a, byName: map[string]snap.Entry{}, ts: ts}
	for _, e := range a.Entries {
		g.byName[strings.ToLower(e.Name)] = e
	}
	inv := &FxInventory{Class: src.Class, BaseSkin: src.BaseSkin, Hero: src.Hero}
	if inv.Events, err = g.skinnedDefs(src.BaseSkin); err != nil {
		return nil, err
	}
	dirs, groups, err := effdirs(src.Effects)
	if err != nil {
		return nil, err
	}
	layouts := map[uint32]*fullLayout{}
	exported := map[uint32]map[uint64]int{}
	for _, grp := range groups {
		l, err := readFull(dirs[grp])
		if err != nil {
			inv.Refused = fmt.Sprintf("effect directory %08x: %v", grp, err)
			return inv, nil
		}
		layouts[grp] = l
		ex := map[uint64]int{}
		for _, x := range l.exports {
			ex[x[1]] = int(x[0])
		}
		exported[grp] = ex
	}
	main := groups[0]
	if _, ok := dirs[fxMainGroup]; ok {
		main = fxMainGroup
	}
	// the effects: every name an entry plays, drawn when every directory exports it
	byName := map[string]*FxEffectInfo{}
	var order []string
	for i := range inv.Events {
		ev := &inv.Events[i]
		for k := range ev.Effects {
			e := &ev.Effects[k]
			key := uint64(bmdl.FNV1(e.Name))
			e.Drawn = true
			for _, grp := range groups {
				if _, ok := exported[grp][key]; !ok {
					e.Drawn = false
				}
			}
			if !e.Drawn {
				continue
			}
			low := strings.ToLower(e.Name)
			info, ok := byName[low]
			if !ok {
				info = &FxEffectInfo{Name: e.Name, Index: exported[main][key], Components: map[string]int{}}
				byName[low] = info
				order = append(order, low)
			}
			if !containsFold(info.Events, ev.Event) {
				info.Events = append(info.Events, ev.Event)
			}
		}
	}
	// the abilities
	if inv.Abilities, err = g.fxAbilities(src, inv.Events); err != nil {
		return nil, err
	}
	// the trees
	texInfo := map[uint64]*FxTextureInfo{}
	modelInfo := map[string]*FxModelInfo{}
	var hero *heroArchive
	if src.Archive != nil && src.HeroArchive != "" {
		if raw, err := src.Archive(src.HeroArchive); err == nil {
			hero, _ = openHero(raw)
		}
	}
	for _, low := range order {
		info := byName[low]
		for _, ev := range inv.Events {
			if containsFold(info.Events, ev.Event) && ev.Ability != "" && !containsFold(info.Abilities, ev.Ability) {
				info.Abilities = append(info.Abilities, ev.Ability)
			}
		}
		for _, grp := range groups {
			w := &fxWalk{d: dirs[grp], l: layouts[grp], seen: map[[2]int]bool{}, main: grp == main, info: info}
			w.effect(exported[grp][uint64(bmdl.FNV1(info.Name))])
			for _, k := range w.textures {
				w.addTexture(k, texInfo, src.Textures)
			}
			for _, p := range w.models {
				if !containsFold(info.Models, p) {
					info.Models = append(info.Models, p)
				}
				m, ok := modelInfo[strings.ToLower(p)]
				if !ok {
					m = &FxModelInfo{Path: p}
					if hero != nil {
						if raw, err := hero.read(p); err == nil {
							m.InHero = true
							m.Textures, _ = ModelTextures(raw)
						}
					}
					modelInfo[strings.ToLower(p)] = m
				}
				if !containsFold(m.Effects, info.Name) {
					m.Effects = append(m.Effects, info.Name)
				}
			}
		}
		for k, t := range texInfo {
			if containsFold(t.Effects, info.Name) {
				name := t.Path
				if name == "" {
					name = fmt.Sprintf("0x%x", k)
				}
				if !containsFold(info.Textures, name) {
					info.Textures = append(info.Textures, name)
				}
			}
		}
		sort.Strings(info.Textures)
		inv.Effects = append(inv.Effects, *info)
	}
	for _, t := range texInfo {
		if src.Details && t.Path != "" && src.Archive != nil {
			textureDetails(t, src.Archive)
		}
		inv.Textures = append(inv.Textures, *t)
	}
	sort.Slice(inv.Textures, func(i, j int) bool { return inv.Textures[i].Key < inv.Textures[j].Key })
	for _, m := range modelInfo {
		inv.Models = append(inv.Models, *m)
	}
	sort.Slice(inv.Models, func(i, j int) bool { return strings.ToLower(inv.Models[i].Path) < strings.ToLower(inv.Models[j].Path) })
	markFamilies(inv.Effects)
	inv.Refused = dryRun(src, dirs, groups, inv)
	return inv, nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// skinnedDefs are the skinned events of a default skin with its defs and their effect entries, by event name.
func (g *game) skinnedDefs(baseSkin string) ([]FxEvent, error) {
	t := g.ts.Type("ServerEventDef")
	if t == nil {
		return nil, errors.New("skins: no ServerEventDef table")
	}
	var names []string
	for _, e := range g.a.Entries {
		if strings.HasSuffix(strings.ToLower(e.Name), ".servereventdef.bin") {
			names = append(names, e.Name)
		}
	}
	sort.Strings(names)
	var out []FxEvent
	for _, name := range names {
		b, err := g.a.Read(g.byName[strings.ToLower(name)])
		if err != nil {
			return nil, err
		}
		if !strings.Contains(strings.ToLower(string(b)), strings.ToLower(baseSkin)) {
			continue
		}
		v, err := g.ts.ParseExact(t, b)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", name, err)
		}
		raw, _ := v.Get("SkinnedEvent")
		list, _ := raw.([]any)
		def := ""
		for _, el := range list {
			if o, ok := el.(*assetdata.Object); ok {
				if sk, _ := o.Get("skin"); strings.EqualFold(fmt.Sprint(sk), baseSkin) {
					d, _ := o.Get("def")
					def, _ = d.(string)
				}
			}
		}
		if def == "" {
			continue
		}
		file := name[strings.LastIndex(name, "/")+1:]
		ev := FxEvent{Event: file[:len(file)-len(".ServerEventDef.bin")], Def: strings.TrimSuffix(def, ".ServerEventDef")}
		_, d, _, err := g.parse("ServerEventDef", def)
		if err != nil {
			return nil, err
		}
		fx, _ := d.Get("effects")
		effects, _ := fx.([]any)
		for _, el := range effects {
			o, ok := el.(*assetdata.Object)
			if !ok {
				continue
			}
			var main string
			var viewer []string
			var others []string
			for _, k := range o.Keys() {
				if !strings.HasSuffix(k, "ame") {
					continue
				}
				val, _ := o.Get(k)
				s, ok := val.(string)
				if !ok || s == "" {
					continue
				}
				if k == "name" {
					main = s
				} else {
					viewer = append(viewer, k)
					others = append(others, s)
				}
			}
			if main != "" {
				ev.Effects = append(ev.Effects, FxDefEffect{Name: main, Viewer: viewer})
			}
			for _, s := range others { // a per-viewer name is an effect of its own, kept with its entry
				ev.Effects = append(ev.Effects, FxDefEffect{Name: s, Viewer: viewer})
			}
		}
		out = append(out, ev)
	}
	return out, nil
}

// fxAbilities are the shaper's ability scripts and each event's ability: an ability's script, or a modifier or
// projectile script it names (string constants, three steps deep, never another ability's script), that names
// "<event>.ServerEventDef" (or the event itself); an event of none by its name's tokens.
func (g *game) fxAbilities(src FxSource, events []FxEvent) ([]FxAbility, error) {
	var abilities []FxAbility
	pt := g.ts.Type("PlayerClass")
	if pt != nil {
		if e, ok := g.byName[strings.ToLower(binPath(src.Class+".PlayerClass"))]; ok {
			b, err := g.a.Read(e)
			if err != nil {
				return nil, err
			}
			pc, err := g.ts.ParseExact(pt, b)
			if err != nil {
				return nil, fmt.Errorf("skins: %s.PlayerClass: %w", src.Class, err)
			}
			for _, m := range abilityMembers {
				if v, _ := pc.Get(m[1]); v != nil {
					if s, ok := v.(string); ok && s != "" {
						abilities = append(abilities, FxAbility{ID: m[0], Script: s})
					}
				}
			}
		}
	}
	scripts := map[uint32]dbpf.Entry{}
	var pkg *dbpf.Package
	if len(src.ServerData) > 0 {
		p, err := dbpf.Parse(src.ServerData)
		if err != nil {
			return nil, fmt.Errorf("skins: ServerData.package: %w", err)
		}
		pkg = p
		for _, e := range p.Entries {
			if e.Type == scriptType {
				if _, ok := scripts[uint32(e.Instance)]; !ok {
					scripts[uint32(e.Instance)] = e
				}
			}
		}
	}
	consts := map[uint32][]string{}
	constants := func(name string) []string {
		id := bmdl.FNV1(name)
		if c, ok := consts[id]; ok {
			return c
		}
		var out []string
		if e, ok := scripts[id]; ok && pkg != nil {
			if b, err := pkg.Read(e); err == nil {
				if f, err := luac.Parse(b); err == nil {
					var walk func(f *luac.Function)
					walk = func(f *luac.Function) {
						for _, c := range f.Constants {
							if s, ok := c.(string); ok {
								out = append(out, s)
							}
						}
						for _, p := range f.Protos {
							walk(p)
						}
					}
					walk(f)
				}
			}
		}
		consts[id] = out
		return out
	}
	evIndex := map[string]int{}
	for i, ev := range events {
		evIndex[strings.ToLower(ev.Event)] = i
	}
	for _, ab := range abilities {
		seen := map[string]bool{}
		var visit func(name string, depth int)
		visit = func(name string, depth int) {
			if seen[strings.ToLower(name)] {
				return
			}
			seen[strings.ToLower(name)] = true
			for _, c := range constants(name) {
				low := strings.ToLower(c)
				ev := strings.TrimSuffix(low, ".servereventdef")
				if i, ok := evIndex[ev]; ok && events[i].Ability == "" {
					events[i].Ability, events[i].AbilityBy = ab.ID, "script"
				}
				if depth < 3 && !strings.HasPrefix(low, "ability_") && !strings.Contains(low, ".") {
					if _, ok := scripts[bmdl.FNV1(low)]; ok {
						visit(c, depth+1)
					}
				}
			}
		}
		visit(ab.Script, 0)
	}
	for i := range events {
		if events[i].Ability == "" {
			if id := abilityByName(events[i].Event); id != "" {
				events[i].Ability, events[i].AbilityBy = id, "name"
			}
		}
	}
	return abilities, nil
}

// abilityByName is an event's ability by its name's tokens: q, w, e or r (also r1..r5 and ult), basic (basic, melee,
// auto, attack), passive (passive, powerup); "" for none.
func abilityByName(event string) string {
	for _, tok := range strings.Split(strings.ToLower(event), "_") {
		switch {
		case tok == "q" || tok == "w" || tok == "e" || tok == "r":
			return tok
		case tok == "ult" || len(tok) == 2 && tok[0] == 'r' && tok[1] >= '1' && tok[1] <= '9':
			return "r"
		case tok == "basic" || tok == "melee" || tok == "auto":
			return "basic"
		case tok == "passive" || tok == "powerup":
			return "passive"
		}
	}
	return ""
}

// fxWalk walks one effect's tree in one directory (the fire copier's walk: nested effects, the copied types, a
// spawner's child by its type).
type fxWalk struct {
	d        []byte
	l        *fullLayout
	seen     map[[2]int]bool
	main     bool // the group whose keys the inventory reports
	info     *FxEffectInfo
	textures []uint64
	models   []string
}

var typeNames = map[int]string{typeNested: "effects", typeParts: "particles", typeSpawner: "spawners", typeRibbon: "ribbons",
	typeModel: "models", 0xA: "lights"}

func typeName(t int) string {
	if n, ok := typeNames[t]; ok {
		return n
	}
	return fmt.Sprintf("type %d", t)
}

func (w *fxWalk) count(t int) {
	if w.main {
		w.info.Components[typeName(t)]++
	}
}

func (w *fxWalk) effect(i int) {
	if w.seen[[2]int{-1, i}] || i < 0 || i >= len(w.l.effects) {
		return
	}
	w.seen[[2]int{-1, i}] = true
	w.count(typeNested)
	be := binary.BigEndian
	for _, b := range w.l.effects[i].blocks {
		idx := int(be.Uint32(w.d[b[2]:]))
		w.component(b[0], idx)
	}
}

func (w *fxWalk) component(typ, i int) {
	if typ == typeNested {
		w.effect(i)
		return
	}
	if w.seen[[2]int{typ, i}] {
		return
	}
	w.seen[[2]int{typ, i}] = true
	w.count(typ)
	sec, ok := w.l.sections[typ]
	if !ok || i < 0 || i >= len(sec.recs) {
		return // a shared type (lights, sounds, ...): drawn as shipped
	}
	r := sec.recs[i]
	be := binary.BigEndian
	if w.main && len(r.colors) > 0 {
		cc := FxComponentColors{Type: typeName(typ), Index: i, Blend: blendOf(w.d, r)}
		for _, at := range r.colors {
			for k, n := 0, int(be.Uint32(w.d[at:])); k < n; k++ {
				var c [3]float32
				for j := range c {
					c[j] = math.Float32frombits(binary.LittleEndian.Uint32(w.d[at+4+12*k+4*j:]))
				}
				cc.Keys = append(cc.Keys, c)
			}
		}
		w.info.Colors = append(w.info.Colors, cc)
	}
	if r.texture >= 0 {
		if k := be.Uint64(w.d[r.texture:]); k != math.MaxUint64 {
			w.textures = append(w.textures, k)
		}
	}
	if typ == typeModel {
		p := w.d[r.model : r.model+modelPathSize]
		if z := strings.IndexByte(string(p), 0); z >= 0 {
			p = p[:z]
		}
		w.models = append(w.models, string(p))
	}
	if r.effect >= 0 && r.etype >= 0 {
		if child := be.Uint32(w.d[r.effect:]); child != 0xFFFFFFFF {
			w.component(int(be.Uint32(w.d[r.etype:])), int(child))
		}
	}
}

// addTexture records a drawn key: a texture path's, or a material's (its texture parameters' keys).
func (w *fxWalk) addTexture(k uint64, out map[uint64]*FxTextureInfo, paths map[uint64]content.FxFile) {
	add := func(key uint64, mat string) {
		t, ok := out[key]
		if !ok {
			t = &FxTextureInfo{Key: fmt.Sprintf("0x%x", key)}
			if f, ok := paths[key]; ok {
				t.Path, t.Archive = f.Path, f.Archive
			}
			out[key] = t
		}
		if mat != "" && !containsFold(t.Materials, mat) {
			t.Materials = append(t.Materials, mat)
		}
		if !containsFold(t.Effects, w.info.Name) {
			t.Effects = append(t.Effects, w.info.Name)
		}
	}
	if mi, ok := w.l.matByID[k]; ok {
		for _, at := range w.l.mats[mi].texAts {
			if tk := binary.BigEndian.Uint64(w.d[at:]); tk != math.MaxUint64 {
				add(tk, fmt.Sprintf("0x%x", k))
			}
		}
		return
	}
	add(k, "")
}

// blendOf names how a component draws (its texture slot's mode, drawsDark's reading).
func blendOf(d []byte, r compRec) string {
	if r.texture < 0 || r.texture+9 >= len(d) {
		return "tint"
	}
	switch m := d[r.texture+9]; m {
	case 0:
		return "alpha"
	case 2:
		return "mode 2"
	case 4, 6:
		return "additive"
	case 0xF:
		return "material"
	default:
		return fmt.Sprintf("mode %d", m)
	}
}

// textureDetails decodes a texture for its size, palette flag and colours.
func textureDetails(t *FxTextureInfo, archive func(string) ([]byte, error)) {
	raw, err := archive(t.Archive)
	if err != nil {
		return
	}
	h, err := openHero(raw)
	if err != nil {
		return
	}
	b, err := h.read(t.Path)
	if err != nil {
		return
	}
	w, ht, px, err := dds.Decode(b)
	if err != nil {
		return
	}
	t.W, t.H, t.Palette = w, ht, w == 1 || ht == 1
	var bins [12]int
	coloured := 0
	for i := 0; i+3 < len(px); i += 4 {
		h, s, v := rgbToHSV(float64(px[i])/255, float64(px[i+1])/255, float64(px[i+2])/255)
		if s*v >= 0.1 {
			coloured++
			bins[int(h/30)%12]++
		}
	}
	n := len(px) / 4
	t.Coloured = n > 0 && coloured*100 >= n
	if coloured > 0 {
		for i, c := range bins {
			if c*10 >= coloured {
				t.Hues = append(t.Hues, i*30+15)
			}
		}
	}
}

// dryRun copies every effect the rule form may copy (drawn, in an entry without per-viewer names) in every group
// with an empty map, as the build does; the first error is the refusal.
func dryRun(src FxSource, dirs map[uint32][]byte, groups []uint32, inv *FxInventory) string {
	s := content.CustomSkin{Name: "fxprobe", Art: &content.SkinArt{Folder: "fxprobe"},
		Fire: &content.SkinFire{Hero: src.Hero, Maps: []content.FxMap{{}}}}
	var fires []FireEffect
	seen := map[string]bool{}
	for _, ev := range inv.Events {
		for _, e := range ev.Effects {
			if !e.Drawn || len(e.Viewer) > 0 || seen[strings.ToLower(e.Name)] {
				continue
			}
			seen[strings.ToLower(e.Name)] = true
			fires = append(fires, FireEffect{From: e.Name, Name: fmt.Sprintf("fxprobe_%d", len(fires)), Dark: nStyles})
		}
	}
	switch {
	case len(inv.Events) == 0:
		return "no skinned event lists: its events carry their effects themselves, and a skin's own effects would need lists of their own (not built yet)"
	case len(fires) == 0:
		return "no skinned event plays an effect the effect directories export"
	}
	for _, grp := range groups {
		if _, err := fireEffdir(dirs[grp], s, fires); err != nil {
			return fmt.Sprintf("effect directory %08x: %v", grp, err)
		}
	}
	return ""
}

// CheckEffectsPackage reads every effect directory of a written effect package to its end and checks each index
// against its table (checkIndexes, SKIN2j): the build's own check, for the tests and tools.
func CheckEffectsPackage(pkg []byte) error {
	dirs, groups, err := effdirs(pkg)
	if err != nil {
		return err
	}
	for _, g := range groups {
		l, err := readFull(dirs[g])
		if err != nil {
			return fmt.Errorf("skins: group %08x: %w", g, err)
		}
		if err := checkIndexes(dirs[g], l); err != nil {
			return fmt.Errorf("skins: group %08x: %w", g, err)
		}
	}
	return nil
}

// ShippedEffectsSize is the size of an effect package holding the shipped directories unchanged (EffectsPackage's
// form): what a skin's copies add is measured against it.
func ShippedEffectsSize(effects []byte) (int, error) {
	pkg, err := dbpf.Parse(effects)
	if err != nil {
		return 0, err
	}
	var entries []dbpf.NewEntry
	for _, e := range pkg.Entries {
		if e.Type != effdirType || e.Instance != effdirInstance {
			continue
		}
		d, err := pkg.Read(e)
		if err != nil {
			return 0, err
		}
		entries = append(entries, dbpf.NewEntry{Type: e.Type, Group: e.Group, Instance: e.Instance, Data: d})
	}
	return len(dbpf.WritePackage(entries)), nil
}

// markFamilies sets Family on the colour-coded families: effects alike but for their colours (the same component
// counts, and per coloured component the type and blend, in order) in groups of three or more whose
// dominant hues (the 30-degree bin of each effect's most chromatic key) fall in three or more bins. The family's name is
// its first member's (by name).
func markFamilies(effects []FxEffectInfo) {
	groups := map[string][]int{}
	for i, e := range effects {
		if len(e.Colors) == 0 {
			continue
		}
		var parts []string
		for k, n := range e.Components {
			parts = append(parts, fmt.Sprintf("%s=%d", k, n))
		}
		sort.Strings(parts)
		for _, c := range e.Colors {
			parts = append(parts, c.Type+"/"+c.Blend)
		}
		sig := strings.Join(parts, ",")
		groups[sig] = append(groups[sig], i)
	}
	for _, members := range groups {
		if len(members) < 3 {
			continue
		}
		bins := map[int]bool{}
		for _, i := range members {
			if b, ok := dominantBin(effects[i]); ok {
				bins[b] = true
			}
		}
		if len(bins) < 3 {
			continue
		}
		name := effects[members[0]].Name
		for _, i := range members {
			if strings.ToLower(effects[i].Name) < strings.ToLower(name) {
				name = effects[i].Name
			}
		}
		for _, i := range members {
			effects[i].Family = name
		}
	}
}

// dominantBin is the 30-degree hue bin of an effect's most chromatic colour key (chroma at least 0.2).
func dominantBin(e FxEffectInfo) (int, bool) {
	best, bin := 0.2, -1
	for _, c := range e.Colors {
		for _, k := range c.Keys {
			col := [3]float64{math.Min(1, float64(k[0])), math.Min(1, float64(k[1])), math.Min(1, float64(k[2]))}
			h, s, v := hsv(col)
			if s*v >= best {
				best, bin = s*v, int(h/30)%12
			}
		}
	}
	return bin, bin >= 0
}

// EffectRefs are what the copies of a built effect package name (the records past the shipped ones, in every
// group): each texture key (a particle's or ribbon's own, or the texture parameters of the material it names) and
// each model path, with where. Inherited are the keys the shipped directories name too: a copy names them because
// its source does (the default's own data), not because the build made them up.
type EffectRefs struct {
	Textures  map[uint64][]string
	Models    map[string][]string
	Inherited map[uint64]bool
}

// CopiedRefs reads a built effect package against the shipped one (the four directories each) for EffectRefs.
func CopiedRefs(shipped, built []byte) (*EffectRefs, error) {
	sd, groups, err := effdirs(shipped)
	if err != nil {
		return nil, err
	}
	bd, _, err := effdirs(built)
	if err != nil {
		return nil, err
	}
	out := &EffectRefs{Textures: map[uint64][]string{}, Models: map[string][]string{}, Inherited: map[uint64]bool{}}
	be := binary.BigEndian
	for _, g := range groups {
		d, n := sd[g], bd[g]
		if n == nil {
			return nil, fmt.Errorf("skins: the built package has no group %08x", g)
		}
		ol, err := readFull(d)
		if err != nil {
			return nil, err
		}
		nl, err := readFull(n)
		if err != nil {
			return nil, err
		}
		for _, m := range ol.mats { // what the shipped directory names: its own data
			for _, at := range m.texAts {
				out.Inherited[be.Uint64(d[at:])] = true
			}
		}
		for _, typ := range []int{typeParts, typeRibbon} {
			for _, r := range ol.sections[typ].recs {
				if r.texture >= 0 {
					out.Inherited[be.Uint64(d[r.texture:])] = true
				}
			}
		}
		for _, typ := range []int{typeParts, typeRibbon, typeModel} {
			recs := nl.sections[typ].recs
			for i := len(ol.sections[typ].recs); i < len(recs); i++ {
				r := recs[i]
				where := fmt.Sprintf("group %08x %s %d", g, typeName(typ), i)
				if typ == typeModel {
					p := n[r.model : r.model+modelPathSize]
					if z := strings.IndexByte(string(p), 0); z >= 0 {
						p = p[:z]
					}
					out.Models[string(p)] = append(out.Models[string(p)], where)
					continue
				}
				if r.texture < 0 {
					continue
				}
				k := be.Uint64(n[r.texture:])
				if k == math.MaxUint64 {
					continue
				}
				if mi, ok := nl.matByID[k]; ok {
					for _, at := range nl.mats[mi].texAts {
						if tk := be.Uint64(n[at:]); tk != math.MaxUint64 {
							out.Textures[tk] = append(out.Textures[tk], fmt.Sprintf("%s material %#x", where, k))
						}
					}
					continue
				}
				out.Textures[k] = append(out.Textures[k], where)
			}
		}
	}
	return out, nil
}
