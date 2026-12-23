package blaze

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"dawngate/server/internal/progress"
)

// A finished game's Waypoints as notifications (M47, NP2): once the
// grant is stored, the player gets one per source that paid something, in the order match, first win of the day,
// new-player bonus. Each is a broadcast record (sysmsg.go, TAG 2) with the notification flag alone, so it shows in the
// post-game and the main menu and never as a chat line; the client shows several one after the other (NP0).

const (
	// WaypointNoteID is the first record of a player's Waypoints notifications; a connection's notifications take
	// WaypointNoteIDs ids in turn (a warning's records start at 150).
	WaypointNoteID  = 140
	WaypointNoteIDs = 8
)

// waypointNoteSeconds is how long the client keeps a notification's record [our choice, as a pause line's]: it is
// shown as soon as the post-game screen is up.
const waypointNoteSeconds = 600

// waypointTexts are the notifications of what a game paid, in their order.
func waypointTexts(p progress.WaypointParts) []string {
	var out []string
	for _, v := range []struct {
		n      uint32
		format string
	}{
		{p.Match, "You received %s for completing this match."},
		{p.FirstWin, "You received a bonus of %s for your first win of the day."},
		{p.Bonus, "You received a bonus of %s for playing with a new player."},
	} {
		if v.n > 0 {
			out = append(out, fmt.Sprintf(v.format, waypointCount(int64(v.n))))
		}
	}
	return out
}

// waypointCount is an amount in words: "1 Waypoint", "320 Waypoints".
func waypointCount(n int64) string {
	if n == 1 {
		return "1 Waypoint"
	}
	return fmt.Sprintf("%d Waypoints", n)
}

// waypointRing is one connection's Waypoints records: the next record to use and the text each one holds.
type waypointRing struct {
	next  int
	texts [WaypointNoteIDs]string
}

// take is the record for text and the text to send: the next record of the ring, skipping those that already hold this
// text, since the client shows a record again only when its text changes (as pauseRing.take). A player whose games all
// paid the same has the text on every record in the end; then the next record in turn gets it with a space at its end,
// which nobody sees, or without it again.
func (r *waypointRing) take(text string) (int64, string) {
	for range WaypointNoteIDs {
		if strings.TrimSuffix(r.texts[r.next], " ") != text {
			break
		}
		r.next = (r.next + 1) % WaypointNoteIDs
	}
	i := r.next
	if r.texts[i] == text {
		text += " "
	}
	r.next = (r.next + 1) % WaypointNoteIDs
	r.texts[i] = text
	return int64(WaypointNoteID + i), text
}

// notifyWaypoints sends the player of a finished game the notifications of what it paid (persist and grantHeld, after
// the grant is stored; hg.mu not held): on the connection of its seat while the player is logged in there, else on its
// newest logged-in one. A player who isn't connected gets none.
func (hg *hostedGame) notifyWaypoints(hp *hostedPlayer, paid progress.WaypointParts) {
	texts := waypointTexts(paid)
	if len(texts) == 0 {
		return
	}
	hg.mu.Lock()
	c := hp.conn // a reconnect changes it
	hg.mu.Unlock()
	live := hg.s.connsOf(hp.p.ID)
	if len(live) == 0 {
		return
	}
	if !slices.Contains(live, c) {
		c = live[len(live)-1]
	}
	hg.s.Log.Logf("blaze", "   account %d: game %d Waypoints: %d notification(s) (records %s)", hp.userID, hg.game.ID,
		len(texts), hg.s.sendWaypointNotes(c, texts, waypointNoteSeconds))
}

// sendWaypointNotes sends texts to c as the next records of its ring, each kept for so many seconds, and returns the
// records used ("140/141").
func (s *Server) sendWaypointNotes(c *Conn, texts []string, seconds int64) string {
	sm := &s.sys
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.waypointNotes == nil {
		sm.waypointNotes = map[*Conn]*waypointRing{}
	}
	maps.DeleteFunc(sm.waypointNotes, func(old *Conn, _ *waypointRing) bool { // the rings of connections that ended since
		old.wmu.Lock()
		defer old.wmu.Unlock()
		return old.closed
	})
	r := sm.waypointNotes[c]
	if r == nil {
		r = &waypointRing{}
		sm.waypointNotes[c] = r
	}
	var used []string
	var msgs []ClientMessage
	for _, text := range texts {
		id, text := r.take(text)
		used = append(used, fmt.Sprint(id))
		msgs = append(msgs, WaypointNoteMessage(id, text, seconds))
	}
	s.pushSystemLocked(c, msgs)
	return strings.Join(used, "/")
}

// WaypointNoteMessage is a Waypoints notification: a broadcast (TAG 2) with record id `id` and the notification flag
// alone (no chat line), kept for so many seconds.
func WaypointNoteMessage(id int64, text string, seconds int64) ClientMessage {
	return SystemMessage(SystemTagBroadcast, []MsgAttr{
		{BroadcastAttrID, fmt.Sprint(id)},
		{BroadcastAttrFlags, fmt.Sprint(BroadcastNotification)},
		{BroadcastAttrSeconds, fmt.Sprint(seconds)},
		{BroadcastAttrText, text},
	})
}
