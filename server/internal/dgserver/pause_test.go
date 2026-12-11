package dgserver

import (
	"testing"
	"time"

	"dawngate/server/internal/blaze"
)

// PAUSE1: the pause's flags: the defaults, the limits, off.
func TestParsePause(t *testing.T) {
	d := blaze.DefaultPause()
	got, err := parsePause("on", d.PerTeam, d.OtherAfter, d.Max, d.Countdown)
	if err != nil || got != d {
		t.Errorf("defaults: %+v %v", got, err)
	}
	if got, err := parsePause("off", 3, time.Minute, 0, 0); err != nil || got.On || got.Max != 0 {
		t.Errorf("off: %+v %v", got, err)
	}
	if got, err := parsePause("on", 0, 1500*time.Millisecond, time.Hour, 9); err != nil || got.OtherAfter != time.Second ||
		got.Countdown != 9 {
		t.Errorf("limits: %+v %v", got, err)
	}
	for _, c := range []struct {
		on        string
		perTeam   int
		other     time.Duration
		max       time.Duration
		countdown int
		want      string
	}{
		{"maybe", 3, time.Minute, time.Minute, 3, "--pause: "},
		{"on", -1, time.Minute, time.Minute, 3, "--pause-per-team: -1 is not 0-99"},
		{"on", 100, time.Minute, time.Minute, 3, "--pause-per-team: 100 is not 0-99"},
		{"on", 3, -time.Second, time.Minute, 3, "--pause-other-after: -1s is not 0s-1h"},
		{"on", 3, time.Minute, 2 * time.Hour, 3, "--pause-max: 2h0m0s is not 0s-1h"},
		{"on", 3, time.Minute, time.Minute, 10, "--pause-countdown: 10 is not 0-9"},
	} {
		_, err := parsePause(c.on, c.perTeam, c.other, c.max, c.countdown)
		if err == nil || len(err.Error()) < len(c.want) || err.Error()[:len(c.want)] != c.want {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// the flags reach dgserver's start
	for _, args := range [][]string{{"--pause=off"}, {"--pause-per-team=5", "--pause-other-after=30s", "--pause-max=0",
		"--pause-countdown=0"}} {
		if code := Run(append(args, "--print-ports"), Hooks{}); code != 0 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code := Run([]string{"--pause-countdown=12", "--print-ports"}, Hooks{}); code != 2 {
		t.Errorf("--pause-countdown=12: exit %d", code)
	}
}
