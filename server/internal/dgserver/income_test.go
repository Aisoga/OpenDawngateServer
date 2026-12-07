package dgserver

import (
	"math"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
)

// The Waypoints income's flags (ECON4): with the income on a new account starts with 100 Waypoints unless --start-pc
// was given; off, the start balance stays; bad numbers are refused.
func TestApplyIncomeFlags(t *testing.T) {
	base := func(on bool) config {
		c := config{policy: blaze.DefaultPolicy(), income: blaze.DefaultIncome()}
		c.income.Enabled = on
		return c
	}
	off := base(false)
	if err := applyIncomeFlags(&off, map[string]bool{}); err != nil || off.policy.StartPC != blaze.DefaultStartPC {
		t.Errorf("off: start PC %d, %v", off.policy.StartPC, err)
	}
	on := base(true)
	if err := applyIncomeFlags(&on, map[string]bool{}); err != nil || on.policy.StartPC != blaze.IncomeStartPC {
		t.Errorf("on: start PC %d, %v", on.policy.StartPC, err)
	}
	byHand := base(true)
	byHand.policy.StartPC = 0
	if err := applyIncomeFlags(&byHand, map[string]bool{"start-pc": true}); err != nil || byHand.policy.StartPC != 0 {
		t.Errorf("--start-pc 0 by hand: start PC %d, %v", byHand.policy.StartPC, err)
	}
	for _, bad := range []func(c *config){
		func(c *config) { c.income.PerMinute = -1 },
		func(c *config) { c.income.MinutesCap = math.NaN() },
		func(c *config) { c.income.Win = math.Inf(1) },
		func(c *config) { c.income.PracticeFactor = 1.5 },
		func(c *config) { c.income.MinMinutes = -0.5 },
	} {
		c := base(true)
		bad(&c)
		if err := applyIncomeFlags(&c, map[string]bool{}); err == nil {
			t.Errorf("%+v accepted", c.income)
		}
	}
	// Run checks the numbers after --economy (which switches the income on): a bad one stops it
	if code := Run([]string{"--economy", "on", "--waypoints-practice-factor", "2", "--print-ports"}, Hooks{}); code != 2 {
		t.Errorf("a practice factor of 2: exit %d, want 2", code)
	}
	if code := Run([]string{"--economy", "on", "--waypoints-daily-cap", "300", "--print-ports"}, Hooks{}); code != 0 {
		t.Errorf("--economy on with a daily cap: exit %d, want 0", code)
	}
	for _, p := range []float64{-0.01, 1.01, math.NaN(), math.Inf(1)} { // the skin drop's chance
		c := base(true)
		c.skinDropChance = p
		if err := applyIncomeFlags(&c, map[string]bool{}); err == nil {
			t.Errorf("--skin-drop-chance %g accepted", p)
		}
	}
	for _, p := range []float64{0, 0.02, 1} {
		c := base(true)
		c.skinDropChance = p
		if err := applyIncomeFlags(&c, map[string]bool{}); err != nil {
			t.Errorf("--skin-drop-chance %g: %v", p, err)
		}
	}
	if code := Run([]string{"--economy", "on", "--skin-drop-chance", "1.5", "--print-ports"}, Hooks{}); code != 2 {
		t.Errorf("--skin-drop-chance 1.5: exit %d, want 2", code)
	}
	if code := Run([]string{"--economy", "on", "--skin-drop-chance", "1", "--print-ports"}, Hooks{}); code != 0 {
		t.Errorf("--skin-drop-chance 1: exit %d, want 0", code)
	}
	if got := describeSkinDrops(0, 0.5); got != "skin drops: off (--skin-drop-chance 0)" {
		t.Errorf("drops off: %q", got)
	}
	if got := describeSkinDrops(blaze.DefaultSkinDropChance, 0.5); !strings.Contains(got, "chance 0.02 (x0.5 in practice") {
		t.Errorf("drops: %q", got)
	}
	if got := describeIncome(blaze.DefaultIncome()); got != "Waypoints from games: off" {
		t.Errorf("off: %q", got)
	}
	in := blaze.DefaultIncome()
	in.Enabled, in.DailyCap = true, 300
	if got := describeIncome(in); !strings.HasPrefix(got, "Waypoints from games: 2.5 a minute up to 45 minutes, win +25, "+
		"first win of the day +60, practice and bot games x0.5, none under 10 minutes, at most 300 a day") {
		t.Errorf("on: %q", got)
	}
}
