package blaze

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/store"
)

// New players (M47): who is new, the lobby's sprout and agreement, and whether a finished match
// pays the new-player bonus. This file is where NP1 (the lobby, the count, the match's record) and NP2 (the Waypoints)
// meet: NP1 decides newPlayerBonusLocked, NP2 only asks it.
//
// An account with fewer full matches (store.FullMatchRule: ten humans, no bots) than NewPlayers.Games is new. In a
// custom game's lobby everyone sees who is new, and nobody else on the two teams is ready, and no admin starts, before
// they agreed to the new-player rule. On the UI channel (ready.go has the lobby's other calls and events):
//
//	lobby.enter         {"newPlayers":1}    this client's class has the prompt; without it its player is never asked
//	                                        and never held up (the log says so, once per lobby and player)
//	lobby.setNewVisible {"visible":true}    a new player shows or hides the own sprout, shown in every new lobby; not
//	                                        for anyone else, during a draft or after the start
//	lobby.agreeNew      {}                  the player agrees, for the whole lobby; only for someone who is asked, so
//	                                        not during a draft or after the start
//	lobby.state                             a visible new player on a team has "new":true, and at the top level
//	                                        "newPlayers":{"ask":["<name>",...],"own":{"visible":true}}: ask, the visible
//	                                        new players' names, for a receiver who still has to agree; own for a receiver
//	                                        who is new. What doesn't apply is left out.
//	lobby.left          {}                  to a player whose place in a lobby ended before the start (left, kicked, the
//	                                        lobby closed): the class forgets the names it keeps for the scoreboard
//
// Asked is a player on team 0 or 1 who isn't new, whose class has the prompt and who hasn't agreed in this lobby, while
// a visible new player is on a team and no draft or vote runs (the prompt can't be answered there; after a cancelled one
// the asking goes on). Whoever is asked can't be ready: lobby.setReady is refused, and a ready player who comes to be
// asked (a new player joined, moved to a team, or shows the sprout again) is not ready any more. The admin's START is
// refused as the ready check's (advanceGameState, for a draft's START too). Like the ready check it waits for nobody
// whose class hasn't entered yet or whose channel is down.
//
// At the start the game keeps who was new, who agreed, who was asked without agreeing (the channel was down) and who
// never was asked, for the finished match (store.Match.NewPlayers, by no list, page or public JSON). A queued game has
// no lobby: every new player counts as visible, and one System line names them.

// The UI channel's calls and event of the new players.
const (
	CallLobbySetNewVisible = "lobby.setNewVisible"
	CallLobbyAgreeNew      = "lobby.agreeNew"
	EventLobbyLeft         = "lobby.left"
)

// NewPlayersNoteID is the broadcast record of a queued game's line about its new players (sysmsg.go's ids).
const NewPlayersNoteID = 118

// NewPlayers are the feature's settings (dgserver --new-player-games, --waypoints-new-player).
type NewPlayers struct {
	Games int     // an account with fewer full 5v5 matches than this is new; 0 = the whole feature off
	Bonus float64 // the bonus as a multiple of the match's own Waypoints (1 = the same again, so double in all)
	// TestFullMatch (dgserver --test-full-match, a test aid; 0 = off): a match with at least this many humans is full
	TestFullMatch int
}

// DefaultNewPlayers is the feature off, with the default bonus.
func DefaultNewPlayers() NewPlayers { return NewPlayers{Bonus: 1} }

// fullRule is what counts as a full match on this server.
func (n NewPlayers) fullRule() store.FullMatchRule {
	return store.FullMatchRule{TestHumans: n.TestFullMatch}
}

// newPlayersLobby is a custom game's lobby of the new players, by persona (customLobby.newPlayers, guarded by the
// hostedGame's mutex; the zero value is a new lobby).
type newPlayersLobby struct {
	prompt map[int64]bool // the last lobby.enter named newPlayers: the class has the prompt
	hidden map[int64]bool // hides the own sprout
	agreed map[int64]bool // agreed to the new-player rule
	told   map[int64]bool // the log said that this player can't be asked
	asked  map[int64]bool // a lobby.state asked this player to agree
}

// setIn sets m[id] = v, making the map when it is missing.
func setIn(m *map[int64]bool, id int64, v bool) {
	if *m == nil {
		*m = map[int64]bool{}
	}
	(*m)[id] = v
}

// inLobbyLocked reports whether the game is a lobby that players see: announced, not started, not ended (hg.mu held).
func (hg *hostedGame) inLobbyLocked() bool {
	return hg.custom != nil && hg.custom.ready && !hg.custom.started && !hg.ended
}

// lobbyPlacesLocked are the players of a lobby that is about to end; none when the game isn't one (hg.mu held).
func (hg *hostedGame) lobbyPlacesLocked() []int64 {
	if !hg.inLobbyLocked() {
		return nil
	}
	var ids []int64
	for _, hp := range hg.players {
		if !hp.removed {
			ids = append(ids, hp.p.ID)
		}
	}
	return ids
}

// tellLobbyLeft sends each of ids, whose place in this lobby has just ended, lobby.left. No lobby.state of this lobby
// follows it (hg.lobbySend: one that still had the player among its receivers has gone out before). A player whose old
// connection ended late may be in another lobby by now: that one's state goes out once more, after the event.
func (hg *hostedGame) tellLobbyLeft(ids ...int64) {
	s := hg.s
	if s.NewPlayers.Games <= 0 || s.UI == nil {
		return
	}
	for _, id := range ids {
		hg.lobbySend.Lock()
		sent := s.UI.Send(id, EventLobbyLeft, struct{}{})
		hg.lobbySend.Unlock()
		if !sent {
			continue // no connection: the class keeps the names
		}
		s.Log.Logf("blaze", "   game %d: player %d's place in the lobby ended: lobby.left", hg.game.ID, id)
		if other := s.lobbyOf(id); other != nil {
			other.sendLobbyState(id)
		}
	}
}

// LobbyNewPlayers is lobby.state's newPlayers: the receiver's part (nil, and left out, when neither field applies).
type LobbyNewPlayers struct {
	Ask []string       `json:"ask,omitempty"` // the visible new players' names, while the receiver has to agree
	Own *LobbyNewOwner `json:"own,omitempty"` // the receiver is new
}

// LobbyNewOwner is a new player's own sprout.
type LobbyNewOwner struct {
	Visible bool `json:"visible"`
}

// isNewPlayer reads whether the account has fewer full matches than NewPlayers.Games (a store query: outside hg.mu).
// Without a store, or with its error, nobody is new.
func (s *Server) isNewPlayer(userID int64) bool {
	if s.Store == nil {
		return false
	}
	n, err := s.Store.FullMatches(userID, s.NewPlayers.Games, s.NewPlayers.fullRule())
	if err != nil {
		s.Log.Logf("blaze", "   (account %d: its full matches can't be read, so it isn't a new player: %v)", userID, err)
		return false
	}
	return n < s.NewPlayers.Games
}

// lockNewPlayers locks hg.mu with every player's new state known, as the lobby's calls and the starts need it. Each
// player is read once, outside the lock (hostedPlayer.newRead). With the feature off it only locks.
func (hg *hostedGame) lockNewPlayers() {
	hg.mu.Lock()
	if hg.s.NewPlayers.Games <= 0 {
		return
	}
	for {
		var unread []*hostedPlayer
		for _, hp := range hg.players {
			if !hp.removed && !hp.newRead {
				unread = append(unread, hp)
			}
		}
		if len(unread) == 0 {
			break
		}
		hg.mu.Unlock()
		isNew := make([]bool, len(unread))
		for i, hp := range unread {
			isNew[i] = hg.s.isNewPlayer(hp.userID)
		}
		hg.mu.Lock()
		for i, hp := range unread {
			hp.isNew, hp.newRead = isNew[i], true
		}
	}
	if hg.custom != nil {
		hg.unreadyAskedLocked() // a new player who just joined
	}
}

// newShownLocked reports whether hp is a new player everyone sees as one: on a team, the sprout not hidden (hg.mu held).
func (hg *hostedGame) newShownLocked(hp *hostedPlayer) bool {
	return hp.isNew && !hp.removed && (hp.p.Team == 0 || hp.p.Team == 1) &&
		(hg.custom == nil || !hg.custom.newPlayers.hidden[hp.p.ID])
}

// newShownNamesLocked are the names of the visible new players (hg.mu held).
func (hg *hostedGame) newShownNamesLocked() []string {
	var out []string
	for _, hp := range hg.players {
		if hg.newShownLocked(hp) {
			out = append(out, hp.p.Name)
		}
	}
	return out
}

// askedLocked reports whether hp still has to agree to the new-player rule in this lobby (hg.mu held).
func (hg *hostedGame) askedLocked(hp *hostedPlayer) bool {
	l := &hg.custom.newPlayers
	return hg.custom.draft == nil && !hp.removed && !hp.isNew && (hp.p.Team == 0 || hp.p.Team == 1) &&
		hg.custom.check.Has(hp.p.ID) && l.prompt[hp.p.ID] && !l.agreed[hp.p.ID] && slices.ContainsFunc(hg.players, hg.newShownLocked)
}

// askedPlayersLocked are the players who still have to agree, the admin too (hg.mu held).
func (hg *hostedGame) askedPlayersLocked() []int64 {
	var out []int64
	for _, hp := range hg.players {
		if hg.askedLocked(hp) {
			out = append(out, hp.p.ID)
		}
	}
	return out
}

// unreadyAskedLocked takes the ready state from everyone who has to agree (hg.mu held): after a new player appeared.
func (hg *hostedGame) unreadyAskedLocked() {
	if hg.custom.started {
		return
	}
	var cleared []int64
	for _, id := range hg.askedPlayersLocked() {
		if hg.custom.check.Ready(id) {
			hg.custom.check.Set(id, false)
			cleared = append(cleared, id)
		}
	}
	if len(cleared) > 0 {
		hg.s.Log.Logf("blaze", "   game %d: new players %v: %v have to agree first and aren't ready any more", hg.game.ID,
			hg.newShownNamesLocked(), cleared)
	}
}

// newPlayersStateLocked is lobby.state's newPlayers for hp, about to be sent: it keeps whom it asked (hg.mu held).
func (hg *hostedGame) newPlayersStateLocked(hp *hostedPlayer) *LobbyNewPlayers {
	switch {
	case hp.isNew:
		return &LobbyNewPlayers{Own: &LobbyNewOwner{Visible: !hg.custom.newPlayers.hidden[hp.p.ID]}}
	case hg.askedLocked(hp):
		setIn(&hg.custom.newPlayers.asked, hp.p.ID, true)
		return &LobbyNewPlayers{Ask: hg.newShownNamesLocked()}
	}
	return nil
}

// hasPrompt reads lobby.enter's arguments: whether the class has the new-player prompt.
func hasPrompt(args json.RawMessage) bool {
	var a struct {
		NewPlayers int `json:"newPlayers"`
	}
	return json.Unmarshal(args, &a) == nil && a.NewPlayers > 0
}

// tellUnaskedLocked says once per lobby and player in the log that id can't be asked (hg.mu held).
func (hg *hostedGame) tellUnaskedLocked(id int64, why string) {
	if hg.s.NewPlayers.Games <= 0 || hg.custom.newPlayers.told[id] {
		return
	}
	setIn(&hg.custom.newPlayers.told, id, true)
	hg.s.Log.Logf("blaze", "   game %d: player %d can't be asked to agree to the new-player rule: %s; it holds up no start",
		hg.game.ID, id, why)
}

// lobbySetNewVisible is lobby.setNewVisible: the new player user shows or hides the own sprout in this lobby.
func (s *Server) lobbySetNewVisible(user int64, visible bool) error {
	hg := s.lobbyOf(user)
	if hg == nil {
		return errors.New("not in a lobby")
	}
	hg.lockNewPlayers()
	hp := hg.playerLocked(user)
	var err error
	switch {
	case hp == nil || hp.removed || hg.ended || hg.custom.started:
		err = errors.New("the game started, or the player left it")
	case !hp.isNew:
		err = errors.New("not a new player")
	case hg.custom.draft != nil:
		err = errors.New("a draft runs")
	}
	if err != nil || hg.custom.newPlayers.hidden[user] == !visible {
		hg.mu.Unlock()
		return err
	}
	setIn(&hg.custom.newPlayers.hidden, user, !visible)
	hg.unreadyAskedLocked()
	hg.mu.Unlock()
	s.Log.Logf("blaze", "   game %d: the new player %d's sprout is visible %v", hg.game.ID, user, visible)
	hg.publishLobby()
	return nil
}

// lobbyAgreeNew is lobby.agreeNew: user agrees to the new-player rule, for this whole lobby.
func (s *Server) lobbyAgreeNew(user int64) error {
	hg := s.lobbyOf(user)
	if hg == nil {
		return errors.New("not in a lobby")
	}
	hg.lockNewPlayers()
	hp := hg.playerLocked(user)
	if hp == nil || hg.ended || hg.custom.started || !hg.askedLocked(hp) {
		hg.mu.Unlock()
		return errors.New("not asked to agree to the new-player rule")
	}
	setIn(&hg.custom.newPlayers.agreed, user, true)
	left := hg.askedPlayersLocked()
	hg.mu.Unlock()
	s.Log.Logf("blaze", "   game %d: player %d agreed to the new-player rule; still to agree: %v", hg.game.ID, user, left)
	hg.publishLobby()
	return nil
}

// refuseUnagreedStart refuses the admin's start while asked players haven't agreed (hg.mu held; it unlocks it), as
// refuseUnreadyStart. waiting are the ready check's.
func (s *Server) refuseUnagreedStart(r *Request, hg *hostedGame, waiting, asked []int64) {
	reason := fmt.Sprintf("not agreed to the new-player rule yet %v", asked)
	if len(waiting) > 0 {
		reason += fmt.Sprintf(", not ready %v", waiting)
	}
	s.refuseStart(r, hg, reason, nil)
}

// keepNewPlayersLocked keeps the start's new players for the finished match (hg.mu held; at every place where a custom
// game's started becomes true, and at a queued game's start). A start that is taken back keeps them anew at the next.
// Who hasn't agreed held up no start: the channel was down at START (unanswered, when a lobby.state had asked before), or
// the question never came (unasked). The log has a line per list.
func (hg *hostedGame) keepNewPlayersLocked() {
	hg.newAtStart = store.NewPlayers{}
	if hg.s.NewPlayers.Games <= 0 {
		return
	}
	at := &hg.newAtStart
	shown := slices.ContainsFunc(hg.players, hg.newShownLocked)
	for _, hp := range hg.players {
		id := hp.p.ID
		switch {
		case hp.removed || hp.p.Team != 0 && hp.p.Team != 1:
		case hg.newShownLocked(hp):
			at.New = append(at.New, id)
		case hp.isNew:
			at.Hidden = append(at.Hidden, id)
		case hg.custom == nil: // a queued game asks nobody
		case hg.custom.newPlayers.agreed[id]:
			at.Agreed = append(at.Agreed, id)
		case shown && hg.custom.newPlayers.asked[id]:
			at.Unanswered = append(at.Unanswered, id)
		case shown:
			at.Unasked = append(at.Unasked, id)
		}
	}
	for _, l := range []struct {
		ids  []int64
		what string
	}{
		{at.New, "new, shown to everyone"},
		{at.Hidden, "new, the sprout hidden"},
		{at.Agreed, "agreed to the new-player rule"},
		{at.Unanswered, "asked to agree to the new-player rule, no answer before the start (the UI channel was down)"},
		{at.Unasked, "never asked to agree to the new-player rule (no class with the prompt, or in the lobby too late)"},
	} {
		if len(l.ids) > 0 {
			hg.s.Log.Logf("blaze", "   game %d: new players at the start: %v %s", hg.game.ID, l.ids, l.what)
		}
	}
}

// queuedNewPlayers is a queued game's start (its host's first inGame): its new players are kept for the finished match,
// all of them visible, and one System line names them RulesNoteDelay later (announceRulesLater says why it waits).
func (hg *hostedGame) queuedNewPlayers() {
	s := hg.s
	if s.NewPlayers.Games <= 0 || hg.custom != nil || hg.mode != gmshost.ModePvP {
		return
	}
	hg.lockNewPlayers()
	if hg.newKept {
		hg.mu.Unlock()
		return
	}
	hg.newKept = true
	hg.keepNewPlayersLocked()
	names := hg.newShownNamesLocked()
	hg.mu.Unlock()
	if len(names) == 0 {
		return
	}
	d := s.RulesNoteDelay
	if d <= 0 {
		d = rulesNoteDelay
	}
	time.AfterFunc(d, func() { hg.announceNewPlayers(newPlayersNoteText(names)) })
}

// newPlayersNoteText is the queued game's System line about its new players.
func newPlayersNoteText(names []string) string {
	who := names[0] + " is"
	if n := len(names); n > 1 {
		who = strings.Join(names[:n-1], ", ") + " and " + names[n-1] + " are"
	}
	return who + " new. Targeting a new player on purpose counts as ruining the game and gives a strike."
}

// announceNewPlayers sends every player of the game the line text (record NewPlayersNoteID), as announceRules sends
// the match's rules; a text a client already showed under the record is numbered.
func (hg *hostedGame) announceNewPlayers(text string) {
	s := hg.s
	hg.mu.Lock()
	var to []*Conn
	for _, hp := range hg.players {
		if !hp.removed && hp.conn != nil {
			to = append(to, hp.conn)
		}
	}
	hg.mu.Unlock()
	s.Log.Logf("blaze", "   game %d: %q to %d player(s) as a System chat line", hg.game.ID, text, len(to))
	sm := &s.sys
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.rulesNotes == nil {
		sm.rulesNotes = map[*Conn][]rulesNote{}
	}
	// the connection's notes are by record from RulesNoteID on; this one lies past the rules' own lines
	const at = NewPlayersNoteID - RulesNoteID
	for _, c := range to {
		notes := sm.rulesNotes[c]
		if len(notes) <= at {
			notes = append(notes, make([]rulesNote, at+1-len(notes))...)
		}
		line := notes[at].number(text)
		sm.rulesNotes[c] = notes
		s.pushSystemLocked(c, []ClientMessage{RulesNoteMessage(at, line)})
	}
}

// newPlayerBonusLocked reports whether the finished match earns everyone in it the new-player bonus (hg.mu held,
// called once per match by persist, before the match history is written): a full 5v5 (ten humans, no bots), and at
// least one new player whose sprout was visible at the start and who is still in the game at its end. What a single
// player gets is not decided here: who left before the end gets no Waypoints, so no bonus either.
func (hg *hostedGame) newPlayerBonusLocked() bool {
	if hg.s.NewPlayers.Games <= 0 || !slices.ContainsFunc(hg.newAtStart.New, func(id int64) bool {
		hp := hg.playerLocked(id)
		return hp != nil && hp.joined && !hp.removed
	}) {
		return false
	}
	m, _ := hg.matchLocked(gmshost.FinishGame{}, hg.s.Now()) // the seats the history gets, so both count alike
	return hg.s.NewPlayers.fullRule().Full(m.Seats)
}
