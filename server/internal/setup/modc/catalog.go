package modc

import (
	"fmt"
	"strings"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/pytext"
)

// Read-only accessors for the compiler's catalog (internal/modctool): what a copy holds that a mod can change. Nothing
// here is part of a build.

// CatalogShaper is a shaper a mod's selectors can name.
type CatalogShaper struct {
	ID    string             // the selectors' name: alpha
	Class string             // PC_Alpha
	Slots []CatalogSlot      // the scripts its PlayerClass names for the passive, the attacks and the abilities
	Stats map[string]float64 // its ClassAttributes by member (ClassAttributesNumbers)
	// StartR: PlayerClass.startWithAbility4, an R from level 1 and one R rank more than the rank count
	// (LabsPlayer_GetMaxAbilityRank 0x009136A0). None of the game's classes has it.
	StartR bool
	Texts  uint32 // its table in the Locale (PlayerClass.localeTableID)
}

// CatalogSlot is one ability member of a PlayerClass: its label ("Q", "alt Q", "basic", "passive") and its script.
type CatalogSlot struct{ Label, Script string }

// CatalogShapers are the shapers a mod's selectors can name, by class.
func (g *Game) CatalogShapers(gs *GameScripts) ([]CatalogShaper, error) {
	if err := g.load(); err != nil {
		return nil, err
	}
	var out []CatalogShaper
	for _, s := range g.shapers {
		o, _, err := g.shipped(s.Attributes)
		if err != nil {
			return nil, err
		}
		pc, _, err := g.shipped(s.Class + ".PlayerClass")
		if err != nil {
			return nil, err
		}
		c := CatalogShaper{ID: s.Name, Class: s.Class, Slots: gs.slotsOf(s.Class), Stats: map[string]float64{},
			Texts: pytext.FNV1([]byte(strings.ToLower(text(pc, "localeTableID"))))}
		if v, ok := pc.Get("startWithAbility4"); ok {
			c.StartR, _ = v.(bool)
		}
		for _, m := range ClassAttributesNumbers {
			if v, ok := o.Get(m); ok {
				c.Stats[m] = assetdata.Num(v)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// slotsOf are a PlayerClass's slots in classSlots' order.
func (g *GameScripts) slotsOf(class string) []CatalogSlot {
	var out []CatalogSlot
	for _, pc := range g.Classes {
		if pc.Name != class {
			continue
		}
		for _, s := range classSlots {
			if script := pc.Slots[s.label]; script != "" {
				out = append(out, CatalogSlot{s.label, script})
			}
		}
	}
	return out
}

// CatalogPoints are the ability points classic grants at levels 1-20 (The Dawngate's LevelUpTuning). A levelling block
// without points doesn't keep them: it gives DefaultPoints.
func (g *Game) CatalogPoints() ([Levels]int, error) {
	var out [Levels]int
	if err := g.load(); err != nil {
		return out, err
	}
	lv, _, err := g.shipped("SM_Map_v5.Level")
	if err != nil {
		return out, err
	}
	for _, k := range mapc.TuningKinds {
		if k.Class != "LevelUpTuning" {
			continue
		}
		o, _, err := g.shipped(text(lv, k.LevelMember))
		if err != nil {
			return out, err
		}
		list := objects(mustGet(o, "Level"))
		if len(list) != levelCount {
			return out, fmt.Errorf("modc: SM_Map_v5's LevelUpTuning has %d levels, not %d", len(list), levelCount)
		}
		for i := range out {
			out[i] = int(assetdata.Num(mustGet(list[i+1], "abilityPointsGranted")))
		}
	}
	return out, nil
}

// CatalogItem is a stat item as the game has it.
type CatalogItem struct {
	Name  string // Basic_Power
	Price int
	From  []string // the items it is built from, by name
	Stats map[string]float64
}

// CatalogItems are the items a mod's items block can name, by name.
func (g *Game) CatalogItems() ([]CatalogItem, error) {
	if err := g.load(); err != nil {
		return nil, err
	}
	have, names, err := g.shopItems()
	if err != nil {
		return nil, err
	}
	var out []CatalogItem
	for _, n := range names {
		it := have[n]
		if !itemRE.MatchString(it.name) {
			continue
		}
		o, _, err := g.shipped(it.name + ".Item")
		if err != nil {
			return nil, err
		}
		c := CatalogItem{Name: it.name, Price: it.price, Stats: map[string]float64{}}
		for _, e := range objects(mustGet(o, "Attribute")) {
			c.Stats[text(e, "id")] = assetdata.Num(mustGet(e, "value"))
		}
		for _, f := range it.from {
			if p, ok := have[f]; ok {
				c.From = append(c.From, p.name)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// CatalogScript is a script a PlayerClass reaches: what an exception can name.
type CatalogScript struct {
	Name    string
	Shapers []string // the PlayerClasses that reach it, without PC_ (Alpha)
	Slots   []string // the slots whose rank reaches it
	Tables  []CatalogTable
	Numbers []AbilityNumber // the numbers it holds once, by name
}

// CatalogTable is one number table: classic's entries and the slots whose rank indexes it ("Q", "W+E"; "" when the
// build's analysis names none).
type CatalogTable struct {
	Field  string
	Values []float64
	Slot   string
}

// CountsThings tells whether a table's numbers count things (countFields: activations, stacks, totems), so that only whole
// numbers make sense in it.
func CountsThings(field string) bool { return countFields[field] != "" }

// CatalogScripts are the scripts a PlayerClass reaches, by name, with their number tables in the script's order and
// their single numbers.
func (g *GameScripts) CatalogScripts() []CatalogScript {
	numbers := map[string][]AbilityNumber{}
	for _, n := range g.AbilityNumbers() {
		numbers[n.Script] = append(numbers[n.Script], n)
	}
	var out []CatalogScript
	for _, n := range g.names {
		if !g.scope[n] {
			continue
		}
		c := CatalogScript{Name: n, Shapers: g.shapers[n], Slots: keys(g.slots[n]), Numbers: numbers[n]}
		for _, t := range g.scripts[n].tables {
			c.Tables = append(c.Tables, CatalogTable{t.Field, t.Values,
				g.decide(g.scripts[n], t, classicQWERanks, classicUltRanks).Slot})
		}
		out = append(out, c)
	}
	return out
}

// CatalogReach gives, for a script, the scripts that it is or starts, directly or through others (place's rule).
func (g *GameScripts) CatalogReach() func(start string) map[string]bool {
	starts := map[string]map[string]bool{}
	for _, c := range g.calls {
		if len(c.ranks) > 0 || len(c.constRank) > 0 {
			addTo(starts, c.caller, c.target)
		}
	}
	return func(start string) map[string]bool {
		seen := map[string]bool{start: true}
		for queue := []string{start}; len(queue) > 0; {
			s := queue[0]
			queue = queue[1:]
			for r := range starts[s] {
				if !seen[r] && g.scripts[r] != nil {
					seen[r] = true
					queue = append(queue, r)
				}
			}
		}
		return seen
	}
}

// ScriptRanks are the ranks a script's numbers are read at under a mod's rank counts: qwe for a script of Q, W or E,
// ult for the ultimate's, 1 for any other.
func (g *GameScripts) ScriptRanks(script string, qwe, ult int) int {
	n := 1
	for l := range g.slots[g.lower[strings.ToLower(script)]] {
		switch slotClass(l) {
		case "qwe":
			n = max(n, qwe)
		case "ult":
			n = max(n, ult)
		}
	}
	return n
}

// ChangedChunks are the game's scripts whose tables or single numbers a build changes, with the build's numbers in
// place and under their own names (a variant's chunk is renamed): what a tooltip of the mod runs.
func (g *GameScripts) ChangedChunks(b *ScriptBuild) (map[string][]byte, error) {
	fs := map[string]*luac.Function{}
	parsed := func(script string) (*luac.Function, error) {
		if fs[script] == nil {
			sc := g.scripts[script]
			if sc == nil {
				return nil, fmt.Errorf("modc: no script %s", script)
			}
			f, err := luac.Parse(sc.chunk)
			if err != nil {
				return nil, err
			}
			fs[script] = f
		}
		return fs[script], nil
	}
	for _, d := range b.Tables {
		if d.New == nil || sameNumbers(d.New, d.Old) {
			continue
		}
		f, err := parsed(d.Script)
		if err != nil {
			return nil, err
		}
		if _, err := SetNumberTable(f, d.Script, d.Table, d.New); err != nil {
			return nil, err
		}
	}
	for _, n := range b.Numbers {
		if n.New == n.Old {
			continue
		}
		f, err := parsed(n.Script)
		if err != nil {
			return nil, err
		}
		if _, err := SetNumber(f, n.Script, n.Name, n.New); err != nil {
			return nil, err
		}
	}
	out := map[string][]byte{}
	for n, f := range fs {
		out[n] = luac.Dump(f)
	}
	return out, nil
}
