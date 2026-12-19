package rating

import (
	"testing"

	"dawngate/server/internal/store"
)

// TestEligibleIsJudgesRule (MODFIX R4): Judge is Eligible and then the end's two facts (a winner, as many humans on
// both teams, at least one each), for a game with a mod and the same game without it (the Standard board's rule), in
// the four cases of the brief: humans even without bots, humans even with bots filling the seats, humans uneven, a
// victory of its own (a kill race in the record). Eligible answers without the end's facts: the winner and the teams
// don't change it.
func TestEligibleIsJudgesRule(t *testing.T) {
	const race = `{"kills":20}`
	for _, c := range []struct {
		name               string
		team1, team2       int
		mapRules           string
		rated, eligibleWin bool
	}{
		{"humans even, no bots", 5, 5, "", true, true},
		{"humans even, bots fill", 2, 2, "", true, true},
		{"humans uneven", 2, 3, "", false, true},
		{"a victory of its own", 1, 1, race, false, false},
	} {
		for _, mod := range []string{"", testModRecord} {
			m := match("custom", 1, c.team1, c.team2)
			m.MapRules, m.Mod = c.mapRules, mod
			v, e := Judge(m), Eligible(m)
			if v.Rated != c.rated || e.Rated != c.eligibleWin || v.Mode != e.Mode || v.Reason != e.Reason ||
				v.Humans != e.Humans {
				t.Errorf("%s (mod %q): Judge %+v, Eligible %+v", c.name, mod, v, e)
			}
			if want := e.Rated && v.Humans[0] == v.Humans[1] && v.Humans[0] >= 1; v.Rated != want {
				t.Errorf("%s (mod %q): Judge %v, Eligible and the teams %v", c.name, mod, v.Rated, want)
			}
			if (mod != "") != (v.Mode == store.ModBoard("tm_ranks")) {
				t.Errorf("%s (mod %q): the board %s", c.name, mod, v.Mode)
			}
			m.Winner = 0
			if e2 := Eligible(m); e2 != e {
				t.Errorf("%s (mod %q): Eligible depends on the winner: %+v, %+v", c.name, mod, e, e2)
			}
			if v2 := Judge(m); v2.Rated || (e.Rated && v2.Why != "no winner") {
				t.Errorf("%s (mod %q): without a winner %+v", c.name, mod, v2)
			}
		}
	}
}
