package dgserver

import (
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
)

// The economy reset's flags (ECON7): the reset only with the economy on (refused otherwise, also through Run), the
// gift's numbers taken, a number past 2^32-1 refused; off by default.
func TestApplyResetFlags(t *testing.T) {
	cfg := func(economy, reset bool) config {
		c := config{economy: economy, reset: blaze.DefaultEconomyReset()}
		c.reset.Enabled = reset
		return c
	}
	c := cfg(false, true)
	if err := applyResetFlags(&c, 1500, 30, 3000); err == nil || !strings.Contains(err.Error(), "--economy-reset needs --economy on") {
		t.Errorf("the reset without the economy: %v", err)
	}
	c = cfg(true, true)
	if err := applyResetFlags(&c, 2000, 10, 500); err != nil || c.reset != (blaze.EconomyReset{Enabled: true, Gift: 2000, PerGame: 10, GamesCap: 500}) {
		t.Errorf("on: %+v %v", c.reset, err)
	}
	c = cfg(false, false)
	if err := applyResetFlags(&c, 1500, 30, 3000); err != nil || c.reset.Enabled {
		t.Errorf("off: %+v %v", c.reset, err)
	}
	c = cfg(true, true)
	if err := applyResetFlags(&c, 1<<32, 30, 3000); err == nil || !strings.Contains(err.Error(), "--economy-reset-gift must be at most") {
		t.Errorf("a gift past 2^32-1: %v", err)
	}
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"--economy-reset", "--print-ports"}, 2},
		{[]string{"--economy", "off", "--economy-reset", "--print-ports"}, 2},
		{[]string{"--economy", "on", "--economy-reset", "--economy-reset-gift", "500", "--print-ports"}, 0},
		{[]string{"--economy", "on", "--economy-reset-gift-per-game", "0", "--print-ports"}, 0},
	} {
		if code := Run(tc.args, Hooks{}); code != tc.want {
			t.Errorf("%v: exit %d, want %d", tc.args, code, tc.want)
		}
	}
}
