package gmshost

import (
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
)

// A mod whose economy.xp states minions or workers (interface 3, M41) needs a host that names modxpkinds, asked for
// right after modeconomy; one with only the v1.2 xp members doesn't.
func TestMissingModXPKinds(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	xp := func(x modc.EconomyXP) *modc.HostMod { return &modc.HostMod{Economy: &modc.Economy{XP: &x}} }
	workers := xp(modc.EconomyXP{Workers: f(1.15)})
	minions := xp(modc.EconomyXP{Minions: f(1.15)})
	old := xp(modc.EconomyXP{MajorCamps: f(0.6), Takedowns: f(0.5)})
	fixture, err := modc.Load(filepath.Join("..", "..", "testdata", "mods", "interface3", "tm_xpkinds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		mod      *modc.HostMod
		features string
		want     string
	}{
		{"only workers, a host from before them", workers, "mods modeconomy", FeatureModXPKinds},
		{"only minions, a host from before them", minions, "mods modeconomy moditems modpermanent", FeatureModXPKinds},
		{"minions on a host that names it", minions, "mods modeconomy modxpkinds", ""},
		{"workers on a host that names it", workers, "mods modeconomy modxpkinds", ""},
		{"majorCamps and takedowns only", old, "mods modeconomy", ""},
		{"the economy first", workers, "mods modxpkinds", FeatureModEconomy},
		{"the fixture", fixture.HostMod(), "mods modeconomy", FeatureModXPKinds},
		{"the fixture on a new host", fixture.HostMod(), "mods modeconomy modxpkinds", ""},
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
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if FeatureModXPKinds != "modxpkinds" {
		t.Errorf("the feature's name: %q", FeatureModXPKinds)
	}
}
