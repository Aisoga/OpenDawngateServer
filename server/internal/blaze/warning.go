package blaze

import (
	"fmt"
	"strings"
)

// A strike's warning to a player who is online (M47, NP6): a broadcast record as an admin's notice (notice.go; the
// same flags and life: the "System" chat line in a match, a lobby and the menus, and the main menu's notification),
// to the account's own connections only. It doesn't count as seen: the launcher shows the warning until the player
// closes it there (web.LauncherLoginRequest.SeenWarning).

// WarningNoteID is the first record id of the warnings; each connection's take the next of WarningNoteIDs in turn (as
// the pause's lines, pause.go), skipping one that holds the same text already.
const (
	WarningNoteID  = 150
	WarningNoteIDs = 4
)

// warningRing is one connection's warning records: the next to use and the text each one holds.
type warningRing struct {
	next  int
	texts [WarningNoteIDs]string
}

func (r *warningRing) take(text string) int64 {
	for range WarningNoteIDs { // when every record holds the text, the next one is as good as any
		if r.texts[r.next] != text {
			break
		}
		r.next = (r.next + 1) % WarningNoteIDs
	}
	i := r.next
	r.texts[i], r.next = text, (i+1)%WarningNoteIDs
	return int64(WarningNoteID + i)
}

// WarningText is the warning's line, with one full stop between the reason and the count (a reason that ends with
// "!" or "?" keeps that instead).
func WarningText(reason string, strikes int) string {
	reason = strings.TrimRight(reason, ". ")
	if !strings.HasSuffix(reason, "!") && !strings.HasSuffix(reason, "?") {
		reason += "."
	}
	return fmt.Sprintf("You got a warning: %s This is strike %d of 3.", reason, strikes)
}

// SendWarning tells the account's logged-in connections about a warning just given (reason as accounts.CheckReason
// passed it) and returns how many got it (0: the player isn't online).
func (s *Server) SendWarning(user int64, reason string, strikes int) int {
	text := WarningText(reason, strikes)
	s.live.mu.Lock()
	var to []*liveSession
	for _, ls := range s.live.byUser[user] {
		if ls.persona != 0 {
			to = append(to, ls)
		}
	}
	s.live.mu.Unlock()
	s.sys.mu.Lock()
	defer s.sys.mu.Unlock()
	for _, ls := range to {
		s.pushSystemLocked(ls.conn, []ClientMessage{NoticeMessage(ls.warnings.take(text), text)})
	}
	s.Log.Logf("blaze", "account %d: warning %q sent to %d connection(s)", user, text, len(to))
	return len(to)
}
