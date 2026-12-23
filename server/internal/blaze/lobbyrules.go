package blaze

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/rules"
)

// A custom game's match rules and bots setting (M26; package rules has the catalog, the presets and the checks). Each
// custom game with a match host holds a rules combination and whether bots fill the open seats, from its create to its
// match host:
//
//   - The create gives the starting values: the standard game (dgserver --test-rules: that combination), and bots when
//     the create dialog's checkbox put BotFillMarker into the name (or dgserver --custom-bots).
//   - In the lobby, over the UI channel: lobby.state carries them (LobbyRules: the options, the preset, the text, the
//     bots, the findings and whether the receiver may change them), lobby.rulesCatalog the whole catalog (at lobby.enter),
//     and the admin's call lobby.setRules changes them. A change resets every ready mark and renames the game in the
//     browser (its prefix); it is refused for anyone but the admin, once START was pressed (the game started, or its
//     roster is locked), within lobbyRulesGap of the last change, and for a host that can't take it (below).
//   - START: the rules are checked again (a change raced against START can't slip through); findings refuse the start
//     as the ready check does. The host's startGame carries the rules (omitted for the standard game) and the bots
//     setting as fillTeams.
//   - The host's capability: a host names gmshost.FeatureRules in its hello. One that doesn't (an older build, e.g. on a
//     remote host machine) would ignore the fields, so such a game keeps the standard game and createGame's bots: a
//     change is refused, and rules set anyway (--test-rules) are a finding that refuses the start.
//   - The match: unrated (Server.unratedRules: no Leaderboard count, no rating change), the history's row has the rules,
//     and the players get one "System" chat line with them 10 s after the match begins (announceRulesLater).
//
// A practice group's game and a lobby without a match host have no rules: lobby.state leaves them out.

// The UI channel's call and event of the rules.
const (
	CallLobbySetRules      = "lobby.setRules"
	EventLobbyRulesCatalog = "lobby.rulesCatalog"
)

// lobbyRulesGap is the least time between two rules changes of one lobby: each change tells every player of the lobby
// and every open game browser (the prefix), so a modified client's bursts within the channel's call limit can't make the
// server tell them ten times a second.
const lobbyRulesGap = 250 * time.Millisecond

// LobbyRules is lobby.state's rules part (omitted for a game without rules).
type LobbyRules struct {
	Options rules.Combination `json:"options"` // one option per category
	Preset  string            `json:"preset"`  // the preset these options are, "" for none
	Text    string            `json:"text"`    // rules.Describe: "All Random, Shop on Death", "Standard"
	Bots    bool              `json:"bots"`    // bots fill the open seats at the start
	Rated   bool              `json:"rated"`   // M30: the game rates in its type (the admin's Rated/Unrated; default true)
	// RatedBoard is the mod's title when the game rates in its mod's board (MODRATE: the toggle reads "Rated: <title>";
	// rated and a game with a mod), left out otherwise.
	RatedBoard string          `json:"ratedBoard,omitempty"`
	Findings   []rules.Finding `json:"findings"` // why the game can't start like this ([] when it can)
	CanEdit    bool            `json:"canEdit"`  // the receiver may call lobby.setRules now
	Host       bool            `json:"host"`     // the game's match host takes rules (false: an older build)

	// MAPRULES5: the map's own rules (each left out for a map without them). Map is their few words (mapc's short text:
	// "Race 20 · 15 min · Lv 6", "Tuned"), MapText every rule in plain words; MapUnrated: the map's victory (a kill race
	// or a time limit) makes the game unrated, so Rated is false whatever the admin chose, MapReason saying why.
	Map     string `json:"map,omitempty"`
	MapText string `json:"mapText,omitempty"`
	// Since WINLOBBY MapUnrated and MapReason also carry the lobby's own win condition (LobbyVictoryReason), which
	// makes the game unrated the same way.
	MapUnrated bool   `json:"mapUnrated,omitempty"`
	MapReason  string `json:"mapReason,omitempty"`
	// Fixed are the categories the admin can't change here, each with the reason (WINLOBBY: on a map with its own
	// victory the win condition, rules.MapVictoryReason); the panel greys them. Omitted when there are none.
	Fixed []rules.Finding `json:"fixed,omitempty"`
}

// rulesOnLocked reports whether the game has rules: a custom game the browser lists, with a match host (hg.mu held).
func (hg *hostedGame) rulesOnLocked() bool {
	return hg.custom != nil && hg.custom.browsable && hg.match != nil
}

// hostRulesLocked reports whether the game's match host takes rules (its hello's features; hg.mu held).
func (hg *hostedGame) hostRulesLocked() bool {
	return hg.match != nil && hg.match.Supports(gmshost.FeatureRules)
}

// rulesLockedLocked says why the rules can't change any more ("" = they can; hg.mu held): START was pressed.
func (hg *hostedGame) rulesLockedLocked() string {
	switch {
	case hg.custom.started || hg.ended:
		return "the game started"
	case hg.custom.draft != nil: // RULES5b
		return "a draft runs"
	case attrValue(hg.game.Attrs, AttrRosterLocked) == "1": // the admin's START locks the roster first [assumed: only START]
		return "its roster is locked (START was pressed)"
	}
	return ""
}

// rulesContextLocked is the checks' view of the game (hg.mu held): the bots, the most seats a team leaves to them, the
// host's capability.
func (hg *hostedGame) rulesContextLocked() rules.Context {
	ctx := rules.Context{Bots: hg.custom.bots, HostRules: hg.hostRulesLocked(), TeamSize: int(hg.game.TeamCap),
		Catalog: hg.s.rulesPools(), NoShaperSelect: !hg.s.shaperSelectRuns(), // RULES3: the pools and shaper select
		MapVictory: hg.mapRules.Victory()} // WINLOBBY: the map decides the win condition
	if hg.match != nil { // M30: the options that need a newer host (rules2)
		ctx.HostFeatures = hg.match.Features()
	}
	if ctx.Bots {
		var humans [2]int64
		for _, hp := range hg.players {
			if !hp.removed && (hp.p.Team == 0 || hp.p.Team == 1) {
				humans[hp.p.Team]++
			}
		}
		ctx.BotSeats = int(max(hg.game.TeamCap-humans[0], hg.game.TeamCap-humans[1], 0))
	}
	return ctx
}

// rulesFindingsLocked are the game's findings now (hg.mu held): the combination's checks, and a bots setting other than
// createGame's on a host that can't take startGame's fillTeams.
func (hg *hostedGame) rulesFindingsLocked() []rules.Finding {
	ctx := hg.rulesContextLocked()
	fs := rules.Check(hg.custom.rules, ctx)
	if !ctx.HostRules && hg.custom.bots != hg.custom.botsAtCreate {
		fs = append(fs, rules.Finding{Category: rules.FindingHost, Message: "This game's match host is an older build " +
			"that keeps the bots setting of the game's creation."})
	}
	if why := hg.mapRules.hostFinding(hg.unplayedLocked()); why != "" { // MAPRULES5: the map's kill race, time limit, start level
		fs = append(fs, rules.Finding{Category: rules.FindingHost, Message: why})
	}
	return append(fs, hg.modFindingsLocked()...) // MOD4: a host that can't play the game's mod (modguard.go)
}

// lobbyRulesLocked is lobby.state's rules part for receiver (nil: the game has no rules; hg.mu held).
func (hg *hostedGame) lobbyRulesLocked(receiver int64, fs []rules.Finding) *LobbyRules {
	if !hg.rulesOnLocked() {
		return nil
	}
	c := hg.custom.rules
	lr := &LobbyRules{Options: c, Text: rules.Describe(c), Bots: hg.custom.bots, Rated: !hg.custom.unrated, Findings: fs,
		Host: hg.hostRulesLocked()}
	if lr.Findings == nil {
		lr.Findings = []rules.Finding{}
	}
	if p, ok := rules.PresetOf(c); ok {
		lr.Preset = p.ID
	}
	if m := hg.mapRules; !m.IsZero() { // MAPRULES5: the map's own rules; a changed victory forces Rated off
		lr.Map, lr.MapText = m.Short, m.Summary
		if why := m.mapUnratedReason(); why != "" {
			lr.MapUnrated, lr.MapReason, lr.Rated = true, why, false
		}
	}
	if hg.mapRules.Victory() { // WINLOBBY: the map decides the win condition: the panel greys the category
		lr.Fixed = []rules.Finding{{Category: rules.Victory, Message: rules.MapVictoryReason}}
	} else if !c.Goal().IsZero() { // the lobby's win condition makes it unrated as a map's victory does
		lr.MapUnrated, lr.MapReason, lr.Rated = true, LobbyVictoryReason, false
	}
	if lr.Rated && hg.modBoardRatesLocked(false) { // MODRATE: a mod's game rates in its mod's board, whatever the rules' type
		lr.RatedBoard = hg.mod.Title
	}
	lr.CanEdit = hg.isAdminLocked(receiver) && hg.rulesLockedLocked() == "" && lr.Host
	return lr
}

// lobbyName is a custom game's name in the browser: the map's label (and since MAPRULES5 its victory's prefix,
// MapRules.Prefix: the caller's label+mapPrefix), [Bots] while bots fill the open seats, [Unrated]
// when the admin made it unrated (M30), the rules' prefix (rules.Prefix), then the name its creator gave it.
// RULES6: presets holds the operator's presets, whose names the prefix takes too (nil: the built-in ones).
func lobbyName(presets *rules.Library, label string, bots, unrated bool, c rules.Combination, base string) string {
	name := label
	if bots {
		name += BotFillPrefix
	}
	if unrated {
		name += UnratedPrefix
	}
	return name + presets.Prefix(c) + base
}

// renameLocked gives the game the name its lobby's settings make; true when it changed (hg.mu held).
func (hg *hostedGame) renameLocked() bool {
	name := lobbyName(hg.s.RulePresets, hg.custom.label+hg.custom.mapPrefix, hg.custom.bots, hg.custom.unrated, hg.custom.rules,
		hg.custom.baseName)
	if name == hg.game.Name {
		return false
	}
	hg.game.Name = name
	return true
}

// setRulesArgs are lobby.setRules' arguments: the whole combination (rules) or a preset's id (preset), and/or the bots
// setting (bots), and/or whether the game rates (rated, M30); an absent one is unchanged. Anything else is refused.
type setRulesArgs struct {
	Rules  json.RawMessage `json:"rules"`
	Preset *string         `json:"preset"`
	Bots   *bool           `json:"bots"`
	Rated  *bool           `json:"rated"`
}

// rulesChange is a parsed lobby.setRules: each part nil when the call leaves it as it is.
type rulesChange struct {
	rules *rules.Combination
	bots  *bool
	rated *bool
}

// parseSetRules reads lobby.setRules' arguments; at least one part must be there.
func parseSetRules(args json.RawMessage) (rulesChange, error) {
	if len(args) > 2*rules.MaxJSON {
		return rulesChange{}, errors.New("arguments too long")
	}
	var a setRulesArgs
	d := json.NewDecoder(bytes.NewReader(args))
	d.DisallowUnknownFields()
	if err := d.Decode(&a); err != nil {
		return rulesChange{}, fmt.Errorf("arguments: %v", err)
	}
	if d.More() {
		return rulesChange{}, errors.New("arguments: more than one value")
	}
	ch := rulesChange{bots: a.Bots, rated: a.Rated}
	switch {
	case len(a.Rules) > 0 && string(a.Rules) != "null" && a.Preset != nil:
		return rulesChange{}, errors.New("both rules and a preset")
	case len(a.Rules) > 0 && string(a.Rules) != "null":
		v, err := rules.ParseJSON(a.Rules)
		if err != nil {
			return rulesChange{}, err
		}
		ch.rules = &v
	case a.Preset != nil:
		p, ok := rules.FindPreset(*a.Preset)
		if !ok {
			return rulesChange{}, fmt.Errorf("%w preset", rules.ErrUnknown)
		}
		ch.rules = &p.Options
	}
	if ch.rules == nil && ch.bots == nil && ch.rated == nil {
		return rulesChange{}, errors.New("neither rules, a preset, bots nor rated")
	}
	return ch, nil
}

// lobbySetRules is the admin's lobby.setRules: the lobby's rules and bots. Only the admin of a custom game with rules,
// before START, not within the gap, and only what the host can take; a change resets every ready mark, renames the game
// in the browser and tells the lobby. A refused call changes nothing (the caller hears the state again).
func (s *Server) lobbySetRules(user int64, args json.RawMessage) error {
	ch, err := parseSetRules(args)
	if err != nil {
		return err
	}
	hg := s.lobbyOf(user)
	if hg == nil {
		return errors.New("no announced lobby (none, or its host is starting)")
	}
	hg.mu.Lock()
	refuse := func(why string) error {
		hg.mu.Unlock()
		hg.sendLobbyState(user)
		return errors.New(why)
	}
	switch {
	case !hg.rulesOnLocked():
		return refuse("a game without rules (a practice group's, or without a match host)")
	case !hg.isAdminLocked(user):
		return refuse("not the game's admin")
	case hg.rulesLockedLocked() != "":
		return refuse("the rules are locked: " + hg.rulesLockedLocked())
	case s.rulesGap > 0 && time.Since(hg.custom.rulesSetAt) < s.rulesGap:
		return refuse(fmt.Sprintf("a change within %v of the last", s.rulesGap))
	}
	next, nextBots, nextUnrated := hg.custom.rules, hg.custom.bots, hg.custom.unrated
	if ch.rules != nil {
		next = *ch.rules
	}
	if ch.bots != nil {
		nextBots = *ch.bots
	}
	if ch.rated != nil {
		nextUnrated = !*ch.rated // the server's alone: no host needs to know it
	}
	if !hg.hostRulesLocked() && (!next.IsDefault() || nextBots != hg.custom.botsAtCreate) {
		return refuse("the match host is an older build without rules (its hello lacks " + gmshost.FeatureRules + ")")
	}
	if next == hg.custom.rules && nextBots == hg.custom.bots && nextUnrated == hg.custom.unrated {
		hg.mu.Unlock()
		hg.sendLobbyState(user) // the same again: only the caller hears it
		return nil
	}
	hg.custom.rules, hg.custom.bots, hg.custom.unrated, hg.custom.rulesSetAt = next, nextBots, nextUnrated, time.Now()
	for _, hp := range hg.players {
		hg.custom.check.Set(hp.p.ID, false) // a change resets every ready mark
	}
	renamed := hg.renameLocked()
	findings := hg.rulesFindingsLocked()
	gid, name := hg.game.ID, hg.game.Name
	hg.mu.Unlock()
	note := "none"
	if len(findings) > 0 {
		note = rules.DescribeFindings(findings)
	}
	rated := "" // a rated game's line as it was before M30
	if nextUnrated {
		rated = ", unrated"
	}
	s.Log.Logf("blaze", "   game %d: rules set by admin %d: %s, bots %v%s; every ready mark reset; findings: %s",
		gid, user, rules.Describe(next), nextBots, rated, note)
	hg.publishLobby()
	if renamed {
		s.Log.Logf("blaze", "   game %d: the browser's name is now %q", gid, name)
		s.browserChanged(hg)
	}
	return nil
}

// startRulesLocked checks the rules again at the start (hg.mu held): the findings that refuse it, and otherwise what
// startGame carries for them (nil, nil for a host without rules or a game without them). A game without the rules'
// findings (a practice group) still has its mod's (MOD4FIX: --test-mod's mod on a host that can't play it).
func (hg *hostedGame) startRulesLocked() (fs []rules.Finding, r *gmshost.Rules, fill *int) {
	if !hg.rulesOnLocked() {
		return hg.modFindingsLocked(), nil, nil
	}
	if fs = hg.rulesFindingsLocked(); len(fs) > 0 {
		return fs, nil, nil
	}
	if !hg.hostRulesLocked() {
		return nil, nil, nil // the standard game and createGame's bots: nothing to send
	}
	if !hg.custom.rules.IsDefault() {
		w := gmshost.Rules(hg.custom.rules.Compact()) // WINLOBBY: "victory" only when it isn't the Guardian's
		r = &w
	}
	n := 0
	if hg.custom.bots {
		n = int(hg.game.TeamCap)
	}
	hg.fillTeams = n // the result's and the home page's bot count
	return nil, r, &n
}

// describeStartRules is the start's log text for startGame's rules and bots ("" when it carries none), and "; unrated"
// for a game its admin made unrated (M30).
func describeStartRules(r *gmshost.Rules, fill *int, unrated bool) string {
	var out string
	if fill != nil {
		text := "the standard game"
		if r != nil {
			text = "rules " + rules.Describe(rules.Combination(*r))
		}
		out = fmt.Sprintf("; %s, fillTeams %d", text, *fill)
	}
	if unrated {
		out += "; unrated (the admin's choice)"
	}
	return out
}

// adminUnratedLocked reports whether the admin made the custom game unrated (M30's Rated/Unrated; hg.mu held).
func (hg *hostedGame) adminUnratedLocked() bool {
	return hg.custom != nil && hg.custom.unrated
}

// unratedRulesLocked reports whether the game's rules make it unrated (any category away from its default; hg.mu held).
func (hg *hostedGame) unratedRulesLocked() bool {
	return hg.custom != nil && !hg.custom.rules.IsDefault()
}

// rulesRecordLocked is the match history's rules column: the combination's JSON, "" for the standard game (hg.mu held).
func (hg *hostedGame) rulesRecordLocked() string {
	if !hg.unratedRulesLocked() {
		return ""
	}
	b, err := json.Marshal(hg.custom.rules.Compact())
	if err != nil {
		return ""
	}
	return string(b)
}

// RulesNoteID is the broadcast record id of the line with a match's rules (sysmsg.go's ids 1-16 are the operator's,
// OnlineCountID 100, MapNoteID 101); a map with many rules takes the next ids for its "Map balance" lines (MAPRULES9:
// RulesNoteID+1 up to RulesNoteID+MatchNoteMaxLines-1). One record per line, so a later line can't replace an
// earlier one before it is shown; the client keeps its records in the order they first came
// (GameUI_AddBroadcastMessage 0x004B7310 appends a new id, renews a known one in place) and shows the new lines in
// that order (GameUI_UpdateBroadcastMessages 0x004B5DE0 walks the records), and as every match sends RulesNoteID with
// the others, its record never expires after theirs: the first line stays first.
const RulesNoteID = 102

// rulesNoteSeconds is how long the client keeps the record [our choice]: it is shown at once.
const rulesNoteSeconds = 600

// rulesNoteDelay is the default of Server.RulesNoteDelay [our choice; RULES1b]: the client puts a System line into the
// match's chat only once its in-match chat window is up, and a line that comes earlier is lost for good (below).
const rulesNoteDelay = 10 * time.Second

// rulesNoteDueLocked reports whether the match gets the rules line: a custom game with rules away from the standard
// game, or one its admin made unrated (M30), and since MAPRULES5 every hosted game on a map with its own rules (hg.mu
// held).
func (hg *hostedGame) rulesNoteDueLocked() bool {
	return hg.lobbyNoteDueLocked() || !hg.mapRules.IsZero() || hg.mod != nil // MOD4: the mod's lines (modguard.go)
}

// lobbyNoteDueLocked reports whether the line names the lobby's rules (hg.mu held).
func (hg *hostedGame) lobbyNoteDueLocked() bool {
	return hg.custom != nil && (!hg.custom.rules.IsDefault() || hg.custom.unrated)
}

// noteLinesLocked are the match's System lines (matchNoteLines): the lobby's rules, the map's, and "(Unrated)" for a
// game that would be rated but isn't, by its admin's choice or by the map's victory; a map with many rules adds
// "Map balance: …" lines (hg.mu held).
func (hg *hostedGame) noteLinesLocked() []string {
	lobby := ""
	if hg.lobbyNoteDueLocked() {
		lobby = rules.Describe(hg.custom.rules)
	}
	unrated := hg.adminUnratedLocked() || hg.mapVictoryLocked() && Ranked(hg.mode, hg.game.descriptors())
	return matchNoteLinesOf(lobby, hg.mapRules, hg.unplayedLocked(), unrated)
}

// rulesNoteText is the rules line: "Rules: All Random, Shop on Death", and " (Unrated)" after it for a game the admin
// made unrated ("Rules: Standard (Unrated)").
func rulesNoteText(c rules.Combination, unrated bool) string {
	return matchNoteLines(rules.Describe(c), MapRules{}, false, unrated)[0]
}

// announceRulesLater starts the rules line's timer at the host's first inGame (announceRules, once). RULES1b
// (rules1b_line2b): sent in the same millisecond as the host's EnterGame, the line never showed. The client's path
// (B14's flag 2, GameUI_UpdateBroadcastMessages 0x004B5DE0) marks the record shown and calls
// ChatUI_AddSystemChatLine (0x0049B1E0), whose only in-match output is the chat movie's
// ChatManager.OnGameSystemMessage (0x004961F0): that reaches only an activated GameChatWindow (or the post-game
// lobby's), and BottomBarUI.HandleMessage, its "System" window's path, drops every line in in-game mode. At
// EnterGame no GameChatWindow is activated yet, so the line went nowhere.
func (hg *hostedGame) announceRulesLater() {
	hg.mu.Lock()
	if !hg.rulesNoteDueLocked() || hg.noteSent || hg.noteDue {
		hg.mu.Unlock()
		return
	}
	hg.noteDue = true
	gid := hg.game.ID
	hg.mu.Unlock()
	d := hg.s.RulesNoteDelay
	if d <= 0 {
		d = rulesNoteDelay
	}
	hg.s.Log.Logf("blaze", "   game %d: the match begins; its rules go out as a System chat line in %s", gid, d)
	time.AfterFunc(d, hg.announceRules)
}

// announceRules sends every player of a custom game with rules (and since MAPRULES5 of every hosted game on a map with
// its own rules), spectators too, one "System" chat line with them once the match runs (announceRulesLater): "Rules:
// All Random, Shop on Death", "Rules: Draft · Map: First to 20 kills wins (Unrated)" (noteLinesLocked); since
// MAPRULES9 a map with many rules adds "Map balance: …" lines, each its own record (RulesNoteID and the next ids),
// sent in order. It is the client's own system line (a broadcast record shown in the match's chat, BroadcastChatLine;
// sysmsg.go), not a message in a chat channel, so no player can be mistaken for its sender. The client shows a
// record's text once, so a line this client already showed under its record gets a number.
func (hg *hostedGame) announceRules() {
	s := hg.s
	hg.mu.Lock()
	if !hg.rulesNoteDueLocked() || hg.noteSent {
		hg.mu.Unlock()
		return
	}
	hg.noteSent = true
	hg.noteDue = false
	var lines []string
	if hg.lobbyNoteDueLocked() || !hg.mapRules.IsZero() {
		lines = hg.noteLinesLocked()
	}
	// MOD4: the mod's lines after the rules' (each its own record from ModNoteID)
	modLines := modNoteLinesOf(hg.mod, hg.modHost, Ranked(hg.mode, hg.game.descriptors()), hg.modBoardRatesLocked(true))
	var to []*Conn
	for _, hp := range hg.players {
		if !hp.removed && hp.conn != nil {
			to = append(to, hp.conn)
		}
	}
	gid := hg.game.ID
	hg.mu.Unlock()
	for i, text := range lines {
		which := ""
		if len(lines) > 1 {
			which = fmt.Sprintf(" (line %d of %d)", i+1, len(lines))
		}
		s.Log.Logf("blaze", "   game %d: the match's rules: %q to %d player(s) as a System chat line%s", gid, text, len(to), which)
	}
	for i, text := range modLines {
		s.Log.Logf("blaze", "   game %d: the match's mod: %q to %d player(s) as a System chat line (line %d of %d)", gid,
			text, len(to), i+1, len(modLines))
	}
	sm := &s.sys
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if sm.rulesNotes == nil {
		sm.rulesNotes = map[*Conn][]rulesNote{}
	}
	if sm.modNotes == nil {
		sm.modNotes = map[*Conn][]rulesNote{}
	}
	for _, c := range to {
		var msgs []ClientMessage
		sm.rulesNotes[c], msgs = numberNotes(sm.rulesNotes[c], lines, RulesNoteMessage, msgs)
		sm.modNotes[c], msgs = numberNotes(sm.modNotes[c], modLines, ModNoteMessage, msgs)
		s.pushSystemLocked(c, msgs)
	}
}

// numberNotes appends lines as messages (record i: msg(i, text)) to msgs, a line this connection already got under
// the same record numbered ("<text> (2)": the client shows a record's text once); notes are the connection's last
// lines per record.
func numberNotes(notes []rulesNote, lines []string, msg func(int, string) ClientMessage, msgs []ClientMessage) ([]rulesNote, []ClientMessage) {
	if len(notes) < len(lines) {
		notes = append(notes, make([]rulesNote, len(lines)-len(notes))...)
	}
	for i, text := range lines {
		msgs = append(msgs, msg(i, notes[i].number(text)))
	}
	return notes, msgs
}

// rulesNote is the last rules line a connection got under one record: its text, and how often in a row (forgotten
// with the connection, forgetMapNotes).
type rulesNote struct {
	text    string
	repeats int
}

// number is text as the record's next line: numbered when the record last held the same text, which n then remembers.
func (n *rulesNote) number(text string) string {
	if n.text != text {
		*n = rulesNote{text: text}
		return text
	}
	n.repeats++
	return fmt.Sprintf("%s (%d)", text, n.repeats+1)
}

// RulesNoteMessage is line i (from 0) of a match's rules: a broadcast (TAG 2) with id RulesNoteID+i, shown as a
// "System" chat line in the match.
func RulesNoteMessage(i int, text string) ClientMessage {
	return SystemMessage(SystemTagBroadcast, []MsgAttr{
		{BroadcastAttrID, fmt.Sprint(RulesNoteID + i)},
		{BroadcastAttrFlags, fmt.Sprint(BroadcastChatLine)},
		{BroadcastAttrSeconds, fmt.Sprint(rulesNoteSeconds)},
		{BroadcastAttrText, text},
	})
}
