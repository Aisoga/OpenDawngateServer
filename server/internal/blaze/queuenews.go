package blaze

import (
	"fmt"
	"strings"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/matchmaker"
)

// The PvP queue's news: every join, leave, new start time and formed match comes through queueNews, in order. It goes
// into the queue's chat room (rooms.go) and to the launchers that listen for it (queuecalls.go). The live message in
// Discord (dgserver's discordboard.go) looks at the queue by itself.

// QueueView is the queue as its news show it: the matchmaker's snapshot and whether open seats get bots.
type QueueView struct {
	State matchmaker.QueueState
	Bots  bool
}

// MatchStarted is a match the matchmaker formed and the server started: its humans, its bots and the seats left
// empty (no bots: --mm-bots=false or no match hosts).
type MatchStarted struct {
	Players, Bots, Open int
}

const queueClosedText = "PvP queue closed"

// matchStartedText is the news of a started match.
func matchStartedText(m MatchStarted) string {
	s := "PvP match started: " + plural(m.Players, "player")
	if m.Bots > 0 {
		s += " + " + plural(m.Bots, "bot")
	}
	if m.Open > 0 {
		s += ", " + plural(m.Open, "open seat")
	}
	return s
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func joinAnd(parts []string) string {
	if len(parts) <= 1 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// queueNews tells what the PvP queue is now, after the matches started. A tick that formed matches (formed) has counted
// itself in mm.forming before it started them; until its own news, others skip, so no "queue closed" can overtake its
// "match started" (the queue no longer holds the match's tickets meanwhile).
func (s *Server) queueNews(started []MatchStarted, formed bool) {
	s.mm.newsMu.Lock()
	defer s.mm.newsMu.Unlock()
	if formed {
		s.mm.forming--
	} else if s.mm.forming > 0 {
		return
	}
	v := QueueView{State: s.MM.Snapshot(gmshost.ModePvP), Bots: s.Hosts != nil && s.MMBots}
	s.roomQueueNews(v, started)
	s.queueCall(len(started) > 0)
}
