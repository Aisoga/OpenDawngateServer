package gmshost

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
)

// The permanent stats on the wire: the fixture's createGame is the shared examples' line, and reads back.
func TestModPermanentEncode(t *testing.T) {
	m, err := modc.Load(filepath.Join("..", "..", "testdata", "mods", "permanent", "tm_permanent"))
	if err != nil {
		t.Fatal(err)
	}
	gm := &GameMod{HostMod: *m.HostMod(), Level: "SM_Map_v5_mod_tm_permanent"}
	gm.Version = strings.Repeat("ef", 32)
	g := practice
	g.Mode, g.Descriptors, g.Mod = ModeCustom, 2, gm
	got, err := Encode(g)
	if err != nil {
		t.Fatal(err)
	}
	back, err := Decode(got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, g) {
		t.Errorf("decoded %+v, want %+v", back, g)
	}
	all := "\n" + strings.Join(examples(t), "\n") + "\n"
	for _, want := range []string{"\n" + string(got), `"mods","modeconomy","moditems","modpermanent","rankgate"]}`,
		`"economy":{"powerLevel":{"vim":120},"permanentStats":{"price":240}},"items":true,"level":`} {
		if !strings.Contains(all, want) {
			t.Errorf("the examples lack %s", want)
		}
	}
}

// Items and permanent stats are told and asked for apart: only one, both or neither.
func TestMissingModPermanent(t *testing.T) {
	price := 240
	sells := &modc.HostMod{Economy: &modc.Economy{PermanentStats: &modc.PermanentStats{Price: &price}}}
	both := &modc.HostMod{Economy: sells.Economy, Items: true}
	plain := &modc.HostMod{Economy: &modc.Economy{PowerLevel: &modc.PowerLevel{Vim: &price}}}
	for _, c := range []struct {
		mod      *modc.HostMod
		features string
		want     string
	}{
		{sells, "mods modeconomy modpermanent", ""},
		{sells, "mods modeconomy", FeatureModPermanent},
		{sells, "mods modpermanent", FeatureModEconomy},
		{both, "mods modeconomy moditems modpermanent", ""},
		{both, "mods modeconomy modpermanent", FeatureModItems},
		{both, "mods modeconomy moditems", FeatureModPermanent},
		{&modc.HostMod{Items: true}, "mods moditems", ""},
		{&modc.HostMod{Items: true}, "mods modeconomy modpermanent", FeatureModItems},
		{plain, "mods modeconomy", ""},
		{nil, "", ""},
	} {
		supports := func(f string) bool {
			for _, x := range strings.Fields(c.features) {
				if x == f {
					return true
				}
			}
			return false
		}
		if got := MissingModFeature(c.mod, supports); got != c.want {
			t.Errorf("%s: lacks %q, want %q", c.features, got, c.want)
		}
	}
}
