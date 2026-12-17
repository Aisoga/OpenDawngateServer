package blaze

import (
	"encoding/json"
	"errors"

	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
	"dawngate/server/internal/uichannel"
)

// The guided experience (GUIDED1): a new player's solo practice (PRACTICE DAWNGATE) is "guided": the game's gameplay
// tips, the tips' pause and the softer bots, which hang on the client's tips option and on the game's descriptor bit 8
// (progress.DescFTUE, Lua's IsFTUE). Every account skips the original's first-time screen, the only place the client
// sets that bit, so the server decides it:
//
//   - The account's setting SettingGuided (ours, never seen by the client's settings calls): "" automatic, "on" or
//     "off". Automatic is on while the account's XP is 0, that is until its first finished match of any mode (every
//     finished match gives XP, a left one none), so the play screen's box unticks itself without a write at the match's
//     end, and an account that has played starts unticked. The setting only ever holds a deviation from the automatic
//     value: a choice equal to it is stored as "" (guidedSettingFor).
//   - The UI channel's guided area: guided.state {on} first in every connection's greeting and after every guided.set
//     {on}; the play screen's class draws the Practice tab's box from it.
//   - resetDedicatedServer: a solo practice's bit 8 is the server's (decideGuided), so the match host
//     (createGame.descriptors), the client (NotifyGameSetup) and the rewards (the game's GameFlags at its end) all see
//     the same corrected value.
//   - The first-time bag (a won practice with bit 8) is paid once per account (SettingGuidedBag, grantRewards), so
//     ticking the box again can't farm it; a lost guided game doesn't use it up.
//
// With Policy.FTUEDone false (--ftue-required) the original's first-time screen sets the bit and the server leaves it
// as sent: such a server has no guided area on the channel (no guided.state, guided.set refused).

// SettingGuided is the account setting holding the player's Guided experience choice: "" (absent) = automatic,
// SettingOn or SettingOff = the player's own choice against the automatic value. Only guided.set writes it.
const SettingGuided = "GuidedPractice"

// SettingGuidedBag is the account setting that marks the first-time bag paid (guidedBagPaid); written in the same
// account update as the reward that paid it.
const SettingGuidedBag = "GuidedBag"

// The values of SettingGuided and SettingGuidedBag.
const (
	guidedOn      = "on"
	guidedOff     = "off"
	guidedBagPaid = "paid"
)

// The guided area's call and event on the UI channel.
const (
	CallGuidedSet    = "guided.set"
	EventGuidedState = "guided.state"
)

// GuidedState is EventGuidedState's data: whether the player's next solo practice is guided.
type GuidedState struct {
	On bool `json:"on"`
}

// guidedAuto is the automatic value: on until the account's first finished match (account XP 0).
func guidedAuto(a store.Account) bool { return a.XP == 0 }

// guidedOf tells whether a's next solo practice is guided, and why (for the log: "automatic" or "the player's choice").
func guidedOf(a store.Account) (on bool, why string) {
	switch a.Settings[SettingGuided] {
	case guidedOn:
		return true, "the player's choice"
	case guidedOff:
		return false, "the player's choice"
	}
	return guidedAuto(a), "automatic"
}

// guidedSettingFor is the value SettingGuided stores for the player's choice on: "" when it is the automatic value (a
// tick while XP is 0, an untick once the account has finished a match), else "on" or "off".
func guidedSettingFor(a store.Account, on bool) string {
	switch {
	case on == guidedAuto(a):
		return ""
	case on:
		return guidedOn
	}
	return guidedOff
}

// guidedArea tells whether this server has the guided area: not with the original's first-time screen on
// (--ftue-required), where the client decides the bit.
func (s *Server) guidedArea() bool { return s.Policy.FTUEDone }

// guidedStateOf is user's (a persona id) guided.state; off without a store or an account.
func (s *Server) guidedStateOf(user int64) GuidedState {
	if s.Store == nil {
		return GuidedState{}
	}
	a, _, ok := s.Store.PersonaByID(user)
	if !ok {
		return GuidedState{}
	}
	on, _ := guidedOf(a)
	return GuidedState{On: on}
}

// guidedGreeting is guided.state for the UI channel's greeting (greetUI): the first event after every connection's
// hello, before region.state, so a class that has region.state and no guided.state knows that the server has no
// guided area (an earlier release, or --ftue-required: nothing then).
func (s *Server) guidedGreeting(user int64) []uichannel.Greeting {
	if !s.guidedArea() {
		return nil
	}
	return []uichannel.Greeting{{Event: EventGuidedState, Data: s.guidedStateOf(user)}}
}

// guidedSet is guided.set {on}: the player's tick or untick of the Practice tab's box. The choice is stored as
// guidedSettingFor says, and every connection of the player gets guided.state afterwards, whether anything changed or
// not: the class holds a click on PRACTICE DAWNGATE until it has the answer (the channel and Blaze are two connections,
// and resetDedicatedServer reads the setting). A refused call (no bool on, no store or account, the settings full, a
// failed write) is answered with the unchanged state the same way; only a server without the area sends nothing.
func (s *Server) guidedSet(user int64, args json.RawMessage) error {
	if !s.guidedArea() {
		return errors.New("no guided area on this server (the first-time screen is on)")
	}
	var a struct {
		On *bool `json:"on"`
	}
	answer := func() { s.UI.Send(user, EventGuidedState, s.guidedStateOf(user)) }
	refuse := func(why string) error {
		answer()
		return errors.New(why)
	}
	if err := json.Unmarshal(args, &a); err != nil || a.On == nil {
		return refuse("no on in the arguments")
	}
	if s.Store == nil {
		return refuse("no account store")
	}
	acct, _, ok := s.Store.PersonaByID(user)
	if !ok {
		return refuse("no account")
	}
	on := *a.On
	was, want := acct.Settings[SettingGuided], guidedSettingFor(acct, on)
	if was == want { // the same choice again, or one that is the automatic value anyway: nothing to write
		answer()
		return nil
	}
	if want != "" {
		if fit, why := settingsFit(acct.Settings, map[string]string{SettingGuided: want}); !fit { // access.go
			return refuse("the account's settings are full (" + why + ")")
		}
	}
	if _, err := s.Store.Update(acct.UserID, func(st *store.Account) {
		want = guidedSettingFor(*st, on) // by the account as stored now: a game may have ended since the read
		if want == "" {
			delete(st.Settings, SettingGuided)
			return
		}
		if st.Settings == nil {
			st.Settings = map[string]string{}
		}
		st.Settings[SettingGuided] = want
	}); err != nil {
		return refuse("not stored: " + err.Error())
	}
	stored := want
	if stored == "" {
		stored = "automatic"
	}
	s.Log.Logf("blaze", "   guided: player %d chose %s (stored: %s)", user, onOff(on), stored)
	answer()
	return nil
}

// onOff is on's word for the log.
func onOff(on bool) string {
	if on {
		return guidedOn
	}
	return guidedOff
}

// decideGuided makes a new game's bit 8 (progress.DescFTUE, IsFTUE) the server's and logs the decision. g is a game
// resetDedicatedServer made, after practiceFlags; sess is its creator's session.
//   - A solo practice (bit 3, progress.DescSoloPractice, and no lobby): set when the creator's account is guided
//     (guidedOf), cleared otherwise, whatever the client sent. A modified client could otherwise send the bit itself.
//   - A lobby with bit 3 (flags no client of ours sends): cleared, a lobby is no solo practice.
//   - Every other game (a practice group's 0x412, a custom game, the matchmaker's own): the bit is cleared if the
//     client sent it (only a solo practice is ever guided: softer bots and the first-time bag for a whole group were
//     a modified client's to ask for); its other flags are untouched.
//
// With Policy.FTUEDone false (--ftue-required: the original's first-time screen sets the bit) and without an account
// store the client's bit stays as sent.
func (s *Server) decideGuided(g *Game, sess *Session) {
	f := g.descriptors()
	sent := f&progress.DescFTUE != 0
	if f&progress.DescSoloPractice == 0 {
		if sent && s.guidedArea() {
			setGameFlags(g, f&^uint32(progress.DescFTUE))
			s.Log.Logf("blaze", "   game %d: no solo practice, the first-time bit the client sent is dropped", g.ID)
		}
		return
	}
	if !s.guidedArea() {
		s.Log.Logf("blaze", "   game %d: practice with the first-time bit %v as the client sent it (--ftue-required)", g.ID, sent)
		return
	}
	on, why := false, "a lobby is no solo practice"
	if !IsLobbyGame(int64(f)) {
		var acct store.Account
		ok := s.Store != nil && sess != nil
		if ok {
			acct, ok = s.Store.Account(sess.Account.UserID)
		}
		if !ok {
			s.Log.Logf("blaze", "   game %d: practice with the first-time bit %v as the client sent it (no account to decide by)", g.ID, sent)
			return
		}
		on, why = guidedOf(acct)
	}
	want := f &^ uint32(progress.DescFTUE)
	what := "practice not guided"
	if on {
		want |= progress.DescFTUE
		what = "guided practice"
	}
	if want != f {
		setGameFlags(g, want)
	}
	if sent && !on {
		why += "; the client sent the first-time bit itself"
	}
	s.Log.Logf("blaze", "   game %d: %s (%s)", g.ID, what, why)
}
