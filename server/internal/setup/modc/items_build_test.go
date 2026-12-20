package modc

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/modc/modctest"
)

// refs are the asset names of a list of item references, in its order.
func refs(o *assetdata.Object, member string) []string {
	out := []string{}
	for _, e := range objects(mustGet(o, member)) {
		out = append(out, text(e, "asset"))
	}
	return out
}

// statOf is an item record's value of a stat (-1: it has none).
func statOf(o *assetdata.Object, id string) float64 {
	for _, a := range objects(mustGet(o, "Attribute")) {
		if text(a, "id") == id {
			return f32(a, "value")
		}
	}
	return -1
}

const itemsMod = `{"format":1,"id":"tm_shop","title":"Test Shop","interface":2,"items":[
	{"item":"Basic_Test","price":450,"stats":{"Power":7}},{"item":"Advanced_Test","stats":{"Haste":9}}]}`

// TestItemsMadeUp: an items block alone on the made-up copy: every stat item's variant, the links among them, the prices
// and stats (what the mod doesn't name stays), the ItemSet in its order, the variant Level, Alpha's build, both shaper
// Nouns and the deployed Nouns' parentNoun; the Level's tunings and the Nouns' classes stay the game's.
func TestItemsMadeUp(t *testing.T) {
	m := tempMod(t, "tm_shop", itemsMod)
	b := build(t, m, madeUpGame(t), Options{})
	if len(b.Findings) != 0 {
		t.Errorf("findings %v", b.Findings)
	}
	c := b.Counts
	if c.StatItems != 4 || c.ItemSets != 1 || c.ItemBuilds != 1 || c.ShaperNouns != 2 || c.Nouns != 3 || c.Ghosts != 2 ||
		c.Items != 3 || c.Levels != 1 || c.Tunings != 0 || c.PlayerClasses != 0 || c.ClassAttributes != 0 {
		t.Errorf("counts %+v", c)
	}
	v := func(n string) string { return n + "_mod_tm_shop.Item" }
	for _, w := range []struct {
		name         string
		price        float64
		power, haste float64
		from, into   []string
	}{
		{"Basic_Test", 450, 7, 2, []string{}, []string{v("Advanced_Test")}},
		{"Basic_Other", modctest.BasicPrice, 6, 2, []string{}, []string{v("Advanced_Test")}},
		{"Advanced_Test", modctest.AdvancedPrice, 15, 9, []string{v("Basic_Test"), v("Basic_Other")}, []string{v("Legendary_Test")}},
		{"Legendary_Test", modctest.LegendaryPrice, 40, 2, []string{v("Advanced_Test")}, []string{}},
	} {
		o := record(t, b, v(w.name))
		if f32(o, "ItemCost") != w.price || statOf(o, "Power") != w.power || statOf(o, "Haste") != w.haste {
			t.Errorf("%s: price %v, Power %v, Haste %v", w.name, f32(o, "ItemCost"), statOf(o, "Power"), statOf(o, "Haste"))
		}
		if from, into := refs(o, "UpgradesFrom"), refs(o, "UpgradesInto"); !reflect.DeepEqual(from, w.from) ||
			!reflect.DeepEqual(into, w.into) {
			t.Errorf("%s: from %v, into %v", w.name, from, into)
		}
	}
	lv := record(t, b, "SM_Map_v5_mod_tm_shop.Level")
	if text(lv, "activeItems") != "Made_Up_mod_tm_shop.ItemSet" || text(lv, "levelUpTuning") != "Tuning.LevelUpTuning" {
		t.Errorf("the Level names %s and %s", text(lv, "activeItems"), text(lv, "levelUpTuning"))
	}
	if got, want := refs(record(t, b, "Made_Up_mod_tm_shop.ItemSet"), "Item"), []string{"Spell_Test.Item",
		"Consumable_Test.Item", v("Basic_Test"), v("Legendary_Test"), v("Advanced_Test"), v("Basic_Other")}; !reflect.DeepEqual(got, want) {
		t.Errorf("the set holds %v, want %v", got, want)
	}
	cats := objects(mustGet(record(t, b, "RecommendedItemBuild_Alpha_mod_tm_shop.ItemBuild"), "category"))
	if len(cats) != 2 || !reflect.DeepEqual(refs(cats[0], "item"), []string{v("Basic_Test"), "Consumable_Test.Item"}) ||
		!reflect.DeepEqual(refs(cats[1], "item"), []string{v("Legendary_Test")}) {
		t.Errorf("Alpha's build %v", cats)
	}
	if r := objects(mustGet(record(t, b, "PC_Alpha_mod_tm_shop.Noun"), "recommendedItems")); len(r) != 1 ||
		text(r[0], "build") != "RecommendedItemBuild_Alpha_mod_tm_shop.ItemBuild" {
		t.Errorf("PC_Alpha's variant recommends %v", r)
	}
	for n, parent := range map[string]string{"alpha": "PC_Alpha", "alpha_nine": "PC_Alpha", "doll": "PC_Doll"} {
		o := record(t, b, n+"_mod_tm_shop.Noun")
		if text(o, "parentNoun") != parent+"_mod_tm_shop.Noun" || text(o, "playerClassData") != parent+".PlayerClass" {
			t.Errorf("%s: parentNoun %s, playerClassData %s", n, text(o, "parentNoun"), text(o, "playerClassData"))
		}
	}
	// the host deploys the manifest's Nouns: the shaper Nouns are none of them
	for _, n := range b.Nouns {
		if strings.HasPrefix(n.Base, "PC_") {
			t.Errorf("the manifest lists the shaper Noun %s", n.Base)
		}
	}
	if again := build(t, m, madeUpGame(t), Options{}); again.Version != b.Version {
		t.Errorf("versions %s and %s", b.Version, again.Version)
	}
}

// TestItemsFolderMapsAndSkins: the server's folder maps and package skins get the mod's shop too, and the mod's version is
// the same with or without them (a client may hold other ones than the host).
func TestItemsFolderMapsAndSkins(t *testing.T) {
	m := tempMod(t, "tm_shop", itemsMod)
	plain := build(t, m, madeUpGame(t), Options{})
	g := madeUpGame(t)
	g.Maps = []FolderMap{madeUpFolderMap(t, g)}
	g.Skins = madeUpSkins(t, g)
	b := build(t, m, g, Options{})
	if b.Version != plain.Version || b.Counts.ItemSets != 1 || b.Counts.ShaperNouns != 2 || b.Counts.ItemBuilds != 1 {
		t.Errorf("version %s, without them %s; %+v", b.Version, plain.Version, b.Counts)
	}
	if o := record(t, b, "CM_Made_mod_tm_shop.Level"); text(o, "activeItems") != "Made_Up_mod_tm_shop.ItemSet" {
		t.Errorf("the folder map's variant names the set %s", text(o, "activeItems"))
	}
	if o := record(t, b, "alpha_tm_mod_tm_shop.Noun"); text(o, "parentNoun") != "PC_Alpha_mod_tm_shop.Noun" {
		t.Errorf("the package skin's parentNoun %s", text(o, "parentNoun"))
	}
}

// TestItemsPriceTree: a component that costs more than an item built from it is an error at the entry that sets the price,
// with both items and prices; equal prices pass, and so does raising both.
func TestItemsPriceTree(t *testing.T) {
	g := madeUpGame(t)
	for _, c := range []struct{ items, path, message string }{
		{`{"item":"Basic_Test","price":901}`, "items[0].price", "Basic_Test costs 901 vim in all and Advanced_Test, which is " +
			"built from it, 900: an item can't cost less than its component"},
		{`{"item":"Basic_Test","stats":{"Power":7}},{"item":"Legendary_Test","price":899}`, "items[1].price",
			"Advanced_Test costs 900 vim in all and Legendary_Test, which is built from it, 899: an item can't cost less than " +
				"its component"},
		{`{"item":"Basic_Test","price":900}`, "", ""},
		{`{"item":"Basic_Test","price":1000},{"item":"Advanced_Test","price":1200}`, "", ""},
	} {
		m := tempMod(t, "tm_shop", fmt.Sprintf(`{"format":1,"id":"tm_shop","title":"Test Shop","interface":2,"items":[%s]}`, c.items))
		b, err := Build(m, g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if c.path == "" {
			if len(b.Findings) != 0 || b.Version == "" {
				t.Errorf("%s: %v", c.items, b.Findings)
			}
			continue
		}
		if len(b.Findings) != 1 || b.Findings[0].Rule != RuleItemsPriceTree || b.Findings[0].Severity != Error ||
			b.Findings[0].Path != c.path || b.Findings[0].Message != c.message || b.Version != "" {
			t.Errorf("%s: %v", c.items, b.Findings)
		}
	}
}

// TestRealItems is UC3's A1: the fixture with an items block and no shapers edits on the untouched build: variants of all
// 88 stat items linked only to each other, the named ones with the mod's numbers and everything else the game's, the
// ItemSet's other entries the game's in their places, no game stat item in any shaper's build, a variant parentNoun in
// every deployed Noun's variant, no record of the game written; the same build twice. Skipped without the game.
func TestRealItems(t *testing.T) {
	g := realGame(t)
	m := checkGood(t, "interface2/tm_economy")
	b := build(t, m, g, Options{})
	const suffix = "_mod_tm_economy"
	have, names, err := g.shopItems()
	if err != nil {
		t.Fatal(err)
	}
	stat := func(asset string) bool { _, ok := have[strings.ToLower(stem(asset))]; return ok }
	variant := func(asset string) string { return stem(asset) + suffix + "." + classOf(asset) }
	c := b.Counts
	t.Logf("tm_economy on the build: %+v, version %s", c, b.Version)
	if len(names) != 88 || c.StatItems != 88 || c.ItemSets != 1 || c.ItemBuilds != 35 || c.ShaperNouns != len(g.shapers) ||
		c.Levels != 2 || c.Tunings != 0 || c.PlayerClasses != 0 || c.ClassAttributes != 0 || c.Nouns != 96 || c.Ghosts != 96 {
		t.Errorf("counts %+v for %d shapers", c, len(g.shapers))
	}
	changes := map[string]ItemChange{}
	for _, ch := range m.Items {
		changes[strings.ToLower(ch.Item)] = ch
	}
	for _, n := range names {
		base, _, err := g.shipped(have[n].name + ".Item")
		if err != nil {
			t.Fatal(err)
		}
		v := record(t, b, have[n].name+suffix+".Item")
		want := assetdata.CloneObject(base)
		for _, k := range []string{"UpgradesFrom", "UpgradesInto"} {
			for _, e := range objects(mustGet(want, k)) {
				if !stat(text(e, "asset")) {
					t.Errorf("%s: %s names %s, no stat item", n, k, text(e, "asset"))
				}
				e.Set("asset", variant(text(e, "asset")))
			}
		}
		ch := changes[n]
		if ch.Price != nil {
			want.Set("ItemCost", uint64(*ch.Price))
		}
		for _, a := range objects(mustGet(want, "Attribute")) {
			if x, ok := ch.Stats[text(a, "id")]; ok {
				a.Set("value", float32(x))
			}
		}
		if got, w := string(assetdata.AppendJSON(nil, v)), string(assetdata.AppendJSON(nil, want)); got != w {
			t.Errorf("%s:\n%s\nwant\n%s", n, got, w)
		}
	}
	setBase, _, err := g.shipped("ActiveItems_SM_Map_V5.ItemSet")
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range b.Levels {
		if got := text(record(t, b, l.Variant+".Level"), "activeItems"); got != "ActiveItems_SM_Map_V5"+suffix+".ItemSet" {
			t.Errorf("%s: activeItems %s", l.Variant, got)
		}
	}
	base, got := refs(setBase, "Item"), refs(record(t, b, "ActiveItems_SM_Map_V5"+suffix+".ItemSet"), "Item")
	if len(base) != 106 || len(got) != len(base) {
		t.Fatalf("%d entries, the game's set has %d", len(got), len(base))
	}
	for i, a := range base {
		if w := a; stat(a) && got[i] != variant(a) || !stat(a) && got[i] != w {
			t.Errorf("entry %d is %s, the game's %s", i, got[i], a)
		}
	}
	withBuild := 0
	for _, s := range g.shapers {
		for _, n := range s.Nouns {
			bo, _, err := g.shipped(n)
			if err != nil {
				t.Fatal(err)
			}
			parent := text(record(t, b, variant(n)), "parentNoun")
			if !strings.EqualFold(parent, variant(text(bo, "parentNoun"))) {
				t.Errorf("%s: parentNoun %s", n, parent)
			}
			for _, r := range objects(mustGet(record(t, b, variant(n)), "recommendedItems")) { // a deployed Noun with builds of its own
				if !strings.HasSuffix(stem(text(r, "build")), suffix) {
					t.Errorf("%s recommends %s", n, text(r, "build"))
				}
			}
			if !strings.EqualFold(n, s.Nouns[0]) {
				continue
			}
			for _, r := range objects(mustGet(record(t, b, parent), "recommendedItems")) {
				withBuild++
				for _, cat := range objects(mustGet(record(t, b, text(r, "build")), "category")) {
					for _, a := range refs(cat, "item") {
						if stat(a) {
							t.Errorf("%s: %s holds the game's %s", s.Name, text(r, "build"), a)
						}
					}
				}
			}
		}
	}
	if withBuild != 35 { // build 854's Weaver and WeaponMaster have no recommended build
		t.Errorf("%d shapers with a recommended build, want 35", withBuild)
	}
	for _, e := range b.Source.Entries {
		if _, ok := g.listing[strings.ToLower(e.Name)]; ok || !strings.Contains(e.Name, suffix) {
			t.Errorf("the build writes the game's entry %s", e.Name)
		}
	}
	if again := build(t, m, realGame(t), Options{}); again.Version != b.Version {
		t.Errorf("a second build gives version %s, the first %s", again.Version, b.Version)
	}
}
