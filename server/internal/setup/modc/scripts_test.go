package modc

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
)

// The made-up game of the analysis tests (no game script): one PlayerClass, PC_Test.
const (
	groupAbilities = 0x7153BBB1 // FNV-1 of "abilities"
	groupModifiers = 0xFC0FF8F5 // the modifiers' group of ServerData.package
)

func levelRank(a *asm, r int) {
	a.api(r, "nGameObject.GetPlayerLevel").field(r+1, 0, "myObjectID").call(r, 1, 1)
}

func madeUpScriptGame(t *testing.T) *GameScripts {
	t.Helper()
	q, w, r := "ability_Test_Q", "ability_Test_W", "ability_Test_R"
	scripts := map[string]*luac.Function{
		q: newAsm(0).create(q).
			numTable(q, "damage", 10, 20, 30, 40, 50).
			numTable(q, "cooldown", 8, 7, 6, 5, 4). // no Lua reader: the engine's per-rank field
			numTable(q, "wScaled", 1, 2, 3, 4, 5).
			numTable(q, "stacks", 1, 2, 3, 4, 5).
			numTable(q, "four", 1, 2, 3, 4).
			numTable(q, "radius", 3).
			numTable(q, "maxStackCount", 1, 2, 3, 4, 5). // the engine's, and a count: whole
			numTable(q, "hits", 1, 2, 3, 4, 5).          // a use the analysis can't classify: rounding
			register(q).
			handler(q, "Tick", newAsm(1).
				ranked(q, "damage", ownRank).
				ranked(q, "wScaled", rankOf(w)).
				ranked(q, "stacks", stackCount).
				ranked(q, "four", ownRank).
				rankedTo("nTest.Unknown", q, "hits").
				request("modifier_Test_Buff", ownRank).
				request("modifier_Test_Shared", ownRank).
				query("modifier_Test_Query")).
			handler(q, "TranslateToken", translate(q, "damage")).done(),
		w: newAsm(0).create(w).
			numTable(w, "damage", 15, 20, 25, 30, 35).
			numTable(w, "lvl", 1, 2, 3).
			register(w).
			handler(w, "Tick", newAsm(1).
				ranked(w, "damage", ownRank).
				ranked(w, "lvl", levelRank).
				request("modifier_test_buff", ownRank)).done(), // the name in another case: SPID hashes it lower-cased
		r: newAsm(0).create(r).
			numTable(r, "damage", 45, 75, 105).
			register(r).
			handler(r, "Tick", newAsm(1).
				ranked(r, "damage", ownRank).
				request("modifier_Test_Shared", ownRank).
				request("modifier_Test_Const", constRank(1))).done(),
		"modifier_Test_Buff": newAsm(0).create("modifier_Test_Buff").
			numTable("modifier_Test_Buff", "bonus", 1, 2, 3, 4, 5).
			register("modifier_Test_Buff").
			handler("modifier_Test_Buff", "Tick", newAsm(1).ranked("modifier_Test_Buff", "bonus", ownRank)).done(),
		"modifier_Test_Shared": newAsm(0).create("modifier_Test_Shared").
			numTable("modifier_Test_Shared", "amount", 1, 2, 3, 4, 5).
			register("modifier_Test_Shared").
			handler("modifier_Test_Shared", "Tick", newAsm(1).ranked("modifier_Test_Shared", "amount", ownRank)).done(),
		"modifier_Test_Const": newAsm(0).create("modifier_Test_Const").
			numTable("modifier_Test_Const", "x", 1, 2, 3, 4, 5).
			register("modifier_Test_Const").
			handler("modifier_Test_Const", "Tick", newAsm(1).ranked("modifier_Test_Const", "x", ownRank)).done(),
		"modifier_Test_Passive": newAsm(0).create("modifier_Test_Passive").
			numTable("modifier_Test_Passive", "p", 1, 2, 3, 4, 5).
			register("modifier_Test_Passive").
			handler("modifier_Test_Passive", "Tick", newAsm(1).ranked("modifier_Test_Passive", "p", ownRank)).done(),
		"modifier_Test_Query": newAsm(0).create("modifier_Test_Query").
			numTable("modifier_Test_Query", "q", 1, 2, 3, 4, 5).
			register("modifier_Test_Query").
			handler("modifier_Test_Query", "Tick", newAsm(1).ranked("modifier_Test_Query", "q", ownRank)).done(),
		"ability_Test_Other": newAsm(0).create("ability_Test_Other").
			numTable("ability_Test_Other", "o", 1, 2, 3, 4, 5).
			register("ability_Test_Other").
			handler("ability_Test_Other", "Tick", newAsm(1).query("modifier_Test_Buff")).done(),
	}
	g := newGameScripts()
	for name, f := range scripts {
		group := uint32(groupAbilities)
		if strings.HasPrefix(name, "modifier_") {
			group = groupModifiers
		}
		if err := g.addChunk(group, uint64(ScriptKey(name)), luac.Dump(f)); err != nil {
			t.Fatal(err)
		}
		g.gameKeys[[3]uint64{ScriptType, uint64(group), uint64(ScriptKey(name))}] = "ServerData.package"
	}
	g.Classes = []PlayerClass{{Name: "PC_Test", Slots: map[string]string{"Q": q, "W": w, "R": r,
		"passive": "modifier_Test_Passive"}}}
	if err := g.finish(); err != nil {
		t.Fatal(err)
	}
	return g
}

func madeUpScriptMod(t *testing.T, abilities string) *Mod {
	t.Helper()
	m, err := Parse([]byte(`{"format": 1, "id": "tm", "title": "T",
		"levelling": {"abilityRanks": 6, "ultimateRanks": 4}` + abilities + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

const madeUpAbilities = `, "abilities": {"resample": "linear", "exceptions": [
	{"script": "ability_Test_Q", "table": "damage", "values": [1, 2, 3, 4, 5, 6]},
	{"script": "ability_test_q", "table": "stacks", "keep": true},
	{"script": "ability_Test_Q", "table": "radius", "keep": true},
	{"script": "ability_Nope", "table": "x", "keep": true},
	{"script": "modifier_Test_Query", "table": "q", "values": [1]},
	{"script": "ability_Test_W", "table": "nope", "keep": true}]}`

// TestScriptAnalysis (R2, R3): which rank indexes each made-up table, and the rule's decision for 6 and 4 ranks.
func TestScriptAnalysis(t *testing.T) {
	g := madeUpScriptGame(t)
	if g.scope["modifier_Test_Query"] || g.scope["ability_Test_Other"] {
		t.Error("a script the shapers only ask about, or never name, is in scope")
	}
	for _, s := range []string{"ability_Test_Q", "ability_Test_W", "ability_Test_R", "modifier_Test_Buff",
		"modifier_Test_Shared", "modifier_Test_Const", "modifier_Test_Passive"} {
		if !g.scope[s] {
			t.Errorf("%s is out of scope", s)
		}
	}
	want := map[string]struct {
		rule, slot, kind string
		new              []float64
	}{
		"ability_Test_Q.damage":        {RuleLinear, "Q", "", f32s(10, 18, 26, 34, 42, 50)},
		"ability_Test_Q.cooldown":      {RuleLinear, "Q", "", f32s(8, 7.2, 6.4, 5.6, 4.8, 4)},
		"ability_Test_Q.wScaled":       {RuleLinear, "W", "", f32s(1, 1.8, 2.6, 3.4, 4.2, 5)},
		"ability_Test_Q.maxStackCount": {RuleLinear, "Q", "", f32s(1, 2, 3, 3, 4, 5)},
		"ability_Test_Q.hits":          {RuleUndecided, "Q", ReasonRounding, nil},
		"ability_Test_Q.stacks":        {RuleUndecided, "", ReasonResult, nil},
		"ability_Test_Q.four":          {RuleUndecided, "Q", ReasonLength, nil},
		"ability_Test_Q.radius":        {RuleUntouched, "", "", nil},
		"ability_Test_W.damage":        {RuleLinear, "W", "", f32s(15, 19, 23, 27, 31, 35)},
		"ability_Test_W.lvl":           {RuleUntouched, "", "", nil},
		"ability_Test_R.damage":        {RuleLinear, "R", "", f32s(45, 65, 85, 105)},
		"modifier_Test_Buff.bonus":     {RuleLinear, "Q+W", "", f32s(1, 1.8, 2.6, 3.4, 4.2, 5)},
		"modifier_Test_Shared.amount":  {RuleUndecided, "Q+R", ReasonGroups, nil},
		"modifier_Test_Const.x":        {RuleUndecided, "", ReasonOtherRank, nil},
		"modifier_Test_Passive.p":      {RuleUndecided, "passive", ReasonNoGroup, nil},
	}
	seen := 0
	for _, n := range g.names {
		if !g.scope[n] {
			continue
		}
		for _, tb := range g.scripts[n].tables {
			d := g.decide(g.scripts[n], tb, 6, 4)
			w, ok := want[n+"."+tb.Field]
			if !ok {
				t.Errorf("%s.%s: not expected", n, tb.Field)
				continue
			}
			seen++
			if d.Rule != w.rule || d.Slot != w.slot || d.Kind != w.kind || !reflect.DeepEqual(d.New, w.new) {
				t.Errorf("%s.%s: %s %q %q %v (%s), want %s %q %q %v", n, tb.Field, d.Rule, d.Slot, d.Kind, d.New,
					d.Reason, w.rule, w.slot, w.kind, w.new)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("%d tables decided, want %d", seen, len(want))
	}
	if d := g.decide(g.scripts["ability_Test_Q"], g.scripts["ability_Test_Q"].tables[2], 6, 4); d.By != "ability_Test_W" {
		t.Errorf("wScaled by %q", d.By)
	}
	// the rounding: why each whole-number table is rounded as it is
	for field, want := range map[string]string{
		"cooldown":      "decimals (time: the engine's cooldown)",
		"wScaled":       "decimals (damage)",
		"maxStackCount": RoundingCount,
		"damage":        "",
	} {
		if d := g.decide(g.scripts["ability_Test_Q"], tableOf(g.scripts["ability_Test_Q"], field), 6, 4); d.Rounding != want {
			t.Errorf("%s: rounding %q, want %q", field, d.Rounding, want)
		}
	}
	if d := g.decide(g.scripts["ability_Test_Q"], tableOf(g.scripts["ability_Test_Q"], "hits"), 6, 4); !strings.Contains(d.Reason,
		"whole numbers repeat a rank (1/2/3/3/4/5), decimals would give 1/1.8/2.6/3.4/4.2/5") ||
		!strings.Contains(d.Reason, "nTest.Unknown argument 1") {
		t.Errorf("hits: %s", d.Reason)
	}
}

// TestScriptBuild (R1-R6 on the made-up game): the variants, their renamed references, the exceptions' findings,
// the package, determinism, and the hook MOD2 calls.
func TestScriptBuild(t *testing.T) {
	g := madeUpScriptGame(t)
	m := madeUpScriptMod(t, madeUpAbilities)
	b, err := g.Build(m)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, v := range b.Variants {
		names = append(names, v.Name)
	}
	wantNames := []string{"ability_Test_Q_mod_tm", "ability_Test_R_mod_tm", "ability_Test_W_mod_tm", "modifier_Test_Buff_mod_tm"}
	if !reflect.DeepEqual(names, wantNames) {
		t.Fatalf("variants %v, want %v", names, wantNames)
	}
	for base, want := range map[string]string{"ability_Test_Q": "ability_Test_Q_mod_tm", "ABILITY_TEST_Q": "ability_Test_Q_mod_tm",
		"modifier_Test_Shared": "", "modifier_Test_Query": "", "ability_Test_Other": ""} {
		v, ok := b.ScriptVariant(base)
		if v != want || ok != (want != "") {
			t.Errorf("ScriptVariant(%s) = %q, %v", base, v, ok)
		}
	}
	if v, ok := (*ScriptBuild)(nil).ScriptVariant("ability_Test_Q"); ok || v != "" {
		t.Error("a nil build has a variant")
	}
	tt := b.Totals
	if tt.Variants != 4 || tt.VariantsChanged != 4 || tt.Resampled != 6 || tt.Decimals != 3 || tt.WholeCounts != 1 ||
		tt.SetByException != 1 || tt.Kept != 1 || tt.Undecided != 5 || tt.UndecidedBy[ReasonRounding] != 1 || tt.ExceptionsApplied != 2 || tt.ExceptionsUnused != 2 || tt.ExceptionsUnknown != 2 ||
		tt.OutsideReferences != 1 || tt.OneEntry != 1 || tt.Untouched != 1 {
		t.Errorf("totals %+v", tt)
	}
	var rules []string
	for _, f := range b.Findings {
		rules = append(rules, f.Rule+" "+f.Path)
	}
	wantRules := []string{
		RuleExceptionUnknown + " abilities.exceptions[3]", RuleExceptionUnknown + " abilities.exceptions[5]",
		RuleExceptionUnused + " abilities.exceptions[2]", RuleExceptionUnused + " abilities.exceptions[4]",
		RuleOutsideReference + " ability_Test_Other",
	}
	if !reflect.DeepEqual(rules, wantRules) {
		t.Errorf("findings %v, want %v", rules, wantRules)
	}
	for _, d := range b.Tables {
		if d.Script == "ability_Test_Q" && d.Table == "damage" {
			if d.Rule != RuleException || !reflect.DeepEqual(d.New, f32s(1, 2, 3, 4, 5, 6)) ||
				!reflect.DeepEqual(d.Linear, f32s(10, 18, 26, 34, 42, 50)) {
				t.Errorf("Q damage %+v", d)
			}
		}
	}
	// the package: four chunks under the variants' keys, in their bases' groups, each registering its name
	p, err := dbpf.Parse(b.Package)
	if err != nil {
		t.Fatal(err)
	}
	if b.PackageName != "DG_Mod_tm.package" || len(p.Entries) != 4 {
		t.Fatalf("%s: %d entries", b.PackageName, len(p.Entries))
	}
	chunks := map[string][]byte{}
	for _, e := range p.Entries {
		data, _ := p.Read(e)
		s, err := luac.Load(data)
		if err != nil {
			t.Fatal(err)
		}
		if uint64(ScriptKey(s.Name)) != e.Instance || e.Type != ScriptType {
			t.Errorf("%s under %s", s.Name, e.Key())
		}
		if want := uint32(groupAbilities); strings.HasPrefix(s.Name, "modifier_") && e.Group != groupModifiers ||
			strings.HasPrefix(s.Name, "ability_") && e.Group != want {
			t.Errorf("%s in group %08X", s.Name, e.Group)
		}
		chunks[s.Name] = data
	}
	qs := stringConstants(mustParse(t, chunks["ability_Test_Q_mod_tm"]))
	for name, want := range map[string]bool{"modifier_Test_Buff_mod_tm": true, "modifier_Test_Buff": false,
		"modifier_Test_Shared": true, "modifier_Test_Query": true, "ability_Test_W": false, "ability_Test_W_mod_tm": true} {
		if qs[name] != want {
			t.Errorf("Q's variant: constant %s present %v, want %v", name, qs[name], want)
		}
	}
	ws := stringConstants(mustParse(t, chunks["ability_Test_W_mod_tm"]))
	if !ws["modifier_test_buff_mod_tm"] || ws["modifier_test_buff"] {
		t.Error("W's variant: the lower-cased reference isn't renamed")
	}
	s, _ := luac.Load(chunks["ability_Test_Q_mod_tm"])
	for rank, want := range []float64{1, 2, 3, 4, 5, 6, 6} {
		p := luac.NewTable()
		p.Set("rank", float64(rank+1))
		if v, ok := s.Call("TranslateToken", p); !ok || v != want {
			t.Errorf("Q's variant at rank %d: %v, want %v", rank+1, v, want)
		}
	}
	// the made-up classic chunks are untouched, and a second build gives the same bytes
	for _, n := range g.names {
		if !bytes.Equal(luac.Dump(mustParse(t, g.scripts[n].chunk)), g.scripts[n].chunk) {
			t.Errorf("%s changed", n)
		}
	}
	b2, err := g.Build(m)
	if err != nil || !bytes.Equal(b.Package, b2.Package) {
		t.Errorf("a second build differs (%v)", err)
	}
	// no abilities block: nothing
	b3, err := g.Build(madeUpScriptMod(t, ""))
	if err != nil || len(b3.Variants) != 0 || b3.Package != nil {
		t.Errorf("without an abilities block: %v, %d variants", err, len(b3.Variants))
	}
	// a variant key the game already holds is refused
	g.gameKeys[[3]uint64{ScriptType, groupModifiers, uint64(ScriptKey("modifier_Test_Buff_mod_tm"))}] = "Other.package"
	if _, err := g.Build(m); err == nil || !strings.Contains(err.Error(), "Other.package") {
		t.Errorf("a taken key: %v", err)
	}
}

// TestScriptBuildRenamesRankReads: a variant that reads another ability's rank by name names that ability's
// variant, the one the PlayerClass variant holds.
func TestScriptBuildRenamesRankReads(t *testing.T) {
	g := madeUpScriptGame(t)
	b, err := g.Build(madeUpScriptMod(t, madeUpAbilities))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range b.Variants {
		if v.Base == "ability_Test_Q" && !reflect.DeepEqual(v.Renamed, []string{"ability_Test_W", "modifier_Test_Buff"}) {
			t.Errorf("Q's variant renames %v", v.Renamed)
		}
	}
}

func mustParse(t *testing.T, b []byte) *luac.Function {
	t.Helper()
	f, err := luac.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestReportText: the report names the rule, the linear numbers beside an exception, the undecided tables with the
// exception that settles each, and the totals.
func TestReportText(t *testing.T) {
	g := madeUpScriptGame(t)
	b, err := g.Build(madeUpScriptMod(t, madeUpAbilities))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	WriteReport(&out, b)
	text := out.String()
	for _, want := range []string{
		"Mod tm: Q/W/E 5 -> 6 ranks, the ultimate 3 -> 4; resample linear; package DG_Mod_tm.package (4 variants)",
		"    damage 10/20/30/40/50 -> 1/2/3/4/5/6  exception (Q) (linear: 10/18/26/34/42/50)",
		"    damage 45/75/105 -> 45/65/85/105  linear (R)",
		"    wScaled 1/2/3/4/5 -> 1/1.8/2.6/3.4/4.2/5  linear (W, by the rank of ability_Test_W) decimals (damage)",
		"    maxStackCount 1/2/3/4/5 -> 1/2/3/3/4/5  linear (Q) whole (a count)",
		"    hits 1/2/3/4/5 (Q; rounding: whole numbers repeat a rank (1/2/3/3/4/5), decimals would give 1/1.8/2.6/3.4/4.2/5, " +
			"and its uses don't show a continuous number: nTest.Unknown argument 1)",
		"tables: 6 resampled (3 whole-number tables with decimals, 1 count tables kept whole), 1 set by an exception",
		"    amount 1/2/3/4/5 (Q+R; mixed-groups: read with ranks of Q/W/E and of R (Q+R))",
		`      {"script": "modifier_Test_Shared", "table": "amount", "keep": true}`,
		"Totals: 4 scripts with variants",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q\n%s", want, text)
		}
	}
}
