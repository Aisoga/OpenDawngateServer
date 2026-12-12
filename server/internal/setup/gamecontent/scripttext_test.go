package gamecontent

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/testgame"
)

// A made-up ability (scripts shipped as source): its name and short text, its description with a value per rank
// joined ("65/115/165"), a token of another script, a token without a script, a line that needs a match left out
// (and listed), the rank-up lines with their Locale labels in their order, and the plain numbers.
func TestScriptText(t *testing.T) {
	data := t.TempDir()
	ability := "ability_Test_Q = nAbility.create()\n" +
		"ability_Test_Q.localizedGroup = nUtil.SPID(\"Test\")\n" +
		"ability_Test_Q.localizedName = nUtil.ToGUID(\"0x00000010\")\n" +
		"ability_Test_Q.localizedDescription = nUtil.ToGUID(\"0x00000011\")\n" +
		"ability_Test_Q.localizedShortDescription = nUtil.ToGUID(\"0x00000012\")\n" +
		"ability_Test_Q.cooldown = {11, 9.5, 8}\n" +
		"ability_Test_Q.range = {16.18}\n" +
		"ability_Test_Q.icon = \"Heroes/Test/q.dds\"\n" +
		"ability_Test_Q.damage = {65, 115, 165}\n" +
		"ability_Test_Q.radius = 11\n" +
		"nAbility.RegisterAbility(\"ability_Test_Q\")\n"
	slow := "modifier_Test_Q_Slow = nAbility.create()\nmodifier_Test_Q_Slow.slow = 0.25\n" +
		"modifier_Test_Q_Slow[ nAbilityFns.TranslateToken ] = function( myTable )\n" +
		"    if myTable.token == \"slowPct\" then myTable.translatedToken = self.slow * 100\n" +
		"    end\nend\n" +
		"nAbility.RegisterAbility(\"modifier_Test_Q_Slow\")\n"
	os.WriteFile(filepath.Join(data, ServerDataPackage), dbpf.WritePackage([]dbpf.NewEntry{
		{Type: luaType, Group: fnv("Abilities"), Instance: uint64(fnv("ability_Test_Q")), Data: []byte(ability)},
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_Q_Slow")), Data: []byte(slow)},
	}), 0o644)
	desc := `Deals <font color="#FFFF99">~rankUpText0x00000020.damage~</font> damage within ~radius~ metres and slows by ` +
		`~precision1.rankUpTextPercent0x00000021.modifier_Test_Q_Slow.slowPct~%.<br><br>Current: ~ability_Test_Q.stacks~`
	os.MkdirAll(filepath.Join(data, "Locale", "en-us"), 0o755)
	os.WriteFile(filepath.Join(data, LocalePackage), dbpf.WritePackage([]dbpf.NewEntry{
		{Type: 1, Group: 1, Instance: uint64(fnv("Test")), Data: []byte("0x00000010 Soul Bolt\n0x00000011 " + desc +
			"\n0x00000012 Bolt an enemy.<br>Fast.\n")},
		{Type: 1, Group: 1, Instance: uint64(fnv("Labels")), Data: []byte("0x00000020 ~1~Damage\n0x00000021 ~200~Slow\n")},
	}), 0o644)
	os.WriteFile(filepath.Join(data, AssetDataSnap), testgame.Snap(nil), 0o644)

	st, err := OpenScriptTexts(data)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.Text("ability_test_q", 3)
	if err != nil {
		t.Fatal(err)
	}
	want := ScriptText{
		Script: "ability_Test_Q", Name: "Soul Bolt", Short: "Bolt an enemy.\nFast.", Raw: desc, Ranks: 3,
		Text: "Deals 65/115/165 damage within 11 metres and slows by 25%.",
		Parts: []content.TextPart{{Text: "Deals "}, {Text: "65/115/165", Color: "#FFFF99"},
			{Text: " damage within 11 metres and slows by 25%."}},
		Dropped: []string{"Current: ?"},
		RankStats: []RankStat{{Label: "Damage", Order: 1, Values: []string{"65", "115", "165"}},
			{Label: "Slow", Order: 200, Percent: true, Values: []string{"25", "25", "25"}}},
		Cooldown: []float64{11, 9.5, 8}, Range: []float64{float64(float32(16.18))}, Icon: "Heroes/Test/q.dds",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	// a text of no script's own (a role's Locale text): tokens of the named scripts, a bare one of own
	f := st.Fill("Slows by ~precision1.modifier_Test_Q_Slow.slowPct~%.<br>Hits for ~damage~.<br>Needs ~nothing~.",
		"ability_Test_Q", 2)
	if f.Text != "Slows by 25%.\nHits for 65/115." || !reflect.DeepEqual(f.Dropped, []string{"Needs ?."}) || f.Ranks != 2 {
		t.Errorf("fill %+v", f)
	}
	if f := st.Fill("Plain ~damage~.", "", 1); f.Text != "" || len(f.Dropped) != 1 {
		t.Errorf("fill without a script %+v", f)
	}
	if _, err := st.Text("ability_Test_Missing", 1); !errors.Is(err, errNoText) {
		t.Errorf("a missing script: %v", err)
	}
	// a script's fields as numbers: a per-rank table, a single number, anything else none
	for _, c := range []struct {
		field string
		want  []float64
	}{{"damage", []float64{65, 115, 165}}, {"radius", []float64{11}}, {"icon", nil}, {"nothing", nil}} {
		if got, err := st.Numbers("ability_Test_Q", c.field); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("Numbers(%s) = %v, %v; want %v", c.field, got, err, c.want)
		}
	}
	if _, err := st.Numbers("ability_Test_Missing", "damage"); !errors.Is(err, errNoText) {
		t.Errorf("Numbers of a missing script: %v", err)
	}
}
