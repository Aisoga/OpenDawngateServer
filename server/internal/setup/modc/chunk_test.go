package modc

import (
	"bytes"
	"reflect"
	"testing"

	"dawngate/server/internal/setup/luac"
)

// A small assembler for made-up chunks (no game script): the statements the game's scripts are compiled from, in
// the code the Lua 5.1 compiler gives for them.
type asm struct{ f *luac.Function }

func newAsm(params int) *asm {
	return &asm{&luac.Function{NumParams: byte(params), MaxStackSize: 16, IsVararg: 0}}
}

func (a *asm) k(v luac.Value) int {
	for i, c := range a.f.Constants {
		if c == v {
			return i
		}
	}
	a.f.Constants = append(a.f.Constants, v)
	return len(a.f.Constants) - 1
}

func (a *asm) emit(i ...uint32) *asm { a.f.Code = append(a.f.Code, i...); return a }
func (a *asm) rk(v luac.Value) int   { return a.k(v) | luac.BitRK }
func (a *asm) global(r int, name string) *asm {
	return a.emit(luac.ABx(luac.OpGetGlobal, r, a.k(name)))
}
func (a *asm) field(dst, obj int, key string) *asm {
	return a.emit(luac.ABC(luac.OpGetTable, dst, obj, a.rk(key)))
}

// api loads the function path "nX.Fn" into r.
func (a *asm) api(r int, path string) *asm {
	for i := range path {
		if path[i] == '.' {
			return a.global(r, path[:i]).field(r, r, path[i+1:])
		}
	}
	return a.global(r, path)
}

func (a *asm) call(r, nargs, nres int) *asm { return a.emit(luac.ABC(luac.OpCall, r, nargs+1, nres+1)) }

// spid puts nUtil.SPID(name) into r (uses r+1).
func (a *asm) spid(r int, name string) *asm {
	return a.api(r, "nUtil.SPID").emit(luac.ABx(luac.OpLoadK, r+1, a.k(name))).call(r, 1, 1)
}

// numTable is `global.field = {values}` (registers 0 and 1 on).
func (a *asm) numTable(global, field string, values ...float64) *asm {
	a.global(0, global).emit(luac.ABC(luac.OpNewTable, 1, luac.Int2fb(len(values)), 0))
	for i, v := range values {
		a.emit(luac.ABx(luac.OpLoadK, 2+i, a.k(float64(float32(v)))))
	}
	return a.emit(luac.ABC(luac.OpSetList, 1, len(values), 1), luac.ABC(luac.OpSetTable, 0, a.rk(field), 1))
}

// create is `global = nAbility.create()`.
func (a *asm) create(global string) *asm {
	return a.api(0, "nAbility.create").call(0, 0, 1).emit(luac.ABx(luac.OpSetGlobal, 0, a.k(global)))
}

// spidField is `global.field = nUtil.SPID(name)`.
func (a *asm) spidField(global, field, name string) *asm {
	return a.global(0, global).spid(1, name).emit(luac.ABC(luac.OpSetTable, 0, a.rk(field), 1))
}

// register is `nAbility.RegisterAbility(global)`.
func (a *asm) register(global string) *asm {
	return a.api(0, "nAbility.RegisterAbility").emit(luac.ABx(luac.OpLoadK, 1, a.k(global))).call(0, 1, 0)
}

// handler is `global[nAbilityFns.<name>] = function(p) <body> end`.
func (a *asm) handler(global, name string, body *asm) *asm {
	body.emit(luac.ABC(luac.OpReturn, 0, 1, 0))
	a.f.Protos = append(a.f.Protos, body.f)
	return a.global(0, global).api(1, "nAbilityFns."+name).
		emit(luac.ABx(luac.OpClosure, 2, len(a.f.Protos)-1), luac.ABC(luac.OpSetTable, 0, 1, 2))
}

func (a *asm) done() *luac.Function { a.emit(luac.ABC(luac.OpReturn, 0, 1, 0)); return a.f }

// The rank expressions of a handler (its context in register 0), into register r (uses r..r+3).
type rankExpr func(a *asm, r int)

func ownRank(a *asm, r int) { a.field(r, 0, "rank") }
func rankOf(script string) rankExpr {
	return func(a *asm, r int) {
		a.api(r, "nAbility.GetAbilityRank").field(r+1, 0, "myObjectID").spid(r+2, script).call(r, 2, 1)
	}
}
func stackCount(a *asm, r int) {
	a.api(r, "nModifier.GetStackCount").field(r+1, 0, "myObjectID").call(r, 1, 1)
}
func ctxRank(key string) rankExpr { return func(a *asm, r int) { a.field(r, 0, key) } }
func constRank(n float64) rankExpr {
	return func(a *asm, r int) { a.emit(luac.ABx(luac.OpLoadK, r, a.k(n))) }
}

// ranked is `nGameObject.TakeDamage(p.snapshot, p.myTargetID, nAbility.GetRankedValue(<script>.<field>, <rank>))`
// in a handler (the damage is TakeDamage's third argument, as in the game's scripts).
func (a *asm) ranked(script, field string, rank rankExpr) *asm {
	a.api(1, "nGameObject.TakeDamage").field(2, 0, "snapshot").field(3, 0, "myTargetID")
	a.api(4, "nAbility.GetRankedValue").global(5, script).field(5, 5, field)
	rank(a, 6)
	return a.call(4, 2, 1).call(1, 3, 0)
}

// rankedTo is `<fn>(nAbility.GetRankedValue(<script>.<field>, p.rank))` in a handler: a use the analysis can't
// classify (the rounding of a count or a continuous number).
func (a *asm) rankedTo(fn, script, field string) *asm {
	a.api(1, fn).api(2, "nAbility.GetRankedValue").global(3, script).field(3, 3, field)
	ownRank(a, 4)
	return a.call(2, 2, 1).call(1, 1, 0)
}

// request is `nModifier.RequestModifier(p.myObjectID, p.myObjectID, nUtil.SPID(mod), p.snapshot, <rank>)`.
func (a *asm) request(mod string, rank rankExpr) *asm {
	a.api(1, "nModifier.RequestModifier").field(2, 0, "myObjectID").emit(luac.ABC(luac.OpMove, 3, 2, 0)).
		spid(4, mod).field(5, 0, "snapshot")
	rank(a, 6)
	return a.call(1, 5, 0)
}

// query is `nModifier.GetFirstModifierByGUID(p.myObjectID, nUtil.SPID(mod))`.
func (a *asm) query(mod string) *asm {
	return a.api(1, "nModifier.GetFirstModifierByGUID").field(2, 0, "myObjectID").spid(3, mod).call(1, 2, 0)
}

// translate is a TranslateToken handler's body: `return nAbility.GetRankedValue(<script>.<field>, p.rank)`.
func translate(script, field string) *asm {
	a := newAsm(1)
	a.api(1, "nAbility.GetRankedValue").global(2, script).field(2, 2, field).field(3, 0, "rank").call(1, 2, 1)
	return a.emit(luac.ABC(luac.OpReturn, 1, 2, 0))
}

// TestChunkRewriter (R1): a table replaced by another count of entries keeps every jump on its instruction, the
// registers and sizes follow, renamed strings stay renamed, and the chunk parses and runs.
func TestChunkRewriter(t *testing.T) {
	a := newAsm(0).create("ability_Test_Q")
	// a forward jump across the table (to the instruction after it) and a jump back to it, each skipped by a TEST
	// (nil is not true), so the static targets are checked and the main function still sets the table
	a.emit(luac.ABC(luac.OpLoadNil, 9, 9, 0), luac.ABC(luac.OpTest, 9, 0, 1))
	jmpAt := len(a.f.Code)
	a.emit(luac.AsBx(luac.OpJmp, 0, 0)) // fixed below
	tableAt := len(a.f.Code)
	a.numTable("ability_Test_Q", "damage", 65, 115, 165, 215, 265)
	after := len(a.f.Code)
	a.f.Code[jmpAt] = luac.AsBx(luac.OpJmp, 0, after-(jmpAt+1))
	// the jump back
	a.emit(luac.ABC(luac.OpLoadNil, 9, 9, 0), luac.ABC(luac.OpTest, 9, 0, 1))
	a.emit(luac.AsBx(luac.OpJmp, 0, tableAt-(len(a.f.Code)+1)))
	a.numTable("ability_Test_Q", "range", 17.77)
	a.register("ability_Test_Q").handler("ability_Test_Q", "TranslateToken", translate("ability_Test_Q", "damage"))
	f := a.done()
	chunk := luac.Dump(f)
	g, err := luac.Parse(chunk)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(luac.Dump(g), chunk) {
		t.Fatal("parse and dump changed the made-up chunk")
	}
	tabs := NumberTables(g)
	if len(tabs) != 2 || tabs[0].Field != "damage" || len(tabs[0].Values) != 5 || tabs[1].Field != "range" {
		t.Fatalf("tables %+v", tabs)
	}
	if n := RenameStrings(g, map[string]string{"ability_Test_Q": "ability_Test_Q_mod_t"}); n != 2 {
		t.Fatalf("renamed %d constants, want 2 (the main function's and the handler's)", n)
	}
	old, err := SetNumberTable(g, "ability_Test_Q_mod_t", "damage", f32s(65, 105, 145, 185, 225, 265))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(old, f32s(65, 115, 165, 215, 265)) {
		t.Errorf("old %v", old)
	}
	// the forward jump still lands after the table, the backward one on the table's GETGLOBAL
	j := g.Code[jmpAt]
	if target := jmpAt + 1 + luac.SBx(j); target != after+1 {
		t.Errorf("forward jump lands on %d, want %d", target, after+1)
	}
	back := after + 1 + 2
	if target := back + 1 + luac.SBx(g.Code[back]); target != tableAt {
		t.Errorf("backward jump lands on %d, want %d", target, tableAt)
	}
	nt := g.Code[tableAt+1]
	if luac.Op(nt) != luac.OpNewTable || luac.Fb2int(luac.B(nt)) != 6 {
		t.Errorf("NEWTABLE %08x", nt)
	}
	if g.MaxStackSize < 2+6 {
		t.Errorf("MaxStackSize %d", g.MaxStackSize)
	}
	out := luac.Dump(g)
	s, err := luac.Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if s.Name != "ability_Test_Q_mod_t" {
		t.Errorf("registers %q", s.Name)
	}
	for rank, want := range []float64{65, 105, 145, 185, 225, 265, 265, 265} {
		p := luac.NewTable()
		p.Set("rank", float64(rank+1))
		if v, ok := s.Call("TranslateToken", p); !ok || v != want {
			t.Errorf("rank %d: %v (%v), want %v", rank+1, v, ok, want)
		}
	}
	if r := s.Field("range").(*luac.Table); r.Get(1.0) != float64(float32(17.77)) {
		t.Errorf("range %v", r.Get(1.0))
	}
	for _, bad := range [][]float64{nil, make([]float64, MaxTableEntries+1)} {
		if _, err := SetNumberTable(g, "ability_Test_Q_mod_t", "damage", bad); err == nil {
			t.Errorf("%d numbers accepted", len(bad))
		}
	}
	if _, err := SetNumberTable(g, "ability_Test_Q_mod_t", "nothing", []float64{1}); err == nil {
		t.Error("a missing table accepted")
	}
}
