package dgserver

import (
	"fmt"
	"math"

	"dawngate/server/internal/blaze"
)

// applyIncomeFlags checks the Waypoints income's numbers (--waypoints-*, ECON4) and, with the income on, gives new
// accounts blaze.IncomeStartPC Waypoints unless --start-pc was given (set: the flags given). cfg.income.Enabled is the
// economy's switch, decided before this runs.
func applyIncomeFlags(cfg *config, set map[string]bool) error {
	in := cfg.income
	for _, v := range []struct {
		name string
		val  float64
	}{{"waypoints-per-minute", in.PerMinute}, {"waypoints-minutes-cap", in.MinutesCap}, {"waypoints-win", in.Win},
		{"waypoints-first-win", in.FirstWin}, {"waypoints-practice-factor", in.PracticeFactor},
		{"waypoints-min-minutes", in.MinMinutes}} {
		if math.IsNaN(v.val) || math.IsInf(v.val, 0) || v.val < 0 {
			return fmt.Errorf("--%s must be a number of 0 or more", v.name)
		}
	}
	if in.PracticeFactor > 1 {
		return fmt.Errorf("--waypoints-practice-factor must be 0 to 1")
	}
	if p := cfg.skinDropChance; math.IsNaN(p) || p < 0 || p > 1 {
		return fmt.Errorf("--skin-drop-chance must be 0 to 1")
	}
	if in.Enabled && !set["start-pc"] {
		cfg.policy.StartPC = blaze.IncomeStartPC
	}
	return nil
}

// describeSkinDrops is the start-up line's text of the skin drop (with the income on).
func describeSkinDrops(chance, practiceFactor float64) string {
	if chance <= 0 {
		return "skin drops: off (--skin-drop-chance 0)"
	}
	return fmt.Sprintf("skin drops: a ward skin the player doesn't own in a game that pays Waypoints, chance %g "+
		"(x%g in practice and bot games); shaper skins don't drop (the reward reveal can't show them)", chance,
		practiceFactor)
}

// describeIncome is the start-up line's text of the Waypoints income.
func describeIncome(in blaze.Income) string {
	if !in.Enabled {
		return "Waypoints from games: off"
	}
	daily := "no daily cap"
	if in.DailyCap > 0 {
		daily = fmt.Sprintf("at most %d a day", in.DailyCap)
	}
	return fmt.Sprintf("Waypoints from games: %g a minute up to %g minutes, win +%g, first win of the day +%g, "+
		"practice and bot games x%g, none under %g minutes, %s", in.PerMinute, in.MinutesCap, in.Win, in.FirstWin,
		in.PracticeFactor, in.MinMinutes, daily)
}

// startPagesNote is the start line's part about the perk pages every account has without buying one (ALLPAGES): all
// of them unless --start-pages says less.
func startPagesNote(p blaze.Policy) string {
	if p.StartPages == 0 || p.StartPages >= p.PerkPages {
		return ", every account has all of them"
	}
	return fmt.Sprintf(", every account has %d", p.StartPages)
}
