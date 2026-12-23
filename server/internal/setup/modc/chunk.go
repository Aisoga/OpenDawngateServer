package modc

import (
	"fmt"
	"math"

	"dawngate/server/internal/setup/luac"
)

// The compiled-chunk rewriter (MOD3): a script variant is the shipped binary chunk of its base, rewritten (MOD0's
// verdict 4: a Lua clone can't rebind the base's handlers). The edits, each checked by luac.Parse afterwards:
//   - RenameStrings: string constants replaced by others (the registered name, the table's global, every handler's
//     `local self = <global>`, and the names of other scripts that have variants);
//   - SetNumberTable: one top-level number table `<global>.<field> = {n1, ..., nk}` replaced by another count of
//     numbers (the constructor's LOADKs, NEWTABLE's array size, SETLIST's count, MaxStackSize; the relative jumps
//     across the splice shift);
//   - SetNumber: one top-level single number `<global>.<field> = <number>` replaced by another (a new constant for its
//     SETTABLE: a constant that another instruction uses too keeps its value there).
//
// luac.Dump writes the result; a chunk that isn't edited comes back byte for byte (TestDumpRoundTripGame).

// MaxTableEntries is the most entries SetNumberTable writes: one SETLIST flush (LFIELDS_PER_FLUSH).
const MaxTableEntries = 50

// NumberTable is one top-level `<global>.<field> = {n1, ..., nk}` of a main function: GETGLOBAL rX "<global>",
// NEWTABLE rY, LOADK rY+1 .. rY+k (number constants), SETLIST rY k 1, SETTABLE rX "<field>" rY.
type NumberTable struct {
	Global, Field string
	NewTable      int // the pc of NEWTABLE
	SetList       int // the pc of SETLIST
	Values        []float64
}

// NumberTables lists main's top-level number tables in code order.
func NumberTables(main *luac.Function) []NumberTable {
	var out []NumberTable
	code := main.Code
	for pc := 1; pc < len(code); pc++ {
		if t, ok := numberTableAt(main, pc); ok {
			out = append(out, t)
		}
	}
	return out
}

func numberTableAt(f *luac.Function, pc int) (NumberTable, bool) {
	code := f.Code
	if pc < 1 || luac.Op(code[pc]) != luac.OpNewTable {
		return NumberTable{}, false
	}
	a := luac.A(code[pc])
	t := NumberTable{NewTable: pc}
	q := pc + 1
	for ; q < len(code) && luac.Op(code[q]) == luac.OpLoadK && luac.A(code[q]) == a+1+len(t.Values); q++ {
		v, ok := f.Constants[luac.Bx(code[q])].(float64)
		if !ok {
			return NumberTable{}, false
		}
		t.Values = append(t.Values, v)
	}
	n := len(t.Values)
	if n == 0 || q+1 >= len(code) {
		return NumberTable{}, false
	}
	sl, set, get := code[q], code[q+1], code[pc-1]
	if luac.Op(sl) != luac.OpSetList || luac.A(sl) != a || luac.B(sl) != n || luac.C(sl) != 1 {
		return NumberTable{}, false
	}
	if luac.Op(set) != luac.OpSetTable || luac.C(set) != a || luac.B(set) < luac.BitRK {
		return NumberTable{}, false
	}
	if luac.Op(get) != luac.OpGetGlobal || luac.A(get) != luac.A(set) {
		return NumberTable{}, false
	}
	field, ok1 := f.Constants[luac.B(set)-luac.BitRK].(string)
	global, ok2 := f.Constants[luac.Bx(get)].(string)
	if !ok1 || !ok2 {
		return NumberTable{}, false
	}
	t.Global, t.Field, t.SetList = global, field, q
	return t, true
}

// RenameStrings replaces every string constant that names a key of names by its value, in f and every nested
// function; the count of constants changed.
func RenameStrings(f *luac.Function, names map[string]string) int {
	n := 0
	for i, k := range f.Constants {
		if s, ok := k.(string); ok {
			if to, ok := names[s]; ok && to != s {
				f.Constants[i] = to
				n++
			}
		}
	}
	for _, p := range f.Protos {
		n += RenameStrings(p, names)
	}
	return n
}

// constIndex returns the index of the constant v in f, appending it when missing.
func constIndex(f *luac.Function, v any) int {
	for i, k := range f.Constants {
		if k == v {
			return i
		}
	}
	f.Constants = append(f.Constants, v)
	return len(f.Constants) - 1
}

// shiftJumps fixes, in code, the relative jumps for a splice that moves every instruction from pc cut on by delta.
// Only JMP, FORLOOP and FORPREP carry sBx targets in Lua 5.1; nothing jumps into a table constructor.
func shiftJumps(code []uint32, cut, delta int) {
	at := func(pc int) int {
		if pc >= cut {
			return pc + delta
		}
		return pc
	}
	for pc := range code {
		o := luac.Op(code[pc])
		if o != luac.OpJmp && o != luac.OpForLoop && o != luac.OpForPrep {
			continue
		}
		target := pc + 1 + luac.SBx(code[pc])
		code[pc] = luac.WithSBx(code[pc], at(target)-(at(pc)+1))
	}
}

// SetNumberTable replaces the numbers of the top-level `<global>.<field> = {...}` in main (the first one when it is
// set twice) by values (1 to MaxTableEntries numbers, stored as float32); it returns the old numbers.
func SetNumberTable(main *luac.Function, global, field string, values []float64) ([]float64, error) {
	var site *NumberTable
	for _, t := range NumberTables(main) {
		if t.Global == global && t.Field == field {
			site = &t
			break
		}
	}
	if site == nil {
		return nil, fmt.Errorf("modc: no %s.%s = {numbers} in the main function", global, field)
	}
	if len(values) == 0 || len(values) > MaxTableEntries {
		return nil, fmt.Errorf("modc: %s.%s: %d numbers (1 to %d)", global, field, len(values), MaxTableEntries)
	}
	a := luac.A(main.Code[site.NewTable])
	if a+1+len(values) > 250 {
		return nil, fmt.Errorf("modc: %s.%s needs register %d", global, field, a+len(values))
	}
	loads := make([]uint32, len(values))
	for i, v := range values {
		if math.IsNaN(v) || math.IsInf(float64(float32(v)), 0) {
			return nil, fmt.Errorf("modc: %s.%s: %v is no number a chunk holds", global, field, v)
		}
		loads[i] = luac.ABx(luac.OpLoadK, a+1+i, constIndex(main, float64(float32(v))))
	}
	old := site.Values
	start := site.NewTable + 1 // the first LOADK
	delta := len(values) - len(old)
	src := append([]uint32(nil), main.Code...)
	shiftJumps(src, start+len(old), delta)
	code := make([]uint32, 0, len(src)+delta)
	code = append(code, src[:start]...)
	code = append(code, loads...)
	code = append(code, src[start+len(old):]...)
	nt := code[site.NewTable]
	code[site.NewTable] = luac.ABC(luac.OpNewTable, a, luac.Int2fb(len(values)), luac.C(nt))
	sl := site.SetList + delta
	code[sl] = luac.ABC(luac.OpSetList, a, len(values), luac.C(code[sl]))
	main.Code = code
	if need := a + 1 + len(values); need > int(main.MaxStackSize) {
		main.MaxStackSize = byte(need)
	}
	return old, nil
}

// SingleNumber is one top-level `<global>.<field> = <number>` of a main function: GETGLOBAL rX "<global>",
// SETTABLE rX "<field>" <number constant>.
type SingleNumber struct {
	Global, Field string
	Set           int // the pc of SETTABLE
	Value         float64
}

// SingleNumbers lists main's top-level single numbers in code order, each field once: its last assignment, which is
// the one the game sees (main runs from top to bottom before anything reads the table). A field whose last assignment
// is no number constant is no single number. A main function that branches has none, nor has one that gives a table two
// names: which table an assignment changes couldn't be told.
func SingleNumbers(main *luac.Function) []SingleNumber {
	last := map[[2]string]int{} // the field → its index in out, -1: no number
	var out []SingleNumber
	regs := map[int]string{} // the register → the global it holds
	keys := map[int]string{} // the register → the string constant it holds
	forget := func(k [2]string) {
		if at, ok := last[k]; ok && at >= 0 {
			out[at].Set = -1 // assigned again further down
		}
		last[k] = -1
	}
	for pc := 0; pc < len(main.Code); pc++ {
		i := main.Code[pc]
		a := luac.A(i)
		switch luac.Op(i) {
		case luac.OpGetGlobal:
			delete(keys, a)
			regs[a], _ = main.Constants[luac.Bx(i)].(string)
		case luac.OpMove:
			from := luac.B(i)
			regs[a], keys[a] = regs[from], keys[from]
		case luac.OpLoadK:
			delete(regs, a)
			keys[a], _ = main.Constants[luac.Bx(i)].(string)
		case luac.OpSetTable:
			b, c := luac.B(i), luac.C(i)
			field := keys[b]
			if b >= luac.BitRK {
				field, _ = main.Constants[b-luac.BitRK].(string)
			}
			if regs[a] == "" || field == "" {
				continue
			}
			k := [2]string{regs[a], field}
			forget(k)
			if b < luac.BitRK || c < luac.BitRK {
				continue
			}
			if v, ok := main.Constants[c-luac.BitRK].(float64); ok {
				last[k] = len(out)
				out = append(out, SingleNumber{Global: regs[a], Field: field, Set: pc, Value: v})
			}
		case luac.OpSetGlobal:
			g, _ := main.Constants[luac.Bx(i)].(string)
			if regs[a] == g {
				continue
			}
			if regs[a] != "" {
				return nil
			}
			for k := range last { // another table from here on
				if k[0] == g {
					forget(k)
				}
			}
			for r, name := range regs {
				if name == g {
					delete(regs, r)
				}
			}
			regs[a] = g
		case luac.OpClosure:
			delete(regs, a)
			delete(keys, a)
			pc += int(main.Protos[luac.Bx(i)].NumUpvalues) // each upvalue's MOVE or GETUPVAL isn't run
		case luac.OpSetUpval, luac.OpSetList, luac.OpReturn:
			// no register written
		case luac.OpJmp, luac.OpForLoop, luac.OpForPrep, luac.OpTForLoop, luac.OpEq, luac.OpLt, luac.OpLe, luac.OpTest,
			luac.OpTestSet:
			return nil
		case luac.OpCall, luac.OpLoadNil, luac.OpVararg, luac.OpSelf:
			// these write more than register a: a statement's temporaries all lie at a and above
			for r := range regs {
				if r >= a {
					delete(regs, r)
				}
			}
			for r := range keys {
				if r >= a {
					delete(keys, r)
				}
			}
		default:
			delete(regs, a)
			delete(keys, a)
		}
	}
	n := 0
	for _, x := range out {
		if x.Set >= 0 {
			out[n] = x
			n++
		}
	}
	return out[:n]
}

// SetNumber replaces the number of the top-level `<global>.<field> = <number>` in main (its last assignment, as
// SingleNumbers gives it) by value, stored as float32; it returns the old number. The instruction gets a constant of
// its own (or an equal one main already holds), so every other instruction keeps the number it has.
func SetNumber(main *luac.Function, global, field string, value float64) (float64, error) {
	for _, x := range SingleNumbers(main) {
		if x.Global != global || x.Field != field {
			continue
		}
		if math.IsNaN(value) || math.IsInf(float64(float32(value)), 0) {
			return 0, fmt.Errorf("modc: %s.%s: %v is no number a chunk holds", global, field, value)
		}
		k := constIndex(main, float64(float32(value)))
		if k >= luac.BitRK {
			return 0, fmt.Errorf("modc: %s.%s: constant %d, an instruction names %d at most", global, field, k, luac.BitRK-1)
		}
		i := main.Code[x.Set]
		main.Code[x.Set] = luac.ABC(luac.OpSetTable, luac.A(i), luac.B(i), luac.BitRK+k)
		return x.Value, nil
	}
	return 0, fmt.Errorf("modc: no %s.%s = <number> in the main function", global, field)
}
