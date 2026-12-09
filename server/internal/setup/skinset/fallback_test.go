package skinset

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
)

// testFallback is a made-up table of two skins: a Kindra skin with one own def and a Flin skin with a per-skin noun.
func testFallback() Fallback {
	v := func(c string) string { return strings.Repeat(c, 64) }
	return Fallback{Skins: []FallbackSkin{
		{Name: "shadowassassin_listone", Version: v("a"), Pairs: []FallbackPair{
			NewFallbackPair("shadowassassin_listone", "shadowassassin_listone.Noun", "shadow_assassin.Noun"),
			NewFallbackPair("shadowassassin_listone", "shadowassassin_listone_DollGhost.Noun", "shadow_assassin_DollGhost.Noun"),
			NewFallbackPair("shadowassassin_listone", "shadowassassin_listone_mantle_smoke_effect.ServerEventDef",
				"shadow_assassin_mantle_smoke_effect_default.ServerEventDef"),
		}},
		{Name: "hutank_listtwo", Version: v("b"), Pairs: []FallbackPair{
			NewFallbackPair("hutank_listtwo", "hutank_listtwo.Noun", "hutank.Noun"),
			NewFallbackPair("hutank_listtwo", "hutank_listtwo_DollGhost.Noun", "hutank_DollGhost.Noun"),
			NewFallbackPair("hutank_listtwo", "hutank_listtwo_hutank_rider.Noun", "hutank_rider.Noun"),
		}},
	}}
}

// SKINFALL1: the table's file writes and reads back (kinds, ids: content.AssetID's, a live log's), sits
// beside the record and goes with it (RemoveCopy), and the reader's bounds and rules refuse what breaks them.
func TestFallbackFile(t *testing.T) {
	f := testFallback()
	b := f.Text(FallbackComment...)
	back, err := ParseFallback(b)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(back) != fmt.Sprint(f) {
		t.Errorf("read back %+v", back)
	}
	if n, g, v, d := back.Skins[0].Counts(); n != 1 || g != 1 || v != 0 || d != 1 {
		t.Errorf("counts %d %d %d %d", n, g, v, d)
	}
	if s := back.Skins[1].Describe(); s != "3 pairs (1 Noun, 1 ghost, 1 per-skin nouns, 0 defs)" {
		t.Errorf("describe: %s", s)
	}
	for _, p := range back.Skins[1].Pairs {
		if p.AssetID != content.AssetID(p.Asset) || p.TwinID != content.AssetID(p.Twin) {
			t.Errorf("%+v: not content.AssetID's", p)
		}
	}
	if AssetID("shadow_assassin.Noun") != 0x3BB11B9B || AssetID("Shadow_Assassin.NOUN") != 0x3BB11B9B {
		t.Error("Kindra's default skin Noun's id (a live log's)")
	}

	// on disk: beside the record, removed with it
	copy := t.TempDir()
	if err := os.MkdirAll(filepath.Join(copy, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadCopyFallback(copy); ok || err != nil {
		t.Errorf("none yet: %v %v", ok, err)
	}
	if err := WriteFallback(copy, f); err != nil {
		t.Fatal(err)
	}
	if err := WriteCopy(copy, Set{Skins: []Skin{{f.Skins[0].Name, f.Skins[0].Version}}}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ReadFallback(filepath.Join(copy, "game"))
	if err != nil || !ok || fmt.Sprint(got) != fmt.Sprint(f) {
		t.Errorf("read: %v %v %+v", ok, err, got)
	}
	if err := RemoveCopy(copy); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(FallbackPath(copy)); !os.IsNotExist(err) {
		t.Errorf("the table outlived the record: %v", err)
	}
	if err := RemoveCopy(copy); err != nil {
		t.Errorf("none to remove: %v", err)
	}

	// For: the record's skins in the table's versions get their pairs
	rec := Set{Skins: []Skin{{"hutank_listtwo", f.Skins[1].Version}, {"shadowassassin_listone", strings.Repeat("c", 64)},
		{"kindra_other", strings.Repeat("d", 64)}}}
	pairs, notes := f.For(rec)
	if len(pairs) != 1 || len(pairs["hutank_listtwo"]) != 3 || len(notes) != 2 ||
		!strings.Contains(notes[0], "the table's version aaaaaaaaaaaaaaaa isn't the record's cccccccccccccccc") ||
		notes[1] != "kindra_other: not in the table" {
		t.Errorf("for: %v %q", pairs, notes)
	}

	// the rules
	text := string(b)
	bad := map[string]string{
		"no format":          strings.Replace(text, "format 1\n", "", 1),
		"a skin twice":       text + "skin hutank_listtwo " + strings.Repeat("e", 64) + "\n",
		"a bad version":      strings.Replace(text, strings.Repeat("a", 64), "abc", 1),
		"an unknown skin":    text + "pair kindra_x kindra_x.Noun shadow_assassin.Noun\n",
		"not its own asset":  text + "pair hutank_listtwo kindra_x_y.Noun shadow_assassin.Noun\n",
		"another class":      text + "pair hutank_listtwo hutank_listtwo_x.Noun shadow_assassin_x.ServerEventDef\n",
		"no class":           text + "pair hutank_listtwo hutank_listtwo_x.Model hutank.Model\n",
		"an asset twice":     text + "pair hutank_listtwo hutank_listtwo_hutank_rider.Noun hutank_rider.Noun\n",
		"a twin of a skin":   text + "pair hutank_listtwo hutank_listtwo_x.Noun shadowassassin_listone.Noun\n",
		"a second Noun":      text + "pair hutank_listtwo hutank_listtwo.noun hutank.Noun\n",
		"two words":          text + "pair hutank_listtwo hutank_listtwo_x.Noun\n",
		"a space in a name":  text + "pair hutank_listtwo hutank_listtwo_x.Noun hutank x.Noun\n",
		"a skin after pairs": text + "skin kindra_late " + strings.Repeat("e", 64) + "\n",
		"an unknown line":    text + "twin a b\n",
		"no ghost":           strings.Replace(text, "pair hutank_listtwo hutank_listtwo_DollGhost.Noun hutank_DollGhost.Noun\n", "", 1),
		"no Noun":            strings.Replace(text, "pair hutank_listtwo hutank_listtwo.Noun hutank.Noun\n", "", 1),
		"a long name":        text + "pair hutank_listtwo hutank_listtwo_" + strings.Repeat("x", maxAssetName) + ".Noun hutank.Noun\n",
		"a control byte":     text + "# \x01\n",
	}
	for why, in := range bad {
		if _, err := ParseFallback([]byte(in)); err == nil {
			t.Errorf("%s: taken", why)
		}
	}
	// the bounds: pairs per skin, skins, the file
	var many bytes.Buffer
	many.WriteString(text)
	for i := 0; i < MaxFallbackPairs; i++ {
		fmt.Fprintf(&many, "pair hutank_listtwo hutank_listtwo_n%d.Noun hutank.Noun\n", i)
	}
	if _, err := ParseFallback(many.Bytes()); err == nil || !strings.Contains(err.Error(), "more than 256 pairs") {
		t.Errorf("too many pairs: %v", err)
	}
	var skins bytes.Buffer
	skins.WriteString("format 1\n")
	for i := 0; i <= MaxFallbackSkins; i++ {
		fmt.Fprintf(&skins, "skin kindra_s%d %s\n", i, strings.Repeat("a", 64))
	}
	if _, err := ParseFallback(skins.Bytes()); err == nil || !strings.Contains(err.Error(), "more than 256 skins") {
		t.Errorf("too many skins: %v", err)
	}
	big := append([]byte(text), bytes.Repeat([]byte("# padding\n"), MaxFallbackFile/10+1)...)
	if _, err := ParseFallback(big); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("too large: %v", err)
	}
	// the writer keeps the rule too: a table without a ghost isn't written
	broken := testFallback()
	broken.Skins[0].Pairs = broken.Skins[0].Pairs[:1]
	if err := WriteFallback(t.TempDir(), broken); err == nil {
		t.Error("a table without a ghost written")
	}
	if FallbackKind("a_b", "a_b_DollGhost.Noun") != FallbackGhost || FallbackKind("a_b", "a_b_.Noun") != "" ||
		FallbackKind("a_b", "a_bc.Noun") != "" || FallbackKind("a_b", "a_b_x.ServerEventDef") != FallbackDef {
		t.Error("FallbackKind")
	}
}
