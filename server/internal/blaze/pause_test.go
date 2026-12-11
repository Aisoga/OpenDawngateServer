package blaze

import (
	"fmt"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
)

// PAUSE1: createGame's pause by the game's mode: nil with the pause off, On false for a matchmade game.
func TestPauseRulesByMode(t *testing.T) {
	s := &Server{}
	if s.pauseRules(gmshost.ModeCustom) != nil {
		t.Error("the zero settings must send none")
	}
	s.Pause = DefaultPause()
	want := gmshost.PauseRules{On: true, PerTeam: 3, OtherAfterS: 60, MaxS: 300, CountdownS: 3}
	for _, mode := range []string{gmshost.ModeCustom, gmshost.ModePractice} {
		if got := s.pauseRules(mode); got == nil || *got != want {
			t.Errorf("%s: %+v", mode, got)
		}
	}
	off := want
	off.On = false
	if got := s.pauseRules(gmshost.ModePvP); got == nil || *got != off {
		t.Errorf("pvp: %+v", got)
	}
	s.Pause.Max = 0
	s.Pause.OtherAfter = 90 * time.Second
	if got := s.pauseRules(gmshost.ModeCustom); got == nil || got.MaxS != 0 || got.OtherAfterS != 90 {
		t.Errorf("custom settings: %+v", got)
	}
	if DefaultPause().Describe() != "on in custom and practice games: 3 per team (no limit in a solo practice), the "+
		"other team may resume after 1m0s, the pause ends by itself after 5m0s, countdown 3 s" ||
		(PauseSettings{}).Describe() != "off" {
		t.Errorf("Describe: %q", DefaultPause().Describe())
	}
}

// PAUSE1: the System chat line of each pauseEvent: they tell the whole story on their own (who paused, the team's
// pauses left, when the other team may resume, the countdown, the automatic resume), a refusal only to the asker.
func TestPauseLines(t *testing.T) {
	for _, c := range []struct {
		e     gmshost.PauseEvent
		name  string
		want  string
		asker bool
	}{
		{gmshost.PauseEvent{Kind: gmshost.PausePaused, User: 1, Team: 1, Left: 2, Seconds: 60, Limit: 300}, "Aisoga",
			"Aisoga paused the game (Mortal team, 2 pauses left). The Spirit team may resume in 1 minute. The game " +
				"resumes by itself in 5 minutes.", false},
		{gmshost.PauseEvent{Kind: gmshost.PausePaused, User: 1, Team: 2, Left: 0, Seconds: 45}, "Bravo",
			"Bravo paused the game (Spirit team, no pauses left). The Mortal team may resume in 45 s.", false},
		{gmshost.PauseEvent{Kind: gmshost.PausePaused, User: 1, Team: 1, Left: -1, Limit: 300}, "Solo",
			"Solo paused the game. The game resumes by itself in 5 minutes.", false},
		{gmshost.PauseEvent{Kind: gmshost.PausePaused, Team: 1, Left: 1, Limit: 90}, "",
			"A player paused the game (Mortal team, 1 pause left). The game resumes by itself in 1:30 min.", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseOtherMayResume, Team: 2}, "", "The Spirit team may now resume the game.", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseResuming, User: 1, Team: 1, Seconds: 3}, "Aisoga", "Aisoga resumes the game in 3...", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseResuming, User: 1, Team: 1}, "Aisoga", "Aisoga resumes the game.", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseAutoResume, Team: 1, Seconds: 3, Limit: 300}, "",
			"The pause reached 5 minutes: the game resumes in 3...", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseCountdown, Seconds: 2}, "", "Resuming in 2...", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseResumed, Team: 1, Left: 2, Seconds: 83}, "",
			"The game runs again (paused 1:23 min; the Mortal team has 2 pauses left).", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseResumed, Team: 1, Left: -1, Seconds: 20}, "", "The game runs again (paused 20 s).", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseResumed, Team: 1, Seconds: 20, AtEnd: true}, "", "", false},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedOff}, "", "Pausing is off in this game.", true},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedMatchmade}, "", "Matchmade games can't be paused.", true},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedSpectator}, "", "Spectators can't pause the game.", true},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedNotRunning}, "",
			"The game can be paused only while the match runs.", true},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedNoPausesLeft}, "",
			"Your team has no pauses left in this match.", true},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedTooEarly, Seconds: 18}, "",
			"Only the team that paused may resume now; your team may resume in 18 s.", true},
		{gmshost.PauseEvent{Kind: gmshost.PauseRefused, Reason: gmshost.PauseRefusedResuming}, "", "The game is already resuming.", true},
		{gmshost.PauseEvent{Kind: "later"}, "", "", false},
	} {
		got, asker := PauseLine(c.e, c.name)
		if got != c.want || asker != c.asker {
			t.Errorf("%s/%s: %q (asker only %v), want %q (%v)", c.e.Kind, c.e.Reason, got, asker, c.want, c.asker)
		}
	}
}

// PAUSE1: each connection's ring of pause records: the next record in turn, never one that holds the same text, so a
// later pause's "Resuming in 2..." shows again without a count (the client shows a record only when its text changes;
// a shared ring with numbered repeats showed "Resuming in 2... (2)").
func TestPauseRing(t *testing.T) {
	var r pauseRing
	lines := []string{"paused", "resumes in 3", "Resuming in 2...", "Resuming in 1...", "runs again"}
	var got []int64
	for range 3 { // three pauses' lines: 15 lines on 8 records
		for _, l := range lines {
			got = append(got, r.take(l))
		}
	}
	for i, id := range got {
		if id < PauseNoteID || id >= PauseNoteID+PauseNoteIDs {
			t.Fatalf("line %d: record %d", i, id)
		}
	}
	for i := 5; i < len(got); i++ { // lines 5 apart carry the same text: never on the record that holds it
		if got[i] == got[i-5] {
			t.Errorf("line %d (%q) reuses record %d", i, lines[i%5], got[i])
		}
	}
	if got[0] != PauseNoteID || got[1] != PauseNoteID+1 {
		t.Errorf("start %v", got[:2])
	}
	var q pauseRing // the next record holds the text: skipped
	for i := range PauseNoteIDs {
		q.take(fmt.Sprint(i))
	}
	if id := q.take("0"); id != PauseNoteID+1 {
		t.Errorf("skip: %d", id)
	}
}

// PAUSE1: a pause line is the client's own System line: a broadcast record (TAG 2) with the line flag.
func TestPauseNoteMessage(t *testing.T) {
	m := PauseNoteMessage(112, "Resuming in 2...")
	want := SystemMessage(SystemTagBroadcast, []MsgAttr{{BroadcastAttrID, "112"}, {BroadcastAttrFlags, "2"},
		{BroadcastAttrSeconds, "600"}, {BroadcastAttrText, "Resuming in 2..."}})
	if len(m.Attrs) != len(want.Attrs) {
		t.Fatalf("%+v", m)
	}
	for i := range m.Attrs {
		if m.Attrs[i] != want.Attrs[i] {
			t.Errorf("attr %d: %+v, want %+v", i, m.Attrs[i], want.Attrs[i])
		}
	}
}
