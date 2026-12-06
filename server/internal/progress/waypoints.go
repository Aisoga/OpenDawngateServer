package progress

import (
	"math"
	"time"
)

// The Waypoints income (M36, ECON4): a finished game pays the paid currency (Waypoints, the account's PC) next to
// Destiny, decided by the server only, never by a match host. The original never paid Waypoints for playing (they were
// bought with money); the rule and its numbers are ours:
//
//	Waypoints = floor(k × (PerMinute × min(minutes, MinutesCap) + Win·won + FirstWin·firstWinOfTheDay))
//
// with k = 1 for a game with humans on both teams that counts for the Leaderboard, PracticeFactor for any other
// (practice, bots, a practice group's, unrated, rules, a map's or the lobby's own victory); nothing for a game shorter
// than MinMinutes and nothing for a player who left before the end. The minutes are the smaller of the host's reported
// length and the server's own clock (PaidMinutes). DailyCap (0 = none) limits what an account gets from games per UTC
// day (Capped).

// WaypointRules are the income's numbers (dgserver --waypoints-*).
type WaypointRules struct {
	PerMinute      float64 // Waypoints per match minute
	MinutesCap     float64 // the most minutes paid
	Win            float64 // a won game's bonus
	FirstWin       float64 // the bonus of the first win of the UTC day (the same notion as the bag's first-win points)
	PracticeFactor float64 // k of a game without humans on both teams, or one that doesn't count (practice, unrated, rules)
	MinMinutes     float64 // a shorter game pays nothing
	DailyCap       uint32  // the most Waypoints an account gets from games per UTC day (0 = no cap)
}

// The default numbers: about ten games with humans on both teams buy a 750-Waypoint skin (a 25-minute game pays 62
// lost, 87 won).
const (
	DefaultWaypointsPerMinute      = 2.5
	DefaultWaypointsMinutesCap     = 45
	DefaultWaypointsWin            = 25
	DefaultWaypointsFirstWin       = 60
	DefaultWaypointsPracticeFactor = 0.5
	DefaultWaypointsMinMinutes     = 10
)

// DefaultWaypointRules are the default numbers, without a daily cap.
func DefaultWaypointRules() WaypointRules {
	return WaypointRules{PerMinute: DefaultWaypointsPerMinute, MinutesCap: DefaultWaypointsMinutesCap,
		Win: DefaultWaypointsWin, FirstWin: DefaultWaypointsFirstWin, PracticeFactor: DefaultWaypointsPracticeFactor,
		MinMinutes: DefaultWaypointsMinMinutes}
}

// PaidMinutes is the match length the income pays for: the smaller of the host's reported length (finishGame's
// durationMs) and the server's own clock since the game went IN_GAME (0 or less = unknown, so nothing is paid), in
// minutes. A host can't make a game longer than the server saw it.
func PaidMinutes(hostMs int64, server time.Duration) float64 {
	if hostMs <= 0 || server <= 0 {
		return 0
	}
	return min(float64(hostMs)/60000, server.Minutes())
}

// K is the factor of a game: 1 with humans on both teams in a game that counts (g.FullRate), else PracticeFactor.
func (r WaypointRules) K(g Game) float64 {
	if g.FullRate {
		return 1
	}
	return r.PracticeFactor
}

// Eligible reports whether the game pays at all: the player stayed to the end and it lasted at least MinMinutes.
func (r WaypointRules) Eligible(g Game) bool {
	return !g.LeftEarly && g.PaidMinutes > 0 && g.PaidMinutes >= r.MinMinutes
}

// For is the Waypoints one player's game pays, before the daily cap. g.FirstWin counts only with g.Won.
func (r WaypointRules) For(g Game) uint32 {
	if !r.Eligible(g) {
		return 0
	}
	v := r.PerMinute * min(g.PaidMinutes, r.MinutesCap)
	if g.Won {
		v += r.Win
		if g.FirstWin {
			v += r.FirstWin
		}
	}
	w := math.Floor(r.K(g) * v)
	switch {
	case w <= 0 || math.IsNaN(w):
		return 0
	case w >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(w)
}

// Capped is w limited by the daily cap, given what the account already got from games this UTC day.
func (r WaypointRules) Capped(w, earnedToday uint32) uint32 {
	if r.DailyCap == 0 {
		return w
	}
	if earnedToday >= r.DailyCap {
		return 0
	}
	return min(w, r.DailyCap-earnedToday)
}
