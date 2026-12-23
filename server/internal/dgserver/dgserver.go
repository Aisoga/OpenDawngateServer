// Package dgserver is the Dawngate restoration server, dgserver (cmd/dgserver documents the services, flags and
// modes): moved here from cmd/dgserver so that Start-Server.exe (cmd/start-server) runs the same
// server in its own process, with every flag, default and log line unchanged. Main(args) is dgserver's command line;
// Run adds the hooks Start-Server uses.
package dgserver

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"math"
	"net"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/blaze"
	"dawngate/server/internal/clientpkg"
	"dawngate/server/internal/content"
	"dawngate/server/internal/discordevents"
	"dawngate/server/internal/discordhook"
	"dawngate/server/internal/gms"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/limits"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/matchmaker"
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/rating"
	"dawngate/server/internal/redirector"
	"dawngate/server/internal/rules"
	"dawngate/server/internal/setup/exepatch"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
	"dawngate/server/internal/telemetry"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/uichannel"
	"dawngate/server/internal/version"
	"dawngate/server/internal/web"
)

type config struct {
	// A5 (addr.go): bind is where the listeners bind (--bind; --host sets it too), publicHost what the
	// clients are told (--public-host; "" = bind). lookup resolves a public host name (nil = DNS).
	bind, publicHost string
	lookup           lookupIP
	// plain is --plain: on (the default) binds the services' own listeners on --bind; off serves them only through
	// the tunnel gateway's in-process listeners (needs --tunnel on). gmsBind is --gms-bind: where the match hosts' GMS
	// ports bind and the gateway's flows go ("" = --bind; when set, also the address HNET names).
	plain, gmsBind                                                      string
	redirectorPort, blazePort, qosPort, httpPort, telemetryPort, uiPort int
	gmsPort                                                             int  // UDP only
	gmsExternal                                                         bool // announce gmsPort without binding it (B9)
	// C1: a match host per game (gmshost) when gmsDir is set; otherwise gmsPort is announced (B8/B9).
	gmsDir, gmsArgs, gmsPorts string
	// C1b: the hosts' data folders (--gms-data: <dir>\<match>, DGGMS_DATA) and DGGMS_OPTIONS (--gms-options)
	gmsData, gmsOptions string
	// H4a: what runs the hosts' Dawngate.exe (--gms-runner: auto = the exe itself on Windows, wine elsewhere for a .exe)
	gmsRunner string
	// H1-live: idle hosts kept ready (--gms-warm; 0 = a host per game, started on demand)
	gmsWarm        int
	gmsControlPort int
	gmsTimeouts    [3]time.Duration // hello, gameReady, heartbeat (0 = gmshost's defaults)
	// H2: the control listener's address (--gms-control-bind; "" = 127.0.0.1), the agent key file
	// (--agent-key: a main server takes agents with it, an agent proves it), agent mode (--agent, the
	// main server's control address) and the agent's name (--agent-name; "" = the computer name).
	gmsControlBind, agentKey, agent, agentName string
	www, certs, logDir                         string
	// dataDir holds the account database accounts.db ("" = accounts in memory only); contentPath is the content file
	// ("" = <dataDir>\content.json; no content without a data folder).
	dataDir, contentPath string
	policy               blaze.Policy
	income               blaze.Income        // ECON4: the Waypoints income from games (--waypoints-*; on with the economy)
	newPlayers           blaze.NewPlayers    // M47: --new-player-games, --waypoints-new-player, --test-full-match (newplayers.go)
	reset                blaze.EconomyReset  // ECON7: the reset of the accounts made before the economy (--economy-reset*)
	skinDropChance       float64             // LOOTSKIN: a game's chance of a skin in the post-game's loot (--skin-drop-chance)
	mm                   matchmaker.Config   // B10a: the PvP matchmaker's rules
	mmRefuse             bool                // B10b test aid: refuse every startMatchmaking
	testLoginErrors      []uint16            // test aid: the n-th login's error reply (--test-login-errors)
	testHomeJSON         string              // test aid: home.json from this file (--test-home-json)
	testHistorySeed      string              // test aid: N[:<login name>] made-up matches in an empty history (--test-history-seed)
	testRating           string              // test aid: <login name>=<rating>[,...] set at the start (--test-rating)
	modResets            []string            // MODRATE: the mods whose boards are reset at the start (--reset-mod-rating)
	testPreferred        string              // PREF3's test aid: <login name>[|<password>]=<region>[,...] set at the start (--test-preferred-region)
	testAdmin            string              // SYSCHAT's test aid: <login name>[|<password>] made an admin at the start (--test-admin)
	mmBots               bool                // B10d: bots in a matchmade game's open seats (--mm-bots, on by default)
	leaderboardMinGames  int                 // LBFIX: the fewest games for the Leaderboard (--leaderboard-min-games)
	leaderboardActive    [2]int              // LBACTIVE: rated games in days (--leaderboard-active-games, -days; 0 games: off)
	ratingLeaderboard    bool                // RATING1: the Leaderboard ranks by skill rating (--rating-leaderboard, on by default)
	showRating           bool                // RATINGSHOW1: players see their rating in the profile box (--show-rating, on by default)
	customBots           bool                // B15: bots in a custom game's open seats (--custom-bots)
	leftLossAfter        time.Duration       // PROFILE3: a left game's least match time to count as a loss (--left-loss-after)
	noHelloCheck         bool                // --gms-hello-check off: every match host's verifyHello answered ok
	customAutoStart      time.Duration       // BOTS2c: a custom game whose humans all spectate starts by itself
	testRefuseStart      bool                // READY2b: each custom game's first start refused (--test-refuse-start, a test aid)
	testRules            *rules.Combination  // RULES1: every new custom game's rules (--test-rules, a test aid)
	rulePresets          string              // RULES6: the operator's lobby presets file (--rule-presets; presets.go)
	defaultRules         string              // RULES6: the preset every custom game's lobby starts with (--default-rules)
	testRoles            []string            // DRAFT3: startGame's humans' roles (--test-roles, a test aid)
	draftTurn            time.Duration       // RULES5b: a draft turn's time (--draft-turn; 0 = 45 s since DRAFT1)
	draftRoleTime        time.Duration       // DRAFT1: the draft's role phase (--draft-role-time; 0 = 20 s)
	draftTradeTime       time.Duration       // DRAFT1: the draft's trade phase (--draft-trade-time; 0 = 30 s)
	draftFixedOrder      bool                // DRAFTSHUF: the lobby's pick order, team 1 first (--draft-shuffle=off)
	testRollSeed         uint64              // DRAFTSHUF: the seed of every All Random roll and draft (--test-roll-seed, a test aid; 0 = crypto/rand)
	testDraft            time.Duration       // RULES5b: the server acts for the player on turn after this (--test-draft, a test aid)
	level                string              // MAPLEVEL1: the level hosted games load (--map, --level; "" = blaze.HostedLevel)
	customLevels         []string            // MAPPICK: the levels a custom game's name tag may pick (--custom-maps)
	mapsDir              string              // MAPED2b: the maps folder whose packages are playable levels (--maps)
	mapsNotes            []string            // MAPED2b: the start-up lines about the maps folder (addFolderMaps)
	mapTrust             blaze.MapTrust      // MAPGUARD: the clients without the tunnel that may play MM_Map_v3 (--trust-maps)
	tunnelRelease        string              // MAPGUARD: --tunnel-client's release name in its session hello (--tunnel-release, a test aid)
	discordInvite        *string             // HOMEUI: the home page's Discord box (--discord-invite; home.go parseDiscordInvite)
	halloween            bool                // HOLIDAY1: the map's Halloween decoration in every hosted match (--halloween)
	pause                blaze.PauseSettings // PAUSE1: the pause in custom and practice games (--pause and its settings)
	issues               bool                // M22: the issue tracker's pages for players on the website (--issues)
	shaperSelect         blaze.ShaperSelect  // D3-live step 4: --shaper-select, --free-rotation, --shaper-timers
	customSkins          bool                // SKIN1: --custom-skins, the checkout's skins folder (--skins ..\skins)
	skinsDir             string              // SKINPKG2: the skin packages offered in shaper select (--skins <dir>)
	skinsFree            string              // SKINOWN: the custom skins everyone owns (--skins-free <name>,...|all)
	economy              bool                // ECON1: the skin economy (--economy on|off; off by default)
	storeFile            string              // ECON1: the operator's store.ini (--store-file; "" = none)
	rulesFile            string              // NP7: the operator's rules.txt (--rules-file; "" = none)
	// SKINGUARD (skinguard.go): the clients without the tunnel that hold the host copy's skins (--trust-skins), a
	// direct client's skins (--client-skins, a test aid)
	skinTrust   blaze.MapTrust
	clientSkins map[netip.Addr][]tunnel.InstalledSkin

	// MAPED-GUARD: the host copy's hashes of the maps folder's archives (mapVersions) and their start-up lines, the
	// installed maps of clients without the tunnel (--client-maps, a test aid), and --tunnel-client's player copy
	// whose installed maps its session hello names (--tunnel-maps)
	mapVersions     map[string][32]byte
	mapVersionNotes []string
	clientMaps      map[netip.Addr][]tunnel.InstalledMap
	tunnelMaps      string

	// MOD4 (mods.go, modsources.go): the mods folder (--mods), the mods a custom game's creator may pick
	// (--custom-mods), --test-mod's id; the offered mods, --test-mod's, their versions' sources and the start-up lines
	modsDir     string
	customMods  mods.Selection
	testModID   string
	mods        []*mods.PlayableMod
	testMod     *mods.PlayableMod
	modVersions mods.ModVersions
	modNotes    []string
	modServed   *moddist.Served // MOD6: the mods it hands out (moddist.go; nil: none)

	// MAPED-DIST: map delivery (mapdist.go; --serve-maps, --serve-maps-max-mb)
	mapServe mapServe
	// SKINDIST1: skin delivery (skindist.go; --serve-skins, --serve-skins-max-mb)
	skinServe skinServe
	// B14: the kill switches every login gets (--kill-switches), a broadcast message from the command line
	// (--broadcast), the operator's broadcast file ("" = none; main makes <data>\broadcast.txt the default) and the
	// broadcasts' default display flags (--broadcast-flags)
	killSwitches             []int64
	broadcast, broadcastFile string
	broadcastFlags           int64
	// ONLINECOUNT: the players-online count in the main menu's marquee (--online-count, on by default) and the least
	// time between two pushes of a changed count (--online-count-every)
	onlineCount      bool
	onlineCountEvery time.Duration
	// "Call players": the button in a custom game's lobby and the launchers' listening for it (--call-players, on by
	// default)
	callPlayers bool
	// ROOMS2: the public chat rooms of the Social panel's Rooms tab (--chat-rooms; set: the flags were read)
	chatRooms    []blaze.ChatRoom
	chatRoomsSet bool
	// MHIST2: the match history's games.json and game.json show the players' names (--match-history-names, on by
	// default; off: only the asking player's own)
	historyNames bool

	// MATCHREC: every match host records its match (--match-record; [host] match_record=1)
	matchRecord bool
	// serve <certs>\ca_modulus.bin on the HTTP port (--serve-ca) for Start-Client.exe on other machines
	serveCA bool
	// the sign-up policy (--signup, --signups-per-address) and the log retention in days (--log-days; 0 = keep)
	accounts accounts.Policy
	logDays  int
	// how often the running server re-reads the logged-in accounts' status (--status-check; 0 = never) and what
	// a client hears before its session is ended (--session-end)
	statusCheck time.Duration
	sessionEnd  blaze.SessionEndNotice
	// the tunnel (tunnel.go): --tunnel off|on|auto, the gateway's port and key folder ("" = --certs); the
	// test lanes' client side (--tunnel-client <gateway host:port>, --tunnel-address, --tunnel-pin or
	// --tunnel-pin-cert)
	tunnel, gatewayKey                                    string
	gatewayPort                                           int
	allowAnyClient                                        bool // --allow-any-client: the gateway lets in any release
	tunnelClient, tunnelAddress, tunnelPin, tunnelPinCert string
	// --tunnel-front <folder> (with --tunnel-client): Start-Client's picker front instead of one tunnel, its server
	// list and trusted keys in <folder>, the login screen's list written into --front-copy
	tunnelFront, frontCopy string
	// --tunnel-away (with --tunnel-client, without --tunnel-front): the one tunnel takes the main server's away messages
	// as Start-Client's path without the front does (picker = off, PREF5); without it the plain client says the version 3
	// hello and its players' games stay home
	tunnelAway bool
	// --limits (auto: on for a public bind or announced address) and the limits themselves (nil = Default())
	limitsMode limits.Mode
	limitsCfg  *limits.Config
	// the website (website.go): --web-port, --web-domain, --web-email, --web-dir, --web-acme-url, --web-proxy,
	// --web-bind
	web websiteConfig
	// the client package (clientpkg.go): --client-package, --client-package-name, --client-package-source
	clientPackage clientPackageConfig
	// quiet writes the log to its file only, not to the console (Hooks.Quiet: Start-Client's server for This PC)
	quiet bool
	// the Discord webhooks (secrets: never logged) and the posts' options (--discord-...)
	discord     discordhook.Settings
	discordNote string // for who still has the old queue message set up ("": nothing to say)
	// the community's Discord events on the website (events.go; the bot token is a secret: never logged)
	events discordevents.Settings

	// REGION1: --region, --host-machine, --agent-tls, --agent-pin (hostmachines.go)
	regions regionFlags

	// ARMY1: Army and Clone Pick's vote (--vote-time; 0 = 30 s) and how long its drawn shapers are shown (--vote-show-time;
	// 0 = 3 s)
	voteTime, voteShowTime time.Duration
}

// broadcastEvery is how often the operator's broadcast file is read (B14).
const broadcastEvery = 2 * time.Second

// contentFile returns the content file of this configuration ("" = none).
func (c config) contentFile() string {
	if c.contentPath != "" {
		return c.contentPath
	}
	if c.dataDir != "" {
		return filepath.Join(c.dataDir, "content.json")
	}
	return ""
}

// openData opens the account store and loads the content file. A missing content file is not an
// error (the server runs without content); a broken one is.
func openData(cfg config) (*store.Store, *content.Content, string, error) {
	st := store.New()
	if cfg.dataDir != "" {
		var err error
		// the SQLite store; its first Open imports an accounts.json of the earlier builds from the same folder
		if st, err = store.Open(filepath.Join(cfg.dataDir, store.FileName)); err != nil {
			return nil, nil, "", err
		}
	}
	file := cfg.contentFile()
	if file == "" {
		return st, nil, "no content", nil
	}
	c, err := content.Load(file)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil, fmt.Sprintf("no content file %s (new accounts get no items; build it with --make-content)", file), nil
	}
	if err != nil {
		st.Close()
		return nil, nil, "", err
	}
	var custom []content.CustomSkin
	var skipped []string
	skinsNote := ""
	if dir := cfg.skins(); dir != "" { // the skin packages' items in shaper select (who owns them: SKINOWN)
		var err error
		if custom, skipped, skinsNote, err = serverSkins(dir, cfg.gmsDir, c); err == nil {
			err = c.AddCustomSkins(custom)
		}
		if err != nil {
			st.Close()
			return nil, nil, "", err
		}
	}
	info := fmt.Sprintf("content %s: %d items, %d shapers", file, len(c.Items), len(c.Shapers))
	if cfg.skins() != "" {
		info += fmt.Sprintf(", %d custom skin(s)", len(custom))
		if len(skipped) > 0 {
			info += fmt.Sprintf(" (left out by the five-skin limit: %s)", strings.Join(skipped, ", "))
		}
		info += "; " + skinsNote
	}
	if len(c.Withheld) > 0 { // content.withheldItems: never granted, sold, listed or dropped
		info += fmt.Sprintf(", %d withheld", len(c.Withheld))
	}
	if c.Old() { // B7a's format: no gem sockets, loot drops or loot tuning (B7c)
		info += fmt.Sprintf(" (format %s: no gem sockets or loot drops; rebuild it with --make-content)", c.Format)
	} else if !c.HasPerkStats() { // D3-perks: a file from before it has no perk stats (shaper select's C0 02)
		info += " (no perk stats: perk pages give no stats in a match; rebuild it with --make-content)"
	} else if !c.HasPictures() { // a file from before the draft board: the board shows the shapers' names only
		info += " (no shaper pictures: a custom game's draft board shows names only; rebuild it with --make-content)"
	} else if !c.HasPerkOutlines() { // LOADWEB1: a file from before it; the website's loadout editor only reads
		info += " (no Spiritstone outlines: the website's loadout editor can't save pages; rebuild it with --make-content)"
	}
	return st, c, info, nil
}

// makeContent builds the content file (--make-content) from an AssetData dump folder, or from a
// game folder (one with game\Data\AssetData.snap, gamecontent.DataDir), which gives the same bytes without
// Python or a dump.
func makeContent(dir, file string) error {
	if file == "" {
		return errors.New("--make-content needs --content or --data")
	}
	build := content.Build
	if gamecontent.IsGameDir(dir) {
		build = gamecontent.Build
	}
	c, err := build(dir)
	if err != nil {
		return err
	}
	if err := c.Write(file); err != nil {
		return err
	}
	ownable := 0 // every inventory item that isn't testing-only (the cosmetics too, which the grant leaves to the rule)
	for _, it := range c.Items {
		if it.ItemType != content.ItemInvalid && !it.TestingOnly {
			ownable++
		}
	}
	fmt.Printf("wrote %s: %d items (%d ownable), %d shapers, %d perks, %d match items, %d loot bags\n",
		file, len(c.Items), ownable, len(c.Shapers), len(c.Perks), len(c.MatchItems), len(c.LootBags))
	return makeArt(dir, file, c) // the icons, portraits and fonts beside it (itemicons.go)
}

func (c config) ports() []int {
	return []int{c.redirectorPort, c.blazePort, c.qosPort, c.httpPort, c.telemetryPort, c.uiPort}
}

// defaultServicePorts are ports()' defaults: a service reached only through the tunnel (--plain off) takes them for a
// port given as 0, since its listener is the gateway's and binds nothing.
var defaultServicePorts = []int{redirector.Port, 10041, 17502, 18080, 9988, uichannel.Port}

// plainOn says whether the services bind their own listeners (--plain on, the default).
func (c config) plainOn() bool { return c.plain != PlainOff }

// hostsBind is the match hosts' GMS address (--gms-bind, else --bind): DGGMS_BIND's host, the GMS logger's, and
// where the tunnel gateway's flows go and leave from.
func (c config) hostsBind() string {
	if c.gmsBind != "" {
		return c.gmsBind
	}
	return c.bind
}

// hostsOn: this configuration runs the match-host manager (local hosts, agents or both).
func (c config) hostsOn() bool {
	return c.gmsDir != "" || c.agentKey != "" || len(c.regions.machines) > 0
}

// printPorts are the TCP ports --print-ports lists: ports(), plus the control port with --gms-dir or
// --agent-key; none in agent mode (it listens on nothing).
func (c config) printPorts() []int {
	ps := c.ports()
	if !c.plainOn() && c.tunnelClient == "" { // the services listen only inside the gateway
		ps = nil
	}
	switch {
	case c.regions.agentTLS != "": // REGION1: the relay, the hosts' control port on loopback
		if c.tunnel == TunnelOn { // REGION5: and its match gateway
			return []int{c.gmsControlPort, c.gatewayPort}
		}
		return []int{c.gmsControlPort}
	case c.agent != "":
		return nil
	case c.tunnelClient != "": // the tunnel's client side listens on the server's ports (as the gateway names them)
		return ps
	case c.hostsOn():
		ps = append(ps, c.gmsControlPort)
	}
	if c.tunnel == TunnelOn { // and the gateway's (auto: only when the public host turns out public)
		ps = append(ps, c.gatewayPort)
	}
	if c.web.port > 0 { // the website
		ps = append(ps, c.web.port)
	}
	return ps
}

// prepareHosts runs once before the first host is started here (gmshost.ExecLauncher.Prepare): the
// launcher event the game needs. Tests replace it.
var prepareHosts = gmshost.LauncherEvent

// checkControlBind validates --gms-control-bind (H2): one IPv4 address, not the wildcard; anything but
// loopback exposes the control port to the network, which only agents need, so it takes --agent-key.
func checkControlBind(bind string, agents bool) error {
	ip := net.ParseIP(bind).To4()
	if ip == nil || ip.IsUnspecified() {
		return fmt.Errorf("--gms-control-bind must be one IPv4 address of this machine: %q", bind)
	}
	if !ip.IsLoopback() && !agents {
		return fmt.Errorf("--gms-control-bind %s puts the control port on the network, which only agents need: add --agent-key (docs/HOST_CONTROL.md, H2)", bind)
	}
	return nil
}

// startHosts starts the match-host manager (C1, --gms-dir; H2, --agent-key): the control listener on
// --gms-control-bind, the launcher for <gms-dir>'s Dawngate.exe (which needs the launcher event,
// gmshost.LauncherEvent) and the agent key.
func startHosts(cfg config, log *logging.Log) (*gmshost.Manager, string, error) {
	if cfg.gmsExternal {
		return nil, "", errors.New("--gms-dir/--agent-key and --gms-external exclude each other")
	}
	controlBind := cfg.gmsControlBind
	if controlBind == "" {
		controlBind = "127.0.0.1"
	}
	if err := checkControlBind(controlBind, cfg.agentKey != ""); err != nil {
		return nil, "", err
	}
	mc := gmshost.Config{Log: log, BindHost: cfg.hostsBind(), GMSHost: cfg.gmsBind,
		HelloTimeout: cfg.gmsTimeouts[0], ReadyTimeout: cfg.gmsTimeouts[1], HeartbeatTimeout: cfg.gmsTimeouts[2]}
	var notes []string
	runner := ""
	if cfg.gmsDir != "" {
		exe, err := gmshost.ResolveExe(cfg.gmsDir)
		if err != nil {
			return nil, "", err
		}
		first, last, err := gmshost.ParsePorts(cfg.gmsPorts)
		if err != nil {
			return nil, "", err
		}
		mc.Pool = gmshost.NewPool(first, last)
		mc.ProbePorts = true // PORTSTUCK: skip a port something holds before the start (an agent's are its own)
		mc.Launcher = &gmshost.ExecLauncher{Path: exe, Args: strings.Fields(cfg.gmsArgs), Prepare: prepareHosts,
			DataDir: cfg.gmsData, Options: cfg.gmsOptions, Runner: gmshost.RunnerFor(cfg.gmsRunner, exe)}
		notes = append(notes, fmt.Sprintf("match hosts %s %s, ports %d-%d", exe, cfg.gmsArgs, first, last))
		if r := gmshost.RunnerFor(cfg.gmsRunner, exe); len(r) > 0 {
			runner = ", hosts run by " + strings.Join(r, " ") // H4a: under Wine off Windows
		}
		if cfg.gmsData != "" {
			notes = append(notes, "host data "+filepath.Join(cfg.gmsData, "<match>"))
		}
		if cfg.gmsOptions != "" {
			notes = append(notes, "host options "+cfg.gmsOptions)
		}
		if cfg.gmsWarm > 0 {
			if cfg.gmsWarm >= last-first+1 {
				return nil, "", fmt.Errorf("--gms-warm %d leaves no port of --gms-ports %s for a game started on demand", cfg.gmsWarm, cfg.gmsPorts)
			}
			mc.Warm = cfg.gmsWarm
			notes = append(notes, fmt.Sprintf("warm pool %d", cfg.gmsWarm))
		}
	}
	if cfg.agentKey != "" {
		key, err := gmshost.ReadAgentKey(cfg.agentKey)
		if err != nil {
			return nil, "", err
		}
		mc.AgentKey = key
		notes = append(notes, "agents with the key in "+cfg.agentKey)
	}
	link, linkNote, err := cfg.linkConfig() // REGION1: host machines through the gateway
	if err != nil {
		return nil, "", err
	}
	if mc.Link = link; linkNote != "" {
		notes = append(notes, linkNote)
	}
	m := gmshost.NewManager(mc)
	if err := m.Listen(net.JoinHostPort(controlBind, strconv.Itoa(cfg.gmsControlPort))); err != nil {
		return nil, "", err
	}
	m.FillWarm() // H1-live: start the warm hosts (--gms-warm)
	return m, strings.Join(notes, ", ") + ", control " + m.Addr() + runner, nil
}

// agentInstance is dgserver in agent mode (H2): only the agent runs.
type agentInstance struct {
	log    *logging.Log
	agent  *gmshost.Agent
	cancel context.CancelFunc
	done   chan struct{}

	gateway   *tunnel.Gateway // REGION5: the match gateway (--tunnel on), nil without
	stopPrune func()          // REGION5: --log-days (nil without)
}

// startAgent starts agent mode (--agent): it registers with the main server's control port and starts
// hosts from --gms-dir on this machine when asked.
func startAgent(cfg config) (*agentInstance, error) {
	if err := checkBind(cfg.bind); err != nil {
		return nil, err
	}
	if cfg.publicHost == "" {
		cfg.publicHost = cfg.bind
	}
	public, err := resolvePublic(cfg.publicHost, cfg.lookup)
	if err != nil {
		return nil, err
	}
	if cfg.agentKey == "" {
		return nil, errors.New("--agent needs --agent-key (the main server's key file)")
	}
	key, err := gmshost.ReadAgentKey(cfg.agentKey)
	if err != nil {
		return nil, err
	}
	if cfg.gmsDir == "" {
		return nil, errors.New("--agent needs --gms-dir (this machine's host copy)")
	}
	exe, err := gmshost.ResolveExe(cfg.gmsDir)
	if err != nil {
		return nil, err
	}
	name := cfg.agentName
	if name == "" {
		if name, err = os.Hostname(); err != nil {
			return nil, err
		}
	}
	ag := &gmshost.Agent{Server: cfg.agent, Key: key, Name: name, BindHost: cfg.hostsBind(), PublicHost: public, Ports: cfg.gmsPorts,
		Build: "dgserver", Launcher: &gmshost.ExecLauncher{Path: exe, Args: strings.Fields(cfg.gmsArgs), Prepare: prepareHosts,
			DataDir: cfg.gmsData, Options: cfg.gmsOptions, Runner: gmshost.RunnerFor(cfg.gmsRunner, exe)}}
	if err := cfg.agentLink(ag); err != nil { // REGION1: --agent-tls
		return nil, err
	}
	if err := ag.Check(); err != nil {
		return nil, err
	}
	log, err := logging.Open(cfg.logDir)
	if err != nil {
		return nil, err
	}
	ag.Log = log
	if cfg.limitsMode.Active(exepatch.IsPublic, cfg.bind, public) {
		// a host machine's match gateway and relay port are public, and each refused connection is a line: the log's
		// limits as on a main server (startLimits)
		log.SetLimits(logging.PublicLimits())
	}
	gw, gwNote, err := matchGateway(cfg, ag, log, public) // REGION5: regions.go
	if err != nil {
		log.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	in := &agentInstance{log: log, agent: ag, cancel: cancel, done: make(chan struct{}), gateway: gw}
	log.Logf("stub", "agent %q for %s: hosts %s %s, ports %s bound on %s, GMS host %s; log %s", name, ag.Server, exe,
		cfg.gmsArgs, cfg.gmsPorts, cfg.hostsBind(), public, log.Path)
	if gwNote != "" {
		log.Logf("stub", "agent %q: %s", name, gwNote)
	}
	if note := in.agentPruning(cfg); note != "" { // REGION5: --log-days on a host machine
		log.Logf("stub", "agent %q: %s", name, note)
	}
	go func() {
		if err := ag.Run(ctx); err != nil {
			log.Logf("stub", "agent: %v", err)
		}
		close(in.done)
	}()
	return in, nil
}

// stop ends the agent (it kills its hosts) and closes the log.
func (in *agentInstance) stop() {
	in.cancel()
	<-in.done
	if in.stopPrune != nil {
		in.stopPrune()
	}
	if in.gateway != nil {
		in.gateway.Close()
	}
	in.log.Log("stub", "stopped")
	in.log.Close()
}

// writeAgentKey writes a new agent key to path (--make-agent-key); an existing file is left alone.
func writeAgentKey(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(gmshost.NewAgentKey() + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// instance is a running server.
type instance struct {
	log       *logging.Log
	listeners []net.Listener
	qosUDP    *net.UDPConn     // QoS probes, on the QoS listener's port number
	gmsUDP    *net.UDPConn     // the GMS address announced in NotifyGameSetup (logged only)
	hosts     *gmshost.Manager // the match hosts (--gms-dir)
	ports     []int            // actual ports, in config order
	// B14: stops the broadcast file's watcher (nil without --broadcast-file)
	stopWatch func()
	ui        *uichannel.Server // the game UI's own channel
	// ONLINECOUNT: stops the players-online count (nil with --online-count off)
	stopCount func()
	// ends the launchers' waiting requests of "Call players" (nil with --call-players off)
	stopCalls func()
	// the served CA modulus's fingerprint (--serve-ca; "" without)
	caFingerprint string
	// the account store, closed after the listeners
	store *store.Store
	// stops the log pruning (--log-days; nil without)
	stopPrune func()
	// the tunnel's gateway (--tunnel on; nil without)
	gateway *tunnel.Gateway
	// the limits (nil = off) and the stop of their minute report. The tunnel gateway takes connections and
	// datagrams through the same limiter by the player's real address: Listener's Admit per accepted
	// connection, before the TLS handshake, AllowTunnelPacket per datagram, before the decryption.
	limits     *limits.Limiter
	stopLimits func()
	// stops the status check of the logged-in accounts (--status-check; nil without)
	stopStatus func()
	// the Discord webhooks (--discord-webhook...; no hook and no goroutine without a URL)
	discord *discordhook.Hooks
	board   *discordBoard // the live message (--discord-webhook-board; nil without)
	// the Discord events' poller (--discord-bot-token with --discord-events-guild and a website; nil without)
	events *discordevents.Poller
	// matches counts the running games with a match host (the "going down" post)
	matches func() int
	// the website (--web-port; nil without)
	website *website
	// the client package (--client-package; nil without)
	clientPackage *clientpkg.Package
	// the services' own listeners are bound (--plain on); false: their ports are only the gateway's (--plain off)
	plain bool
}

// start opens the log, binds every port and starts serving.
func start(cfg config) (*instance, error) {
	if err := checkBind(cfg.bind); err != nil {
		return nil, err
	}
	if cfg.gmsBind != "" {
		if err := checkBind(cfg.gmsBind); err != nil {
			return nil, fmt.Errorf("--gms-bind: %w", err)
		}
	}
	if cfg.publicHost == "" {
		cfg.publicHost = cfg.bind
	}
	public, err := resolvePublic(cfg.publicHost, cfg.lookup)
	if err != nil {
		return nil, err
	}
	if cfg.accounts.LocalTrust && !(net.ParseIP(cfg.bind).IsLoopback() && net.ParseIP(public).IsLoopback()) {
		return nil, fmt.Errorf("--local-trust (no passwords) is only for a server that only this PC reaches: --bind and --public-host must be loopback addresses, not %s and %s", cfg.bind, public)
	}
	cfg.accounts.ThisMachine = thisMachine
	tunnelOn, err := tunnelWanted(cfg.tunnel, public)
	if err != nil {
		return nil, err
	}
	if !cfg.plainOn() && !tunnelOn {
		return nil, errors.New("--plain off needs the tunnel (--tunnel on): without plain listeners the services are reachable only through its gateway")
	}
	publicName := "" // a name given as --public-host, for the log
	if net.ParseIP(cfg.publicHost) == nil {
		publicName = cfg.publicHost
	}
	if cfg.gmsExternal && cfg.gmsPort == 0 {
		return nil, fmt.Errorf("--gms-external needs a fixed --gms-port")
	}
	www := ""
	if cfg.www != "" {
		var err error
		if www, err = filepath.Abs(cfg.www); err != nil {
			return nil, err
		}
	}
	tlsCfg, err := redirector.TLSConfig(cfg.certs)
	if err != nil {
		return nil, err
	}
	var extra []web.Builtin
	caNote := ""
	if cfg.serveCA { // the CA's public modulus for Start-Client.exe on other machines (nothing secret)
		modulus, err := os.ReadFile(filepath.Join(cfg.certs, "ca_modulus.bin"))
		if err != nil {
			return nil, fmt.Errorf("--serve-ca: %w", err)
		}
		if len(modulus) != 128 {
			return nil, fmt.Errorf("--serve-ca: %s has %d bytes, not a CA modulus's 128", filepath.Join(cfg.certs, "ca_modulus.bin"), len(modulus))
		}
		extra = append(extra, web.Builtin{Path: web.CAModulusPath, ContentType: "application/octet-stream", Body: modulus})
		caNote = web.Fingerprint(modulus)
	}
	var pkgLog *logging.Log // the package's lines, once the log is open
	pkg, err := newClientPackage(cfg, tunnelOn, &pkgLog)
	if err != nil {
		return nil, err
	}
	extra = append(extra, web.SitePagesFor(cfg.accounts.Mode, pkg != nil)...) // the login screen's links (sitelinks)
	extra = append(extra, web.VersionPage(version.String()))                  // Start-Client's check of a server without the tunnel
	// the create dialog's maps for a player without the tunnel (a checkout's Start-Client.cmd), as the info hello's
	extra = append(extra, web.MapsPage(tunnel.MapsFact(blaze.OfferedMapTags(cfg.level, cfg.customLevels))),
		web.MapVersionsPage(tunnel.MapVersionsText(offeredVersions(cfg.level, cfg.customLevels, cfg.mapVersions))))
	st, cont, contentInfo, err := openData(cfg)
	if err != nil {
		return nil, err
	}
	skinsFree, err := skinAccess(cfg, cont)
	if err != nil {
		st.Close()
		return nil, err
	}
	econ, err := buildEconomy(cfg, cont, skinsFree) // ECON1: the cosmetics' states, offers and prices
	if err != nil {
		st.Close()
		return nil, err
	}
	// the sign-up mode in force: --signup, or the admin page's choice if --signup is as at the last start; the
	// admin page changes it while the server runs (Policy.Live, shared by Blaze and the website)
	mode, modeNote, err := accounts.StartMode(st, cfg.accounts.Mode, time.Now())
	if err != nil {
		st.Close()
		return nil, fmt.Errorf("the sign-up mode's setting: %w", err)
	}
	cfg.accounts.Live = accounts.NewModeSetting(mode)
	cfg.accounts.NoClaims = true
	// the log last, so a setup error leaves no open log file behind (the listener errors below close it)
	log, err := logging.Open(cfg.logDir)
	if err != nil {
		st.Close()
		return nil, err
	}
	if cfg.quiet {
		log.SetConsole(nil)
	}
	pkgLog = log
	in := &instance{log: log, caFingerprint: caNote, store: st, plain: cfg.plainOn(), clientPackage: pkg}
	limitsNote := startLimits(&cfg, in, public)
	recordNote := matchRecordOption(&cfg)
	for i, p := range cfg.ports() {
		if !in.plain { // only the gateway's listener (startGateway): nothing to bind, the port is a number
			if p == 0 {
				p = defaultServicePorts[i]
			}
			in.ports = append(in.ports, p)
			continue
		}
		var ln net.Listener
		if i == qosListener {
			// QoS serves TCP and UDP on one port
			ln, in.qosUDP, err = listenTCPAndUDP(cfg.bind, p)
		} else {
			ln, err = net.Listen("tcp4", net.JoinHostPort(cfg.bind, strconv.Itoa(p)))
		}
		if err != nil {
			in.close()
			log.Close()
			return nil, err
		}
		name := listenerNames[i]
		ln = in.limits.Listener(ln, name, func(f string, a ...any) { log.Logf(name, f, a...) }) // the limits (nil: ln itself)
		in.listeners = append(in.listeners, ln)
		in.ports = append(in.ports, ln.Addr().(*net.TCPAddr).Port)
	}
	rp, bp, qp, hp, tp := in.ports[0], in.ports[1], in.ports[2], in.ports[3], in.ports[4]
	gp, gmsNote := cfg.gmsPort, "UDP, logged"
	if cfg.hostsOn() {
		if in.hosts, gmsNote, err = startHosts(cfg, log); err != nil {
			in.close()
			log.Close()
			return nil, err
		}
	} else if cfg.gmsExternal {
		gmsNote = "external, announced only"
	} else {
		if in.gmsUDP, err = net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(cfg.hostsBind()), Port: gp}); err != nil {
			in.close()
			log.Close()
			return nil, err
		}
		gp = in.gmsUDP.LocalAddr().(*net.UDPAddr).Port
	}
	rd := &redirector.Server{Log: log, Host: public, BlazePort: bp}
	if in.plain {
		go rd.Serve(tls.NewListener(in.listeners[0], tlsCfg))
	}
	bz := blaze.NewServer(log, public, qp)
	ui := &uichannel.Server{Log: log}
	bz.AttachUI(ui)
	in.ui = ui
	bz.TelemetryPort = tp
	bz.GMSPort = gp
	bz.GMSHost = cfg.gmsBind // "" = the public host
	bz.Store, bz.Content, bz.Policy = st, cont, cfg.policy
	bz.Income = cfg.income              // ECON4
	bz.Reset = cfg.reset                // ECON7
	bz.Hosts = in.hosts                 // nil without --gms-dir: B8's announced GMS port
	wireRegions(cfg, in.hosts, bz, log) // REGION5: regions.go
	bz.MM = matchmaker.New(cfg.mm)
	bz.SkinDropChance = cfg.skinDropChance
	in.matches = func() int { return len(bz.HostedMatches()) }
	newPlayers, newPlayerLines := newPlayersOf(cfg.newPlayers, in.limits != nil) // M47: newplayers.go
	bz.NewPlayers = newPlayers
	bz.MMRefuse = cfg.mmRefuse
	bz.TestLoginErrors = cfg.testLoginErrors
	bz.Accounts = cfg.accounts
	bz.MMBots = cfg.mmBots
	bz.LeaderboardMinGames = cfg.leaderboardMinGames
	bz.LeaderboardActiveGames, bz.LeaderboardActiveDays = cfg.leaderboardActive[0], cfg.leaderboardActive[1]
	bz.RatingLeaderboard = cfg.ratingLeaderboard
	bz.ShowRating = cfg.showRating
	bz.CustomBots = cfg.customBots
	bz.LeftLossAfter = cfg.leftLossAfter
	bz.NoHelloCheck = cfg.noHelloCheck
	bz.CustomAutoStart = cfg.customAutoStart
	bz.TestRefuseStart = cfg.testRefuseStart
	if cfg.testRefuseStart {
		log.Logf("stub", "TEST: each custom game's first start is refused (--test-refuse-start, a test aid)")
	}
	bz.TestRules = cfg.testRules
	if cfg.testRules != nil {
		log.Logf("stub", "TEST: every new custom game starts with the rules %s (--test-rules, a test aid)", rules.Describe(*cfg.testRules))
	}
	// RULES6: the operator's presets and the default lobby start (presets.go)
	lib, defaultRules, presetNotes := loadRulePresets(cfg.rulePresets, cfg.dataDir, cfg.defaultRules)
	bz.RulePresets, bz.DefaultRules = lib, defaultRules
	for _, note := range append(presetNotes, suggestionNotes(lib)...) {
		log.Logf("stub", "%s", note)
	}
	bz.TestRoles = cfg.testRoles
	if len(cfg.testRoles) > 0 {
		log.Logf("stub", "TEST: every custom game's start gives its humans the roles %s in roster order (--test-roles, a test aid)", strings.Join(cfg.testRoles, ","))
	}
	bz.DraftTurn, bz.TestDraft = cfg.draftTurn, cfg.testDraft
	bz.DraftRoleTime, bz.DraftTradeTime = cfg.draftRoleTime, cfg.draftTradeTime
	bz.DraftFixedOrder = cfg.draftFixedOrder
	bz.VoteTime, bz.VoteShowTime = cfg.voteTime, cfg.voteShowTime
	if cfg.draftFixedOrder {
		log.Logf("stub", "TEST: drafts keep the lobby's pick order and team 1 starts (--draft-shuffle=off)")
	}
	if seed := cfg.testRollSeed; seed != 0 {
		bz.RollSeed = func() uint64 { return seed }
		log.Logf("stub", "TEST: every All Random roll and draft has the seed %d (--test-roll-seed, a test aid)", seed)
	}
	if cfg.testDraft > 0 {
		log.Logf("stub", "TEST: the server acts for every drafter %v into each step of every draft: roles, bans and picks, one swap, one trade, ready (--test-draft, a test aid)", cfg.testDraft)
	}
	bz.Level = cfg.level
	bz.CustomLevels = cfg.customLevels
	bz.MapTrust, bz.Release = cfg.mapTrust, version.String()
	bz.MapVersions, bz.ClientMaps = cfg.mapVersions, cfg.clientMaps
	bz.MapServed = cfg.mapServe.served.Serves // MAPED-DIST: the refusals' text names the download
	// MOD4 (blaze/modguard.go): the offered mods, --test-mod's, what each client holds
	bz.Mods, bz.TestMod, bz.ModVersions = cfg.mods, cfg.testMod, cfg.modVersions
	for _, note := range cfg.modNotes {
		log.Logf("stub", "%s", note)
	}
	bz.Halloween = cfg.halloween
	bz.Pause = cfg.pause
	bz.ShaperSelect = cfg.shaperSelect
	bz.SkinsFree = skinsFree
	bz.Economy = econ
	if err := cfg.skinGuard(bz, cont); err != nil { // SKINGUARD: the server's versions, the direct clients
		st.Close()
		return nil, err
	}
	fallbackLine, err := cfg.skinFallback(bz) // SKINFALL1: the host copy's fallback table of the offered skins
	if err != nil {
		st.Close()
		return nil, err
	}
	bz.KillSwitches = cfg.killSwitches
	bz.Limits = in.limits
	bz.SessionEnd = cfg.sessionEnd
	if cfg.statusCheck > 0 && st.Path() != "" { // another process can change the database only on disk
		in.stopStatus = bz.WatchAccountStatus(cfg.statusCheck)
	}
	if cfg.chatRoomsSet {
		bz.SetChatRooms(cfg.chatRooms)
	}
	log.Logf("stub", "chat rooms (ROOMS2): %s", blaze.DescribeChatRooms(bz.ChatRooms()))
	broadcastNote := startBroadcasts(cfg, bz, in)
	if cfg.onlineCount {
		every := cfg.onlineCountEvery
		if every <= 0 {
			every = blaze.DefaultOnlineCountEvery
		}
		in.stopCount = bz.StartOnlineCount(every)
		broadcastNote += fmt.Sprintf("; the players-online count in the marquee (a change pushed at most every %s)", every)
	} else {
		broadcastNote += "; no players-online count"
	}
	qos := web.NewQoS(log, public, in.qosUDP)
	qos.Port = qp // the qosport the replies name without a probe socket (--plain off)
	qos.Limits = in.limits
	if in.plain {
		go bz.Serve(in.listeners[1])
		go ui.Serve(in.listeners[uiListener])
		go qos.Serve(in.listeners[2])
		go qos.ServeUDP()
	}
	httpSrv, tel := &web.HTTP{Log: log, WWW: www, Extra: extra}, &telemetry.Sink{Log: log}
	if cfg.mapServe.served != nil { // MAPED-DIST: the maps it hands out (mapdist.go)
		httpSrv.Maps = cfg.mapServe.served
	}
	if cfg.skinServe.served != nil { // SKINDIST1: the skins it hands out (skindist.go)
		httpSrv.Skins = cfg.skinServe.served
	}
	if cfg.modServed != nil { // MOD6: the mods it hands out (moddist.go)
		httpSrv.Mods = cfg.modServed
	}
	home := homeSourceOf(bz)
	home.discord = cfg.discordInvite
	httpSrv.Home = newHomeCache(homeStatus(home), bz.Now).JSON // HOME1: the home page's live data (home.go)
	if cfg.testHomeJSON != "" {
		httpSrv.Home = testHomeFile(cfg.testHomeJSON, httpSrv.Home)
		log.Logf("stub", "TEST: home.json answered from %s, read at every request (--test-home-json, a test aid)", cfg.testHomeJSON)
	}
	callsNote := "\"Call players\": off"
	if cfg.callPlayers {
		in.stopCalls = bz.StartCallPlayers()
		httpSrv.LauncherListen, httpSrv.LauncherComing = bz.LauncherListen, bz.LauncherComing
		callsNote = "\"Call players\" in custom games' lobbies: on (the launchers listen through the tunnel)"
	}
	log.Log("stub", callsNote)
	httpSrv.LauncherLogin = bz.LauncherCheck                        // M38: the launcher's login check, through the tunnel only
	httpSrv.LauncherRules = launcherRules(cfg.rulesFile, log)       // NP7: the server's rules (rulesfile.go)
	httpSrv.ItemIcons = itemIconsWeb(bz.Content, cfg.contentFile()) // the history page's item icons (itemicons.go)
	log.Logf("stub", "%s", itemIconsNote(httpSrv.ItemIcons, bz.Content))
	cfg.web.loadoutArt = loadoutArtSite(bz.Content, cfg.contentFile()) // LOADWEB4: the loadout editor's pictures (loadoutart.go)
	if cfg.web.loadoutArt != nil {
		bz.LoadoutArt = cfg.web.loadoutArt.URL
	}
	log.Logf("stub", "%s", loadoutArtNote(cfg.web.loadoutArt, bz.Content))
	// MHIST2: the match history's JSON (history.go)
	var hist *history
	if bz.Store != nil {
		hist = newHistory(bz.Store, bz.Content, cfg.historyNames, bz.Now, log.Logf)
		hist.watched = bz.WatchedMatch                             // SPECSTATS: a spectator's review opens the match it watched
		hist.economy, hist.loggedInAt = cfg.economy, bz.LoggedInAt // ECON9: the asking player's own earnings
		httpSrv.History = hist.Serve
		// UNRATEDPROFILE: the Unrated games played until now into the stored profiles, once; before the test aid, whose
		// made-up profiles have theirs
		if rep, err := blaze.RecountUnrated(bz.Store, bz.Content, bz.Now()); err != nil {
			log.Logf("stub", "profiles: the recount of the Unrated games FAILED (profiles as they are): %v", err)
		} else {
			log.Logf("stub", "profiles: Unrated games (UNRATEDPROFILE): %s", rep)
		}
		// SHAPERFIX: the shapers of the modded matches v1.2 stored, once; after the recount, whose mark it needs
		if rep, err := blaze.RepairModShapers(bz.Store, bz.Content, bz.Now()); err != nil {
			log.Logf("stub", "profiles: the repair of the modded matches' shapers (SHAPERFIX) NOT DONE, nothing changed: %v", err)
		} else {
			log.Logf("stub", "profiles: shapers of modded matches (SHAPERFIX): %s", rep)
		}
		if cfg.testHistorySeed != "" { // MHIST3's test aid (historyseed.go)
			if note, err := seedHistory(bz.Store, bz.Content, cfg.testHistorySeed, bz.Now()); err != nil {
				log.Logf("stub", "TEST: --test-history-seed %s: %v", cfg.testHistorySeed, err)
			} else {
				log.Logf("stub", "TEST: match history: %s (--test-history-seed, a test aid)", note)
			}
		}
		// SITEDATA2: the home page's results from the stored history, so a start shows the last games at once
		if n, err := bz.LoadRecentResults(); err != nil {
			log.Logf("stub", "home page: the last results from the match history FAILED (none until a match ends): %v", err)
		} else {
			log.Logf("stub", "home page (SITEDATA2): %d result(s) from the match history", n)
		}
	}
	log.Logf("stub", "match history (MHIST2): games.json and game.json beside the home page, player names %s (--match-history-names)",
		onOff(cfg.historyNames))
	if bz.Store != nil { // RATING1: the ratings from the stored matches, once (after the test aid's made-up ones)
		if rep, err := rating.Seed(bz.Store, bz.Now()); err != nil {
			log.Logf("stub", "skill rating: the seed from the stored matches FAILED (ratings as they are): %v", err)
		} else {
			log.Logf("stub", "skill rating (RATING1): %s", rep)
		}
		// MMR1: the draft and custom ratings from the stored matches, once (a mark of its own; the standard untouched)
		if rep, err := rating.SeedModes(bz.Store, bz.Now()); err != nil {
			log.Logf("stub", "draft and custom ratings: the seed from the stored matches FAILED (ratings as they are): %v", err)
		} else {
			log.Logf("stub", "draft and custom ratings (MMR1): %s", rep)
		}
		for _, line := range resetModRatings(bz.Store, cfg.modResets, cfg.mods, bz.Now()) { // MODRATE (modrating.go)
			log.Logf("stub", "%s", line)
		}
		if cfg.testRating != "" { // RATING2's test aid (testrating.go), after the seed
			if note, err := applyTestRating(bz.Store, cfg.testRating, bz.Now()); err != nil {
				log.Logf("stub", "TEST: --test-rating %s: %v", cfg.testRating, err)
			} else {
				log.Logf("stub", "TEST: skill rating: %s (--test-rating, a test aid)", note)
			}
		}
		if cfg.testPreferred != "" { // PREF3's test aid (testpreferred.go)
			if note, err := applyTestPreferred(bz.Store, cfg.testPreferred, bz.Now()); err != nil {
				log.Logf("stub", "TEST: --test-preferred-region %s: %v", cfg.testPreferred, err)
			} else {
				log.Logf("stub", "TEST: %s (--test-preferred-region, a test aid)", note)
			}
		}
		if cfg.testAdmin != "" { // SYSCHAT's test aid (testadmin.go): refused with the limits on (a public address)
			if note, err := applyTestAdmin(bz.Store, cfg.testAdmin, in.limits != nil, bz.Now()); err != nil {
				log.Logf("stub", "TEST: --test-admin: %v", err)
			} else {
				log.Logf("stub", "TEST: %s (--test-admin, a test aid)", note)
			}
		}
	}
	log.Logf("stub", "leaderboard: %s, at least %d %s (--rating-leaderboard %s, --leaderboard-min-games)", leaderboardNote(cfg.ratingLeaderboard),
		cfg.leaderboardMinGames, leaderboardGames(cfg.ratingLeaderboard), onOff(cfg.ratingLeaderboard))
	log.Logf("stub", "leaderboard activity: %s (--leaderboard-active-games, --leaderboard-active-days)",
		leaderboardActiveNote([2]int{bz.LeaderboardActiveGames, bz.LeaderboardActiveDays}))
	log.Logf("stub", "profile box: %s (--show-rating %s)", profileRatingNote(cfg.showRating, cfg.leaderboardMinGames), onOff(cfg.showRating))
	if pkg != nil {
		httpSrv.Download, cfg.web.download = webDownload(pkg), siteDownload(pkg)
	}
	cfg.web.public = newSiteData(bz, homeStatus(home), hist) // SITEDATA: the website's public JSON (sitedata.go)
	// the Discord events (events.go): made before the website, which serves them; started after the start-up lines
	var eventsNote string
	if in.events, eventsNote, err = openEvents(cfg, func(f string, a ...any) { log.Logf("stub", f, a...) }); err != nil {
		in.close()
		log.Close()
		return nil, err
	}
	if in.events != nil { // never a nil *Poller in the interface
		cfg.web.events = in.events
	}
	log.Logf("stub", "issue tracker (M22): %s", syncIssues(cfg, st, bz.Now()))
	if cfg.web.port > 0 { // the website, before the HTTP port serves (its redirects)
		if in.website, err = startWebsite(cfg, log, st, in.limits, websiteStatus(bz, in.hosts), websiteAdmin(bz),
			bz.EndAccountSessions, public,
			publicName); err != nil {
			in.close()
			log.Close()
			return nil, err
		}
		httpSrv.Redirects = in.website.redirects()
		if pkg != nil { // the HTTP port's Download page goes to the website's (the file itself is served on both)
			httpSrv.Redirects["/"+web.DownloadPagePath] = in.website.url + site.PageDownload
		}
	}
	if in.plain {
		go httpSrv.Serve(in.listeners[3])
		go tel.Serve(in.listeners[4])
	}
	if in.gmsUDP != nil {
		go (&gms.Logger{Log: log, Conn: in.gmsUDP}).Serve()
	}
	tunnelNote := ""
	if tunnelOn {
		if in.gateway, tunnelNote, err = startGateway(cfg, log, in, services{rd: rd, bz: bz, qos: qos, web: httpSrv, tel: tel, ui: ui}, gp); err != nil {
			in.close()
			log.Close()
			return nil, err
		}
	}

	serving := ""
	if www != "" {
		serving = " serving " + www
	}
	if caNote != "" {
		serving += fmt.Sprintf(" and the CA modulus at /%s (fingerprint %s, --serve-ca)", web.CAModulusPath, caNote)
	}
	h := cfg.bind
	if in.plain {
		log.Logf("stub", "redirector on %s:%d (TLS), Blaze on %s:%d, QoS on %s:%d (HTTP, UDP), HTTP (CDN/crash) on %s:%d%s, "+
			"telemetry on %s:%d, GMS (%s) on %s:%d; log %s", h, rp, h, bp, h, qp, h, hp, serving, h, tp, gmsNote, cfg.hostsBind(), gp, log.Path)
	} else {
		log.Logf("stub", "no plain listeners (--plain off): redirector %d, Blaze %d, QoS %d (HTTP, UDP), HTTP (CDN/crash) %d%s and "+
			"telemetry %d only through the tunnel's gateway; GMS (%s) on %s:%d; log %s", rp, bp, qp, hp, serving, tp, gmsNote,
			cfg.hostsBind(), gp, log.Path)
	}
	for _, note := range addressNotes(cfg.bind, public, publicName) { // A5; none in the default setup
		log.Log("stub", note)
	}
	if in.gateway != nil {
		log.Log("stub", in.gateway.Describe()+tunnelNote)
	}
	log.Logf("stub", "version %s (a player's Start-Client needs the same one; the tunnel's info hello and /%s answer it)",
		version.String(), web.VersionPath)
	if in.website != nil {
		log.Log("stub", in.website.note)
	}
	if pkg != nil && in.gateway != nil {
		log.Log("stub", startClientPackage(pkg, cfg, in.gateway))
	}
	accounts := "accounts in memory only"
	if st.Path() != "" {
		accounts = fmt.Sprintf("accounts in %s (%s)", st.Path(), st.Info())
	}
	p := cfg.policy
	testNote := ""
	if p.SpentElsewhere {
		testNote = "; TEST: every purchase finds its balance spent elsewhere (--test-spent-elsewhere)"
	}
	log.Logf("stub", "%s; %s; new accounts: %s owned, EC %d, PC %d; FTUE done for all: %v; perk pages: %d%s%s%s", accounts, contentInfo,
		p.Owned, p.StartEC, p.StartPC, p.FTUEDone, p.PerkPages, startPagesNote(p), blaze.ShaperPagesNote(bz.Content, p.ShaperPages), testNote)
	if cfg.income.Enabled { // ECON4 (income.go)
		log.Logf("stub", "%s", describeIncome(cfg.income))
		log.Logf("stub", "%s", describeSkinDrops(cfg.skinDropChance, cfg.income.PracticeFactor))
	}
	for _, line := range newPlayerLines { // M47 (newplayers.go)
		log.Logf("stub", "%s", line)
	}
	if cfg.economy { // ECON7 (reset.go): the switch's state and the gift
		log.Logf("stub", "economy reset: %s", cfg.reset.Describe())
	}
	mmNotes := ""
	if cfg.hostsOn() { // B10d: only a match host can fill the seats
		if cfg.mmBots {
			mmNotes = "; bots in the open seats"
		} else {
			mmNotes = "; open seats stay empty (--mm-bots=false)"
		}
	}
	if cfg.mmRefuse {
		mmNotes += "; every request refused (--mm-refuse, a test aid)"
	}
	if len(cfg.testLoginErrors) > 0 {
		log.Logf("stub", "TEST: the first %d logins answered with the errors %s (--test-login-errors, a test aid)",
			len(cfg.testLoginErrors), describeLoginErrors(cfg.testLoginErrors))
	}
	log.Logf("stub", "PvP matchmaking: %s%s", bz.MM.Config(), mmNotes)
	for _, note := range append(append(append([]string(nil), cfg.mapsNotes...), cfg.mapVersionNotes...), append(cfg.mapServe.notes, cfg.skinServe.notes...)...) {
		log.Logf("stub", "%s", note)
	}
	if len(cfg.clientMaps) > 0 {
		log.Logf("stub", "TEST: the installed maps of clients without the tunnel (--client-maps, a test aid): %s",
			describeClientMaps(cfg.clientMaps))
	}
	if cfg.level != "" {
		log.Logf("stub", "hosted level: %s (LevelId %d = %#08x; --map)", cfg.level, blaze.LevelAssetID(cfg.level),
			blaze.LevelAssetID(cfg.level))
	}
	if len(cfg.customLevels) > 0 {
		log.Logf("stub", "custom games may pick the maps %s by a name tag (--custom-maps)", describeCustomLevels(cfg.customLevels))
	}
	for _, note := range levelArchiveNotes(cfg) {
		log.Logf("stub", "%s", note)
	}
	if note := mapCheckNote(cfg); note != "" {
		log.Logf("stub", "%s", note)
	}
	if cfg.hostsOn() || cfg.shaperSelect.On {
		log.Logf("stub", "shaper select (D3-live): %s", cfg.shaperSelect.Describe())
	}
	if n := len(cont.CustomSkinItems()); n > 0 {
		log.Logf("stub", "custom skins: %d; who owns them: %s", n, skinsFree.Describe())
		log.Logf("stub", "%s", bz.DescribeSkinGuard())
		if fallbackLine != "" {
			log.Logf("stub", "%s", fallbackLine)
		}
	}
	if !cont.Empty() || cfg.economy || cfg.storeFile != "" {
		log.Logf("stub", "skin economy: %s", econ.Describe())
		for _, note := range econ.Notes() {
			log.Logf("stub", "skin economy: %s", note)
		}
	}
	if cfg.hostsOn() || cfg.halloween {
		log.Logf("stub", "Halloween decoration (HOLIDAY1): %s", describeHalloween(cfg.halloween))
	}
	if cfg.hostsOn() {
		log.Logf("stub", "pause (PAUSE1): %s", cfg.pause.Describe())
	}
	log.Logf("stub", "system messages (B14): kill switches %s; %s", blaze.DescribeKillSwitches(cfg.killSwitches), broadcastNote)
	log.Logf("stub", "logins (PH2): %s%s; %s; %s", describeSignup(cfg.accounts), modeNote, startPruning(cfg, in),
		describeSessionEnd(cfg, in.stopStatus != nil))
	log.Logf("stub", "limits (PH6): %s", limitsNote)
	log.Logf("stub", "match recorder (MATCHREC): %s", recordNote)
	if in.discord, err = discordhook.Open(cfg.discord, discordhook.Options{Logf: func(f string, a ...any) { log.Logf("stub", f, a...) },
		UserAgent: "OpenDawngate-Server/" + version.String()}); err != nil {
		in.close()
		log.Close()
		return nil, err
	}
	log.Log("stub", in.discord.Describe())
	if cfg.discordNote != "" {
		log.Log("stub", cfg.discordNote)
	}
	log.Log("stub", "discord events: "+eventsNote)
	in.events.Start()
	var draw func(blaze.ResultImage) ([]byte, error)
	if in.discord.Hook(discordhook.Result) != nil { // DISCORD4b: the image style's renderer
		var drawNote string
		if draw, drawNote = resultImage(cfg.discord, cfg.contentFile()); drawNote != "" {
			log.Log("stub", drawNote)
		}
	}
	bz.SetResultPosts(blaze.ResultPosts{Hook: in.discord.Hook(discordhook.Result), Settings: cfg.discord, Image: draw})
	in.board = startBoard(cfg.dataDir, in.discord.Hook(discordhook.Board), cfg.discord, boardSourceOf(bz), log)
	return in, nil
}

// DefaultStatusCheck is --status-check's default.
const DefaultStatusCheck = 5 * time.Second

// describeSessionEnd is the part of the logins' start-up line.
func describeSessionEnd(cfg config, checking bool) string {
	s := "a disabled, banned or deleted account's game session ends at once on the admin page and the website"
	if checking {
		s += fmt.Sprintf(", within %s after --account-status (status check)", cfg.statusCheck)
	} else {
		s += ", after --account-status only at its next login (no status check)"
	}
	if cfg.sessionEnd != blaze.SessionEndDisconnected {
		s += fmt.Sprintf(" (TEST: --session-end %s)", cfg.sessionEnd)
	}
	return s
}

// thisMachine reports whether a login's source address is this machine's own: a loopback address or one of its
// interfaces' (accounts.Policy.ThisMachine: only this machine gives an account This PC made without a password its
// first password).
func thisMachine(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	a = a.Unmap()
	if a.IsLoopback() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, ia := range addrs {
		if n, ok := ia.(*net.IPNet); ok {
			if own, ok := netip.AddrFromSlice(n.IP); ok && own.Unmap() == a {
				return true
			}
		}
	}
	return false
}

// describeSignup is the sign-up policy for the start-up line.
func describeSignup(p accounts.Policy) string {
	if p.LocalTrust {
		return "no passwords (--local-trust, a server only this PC reaches): any login name logs in with any password, none is checked or stored"
	}
	s := "passwords checked (argon2id hashes); sign-up " + p.CurrentMode().String()
	switch p.CurrentMode() {
	case accounts.Open:
		s += ": a new login name makes an account at its first login"
		if p.SignupsPerAddress > 0 {
			s += fmt.Sprintf(", at most %d a day per public address", p.SignupsPerAddress)
		}
		s += "; an account without a password takes its next login's"
	case accounts.Invite:
		s += ": new accounts only with an invite code (--make-invite), not from the game's login"
	case accounts.Closed:
		s += ": only the operator makes accounts (--create-account)"
	}
	if d := p.TokenDays(); d > 0 {
		s += fmt.Sprintf("; the launcher's kept logins live %d days from their last use (--login-token-days)", d)
	} else {
		s += "; no kept logins (--login-token-days 0)"
	}
	return s
}

// startPruning applies --log-days now and every pruneEvery until the instance closes; it returns the log's note.
func startPruning(cfg config, in *instance) string {
	if cfg.logDays <= 0 {
		return "logs kept (no --log-days)"
	}
	note := fmt.Sprintf("logs older than %d days deleted (--log-days; now: %s)", cfg.logDays,
		describeRemoved(pruneLogs(cfg.logDir, cfg.gmsData, cfg.logDays, time.Now())))
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(pruneEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if removed := pruneLogs(cfg.logDir, cfg.gmsData, cfg.logDays, time.Now()); len(removed) > 0 {
					in.log.Logf("stub", "--log-days %d: %s", cfg.logDays, describeRemoved(removed))
				}
			}
		}
	}()
	in.stopPrune = func() { close(stop); <-done }
	return note
}

// listenerNames are cfg.ports()'s listeners in order (the log tags of their limits lines).
var listenerNames = []string{"redirector", "blaze", "qos", "http", "telemetry", "uichannel"}

// qosListener is QoS's index in config.ports and listenerNames.
const qosListener = 2

// uiListener is the UI channel's index in config.ports and listenerNames.
const uiListener = 5

// listenTCPAndUDP binds TCP and UDP on one port of bind (an IPv4 address; with port 0, tests: past Windows' excluded
// port ranges, tunnel.ListenTCPAndUDP).
func listenTCPAndUDP(bind string, port int) (net.Listener, *net.UDPConn, error) {
	tln, udp, err := tunnel.ListenTCPAndUDP(net.ParseIP(bind), port)
	if err != nil {
		return nil, nil, err
	}
	return tln, udp, nil
}

// limitsReportEvery is how often the limits' refusals are summed up in the log.
const limitsReportEvery = time.Minute

// startLimits makes the limiter when --limits says so (auto = a public bind or announced address), asks the match
// hosts for theirs ([host] net_limits=1, after the operator's --gms-options, which win) and starts the minute report.
// It returns the start-up line's note.
func startLimits(cfg *config, in *instance, public string) string {
	if !cfg.limitsMode.Active(exepatch.IsPublic, cfg.bind, public) {
		if cfg.limitsMode == limits.Off {
			return "off (--limits off)"
		}
		return "off (loopback and LAN addresses; --limits on forces them)"
	}
	lc := limits.Default()
	if cfg.limitsCfg != nil {
		lc = *cfg.limitsCfg
	}
	in.limits = limits.New(lc, nil)
	if in.log != nil {
		in.log.SetLimits(logging.PublicLimits())
	}
	// no address of dgserver's own is exempt (an earlier build had exempted --bind as the tunnel gateway's source). A
	// tunnelled player's streams and datagrams reach the services in process with the player's real address
	// (tunnel.Addr.Peer, Blaze's Conn.Addr), and the gateway limits them by it before the TLS handshake and before a
	// datagram is decrypted (startGateway). The match hosts do see every tunnelled player at --bind (the gateway's flow
	// sockets), so they keep their per-IP rules off for it (net_limit_shared_ips).
	if cfg.hostsOn() {
		cfg.gmsOptions = withOption(cfg.gmsOptions, "net_limits", "1")
		cfg.gmsOptions = withOption(cfg.gmsOptions, "net_limit_shared_ips", cfg.hostsBind())
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(limitsReportEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if r := in.limits.TakeReport(); r != "" {
					in.log.Logf("stub", "limits: last minute %s", r)
				}
			}
		}
	}()
	var once sync.Once
	in.stopLimits = func() { once.Do(func() { close(stop); <-done }) }
	why := "--limits on"
	if cfg.limitsMode == limits.Auto {
		why = "a public address"
	}
	hostNote := ""
	if cfg.hostsOn() {
		hostNote = "; match hosts net_limits=1, net_limit_shared_ips=" + cfg.hostsBind() + " (the tunnel gateway's flows)"
	}
	return fmt.Sprintf("on (%s): %s; tunnelled players by their real address (the gateway's connections, datagrams "+
		"and sessions, Blaze's logins)%s", why, lc.Describe(), hostNote)
}

// withOption appends key=value to a "key=value;..." option string unless the key is there already (the host takes the
// first of a key, so the operator's own value would win anyway; this keeps the start-up line honest).
func withOption(options, key, value string) string {
	for _, kv := range strings.Split(options, ";") {
		if k, _, ok := strings.Cut(kv, "="); ok && strings.EqualFold(strings.TrimSpace(k), key) {
			return options
		}
	}
	if strings.TrimSpace(options) == "" {
		return key + "=" + value
	}
	return strings.TrimRight(options, "; ") + ";" + key + "=" + value
}

// startBroadcasts sets up the broadcast messages (B14): the one from --broadcast and, with --broadcast-file, the
// operator's file, read now and every broadcastEvery by a watcher that in.close stops. It returns the log's note.
func startBroadcasts(cfg config, bz *blaze.Server, in *instance) string {
	if cfg.broadcastFlags == 0 {
		cfg.broadcastFlags = blaze.DefaultBroadcastFlags
	}
	static, notes := blaze.ParseBroadcasts(cfg.broadcast, cfg.broadcastFlags)
	for _, n := range notes {
		bz.Log.Logf("stub", "--broadcast: %s", n)
	}
	switch {
	case cfg.broadcastFile != "":
		in.stopWatch = bz.WatchBroadcasts(cfg.broadcastFile, static, cfg.broadcastFlags, broadcastEvery)
		return fmt.Sprintf("broadcasts: %d from --broadcast, then the lines of %s (read every %s; edit it to announce, delete it to stop)",
			len(static), cfg.broadcastFile, broadcastEvery)
	case len(static) > 0:
		bz.SetBroadcasts(static)
		return fmt.Sprintf("broadcasts: %d from --broadcast", len(static))
	}
	return "no broadcasts"
}

func (in *instance) close() {
	if in.stopWatch != nil {
		in.stopWatch()
	}
	if in.stopCount != nil {
		in.stopCount()
	}
	if in.stopCalls != nil { // before the gateway: a waiting launcher gets its answer
		in.stopCalls()
	}
	if in.gateway != nil {
		in.gateway.Close()
	}
	if in.ui != nil {
		in.ui.Close()
	}
	if in.website != nil {
		in.website.close()
	}
	if in.stopPrune != nil {
		in.stopPrune()
	}
	if in.stopLimits != nil {
		in.stopLimits()
	}
	if in.stopStatus != nil {
		in.stopStatus()
	}
	in.board.end(false)
	in.discord.Close(0) // the "going down" post had its flush before (Run)
	in.events.Close()
	if in.hosts != nil {
		in.hosts.Close() // kills running hosts
	}
	for _, ln := range in.listeners {
		ln.Close()
	}
	if in.qosUDP != nil {
		in.qosUDP.Close()
	}
	if in.gmsUDP != nil {
		in.gmsUDP.Close()
	}
	if in.store != nil {
		in.store.Close() // a request still running gets an error from the store; nothing half-written (one transaction each)
	}
}

// stop closes the listeners and the log.
func (in *instance) stop() {
	in.close()
	in.log.Log("stub", "stopped")
	in.log.Close()
}

// besideBin returns server\<name> for a binary in server\bin.
func besideBin(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return name
	}
	return filepath.Join(filepath.Dir(exe), "..", name)
}

// Main runs dgserver with its command-line arguments (without the program name) and returns the exit code.
func Main(args []string) int { return Run(args, Hooks{}) }

// Run is Main with hooks (Start-Server.exe's).
func Run(args []string, h Hooks) int {
	fs := flag.NewFlagSet("dgserver", flag.ContinueOnError)
	cfg := config{redirectorPort: redirector.Port}
	fs.StringVar(&cfg.bind, "bind", "127.0.0.1", "IPv4 address every listener binds (A5: a LAN address for clients on other machines)")
	fs.StringVar(&cfg.publicHost, "public-host", "127.0.0.1", "IPv4 address or name handed to clients: redirector reply, QoS ping site, telemetry, GMS address (A5)")
	host := fs.String("host", "", "shorthand for --bind and --public-host with the same address")
	fs.IntVar(&cfg.blazePort, "blaze-port", 10041, "Blaze port (plain TCP)")
	fs.IntVar(&cfg.qosPort, "qos-port", 17502, "QoS ping-site port announced in preAuth")
	fs.IntVar(&cfg.httpPort, "http-port", 18080, "HTTP port; must match patch_config.py --http-port")
	fs.IntVar(&cfg.uiPort, "ui-port", uichannel.Port, "the game UI's own channel, TCP (package uichannel); the movies' dgchannel.json names it")
	fs.IntVar(&cfg.telemetryPort, "telemetry-port", 9988, "telemetry port; must match patch_config.py --telemetry-port")
	fs.IntVar(&cfg.gmsPort, "gms-port", blaze.GMSPort, "UDP port of the GMS address announced in NotifyGameSetup (logged only)")
	fs.BoolVar(&cfg.gmsExternal, "gms-external", false, "announce --gms-port without binding it; another process serves the GMS")
	fs.StringVar(&cfg.gmsDir, "gms-dir", "", `start a match host per game from this host copy's Dawngate.exe (C1; e.g. client\run_854_server); default: announce --gms-port`)
	fs.StringVar(&cfg.gmsArgs, "gms-args", "-multipleInstances", "command line of the match hosts (-multipleInstances: no single-instance mutex, so a host runs beside a client)")
	fs.StringVar(&cfg.gmsPorts, "gms-ports", gmshost.DefaultPorts, "UDP port pool of the match hosts (one per running match)")
	fs.StringVar(&cfg.gmsData, "gms-data", "", `give each match host its own data folder <dir>\<match id> (DGGMS_DATA: its dgsim.log, AppData, Documents; its stdout in stdout.txt there); default: the DLL's <game dir>\host\<match id>`)
	fs.IntVar(&cfg.gmsWarm, "gms-warm", 0, "keep this many idle match hosts ready on this machine (H1-live warm pool; each holds a port of --gms-ports); 0 = start a host per game")
	fs.StringVar(&cfg.gmsRunner, "gms-runner", "auto", `what runs the match hosts' Dawngate.exe: "auto" (the exe itself on Windows, "wine" elsewhere for a .exe), "none", or a command line such as "/opt/wine-stable/bin/wine"`)
	fs.StringVar(&cfg.gmsOptions, "gms-options", "", `DGGMS_OPTIONS for the match hosts: "key=value;..." over the host copy's dgsim.ini [host] keys (development runs)`)
	fs.IntVar(&cfg.gmsControlPort, "gms-control-port", gmshost.DefaultControlPort, "TCP port of the control channel the match hosts (and agents) dial (JSON Lines)")
	fs.StringVar(&cfg.gmsControlBind, "gms-control-bind", "127.0.0.1", "IPv4 address the control port binds; a LAN address only for agents on other machines (needs --agent-key; H2)")
	fs.StringVar(&cfg.agentKey, "agent-key", "", "agent key file (H2): a main server takes agents that know it; in agent mode, the key to register with")
	fs.StringVar(&cfg.agent, "agent", "", "agent mode (H2): register with the main server's control port at this address (IP:port) and start match hosts from --gms-dir here")
	addRegionFlags(fs, &cfg.regions) // REGION1
	fs.StringVar(&cfg.agentName, "agent-name", "", "agent mode: this host machine's name in the main server's log (default: the computer name)")
	makeAgentKey := fs.String("make-agent-key", "", "write a new random agent key to this file (not overwritten if it exists), then exit")
	fs.DurationVar(&cfg.gmsTimeouts[0], "gms-hello-timeout", gmshost.DefaultHelloTimeout, "kill a match host without hello after this")
	fs.DurationVar(&cfg.gmsTimeouts[1], "gms-ready-timeout", gmshost.DefaultReadyTimeout, "kill a match host without gameReady this long after createGame")
	fs.DurationVar(&cfg.gmsTimeouts[2], "gms-heartbeat-timeout", gmshost.DefaultHeartbeatTimeout, "kill a ready match host silent for this long")
	fs.StringVar(&cfg.www, "www", "", "serve files from this directory on the HTTP port (default: built-in answers, else 404)")
	fs.StringVar(&cfg.certs, "certs", besideBin("certs"), "folder with server_cert.pem and server_key.pem")
	fs.StringVar(&cfg.logDir, "log", besideBin("logs"), "log folder")
	fs.StringVar(&cfg.dataDir, "data", besideBin("data"), `data folder: accounts.db (accounts, player content; an accounts.json of earlier builds is imported at the first start) and content.json; "" = accounts in memory only`)
	fs.StringVar(&cfg.contentPath, "content", "", `content file (default <data>\content.json)`)
	makeContentDir := fs.String("make-content", "", `build the content file from this AssetData dump folder (re/scripts/assetdata.py dump) or game folder (the one with game\Data\AssetData.snap), then exit`)
	writeWWW := fs.String("write-www", "", "write the built-in web answers under this folder at the paths the client requests (for --www), then exit")
	cfg.policy = blaze.DefaultPolicy()
	fs.StringVar(&cfg.policy.Owned, "owned", cfg.policy.Owned, `inventory of new accounts: "all" or "starter"`)
	startEC := fs.Uint("start-ec", uint(cfg.policy.StartEC), "earned currency (Destiny) of new accounts")
	startPC := fs.Uint("start-pc", uint(cfg.policy.StartPC), "paid currency (Waypoints) of new accounts")
	fs.BoolVar(&cfg.policy.FTUEDone, "ftue-done", cfg.policy.FTUEDone, "every account is past the first-time-user (Practice-only) gate (the default; kept for old command lines)")
	ftueRequired := fs.Bool("ftue-required", false, "the original's first-time-user gate: a new account sees the Practice-only screen until its FTUE flag is set (off by default)")
	cfg.income = blaze.DefaultIncome()
	fs.Float64Var(&cfg.income.PerMinute, "waypoints-per-minute", cfg.income.PerMinute, "Waypoints a finished game pays per match minute (with the economy on)")
	fs.Float64Var(&cfg.income.MinutesCap, "waypoints-minutes-cap", cfg.income.MinutesCap, "the most match minutes a game's Waypoints pay for")
	fs.Float64Var(&cfg.income.Win, "waypoints-win", cfg.income.Win, "Waypoints a won game adds")
	fs.Float64Var(&cfg.income.FirstWin, "waypoints-first-win", cfg.income.FirstWin, "Waypoints the first win of the UTC day adds")
	fs.Float64Var(&cfg.income.PracticeFactor, "waypoints-practice-factor", cfg.income.PracticeFactor, "the factor of a game's Waypoints without players on both teams, or in a practice, bots, unrated or rules game (0 to 1)")
	fs.Float64Var(&cfg.income.MinMinutes, "waypoints-min-minutes", cfg.income.MinMinutes, "a game shorter than this many minutes pays no Waypoints")
	cfg.newPlayers = blaze.DefaultNewPlayers()
	fs.IntVar(&cfg.newPlayers.Games, "new-player-games", cfg.newPlayers.Games, "an account with fewer full 5v5 matches (ten humans, no bots, played to the end) than this is new: the custom game lobby shows it, and the others agree to the new-player rule before the start (0 = off)")
	fs.Float64Var(&cfg.newPlayers.Bonus, "waypoints-new-player", cfg.newPlayers.Bonus, "the bonus of a full 5v5 with a new player, as a multiple of the match's own Waypoints (0 = none; with --new-player-games and the economy on)")
	fs.IntVar(&cfg.newPlayers.TestFullMatch, "test-full-match", 0, "test aid: a match with at least this many humans counts as a full 5v5 for --new-player-games, bots allowed (0 = off); refused with the limits on (a public address)")
	dailyCap := fs.Uint("waypoints-daily-cap", 0, "the most Waypoints an account gets from games per UTC day (0 = no cap)")
	fs.Float64Var(&cfg.skinDropChance, "skin-drop-chance", blaze.DefaultSkinDropChance, "a finished game's chance (0 to 1, 0 = off) of a ward skin the player doesn't own in the post-game's loot, with the economy on; times the practice factor in a practice, bots, unrated or rules game")
	cfg.reset = blaze.DefaultEconomyReset()
	fs.BoolVar(&cfg.reset.Enabled, "economy-reset", false, "the one-time reset of the accounts made before the economy (only with --economy on): at its next login each loses its shipped shaper skins and ward skins that aren't everyone's and its saved choices of them, and gets the gift in Waypoints, once; back up the database first")
	resetGift := fs.Uint("economy-reset-gift", blaze.DefaultResetGift, "the reset's gift in Waypoints (with --economy-reset)")
	resetPerGame := fs.Uint("economy-reset-gift-per-game", blaze.DefaultResetPerGame, "the reset's gift for each finished game the account has in the match history, practice games too (with --economy-reset)")
	resetGamesCap := fs.Uint("economy-reset-gift-games-cap", blaze.DefaultResetGamesCap, "the most the reset's per-game gift pays (with --economy-reset)")
	perkPages := fs.Uint("perk-pages", uint(cfg.policy.PerkPages), "the most perk pages an account can have (the loadout page's STCK; B7c)")
	startPages := fs.Uint("start-pages", uint(cfg.policy.StartPages), "the perk pages every account has without buying one, given at login (ALLPAGES); 0 = all of them (--perk-pages), 1 = the original's single first page with more to buy in the store")
	shaperPages := fs.Int("shaper-pages", blaze.DefaultShaperPages, "the perk pages each shaper has of its own, beside the shared ones (M45); 0 = none")
	fs.BoolVar(&cfg.policy.SpentElsewhere, "test-spent-elsewhere", false, "test aid (B7c-live): every purchase finds its currency's balance spent elsewhere (set to 0) and is refused for insufficient funds")
	cfg.mm = blaze.DefaultMatchmaking()
	fs.IntVar(&cfg.mm.TeamSize, "mm-team-size", cfg.mm.TeamSize, "PvP matchmaking: players per team (1 = 1v1 ... 5 = 5v5)")
	fs.IntVar(&cfg.mm.MinPlayers, "mm-min-players", cfg.mm.MinPlayers, "PvP matchmaking: fewest players a match starts with once --mm-fill-after has passed (the empty slots get bots, --mm-bots)")
	fs.DurationVar(&cfg.mm.FillAfter, "mm-fill-after", cfg.mm.FillAfter, "PvP matchmaking: how long the oldest player waits for full teams before a smaller match starts")
	fs.DurationVar(&cfg.mm.FillExtend, "mm-fill-extend", cfg.mm.FillExtend, "PvP matchmaking: the least time a smaller match still waits after a player (session) joins it; a join with less left sets the rest to this, it does not add up (0 = no extension)")
	fs.DurationVar(&cfg.mm.MaxWait, "mm-max-wait", 0, "PvP matchmaking: the longest a player waits in the queue before it gives up (SESSION_TIMED_OUT; 0 = the client's 3 h)")
	testLoginErrors := fs.String("test-login-errors", "", "test aid: comma-separated 16-bit error codes (hex 0x.. or decimal); the n-th login gets the n-th as its error reply (0 = answered as usual), later logins are answered as usual; e.g. 0x0C,0x4072,0")
	fs.StringVar(&cfg.testHistorySeed, "test-history-seed", "", "test aid: N[:<login name>[|<password>]]: an empty match history gets N made-up matches of every game type at the start (the login's account in every one, made when missing and given the password, default dawngate1, when it has none), for looking at the history page")
	fs.StringVar(&cfg.testRating, "test-rating", "", "test aid: <login name>=<rating>[:<type>][,...]: each account (made without a password when missing) gets this skill rating at the start, after the seed from the stored matches; the type is standard (the default), draft, custom or a mod's board mod:<id>")
	fs.StringVar(&cfg.testPreferred, "test-preferred-region", "", "test aid: <login name>[|<password>]=<region>[,...]: each account (made with that password when missing) gets this Preferred Region stored at the start, as the play screen's region.set would")
	fs.StringVar(&cfg.testAdmin, "test-admin", "", "test aid: <login name>[|<password>]: the account (made with that password when missing; default dawngate1) gets the admin role at the start, for the website's /admin page; refused with the limits on (a public address)")
	fs.StringVar(&cfg.testHomeJSON, "test-home-json", "", "test aid: answer the home page's home.json with this file's bytes, read anew at every request (the live data while it can't be read)")
	fs.BoolVar(&cfg.mmRefuse, "mm-refuse", false, "PvP matchmaking test aid: refuse every startMatchmaking (GAMEMANAGER_ERR_INVALID_MATCHMAKING_CRITERIA)")
	fs.BoolVar(&cfg.mmBots, "mm-bots", true, "PvP matchmaking with match hosts: a game that starts with open seats (after --mm-fill-after) gets bots in them, up to --mm-team-size a team (B10d); --mm-bots=false leaves them empty")
	discordOpts := addDiscordFlags(fs)
	eventsOpts := addEventsFlags(fs)
	fs.IntVar(&cfg.leaderboardMinGames, "leaderboard-min-games", blaze.LeaderboardMinGames, "the main menu's Leaderboard lists the accounts with at least this many rated games (with --rating-leaderboard off: PvP and custom games; the screen says 10)")
	fs.IntVar(&cfg.leaderboardActive[0], "leaderboard-active-games", blaze.LeaderboardActiveGamesDefault, "the main menu's Leaderboard lists only the accounts with at least this many rated games of any type (balanced PvP and custom games; Standard, Draft and Custom together) in the last --leaderboard-active-days days, on every board and with --rating-leaderboard off too; the ratings are never changed by it; 0 = no such rule (the screen's text says 3)")
	fs.IntVar(&cfg.leaderboardActive[1], "leaderboard-active-days", blaze.LeaderboardActiveDaysDefault, "the days (UTC, today included) in which --leaderboard-active-games counts rated games, 1 to 3650 (the screen's text says 28)")
	ratingBoard := fs.String("rating-leaderboard", "on", `the main menu's Leaderboard ranks by skill rating from balanced PvP and custom games (on), or by the wins of every PvP and custom game (off); the ratings are kept either way`)
	showRating := fs.String("show-rating", "on", `players see their own skill rating in the main menu's profile box once they have --leaderboard-min-games rated games (on), or no rating (off); the ratings are kept either way`)
	level := fs.String("map", blaze.HostedLevel, "the map every hosted game loads: SM_Map_v5 (the game's map) or MM_Map_v3 (the cut one-lane map; every player's copy and the host copy need its zz_MM_Map_v3.snap) or a map of --maps, by its name or tag; a custom game's name tag may pick another (--custom-maps)")
	fs.StringVar(level, "level", blaze.HostedLevel, "the same as --map")
	fs.StringVar(&cfg.mapsDir, "maps", "", "a folder of map packages (a sub-folder with map.json each) this server may host besides SM_Map_v5 and MM_Map_v3, by --map and --custom-maps with their names or tags; every player's copy and the host copy need each map's archive, which their setup compiles from the same folder")
	cfg.mapServe.flags(fs)  // MAPED-DIST: --serve-maps, --serve-maps-max-mb
	cfg.skinServe.flags(fs) // SKINDIST1: --serve-skins, --serve-skins-max-mb
	trustMaps := fs.String("trust-maps", "none", "the players without the tunnel who may play a map beside SM_Map_v5 (MM_Map_v3), and a mod: none (the server can't check their copies; they can't join or queue for its games, and their own games play on SM_Map_v5 and without the mod), all, or comma-separated addresses and networks (192.168.1.7,10.0.0.0/8); through the tunnel a player may when its Start-Client is this server's release")
	trustSkins := fs.String("trust-skins", "none", "the players without the tunnel whose copies the skin guard takes as holding the host copy's custom skins (as --trust-maps): none (the default: such a player holds none, so a game with one offers no custom skin), all, or comma-separated addresses and networks; through the tunnel each Start-Client names its copy's skins with their versions")
	clientSkins := fs.String("client-skins", "", "test aid: the custom skins in the copies of players without the tunnel, by address, as a Start-Client names them in its tunnel hello: <address>=<skin>:<version>+<skin>:<version>,... (an address with nothing after = holds none); wins over --trust-skins")
	clientMaps := fs.String("client-maps", "", "test aid: the maps installed in the copies of players without the tunnel, by address, as a Start-Client names them in its tunnel hello: <address>=<archive>:<sha256>+<archive>:<sha256>,... (an address with nothing after = has none); such a player plays a map of --maps only with the host copy's version of its archive, whatever --trust-maps says")
	fs.StringVar(&cfg.tunnelMaps, "tunnel-maps", "", "--tunnel-client: the player copy (the folder with game\\Data) whose installed maps (MM_Map_v3's and --maps' archives, with their SHA-256) the session hello names, as Start-Client names its copy's; default none named (the server then goes by the release)")
	fs.StringVar(&cfg.tunnelRelease, "tunnel-release", "", "--tunnel-client test aid: the release name its session hello gives instead of this build's (a server with --allow-any-client lets it in as another release)")
	fs.StringVar(&cfg.modsDir, "mods", "", "a folder of mod packages (a sub-folder with mod.json each); a package that fails a check of the mod compiler is left out with its finding; --custom-mods names the ones a custom game's creator may pick (\"\" = none)")
	customMods := fs.String("custom-mods", "", `the mods of --mods a custom game's creator may pick in the create dialog: their ids, comma-separated, or all; "" or "none" = none`)
	modResets := fs.String("reset-mod-rating", "", "the mods (ids, comma-separated) whose own rating and Leaderboard are cleared at the start, once per version of the mod (a later start with the same flag and version does nothing): after changing a mod's balance")
	fs.StringVar(&cfg.testModID, "test-mod", "", "test aid: every custom and practice game is played with this mod of --mods (its id), as far as its map and its creator's game allow")
	customMaps := fs.String("custom-maps", "", `the maps a custom game's creator may pick with a tag at the end of the game's name ("~#mm" MM_Map_v3, "~#sm" SM_Map_v5), comma-separated, besides SM_Map_v5 and --map; "" or "none" = only those`)
	helloCheck := fs.String("gms-hello-check", "on", "whether a match host may seat a connection only after the server confirmed it may claim that player: on, or off for a NAT between the tunnel gateway and an agent's hosts, where the source address names no flow (off: whoever reaches a host's port can take a seat)")
	fs.DurationVar(&cfg.leftLossAfter, "left-loss-after", blaze.DefaultLeftLossAfter, "a game a player left counts as that player's loss when it ended by a surrender or the Guardian's death, or ran at least this long (match time; a game every player left within a minute of each other counts for nobody)")
	fs.BoolVar(&cfg.customBots, "custom-bots", false, "custom games with match hosts: bots fill the open seats when the game starts (B15; off: only the lobby's players)")
	fs.BoolVar(&cfg.testRefuseStart, "test-refuse-start", false, "test aid: each custom game's first start (its admin's advanceGameState IN_GAME) is refused, as the ready check refuses a start while a player isn't ready")
	fs.StringVar(&cfg.rulePresets, "rule-presets", "", `the operator's lobby presets: a file, a relative name in the data folder, a line "id | Name | rules" each (rules as pick=random,victory=bind1); a map may suggest them, --default-rules may name one, and the game browser shows a lobby equal to one as "[Name] "; "" = the built-in presets only`)
	fs.StringVar(&cfg.defaultRules, "default-rules", "", `the preset (its id: standard, draft, aram, allRandom or one of --rule-presets) every custom game's lobby starts with on a map that suggests no setup; the lobby's admin may change it; "" = the standard game`)
	testRules := fs.String("test-rules", "", "test aid: every new custom game with a match host starts with these match rules: a preset (standard, aram, allRandom), a JSON object of categories to options, e.g. {\"pick\":\"random\"}, or its short form pick=random,shaperPool=melee; the lobby's admin can still change them")
	testRoles := fs.String("test-roles", "", "test aid: every custom game's start gives its humans these declared roles in roster order, cycling (gladiator, tactician, hunter, predator; e.g. hunter or hunter,gladiator), as the draft's roles do: the match host presets each in shaper select")
	fs.DurationVar(&cfg.draftTurn, "draft-turn", 0, "the time of one turn of a custom game's draft, a ban or a pick window (e.g. 10s; 0 = 45s)")
	fs.DurationVar(&cfg.draftRoleTime, "draft-role-time", 0, "the time of a custom game's draft's role phase, in which every drafter declares a role (e.g. 10s; 0 = 20s)")
	fs.DurationVar(&cfg.draftTradeTime, "draft-trade-time", 0, "the longest time of a custom game's draft's trade phase after the picks, which ends early once every drafter is ready (e.g. 10s; 0 = 30s)")
	fs.DurationVar(&cfg.voteTime, "vote-time", 0, "the time of a custom game's vote for Army Pick or Clone Pick, which ends early once every voter has locked (e.g. 10s; 0 = 30s)")
	fs.DurationVar(&cfg.voteShowTime, "vote-show-time", 0, "how long the shapers drawn by a custom game's Army Pick or Clone Pick vote are shown before the game starts (e.g. 1s; 0 = 3s)")
	draftShuffle := fs.String("draft-shuffle", "on", "a custom game's draft: on shuffles each team's pick order and flips a coin for the team that starts (the first ban and the first pick); off keeps the lobby's order and lets the Mortal team start, for tests with a fixed order; the bans are always each team's top player's in the lobby")
	fs.Uint64Var(&cfg.testRollSeed, "test-roll-seed", 0, "test aid: the seed of every custom game's All Random rolls and draft (its pick order, the starting team, the random picks), instead of a random one; 0 = off")
	fs.DurationVar(&cfg.testDraft, "test-draft", 0, "test aid: in every draft the server acts for every drafter this long (e.g. 2s) into each step, through the same checks as a player's calls: it declares the roles, bans and picks for every seat on turn, makes one pick-order swap and one trade, and marks everyone ready; in an Army Pick or Clone Pick vote every voter votes and locks; 0 = off")
	fs.DurationVar(&cfg.customAutoStart, "custom-autostart", 0, "a custom game whose humans all moved to the spectators starts by itself after this (e.g. 5s; 0 = off): a game of bots alone with --custom-bots, for tests")
	fs.StringVar(&cfg.skinsDir, "skins", "", "a folder of skin packages (a sub-folder <shaper>_<skin> each) offered in shaper select to the accounts that own them (an admin's grant on the admin page, admins, --skins-free); only for players whose copies have their files, which their setup builds from the same folder; when the host copy (--gms-dir) has the setup's record of its skins, only those, in its order (\"\" = none)")
	fs.BoolVar(&cfg.customSkins, "custom-skins", false, "the same as --skins with the checkout's skins folder (beside server\\); --skins wins")
	fs.StringVar(&cfg.skinsFree, "skins-free", "", `the custom skins every account owns: their names, comma-separated, or "all" (default: none; admins and the accounts granted one on the admin page own it; --local-trust makes every skin the player's)`)
	economyFlag := fs.String("economy", "off", `the skin economy: on (shaper skins and ward skins are bought with Waypoints, custom skins held unless the store file prices them or --skins-free names them; announcer packs and shapers stay free) or off (every skin, ward and announcer is everyone's, the store's fixed prices)`)
	fs.StringVar(&cfg.storeFile, "store-file", "", `the operator's store file (store.ini): prices and states of single skins and wards, the type prices and the custom skins' default; a name it can't set stops the start, a custom skin that isn't loaded is only a note ("" = none: the first prices, shaper skin 750 and ward 400 Waypoints)`)
	fs.StringVar(&cfg.rulesFile, "rules-file", "", `the server's rules (rules.txt), which the launcher shows: UTF-8, at most 16 KB, "# Heading" lines, paragraphs with an empty line between them, **bold**; read again when it changes, and a file that is missing or can't be used means no rules ("" = none)`)
	fs.BoolVar(&cfg.shaperSelect.On, "shaper-select", false, "match hosts run shaper select with each player's shapers, skins, wards and announcers from its account (D3-live)")
	freeRotation := fs.String("free-rotation", "", `shaper select: shapers in the free rotation, comma-separated ("gunman,PC_Otter,Fenmore")`)
	shaperTimers := fs.String("shaper-timers", "", "shaper select: <pick ms>,<role/perk ms>,<skin ms>,<reveal ms> (default: the host's; practice 300000,300000,15500,16)")
	killSwitches := fs.String("kill-switches", blaze.DefaultKillSwitches, `client features switched off at every login (B14), comma-separated: Matchmaking, WalletTopUp (the add-funds button), EUGameServers, PracticeSoloGames, FTUESoloGames, PurchaseWithWaypoints, PracticeGroupGames, CustomGames, ForwardRenderer; "none" = all allowed`)
	fs.StringVar(&cfg.broadcast, "broadcast", "", `a broadcast message every login gets (B14; "@<flags> " in front sets its display flags)`)
	fs.StringVar(&cfg.broadcastFile, "broadcast-file", "", `the operator's broadcast messages, one per line, read every 2 s and sent to everyone logged in when they change (B14; default <data>\broadcast.txt, "" = none)`)
	fs.Int64Var(&cfg.broadcastFlags, "broadcast-flags", blaze.DefaultBroadcastFlags, "display flags of the broadcast messages: 4 the main menu's marquee and shaper select, 2 a System chat line (also in a match), 1 the main menu chat's notifications; added up")
	chatRooms := fs.String("chat-rooms", blaze.DefaultChatRooms, `the Social panel's public chat rooms, comma-separated in the Rooms tab's order: a name, optionally :<capacity> (2-1000, default 50), :queue (the room where the server posts the PvP queue's news) and :open (the client joins it by itself at every login, as a minimised tab; ROOMS3); "none" = no rooms`)
	discordInvite := fs.String("discord-invite", "community", "the Discord box on the game's home page: community (the project's Discord), off (no box) or an invite link of yours (https://discord.gg/...)")
	halloween := fs.String("halloween", "off", `the map's Halloween decoration (candles, pumpkins, jack-o'-lanterns) in every match with a match host: on or off; players see it with a player copy set up by this release (its zz_Halloween.snap)`)
	pauseFlag := fs.String("pause", "on", `a player in a custom or practice game may pause it (the game's own pause, a System chat line tells who paused and when it resumes): on or off; a matchmade game is never paused`)
	pauseDef := blaze.DefaultPause()
	pausePerTeam := fs.Int("pause-per-team", pauseDef.PerTeam, "pauses each team may take per match (0-99; a solo practice has no limit)")
	pauseOther := fs.Duration("pause-other-after", pauseDef.OtherAfter, "the team that didn't pause may resume the game after this long (the pausing team at once; 0s-1h)")
	pauseMax := fs.Duration("pause-max", pauseDef.Max, "a pause ends by itself after this long (0 = never; at most 1h)")
	pauseCountdown := fs.Int("pause-countdown", pauseDef.Countdown, fmt.Sprintf("seconds counted down before a paused game runs again (0-%d)", blaze.MaxPauseCountdown))
	issuesFlag := fs.String("issues", "off", `the issue tracker on the website (/issues, with --web-port): players log in with their game account and check the server's guesses about the original game against YouTube videos of it (looks correct or wrong, a note, links); on or off`)
	matchRecord := fs.String("match-record", "off", `record every match on the match hosts: on or off (a file per match beside the host's dgsim.log: the seats, every command, every player's state five times a second, the events; at most 64 MB a match)`)
	historyNames := fs.String("match-history-names", "on", `the match history (the home page's recent games) shows the players' names: on, or off (only each player's own name; a player sees only their own games' list and everyone's games without names)`)
	onlineCount := fs.String("online-count", "on", `the main menu's marquee and shaper select show how many players are online ("2 players online, 1 in a match"): on or off`)
	callPlayers := fs.String("call-players", "on", `the creator of a custom game can call players from its lobby: launchers in the tray whose player logged in here and players in the Matchmaking room hear of it, one call every 10 minutes: on or off`)
	fs.DurationVar(&cfg.onlineCountEvery, "online-count-every", blaze.DefaultOnlineCountEvery, "the players-online count: the least time between two updates sent to the players (logins and logouts in a burst send one update)")
	signup := fs.String("signup", "open", "sign-up mode: open (a new login name makes an account at its first login, with the password typed), invite (new accounts only with an invite code: --make-invite; the website), closed (only the operator: --create-account)")
	tokenDays := fs.Int("login-token-days", accounts.DefaultTokenDays, "how many days a kept login (the launcher's \"Stay logged in\") lives after its last use; 0 = no kept logins (none issued, every one refused)")
	fs.IntVar(&cfg.accounts.SignupsPerAddress, "signups-per-address", accounts.DefaultSignupsPerAddress, "the most accounts one public source address may make per UTC day (loopback and LAN addresses are never counted); 0 = no cap")
	fs.BoolVar(&cfg.accounts.LocalTrust, "local-trust", false, "no passwords, for a server only this PC reaches (Start-Client's own server for This PC): any login name logs in with any password, and none is checked or stored; needs a loopback --bind")
	fs.DurationVar(&cfg.statusCheck, "status-check", DefaultStatusCheck, "re-read the status of the logged-in accounts this often and end the game session of each one that isn't active any more (the operator's --account-status in another process); the admin page and the website end it at once; 0 = never")
	sessionEnd := fs.String("session-end", blaze.SessionEndDisconnected.String(), "a test aid: what the client hears before its session is ended: disconnected (UserSessions::UserSessionDisconnected), unauthenticated (UserUnauthenticated), close (the connection closed without a word)")
	fs.IntVar(&cfg.logDays, "log-days", 0, "delete dgserver's log files and the match hosts' folders (--gms-data) older than this many days, at the start and every 6 hours (the logs hold login names and addresses); 0 = keep everything")
	var ac accountCommands
	fs.BoolVar(&ac.makeInvite, "make-invite", false, "make an invite code (printed once), then exit; with --invite-uses, --invite-days, --invite-note")
	fs.IntVar(&ac.inviteUses, "invite-uses", 1, "--make-invite: how many accounts the code may make")
	fs.Float64Var(&ac.inviteDays, "invite-days", 14, "--make-invite: days until the code expires (0 = never)")
	fs.StringVar(&ac.inviteNote, "invite-note", "", "--make-invite: a note kept with the code (whom it is for)")
	fs.BoolVar(&ac.listInvites, "list-invites", false, "list the invite codes (id, uses, expiry), then exit")
	fs.Int64Var(&ac.revokeInvite, "revoke-invite", 0, "revoke the invite code with this id, then exit")
	fs.StringVar(&ac.createAccount, "create-account", "", "make an account with this login name and a random password (printed once), then exit (any sign-up mode)")
	fs.StringVar(&ac.resetPassword, "reset-password", "", "give the account with this login name a new random password (printed once), then exit")
	fs.StringVar(&ac.accountStatus, "account-status", "", "set an account's status, then exit: <login name>=active|disabled|banned|deleted")
	fs.StringVar(&ac.makeAdmin, "make-admin", "", "give the account with this login name the admin role (the website's /admin page), then exit")
	fs.StringVar(&ac.removeAdmin, "remove-admin", "", "take the admin role from the account with this login name, then exit")
	fs.Var(&ac.importLogs, "import-ranked-logs", "after updating from v0.8 or older, with the server stopped: count the "+
		"Leaderboard's PvP and custom games of the older versions from their log files (a logs folder, or a log file named "+
		"itself; may be given more than once), then exit; prints what it finds (a dry run) unless --apply")
	fs.BoolVar(&ac.apply, "apply", false, "--import-ranked-logs: write the games into the database (once; again only with --force)")
	fs.BoolVar(&ac.force, "force", false, "--import-ranked-logs --apply: import again although an import ran before (the same games count twice)")
	seconds := fs.Int("seconds", 0, "stop after N seconds (default: run until Ctrl+C)")
	printPorts := fs.Bool("print-ports", false, "print the TCP ports this configuration listens on, then exit")
	limitsFlag := fs.String("limits", "auto", "rate and count limits on every listener, the logins, Blaze requests, games and queues, and the match hosts' packets (net_limits): auto = on for a public --bind or --public-host address, off on loopback and LAN; on forces them (the lanes' tests); off")
	fs.BoolVar(&cfg.serveCA, "serve-ca", false, "serve the redirector CA's public modulus (<certs>\\ca_modulus.bin) on the HTTP port at /"+web.CAModulusPath+", for Start-Client.exe on other machines (trust on first use, the player compares its fingerprint)")
	fs.StringVar(&cfg.plain, "plain", PlainOn, `the services' own listeners on --bind (redirector, Blaze, QoS TCP and UDP, HTTP, telemetry): "on", or "off" = reachable only through the tunnel's gateway (needs --tunnel on; Start-Server with the tunnel)`)
	fs.StringVar(&cfg.gmsBind, "gms-bind", "", "IPv4 address the match hosts' GMS ports bind (DGGMS_BIND) and HNET names, where the tunnel gateway sends their datagrams (default --bind; Start-Server with the tunnel: a loopback address of its own)")
	fs.StringVar(&cfg.tunnel, "tunnel", TunnelOff, `the encrypted tunnel's gateway: "on" serves it on --bind:--gateway-port (TCP and UDP) beside the plain ports, "auto" = on for a public --public-host, "off"`)
	fs.IntVar(&cfg.gatewayPort, "gateway-port", tunnel.DefaultPort, "the tunnel gateway's port, TCP and UDP (the only port a public server forwards, with the website's)")
	fs.StringVar(&cfg.gatewayKey, "gateway-key", "", `folder of the gateway's key (`+tunnel.CertFile+`, `+tunnel.KeyFile+`; made at the first start); default --certs`)
	fs.BoolVar(&cfg.allowAnyClient, "allow-any-client", false, "the tunnel gateway lets in a Start-Client of any release (for developers); without it only Start-Client of this server's release logs in, and an older or other one is refused")
	fs.StringVar(&cfg.tunnelClient, "tunnel-client", "", "test aid: run only the player's side of the tunnel to this gateway (host:port), listening on --tunnel-address; the game's TLS to the redirector ends here with --certs (CN = --tunnel-address)")
	fs.StringVar(&cfg.tunnelAddress, "tunnel-address", "127.0.0.1", "--tunnel-client: the loopback address the player copy is patched for")
	fs.StringVar(&cfg.tunnelPin, "tunnel-pin", "", "--tunnel-client: the gateway key's pin (64 hex digits)")
	fs.StringVar(&cfg.tunnelPinCert, "tunnel-pin-cert", "", "--tunnel-client: pin the key of this gateway certificate file (the server's "+tunnel.CertFile+")")
	fs.StringVar(&cfg.tunnelFront, "tunnel-front", "", "--tunnel-client: test aid: run Start-Client's server picker front instead of one tunnel, with the server list and trusted keys in this folder (servers\\bookmarks.json; the --tunnel-client gateway is added, its key trusted, and preselected)")
	fs.BoolVar(&cfg.tunnelAway, "tunnel-away", false, "--tunnel-client: test aid: the one tunnel takes the main server's away messages as Start-Client's path without the front (picker = off) does: a match on a host machine elsewhere goes through a session to its match gateway (without it: a version 3 session hello, the games stay home)")
	fs.StringVar(&cfg.frontCopy, "front-copy", "", "--tunnel-front: the player copy (the folder with game\\Data) the login screen's server list is written into")
	fs.IntVar(&cfg.web.port, "web-port", 0, "the website's HTTPS port (registration, password change, account deletion, data download, status, privacy); 0 = no website. Start-Server.ini's web_port: 443")
	webDomain := fs.String("web-domain", "", "the website's domain name (e.g. play.example.org, its A record at this server): a Let's Encrypt certificate by TLS-ALPN-01, so the CA must reach <domain>:443 (forwarded to --web-port); empty = a self-signed certificate for the server's addresses")
	fs.StringVar(&cfg.web.email, "web-email", "", "--web-domain: a contact address for the CA's expiry mail (optional)")
	fs.StringVar(&cfg.web.dir, "web-dir", "", `the website's folder: its certificates and the operator's privacy.html, terms.html, about.html (default <data>\site)`)
	fs.StringVar(&cfg.web.acmeURL, "web-acme-url", "", "--web-domain: the ACME directory (default Let's Encrypt; "+site.LetsEncryptStagingURL+" for a first try)")
	fs.BoolVar(&cfg.web.proxy, "web-proxy", false, "serve the website behind a reverse proxy (nginx, for example) that holds --web-domain's HTTPS certificate: plain HTTP on --web-bind:--web-port only, no certificate of its own; the links and redirects point at https://<web-domain>/, and the players' addresses come from the proxy's X-Forwarded-For or X-Real-IP (trusted from a loopback peer only)")
	fs.StringVar(&cfg.web.bind, "web-bind", "", "--web-proxy: the loopback address the website listens on (default "+DefaultWebProxyBind+"; never a network address)")
	fs.StringVar(&cfg.web.siteDir, "web-site-dir", "", "your own site on the website: a folder of static files served at every address the server's own routes leave free (/ = index.html, /x = x, x.html or x/index.html, misses = 404.html); read per request, so a link to the folder can be switched to another release while the server runs; empty = none")
	webPages := fs.String("web-pages", "on", "the server's own pages for players on the website (/, /signup, /password, /account/..., /status, /privacy, /terms, /download): on, or off for your own site in --web-site-dir (/status.json, /api, /admin, /issues and the client package's file stay)")
	fs.BoolVar(&cfg.clientPackage.on, "client-package", false, "hand out the game client for this server at /dawngate/download/OpenDawngate-<name>.zip "+
		"(the HTTP port and the website, with a Download page): the Windows release of this server's version, fetched from "+
		"GitHub once into <data>\\client-package, with a Start-Client.ini that preselects this server (--public-host) and "+
		"trusts its tunnel key; needs --tunnel on and --data; a developer build has none")
	fs.StringVar(&cfg.clientPackage.name, "client-package-name", "", "--client-package: the <name> in the file's name (default --web-domain, else --public-host)")
	fs.StringVar(&cfg.clientPackage.source, "client-package-source", "", "--client-package: test aid: a fake of GitHub's API and downloads at "+
		"http://<loopback address>:<port> instead of GitHub")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "Dawngate restoration server: redirector (TLS :%d), Blaze, QoS, HTTP and telemetry.\n"+
			"Usage: dgserver [flags]\n", redirector.Port)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil { // the flag package has printed the error and the usage
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	applyHostFlag(&cfg, *host, set)
	cfg.policy.StartEC, cfg.policy.StartPC = uint32(min(*startEC, math.MaxUint32)), uint32(min(*startPC, math.MaxUint32))
	if cfg.policy.Owned != content.OwnAll && cfg.policy.Owned != content.OwnStarter {
		fmt.Fprintf(os.Stderr, "dgserver: --owned must be %q or %q\n", content.OwnAll, content.OwnStarter)
		return 2
	}
	if g, d := cfg.leaderboardActive[0], cfg.leaderboardActive[1]; g < 0 || g > 1000 || d < 1 || d > blaze.LeaderboardActiveDaysMax {
		fmt.Fprintf(os.Stderr, "dgserver: --leaderboard-active-games must be 0 (off) to 1000 and --leaderboard-active-days 1 to %d\n",
			blaze.LeaderboardActiveDaysMax)
		return 2
	}
	if *perkPages < 1 || *perkPages > 255 {
		fmt.Fprintln(os.Stderr, "dgserver: --perk-pages must be 1 to 255")
		return 2
	}
	cfg.policy.PerkPages = uint32(*perkPages)
	if *startPages > *perkPages {
		fmt.Fprintln(os.Stderr, "dgserver: --start-pages must be 0 (all) to --perk-pages")
		return 2
	}
	cfg.policy.StartPages = uint32(*startPages)
	if *shaperPages < 0 || *shaperPages > blaze.MaxShaperPages || uint(*shaperPages)+*perkPages > 255 {
		fmt.Fprintf(os.Stderr, "dgserver: --shaper-pages must be 0 (none) to %d, and --perk-pages and --shaper-pages together at most 255\n", blaze.MaxShaperPages)
		return 2
	}
	if *shaperPages > 0 && *startPages > 0 && *startPages < *perkPages {
		fmt.Fprintf(os.Stderr, "dgserver: --start-pages %d sells the other perk pages in the game, and the game hides that button once a player has "+
			"loadouts per shaper: leave --start-pages out (every page from the start), or turn those off with --shaper-pages 0\n", *startPages)
		return 2
	}
	cfg.policy.ShaperPages = *shaperPages
	cfg.income.DailyCap = uint32(min(*dailyCap, math.MaxUint32))
	if notes, err := addFolderMaps(cfg.mapsDir); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --maps:", err)
		return 2
	} else {
		cfg.mapsNotes = notes
	}
	if lv, err := blaze.ParseLevel(*level); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else if !strings.EqualFold(lv, blaze.HostedLevel) {
		cfg.level = lv
	}
	switch *helloCheck {
	case "on":
	case "off":
		cfg.noHelloCheck = true
	default:
		fmt.Fprintf(os.Stderr, "dgserver: --gms-hello-check must be on or off, not %q\n", *helloCheck)
		return 2
	}
	switch *draftShuffle {
	case "on":
	case "off":
		cfg.draftFixedOrder = true
	default:
		fmt.Fprintf(os.Stderr, "dgserver: --draft-shuffle must be on or off, not %q\n", *draftShuffle)
		return 2
	}
	if cl, err := blaze.ParseLevels(*customMaps); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", strings.Replace(err.Error(), "--map", "--custom-maps", 1))
		return 2
	} else {
		cfg.customLevels = cl
	}
	if *testRoles != "" {
		for _, r := range strings.Split(*testRoles, ",") {
			r = strings.ToLower(strings.TrimSpace(r))
			if gmshost.RoleIndex(r) < 0 {
				fmt.Fprintf(os.Stderr, "dgserver: --test-roles: %q is no role (%s)\n", r, strings.Join(gmshost.Roles, ", "))
				return 2
			}
			cfg.testRoles = append(cfg.testRoles, r)
		}
	}
	if *testRules != "" {
		c, err := rules.Parse(*testRules)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dgserver: --test-rules:", err)
			return 2
		}
		cfg.testRules = &c
	}
	if mt, err := blaze.ParseMapTrust(*trustMaps); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.mapTrust = mt
	}
	if st, err := blaze.ParseSkinTrust(*trustSkins); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.skinTrust = st
	}
	if cs, err := blaze.ParseClientSkins(*clientSkins); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else if len(cs) > 0 {
		cfg.clientSkins = cs
	}
	if cm, err := blaze.ParseClientMaps(*clientMaps); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else if len(cm) > 0 {
		cfg.clientMaps = cm
	}
	cfg.mapVersions, cfg.mapVersionNotes = mapVersions(cfg.mapsDir, cfg.gmsDir)
	if sel, err := mods.ParseSelection(*customMods); err != nil { // MOD4 (mods.go)
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.customMods = sel
	}
	if ids, err := parseModResets(*modResets); err != nil { // MODRATE (modrating.go)
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.modResets = ids
	}
	src, srcNotes := newModSources(cfg.gmsDir) // the host copy's builds (modsources.go)
	cfg.modVersions = src
	if offered, test, notes, err := offerMods(cfg.modsDir, cfg.customMods, cfg.testModID, cfg.level, cfg.customLevels,
		cfg.mapsDir, cfg.modVersions); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.mods, cfg.testMod, cfg.modNotes = offered, test, append(srcNotes, notes...)
		var served []string
		cfg.modServed, served = serveMods(cfg.modsDir, offered, test) // MOD6 (moddist.go)
		cfg.modNotes = append(cfg.modNotes, served...)
	}
	if err := cfg.mapServe.start(&cfg); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	if err := cfg.skinServe.start(&cfg); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	if *ftueRequired {
		cfg.policy.FTUEDone = false
	}
	for _, n := range strings.Split(*freeRotation, ",") {
		if n = strings.TrimSpace(n); n != "" {
			cfg.shaperSelect.FreeRotation = append(cfg.shaperSelect.FreeRotation, n)
		}
	}
	if *shaperTimers != "" {
		t, err := blaze.ParseShaperTimers(*shaperTimers)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dgserver:", err)
			return 2
		}
		cfg.shaperSelect.Timers = t
	}
	if err := applySystemFlags(&cfg, *killSwitches, set); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	var callsErr error
	if cfg.callPlayers, callsErr = discordhook.ParseOnOff(*callPlayers); callsErr != nil {
		fmt.Fprintf(os.Stderr, "dgserver: --call-players: %v\n", callsErr)
		return 2
	}
	if err := applyOnlineCount(&cfg, *onlineCount); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	invite, inviteErr := parseDiscordInvite(*discordInvite)
	if inviteErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --discord-invite:", inviteErr)
		return 2
	}
	cfg.discordInvite = invite
	halloweenOn, halloweenErr := discordhook.ParseOnOff(*halloween)
	if halloweenErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --halloween:", halloweenErr)
		return 2
	}
	cfg.halloween = halloweenOn
	pauseSettings, pauseErr := parsePause(*pauseFlag, *pausePerTeam, *pauseOther, *pauseMax, *pauseCountdown)
	if pauseErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", pauseErr)
		return 2
	}
	cfg.pause = pauseSettings
	economyOn, economyErr := discordhook.ParseOnOff(*economyFlag)
	if economyErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --economy:", economyErr)
		return 2
	}
	cfg.economy = economyOn
	cfg.income.Enabled = economyOn // ECON4: the Waypoints income comes with the economy (and the start balance of 100)
	if err := applyIncomeFlags(&cfg, set); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	if err := checkNewPlayerFlags(cfg.newPlayers); err != nil { // M47 (newplayers.go)
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	if err := applyResetFlags(&cfg, *resetGift, *resetPerGame, *resetGamesCap); err != nil { // ECON7 (reset.go)
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	issuesOn, issuesErr := discordhook.ParseOnOff(*issuesFlag)
	if issuesErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --issues:", issuesErr)
		return 2
	}
	cfg.issues = issuesOn
	namesOn, namesErr := discordhook.ParseOnOff(*historyNames)
	if namesErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --match-history-names:", namesErr)
		return 2
	}
	cfg.historyNames = namesOn
	boardOn, boardErr := discordhook.ParseOnOff(*ratingBoard)
	if boardErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --rating-leaderboard:", boardErr)
		return 2
	}
	cfg.ratingLeaderboard = boardOn
	ratingOn, ratingErr := discordhook.ParseOnOff(*showRating)
	if ratingErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --show-rating:", ratingErr)
		return 2
	}
	cfg.showRating = ratingOn
	recordOn, recordErr := discordhook.ParseOnOff(*matchRecord)
	if recordErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --match-record:", recordErr)
		return 2
	}
	cfg.matchRecord = recordOn
	rooms, roomsErr := blaze.ParseChatRooms(*chatRooms)
	if roomsErr != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --chat-rooms:", roomsErr)
		return 2
	}
	cfg.chatRooms, cfg.chatRoomsSet = rooms, true
	if m, err := accounts.ParseMode(*signup); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --signup:", err)
		return 2
	} else {
		cfg.accounts.Mode = m
	}
	if cfg.accounts.SignupsPerAddress < 0 || cfg.logDays < 0 || cfg.statusCheck < 0 || *tokenDays < 0 {
		fmt.Fprintln(os.Stderr, "dgserver: --signups-per-address, --log-days, --status-check and --login-token-days must be 0 or more")
		return 2
	}
	cfg.accounts.TokenLife = accounts.TokenLifeOff // LAUNCH5: the one setting of the kept logins' lifetime
	if *tokenDays > 0 {
		cfg.accounts.TokenLife = time.Duration(*tokenDays) * 24 * time.Hour
	}
	if n, err := blaze.ParseSessionEndNotice(*sessionEnd); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.sessionEnd = n
	}
	if cfg.plain != PlainOn && cfg.plain != PlainOff {
		fmt.Fprintf(os.Stderr, "dgserver: --plain must be %s or %s, not %q\n", PlainOn, PlainOff, cfg.plain)
		return 2
	}
	if m, err := limits.ParseMode(*limitsFlag); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.limitsMode = m
	}
	if d, err := checkWebDomain(*webDomain); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.web.domain = d
	}
	if cfg.web.port < 0 || cfg.web.port > 65535 || (cfg.web.domain != "" && cfg.web.port == 0) {
		fmt.Fprintln(os.Stderr, "dgserver: --web-port must be 1-65535 for a website (--web-domain needs one), 0 for none")
		return 2
	}
	if err := checkWebProxy(&cfg.web); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	if on, err := discordhook.ParseOnOff(*webPages); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --web-pages:", err)
		return 2
	} else {
		cfg.web.pagesOff = !on
	}
	if err := checkWebSite(&cfg.web); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	}
	if d, err := discordOpts.settings(); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.discord, cfg.discordNote = d, discordOpts.oldNote()
	}
	if ev, err := eventsOpts.settings(cfg.discord.AllowLocal); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		return 2
	} else {
		cfg.events = ev
	}
	if codes, err := parseLoginErrors(*testLoginErrors); err != nil {
		fmt.Fprintln(os.Stderr, "dgserver: --test-login-errors:", err)
		return 2
	} else {
		cfg.testLoginErrors = codes
	}

	if *makeAgentKey != "" {
		if err := writeAgentKey(*makeAgentKey); err != nil {
			fmt.Fprintln(os.Stderr, "dgserver:", err)
			return 1
		}
		fmt.Println("wrote a new agent key to", *makeAgentKey, "(copy it to every host machine; keep it private)")
		return 0
	}
	if ac.any() {
		return ac.run(cfg.dataDir, os.Stdout, os.Stderr, time.Now())
	}
	if *makeContentDir != "" {
		if err := makeContent(*makeContentDir, cfg.contentFile()); err != nil {
			fmt.Fprintln(os.Stderr, "dgserver:", err)
			return 1
		}
		return 0
	}
	if *writeWWW != "" {
		files, err := web.WriteBuiltins(*writeWWW)
		for _, f := range files {
			fmt.Println("wrote", f)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "dgserver:", err)
			return 1
		}
		return 0
	}
	if *printPorts {
		var ps []string
		for _, p := range cfg.printPorts() {
			ps = append(ps, strconv.Itoa(p))
		}
		fmt.Println(strings.Join(ps, " "))
		return 0
	}

	cfg.quiet = h.Quiet
	if cfg.tunnelClient != "" {
		return runTunnelClient(cfg, *seconds, h)
	}
	if cfg.agent != "" || cfg.regions.agentTLS != "" {
		ag, err := startAgent(cfg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "dgserver:", err)
			if h.StartFailed != nil {
				h.StartFailed(err)
			}
			return 1
		}
		if h.Started != nil { // REGION5: Start-Server's host-machine role waits for it
			h.Started(ag.info(cfg))
		}
		waitForStop(*seconds, h.Stop)
		ag.stop()
		return 0
	}
	in, err := start(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "dgserver:", err)
		if h.StartFailed != nil {
			h.StartFailed(err)
		}
		return 1
	}
	status := startStatus(cfg.dataDir, in.discord.Hook(discordhook.Server), in.log, version.String(), time.Now)
	if h.Started != nil {
		h.Started(in.info(cfg))
	}
	status.online()
	waitForStop(*seconds, h.Stop)
	in.board.end(true) // status.down sends it
	status.down(in.discord, in.matches(), discordFlush)
	in.stop()
	return 0
}

// Hooks let a caller of Run (Start-Server.exe) follow the server: all optional.
type Hooks struct {
	Started     func(Info)      // the server listens (after its startup lines)
	StartFailed func(error)     // the server didn't start (the error is also printed as dgserver prints it)
	Stop        <-chan struct{} // closing it stops the server as Ctrl+C does
	// Quiet writes the server's log only to its file (Start-Client runs the server for This PC beside the game: its
	// console keeps Start-Client's own lines)
	Quiet bool
}

// Info describes a started server.
type Info struct {
	Bind, PublicHost string
	TCPPorts         []int  // redirector, Blaze, QoS, HTTP, telemetry (and the control port with match hosts)
	Log              string // the log file
	CAFingerprint    string // the CA modulus's fingerprint when --serve-ca serves it, else ""
	// the tunnel gateway's port (TCP and UDP) and its key's fingerprint (0 and "" without --tunnel)
	GatewayPort        int
	GatewayFingerprint string
	GatewayPin         string // the whole key pin (64 hex digits), what Start-Client --gateway-pin takes
	// the website's address and its self-signed certificate's SHA-256 fingerprint ("" without a website; the
	// fingerprint "" with a domain's certificate)
	WebURL, WebFingerprint string
	// WebProxy is where the website listens behind a reverse proxy (<loopback address>:<port>; "" otherwise)
	WebProxy string
	// Version is the build's version (version.String): a player's Start-Client needs the same one
	Version string
	// ClientPackage is the client package's URL path (--client-package; "" without) and why there is none ("" when
	// there is one: a developer build has none)
	ClientPackage, ClientPackageMissing string
}

func (in *instance) info(cfg config) Info {
	var ports []int
	if in.plain {
		ports = append(ports, in.ports...)
	}
	if in.hosts != nil {
		ports = append(ports, cfg.gmsControlPort)
	}
	public := cfg.publicHost
	if public == "" {
		public = cfg.bind
	}
	info := Info{Bind: cfg.bind, PublicHost: public, TCPPorts: ports, Log: in.log.Path, CAFingerprint: in.caFingerprint,
		Version: version.String()}
	if in.gateway != nil {
		info.GatewayPort, info.GatewayFingerprint = in.gateway.Port(), in.gateway.Identity.Pin.Fingerprint()
		info.GatewayPin = in.gateway.Identity.Pin.String()
		info.TCPPorts = append(info.TCPPorts, info.GatewayPort)
	}
	if in.clientPackage != nil {
		info.ClientPackage, info.ClientPackageMissing = in.clientPackage.Path(), in.clientPackage.Unavailable()
	}
	if in.website != nil {
		info.WebURL, info.WebFingerprint, info.WebProxy = in.website.url, in.website.fingerprint, in.website.proxyAddr
		info.TCPPorts = append(info.TCPPorts, cfg.web.port)
	}
	return info
}

// applySystemFlags reads B14's flags into cfg: --kill-switches, --broadcast-flags (1-7) and the default of
// --broadcast-file (<data>\broadcast.txt unless the flag was given; none without a data folder).
func applySystemFlags(cfg *config, killSwitches string, set map[string]bool) error {
	ids, err := blaze.ParseKillSwitches(killSwitches)
	if err != nil {
		return fmt.Errorf("--kill-switches: %v", err)
	}
	cfg.killSwitches = ids
	if cfg.broadcastFlags < 1 || cfg.broadcastFlags > 7 {
		return fmt.Errorf("--broadcast-flags must be 1 to 7 (4 marquee, 2 chat line, 1 notification, added up)")
	}
	if !set["broadcast-file"] && cfg.dataDir != "" {
		cfg.broadcastFile = filepath.Join(cfg.dataDir, "broadcast.txt")
	}
	return nil
}

// describeCustomLevels is the log's list of --custom-maps: "MM_Map_v3 (~#mm)".
func describeCustomLevels(levels []string) string {
	var b []string
	for _, name := range levels {
		l, _ := blaze.FindLevel(name)
		b = append(b, name+" ("+blaze.MapTagPrefix+l.Tag+")")
	}
	return strings.Join(b, ", ")
}

// mapCheckNote is the start-up line of the map check (MAPGUARD, blaze/mapguard.go) when the server may host a map
// beside SM_Map_v5 (--map, --custom-maps): who may play it. "" otherwise.
func mapCheckNote(cfg config) string {
	var maps []string
	for _, name := range append([]string{cfg.level}, cfg.customLevels...) {
		if l, ok := blaze.FindLevel(name); ok && l.Archive != "" && !slices.Contains(maps, l.Name) {
			maps = append(maps, l.Name)
		}
	}
	if len(maps) == 0 {
		return ""
	}
	var versioned []string
	for _, name := range maps {
		if l, _ := blaze.FindLevel(name); cfg.mapVersions[strings.ToLower(l.Archive)] != [32]byte{} {
			versioned = append(versioned, name)
		}
	}
	byVersion := ""
	if len(versioned) > 0 {
		// MAPED-GUARD: a map of the maps folder whose version the host copy gives
		byVersion = fmt.Sprintf("%s only for a player whose copy has the host copy's version of its archive (named by "+
			"Start-Client through the tunnel, by --client-maps without it); for a client that names no maps as follows. ",
			strings.Join(versioned, ", "))
	}
	return fmt.Sprintf("map check: %s%s only for Start-Client of this server's release %s through the tunnel, and without "+
		"the tunnel for %s (--trust-maps); any other player can't join a game on it or queue for it, and a game it "+
		"creates plays on %s", byVersion, strings.Join(maps, ", "), version.String(), describeMapTrust(cfg.mapTrust), blaze.HostedLevel)
}

func describeMapTrust(m blaze.MapTrust) string {
	switch s := m.String(); s {
	case "none":
		return "nobody"
	case "all":
		return "every client"
	default:
		return s
	}
}

// levelArchiveNotes warn about each map the server may host (--map, --custom-maps) whose archive the local host copy
// (--gms-dir) lacks: its matches would not start ("level FAILED" in the host's log). A remote host agent's copy isn't
// checked, nor the players' copies.
func levelArchiveNotes(cfg config) []string {
	if cfg.gmsDir == "" {
		return nil
	}
	exe, err := gmshost.ResolveExe(cfg.gmsDir)
	if err != nil {
		return nil
	}
	var notes []string
	seen := map[string]bool{}
	for _, name := range append([]string{cfg.level}, cfg.customLevels...) {
		l, ok := blaze.FindLevel(name)
		if !ok || l.Archive == "" || seen[l.Name] {
			continue
		}
		seen[l.Name] = true
		p := filepath.Join(filepath.Dir(exe), "Data", l.Archive)
		if _, err := os.Stat(p); err != nil {
			notes = append(notes, fmt.Sprintf("WARNING: map %s: the host copy has no %s (%s), so its matches won't start",
				l.Name, l.Archive, p))
		}
	}
	return notes
}

// parsePause checks the pause's flags (PAUSE1): --pause on|off, --pause-per-team 0-99, --pause-other-after 0s-1h,
// --pause-max 0s-1h (0 = never), --pause-countdown 0-9.
func parsePause(on string, perTeam int, other, max time.Duration, countdown int) (blaze.PauseSettings, error) {
	var p blaze.PauseSettings
	v, err := discordhook.ParseOnOff(on)
	if err != nil {
		return p, fmt.Errorf("--pause: %w", err)
	}
	switch {
	case perTeam < 0 || perTeam > 99:
		return p, fmt.Errorf("--pause-per-team: %d is not 0-99", perTeam)
	case other < 0 || other > time.Hour:
		return p, fmt.Errorf("--pause-other-after: %v is not 0s-1h", other)
	case max < 0 || max > time.Hour:
		return p, fmt.Errorf("--pause-max: %v is not 0s-1h", max)
	case countdown < 0 || countdown > blaze.MaxPauseCountdown:
		return p, fmt.Errorf("--pause-countdown: %d is not 0-%d", countdown, blaze.MaxPauseCountdown)
	}
	return blaze.PauseSettings{On: v, PerTeam: perTeam, OtherAfter: other.Truncate(time.Second),
		Max: max.Truncate(time.Second), Countdown: countdown}, nil
}

// describeHalloween is the log's note for --halloween.
func describeHalloween(on bool) string {
	if on {
		return fmt.Sprintf("on (every createGame has levelFlags %d: the hosts load the holiday markerset's condition and "+
			"send it in GamePrepareForStart; clients with zz_Halloween.snap show it)", gmshost.LevelFlagHalloween)
	}
	return "off (level flags 0: the map as shipped)"
}

// applyOnlineCount reads --online-count (on or off) into cfg and checks --online-count-every (at least 1 s).
func applyOnlineCount(cfg *config, on string) error {
	v, err := discordhook.ParseOnOff(on)
	if err != nil {
		return fmt.Errorf("--online-count: %v", err)
	}
	cfg.onlineCount = v
	if cfg.onlineCountEvery < time.Second {
		return fmt.Errorf("--online-count-every must be at least 1s (e.g. 30s, 2m)")
	}
	return nil
}

// parseLoginErrors reads --test-login-errors (a test aid): comma-separated 16-bit error codes, hex with 0x or
// decimal; "" = none.
func parseLoginErrors(s string) ([]uint16, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var codes []uint16
	for _, f := range strings.Split(s, ",") {
		v, err := strconv.ParseUint(strings.TrimSpace(f), 0, 16)
		if err != nil {
			return nil, fmt.Errorf("%q is not a 16-bit error code", strings.TrimSpace(f))
		}
		codes = append(codes, uint16(v))
	}
	return codes, nil
}

// describeLoginErrors writes --test-login-errors' codes for the start-up line.
func describeLoginErrors(codes []uint16) string {
	parts := make([]string, len(codes))
	for i, c := range codes {
		parts[i] = fmt.Sprintf("%#04x", c)
	}
	return strings.Join(parts, ", ")
}

// waitForStop returns on Ctrl+C, when the console window is closed (Windows' CTRL_CLOSE_EVENT arrives as SIGTERM; the
// process then has a few seconds to stop its hosts, which also end with it through their job object, H2b), when stop
// is closed, or after seconds (0 = never).
func waitForStop(seconds int, stop <-chan struct{}) {
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(interrupt)
	var timeout <-chan time.Time
	if seconds > 0 {
		timeout = time.After(time.Duration(seconds) * time.Second)
	}
	select {
	case <-interrupt:
	case <-timeout:
	case <-stop:
	}
}

// skins is the skin packages' folder: --skins, else with --custom-skins the checkout's skins folder (beside server\,
// checkoutSkins).
func (c config) skins() string {
	if c.skinsDir != "" || !c.customSkins {
		return c.skinsDir
	}
	exe, err := os.Executable()
	if err != nil {
		return filepath.Join("..", "skins")
	}
	return checkoutSkins(filepath.Dir(exe))
}

// checkoutSkins is the checkout's skins folder for a dgserver in dir: beside the nearest folder named server above
// it (server\bin, a lane's server\bin\lane_X), else ..\..\skins of dir.
func checkoutSkins(dir string) string {
	for d, i := dir, 0; i < 4; d, i = filepath.Dir(d), i+1 {
		if strings.EqualFold(filepath.Base(d), "server") {
			return filepath.Join(filepath.Dir(d), "skins")
		}
	}
	return filepath.Join(dir, "..", "..", "skins")
}
