package blaze

import (
	"fmt"
	"strings"
	"sync"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/rating"
	"dawngate/server/internal/rules"
	"dawngate/server/internal/store"
)

// Mods in Blaze (MOD4: mods in dgserver). A custom game has at most one mod, fixed at its
// creation: the creator's pick over the UI channel (modcreate.go), or dgserver --test-mod's on every custom and
// practice game (a test aid). The server decides; a client's word counts only for what it holds.
//
//   - At the create (createMod): the mod must be offered (Server.Mods; a creator's pick only a custom one), be built
//     in the host copy (a version; MOD4FIX), allow the game's map (mods.PlayableMod.Allows), and the creator's client
//     must hold it (holdsMod). Otherwise the game is created without it; the creator gets a System line saying why in
//     plain words, and lobby.state's modNote says it too (as a map the creator's copy may lack falls back to
//     SM_Map_v5, mapguard.go).
//   - What a client holds (holdsMod), failing closed (MOD4FIX): a mod without a host copy version is held by nobody. A
//     client that named its mods (mods.ModVersions.ClientMods: MOD6's session hello) holds the mod at the host copy's
//     version (mods.CheckClient) and, when the mod needs it, has rankgate by its hello's word. A client that named
//     nothing holds no mod, whatever its Start-Client's release (unlike the map guard's canLoad: a release says nothing
//     about the mods its player switched on, or the rankgate patch); only a direct client whose address --trust-maps
//     names (a developer lane) passes, rankgate included, logged once per game (logModTrust).
//   - A joiner (modJoinRefused): JOIN, SPECTATE, an invite's or a join code's YES, a reconnect into a game with a mod
//     (a custom game's in joinCustomGame, any other's in reconnect.go's joinGame) is refused as the map guard refuses
//     one without the map (ErrMapFilesMissing and a System line naming the mod and what to do; the launcher's short
//     variant for a Start-Client whose player chose the content in its launcher).
//   - The match host: createGame's mod (gameModFor) goes only to a host whose hello names gmshost.FeatureMods (the
//     manager strips it otherwise, gmshost/mods.go; a mod with an economy block needs gmshost.FeatureModEconomy too,
//     one whose economy.xp states minions or workers gmshost.FeatureModXPKinds, one with items gmshost.FeatureModItems,
//     one that sells permanent stats gmshost.FeatureModPermanent:
//     gmshost.MissingModFeature), and a custom game's START, a practice group's too, is refused on a host without it, or
//     without gmshost.FeatureRankGate when the mod needs rankgate (modHostFinding, a lobby finding; startRulesLocked).
//   - What players see (each from one function): the browser's prefix "[<title>] " (modPrefix), lobby.state's mod
//     (lobbyMod) and modNote, the System lines at the match's start (modNoteLines, from modc.DescribeMod), the match
//     history's mod column (modRecordLocked, schema 17), the website's match JSON (dgserver) and the Discord result's
//     title (resultMessage).
//   - The rating (R7): a game with a mod changes no Standard, Draft or Custom rating (rating.Judge: rating.ReasonMod)
//     and no Leaderboard's wins (ranked); since MODRATE it rates in its mod's own board ("mod:<id>", modboards.go).

// offeredMod is the offered mod id (nil: none).
func (s *Server) offeredMod(id string) *mods.PlayableMod {
	for _, pm := range s.Mods {
		if pm.ID == id {
			return pm
		}
	}
	return nil
}

// customMods are the mods a custom game's creator may pick (--custom-mods).
func (s *Server) customMods() []*mods.PlayableMod {
	var out []*mods.PlayableMod
	for _, pm := range s.Mods {
		if pm.Custom {
			out = append(out, pm)
		}
	}
	return out
}

// clientModsOf is what c's client said about its mods (ModVersions; nothing without a source).
func (s *Server) clientModsOf(c *Conn) mods.ClientMods {
	if s.ModVersions == nil || c == nil {
		return mods.ClientMods{}
	}
	return s.ModVersions.ClientMods(mods.ClientRef{Tunnel: c.TunnelAddr(), Addr: c.Addr()})
}

// modCheck is the mod check's answer for one client: ok, else the reason (mods.Reason*), why for the log and tell for
// the player ("your game ..."), fix what to do instead of modFixText's; chosen: its Start-Client's player chose the
// content in the launcher; trusted: a direct client let in by --trust-maps without a list (logged once per game,
// logModTrust).
type modCheck struct {
	ok              bool
	reason          string
	why, tell, fix  string
	chosen, trusted bool
}

// holdsMod reports whether c's client may play pm (the rules in this file's head). It fails closed (MOD4FIX): a mod
// the host copy has no build of is held by nobody; a client's word counts only from its hello (ClientMods), and
// without one only a direct client whose address --trust-maps names passes, rankgate included. A tunnel client's
// release proves nothing about its mods.
func (s *Server) holdsMod(c *Conn, pm *mods.PlayableMod) modCheck {
	if pm.Version == "" {
		return modCheck{reason: mods.ReasonUnbuilt, why: "the host copy (--gms-dir) has no build of it",
			tell: "this server hasn't built it"}
	}
	if v, decided := mods.CheckClient(pm, s.clientModsOf(c)); decided {
		mc := modCheck{ok: v.OK, reason: v.Reason, why: v.Why, chosen: contentChosen(c)}
		switch v.Reason {
		case mods.ReasonMissing, mods.ReasonVersion:
			mc.tell = "your game doesn't have it at this server's version"
		case mods.ReasonRankGate:
			mc.tell = "your game lacks an update it needs"
		}
		return mc
	}
	if t := c.TunnelAddr(); t != nil {
		return modCheck{reason: mods.ReasonUnchecked, why: "its Start-Client's hello names no mods", tell: modNoListTell,
			fix: modNoListFix, chosen: contentChosen(c)}
	}
	a := c.Addr()
	if s.MapTrust.trusts(a) {
		return modCheck{ok: true, trusted: true, why: fmt.Sprintf("a client without the tunnel from %s, trusted by --trust-maps", a)}
	}
	from := ""
	if a.IsValid() {
		from = " from " + a.String()
	}
	return modCheck{reason: mods.ReasonUnchecked,
		why: fmt.Sprintf("a client without the tunnel%s, which --trust-maps (%s) doesn't name, so the server can't tell "+
			"whether its game has the mod %s", from, s.MapTrust, pm.ID),
		tell: "you are connected without the tunnel, so the server can't check your game"}
}

// The tunnel client without a mod list's words (holdsMod): its tell and what to do. True for both causes the server
// can't tell apart (MOD6FIX): a Start-Client of a release before mod delivery, and a front that had no game copy at
// hand when it said hello (the map editor's Test sets the copy up again meanwhile); neither tells the player to update.
const (
	modNoListTell = "your game didn't report its mods for this session"
	modNoListFix  = "Start the game again with this server's Start-Client.exe."
)

// modFixText is what a player whose client can't play the mod does (after its tell).
func modFixText(mc modCheck) string {
	switch {
	case mc.fix != "":
		return mc.fix
	case mc.reason == mods.ReasonRankGate:
		return "Start the game again with this server's Start-Client.exe, which adds it."
	case mc.reason == mods.ReasonUnchecked:
		return "Start the game with this server's Start-Client.exe."
	case mc.chosen:
		return "Close the game, switch the mod on in the launcher and press Play."
	}
	return "Switch the mod on in the launcher and restart the game."
}

// modFallbackText is the creator's System line (and lobby.state's modNote) for a game created without the mod it
// asked for, the reason in plain words per case (title: the mod's title, or its id when it isn't offered).
func (s *Server) modFallbackText(title, reason, level string, mc modCheck) string {
	head := fmt.Sprintf("Your game is created without the mod %s: ", title)
	switch reason {
	case mods.ReasonNotOffered:
		return head + "this server doesn't offer it."
	case mods.ReasonMap:
		return head + fmt.Sprintf("it isn't playable on %s.", LevelDisplay(level))
	case mods.ReasonUnbuilt:
		return head + "this server hasn't built it."
	}
	return head + mc.tell + ". " + modFixText(mc)
}

// modRefusedText is a refused joiner's System line (what: the game's quoted name or "this game"): the mod and what to
// do; for a Start-Client whose player chose the content in its launcher the short forms that fit the notification's
// box (mapguard_launcher.go's rule).
func modRefusedText(pm *mods.PlayableMod, what string, mc modCheck) string {
	if mc.reason == mods.ReasonUnbuilt { // a game never gets such a mod (createMod); said plainly all the same
		return fmt.Sprintf("You can't join %s: it plays with the mod %s, which this server hasn't built.", what, pm.Title)
	}
	if mc.chosen && (mc.reason == mods.ReasonMissing || mc.reason == mods.ReasonVersion) {
		const fix = "Close the game, switch the mod on in the launcher and press Play."
		return fitNotice(
			fmt.Sprintf("You can't join %s: your game lacks its mod %s. %s", what, pm.Title, fix),
			fmt.Sprintf("You can't join this game: your game lacks its mod %s. %s", pm.Title, fix),
			"You can't join this game: your game lacks its mod. "+fix)
	}
	return fmt.Sprintf("You can't join %s: it plays with the mod %s, and %s. %s", what, pm.Title, mc.tell, modFixText(mc))
}

// createMod is the mod check of game gid that a player creates on level with the mod id (the creator's pick or
// --test-mod; "" = none): the mod when it may be played there, else nil and the reason's text, which the creator is
// told as a System line (MapNoteID) and lobby.state's modNote keeps. Logged either way.
func (s *Server) createMod(r *Request, gid int64, id, from, level string) (*mods.PlayableMod, string) {
	pm, text := s.checkCreateMod(r, gid, id, from, level)
	if text != "" {
		conn := r.Conn
		r.After(func() { s.tellMap(conn, text) })
	}
	return pm, text
}

// checkCreateMod is createMod without the creator's line: the caller sends text (startCustomGame for a mod's own map,
// whose line also names the map the game gets after the creator's map check: MODMAPS).
func (s *Server) checkCreateMod(r *Request, gid int64, id, from, level string) (*mods.PlayableMod, string) {
	if id == "" {
		return nil, ""
	}
	me := personaOf(r.Conn)
	pm := s.offeredMod(id)
	var text, why string
	switch {
	case pm == nil || (from == modFromPick && !pm.Custom):
		why = "this server doesn't offer it to custom games (--mods, --custom-mods)"
		text = s.modFallbackText(id, mods.ReasonNotOffered, level, modCheck{})
	case pm.Version == "": // MOD4FIX: no build in the host copy, so nothing could play it
		why = "the host copy (--gms-dir) has no build of it"
		text = s.modFallbackText(pm.Title, mods.ReasonUnbuilt, level, modCheck{})
	default:
		if _, ok := pm.Allows(level); !ok {
			why = fmt.Sprintf("it isn't playable on %s (its maps here: %s)", level, strings.Join(pm.MapNames(), ", "))
			text = s.modFallbackText(pm.Title, mods.ReasonMap, level, modCheck{})
			break
		}
		mc := s.holdsMod(r.Conn, pm)
		if mc.ok {
			s.logModTrust(gid, me, r.Conn, pm, mc)
			s.Log.Logf("blaze", "   game %d: the mod %s (%q, %s) on %s: its creator %d may play it (mod check: %s)", gid,
				pm.ID, pm.Title, from, level, me, mc.why)
			return pm, ""
		}
		why = "its creator's client can't play it: " + mc.why
		text = s.modFallbackText(pm.Title, mc.reason, level, mc)
	}
	s.Log.Logf("blaze", "   game %d: created without the mod %s (%s): %s (mod check)", gid, id, from, why)
	return nil, text
}

// Where a game's mod came from (createMod's from, for the log).
const (
	modFromPick = "the creator's pick"
	modFromTest = "--test-mod"
)

// modJoinRefused is the mod check of a join into game gid (its name): false when the player may join (logged), else
// true after the error reply (ErrMapFilesMissing) and the System line.
func (s *Server) modJoinRefused(r *Request, hg *hostedGame, gid int64, name string) bool {
	hg.mu.Lock()
	pm := hg.mod
	hg.mu.Unlock()
	if pm == nil {
		return false
	}
	me := personaOf(r.Conn)
	mc := s.holdsMod(r.Conn, pm)
	if mc.ok {
		s.logModTrust(gid, me, r.Conn, pm, mc)
		s.Log.Logf("blaze", "   joinGame: game %d plays with the mod %s: player %d may join (mod check: %s)", gid, pm.ID,
			me, mc.why)
		return false
	}
	s.Log.Logf("blaze", "   joinGame: game %d: player %d refused: the game plays with the mod %s and %s (mod check); "+
		"error reply %#04x", gid, me, pm.ID, mc.why, ErrMapFilesMissing)
	what := "this game"
	if name != "" {
		what = fmt.Sprintf("%q", name)
	}
	text, conn := modRefusedText(pm, what, mc), r.Conn
	r.After(func() { s.tellMap(conn, text) })
	r.Fail(ErrMapFilesMissing)
	return true
}

// modTrustLog is the set of (game, persona) whose --trust-maps line was logged (logModTrust); emptied when it reaches
// modTrustLogMax keys [our choice: only developer lanes are trusted, so a repeated line is the worst case].
type modTrustLog struct {
	mu   sync.Mutex
	seen map[string]bool
}

const modTrustLogMax = 4096

// logModTrust logs, once per game and persona, that the client of persona me was let in by --trust-maps without a
// list (mc.trusted): its game is trusted to hold pm.
func (s *Server) logModTrust(gid, me int64, c *Conn, pm *mods.PlayableMod, mc modCheck) {
	if !mc.trusted {
		return
	}
	key := fmt.Sprintf("%d|%d", gid, me)
	l := &s.modTrust
	l.mu.Lock()
	first := !l.seen[key]
	if first {
		if l.seen == nil || len(l.seen) >= modTrustLogMax {
			l.seen = map[string]bool{}
		}
		l.seen[key] = true
	}
	l.mu.Unlock()
	if first {
		s.Log.Logf("blaze", "   game %d: mod %s: %d at %s is trusted to hold it (--trust-maps)", gid, pm.ID, me, c.Addr())
	}
}

// playedRules are the rules a game on level plays (with pm: the mod's merged over the map's) and the lobby setup they
// suggest.
func playedRules(level string, pm *mods.PlayableMod) (MapRules, string) {
	if pm != nil {
		if r, ok := pm.Allows(level); ok {
			return MapRules{Kills: r.Kills, Minutes: r.Minutes, StartLevel: r.StartLevel, Bindings: r.Bindings,
				Tuned: r.Tuned, Summary: r.Summary, Short: r.Short}, r.LobbyPreset
		}
	}
	l, _ := FindLevel(level)
	return l.MapRules, l.LobbyPreset
}

// gameModFor is createGame's mod for a game with pm on level: modc's host block with the host copy's version, and the
// variant Level the host loads ("" when its build has none for the map). nil without a mod, and for a mod the host copy
// has no build of (createMod never gives a game one; gmshost refuses such a field too).
func gameModFor(pm *mods.PlayableMod, level string) *gmshost.GameMod {
	if pm == nil || pm.Host == nil || pm.Version == "" {
		return nil
	}
	gm := &gmshost.GameMod{HostMod: *pm.Host, Level: pm.VariantLevel(level)}
	gm.Version = pm.Version
	return gm
}

// modPrefix is the browser's prefix of a game with pm, after the map's: "[<title>] "; none without a mod.
func modPrefix(pm *mods.PlayableMod) string {
	if pm == nil {
		return ""
	}
	return "[" + pm.Title + "] "
}

// LobbyMod is lobby.state's mod (MOD4): the game's mod for the rules panel (MOD7 draws it): its id, its title and
// modc.DescribeMod's lines.
type LobbyMod struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Lines []string `json:"lines"`
}

// lobbyMod is lobby.state's mod for pm (nil without a mod).
func lobbyMod(pm *mods.PlayableMod) *LobbyMod {
	if pm == nil {
		return nil
	}
	lines := pm.Lines
	if lines == nil {
		lines = []string{}
	}
	return &LobbyMod{ID: pm.ID, Title: pm.Title, Lines: lines}
}

// ModNoteID is the first broadcast record id of a match's mod lines (modNoteLines; RulesNoteID's lines take 102-105,
// the pause's 110-117); each line takes the next, up to ModNoteMaxLines.
const ModNoteID = 120

// ModNoteMaxLines is the most System lines a mod takes (the broadcast record ids kept for them from ModNoteID; since
// MODTEXT a mod sends one).
const ModNoteMaxLines = 12

// modNoteLinesOf are a match's System lines of its mod, sent after its rules' (announceRules), one record each: since
// MODTEXT (the user's word: "it only says something like: Mod: <title>") only the one line "Mod: <title>"; the mod's
// description and modc.DescribeMod's lines stay in the lobby. The line marks a game that doesn't rate (MODRATE, MODFIX:
// the same rule as the rating): " (Unrated)" for a PvP or custom game that doesn't rate in its mod's board (ranked: the
// admin's Unrated, a victory of its own, teams of unlike humans; rates: modBoardRatesLocked(true)); nothing for a game
// that rates, nor for one that never rates. A match host that can't play the mod (played false) gets one line saying the
// mod isn't played. None without a mod.
func modNoteLinesOf(pm *mods.PlayableMod, played, ranked, rates bool) []string {
	if pm == nil {
		return nil
	}
	if !played {
		return []string{"Mod: " + pm.Title + " isn't played: this game's match host is an older build that can't play it."}
	}
	head := "Mod: " + pm.Title
	if ranked && !rates {
		head += " (Unrated)"
	}
	return []string{head}
}

// modBoardRatesLocked reports whether the game rates in its mod's board (MODRATE; hg.mu held), decided by the rating's
// own rule on the record the history will hold (MODFIX: matchLocked with a winner, so the words and the rating can't
// disagree): before the match (the lobby's "Rated: <title>") rating.Eligible, whose teams aren't known yet, as the
// Standard board's Rated says nothing of them; once it started (the System line) rating.Judge, with the humans at its
// start.
func (hg *hostedGame) modBoardRatesLocked(started bool) bool {
	if hg.mod == nil {
		return false
	}
	m, _ := hg.matchLocked(gmshost.FinishGame{WinnerTeam: 1}, hg.s.Now())
	v := rating.Eligible(m)
	if started {
		v = rating.Judge(m)
	}
	return v.Rated && v.Reason == rating.ReasonMod
}

// modBoardLocked is the board of the game's mod ("mod:<id>"; "" without a mod; hg.mu held).
func (hg *hostedGame) modBoardLocked() string {
	if hg.mod == nil {
		return ""
	}
	return store.ModBoard(hg.mod.ID)
}

// ModNoteMessage is line i (from 0) of a match's mod: a broadcast with id ModNoteID+i, shown as a "System" chat line
// in the match (as RulesNoteMessage).
func ModNoteMessage(i int, text string) ClientMessage {
	return SystemMessage(SystemTagBroadcast, []MsgAttr{
		{BroadcastAttrID, fmt.Sprint(ModNoteID + i)},
		{BroadcastAttrFlags, fmt.Sprint(BroadcastChatLine)},
		{BroadcastAttrSeconds, fmt.Sprint(rulesNoteSeconds)},
		{BroadcastAttrText, text},
	})
}

// modHostFinding is the lobby's finding for a custom game with a mod whose match host can't play it (hg.mu held; ""
// = none): known once its hello is in (gameReady sets modHost, modRankGate).
func (hg *hostedGame) modHostFindingLocked() string {
	if hg.mod == nil || hg.match == nil {
		return ""
	}
	switch {
	case !hg.modHost:
		return fmt.Sprintf("This game's match host is an older build that can't play the mod %s.", hg.mod.Title)
	case hg.mod.NeedsRankGate && !hg.modRankGate:
		return fmt.Sprintf("This game's match host lacks the update the mod %s needs.", hg.mod.Title)
	}
	return ""
}

// modFindings are rulesFindingsLocked's part for the mod (hg.mu held).
func (hg *hostedGame) modFindingsLocked() []rules.Finding {
	if why := hg.modHostFindingLocked(); why != "" {
		return []rules.Finding{{Category: rules.FindingHost, Message: why}}
	}
	return nil
}

// modRecordLocked is the match history's mod column (store.ModRecord's JSON; "" without a mod; hg.mu held).
func (hg *hostedGame) modRecordLocked() string {
	if hg.mod == nil {
		return ""
	}
	return store.ModRecord{ID: hg.mod.ID, Title: hg.mod.Title, Version: hg.mod.Version}.Record()
}
