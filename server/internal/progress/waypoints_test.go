package progress

import (
	"math"
	"testing"
	"time"
)

// The income formula with the default numbers (ECON4): each factor, the minutes cap, the 10-minute floor, a player who
// left; a 25-minute game with humans on both teams pays 62 lost and 87 won (the user's "about ten games for 750").
func TestWaypointsFormula(t *testing.T) {
	r := DefaultWaypointRules()
	for _, c := range []struct {
		name string
		g    Game
		want uint32
	}{
		{"25 min lost", Game{PaidMinutes: 25, FullRate: true}, 62},
		{"25 min won", Game{PaidMinutes: 25, FullRate: true, Won: true}, 87},
		{"25 min first win of the day", Game{PaidMinutes: 25, FullRate: true, Won: true, FirstWin: true}, 147},
		{"first win without a win counts nothing", Game{PaidMinutes: 25, FullRate: true, FirstWin: true}, 62},
		{"25 min practice lost (k 0.5)", Game{PaidMinutes: 25}, 31},
		{"25 min practice won", Game{PaidMinutes: 25, Won: true}, 43},
		{"25 min practice first win", Game{PaidMinutes: 25, Won: true, FirstWin: true}, 73},
		{"45 min: the cap", Game{PaidMinutes: 45, FullRate: true}, 112},
		{"80 min pays as 45", Game{PaidMinutes: 80, FullRate: true}, 112},
		{"80 min won pays as 45", Game{PaidMinutes: 80, FullRate: true, Won: true}, 137},
		{"exactly 10 min", Game{PaidMinutes: 10, FullRate: true}, 25},
		{"just under 10 min", Game{PaidMinutes: 9.99, FullRate: true, Won: true, FirstWin: true}, 0},
		{"no length", Game{FullRate: true, Won: true}, 0},
		{"left early", Game{PaidMinutes: 30, FullRate: true, Won: true, LeftEarly: true}, 0},
		{"fractional minutes round down", Game{PaidMinutes: 12.7, FullRate: true}, 31}, // 31.75
	} {
		if got := r.For(c.g); got != c.want {
			t.Errorf("%s: %d Waypoints, want %d", c.name, got, c.want)
		}
	}
	// the factors are settings: no practice income, a different rate and floor
	r2 := WaypointRules{PerMinute: 4, MinutesCap: 30, Win: 10, FirstWin: 0, PracticeFactor: 0, MinMinutes: 5}
	if got := r2.For(Game{PaidMinutes: 40, FullRate: true, Won: true}); got != 130 {
		t.Errorf("custom rules, full: %d, want 130", got)
	}
	if got := r2.For(Game{PaidMinutes: 40, Won: true}); got != 0 {
		t.Errorf("custom rules, practice factor 0: %d, want 0", got)
	}
	if got := r2.For(Game{PaidMinutes: 6, FullRate: true}); got != 24 {
		t.Errorf("custom rules, 6 min over a floor of 5: %d, want 24", got)
	}
	huge := WaypointRules{PerMinute: math.MaxFloat64, MinutesCap: 45, PracticeFactor: 1}
	if got := huge.For(Game{PaidMinutes: 20, FullRate: true}); got != math.MaxUint32 {
		t.Errorf("an overflowing rate: %d", got)
	}
}

// The minutes paid are the smaller of the host's length and the server's own clock; either unknown pays nothing.
func TestPaidMinutes(t *testing.T) {
	for _, c := range []struct {
		hostMs int64
		server time.Duration
		want   float64
	}{
		{25 * 60000, 30 * time.Minute, 25},
		{90 * 60000, 20 * time.Minute, 20}, // a host claiming a longer game than the server saw
		{20 * 60000, 20*time.Minute + 3*time.Second, 20},
		{0, 30 * time.Minute, 0},
		{30 * 60000, 0, 0}, // the server never saw the game in progress
		{30 * 60000, -time.Minute, 0},
	} {
		if got := PaidMinutes(c.hostMs, c.server); got != c.want {
			t.Errorf("PaidMinutes(%d, %v) = %v, want %v", c.hostMs, c.server, got, c.want)
		}
	}
}

// The daily cap limits what is left of the day; 0 is no cap.
func TestWaypointsDailyCap(t *testing.T) {
	r := DefaultWaypointRules()
	if got := r.Capped(87, 5000); got != 87 {
		t.Errorf("no cap: %d", got)
	}
	r.DailyCap = 200
	for _, c := range []struct{ w, earned, want uint32 }{
		{87, 0, 87}, {87, 113, 87}, {87, 150, 50}, {87, 200, 0}, {87, 250, 0}, {0, 0, 0},
	} {
		if got := r.Capped(c.w, c.earned); got != c.want {
			t.Errorf("Capped(%d, %d) = %d, want %d", c.w, c.earned, got, c.want)
		}
	}
}
