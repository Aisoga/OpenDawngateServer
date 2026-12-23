package gamecontent

import (
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
	"dawngate/server/internal/setup/testgame"
)

// madeModifier is a compiled script: its fields, and a TranslateToken handler that answers every token with a times b (b "":
// a alone), each a "<script>.<field>".
func madeModifier(name string, fields map[string]float64, a, b string) []byte {
	type fn struct{ *luac.Function }
	k := func(f fn, v luac.Value) int {
		for i, c := range f.Constants {
			if c == v {
				return i
			}
		}
		f.Constants = append(f.Constants, v)
		return len(f.Constants) - 1
	}
	rk := func(f fn, v luac.Value) int { return k(f, v) | luac.BitRK }
	emit := func(f fn, code ...uint32) { f.Code = append(f.Code, code...) }
	read := func(f fn, r int, path string) { // r = script.field
		script, field, _ := strings.Cut(path, ".")
		emit(f, luac.ABx(luac.OpGetGlobal, r, k(f, script)))
		emit(f, luac.ABC(luac.OpGetTable, r, r, rk(f, field)))
	}
	h := fn{&luac.Function{NumParams: 1, MaxStackSize: 8}}
	read(h, 1, a)
	if b != "" {
		read(h, 2, b)
		emit(h, luac.ABC(luac.OpMul, 1, 1, 2))
	}
	emit(h, luac.ABC(luac.OpReturn, 1, 2, 0), luac.ABC(luac.OpReturn, 0, 1, 0))
	f := fn{&luac.Function{MaxStackSize: 8, Protos: []*luac.Function{h.Function}}}
	read(f, 0, "nAbility.create")
	emit(f, luac.ABC(luac.OpCall, 0, 1, 2), luac.ABx(luac.OpSetGlobal, 0, k(f, name)), luac.ABx(luac.OpGetGlobal, 0, k(f, name)))
	for _, n := range slices.Sorted(maps.Keys(fields)) {
		emit(f, luac.ABC(luac.OpSetTable, 0, rk(f, n), rk(f, fields[n])))
	}
	read(f, 1, "nAbilityFns.TranslateToken")
	emit(f, luac.ABx(luac.OpClosure, 2, 0), luac.ABC(luac.OpSetTable, 0, 1, 2))
	read(f, 0, "nAbility.RegisterAbility")
	emit(f, luac.ABx(luac.OpLoadK, 1, k(f, name)), luac.ABC(luac.OpCall, 0, 2, 1), luac.ABC(luac.OpReturn, 0, 1, 0))
	return luac.Dump(f.Function)
}

// tooltipCopy is a made-up copy with an ability (its Locale text says desc) and modifiers with a handler each.
func tooltipCopy(t *testing.T, desc string) (*ScriptTexts, string) {
	t.Helper()
	data := t.TempDir()
	ability := "ability_Test_Q = nAbility.create()\n" +
		"ability_Test_Q.localizedGroup = nUtil.SPID(\"Test\")\n" +
		"ability_Test_Q.localizedDescription = nUtil.ToGUID(\"0x00000011\")\n" +
		"ability_Test_Q.damage = {65, 115, 165}\n" +
		"ability_Test_Q.radius = 11\n" +
		"nAbility.RegisterAbility(\"ability_Test_Q\")\n"
	slow := "modifier_Test_Q_Slow = nAbility.create()\nmodifier_Test_Q_Slow.slow = 0.25\n" +
		"modifier_Test_Q_Slow[ nAbilityFns.TranslateToken ] = function( myTable )\n" +
		"    if myTable.token == \"slowPct\" then myTable.translatedToken = self.slow * 100\n" +
		"    end\nend\n" +
		"nAbility.RegisterAbility(\"modifier_Test_Q_Slow\")\n"
	mod := func(name string, chunk []byte) dbpf.NewEntry {
		return dbpf.NewEntry{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv(name)), Data: chunk}
	}
	os.WriteFile(filepath.Join(data, ServerDataPackage), dbpf.WritePackage([]dbpf.NewEntry{
		{Type: luaType, Group: fnv("Abilities"), Instance: uint64(fnv("ability_Test_Q")), Data: []byte(ability)},
		mod("modifier_Test_Q_Slow", []byte(slow)),
		mod("modifier_Test_Burn", madeModifier("modifier_Test_Burn", map[string]float64{"tick": 5, "duration": 4},
			"modifier_Test_Burn.tick", "modifier_Test_Burn.duration")),
		mod("modifier_Test_Hit", madeModifier("modifier_Test_Hit", nil, "ability_Test_Q.radius", "")),
	}), 0o644)
	os.MkdirAll(filepath.Join(data, "Locale", "en-us"), 0o755)
	os.WriteFile(filepath.Join(data, LocalePackage), dbpf.WritePackage([]dbpf.NewEntry{
		{Type: 1, Group: 1, Instance: uint64(fnv("Test")), Data: []byte("0x00000011 " + desc + "\n")},
		{Type: 1, Group: 1, Instance: uint64(fnv("Labels")), Data: []byte("0x00000020 ~1~Damage\n0x00000021 ~200~Slow\n")},
	}), 0o644)
	os.WriteFile(filepath.Join(data, AssetDataSnap), testgame.Snap(nil), 0o644)
	st, err := OpenScriptTexts(data)
	if err != nil {
		t.Fatal(err)
	}
	return st, ability
}

// A number of one field is marked with its script and field, a total of two isn't; the text is Text's; the labels carry
// the field and the factor; an overlay changes the numbers of the replaced script and of those that read it, and leaves
// the original as it was.
func TestTooltip(t *testing.T) {
	desc := `Deals <font color="#FFFF99">~rankUpText0x00000020.damage~</font> damage, slows by ` +
		`~rankUpTextPercent0x00000021.modifier_Test_Q_Slow.slowPct~% and burns for ~modifier_Test_Burn.total~.`
	st, ability := tooltipCopy(t, desc)
	got, err := st.Tooltip("ability_Test_Q", 3)
	if err != nil {
		t.Fatal(err)
	}
	want := Tooltip{Ranks: 3, Raw: desc, Text: "Deals 65/115/165 damage, slows by 25% and burns for 20.",
		Parts: []TooltipPart{{Text: "Deals "}, {Text: "65/115/165", Color: "#FFFF99", Script: "ability_Test_Q", Field: "damage"},
			{Text: " damage, slows by "}, {Text: "25", Script: "modifier_Test_Q_Slow", Field: "slow"}, {Text: "% and burns for 20."}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if plain, err := st.Text("ability_Test_Q", 3); err != nil || plain.Text != got.Text {
		t.Errorf("Text says %q (%v)", plain.Text, err)
	}
	labels, err := st.RankLabels("ability_Test_Q", 3)
	if err != nil || len(labels) != 2 || labels[0].Label != "Damage" || *labels[0].Source != (NumberSource{"ability_Test_Q", "damage", 1}) ||
		labels[1].Label != "Slow" || !labels[1].Percent || *labels[1].Source != (NumberSource{"modifier_Test_Q_Slow", "slow", 100}) {
		t.Errorf("%+v %v", labels, err)
	}

	over, err := st.Overlay(map[string][]byte{"ability_Test_Q": []byte(strings.Replace(ability, "{65, 115, 165}", "{1, 2, 3, 4}", 1))})
	if err != nil {
		t.Fatal(err)
	}
	if tip, err := over.Tooltip("ability_Test_Q", 4); err != nil || !strings.HasPrefix(tip.Text, "Deals 1/2/3/4 damage") {
		t.Errorf("%q %v", tip.Text, err)
	}
	if again, _ := st.Tooltip("ability_Test_Q", 3); !reflect.DeepEqual(again, want) {
		t.Errorf("the original changed: %+v", again)
	}
	if _, err := st.Overlay(map[string][]byte{"ability_Other": []byte(ability)}); err == nil {
		t.Error("a chunk that registers another name passes")
	}
	if _, err := st.Tooltip("ability_None", 1); err == nil {
		t.Error("a script the copy doesn't have")
	}
}

// A modifier's handler that reads the ability's field follows the ability's new chunk, and its source is the ability's.
func TestTooltipOtherScriptsField(t *testing.T) {
	st, ability := tooltipCopy(t, "Within ~modifier_Test_Hit.hit~ metres.")
	over, err := st.Overlay(map[string][]byte{"ability_Test_Q": []byte(strings.Replace(ability, "radius = 11", "radius = 12", 1))})
	if err != nil {
		t.Fatal(err)
	}
	for want, x := range map[string]*ScriptTexts{"11": st, "12": over} {
		tip, err := x.Tooltip("ability_Test_Q", 1)
		if err != nil || len(tip.Parts) != 3 || tip.Parts[1] != (TooltipPart{Text: want, Script: "ability_Test_Q", Field: "radius"}) {
			t.Errorf("%+v %v", tip, err)
		}
	}
}
