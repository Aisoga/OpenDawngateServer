package gmshost

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
)

// testGameMod is tm_ranks' block (the fixture's HostMod) with a version and its variant Level.
func testGameMod(t *testing.T) *GameMod {
	t.Helper()
	m, err := modc.Load(filepath.Join("..", "..", "testdata", "mods", "tm_ranks"))
	if err != nil {
		t.Fatal(err)
	}
	gm := &GameMod{HostMod: *m.HostMod(), Level: "SM_Map_v5_mod_tm_ranks"}
	gm.Version = strings.Repeat("ab", 32)
	return gm
}

// MOD4 (R5): createGame's mod on the wire: modc's host block flattened beside level; the shared examples hold the
// line (the C++ side, MOD5, reads them).
func TestModEncode(t *testing.T) {
	g := practice
	g.Mode, g.Descriptors, g.Mod = ModeCustom, 2, testGameMod(t)
	got, err := Encode(g)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.TrimSuffix(string(got), "\n")
	for _, want := range []string{`"mod":{"id":"tm_ranks","title":"Test Ranks","version":"` + strings.Repeat("ab", 32) + `",` +
		`"needsRankGate":true,"levelling":{"maxAbilityRank":6,"maxUltimateRank":4,"abilityRankFrequency":131074,` +
		`"ultimateRankFrequency":65541,`, `"level":"SM_Map_v5_mod_tm_ranks"}}`} {
		if !strings.Contains(line, want) {
			t.Errorf("the line lacks %s:\n%s", want, line)
		}
	}
	back, err := Decode(got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, g) {
		t.Errorf("decoded %+v, want %+v", back, g)
	}
	all := strings.Join(examples(t), "\n")
	if want := `"features":["rules","rules2","maprules","maprules2","longlines","startack","skinfall","pause","mods",` +
		`"rankgate"]}`; !strings.Contains(all, want) {
		t.Errorf("the examples lack %s", want)
	}
	// the createGame line is an example both suites round-trip since MOD5b (the C++ codec reads mod)
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "data", "host_control_examples.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.ReplaceAll(string(b), "\r", ""), "\n"+line+"\n") {
		t.Errorf("the examples lack the line\n%s", line)
	}
}

// MOD4 (A3): a host whose hello names "mods" gets createGame's mod; one without it gets none, and the server's log
// says so.
func TestModStrip(t *testing.T) {
	mod := testGameMod(t)
	for _, c := range []struct {
		name     string
		features []string
		want     *GameMod
	}{
		{"with the feature", []string{FeatureRules, FeatureMapRules, FeatureMods, FeatureRankGate}, mod},
		{"an older host", []string{FeatureRules, FeatureMapRules}, nil},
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
			g.Mod = mod
			rec := newRecorder()
			if _, err := f.m.Start(g, rec.Events()); err != nil {
				t.Fatal(err)
			}
			rec.wait(t)
			cg := <-got
			if !reflect.DeepEqual(cg.Mod, c.want) {
				t.Errorf("host got mod %+v, want %+v", cg.Mod, c.want)
			}
			log := f.log.String()
			const strip = `match 1: the mod tm_ranks ("Test Ranks") left out of createGame: the host's hello lacks "mods"; ` +
				`the game plays without it`
			if strings.Contains(log, strip) != (c.want == nil) {
				t.Errorf("log (want the strip line %v):\n%s", c.want == nil, log)
			}
		})
	}
}

// MOD4 (A5): a host machine whose copy lacks the game's mod in its version is not chosen: at home the game runs on
// this machine instead (logged), in another region at home with FellBackMod; a machine that holds it is chosen.
func TestModPlacement(t *testing.T) {
	mod := testGameMod(t)
	held := []OfferedMod{{ID: "tm_ranks", Version: mod.Version}}
	other := []OfferedMod{{ID: "tm_ranks", Version: strings.Repeat("cd", 32)}}
	for _, c := range []struct {
		name string
		mods []OfferedMod
		site string
		why  string
	}{
		{"no mods", nil, LocalSite, "its copy has no mod tm_ranks"},
		{"another version", other, LocalSite, "its copy's mod tm_ranks is cdcdcdcdcdcdcdcd, not the server's abababababababab"},
		{"the version", held, "h2", ""},
	} {
		t.Run("home: "+c.name, func(t *testing.T) {
			f := newFixture(t, 1, playUntilKilled)
			f.m.AddTestMachine("h2", &FakeLauncher{Run: playUntilKilled}, NewPool(21042, 21046), "203.0.113.8")
			f.m.SetMachineMods("h2", c.mods)
			g := custom(1)
			g.Mod = mod
			rec := newRecorder()
			mt, err := f.m.Start(g, rec.Events())
			if err != nil {
				t.Fatal(err)
			}
			if site, _, _, _ := mt.Placement(); site != c.site {
				t.Errorf("on %s, want %s", site, c.site)
			}
			waitReady(t, rec)
			mt.Abort("test over")
			log := f.log.String()
			if c.why != "" && !strings.Contains(log, "host machine h2 not chosen for a game with mod tm_ranks: "+c.why) {
				t.Errorf("log lacks why:\n%s", log)
			}
		})
	}
	t.Run("a classic game still goes to the machine", func(t *testing.T) {
		f := newFixture(t, 1, playUntilKilled)
		f.m.AddTestMachine("h2", &FakeLauncher{Run: playUntilKilled}, NewPool(21042, 21046), "203.0.113.8")
		rec := newRecorder()
		mt, err := f.m.Start(custom(1), rec.Events())
		if err != nil {
			t.Fatal(err)
		}
		if site, _, _, _ := mt.Placement(); site != "h2" {
			t.Errorf("on %s", site)
		}
		waitReady(t, rec)
		mt.Abort("test over")
	})
	for _, c := range []struct {
		name     string
		mods     []OfferedMod
		site, fb string
	}{{"away: no mods", nil, LocalSite, FellBackMod}, {"away: the version", held, "na1", ""}} {
		t.Run(c.name, func(t *testing.T) {
			f := newRegionFixture(t, 1, &FakeLauncher{Run: playUntilKilled})
			f.m.SetMachineMods("na1", c.mods)
			g := custom(1)
			g.Mod = mod
			rec := newRecorder()
			mt, err := f.m.StartIn(g, rec.Events(), Want{Region: "na"})
			if err != nil {
				t.Fatal(err)
			}
			region := "na"
			if c.fb != "" {
				region = "eu"
			}
			wantPlacement(t, mt, c.site, region, "na", c.fb)
			waitReady(t, rec)
			mt.Abort("test over")
		})
	}
}

// MOD4FIX F2: createGame's mod without a version (the host copy has no build of it) is never built: Start and StartIn
// refuse the game with an error, nothing is launched.
func TestModNoVersionRefused(t *testing.T) {
	launched := false
	f := newFixture(t, 1, func(Env, *FakeProcess) { launched = true })
	g := custom(1)
	g.Mod = testGameMod(t)
	g.Mod.Version = ""
	if _, err := f.m.Start(g, newRecorder().Events()); err == nil || !strings.Contains(err.Error(), "no version") {
		t.Errorf("Start: %v", err)
	}
	if _, err := f.m.StartIn(g, newRecorder().Events(), Want{Region: "na"}); err == nil || !strings.Contains(err.Error(), "no version") {
		t.Errorf("StartIn: %v", err)
	}
	if launched {
		t.Error("a host was launched")
	}
}

// MOD4: the registration's rule on an agent's mods.
func TestCheckOfferedMods(t *testing.T) {
	v := strings.Repeat("0a", 32)
	if err := checkOfferedMods([]OfferedMod{{"tm_ranks", v}, {"tm_rules", v}}); err != nil {
		t.Error(err)
	}
	for _, bad := range [][]OfferedMod{
		{{"TM", v}}, {{"tm_ranks", "abc"}}, {{"tm_ranks", strings.ToUpper(v)}}, {{"tm_ranks", v}, {"tm_ranks", v}},
	} {
		if err := checkOfferedMods(bad); err == nil {
			t.Errorf("%v taken", bad)
		}
	}
	if got := describeMachineMods("na1", []OfferedMod{{"tm_ranks", v}}); got != "host machine na1: mods tm_ranks 0a0a0a0a0a0a0a0a" {
		t.Errorf("%q", got)
	}
}
