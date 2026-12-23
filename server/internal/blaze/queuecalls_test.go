package blaze

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/matchmaker"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/web"
)

func TestMatchStartedText(t *testing.T) {
	for want, m := range map[string]MatchStarted{
		"PvP match started: 10 players":                     {Players: 10},
		"PvP match started: 1 player + 9 bots":              {Players: 1, Bots: 9},
		"PvP match started: 4 players + 1 bot, 1 open seat": {Players: 4, Bots: 1, Open: 1},
		"PvP match started: 2 players, 8 open seats":        {Players: 2, Open: 8},
	} {
		if got := matchStartedText(m); got != want {
			t.Errorf("%+v: %s", m, got)
		}
	}
}

// queueBench is a bench whose PvP queue starts a match fill after its first player.
func queueBench(t *testing.T, min int, fill time.Duration) *callsBench {
	b := newCallsBench(t, 50*time.Millisecond, func(s *Server) {
		s.MM = matchmaker.New(matchmaker.Config{TeamSize: 5, MinPlayers: min, FillAfter: fill, Now: s.Now})
	})
	return b
}

// hears starts a launcher that wants kinds, and returns its ticket.
func (b *callsBench) hears(name string, kinds ...string) string {
	b.t.Helper()
	from := netip.MustParseAddr("203.0.113.41")
	stay := b.s.LauncherCheck(web.LauncherLoginRequest{Name: name, Password: testPassword, Stay: true}, from)
	a := b.s.LauncherListen(web.LauncherListenRequest{Name: name, Token: stay.Token, Kinds: kinds}, from, nil)
	if !a.OK || a.Ticket == "" {
		b.t.Fatalf("%s: %+v %+v", name, stay, a)
	}
	return a.Ticket
}

// queueCalls are the calls a launcher gets when it asks from the start.
func (b *callsBench) gets(ticket string) []web.LauncherCall {
	b.t.Helper()
	a := b.poll(ticket, 0)
	if !a.OK || a.Calls == nil {
		b.t.Fatalf("%+v", a)
	}
	return *a.Calls
}

func (b *callsBench) cancels(tc *tcpClient, msid int64) {
	b.t.Helper()
	tc.send(ComponentGameManager, CmdGameManagerCancelMatchmaking, tdf.NewWriter().Int("MSID", msid).Bytes())
	tc.note(ComponentGameManager, NotifyMatchmakingFailedID)
	tc.settle()
}

// The first player in the queue is the call: for the launchers that asked for the queue, not for who waits in it, and
// only one, however many join.
func TestQueueCall(t *testing.T) {
	b := queueBench(t, 1, 90*time.Second)
	wants := b.hears("bravo@example.com", CallKindQueue)
	games := b.hears("charlie@example.com", CallKindCustom)
	both := b.hears("delta@example.com", CallKindCustom, CallKindQueue)
	own := b.hears("alpha@example.com", CallKindQueue)

	alpha := b.client("alpha@example.com")
	alpha.queue(0)
	alpha.settle()
	got := b.gets(wants)
	if len(got) != 1 {
		t.Fatalf("calls: %+v", got)
	}
	c := got[0]
	if c.Kind != CallKindQueue || c.By != "alpha" || c.Players != 1 || c.Seats != 10 || c.StartsS < 85 || c.StartsS > 90 ||
		c.Code != "" || c.ID == "" || c.MapName == "" || c.Mod != "" {
		t.Errorf("the call: %+v", c)
	}
	if n := len(b.gets(both)); n != 1 {
		t.Errorf("who wants both kinds gets %d", n)
	}
	if got := b.gets(games); len(got) != 0 {
		t.Errorf("who asked for custom games only gets %+v", got)
	}
	if got := b.gets(own); len(got) != 0 {
		t.Errorf("who waits gets their own: %+v", got)
	}

	echo := b.client("echo@example.com")
	msid := echo.queue(0)
	echo.settle()
	if n := b.made(); n != 1 {
		t.Errorf("a second player: %d calls", n)
	}
	b.cancels(echo, msid)

	// the click: the queue as it is by then
	coming := func(ticket string) web.LauncherComingAnswer {
		return b.s.LauncherComing(web.LauncherComingRequest{Ticket: ticket, Call: c.ID})
	}
	if a := coming(wants); !a.OK || a.State != web.CallOpen || a.Call == nil || a.Call.By != "alpha" || a.Call.Code != "" {
		t.Errorf("a click: %+v", a)
	}
	b.later(80 * time.Second)
	if a := coming(wants); a.State != web.CallStarted || a.Call != nil {
		t.Errorf("a click ten seconds before the start: %+v", a)
	}
}

// Who blocked the player it names doesn't get it, nor who is in a match.
func TestQueueCallBlocked(t *testing.T) {
	b := queueBench(t, 1, 90*time.Second)
	wants := b.hears("bravo@example.com", CallKindQueue)
	alpha := b.client("alpha@example.com")
	_, persona, ok := b.s.Store.PersonaByName("bravo")
	if !ok {
		t.Fatal("no bravo")
	}
	q := queueNowState{leader: alpha.id, name: "alpha", inside: []int64{alpha.id}, players: 1, seats: 10}
	if !b.s.mayHearQueue(q, persona.ID) || b.s.mayHearQueue(q, alpha.id) {
		t.Error("before the block")
	}
	b.s.calls.mu.Lock()
	b.s.calls.blocks[persona.ID] = memberIDsOf([]store.ListMember{{ID: alpha.id}})
	b.s.calls.mu.Unlock()
	alpha.queue(0)
	alpha.settle()
	if got := b.gets(wants); len(got) != 0 {
		t.Errorf("who blocked them gets %+v", got)
	}
}

// Leaving and joining again calls nobody for queueCallEvery; the queue after that does.
func TestQueueCallSpacing(t *testing.T) {
	b := queueBench(t, 1, 90*time.Second)
	alpha := b.client("alpha@example.com")
	b.cancels(alpha, alpha.queue(0))
	if n := b.made(); n != 1 {
		t.Fatalf("%d calls", n)
	}
	b.later(queueCallEvery - 2*time.Second)
	b.cancels(alpha, alpha.queue(0))
	if n := b.made(); n != 1 {
		t.Errorf("again too soon: %d calls", n)
	}
	b.later(2 * time.Second)
	alpha.queue(0)
	alpha.settle()
	if n := b.made(); n != 2 {
		t.Errorf("after %s: %d calls", queueCallEvery, n)
	}
	if log := b.log.String(); !strings.Contains(log, "PvP queue: call 2 for players") {
		t.Errorf("log:\n%s", log)
	}
}

// A match that starts too soon calls nobody; one that waits for more players does, without a start.
func TestQueueCallTimes(t *testing.T) {
	b := queueBench(t, 1, queueCallLeast-time.Second)
	alpha := b.client("alpha@example.com")
	alpha.queue(0)
	alpha.settle()
	if n := b.made(); n != 0 {
		t.Errorf("a match in 44 s: %d calls", n)
	}

	b = queueBench(t, 4, 90*time.Second)
	wants := b.hears("bravo@example.com", CallKindQueue)
	alpha = b.client("alpha@example.com")
	msid := alpha.queue(0)
	alpha.settle()
	got := b.gets(wants)
	if len(got) != 1 || got[0].StartsS != 0 {
		t.Fatalf("a queue without a start: %+v", got)
	}
	b.cancels(alpha, msid)
	if a := b.s.LauncherComing(web.LauncherComingRequest{Ticket: wants, Call: got[0].ID}); !a.OK || a.State != web.CallGone {
		t.Errorf("a click after they left: %+v", a)
	}
}

// Without "Call players" (call_players = off) the queue calls nobody.
func TestQueueCallOff(t *testing.T) {
	ts := mmServer(t, 5, 1, 90*time.Second)
	a := ts.client("alpha@example.com")
	a.queue(0)
	a.settle()
	ts.s.calls.mu.Lock()
	defer ts.s.calls.mu.Unlock()
	if len(ts.s.calls.calls) != 0 {
		t.Error("a call was made")
	}
}
