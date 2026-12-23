package modctool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
	"dawngate/server/internal/setup/testgame"
)

const testMods = "../../testdata/mods"

// madeUp is a made-up copy (modctest).
func madeUp(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	if err := modctest.WriteBasics(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func command(t testing.TB, in string, argv ...string) (code int, out, errs string) {
	t.Helper()
	var o, e bytes.Buffer
	code = Run(argv, strings.NewReader(in), &o, &e)
	return code, o.String(), e.String()
}

func decode[T any](t testing.TB, s string) (v T) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatalf("%v in %.300s", err, s)
	}
	return v
}

func TestUsage(t *testing.T) {
	for _, argv := range [][]string{nil, {"nothing"}, {"catalog"}, {"catalog", "--json"}, {"catalog", "--copy", "x"},
		{"inspect", "--json", "--copy", "x"}, {"inspect", "--json", "--copy", "x", "a", "b"}, {"tooltip", "--json", "--copy", "x", "a"},
		{"version", "a"}, {"serve"}, {"serve", "--copy", "x", "a"}, {"catalog", "--json", "--copy"}, {"inspect", "--art", "x", "--copy", "x", "a"},
		{"catalog", "--what"}, {"inspect", "--json", "--copy", "x", "no such folder"}, {"catalog", "--json", "--copy", "no such copy"}} {
		if code, out, errs := command(t, "", argv...); code != 2 || out != "" || errs == "" {
			t.Errorf("%q: exit %d, %q, %q", argv, code, out, errs)
		}
	}
}

// The usage names every command Run knows, and each reaches its own code: none is an unknown command.
func TestUsageNamesEveryCommand(t *testing.T) {
	for _, cmd := range []string{"check", "describe", "rules", "report", "version", "catalog", "inspect", "tooltip", "serve"} {
		if !strings.Contains(usage, "\n  modc "+cmd+" ") {
			t.Errorf("the usage text lacks %s:\n%s", cmd, usage)
		}
		if _, _, errs := command(t, "", cmd, "--no-such-option"); strings.Contains(errs, "unknown command") {
			t.Errorf("%s: %s", cmd, errs)
		}
	}
}

func TestVersion(t *testing.T) {
	code, out, _ := command(t, "", "version", "--json")
	m := decode[map[string]any](t, out)
	if code != 0 || len(m) != 4 || m["api"] != 1.0 || m["format"] != float64(modc.Format) || m["interface"] != float64(modc.Interface) ||
		m["release"] == "" {
		t.Errorf("exit %d: %s", code, out)
	}
	if code, out, _ := command(t, "", "version"); code != 0 || !strings.HasPrefix(out, "modc ") {
		t.Errorf("exit %d: %s", code, out)
	}
}

// The old commands print what modc's own functions print.
func TestOldCommands(t *testing.T) {
	mod := testMods + "/tm_ranks"
	for _, argv := range [][]string{{"check", mod}, {"check", "--json", mod}, {"describe", mod}, {"rules"}, {"rules", "--json"},
		{"check", testMods + "/bad/levelling.points/tm_bad"}} {
		var o, e bytes.Buffer
		want := modc.Run(argv, &o, &e)
		if code, out, errs := command(t, "", argv...); code != want || out != o.String() || errs != e.String() || out == "" {
			t.Errorf("%q: exit %d, want %d; %q %q", argv, code, want, out, errs)
		}
	}
}

// The made-up copy: a class without a name is in scripts only, an item has its stats, two runs give the same bytes.
func TestCatalogMadeUp(t *testing.T) {
	dir := madeUp(t)
	code, out, errs := command(t, "", "catalog", "--json", "--copy", dir)
	if code != 0 {
		t.Fatal(errs)
	}
	if _, again, _ := command(t, "", "catalog", "--json", "--copy", dir); again != out {
		t.Error("two runs differ")
	}
	if strings.Contains(out, "game\\\\Data") || strings.Contains(out, filepath.Base(dir)) {
		t.Error("the catalog names the copy's folder")
	}
	c := decode[Catalog](t, out)
	if len(c.Shapers) != 0 || len(c.Scripts) != 6 || !c.Scripts[0].Unreleased {
		t.Errorf("%d shapers, scripts %+v", len(c.Shapers), c.Scripts)
	}
	i := slices.IndexFunc(c.Scripts, func(s Script) bool { return s.Script == "ability_Alpha_Q" })
	want := Entry{ID: "ability_Alpha_Q.damage", Kind: "table", Table: "damage", Values: []number{65, 115, 165, 215, 265},
		Label: "Damage", From: FromTable, Group: GroupDamage, Main: true}
	if e := c.Scripts[i].Entries; len(e) != 1 || string(must(json.Marshal(e[0]))) != string(must(json.Marshal(want))) {
		t.Errorf("%+v", e)
	}
	i = slices.IndexFunc(c.Scripts, func(s Script) bool { return s.Script == "modifier_Alpha_Q_Burn" })
	if e := c.Scripts[i].Entries[0]; e.Label != "Tick" || e.From != FromName || e.Main {
		t.Errorf("the name's words: %+v", e)
	}
	i = slices.IndexFunc(c.Items, func(s Item) bool { return s.Item == "Advanced_Test" })
	if it := c.Items[i]; it.Tier != "Advanced" || it.Price != 900 || !slices.Equal(it.From, []string{"Basic_Test", "Basic_Other"}) ||
		len(it.Stats) != 2 || it.Stats[0].Value != 15 {
		t.Errorf("%+v", it)
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// Every number table reached by a shaper's slots is in exactly one of them; the letter in a script's name counts more
// than the slot it is played from, and a slot's own script more than a letter.
func TestPlace(t *testing.T) {
	s := modc.CatalogShaper{ID: "x", Slots: []modc.CatalogSlot{{Label: "passive", Script: "modifier_X_Passive"},
		{Label: "Q", Script: "ability_X_Q_Hit"}, {Label: "W", Script: "ability_X_E_Jump"}, {Label: "E", Script: "ability_X_W_Globe"}}}
	tab := func(slot string, fields ...string) (out []modc.CatalogTable) {
		for _, f := range fields {
			out = append(out, modc.CatalogTable{Field: f, Slot: slot, Values: []float64{1}})
		}
		return out
	}
	scripts := map[string]modc.CatalogScript{}
	for _, c := range []modc.CatalogScript{{Name: "modifier_X_Passive", Tables: tab("", "a")},
		{Name: "ability_X_Q_Hit", Tables: tab("Q", "damage")}, {Name: "ability_X_E_Jump", Tables: tab("W", "damage")},
		{Name: "ability_X_W_Globe", Tables: tab("E", "damage")}, {Name: "modifier_X_W_Slow", Tables: tab("", "slow")},
		{Name: "modifier_X_Burn", Slots: []string{"E"}, Tables: append(tab("", "tick"), tab("W", "bonus")...)}} {
		scripts[c.Name] = c
	}
	all := map[string]bool{}
	for n := range scripts {
		all[n] = true
	}
	got := place(s, scripts, func(string) map[string]bool { return all })
	want := map[string][]string{"passive": {"modifier_X_Passive.a"}, "Q": {"ability_X_Q_Hit.damage"},
		"W": {"ability_X_E_Jump.damage", "modifier_X_Burn.bonus"},
		"E": {"ability_X_W_Globe.damage", "modifier_X_Burn.tick", "modifier_X_W_Slow.slow"}}
	if a, b := string(must(json.Marshal(got))), string(must(json.Marshal(want))); a != b {
		t.Errorf("got  %s\nwant %s", a, b)
	}
}

func TestNumbers(t *testing.T) {
	for v, want := range map[float64]string{16.18000030517578: "16.18", 0.45: "0.45", 100: "100", -15: "-15", 20000: "20000", 0: "0"} {
		if b, _ := number(v).MarshalJSON(); string(b) != want {
			t.Errorf("%v: %s, want %s", v, b, want)
		}
	}
	if within(0.12399999, true) != 0.1239 || within(0.12340001, false) != 0.1235 || within(2160, true) != 2160 || within(0.4, true) != 0.4 {
		t.Error("a range's ends don't round to the inside")
	}
	for n, want := range map[string]string{"minDamage": "Min damage", "numWolves_2": "Num wolves 2"} {
		if got := words(n); got != want {
			t.Errorf("%s: %q, want %q", n, got, want)
		}
	}
}

// folder is what bad/<rule> holds: the mod's own folder.
func badMods(t *testing.T) map[string]string {
	t.Helper()
	ds, err := os.ReadDir(testMods + "/bad")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, d := range ds {
		sub, err := os.ReadDir(filepath.Join(testMods, "bad", d.Name()))
		if err != nil || len(sub) == 0 {
			t.Fatalf("%s: %v", d.Name(), err)
		}
		out[d.Name()] = filepath.Join(testMods, "bad", d.Name(), sub[0].Name())
	}
	return out
}

// A mod with an error still gets an answer: the finding with the folder's rule, exit 1, everything but the broken block.
func TestInspectBad(t *testing.T) {
	c, err := openCopy(madeUp(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.release()
	mods := badMods(t)
	if len(mods) < 40 {
		t.Fatalf("%d folders", len(mods))
	}
	for rule, dir := range mods {
		v, err := c.inspect(dir)
		if err != nil {
			t.Errorf("%s: %v", rule, err)
			continue
		}
		if v.OK || v.Version != "" || v.WhyNoVersion == "" || len(v.Levelling.Levels) != modc.Levels ||
			!slices.ContainsFunc(v.Findings, func(f modc.Finding) bool { return f.Rule == rule }) {
			t.Errorf("%s: %+v", rule, v)
		}
	}
}

// TestInspectRefusedPoints (MODED5): a levelling block at fault for its points alone still has its schedule, marked as
// refused; any other fault gives the normal game's.
func TestInspectRefusedPoints(t *testing.T) {
	c, err := openCopy(madeUp(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.release()
	points := make([]int, modc.Levels)
	points[0] = 3
	points[1] = 3
	for _, x := range []struct {
		block   object
		refused bool
		points  int // at level 2
		ranks   int
	}{
		{object{"abilityRanks": 6, "points": points}, true, 3, 6},
		{object{"gate": object{"k": 2}}, true, 1, 5}, // the format's own points are too many
		{object{"abilityRanks": 6, "points": points[:19]}, false, 1, 5},
		{object{"abilityRanks": 9, "points": points}, false, 1, 5},
		{object{"abilityRanks": 6, "ultimateLevels": []int{5, 9, 20}}, false, 1, 5},
	} {
		v, err := c.inspect(writeMod(t, madeMod(object{"levelling": x.block})))
		if err != nil {
			t.Fatal(err)
		}
		if l := v.Levelling; v.OK || !slices.Contains(v.Left, "levelling") || l.Refused != x.refused || l.AbilityRanks != x.ranks || l.Levels[1].Points != x.points {
			t.Errorf("%v: ok %v, left %v, %+v", x.block, v.OK, v.Left, l)
		}
	}
	v, err := c.inspect(writeMod(t, madeMod(object{"levelling": object{"points": append([]int{1}, make([]int, modc.Levels-1)...)}})))
	if err != nil || v.Levelling.Refused {
		t.Errorf("a warning isn't a refusal: %v, %+v", err, v.Levelling)
	}
}

// writeMod writes a mod.json to a new folder named after its id.
func writeMod(t testing.TB, mod map[string]any) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "tm_made")
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "mod.json"), must(json.Marshal(mod)), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

type object = map[string]any

func madeMod(blocks object) object {
	m := object{"format": 1, "id": "tm_made", "title": "Made", "interface": modc.Interface, "maps": "all"}
	for k, v := range blocks {
		m[k] = v
	}
	return m
}

func exceptions(list ...object) object {
	return object{"resample": "linear", "exceptions": list}
}

// What inspect says about tables: set, kept, resampled; without a new rank count nothing is resampled; a broken
// exception is left out, the others stay, and a later finding names the exception's own place.
func TestInspectTables(t *testing.T) {
	dir := madeUp(t)
	c, err := openCopy(dir)
	if err != nil {
		t.Fatal(err)
	}
	set := object{"script": "ability_Alpha_Q", "table": "damage", "values": []int{100, 200, 300, 400, 500}}
	defer c.release()
	from := func(v *Inspection) string {
		var out []string
		for _, x := range v.Tables {
			out = append(out, x.ID+"="+x.From)
		}
		return strings.Join(out, " ")
	}
	look := func(m object) *Inspection {
		t.Helper()
		v, err := c.inspect(writeMod(t, m))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := look(madeMod(object{"abilities": exceptions(set)}))
	if !v.OK || from(v) != "ability_Alpha_Q.damage=exception" || v.Tables[0].Classic[0] != 65 || v.Tables[0].Values[4] != 500 {
		t.Errorf("%+v", v)
	}
	if !strings.Contains(v.WhyNoVersion, "MM_Map_v3") || v.Version != "" {
		t.Errorf("the version %q, %q", v.Version, v.WhyNoVersion)
	}
	six := object{"abilityRanks": 6}
	set6 := object{"script": "ability_Alpha_Q", "table": "damage", "values": []int{1, 2, 3, 4, 5, 6}}
	v = look(madeMod(object{"levelling": six, "abilities": exceptions(set6, object{"script": "ability_Alpha_E", "table": "cooldown", "keep": true})}))
	if got := from(v); got != "ability_Alpha_E.cooldown=kept ability_Alpha_Q.damage=exception ability_Doll_Q.damage=resampled "+
		"modifier_Alpha_Q_Burn.tick=resampled" {
		t.Error(got)
	}
	bad := object{"script": "ability_Alpha_E", "table": "cooldown"} // neither values nor keep
	gone := object{"script": "ability_No", "table": "damage", "keep": true}
	v = look(madeMod(object{"abilities": exceptions(bad, set, gone)}))
	if v.OK || !slices.Equal(v.Left, []string{"abilities.exceptions[0]"}) || from(v) != "ability_Alpha_Q.damage=exception" ||
		!slices.ContainsFunc(v.Findings, func(f modc.Finding) bool { return f.Path == "abilities.exceptions[2]" }) {
		t.Errorf("%+v", v)
	}
	v = look(madeMod(object{"levelling": object{"abilityRanks": 60}, "abilities": exceptions(set)}))
	if v.OK || !slices.Equal(v.Left, []string{"levelling"}) || v.Levelling.AbilityRanks != 5 || len(v.Tables) != 1 {
		t.Errorf("%+v", v)
	}
	// a mod for a map of the maps folder: this command doesn't read those
	v = look(madeMod(object{"maps": []string{"CM_Elsewhere"}, "abilities": exceptions(set)}))
	if !v.OK || !strings.Contains(v.WhyNoVersion, "maps") {
		t.Errorf("%+v", v)
	}
}

// serve: an answer a line, the id back, an error for a wrong line, and a panic that ends only its own request.
func TestServe(t *testing.T) {
	dir := madeUp(t)
	panicHook = func(q Request) {
		if q.Cmd == "version" && q.Mod == "boom" {
			panic("a test's")
		}
	}
	defer func() { panicHook = nil }()
	mod := writeMod(t, madeMod(nil))
	line := func(v any) string { return string(must(json.Marshal(v))) + "\n" }
	in := line(object{"id": 1, "cmd": "version"}) + "not json\n\n" + line(object{"id": "b", "cmd": "version", "mod": "boom"}) +
		line(object{"id": 3, "cmd": "inspect", "mod": mod}) + line(object{"id": 4, "cmd": "nothing"}) +
		line(object{"id": 5, "cmd": "inspect"}) + line(object{"id": 6, "cmd": "tooltip", "mod": mod}) +
		line(object{"id": 7, "cmd": "inspect", "mod": filepath.Join(mod, "none")}) +
		line(object{"id": 8, "cmd": "check", "mod": mod}) + line(object{"id": 9, "cmd": "check"}) +
		strings.TrimSuffix(line(object{"cmd": "catalog"}), "\n") // no newline at the end
	code, out, errs := command(t, in, "serve", "--copy", dir)
	if code != 0 || !strings.Contains(errs, "a test's") {
		t.Fatalf("exit %d, %s", code, errs)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	want := []struct {
		id string
		ok bool
	}{{"1", true}, {"null", false}, {`"b"`, false}, {"3", true}, {"4", false}, {"5", false}, {"6", false}, {"7", true}, {"8", true}, {"9", false},
		{"null", true}}
	if len(lines) != len(want) {
		t.Fatalf("%d lines: %s", len(lines), out)
	}
	for i, l := range lines {
		a := decode[struct {
			ID     json.RawMessage
			OK     bool
			Error  string
			Result json.RawMessage
		}](t, l)
		if string(a.ID) != want[i].id || a.OK != want[i].ok || (a.Error == "") != a.OK || (a.Result != nil) != a.OK {
			t.Errorf("line %d: %.200s", i, l)
		}
	}
}

// serve holds none of the copy's files between two requests: each can be moved, as an installer would.
func TestServeHoldsNoFile(t *testing.T) {
	dir := madeUp(t)
	c, err := openCopy(dir)
	if err != nil {
		t.Fatal(err)
	}
	c.release()
	mod := writeMod(t, madeMod(object{"abilities": exceptions(object{"script": "ability_Alpha_Q", "table": "damage", "values": []int{1, 2, 3, 4, 5}})}))
	for _, q := range []object{{"cmd": "inspect", "mod": mod}, {"cmd": "catalog"}, {"cmd": "inspect", "mod": mod}} {
		if a := c.answer(must(json.Marshal(q)), os.Stderr); !a.OK {
			t.Fatal(a.Error)
		}
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				t.Error(err)
			} else if !d.IsDir() {
				if err := heldBy(p); err != nil {
					t.Errorf("after %v: %v", q["cmd"], err)
				}
			}
			return nil
		})
	}
	if runtime.GOOS != "windows" {
		t.Log("only Windows refuses to open a held file")
	}
}

// The limits are the checks' own: each end passes, the value beyond it is an error.
func TestLimits(t *testing.T) {
	l := limits()
	eco := func(block, member string, v any, rest object) object {
		b := object{}
		for k, x := range rest {
			b[k] = x
		}
		b[member] = v
		return madeMod(object{"economy": object{block: b}})
	}
	lev := func(member string) func(v float64) object {
		return func(v float64) object { return madeMod(object{"levelling": object{member: v}}) }
	}
	type limit struct {
		name string
		r    Range
		step float64
		mod  func(v float64) object
	}
	list := func(n float64, v any) (out []any) {
		for range int(n) {
			out = append(out, v)
		}
		return out
	}
	word := func(n float64) string { return strings.Repeat("a", int(n)) }
	cases := []limit{
		{"title", l.Text.Title, 1, func(v float64) object { return madeMod(object{"title": word(v)}) }},
		{"description", l.Text.Description, 1, func(v float64) object { return madeMod(object{"description": word(v)}) }},
		{"abilityRanks", l.Levelling.AbilityRanks, 1, lev("abilityRanks")},
		{"ultimateRanks", l.Levelling.UltimateRanks, 1, func(v float64) object {
			var at []int
			for i := range int(v) {
				at = append(at, i+2)
			}
			return madeMod(object{"levelling": object{"ultimateRanks": v, "ultimateLevels": at}})
		}},
		{"gate.k", l.Levelling.GateK, 1, func(v float64) object {
			return madeMod(object{"levelling": object{"gate": object{"k": v, "every": 1}}})
		}},
		{"gate.every", l.Levelling.GateEvery, 1, func(v float64) object {
			return madeMod(object{"levelling": object{"abilityRanks": 1, "gate": object{"k": 6, "every": v}}})
		}},
		{"ultimateLevels", l.Levelling.UltimateLevels, 1, func(v float64) object {
			return madeMod(object{"levelling": object{"ultimateRanks": 1, "ultimateLevels": []float64{v}}})
		}},
		{"startRanks", l.Levelling.StartRanks, 1, func(v float64) object {
			return madeMod(object{"levelling": object{"abilityRanks": modc.MaxRanks, "gate": object{"k": 20, "every": 1}, "startRanks": object{"q": v}}})
		}},
		{"pointsPerLevel", l.Levelling.PointsPerLevel, 1, func(v float64) object {
			p := make([]float64, modc.Levels)
			p[3] = v
			return madeMod(object{"levelling": object{"points": p}})
		}},
		{"health.level1", l.Shapers.HealthLevel1, 0.01, func(v float64) object {
			return madeMod(object{"shapers": object{"health": object{"level1": v}}})
		}},
		{"health.sameAt", l.Shapers.HealthSameAt, 1, func(v float64) object {
			return madeMod(object{"shapers": object{"health": object{"level1": 1.1, "sameAt": v}}})
		}},
		{"scale", l.Shapers.Scale, 0.01, func(v float64) object {
			return madeMod(object{"shapers": object{"edits": []object{{"member": "basePower", "scale": v}}}})
		}},
		{"maxEdits", between(0, float64(l.Shapers.MaxEdits)), 1, func(v float64) object {
			var e []object
			for i := range int(max(v, 0)) {
				e = append(e, object{"shapers": []string{"s" + string(rune('a'+i/676%26)) + string(rune('a'+i/26%26)) + string(rune('a'+i%26))}, "member": "basePower", "set": 1})
			}
			if len(e) == 0 {
				return madeMod(nil)
			}
			return madeMod(object{"shapers": object{"edits": e}})
		}},
		{"exception values", l.Abilities.Values, 1, func(v float64) object {
			return madeMod(object{"abilities": exceptions(object{"script": "ability_X", "table": "damage", "values": list(v, 1)})})
		}},
		{"items.price", l.Items.Price, 1, func(v float64) object {
			return madeMod(object{"items": []object{{"item": "Basic_Test", "price": v}}})
		}},
		{"permanentStats.price", l.PermanentStats.Price, 1, func(v float64) object {
			return eco("permanentStats", "price", v, nil)
		}},
		{"shorterBy", l.Economy.DeathTimer["shorterBy"], 1, func(v float64) object {
			return eco("deathTimer", "shorterBy", v, object{"until": 6, "gone": 20})
		}},
		{"until", l.Economy.DeathTimer["until"], 1, func(v float64) object {
			return eco("deathTimer", "until", v, object{"shorterBy": 6, "gone": modc.MaxMinute})
		}},
		{"gone", l.Economy.DeathTimer["gone"], 1, func(v float64) object {
			return eco("deathTimer", "gone", v, object{"shorterBy": 6, "until": 0})
		}},
		{"powerLevel.vim", l.Economy.PowerLevel["vim"], 1, func(v float64) object { return eco("powerLevel", "vim", v, nil) }},
	}
	for p, r := range l.Rules {
		cases = append(cases, limit{"rules." + p, r, 1, func(v float64) object {
			block, member, in := strings.Cut(p, ".")
			if !in {
				return madeMod(object{"rules": object{p: v}})
			}
			return madeMod(object{"rules": object{block: object{member: v}}})
		}})
	}
	for m, r := range l.Economy.XP {
		cases = append(cases, limit{"xp." + m, r, 0.01, func(v float64) object { return eco("xp", m, v, nil) }})
	}
	for m, r := range l.Economy.BaseSpeed {
		cases = append(cases, limit{"baseSpeed." + m, r, 0.001, func(v float64) object {
			return eco("baseSpeed", m, v, object{"bonus": 1, "fade": 1, "guardian": 1})
		}})
	}
	for m, r := range l.Economy.TakedownVim {
		cases = append(cases, limit{"takedownVim." + m, r, 1, func(v float64) object {
			rest := object{"base": 300, "perLevelAbove": 1, "perLevelBelow": 1, "min": 0, "max": modc.MaxTakedownVim, "shutdown": 5}
			switch m {
			case "base", "min":
				rest["base"] = v
			case "max":
				rest["base"] = min(v, 300)
			}
			b := eco("takedownVim", m, v, rest)
			b["economy"].(object)["powerLevel"] = object{"vim": 300}
			return b
		}})
	}
	fails := func(m object) []string {
		r, _ := modc.Check(writeMod(t, m))
		var out []string
		for _, f := range r.Findings {
			// points no rank can take: about the default points, not about the member tried
			if f.Severity == modc.Error && !(strings.HasPrefix(f.Path, "levelling.points") && m["levelling"].(object)["points"] == nil) {
				out = append(out, f.Path+": "+f.Message)
			}
		}
		return out
	}
	for _, c := range cases {
		for _, v := range []float64{c.r.Min, c.r.Max} {
			if fs := fails(c.mod(v)); len(fs) > 0 {
				t.Errorf("%s = %v, an end: %q", c.name, v, fs)
			}
		}
		if len(fails(c.mod(c.r.Max+c.step))) == 0 {
			t.Errorf("%s = %v passes", c.name, c.r.Max+c.step)
		}
		if c.r.Min > 0 && len(fails(c.mod(c.r.Min-c.step))) == 0 {
			t.Errorf("%s = %v passes", c.name, c.r.Min-c.step)
		}
	}
	d := (&modc.Levelling{}).Schedule()
	if *l.Levelling.AbilityRanks.Default != float64(d.AbilityRanks) || *l.Levelling.UltimateRanks.Default != float64(d.UltimateRanks) {
		t.Error("the default rank counts")
	}
}

// The ids' limits need the folder's name too.
func TestLimitID(t *testing.T) {
	for n, ok := range map[int]bool{modc.MinIDLen - 1: false, modc.MinIDLen: true, modc.MaxIDLen: true, modc.MaxIDLen + 1: false} {
		id := strings.Repeat("a", n)
		dir := filepath.Join(t.TempDir(), id)
		os.MkdirAll(dir, 0o755)
		m := madeMod(object{"id": id})
		os.WriteFile(filepath.Join(dir, "mod.json"), must(json.Marshal(m)), 0o644)
		if r, _ := modc.Check(dir); r.OK != ok {
			t.Errorf("%d characters: ok %v (%v)", n, r.OK, r.Findings)
		}
	}
}

// The game's own catalog: 35 shapers with a name, a portrait and six slots, 140 abilities with a name and an icon,
// every number of a released script in one slot of each of its shapers at most, every label of labels.json used.
func TestCatalogGame(t *testing.T) {
	copyDir := testgame.Dir(t)
	c, err := openCopy(copyDir)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := c.getCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Shapers) != 35 {
		t.Errorf("%d shapers", len(cat.Shapers))
	}
	entries := map[string]Entry{}
	released := map[string]bool{}
	for _, s := range cat.Shapers { // the lobby text's own list of the names
		one := modc.Edit{Shapers: &modc.Selector{Names: []string{s.ID}}, Member: "basePower"}
		if got := modc.DescribeMod(&modc.Mod{Shapers: &modc.Shapers{Edits: []modc.Edit{one}}}); got[0] != "Shapers: Power for "+s.Name+"." {
			t.Errorf("%s is %s: %q", s.ID, s.Name, got[0])
		}
	}
	nameOnly, counts := 0, map[string]int{}
	for _, s := range cat.Scripts {
		for _, e := range s.Entries {
			if e.WholeFrom != nil {
				counts[e.Table]++
				if e.Kind != KindTable || *e.WholeFrom != 1 || slices.ContainsFunc(e.Values, func(v number) bool { return v < 1 || float64(v) != math.Trunc(float64(v)) }) {
					t.Errorf("a count: %+v", e)
				}
			}
			if _, again := entries[lower(e.ID)]; again {
				t.Errorf("%s is in the catalog twice", e.ID)
			}
			entries[lower(e.ID)] = e
			released[e.ID] = !s.Unreleased
			if e.Label == "" || e.From == "" || e.Group == "" || e.Main && (e.From == FromName || e.Locked != "") {
				t.Errorf("%+v", e)
			}
			if e.Kind == KindNumber && !s.Unreleased && e.From == FromName {
				nameOnly++
				if e.Locked != locked[modc.RefusedUnread] {
					t.Errorf("%s has no label but its name in words", e.ID)
				}
			}
		}
	}
	if fmt.Sprint(counts) != "map[maxActivationCount:28 maxStackCount:1 maxTotems:1 numAdditionalSlowTargets:1]" {
		t.Errorf("the tables that count things: %v", counts)
	}
	// every single number once: with its range, or locked with the sentence for its reason
	changeable, lockedBy := 0, map[string]int{}
	for _, n := range c.gs.AbilityNumbers() {
		id := n.Script + "." + n.Name
		e, ok := entries[lower(id)]
		if !ok || e.Kind != KindNumber || e.Name != n.Name || len(e.Values) != 1 || float64(e.Values[0]) != n.Value {
			t.Errorf("%s: %+v", id, e)
			continue
		}
		if n.Changeable() {
			if e.Locked != "" || float64(e.Min) != n.Min || float64(e.Max) != n.Max || !(e.Min < e.Max) {
				t.Errorf("%s: %+v", id, e)
			}
		} else if e.Locked == "" || e.Locked != locked[n.Refused] || e.Min != 0 || e.Max != 0 {
			t.Errorf("%s (%s): %+v", id, n.Refused, e)
		}
		if ratio := strings.HasSuffix(e.Label, ": added from "+e.Of); (e.Of != "") != ratio || ratio && (e.Unit != "%" || e.Group != GroupRatio) ||
			strings.Contains(strings.TrimSuffix(e.Label, ": added from "+e.Of), ": ") {
			t.Errorf("%s: a share of an attribute reads \"<what>: added from <attribute>\", nothing else has a colon: %+v", id, e)
		}
		if !released[e.ID] {
			continue
		}
		if n.Changeable() {
			changeable++
		} else {
			lockedBy[n.Refused]++
		}
	}
	t.Logf("released shapers' single numbers: %d changeable, locked %v, %d with only their name for a label", changeable, lockedBy, nameOnly)
	if changeable != 1140 || !maps.Equal(lockedBy, map[string]int{modc.RefusedUnread: 94, modc.RefusedCount: 69, modc.RefusedZero: 29,
		modc.RefusedUndecided: 20, modc.RefusedTooltip: 17, modc.RefusedSwitch: 13}) {
		t.Errorf("%d changeable, locked %v", changeable, lockedBy)
	}
	// a shaper's role is a text of the game's, never the sub-archetype's key ("sustain mage")
	game, err := c.gameContent()
	if err != nil {
		t.Fatal(err)
	}
	roles := map[string]string{}
	for _, s := range cat.Shapers {
		roles[s.ID] = s.Role
		i := slices.IndexFunc(game.Shapers, func(x content.Shaper) bool { return x.Name == s.Class })
		if key := game.Shapers[i].SubArchetype; (key != "") != (s.Role != "") || key != "" && s.Role == key {
			t.Errorf("%s: role %q, sub-archetype %q", s.ID, s.Role, key)
		}
	}
	if roles["alpha"] != "Sustain Mage" || roles["enforcer"] != "Ability Bruiser" || roles["savage"] != "Ranged Carry" || roles["planeswalker"] != "Burst Mage" {
		t.Errorf("%v", roles)
	}
	if role("", "no such", map[string]bool{"Tank": true}) != "" || role("Tank", "melee tank", nil) != "Tank" {
		t.Error("a role that isn't a text of the game's")
	}
	named := 0
	twice := 0
	for _, s := range cat.Shapers {
		var slots []string
		seen := map[string]bool{}
		for _, a := range s.Abilities {
			if !a.Alternate {
				slots = append(slots, a.Slot)
			}
			if a.Name == "" {
				t.Errorf("%s: %s has no name", s.ID, a.Script)
			}
			if !a.Alternate && slices.Contains([]string{"Q", "W", "E", "R"}, a.Slot) && a.Name != "" && a.Icon != "" {
				named++
			}
			if strings.Contains("QWER", a.Slot) && c.gs.ScriptRanks(a.Script, modc.ClassicAbilityRanks, modc.ClassicUltimateRanks) != a.Ranks {
				t.Errorf("%s %s: %d ranks", s.ID, a.Slot, a.Ranks) // the tooltips' count
			}
			reads := map[string]string{}
			mains := map[string]string{}
			for _, n := range a.Numbers {
				e := entries[lower(n)]
				if old := reads[e.Label+"|"+e.Part]; old != "" {
					twice++
					t.Errorf("%s %s: %s and %s both read %q %q", s.ID, a.Slot, old, n, e.Label, e.Part)
				}
				reads[e.Label+"|"+e.Part] = n
				if old := mains[e.Label]; e.Main && old != "" {
					t.Errorf("%s %s: the main numbers %s and %s both read %q", s.ID, a.Slot, old, n, e.Label)
				} else if e.Main {
					mains[e.Label] = n
				}
				if e.Kind == KindTable && !slices.ContainsFunc(e.Values, func(v number) bool { return v != 0 }) {
					t.Errorf("%s %s: %s is 0 at every rank", s.ID, a.Slot, n)
				}
				if _, ok := entries[lower(n)]; !ok || seen[n] {
					t.Errorf("%s %s: %s: known %v, twice %v", s.ID, a.Slot, n, ok, seen[n])
				}
				seen[n] = true
			}
		}
		if s.Name == "" || s.Portrait == "" || strings.Join(slots, " ") != "Passive Basic Q W E R" {
			t.Errorf("%s: %q %q %v", s.ID, s.Name, s.Portrait, slots)
		}
		for _, st := range s.Stats {
			if !(st.Min <= st.Value && st.Value <= st.Max && st.Min < st.Max) {
				t.Errorf("%s: %+v", s.ID, st)
			}
		}
	}
	t.Logf("%d numbers read like another of their ability", twice)
	if named != 140 {
		t.Errorf("%d Q/W/E/R abilities with a name and an icon", named)
	}
	for k := range ownLabels.Tables {
		if _, ok := entries[lower(k)]; !ok {
			t.Errorf("labels.json: the game has no table or single number %s", k)
		}
	}
	for k := range ownLabels.Numbers {
		if !slices.ContainsFunc(c.gs.AbilityNumbers(), func(n modc.AbilityNumber) bool { return n.Name == k }) {
			t.Errorf("labels.json: the game has no single number called %s", k)
		}
	}
	for k := range ownLabels.Parts {
		if !slices.ContainsFunc(cat.Scripts, func(s Script) bool { return s.Script == k }) {
			t.Errorf("labels.json: the game has no script %s", k)
		}
	}
	for _, it := range cat.Items {
		if it.Name == "" || it.Icon == "" || it.Price == 0 {
			t.Errorf("%+v", it)
		}
	}
	// the pictures: all written once, a second run writes nothing
	dir := t.TempDir()
	r, err := c.writeArt(dir)
	if err != nil || r.Pictures != len(cat.pictures) || r.Written != r.Pictures {
		t.Fatalf("%+v %v", r, err)
	}
	if again, err := c.writeArt(dir); err != nil || again.Written != 0 {
		t.Errorf("%+v %v", again, err)
	}
	for _, s := range cat.Shapers {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(s.Portrait)+".png"))
		if err != nil || !bytes.HasPrefix(b, []byte("\x89PNG")) {
			t.Errorf("%s: %v", s.Portrait, err)
		}
	}
}

// Fenmore's Q with other damage: exactly those numbers where classic's stand, the Power ratio unchanged, both marked
// with their script and field; a mod with more ranks gives a number for each.
func TestTooltipGame(t *testing.T) {
	c, err := openCopy(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	const q = "ability_Alpha_Q_SoulTear"
	mod := writeMod(t, madeMod(object{"abilities": exceptions(object{"script": q, "table": "damage", "values": []int{100, 200, 300, 400, 500}})}))
	ts, err := c.tooltips(mod, []string{q, "ability_None"})
	if err != nil {
		t.Fatal(err)
	}
	tip := ts[0]
	if tip.Ranks != 5 || !strings.Contains(tip.Classic.Text, " 65/115/165/215/265 ") ||
		tip.Text != strings.Replace(tip.Classic.Text, "65/115/165/215/265", "100/200/300/400/500", 1) || !strings.Contains(tip.Text, "(+65% of Power)") {
		t.Errorf("mod     %s\nclassic %s", tip.Text, tip.Classic.Text)
	}
	marked := map[string]string{}
	whole := ""
	for _, p := range tip.Parts {
		whole += p.Text
		if p.Script != "" {
			marked[p.Script+"."+p.Field] = p.Text
		}
	}
	if whole != tip.Text || marked[q+".damage"] != "100/200/300/400/500" || marked[q+".damageCoefficient"] != "65%" {
		t.Errorf("%v", marked)
	}
	if ts[1].Error == "" {
		t.Error("a script the game doesn't have gives no error")
	}
	if ts, err = c.tooltips(testMods+"/tm_ranks", []string{q}); err != nil || ts[0].Ranks != 6 || !strings.Contains(ts[0].Text, " 60/100/140/180/220/260 ") {
		t.Errorf("%v %+v", err, ts)
	}
}

// The texts' own numbers against the catalog's: a value times the entry's factor is what the text shows, but for the
// few the text shows in another way.
func TestShownUnitsGame(t *testing.T) {
	c, err := openCopy(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	cat, err := c.getCatalog()
	if err != nil {
		t.Fatal(err)
	}
	entries := map[string]Entry{}
	for _, s := range cat.Scripts {
		for _, e := range s.Entries {
			entries[e.ID] = e
		}
	}
	other := map[string]string{ // what the text shows instead
		"ability_Druid_W_Totem.totemDuration": "5", "ability_KingOfMasks_E_Lob.numMines": "6", "ability_Penitent_Q_ChakraStrike.numProjectiles": "2",
		"ability_MerchantPrincess_Basic.copperDamageCoefficient": "20", "ability_MerchantPrincess_Basic.silverCoefficient": "40",
		"ability_MerchantPrincess_Basic.goldCoefficient": "60", "ability_Raider_Basic.damageBonus": "20", "ability_Warden_Q_Spin.sweetSpotBonus": "35",
		"modifier_Druid_P_StackingHealth.drMultiplier": "1", // more than the normal, less than it, in minutes, one more, one fewer
		// a second text of the number: Overdrive's three shots, others than shapers, Fool's Fire
		"ability_SkyCaptain_Q_SpamShot.damageCoefficient": "140", "ability_SkyCaptain_Q_SpamShot.splashDamageCoefficient": "70",
		"modifier_Desecrator_Passive.passiveDamageScaling": "100", "modifier_Planeswalker_Passive.percentBonusHealthDamage": "3",
		"modifier_Planeswalker_Passive.percentBonusHealthDamageCoefficient": "2",
	}
	first := regexp.MustCompile(`^-?[0-9.]+`)
	checked := 0
	for _, s := range cat.Shapers {
		for _, a := range s.Abilities {
			tip, err := c.texts.Tooltip(a.Script, max(a.Ranks, 1))
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range tip.Parts {
				id := p.Script + "." + p.Field
				e := entries[id]
				text := first.FindString(p.Text)
				if e.Kind != KindNumber || text == "" || text == other[id] {
					continue
				}
				f := e.Factor
				if f == 0 {
					f = 1
				}
				shown, _ := strconv.ParseFloat(text, 64)
				if v := float64(e.Values[0]) * f; math.Abs(v-shown) > 0.06 && math.Trunc(v) != shown {
					t.Errorf("%s: the text shows %s, the catalog %v %s", id, p.Text, v, e.Unit)
				}
				checked++
			}
		}
	}
	t.Logf("%d numbers of the texts", checked)
	if checked < 200 {
		t.Errorf("%d numbers of the texts", checked)
	}
}

// Single numbers in inspect and in the tooltip: the fixture's four are set, every other one a mod can set is there with
// classic's value; one that is wrong is left out alone; the text follows a ratio that is set.
func TestInspectNumbersGame(t *testing.T) {
	c, err := openCopy(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.release()
	set := func(v *Inspection) string {
		var out []string
		for _, n := range v.Numbers {
			if n.From == FromNumber {
				out = append(out, fmt.Sprintf("%s %v>%v", n.ID, float64(n.Classic), float64(n.Value)))
			} else if n.From != FromClassic || n.Value != n.Classic {
				t.Errorf("%+v", n)
			}
		}
		return strings.Join(out, ", ")
	}
	const dir = testMods + "/interface4/tm_numbers"
	v, err := c.inspect(dir)
	if err != nil {
		t.Fatal(err)
	}
	can := 0
	for _, n := range c.gs.AbilityNumbers() {
		if n.Changeable() {
			can++
		}
	}
	if !v.OK || len(v.Numbers) != can || set(v) != "ability_Alpha_Q_SoulTear.damageCoefficient 0.65>0.8, "+
		"ability_BloodMage_Q_Atonement.damageCoefficient 0.6>1.2, ability_BloodMage_Q_Atonement.projectileSpeed 38>19, "+
		"modifier_Artist_Q_Shred.shredCoefficient -0.125>-0.2" {
		t.Errorf("ok %v, %d of %d numbers, set %s", v.OK, len(v.Numbers), can, set(v))
	}
	const q = "ability_BloodMage_Q_Atonement"
	ts, err := c.tooltips(dir, []string{q})
	if err != nil {
		t.Fatal(err)
	}
	tip := ts[0]
	if !strings.Contains(tip.Classic.Text, "(+60% of Power)") || tip.Text != strings.Replace(tip.Classic.Text, "+60% of Power", "+120% of Power", 1) ||
		!slices.ContainsFunc(tip.Parts, func(p gamecontent.TooltipPart) bool {
			return p.Text == "120%" && p.Script == q && p.Field == "damageCoefficient"
		}) {
		t.Errorf("mod     %s\nclassic %s\n%+v", tip.Text, tip.Classic.Text, tip.Parts)
	}
	one := func(script, name string, value float64) object {
		return object{"script": script, "name": name, "value": value}
	}
	mod := writeMod(t, madeMod(object{"abilities": object{"numbers": []object{one(q, "damageCoefficient", 1), one(q, "damageCoefficient", 0.9),
		one("ability_Alpha_Q_SoulTear", "damageCoefficient", 0.8), one(q, "projectileSpeed", 9000)}}}))
	if v, err = c.inspect(mod); err != nil {
		t.Fatal(err)
	}
	if v.OK || !slices.Equal(v.Left, []string{"abilities.numbers[1]"}) || !slices.ContainsFunc(v.Findings, func(f modc.Finding) bool {
		return f.Rule == modc.RuleNumberRange && f.Path == "abilities.numbers[3]"
	}) || set(v) != "ability_Alpha_Q_SoulTear.damageCoefficient 0.65>0.8, "+q+".damageCoefficient 0.6>1" {
		t.Errorf("left %v, set %s, findings %+v", v.Left, set(v), v.Findings)
	}
}

// An own label wins over the game's; a technical number's part comes from the table, else from its script's name.
func TestOwnLabelsAndParts(t *testing.T) {
	const s, f = "ability_Golem_Q_BasicSwitch", "baseMagicalDamage"
	g := gameLabels{lower(s + "." + f): {Label: "Damage", Source: &gamecontent.NumberSource{Script: s, Field: f, Factor: 1}}}
	if l := g.of(s, f); l.Label == "Damage" || l.from != FromTable {
		t.Errorf("%+v", l)
	}
	for script, want := range map[string]string{
		"modifier_MadeUp_W_Shield": "Shield", "modifier_MadeUp_Q_SlowZone_End": "Slow zone end", "modifier_MadeUp_Passive": "",
		"modifier_MadeUp_Nightmare": "Nightmare", "modifier_Enforcer_E_ReactivationTimer": "Time to use it again"} {
		if p := partOf(script); p != want {
			t.Errorf("%s: %q, not %q", script, p, want)
		}
	}
}
