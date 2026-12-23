package dgserver

import (
	"math"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
)

// The new players' flags (M47): off by default with the bonus at 1 and no line in the start log; on, one line names
// both settings; a bad number stops the start; --test-full-match only without the limits.
func TestNewPlayerFlags(t *testing.T) {
	def := blaze.DefaultNewPlayers()
	if def != (blaze.NewPlayers{Bonus: 1}) {
		t.Errorf("the defaults: %+v", def)
	}
	if n, lines := newPlayersOf(def, false); n != def || lines != nil {
		t.Errorf("off: %+v %q", n, lines)
	}
	on := blaze.NewPlayers{Games: 5, Bonus: 0.5, TestFullMatch: 2}
	n, lines := newPlayersOf(on, false)
	if n != on || len(lines) != 2 || !strings.HasPrefix(lines[0], "TEST: a match with at least 2 human(s) counts as a full 5v5") ||
		!strings.Contains(lines[1], "--new-player-games 5") || !strings.Contains(lines[1], "--waypoints-new-player 0.5") {
		t.Errorf("on with the test aid: %+v %q", n, lines)
	}
	n, lines = newPlayersOf(on, true)
	if n != (blaze.NewPlayers{Games: 5, Bonus: 0.5}) || lines[0] != "TEST: --test-full-match: refused: the limits are on (a public address)" {
		t.Errorf("the test aid on a public server: %+v %q", n, lines)
	}
	for _, bad := range []blaze.NewPlayers{{Games: -1}, {Bonus: -0.1}, {Bonus: math.NaN()}, {Bonus: math.Inf(1)}, {TestFullMatch: -1}} {
		if checkNewPlayerFlags(bad) == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
	for _, c := range []struct {
		args []string
		code int
	}{{[]string{"--new-player-games", "5", "--waypoints-new-player", "1.5"}, 0}, {[]string{"--new-player-games", "-1"}, 2},
		{[]string{"--waypoints-new-player", "NaN"}, 2}, {[]string{"--test-full-match", "-2"}, 2}} {
		if code := Run(append(c.args, "--print-ports"), Hooks{}); code != c.code {
			t.Errorf("%q: exit %d, want %d", c.args, code, c.code)
		}
	}
}

// The settings reach the running server: its start log has them, and none of it with the feature off.
func TestNewPlayersAtStart(t *testing.T) {
	log := runBriefly(t, t.TempDir(), "--new-player-games", "5", "--test-full-match", "2", "--limits", "off")
	if !strings.Contains(log, "new players: an account with fewer than 5 full 5v5 matches is new (--new-player-games 5)") ||
		!strings.Contains(log, "TEST: a match with at least 2 human(s)") {
		t.Errorf("on:\n%s", log)
	}
	if log := runBriefly(t, t.TempDir(), "--new-player-games", "5", "--test-full-match", "2", "--limits", "on"); !strings.Contains(log,
		"TEST: --test-full-match: refused") {
		t.Errorf("with the limits on:\n%s", log)
	}
	if log := runBriefly(t, t.TempDir()); strings.Contains(log, "new player") {
		t.Errorf("off:\n%s", log)
	}
}
