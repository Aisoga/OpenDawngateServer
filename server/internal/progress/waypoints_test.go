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
		if got := r.For(c.g).Sum(); got != c.want {
			t.Errorf("%s: %d Waypoints, want %d", c.name, got, c.want)
		}
	}
	// the factors are settings: no practice income, a different rate and floor
	r2 := WaypointRules{PerMinute: 4, MinutesCap: 30, Win: 10, FirstWin: 0, PracticeFactor: 0, MinMinutes: 5}
	if got := r2.For(Game{PaidMinutes: 40, FullRate: true, Won: true}).Sum(); got != 130 {
		t.Errorf("custom rules, full: %d, want 130", got)
	}
	if got := r2.For(Game{PaidMinutes: 40, Won: true}).Sum(); got != 0 {
		t.Errorf("custom rules, practice factor 0: %d, want 0", got)
	}
	if got := r2.For(Game{PaidMinutes: 6, FullRate: true}).Sum(); got != 24 {
		t.Errorf("custom rules, 6 min over a floor of 5: %d, want 24", got)
	}
	huge := WaypointRules{PerMinute: math.MaxFloat64, MinutesCap: 45, PracticeFactor: 1}
	if got := huge.For(Game{PaidMinutes: 20, FullRate: true}).Sum(); got != math.MaxUint32 {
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
	if got := r.Capped(WaypointParts{Match: 87}, 5000).Sum(); got != 87 {
		t.Errorf("no cap: %d", got)
	}
	r.DailyCap = 200
	for _, c := range []struct{ w, earned, want uint32 }{
		{87, 0, 87}, {87, 113, 87}, {87, 150, 50}, {87, 200, 0}, {87, 250, 0}, {0, 0, 0},
	} {
		if got := r.Capped(WaypointParts{Match: c.w}, c.earned).Sum(); got != c.want {
			t.Errorf("Capped(%d, %d) = %d, want %d", c.w, c.earned, got, c.want)
		}
	}
}

// oldWaypoints is ECON4's formula as it was before the parts (M47), copied here so that the parts are held against it.
func oldWaypoints(r WaypointRules, g Game) uint32 {
	if g.LeftEarly || g.PaidMinutes <= 0 || g.PaidMinutes < r.MinMinutes {
		return 0
	}
	v := r.PerMinute * min(g.PaidMinutes, r.MinutesCap)
	if g.Won {
		v += r.Win
		if g.FirstWin {
			v += r.FirstWin
		}
	}
	k := r.PracticeFactor
	if g.FullRate {
		k = 1
	}
	w := math.Floor(k * v)
	switch {
	case w <= 0 || math.IsNaN(w):
		return 0
	case w >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(w)
}

// M47: a game's Waypoints by source add up to the old formula for every input: minutes in steps that leave fractions,
// win, first win, the factor k, a leaver, with the default numbers, 5/50/120, and numbers with fractions of their own.
// The match's part is what the same game pays without its first win; the first win's part is only there with one.
func TestWaypointPartsSum(t *testing.T) {
	def, user := DefaultWaypointRules(), DefaultWaypointRules()
	user.PerMinute, user.Win, user.FirstWin = 5, 50, 120
	odd := WaypointRules{PerMinute: 1.37, MinutesCap: 33.3, Win: 7.77, FirstWin: 0.45, PracticeFactor: 0.31, MinMinutes: 3}
	huge := WaypointRules{PerMinute: 1e8, MinutesCap: 45, Win: 1e9, FirstWin: 3e9, PracticeFactor: 0.5}
	n := 0
	for ri, r := range []WaypointRules{def, user, odd, huge} {
		for m := 0.0; m < 60; m += 0.07 {
			for bits := range 16 {
				g := Game{PaidMinutes: m, Won: bits&1 != 0, FirstWin: bits&2 != 0, FullRate: bits&4 != 0, LeftEarly: bits&8 != 0}
				p, want := r.For(g), oldWaypoints(r, g)
				if uint64(p.Match)+uint64(p.FirstWin)+uint64(p.Bonus) != uint64(want) || p.Sum() != want {
					t.Fatalf("rules %d, %+v: %+v, want a sum of %d", ri, g, p, want)
				}
				g.FirstWin = false
				if match := oldWaypoints(r, g); p.Match != match || p.Bonus != 0 || (bits&3 != 3 && p.FirstWin != 0) {
					t.Fatalf("rules %d, %+v: %+v, want a match part of %d", ri, g, p, match)
				}
				n++
			}
		}
	}
	if n < 50000 {
		t.Errorf("only %d inputs", n)
	}
	if p := user.For(Game{PaidMinutes: 30, Won: true, FirstWin: true, FullRate: true}); p != (WaypointParts{Match: 200, FirstWin: 120}) {
		t.Errorf("a 30-minute first win at 5/50/120: %+v", p)
	}
}

// M47: a limit cuts the bonus first, then the first win, then the match; the bonus is its factor times the game's
// whole, rounded down.
func TestWaypointPartsLimitAndBonus(t *testing.T) {
	p := WaypointParts{Match: 200, FirstWin: 120, Bonus: 320}
	for n, want := range map[uint32]WaypointParts{
		0: {}, 150: {Match: 150}, 200: {Match: 200}, 250: {Match: 200, FirstWin: 50}, 320: {Match: 200, FirstWin: 120},
		500: {Match: 200, FirstWin: 120, Bonus: 180}, 640: p, math.MaxUint32: p,
	} {
		if got := p.Limit(n); got != want {
			t.Errorf("Limit(%d) = %+v, want %+v", n, got, want)
		}
	}
	big := WaypointParts{Match: math.MaxUint32, FirstWin: 5, Bonus: 5}
	if big.Sum() != math.MaxUint32 || big.Limit(math.MaxUint32) != (WaypointParts{Match: math.MaxUint32}) {
		t.Errorf("big: %d, %+v", big.Sum(), big.Limit(math.MaxUint32))
	}
	for _, c := range []struct {
		factor float64
		p      WaypointParts
		want   uint32
	}{{1, WaypointParts{Match: 200, FirstWin: 120}, 320}, {0.5, WaypointParts{Match: 75}, 37}, {0, WaypointParts{Match: 75}, 0},
		{2, WaypointParts{}, 0}, {-1, WaypointParts{Match: 75}, 0}, {1e12, WaypointParts{Match: 75}, math.MaxUint32}} {
		if got := NewPlayerBonus(c.factor, c.p); got != c.want {
			t.Errorf("NewPlayerBonus(%g, %+v) = %d, want %d", c.factor, c.p, got, c.want)
		}
	}
}
