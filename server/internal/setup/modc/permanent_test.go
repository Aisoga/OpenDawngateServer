package modc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/modc/modctest"
)

const permanentSuffix = "_mod_tm_shop"

// basicsCopy is the made-up copy with the six Basic items' records.
func basicsCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := modctest.WriteBasics(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func basicsGame(t *testing.T) *Game {
	t.Helper()
	g, err := OpenCopy(basicsCopy(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	return g
}

func permanentMod(t *testing.T, more string) *Mod {
	return tempMod(t, "tm_shop", `{"format":1,"id":"tm_shop","title":"Test Shop","interface":2,`+
		`"economy":{"permanentStats":{"price":240}}`+more+`}`)
}

// TestHostModTellsBoth: the host's block says apart whether the mod has an items block and whether it sells permanent
// stats, so the host never has to tell from its copy.
func TestHostModTellsBoth(t *testing.T) {
	const item = `,"items":[{"item":"Basic_Power","price":600}]`
	neither := tempMod(t, "tm_shop", `{"format":1,"id":"tm_shop","title":"Test Shop","interface":2,"economy":{"powerLevel":{"vim":600}}}`)
	items := tempMod(t, "tm_shop", `{"format":1,"id":"tm_shop","title":"Test Shop","interface":2`+item+`}`)
	for _, c := range []struct {
		name             string
		mod              *Mod
		items, permanent bool
	}{
		{"neither", neither, false, false},
		{"items", items, true, false},
		{"permanent stats", permanentMod(t, ""), false, true},
		{"both", permanentMod(t, item), true, true},
	} {
		h := c.mod.HostMod()
		if h.Items != c.items || (h.Economy != nil && h.Economy.PermanentStats != nil) != c.permanent {
			t.Errorf("%s: the host's block %+v", c.name, h)
		}
	}
}

func entries() []string {
	var out []string
	for _, n := range PermanentBasics {
		out = append(out, "Basic_"+n+"_permanent"+permanentSuffix+".Item")
	}
	return out
}

// TestPermanentCheck: the member's rules, its warning beside a power level, its line and the host's block.
func TestPermanentCheck(t *testing.T) {
	for _, c := range []struct{ members, rule, severity string }{
		{`"economy": {"permanentStats": {"price": 1}}`, "", ""},
		{`"economy": {"permanentStats": {"price": 20000}}`, "", ""},
		{`"economy": {"permanentStats": {"price": 240}, "powerLevel": {"vim": 120}}`, "", ""},
		{`"economy": {"permanentStats": {"price": 0}}`, RulePermanent, Error},
		{`"economy": {"permanentStats": {"price": 20001}}`, RulePermanent, Error},
		{`"economy": {"permanentStats": {}}`, RulePermanent, Error},
		{`"economy": {"permanentStats": {"price": 240, "limit": 3}}`, RuleJSON, Error},
		{`"economy": {"permanentStats": {"price": 200}, "powerLevel": {"vim": 120}}`, RulePermanent, Warning},
	} {
		r, _ := checkJSON(t, c.members)
		if c.rule == "" {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.members, r.Findings)
			}
			continue
		}
		if len(r.Findings) != 1 || r.Findings[0].Rule != c.rule || r.Findings[0].Severity != c.severity {
			t.Errorf("%s: %v, want one %s", c.members, r.Findings, c.rule)
		}
	}
	_, plain := checkJSON(t, `"economy": {"permanentStats": {"price": 20000}}`)
	if l := DescribeMod(plain); !strings.HasSuffix(l[0], "for the rest of the match.") || len(l[0]) > LineMax {
		t.Errorf("without a power level %q", l)
	}
	r, _ := checkJSON(t, `"interface": 1, "economy": {"permanentStats": {"price": 240}}`)
	if r.OK || r.Findings[0].Rule != RuleNeedsInterface {
		t.Errorf("interface 1: %v", r.Findings)
	}
	m := checkGood(t, "permanent/tm_permanent")
	const line = "Permanent stats: with six Legendary items you can buy a basic item's stats for 240 vim, as often as you " +
		"like; they last for the rest of the match and count for the power level."
	if l := DescribeMod(m); !strings.Contains("\n"+strings.Join(l, "\n")+"\n", "\n"+line+"\n") || len(line) > LineMax {
		t.Errorf("the lines %q", l)
	}
	b, err := json.Marshal(m.HostMod())
	if err != nil {
		t.Fatal(err)
	}
	if want := `"economy":{"powerLevel":{"vim":120},"permanentStats":{"price":240}}`; !strings.Contains(string(b), want) {
		t.Errorf("the host's block %s lacks %s", b, want)
	}
}

// ownStats is a member whose Extra Hunger has two stats of its own, one of them a share, and whose Extra Time has one.
const ownStats = `"stats":{"Hunger":{"LifeDrain":0.05,"Power":6},"Time":{"MovementSpeedPercentIncrease":0.03}}`

func ownStatsMod(t *testing.T, more string) *Mod {
	return tempMod(t, "tm_shop", `{"format":1,"id":"tm_shop","title":"Test Shop","interface":2,`+
		`"economy":{"permanentStats":{"price":240,`+ownStats+`}}`+more+`}`)
}

// TestPermanentOwnStatsCheck: the entries' own stats: the names, the items' stats and ranges, the lines, and nothing of
// them in the host's block.
func TestPermanentOwnStatsCheck(t *testing.T) {
	for _, c := range []struct{ stats, path, text string }{
		{`{"Hunger": {"LifeDrain": 0.4}, "Life": {"Mastery": 1}}`, "", ""},
		{`{}`, "stats", "names no entry"},
		{`{"Hunger": {}}`, "stats.Hunger", "has no stats"},
		{`{"hunger": {"Power": 1}}`, "stats.hunger", "the entries are Life, Resilience, Will, Power, Time, Hunger"},
		{`{"Basic_Hunger": {"Power": 1}}`, "stats.Basic_Hunger", "no entry"},
		{`{"Hunger": {"Lifedrain": 0.1}}`, "stats.Hunger.Lifedrain", "no item has a stat"},
		{`{"Hunger": {"LifeDrain": 0.41}}`, "stats.Hunger.LifeDrain", "above 0 and at most 0.4"},
		{`{"Hunger": {"Power": 0}}`, "stats.Hunger.Power", "above 0"},
	} {
		r, _ := checkJSON(t, `"economy": {"permanentStats": {"price": 240, "stats": `+c.stats+`}}`)
		if c.path == "" {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.stats, r.Findings)
			}
			continue
		}
		if len(r.Findings) != 1 || r.Findings[0].Rule != RulePermanent || r.Findings[0].Severity != Error ||
			r.Findings[0].Path != "economy.permanentStats."+c.path || !strings.Contains(r.Findings[0].Message, c.text) {
			t.Errorf("%s: %v, want one at %s: %s", c.stats, r.Findings, c.path, c.text)
		}
	}
	m, plain := ownStatsMod(t, ""), permanentMod(t, "")
	const line = "Instead of the basic item's stats: Extra Time gives 3% Movement Speed; Extra Hunger gives 6 Power, 5% Lifedrain."
	want := slices.Insert(DescribeMod(plain), 1, line)
	if l := DescribeMod(m); !reflect.DeepEqual(l, want) {
		t.Errorf("the lines %q, want %q", l, want)
	}
	a, _ := json.Marshal(m.HostMod())
	b, _ := json.Marshal(plain.HostMod())
	if !bytes.Equal(a, b) || len(m.Economy.PermanentStats.Stats) != 2 {
		t.Errorf("the host's block %s, want %s; the mod's stats %v", a, b, m.Economy.PermanentStats.Stats)
	}
}

// TestPermanentOwnStats: an entry with its own stats has them alone, whatever its Basic or the items block gives, in the
// shop's order and the shipped items' form; its name, icon, price and description and the other entries stay.
func TestPermanentOwnStats(t *testing.T) {
	const items = `,"items":[{"item":"Basic_Hunger","stats":{"Power":17}},{"item":"Basic_Will","stats":{"Power":18}}]`
	plain, own := build(t, permanentMod(t, items), basicsGame(t), Options{}), build(t, ownStatsMod(t, items), basicsGame(t), Options{})
	if plain.Version == own.Version || plain.Counts.PermanentItems != own.Counts.PermanentItems {
		t.Errorf("versions %s and %s, counts %+v and %+v", plain.Version, own.Version, plain.Counts, own.Counts)
	}
	for i, n := range PermanentBasics {
		was, o := record(t, plain, entries()[i]), record(t, own, entries()[i])
		var got []string
		for _, a := range objects(mustGet(o, "Attribute")) {
			got = append(got, fmt.Sprintf("%s %.4g %s", text(a, "id"), f32(a, "value"), text(a, "uniqueness")))
		}
		switch want := map[string][]string{"Hunger": {"Power 6 None", "LifeDrain 0.05 None"},
			"Time": {"MovementSpeedPercentIncrease 0.03 None"}}[n]; {
		case want != nil:
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s has %q, want %q", n, got, want)
			}
			o = assetdata.CloneObject(o)
			o.Set("Attribute", mustGet(was, "Attribute"))
		}
		if a, b := assetdata.AppendJSON(nil, was), assetdata.AppendJSON(nil, o); !bytes.Equal(a, b) {
			t.Errorf("%s differs beside its stats: %s, was %s", n, b, a)
		}
	}
	if b := record(t, own, "Basic_Hunger"+permanentSuffix+".Item"); statOf(b, "Power") != 17 || statOf(b, "LifeDrain") != -1 {
		t.Errorf("the basic item: %s", assetdata.AppendJSON(nil, b))
	}
}

// TestPermanentMadeUp: the member alone: six items with the Basics' icons and stats, the description for a passive and the
// mod's price, after the shop's entries in their order; a variant Level and set, no other variant; the refusal's line; the
// same build twice.
func TestPermanentMadeUp(t *testing.T) {
	m := permanentMod(t, "")
	b := build(t, m, basicsGame(t), Options{})
	c := b.Counts
	if len(b.Findings) != 0 || c.PermanentItems != 6 || c.ItemSets != 1 || c.Levels != 1 || c.StatItems != 0 || c.Nouns != 0 ||
		c.ShaperNouns != 0 || c.Tunings != 0 {
		t.Errorf("findings %v, counts %+v", b.Findings, c)
	}
	for i, n := range PermanentBasics {
		o := record(t, b, entries()[i])
		passive := objects(mustGet(o, "Passive"))
		if text(o, "Category") != "Consumable" || mustGet(o, "Consumable") != true || mustGet(o, "ConsumeOnFullInventory") != true ||
			mustGet(o, "CheatItem") == true || f32(o, "ItemCost") != 240 || statOf(o, "Power") != float64(i+1) ||
			text(o, "IconSmall") != "UI/made/"+n+".dds" || text(o, "Name") != fmt.Sprintf("HUD!0x5e70c13%d", i+1) ||
			len(passive) != 1 || text(passive[0], "PassiveModifier") != "modifier_Permanent_Text"+permanentSuffix ||
			len(refs(o, "UpgradesFrom"))+len(refs(o, "UpgradesInto")) != 0 {
			t.Errorf("%s: %s", n, assetdata.AppendJSON(nil, o))
		}
	}
	lv := record(t, b, "SM_Map_v5"+permanentSuffix+".Level")
	if got := text(lv, "activeItems"); got != "Made_Up"+permanentSuffix+".ItemSet" {
		t.Errorf("the Level names %s", got)
	}
	want := append([]string{"Spell_Test.Item", "Consumable_Test.Item", "Basic_Test.Item", "Legendary_Test.Item",
		"Advanced_Test.Item", "Basic_Other.Item"}, entries()...)
	if got := refs(record(t, b, "Made_Up"+permanentSuffix+".ItemSet"), "Item"); !reflect.DeepEqual(got, want) {
		t.Errorf("the set holds %v", got)
	}
	for i, n := range []string{"NeedsLegendaries", "NotEnoughVim", "NotAtShop"} {
		o := record(t, b, "Item_"+n+permanentSuffix+".ClientFeedbackDef")
		if text(o, "textLocaleKey") != fmt.Sprintf("LabsAlerts!0x%08x", 0x5e70e004+i) ||
			localepatch.LabsAlertsLines[uint32(0x5e70e004+i)] == "" {
			t.Errorf("the refusal's line %s", assetdata.AppendJSON(nil, o))
		}
	}
	if again := build(t, m, basicsGame(t), Options{}); again.Version != b.Version {
		t.Errorf("versions %s and %s", b.Version, again.Version)
	}
	dear := tempMod(t, "tm_shop", strings.Replace(`{"format":1,"id":"tm_shop","title":"Test Shop","interface":2,`+
		`"economy":{"permanentStats":{"price":240}}}`, "240", "250", 1))
	if other := build(t, dear, basicsGame(t), Options{}); other.Version == b.Version {
		t.Error("another price, the same version")
	}
}

// TestPermanentWithItems: beside an items block an entry has the mod's stats of its Basic and the member's price, and the
// shop sells the variants too.
func TestPermanentWithItems(t *testing.T) {
	b := build(t, permanentMod(t, `,"items":[{"item":"Basic_Will","price":500,"stats":{"Power":17}}]`), basicsGame(t), Options{})
	will := record(t, b, "Basic_Will_permanent"+permanentSuffix+".Item")
	if statOf(will, "Power") != 17 || f32(will, "ItemCost") != 240 {
		t.Errorf("Will's entry: Power %v, price %v", statOf(will, "Power"), f32(will, "ItemCost"))
	}
	if life := record(t, b, "Basic_Life_permanent"+permanentSuffix+".Item"); statOf(life, "Power") != 1 {
		t.Errorf("Life's entry: Power %v", statOf(life, "Power"))
	}
	got := refs(record(t, b, "Made_Up"+permanentSuffix+".ItemSet"), "Item")
	if len(got) != 12 || got[2] != "Basic_Test"+permanentSuffix+".Item" || !reflect.DeepEqual(got[6:], entries()) {
		t.Errorf("the set holds %v", got)
	}
}

// TestPermanentFolderMap: a folder map's variant sells the entries too; the mod's version is the same without the map.
func TestPermanentFolderMap(t *testing.T) {
	m := permanentMod(t, "")
	plain := build(t, m, basicsGame(t), Options{})
	g := basicsGame(t)
	g.Maps = []FolderMap{madeUpFolderMap(t, g)}
	b := build(t, m, g, Options{})
	if o := record(t, b, "CM_Made"+permanentSuffix+".Level"); b.Version != plain.Version ||
		text(o, "activeItems") != "Made_Up"+permanentSuffix+".ItemSet" {
		t.Errorf("version %s, without the map %s; the map's set %s", b.Version, plain.Version, text(o, "activeItems"))
	}
}

// TestPermanentScripts: the mod's one extra file: five scripts under their names' keys, each of which loads and registers
// under its name; a mod without the member has none.
func TestPermanentScripts(t *testing.T) {
	b := build(t, permanentMod(t, ""), basicsGame(t), Options{})
	if len(b.Extra) != 1 || b.Extra[0].Rel != "game/Data/DG_Mod_tm_shop-permanent.package" {
		t.Fatalf("extra files %v", b.Extra)
	}
	p, err := dbpf.Parse(b.Extra[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	names := PermanentScripts("tm_shop")
	if len(names) != 5 || len(p.Entries) != 5 {
		t.Fatalf("%d names, %d entries", len(names), len(p.Entries))
	}
	for i, n := range names {
		src, err := p.Read(p.Entries[i])
		if err != nil {
			t.Fatal(err)
		}
		if p.Entries[i].Instance != uint64(content.AssetID(n)) || bytes.Contains(src, []byte("@")) {
			t.Errorf("%s: instance %X, source\n%s", n, p.Entries[i].Instance, src)
		}
		s, err := luac.Load(src)
		if err != nil {
			t.Errorf("%s: %v", n, err)
		} else if s.Name != n {
			t.Errorf("%s registers %q", n, s.Name)
		}
	}
	if names[2] != "modifier_Permanent_LifeResilience"+permanentSuffix {
		t.Errorf("the names %v", names)
	}
	if b := build(t, checkGood(t, "tm_rules"), basicsGame(t), Options{}); len(b.Extra) != 0 || b.Counts.PermanentItems != 0 {
		t.Errorf("a mod without the member: %v %+v", b.Extra, b.Counts)
	}
}

// TestPermanentBuildMod: the whole build needs the copy's scripts and refuses a name one of them has; the set's build
// refuses nothing of a second mod with the member.
func TestPermanentBuildMod(t *testing.T) {
	dir := basicsCopy(t)
	g, err := OpenCopy(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	gs, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := permanentMod(t, "")
	if !NeedsScripts(m) || NeedsScripts(checkGood(t, "tm_rules")) {
		t.Error("NeedsScripts")
	}
	if _, _, err := BuildMod(m, g, nil); err == nil {
		t.Error("built without the game's scripts")
	}
	b, _, err := BuildMod(m, g, gs)
	if err != nil || Errors(b.Findings) != 0 || b.Version != build(t, m, g, Options{}).Version {
		t.Fatalf("%v %v", err, b)
	}
	other := tempMod(t, "tm_other", `{"format":1,"id":"tm_other","title":"Other","interface":2,"economy":{"permanentStats":{"price":9}}}`)
	if built, left, err := BuildModSet([]Package{{Mod: other}, {Mod: m}}, g, gs); err != nil || len(built) != 2 {
		t.Errorf("two mods: %v %+v", err, left)
	}
	gs.gameKeys[[3]uint64{ScriptType, permanentGroup, uint64(ScriptKey("modifier_Permanent_TimeHunger" + permanentSuffix))}] = "Other.package"
	b, _, err = BuildMod(m, g, gs)
	if err != nil || len(b.Findings) != 1 || b.Findings[0].Rule != RuleBuildScriptKey || b.Version != "" {
		t.Errorf("a key the game holds: %v %v", err, b.Findings)
	}
	// a script of the game with one of the five names, or with the key of one, in any folder
	for _, n := range PermanentScripts(m.ID) {
		for _, named := range []bool{true, false} {
			gs, err := OpenGameScripts(dir)
			if err != nil {
				t.Fatal(err)
			}
			if named {
				gs.lower[strings.ToLower(n)] = strings.ToUpper(n)
			} else {
				gs.scripts["ability_Other"] = &script{name: "ability_Other", group: permanentGroup + 1,
					instance: 0x1234567800000000 | uint64(ScriptKey(n))}
			}
			b, _, err := BuildMod(m, g, gs)
			if err != nil || len(b.Findings) != 1 || b.Findings[0].Rule != RuleBuildScriptKey || b.Version != "" {
				t.Errorf("%s, named %v, in another folder: %v %v", n, named, err, b.Findings)
			}
		}
	}
}

// TestPermanentRefusals: a copy without the Basic items and a shop without room are the mod's findings, no build.
func TestPermanentRefusals(t *testing.T) {
	b, err := Build(permanentMod(t, ""), madeUpGame(t), Options{})
	if err != nil || len(b.Findings) != 1 || b.Findings[0].Rule != RuleBuildFailed || b.Version != "" {
		t.Errorf("no Basic items: %v %v", err, b.Findings)
	}
	set := assetdata.NewObject()
	var list []any
	for i := 0; i < maxSetItems-5; i++ {
		list = append(list, assetdata.NewObject())
	}
	set.Set("Item", list)
	if f, ok := asFault((&builder{permanent: entries()}).permanentSet(set)); !ok || f.rule != RuleBuildLimit {
		t.Errorf("a full shop: %v", f)
	}
}

// TestRealPermanent: the fixture on the untouched build: the six entries after the game's 106, each the game's Basic with
// its icon and stats (Will's the mod's) at the mod's price; no game record written. Skipped without the game.
func TestRealPermanent(t *testing.T) {
	g := realGame(t)
	b := build(t, checkGood(t, "permanent/tm_permanent"), g, Options{})
	if b.Counts.PermanentItems != 6 || b.Counts.StatItems != 88 || b.Counts.Levels != 2 {
		t.Errorf("counts %+v", b.Counts)
	}
	for _, n := range PermanentBasics {
		base, _, err := g.shipped("Basic_" + n + ".Item")
		if err != nil {
			t.Fatal(err)
		}
		o := record(t, b, "Basic_"+n+"_permanent_mod_tm_permanent.Item")
		if f32(o, "ItemCost") != 240 || text(o, "IconSmall") != text(base, "IconSmall") || text(o, "IconSmall") == "" {
			t.Errorf("%s: %s", n, assetdata.AppendJSON(nil, o))
		}
		for _, a := range objects(mustGet(base, "Attribute")) {
			want := f32(a, "value")
			if n == "Will" && text(a, "id") == "MagicalDamageReduction" {
				want = 23
			}
			if got := statOf(o, text(a, "id")); got != want {
				t.Errorf("%s: %s %v, want %v", n, text(a, "id"), got, want)
			}
		}
	}
	got := refs(record(t, b, "ActiveItems_SM_Map_V5_mod_tm_permanent.ItemSet"), "Item")
	if len(got) != 112 || got[106] != "Basic_Life_permanent_mod_tm_permanent.Item" {
		t.Errorf("%d entries, the last %v", len(got), got[len(got)-6:])
	}
	for _, e := range b.Source.Entries {
		if !strings.Contains(e.Name, "_mod_tm_permanent") {
			t.Errorf("the build writes the game's entry %s", e.Name)
		}
	}
}

// TestRealEconomyVersionKept: a mod without the member keeps the version the compiler before it gave (beside
// TestRealUnchangedVersions' fixtures). Skipped without the game.
func TestRealEconomyVersionKept(t *testing.T) {
	const want = "eca3b980e984024a656948ff5f2e5ac6b54f8ac836cab7fc7056593cef01a632"
	if b := build(t, checkGood(t, "interface2/tm_economy"), realGame(t), Options{}); b.Version != want {
		t.Errorf("tm_economy: version %s, want %s", b.Version, want)
	}
}
