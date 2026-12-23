package modc

import (
	"fmt"
	"sort"
	"strings"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
)

// The finding ids of the ability scripts' build (the report's and BuildMod's; in BuildRules, not in Rules, which
// holds the checks of the folder).
const (
	RuleExceptionUnused  = "abilities.exception-unused"  // an exception that settles nothing the build changes
	RuleExceptionUnknown = "abilities.exception-unknown" // an exception naming no script or table of the game
	RuleOutsideReference = "abilities.outside-reference" // a script no shaper reaches names a script with a variant
)

// ScriptPackagePrefix and ScriptPackageSuffix frame a mod's Lua package's file name in game\Data:
// DG_Mod_<id>.package (one package per mod; MOD0's DG_Mod0.package loaded the same way).
const (
	ScriptPackagePrefix = "DG_Mod_"
	ScriptPackageSuffix = ".package"
)

// ScriptPackageName is the file name of mod id's Lua package.
func ScriptPackageName(id string) string { return ScriptPackagePrefix + id + ScriptPackageSuffix }

// ScriptBuild is a mod's ability scripts: the variants, the package that holds them, and what the rule did to
// every number table of the scripts a shaper reaches.
type ScriptBuild struct {
	Mod           string      `json:"mod"`
	AbilityRanks  int         `json:"abilityRanks"`
	UltimateRanks int         `json:"ultimateRanks"`
	Resample      string      `json:"resample,omitempty"`
	PackageName   string      `json:"package,omitempty"`
	Package       []byte      `json:"-"`
	Variants      []Variant   `json:"variants"`
	Tables        []Decision  `json:"tables"`            // every table changed, set or kept by an exception, or undecided
	Findings      []Finding   `json:"findings"`          // exceptions unused or unknown, references from outside, numbers that can't be set (errors)
	Numbers       []NumberSet `json:"numbers,omitempty"` // the single numbers the mod sets
	Totals        Totals      `json:"totals"`

	byBase map[string]string // lower-cased base → variant
}

// Variant is one script variant.
type Variant struct {
	Base    string   `json:"base"`
	Name    string   `json:"name"`
	Key     string   `json:"key"`               // the FNV-1 of the lower-cased name: the package instance, a PlayerClass's key
	Changed []string `json:"changed"`           // its tables that change (none, and no Numbers: it only names other variants)
	Numbers []string `json:"numbers,omitempty"` // its single numbers that change
	Renamed []string `json:"renamed"`           // the other variants it names
	Shapers []string `json:"shapers"`           // the shapers that reach the base
	Slot    string   `json:"slot,omitempty"`    // the slots whose rank reaches it
}

// Totals count what the build did.
type Totals struct {
	ScriptsInScope    int            `json:"scriptsInScope"`    // the scripts a PlayerClass reaches
	Variants          int            `json:"variants"`          // scripts with a variant
	VariantsChanged   int            `json:"variantsChanged"`   // ... whose own tables or single numbers change
	VariantsReferring int            `json:"variantsReferring"` // ... that only name other variants
	Tables            int            `json:"tables"`            // number tables of the scripts in scope
	OneEntry          int            `json:"oneEntry"`          // one-entry tables (untouched)
	Untouched         int            `json:"untouched"`         // other tables the rule leaves (level-scaled)
	Resampled         int            `json:"resampled"`         // tables the rule changes
	Decimals          int            `json:"decimals"`          // ... whole-number tables that got decimals (no rank repeats)
	WholeCounts       int            `json:"wholeCounts"`       // ... tables of a count, kept whole
	Unchanged         int            `json:"unchanged"`         // per-rank tables the rule leaves (the rank count is classic's)
	SetByException    int            `json:"setByException"`    // tables an exception sets
	Kept              int            `json:"kept"`              // tables an exception keeps
	Undecided         int            `json:"undecided"`         // tables left as classic's, for the mod to settle
	UndecidedBy       map[string]int `json:"undecidedBy"`       // ... by reason
	ExceptionsApplied int            `json:"exceptionsApplied"` // exceptions that set or keep a table
	ExceptionsUnused  int            `json:"exceptionsUnused"`
	ExceptionsUnknown int            `json:"exceptionsUnknown"`
	NumbersSet        int            `json:"numbersSet,omitempty"` // single numbers the mod sets
	OutsideReferences int            `json:"outsideReferences"`
	UntracedReads     int            `json:"untracedReads"` // GetRankedValue calls in scope whose table can't be named
}

// ScriptVariant is MOD2's PlayerClass hook: the variant of the script base (case-insensitive, as the keys are),
// and whether it has one.
func (b *ScriptBuild) ScriptVariant(base string) (string, bool) {
	if b == nil {
		return "", false
	}
	v, ok := b.byBase[strings.ToLower(base)]
	return v, ok
}

// Build makes a mod's script variants: nothing without an abilities block, and nothing when an entry of
// abilities.numbers can't be set (errors among Findings). An error is a variant the build
// can't write or check (a name the game holds, a chunk that doesn't load back); one the mod's content causes is a
// content fault (MODFIX2: BuildMod makes it the mod's finding).
func (g *GameScripts) Build(m *Mod) (*ScriptBuild, error) {
	qwe, ult := classicQWERanks, classicUltRanks
	if m.Levelling != nil {
		qwe, ult = intv(m.Levelling.AbilityRanks, qwe), intv(m.Levelling.UltimateRanks, ult)
	}
	b := &ScriptBuild{Mod: m.ID, AbilityRanks: qwe, UltimateRanks: ult, byBase: map[string]string{},
		Variants: []Variant{}, Tables: []Decision{}, Findings: []Finding{},
		Totals: Totals{UndecidedBy: map[string]int{}}}
	if m.Abilities == nil {
		return b, nil
	}
	b.Resample = ResampleLinear
	if m.Abilities.Resample != nil {
		b.Resample = *m.Abilities.Resample
	}
	if b.Resample != ResampleLinear {
		return nil, fault(RuleBuildFailed, fmt.Errorf("abilities.resample %q: modc knows %q only", b.Resample, ResampleLinear))
	}
	type exc struct {
		i    int
		e    Exception
		used bool
	}
	excs := map[tableKey]*exc{}
	for i, e := range m.Abilities.Exceptions {
		excs[tableKey{strings.ToLower(e.Script), e.Table}] = &exc{i: i, e: e}
	}
	changed := map[string][]Decision{} // script → its tables that change
	for _, n := range g.names {
		if !g.scope[n] {
			continue
		}
		b.Totals.ScriptsInScope++
		b.Totals.UntracedReads += g.untraced[n]
		sc := g.scripts[n]
		for _, t := range sc.tables {
			b.Totals.Tables++
			d := g.decide(sc, t, qwe, ult)
			if ex := excs[tableKey{strings.ToLower(n), t.Field}]; ex != nil {
				d = applyException(d, ex.e)
				ex.used = d.Rule == RuleException || d.Rule == RuleKept
			}
			switch d.Rule {
			case RuleUntouched:
				if len(t.Values) == 1 {
					b.Totals.OneEntry++
				} else {
					b.Totals.Untouched++
				}
				continue
			case RuleLinear:
				if d.New == nil {
					b.Totals.Unchanged++
					continue
				}
				b.Totals.Resampled++
				switch {
				case d.Rounding == RoundingCount:
					b.Totals.WholeCounts++
				case d.Rounding != "":
					b.Totals.Decimals++
				}
			case RuleException:
				b.Totals.SetByException++
			case RuleKept:
				b.Totals.Kept++
			case RuleUndecided:
				b.Totals.Undecided++
				b.Totals.UndecidedBy[d.Kind]++
			}
			d.Shapers = g.shapers[n]
			b.Tables = append(b.Tables, d)
			if d.New != nil && !sameNumbers(d.New, d.Old) {
				changed[n] = append(changed[n], d)
			}
		}
	}
	for i, e := range m.Abilities.Exceptions {
		ex := excs[tableKey{strings.ToLower(e.Script), e.Table}]
		if ex == nil || ex.i != i {
			continue // the check refuses a table twice
		}
		if ex.used {
			b.Totals.ExceptionsApplied++
			continue
		}
		path := fmt.Sprintf("abilities.exceptions[%d]", i)
		name := g.lower[strings.ToLower(e.Script)]
		switch {
		case name == "":
			b.Totals.ExceptionsUnknown++
			b.Findings = append(b.Findings, Finding{RuleExceptionUnknown, Warning, path,
				fmt.Sprintf("the game has no script %s", e.Script)})
		case !g.tables[tableKey{name, e.Table}]:
			b.Totals.ExceptionsUnknown++
			b.Findings = append(b.Findings, Finding{RuleExceptionUnknown, Warning, path,
				fmt.Sprintf("%s has no number table %s", name, e.Table)})
		case !g.scope[name]:
			b.Totals.ExceptionsUnused++
			b.Findings = append(b.Findings, Finding{RuleExceptionUnused, Warning, path,
				fmt.Sprintf("no shaper reaches %s, so it gets no variant", name)})
		default:
			b.Totals.ExceptionsUnused++
			b.Findings = append(b.Findings, Finding{RuleExceptionUnused, Warning, path,
				fmt.Sprintf("%s.%s: keep settles nothing, the rule leaves it as classic's (%s)", name, e.Table,
					g.decide(g.scripts[name], tableOf(g.scripts[name], e.Table), qwe, ult).Reason)})
		}
	}
	numbers := g.setNumbers(m.Abilities.Numbers, b)
	if Errors(b.Findings) > 0 {
		sortFindings(b.Findings)
		return b, nil
	}
	// the variants: the changed scripts, then every script in scope that names one, to a fixed point
	inV := map[string]bool{}
	for n := range changed {
		inV[n] = true
	}
	for n := range numbers {
		inV[n] = true
	}
	for grew := true; grew; {
		grew = false
		for _, n := range g.names {
			if inV[n] || !g.scope[n] {
				continue
			}
			for r := range g.refs[n] {
				if inV[r] {
					inV[n], grew = true, true
					break
				}
			}
		}
	}
	vnames := keys(inV)
	for _, n := range vnames {
		b.byBase[strings.ToLower(n)] = VariantName(n, m.ID)
	}
	for _, n := range g.names {
		if g.scope[n] || len(g.refs[n]) == 0 {
			continue
		}
		var named []string
		for r := range g.refs[n] {
			if inV[r] {
				named = append(named, r)
			}
		}
		if len(named) > 0 {
			sort.Strings(named)
			b.Totals.OutsideReferences++
			b.Findings = append(b.Findings, Finding{RuleOutsideReference, Warning, n,
				fmt.Sprintf("%s, which no shaper reaches, names %s: it keeps naming the base", n, strings.Join(named, ", "))})
		}
	}
	var entries []dbpf.NewEntry
	for _, n := range vnames {
		sc := g.scripts[n]
		v := Variant{Base: n, Name: VariantName(n, m.ID), Shapers: g.shapers[n], Slot: strings.Join(keys(g.slots[n]), "+"),
			Changed: []string{}, Renamed: []string{}}
		v.Key = fmt.Sprintf("%08X", ScriptKey(v.Name))
		chunk, renamed, err := g.variantChunk(sc, v.Name, m.ID, b.byBase, changed[n], numbers[n])
		if err != nil {
			return nil, fault(RuleBuildFailed, err) // MODFIX2: what the mod's numbers make of the chunk
		}
		for _, d := range changed[n] {
			v.Changed = append(v.Changed, d.Table)
		}
		for _, x := range numbers[n] {
			v.Numbers = append(v.Numbers, x.Name)
		}
		v.Renamed = renamed
		b.Variants = append(b.Variants, v)
		entries = append(entries, dbpf.NewEntry{Type: ScriptType, Group: sc.group, Instance: uint64(ScriptKey(v.Name)),
			Data: chunk})
		if b.Totals.Variants++; len(changed[n])+len(numbers[n]) > 0 {
			b.Totals.VariantsChanged++
		} else {
			b.Totals.VariantsReferring++
		}
	}
	sortFindings(b.Findings)
	if len(entries) == 0 {
		return b, nil
	}
	if err := g.checkNames(entries, vnames, m.ID); err != nil {
		return nil, fault(RuleBuildScriptKey, err) // MODFIX2: the mod's id chooses the keys
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Group != entries[j].Group {
			return entries[i].Group < entries[j].Group
		}
		return entries[i].Instance < entries[j].Instance
	})
	b.PackageName = ScriptPackageName(m.ID)
	b.Package = dbpf.WritePackage(entries)
	if err := dbpf.CheckRoundTrip(b.Package, entries); err != nil {
		return nil, fmt.Errorf("%s: %v", b.PackageName, err)
	}
	return b, nil
}

func sortFindings(fs []Finding) {
	sort.Slice(fs, func(i, j int) bool {
		if fs[i].Rule != fs[j].Rule {
			return fs[i].Rule < fs[j].Rule
		}
		return fs[i].Path < fs[j].Path
	})
}

// applyException settles d by the mod's exception e.
func applyException(d Decision, e Exception) Decision {
	switch {
	case len(e.Values) > 0:
		if d.Rule == RuleLinear {
			d.Linear = d.New
		}
		d.New = make([]float64, len(e.Values))
		for i, v := range e.Values {
			d.New[i] = float64(float32(v))
		}
		d.Rule = RuleException
	case e.Keep != nil && *e.Keep:
		switch {
		case d.Rule == RuleLinear && d.New != nil:
			d.Linear, d.New, d.Rule = d.New, nil, RuleKept
		case d.Rule == RuleUndecided:
			d.Rule = RuleKept
		}
	}
	return d
}

func tableOf(sc *script, field string) NumberTable {
	for _, t := range sc.tables {
		if t.Field == field {
			return t
		}
	}
	return NumberTable{Field: field}
}

func sameNumbers(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if float32(a[i]) != float32(b[i]) {
			return false
		}
	}
	return true
}

// variantChunk rewrites sc's chunk into its variant: every string constant naming a script with a variant (in
// any case, nUtil.SPID hashes the lower-cased text) gets the variant suffix, the mod's single numbers are set and
// the changed tables get their new numbers. The result must parse and register under the variant's name.
func (g *GameScripts) variantChunk(sc *script, variant, id string, byBase map[string]string, tables []Decision,
	numbers []NumberSet) ([]byte, []string, error) {
	f, err := luac.Parse(sc.chunk)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	var renamed []string
	for s := range stringConstants(f) {
		base := g.lower[strings.ToLower(s)]
		if _, ok := byBase[strings.ToLower(s)]; ok {
			names[s] = VariantName(s, id)
			if base != sc.name {
				renamed = append(renamed, base)
			}
		}
	}
	sort.Strings(renamed)
	renamed = dedupe(renamed)
	if RenameStrings(f, names) == 0 {
		return nil, nil, fmt.Errorf("%s: no constant names it", sc.name)
	}
	for _, x := range numbers { // before the tables: a SETTABLE names one of the first 256 constants only, a LOADK any
		if _, err := SetNumber(f, variant, x.Name, x.New); err != nil {
			return nil, nil, err
		}
	}
	for _, d := range tables {
		if _, err := SetNumberTable(f, variant, d.Table, d.New); err != nil {
			return nil, nil, err
		}
	}
	out := luac.Dump(f)
	if _, err := luac.Parse(out); err != nil {
		return nil, nil, fmt.Errorf("%s: the variant doesn't parse: %v", variant, err)
	}
	s, err := luac.Load(out)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: the variant doesn't run: %v", variant, err)
	}
	if s.Name != variant {
		return nil, nil, fmt.Errorf("%s: the variant registers %q", variant, s.Name)
	}
	for _, x := range numbers { // a last look: the script itself, run, holds the number under its name
		if v, ok := s.Field(x.Name).(float64); !ok || v != float64(float32(x.New)) {
			return nil, nil, fmt.Errorf("%s: %s is %v when the variant runs, not %v", variant, x.Name, s.Field(x.Name), x.New)
		}
	}
	return out, renamed, nil
}

// checkNames refuses a variant whose name or package key the game already holds.
func (g *GameScripts) checkNames(entries []dbpf.NewEntry, bases []string, id string) error {
	for _, e := range entries {
		if f, ok := g.gameKeys[[3]uint64{uint64(e.Type), uint64(e.Group), e.Instance}]; ok {
			return fmt.Errorf("%s holds the key %08X-%08X-%016X of a variant", f, e.Type, e.Group, e.Instance)
		}
	}
	for _, n := range bases {
		v := VariantName(n, id)
		if c := g.lower[strings.ToLower(v)]; c != "" {
			return fmt.Errorf("the game has a script %s, the name of %s's variant", c, n)
		}
		for _, sc := range g.scripts {
			if sc.instance&0xFFFFFFFF == uint64(ScriptKey(v)) {
				return fmt.Errorf("the game's script %s has the key of %s", sc.name, v)
			}
		}
	}
	return nil
}
