package rules

import (
	"slices"
	"testing"
)

// LOBBYKEEP: a stored combination read leniently, and fitted to the lobby it opens.

func TestLenient(t *testing.T) {
	c, dropped := Lenient(map[string]string{Pick: "draft", Shop: "always", ItemPool: "basics", "colour": "red"})
	if c != with(Standard(), Pick, "draft", ItemPool, "basics") || !slices.Equal(dropped, []string{Shop}) {
		t.Errorf("%+v dropped %q", c, dropped)
	}
	if c, dropped := Lenient(nil); c != Standard() || dropped != nil {
		t.Errorf("nothing stored: %+v dropped %q", c, dropped)
	}
}

func TestFit(t *testing.T) {
	small := fakeCatalog{"all": {24, 10}, "melee": {4, 4}, "ranged": {16, 3}}
	mr2 := []string{"rules", HostRules2, "maprules", HostMapRules2}
	cases := []struct {
		name    string
		c       Combination
		ctx     Context
		want    Combination
		dropped []string
	}{
		{"fits", with(Standard(), Pick, "draft", Victory, "bind1"), Context{HostRules: true, HostFeatures: mr2},
			with(Standard(), Pick, "draft", Victory, "bind1"), nil},
		{"a map with its own victory keeps the rest", with(Standard(), Shop, "onDeath", Victory, "race20"),
			Context{HostRules: true, HostFeatures: mr2, MapVictory: true}, with(Standard(), Shop, "onDeath"),
			[]string{Victory}},
		{"bots drop what they can't play", with(Standard(), Pick, "random", Shop, "onDeath", ItemPool, "basics"),
			Context{HostRules: true, Bots: true, BotSeats: 4}, with(Standard(), Pick, "random"),
			[]string{Shop, ItemPool}},
		{"a pool too small for the bots", with(Standard(), Pick, "random", ShaperPool, "ranged"),
			Context{HostRules: true, Bots: true, BotSeats: 4, Catalog: small}, with(Standard(), Pick, "random"),
			[]string{ShaperPool}},
		{"a draft in a small pool keeps the draft", with(Standard(), Pick, "draft", ShaperPool, "melee"),
			Context{HostRules: true, Catalog: small}, with(Standard(), Pick, "draft"), []string{ShaperPool}},
		{"no shaper select", with(Standard(), Pick, "random", ShaperPool, "melee", Shop, "onDeath"),
			Context{HostRules: true, NoShaperSelect: true}, with(Standard(), Shop, "onDeath"),
			[]string{Pick, ShaperPool}},
		{"an older host: the standard game", with(Standard(), Shop, "onDeath", ItemPool, "basics"), Context{},
			Standard(), []string{Shop, ItemPool}},
		{"standard stays", Standard(), Context{}, Standard(), nil},
	}
	for _, c := range cases {
		got, dropped := Fit(c.c, c.ctx)
		if got != c.want || !slices.Equal(dropped, c.dropped) {
			t.Errorf("%s: %+v dropped %q, want %+v dropped %q", c.name, got, dropped, c.want, c.dropped)
		}
		if fs := Check(got, c.ctx); len(fs) > 0 {
			t.Errorf("%s: the fitted combination fails: %s", c.name, DescribeFindings(fs))
		}
	}
}
