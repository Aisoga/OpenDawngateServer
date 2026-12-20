package modc

import (
	"fmt"
	"strings"

	"dawngate/server/internal/setup/assetdata"
)

// The items block's records: variants of every stat item (Basic, Advanced, Legendary) beside the game's own, the named
// ones with the mod's prices and stats, linked to each other only; a variant of the shop's ItemSet on the mod's Levels
// with them in the game's items' places; and, for the Recommended Items panel and the bots, a variant ItemBuild and
// shaper Noun (PC_*) per shaper, which every variant Noun names as its parentNoun (the panel reads a deployed Noun's
// parent). All of them belong to the mod's own part. No record of the game changes.

// shopItem is one stat item of the copy.
type shopItem struct {
	name  string   // "Basic_Power", as the copy spells it
	price int      // the game's total
	from  []string // what it is built from, lower-case names
	stats map[string]bool
}

// shopItems are the copy's stat items by lower-case name, and their names in the archive's sorted order.
func (g *Game) shopItems() (map[string]shopItem, []string, error) {
	have := map[string]shopItem{}
	var names []string
	for _, asset := range g.assetsOf("Item") {
		o, _, err := g.shipped(asset)
		if err != nil {
			return nil, nil, err
		}
		if text(o, "Category") != "Stat" {
			continue
		}
		it := shopItem{name: stem(asset), price: int(assetdata.Num(mustGet(o, "ItemCost"))), stats: map[string]bool{}}
		for _, e := range objects(mustGet(o, "Attribute")) {
			it.stats[text(e, "id")] = true
		}
		for _, e := range objects(mustGet(o, "UpgradesFrom")) {
			if a := text(e, "asset"); a != "" {
				it.from = append(it.from, strings.ToLower(stem(a)))
			}
		}
		have[strings.ToLower(it.name)] = it
		names = append(names, strings.ToLower(it.name))
	}
	return have, names, nil
}

// objects are a list member's objects.
func objects(v any) []*assetdata.Object {
	list, _ := v.([]any)
	var out []*assetdata.Object
	for _, e := range list {
		if o, ok := e.(*assetdata.Object); ok {
			out = append(out, o)
		}
	}
	return out
}

// priceTree refuses a price tree in which a component costs more than an item built from it: the step would be below
// zero, which the game's Item_GetCost (0x008FCB30) asserts against. prices are the totals the mod leaves or sets.
func (b *builder) priceTree(have map[string]shopItem, names []string, entry map[string]int) {
	total := func(n string) int {
		if i, ok := entry[n]; ok && b.m.Items[i].Price != nil {
			return *b.m.Items[i].Price
		}
		return have[n].price
	}
	for _, n := range names {
		for _, c := range have[n].from {
			if _, ok := have[c]; !ok || total(c) <= total(n) {
				continue
			}
			path := "items"
			for _, e := range []string{c, n} { // the entry that sets one of the two prices, the component's first
				if i, ok := entry[e]; ok && b.m.Items[i].Price != nil {
					path = fmt.Sprintf("items[%d].price", i)
					break
				}
			}
			b.errorf(RuleItemsPriceTree, path, "%s costs %d vim in all and %s, which is built from it, %d: an item can't cost "+
				"less than its component", have[c].name, total(c), have[n].name, total(n))
		}
	}
}

// variantItem is a stat item's variant ("Basic_Power.Item" -> "Basic_Power_mod_<id>.Item", the copy's spelling), or the
// asset itself when it is no stat item (a consumable, a battle spell).
func (b *builder) variantItem(asset string) string {
	it, ok := b.items[strings.ToLower(stem(asset))]
	if !ok {
		return asset
	}
	return VariantName(it.name, b.m.ID) + ".Item"
}

// swapItems replaces the stat items of a list of item references ({"asset": "Basic_Power.Item"}) by their variants, each
// in its place.
func (b *builder) swapItems(o *assetdata.Object, member string) {
	for _, e := range objects(mustGet(o, member)) {
		if a := text(e, "asset"); a != "" {
			e.Set("asset", b.variantItem(a))
		}
	}
}

// addVariant writes a shipped asset's variant into the mod's own part; change edits a copy of the record. It returns the
// variant's asset name.
func (b *builder) addVariant(base string, change func(o *assetdata.Object) error) (string, error) {
	base = b.g.assetName(base)
	o, like, err := b.g.shipped(base)
	if err != nil {
		return "", err
	}
	o = assetdata.CloneObject(o)
	if err := change(o); err != nil {
		return "", err
	}
	name := VariantName(stem(base), b.m.ID) + "." + classOf(base)
	data, err := b.g.write(name, o, like)
	if err != nil {
		return "", err
	}
	src, tags := b.g.source(nil, base)
	b.core.add(name, data, ownSource(src, name), tags)
	return name, nil
}

// itemVariants writes the variant of every stat item: the game's record with its links on the variants, and the price
// and stats of the mod's entry.
func (b *builder) itemVariants(names []string, entry map[string]int) error {
	t, ta := b.g.ts.Type("Item"), b.g.ts.Type("ItemAttribute")
	for _, n := range names {
		_, err := b.addVariant(b.items[n].name+".Item", func(o *assetdata.Object) error {
			for _, k := range []string{"UpgradesFrom", "UpgradesInto", "AssociatedUniqueItem"} {
				b.swapItems(o, k)
			}
			i, ok := entry[n]
			if !ok {
				return nil
			}
			ch := b.m.Items[i]
			if ch.Price != nil {
				if err := assetdata.SetNum(t, o, "ItemCost", float64(*ch.Price)); err != nil {
					return fault(RuleBuildFailed, err)
				}
			}
			for _, a := range objects(mustGet(o, "Attribute")) {
				if v, ok := ch.Stats[text(a, "id")]; ok {
					if err := assetdata.SetNum(ta, a, "value", v); err != nil {
						return fault(RuleBuildFailed, err)
					}
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		b.counts.StatItems++
	}
	return nil
}

// once is a variant made at its first use: the same base gives the same variant.
func (b *builder) once(base string, count *int, change func(o *assetdata.Object) error) (string, error) {
	k := strings.ToLower(base)
	if v, ok := b.made[k]; ok {
		return v, nil
	}
	v, err := b.addVariant(base, change)
	if err != nil {
		return "", err
	}
	b.made[k] = v
	*count++
	return v, nil
}

// itemSet is the variant of a Level's activeItems: the same entries in the same order, the stat items' variants in their
// places, then the permanent stats' six (permanent.go). The order is the shop's and, for the battle spells, the spell
// panels': an entry stays where it was. (The client's panels hold at most 128 entries, kMaxNumShopItems; the game's set
// has 106.)
func (b *builder) itemSet(base string) (string, error) {
	return b.once(base, &b.counts.ItemSets, func(o *assetdata.Object) error {
		b.swapItems(o, "Item")
		return b.permanentSet(o)
	})
}

// recommended points a Noun's recommendedItems at variant builds (an ItemBuild with the stat items' variants).
func (b *builder) recommended(noun *assetdata.Object) error {
	for _, e := range objects(mustGet(noun, "recommendedItems")) {
		base := text(e, "build")
		if base == "" {
			continue
		}
		v, err := b.once(base, &b.counts.ItemBuilds, func(o *assetdata.Object) error {
			for _, c := range objects(mustGet(o, "category")) {
				b.swapItems(c, "item")
			}
			return nil
		})
		if err != nil {
			return err
		}
		e.Set("build", v)
	}
	return nil
}

// itemNoun makes a deployed Noun's variant recommend the variants: its shaper Noun (parentNoun) is a variant too, and
// builds it names itself are variants.
func (b *builder) itemNoun(noun *assetdata.Object) error {
	if err := b.recommended(noun); err != nil {
		return err
	}
	parent := text(noun, "parentNoun")
	if parent == "" {
		return nil
	}
	v, err := b.once(parent, &b.counts.ShaperNouns, b.recommended)
	if err != nil {
		return err
	}
	noun.Set("parentNoun", v)
	return nil
}
