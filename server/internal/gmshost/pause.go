package gmshost

// FeaturePause is the host feature for the pause in custom and practice games (gms/core/pause): createGame's Pause and
// the host's pauseEvent. The manager leaves Pause out of createGame for a host without it (and logs that); such a host
// drops a player's pause request as before. Only a host whose createGame carried Pause sends pauseEvent.
const FeaturePause = "pause"

// TPauseEvent is the host's report of what the pause did.
const TPauseEvent = "pauseEvent"

// PauseRules are the pause's settings for one game (dgserver --pause, --pause-per-team, --pause-other-after,
// --pause-max, --pause-countdown): On whether pausing is allowed in this game (false for a matchmade game, or with
// --pause=off; the host refuses a matchmade game's requests by its descriptors too), PerTeam the pauses each team has
// per match (a solo practice has no limit), OtherAfterS when the team that didn't pause may resume, MaxS when the
// pause ends by itself (0 = never) and CountdownS the countdown before the game runs again (0-9), in seconds. On is
// omitted when false, the numbers always written.
type PauseRules struct {
	On          bool `json:"on,omitempty"`
	PerTeam     int  `json:"perTeam"`
	OtherAfterS int  `json:"otherAfterS"`
	MaxS        int  `json:"maxS"`
	CountdownS  int  `json:"countdownS"`
}

// Pause event kinds (PauseEvent.Kind; gms/core/pause EventName).
const (
	PausePaused         = "paused"         // User/Index/Team paused; Left; Seconds = the other team's wait (0: none); Limit = the automatic resume (0: never)
	PauseOtherMayResume = "otherMayResume" // Team may resume now
	PauseResuming       = "resuming"       // User/Index/Team resumes; Seconds = the countdown
	PauseAutoResume     = "autoResume"     // the pause reached Limit seconds; Seconds = the countdown
	PauseCountdown      = "countdown"      // Seconds left (after the first, which resuming/autoResume carry)
	PauseResumed        = "resumed"        // the game runs; Team paused, Left its pauses left, Seconds the pause's length; AtEnd: the match's end released it
	PauseRefused        = "refused"        // User/Index/Team asked; Reason; Seconds = the wait left (tooEarly)
)

// Pause refusal reasons (PauseEvent.Reason; gms/core/pause RefusalName).
const (
	PauseRefusedOff          = "off"
	PauseRefusedMatchmade    = "matchmade"
	PauseRefusedSpectator    = "spectator"
	PauseRefusedNotRunning   = "notRunning"
	PauseRefusedNoPausesLeft = "noPausesLeft"
	PauseRefusedTooEarly     = "tooEarly"
	PauseRefusedResuming     = "resuming"
)

// PauseEvent (host -> server) is what the pause did, for the server's System chat lines and its log. User and Index
// are the asking player's (0 and -1 for none), Team the team the kind names, Left that team's pauses left (-1 = no
// limit), Seconds and Limit as the kind says. Every field is always written.
type PauseEvent struct {
	Kind    string `json:"kind"`
	User    int64  `json:"user"`
	Index   int    `json:"index"`
	Team    int    `json:"team"`
	Left    int    `json:"left"`
	Seconds int    `json:"seconds"`
	Limit   int    `json:"limit"`
	Reason  string `json:"reason"`
	AtEnd   bool   `json:"atEnd"`
}

func (PauseEvent) Type() string { return TPauseEvent }

// pauseReasonNote and pauseEndNote are the manager's log line's tails for a refusal's reason and a resume the match's
// end forced.
func pauseReasonNote(reason string) string {
	if reason == "" {
		return ""
	}
	return ", reason " + reason
}

func pauseEndNote(atEnd bool) string {
	if !atEnd {
		return ""
	}
	return ", at the match's end"
}
