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
//
// Since M47 (NP2) the result comes by source (WaypointParts), with the new-player bonus on top (NewPlayerBonus).

// WaypointParts are a game's Waypoints by source, in the order they are paid when a limit cuts them (Limit).
type WaypointParts struct {
	Match    uint32 // the match: the time played and the win
	FirstWin uint32 // the first win of the UTC day
	Bonus    uint32 // the new-player bonus (M47)
}

// Sum is all of it together (at most MaxUint32).
func (p WaypointParts) Sum() uint32 {
	return uint32(min(uint64(p.Match)+uint64(p.FirstWin)+uint64(p.Bonus), math.MaxUint32))
}

// Limit is p cut to n Waypoints in all: the match is paid first, then the first win, then the bonus.
func (p WaypointParts) Limit(n uint32) WaypointParts {
	for _, v := range []*uint32{&p.Match, &p.FirstWin, &p.Bonus} {
		*v = min(*v, n)
		n -= *v
	}
	return p
}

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

// For is the Waypoints one player's game pays by source, before the daily cap and without the new-player bonus
// (NewPlayerBonus). g.FirstWin counts only with g.Won. The sum is the formula rounded down once; the match's part is
// its own share rounded down, the first win's part is the rest.
func (r WaypointRules) For(g Game) WaypointParts {
	if !r.Eligible(g) {
		return WaypointParts{}
	}
	v := r.PerMinute * min(g.PaidMinutes, r.MinutesCap)
	if !g.Won {
		return WaypointParts{Match: wholeWaypoints(r.K(g) * v)}
	}
	v += r.Win
	p := WaypointParts{Match: wholeWaypoints(r.K(g) * v)}
	if g.FirstWin {
		sum := wholeWaypoints(r.K(g) * (v + r.FirstWin))
		p.Match = min(p.Match, sum)
		p.FirstWin = sum - p.Match
	}
	return p
}

// NewPlayerBonus is the new-player bonus of a game that pays p before the daily cap (M47): factor times all of it,
// rounded down.
func NewPlayerBonus(factor float64, p WaypointParts) uint32 {
	return wholeWaypoints(factor * float64(p.Sum()))
}

// wholeWaypoints is v rounded down, within what a balance can hold.
func wholeWaypoints(v float64) uint32 {
	w := math.Floor(v)
	switch {
	case w <= 0 || math.IsNaN(w):
		return 0
	case w >= math.MaxUint32:
		return math.MaxUint32
	}
	return uint32(w)
}

// Capped is p limited by the daily cap, given what the account already got from games this UTC day.
func (r WaypointRules) Capped(p WaypointParts, earnedToday uint32) WaypointParts {
	if r.DailyCap == 0 {
		return p
	}
	return p.Limit(r.DailyCap - min(earnedToday, r.DailyCap))
}
