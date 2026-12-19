package modc

import (
	"bytes"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/testgame"
)

// The tests with the real copy (testgame: $DAWNGATE_GAME or the main checkout's client\ia_Dawngate\Dawngate; they
// skip without it). MOD3's R7.

var (
	gameOnce sync.Once
	gameG    *GameScripts
	gameErr  error
)

// gameScripts reads and analyses the copy once for all the tests (Build only reads it).
func gameScripts(t *testing.T) *GameScripts {
	t.Helper()
	dir := testgame.Dir(t)
	gameOnce.Do(func() { gameG, gameErr = OpenGameScripts(dir) })
	if gameErr != nil {
		t.Fatal(gameErr)
	}
	return gameG
}

func tmRanks(t *testing.T, exceptions bool) *Mod {
	t.Helper()
	m, err := Load(filepath.Join(modsDir, "tm_ranks"))
	if err != nil {
		t.Fatal(err)
	}
	if !exceptions {
		m.Abilities.Exceptions = nil
	}
	return m
}

// TestScriptsGameRule (R7): with tm_ranks (Q/W/E 6 ranks, R 4) every resampled table of every shaper keeps
// classic's first and last entries and has the mod's count; every shaper has resampled tables; the analysis names
// the table of every GetRankedValue call in scope.
func TestScriptsGameRule(t *testing.T) {
	g := gameScripts(t)
	b, err := g.Build(tmRanks(t, true))
	if err != nil {
		t.Fatal(err)
	}
	perShaper := map[string]int{}
	for _, d := range b.Tables {
		if d.Rule != RuleLinear {
			continue
		}
		want := 6
		if slotClass(strings.Split(d.Slot, "+")[0]) == "ult" {
			want = 4
		}
		if len(d.New) != want || d.New[0] != d.Old[0] || d.New[len(d.New)-1] != d.Old[len(d.Old)-1] {
			t.Errorf("%s.%s (%s): %v -> %v", d.Script, d.Table, d.Slot, d.Old, d.New)
		}
		for _, s := range d.Shapers {
			perShaper[s]++
		}
	}
	for _, pc := range g.Classes {
		if pc.Slots["Q"] != "" && perShaper[pc.Shaper()] == 0 {
			t.Errorf("%s: no table resampled", pc.Shaper())
		}
	}
	if b.Totals.Resampled < 400 || b.Totals.UntracedReads != 0 {
		t.Errorf("totals %+v", b.Totals)
	}
	t.Logf("%d shapers, %d tables resampled, %d undecided %v, %d variants", len(perShaper), b.Totals.Resampled,
		b.Totals.Undecided, b.Totals.UndecidedBy, b.Totals.Variants)
}

// TestScriptsGameFenmore (R7): the first mod's reference numbers: Fenmore's Q damage
// 65/105/145/185/225/265 by the rule (tm_ranks without its exceptions; 60/100/140/180/220/260 with them) and his R
// (the wolves' handler) 45/65/85/105; the variant's tooltip reads its own numbers, clamped past the table.
func TestScriptsGameFenmore(t *testing.T) {
	g := gameScripts(t)
	for _, c := range []struct {
		exceptions bool
		q          []float64
	}{{false, f32s(65, 105, 145, 185, 225, 265)}, {true, f32s(60, 100, 140, 180, 220, 260)}} {
		b, err := g.Build(tmRanks(t, c.exceptions))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]float64{}
		for _, d := range b.Tables {
			got[d.Script+"."+d.Table] = d.New
		}
		if q := got["ability_Alpha_Q_SoulTear.damage"]; !reflect.DeepEqual(q, c.q) {
			t.Errorf("exceptions %v: Q damage %v, want %v", c.exceptions, q, c.q)
		}
		if r := got["modifier_Alpha_R_WolfPackHandler.damage"]; !reflect.DeepEqual(r, f32s(45, 65, 85, 105)) {
			t.Errorf("exceptions %v: R damage %v", c.exceptions, r)
		}
		chunk := packageChunk(t, b, "ability_Alpha_Q_SoulTear_mod_tm_ranks")
		s, err := luac.Load(chunk)
		if err != nil {
			t.Fatal(err)
		}
		for rank := 1; rank <= 8; rank++ {
			p := luac.NewTable()
			p.Set("token", "damage")
			p.Set("rank", float64(rank))
			want := c.q[min(rank, 6)-1]
			if v, ok := s.Call("TranslateToken", p); !ok || v != want {
				t.Errorf("exceptions %v: the variant's tooltip at rank %d: %v, want %v", c.exceptions, rank, v, want)
			}
		}
		if v, ok := b.ScriptVariant("ability_Alpha_Q_SoulTear"); !ok || v != "ability_Alpha_Q_SoulTear_mod_tm_ranks" ||
			fmt.Sprintf("%08X", ScriptKey(v)) != variantKey(b, v) {
			t.Errorf("ScriptVariant: %s %v", v, ok)
		}
	}
}

func variantKey(b *ScriptBuild, name string) string {
	for _, v := range b.Variants {
		if v.Name == name {
			return v.Key
		}
	}
	return ""
}

func packageChunk(t *testing.T, b *ScriptBuild, name string) []byte {
	t.Helper()
	p, err := dbpf.Parse(b.Package)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Entries {
		if e.Instance == uint64(ScriptKey(name)) {
			data, err := p.Read(e)
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
	}
	t.Fatalf("%s: no %s", b.PackageName, name)
	return nil
}

// TestScriptsGameVariants (R1, R4, R5, R7): no classic chunk changes; every variant chunk parses and its main
// function registers the same table as its base's but for the name, the variants' names it holds and the resampled
// tables; the package holds only variants, under keys and names none of the copy's packages holds, and two builds
// are byte-identical.
func TestScriptsGameVariants(t *testing.T) {
	game := testgame.Dir(t)
	g := gameScripts(t)
	m := tmRanks(t, true)
	b, err := g.Build(m)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := g.Build(m)
	if err != nil || !bytes.Equal(b.Package, b2.Package) {
		t.Fatalf("two builds differ (%v)", err)
	}
	// classic's chunks: what the analysis read is still the package's, byte for byte
	sd, err := dbpf.Open(filepath.Join(game, filepath.FromSlash(serverDataPath)))
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[[2]uint64][]byte{}
	for _, e := range sd.Entries {
		if e.Type == ScriptType {
			data, _ := sd.Read(e)
			byKey[[2]uint64{uint64(e.Group), e.Instance}] = data
		}
	}
	for _, n := range g.names {
		sc := g.scripts[n]
		if !bytes.Equal(byKey[[2]uint64{uint64(sc.group), sc.instance}], sc.chunk) {
			t.Errorf("%s: classic's chunk changed", n)
		}
	}
	p, err := dbpf.Parse(b.Package)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Entries) != len(b.Variants) || b.PackageName != "DG_Mod_tm_ranks.package" {
		t.Fatalf("%s: %d entries for %d variants", b.PackageName, len(p.Entries), len(b.Variants))
	}
	changed := map[string]map[string]bool{}
	for _, d := range b.Tables {
		if d.New != nil {
			if changed[d.Script] == nil {
				changed[d.Script] = map[string]bool{}
			}
			changed[d.Script][d.Table] = true
		}
	}
	suffix := strings.ToLower(VariantSep + m.ID)
	for _, e := range p.Entries {
		if f, ok := g.gameKeys[[3]uint64{uint64(e.Type), uint64(e.Group), e.Instance}]; ok {
			t.Errorf("%s holds the variant key %s", f, e.Key())
		}
		data, _ := p.Read(e)
		vs, err := luac.Load(data)
		if err != nil {
			t.Fatalf("%s: %v", e.Key(), err)
		}
		if !strings.HasSuffix(strings.ToLower(vs.Name), suffix) || uint64(ScriptKey(vs.Name)) != e.Instance {
			t.Errorf("%s registers %s", e.Key(), vs.Name)
			continue
		}
		base := vs.Name[:len(vs.Name)-len(suffix)]
		if c := g.lower[strings.ToLower(vs.Name)]; c != "" {
			t.Errorf("the game has a script %s", c)
		}
		sc := g.scripts[base]
		if sc == nil || sc.group != e.Group {
			t.Errorf("%s: no base in group %08X", vs.Name, e.Group)
			continue
		}
		bs, err := luac.Load(sc.chunk)
		if err != nil {
			t.Fatal(err)
		}
		if diff := sameRegistration(bs.Table, vs.Table, changed[base], suffix, 0); diff != "" {
			t.Errorf("%s: %s", vs.Name, diff)
		}
	}
	t.Logf("%d variants in %s (%d bytes), every one registering its base's table but for the name and %d changed tables",
		len(p.Entries), b.PackageName, len(b.Package), b.Totals.Resampled+b.Totals.SetByException)
}

// sameRegistration compares a base's registered table with its variant's: strings and SPIDs with the variant
// suffix stripped, nested tables entry by entry, handlers skipped; the changed number tables are left out.
func sameRegistration(base, variant *luac.Table, changed map[string]bool, suffix string, depth int) string {
	if len(base.Keys) != len(variant.Keys) {
		return fmt.Sprintf("%d fields, the base %d", len(variant.Keys), len(base.Keys))
	}
	strip := func(v luac.Value) luac.Value {
		switch x := v.(type) {
		case string:
			if strings.HasSuffix(strings.ToLower(x), suffix) {
				return x[:len(x)-len(suffix)]
			}
		case luac.SPID:
			if strings.HasSuffix(strings.ToLower(string(x)), suffix) {
				return luac.SPID(string(x)[:len(x)-len(suffix)])
			}
		}
		return v
	}
	for i, k := range base.Keys {
		vk := strip(variant.Keys[i])
		if vk != k {
			return fmt.Sprintf("field %d is %v, the base's %v", i, variant.Keys[i], k)
		}
		if s, ok := k.(string); ok && depth == 0 && changed[s] {
			continue
		}
		bv, vv := base.Get(k), variant.Get(variant.Keys[i])
		switch x := bv.(type) {
		case *luac.Closure:
			if _, ok := vv.(*luac.Closure); !ok {
				return fmt.Sprintf("%v is no function", k)
			}
		case *luac.Table:
			y, ok := vv.(*luac.Table)
			if !ok {
				return fmt.Sprintf("%v is no table", k)
			}
			if d := sameRegistration(x, y, nil, suffix, depth+1); d != "" {
				return fmt.Sprintf("%v: %s", k, d)
			}
		default:
			if strip(vv) != bv {
				return fmt.Sprintf("%v is %v, the base's %v", k, vv, bv)
			}
		}
	}
	return ""
}

// TestScriptsGameUndecided lists the undecided tables of the real game with tm_ranks (the count goes into
// the mods notes; the list by shaper is the report's).
func TestScriptsGameUndecided(t *testing.T) {
	g := gameScripts(t)
	b, err := g.Build(tmRanks(t, false))
	if err != nil {
		t.Fatal(err)
	}
	var l []string
	for _, d := range b.Tables {
		if d.Rule == RuleUndecided {
			l = append(l, fmt.Sprintf("%s.%s %s [%s]", d.Script, d.Table, nums(d.Old), d.Kind))
		}
	}
	sort.Strings(l)
	if len(l) != b.Totals.Undecided {
		t.Fatalf("%d undecided listed, %d counted", len(l), b.Totals.Undecided)
	}
	t.Logf("%d undecided:\n%s", len(l), strings.Join(l, "\n"))
}
