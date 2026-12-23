package modc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/pytext"
	"dawngate/server/internal/setup/snap"
)

// Ability script variants (MOD3): the game's scripts read from a copy, the analysis of which rank indexes which
// number table (scripts_flow.go), the rule's decision per table, the variant chunks and the mod's Lua package
// (scripts_build.go): ability script variants and resampling (MOD3).

// The ServerData scripts: DBPF type FNV-1 "lua"; the instance is the FNV-1 of the lower-cased name, which is also
// the key a PlayerClass holds for an ability (ability_Alpha_Q_SoulTear_mod_tm_ranks -> 0xA1D5F247).
const (
	ScriptType       = 0x3681D755
	serverDataPath   = "game/Data/ServerData.package"
	assetDataPath    = "game/Data/AssetData.snap"
	classicQWERanks  = 5
	classicUltRanks  = 3
	maxFlowPasses    = 60
	gameDataDir      = "game/Data"
	packageExtension = ".package"
)

// ScriptKey is the key of a script name: the FNV-1 of its lower-cased text (the package instance's low half, a
// PlayerClass's ability key, nUtil.SPID's value).
func ScriptKey(name string) uint32 { return pytext.FNV1([]byte(strings.ToLower(name))) }

// script is one compiled chunk of ServerData.package.
type script struct {
	name     string
	group    uint32
	instance uint64
	chunk    []byte
	main     *luac.Function
	tables   []NumberTable // its own top-level number tables (Global == name)
	twice    map[string]bool
	singles  []SingleNumber // its own top-level single numbers (Global == name)
}

// The PlayerClass members that name ability scripts and their slot labels; the class of each slot: Q/W/E ("qwe",
// classic 5 ranks), the ultimate ("ult", 3), or none (no Q/W/E/R rank: the basic attack, the passive, the ward and
// the emote). The alternate forms take the class of the slot they replace [inferred: the rank map has four ranked
// slots, kAbility_Enrage1-4, and nothing else ranks].
var classSlots = []struct{ member, label, class string }{
	{"specialAbility1", "Q", "qwe"}, {"specialAbility2", "W", "qwe"}, {"specialAbility3", "E", "qwe"},
	{"specialAbility4", "R", "ult"},
	{"alternateAbility1", "alt Q", "qwe"}, {"alternateAbility2", "alt W", "qwe"},
	{"alternateAbility3", "alt E", "qwe"}, {"alternateAbility4", "alt R", "ult"},
	{"basicAbility", "basic", ""}, {"alternateBasic", "alt basic", ""}, {"passiveAbility", "passive", ""},
	{"wardAbility", "ward", ""}, {"emoteAbility", "emote", ""},
}

func slotClass(label string) string {
	for _, s := range classSlots {
		if s.label == label {
			return s.class
		}
	}
	return ""
}

// PlayerClass is one PlayerClass record of the copy and the scripts its ability members name (label → script).
type PlayerClass struct {
	Name  string            // e.g. PC_Alpha
	Slots map[string]string // "Q" → ability_Alpha_Q_SoulTear
}

// Shaper is the PlayerClass's name without "PC_" (PC_Alpha → Alpha).
func (p PlayerClass) Shaper() string { return strings.TrimPrefix(p.Name, "PC_") }

// engineRankFields are the script fields the engine copies at registration into its per-rank arrays and reads at
// the ability's or modifier's rank [inferred: the field names nAbilityModifier_Register's reader FUN_01104ea0 reads;
// MOD0 saw cooldown, resourcePointCost and radius filled into 8 slots]. A table of one of these counts as read by
// its script's own rank.
var engineRankFields = map[string]bool{
	"cooldown": true, "resourcePointCost": true, "upkeepResourcePointCost": true, "upkeepResourcePointTickRate": true,
	"duration": true, "range": true, "radius": true, "width": true, "length": true, "angle": true,
	"maxStackCount": true, "maxActivationCount": true, "reactivationCooldown": true,
	"reactivationResourcePointCost": true, "reactivationRange": true, "reactivationRadius": true,
	"reactivationWidth": true, "reactivationLength": true, "reactivationAngle": true,
}

// GameScripts are a copy's scripts and PlayerClasses with the analysis done (OpenGameScripts); a mod's variants
// are built from it (Build).
type GameScripts struct {
	scripts  map[string]*script
	lower    map[string]string // a lower-cased name → the script's name (references are case-insensitive)
	names    []string          // sorted
	Classes  []PlayerClass
	gameKeys map[[3]uint64]string // (type, group, instance) of every entry of the copy's game\Data\*.package → file
	modKeys  map[[3]uint64]string // the same of the copy's DG_Mod_*.package files (an installed or a leftover mod's)
	unnamed  map[uint32]int       // group → its chunks without a constant that is their name (libraries)

	reads   map[tableKey][]readEvent
	escapes map[tableKey]map[string]bool
	calls   []callEvent
	refs    map[string]map[string]bool
	tables  map[tableKey]bool

	scope    map[string]bool              // the scripts a PlayerClass reaches
	slots    map[string]map[string]bool   // script → the slot labels whose rank reaches its context
	foreign  map[string]map[string]bool   // script → why its context's rank may be another one
	shapers  map[string][]string          // script → the shapers that reach it
	untraced map[string]int               // script → GetRankedValue calls whose table the analysis can't name
	uses     map[tableKey]map[string]bool // table or number → where its values go (any reader's; scripts_flow.go's use texts)

	singleReads map[tableKey]map[string]bool // single number → the scripts that read it
	rewritten   map[tableKey]map[string]bool // single number → the scripts whose handlers set it in a match
}

// OpenGameScripts reads the scripts of the copy's ServerData.package and its PlayerClasses (game is the folder that
// holds game\Data) and runs the analysis. The keys a variant may not take are every game\Data\*.package's but the
// mods' own (DG_Mod_*.package).
func OpenGameScripts(game string) (*GameScripts, error) {
	g := newGameScripts()
	if err := g.readPackages(game); err != nil {
		return nil, err
	}
	if err := g.readClasses(game); err != nil {
		return nil, err
	}
	return g, g.finish()
}

func newGameScripts() *GameScripts {
	return &GameScripts{scripts: map[string]*script{}, lower: map[string]string{}, unnamed: map[uint32]int{},
		gameKeys: map[[3]uint64]string{}, modKeys: map[[3]uint64]string{}}
}

// finish names the scripts, runs the analysis and places every script.
func (g *GameScripts) finish() error {
	if len(g.scripts) == 0 {
		return fmt.Errorf("no Lua chunk in %s", serverDataPath)
	}
	if len(g.Classes) == 0 {
		return errors.New("no PlayerClass names a script")
	}
	g.names = g.names[:0]
	for n := range g.scripts {
		g.names = append(g.names, n)
		g.lower[strings.ToLower(n)] = n
	}
	sort.Strings(g.names)
	if err := g.analyse(); err != nil {
		return err
	}
	g.place()
	return nil
}

func (g *GameScripts) readPackages(game string) error {
	dir := filepath.Join(game, filepath.FromSlash(gameDataDir))
	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), packageExtension) {
			continue
		}
		if len(e.Name()) > len(ScriptPackagePrefix) && strings.EqualFold(e.Name()[:len(ScriptPackagePrefix)], ScriptPackagePrefix) {
			// a mod's own package (MODGLUE): an installed mod's variants are not the game's, and a build again of
			// the mod that wrote it would find its own keys there; its keys are kept apart (MODFIX2 R6: LeftoverKeys,
			// compared by the set's build while the file is on disk). A package that doesn't read keeps none: the
			// game can't load it either.
			if p, err := dbpf.Open(filepath.Join(dir, e.Name())); err == nil {
				for _, x := range p.Entries {
					g.modKeys[[3]uint64{uint64(x.Type), uint64(x.Group), x.Instance}] = e.Name()
				}
			}
			continue
		}
		p, err := dbpf.Open(filepath.Join(dir, e.Name()))
		if err != nil {
			return fmt.Errorf("%s: %v", e.Name(), err)
		}
		for _, x := range p.Entries {
			g.gameKeys[[3]uint64{uint64(x.Type), uint64(x.Group), x.Instance}] = e.Name()
		}
		if !strings.EqualFold(e.Name(), filepath.Base(serverDataPath)) {
			continue
		}
		for _, x := range p.Entries {
			if x.Type != ScriptType {
				continue
			}
			b, err := p.Read(x)
			if err != nil {
				return err
			}
			if err := g.addChunk(x.Group, x.Instance, b); err != nil {
				return fmt.Errorf("%s: %v", x.Key(), err)
			}
		}
	}
	return nil
}

// addChunk adds one chunk of the Lua group, named by the constant its key hashes, else by the name it registers.
func (g *GameScripts) addChunk(group uint32, instance uint64, b []byte) error {
	f, err := luac.Parse(b)
	if errors.Is(err, luac.ErrNotBinary) {
		return nil // the one script shipped as source text (an item's)
	}
	if err != nil {
		return err
	}
	name := ""
	for _, k := range f.Constants {
		if s, ok := k.(string); ok && uint64(ScriptKey(s)) == instance&0xFFFFFFFF {
			name = s
			break
		}
	}
	if name == "" {
		// the game finds a script by the name it registers, not by its package key: a few chunks' keys hash
		// another name (modifier_Savage_HauntedArrows_Slow), so run the main function
		if s, err := luac.Load(b); err == nil && s.Name != "" {
			name = s.Name
		}
	}
	if name == "" {
		g.unnamed[group]++ // a library: no registered name
		return nil
	}
	if old := g.scripts[name]; old != nil {
		// two chunks register one name (ability_SuperMinion_Melee): the one keyed by the name wins
		if old.instance&0xFFFFFFFF == uint64(ScriptKey(name)) || instance&0xFFFFFFFF != uint64(ScriptKey(name)) {
			g.unnamed[group]++
			return nil
		}
	}
	sc := &script{name: name, group: group, instance: instance, chunk: b, main: f, twice: map[string]bool{}}
	seen := map[string]bool{}
	for _, t := range NumberTables(f) {
		if t.Global != name {
			continue
		}
		if seen[t.Field] {
			sc.twice[t.Field] = true
			continue
		}
		seen[t.Field] = true
		sc.tables = append(sc.tables, t)
	}
	for _, x := range SingleNumbers(f) {
		if x.Global == name && !seen[x.Field] {
			sc.singles = append(sc.singles, x)
		}
	}
	g.scripts[name] = sc
	g.lower[strings.ToLower(name)] = name
	return nil
}

func (g *GameScripts) readClasses(game string) error {
	ts, err := assetdata.Embedded()
	if err != nil {
		return err
	}
	a, err := snap.Open(filepath.Join(game, filepath.FromSlash(assetDataPath)))
	if err != nil {
		return err
	}
	t := ts.Type("PlayerClass")
	for _, e := range a.Entries {
		base := strings.TrimPrefix(e.Name, "AssetData/Binary/")
		if base == e.Name || !strings.HasSuffix(base, ".PlayerClass.bin") {
			continue
		}
		b, err := a.Read(e)
		if err != nil {
			return err
		}
		o, err := ts.ParseExact(t, b)
		if err != nil {
			return fmt.Errorf("%s: %v", e.Name, err)
		}
		pc := PlayerClass{Name: strings.TrimSuffix(base, ".PlayerClass.bin"), Slots: map[string]string{}}
		for _, s := range classSlots {
			v, _ := o.Get(s.member)
			if name, ok := v.(string); ok && g.lower[strings.ToLower(name)] != "" {
				name = g.lower[strings.ToLower(name)]
				pc.Slots[s.label] = name
			}
		}
		if len(pc.Slots) > 0 {
			g.Classes = append(g.Classes, pc)
		}
	}
	sort.Slice(g.Classes, func(i, j int) bool { return g.Classes[i].Name < g.Classes[j].Name })
	if len(g.Classes) == 0 {
		return errors.New("no PlayerClass names a script")
	}
	return nil
}

// analyse runs the flow analysis over every script to its fixed point, then once more to record the events.
func (g *GameScripts) analyse() error {
	w := &flowWorld{scripts: map[string]*script{}, tables: map[tableKey]bool{},
		fieldVals: map[string]map[string]vset{}, flows: map[string]*scriptFlow{}, lists: map[string]vset{}, lower: g.lower,
		singles: map[tableKey]bool{}, fieldReads: map[tableKey]bool{}}
	for n, sc := range g.scripts {
		w.scripts[n] = sc
		for _, t := range sc.tables {
			w.tables[tableKey{n, t.Field}] = true
		}
		for _, x := range sc.singles {
			w.singles[tableKey{n, x.Field}] = true
		}
	}
	for _, n := range g.names {
		w.flows[n] = newFlow(w, g.scripts[n])
	}
	for pass := 0; ; pass++ {
		if pass == maxFlowPasses {
			return fmt.Errorf("the script analysis didn't settle in %d passes", maxFlowPasses)
		}
		w.changed = false
		for _, n := range g.names {
			w.flows[n].pass()
		}
		if w.changed {
			continue
		}
		w.collect = true
		w.reads, w.calls = nil, nil
		w.singleReads, w.rewritten = map[tableKey]map[string]bool{}, map[tableKey]map[string]bool{}
		w.escapes, w.untraced, w.uses = map[tableKey]map[string]bool{}, map[string]int{}, map[tableKey]map[string]bool{}
		for _, n := range g.names {
			w.flows[n].pass()
		}
		w.collect = false
		if !w.changed {
			break
		}
	}
	g.tables = w.tables
	g.reads = map[tableKey][]readEvent{}
	for _, r := range w.reads {
		g.reads[r.table] = append(g.reads[r.table], r)
	}
	g.escapes, g.calls, g.untraced, g.uses = w.escapes, w.calls, w.untraced, w.uses
	g.singleReads, g.rewritten = w.singleReads, w.rewritten
	g.refs = map[string]map[string]bool{}
	for _, n := range g.names {
		for s := range stringConstants(g.scripts[n].main) {
			if c := g.lower[strings.ToLower(s)]; c != "" && c != n {
				s = c
				addTo(g.refs, n, s)
			}
		}
	}
	return nil
}

// stringConstants are the string constants of f and its nested functions.
func stringConstants(f *luac.Function) map[string]bool {
	out := map[string]bool{}
	var walk func(f *luac.Function)
	walk = func(f *luac.Function) {
		for _, k := range f.Constants {
			if s, ok := k.(string); ok {
				out[s] = true
			}
		}
		for _, p := range f.Protos {
			walk(p)
		}
	}
	walk(f)
	return out
}

// place finds the scripts each PlayerClass starts (its slots' scripts, then every script one of those starts: a
// call that names it and passes a rank, RequestModifier, Spawn*Projectile, ApplyAura*, ...; in build 854 every
// call that names a script either passes a rank or only asks about it, GetFirstModifierByGUID, SetCooldownRemaining,
// ...) and which slots' ranks reach each script's context (through the calls that pass a rank), to a fixed point.
// A script that the shapers' scripts only ask about (an item's modifier) stays out: its instances are the items'.
func (g *GameScripts) place() {
	g.scope = map[string]bool{}
	g.shapers = map[string][]string{}
	g.slots = map[string]map[string]bool{}
	g.foreign = map[string]map[string]bool{}
	starts := map[string]map[string]bool{}
	for _, c := range g.calls {
		if len(c.ranks) > 0 || len(c.constRank) > 0 {
			addTo(starts, c.caller, c.target)
		}
	}
	for _, pc := range g.Classes {
		seen := map[string]bool{}
		var queue []string
		for label, s := range pc.Slots {
			addTo(g.slots, s, label)
			if !seen[s] {
				seen[s] = true
				queue = append(queue, s)
			}
		}
		for len(queue) > 0 {
			s := queue[0]
			queue = queue[1:]
			for r := range starts[s] {
				if !seen[r] && g.scripts[r] != nil {
					seen[r] = true
					queue = append(queue, r)
				}
			}
		}
		for s := range seen {
			g.scope[s] = true
			g.shapers[s] = append(g.shapers[s], pc.Shaper())
		}
	}
	for s := range g.shapers {
		sort.Strings(g.shapers[s])
	}
	for changed := true; changed; {
		changed = false
		for _, c := range g.calls {
			if !g.scope[c.caller] || !g.scope[c.target] {
				continue
			}
			for _, rv := range c.ranks.sorted() {
				switch rv.k {
				case kRank:
					changed = merge(g.slots, c.target, g.slots[c.caller]) || changed
					changed = merge(g.foreign, c.target, g.foreign[c.caller]) || changed
				case kRankOf:
					changed = merge(g.slots, c.target, g.slots[rv.s]) || changed
					changed = merge(g.foreign, c.target, g.foreign[rv.s]) || changed
				default:
					changed = addTo(g.foreign, c.target, c.caller+" passes "+describeIndex(rv)) || changed
				}
			}
			for _, n := range c.constRank {
				changed = addTo(g.foreign, c.target, fmt.Sprintf("%s requests it with the constant rank %g", c.caller, n)) || changed
			}
		}
	}
}

func addTo(m map[string]map[string]bool, k, v string) bool {
	if m[k] == nil {
		m[k] = map[string]bool{}
	}
	if m[k][v] {
		return false
	}
	m[k][v] = true
	return true
}

func merge(m map[string]map[string]bool, k string, from map[string]bool) bool {
	grew := false
	for v := range from {
		grew = addTo(m, k, v) || grew
	}
	return grew
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// describeIndex says in words what an index value is.
func describeIndex(v val) string {
	switch v.k {
	case kRank:
		return "its context's rank"
	case kRankOf:
		return "the rank of " + v.s
	case kRankOfUnknown:
		return v.s
	case kLevel:
		return "the shaper's level"
	case kArith:
		return "arithmetic on a rank"
	case kCtxField:
		return "the context's " + v.s + " (no handler of the script sets it)"
	case kResult:
		return "the result of " + v.s
	case kNum:
		return fmt.Sprintf("the constant %g", v.n)
	case kField:
		return "the field " + v.s + "." + v.t
	}
	return "a value the analysis can't trace"
}

// Reason categories of an undecided table (the report's totals split by them).
const (
	ReasonOtherRank = "other-rank"   // another ability's rank that can't be placed in one group
	ReasonGroups    = "mixed-groups" // read with ranks of Q/W/E and of R
	ReasonNoGroup   = "no-group"     // a rank of the basic attack, the passive, the ward or the emote
	ReasonNoSlot    = "no-slot"      // no slot's rank reaches the context that reads it
	ReasonLength    = "length"       // not the group's classic length (5 or 3)
	ReasonArith     = "arithmetic"   // arithmetic on a rank
	ReasonConstant  = "constant"     // a constant index or a constant rank
	ReasonResult    = "call-result"  // another call's result (a stack count, ...)
	ReasonContext   = "context"      // a context field the script never sets
	ReasonEscape    = "escapes"      // passed on, stored or its length read
	ReasonNoReader  = "no-reader"    // no read found and no field the engine reads
	ReasonLevelRank = "level-and-rank"
	ReasonTwice     = "set-twice"
	ReasonUntraced  = "untraced" // an index the analysis can't trace
	ReasonRounding  = "rounding" // whole numbers would repeat a rank and the analysis can't tell its numbers are continuous
)

func reasonOf(v val) string {
	switch v.k {
	case kRankOfUnknown:
		return ReasonOtherRank
	case kArith:
		return ReasonArith
	case kNum:
		return ReasonConstant
	case kResult:
		return ReasonResult
	case kCtxField:
		return ReasonContext
	}
	return ReasonUntraced
}

// Decision is what the rule does with one number table.
type Decision struct {
	Script string    `json:"script"`
	Table  string    `json:"table"`
	Slot   string    `json:"slot,omitempty"` // the slots whose rank indexes it ("Q", "R", "W+E")
	Old    []float64 `json:"old"`
	New    []float64 `json:"new,omitempty"`    // resampled or set by the mod (absent: unchanged)
	Linear []float64 `json:"linear,omitempty"` // what the rule gives where an exception sets the table
	Rule   string    `json:"rule"`             // RuleLinear..., RuleException, RuleKept, RuleUndecided, RuleUntouched
	By     string    `json:"by,omitempty"`     // the ability whose rank indexes it when that isn't its own context's
	Reason string    `json:"reason,omitempty"` // why undecided or untouched
	Kind   string    `json:"kind,omitempty"`   // the undecided reason's category
	// Rounding says why a whole-number table's entries aren't rounded as the rule's coarsest precision would:
	// RoundingCount, or "decimals (<why its numbers are continuous>)" where whole numbers would repeat a rank
	Rounding string   `json:"rounding,omitempty"`
	Shapers  []string `json:"shapers,omitempty"` // the shapers whose PlayerClass reaches the script
}

// The rules a Decision names.
const (
	RuleLinear    = "linear"
	RuleException = "exception"
	RuleKept      = "kept"
	RuleUndecided = "undecided"
	RuleUntouched = "untouched"
)

// decide applies the rule to one table for rank counts qwe (Q/W/E) and ult (R), before exceptions.
func (g *GameScripts) decide(sc *script, t NumberTable, qwe, ult int) Decision {
	d := Decision{Script: sc.name, Table: t.Field, Old: t.Values}
	undecided := func(kind, reason string) Decision {
		d.Rule, d.Kind, d.Reason = RuleUndecided, kind, reason
		return d
	}
	if len(t.Values) == 1 {
		d.Rule, d.Reason = RuleUntouched, "one entry"
		return d
	}
	if sc.twice[t.Field] {
		return undecided(ReasonTwice, "the main function sets it twice")
	}
	tk := tableKey{sc.name, t.Field}
	if esc := g.escapes[tk]; len(esc) > 0 {
		return undecided(ReasonEscape, strings.Join(keys(esc), "; "))
	}
	slots := map[string]bool{}
	var reasons []string
	kinds := map[string]bool{}
	level, byRank := false, false
	var via []string
	note := func(kind, reason string) {
		kinds[kind] = true
		reasons = append(reasons, reason)
	}
	ownRank := func(reader string) {
		byRank = true
		if len(g.slots[reader]) == 0 {
			note(ReasonNoSlot, "no slot's rank reaches "+reader)
		}
		for l := range g.slots[reader] {
			slots[l] = true
		}
		for f := range g.foreign[reader] {
			note(ReasonOtherRank, f)
		}
	}
	nreads := 0
	for _, r := range g.reads[tk] {
		if !g.scope[r.reader] {
			continue
		}
		nreads++
		if len(r.index) == 0 {
			note(ReasonUntraced, "an index the analysis can't trace in "+r.reader)
		}
		for _, v := range r.index.sorted() {
			switch v.k {
			case kRank:
				ownRank(r.reader)
			case kRankOf:
				byRank = true
				via = append(via, v.s)
				if len(g.slots[v.s]) == 0 {
					note(ReasonNoSlot, "no slot's rank reaches "+v.s)
				}
				for l := range g.slots[v.s] {
					slots[l] = true
				}
				for f := range g.foreign[v.s] {
					note(ReasonOtherRank, f)
				}
			case kLevel:
				level = true
			default:
				note(reasonOf(v), describeIndex(v)+" in "+r.reader)
			}
		}
	}
	if engineRankFields[t.Field] {
		nreads++
		ownRank(sc.name)
	}
	if nreads == 0 {
		return undecided(ReasonNoReader, "no script reads it and the engine reads no field of that name")
	}
	if len(reasons) > 0 {
		sort.Strings(reasons)
		reasons = dedupe(reasons)
		kind := ""
		for _, k := range []string{ReasonOtherRank, ReasonArith, ReasonConstant, ReasonResult, ReasonContext,
			ReasonNoSlot, ReasonUntraced} {
			if kinds[k] {
				kind = k
				break
			}
		}
		return undecided(kind, strings.Join(reasons, "; "))
	}
	if level && byRank {
		return undecided(ReasonLevelRank, "read by the shaper's level and by a rank")
	}
	if level {
		d.Rule, d.Reason = RuleUntouched, "level-scaled"
		return d
	}
	labels := keys(slots)
	d.Slot = strings.Join(labels, "+")
	classes := map[string]bool{}
	for _, l := range labels {
		classes[slotClass(l)] = true
	}
	sort.Strings(via)
	via = dedupe(via)
	if len(via) > 0 {
		d.By = strings.Join(via, ", ")
	}
	switch {
	case classes[""]:
		return undecided(ReasonNoGroup, "read with the rank of the "+strings.Join(noRankLabels(labels), ", ")+
			", which has no Q/W/E/R rank")
	case classes["qwe"] && classes["ult"]:
		return undecided(ReasonGroups, "read with ranks of Q/W/E and of R ("+d.Slot+")")
	}
	classic, n := classicQWERanks, qwe
	if classes["ult"] {
		classic, n = classicUltRanks, ult
	}
	if len(t.Values) != classic {
		return undecided(ReasonLength, fmt.Sprintf("%d entries, not the %d of its slot (%s)", len(t.Values), classic, d.Slot))
	}
	d.Rule = RuleLinear
	if n == classic {
		return d
	}
	switch {
	case countFields[t.Field] != "":
		d.New, d.Rounding = ResampleWhole(t.Values, n), RoundingCount
	case WholeRepeats(t.Values, n):
		why, uses := g.continuous(tk)
		if why == "" {
			return undecided(ReasonRounding, fmt.Sprintf("whole numbers repeat a rank (%s), decimals would give %s, "+
				"and its uses don't show a continuous number: %s", nums(ResampleWhole(t.Values, n)),
				nums(Resample(t.Values, n)), uses))
		}
		d.New, d.Rounding = Resample(t.Values, n), "decimals ("+why+")"
	default:
		d.New = Resample(t.Values, n)
	}
	return d
}

// RoundingCount marks a table the rule keeps whole because its field counts things (Decision.Rounding).
const RoundingCount = "whole (a count)"

// countFields are the fields whose numbers count things: their tables are resampled to whole numbers even where a
// rank repeats. Each with its use in build 854:
var countFields = map[string]string{
	"maxStackCount":            "the engine's stack limit; modifier_SnowQueen_W_Ammo's goes to nModifier.SetStackCount",
	"maxActivationCount":       "the engine's activation count (the reactivations of an ability)",
	"maxTotems":                "ability_Druid_W_Totem: compared for equality with the count of active totems",
	"numAdditionalSlowTargets": "ability_Savage_E_AimedShot: + 1, math.min with a count of objects, a for loop's limit",
}

// The engine fields that are a time or a distance [inferred from their names and the units of the tables: cooldown
// 10/9/8/7/6 seconds, range in metres]; a table of one of them is continuous unless a script's use says otherwise.
var engineTimeFields = map[string]bool{"cooldown": true, "duration": true, "reactivationCooldown": true,
	"upkeepResourcePointTickRate": true}
var engineDistanceFields = map[string]bool{"range": true, "radius": true, "width": true, "length": true,
	"reactivationRange": true, "reactivationRadius": true, "reactivationWidth": true, "reactivationLength": true}

// continuousUses are the API arguments that take a continuous number (damage, healing, a time, an attribute's
// amount), with what they are: the analysis's use texts (scripts_flow.go), each argument read in the decompiled
// scripts (TakeDamage(snapshot, target, damage, coefficient, ...), WaitForXSeconds(seconds, snapshot), ...). An
// attribute modifier's amount counts when its attribute is one of continuousAttributes.
var continuousUses = map[string]string{
	"nGameObject.TakeDamage argument 3":               "damage",
	"nMelee.HitTarget argument 5":                     "damage",
	"nAreaEffectUtils.DamageEnemiesInArea argument 6": "damage",
	"nConeUtils.DamageEnemiesInCone argument 10":      "damage",
	"nDoTUtils.ApplyDoT argument 4":                   "damage",
	"nGameObject.HealDamage argument 3":               "healing",
	"nGameObject.InitializeShieldValue argument 2":    "a shield's amount",
	"nThread.WaitForXSeconds argument 1":              "time",
	"nModifier.SetRemainingDuration argument 2":       "time",
	"nModifier.SetDuration argument 2":                "time",
	"nAbility.SetCooldownRemaining argument 2":        "time",
}

// continuousAttributes are the attributes whose amount is continuous: power (it adds to damage through the
// abilities' coefficients), health, speeds and damage reductions (percentages and factors).
var continuousAttributes = map[string]bool{
	"nAttributeType.Power": true, "nAttributeType.MaxHealth": true, "nAttributeType.HealthRegen": true,
	"nAttributeType.MovementSpeed": true, "nAttributeType.MovementSpeedPercentIncrease": true,
	"nAttributeType.MovementSpeedPercentDecrease": true, "nAttributeType.MovementSpeedFlatDecrease": true,
	"nAttributeType.AttackSpeedIncrease": true, "nAttributeType.AttackSpeedDecrease": true,
	"nAttributeType.PhysicalDamageReduction": true, "nAttributeType.MagicalDamageReduction": true,
	"nAttributeType.DamageReduction": true,
}

// continuous says why a table's numbers are continuous (its engine field, or every use of its values in the
// scripts is continuous or neutral: a tooltip, an order comparison), or "" with its uses when the analysis can't
// tell.
func (g *GameScripts) continuous(tk tableKey) (why, uses string) {
	us := keys(g.uses[tk])
	var kinds []string
	switch {
	case engineTimeFields[tk.Field]:
		kinds = append(kinds, "time: the engine's "+tk.Field)
	case engineDistanceFields[tk.Field]:
		kinds = append(kinds, "distance: the engine's "+tk.Field)
	}
	for _, u := range us {
		if u == useTooltip || u == useCompared {
			continue
		}
		k := continuousUses[u]
		if i := strings.Index(u, " (nAttributeType."); i > 0 && continuousAttributes[u[i+2:len(u)-1]] {
			k = "an attribute's amount: " + strings.TrimPrefix(u[i+2:len(u)-1], "nAttributeType.")
		}
		if k == "" {
			return "", strings.Join(us, "; ")
		}
		kinds = append(kinds, k)
	}
	if len(kinds) == 0 {
		if len(us) == 0 {
			return "", "none found"
		}
		return "", strings.Join(us, "; ")
	}
	sort.Strings(kinds)
	return strings.Join(dedupe(kinds), ", "), strings.Join(us, "; ")
}

func noRankLabels(labels []string) []string {
	var out []string
	for _, l := range labels {
		if slotClass(l) == "" {
			out = append(out, l)
		}
	}
	return out
}

func dedupe(s []string) []string {
	out := s[:0]
	for i, x := range s {
		if i == 0 || s[i-1] != x {
			out = append(out, x)
		}
	}
	return out
}
