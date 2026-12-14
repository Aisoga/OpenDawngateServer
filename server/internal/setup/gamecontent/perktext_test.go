package gamecontent

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/testgame"
)

// perkScript is a made-up perk modifier (shipped as source) with the given activation type ("" none) and short
// description id ("" none) in the Perks table, and extra source lines.
func perkScript(name, activation, shortID, extra string) []byte {
	s := name + " = nAbility.create()\n" + name + ".localizedGroup = nUtil.SPID(\"Perks\")\n"
	if activation != "" {
		s += name + ".activationType = nActivationType." + activation + "\n"
	}
	if shortID != "" {
		s += name + ".localizedShortDescription = nUtil.ToGUID(\"" + shortID + "\")\n"
	}
	return []byte(s + extra + "nAbility.RegisterAbility(\"" + name + "\")\n")
}

// Made-up perk modifiers: the line is the activation type's label from table 0x4B510965, a blank and the short
// description with its tokens filled (an own token through the plain TranslateToken branch, another script's field
// at a precision); "Stackable Passive" and "Passive" by type; a text without a leading name; no line for a token only
// a match fills, for a missing short description, for a missing label; a perk's Passives in Modifiers' order.
func TestPerkPassive(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ServerDataPackage), dbpf.WritePackage([]dbpf.NewEntry{
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_ArmorToPower")), Data: perkScript(
			"modifier_Test_ArmorToPower", "Unique", "0x00000001", "modifier_Test_ArmorToPower.conversionRatio = 0.1\n"+
				"modifier_Test_ArmorToPower[ nAbilityFns.TranslateToken ] = function( t )\n"+
				"    if t.token == \"conversionRatio\" then t.translatedToken = self.conversionRatio * 100\n    end\nend\n")},
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_Triggered")), Data: perkScript(
			"modifier_Test_Triggered", "", "", "modifier_Test_Triggered.duration = {1.5}\n")},
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_Stacks")), Data: perkScript(
			"modifier_Test_Stacks", "Stacks", "0x00000002", "")},
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_Plain")), Data: perkScript(
			"modifier_Test_Plain", "", "0x00000003", "")},
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_Match")), Data: perkScript(
			"modifier_Test_Match", "Unique", "0x00000004", "")},
		{Type: luaType, Group: fnv("Modifiers"), Instance: uint64(fnv("modifier_Test_NoShort")), Data: perkScript(
			"modifier_Test_NoShort", "Unique", "", "")},
	}), 0o644)
	perks := "0x00000001 <font color=\"#FFFF99\">Hoplite</font>: You gain bonus Power equal to ~modifier_Test_ArmorToPower.conversionRatio~% " +
		"of your Armor for ~precision2.modifier_Test_Triggered.duration~ seconds.<br><br>Items &amp; Spells won't.\n" +
		"0x00000002 <font color=\"#FFFF99\">Stacker</font>: Stacks.\n" +
		"0x00000003 Nothing to name.\n" +
		"0x00000004 <font color=\"#FFFF99\">Matcher</font>: You gain ~modifier_Test_Match.currentBonus~ Power.\n"
	labels := "0x1041a3d2 <font color=\"#9999FF\">Unique Passive</font> -\n0x1041a3d3 <font color=\"#9999FF\">Stackable Passive</font> -\n" +
		"0x0e091ab0 <font color=\"#9999FF\">Passive</font> -\n"
	pkg, err := dbpf.Parse(dbpf.WritePackage([]dbpf.NewEntry{
		{Type: 1, Group: 1, Instance: uint64(fnv("Perks")), Data: []byte(perks)},
		{Type: 1, Group: 1, Instance: perkLabelTable, Data: []byte(labels)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := assetdata.LoadLocale(pkg)
	sc, err := openScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := perkPassive(sc, sc.get("modifier_Test_ArmorToPower"), loc)
	sentence := "You gain bonus Power equal to 10% of your Armor for 1.5 seconds.\n\nItems & Spells won't."
	want := content.PerkPassive{Modifier: "modifier_Test_ArmorToPower", Label: "Unique Passive", Name: "Hoplite", Sentence: sentence,
		Text: "Unique Passive - Hoplite: " + sentence, Parts: []content.TextPart{{Text: "Unique Passive", Color: "#9999FF"},
			{Text: " - "}, {Text: "Hoplite", Color: "#FFFF99"}, {Text: ": " + sentence}}}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("Hoplite %+v, %v\nwant %+v", got, ok, want)
	}
	if got, ok := perkPassive(sc, sc.get("modifier_Test_Stacks"), loc); !ok || got.Label != "Stackable Passive" || got.Name != "Stacker" ||
		got.Text != "Stackable Passive - Stacker: Stacks." || got.Sentence != "Stacks." {
		t.Errorf("Stacks %+v", got)
	}
	if got, ok := perkPassive(sc, sc.get("modifier_Test_Plain"), loc); !ok || got.Label != "Passive" || got.Name != "" ||
		got.Text != "Passive - Nothing to name." || got.Sentence != "Nothing to name." {
		t.Errorf("Plain %+v", got)
	}
	for _, name := range []string{"modifier_Test_Match", "modifier_Test_NoShort"} {
		if got, ok := perkPassive(sc, sc.get(name), loc); ok {
			t.Errorf("%s has a line: %+v", name, got)
		}
	}
	// without the labels' table: no line at all
	bare, _ := dbpf.Parse(dbpf.WritePackage([]dbpf.NewEntry{{Type: 1, Group: 1, Instance: uint64(fnv("Perks")), Data: []byte(perks)}}))
	bareLoc, _ := assetdata.LoadLocale(bare)
	if got, ok := perkPassive(sc, sc.get("modifier_Test_ArmorToPower"), bareLoc); ok {
		t.Errorf("a line without its label: %+v", got)
	}
	c := &content.Content{Perks: []content.Perk{
		{Name: "Bulwark", Kind: content.KindShape, Modifiers: []string{"modifier_Test_Match", "modifier_test_armortopower", "modifier_Test_Gone", "modifier_Test_Plain"}},
		{Name: "Vigor", Kind: content.KindShape, Passives: []content.PerkPassive{{Text: "stale"}}},
	}}
	resolvePerkPassives(c, sc, loc)
	if p := c.Perks[0].Passives; len(p) != 2 || p[0].Modifier != "modifier_test_armortopower" || p[0].Name != "Hoplite" || p[1].Label != "Passive" {
		t.Errorf("Bulwark %+v", p)
	}
	if c.Perks[1].Passives != nil {
		t.Errorf("Vigor %+v", c.Perks[1].Passives)
	}
}

// With the game files (build 854): every one of the 18 Spiritstones with a modifier gets its line, every token
// resolved (no "~", no markup, no format placeholder left), each starting with the label and the stone's name; the
// Hoplite's as the Loadouts screen shows it; no Spark has one.
func TestPerkPassivesRealGame(t *testing.T) {
	c, err := Build(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range c.Perks {
		if len(p.Modifiers) == 0 {
			if p.Passives != nil {
				t.Errorf("%s: passives without modifiers", p.Name)
			}
			continue
		}
		if p.Kind != content.KindShape {
			t.Errorf("%s (%s) has modifiers", p.Name, p.Kind)
		}
		n++
		if len(p.Passives) != len(p.Modifiers) {
			t.Errorf("%s: %d lines for %v", p.Name, len(p.Passives), p.Modifiers)
			continue
		}
		for _, pp := range p.Passives {
			var joined strings.Builder
			for _, part := range pp.Parts {
				joined.WriteString(part.Text)
			}
			if strings.ContainsAny(pp.Text, "~<>{}") || strings.Contains(pp.Text, "%s") || strings.Contains(pp.Text, "%l") ||
				strings.Contains(pp.Text, "%d") || strings.Contains(pp.Text, "?") || pp.Label != "Unique Passive" || pp.Name == "" ||
				pp.Text != pp.Label+" - "+pp.Name+": "+pp.Sentence || joined.String() != pp.Text || pp.Parts[0].Color != "#9999FF" {
				t.Errorf("%s: %+v", p.Name, pp)
			}
		}
		if p.Name == "Bulwark" && p.Passives[0].Text != "Unique Passive - Hoplite: You gain bonus Power equal to 10% of your Armor." {
			t.Errorf("Hoplite %q", p.Passives[0].Text)
		}
	}
	if n != 18 {
		t.Errorf("%d perks with modifiers, want 18", n)
	}
}
