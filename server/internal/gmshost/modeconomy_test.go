package gmshost

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
)

// itemsGameMod is tm_economy's block (the fixture's HostMod: economy and items) with a version and its variant Level.
func itemsGameMod(t *testing.T) *GameMod {
	t.Helper()
	m, err := modc.Load(filepath.Join("..", "..", "testdata", "mods", "interface2", "tm_economy"))
	if err != nil {
		t.Fatal(err)
	}
	gm := &GameMod{HostMod: *m.HostMod(), Level: "SM_Map_v5_mod_tm_economy"}
	gm.Version = strings.Repeat("cd", 32)
	return gm
}

// economyGameMod is the same mod with the economy block alone; its build has no variant Level.
func economyGameMod(t *testing.T) *GameMod {
	gm := itemsGameMod(t)
	gm.Items, gm.Level = false, ""
	return gm
}

// A mod's items on the wire: only that it has some, after economy; the shared examples hold the line and the hello.
func TestModItemsEncode(t *testing.T) {
	g := practice
	g.Mode, g.Descriptors, g.Mod = ModeCustom, 2, itemsGameMod(t)
	got, err := Encode(g)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSuffix(string(got), "\n")
	if want := `"shutdown":9}},"items":true,"level":"SM_Map_v5_mod_tm_economy"}}`; !strings.HasSuffix(line, want) {
		t.Errorf("the line doesn't end with %s:\n%s", want, line)
	}
	back, err := Decode(got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, g) {
		t.Errorf("decoded %+v, want %+v", back, g)
	}
	all := "\n" + strings.Join(examples(t), "\n") + "\n"
	if !strings.Contains(all, "\n"+line+"\n") {
		t.Errorf("the examples lack the line\n%s", line)
	}
	if want := `"mods","modeconomy","moditems","rankgate"]}`; !strings.Contains(all, want) {
		t.Errorf("the examples lack %s", want)
	}
}

// The economy block on the wire: createGame's mod.economy as mod.json states it, before level; the shared examples hold
// the line (both suites round-trip it) and the hello of a host that names the feature.
func TestModEconomyEncode(t *testing.T) {
	g := practice
	g.Mode, g.Descriptors, g.Mod = ModeCustom, 2, economyGameMod(t)
	got, err := Encode(g)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSuffix(string(got), "\n")
	const want = `"needsRankGate":false,"economy":{"xp":{"majorCamps":0.7,"otherCamps":0.9,"takedowns":0.4},` +
		`"deathTimer":{"shorterBy":6,"until":4,"gone":15},"baseSpeed":{"bonus":0.6,"fade":5,"guardian":3},` +
		`"powerLevel":{"vim":150},"takedownVim":{"base":240,"perLevelAbove":12,"perLevelBelow":6,"min":90,"max":480,` +
		`"shutdown":9}},"level":""}}`
	if !strings.Contains(line, want) {
		t.Errorf("the line lacks %s:\n%s", want, line)
	}
	back, err := Decode(got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, g) {
		t.Errorf("decoded %+v, want %+v", back, g)
	}
	all := "\n" + strings.Join(examples(t), "\n") + "\n"
	if !strings.Contains(all, "\n"+line+"\n") {
		t.Errorf("the examples lack the line\n%s", line)
	}
	if want := `"pause","mods","modeconomy","rankgate"]}`; !strings.Contains(all, want) {
		t.Errorf("the examples lack %s", want)
	}
}

// A mod with an economy block goes only to a host that names modeconomy too: for any other the whole mod is left out and
// the server's log names the feature; so one with items for a host that doesn't name moditems. A mod without the blocks
// needs only mods, as before.
func TestModEconomyStrip(t *testing.T) {
	economy, ranks, items := economyGameMod(t), testGameMod(t), itemsGameMod(t)
	for _, c := range []struct {
		name     string
		mod      *GameMod
		features []string
		lacks    string
	}{
		{"with the feature", economy, []string{FeatureMods, FeatureModEconomy}, ""},
		{"a host from before the block", economy, []string{FeatureMods, FeatureRankGate}, FeatureModEconomy},
		{"a host without mods", economy, []string{FeatureRules}, FeatureMods},
		{"a mod without the block", ranks, []string{FeatureMods, FeatureRankGate}, ""},
		{"items with the feature", items, []string{FeatureMods, FeatureModEconomy, FeatureModItems}, ""},
		{"items on a host from before them", items, []string{FeatureMods, FeatureModEconomy}, FeatureModItems},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := make(chan CreateGame, 1)
			f := newFixture(t, 1, func(env Env, p *FakeProcess) {
				PlayHostWith(env, p, c.features, func(h *HostConn, cg CreateGame) error {
					got <- cg
					return h.Send(FinishGame{WinnerTeam: 1, DurationMs: 60000, Reason: "guardian"})
				})
			})
			g := custom(1)
			g.Mod = c.mod
			rec := newRecorder()
			if _, err := f.m.Start(g, rec.Events()); err != nil {
				t.Fatal(err)
			}
			rec.wait(t)
			want := c.mod
			if c.lacks != "" {
				want = nil
			}
			if cg := <-got; !reflect.DeepEqual(cg.Mod, want) {
				t.Errorf("host got mod %+v, want %+v", cg.Mod, want)
			}
			log := f.log.String()
			if c.lacks == "" {
				if strings.Contains(log, "left out of createGame") {
					t.Errorf("log:\n%s", log)
				}
			} else if want := `match 1: the mod tm_economy ("Test Economy") left out of createGame: the host's hello lacks "` +
				c.lacks + `"; the game plays without it`; !strings.Contains(log, want) {
				t.Errorf("the log lacks %s:\n%s", want, log)
			}
		})
	}
}
