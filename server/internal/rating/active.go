package rating

import "dawngate/server/internal/store"

// RatedGamesBy counts each account's rated games (by user id) in ms: a match Judge rates counts once for every human
// seat in it (the humans Rate rates: each account once, a human who left during the match too), whatever its game type
// (standard, draft or custom; since MODRATE a mod's board too, as a Draft game counts for every board). The
// Leaderboard's activity rule (LBACTIVE) counts them over the stored matches of its window (store.MatchesEnded), so
// the live game, the seed's replay and the rule agree on which games were rated.
func RatedGamesBy(ms []store.Match) map[int64]int {
	out := map[int64]int{}
	for _, m := range ms {
		if !Judge(m).Rated {
			continue
		}
		for _, st := range humans(m) {
			out[st.UserID]++
		}
	}
	return out
}
