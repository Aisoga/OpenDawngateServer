package dgserver

import (
	"strings"
	"testing"
)

// The Leaderboard's activity rule's flags (LBACTIVE): --leaderboard-active-games 0 (off) to 1000 and
// --leaderboard-active-days 1 to 3650; anything else (or not a number) is exit 2.
func TestLeaderboardActiveFlags(t *testing.T) {
	for _, args := range [][]string{
		{"--leaderboard-active-games", "-1"}, {"--leaderboard-active-games", "1001"}, {"--leaderboard-active-games", "x"},
		{"--leaderboard-active-days", "0"}, {"--leaderboard-active-days", "3651"}, {"--leaderboard-active-days", "4w"},
	} {
		if code := Run(append(args, "--print-ports"), Hooks{}); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	for _, args := range [][]string{
		{"--leaderboard-active-games", "0"}, {"--leaderboard-active-games", "1000"},
		{"--leaderboard-active-days", "1"}, {"--leaderboard-active-days", "3650"},
	} {
		if code := Run(append(args, "--print-ports"), Hooks{}); code != 0 {
			t.Errorf("%v: exit %d, want 0", args, code)
		}
	}
}

// The start's activity line names the rule the Blaze server got: 3 rated games in 28 days by default, the flags'
// numbers, or off with 0 games.
func TestLeaderboardActiveAtStart(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "leaderboard activity: listed only with at least 3 rated games of any type in the last 28 days (--leaderboard-active-games"},
		{[]string{"--leaderboard-active-games", "5", "--leaderboard-active-days", "14"},
			"leaderboard activity: listed only with at least 5 rated games of any type in the last 14 days ("},
		{[]string{"--leaderboard-active-games", "0"}, "leaderboard activity: off, every account with enough games is listed ("},
	} {
		if log := runBriefly(t, t.TempDir(), c.args...); !strings.Contains(log, c.want) {
			t.Errorf("%v: the log lacks %q:\n%s", c.args, c.want, log)
		}
	}
}
