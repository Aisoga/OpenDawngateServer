package modc

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The items block (interface 2): new prices and stat values of the game's stat items (Basic, Advanced, Legendary). Check
// judges what the file alone can tell; the build looks each item up in the copy (items.unknown), checks the price tree
// (items.price-tree) and writes the variant items (items_build.go).

// ItemChange is one item of the items block: its asset name, its new total price and new values for stats it has in the
// game. A member left out, and a stat of the item that Stats doesn't name, keeps the game's value.
type ItemChange struct {
	Item  string             `json:"item"`            // e.g. Basic_Power
	Price *int               `json:"price,omitempty"` // the whole price, components included
	Stats map[string]float64 `json:"stats,omitempty"` // by the attribute's name in the game, e.g. PhysicalDamageReduction
}

// The items block's limits.
const (
	MaxItems     = 128 // items entries
	MaxItemPrice = 20000
	MaxItemLen   = 64
)

// The items block's rules: Check's, then the build's.
const (
	RuleItemsItem  = "items.item"  // an empty list, a name that is no stat item's, an entry that changes nothing
	RuleItemsPrice = "items.price" // the range; a warning when it is no multiple of the vim per power level
	RuleItemsStats = "items.stats" // a stat no item has, a value out of range
	RuleItemsTwice = "items.twice" // an item named twice

	RuleItemsUnknown   = "items.unknown"    // the copy has no such stat item, or it lacks the stat
	RuleItemsPriceTree = "items.price-tree" // a component costs more than an item built from it
	RuleItemsPriceStep = "items.price-step" // a warning: prices of the game that are no multiples of the vim per power level
)

// ItemStat is one stat the shipped items have: its attribute's name, the shop's word for it, whether its value is a share
// (0.05 is 5%), and the highest value of a shipped item (build 854; TestRealItemStats reads them again).
type ItemStat struct {
	Name, Word string
	Share      bool
	ShippedMax float64
}

// ItemStats are the stats of the shipped stat items, in the order players read them.
var ItemStats = []ItemStat{
	{"Power", "Power", false, 90},
	{"Mastery", "Mastery", false, 25},
	{"Haste", "Haste", false, 50},
	{"DefensePenetration", "Defense Penetration", false, 15},
	{"LifeDrain", "Lifedrain", true, 0.1},
	{"MaxHealth", "Health", false, 900},
	{"HealthRegen", "Health Regen per 5 Seconds", false, 45},
	{"PhysicalDamageReduction", "Armor", false, 90},
	{"MagicalDamageReduction", "Magic Resistance", false, 60},
	{"MovementSpeedPercentIncrease", "Movement Speed", true, 0.1},
}

// Max is the highest value a mod may give the stat (RangeFactor times the shipped items' highest, as an attribute edit's).
func (s ItemStat) Max() float64 { return RangeFactor * s.ShippedMax }

func itemStat(name string) (ItemStat, bool) {
	for _, s := range ItemStats {
		if s.Name == name {
			return s, true
		}
	}
	return ItemStat{}, false
}

var itemRE = regexp.MustCompile(`\A(Basic|Advanced|Legendary)_([A-Za-z0-9_]+)\z`)

// statNames are the entry's stat names, sorted.
func (i ItemChange) statNames() []string { return sortedStats(i.Stats) }

func sortedStats(stats map[string]float64) []string {
	var out []string
	for n := range stats {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// statFault is what is wrong with one of an entry's stats.
type statFault struct{ stat, why string }

// statFaults checks an entry's stats: each one the game's items have, in its range.
func statFaults(stats map[string]float64) (out []statFault) {
	for _, n := range sortedStats(stats) {
		s, ok := itemStat(n)
		if !ok {
			var all []string
			for _, s := range ItemStats {
				all = append(all, s.Name)
			}
			out = append(out, statFault{n, fmt.Sprintf("no item has a stat %q: the items' stats are %s", n, strings.Join(all, ", "))})
			continue
		}
		if v := stats[n]; !(v > 0 && v <= s.Max()) {
			out = append(out, statFault{n, fmt.Sprintf("%s is %s: above 0 and at most %s", n, num(v), num(s.Max()))})
		}
	}
	return out
}

// statsText is the stats in the shop's words, in ItemStats' order: "6 Power, 5% Lifedrain".
func statsText(stats map[string]float64) string {
	var out []string
	for _, s := range ItemStats {
		v, ok := stats[s.Name]
		switch {
		case ok && s.Share:
			out = append(out, num(v*100)+"% "+s.Word)
		case ok:
			out = append(out, num(v)+" "+s.Word)
		}
	}
	return strings.Join(out, ", ")
}

// powerVim is the vim per power level (0: the mod has no valid one).
func (m *Mod) powerVim() int {
	if m.Economy == nil || m.Economy.PowerLevel == nil || m.Economy.PowerLevel.Vim == nil || *m.Economy.PowerLevel.Vim < 1 {
		return 0
	}
	return *m.Economy.PowerLevel.Vim
}

// items checks the block without the game's files.
func (c *checker) items() {
	if c.m.Items == nil {
		return
	}
	if len(c.m.Items) == 0 {
		c.errorf(RuleItemsItem, "items", "the items list is empty: name an item or leave the block out")
	}
	seen := map[string]int{}
	for i, it := range c.m.Items {
		p := fmt.Sprintf("items[%d]", i)
		if !itemRE.MatchString(it.Item) || len(it.Item) > MaxItemLen {
			c.errorf(RuleItemsItem, p+".item", "item %q: a stat item's name in the game, Basic_, Advanced_ or Legendary_ and "+
				"its name (e.g. Basic_Power); consumables and spells can't be changed", it.Item)
		} else if j, ok := seen[strings.ToLower(it.Item)]; ok {
			c.errorf(RuleItemsTwice, p+".item", "%s is changed by items[%d] too: one entry per item", it.Item, j)
		} else {
			seen[strings.ToLower(it.Item)] = i
		}
		if it.Price == nil && len(it.Stats) == 0 {
			c.errorf(RuleItemsItem, p, "the entry changes nothing: give a price, stats or both")
		}
		if it.Price != nil {
			price := member{"price", whole(it.Price), 1, MaxItemPrice, "the price"}
			if why := price.refusal(); why != "" {
				c.errorf(RuleItemsPrice, p+".price", "%s", why)
			} else if v := c.m.powerVim(); v > 0 && *it.Price%v != 0 {
				c.warnf(RuleItemsPrice, p+".price", "the price %d is no multiple of the %d vim per power level: %d vim of it "+
					"may count for nothing", *it.Price, v, *it.Price%v)
			}
		}
		for _, f := range statFaults(it.Stats) {
			c.errorf(RuleItemsStats, p+".stats."+f.stat, "%s", f.why)
		}
	}
}

// itemLines are DescribeMod's lines of the block: the items by name with their tier, the shop's words for the stats.
func itemLines(items []ItemChange) []string {
	var parts []string
	for _, it := range items {
		name := it.Item
		if m := itemRE.FindStringSubmatch(it.Item); m != nil {
			name = strings.ReplaceAll(m[2], "_", " ") + " (" + strings.ToLower(m[1]) + ")"
		}
		var what []string
		if it.Price != nil {
			what = append(what, fmt.Sprintf("costs %d vim", *it.Price))
		}
		if s := statsText(it.Stats); s != "" {
			what = append(what, "gives "+s)
		}
		parts = append(parts, name+" "+strings.Join(what, " and "))
	}
	return wrap("Changed items: ", parts, "; ", ".")
}

// itemFindings are the build's: every named item and stat looked up in the copy (items.unknown), the prices along the
// upgrades (items.price-tree) and, for a mod with a power level, the game's own stat item prices that are no multiple of
// its vim (a price the mod sets is Check's, items.price). It reads the copy's items only for a mod with one of the two.
// For a mod with items and no error it then writes the variant items.
func (b *builder) itemFindings() error {
	vim := b.m.powerVim()
	if len(b.m.Items) == 0 && vim == 0 {
		return nil
	}
	have, names, err := b.g.shopItems()
	if err != nil {
		return err
	}
	before := Errors(b.fs)
	entry := map[string]int{} // the mod's entry by the item's lower-case name
	for i, ch := range b.m.Items {
		it, ok := have[strings.ToLower(ch.Item)]
		if !ok {
			b.errorf(RuleItemsUnknown, fmt.Sprintf("items[%d].item", i), "the game has no stat item %q", ch.Item)
			continue
		}
		entry[strings.ToLower(ch.Item)] = i
		for _, n := range ch.statNames() {
			if !it.stats[n] {
				b.errorf(RuleItemsUnknown, fmt.Sprintf("items[%d].stats.%s", i, n), "%s has no %s in the game: a mod changes "+
					"only the stats an item has", it.name, n)
			}
		}
	}
	if len(b.m.Items) > 0 {
		b.priceTree(have, names, entry)
	}
	if vim > 0 {
		var off []string
		for _, n := range names {
			it := have[n]
			i, named := entry[n]
			if named && b.m.Items[i].Price != nil {
				continue
			}
			if it.price%vim != 0 {
				off = append(off, fmt.Sprintf("%s %d", it.name, it.price))
			}
		}
		if n := len(off); n > 0 {
			if n > 6 {
				off = append(off[:6], "...")
			}
			b.fs = append(b.fs, Finding{Rule: RuleItemsPriceStep, Severity: Warning, Path: "economy.powerLevel.vim",
				Message: fmt.Sprintf("the game's prices of %s are no multiples of the %d vim per power level (%s)",
					plural(n, "stat item"), vim, strings.Join(off, ", "))})
		}
	}
	if len(b.m.Items) == 0 || Errors(b.fs) > before {
		return nil
	}
	b.items = have
	return b.itemVariants(names, entry)
}
