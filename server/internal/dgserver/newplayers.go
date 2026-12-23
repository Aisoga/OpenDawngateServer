package dgserver

import (
	"fmt"
	"math"

	"dawngate/server/internal/blaze"
)

// checkNewPlayerFlags checks the new players' numbers (--new-player-games, --waypoints-new-player, --test-full-match).
func checkNewPlayerFlags(n blaze.NewPlayers) error {
	switch {
	case n.Games < 0:
		return fmt.Errorf("--new-player-games must be a whole number of 0 or more")
	case math.IsNaN(n.Bonus) || math.IsInf(n.Bonus, 0) || n.Bonus < 0:
		return fmt.Errorf("--waypoints-new-player must be a number of 0 or more")
	case n.TestFullMatch < 0:
		return fmt.Errorf("--test-full-match must be a whole number of 0 or more")
	}
	return nil
}

// newPlayersOf are the server's new-player settings and their start-up lines (none with the feature off and no test
// aid). --test-full-match is refused while the limits are on, i.e. on a public address, as --test-admin is: a match of
// two friends must not pay the bonus there.
func newPlayersOf(n blaze.NewPlayers, limitsOn bool) (blaze.NewPlayers, []string) {
	var lines []string
	if n.TestFullMatch > 0 {
		if limitsOn {
			n.TestFullMatch = 0
			lines = append(lines, "TEST: --test-full-match: refused: the limits are on (a public address)")
		} else {
			lines = append(lines, fmt.Sprintf("TEST: a match with at least %d human(s) counts as a full 5v5, bots allowed "+
				"(--test-full-match, a test aid)", n.TestFullMatch))
		}
	}
	if n.Games > 0 {
		lines = append(lines, fmt.Sprintf("new players: an account with fewer than %d full 5v5 matches is new "+
			"(--new-player-games %d); a full match with one pays everyone x%g of its Waypoints on top (--waypoints-new-player %g)",
			n.Games, n.Games, n.Bonus, n.Bonus))
	}
	return n, lines
}
