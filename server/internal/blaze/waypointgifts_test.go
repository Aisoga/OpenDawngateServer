package blaze

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/progress"
)

// A gift and a refund reach the account's player alone, each as a notification of a game does (flag 1 alone), on the
// next record of the same ring, before and after a game's own; they stay a notice's time, a game's its ten minutes.
// Taking Waypoints says nothing.
func TestWaypointGifts(t *testing.T) {
	es := newEarnServer(t, nil)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	user := es.account(a).UserID
	told := func(ok bool, what string) {
		t.Helper()
		if !ok {
			t.Errorf("%s: nobody told", what)
		}
	}
	told(es.s.NotifyWaypointsGiven(user, 500), "a gift")
	ids := a.wantNotes("You received 500 Waypoints.")
	es.game(gmshost.ModeCustom, a, b).persist(nil, finish30(1))
	ids = append(ids, a.wantNotes(note200, noteWin)...)
	b.wantNotes(note150)
	told(es.s.NotifyWaypointsRefunded(user, 750), "a refund")
	ids = append(ids, a.wantNotes("You got 750 Waypoints back.")...)
	if !slices.Equal(ids, []string{"140", "141", "142", "143"}) {
		t.Errorf("records %v, want one ring's 140 to 143", ids)
	}
	told(es.s.NotifyWaypointsGiven(user, 1), "one Waypoint")
	a.wantNotes("You received 1 Waypoint.")
	told(es.s.NotifyWaypointsRefunded(user, 1), "one Waypoint back")
	a.wantNotes("You got 1 Waypoint back.")
	for _, n := range []int64{0, -300} {
		if es.s.NotifyWaypointsGiven(user, n) || es.s.NotifyWaypointsRefunded(user, n) {
			t.Errorf("%d Waypoints were told", n)
		}
	}
	a.wantNotes()
	b.wantNotes()

	es.s.NotifyWaypointsGiven(user, 500)
	if _, attrs := a.systemNote(); attrs[BroadcastAttrSeconds] != fmt.Sprint(BroadcastSeconds) {
		t.Errorf("a gift stays %s seconds", attrs[BroadcastAttrSeconds])
	}
	es.s.sendWaypointNotes(es.s.connsOf(a.id)[0], waypointTexts(progress.WaypointParts{Match: 9}), waypointNoteSeconds)
	if _, attrs := a.systemNote(); attrs[BroadcastAttrSeconds] != "600" {
		t.Errorf("a game's stays %s seconds", attrs[BroadcastAttrSeconds])
	}
	if want := fmt.Sprintf("account %d: notification \"You got 750 Waypoints back.\" sent (record 143)", user); !strings.Contains(es.log.String(), want) {
		t.Errorf("log lacks %q", want)
	}
}

// A player who isn't connected, and an account nobody ever used, get nothing, also not at the next login.
func TestWaypointGiftsOffline(t *testing.T) {
	es := newEarnServer(t, nil)
	a := es.client("alpha@example.com")
	user := es.account(a).UserID
	a.c.Close()
	for end := time.Now().Add(5 * time.Second); len(es.s.connsOf(a.id)) > 0 && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if es.s.NotifyWaypointsGiven(user, 500) || es.s.NotifyWaypointsRefunded(user, 750) || es.s.NotifyWaypointsGiven(user+77, 500) {
		t.Error("somebody was told")
	}
	if log := es.log.String(); strings.Contains(log, "notification \"") {
		t.Errorf("log:\n%s", log)
	}
	es.client("alpha@example.com").wantNotes()
}
