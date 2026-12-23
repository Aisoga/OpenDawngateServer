package blaze

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// GameManager with match hosts (roadmap C1, ADR-2 decision 7; dgserver --gms-dir). Without
// Server.Hosts nothing here runs and resetDedicatedServer behaves as in B8.
//
//	resetDedicatedServer -> JoinGameResponse at once, the host is spawned (gmshost) -> hello ->
//	createGame -> gameReady -> NotifyGameSetup with the host's GMS port in HNET -> ... -> playerFinish
//	(kept) -> finishGame (B7c: stats, XP, rewards, FTUE flag stored; playerRewards to the host; the wins
//	pushed; NotifyGameStateChange POST_GAME) -> the host exits -> NotifyPlayerRemoved GAME_ENDED for
//	whoever is still in the game.
//
// D8c, a game with a karma vote (matchmade): finishGame stores all but the rewards -> after the post-game's
// vote the host's playerKarma per player -> that player's rewards decided with the karma, stored, and
// playerRewards (with karma) to the host -> ... -> the host exits (a player without playerKarma gets the
// rewards without karma now).
//
// What ends the game for the client, from the client's code (docs/HOST_CONTROL.md *Ending the game
// on the Blaze side*; read statically in C1a, confirmed live in C1b: c1b_run1-c1b_run10):
//   - NotifyGameStateChange reaches cBlazeGameManager's listener: onPreGame and onGameStarted only log;
//     onGameEnded (POST_GAME; 0x00AC2E40) logs and clears the persisted reconnect game id
//     (BGOps::setGameID ''). No game state change in the client.
//   - NotifyPlayerRemoved for the local player reaches cBlazeGameManager::onPlayerRemoved (0x00AC4CB0):
//     it drops the current game and, for every reason except the connection and leave/kick ones, the
//     persisted game id, then posts event 0x0886DA16 with the reason mapped by 0x00AC0CA0 (GAME_DESTROYED
//     and GAME_ENDED -> 1). HandleGameClientMessage (0x0066FE00) then switches the client to the
//     game state the leave asked for, kGameStateLobby (2, the main menu) by default. It also tears
//     the game network down (destroyNetworkMesh), which is why the leaver gets one too (leaveHostedGame).
//
// The order guarantee: NotifyGameSetup is pushed only after resetDedicatedServer's reply is out
// (Request.After), even if the host is ready first.
//
// Where the host runs (H2): on this machine, or on a host machine whose agent registered with the
// manager (gmshost.Match.Site). HNET names the host machine: the agent's public address
// (Match.GMSHost) with the host's port, or for a host on this machine the server's own public host
// (--public-host) as before (hostAddr).

// GameManager notifications and enum values used here (docs/data/blaze_components.txt; name tables
// in .rdata as in gamemanager.go).
const (
	NotifyPlayerRemovedID      = 0x28
	NotifyGameStateChangeID    = 0x64
	GameStateInGame            = 0x83 // GameState IN_GAME
	GameStatePostGame          = 4    // GameState POST_GAME
	RemovedBlazeServerConnLost = 2    // PlayerRemovedReason BLAZESERVER_CONN_LOST
	RemovedGameDestroyed       = 4    // PlayerRemovedReason GAME_DESTROYED
	RemovedGameEnded           = 5    // PlayerRemovedReason GAME_ENDED
	// ErrNoHostCapacity is the code half of GAMEMANAGER_ERR_DYNAMIC_GAME_CREATION_FAILED_NO_CAPACITY
	// (0x01320004): the error reply when no host can be started (port pool exhausted, launch failed, no
	// machine). C1b: GameEntryManager_HandleNetworkGameJoinResult (0x0068EFC0) shows a dialog for a
	// failed create only with this error (Locale table 0x22307350 "Labs Dialogs", string 0x0F3C9B69 "Game
	// creation failed - no servers available"); C1a's GAMEMANAGER_ERR_NO_DEDICATED_SERVER_FOUND
	// (0x012D0004) left the player without a word (c1b_run6: logged, no message, still in the lobby).
	ErrNoHostCapacity = 0x0132
)

// HostedLevel is the level hosted games load by default (SM_Map_v5, the only map of build 854's practice
// game; D2b's GamePrepareForStart level 0x946D41FE); Server.Level (dgserver --level) replaces it (level.go).
const HostedLevel = "SM_Map_v5"

// PlayerRemovedReason names (name table 0x012E7668), as removePlayer passes them to the host.
var playerRemovedReasons = map[int64]string{0: "PLAYER_JOIN_TIMEOUT", 1: "PLAYER_CONN_LOST",
	2: "BLAZESERVER_CONN_LOST", 3: "MIGRATION_FAILED", 4: "GAME_DESTROYED", 5: "GAME_ENDED", 6: "PLAYER_LEFT",
	7: "GROUP_LEFT", 8: "PLAYER_KICKED"}

func removedReasonName(r int64) string {
	if n, ok := playerRemovedReasons[r]; ok {
		return n
	}
	return fmt.Sprintf("REASON_%d", r)
}

// hostAddr is a match's GMS address for HNET: port on the host machine's public address, which is an
// agent's (H2) or, for a host on this machine (GMSHost ""), the server's own as in base.
func hostAddr(base Addr, mt *gmshost.Match, port int) Addr {
	if a, ok := ParseAddr(mt.GMSHost, port); ok {
		return a
	}
	base.Port = int64(port)
	return base
}

// GameStateChangeNotification is GameManager::NotifyGameStateChange (0x64; class
// Blaze::GameManager::NotifyGameStateChange, table 0x014619F8: GID uint64, GSTA enum GameState).
func GameStateChangeNotification(gameID, state int64) []byte {
	return tdf.NewWriter().Int("GID", gameID).Int("GSTA", state).Bytes()
}

// PlayerRemovedNotification is GameManager::NotifyPlayerRemoved (0x28; class
// Blaze::GameManager::NotifyPlayerRemoved, table 0x01461328: CNTX uint16 (PlayerRemovedTitleContext;
// onPlayerRemoved maps 1 to its own reason 6), GID uint64, PID int64, REAS enum PlayerRemovedReason).
func PlayerRemovedNotification(gameID, playerID, reason int64) []byte {
	return tdf.NewWriter().Int("CNTX", 0).Int("GID", gameID).Int("PID", playerID).Int("REAS", reason).Bytes()
}

// hostedGames are the games with a running match host, by game id.
type hostedGames struct {
	mu   sync.Mutex
	byID map[int64]*hostedGame
}

func (h *hostedGames) add(g *hostedGame) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.byID == nil {
		h.byID = map[int64]*hostedGame{}
	}
	h.byID[g.game.ID] = g
}

func (h *hostedGames) remove(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.byID, id)
}

func (h *hostedGames) get(id int64) *hostedGame {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byID[id]
}

// hostedGame is one game and its match host, seen from the Blaze side.
type hostedGame struct {
	s       *Server
	game    Game
	mode    string
	started time.Time
	replied chan struct{} // closed once the request that made the game has its reply out
	// setup builds one player's NotifyGameSetup (practice: B8's; matchmade: every player and the
	// matchmaking setup context, matchmaking.go).
	setup func(g Game, hp *hostedPlayer) []byte

	// tilesMode is the game type whose ratings the players' cached tile ratings are (MMR2, sendLobbyState; "" =
	// none read yet)
	tilesMode string
	// lobbySend makes a lobby.state's snapshot and its sends one step (sendLobbyState), so everyone hears the
	// states in the order they were taken; without it a slower send (the ratings' read) could deliver an older
	// state after a newer one, and a lobby would show it until the next change.
	lobbySend sync.Mutex

	mu       sync.Mutex
	match    *gmshost.Match
	players  []*hostedPlayer
	state    int64     // the GSTA the clients know
	inGameAt time.Time // when state first became IN_GAME (zero before)
	ended    bool
	finishes map[int64]gmshost.PlayerFinish // the host's playerFinish per user (B7c), used at finishGame
	held     map[int64]*heldRewards         // D8c: the rewards that wait for the karma vote, by user

	// PROFILE3: the server sent abortGame because the players left (no players left, or only spectators: leave),
	// so the host's end counts the game as a loss for each of them (leftgames.go); endedByAdmin: the admin page ended
	// it first (EndHostedMatch), which counts for nobody
	abandoned, endedByAdmin bool

	// B15: a custom game's lobby (customgames.go); nil for practice and matchmade games. hg.game.Attrs is then the
	// game's attribute map as it is now (setGameAttributes changes it), sorted the way the client looks keys up.
	custom *customLobby

	// fillTeams is createGame's fillTeams (B10d; 0 = the host's auto rule): the Discord result counts the bots by it
	fillTeams int

	// the skin guard (skinguard.go): the custom skins (lower-cased names) in the lists the game's start went out with,
	// skinsFinal once they did (createGame's, a custom game's startGame); skinLogged the guard's lines logged for it;
	// skinTable (SKINFALL) the skins whose pairs createGame's fallback table carries (nil: none)
	skinsInUse map[string]bool
	skinsFinal bool
	skinLogged map[string]bool
	skinTable  map[string]bool
	// want is the region the game was wanted in (PREF1; "" none), set before createGame's lists: the skin guard asks
	// which host machines it may run on (gmshost.Manager.MachinesFor)
	want string

	// M18: the host's seatStats by seat and its matchTimeline, kept until finishGame for the match history (matchhistory.go)
	seatStats map[int]gmshost.SeatStats
	timeline  *gmshost.MatchTimeline

	// MAPRULES5 (maprules.go): the map's own rules (its level's), and whether the match host takes their host parts
	// (its hello names gmshost.FeatureMapRules; set at gameReady); WINBIND-B: and the Binding race
	// (gmshost.FeatureMapRules2)
	mapRules MapRules
	mapHost  bool
	mapHost2 bool
	// MOD4 (modguard.go): the game's mod (nil: classic), fixed at its creation, and whether its match host plays it (its
	// hello names every feature the mod needs, gmshost.MissingModFeature) and has rankgate (gmshost.FeatureRankGate); set
	// at gameReady
	mod         *mods.PlayableMod
	modHost     bool
	modRankGate bool
	// the match's System line with its rules (RULES1, lobbyrules.go announceRules): its timer runs, it went out
	noteDue, noteSent bool

	// ECON4 (income.go): what each player (by persona) earned in the game, set by persist for the match history's seats
	// (with the income on; a held reward's is set later, SetSeatEarned), and the id the history stored the match as
	earned    map[int64]store.SeatEarned
	historyID int64

	// M47 (newplayers.go): the start's new players and who agreed, for the match history; newKept: a queued game's start
	// kept them
	newAtStart store.NewPlayers
	newKept    bool
}

// heldRewards is one player's finished game whose rewards wait for the host's playerKarma (D8c).
type heldRewards struct {
	hp          *hostedPlayer
	game        progress.Game
	hostRewards *gmshost.Rewards // the host's own proposal (playerFinish.rewards), if any
}

type hostedPlayer struct {
	p       Player
	userID  int64 // the account (store) id
	conn    *Conn
	joined  bool  // the host reported addPlayer
	removed bool  // left on the Blaze side, or removed by us
	party   int64 // D8b: the PvP party (playgroup id) the player queued with, 0 when solo (createGame's roster)
	// B15, a custom game's player: its player attributes (PATT: the join's ATTR, then setPlayerAttributes), its Blaze
	// slot (SID, in join order), and the setup context its NotifyGameSetup carries (create for the creator, join for
	// the others). Every hosted game's player (TEAMCHAT): whether its join completed (NotifyPlayerJoinCompleted went
	// out after its mesh connection; reset by a rejoin).
	attrs     []tdf.Pair
	slot      int64
	completed bool
	setupCtx  int64

	// M18: the gameplay index the host's addPlayer reported (indexed false before), the player's seat in the history
	index   int
	indexed bool
	// RATING1: the player was in the game (not removed) when it went IN_GAME; a custom game's player who left its lobby
	// before then has no seat in the match (matchLocked), so it isn't one of the humans the rating's rule counts
	atStart bool
	// PROFILE3: when the player left the game on the Blaze side (leave; zero = never, or back since)
	leftAt time.Time
	// the rating lobby.state shows for this player (0: none), read from the store once per game type of the lobby
	// (ready.go, hostedGame.tilesMode): it can't change during a lobby, and a rejoin is a new hostedPlayer
	rating     int64
	ratingRead bool
	// M47: the account is new (newplayers.go), read from the store once like the rating
	isNew, newRead bool
}

// startHostedGame is resetDedicatedServer with a match host: reply now, announce the game once the
// host is ready. The roster is the creator alone (practice, B8): gameplay index 0, team TIDX + 1.
func (s *Server) startHostedGame(r *Request, g Game, p Player) []byte {
	hp := &hostedPlayer{p: p, userID: r.Conn.Session.Account.UserID, conn: r.Conn}
	var mod *mods.PlayableMod
	if s.TestMod != nil { // MOD4: --test-mod's mod on every practice game too (modguard.go)
		mod, _ = s.createMod(r, g.ID, s.TestMod.ID, modFromTest, s.gameLevel(g))
	}
	hg, err := s.launchHostedGame(g, gmshost.ModePractice, 0, []*hostedPlayer{hp}, make(chan struct{}),
		func(g Game, hp *hostedPlayer) []byte { return GameSetupNotification(g, hp.p) }, nil, mod)
	if err != nil {
		r.Fail(ErrNoHostCapacity)
		return nil
	}
	r.After(func() { close(hg.replied) })
	return JoinGameReply(g.ID)
}

// launchHostedGame starts a match host for g with players as its roster (gameplay index = position,
// team = TIDX + 1). NotifyGameSetup (setup's) goes to every player once the host is ready and replied
// is closed. Each player's ended Blaze session (a closed connection, or since B12 a logout) takes the player
// out of the game (sessionEnded). fillTeams > 0 asks the host for bots up to that many seats a team (B10d,
// createGame's fillTeams; 0 = the host decides by the descriptors). B15: custom (non-nil for a custom game) is its
// lobby; the roster is then lobbyRoster's, and the setup is the lobby's (lobbySetup). On an error
// nothing is left behind (the caller answers with ErrNoHostCapacity).
func (s *Server) launchHostedGame(g Game, mode string, fillTeams int, players []*hostedPlayer, replied chan struct{},
	setup func(Game, *hostedPlayer) []byte, custom *customLobby, mod *mods.PlayableMod) (*hostedGame, error) {
	g.PersistedID = PersistedGameID(g.ID) // G3: the client saves it for a reconnect (reconnect.go)
	hg := &hostedGame{s: s, game: g, mode: mode, fillTeams: fillTeams, started: s.Now(), replied: replied, setup: setup,
		state: GameStatePreGame, players: players, custom: custom}
	if custom != nil {
		hg.setup = hg.lobbySetup
	}
	each := hg.setup // every player's NotifyGameSetup with the GMS address its client reaches (tunnel.go)
	hg.setup = func(g Game, hp *hostedPlayer) []byte { return each(hp.conn.ForClient(g), hp) }
	spec := gmshost.CreateGame{GameID: g.ID, Level: s.gameLevel(g), Mode: mode, Seed: g.Seed,
		Descriptors: int64(g.descriptors()), // D8-live: the game's GameFlags
		FillTeams:   fillTeams}              // B10d: a matchmade game's open seats
	if s.Halloween {
		spec.LevelFlags = gmshost.LevelFlagHalloween // the Halloween decoration (zz_Halloween.snap)
	}
	spec.Pause = s.pauseRules(mode) // PAUSE1: the pause's settings (pause.go); nil with --pause=off
	// MAPRULES5: the map's own victory and start level, every mode (maprules.go); MOD4: a mod's rules over them, and
	// the mod for the host (modguard.go; the manager gives it only to a host with the feature)
	hg.mapRules, _ = playedRules(spec.Level, mod)
	spec.MapRules = hg.mapRules.Wire()
	hg.mod, spec.Mod = mod, gameModFor(mod, spec.Level)
	ids := make([]int64, len(players))
	for i, hp := range players {
		spec.Roster = append(spec.Roster, gmshost.RosterEntry{User: hp.p.ID, Name: hp.p.Name, Index: i, Team: int(hp.p.Team) + 1,
			Party: hp.party}) // D8b: the party, for the karma vote's party votes
		ids[i] = hp.p.ID
	}
	if custom != nil {
		spec.Roster = lobbyRoster(players, g.Attrs) // B15: the lobby's slots (team blocks, spectators 10-14)
	}
	// PREF1: the region by the players' Preferred Regions (preferred.go): a custom game's was read at its create, a
	// practice game's is its player's, a PvP match's the vote of its humans
	want := ""
	if custom != nil {
		want = custom.want
	} else {
		want = s.wantedBy(fmt.Sprintf("game %d", g.ID), hostedVoters(players))
	}
	hg.want = want                         // the skin guard: where the game may run (skinguard.go hostLacks)
	s.shaperSelectSpec(hg, &spec, players) // D3-live step 4: with --shaper-select
	s.hosted.add(hg)
	mt, err := s.startHost(spec, hg.events(), want)
	if err != nil {
		s.hosted.remove(g.ID)
		s.Log.Logf("blaze", "   game %d %q: no match host (%v); error reply", g.ID, g.Name, err)
		return nil, err
	}
	hg.mu.Lock()
	hg.match = mt
	hg.mu.Unlock()
	who := fmt.Sprintf("player %d", ids[0])
	if len(ids) > 1 {
		who = fmt.Sprintf("players %v", ids)
	}
	if fillTeams > 0 {
		who += fmt.Sprintf(", bots fill each team to %d", fillTeams)
	}
	on := ""
	site, gmsHost, port, pid := mt.Placement() // the match's goroutine may move it already (gmshost's port retry)
	if site != gmshost.LocalSite {
		on = fmt.Sprintf(" on agent %s (GMS host %s)", site, gmsHost)
	}
	s.Log.Logf("blaze", "   game %d %q: match host %d starting%s (pid %d, GMS port %d), %s; NotifyGameSetup follows gameReady",
		g.ID, g.Name, mt.ID, on, pid, port, who)
	for _, hp := range players {
		conn, id := hp.conn, hp.p.ID
		conn.OnSessionEnd(func() { hg.sessionEnded(conn, id) })
	}
	return hg, nil
}

// sessionEnded takes a player whose Blaze session ended out of the game: its connection closed (the client
// quit or crashed) or, since B12, it logged out (Authentication::logout, which the client sends after its
// AFK kick; docs/BLAZE.md *Logout and the AFK kick (B12)*). The host gets removePlayer BLAZESERVER_CONN_LOST
// (abortGame once nobody is left), and the players still in a running game get NotifyPlayerRemoved with that
// reason, as Blaze tells every member about a removal (BlazeSDK's reason for a player whose Blaze session
// was lost or logged out [assumed from the name]; onPlayerRemoved 0x00AC4CB0 keeps the reconnect id for it).
// The leaver itself gets nothing: its session is gone, and at an AFK kick the client has already torn its
// game down (c1b_run11: onGameDestructing SYS_GAME_ENDING before the logout).
func (hg *hostedGame) sessionEnded(conn *Conn, playerID int64) {
	if !hg.leave(conn, playerID, RemovedBlazeServerConnLost) {
		return
	}
	hg.mu.Lock()
	ended := hg.ended
	hg.mu.Unlock()
	if !ended {
		payload := PlayerRemovedNotification(hg.game.ID, playerID, RemovedBlazeServerConnLost)
		hg.push(NotifyPlayerRemovedID, "NotifyPlayerRemoved", func(*hostedPlayer) []byte { return payload })
	}
	hg.lobbyLeft(playerID) // B15: a custom game's roster, its admin, the game browser
}

// leaveHostedGame handles removePlayer for a hosted game; false if gameID has no host.
//
// C1b: after the reply the leaving player (and whoever is still in the game) gets NotifyPlayerRemoved
// with the request's reason, as Blaze tells every game member about a removal. The client's
// onPlayerRemoved (0x00AC4CB0) handles its own PLAYER_LEFT (it keeps the reconnect id for that reason)
// and tears its game network down (cClientNetworkAdapter::destroyNetworkMesh: a clean RakNet disconnect
// from the GMS). Without it, the client that left a finished practice game by itself (ClientLeaveGame
// from kGameStateGameOver) kept its GMS connection until it timed out after the host had gone
// (c1b_run4: "ERROR: Game server connection lost" 19 s later in the main menu, LABS_LOST_SERVER_GMS).
// The notification goes out leaveNotifyDelay after the reply: sent together with it (c1b_run5), it reached
// the client in the frame in which its own ClientLeaveGame had already set the next game state, and the
// second state change asserted twice (StateMachine.cpp 271 and 222); a frame later onPlayerRemoved's state
// change finds the client in the lobby already, which is no change.
func (s *Server) leaveHostedGame(r *Request, gameID, playerID, reason int64) bool {
	hg := s.hosted.get(gameID)
	if hg == nil {
		return false
	}
	if hg.leave(r.Conn, playerID, reason) {
		conn := r.Conn
		payload := PlayerRemovedNotification(gameID, playerID, reason)
		r.After(func() {
			time.AfterFunc(leaveNotifyDelay, func() {
				conn.Push(s, ComponentGameManager, NotifyPlayerRemovedID, "NotifyPlayerRemoved", payload)
				hg.push(NotifyPlayerRemovedID, "NotifyPlayerRemoved", func(*hostedPlayer) []byte { return payload })
			})
			hg.removedLeft(playerID) // B15: a custom game's roster, its admin, the game browser; SEC6: the match chats
		})
	}
	return true
}

// leaveNotifyDelay is how long after the removePlayer reply the leaver's NotifyPlayerRemoved waits (see
// leaveHostedGame).
var leaveNotifyDelay = 500 * time.Millisecond

// leave takes a player out of the game on the Blaze side: the host gets removePlayer, and once no
// player is left, abortGame (a finished host is on its way out anyway). SPECLEAVE: so does a started custom game's
// last team player whose removal leaves only spectators (onlySpectatorsLeftLocked). False if the player wasn't
// in the game (or had left already).
func (hg *hostedGame) leave(conn *Conn, playerID, reason int64) bool {
	hg.mu.Lock()
	var hp *hostedPlayer
	left := 0
	for _, x := range hg.players {
		if x.p.ID == playerID && x.conn == conn && !x.removed {
			hp = x
			x.removed = true
			x.leftAt = hg.s.Now() // PROFILE3: a mass leave is told by these times (leftgames.go)
		}
		if !x.removed {
			left++
		}
	}
	spectatorsOnly := 0
	if hp != nil {
		spectatorsOnly = hg.onlySpectatorsLeftLocked(hp)
	}
	mt, ended, lobby := hg.match, hg.ended, hg.inLobbyLocked()
	hg.mu.Unlock()
	if hp == nil {
		return false
	}
	if lobby {
		hg.tellLobbyLeft(playerID)
	}
	if ended || mt == nil {
		return true
	}
	name := removedReasonName(reason)
	hg.s.Log.Logf("blaze", "   game %d: player %d left (%s); %d still in the game", hg.game.ID, playerID, name, left)
	mt.RemovePlayer(playerID, name)
	if left == 0 || spectatorsOnly > 0 {
		hg.mu.Lock()
		hg.abandoned = true // PROFILE3: the players left it; the host's end counts it (leftgames.go)
		hg.mu.Unlock()
	}
	switch {
	case left == 0:
		mt.Abort("no players left")
	case spectatorsOnly > 0:
		hg.abortSpectatorsOnly(mt, spectatorsOnly)
	}
	return true
}

// SpectatorsOnlyReason is the abortGame reason of a started custom game whose team players have all left (SPECLEAVE).
const SpectatorsOnlyReason = "no team players left (only spectators)"

// onlySpectatorsLeftLocked returns how many spectators remain when leaver's removal (already marked) left a started custom game with nobody
// but spectators (SPECLEAVE, the user's rule of 2026-11-10: spectators never keep a match open). Only a team player's
// removal counts: a game the --custom-autostart started with spectators alone (bots on both teams) had no team
// player to lose, and a spectator's leave changes nothing for the players. Before the start the lobby's rules stay
// (an all-spectator lobby is what --custom-autostart starts; its admin's leave ends it). Bots don't count, as at
// "no players left". 0: the game goes on (or ends by "no players left"). (hg.mu held)
func (hg *hostedGame) onlySpectatorsLeftLocked(leaver *hostedPlayer) int {
	if hg.custom == nil || !hg.custom.started || leaver.p.Team == SpectatorTeam {
		return 0
	}
	spectators := 0
	for _, x := range hg.players {
		if x.removed {
			continue
		}
		if x.p.Team != SpectatorTeam {
			return 0
		}
		spectators++
	}
	return spectators
}

// abortSpectatorsOnly ends a started custom game whose team players have all left (SPECLEAVE): abortGame, so the
// host's end tells the spectators GAME_DESTROYED as it tells the players of any aborted game (the client back at
// the main menu) and the game leaves the browser.
func (hg *hostedGame) abortSpectatorsOnly(mt *gmshost.Match, spectators int) {
	hg.s.Log.Logf("blaze", "   game %d: its last team player left, %d spectator(s) remain: the game ends (spectators don't "+
		"keep a match open)", hg.game.ID, spectators)
	mt.Abort(SpectatorsOnlyReason)
}

// push sends a notification to every player still in the game.
func (hg *hostedGame) push(id uint16, name string, payload func(hp *hostedPlayer) []byte) {
	hg.mu.Lock()
	var to []*hostedPlayer
	for _, hp := range hg.players {
		if !hp.removed {
			to = append(to, hp)
		}
	}
	hg.mu.Unlock()
	for _, hp := range to {
		hp.conn.Push(hg.s, ComponentGameManager, id, name, payload(hp))
	}
}

func (hg *hostedGame) setState(state int64) {
	hg.mu.Lock()
	changed := hg.state != state
	hg.state = state
	if state == GameStateInGame && hg.inGameAt.IsZero() {
		hg.inGameAt = hg.s.Now() // HOME1: the home page's match minutes count from here
		for _, hp := range hg.players {
			hp.atStart = !hp.removed // RATING1: who was in the game when it started
		}
	}
	hg.mu.Unlock()
	if changed {
		hg.push(NotifyGameStateChangeID, "NotifyGameStateChange", func(*hostedPlayer) []byte {
			return GameStateChangeNotification(hg.game.ID, state)
		})
		if hg.custom != nil {
			hg.s.browserChanged(hg) // B15: the game browser shows the state
		}
	}
}

func (hg *hostedGame) events() gmshost.Events {
	s, gid := hg.s, hg.game.ID
	return gmshost.Events{
		VerifyHello: s.verifyHello,
		HelloSkins:  s.helloSkins, // SKINFALL: the verdict's skins (skinguard.go)
		Ready: func(mt *gmshost.Match, port int) {
			<-hg.replied // NotifyGameSetup must not overtake the reply
			site, _, _, _ := mt.Placement()
			hg.mu.Lock()
			hg.game.GMS = hostAddr(hg.game.GMS, mt, port)
			hg.game.Site, hg.game.Match = site, mt.ID // REGION5: region_route.go
			// MAPRULES5: whether the host plays the map's victory and start level (its hello is in)
			hg.mapHost = mt.Supports(gmshost.FeatureMapRules)
			hg.mapHost2 = mt.Supports(gmshost.FeatureMapRules2) // WINBIND-B: the Binding race
			// MOD4: whether the host plays the game's mod, and has rankgate
			modLacks := ""
			if hg.mod != nil {
				modLacks = gmshost.MissingModFeature(hg.mod.Host, mt.Supports)
			}
			hg.modHost = mt.Supports(gmshost.FeatureMods) && modLacks == ""
			hg.modRankGate = mt.Supports(gmshost.FeatureRankGate)
			g, mr, mapHost, mapHost2 := hg.game, hg.mapRules, hg.mapHost, hg.mapHost2
			mod, modHost, modGate := hg.mod, hg.modHost, hg.modRankGate
			hg.mu.Unlock()
			if mod != nil {
				played := "plays it"
				switch {
				case !modHost:
					played = "lacks " + modLacks + ": it isn't played"
				case mod.NeedsRankGate && !modGate:
					played = "lacks " + gmshost.FeatureRankGate + ", which the mod needs"
				}
				s.Log.Logf("blaze", "   game %d: the mod %s (%q): the match host %s", gid, mod.ID, mod.Title, played)
			}
			if mr.HostPart() {
				played := "takes them"
				switch {
				case !mapHost:
					played = "lacks " + gmshost.FeatureMapRules + ": they aren't played"
				case mr.Bindings > 0 && !mapHost2:
					played = "lacks " + gmshost.FeatureMapRules2 + ": it plays them without the Binding race"
				}
				bind := ""
				if mr.Bindings > 0 {
					bind = fmt.Sprintf(", bindings %d", mr.Bindings)
				}
				s.Log.Logf("blaze", "   game %d: the map's rules (kills %d, minutes %d, start level %d%s): the match host %s",
					gid, mr.Kills, mr.Minutes, mr.StartLevel, bind, played)
			}
			after := "resetDedicatedServer"
			if hg.mode != gmshost.ModePractice {
				after = "the match formed"
			}
			s.Log.Logf("blaze", "   game %d: GMS %s (HNET) ready %.1f s after %s", gid, g.GMS,
				s.Now().Sub(hg.started).Seconds(), after)
			if hg.custom != nil {
				// B15: joinable from now on, set before the creator hears it so a join right after can't be
				// refused; the creator's NotifyGameSetup goes to the players of this moment only (a joiner has
				// its own), then the game browser lists the game
				hg.regionReady(mt) // M27: PSAS and lobby.state's notice from where it runs (regions.go)
				hg.mu.Lock()
				hg.rulesStartReadyLocked() // RULES6: a suggested start the host can't play goes back to Standard
				hg.custom.ready = true
				var to []*hostedPlayer
				for _, hp := range hg.players {
					if !hp.removed {
						to = append(to, hp)
					}
				}
				hg.mu.Unlock()
				for _, hp := range to {
					hp.conn.Push(s, ComponentGameManager, NotifyGameSetupID, "NotifyGameSetup", hg.setup(g, hp))
				}
				s.browserChanged(hg)
				return
			}
			hg.push(NotifyGameSetupID, "NotifyGameSetup", func(hp *hostedPlayer) []byte {
				return hg.setup(g, hp)
			})
		},
		PlayerAdded: func(mt *gmshost.Match, a gmshost.AddPlayer) {
			hg.mu.Lock()
			for _, hp := range hg.players {
				if hp.p.ID == a.User {
					hp.joined = true
					hp.index, hp.indexed = a.Index, true // M18: the seat in the match history
				}
			}
			hg.mu.Unlock()
			s.Log.Logf("blaze", "   game %d: player %d joined the GMS (index %d)", gid, a.User, a.Index)
		},
		PlayerGone: func(mt *gmshost.Match, d gmshost.DisconnectPlayer) {
			s.Log.Logf("blaze", "   game %d: player %d left the GMS (%s)", gid, d.User, d.Reason)
		},
		Update: func(mt *gmshost.Match, u gmshost.GMSUpdate) {
			switch u.Phase {
			case gmshost.PhaseInGame:
				hg.setState(GameStateInGame)
				hg.queuedNewPlayers()   // M47: a queued game's new players (newplayers.go), once
				hg.announceRulesLater() // RULES1: the players' System line with the rules (lobbyrules.go), once
			case gmshost.PhasePostGame:
				hg.setState(GameStatePostGame)
			}
		},
		PlayerFinish: func(mt *gmshost.Match, f gmshost.PlayerFinish) {
			s.Log.Logf("blaze", "   game %d: player %d result %v (stored at finishGame)", gid, f.User, f.Stats)
			hg.mu.Lock()
			if hg.finishes == nil {
				hg.finishes = map[int64]gmshost.PlayerFinish{}
			}
			hg.finishes[f.User] = f
			hg.mu.Unlock()
		},
		Finish: func(mt *gmshost.Match, f gmshost.FinishGame) {
			s.Log.Logf("blaze", "   game %d finished: winner team %d, %.1f s, %s", gid, f.WinnerTeam,
				float64(f.DurationMs)/1000, f.Reason)
			pushes := hg.persist(mt, f)
			m := hg.historyMatch(f)
			id := hg.storeMatch(m) // M18: the match history (matchhistory.go)
			hg.mu.Lock()
			hg.historyID = id // ECON4: a held reward's earnings go to this match's seat (recordEarned)
			hg.mu.Unlock()
			hg.rate(m)                  // RATING1: the skill rating of a rated game (rating.go), from the same seats
			hg.pushExtendedData(pushes) // the new wins and rating (RATING2: DMAP[0x00070035] for the lobby's BALANCE)
			hg.postResult(f, m, id)     // DISCORD2c: the result on Discord (results.go), store or not; HOME1's ring with the id
			hg.setState(GameStatePostGame)
		},
		// M18: the match's statistics, kept for the match history until finishGame (matchhistory.go)
		SeatStats: func(mt *gmshost.Match, ss gmshost.SeatStats) { hg.keepSeatStats(ss) },
		Timeline:  func(mt *gmshost.Match, tl gmshost.MatchTimeline) { hg.keepTimeline(tl) },
		Pause:     func(mt *gmshost.Match, e gmshost.PauseEvent) { hg.onPause(e) }, // PAUSE1 (pause.go)
		PlayerKarma: func(mt *gmshost.Match, k gmshost.PlayerKarma) {
			s.Log.Logf("blaze", "   game %d: player %d karma votes: party %d, team %d, enemy %d", gid, k.User, k.Party,
				k.Team, k.Enemy)
			hg.mu.Lock()
			h := hg.held[k.User]
			delete(hg.held, k.User)
			hg.mu.Unlock()
			if h == nil {
				s.Log.Logf("blaze", "   game %d: (no rewards of player %d wait for karma: playerKarma ignored)", gid, k.User)
				return
			}
			h.game.Karma = &progress.Karma{Party: k.Party, Team: k.Team, Enemy: k.Enemy}
			hg.grantHeld(mt, h, "the karma vote")
		},
		End: func(mt *gmshost.Match, o gmshost.Outcome) {
			<-hg.replied
			s.hosted.remove(gid)
			if hg.custom != nil {
				defer s.browserRemoved(gid) // B15: out of the game browser
			}
			hg.mu.Lock()
			lobby := hg.lobbyPlacesLocked()
			hg.ended = true
			g := hg.game
			held := hg.held
			hg.held = nil
			hg.mu.Unlock()
			hg.tellLobbyLeft(lobby...)
			// D8c: rewards still waiting for a karma vote the host never reported (it ended, crashed or is an
			// older build): decided without karma, so the player still gets them (no playerRewards: the host is gone)
			for _, hp := range hg.players {
				if h := held[hp.p.ID]; h != nil {
					hg.grantHeld(nil, h, "the host's end without playerKarma (no karma)")
				}
			}
			// H5: a host that gave up (its watchdog saw the tick stall, or a step failed in every run) ends the
			// game as an aborted one below (GAME_DESTROYED, the client back at the main menu); its port is free
			if o.Error != nil {
				s.Log.Logf("blaze", "   game %d: the match host gave up: host error %d (%s): %s", gid, o.Error.Code,
					gmshost.ErrorName(o.Error.Code), o.Error.Text)
			}
			if o.Errors > 0 {
				s.Log.Logf("blaze", "   game %d: the match host sent %d non-fatal error report(s) (step exceptions)", gid,
					o.Errors)
			}
			switch {
			case !o.Ready:
				// Never announced: the client still waits for NotifyGameSetup. Name the dead port, so it
				// takes B8's path (the GMS connection fails after about 21 s; the client returns to the
				// Practice screen and sends removePlayer; b8_run5/b8_run6).
				g.GMS = hostAddr(g.GMS, mt, mt.Port)
				again := ""
				if o.Retries > 0 { // gmshost started it once more on another port, and that host failed too
					again = ", the second host too"
				}
				s.Log.Logf("blaze", "   game %d: match host gone before gameReady (%s%s); NotifyGameSetup names the dead GMS %s", gid,
					o.Reason, again, g.GMS)
				hg.push(NotifyGameSetupID, "NotifyGameSetup", func(hp *hostedPlayer) []byte { return hg.setup(g, hp) })
			case o.Finished:
				hg.push(NotifyPlayerRemovedID, "NotifyPlayerRemoved", func(hp *hostedPlayer) []byte {
					return PlayerRemovedNotification(gid, hp.p.ID, RemovedGameEnded)
				})
			default:
				s.Log.Logf("blaze", "   game %d: match host aborted (%s)", gid, o.Reason)
				hg.push(NotifyPlayerRemovedID, "NotifyPlayerRemoved", func(hp *hostedPlayer) []byte {
					return PlayerRemovedNotification(gid, hp.p.ID, RemovedGameDestroyed)
				})
				hg.countLeftGame(o) // PROFILE3: a game its players left is a loss for each of them (leftgames.go)
			}
		},
	}
}

// persist stores what a finished game changes for every player who joined it (B7c, progression.go):
// PlayerStats, account XP and level, the rewards (Destiny, items, crafting currency for duplicates), the
// first win of the day, and FLAG bit 0; since B7d also the shaper and role history (playerFinish.stats noun
// and role; the profile's ShaperStats, ShaperHistoryStats and RoleHistoryStats, stats.go). The host gets
// each player's rewards back (playerRewards), and a player still connected a UserSessionExtendedDataUpdate
// with the new wins.
//
// FLAG bit 0 (store.FlagFTUEDone, "first-time-user experience done", B7a): a finished practice game sets
// it, so PLAY opens the normal play screen next time (so does a reward with the FTUE flag, the C1 04
// byte that sets the client's copy, D8-static). Who set the flag in the original is unknown (B7a's open
// question); finishing a practice game is the condition the client's own text names ("Completing a
// practice match will unlock the ability to play with real players", B8).
//
// A player's result: won = its team (Blaze TIDX + 1) is finishGame's winner, unless the host's
// playerFinish says otherwise (stats "won"); the match length is finishGame's durationMs. A player the
// host sent no playerFinish for still gets the game counted, with no kills or assists. PROFILE3: a player who left
// before finishGame (not kicked) lost, whatever its team's result, when the game ended by a surrender or the
// Guardian's death or ran LeftLossAfter (leaverLoses); the rating still scores the team's (RATING1). A game whose
// players all left never finishes and is counted at the host's end (leftgames.go).
//
// D8c: in a game with a karma vote (progress.Game.KarmaVote: matchmade) the rewards are held (hg.held) until
// the host's playerKarma for the player (grantHeld), so the karma votes count in the bag score; everything
// else is stored here as before. The players whose extended data changed are returned; the finishGame handler pushes
// it after the rating (pushExtendedData, RATING2).
func (hg *hostedGame) persist(mt *gmshost.Match, f gmshost.FinishGame) []afterGamePush {
	s := hg.s
	if s.Store == nil {
		return nil
	}
	practice := hg.mode == gmshost.ModePractice
	hg.mu.Lock()
	ranked, withRules, unrated := hg.ranked(), hg.unratedRulesLocked(), hg.adminUnratedLocked()
	mapVictory, lobbyVictory := hg.mapVictoryLocked(), hg.lobbyVictoryLocked().Victory() // MAPRULES5, WINLOBBY
	var joined []*hostedPlayer
	var leftEarly []bool // PROFILE3: left before finishGame (left, lost its connection; not kicked) in a game that counts it
	var gone []bool      // ECON4: not in the game at its end (left, or removed): no Waypoints
	leaverLoses := s.leaverLoses(f)
	var pushes []afterGamePush
	for _, hp := range hg.players {
		// B15b: a custom game's spectator joins the GMS (the host's addPlayer) but plays nothing: no result, no
		// history, no rewards
		if hp.joined && !(hg.custom != nil && hp.p.Team == SpectatorTeam) {
			joined = append(joined, hp)
			leftEarly = append(leftEarly, leaverLoses && hg.leftByChoiceLocked(hp))
			gone = append(gone, hp.removed)
		} else if hp.joined {
			s.Log.Logf("blaze", "   account %d: game %d not stored (a spectator)", hp.userID, hg.game.ID)
		}
	}
	finishes := hg.finishes
	game := hg.game
	income := hg.incomeLocked(f, ranked) // ECON4: the Waypoints income's game-wide inputs (income.go)
	// M47: whether everyone in the match gets the new-player bonus (newPlayerBonusLocked)
	income.newPlayer = newPlayerBonus(hg)
	hg.mu.Unlock()
	for i, hp := range joined {
		pf := finishes[hp.p.ID]
		won := f.WinnerTeam != 0 && int(hp.p.Team)+1 == f.WinnerTeam
		if v, ok := pf.Stats[progress.StatWon]; ok {
			won = v != 0
		}
		if leftEarly[i] { // PROFILE3 (the user's rules of 2026-11-12/13): who left before the end lost
			won = false
			s.Log.Logf("blaze", "   account %d: game %d left before its end: counted as a loss", hp.userID, game.ID)
		}
		g := progress.Game{Descriptors: game.descriptors(), Won: won, Seconds: float64(f.DurationMs) / 1000,
			PaidMinutes: income.minutes, FullRate: income.full, LeftEarly: gone[i], Ref: income.ref,
			NewPlayer: income.newPlayer}
		hold := g.KarmaVote()
		var drop *skinDrop
		if !hold { // a held reward's player is read at its grant (grantHeld)
			drop = s.skinDropFor(hp.userID, hp.conn)
		}
		acct, res, err := s.applyGame(hp.userID, g, pf.Stats, pf.Rewards, practice, ranked, hold, drop)
		res.Rules = withRules
		res.Unrated = unrated
		res.MapVictory, res.LobbyVictory = mapVictory, lobbyVictory
		if errors.Is(err, store.ErrLedgerDone) { // ECON4: the game was stored and paid before (a second finishGame)
			s.Log.Logf("blaze", "   account %d: game %d already stored and paid (%v): nothing stored again", hp.userID,
				game.ID, err)
			continue
		}
		if err != nil {
			s.Log.Logf("blaze", "   (account %d: game %d not stored: %v)", hp.userID, game.ID, err)
			if err == store.ErrNoAccount {
				continue
			}
		}
		s.Log.Logf("blaze", "   account %d: game %d %s", hp.userID, game.ID, res.describe())
		if res.Income != "" {
			s.Log.Logf("blaze", "   account %d: game %d Waypoints: %s", hp.userID, game.ID, res.Income)
		}
		if res.SkinDrop != "" && err == nil {
			s.Log.Logf("blaze", "   account %d: game %d skin drop: %s", hp.userID, game.ID, res.SkinDrop)
		}
		if err == nil {
			s.Log.Logf("blaze", "   account %d: game %d history: %s", hp.userID, game.ID, res.describeHistory(s.Content))
			s.Log.Logf("blaze", "   account %d: game %d leaderboard: %s", hp.userID, game.ID, res.describeRanked(hg.mode))
			hg.notifyWaypoints(hp, res.Rewards.WaypointParts) // M47: a notification per source (nothing for a held reward)
		}
		if practice {
			s.Log.Logf("blaze", "   account %d: FTUE done (practice game %d finished)", hp.userID, game.ID)
		}
		hg.mu.Lock()
		if hold {
			if hg.held == nil {
				hg.held = map[int64]*heldRewards{}
			}
			hg.held[hp.p.ID] = &heldRewards{hp: hp, game: g, hostRewards: pf.Rewards}
		} else if s.Income.Enabled && err == nil { // ECON4: the seat's earnings in the match history (matchLocked)
			if hg.earned == nil {
				hg.earned = map[int64]store.SeatEarned{}
			}
			hg.earned[hp.p.ID] = store.SeatEarned{Destiny: res.Rewards.Destiny, Waypoints: res.Rewards.Waypoints}
		}
		removed := hp.removed
		hg.mu.Unlock()
		if mt != nil && !hold {
			mt.Rewards(hp.p.ID, toWire(res.Rewards))
		}
		pushes = append(pushes, afterGamePush{hp: hp, acct: acct, own: !removed, others: err == nil})
	}
	return pushes
}

// afterGamePush is a finished game's player whose extended data persist changed: own = push it to the player's own
// client (not when it left the game), others = to the clients that know the player (it was stored).
type afterGamePush struct {
	hp          *hostedPlayer
	acct        store.Account
	own, others bool
}

// pushExtendedData sends the finished game's players their new extended data, after the rating (RATING2): the wins
// the main menu shows (B7c) and the rating the custom lobby's BALANCE reads (DMAP[0x00070035]), read again from the
// store so a rated game's new rating is in it. The player's own client gets UserSessionExtendedDataUpdate; B14's
// refreshKnownUser tells the clients that know the player (its party, its game's chat, a lobby's members).
func (hg *hostedGame) pushExtendedData(ps []afterGamePush) {
	s := hg.s
	for _, p := range ps {
		acct := p.acct
		if a, _, ok := s.Store.PersonaByID(p.hp.p.ID); ok {
			acct = a
		}
		if p.own {
			p.hp.conn.Push(s, ComponentUserSessions, NotifyUserSessionExtendedDataUpdate, "UserSessionExtendedDataUpdate",
				ExtendedDataUpdateNotification(p.hp.p.ID, acct.UserInfo, progress.Wins(acct.Stats[progress.PlayerStats]),
					RatingValue(acct), s.ShownValue(acct)))
		}
		if p.others {
			s.refreshKnownUser(p.hp.p.ID)
		}
	}
}

// ranked reports whether the game counts for the main menu's Leaderboard (its games and wins, store.History.Ranked;
// the operator's rule): a PvP game (matchmade, queued solo or as a group) and a custom game do; a practice game
// doesn't, nor does a practice group's, which the server makes as a custom game with the bots-fill bit in its
// GameFlags (0x412; customgames.go). The profile's PlayerStats and history count every game. RULES1: a custom game
// with rules away from the standard game doesn't count either (unratedRulesLocked; since M30 such a game is rated in
// its own type, the draft or custom rating, but History.Ranked stays the standard game's), nor does one its admin made
// unrated (M30, adminUnratedLocked; nor its rating, rating.Judge on the history's Unrated), nor one whose map's own
// victory was played (MAPRULES5, mapVictoryLocked; nor its rating). Called with hg.mu held.
func (hg *hostedGame) ranked() bool {
	return Ranked(hg.mode, hg.game.descriptors()) && !hg.unratedRulesLocked() && !hg.adminUnratedLocked() &&
		!hg.mapVictoryLocked() && hg.mod == nil // MOD4 (R7): a mod's game counts in no Leaderboard of these
}

// Ranked is hostedGame.ranked's rule by the game's mode (createGame's mode) and GameFlags (createGame's descriptors):
// the import of the Leaderboard's games from older servers' logs decides by it too, so both count alike.
func Ranked(mode string, gameFlags uint32) bool {
	switch mode {
	case gmshost.ModePvP:
		return true
	case gmshost.ModeCustom:
		return gameFlags&GameFlagBotsFillTeams == 0
	}
	return false
}

// grantHeld decides and stores a held player's rewards (D8c), with the karma votes in h.game if the host reported
// them, and sends them to the host (playerRewards with karma; mt nil = the host is gone).
func (hg *hostedGame) grantHeld(mt *gmshost.Match, h *heldRewards, after string) {
	s := hg.s
	r, income, skin, err := s.applyRewards(h.hp.userID, h.game, h.hostRewards, s.skinDropFor(h.hp.userID, h.hp.conn))
	if errors.Is(err, store.ErrLedgerDone) { // ECON4: granted before
		s.Log.Logf("blaze", "   account %d: game %d rewards already granted (%v): nothing stored again", h.hp.userID,
			hg.game.ID, err)
		return
	}
	if err != nil {
		s.Log.Logf("blaze", "   (account %d: game %d rewards not stored: %v)", h.hp.userID, hg.game.ID, err)
		if err == store.ErrNoAccount {
			return
		}
	}
	s.Log.Logf("blaze", "   account %d: game %d rewards after %s: %s", h.hp.userID, hg.game.ID, after, describeRewards(r))
	if income != "" {
		s.Log.Logf("blaze", "   account %d: game %d Waypoints: %s", h.hp.userID, hg.game.ID, income)
	}
	if skin != "" && err == nil {
		s.Log.Logf("blaze", "   account %d: game %d skin drop: %s", h.hp.userID, hg.game.ID, skin)
	}
	if err == nil {
		hg.recordEarned(h.hp.userID, r) // ECON4: the match history's seat (income.go)
		hg.notifyWaypoints(h.hp, r.WaypointParts)
	}
	if mt != nil {
		mt.Rewards(h.hp.p.ID, toWire(r))
	}
}
