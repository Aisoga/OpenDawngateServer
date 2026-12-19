package modctest

import (
	"sort"
	"strings"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/pytext"
)

// The made-up ServerData.package (MODGLUE): compiled Lua chunks for the made-up shapers' ability members, in the
// code shapes the Lua 5.1 compiler gives the game's scripts (the statements MOD3's analysis reads), so a mod with an
// abilities block builds script variants on the made-up copy. Nothing in it comes from the game.
//
//   - ability_Alpha_Q: damage {65,115,165,215,265} read by its own rank; it requests modifier_Alpha_Q_Burn with its
//     rank (that one's tick {10,...,50} by the same rank).
//   - ability_Alpha_W: one one-entry table (untouched: W keeps the base's key).
//   - ability_Alpha_E: cooldown {8,...,4}, the engine's per-rank field without a Lua reader.
//   - ability_Alpha_R: damage {45,75,105} by its own rank.
//   - ability_Alpha_Basic, modifier_Alpha_Passive, ability_Doll_Basic: no number table.
//   - ability_Doll_Q: damage {10,...,50} by its own rank.
//   - condition_Alpha_QReady: no PlayerClass starts it; it asks about ability_Alpha_Q (a reference from outside).
const (
	ServerData      = "ServerData.package"
	scriptType      = 0x3681D755 // FNV-1 "lua"
	groupAbilities  = 0x7153BBB1 // FNV-1 "abilities"
	groupModifiers  = 0xFC0FF8F5 // the modifiers' group of the game's ServerData.package
	groupConditions = 0x0C0FF8F5 // made up
)

type asm struct{ f *luac.Function }

func newAsm(params int) *asm {
	return &asm{&luac.Function{NumParams: byte(params), MaxStackSize: 16}}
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
	mod, fn, _ := strings.Cut(path, ".")
	return a.global(r, mod).field(r, r, fn)
}

func (a *asm) call(r, nargs, nres int) *asm { return a.emit(luac.ABC(luac.OpCall, r, nargs+1, nres+1)) }

// spid puts nUtil.SPID(name) into r (uses r+1).
func (a *asm) spid(r int, name string) *asm {
	return a.api(r, "nUtil.SPID").emit(luac.ABx(luac.OpLoadK, r+1, a.k(name))).call(r, 1, 1)
}

// numTable is `global.field = {values}`.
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

// ranked is `nGameObject.TakeDamage(nAbility.GetRankedValue(<script>.<field>, p.rank))` in a handler.
func (a *asm) ranked(script, field string) *asm {
	a.api(1, "nGameObject.TakeDamage").api(2, "nAbility.GetRankedValue").global(3, script).field(3, 3, field)
	a.field(4, 0, "rank")
	return a.call(2, 2, 1).call(1, 1, 0)
}

// request is `nModifier.RequestModifier(p.myObjectID, p.myObjectID, nUtil.SPID(mod), p.snapshot, p.rank)`.
func (a *asm) request(mod string) *asm {
	a.api(1, "nModifier.RequestModifier").field(2, 0, "myObjectID").emit(luac.ABC(luac.OpMove, 3, 2, 0)).
		spid(4, mod).field(5, 0, "snapshot").field(6, 0, "rank")
	return a.call(1, 5, 0)
}

// query is `nModifier.GetFirstModifierByGUID(p.myObjectID, nUtil.SPID(name))`.
func (a *asm) query(name string) *asm {
	return a.api(1, "nModifier.GetFirstModifierByGUID").field(2, 0, "myObjectID").spid(3, name).call(1, 2, 0)
}

// script is a made-up script: create, its tables, register, one Tick handler.
func script(name string, tables func(a *asm), tick func(a *asm)) *luac.Function {
	a := newAsm(0).create(name)
	if tables != nil {
		tables(a)
	}
	a.register(name)
	body := newAsm(1)
	if tick != nil {
		tick(body)
	}
	return a.handler(name, "Tick", body).done()
}

// Scripts are the made-up scripts by name.
func Scripts() map[string]*luac.Function {
	q, burn, r := "ability_Alpha_Q", "modifier_Alpha_Q_Burn", "ability_Alpha_R"
	dq := "ability_Doll_Q"
	return map[string]*luac.Function{
		q: script(q, func(a *asm) { a.numTable(q, "damage", 65, 115, 165, 215, 265) },
			func(a *asm) { a.ranked(q, "damage").request(burn) }),
		burn: script(burn, func(a *asm) { a.numTable(burn, "tick", 10, 20, 30, 40, 50) },
			func(a *asm) { a.ranked(burn, "tick") }),
		"ability_Alpha_W": script("ability_Alpha_W", func(a *asm) { a.numTable("ability_Alpha_W", "radius", 3) }, nil),
		"ability_Alpha_E": script("ability_Alpha_E", func(a *asm) { a.numTable("ability_Alpha_E", "cooldown", 8, 7, 6, 5, 4) },
			nil),
		r:                        script(r, func(a *asm) { a.numTable(r, "damage", 45, 75, 105) }, func(a *asm) { a.ranked(r, "damage") }),
		"ability_Alpha_Basic":    script("ability_Alpha_Basic", nil, nil),
		"modifier_Alpha_Passive": script("modifier_Alpha_Passive", nil, nil),
		"ability_Doll_Basic":     script("ability_Doll_Basic", nil, nil),
		dq: script(dq, func(a *asm) { a.numTable(dq, "damage", 10, 20, 30, 40, 50) },
			func(a *asm) { a.ranked(dq, "damage") }),
		"condition_Alpha_QReady": script("condition_Alpha_QReady", nil, func(a *asm) { a.query(q) }),
	}
}

// ServerDataPackage is the made-up ServerData.package: the scripts under their keys (the FNV-1 of the lower-cased
// name), sorted by group and key.
func ServerDataPackage() []byte {
	var entries []dbpf.NewEntry
	for name, f := range Scripts() {
		group := uint32(groupAbilities)
		switch {
		case strings.HasPrefix(name, "modifier_"):
			group = groupModifiers
		case strings.HasPrefix(name, "condition_"):
			group = groupConditions
		}
		entries = append(entries, dbpf.NewEntry{Type: scriptType, Group: group,
			Instance: uint64(pytext.FNV1([]byte(strings.ToLower(name)))), Data: luac.Dump(f)})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Group != entries[j].Group {
			return entries[i].Group < entries[j].Group
		}
		return entries[i].Instance < entries[j].Instance
	})
	return dbpf.WritePackage(entries)
}
