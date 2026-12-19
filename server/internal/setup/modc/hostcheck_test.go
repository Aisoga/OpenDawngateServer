package modc

import (
	"reflect"
	"strings"
	"testing"
)

// hostTmRanks is gms/tests/test_mods.cpp's TmRanks() (server/testdata/modrules/hostmod.json's tm_ranks block).
func hostTmRanks() *HostLevelling {
	return &HostLevelling{MaxAbilityRank: 6, MaxUltimateRank: 4, AbilityRankFrequency: 0x00020002,
		UltimateRankFrequency: 0x00010005,
		AbilityCaps:           []int{2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6},
		UltimateCaps:          []int{0, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 3, 3, 3, 3, 3, 4},
		Points:                []int{0, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0},
		StartRanks:            HostRanks{Q: 1, W: 1, E: 1}, UltimateLevels: []int{5, 10, 15, 20}}
}

// hostByPoints is test_mods.cpp's ByPoints(): classic's gate, R by points with 4 ranks.
func hostByPoints() *HostLevelling {
	l := &HostLevelling{MaxAbilityRank: 5, MaxUltimateRank: 4, AbilityRankFrequency: 2, UltimateRankFrequency: 5}
	for lv := 1; lv <= 20; lv++ {
		l.AbilityCaps = append(l.AbilityCaps, min((lv+1)/2, 5))
		u := (lv - 1) / 5
		if lv >= 19 {
			u = 4
		}
		l.UltimateCaps = append(l.UltimateCaps, u)
		l.Points = append(l.Points, 1)
	}
	return l
}

// TestHostLevellingRefusals (MODFIX2 R10): HostLevellingCheck is the host's CheckLevelling, case for case with
// gms/tests/test_mods.cpp's ModsLevellingRefusals and ModsSchedule's refusals (the same blocks, the same texts), and
// every refusal a mod.json can express is refused by Check, so a mod modc accepts is never one the host refuses.
func TestHostLevellingRefusals(t *testing.T) {
	if r, w := HostLevellingCheck(hostTmRanks()); r != "" {
		t.Fatalf("TmRanks: %s %s", r, w)
	}
	if r, w := HostLevellingCheck(hostByPoints()); r != "" {
		t.Fatalf("ByPoints: %s %s", r, w)
	}
	// modc writes TmRanks for tm_ranks
	if got := checkGood(t, "tm_ranks").HostMod().Levelling; !reflect.DeepEqual(got, hostTmRanks()) {
		t.Errorf("tm_ranks' block %+v", got)
	}
	cases := []struct {
		name, want string // want: the host's text ("" for its CHECK(!empty) cases: any refusal)
		mut        func(l *HostLevelling)
		base       func() *HostLevelling
	}{
		{"the reviewer's: maxima 3/3, Q at 5, R at 2 with three levels", "a Q/W/E start rank above maxAbilityRank",
			func(l *HostLevelling) {
				l.MaxAbilityRank, l.MaxUltimateRank, l.StartRanks.Q, l.StartRanks.R = 3, 3, 5, 2
				l.UltimateLevels = []int{6, 11, 16}
			}, hostTmRanks},
		{"then Q at 1: R 2 + 3 levels above 3", "R's start rank plus the ultimate's levels above maxUltimateRank",
			func(l *HostLevelling) {
				l.MaxAbilityRank, l.MaxUltimateRank, l.StartRanks.Q, l.StartRanks.R = 3, 3, 1, 2
				l.UltimateLevels = []int{6, 11, 16}
			}, hostTmRanks},
		{"R at 5", "R's start rank above maxUltimateRank", func(l *HostLevelling) { l.StartRanks.R = 5 }, hostTmRanks},
		{"W at 7", "a Q/W/E start rank above maxAbilityRank", func(l *HostLevelling) { l.StartRanks.W = 7 }, hostTmRanks},
		{"E at 3", "a Q/W/E start rank above the level-1 cap", func(l *HostLevelling) { l.StartRanks.E = 3 }, hostTmRanks},
		{"abilityCaps[7] 6", "abilityCaps differ from abilityRankFrequency's cap at level 8",
			func(l *HostLevelling) { l.AbilityCaps[7] = 6 }, hostTmRanks},
		{"ultimateCaps[19] 3", "ultimateCaps differ from ultimateRankFrequency's cap at level 20",
			func(l *HostLevelling) { l.UltimateCaps[19] = 3 }, hostTmRanks},
		{"R at level 4 where the cap is 0", "the ultimate's planned rank above its cap at level 4 (the game would refuse it)",
			func(l *HostLevelling) { l.UltimateLevels = []int{4, 10, 15, 20} }, hostTmRanks},
		{"R by points from rank 1", "the ultimate's planned rank above its cap at level 1 (the game would refuse it)",
			func(l *HostLevelling) { l.StartRanks.R = 1 }, hostByPoints},
		{"five ultimate levels", "", func(l *HostLevelling) { l.UltimateLevels = []int{5, 10, 15, 20, 20} }, hostTmRanks},
		{"a table of 21", "", func(l *HostLevelling) { l.UltimateCaps = append(l.UltimateCaps, 4) }, hostTmRanks},
		{"points of 19", "", func(l *HostLevelling) { l.Points = l.Points[:19] }, hostTmRanks},
		{"ultimate levels 5, 5", "", func(l *HostLevelling) { l.UltimateLevels = []int{5, 5} }, hostTmRanks},
		{"maxAbilityRank 9", "", func(l *HostLevelling) { l.MaxAbilityRank = 9 }, hostTmRanks},
		{"4 points at a level", "", func(l *HostLevelling) { l.Points[3] = 4 }, hostTmRanks},
	}
	for _, c := range cases {
		l := c.base()
		c.mut(l)
		rule, why := HostLevellingCheck(l)
		if rule == "" || (c.want != "" && why != c.want) {
			t.Errorf("%s: %q %q, the host's %q", c.name, rule, why, c.want)
		}
	}

	// every refusal a mod.json can say: Check refuses it (ModsLevellingRefusals' blocks as levelling blocks)
	for _, c := range []struct{ name, block string }{
		{"the reviewer's", `{"abilityRanks": 3, "ultimateRanks": 3, "gate": {"k": 3, "every": 2}, "ultimateLevels": [6, 11, 16], "startRanks": {"q": 5, "r": 2}}`},
		{"R 2 + 3 levels above 3", `{"abilityRanks": 3, "ultimateRanks": 3, "gate": {"k": 3, "every": 2}, "ultimateLevels": [6, 11, 16], "startRanks": {"q": 1, "r": 2}}`},
		{"R at 5", `{"abilityRanks": 6, "ultimateRanks": 4, "gate": {"k": 3, "every": 2}, "ultimateLevels": [5, 10, 15, 20], "startRanks": {"q": 1, "w": 1, "e": 1, "r": 5}}`},
		{"W at 7", `{"abilityRanks": 6, "ultimateRanks": 4, "gate": {"k": 3, "every": 2}, "ultimateLevels": [5, 10, 15, 20], "startRanks": {"q": 1, "w": 7, "e": 1}}`},
		{"E at 3", `{"abilityRanks": 6, "ultimateRanks": 4, "gate": {"k": 3, "every": 2}, "ultimateLevels": [5, 10, 15, 20], "startRanks": {"q": 1, "w": 1, "e": 3}}`},
		{"R at level 4", `{"abilityRanks": 6, "ultimateRanks": 4, "gate": {"k": 3, "every": 2}, "ultimateLevels": [4, 10, 15, 20], "startRanks": {"q": 1, "w": 1, "e": 1}}`},
		{"R by points from rank 1", `{"ultimateRanks": 4, "startRanks": {"r": 1}}`},
		// the known difference before MODFIX2 (Check took it): R by points from rank 1 with points that add up
		{"R by points from rank 1, its points spendable", `{"ultimateRanks": 4, "startRanks": {"r": 1}, "points": [0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0]}`},
		{"five ultimate levels", `{"ultimateRanks": 4, "ultimateLevels": [5, 10, 15, 20, 20]}`},
		{"ultimate levels 5, 5", `{"ultimateRanks": 4, "ultimateLevels": [5, 5]}`},
		{"9 ranks", `{"abilityRanks": 9}`},
		{"4 points at a level", `{"points": [1, 1, 1, 4, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 0]}`},
	} {
		r, _ := Check(writeRaw(t, "tm_lvl", modJSON("tm_lvl", "Levelling", `"levelling": `+c.block)))
		if r.OK {
			t.Errorf("%s: Check takes a block the host refuses", c.name)
			continue
		}
		for _, f := range r.Findings {
			if f.Severity == Error && !strings.HasPrefix(f.Rule, "levelling.") {
				t.Errorf("%s: %s", c.name, f)
			}
		}
	}
	// the fixtures' and the private mod's blocks: the host takes them (TestGoodFixtures and the private test check them)
	for _, n := range []string{"tm_ranks", "tm_rules", "tm_maps"} {
		if l := checkGood(t, n).HostMod().Levelling; l != nil {
			if r, w := HostLevellingCheck(l); r != "" {
				t.Errorf("%s: %s", n, w)
			}
		}
	}
}
