package modctool

import (
	"math"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/modc"
)

// Catalog is `modc catalog --json`: everything a mod can change, with a name a player understands and the game's
// value. The same copy gives the same bytes.
type Catalog struct {
	API       int       `json:"api"`
	Format    int       `json:"format"`
	Interface int       `json:"interface"`
	Shapers   []Shaper  `json:"shapers"` // the released ones, by name
	Scripts   []Script  `json:"scripts"` // every script an exception can name, by name
	Items     []Item    `json:"items"`   // by tier, then price, then name
	ItemStats []StatDef `json:"itemStats"`
	Limits    Limits    `json:"limits"`

	pictures map[string]picture // the art's files by key (art.go)
}

// Shaper is a shaper a player can pick.
type Shaper struct {
	ID        string    `json:"id"` // the name mod.json's selectors use
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	Role      string    `json:"role,omitempty"` // what the game calls its kind: "Sustain Mage"
	Class     string    `json:"class"`
	Portrait  string    `json:"portrait"` // the art's key
	Stats     []Stat    `json:"stats"`
	Abilities []Ability `json:"abilities"` // Passive, Basic, Q, W, E, R, then the alternates
}

// Stat is an attribute a shapers.edits entry can set.
type Stat struct {
	Member string  `json:"member"`
	Label  string  `json:"label"`
	Unit   string  `json:"unit,omitempty"`
	Factor float64 `json:"factor,omitempty"` // what the number is multiplied by to be shown (left out: 1)
	Main   bool    `json:"main"`
	Value  number  `json:"value"` // the shaper's own
	Min    number  `json:"min"`
	Max    number  `json:"max"`
}

// Ability is one slot of a shaper.
type Ability struct {
	Slot      string   `json:"slot"` // "Passive", "Basic", "Q", "W", "E", "R"
	Alternate bool     `json:"alternate,omitempty"`
	Script    string   `json:"script"`
	Name      string   `json:"name"`
	Short     string   `json:"short,omitempty"`
	Ranks     int      `json:"ranks,omitempty"` // Q, W, E, R: classic's rank count
	Icon      string   `json:"icon,omitempty"`  // the art's key
	Numbers   []string `json:"numbers"`         // the ids of its entries in "scripts", the main ones first; no table that is 0 at every rank
}

// Script is an ability's or modifier's script with its numbers.
type Script struct {
	Script     string   `json:"script"`
	Shapers    []string `json:"shapers"`              // the shapers that use it, by id
	Unreleased bool     `json:"unreleased,omitempty"` // only classes no player can pick use it
	Entries    []Entry  `json:"entries"`
}

// Entry is one number of a script. Kind "table" is a table of abilities.exceptions, kind "number" a number of
// abilities.numbers, which the script holds once: its range, or why no mod can change it.
type Entry struct {
	ID     string   `json:"id"` // "<script>.<table>" or "<script>.<name>"
	Kind   string   `json:"kind"`
	Table  string   `json:"table,omitempty"` // kind "table"
	Name   string   `json:"name,omitempty"`  // kind "number"
	Values []number `json:"values"`          // classic's; a single number's one value
	Label  string   `json:"label"`
	Part   string   `json:"part,omitempty"` // a technical number: what it belongs to ("Shield"); with the label unique in the ability
	From   string   `json:"labelFrom"`      // "game", "table" or "name" (nothing but the field's name tells what it is)
	Unit   string   `json:"unit,omitempty"`
	Factor float64  `json:"factor,omitempty"` // what a value is multiplied by to be shown (left out: 1)
	Of     string   `json:"of,omitempty"`     // a single number that is a share of this attribute: "Power", "bonus Health"
	Group  string   `json:"group"`
	Main   bool     `json:"main"`             // false: a technical number
	Min    number   `json:"min,omitempty"`    // a single number's range, both ends allowed, in mod.json's numbers
	Max    number   `json:"max,omitempty"`    //
	Locked string   `json:"locked,omitempty"` // why a mod can't change a single number, for the player; it has no range
	// WholeFrom: a table whose numbers count things takes whole numbers from this one on (nil: any number). The page asks
	// for it, not the check.
	WholeFrom *int `json:"wholeFrom,omitempty"`
}

// The kinds of an entry: of abilities.exceptions and of abilities.numbers.
const (
	KindTable  = "table"
	KindNumber = "number"
)

// Item is a stat item.
type Item struct {
	Item  string     `json:"item"` // the name mod.json's items use
	Name  string     `json:"name"`
	Tier  string     `json:"tier"`
	Price int        `json:"price"`
	Icon  string     `json:"icon,omitempty"`
	From  []string   `json:"from"`
	Stats []ItemStat `json:"stats"`
}

// ItemStat is one stat of an item; what it is called and its highest value are in itemStats too.
type ItemStat struct {
	Stat   string  `json:"stat"`
	Label  string  `json:"label"`
	Unit   string  `json:"unit,omitempty"`
	Factor float64 `json:"factor,omitempty"`
	Value  number  `json:"value"`
	Max    number  `json:"max"`
}

// StatDef is a stat an item's or a permanent entry's stats can name.
type StatDef struct {
	Stat   string  `json:"stat"`
	Label  string  `json:"label"`
	Unit   string  `json:"unit,omitempty"`
	Factor float64 `json:"factor,omitempty"`
	Max    number  `json:"max"` // the values are above 0
}

// number is a value written with the digits the game's float32 needs (16.18, not 16.18000030517578).
type number float64

// MarshalJSON writes the shortest text that reads back as the same float32.
func (n number) MarshalJSON() ([]byte, error) {
	v := float64(n)
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return strconv.AppendFloat(nil, v+0, 'f', -1, 64), nil
	}
	return strconv.AppendFloat(nil, v, 'f', -1, 32), nil
}

func numbersOf(v []float64) []number {
	if v == nil {
		return nil
	}
	out := make([]number, len(v))
	for i, x := range v {
		out[i] = number(x)
	}
	return out
}

// within rounds a range's end to 4 decimals towards the inside, so that the end itself passes the check.
func within(v float64, top bool) number {
	r := math.Round(v*1e4) / 1e4
	if top && r > v {
		r = math.Round(v*1e4-1) / 1e4
	} else if !top && r < v {
		r = math.Round(v*1e4+1) / 1e4
	}
	return number(r)
}

// factor is an entry's display factor, 0 (left out) for 1.
func factor(f float64) float64 {
	if f == 1 {
		return 0
	}
	return f
}

// titleID is the shaper's title in its own Locale table, the one the client reads (0x008DDF90).
const titleID = 0x612acf79

// roleID is the shaper's sub-archetype as a player reads it, in the same table.
const roleID = 0xec5778b7

// role is what a player reads for a shaper's sub-archetype: the shaper's own text, else, for the three without one
// (Basko, Kensu, Lillin), the text other shapers of the same sub-archetype have, which is its key ("burst mage", key)
// with capitals. "": it has no sub-archetype, or no shaper's text reads like the key.
func role(own, key string, texts map[string]bool) string {
	if own != "" || key == "" {
		return own
	}
	for t := range texts {
		if strings.EqualFold(t, key) {
			return t
		}
	}
	return ""
}

// BasicAttack is the basic attack's name: the game has none.
const BasicAttack = "Basic attack"

// slotNames are the catalog's slots in their order, by the compiler's labels.
var slotNames = []struct {
	label, name string
	alternate   bool
}{
	{"passive", "Passive", false}, {"basic", "Basic", false}, {"Q", "Q", false}, {"W", "W", false}, {"E", "E", false},
	{"R", "R", false}, {"alt basic", "Basic", true}, {"alt Q", "Q", true}, {"alt W", "W", true}, {"alt E", "E", true},
	{"alt R", "R", true},
}

// getCatalog makes the copy's catalog, once.
func (c *gameCopy) getCatalog() (*Catalog, error) {
	if c.catalog != nil {
		return c.catalog, nil
	}
	game, err := c.gameContent()
	if err != nil {
		return nil, err
	}
	d, err := c.textures()
	if err != nil {
		return nil, err
	}
	shapers, err := c.g.CatalogShapers(c.gs)
	if err != nil {
		return nil, err
	}
	out := &Catalog{API: API, Format: modc.Format, Interface: modc.Interface, Limits: limits(), ItemStats: statDefs(), Shapers: []Shaper{}, Scripts: []Script{}, Items: []Item{},
		pictures: map[string]picture{}}
	points, err := c.g.CatalogPoints()
	if err != nil {
		return nil, err
	}
	out.Limits.Levelling.Points = points[:]
	pic := func(kind, texture string, size int) string {
		if texture == "" || !d.Has(texture) {
			return ""
		}
		return addPicture(out.pictures, kind, texture, size)
	}

	// the shapers a player can pick: a name and a portrait
	byClass := map[string]content.Shaper{}
	for _, s := range game.Shapers {
		byClass[s.Name] = s
	}
	labels := gameLabels{}
	released := map[string]bool{}
	slots := map[string]map[string]bool{} // script → the labels that name it
	texts := printed{}
	kept := shapers[:0]
	for _, s := range shapers {
		if info := byClass[s.Class]; info.Title == "" || info.Portrait == "" || !d.Has(info.Portrait) {
			continue
		}
		kept = append(kept, s)
		released[s.ID] = true
		for _, sl := range s.Slots {
			if slotIndex(sl.Label) < 0 {
				continue
			}
			if slots[sl.Script] == nil {
				slots[sl.Script] = map[string]bool{}
			}
			slots[sl.Script][sl.Label] = true
			ranks := c.gs.ScriptRanks(sl.Script, modc.ClassicAbilityRanks, modc.ClassicUltimateRanks)
			rl, err := c.texts.RankLabels(sl.Script, ranks)
			if err != nil {
				return nil, err
			}
			labels.add(rl)
			fields, err := c.texts.TokenFields(sl.Script, ranks)
			if err != nil {
				return nil, err
			}
			texts.add(fields)
		}
	}
	shapers = kept

	// the scripts and their numbers
	scripts := map[string]modc.CatalogScript{}
	entries := map[string]Entry{}
	for _, s := range c.gs.CatalogScripts() {
		scripts[s.Name] = s
		cs := Script{Script: s.Name, Entries: []Entry{}}
		for _, n := range s.Shapers {
			if released[lower(n)] {
				cs.Shapers = append(cs.Shapers, lower(n))
			}
		}
		if len(cs.Shapers) == 0 {
			cs.Unreleased = true
			for _, n := range s.Shapers {
				cs.Shapers = append(cs.Shapers, lower(n))
			}
		}
		for _, t := range s.Tables {
			l := labels.of(s.Name, t.Field)
			e := Entry{ID: s.Name + "." + t.Field, Kind: KindTable, Table: t.Field, Values: numbersOf(t.Values), Label: l.Label,
				From: l.from, Unit: l.Unit, Factor: factor(l.Factor), Group: l.Group, Main: mainNumber(l, t.Values, slots[s.Name] != nil)}
			if _, twice := entries[e.ID]; twice { // the script sets the table twice: an exception sets the first
				continue
			}
			if !e.Main && (l.common || l.from == FromName) && slots[s.Name] == nil {
				e.Part = partOf(s.Name)
			}
			if modc.CountsThings(t.Field) {
				e.WholeFrom = wholeFrom(t.Values)
			}
			entries[e.ID] = e
			cs.Entries = append(cs.Entries, e)
		}
		for _, n := range s.Numbers {
			e := numberEntry(n, texts, slots[s.Name])
			entries[e.ID] = e
			cs.Entries = append(cs.Entries, e)
		}
		if len(cs.Entries) > 0 {
			out.Scripts = append(out.Scripts, cs)
		}
	}

	roles := map[string]bool{}
	for _, s := range shapers {
		roles[c.texts.LocaleText(s.Texts, roleID)] = true
	}
	reach := c.gs.CatalogReach()
	for _, s := range shapers {
		info := byClass[s.Class]
		cs := Shaper{ID: s.ID, Name: info.Title, Title: c.texts.LocaleText(s.Texts, titleID),
			Role: role(c.texts.LocaleText(s.Texts, roleID), info.SubArchetype, roles), Class: s.Class,
			Portrait: pic("shapers/"+s.ID, info.Portrait, portraitSize), Stats: stats(s.Stats)}
		numbers := place(s, scripts, reach)
		seen := map[string]bool{}
		for _, sn := range slotNames {
			for _, sl := range s.Slots {
				if sl.Label != sn.label || seen[sn.name+sl.Script] { // an alternate that is the slot's own script
					continue
				}
				seen[sn.name+sl.Script] = true
				t, err := c.texts.Text(sl.Script, 1)
				if err != nil {
					return nil, err
				}
				a := Ability{Slot: sn.name, Alternate: sn.alternate, Script: sl.Script, Name: t.Name, Short: t.Short,
					Icon: pic("abilities", t.Icon, iconSize), Numbers: numbers[sl.Label]}
				if a.Name == "" && sn.name == "Basic" {
					a.Name = BasicAttack
				}
				switch sn.name {
				case "Q", "W", "E":
					a.Ranks = modc.ClassicAbilityRanks
				case "R":
					a.Ranks = modc.ClassicUltimateRanks
					if s.StartR {
						a.Ranks++
					}
				}
				a.Numbers = slices.DeleteFunc(a.Numbers, func(id string) bool {
					e := entries[id]
					return e.Kind == KindTable && !slices.ContainsFunc(e.Values, func(v number) bool { return v != 0 })
				})
				sortNumbers(a.Numbers, entries)
				if a.Numbers == nil {
					a.Numbers = []string{}
				}
				cs.Abilities = append(cs.Abilities, a)
			}
		}
		out.Shapers = append(out.Shapers, cs)
	}
	sort.SliceStable(out.Shapers, func(i, j int) bool { return lower(out.Shapers[i].Name) < lower(out.Shapers[j].Name) })

	// the items
	items, err := c.g.CatalogItems()
	if err != nil {
		return nil, err
	}
	shown := map[string]content.MatchItem{}
	for _, it := range game.MatchItems {
		shown[lower(it.Name)] = it
	}
	for _, it := range items {
		m := shown[lower(it.Name)]
		ci := Item{Item: it.Name, Name: m.Title, Tier: m.Tier, Price: it.Price, Icon: pic("items", m.Icon, iconSize),
			From: it.From, Stats: []ItemStat{}}
		if ci.From == nil {
			ci.From = []string{}
		}
		for _, sd := range out.ItemStats {
			if v, ok := it.Stats[sd.Stat]; ok {
				ci.Stats = append(ci.Stats, ItemStat{sd.Stat, sd.Label, sd.Unit, sd.Factor, number(v), sd.Max})
			}
		}
		out.Items = append(out.Items, ci)
	}
	tiers := []string{"Basic", "Advanced", "Legendary"}
	sort.SliceStable(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if x, y := slices.Index(tiers, a.Tier), slices.Index(tiers, b.Tier); x != y {
			return x < y
		}
		if a.Price != b.Price {
			return a.Price < b.Price
		}
		return a.Item < b.Item
	})
	c.catalog = out
	return out, nil
}

// wholeFrom is the least a count may be: 1, or 0 where the normal game has a 0 at some rank.
func wholeFrom(values []float64) *int {
	n := 1
	if slices.Contains(values, 0) {
		n = 0
	}
	return &n
}

func slotIndex(label string) int {
	for i, s := range slotNames {
		if s.label == label {
			return i
		}
	}
	return -1
}

// mainNumber says whether a number is one of an ability's main ones: it has a label of its own, or a field's common one
// where it changes with the rank or is the ability script's own (own) and not 0.
func mainNumber(l label, values []float64, own bool) bool {
	switch {
	case l.Technical || l.from == FromName:
		return false
	case !l.common || len(values) > 1:
		return true
	case len(values) == 0 || values[0] == 0:
		return false
	case l.Group == GroupCooldown || l.Group == GroupCost || l.Group == GroupRange || l.Group == GroupDuration:
		return own
	}
	return true
}

// printed is what the abilities' texts say of a script's fields, by "<script>.<field>" in lower case: true for a number
// a text prints as it is, false for one that is only a factor of a number the text works out.
type printed map[string]bool

func (p printed) add(tokens [][]gamecontent.NumberSource) {
	for _, fs := range tokens {
		for _, f := range fs {
			k := lower(f.Script + "." + f.Field)
			p[k] = p[k] || len(fs) == 1
		}
	}
}

// numberEntry is a single number's entry; slots are the slots whose script holds it.
func numberEntry(n modc.AbilityNumber, texts printed, slots map[string]bool) Entry {
	l := ofNumber(n)
	e := Entry{ID: n.Script + "." + n.Name, Kind: KindNumber, Name: n.Name, Values: []number{number(n.Value)}, Label: l.Label,
		From: l.from, Unit: l.Unit, Factor: factor(l.Factor), Of: l.Of, Group: l.Group}
	if n.Changeable() {
		e.Min, e.Max = number(n.Min), number(n.Max)
		e.Main = mainSingle(l, texts, lower(e.ID), slots)
	} else {
		e.Locked = locked[n.Refused]
	}
	if !e.Main && (l.common || l.from == FromName) && slots == nil {
		e.Part = partOf(n.Script)
	}
	return e
}

// mainSingle says whether a single number is one of an ability's main ones: labels.json says so, a text prints it, or it
// is an amount of damage or healing that a text's total is worked out from or that belongs to a basic attack, which has
// no text.
func mainSingle(l label, texts printed, id string, slots map[string]bool) bool {
	if l.Technical || l.from == FromName {
		return false
	}
	alone, inText := texts[id]
	amount := l.Group == GroupDamage || l.Group == GroupHealing || l.Group == GroupRatio
	return l.Main || alone || amount && (inText || slots["basic"] || slots["alt basic"])
}

// stats are a shaper's attributes a mod may edit; one that can only be 0 is left out.
func stats(have map[string]float64) []Stat {
	out := []Stat{}
	for _, r := range modc.MemberRanges {
		if r.ZeroEverywhere {
			continue
		}
		l, ok := ownLabels.Stats[r.Member]
		if !ok {
			l = label{Label: words(r.Member), Technical: true}
		}
		out = append(out, Stat{Member: r.Member, Label: l.Label, Unit: l.Unit, Factor: factor(l.Factor), Main: !l.Technical,
			Value: number(have[r.Member]), Min: within(r.Min, false), Max: within(r.Max, true)})
	}
	return out
}

func statDefs() []StatDef {
	var out []StatDef
	for _, s := range modc.ItemStats {
		d := StatDef{Stat: s.Name, Label: s.Word, Max: within(s.Max(), true)}
		if s.Share {
			d.Unit, d.Factor = "%", 100
		}
		out = append(out, d)
	}
	return out
}

var slotLetter = regexp.MustCompile(`_(Q|W|E|R|Basic|Passive)(_|\z)`)

// place gives every number of the scripts a shaper's slots reach to one slot: slot label → the entries' ids. A number
// read with one slot's rank is that slot's; any other is its script's, and a script belongs to the slot that names it,
// else to the one whose script carries the same letter in its name (modifier_TidalQueen_W_Slow: the E, whose script is
// ability_TidalQueen_W_Globe), else to the one whose rank it gets, else to the first that starts it.
func place(s modc.CatalogShaper, scripts map[string]modc.CatalogScript, reach func(string) map[string]bool) map[string][]string {
	type slot struct {
		label, script, letter string
		reach                 map[string]bool
	}
	var slots []slot
	taken := map[string]bool{}
	for _, sn := range slotNames {
		for _, sl := range s.Slots {
			if sl.Label != sn.label || taken[sn.name+sl.Script] {
				continue
			}
			taken[sn.name+sl.Script] = true
			letter := ""
			if m := slotLetter.FindStringSubmatch(sl.Script); m != nil {
				letter = m[1]
			}
			slots = append(slots, slot{sl.Label, sl.Script, letter, reach(sl.Script)})
		}
	}
	names := map[string]bool{}
	for _, sl := range slots {
		for n := range sl.reach {
			names[n] = true
		}
	}
	sorted := make([]string, 0, len(names))
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)
	out := map[string][]string{}
	for _, n := range sorted {
		sc, ok := scripts[n]
		if !ok {
			continue
		}
		var by []slot // the slots that reach it
		own := ""
		for _, sl := range slots {
			if sl.reach[n] {
				by = append(by, sl)
			}
			if own == "" && sl.script == n {
				own = sl.label
			}
		}
		pick := func(ok func(slot) bool) {
			for _, sl := range by {
				if own == "" && ok(sl) {
					own = sl.label
				}
			}
		}
		if m := slotLetter.FindStringSubmatch(n); m != nil {
			pick(func(sl slot) bool { return sl.letter == m[1] })
		}
		pick(func(sl slot) bool { return slotIndex(sl.label) > 1 && slices.Contains(sc.Slots, sl.label) })
		pick(func(slot) bool { return true })
		done := map[string]bool{}
		for _, t := range sc.Tables {
			id := n + "." + t.Field
			if done[id] {
				continue
			}
			done[id] = true
			at := own
			read := strings.Split(t.Slot, "+")
			if !slices.Contains(read, own) {
				for _, sl := range by {
					if slices.Contains(read, sl.label) {
						at = sl.label
						break
					}
				}
			}
			out[at] = append(out[at], id)
		}
		for _, x := range sc.Numbers {
			out[own] = append(out[own], n+"."+x.Name)
		}
	}
	return out
}

// groupOrder is the order of an ability's numbers.
var groupOrder = []string{GroupDamage, GroupHealing, GroupRatio, GroupOther, GroupDuration, GroupRange, GroupCost, GroupCooldown}

func sortNumbers(ids []string, entries map[string]Entry) {
	rank := func(id string) int {
		e := entries[id]
		r := slices.Index(groupOrder, e.Group)
		if !e.Main {
			r += len(groupOrder)
		}
		return r
	}
	sort.SliceStable(ids, func(i, j int) bool { return rank(ids[i]) < rank(ids[j]) })
}

// textureStem is a texture's name without folder and ending, lower case.
func textureStem(texture string) string {
	b := path.Base(strings.ReplaceAll(lower(texture), "\\", "/"))
	return strings.TrimSuffix(b, path.Ext(b))
}
