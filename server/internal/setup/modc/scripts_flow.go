package modc

import (
	"sort"
	"strconv"
	"strings"

	"dawngate/server/internal/setup/luac"
)

// The static analysis behind the resampling rule (MOD3, R3): which rank indexes which number table. It runs over
// the game's compiled chunks, never over decompiled text: an abstract interpretation of every function of a script
// (basic blocks, for each register the set of the values it may hold, upvalues through CLOSURE, the script's own
// helper functions with the values their callers pass, the handler context's fields across handlers, the script
// tables' fields across scripts), repeated until nothing grows. What it records:
//   - a read of a number table (nAbility.GetRankedValue(t, i) or t[i]) with the values its index may have;
//   - a table that escapes (passed to another call, stored, returned, its length read): what reads it is unknown;
//   - a call that names another script (nUtil.SPID("name"), the name, the script's table) with the rank-like values
//     among its arguments (RequestModifier's fifth argument, a constant there included);
//   - where a value read from a number table goes (the rounding of a count or a continuous number): the API call and argument it is passed to, a
//     comparison, a tooltip token, ... (flowWorld.uses; arithmetic and math.min/max/abs carry the value on).

// vkind is the kind of an abstract value.
type vkind uint8

const (
	kOther         vkind = iota // a value the analysis doesn't follow (nil, a bool, a new table, a computed number)
	kNum                        // a number constant n
	kStr                        // a string constant s that names no script
	kGlobal                     // a global that is no script, or a field path of one ("nAbility.GetRankedValue")
	kScript                     // the table of script s
	kTable                      // script s's top-level number table t
	kRef                        // a reference to script s: its name, or nUtil.SPID of it
	kClosure                    // a function of this script (s: its proto id)
	kCtx                        // a handler's context table
	kRank                       // the context's rank
	kRankOf                     // nAbility.GetAbilityRank of script s
	kRankOfUnknown              // a rank the analysis can't place (s says which)
	kLevel                      // nGameObject.GetPlayerLevel
	kArith                      // arithmetic on a rank
	kCtxField                   // the context's field s that no handler of the script sets (the engine's)
	kResult                     // the result of calling s
	kField                      // script s's field t, set to nothing the analysis follows
	kList                       // a table the script builds (s: where), holding the values flowWorld.lists has
	kValue                      // a value read from script s's number table t (or arithmetic on one): its uses are recorded
)

type val struct {
	k    vkind
	s, t string
	n    float64
}

// vset is a set of abstract values.
type vset map[val]struct{}

func one(v val) vset { return vset{v: {}} }

// add merges b into *a; whether *a grew.
func (a *vset) add(b vset) bool {
	grew := false
	for v := range b {
		if _, ok := (*a)[v]; !ok {
			if *a == nil {
				*a = vset{}
			}
			(*a)[v] = struct{}{}
			grew = true
		}
	}
	return grew
}

func (a vset) has(k vkind) bool {
	for v := range a {
		if v.k == k {
			return true
		}
	}
	return false
}

func (a vset) sorted() []val {
	out := make([]val, 0, len(a))
	for v := range a {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		x, y := out[i], out[j]
		if x.k != y.k {
			return x.k < y.k
		}
		if x.s != y.s {
			return x.s < y.s
		}
		if x.t != y.t {
			return x.t < y.t
		}
		return x.n < y.n
	})
	return out
}

// rankLike tells whether a value is a rank of some kind (the requests' rank arguments).
func rankLike(v val) bool {
	switch v.k {
	case kRank, kRankOf, kRankOfUnknown, kArith:
		return true
	case kCtxField:
		return strings.Contains(strings.ToLower(v.s), "rank")
	}
	return false
}

// tableKey names a number table.
type tableKey struct{ Script, Field string }

// readEvent is one read of a number table: the reader script and the values the index may have.
type readEvent struct {
	reader string
	table  tableKey
	index  vset
}

// callEvent is a call that names script target, with the rank-like values among its arguments.
type callEvent struct {
	caller, target, fn string
	ranks              vset
	constRank          []float64 // RequestModifier's fifth argument, when it is a constant
}

// flowWorld is the state every script's analysis shares.
type flowWorld struct {
	scripts   map[string]*script           // by name
	tables    map[tableKey]bool            // every top-level number table
	fieldVals map[string]map[string]vset   // script → field → the values stored
	changed   bool                         // a pass grew something
	collect   bool                         // the final pass: record events
	reads     []readEvent                  // (collect)
	escapes   map[tableKey]map[string]bool // table → how it escapes (collect)
	calls     []callEvent                  // (collect)
	flows     map[string]*scriptFlow       // by script
	lists     map[string]vset              // a built table (kList's s) → the values stored in it
	lower     map[string]string            // a lower-cased script name → the script's name
	untraced  map[string]int               // script → its GetRankedValue calls on a value that may be no number table (collect)
	uses      map[tableKey]map[string]bool // table or single number → where its values go (collect; valueUse's texts)

	// the single numbers (numbers.go): a read of one gives its number and, beside it, a kValue that carries its uses;
	// the tables' decisions don't see that tag (dropSingles)
	singles     map[tableKey]bool
	singleReads map[tableKey]map[string]bool // → the scripts that read it (collect)
	rewritten   map[tableKey]map[string]bool // → the scripts that set it beside its own main function (collect)
	fieldReads  map[tableKey]bool            // the fields of scripts' tables that some script reads (tables and numbers aside)
}

// The uses of a table's values that are not an API call's argument (a call's is "<fn> argument <i>", from 1).
const (
	useTooltip  = "a tooltip token"        // stored in the context's translatedToken
	useCompared = "compared"               // an operand of < or <=
	useEqual    = "compared for equality"  // an operand of ==
	useLoop     = "a loop's bounds"        // a numeric for's start, limit or step
	useReturned = "returned to the engine" // a handler's return value
	useGlobal   = "stored in a global"
	useText     = "joined into a text"
	useUnknown  = "passed to a function the analysis can't name"

	usePrefixTimes   = "multiplied by "     // ... an attribute (nAttributeType.Power) or the level; single numbers only
	usePrefixAgainst = "compared with "     // ... an API call's result (nVector.distance); single numbers only
	usePrefixReturns = "the result of its " // ... handler (nModifierFns.ModifyDamageFinal); single numbers only
	usePrefixKept    = "kept in "           // ... a field no script reads, or one the engine reads; single numbers only
	useIndex         = "an index"           // t[number]; single numbers only
	useUntraced      = "a value the analysis can't trace"
)

// useOf is the use text of an API call's argument i (0-based).
func useOf(fn string, i int) string { return fn + " argument " + strconv.Itoa(i+1) }

// attributeAmount are the API functions that change an attribute, with the index of their amount argument; the
// attribute's type (nAttributeType.Power) is the argument before it.
var attributeAmount = map[string]int{"nAttribute.AddAttributeModifier": 2, "nAttribute.AttributeInterpolate": 3}

// attributeValue are the API functions that give an attribute's value: their second argument names it.
var attributeValue = map[string]bool{"nAttribute.GetAttributeValue": true, "nAttribute.GetDerivedAttributeValue": true,
	"nAttribute.GetBaseAttributeValue": true}

// passThrough are the API functions whose result carries their arguments' values (math.min(n, t + 1) is still t's).
var passThrough = map[string]bool{"math.min": true, "math.max": true, "math.abs": true}

// addKey adds v to the set at k.
func addKey(m map[tableKey]map[string]bool, k tableKey, v string) {
	if m[k] == nil {
		m[k] = map[string]bool{}
	}
	m[k][v] = true
}

// isSingle tells whether v is the tag of a single number (not of a number table).
func (w *flowWorld) isSingle(v val) bool { return v.k == kValue && w.singles[tableKey{v.s, v.t}] }

// dropSingles is vs without the single numbers' tags: their numbers (kNum) stay.
func (w *flowWorld) dropSingles(vs vset) vset {
	out := vset{}
	for v := range vs {
		if !w.isSingle(v) {
			out[v] = struct{}{}
		}
	}
	return out
}

// useSingles is use for the single numbers in vs only.
func (fl *scriptFlow) useSingles(vs vset, how string) {
	if !fl.w.collect {
		return
	}
	for v := range fl.expand(vs) {
		if fl.w.isSingle(v) {
			addKey(fl.w.uses, tableKey{v.s, v.t}, how)
		}
	}
}

// multiplied records what the single numbers in x are multiplied by, when y is an attribute's value or the level.
func (fl *scriptFlow) multiplied(x, y vset) {
	for v := range y {
		switch {
		case v.k == kResult && v.t != "":
			fl.useSingles(x, usePrefixTimes+v.t)
		case v.k == kLevel:
			fl.useSingles(x, usePrefixTimes+"the level")
		}
	}
}

// compared records that x is compared with y (how: useCompared or useEqual). For a single number it also records the
// API calls whose results it is compared with, and a comparison with 0 alone ("is there any of the shield left?") is
// no equality test of the number.
func (fl *scriptFlow) compared(x, y vset, how string) {
	fl.use(fl.w.dropSingles(x), how)
	_, zero := y[val{k: kNum}]
	if how == useEqual && zero && len(y) == 1 {
		how = useCompared
	}
	fl.useSingles(x, how)
	for v := range y {
		switch {
		case v.k == kResult && v.s != "?":
			fl.useSingles(x, usePrefixAgainst+v.s)
		case v.k == kResult, v.k == kCtxField, v.k == kField, v.k == kOther && !y.has(kValue):
			// (an operand that is another number of the scripts, or arithmetic on one, has its tag beside kOther)
			fl.useSingles(x, usePrefixAgainst+useUntraced)
		}
	}
}

// returned records that vs is what the function id gives back; a handler's result goes to the engine, that of a function
// no call of the script was seen to make to whoever got the function.
func (fl *scriptFlow) returned(id string, vs vset) {
	cur := fl.returns[id]
	fl.grow(&cur, vs)
	fl.returns[id] = cur
	switch {
	case !fl.handlers[id]:
		if !fl.called[id] && id != "m" {
			fl.useSingles(vs, useUnknown)
		}
	case fl.tooltips[id]:
		fl.escape(vs, useReturned)
		fl.use(vs, useTooltip)
	default:
		fl.escape(vs, useReturned)
		fl.use(vs, useReturned)
		fl.useSingles(vs, usePrefixReturns+fl.handlerNames[id])
	}
}

// use records that the values of the number tables in vs (kValue) go to how.
func (fl *scriptFlow) use(vs vset, how string) {
	if !fl.w.collect {
		return
	}
	for v := range fl.expand(vs) {
		if v.k == kValue {
			tk := tableKey{v.s, v.t}
			if fl.w.uses[tk] == nil {
				fl.w.uses[tk] = map[string]bool{}
			}
			fl.w.uses[tk][how] = true
		}
	}
}

// values is the kValue members of vs.
func values(vs vset) vset {
	var out vset
	for v := range vs {
		if v.k == kValue {
			if out == nil {
				out = vset{}
			}
			out[v] = struct{}{}
		}
	}
	return out
}

// scriptFlow is one script's analysis state.
type scriptFlow struct {
	w        *flowWorld
	sc       *script
	protos   map[string]*luac.Function
	params   map[string][]vset
	upvals   map[string][]vset
	returns  map[string]vset
	ctx      map[string]vset
	helpers  map[string]string // a global function's name → its proto id
	handlers map[string]bool
	tooltips map[string]bool // the handlers set as nAbilityFns.TranslateToken (their return is the tooltip's)

	handlerNames map[string]string // a handler's proto id → its key (nModifierFns.ModifyDamageFinal)
	called       map[string]bool   // the functions of the script it calls itself
	ctxReads     map[string]bool   // the context's fields the script reads
}

func newFlow(w *flowWorld, sc *script) *scriptFlow {
	fl := &scriptFlow{w: w, sc: sc, protos: map[string]*luac.Function{}, params: map[string][]vset{},
		upvals: map[string][]vset{}, returns: map[string]vset{}, ctx: map[string]vset{}, helpers: map[string]string{},
		handlers: map[string]bool{}, tooltips: map[string]bool{}, handlerNames: map[string]string{},
		called: map[string]bool{}, ctxReads: map[string]bool{}}
	var walk func(id string, f *luac.Function)
	walk = func(id string, f *luac.Function) {
		fl.protos[id] = f
		fl.params[id] = make([]vset, f.NumParams)
		fl.upvals[id] = make([]vset, f.NumUpvalues)
		for i, p := range f.Protos {
			walk(id+"."+strconv.Itoa(i), p)
		}
	}
	walk("m", sc.main)
	return fl
}

func (fl *scriptFlow) grow(dst *vset, src vset) {
	if dst.add(src) {
		fl.w.changed = true
	}
}

// constVal is the abstract value of a constant.
func (fl *scriptFlow) constVal(c luac.Value) val {
	switch x := c.(type) {
	case float64:
		return val{k: kNum, n: x}
	case string:
		// nUtil.SPID hashes the lower-cased name, so a reference may differ in case from the script's global
		// (ability_LoreMaster_W_BuddyBooks names ability_Loremaster_W_BuddyBooks)
		if n, ok := fl.w.lower[strings.ToLower(x)]; ok {
			return val{k: kRef, s: n}
		}
		return val{k: kStr, s: x}
	}
	return val{k: kOther}
}

// pass analyses every function of the script once (each to its own fixed point under the current shared state).
func (fl *scriptFlow) pass() {
	ids := make([]string, 0, len(fl.protos))
	for id := range fl.protos {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		fl.runProto(id)
	}
}

// successors of the instruction at pc (pc after a CLOSURE's pseudo-instructions handled by the caller).
func successors(f *luac.Function, pc int) []int {
	i := f.Code[pc]
	switch luac.Op(i) {
	case luac.OpJmp, luac.OpForPrep:
		return []int{pc + 1 + luac.SBx(i)}
	case luac.OpForLoop:
		return []int{pc + 1 + luac.SBx(i), pc + 1}
	case luac.OpEq, luac.OpLt, luac.OpLe, luac.OpTest, luac.OpTestSet, luac.OpTForLoop:
		return []int{pc + 1, pc + 2}
	case luac.OpLoadBool:
		if luac.C(i) != 0 {
			return []int{pc + 2}
		}
	case luac.OpReturn:
		return nil
	case luac.OpClosure:
		return []int{pc + 1 + int(f.Protos[luac.Bx(i)].NumUpvalues)}
	}
	return []int{pc + 1}
}

// blocks returns the leaders of f's basic blocks, sorted.
func blocks(f *luac.Function) []int {
	lead := map[int]bool{0: true}
	for pc := 0; pc < len(f.Code); pc++ {
		i := f.Code[pc]
		s := successors(f, pc)
		o := luac.Op(i)
		if o == luac.OpClosure {
			pc += int(f.Protos[luac.Bx(i)].NumUpvalues)
			continue
		}
		if len(s) != 1 || s[0] != pc+1 {
			for _, t := range s {
				lead[t] = true
			}
			lead[pc+1] = true
		}
	}
	out := make([]int, 0, len(lead))
	for pc := range lead {
		if pc >= 0 && pc < len(f.Code) {
			out = append(out, pc)
		}
	}
	sort.Ints(out)
	return out
}

type regs []vset

func (r regs) clone() regs {
	out := make(regs, len(r))
	for i, s := range r {
		if len(s) > 0 {
			c := make(vset, len(s))
			for v := range s {
				c[v] = struct{}{}
			}
			out[i] = c
		}
	}
	return out
}

// runProto analyses one function to its fixed point; on the collect pass it then records its events.
func (fl *scriptFlow) runProto(id string) {
	f := fl.protos[id]
	if len(f.Code) == 0 {
		return
	}
	leaders := blocks(f)
	isLeader := map[int]bool{}
	for _, l := range leaders {
		isLeader[l] = true
	}
	n := int(f.MaxStackSize) + 2
	in := map[int]regs{}
	entry := make(regs, n)
	for i, p := range fl.params[id] {
		if i < n {
			entry[i] = p
		}
	}
	if fl.handlers[id] && n > 0 {
		entry[0] = one(val{k: kCtx})
	}
	in[0] = entry.clone()
	work := []int{0}
	queued := map[int]bool{0: true}
	collect := fl.w.collect
	fl.w.collect = false
	for len(work) > 0 {
		b := work[0]
		work = work[1:]
		queued[b] = false
		fl.runBlock(id, f, b, in[b].clone(), isLeader, func(succ int, out regs) {
			cur, ok := in[succ]
			grew := !ok
			if !ok {
				cur = make(regs, n)
			}
			for i := range out {
				if cur[i].add(out[i]) {
					grew = true
				}
			}
			in[succ] = cur
			if grew && !queued[succ] {
				queued[succ] = true
				work = append(work, succ)
			}
		})
	}
	fl.w.collect = collect
	if collect {
		for _, b := range leaders {
			if st, ok := in[b]; ok {
				fl.runBlock(id, f, b, st.clone(), isLeader, func(int, regs) {})
			}
		}
	}
}

// runBlock steps through the block at b; out is called with each successor's state.
func (fl *scriptFlow) runBlock(id string, f *luac.Function, b int, r regs, isLeader map[int]bool, out func(int, regs)) {
	top := 0
	for pc := b; pc < len(f.Code); {
		next := fl.step(id, f, pc, r, &top)
		succ := successors(f, pc)
		if len(succ) == 1 && succ[0] == next && next < len(f.Code) && !isLeader[next] {
			pc = next
			continue
		}
		for _, s := range succ {
			if s >= 0 && s < len(f.Code) {
				out(s, r)
			}
		}
		return
	}
}

func (fl *scriptFlow) rk(f *luac.Function, r regs, x int) vset {
	if x&luac.BitRK != 0 {
		return one(fl.constVal(f.Constants[x&0xFF]))
	}
	if x < len(r) {
		return r[x]
	}
	return nil
}

func set(r regs, a int, v vset) {
	if a < len(r) {
		r[a] = v
	}
}

var otherSet = one(val{k: kOther})

// index is GETTABLE's abstract result (and records reads of number tables).
func (fl *scriptFlow) index(base, key vset) vset {
	res := vset{}
	fl.useSingles(key, useIndex)
	for b := range base {
		switch b.k {
		case kGlobal:
			for k := range key {
				if k.k == kStr {
					res[val{k: kGlobal, s: b.s + "." + k.s}] = struct{}{}
				} else {
					res[val{k: kOther}] = struct{}{}
				}
			}
		case kScript:
			for k := range key {
				ks := k.s
				if k.k != kStr && k.k != kRef {
					res[val{k: kOther}] = struct{}{}
					continue
				}
				tk := tableKey{b.s, ks}
				if !fl.w.fieldReads[tk] {
					fl.w.fieldReads[tk], fl.w.changed = true, true
				}
				if fl.w.tables[tk] {
					res[val{k: kTable, s: b.s, t: ks}] = struct{}{}
				} else if fv := fl.w.fieldVals[b.s][ks]; len(fv) > 0 {
					res.add(fv)
					if fl.w.singles[tk] {
						res[val{k: kValue, s: b.s, t: ks}] = struct{}{}
						if fl.w.collect {
							addKey(fl.w.singleReads, tk, fl.sc.name)
						}
					}
				} else {
					res[val{k: kField, s: b.s, t: ks}] = struct{}{}
				}
			}
		case kTable:
			fl.read(tableKey{b.s, b.t}, key)
			res[val{k: kOther}] = struct{}{}
			res[val{k: kValue, s: b.s, t: b.t}] = struct{}{}
		case kCtx:
			for k := range key {
				switch {
				case k.k == kStr && k.s == "rank":
					res[val{k: kRank}] = struct{}{}
					res.add(fl.ctx["rank"])
				case k.k == kStr:
					if !fl.ctxReads[k.s] {
						fl.ctxReads[k.s], fl.w.changed = true, true
					}
					if c := fl.ctx[k.s]; len(c) > 0 {
						res.add(c)
					} else {
						res[val{k: kCtxField, s: k.s}] = struct{}{}
					}
				default:
					res[val{k: kOther}] = struct{}{}
				}
			}
		case kList:
			res.add(fl.w.lists[b.s])
			res[val{k: kOther}] = struct{}{}
		case kResult:
			for k := range key {
				if k.k == kStr && strings.Contains(strings.ToLower(k.s), "rank") {
					res[val{k: kRankOfUnknown, s: "the " + k.s + " of " + b.s + "'s result"}] = struct{}{}
				} else {
					res[val{k: kOther}] = struct{}{}
				}
			}
		default:
			res[val{k: kOther}] = struct{}{}
		}
	}
	return res
}

// store adds the values vs to every built table in tables.
func (fl *scriptFlow) store(tables, vs vset) {
	for t := range tables {
		if t.k == kList {
			cur := fl.w.lists[t.s]
			fl.grow(&cur, vs)
			fl.w.lists[t.s] = cur
		}
	}
}

// expand is vs with the values of the built tables in it (and of the tables in those).
func (fl *scriptFlow) expand(vs vset) vset {
	out := vset{}
	seen := map[string]bool{}
	var walk func(vs vset)
	walk = func(vs vset) {
		for v := range vs {
			out[v] = struct{}{}
			if v.k == kList && !seen[v.s] {
				seen[v.s] = true
				walk(fl.w.lists[v.s])
			}
		}
	}
	walk(vs)
	return out
}

func (fl *scriptFlow) read(t tableKey, key vset) {
	if fl.w.collect {
		fl.w.reads = append(fl.w.reads, readEvent{reader: fl.sc.name, table: t, index: fl.w.dropSingles(key)})
	}
}

func (fl *scriptFlow) escape(vs vset, how string) {
	if !fl.w.collect {
		return
	}
	for v := range vs {
		if v.k == kTable {
			tk := tableKey{v.s, v.t}
			if fl.w.escapes[tk] == nil {
				fl.w.escapes[tk] = map[string]bool{}
			}
			fl.w.escapes[tk][how+" in "+fl.sc.name] = true
		}
	}
}

// arith is an arithmetic result: arithmetic on a rank, else a value the analysis doesn't follow; either way it
// carries the number tables' values among its operands (their uses are the result's).
func arith(xs ...vset) vset {
	res := otherSet
	for _, x := range xs {
		for v := range x {
			if rankLike(v) {
				res = one(val{k: kArith, s: "arithmetic on a rank"})
			}
		}
	}
	var tags vset
	for _, x := range xs {
		tags.add(values(x))
	}
	if len(tags) == 0 {
		return res
	}
	out := vset{}
	out.add(res)
	out.add(tags)
	return out
}

// step interprets the instruction at pc on r; the pc of the next instruction.
func (fl *scriptFlow) step(id string, f *luac.Function, pc int, r regs, top *int) int {
	i := f.Code[pc]
	a, b, c := luac.A(i), luac.B(i), luac.C(i)
	switch luac.Op(i) {
	case luac.OpMove:
		set(r, a, r[b])
	case luac.OpLoadK:
		set(r, a, one(fl.constVal(f.Constants[luac.Bx(i)])))
	case luac.OpLoadBool:
		set(r, a, otherSet)
	case luac.OpLoadNil:
		for x := a; x <= b; x++ {
			set(r, x, otherSet)
		}
	case luac.OpGetUpval:
		if b < len(fl.upvals[id]) {
			set(r, a, fl.upvals[id][b])
		} else {
			set(r, a, otherSet)
		}
	case luac.OpGetGlobal:
		name, _ := f.Constants[luac.Bx(i)].(string)
		switch {
		case fl.w.scripts[name] != nil:
			set(r, a, one(val{k: kScript, s: name}))
		case fl.helpers[name] != "":
			set(r, a, one(val{k: kClosure, s: fl.helpers[name]}))
		default:
			set(r, a, one(val{k: kGlobal, s: name}))
		}
	case luac.OpGetTable:
		key := fl.rk(f, r, c)
		var tagged []val
		if r[b].has(kTable) {
			// a number table indexed directly (t[i])
			for v := range r[b] {
				if v.k == kTable && !key.has(kStr) {
					fl.read(tableKey{v.s, v.t}, key)
					tagged = append(tagged, val{k: kValue, s: v.s, t: v.t})
				} else if v.k == kTable {
					fl.escape(one(v), "a field of it read")
				}
			}
		}
		base := vset{}
		for v := range r[b] {
			if v.k != kTable {
				base[v] = struct{}{}
			}
		}
		res := fl.index(base, key)
		if r[b].has(kTable) {
			res[val{k: kOther}] = struct{}{}
		}
		for _, v := range tagged {
			res[v] = struct{}{}
		}
		set(r, a, res)
	case luac.OpSetGlobal:
		name, _ := f.Constants[luac.Bx(i)].(string)
		for v := range r[a] {
			if v.k == kClosure && fl.helpers[name] != v.s {
				fl.helpers[name] = v.s
				fl.w.changed = true
			}
		}
		fl.escape(r[a], "stored in the global "+name)
		fl.use(r[a], useGlobal)
	case luac.OpSetUpval:
		if b < len(fl.upvals[id]) {
			fl.grow(&fl.upvals[id][b], r[a])
		}
	case luac.OpSetTable:
		key, v := fl.rk(f, r, b), fl.rk(f, r, c)
		fl.useSingles(key, useIndex)
		for t := range r[a] {
			switch t.k {
			case kScript:
				for k := range key {
					if k.k == kStr {
						tk := tableKey{t.s, k.s}
						if (id != "m" || t.s != fl.sc.name) && fl.w.collect && fl.w.singles[tk] {
							addKey(fl.w.rewritten, tk, fl.sc.name)
						}
						if _, engine := engineNumbers[strings.ToLower(k.s)]; engine || !fl.w.fieldReads[tk] {
							fl.useSingles(v, usePrefixKept+"the script's "+k.s)
						}
						m := fl.w.fieldVals[t.s]
						if m == nil {
							m = map[string]vset{}
							fl.w.fieldVals[t.s] = m
						}
						cur := m[k.s]
						fl.grow(&cur, v)
						m[k.s] = cur
					} else {
						fl.useSingles(v, usePrefixKept+"a field the analysis can't name")
					}
				}
				if t.s == fl.sc.name {
					tooltip := false
					for k := range key {
						for x := range v {
							if x.k == kClosure && k.k == kGlobal {
								fl.handlerNames[x.s] = k.s
							}
						}
						tooltip = tooltip || k.k == kGlobal && strings.HasSuffix(k.s, ".TranslateToken")
					}
					for x := range v {
						if x.k == kClosure && !fl.handlers[x.s] {
							fl.handlers[x.s] = true
							fl.w.changed = true
						}
						if x.k == kClosure && tooltip && !fl.tooltips[x.s] {
							fl.tooltips[x.s] = true
							fl.w.changed = true
						}
					}
				}
			case kCtx:
				for k := range key {
					if k.k == kStr && k.s == "translatedToken" {
						fl.use(v, useTooltip)
					}
					if k.k == kStr {
						cur := fl.ctx[k.s]
						fl.grow(&cur, v)
						fl.ctx[k.s] = cur
						if k.s != "translatedToken" && !fl.ctxReads[k.s] {
							fl.useSingles(v, usePrefixKept+"the context's "+k.s)
						}
					} else {
						fl.useSingles(v, usePrefixKept+"a field the analysis can't name")
					}
				}
			default:
				fl.escape(v, "stored in a table")
				fl.store(one(t), v)
				if t.k != kList {
					fl.use(v, "stored in a table the analysis can't follow")
				}
			}
		}
	case luac.OpNewTable:
		set(r, a, one(val{k: kList, s: fl.sc.name + "#" + id + "@" + strconv.Itoa(pc)}))
	case luac.OpSelf:
		obj := r[b]
		set(r, a+1, obj)
		set(r, a, fl.index(obj, fl.rk(f, r, c)))
	case luac.OpAdd, luac.OpSub, luac.OpMul, luac.OpDiv, luac.OpMod, luac.OpPow:
		x, y := fl.rk(f, r, b), fl.rk(f, r, c)
		fl.escape(x, "used in arithmetic")
		fl.escape(y, "used in arithmetic")
		if luac.Op(i) == luac.OpMul {
			fl.multiplied(x, y)
			fl.multiplied(y, x)
		}
		set(r, a, arith(x, y))
	case luac.OpUnm:
		set(r, a, arith(r[b]))
	case luac.OpNot:
		set(r, a, otherSet)
	case luac.OpConcat:
		for x := b; x <= c && x < len(r); x++ {
			fl.use(r[x], useText)
		}
		set(r, a, otherSet)
	case luac.OpEq:
		fl.compared(fl.rk(f, r, b), fl.rk(f, r, c), useEqual)
		fl.compared(fl.rk(f, r, c), fl.rk(f, r, b), useEqual)
	case luac.OpLt, luac.OpLe:
		fl.compared(fl.rk(f, r, b), fl.rk(f, r, c), useCompared)
		fl.compared(fl.rk(f, r, c), fl.rk(f, r, b), useCompared)
	case luac.OpLen:
		fl.escape(r[b], "its length read")
		set(r, a, otherSet)
	case luac.OpTestSet:
		v := vset{}
		v.add(r[a])
		v.add(r[b])
		set(r, a, v)
	case luac.OpCall, luac.OpTailCall:
		last := a + b - 1
		if b == 0 {
			last = *top - 1
		}
		var args []vset
		for x := a + 1; x <= last && x < len(r); x++ {
			args = append(args, r[x])
		}
		res := fl.call(r[a], args)
		if luac.Op(i) == luac.OpTailCall {
			fl.returned(id, res)
			break
		}
		switch {
		case c == 0:
			set(r, a, res)
			*top = a + 1
		default:
			for x := a; x <= a+c-2; x++ {
				set(r, x, res)
			}
		}
	case luac.OpReturn:
		last := a + b - 2
		if b == 0 {
			last = *top - 1
		}
		for x := a; x <= last && x < len(r); x++ {
			fl.returned(id, r[x])
		}
	case luac.OpForPrep:
		for x := a; x <= a+2 && x < len(r); x++ {
			fl.use(r[x], useLoop)
		}
	case luac.OpForLoop:
		set(r, a+3, otherSet)
	case luac.OpTForLoop:
		for x := a + 3; x <= a+2+c; x++ {
			set(r, x, otherSet)
		}
	case luac.OpSetList:
		last := a + b
		if b == 0 {
			last = *top - 1
		}
		for x := a + 1; x <= last && x < len(r); x++ {
			fl.escape(r[x], "stored in a table")
			fl.store(r[a], r[x])
			for t := range r[a] {
				if t.k != kList {
					fl.use(r[x], "stored in a table the analysis can't follow")
				}
			}
		}
	case luac.OpClosure:
		child := id + "." + strconv.Itoa(luac.Bx(i))
		set(r, a, one(val{k: kClosure, s: child}))
		nups := int(f.Protos[luac.Bx(i)].NumUpvalues)
		for u := 0; u < nups; u++ {
			ps := f.Code[pc+1+u]
			src := vset(nil)
			if luac.Op(ps) == luac.OpMove {
				src = r[luac.B(ps)]
			} else if luac.B(ps) < len(fl.upvals[id]) {
				src = fl.upvals[id][luac.B(ps)]
			}
			fl.grow(&fl.upvals[child][u], src)
		}
		return pc + 1 + nups
	case luac.OpVararg:
		if b == 0 {
			set(r, a, otherSet)
			*top = a + 1
		} else {
			for x := a; x <= a+b-2; x++ {
				set(r, x, otherSet)
			}
		}
	}
	return pc + 1
}

// The API functions the analysis knows by name.
const (
	fnSPID          = "nUtil.SPID"
	fnRankedValue   = "nAbility.GetRankedValue"
	fnPlayerLevel   = "nGameObject.GetPlayerLevel"
	fnRequestModRaw = "RequestModifier"
)

func isAbilityRankFn(p string) bool {
	return p == "nAbility.GetAbilityRank" || p == "nModifier.GetAbilityRank"
}

// call is CALL's abstract result; it records reads through GetRankedValue, escapes and the calls naming scripts.
func (fl *scriptFlow) call(fns vset, args []vset) vset {
	arg := func(i int) vset {
		if i < len(args) {
			return args[i]
		}
		return nil
	}
	res := vset{}
	for fn := range fns {
		switch fn.k {
		case kClosure:
			if !fl.called[fn.s] {
				fl.called[fn.s], fl.w.changed = true, true
			}
			ps := fl.params[fn.s]
			for i := range ps {
				fl.grow(&ps[i], arg(i))
			}
			res.add(fl.returns[fn.s])
			continue
		case kGlobal:
		default:
			res[val{k: kResult, s: "?"}] = struct{}{}
			for _, x := range args {
				fl.escape(x, "passed to a function the analysis can't name")
				fl.use(x, useUnknown)
			}
			continue
		}
		p := fn.s
		switch {
		case p == fnSPID:
			for v := range arg(0) {
				if v.k == kRef {
					res[v] = struct{}{}
				} else {
					res[val{k: kOther}] = struct{}{}
				}
			}
		case isAbilityRankFn(p):
			for v := range arg(1) {
				switch v.k {
				case kRef, kScript:
					res[val{k: kRankOf, s: v.s}] = struct{}{}
				case kNum:
					res[val{k: kRankOfUnknown, s: "GetAbilityRank of " + strconv.FormatFloat(v.n, 'g', -1, 64)}] = struct{}{}
				default:
					if fl.w.isSingle(v) {
						continue
					}
					res[val{k: kRankOfUnknown, s: "GetAbilityRank of a value the analysis can't trace"}] = struct{}{}
				}
			}
			if len(arg(1)) == 0 {
				res[val{k: kRankOfUnknown, s: "GetAbilityRank of a value the analysis can't trace"}] = struct{}{}
			}
		case attributeValue[p]:
			// the attribute it reads (nAttributeType.Power), when the call names one
			r := val{k: kResult, s: p}
			for t := range arg(1) {
				if t.k == kGlobal && len(arg(1)) == 1 {
					r.t = t.s
				}
			}
			res[r] = struct{}{}
		case p == fnPlayerLevel:
			res[val{k: kLevel}] = struct{}{}
		case p == fnRankedValue:
			traced := len(arg(0)) > 0
			for v := range arg(0) {
				if v.k == kTable {
					fl.read(tableKey{v.s, v.t}, arg(1))
					res[val{k: kValue, s: v.s, t: v.t}] = struct{}{}
				} else if fl.w.isSingle(v) {
					res[v] = struct{}{} // a number is its own ranked value
				} else if v.k != kNum && v.k != kField {
					// a number, or a field no script sets (nil): no table; anything else may be one
					traced = false
				}
			}
			if !traced && fl.w.collect {
				fl.w.untraced[fl.sc.name]++
			}
			res[val{k: kOther}] = struct{}{}
		case passThrough[p]:
			res[val{k: kResult, s: p}] = struct{}{}
			for _, x := range args {
				res.add(values(x))
			}
		default:
			res[val{k: kResult, s: p}] = struct{}{}
		}
		for i, x := range args {
			if p == fnRankedValue && i == 0 {
				continue
			}
			fl.escape(x, "passed to "+p)
			switch {
			case passThrough[p]:
			case attributeAmount[p] == i && i > 0:
				// an attribute modifier's amount: the use names the attribute (argument i-1, nAttributeType.Power)
				named := false
				for t := range arg(i - 1) {
					if t.k == kGlobal && strings.HasPrefix(t.s, "nAttributeType.") {
						fl.use(x, useOf(p, i)+" ("+t.s+")")
						named = true
					}
				}
				if !named || len(arg(i-1)) > 1 {
					fl.use(x, useOf(p, i))
				}
			default:
				fl.use(x, useOf(p, i))
			}
		}
		fl.requests(p, args)
	}
	return res
}

// requests records a call to p that names scripts, with the rank-like values among its arguments.
func (fl *scriptFlow) requests(p string, args []vset) {
	if !fl.w.collect || p == fnSPID || isAbilityRankFn(p) || p == fnRankedValue {
		return
	}
	// RequestModifier's rank is its fifth argument; for any other call every rank-like argument counts
	rankAt := -1
	if strings.HasSuffix(p, "."+fnRequestModRaw) && len(args) > 4 {
		rankAt = 4
	}
	var targets []string
	ranks := vset{}
	var consts []float64
	for i, x := range args {
		for v := range fl.expand(x) {
			switch {
			case v.k == kRef || v.k == kScript:
				targets = append(targets, v.s)
			case rankLike(v) && (rankAt < 0 || i == rankAt):
				ranks[v] = struct{}{}
			case v.k == kNum && i == rankAt:
				consts = append(consts, v.n)
			}
		}
	}
	if len(targets) == 0 {
		return
	}
	sort.Float64s(consts)
	sort.Strings(targets)
	for i, t := range targets {
		if i > 0 && targets[i-1] == t {
			continue
		}
		fl.w.calls = append(fl.w.calls, callEvent{caller: fl.sc.name, target: t, fn: p, ranks: ranks, constRank: consts})
	}
}
