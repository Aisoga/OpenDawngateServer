// Package blaze is the Blaze core: it reads Fire frames on the plain-TCP connection that the
// redirector hands out, logs every frame, and answers the requests it has handlers for. Unhandled
// requests get no answer, so the client's next unknown step stays visible in the log.
//
// Each component lives in its own file (util.go, authentication.go, ...) and registers its commands
// in NewServer. A handler's comment names its client evidence (member table, function address;
// docs/BLAZE.md). A handler may queue notifications (Request.Notify); they go out right after its
// reply, in order. Those that the reply depends on (Request.NotifyFirst, B13b: the users a list names)
// go out right before it.
package blaze

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/limits"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/matchmaker"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/rules"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/uichannel"
)

// Server holds the handler table and what handlers need to know about this server.
type Server struct {
	Log     *logging.Log
	Host    string // the address we hand out (dgserver --public-host, A5): ping site, telemetry, GMS; see ClientAddr
	QosPort int    // the QoS ping site's port
	// TelemetryPort is our telemetry sink's port, announced in the postAuth reply (TELE).
	TelemetryPort int
	Service       string // the Blaze service name, "battlegrounds-1-pc"
	Now           func() time.Time
	Store         *store.Store  // accounts, personas and player content
	NewKey        func() string // makes session keys (random; fixed in tests)
	// GMSPort is the port of the match server (GMS) address on Host that NotifyGameSetup announces
	// (B8). Nothing answers there yet; dgserver only logs what arrives.
	GMSPort int
	// GMSHost is the host of that address when it isn't Host ("" = Host): dgserver --gms-bind, the match hosts' own
	// address, which the tunnel gateway routes a tunnelled client's GMS datagrams to (Conn.ForClient).
	GMSHost string
	// Content is the game's catalog (B7a, dgserver --content); nil or empty = none: new accounts get
	// no items and the store is empty, as before B7a.
	Content *content.Content
	// LoadoutArt is the address the website serves a loadout picture at (LOADWEB4: a file name of
	// content.LoadoutArtDir, "stone_Adventurer.png"), "" when it serves none of that name; nil = no pictures. The
	// editor's read names the pictures with it (WebLoadouts).
	LoadoutArt func(file string) string
	// Economy is the skin economy's table for Content (ECON1, dgserver --economy, --store-file): the cosmetics'
	// states, the catalog's offers and version; nil = the economy off (economy.Off), today's fixed catalog.
	Economy *economy.Table
	// Policy is what new accounts get and which account flags the server forces (B7a).
	Policy Policy
	// Income is the Waypoints income from games (M36, ECON4, income.go; dgserver --waypoints-*): off (Enabled false)
	// unless the economy is on.
	Income Income

	// NewPlayers are the new-player feature's settings (M47, newplayers.go); the zero value is the feature off.
	NewPlayers NewPlayers
	// SkinDropChance is a game's chance of a skin in the post-game's loot at k = 1 (skindrop.go; dgserver
	// --skin-drop-chance, default progress.DefaultSkinDropChance): 0 = off. Only with the economy and its income on.
	SkinDropChance float64
	// dropShaperSkins lets shaper skins (shipped and custom) drop too: off, since build 854's reward reveal can't
	// show one (skindrop.go); the tests switch it on for the custom-skin rule.
	dropShaperSkins bool
	// Reset is the operator's one-time economy reset of the accounts made before the economy, with its Waypoints gift
	// (M36, ECON7, reset.go; dgserver --economy-reset*): off unless switched on, and only with the economy on.
	Reset EconomyReset
	// TunnelFlow names the tunnel session behind a match host's GMS connection (tunnel.Gateway.FlowSession; nil without
	// the tunnel); NoHelloCheck answers every verifyHello with yes (--gms-hello-check off). tunnel.go's verifyHello.
	TunnelFlow   func(netip.AddrPort) (uint64, bool)
	NoHelloCheck bool

	// RegionRoute sends a tunnelled player of a game on a host machine with a match gateway there (REGION5,
	// region_route.go): the gateway, its pin and a ticket for (the game's match, user); false = no such machine.
	RegionRoute func(g Game, user int64) (tunnel.Away, bool)
	// Hosts starts a match host per game (C1, dgserver --gms-dir; since H2 also on the host machines of
	// registered agents, --agent-key; gamehost.go). nil = B8's behaviour: NotifyGameSetup names GMSPort
	// at once and something else serves it.
	Hosts *gmshost.Manager
	// MM is the PvP matchmaker (B10a, GameManager::startMatchmaking; matchmaking.go); its rules come from
	// dgserver --mm-team-size, --mm-min-players, --mm-fill-after and --mm-max-wait.
	MM *matchmaker.Matchmaker
	// MMRefuse is a test aid (B10b, dgserver --mm-refuse): every startMatchmaking gets the error reply
	// GAMEMANAGER_ERR_INVALID_MATCHMAKING_CRITERIA, as a party larger than a team does, so one client can
	// see the client's error dialog.
	MMRefuse bool
	// TestLoginErrors is a test aid (dgserver --test-login-errors): the server's n-th Authentication::login
	// (counted from 0 over all connections) gets the error reply TestLoginErrors[n] (the 16-bit error code of the
	// Fire header; the client adds the component); 0 or past the list's end = the login is answered as usual. So
	// one session sees the client's popup for each code, then logs in. Not for real servers.
	TestLoginErrors []uint16
	testLoginTries  atomic.Int64
	// Accounts is the login check's sign-up policy (dgserver --signup, --signups-per-address; internal/accounts):
	// the zero value is open sign-up without a cap. Every login's password is checked against the account's hash.
	Accounts accounts.Policy
	// MMBots fills the open seats of a matchmade game with bots (B10d, dgserver --mm-bots, on by default there):
	// a match that formed with open seats (matchmaker.Match.Full false, after FillAfter) asks its host for bots
	// up to the team size (createGame's fillTeams). Off = the open seats stay empty (B10b's 1 v 0).
	MMBots bool
	// Level is the level every hosted game loads (dgserver --map or --level, ParseLevel's form; level.go): createGame's
	// level and a custom game's LevelId, unless the game's name picks another. Empty = HostedLevel.
	Level string
	// CustomLevels are the levels a custom game's creator may pick with a tag at the end of the game's name ("~#mm";
	// dgserver --custom-maps, level.go) besides SM_Map_v5 and Level. Empty = only those two.
	CustomLevels []string
	// MapTrust names the clients without the tunnel that may play a map beside SM_Map_v5 (MAPGUARD, dgserver
	// --trust-maps; mapguard.go). A client through the tunnel may when its Start-Client is this server's release. The
	// zero value trusts none.
	MapTrust MapTrust
	// MapVersions are the server's own versions of the maps of its maps folder: each archive (lower case,
	// "zz_cm_ring.snap") and its SHA-256 in the host copy (MAPED-GUARD, dgserver --maps with --gms-dir; mapguard.go).
	// A player may join a game on such a map only when its copy's archive has the same hash: the tunnel's session
	// hello names the copy's (tunnel.Addr.Maps), ClientMaps a direct client's. A map without a version here keeps
	// MAPGUARD's rule (MM_Map_v3: the release, MapTrust).
	MapVersions map[string][32]byte
	// ClientMaps are the installed maps of clients without the tunnel, by address, as a tunnel hello names them
	// (dgserver --client-maps, a test aid: the test lanes name each copy's): such a client is checked by version like
	// one through the tunnel; one not named here plays a versioned map when MapTrust trusts it.
	ClientMaps map[netip.Addr][]tunnel.InstalledMap

	// MapServed says whether the server hands a map's package to the players' Start-Clients (map delivery, MAPED-DIST:
	// dgserver's --serve-maps; nil: none): a version refusal's message then says that Start-Client downloads it.
	MapServed func(level string) bool

	// The skin guard (skinguard.go): no client is sent a custom skin whose files it lacks in the server's version.
	// SkinVersions are the server's versions (the host copy's record, by lower-cased name; dgserver fills them from
	// --gms-dir); a skin without one is held only by clients SkinTrust trusts. SkinTrust names the clients without the
	// tunnel that hold the host copy's skins (dgserver --trust-skins; the zero value none), ClientSkins a direct
	// client's skins as a tunnel hello names them (dgserver --client-skins, a test aid; it wins over SkinTrust).
	// SkinServed says whether skin delivery hands a skin out (nil: none), for the refusal's text.
	SkinVersions map[string][32]byte
	SkinTrust    MapTrust
	ClientSkins  map[netip.Addr][]tunnel.InstalledSkin
	SkinServed   func(name string) bool
	skinStats    skinStats

	// SkinFallback (SKINFALL) is the host copy's fallback table for the skins it offers (dgserver fills it from the
	// copy's game\DG_CustomSkinsFallback.txt, in the record's versions only): by lower-cased skin name, every asset of
	// the skin a match can name with its shipped twin, names and 32-bit asset ids, for the match host to swap per
	// connection. A skin without an entry (nil map: none) has no table: a host copy set up before the table existed.
	SkinFallback map[string][]skinset.FallbackPair

	// Release is the server's release name, which the map check's message to a player names ("" = not named).
	Release string
	// LeaderboardMinGames is the fewest games an account needs for the main menu's Leaderboard (LBFIX, dgserver
	// --leaderboard-min-games; leaderboard.go). NewServer sets LeaderboardMinGames (10, the number the setup puts into the
	// screen's text).
	LeaderboardMinGames int
	// LeaderboardActiveGames and LeaderboardActiveDays are the Leaderboard's activity rule (LBACTIVE, dgserver
	// --leaderboard-active-games and --leaderboard-active-days; leaderboard.go's LeaderboardActive): an account is
	// listed only with at least LeaderboardActiveGames rated games of any type that ended in the last
	// LeaderboardActiveDays UTC days. 0 games is the rule off (NewServer leaves it off; dgserver's default is
	// LeaderboardActiveGamesDefault, LeaderboardActiveDaysDefault).
	LeaderboardActiveGames, LeaderboardActiveDays int
	// RatingLeaderboard ranks the Leaderboard by the skill rating (RATING1, dgserver --rating-leaderboard, on by
	// default: NewServer sets it): its games are then the rated ones (the balanced PvP and custom games); off, by the
	// wins of every PvP and custom game (LBMIN). The ratings are updated in both modes.
	RatingLeaderboard bool
	// ShowRating lets players see skill ratings (RATINGSHOW1, dgserver --show-rating, on by default: NewServer sets
	// it): the main menu's profile box shows the player's own (DMAP[ExtendedDataShownRating], the setup's exe patch).
	// Every place that shows a rating asks ShownRating, which reads this switch; the ratings are kept in both modes.
	ShowRating bool
	// Rand is the random source of the post-game rewards (B7c, progression.go); nil = math/rand/v2's.
	Rand progress.Rand
	// ShaperSelect asks the match hosts for shaper select with each player's content (D3-live step 4,
	// dgserver --shaper-select, --free-rotation, --shaper-timers; shaperselect.go). Off = the host decides.
	ShaperSelect ShaperSelect
	// SkinsFree is who owns a custom skin besides the accounts granted it and the admins (SKINOWN, skinaccess.go:
	// dgserver --skins-free, --local-trust). Zero = nobody else.
	SkinsFree SkinAccess
	// KillSwitches are the client features the server switches off (B14, dgserver --kill-switches; sysmsg.go): every
	// login gets them as the Messaging system message TYPE 300 TAG 0. nil = none sent (all allowed, as before B14).
	KillSwitches []int64
	// CustomBots fills a custom game's open seats with bots when it starts (B15, dgserver --custom-bots): createGame's
	// fillTeams = the team size. Off (the default) = only the lobby's humans play, as the original's custom games did
	// [assumed: their create dialog has no bot option]. A practice group's game (GameFlags 0x412: BotsFillTeams) gets
	// its bots from the host's auto rule either way.
	CustomBots bool
	// CustomAutoStart starts a custom game by itself this long after its last human moved to the spectators, while
	// every human in it spectates (dgserver --custom-autostart; 0 = off): the client's lobby offers no Start Game to an
	// admin without players on the teams, so a bots-only match (5 bots a team, with CustomBots) for tests and head-to-head
	// bot comparisons couldn't start. The start is the admin's advanceGameState IN_GAME's.
	CustomAutoStart time.Duration
	// LeftLossAfter is PROFILE3's least match time for a left game to count as the leaver's loss without a surrender or
	// the Guardian's death (dgserver --left-loss-after; 0 = DefaultLeftLossAfter, 15 minutes; leftgames.go)
	LeftLossAfter time.Duration
	// UI is the game UI's own channel (AttachUI; nil: none, so nobody takes part in the ready check).
	UI *uichannel.Server
	// lobbyGap is the least time between two lobby.state broadcasts of a lobby (AttachUI: lobbyPublishGap).
	lobbyGap time.Duration
	// TestRefuseStart refuses each custom game's first advanceGameState IN_GAME as the ready check's backstop does
	// (dgserver --test-refuse-start, a test aid): the lobby after a refused start can be seen without a race.
	TestRefuseStart bool
	// TestRules are every new custom game's starting rules (dgserver --test-rules, a test aid: rules without the lobby's
	// panel); nil = the standard game. lobbyrules.go.
	TestRules *rules.Combination
	// MOD4 (modguard.go): Mods are the offered mods (dgserver --mods: the mods folder's packages that passed modc's
	// checks and allow one of the server's maps; those --custom-mods names have Custom set), TestMod the mod every
	// custom and practice game gets (--test-mod, a test aid; nil: none), ModVersions what each client said it holds
	// (nil: nothing; dgserver/modsources.go)
	Mods        []*mods.PlayableMod
	TestMod     *mods.PlayableMod
	ModVersions mods.ModVersions
	picks       createPicks // the create dialog's mod picks (modcreate.go)
	modTrust    modTrustLog // the --trust-maps lines logged per game (modguard.go)
	// RulePresets are the operator's presets beside the built-in ones (dgserver --rule-presets, Start-Server.ini's
	// rule_presets; nil: the built-in ones only), DefaultRules a preset's id every custom game's lobby starts with on a
	// map that suggests none (--default-rules; "" = the standard game). RULES6, lobbypreset.go.
	RulePresets  *rules.Library
	DefaultRules string
	// TestRoles give startGame's humans declared roles (dgserver --test-roles, a test aid for DRAFT3's role preset
	// without the draft): the k-th human of the roster without a role gets TestRoles[k mod len]. roles.go.
	TestRoles []string
	// RulesNoteDelay is how long after the host's first inGame a custom game with rules sends its players the System
	// line with the rules (RULES1b, lobbyrules.go announceRulesLater); 0 = rulesNoteDelay.
	RulesNoteDelay time.Duration
	// RollSeed gives the seed of a custom game's All Random rolls at its start (RULES3, rulespick.go); nil = 8 bytes of
	// crypto/rand (tests set it).
	RollSeed func() uint64
	// DraftTurn is the time of one turn (one window) of a draft (RULES5b, draft.go; dgserver --draft-turn; 0 =
	// DraftTurnDefault).
	DraftTurn time.Duration
	// DraftRoleTime and DraftTradeTime are the draft's role and trade phases (DRAFT1; dgserver --draft-role-time,
	// --draft-trade-time; 0 = DraftRoleDefault, DraftTradeDefault).
	DraftRoleTime, DraftTradeTime time.Duration
	// DraftFixedOrder keeps a draft's pick order the lobby's and lets team 1 start (dgserver --draft-shuffle=off, for
	// tests with a fixed order); false (the default) shuffles each team's pick order and flips a coin for the team
	// that starts (DRAFTSHUF, draft.go shuffleDraftSeats).
	DraftFixedOrder bool
	// VoteTime is Army and Clone Pick's vote (ARMY1, vote.go; dgserver --vote-time; 0 = VoteTimeDefault, 30 s), and
	// VoteShowTime how long the drawn shapers are shown before the game starts (--vote-show-time; 0 =
	// VoteShowDefault, 3 s).
	VoteTime, VoteShowTime time.Duration
	// TestDraft makes the server act for every drafter this long after each step of every draft began (dgserver
	// --test-draft, a test aid: a draft without the lobby's board; 0 = off): the roles, every seat on turn, one swap and
	// one trade, the ready marks. draft.go.
	TestDraft time.Duration
	// rulesGap is the least time between two rules changes of one lobby (lobbyRulesGap; tests set 0).
	rulesGap time.Duration
	// MMR2: the players' Leaderboard boards (leaderboardtabs.go) and the least time between two changes of one
	// (AttachUI: leaderboardSelectGap; tests set 0)
	lbChoice leaderboardChoices
	lbGap    time.Duration
	// PROFILE2: the players' Profile modes (profilemodes.go) and the least time between two changes of one (AttachUI:
	// profileSelectGap; tests set 0)
	pfChoice profileChoices
	pfGap    time.Duration
	// Halloween shows the map's Halloween decoration in every hosted match (dgserver --halloween, Start-Server.ini
	// halloween): createGame's levelFlags gets gmshost.LevelFlagHalloween, which the host loads its level with and sends
	// in GamePrepareForStart; a client whose copy has zz_Halloween.snap then loads the holiday markerset. Off = level
	// flags 0, the map as shipped.
	Halloween bool
	// Pause is the pause in custom and practice games (PAUSE1, pause.go; dgserver --pause and its settings): createGame's
	// pause and the host's pauseEvent as System chat lines. The zero value is off.
	Pause PauseSettings
	// Limits are the rate and count limits (dgserver --limits; limits.go): nil = off.
	Limits *limits.Limiter
	// SessionEnd is what a client hears before EndAccountSessions closes its connection (dgserver --session-end;
	// kick.go): the zero value, SessionEndDisconnected, is UserSessions::UserSessionDisconnected.
	SessionEnd SessionEndNotice

	gameIDs atomic.Int64 // game ids, from 1
	run     string       // ECON4: this server run's key (NewServer), with a game id the key of the game's Waypoints grant
	hosted  hostedGames  // games with a match host (C1)
	groups  playgroups   // playgroups, e.g. a game's chat (B11)
	mm      mmState      // matchmaking sessions and their timer (B10a)
	msgs    messaging    // Messaging relay: online users, inboxes, rate limits (B10c)
	// ROOMS2: the public chat rooms, their members and the view's subscribers (rooms.go)
	rooms chatRooms
	// G3: each persona's saved reconnect game id (BGOps::setGameID; reconnect.go)
	reconnect reconnectIDs
	// B13b: each online persona's presence (associationlists.go)
	presence presenceState
	// B14: the operator's broadcast messages (sysmsg.go)
	sys systemMessages
	// B15: the game browser's lists (customgames.go)
	browser gameBrowser
	// the logged-in connections by account (kick.go)
	live liveSessions
	// the launcher's join codes and the invites sent in a leader's name (joincodes.go)
	joins joinCodes
	// calls is "Call players": the listening launchers and the lobbies' calls (calls.go)
	calls callPlayers
	// where finished matches are posted on Discord (SetResultPosts; results.go); nil = nowhere
	results atomic.Pointer[ResultPosts]
	// the match items' titles by asset id for the result post's item lines (itemTitles; resultrows.go)
	itemNamesCache
	// the last finished matches for the home page, without names (recent.go)
	recent recentResults
	// SPECSTATS: the last match each spectator watched, for its review's MATCH STATS tab (watched.go)
	watched watchedMatches
	// SEC6: the players of the games of a server without match hosts, for their match chats (matchchat.go)
	unhosted unhostedRosters

	handlers map[key]Handler
}

type key struct{ component, command uint16 }

// Handler answers one command.
type Handler struct {
	Name string
	Fn   func(*Request) []byte // returns the reply payload
}

// Request is what a handler gets: the frame, its decoded payload and the connection.
type Request struct {
	Server *Server
	Frame  fire.Frame
	Body   *tdf.Struct
	Conn   *Conn

	dropped string
	errCode uint16   // Fail: answer with an error reply
	after   []func() // After: run once the reply is out
}

// Drop tells ServeConn not to answer this request (nor send its queued notifications); reason goes to
// the log. Use it where the client's next move is unknown, so the case stays visible.
func (r *Request) Drop(reason string) { r.dropped = reason }

// Fail makes ServeConn answer with an error reply (message type 3, empty payload) whose header error
// field is code, the upper half of a Blaze error (code << 16 | component; docs/BLAZE.md *Components*).
// Queued notifications are not sent.
func (r *Request) Fail(code uint16) { r.errCode = code }

// After queues fn to run after the reply and its notifications were written (or failed), on the
// connection's goroutine (C1: a notification pushed later by another goroutine must not overtake
// the reply).
func (r *Request) After(fn func()) { r.after = append(r.after, fn) }

// Conn is one client connection's state.
type Conn struct {
	Session *Session // nil until Authentication::login succeeds
	notes   []note
	pre     []note // NotifyFirst's
	// Net is the client's last UserSessions::updateNetworkInfo (B10a: the matchmaker's region and a
	// party member's address); only the connection's own goroutine touches it.
	Net NetworkInfo

	// Since C1 other goroutines can write to the connection (Push), so every write takes wmu.
	nc         net.Conn
	wmu        sync.Mutex
	closed     bool
	sessionEnd []func() // OnSessionEnd's hooks

	// B13b: the users this connection's client was told about (UserSessions UserAdded) since its login, and the
	// persona whose friends hear when this connection's session ends (friendsLogin).
	kmu      sync.Mutex
	known    map[int64]bool
	statusOf int64

	// Frames wait here for the connection's own writer (writer.go): a write can block for as long as the client doesn't read,
	// and a push comes from another player's goroutine. nil: written at once (a test's connection without ServeConn).
	out     chan []byte
	outDone chan struct{}
	outSize atomic.Int64
	stopped bool        // no more frames (wmu)
	failed  atomic.Bool // a write failed or the queue overflowed: the connection is being closed

	// the tunnel address of a client that came through the tunnel (tunnel.go), nil for a direct one
	tun *tunnel.Addr
	// away is the server's routeAway (REGION5, region_route.go; nil in tests that make a Conn by hand)
	away func(c *Conn, t *tunnel.Addr, g Game) bool

	// ending is set once EndAccountSessions ends this connection's session (so it is ended once); gone
	// is closed when ServeConn returns. Requests are answered as usual until the connection closes: the client's own
	// leave of a match it was kicked from (updateMeshConnection, leavePlaygroup) goes through (seen in a test run).
	ending atomic.Bool
	gone   chan struct{}
}

// closeNow closes the connection from another goroutine (an ended session); ServeConn then returns and runs
// the session-end hooks.
func (c *Conn) closeNow() {
	if c.nc != nil {
		c.nc.Close()
	}
}

// Addr is the client's address (the login check's source address, sign-ups per address). The zero Addr when the
// connection has none (a test's pipe). For a client that came through the tunnel it is the player's real
// address as the gateway saw it, not the loopback address the game's socket has on the player's PC.
func (c *Conn) Addr() netip.Addr {
	if t := c.TunnelAddr(); t != nil {
		return t.Peer
	}
	if c.nc == nil {
		return netip.Addr{}
	}
	ap, err := netip.ParseAddrPort(c.nc.RemoteAddr().String())
	if err != nil {
		return netip.Addr{}
	}
	return ap.Addr().Unmap()
}

// firstSight reports whether the connection's client hasn't been told about user id yet, and marks it told.
func (c *Conn) firstSight(id int64) bool {
	c.kmu.Lock()
	defer c.kmu.Unlock()
	if c.known[id] {
		return false
	}
	if c.known == nil {
		c.known = map[int64]bool{}
	}
	c.known[id] = true
	return true
}

// forgetUsers starts a new login's set of told users.
func (c *Conn) forgetUsers() {
	c.kmu.Lock()
	c.known = nil
	c.kmu.Unlock()
}

// Push sends a notification now, from any goroutine (C1: the match host's events). It returns false
// if the connection is gone; name is only for the log.
func (c *Conn) Push(s *Server, component, id uint16, name string, payload []byte) bool {
	c.wmu.Lock()
	closed := c.closed
	c.wmu.Unlock()
	if closed || c.nc == nil {
		s.Log.Logf("blaze", "   (%s::%s notification not sent: connection closed)", fire.ComponentName(component), name)
		return false
	}
	return s.send(c, fire.Frame{Component: component, Command: id, Type: fire.Notification, Payload: payload},
		fmt.Sprintf("%s::%s notification", fire.ComponentName(component), name))
}

// OnSessionEnd registers fn to run once when the connection's session ends: when its user logs out
// (Authentication::logout, B12) or when the connection closes, whichever comes first, on the connection's
// goroutine. Everything a login leaves behind (the hosted game's seat, playgroups, a matchmaking session,
// the Messaging relay's online entry) ends this way, as Blaze ends it with the user session. Registered
// after the connection has closed, fn runs at once.
func (c *Conn) OnSessionEnd(fn func()) {
	c.wmu.Lock()
	if !c.closed {
		c.sessionEnd = append(c.sessionEnd, fn)
		c.wmu.Unlock()
		return
	}
	c.wmu.Unlock()
	fn()
}

// endSession runs the session-end hooks registered so far and forgets them. closed marks the connection
// closed first (later registrations then run at once); after a logout the connection stays open, and a new
// login registers new hooks.
func (c *Conn) endSession(closed bool) {
	c.wmu.Lock()
	if closed {
		c.closed = true
	}
	hooks := c.sessionEnd
	c.sessionEnd = nil
	c.wmu.Unlock()
	for _, fn := range hooks {
		fn()
	}
}

// Session is the logged-in user of a connection.
type Session struct {
	Account store.Account
	Persona store.Persona // zero until Authentication::loginPersona
	Key     string        // session key (LoginResponse SKEY, SessionInfo KEY)
	First   bool          // the account was created by this login
}

type note struct {
	name  string
	frame fire.Frame
}

// Notify queues a notification (component, notification id, payload); ServeConn sends it after the
// reply. name is only for the log.
func (r *Request) Notify(component, id uint16, name string, payload []byte) {
	r.Conn.notes = append(r.Conn.notes, note{name: name, frame: fire.Frame{
		Component: component, Command: id, Type: fire.Notification, Payload: payload}})
}

// NotifyFirst queues a notification that ServeConn sends right before the reply (B13b: the client handles
// frames in order, and a list reply's members must be known users by then). Like Notify's, they are not
// sent with an error reply or a dropped request.
func (r *Request) NotifyFirst(component, id uint16, name string, payload []byte) {
	r.Conn.pre = append(r.Conn.pre, note{name: name, frame: fire.Frame{
		Component: component, Command: id, Type: fire.Notification, Payload: payload}})
}

// Service is the Blaze service name the client asks for (redirector NAME, preAuth SVCN).
const Service = "battlegrounds-1-pc"

// NewServer returns a server with every component's handlers registered.
func NewServer(log *logging.Log, host string, qosPort int) *Server {
	s := &Server{Log: log, Host: host, QosPort: qosPort, Service: Service, Now: time.Now, Store: store.New(),
		NewKey: randomKey, GMSPort: GMSPort, Policy: DefaultPolicy(), MM: matchmaker.New(DefaultMatchmaking()),
		LeaderboardMinGames: LeaderboardMinGames, RatingLeaderboard: true, ShowRating: true, handlers: map[key]Handler{},
		Income: DefaultIncome(), Reset: DefaultEconomyReset(), run: newRunKey(time.Now())}
	registerUtil(s)
	registerAuthentication(s)
	registerUserSessions(s)
	registerEntry(s)
	registerBattlegroundsAccounts(s)
	registerBGEcommerce(s)
	registerLivingLore(s)
	registerBGWeb(s)
	registerStats(s)
	registerAssociationLists(s)
	registerRooms(s)
	registerGpsContentController(s) // LBFIX: the player report
	registerMessaging(s)
	registerBGOps(s)
	registerGameManager(s)
	registerReconnect(s) // G3: getGameDataFromId, joinGame
	registerPlaygroups(s)
	registerJoinCodes(s) // the launcher's join codes (joincodes.go)
	applyLimits(s)       // login, game starts and queues (limits.go)
	return s
}

// randomKey returns 16 random bytes as hex, the session key format we hand out.
func randomKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand doesn't fail on supported platforms
	}
	return hex.EncodeToString(b[:])
}

// Register adds a handler for component/command.
func (s *Server) Register(component, command uint16, name string, fn func(*Request) []byte) {
	s.handlers[key{component, command}] = Handler{Name: name, Fn: fn}
}

// Serve accepts connections until the listener is closed.
func (s *Server) Serve(ln net.Listener) error {
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go s.ServeConn(c)
	}
}

// ServeConn handles one client connection until it closes.
func (s *Server) ServeConn(c net.Conn) {
	defer c.Close()
	const who = "blaze"
	defer s.Log.Recover(who, logging.Peer(c.RemoteAddr()), c) // a panic ends this connection only
	s.Log.Log(who, "connection from "+logging.Peer(c.RemoteAddr()))
	conn := &Conn{nc: c, tun: tunnel.Local(c), gone: make(chan struct{}), away: s.routeAway}
	conn.startWriter(s)
	defer conn.stopWriter()
	defer close(conn.gone)
	defer s.forgetMapNotes(conn)
	defer conn.endSession(true)
	r := fire.NewReader(c)
	r.MaxPayload = fire.PreLoginMaxPayload // until the connection's first login (fire.MaxPayload from then on)
	gate := s.requestGate(conn)            // requests per connection
	for {
		if conn.Session != nil {
			r.MaxPayload = fire.MaxPayload
		}
		f, err := r.Next()
		if err != nil {
			fire.LogEnd(s.Log, who, r, err)
			break
		}
		if !gate() {
			break
		}
		fire.Describe(s.Log, who, f)
		if f.Type != fire.Request {
			s.Log.Log(who, "   (not a request; not answered)")
			continue
		}
		h, ok := s.handlers[key{f.Component, f.Command}]
		if !ok {
			if !s.sendUnhandled(conn, f, s.noHandlerError(f.Component), "no handler") {
				break
			}
			continue
		}
		if conn.Session == nil && !noLoginNeeded[key{f.Component, f.Command}] { // access.go
			if !s.sendUnhandled(conn, f, ErrAuthenticationRequired, "before a login") {
				break
			}
			continue
		}
		body, err := tdf.Decode(f.Payload)
		if err != nil {
			if !s.sendUnhandled(conn, f, ErrSystem, "request doesn't decode") {
				break
			}
			continue
		}
		conn.notes, conn.pre = conn.notes[:0], conn.pre[:0]
		req := &Request{Server: s, Frame: f, Body: body, Conn: conn}
		reply := h.Fn(req)
		if req.dropped != "" {
			s.Log.Logf(who, "   (%s; not answered)", req.dropped)
			continue
		}
		if req.errCode != 0 {
			ok = s.send(conn, fire.Frame{Component: f.Component, Command: f.Command, Error: req.errCode,
				Type: fire.ErrorReply, ID: f.ID}, fmt.Sprintf("%s error reply (error %#04x)", h.Name, req.errCode))
		} else {
			ok = true
			for _, n := range conn.pre {
				if ok = s.send(conn, n.frame, fmt.Sprintf("%s::%s notification", fire.ComponentName(n.frame.Component), n.name)); !ok {
					break
				}
			}
			ok = ok && s.send(conn, fire.Frame{Component: f.Component, Command: f.Command, Type: fire.Reply, ID: f.ID, Payload: reply},
				h.Name+" reply")
			for _, n := range conn.notes {
				if !ok {
					break
				}
				ok = s.send(conn, n.frame, fmt.Sprintf("%s::%s notification", fire.ComponentName(n.frame.Component), n.name))
			}
		}
		for _, fn := range req.after {
			fn()
		}
		if !ok {
			break
		}
	}
	s.Log.Log(who, "connection closed")
}

// send writes one frame and logs it as "-> <what>, N bytes:" plus its payload. It returns false if
// the connection failed; a frame that doesn't encode is logged and skipped.
func (s *Server) send(c *Conn, f fire.Frame, what string) bool {
	const who = "blaze"
	out, err := fire.Encode(f)
	if err != nil {
		s.Log.Logf(who, "   (%s not sent: %v)", what, err)
		return true
	}
	if err := c.write(s, out); err != nil {
		s.Log.Logf(who, "write error: %s: %v", logging.ErrName(err), err)
		return false
	}
	s.Log.Log(who, fmt.Sprintf("-> %s, %d bytes:\n", what, len(f.Payload))+clipLines(prettyPayload(f.Payload), maxLoggedPayload))
	return true
}

// maxLoggedPayload is how much of one sent payload's text goes into the log: a login's reply with every shaper's perk
// pages (perkpages.go) would be megabytes of it.
const maxLoggedPayload = 256 << 10

// clipLines is text cut after its last whole line within max bytes, with a line saying what was left out.
func clipLines(text string, max int) string {
	if len(text) <= max {
		return text
	}
	cut := strings.LastIndexByte(text[:max], '\n')
	if cut < 0 {
		cut = max
	}
	return fmt.Sprintf("%s\n  (... %d more characters not logged)", text[:cut], len(text)-cut)
}

// Blaze framework errors (no component; the client's names in Blaze_GetFrameworkErrorName 0x00C7A160), the Fire
// header's error field.
const (
	ErrSystem            uint16 = 0x4001 // ERR_SYSTEM
	ErrComponentNotFound uint16 = 0x4002 // ERR_COMPONENT_NOT_FOUND
	ErrCommandNotFound   uint16 = 0x4003 // ERR_COMMAND_NOT_FOUND
)

// noHandlerError is the error for a request without a handler: ERR_COMPONENT_NOT_FOUND when no command of its
// component has one, else ERR_COMMAND_NOT_FOUND.
func (s *Server) noHandlerError(component uint16) uint16 {
	for k := range s.handlers {
		if k.component == component {
			return ErrCommandNotFound
		}
	}
	return ErrComponentNotFound
}

// sendUnhandled answers a request that no handler answers (none registered, or its payload doesn't decode) with an
// error reply (LBFIX). Silence is worse: while one of its requests is outstanding the client sends no keep-alive
// ping (job 0x00CCC620), so after connIdleTimeout (90 s, PreAuthReply) without a reply it closed its Blaze connection
// and went back to the login screen (the public server's "disconnected in the menus"). Any reply ends the client's
// RPC job; its callback gets the error code (BlazeCallbackRpcJob_OnReply 0x00C7CF30 and the generated jobs alike).
func (s *Server) sendUnhandled(c *Conn, f fire.Frame, code uint16, why string) bool {
	return s.send(c, fire.Frame{Component: f.Component, Command: f.Command, Error: code, Type: fire.ErrorReply, ID: f.ID},
		fmt.Sprintf("error reply (%s; error %#04x)", why, code))
}

func prettyPayload(b []byte) string {
	st, err := tdf.Decode(b)
	if err != nil {
		return fmt.Sprintf("   (TDF decode failed: %v)\n%s", err, logging.Hexdump(b))
	}
	return tdf.Pretty(st, 2)
}
