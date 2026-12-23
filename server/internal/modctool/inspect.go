package modctool

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"dawngate/server/internal/setup/modc"
)

// Inspection is `modc inspect --json`: what a mod does, and what is wrong with it.
type Inspection struct {
	API      int            `json:"api"`
	Mod      string         `json:"mod"`
	Title    string         `json:"title"`
	OK       bool           `json:"ok"`       // no error among the findings
	Findings []modc.Finding `json:"findings"` // the check's, then the build's; each path is a place in mod.json or a file
	Left     []string       `json:"left"`     // the blocks, exceptions and single numbers left out of everything below: they have an error
	Version  string         `json:"version"`  // the build's, as an installed server has it; "" with whyNoVersion
	// WhyNoVersion says why there is no version.
	WhyNoVersion string    `json:"whyNoVersion,omitempty"`
	Text         []string  `json:"text"` // what players read
	Levelling    Levelling `json:"levelling"`
	Tables       []Table   `json:"tables"`
	Numbers      []Number  `json:"numbers"` // every single number a mod can set
}

// Levelling is the schedule per level, the mod's and classic's.
type Levelling struct {
	AbilityRanks  int  `json:"abilityRanks"`
	UltimateRanks int  `json:"ultimateRanks"`
	UltimateAuto  bool `json:"ultimateAuto"` // the ultimate ranks up by itself
	// Refused: the check refuses this schedule for its points alone. It is what the block says, not what a game would
	// play, and the block is among the ones left out of everything else.
	Refused bool        `json:"refused,omitempty"`
	Levels  []LevelRow  `json:"levels"` // levels 1-20
	Classic *ClassicLvl `json:"classic"`
}

// ClassicLvl is classic's schedule.
type ClassicLvl struct {
	AbilityRanks  int        `json:"abilityRanks"`
	UltimateRanks int        `json:"ultimateRanks"`
	Levels        []LevelRow `json:"levels"`
}

// LevelRow is one level: the points it grants, the highest Q/W/E rank open and the ultimate's rank (the highest open
// one while it is ranked by points).
type LevelRow struct {
	Level        int `json:"level"`
	Points       int `json:"points"`
	AbilityRank  int `json:"abilityRank"`
	UltimateRank int `json:"ultimateRank"`
}

// Table is a number table the mod changes, keeps, resamples or leaves undecided.
type Table struct {
	ID      string   `json:"id"` // the catalog entry's
	Script  string   `json:"script"`
	Table   string   `json:"table"`
	Classic []number `json:"classic"`
	Values  []number `json:"values"`           // the mod's
	From    string   `json:"from"`             // "exception", "resampled", "kept" or "undecided" (classic's stay)
	Reason  string   `json:"reason,omitempty"` // why it is undecided
	Linear  []number `json:"linear,omitempty"` // what resampling gives where an exception sets or keeps the table
}

// Where a table's values come from.
const (
	FromException = "exception"
	FromResampled = "resampled"
	FromKept      = "kept"
	FromUndecided = "undecided"
)

// Number is a single number, set by the mod or not.
type Number struct {
	ID      string `json:"id"` // the catalog entry's
	Script  string `json:"script"`
	Name    string `json:"name"`
	Classic number `json:"classic"`
	Value   number `json:"value"` // the mod's
	From    string `json:"from"`  // "number" (the mod's abilities.numbers) or "classic"
}

// Where a single number's value comes from.
const (
	FromNumber  = "number"
	FromClassic = "classic"
)

// listPath is a place in one of the abilities block's two lists.
var listPath = regexp.MustCompile(`\Aabilities\.(exceptions|numbers)\[(\d+)\]`)

// usable is the mod without what its error findings are about: the exception or single number a finding names, else the
// whole block. left names what was left out; at gives, by the list's name, an entry's place in mod.json for its place in
// the usable mod.
func usable(m *modc.Mod, fs []modc.Finding) (out *modc.Mod, left []string, at map[string][]int) {
	c := *m
	out = &c
	bad := map[string]bool{}
	drop := map[string]bool{}
	at = map[string][]int{}
	for _, f := range fs {
		if f.Severity != modc.Error {
			continue
		}
		if x := listPath.FindString(f.Path); x != "" {
			if !bad[x] {
				bad[x] = true
				left = append(left, x)
			}
			continue
		}
		block, _, _ := strings.Cut(f.Path, ".")
		block, _, _ = strings.Cut(block, "[")
		if drop[block] {
			continue
		}
		drop[block] = true
		switch block {
		case "levelling":
			out.Levelling = nil
		case "shapers":
			out.Shapers = nil
		case "abilities":
			out.Abilities = nil
		case "economy":
			out.Economy = nil
		case "items":
			out.Items = nil
		case "rules":
			out.Rules = nil
		case "maps":
			out.Maps = nil
		default:
			continue // the package's own members (id, title, files): nothing below depends on them
		}
		left = append(left, block)
	}
	if out.Abilities != nil {
		a := *out.Abilities
		a.Exceptions = usableOf("exceptions", a.Exceptions, bad, at)
		a.Numbers = usableOf("numbers", a.Numbers, bad, at)
		out.Abilities = &a
	}
	return out, left, at
}

// usableOf is one of the lists without its bad entries.
func usableOf[T any](list string, all []T, bad map[string]bool, at map[string][]int) []T {
	var out []T
	for i, e := range all {
		if !bad[fmt.Sprintf("abilities.%s[%d]", list, i)] {
			out = append(out, e)
			at[list] = append(at[list], i)
		}
	}
	return out
}

// inspect reads a mod folder and works out what the mod does on this copy.
func (c *gameCopy) inspect(dir string) (*Inspection, error) {
	r, m := modc.Check(dir)
	out := &Inspection{API: API, Mod: r.Mod, OK: r.OK, Findings: r.Findings, Left: []string{}, Text: []string{}, Tables: []Table{}, Numbers: []Number{}}
	points, err := c.g.CatalogPoints()
	if err != nil {
		return nil, err
	}
	cs := (&modc.Levelling{}).Schedule()
	cs.Points = points
	out.Levelling = Levelling{AbilityRanks: cs.AbilityRanks, UltimateRanks: cs.UltimateRanks, Levels: rows(cs),
		Classic: &ClassicLvl{cs.AbilityRanks, cs.UltimateRanks, rows(cs)}}
	if m == nil {
		out.WhyNoVersion = "mod.json doesn't read"
		return out, nil
	}
	out.Title = m.Title
	mod, left, at := usable(m, r.Findings)
	out.Left = append(out.Left, left...)
	if !r.OK {
		out.WhyNoVersion = "the mod has errors"
	} else {
		built, sb, err := modc.BuildMod(mod, c.g, c.gs)
		if err != nil {
			return nil, err
		}
		if sb != nil {
			c.keep(mod, sb)
		}
		fs, unread := built.Findings, false
		if mod.Maps != nil && mod.Maps.Mode == modc.MapsList {
			// only The Dawngate and MM_Map_v3 are read here, not the maps folder's: a mod for one of those has maps
			fs = slices.DeleteFunc(slices.Clone(fs), func(f modc.Finding) bool {
				no := f.Rule == modc.RuleBuildMaps
				unread = unread || no
				return no
			})
		}
		out.Findings = append(out.Findings, fs...)
		switch {
		case modc.Errors(fs) > 0:
			out.OK, out.WhyNoVersion = false, "the mod's build has errors"
		case unread:
			out.WhyNoVersion = "the mod is played only on maps this command doesn't read"
		case c.g.MM == nil:
			out.WhyNoVersion = "this copy isn't set up: it lacks the map MM_Map_v3, which the setup adds and the version covers"
		default:
			out.Version = built.Version
		}
	}
	sb, err := c.scripts(mod)
	if err != nil {
		if out.OK {
			return nil, err
		}
		sb = &modc.ScriptBuild{}
	}
	if !r.OK {
		for _, f := range sb.Findings { // BuildMod's, which didn't run
			if x := listPath.FindStringSubmatch(f.Path); x != nil {
				if i, _ := strconv.Atoi(x[2]); i < len(at[x[1]]) {
					f.Path = fmt.Sprintf("abilities.%s[%d]", x[1], at[x[1]][i]) + f.Path[len(x[0]):]
				}
			}
			out.Findings = append(out.Findings, f)
		}
	}
	out.Text = append(out.Text, modc.DescribeMod(mod)...)
	l := mod.Levelling
	if l == nil && onlyPoints(m, r.Findings) {
		l, out.Levelling.Refused = m.Levelling, true
	}
	if l != nil {
		s := l.Schedule()
		out.Levelling.AbilityRanks, out.Levelling.UltimateRanks = s.AbilityRanks, s.UltimateRanks
		out.Levelling.UltimateAuto, out.Levelling.Levels = s.UltimateAuto, rows(s)
	}
	out.Tables = append(out.Tables, tables(sb, cs)...)
	out.Numbers = append(out.Numbers, c.numbers(sb)...)
	return out, nil
}

// onlyPoints tells whether the levelling block's errors are all about where its points are, so that the ranks and the
// gate are still worked out.
func onlyPoints(m *modc.Mod, fs []modc.Finding) bool {
	n := 0
	for _, f := range fs {
		if f.Severity != modc.Error || f.Path != "levelling" && !strings.HasPrefix(f.Path, "levelling.") {
			continue
		}
		if f.Rule != modc.RuleLevellingPoints {
			return false
		}
		n++
	}
	return n > 0 && (m.Levelling.Points == nil || len(m.Levelling.Points) == modc.Levels)
}

func rows(s *modc.Schedule) []LevelRow {
	out := make([]LevelRow, modc.Levels)
	for i := range out {
		out[i] = LevelRow{i + 1, s.Points[i], s.AbilityCaps[i], s.UltimateCaps[i]}
	}
	return out
}

// tables are the build's decisions a player's numbers depend on. A table is undecided only while the rank counts
// aren't classic's.
func tables(sb *modc.ScriptBuild, classic *modc.Schedule) []Table {
	var out []Table
	resampled := sb.AbilityRanks != classic.AbilityRanks || sb.UltimateRanks != classic.UltimateRanks
	for _, d := range sb.Tables {
		t := Table{ID: d.Script + "." + d.Table, Script: d.Script, Table: d.Table, Classic: numbersOf(d.Old), Values: numbersOf(d.New),
			Linear: numbersOf(d.Linear)}
		if d.New == nil {
			t.Values = t.Classic
		}
		switch d.Rule {
		case modc.RuleException:
			t.From = FromException
		case modc.RuleKept:
			t.From = FromKept
		case modc.RuleUndecided:
			if !resampled {
				continue
			}
			t.From, t.Reason = FromUndecided, d.Reason
		default:
			t.From = FromResampled
		}
		out = append(out, t)
	}
	return out
}

// numbers are the single numbers a mod can set, with the build's values.
func (c *gameCopy) numbers(sb *modc.ScriptBuild) []Number {
	if c.singles == nil {
		for _, n := range c.gs.AbilityNumbers() {
			if n.Changeable() {
				v := number(n.Value)
				c.singles = append(c.singles, Number{n.Script + "." + n.Name, n.Script, n.Name, v, v, FromClassic})
			}
		}
	}
	set := map[string]float64{}
	for _, n := range sb.Numbers {
		set[n.Script+"."+n.Name] = n.New
	}
	out := slices.Clone(c.singles)
	for i := range out {
		if v, ok := set[out[i].ID]; ok {
			out[i].Value, out[i].From = number(v), FromNumber
		}
	}
	return out
}

// Tooltip is one script's answer of `modc tooltip --json`: its text with the mod's numbers and rank counts, classic's
// beside it.
type Tooltip struct {
	Script string `json:"script"`
	Name   string `json:"name"`
	TipText
	Classic TipText `json:"classic"`
	Error   string  `json:"error,omitempty"` // the game has no such script
}

// tooltips are the scripts' texts under the mod in dir. A mod with errors is read as inspect reads it.
func (c *gameCopy) tooltips(dir string, scripts []string) ([]Tooltip, error) {
	r, m := modc.Check(dir)
	if m == nil {
		m = &modc.Mod{ID: r.Mod}
	}
	mod, _, _ := usable(m, r.Findings)
	texts, sb, err := c.modTexts(mod)
	if err != nil {
		return nil, err
	}
	out := make([]Tooltip, 0, len(scripts))
	for _, s := range scripts {
		t := Tooltip{Script: s}
		plain, err := c.texts.Text(s, 1)
		if err != nil {
			t.Error = err.Error()
			out = append(out, t)
			continue
		}
		t.Script, t.Name = plain.Script, plain.Name
		if t.TipText, err = texts.Tooltip(s, c.gs.ScriptRanks(s, sb.AbilityRanks, sb.UltimateRanks)); err != nil {
			return nil, err
		}
		if t.Classic, err = c.texts.Tooltip(s, c.gs.ScriptRanks(s, modc.ClassicAbilityRanks, modc.ClassicUltimateRanks)); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}
