package blaze

import (
	"math"
	"slices"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/web"
)

// Somebody waits in the PvP queue: the launchers that asked for CallKindQueue hear of it (for players: docs/playing.md).
// Nobody presses a button for this one, so the server bounds it: one call for a queue, however many join it, at most one
// every queueCallEvery, and none when the match starts too soon for anybody to get there. Its rules and its delivery are
// the custom games' (calls.go).

const (
	queueCallEvery = 5 * time.Minute
	queueCallLeast = 45 * time.Second // the least time left for a call: a click, the game's start, PLAY and QUEUE
	queueJoinLeast = 15 * time.Second // the least time left for a click on it
)

// queueNowState is the PvP queue as a call sees it.
type queueNowState struct {
	leader         int64 // who waits longest
	name           string
	inside         []int64
	players, seats int
	startsAt       time.Time // zero: not known yet
}

// queueNow looks at the queue. It must not run under callPlayers.mu.
func (s *Server) queueNow() queueNowState {
	if s.MM == nil {
		return queueNowState{}
	}
	st := s.MM.Snapshot(gmshost.ModePvP)
	q := queueNowState{players: st.Players, seats: st.Capacity, startsAt: st.StartsAt}
	for i, t := range st.Tickets {
		for j, p := range t.Players {
			if i == 0 && j == 0 {
				q.leader, q.name = p.ID, p.Name
			}
			q.inside = append(q.inside, p.ID)
		}
	}
	return q
}

// opensFor reports whether somebody who needs d more can still join the match that forms.
func (q queueNowState) opensFor(d time.Duration, now time.Time) bool {
	return q.leader != 0 && q.players < q.seats && (q.startsAt.IsZero() || q.startsAt.Sub(now) >= d)
}

func (q queueNowState) worthCalling(now time.Time) bool { return q.opensFor(queueCallLeast, now) }

// mayHearQueue reports whether the queue's call is for persona user: not for who is in it or in a match, or who blocked
// the player it names.
func (s *Server) mayHearQueue(q queueNowState, user int64) bool {
	return !slices.Contains(q.inside, user) && !s.inMatch(user) && !slices.Contains(s.callBlocks(user), q.leader)
}

// queueCall calls players into the queue when it is worth it (queueNews: after every change; formed: a match left it).
func (s *Server) queueCall(formed bool) {
	if !s.callsOn() {
		return
	}
	q, now := s.queueNow(), s.Now()
	c := &s.calls
	c.mu.Lock()
	if formed || q.players == 0 {
		c.queued = false
	}
	if c.queued || !q.worthCalling(now) || !c.queueAt.IsZero() && now.Sub(c.queueAt) < queueCallEvery {
		c.mu.Unlock()
		return
	}
	c.queued, c.queueAt = true, now
	call := &playerCall{kind: CallKindQueue, id: randomJoinCode(), creator: q.leader, at: now}
	c.addLocked(call)
	n := 0
	for _, l := range c.tickets {
		if l.queue {
			n++
		}
	}
	c.mu.Unlock()
	s.Log.Logf("blaze", "   PvP queue: call %d for players: %d %q waits (%d/%d); %d launchers listen for the queue", call.n, q.leader,
		q.name, q.players, q.seats, n)
}

// queueCallOf is call as a launcher gets it, with the queue as it is now.
func (s *Server) queueCallOf(call *playerCall, q queueNowState) web.LauncherCall {
	level := s.Level
	if level == "" {
		level = HostedLevel
	}
	a := web.LauncherCall{ID: call.id, N: call.n, Kind: CallKindQueue, By: q.name, Map: level, MapName: LevelDisplay(level),
		Players: int64(q.players), Seats: int64(q.seats), AgeS: int64(max(s.Now().Sub(call.at), 0) / time.Second)}
	if l, ok := FindLevel(level); ok {
		a.Map = l.Tag
	}
	if !q.startsAt.IsZero() {
		a.StartsS = int64(math.Ceil(max(q.startsAt.Sub(s.Now()), 0).Seconds()))
	}
	return a
}

// queueComing answers a click on the queue's call: the queue as it is now, whoever waits in it by then.
func (s *Server) queueComing(call *playerCall, user int64) web.LauncherComingAnswer {
	q := s.queueNow()
	switch {
	case q.leader == 0:
		return web.LauncherComingAnswer{OK: true, State: web.CallGone}
	case !q.opensFor(queueJoinLeast, s.Now()):
		return web.LauncherComingAnswer{OK: true, State: web.CallStarted}
	}
	s.Log.Logf("blaze", "   PvP queue: %d is on the way (call %d)", user, call.n)
	a := s.queueCallOf(call, q)
	return web.LauncherComingAnswer{OK: true, State: web.CallOpen, Call: &a}
}
