package modc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"dawngate/server/internal/setup/assetdata"
)

// checkJSON checks a mod made of these members (id tm_x, interface 2 unless given).
func checkJSON(t *testing.T, members string) (*Report, *Mod) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tm_x")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(members, `"interface"`) {
		members = `"interface": 2, ` + members
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"format": 1, "id": "tm_x", "title": "X", `+members+`}`),
		0o644); err != nil {
		t.Fatal(err)
	}
	return Check(dir)
}

const (
	goodTakedown = `"base": 240, "perLevelAbove": 12, "perLevelBelow": 6, "min": 90, "max": 480, "shutdown": 9`
	withPower    = `"powerLevel": {"vim": 150}, `
)

// TestEconomyChecks: each range's ends pass and the values beyond them fail with their rule and place; a member missing
// from deathTimer, baseSpeed, powerLevel or takedownVim is named; an unknown member and a wrong type are mod.json's.
func TestEconomyChecks(t *testing.T) {
	for _, c := range []struct{ economy, rule, path string }{
		{`"xp": {"majorCamps": 0, "otherCamps": 10}`, "", ""},
		{`"xp": {"takedowns": 1}`, "", ""},
		{`"xp": {}`, RuleEconomyEmpty, "economy.xp"},
		{``, RuleEconomyEmpty, "economy"},
		{`"xp": {"majorCamps": -0.1}`, RuleEconomyXP, "economy.xp.majorCamps"},
		{`"xp": {"otherCamps": 10.1}`, RuleEconomyXP, "economy.xp.otherCamps"},
		{`"xp": {"camps": 1}`, RuleJSON, FileName},
		{`"recovery": {}`, RuleJSON, FileName},
		{`"deathTimer": {"shorterBy": 1, "until": 0, "gone": 90}`, "", ""},
		{`"deathTimer": {"shorterBy": 120, "until": 7.5, "gone": 7.5}`, "", ""},
		{`"deathTimer": {"shorterBy": 0.5, "until": 4, "gone": 15}`, RuleEconomyDeath, "economy.deathTimer.shorterBy"},
		{`"deathTimer": {"shorterBy": 121, "until": 4, "gone": 15}`, RuleEconomyDeath, "economy.deathTimer.shorterBy"},
		{`"deathTimer": {"shorterBy": 6, "until": -1, "gone": 15}`, RuleEconomyDeath, "economy.deathTimer.until"},
		{`"deathTimer": {"shorterBy": 6, "until": 4, "gone": 91}`, RuleEconomyDeath, "economy.deathTimer.gone"},
		{`"deathTimer": {"shorterBy": 6, "until": 4, "gone": 3.9}`, RuleEconomyDeath, "economy.deathTimer.gone"},
		{`"deathTimer": {"shorterBy": 6, "until": 4}`, RuleEconomyDeath, "economy.deathTimer.gone"},
		{`"deathTimer": {"shorterBy": 6, "gone": 4}`, RuleEconomyDeath, "economy.deathTimer.until"},
		{`"deathTimer": {"until": 4, "gone": 15}`, RuleEconomyDeath, "economy.deathTimer.shorterBy"},
		{`"baseSpeed": {"bonus": 0.01, "fade": 0, "guardian": 0}`, "", ""},
		{`"baseSpeed": {"bonus": 2, "fade": 60, "guardian": 60}`, "", ""},
		{`"baseSpeed": {"bonus": 0, "fade": 5, "guardian": 3}`, RuleEconomySpeed, "economy.baseSpeed.bonus"},
		{`"baseSpeed": {"bonus": 2.5, "fade": 5, "guardian": 3}`, RuleEconomySpeed, "economy.baseSpeed.bonus"},
		{`"baseSpeed": {"bonus": 1, "fade": 61, "guardian": 3}`, RuleEconomySpeed, "economy.baseSpeed.fade"},
		{`"baseSpeed": {"bonus": 1, "fade": 5, "guardian": -1}`, RuleEconomySpeed, "economy.baseSpeed.guardian"},
		{`"baseSpeed": {"fade": 5, "guardian": 3}`, RuleEconomySpeed, "economy.baseSpeed.bonus"},
		{`"baseSpeed": {"bonus": 1, "guardian": 3}`, RuleEconomySpeed, "economy.baseSpeed.fade"},
		{`"baseSpeed": {"bonus": 1, "fade": 5}`, RuleEconomySpeed, "economy.baseSpeed.guardian"},
		{`"powerLevel": {"vim": 50}`, "", ""},
		{`"powerLevel": {"vim": 5000}`, "", ""},
		{`"powerLevel": {"vim": 49}`, RuleEconomyPower, "economy.powerLevel.vim"},
		{`"powerLevel": {"vim": 5001}`, RuleEconomyPower, "economy.powerLevel.vim"},
		{`"powerLevel": {}`, RuleEconomyPower, "economy.powerLevel.vim"},
		{`"powerLevel": {"vim": 150.5}`, RuleJSON, FileName},
		{withPower + `"takedownVim": {` + goodTakedown + `}`, "", ""},
		{`"takedownVim": {` + goodTakedown + `}`, RuleEconomyVim, "economy.takedownVim"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, "240", "5001", 1) + `}`, RuleEconomyVim, "economy.takedownVim.base"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, "12", "501", 1) + `}`, RuleEconomyVim, "economy.takedownVim.perLevelAbove"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, "6,", "-1,", 1) + `}`, RuleEconomyVim, "economy.takedownVim.perLevelBelow"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, "90", "481", 1) + `}`, RuleEconomyVim, "economy.takedownVim.min"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, "480", "5001", 1) + `}`, RuleEconomyVim, "economy.takedownVim.max"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, `"shutdown": 9`, `"shutdown": 0`, 1) + `}`, RuleEconomyVim, "economy.takedownVim.shutdown"},
		{withPower + `"takedownVim": {` + strings.Replace(goodTakedown, `, "shutdown": 9`, ``, 1) + `}`, RuleEconomyVim, "economy.takedownVim.shutdown"},
	} {
		r, _ := checkJSON(t, `"economy": {`+c.economy+`}`)
		if c.rule == "" {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.economy, r.Findings)
			}
			continue
		}
		if len(r.Findings) != 1 || r.Findings[0].Rule != c.rule || r.Findings[0].Path != c.path || r.OK {
			t.Errorf("%s: %v, want one %s at %s", c.economy, r.Findings, c.rule, c.path)
		}
	}
}

// TestItemsChecks: the block's refusals, and its warning beside a power level.
func TestItemsChecks(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat(`{"item": "Basic_A", "price": 1}, `, MaxItems+1), ", ")
	for _, c := range []struct{ items, rule, path, severity string }{
		{`{"item": "Basic_Power", "price": 1}, {"item": "Legendary_Fate", "stats": {"Haste": 200, "LifeDrain": 0.4}}`, "", "", ""},
		{``, RuleItemsItem, "items", Error},
		{`{"item": "Basic_Power"}`, RuleItemsItem, "items[0]", Error},
		{`{"item": "Basic_Power", "stats": {}}`, RuleItemsItem, "items[0]", Error},
		{`{"item": "Spell_Blink", "price": 5}`, RuleItemsItem, "items[0].item", Error},
		{`{"item": "Power", "price": 5}`, RuleItemsItem, "items[0].item", Error},
		{`{"item": "Basic_Power.Item", "price": 5}`, RuleItemsItem, "items[0].item", Error},
		{`{"item": "Basic_Power", "price": 20001}`, RuleItemsPrice, "items[0].price", Error},
		{`{"item": "Basic_Power", "stats": {"Power": 0}}`, RuleItemsStats, "items[0].stats.Power", Error},
		{`{"item": "Basic_Power", "stats": {"Power": 361}}`, RuleItemsStats, "items[0].stats.Power", Error},
		{`{"item": "Basic_Power", "stats": {"power": 12}}`, RuleItemsStats, "items[0].stats.power", Error},
		{`{"item": "Basic_Power", "price": 5}, {"item": "basic_power", "price": 5}`, RuleItemsItem, "items[1].item", Error},
		{`{"item": "Basic_Power", "price": 5}, {"item": "Basic_POWER", "price": 5}`, RuleItemsTwice, "items[1].item", Error},
		{`{"item": "Basic_Power", "cost": 5}`, RuleJSON, FileName, Error},
		{long, RuleLimit, "items", Error},
	} {
		r, _ := checkJSON(t, `"items": [`+c.items+`]`)
		if c.rule == "" {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.items, r.Findings)
			}
			continue
		}
		if len(r.Findings) != 1 || r.Findings[0].Rule != c.rule || r.Findings[0].Path != c.path {
			t.Errorf("%.80s: %v, want one %s at %s", c.items, r.Findings, c.rule, c.path)
		}
	}
	// no multiple of the vim per power level: a warning; without a power level none
	const it = `"items": [{"item": "Basic_Power", "price": 400}]`
	r, _ := checkJSON(t, `"economy": {"powerLevel": {"vim": 150}}, `+it)
	if !r.OK || len(r.Findings) != 1 || r.Findings[0].Rule != RuleItemsPrice || r.Findings[0].Severity != Warning {
		t.Errorf("400 of 150: %v", r.Findings)
	}
	if r, _ := checkJSON(t, it); len(r.Findings) != 0 {
		t.Errorf("without a power level: %v", r.Findings)
	}
}

// TestInterface2: a mod with either block states interface 2 (or more); interface 2 without a block is fine; 5 is refused.
func TestInterface2(t *testing.T) {
	const eco, it = `"economy": {"xp": {"takedowns": 2}}`, `"items": [{"item": "Basic_Power", "price": 400}]`
	for _, c := range []struct{ members, rule, text string }{
		{`"interface": 2`, "", ""},
		{`"interface": 2, ` + eco, "", ""},
		{`"interface": 1, ` + eco, RuleNeedsInterface, `a mod with an economy block states "interface": 2`},
		{`"interface": 1, ` + it, RuleNeedsInterface, `a mod with an items block states "interface": 2`},
		{`"interface": null, ` + it, RuleNeedsInterface, `a mod with an items block states "interface": 2`},
		{`"interface": 3, ` + eco, "", ""},
		{`"interface": 5`, RuleInterface, "interface 5: this modc builds interface 1 to 4 (a newer modc may build it)"},
	} {
		r, _ := checkJSON(t, c.members)
		if c.rule == "" {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.members, r.Findings)
			}
			continue
		}
		if r.OK || len(r.Findings) != 1 || r.Findings[0].Rule != c.rule || r.Findings[0].Message != c.text {
			t.Errorf("%s: %v", c.members, r.Findings)
		}
	}
}

// TestInterface3: a mod whose xp states minions or workers states interface 3 (the error names the member and 3); one
// with only the v1.2 members still needs only 2; the bad fixture interface3/needs-interface fails with that rule alone.
func TestInterface3(t *testing.T) {
	const old = `"economy": {"xp": {"majorCamps": 0.5, "otherCamps": 1.2, "takedowns": 0.4}}, "items": [{"item": "Basic_Power", "price": 400}]`
	for _, c := range []struct{ members, text string }{
		{`"interface": 3, "economy": {"xp": {"minions": 1.2, "workers": 0.8}}`, ""},
		{`"interface": 3, "economy": {"xp": {"workers": 0}}`, ""},
		{`"interface": 2, ` + old, ""},
		{`"interface": 3, ` + old, ""},
		{`"interface": 2, "economy": {"xp": {"minions": 1.15}}`, `economy.xp.minions needs "interface": 3`},
		{`"interface": 2, "economy": {"xp": {"workers": 1.15, "takedowns": 0.5}}`, `economy.xp.workers needs "interface": 3`},
		{`"interface": 1, "economy": {"xp": {"minions": 1, "workers": 1}}`, `economy.xp.minions needs "interface": 3`},
		{`"interface": null, "economy": {"xp": {"workers": 2}}`, `economy.xp.workers needs "interface": 3`},
	} {
		r, _ := checkJSON(t, c.members)
		if c.text == "" {
			if len(r.Findings) != 0 || !r.OK {
				t.Errorf("%s: %v", c.members, r.Findings)
			}
			continue
		}
		if r.OK || len(r.Findings) != 1 || r.Findings[0].Rule != RuleNeedsInterface || r.Findings[0].Path != "interface" ||
			r.Findings[0].Message != c.text {
			t.Errorf("%s: %v", c.members, r.Findings)
		}
	}
	r, _ := Check(filepath.Join(modsDir, "interface3", "needs-interface", "tm_bad"))
	if r.OK || len(r.Findings) != 1 || r.Findings[0].Rule != RuleNeedsInterface ||
		r.Findings[0].Message != `economy.xp.minions needs "interface": 3` {
		t.Errorf("interface3/needs-interface: %v", r.Findings)
	}
}

// TestXPKindsChecks: minions and workers take 0 to 10 as the other factors; beyond that economy.xp at their own path;
// the empty xp's refusal names all five members.
func TestXPKindsChecks(t *testing.T) {
	for _, c := range []struct{ xp, rule, path string }{
		{`"minions": 0, "workers": 10`, "", ""},
		{`"minions": 10, "workers": 0`, "", ""},
		{`"minions": -0.1`, RuleEconomyXP, "economy.xp.minions"},
		{`"minions": 10.1`, RuleEconomyXP, "economy.xp.minions"},
		{`"workers": -1`, RuleEconomyXP, "economy.xp.workers"},
		{`"workers": 10.5`, RuleEconomyXP, "economy.xp.workers"},
		{`"lanes": 1`, RuleJSON, FileName},
	} {
		r, _ := checkJSON(t, `"interface": 3, "economy": {"xp": {`+c.xp+`}}`)
		if c.rule == "" {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.xp, r.Findings)
			}
			continue
		}
		if len(r.Findings) != 1 || r.Findings[0].Rule != c.rule || r.Findings[0].Path != c.path || r.OK {
			t.Errorf("%s: %v, want one %s at %s", c.xp, r.Findings, c.rule, c.path)
		}
	}
	r, _ := checkJSON(t, `"interface": 3, "economy": {"xp": {}}`)
	const want = "xp is empty: state majorCamps, otherCamps, minions, workers or takedowns, or leave it out"
	if len(r.Findings) != 1 || r.Findings[0].Rule != RuleEconomyEmpty || r.Findings[0].Message != want {
		t.Errorf("empty xp: %v", r.Findings)
	}
}

// TestEconomyLines: the lines' other forms, and the 200 characters with every number at its longest.
func TestEconomyLines(t *testing.T) {
	lines := func(members string) []string {
		t.Helper()
		r, m := checkJSON(t, members)
		if !r.OK {
			t.Fatalf("%s: %v", members, r.Findings)
		}
		l := DescribeMod(m)
		return l[:len(l)-1] // without the maps line
	}
	for _, c := range []struct{ members, want string }{
		{`"economy": {"xp": {"majorCamps": 1, "otherCamps": 0, "takedowns": 1.5}}`,
			"Experience: other jungle creatures give none, takedowns 50% more."},
		{`"economy": {"xp": {"majorCamps": 1}}`, ""},
		{`"interface": 3, "economy": {"xp": {"majorCamps": 0.6, "otherCamps": 1.1, "minions": 1.15, "workers": 1.15, ` +
			`"takedowns": 0.5}}`, "Experience: major jungle creatures give 40% less, other jungle creatures 10% more, lane " +
			"minions 15% more, well workers 15% more, takedowns 50% less."},
		{`"interface": 3, "economy": {"xp": {"minions": 1, "workers": 0}}`, "Experience: well workers give none."},
		{`"interface": 3, "economy": {"xp": {"minions": 1.0004, "workers": 0.99995}}`, "Experience: lane minions give 0.04% more, well workers 0.005% less."},
		{`"interface": 3, "economy": {"xp": {"minions": 1.5}}`, "Experience: lane minions give 50% more."},
		{`"economy": {"deathTimer": {"shorterBy": 2.5, "until": 3, "gone": 3}}`, "Death timer: 2.5 s shorter until minute 3."},
		{`"economy": {"baseSpeed": {"bonus": 0.35, "fade": 0, "guardian": 0}}`,
			"Base speed: you move 35% faster in your base; damage ends it."},
		{`"economy": {"powerLevel": {"vim": 600}, "takedownVim": {"base": 200, "perLevelAbove": 0, "perLevelBelow": 0, ` +
			`"min": 200, "max": 200, "shutdown": 1}}`,
			"Power level: one level for every 600 vim of items (consumables and spells don't count).|" +
				"Takedown vim: 200, between 200 and 200; kill streaks don't count.|" +
				"Shutdown: a takedown of a player 1 power level or more above the attackers' average."},
		{`"items": [{"item": "Legendary_Fluidity", "stats": {"Haste": 35, "MovementSpeedPercentIncrease": 0.125}}]`,
			"Changed items: Fluidity (legendary) gives 35 Haste, 12.5% Movement Speed."},
	} {
		if got := strings.Join(lines(c.members), "|"); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.members, got, c.want)
		}
	}
	var all []string
	for i := 0; i < 40; i++ {
		all = append(all, fmt.Sprintf(`{"item": "Legendary_%s%02d", "price": 19999, "stats": {"Power": 359.1234, "HealthRegen": 179.1234}}`,
			strings.Repeat("N", 30), i))
	}
	for _, l := range lines(`"interface": 3, "economy": {"xp": {"majorCamps": 0.1234, "otherCamps": 9.8765, "minions": ` +
		`9.8765, "workers": 0.1234, "takedowns": 9.8765}, "deathTimer": ` +
		`{"shorterBy": 119.1234, "until": 88.1234, "gone": 89.1234}, "baseSpeed": {"bonus": 1.2345, "fade": 59.1234, "guardian": ` +
		`59.1234}, "powerLevel": {"vim": 4999}, "takedownVim": {"base": 4999, "perLevelAbove": 499, "perLevelBelow": 499, "min": ` +
		`4998, "max": 4999, "shutdown": 199}}, "items": [` + strings.Join(all, ", ") + `]`) {
		if n := utf8.RuneCountInString(l); n > LineMax || strings.HasSuffix(l, "\u2026") {
			t.Errorf("%d characters: %s", n, l)
		}
	}
}

// TestHostModEconomy: the host's block carries the economy block as mod.json states it, absent sub-blocks left out, and
// nothing of it for a mod without one; of the items only that the mod has some.
func TestHostModEconomy(t *testing.T) {
	_, m := checkJSON(t, `"economy": {"xp": {"takedowns": 0}, "powerLevel": {"vim": 600}}, "items": [{"item": "Basic_Power", "price": 600}]`)
	b, err := json.Marshal(m.HostMod())
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"id":"tm_x","title":"X","version":"","needsRankGate":false,"economy":{"xp":{"takedowns":0},"powerLevel":{"vim":600}},"items":true}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
	if b, _ := json.Marshal(checkGood(t, "tm_rules").HostMod()); strings.Contains(string(b), "economy") || strings.Contains(string(b), "items") {
		t.Errorf("a mod without the block: %s", b)
	}
}

// TestRealItemStats: ItemStats against the untouched build's stat items: the same stats, each with its highest value, and
// every item's name is one the block takes. Skipped without the game.
func TestRealItemStats(t *testing.T) {
	g := realGame(t)
	if err := g.load(); err != nil {
		t.Fatal(err)
	}
	most, items := map[string]float64{}, 0
	for _, asset := range g.assetsOf("Item") {
		o, _, err := g.shipped(asset)
		if err != nil {
			t.Fatal(err)
		}
		if text(o, "Category") != "Stat" {
			if itemRE.MatchString(stem(asset)) {
				t.Errorf("%s is no stat item but the block takes its name", asset)
			}
			continue
		}
		items++
		if !itemRE.MatchString(stem(asset)) {
			t.Errorf("the block refuses the stat item %s", asset)
		}
		list, _ := mustGet(o, "Attribute").([]any)
		for _, e := range list {
			a := e.(*assetdata.Object)
			v, _ := a.Get("value")
			id := text(a, "id")
			most[id] = max(most[id], assetdata.Num(v))
		}
	}
	if items != 88 || len(most) != len(ItemStats) {
		t.Errorf("%d stat items with %d stats: %v", items, len(most), most)
	}
	for _, s := range ItemStats {
		if d := most[s.Name] - s.ShippedMax; d > 1e-6 || d < -1e-6 {
			t.Errorf("%s: the highest shipped value is %v, the table's %v", s.Name, most[s.Name], s.ShippedMax)
		}
	}
}

// TestRealEconomyBuild: the build's findings on the untouched build: the fixture has none, an unknown item and a stat the item lacks are errors, and the game's own prices beside a power level a warning.
func TestRealEconomyBuild(t *testing.T) {
	g := realGame(t)
	build := func(m *Mod) *Built {
		t.Helper()
		b, err := Build(m, g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := build(checkGood(t, "interface2/tm_economy"))
	if len(b.Findings) != 0 || b.Version == "" || b.Counts.StatItems != 88 {
		t.Errorf("tm_economy: %v, version %q, %+v", b.Findings, b.Version, b.Counts)
	}
	_, m := checkJSON(t, `"items": [{"item": "Basic_Nothing", "price": 5}, {"item": "Basic_Power", "stats": {"Haste": 5}}]`)
	b = build(m)
	if len(b.Findings) != 2 || b.Findings[0].Rule != RuleItemsUnknown || b.Findings[1].Rule != RuleItemsUnknown ||
		b.Findings[1].Path != "items[1].stats.Haste" || b.Version != "" {
		t.Errorf("unknown names: %v", b.Findings)
	}
	_, m = checkJSON(t, `"economy": {"powerLevel": {"vim": 150}}, "items": [{"item": "Basic_Power", "price": 400}]`)
	b = build(m)
	if len(b.Findings) != 1 || b.Findings[0].Rule != RuleItemsPriceStep || Errors(b.Findings) != 0 ||
		!strings.Contains(b.Findings[0].Message, "5 stat items") {
		t.Errorf("the game's prices: %v", b.Findings)
	}
}
