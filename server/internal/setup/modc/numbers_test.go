package modc

import (
	"bytes"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
)

// num is `global.field = value`.
func (a *asm) num(global, field string, value float64) *asm {
	return a.global(0, global).emit(luac.ABC(luac.OpSetTable, 0, a.rk(field), a.rk(float64(float32(value)))))
}

// readsNumber is a handler's body: `<fn>(nil, ..., <script>.<field>, ...)`, the number its argument n (from 1).
func readsNumber(body *asm, fn, script, field string, n int) *asm {
	body.api(1, fn)
	for i := 1; i < n; i++ {
		body.field(1+i, 0, "myObjectID")
	}
	return body.global(1+n, script).field(1+n, 1+n, field).call(1, n, 0)
}

func singlesOf(main *luac.Function) map[string]float64 {
	out := map[string]float64{}
	for _, x := range SingleNumbers(main) {
		out[x.Field] = shortNumber(x.Value)
	}
	return out
}

// TestSingleNumbers (R2): the top-level numbers a main function sets, each once with its last value; one whose last
// assignment is no number isn't one, nor is a table's entry; a main function that branches has none.
func TestSingleNumbers(t *testing.T) {
	const q = "ability_Test_Q"
	a := newAsm(0).create(q).num(q, "a", 0.65).num(q, "twice", 1).num(q, "gone", 7).numTable(q, "damage", 1, 2, 3).
		num(q, "twice", 2).spidField(q, "gone", "modifier_X").num(q, "neg", -0.125)
	if got, want := singlesOf(a.done()), map[string]float64{"a": 0.65, "twice": 2, "neg": -0.125}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	a = newAsm(0).create(q).num(q, "a", 1)
	a.emit(luac.ABx(luac.OpJmp, 0, 131071)) // a jump of 0
	if got := SingleNumbers(a.done()); got != nil {
		t.Errorf("a branching main function: %v", got)
	}
}

// TestSetNumberShared (R2, A6): a constant that two fields, a table, a global and a nested function share keeps its value
// for all of them but the field that is set; a value main already holds is not added twice.
func TestSetNumberShared(t *testing.T) {
	const q = "ability_Test_Q"
	build := func() *luac.Function {
		return newAsm(0).create(q).num(q, "speed", 2).num(q, "radius", 2).num(q, "other", 3).numTable(q, "damage", 2, 4).
			handler(q, "Tick", newAsm(1).num(q, "inner", 2)).done()
	}
	f := build()
	n := len(f.Constants)
	if old, err := SetNumber(f, q, "speed", 5); err != nil || old != 2 {
		t.Fatalf("old %v, %v", old, err)
	}
	if got, want := singlesOf(f), map[string]float64{"speed": 5, "radius": 2, "other": 3}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if ts := NumberTables(f); len(ts) != 1 || !reflect.DeepEqual(ts[0].Values, f32s(2, 4)) {
		t.Errorf("the table: %+v", ts)
	}
	if !reflect.DeepEqual(f.Protos, build().Protos) {
		t.Error("the nested function changed")
	}
	if len(f.Constants) != n+1 {
		t.Errorf("%d constants, want one more than %d", len(f.Constants), n)
	}
	if _, err := SetNumber(f, q, "radius", 3); err != nil || len(f.Constants) != n+1 {
		t.Errorf("%d constants after a value main holds, %v", len(f.Constants), err)
	}
	for _, c := range []struct {
		field string
		v     float64
	}{{"nope", 1}, {"damage", 1}, {"speed", math.NaN()}, {"speed", 1e39}} {
		if _, err := SetNumber(f, q, c.field, c.v); err == nil {
			t.Errorf("%s = %v: no error", c.field, c.v)
		}
	}
}

// TestSingleNumbersAliases (R2): the assignments that aren't written `<global>.<field> = <constant>`: through a copy of
// the register, with the name or the value in a register, after the global got another table, and after a function with
// upvalues, whose MOVE isn't run. SingleNumbers says what the script holds when it runs, or nothing.
func TestSingleNumbersAliases(t *testing.T) {
	const q = "ability_Test_Q"
	key := func(a *asm, r int, s string) *asm { return a.emit(luac.ABx(luac.OpLoadK, r, a.k(s))) }
	for name, c := range map[string]struct {
		f    func(a *asm)
		want map[string]float64
	}{
		"a copy": {func(a *asm) {
			a.global(0, q).emit(luac.ABC(luac.OpMove, 1, 0, 0), luac.ABC(luac.OpSetTable, 1, a.rk("a"), a.rk(2.0)))
		}, map[string]float64{"a": 2, "b": 5}},
		"a copy, no number": {func(a *asm) {
			a.global(0, q).emit(luac.ABC(luac.OpMove, 1, 0, 0), luac.ABC(luac.OpSetTable, 1, a.rk("a"), a.rk("x")))
		}, map[string]float64{"b": 5}},
		"the name in a register": {func(a *asm) {
			key(a.global(0, q), 1, "a").emit(luac.ABC(luac.OpSetTable, 0, 1, a.rk(2.0)))
		}, map[string]float64{"b": 5}},
		"the value in a register": {func(a *asm) {
			a.global(0, q).emit(luac.ABx(luac.OpLoadK, 1, a.k(2.0)), luac.ABC(luac.OpSetTable, 0, a.rk("a"), 1))
		}, map[string]float64{"b": 5}},
		"another table": {func(a *asm) { a.create(q).num(q, "b", 6) }, map[string]float64{"b": 6}},
		"the register the global was made of": {func(a *asm) {
			a.create(q).emit(luac.ABC(luac.OpSetTable, 0, a.rk("b"), a.rk(7.0)))
		}, map[string]float64{"b": 7}},
		"two names": {func(a *asm) {
			a.global(0, q).emit(luac.ABx(luac.OpSetGlobal, 0, a.k("ability_Other"))).num("ability_Other", "a", 9)
		}, map[string]float64{}},
		"a function with an upvalue": {func(a *asm) {
			a.f.Protos = append(a.f.Protos, &luac.Function{NumUpvalues: 1, MaxStackSize: 2, Code: []uint32{luac.ABC(luac.OpReturn, 0, 1, 0)}})
			a.global(0, q).emit(luac.ABx(luac.OpClosure, 1, len(a.f.Protos)-1), luac.ABC(luac.OpMove, 0, 2, 0),
				luac.ABC(luac.OpSetTable, 0, a.rk("a"), a.rk(3.0)))
		}, map[string]float64{"a": 3, "b": 5}},
	} {
		a := newAsm(0).create(q).num(q, "a", 1).num(q, "b", 5)
		c.f(a)
		f := a.register(q).done()
		got := singlesOf(f)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		s, err := luac.Load(luac.Dump(f))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		for field, v := range got {
			if s.Field(field) != v {
				t.Errorf("%s: %s is %v when the script runs, not %v", name, field, s.Field(field), v)
			}
		}
	}
}

// numbersGame is a made-up game with one ability that holds a number of each decision.
func numbersGame(t *testing.T) *GameScripts {
	t.Helper()
	const q, lib = "ability_Test_Q", "ability_Test_Far"
	body := newAsm(1)
	readsNumber(body, "nGameObject.TakeDamage", q, "damageCoefficient", 4)
	readsNumber(body, "nModifier.SetStackCount", q, "maxDrops", 2)
	readsNumber(body, "nTest.Unknown", q, "strange", 1)
	readsNumber(body, "nTest.Unknown", q, "nought", 1)
	// each of these is damage's Power ratio too, so the other use alone decides
	for _, name := range []string{"stacks", "mystery", "exact", "again", "tailed", "kept", "engines", "indexes", "health"} {
		readsNumber(body, "nGameObject.TakeDamage", q, name, 4)
	}
	get := func(r int, name string) { body.global(r, q).field(r, r, name) }
	compare := func(op int, name string) { // <r1> op q.<name>, both ways on
		get(2, name)
		body.emit(luac.ABC(op, 0, 1, 2), luac.ABx(luac.OpJmp, 0, 131071))
	}
	body.api(1, "nModifier.GetStackCount").field(2, 0, "myModifierID").call(1, 1, 1)
	compare(luac.OpLt, "stacks")
	body.field(1, 0, "noHandlerSetsIt")
	compare(luac.OpLt, "mystery")
	body.api(1, "nGameObject.GetHitPoints").field(2, 0, "myObjectID").call(1, 1, 1)
	compare(luac.OpLt, "health")
	body.field(1, 0, "myObjectID")
	compare(luac.OpEq, "exact")
	body.num(q, "again", 2)
	get(1, "kept")
	body.emit(luac.ABC(luac.OpSetTable, 0, body.rk("nobodyReadsIt"), 1))
	get(1, "engines")
	body.global(2, q).emit(luac.ABC(luac.OpSetTable, 2, body.rk("maxStackCount"), 1))
	get(1, "indexes")
	body.field(2, 0, "list").emit(luac.ABC(luac.OpGetTable, 2, 2, 1))
	tail := newAsm(1)
	tail.api(1, "math.min").global(2, q).field(2, 2, "tailed").field(3, 0, "myObjectID").
		emit(luac.ABC(luac.OpTailCall, 1, 3, 0), luac.ABC(luac.OpReturn, 1, 0, 0))
	scripts := map[string]*luac.Function{
		q: newAsm(0).create(q).num(q, "damageCoefficient", 0.65).num(q, "timeToRelease", 0.5).num(q, "maxDrops", 5).
			num(q, "strange", 4).num(q, "nought", 0).num(q, "unread", 9).num(q, "inText", 3).
			num(q, "stacks", 1).num(q, "mystery", 1).num(q, "exact", 1).num(q, "again", 1).num(q, "tailed", 1).num(q, "kept", 1).
			num(q, "engines", 1).num(q, "indexes", 1).num(q, "health", 1).num(q, "duration", 4).
			numTable(q, "damage", 10, 20, 30, 40, 50).register(q).handler(q, "Tick", body).
			handler(q, "OnTest", tail).handler(q, "TranslateToken", translate(q, "inText")).done(),
		lib: newAsm(0).create(lib).num(lib, "damageCoefficient", 1).register(lib).done(),
	}
	g := newGameScripts()
	for name, f := range scripts {
		if err := g.addChunk(groupAbilities, uint64(ScriptKey(name)), luac.Dump(f)); err != nil {
			t.Fatal(err)
		}
	}
	g.Classes = []PlayerClass{{Name: "PC_Test", Slots: map[string]string{"Q": q}}}
	if err := g.finish(); err != nil {
		t.Fatal(err)
	}
	return g
}

func numbersMod(t *testing.T, block string) *Mod {
	t.Helper()
	m, err := Parse([]byte(`{"format": 1, "id": "tm", "title": "T", "interface": 4, "abilities": ` + block + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestJudgeNumbers (R4): each made-up number's decision. From "stacks" on each number is an argument of TakeDamage too
// and is refused for its other use; "health" is compared with one that says nothing against it. An ability's "duration"
// is one the engine reads for modifiers only.
func TestJudgeNumbers(t *testing.T) {
	g := numbersGame(t)
	got := map[string]string{}
	for _, n := range g.AbilityNumbers() {
		if n.Script != "ability_Test_Q" {
			t.Errorf("%s, which no shaper reaches, is listed", n.Script)
		}
		got[n.Name] = n.Kind + n.Refused
		if n.Changeable() != (n.Reason == "") || n.Changeable() != (n.Min < n.Max) {
			t.Errorf("%+v", n)
		}
	}
	want := map[string]string{"damageCoefficient": KindRatio, "timeToRelease": KindTime, "maxDrops": RefusedCount,
		"strange": RefusedUndecided, "nought": RefusedZero, "unread": RefusedUnread, "inText": RefusedTooltip,
		"stacks": RefusedCount, "mystery": RefusedUndecided, "exact": RefusedSwitch, "again": RefusedRewritten,
		"tailed": RefusedUndecided, "kept": RefusedUndecided, "engines": RefusedUndecided, "indexes": RefusedUndecided,
		"health": KindRatio, "duration": RefusedUnread}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	n, ok := g.AbilityNumber("ABILITY_test_q", "damageCoefficient")
	if !ok || n.Script != "ability_Test_Q" || n.Value != 0.65 || n.Min != 0.1625 || n.Max != 2.6 {
		t.Errorf("%+v, %v", n, ok)
	}
	for v, want := range map[float64]bool{0.1625: true, 2.6: true, 0.16: false, 2.61: false, -0.65: false, 0: false} {
		if n.Allows(v) != want {
			t.Errorf("Allows(%v) = %v", v, !want)
		}
	}
	if _, ok := g.AbilityNumber("ability_Test_Far", "damageCoefficient"); ok {
		t.Error("a script no shaper reaches answers")
	}
}

// TestBuildNumbers (R3, R5): the numbers set (the variant's chunk, the base's untouched), and each of the build's
// refusals as an error with no package.
func TestBuildNumbers(t *testing.T) {
	g := numbersGame(t)
	base := append([]byte(nil), g.scripts["ability_Test_Q"].chunk...)
	b, err := g.Build(numbersMod(t, `{"exceptions": [{"script": "ability_Test_Q", "table": "damage", "values": [1, 2, 3, 4, 5]}],
		"numbers": [{"script": "ability_test_Q", "name": "timeToRelease", "value": 0.25},
			{"script": "ability_Test_Q", "name": "damageCoefficient", "value": 0.8}]}`))
	if err != nil || len(b.Findings) != 0 || len(b.Variants) != 1 || b.Totals.NumbersSet != 2 {
		t.Fatalf("%v %+v", err, b)
	}
	if v := b.Variants[0]; !reflect.DeepEqual(v.Changed, []string{"damage"}) ||
		!reflect.DeepEqual(v.Numbers, []string{"timeToRelease", "damageCoefficient"}) {
		t.Errorf("%+v", v)
	}
	p, err := dbpf.Parse(b.Package)
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Read(p.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	f, err := luac.Parse(c)
	if err != nil {
		t.Fatal(err)
	}
	want := singlesOf(g.scripts["ability_Test_Q"].main)
	want["timeToRelease"], want["damageCoefficient"] = 0.25, 0.8
	if got := singlesOf(f); !reflect.DeepEqual(got, want) {
		t.Errorf("the variant holds %v, want %v", got, want)
	}
	if !bytes.Equal(base, g.scripts["ability_Test_Q"].chunk) {
		t.Error("the base's chunk changed")
	}
	var text strings.Builder
	WriteReport(&text, b)
	for _, s := range []string{"Single numbers set by the mod (2):", "damageCoefficient 0.65 -> 0.8  (0.1625 to 2.6; ratio: damage's Power ratio)",
		"timeToRelease 0.5 -> 0.25", "single numbers: 2 set;"} {
		if !strings.Contains(text.String(), s) {
			t.Errorf("the report lacks %q:\n%s", s, text.String())
		}
	}
	// classic's own value: listed, no variant
	b, err = g.Build(numbersMod(t, `{"numbers": [{"script": "ability_Test_Q", "name": "damageCoefficient", "value": 0.65}]}`))
	if err != nil || len(b.Findings) != 0 || len(b.Numbers) != 1 || len(b.Variants) != 0 || b.Package != nil {
		t.Errorf("classic's value: %v %+v", err, b)
	}
	for _, c := range []struct{ script, name, value, rule, text string }{
		{"ability_Nope", "x", "1", RuleNumberUnknown, "the game has no script ability_Nope"},
		{"ability_Test_Far", "damageCoefficient", "1", RuleNumberUnknown, "no shaper reaches ability_Test_Far"},
		{"ability_Test_Q", "nope", "1", RuleNumberUnknown, "ability_Test_Q has no single number nope"},
		{"ability_Test_Q", "damage", "20", RuleNumberTable, "set it with abilities.exceptions"},
		{"ability_Test_Q", "damageCoefficient", "2.7", RuleNumberRange, "2.7 is outside 0.1625 to 2.6 (a quarter to four times the game's 0.65)"},
		{"ability_Test_Q", "damageCoefficient", "-0.65", RuleNumberRange, "-0.65 is outside"},
		{"ability_Test_Q", "nought", "1", RuleNumberRefused, "the game has it at 0"},
		{"ability_Test_Q", "maxDrops", "6", RuleNumberRefused, "it counts things"},
		{"ability_Test_Q", "unread", "10", RuleNumberRefused, "no use of it was found in the game, so changing it would probably do nothing"},
		{"ability_Test_Q", "strange", "5", RuleNumberRefused, "it couldn't be shown what the game does with it"},
	} {
		b, err := g.Build(numbersMod(t, fmt.Sprintf(`{"numbers": [{"script": %q, "name": %q, "value": %s}]}`, c.script, c.name, c.value)))
		if err != nil {
			t.Fatal(err)
		}
		if len(b.Findings) != 1 || b.Package != nil || len(b.Variants) != 0 {
			t.Errorf("%s.%s: %+v", c.script, c.name, b)
			continue
		}
		if f := b.Findings[0]; f.Rule != c.rule || f.Severity != Error || f.Path != "abilities.numbers[0]" || !strings.Contains(f.Message, c.text) {
			t.Errorf("%s.%s = %s: %s", c.script, c.name, c.value, f)
		}
	}
}

// TestInterface4 (R1): abilities.numbers needs interface 4; a mod without it keeps the interface it states; the
// fixture interface4/needs-interface fails with that rule alone.
func TestInterface4(t *testing.T) {
	const n = `"abilities": {"numbers": [{"script": "ability_X", "name": "a", "value": 1}]}`
	for _, c := range []struct {
		members string
		ok      bool
	}{
		{`"interface": 4, ` + n, true},
		{`"interface": 3, ` + n, false},
		{n, false},
		{`"interface": 1, "abilities": {"exceptions": [{"script": "ability_X", "table": "a", "keep": true}]}`, true},
	} {
		r, _ := checkJSON(t, c.members)
		if c.ok {
			if len(r.Findings) != 0 {
				t.Errorf("%s: %v", c.members, r.Findings)
			}
			continue
		}
		if len(r.Findings) != 1 || r.Findings[0].Rule != RuleNeedsInterface || r.Findings[0].Message != `abilities.numbers needs "interface": 4` {
			t.Errorf("%s: %v", c.members, r.Findings)
		}
	}
	r, _ := Check(filepath.Join(modsDir, "interface4", "needs-interface", "tm_bad"))
	if len(r.Findings) != 1 || r.Findings[0].Rule != RuleNeedsInterface {
		t.Errorf("interface4/needs-interface: %v", r.Findings)
	}
}

// TestNothingToResample (R6): the warning is only for a block that does nothing with classic's rank counts.
func TestNothingToResample(t *testing.T) {
	for block, want := range map[string]int{
		`{}`:                     1,
		`{"resample": "linear"}`: 1,
		`{"exceptions": [{"script": "ability_X", "table": "a", "values": [1]}]}`: 0,
		`{"numbers": [{"script": "ability_X", "name": "a", "value": 1}]}`:        0,
	} {
		r, _ := checkJSON(t, `"interface": 4, "abilities": `+block)
		if len(r.Findings) != want || !r.OK {
			t.Errorf("%s: %v", block, r.Findings)
		}
	}
}

// TestDescribeNumbers (R7): the players' line in its forms.
func TestDescribeNumbers(t *testing.T) {
	const table, keep = `{"script": "ability_X", "table": "a", "values": [1]}`, `{"script": "ability_X", "table": "b", "keep": true}`
	const one, two = `{"script": "ability_X", "name": "c", "value": 1}`, `{"script": "ability_X", "name": "d", "value": 1}`
	for _, c := range []struct{ ranks, block, want string }{
		{"", `{}`, ""},
		{"", `{"numbers": [` + one + `]}`, "Ability numbers: 1 changed."},
		{"", `{"exceptions": [` + table + `], "numbers": [` + one + `, ` + two + `]}`, "Ability numbers: 3 changed."},
		{"", `{"exceptions": [` + table + `, ` + keep + `]}`, "Ability numbers: 1 changed, 1 left as in the normal game."},
		{"6", `{"exceptions": [` + table + `, ` + keep + `], "numbers": [` + one + `, ` + two + `]}`,
			"Ability numbers: 3 changed, 1 left as in the normal game, the others fitted to the new ranks."},
		{"6", `{"numbers": [` + one + `]}`, "Ability numbers: 1 changed, the others fitted to the new ranks."},
		{"6", `{}`, "Ability numbers fitted to the new ranks."},
	} {
		m := numbersMod(t, c.block)
		if c.ranks != "" {
			m.Levelling = &Levelling{AbilityRanks: ip(6)}
		}
		found := c.want == ""
		for _, l := range DescribeMod(m) {
			found = found && !strings.HasPrefix(l, "Ability numbers") || l == c.want
		}
		if !found {
			t.Errorf("%s, ranks %q: %q, want %q", c.block, c.ranks, DescribeMod(m), c.want)
		}
	}
}

// ---------------------------------------------------------------- with the real copy (skipped without it)

// TestReadNumbers: every number settled by hand is a single number of the game that a shaper reaches.
func TestReadNumbers(t *testing.T) {
	g := gameScripts(t)
	for k := range readNumbers {
		script, name, _ := strings.Cut(k, ".")
		if n, ok := g.AbilityNumber(script, name); !ok || n.Script != script {
			t.Errorf("%s is no single number of the game", k)
		}
	}
}

// handSettled are the numbers that readNumbers says are an amount although the analysis found a use that alone would
// refuse them, with what that use is. A new entry belongs here only after its scripts were read.
var handSettled = map[string]string{
	"ability_Creature_Basic.ultAngle":                            "a cone's angle, turned into a direction",
	"ability_Dancer_Q_SiegeBlast.rangeDifference":                "only a time no script reads is worked out with it there",
	"ability_Desecrator_Q_Graves.firstGraveRadius":               "that context field is read nowhere",
	"ability_Destroyer_Q_Flare.bonusRadius":                      "the effect's size follows the radius",
	"ability_Dreamer_R_Dreamzone.reactivationWindow":             "against the time since the first cast",
	"ability_Enforcer_R_Hookshot.reactivationWindow":             "a modifier's duration, handed over in a table",
	"ability_KingOfMasks_E_Lob.fearActiveTime":                   "against the time since the first mine",
	"ability_Penitent_R_Absolution.baseSlowValue":                "a slow, handed over in a table",
	"ability_Penitent_R_Absolution.maxSlow":                      "a slow, handed over in a table",
	"ability_Penitent_R_Absolution.stunRadius":                   "a slow made of the distance beyond it, handed over in a table",
	"ability_Raider_E_StackStunner.baseStun":                     "a modifier's duration, handed over in a table",
	"ability_Raider_E_StackStunner.stunPerStack":                 "a modifier's duration, handed over in a table",
	"ability_Savage_Basic.secondShotCooldown":                    "against the cooldown that remains",
	"ability_Savage_R_StunArrow.maxFearDuration":                 "a modifier's duration, handed over in a table",
	"ability_Savage_R_StunArrow.minFearDistance":                 "a modifier's duration made of the distance, handed over in a table",
	"ability_Savage_R_StunArrow.minFearDuration":                 "a modifier's duration, handed over in a table",
	"ability_Savage_R_StunArrow.triggerVolumeWidth":              "a corner of the trigger area",
	"ability_SkyCaptain_R_AnchorDrag.triggerVolumeWidth":         "a side of the trigger area",
	"ability_Sloth_E_DelayedAoE.timeToHit":                       "the wait, handed over in a table",
	"ability_Sloth_E_DelayedAoE.timeToHitCoefficient":            "the wait, handed over in a table",
	"ability_Sloth_Q_PonderousSwing.timeCoefficient":             "the wait, handed over in a table",
	"ability_Sloth_Q_PonderousSwing.timeToCharge":                "the wait, handed over in a table",
	"ability_Sloth_R_Bell.distanceToMaxTime":                     "the fall's time, handed over in a table",
	"ability_Sloth_R_Bell.maximumAdditionalTime":                 "the fall's time, handed over in a table",
	"ability_Sloth_R_Bell.minimumBellDropTime":                   "the fall's time, handed over in a table",
	"ability_SnowQueen_W_Forcefield.iceShardGenerationRate":      "against the time since the last charge, and a duration in a table",
	"modifier_Alpha_Q_Shield.damageCoefficient":                  "the shield left against the damage",
	"modifier_BloodMage_E_Shield.shieldCoefficient":              "the shield left against nil, the damage and its most",
	"modifier_BloodMage_W_FriendlyHealthChecker.healthThreshold": "against the share of health",
	"modifier_BloodMage_W_LowHealthMarker.healthThreshold":       "against the share of health",
	"modifier_Doll_W_Shield.initialShieldValue":                  "the shield left against the damage and its most",
	"modifier_Doll_W_Shield.shieldCoefficient":                   "the shield left against the damage and its most",
	"modifier_Doll_W_Shield.tickingShieldValue":                  "the shield left against the damage and its most",
	"modifier_Dreamer_W_Shield.shieldCoefficient":                "the shield left against nil, the damage and its most",
	"modifier_Enforcer_Passive.healthThreshold":                  "against the share of health",
	"modifier_Enforcer_Passive_Buff.statBonus":                   "an amount of the attribute that is the highest",
	"modifier_Enforcer_W_Shield.nonShaperMultiplier":             "the shield left against nil, the damage and its most",
	"modifier_Enforcer_W_Shield.shieldCoefficient":               "the shield left against nil, the damage and its most",
	"modifier_KingOfMasks_Q_MinionHandler.damageCoefficient":     "the damage against a target's health",
	"modifier_LoreMaster_Q_DamageLink.fiveTargetDrop":            "a share of the damage, handed over in a table",
	"modifier_LoreMaster_Q_DamageLink.fourTargetDrop":            "a share of the damage, handed over in a table",
	"modifier_LoreMaster_Q_DamageLink.threeTargetDrop":           "a share of the damage, handed over in a table",
	"modifier_LoreMaster_Q_DamageLink.twoTargetDrop":             "a share of the damage, handed over in a table",
	"modifier_Paladin_E_MagicShield.shieldCoefficient":           "the shield left against what a second takes off it and the damage",
	"modifier_Savage_W_Teleport_Marker.radius":                   "against a distance less the shaper's own size",
	"modifier_Sculptor_W_Shield.shieldCoefficient":               "the shield left against the damage",
	"modifier_Sloth_Passive.powerPerMovespeedDifference":         "an amount of Power, rounded down",
	"modifier_SnowQueen_Passive.resourceRegenDelay":              "against the time since the last charge, and a duration in a table",
	"modifier_StatusEffect_Fear.maxFleeDist":                     "a random distance up to it",
	"modifier_StatusEffect_Fear.minFleeDist":                     "a random distance from it",
	"modifier_Weaver_R_Pin.pinRadius":                            "the engine pins the target within it",
}

// TestHandSettled: readNumbers hides no other use that counts, asks for equality or is unknown.
func TestHandSettled(t *testing.T) {
	g := gameScripts(t)
	for k, r := range readNumbers {
		script, name, _ := strings.Cut(k, ".")
		by := sortUses(keys(g.uses[tableKey{script, name}]))
		hides := r.refused == "" && len(by.counts)+len(by.switches)+len(by.others) > 0
		if _, ok := handSettled[k]; ok != hides {
			t.Errorf("%s: listed %v; counts %v, equality %v, unknown %v", k, ok, by.counts, by.switches, by.others)
		}
	}
	for k := range handSettled {
		if _, ok := readNumbers[k]; !ok {
			t.Errorf("%s isn't settled by hand", k)
		}
	}
}

// TestSingleNumbersLoaded: what SingleNumbers reads from the code is what each of the game's scripts holds after its
// main function ran, and no script's main function sets another script's number.
func TestSingleNumbersLoaded(t *testing.T) {
	g := gameScripts(t)
	compared := 0
	for _, name := range g.names {
		sc := g.scripts[name]
		for _, x := range SingleNumbers(sc.main) {
			if other := g.lower[strings.ToLower(x.Global)]; other != "" && other != name {
				t.Errorf("the main function of %s sets %s.%s", name, x.Global, x.Field)
			}
		}
		s, err := luac.Load(sc.chunk)
		if err != nil {
			if g.scope[name] {
				t.Errorf("%s: %v", name, err)
			}
			continue // a cinematic's or the tutorial's script registers nothing
		}
		for _, x := range sc.singles {
			compared++
			if v, ok := s.Field(x.Field).(float64); !ok || v != x.Value {
				t.Errorf("%s.%s: %v in the code, %v when it runs", name, x.Field, x.Value, s.Field(x.Field))
			}
		}
	}
	if compared != 3163 || len(g.rewritten) != 0 {
		t.Errorf("%d numbers compared; set again: %v", compared, g.rewritten)
	}
}

// TestScriptsGameNumbers (R4, R8, A5, A6): how many single numbers build 854 has and how they are decided; every one
// written back unchanged gives the same bytes, and every one changed changes that field alone: the other numbers, the
// tables, the nested functions and every other instruction stay, also where the constant is shared.
func TestScriptsGameNumbers(t *testing.T) {
	g := gameScripts(t)
	count := map[string]int{}
	total, changeable := 0, 0
	for _, n := range g.AbilityNumbers() {
		total++
		count[n.Kind+n.Refused]++
		if n.Changeable() {
			changeable++
			if n.Min >= n.Max || !n.Allows(n.Value) || len(n.Does) == 0 {
				t.Errorf("%+v", n)
			}
		} else if n.Reason == "" || n.Kind != "" {
			t.Errorf("%+v", n)
		}
	}
	want := map[string]int{KindRatio: 229, KindHasteRatio: 209, KindTime: 390, KindDistance: 190, KindSpeed: 105,
		KindDamage: 29, KindOther: 155, RefusedZero: 34, RefusedCount: 77, RefusedSwitch: 13, RefusedTooltip: 20,
		RefusedUnread: 114, RefusedUndecided: 21}
	if total != 1586 || changeable != 1307 || !reflect.DeepEqual(count, want) {
		t.Errorf("%d numbers, %d changeable: %v", total, changeable, count)
	}

	numbers, shared := 0, 0
	for _, name := range g.names {
		sc := g.scripts[name]
		xs := SingleNumbers(sc.main)
		if len(xs) == 0 {
			continue
		}
		same, err := luac.Parse(sc.chunk)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range xs {
			if _, err := SetNumber(same, x.Global, x.Field, x.Value); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
		if !bytes.Equal(luac.Dump(same), sc.chunk) {
			t.Errorf("%s: written back unchanged, the chunk differs", name)
		}
		all, _ := luac.Parse(sc.chunk)
		for _, x := range xs {
			numbers++
			k := luac.C(sc.main.Code[x.Set])
			for pc, i := range sc.main.Code {
				if pc != x.Set && (luac.Op(i) == luac.OpSetTable && luac.C(i) == k ||
					luac.Op(i) == luac.OpLoadK && luac.Bx(i) == k-luac.BitRK) {
					shared++
					break
				}
			}
			f, _ := luac.Parse(sc.chunk)
			v := x.Value*1.5 + 0.0625
			if _, err := SetNumber(f, x.Global, x.Field, v); err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if f, err = luac.Parse(luac.Dump(f)); err != nil {
				t.Errorf("%s.%s: %v", name, x.Field, err)
				continue
			}
			code := append([]uint32(nil), f.Code...)
			code[x.Set] = sc.main.Code[x.Set]
			if !reflect.DeepEqual(code, sc.main.Code) || !reflect.DeepEqual(f.Protos, sc.main.Protos) ||
				!reflect.DeepEqual(f.Constants[:len(sc.main.Constants)], sc.main.Constants) {
				t.Errorf("%s.%s: more than its instruction changed", name, x.Field)
			}
			for i, y := range SingleNumbers(f) {
				if w := xs[i]; y.Field != w.Field || (y.Field == x.Field && y.Value != float64(float32(v))) ||
					(y.Field != x.Field && y.Value != w.Value) {
					t.Errorf("%s.%s: %s is %v", name, x.Field, y.Field, y.Value)
				}
			}
			if _, err := SetNumber(all, x.Global, x.Field, v); err != nil {
				t.Errorf("%s: all its numbers at once: %v", name, err)
			}
		}
	}
	if shared < 100 {
		t.Errorf("only %d of %d numbers share their constant", shared, numbers)
	}
	t.Logf("%d single numbers in scope, %d changeable: %v; %d in every script, %d of them with a shared constant", total,
		changeable, count, numbers, shared)
}

// TestScriptsGameTmNumbers (R3): the fixture on the real copy: the variants hold the mod's numbers and nothing else
// differs from the base but the names.
func TestScriptsGameTmNumbers(t *testing.T) {
	g := gameScripts(t)
	m := checkGood(t, "interface4/tm_numbers")
	b, err := g.Build(m)
	if err != nil || Errors(b.Findings) != 0 || b.Totals.NumbersSet != 4 {
		t.Fatalf("%v %v", err, b.Findings)
	}
	p, err := dbpf.Parse(b.Package)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string]map[string]float64{}
	for i := range p.Entries {
		c, err := p.Read(p.Entries[i])
		if err != nil {
			t.Fatal(err)
		}
		s, err := luac.Load(c)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := luac.Parse(c)
		held[s.Name] = singlesOf(f)
	}
	for _, v := range b.Variants {
		want := singlesOf(g.scripts[v.Base].main)
		for _, n := range m.Abilities.Numbers {
			if n.Script == v.Base {
				want[n.Name] = *n.Value
			}
		}
		if !reflect.DeepEqual(held[v.Name], want) {
			t.Errorf("%s holds %v, want %v", v.Name, held[v.Name], want)
		}
	}
	if v, ok := b.ScriptVariant("ability_BloodMage_Q_Atonement"); !ok || held[v]["damageCoefficient"] != 1.2 || held[v]["projectileSpeed"] != 19 {
		t.Errorf("Viyana's Q: %q %v", v, held[v])
	}
}

// TestBuildModNumbers (R3, R5): BuildMod builds tm_numbers with its scripts' package, and builds nothing of a mod
// whose number the game's scripts refuse, every refusal among the findings. The versions of the mods without the
// member are the ones of the compiler before it (R1).
func TestBuildModNumbers(t *testing.T) {
	g, gs := realGame(t), gameScripts(t)
	b, sb, err := BuildMod(checkGood(t, "interface4/tm_numbers"), g, gs)
	if err != nil || b.Version == "" || Errors(b.Findings) != 0 || sb == nil {
		t.Fatalf("%v %+v", err, b.Findings)
	}
	m := checkGood(t, "interface4/tm_numbers")
	hundred, five := 100.0, 5.0
	m.Abilities.Numbers[0].Value = &hundred
	m.Abilities.Numbers = append(m.Abilities.Numbers, NumberChange{"ability_BloodMage_Q_Atonement", "healShots", &five})
	b, sb, err = BuildMod(m, g, gs)
	if err != nil || b.Version != "" || sb != nil || len(b.Findings) != 2 ||
		b.Findings[0].Rule != RuleNumberRange || b.Findings[1].Rule != RuleNumberRefused {
		t.Errorf("%v %+v", err, b)
	}
	for id, version := range map[string]string{
		"tm_maps":                "c1f312c4426776c90d8fe9e5303427221eb8f01e778dbb2e8bc66e8180f51a1a",
		"tm_ranks":               "68f97793ee2c90626daf1f13228280c599e54ec3479016b4b8aa6375031887f2",
		"tm_rules":               "e2468eda6a1ddfb636593776ba7d838ccc923e996527dc6ad58c7951ee78c7d2",
		"interface2/tm_economy":  "eca3b980e984024a656948ff5f2e5ac6b54f8ac836cab7fc7056593cef01a632",
		"interface3/tm_xpkinds":  "7f3a3fa83b43271fbd4d7de17d90ed76f442d1227ce0de05e27a2ea27a9b9b61",
		"permanent/tm_permanent": "92ca7b3ec63fa1ba96340c08e8fcae0efec5c4604b5af39a3ea2e344fcc28753",
	} {
		b, _, err := BuildMod(checkGood(t, id), g, gs)
		if err != nil || b.Version != version {
			t.Errorf("%s: version %s (%v), want %s", id, b.Version, err, version)
		}
	}
}
