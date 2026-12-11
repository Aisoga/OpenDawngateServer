package blaze

import (
	"fmt"
	"strings"
	"time"

	"dawngate/server/internal/gmshost"
)

// The pause in custom and practice games (PAUSE1). The rules run on the
// match host (gms/core/pause): a player's pause request (the game's own PauseMsgs, CD 00), the pauses per team, the
// other team's wait, the automatic resume and the countdown, with the game's clock frozen. The server gives the host
// the operator's settings with the game (createGame's pause, only to a host that names gmshost.FeaturePause) and turns
// the host's pauseEvent into System chat lines: the game's own text line (ClientFeedback) can't draw while the game is
// paused (its update returns while the game clock stands), and until the client shows a paused line of its own (PAUSE2) the chat tells the whole story:
// who paused, the team's pauses left, when the other team may resume, the countdown, the automatic resume and every
// refusal (to the asking player only).

// PauseSettings are the operator's pause settings (dgserver --pause, --pause-per-team, --pause-other-after, --pause-max,
// --pause-countdown; Start-Server.ini's pause keys). The zero value is off: a host then gets no settings, and a pause
// request is dropped as before.
type PauseSettings struct {
	On         bool
	PerTeam    int           // pauses per team per match (a solo practice has no limit)
	OtherAfter time.Duration // the team that didn't pause may resume after this long
	Max        time.Duration // the pause ends by itself after this long (0 = never)
	Countdown  int           // seconds counted down before the game runs again (0-9)
}

// DefaultPause is dgserver's default: on, 3 pauses per team, the other team after 60 s, at most 5 minutes, a 3 s
// countdown (the user's rules, 2026-12-10).
func DefaultPause() PauseSettings {
	return PauseSettings{On: true, PerTeam: 3, OtherAfter: 60 * time.Second, Max: 5 * time.Minute, Countdown: 3}
}

// MaxPauseCountdown is the longest countdown (the host's codes carry 1-9 seconds).
const MaxPauseCountdown = 9

// Describe is the log's line for the settings.
func (p PauseSettings) Describe() string {
	if !p.On {
		return "off"
	}
	max := "never"
	if p.Max > 0 {
		max = "after " + p.Max.String()
	}
	return fmt.Sprintf("on in custom and practice games: %d per team (no limit in a solo practice), the other team "+
		"may resume after %s, the pause ends by itself %s, countdown %d s", p.PerTeam, p.OtherAfter, max, p.Countdown)
}

// pauseRules is createGame's pause for a game of this mode: nil with the pause off; On false for a matchmade game (the
// host refuses its players' requests with a line saying so).
func (s *Server) pauseRules(mode string) *gmshost.PauseRules {
	p := s.Pause
	if !p.On {
		return nil
	}
	return &gmshost.PauseRules{On: mode != gmshost.ModePvP, PerTeam: p.PerTeam,
		OtherAfterS: int(p.OtherAfter / time.Second), MaxS: int(p.Max / time.Second), CountdownS: p.Countdown}
}

// PauseNoteID is the first broadcast record id of the pause's System lines; each connection's lines take the next of
// PauseNoteIDs ids in turn (one record per line, so a line can't replace the one before it before the client shows
// it; the client keeps 64 records, so the ring stays small), skipping a record that holds the same text already.
const (
	PauseNoteID  = 110
	PauseNoteIDs = 8
)

// pauseNoteSeconds is how long the client keeps a pause line's record [our choice]: it is shown at once.
const pauseNoteSeconds = 600

// pauseTeamName names a game team as the game does (1 Mortal, 2 Spirit).
func pauseTeamName(team int) string {
	switch team {
	case 1:
		return "Mortal"
	case 2:
		return "Spirit"
	}
	return fmt.Sprintf("team %d", team)
}

func pausesLeftText(left int) string {
	switch {
	case left < 0:
		return ""
	case left == 0:
		return "no pauses left"
	case left == 1:
		return "1 pause left"
	}
	return fmt.Sprintf("%d pauses left", left)
}

// pauseDuration is "45 s", "5 minutes", "1:23 min".
func pauseDuration(sec int) string {
	switch {
	case sec < 60:
		return fmt.Sprintf("%d s", sec)
	case sec%60 == 0:
		if sec == 60 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", sec/60)
	}
	return fmt.Sprintf("%d:%02d min", sec/60, sec%60)
}

// PauseLine is the System chat line for one pauseEvent (name = the asking player's name, "" if unknown) and whether
// it goes to the asking player only (a refusal). An empty text sends nothing.
func PauseLine(e gmshost.PauseEvent, name string) (text string, askerOnly bool) {
	if name == "" {
		name = "A player"
	}
	switch e.Kind {
	case gmshost.PausePaused:
		text = name + " paused the game"
		if left := pausesLeftText(e.Left); left != "" {
			text += fmt.Sprintf(" (%s team, %s)", pauseTeamName(e.Team), left)
		}
		text += "."
		if e.Seconds > 0 {
			text += fmt.Sprintf(" The %s team may resume in %s.", pauseTeamName(3-e.Team), pauseDuration(e.Seconds))
		}
		if e.Limit > 0 {
			text += fmt.Sprintf(" The game resumes by itself in %s.", pauseDuration(e.Limit))
		}
	case gmshost.PauseOtherMayResume:
		text = fmt.Sprintf("The %s team may now resume the game.", pauseTeamName(e.Team))
	case gmshost.PauseResuming:
		if e.Seconds > 0 {
			text = fmt.Sprintf("%s resumes the game in %d...", name, e.Seconds)
		} else {
			text = name + " resumes the game."
		}
	case gmshost.PauseAutoResume:
		if e.Seconds > 0 {
			text = fmt.Sprintf("The pause reached %s: the game resumes in %d...", pauseDuration(e.Limit), e.Seconds)
		} else {
			text = fmt.Sprintf("The pause reached %s: the game resumes.", pauseDuration(e.Limit))
		}
	case gmshost.PauseCountdown:
		text = fmt.Sprintf("Resuming in %d...", e.Seconds)
	case gmshost.PauseResumed:
		if e.AtEnd {
			return "", false // the match is over: nothing to tell
		}
		text = fmt.Sprintf("The game runs again (paused %s", pauseDuration(e.Seconds))
		if left := pausesLeftText(e.Left); left != "" {
			text += fmt.Sprintf("; the %s team has %s", pauseTeamName(e.Team), left)
		}
		text += ")."
	case gmshost.PauseRefused:
		askerOnly = true
		switch e.Reason {
		case gmshost.PauseRefusedOff:
			text = "Pausing is off in this game."
		case gmshost.PauseRefusedMatchmade:
			text = "Matchmade games can't be paused."
		case gmshost.PauseRefusedSpectator:
			text = "Spectators can't pause the game."
		case gmshost.PauseRefusedNotRunning:
			text = "The game can be paused only while the match runs."
		case gmshost.PauseRefusedNoPausesLeft:
			text = "Your team has no pauses left in this match."
		case gmshost.PauseRefusedTooEarly:
			text = fmt.Sprintf("Only the team that paused may resume now; your team may resume in %s.",
				pauseDuration(e.Seconds))
		case gmshost.PauseRefusedResuming:
			text = "The game is already resuming."
		default:
			text = "You can't pause the game now."
		}
	}
	return text, askerOnly
}

// onPause sends the System chat line of the host's pauseEvent: a refusal to the asking player, everything else to
// every player and spectator still in the game.
func (hg *hostedGame) onPause(e gmshost.PauseEvent) {
	s := hg.s
	hg.mu.Lock()
	name := ""
	if hp := hg.playerLocked(e.User); hp != nil && e.User != 0 {
		name = hp.p.Name
	}
	text, askerOnly := PauseLine(e, name)
	if text == "" {
		hg.mu.Unlock()
		return
	}
	var to []*Conn
	for _, hp := range hg.players {
		if hp.removed || hp.conn == nil || (askerOnly && hp.p.ID != e.User) {
			continue
		}
		to = append(to, hp.conn)
	}
	gid := hg.game.ID
	hg.mu.Unlock()
	ids := s.sendPauseLine(to, text)
	s.Log.Logf("blaze", "   game %d: pause %s: %q to %d connection(s) as a System chat line (record %s)", gid, e.Kind, text,
		len(to), ids)
}

// pauseRing is one connection's pause records: the next record to use and the text each one holds.
type pauseRing struct {
	next  int
	texts [PauseNoteIDs]string
}

// take is the record for text: the next one of the ring, skipping those that already hold this text (the client
// shows a record again only when its text changes, so a countdown's "Resuming in 2..." of a later pause would stay
// unseen on its old record). With PauseNoteIDs records and one text per record at least one other is always free.
func (r *pauseRing) take(text string) int64 {
	for range PauseNoteIDs {
		i := r.next
		r.next = (r.next + 1) % PauseNoteIDs
		if r.texts[i] != text {
			r.texts[i] = text
			return int64(PauseNoteID + i)
		}
	}
	return int64(PauseNoteID + r.next) // unreachable: every record holding the same text
}

// sendPauseLine sends text to each connection as the next record of its own ring (pauseRing.take) and returns the
// records used ("112", "112/113" when connections differ).
func (s *Server) sendPauseLine(to []*Conn, text string) string {
	sm := &s.sys
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.pauseNotes == nil {
		sm.pauseNotes = map[*Conn]*pauseRing{}
	}
	used := ""
	for _, c := range to {
		r := sm.pauseNotes[c]
		if r == nil {
			r = &pauseRing{}
			sm.pauseNotes[c] = r
		}
		id := r.take(text)
		if n := fmt.Sprint(id); used == "" {
			used = n
		} else if !strings.Contains("/"+used+"/", "/"+n+"/") {
			used += "/" + n
		}
		s.pushSystemLocked(c, []ClientMessage{PauseNoteMessage(id, text)})
	}
	if used == "" {
		used = "none"
	}
	return used
}

// PauseNoteMessage is a pause line: a broadcast (TAG 2) with record id `id`, shown as a "System" chat line in the
// match.
func PauseNoteMessage(id int64, text string) ClientMessage {
	return SystemMessage(SystemTagBroadcast, []MsgAttr{
		{BroadcastAttrID, fmt.Sprint(id)},
		{BroadcastAttrFlags, fmt.Sprint(BroadcastChatLine)},
		{BroadcastAttrSeconds, fmt.Sprint(pauseNoteSeconds)},
		{BroadcastAttrText, text},
	})
}
