package gmshost

import (
	"strings"
	"testing"
)

// MOD6 (R6): host machines report their copy's mods over the TLS link (AgentLink.Mods, the registration's
// AgentAuth.Mods) and the main server places a game with a mod by them: an agent whose copy holds the mod at the
// game's version is chosen; one without it, or with another version, is not, with the registration's line and the
// placement's.
func TestAgentModsPlacement(t *testing.T) {
	mod := testGameMod(t)
	other := strings.Repeat("cd", 32)
	for _, c := range []struct {
		name     string
		mods     []OfferedMod
		site     string
		regLine  string
		pickLine string
	}{
		{"the version", []OfferedMod{{ID: "tm_ranks", Version: mod.Version}}, "na1",
			"host machine na1: mods tm_ranks abababababababab", ""},
		{"another version", []OfferedMod{{ID: "tm_ranks", Version: other}}, LocalSite,
			"host machine na1: mods tm_ranks cdcdcdcdcdcdcdcd",
			"host machine na1 not chosen for a game with mod tm_ranks: its copy's mod tm_ranks is cdcdcdcdcdcdcdcd, not the server's abababababababab"},
		{"no mods", nil, LocalSite, "host machine na1: no mods (a game with a mod never runs there)",
			"host machine na1 not chosen for a game with mod tm_ranks: its copy has no mod tm_ranks"},
	} {
		t.Run(c.name, func(t *testing.T) {
			lm := newLinkMain(t, &FakeLauncher{Run: playUntilKilled}, nil)
			reported := c.mods
			linkAgent(t, lm, "na1", keyNA, linkVersion, &FakeLauncher{Run: playUntilKilled}, func(a *Agent) {
				a.Link.Mods = func() []OfferedMod { return reported }
			})
			waitSite(t, lm.m, "na1", true)
			got := lm.m.MachineMods("na1")
			if len(got) != len(c.mods) || (len(c.mods) == 1 && got["tm_ranks"] != c.mods[0].Version) {
				t.Errorf("the main server keeps %v", got)
			}
			g := custom(1)
			g.Mod = mod
			rec := newRecorder()
			mt, err := lm.m.StartIn(g, rec.Events(), Want{Region: "na"})
			if err != nil {
				t.Fatal(err)
			}
			if site, _, _, _ := mt.Placement(); site != c.site {
				t.Errorf("on %s, want %s", site, c.site)
			}
			waitReady(t, rec)
			mt.Abort("test over")
			log := lm.log.String()
			for _, want := range []string{c.regLine, c.pickLine} {
				if want != "" && !strings.Contains(log, want) {
					t.Errorf("the log lacks %q:\n%s", want, log)
				}
			}
		})
	}
}
