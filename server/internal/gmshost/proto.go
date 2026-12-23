// Package gmshost starts and supervises the match hosts (ADR-2 decisions 3, 6 and 7; roadmap C1).
//
// A match host is one Dawngate.exe per match, with our DLL from gms/ running the GMS session and the
// server simulator. dgserver starts it with the environment DGGMS_CONTROL (this package's control
// address), DGGMS_MATCH (the match id), DGGMS_TOKEN (a random token for this match) and DGGMS_BIND
// (the address its GMS port binds, from the port pool). The host dials the control address and talks
// JSON Lines: one UTF-8 JSON object per line, its type in "t" (docs/HOST_CONTROL.md has the table).
//
//	host -> server   hello, gameReady, addPlayer, disconnectPlayer, reportGMSUpdate, seatStats and
//	                 matchTimeline (M18), playerFinish, finishGame, playerKarma (D8c), pauseEvent (PAUSE1),
//	                 reportGMSError, logoutGMS
//	server -> host   createGame, removePlayer, abortGame, playerRewards (B7c), updateRoster and startGame
//	                 (B15: a custom game's lobby)
//
// The lifecycle per match: spawn -> hello (token checked) -> createGame -> gameReady (the caller now
// announces the GMS address to the clients) -> ... -> finishGame -> logoutGMS -> the process exits and
// is reaped. Timeouts (no hello, no gameReady, no message for too long, no exit after logoutGMS or
// abortGame) kill the process. An exit without finishGame is an abort.
//
// The C++ side of the channel is gms/core/control (its own codec; the line formats here and there
// are pinned by the same examples in the tests of both).
//
// Remote host machines (roadmap H2, ADR-2 decision 8; agent.go, remote.go): an agent (dgserver
// --agent on a host machine) dials the same control port, proves it knows the shared agent key and
// starts hosts on that machine when the server asks. Those hosts dial the server's control port
// themselves, with their token, as local ones do. The agent messages are Go only (no C++ side):
//
//	agent -> server  agentHello, agentAuth, agentStatus, hostStarted, hostFailed, hostExited
//	server -> agent  agentChallenge, agentReady, launchHost, killHost
package gmshost

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
)

// Message types ("t").
const (
	THello            = "hello"
	TCreateGame       = "createGame"
	TGameReady        = "gameReady"
	TAddPlayer        = "addPlayer"
	TDisconnectPlayer = "disconnectPlayer"
	TReportGMSUpdate  = "reportGMSUpdate"
	TPlayerFinish     = "playerFinish"
	TFinishGame       = "finishGame"
	TReportGMSError   = "reportGMSError"
	TLogoutGMS        = "logoutGMS"
	TRemovePlayer     = "removePlayer"
	TAbortGame        = "abortGame"
	TPlayerRewards    = "playerRewards"
	TPlayerKarma      = "playerKarma"
	TUpdateRoster     = "updateRoster" // B15
	TStartGame        = "startGame"    // B15
	TVerifyHello      = "verifyHello"  // SEATAUTH
	THelloVerdict     = "helloVerdict" // SEATAUTH

	// M18: the match's statistics, before the playerFinish lines
	TSeatStats     = "seatStats"
	TMatchTimeline = "matchTimeline"

	// agents (H2)
	TAgentHello     = "agentHello"
	TAgentChallenge = "agentChallenge"
	TAgentAuth      = "agentAuth"
	TAgentReady     = "agentReady"
	TAgentStatus    = "agentStatus"
	TLaunchHost     = "launchHost"
	THostStarted    = "hostStarted"
	THostFailed     = "hostFailed"
	TKillHost       = "killHost"
	THostExited     = "hostExited"
)

// MaxLine is the longest control line (bytes, without the newline) between the server and a host whose hello names
// FeatureShaperPages, and the longest line the server reads from a peer that has proved who it is. Ten players with
// every page of every shaper filled come to about 3 MB (M45; blaze's TestFullLobbyShaperPagesFit).
const MaxLine = 4 << 20

// LongMaxLine is the longest line a host with FeatureLongLines but without FeatureShaperPages takes. A custom game's
// startGame carries every player's collection, 5 to 8 KB each with real content: ten players came to about 66 KB,
// over the 64 KiB an older host takes, and the host dropped it without a word.
const LongMaxLine = 1 << 20

// LegacyMaxLine is the longest line a host without FeatureLongLines takes: it skips a longer one without a word, so
// the server never sends it one (Match.LineLimit).
const LegacyMaxLine = 64 << 10

// PreAuthMaxLine is the longest line read before the peer has proved who it is (a host's hello, an agent's hello and
// registration): a stranger can't make the server hold more. The reader's limit is raised (LineReader.SetMax) once
// the peer has passed.
const PreAuthMaxLine = 16 << 10

// FeatureLongLines is the host feature for lines up to LongMaxLine (else LegacyMaxLine).
const FeatureLongLines = "longlines"

// FeatureShaperPages is the host feature for the shapers' own perk pages (M45, PerkPage.Shaper) and for lines up to
// MaxLine. A host without it gets the shared pages only (rosterFor): it would offer every page with every shaper, more
// than C8 09's count byte holds.
const FeatureShaperPages = "shaperpages"

// FeatureStartAck is the host feature for the start's confirmation: once the host has taken startGame its
// reportGMSUpdate carries Started, and one goes out at once. The server ends a game whose start such a host doesn't
// confirm within Config.StartTimeout.
const FeatureStartAck = "startack"

// Message is one control message; Type returns its "t".
type Message interface{ Type() string }

// Hello is the host's first line. Match and Token come from DGGMS_MATCH and DGGMS_TOKEN; PID is the
// host's process id, Build a free-form version string of the host DLL.
type Hello struct {
	Match int64  `json:"match"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
	Build string `json:"build"`

	// Features are what the host understands beyond the messages every host reads (omitted when none): a decoder
	// ignores an unknown field, so a field the host would drop is only sent to a host that names it here. Remote host
	// machines may run an older build than the server.
	Features []string `json:"features,omitempty"`
}

// FeatureRules is the host feature for a custom game's rules: startGame's Rules and FillTeams.
const FeatureRules = "rules"

// FeatureRules2 is the host feature for the second set of rule options, which a host without it would misplay (an
// older host takes an unknown item pool as "all items"): the item pool "lightning", later the picks "army" and
// "clone". The rules catalog marks each such option (rules.Option.Host, rules.HostRules2).
const FeatureRules2 = "rules2"

// RosterEntry is one player of the match.
type RosterEntry struct {
	User  int64  `json:"user"`  // Blaze id (persona id, BUID); HelloReq's user id
	Name  string `json:"name"`  // persona name
	Index int    `json:"index"` // gameplay index (HelloPlayer), 0-9
	Team  int    `json:"team"`  // game team: 1 or 2 (Blaze TIDX + 1)
	Noun  string `json:"noun"`  // the shaper's noun, "" = the host's choice (today alpha.Noun, script A)
	Bot   bool   `json:"bot"`
	// Shaper select's content for a human (D3-live step 4; docs/HOST_CONTROL.md, GMS_PROTOCOL.md *Shaper
	// select*), only in a CreateGame with ShaperSelect; each omitted when empty (a host without shaper
	// select ignores them). Nouns are asset names ("alpha.Noun"); the host takes their FNV-1.
	Shapers    []ShaperOffer       `json:"shapers,omitempty"`    // the player's list (C8 02)
	Skins      map[string][]string `json:"skins,omitempty"`      // a shaper's default skin -> its other owned skins
	SavedSkins map[string]string   `json:"savedSkins,omitempty"` // USET SKIN_0x*: default skin -> the saved skin
	Wards      []string            `json:"wards,omitempty"`      // owned ward Nouns (C8 0E kind 0)
	Announcers []string            `json:"announcers,omitempty"` // owned announcer packs (C8 0E kind 1)
	// PerkPages are the account's perk pages (D3-perks): C8 09 lists their ids, the C8 0A page becomes
	// mLoadoutID/Version, and its stats go out as the pre-game loadout C0 02 and onto the server player.
	PerkPages []PerkPage `json:"perkPages,omitempty"`
	// Party is the PvP party (the Blaze playgroup id, BTPL) the player queued with, 0 when solo (D8b): the
	// host's post-game counts a karma vote from the same party as a party vote (C1 04 +0x1C). Omitted when 0.
	Party int64 `json:"party,omitempty"`
	// Spectator marks an observer of a custom game (B15: the Blaze spectator team, TIDX 2; the custom lobby's third
	// roster): gameplay index 10-14 (GameSimulator_IsSpectatorIndex 0x008EED10), team 0. Omitted when false.
	Spectator bool `json:"spectator,omitempty"`
	// Role is the role a human declared before the match (DRAFT3: the custom lobby's draft), one of Roles: the
	// host presets it in the human's shaper select record, so the role page opens with that role card selected and
	// the player can still change it. "" = none (the client's own default); omitted then. A host that doesn't know
	// the field ignores it (no preset).
	Role string `json:"role,omitempty"`

	// SkinsLacked (SKINFALL; never sent) are the custom skins (lower-case names) this entry's client lacks in the
	// server's version, set where the server built the lists (a spectator's too). The manager takes each of them out
	// of every entry's lists for a host that can't show such a client the default (rosterFor): one whose hello lacks
	// FeatureSkinFall, or a skin without pairs in the table that host got.
	SkinsLacked []string `json:"-"`
}

// Roles are the four roles by their record value in shaper select (C8 03 byte 9, mRole): 0 gladiator, 1 tactician,
// 2 hunter, 3 predator. RosterEntry.Role is one of them.
var Roles = []string{"gladiator", "tactician", "hunter", "predator"}

// RoleIndex is a role's record value, -1 for "" or an unknown name (case-insensitive).
func RoleIndex(name string) int {
	for i, r := range Roles {
		if strings.EqualFold(r, name) {
			return i
		}
	}
	return -1
}

// PerkPage is one of a human's perk pages with the stats it gives (D3-perks; docs/HOST_CONTROL.md): the page's
// complete shapes' and all its gems' attributes, summed per attribute and op, and their modifiers, as the client's
// LoadoutManager_ComputePageStats 0x0088C890 adds them up.
type PerkPage struct {
	ID         uint32          `json:"id"`                   // SUMM.PID: the loadout manager's page id (page +8)
	Version    uint32          `json:"version"`              // SUMM.VERS: mLoadoutVersion
	Attributes []PerkAttribute `json:"attributes,omitempty"` // C0 02's entries, ordered by attribute, then op
	Modifiers  []string        `json:"modifiers,omitempty"`  // the passive modifiers' Lua names, sorted
	// Shaper is the shaper whose own page this is (its default skin's asset, as ShaperOffer.Noun; M45): only that
	// shaper lists it. "" = a shared page, for every shaper. Only for a host that names FeatureShaperPages.
	Shaper string `json:"shaper,omitempty"`
}

// PerkAttribute is one summed stat of a perk page: AssetData cPerkAttributeData as C0 02 carries it.
type PerkAttribute struct {
	Attribute int   `json:"attribute"` // attribute enum 0x012464B8 (0 Power, 2 MaxHealth, ...)
	Op        int   `json:"op"`        // op enum 0x01419C70 (1 Add, 2 PercentChange, ...)
	Milli     int64 `json:"milli"`     // the value in thousandths (the client rounds a page's sums to 0.001)
}

// ShaperOffer is one entry of a player's shaper select list (C8 02's 10-byte entry, D3-live step 4).
type ShaperOffer struct {
	Noun  string `json:"noun"`            // the shaper's default skin ("alpha.Noun"), the shaper item's asset
	Flags int    `json:"flags"`           // ShaperOwned, ShaperFreeRotation, ShaperHidden, ShaperAvailable
	Offer int64  `json:"offer,omitempty"` // the store offer (FNV-1 of its PUII) shown for an unowned shaper; 0 = none
}

// The shaper list entry's flags (GMS_PROTOCOL.md *Shaper select*, the list entry's +4).
const (
	ShaperOwned        = 0x01
	ShaperFreeRotation = 0x02
	ShaperHidden       = 0x10
	ShaperAvailable    = 0x20
)

// The CreateGame.Timers keys shaper select reads (milliseconds; AssetData ShaperSelectTuning's names).
const (
	TimerShaperSelection = "ShaperSelectionTime"
	TimerRolePerkSelect  = "RolePerkSelectTime"
	TimerSkinSelect      = "SkinSelectTime"
	TimerReveal          = "RevealTime"
)

// CreateGame is the match the host loads.
type CreateGame struct {
	GameID int64         `json:"gameId"` // the Blaze game id
	Level  string        `json:"level"`  // level name, e.g. SM_Map_v5
	Mode   string        `json:"mode"`   // ModePractice, ...
	Seed   int64         `json:"seed"`
	Roster []RosterEntry `json:"roster"`
	// Timers are named durations in milliseconds for the host (e.g. shaper select); empty = the host's
	// defaults.
	Timers map[string]int64 `json:"timers,omitempty"`
	// Descriptors is the Blaze game's GameFlags attribute (nGameDescriptors; 0x50C = 1292 for the
	// practice game, 1 for a matchmade one), D8-live: the host passes it to GameSimulator_StartGame, the
	// post-game's C1 01 (which end cinematic the client plays) and the rewards. 0 = not given (omitted;
	// the host keeps its [host] match_descriptors).
	Descriptors int64 `json:"descriptors,omitempty"`
	// ShaperSelect asks the host to run shaper select (D3-live step 4, dgserver --shaper-select) with the
	// roster's content; omitted when false (the host's [host] shaper_select decides, off by default).
	ShaperSelect bool `json:"shaperSelect,omitempty"`
	// FillTeams (B10d) asks the host to fill each team with bot players up to this many seats: a matchmade game
	// that started on --mm-fill-after with open seats (matchmaker.Match.Full false) gets the matchmaker's team
	// size, unless dgserver runs with --mm-bots=false. 0 = not asked (omitted): the host's [host] bots auto rule
	// goes by the descriptors' BotsFillTeams (0x400) as before. The descriptors stay the game's GameFlags: they
	// reach the client (C1 01, the simulator's +0x19E58), and the bit can't carry a team size.
	FillTeams int `json:"fillTeams,omitempty"`
	// LevelFlags are the level flags the host loads the level with and sends in GamePrepareForStart, so every client
	// loads it with them too: the client's level loader loads a markerset whose condition names value c only when bit
	// c is set. LevelFlagHalloween shows the map's Halloween decoration (a client with zz_Halloween.snap; dgserver
	// --halloween). 0 = none (omitted): the host keeps its dgsim.ini [dgsim] flags.
	LevelFlags int64 `json:"levelFlags,omitempty"`

	// MapRules (MAPRULES4) are the map's own victory rules and start level (maprules.go); nil = none (omitted).
	MapRules *MapRules `json:"mapRules,omitempty"`

	// SkinFallback (SKINFALL) is, per custom skin the server offers in this game, the pairs the host's filter
	// substitutes for a client that lacks the skin (only to a host that names FeatureSkinFall; omitted when empty: the
	// host then passes every message unchanged).
	SkinFallback []SkinFallback `json:"skinFallback,omitempty"`

	// Mod (MOD4, mods.go) is the mod the game is played with (only to a host that names FeatureMods; omitted when nil:
	// a classic game).
	Mod *GameMod `json:"mod,omitempty"`

	// Pause (PAUSE1, pause.go) are the pause's settings for this game (only to a host that names FeaturePause; written
	// last, omitted when nil: the host's pause is then off and it sends no pauseEvent).
	Pause *PauseRules `json:"pause,omitempty"`

	// Skins (SKINHOSTM; never sent) are the server's custom skins with its versions and the Noun names its roster
	// lists carry: the manager takes out of every roster it sends a host machine's host (createGame, updateRoster,
	// startGame) each skin that machine's copy doesn't hold in that version (skins.go).
	Skins []GameSkin `json:"-"`
}

// FeatureSkinFall is the host feature for the default skin shown to a client that lacks a custom one: createGame's
// SkinFallback and helloVerdict's Skins. The host (gms/core/replication/skin_fallback.h) rewrites every field that can
// name a skin's asset, per connection, to the asset's twin for a connection whose client lacks the skin; a connection
// it has no verdict skins for holds none.
const FeatureSkinFall = "skinfall"

// SkinFallback is one offered custom skin as the host's filter needs it: its name (as HelloVerdict.Skins names it) and
// its asset ids, each paired with its twin, the shipped asset a client that lacks the skin is shown instead (the skin's
// Noun -> the shaper's default Noun, a per-skin noun -> its variant, the ghost -> the default's ghost, each of its
// ServerEventDefs -> the default skin's def of the same event). Ids are asset ids (FNV-1 of the lower-cased
// "<name>.<class>"), each 1-0xFFFFFFFF; a pair is written [asset, twin]. The host refuses a createGame with a pair of
// another shape, and takes a skin whose pairs don't check (an id 0, a twin that is itself a skin's asset, an asset or
// twin missing from its copy) out of every list.
type SkinFallback struct {
	Name  string      `json:"name"`
	Pairs [][2]uint32 `json:"pairs"`
}

// LevelFlagHalloween is CreateGame.LevelFlags' bit for the Halloween decoration (setup/halloween.LevelFlag: the
// holiday markerset's condition hordeLevelsOnly, 0).
const LevelFlagHalloween = 1

// Modes of CreateGame: ModePractice is a game made by resetDedicatedServer (PRACTICE DAWNGATE, B8),
// ModePvP one made by the matchmaker (GameManager::startMatchmaking, B10a), ModeCustom a custom game (B15:
// resetDedicatedServer with kCreateGameFlags_Custom, PLAY > CUSTOM > CREATE GAME, or a practice group): its
// players gather in the client's custom lobby first, so the host holds every HelloReq until StartGame, and
// UpdateRoster tells it who may connect meanwhile.
const (
	ModePractice = "practice"
	ModePvP      = "pvp"
	ModeCustom   = "custom"
)

// UpdateRoster (B15, server -> host) is a custom game's lobby roster after a change (a player joined, left, was
// kicked or moved to another team): every human who may connect, with a provisional gameplay index and team. The
// host lets these users connect and holds their HelloReq until StartGame.
type UpdateRoster struct {
	Roster []RosterEntry `json:"roster"`
}

// StartGame (B15, server -> host) starts a custom game (its admin's GameManager::advanceGameState IN_GAME): the
// final roster, team 1 at gameplay indexes 0-4, team 2 at 5-9, the spectators (Spectator) at 10-14. The host
// answers the held HelloReqs with these slots and runs the pre-game.
type StartGame struct {
	Roster []RosterEntry `json:"roster"`

	// Rules are the custom game's match rules (the lobby's, checked by the server; package rules), omitted for the
	// standard game. FillTeams is the lobby's bots setting: the seats a team the host fills with bots, 0 = none; it
	// replaces createGame's fillTeams before the host plans its bots (omitted: createGame's stays). Both only to a host
	// with FeatureRules.
	Rules     *Rules `json:"rules,omitempty"`
	FillTeams *int   `json:"fillTeams,omitempty"`
	// PoolClasses are the shaper pool's PlayerClasses ("PC_Guardian") when the rules have one (RULES3; omitted for the
	// pool "all"): the host's bots draw only from them. The humans' lists in the roster hold only the pool already.
	PoolClasses []string `json:"poolClasses,omitempty"`
	// Victory is the lobby's win condition in numbers (WINBIND-B; omitted for Guardian only; only to a host with
	// FeatureMapRules2).
	Victory *Victory `json:"victory,omitempty"`
}

// Rules is a custom game's rules combination on the wire: one option id per category (rules.Combination's fields, a
// direct conversion: both grow together). Victory (WINLOBBY: the lobby's win condition's id) rides along for the log;
// the host reads the win condition from StartGame.Victory, the numbers, and ignores this member (a host from before
// it too: its rules object takes known members only).
type Rules struct {
	Pick       string `json:"pick"`
	ShaperPool string `json:"shaperPool"`
	Shop       string `json:"shop"`
	ItemPool   string `json:"itemPool"`
	Victory    string `json:"victory,omitempty"`
}

// GameReady says the level is loaded and the GMS port is bound.
type GameReady struct {
	Port int `json:"port"`
}

// AddPlayer says a HelloReq matched a roster entry.
type AddPlayer struct {
	User  int64 `json:"user"`
	Index int   `json:"index"`
}

// DisconnectPlayer says a player's GMS connection ended.
type DisconnectPlayer struct {
	User   int64  `json:"user"`
	Reason string `json:"reason"`
}

// Phases of reportGMSUpdate.
const (
	PhaseLoading  = "loading"
	PhasePreGame  = "preGame"
	PhaseInGame   = "inGame"
	PhasePostGame = "postGame"
)

// GMSUpdate is the heartbeat (every 5 s) and the phase report.
type GMSUpdate struct {
	Phase     string  `json:"phase"`
	ElapsedMs int64   `json:"elapsedMs"`
	Players   []int64 `json:"players"` // users connected to the GMS

	// Started: the host has taken startGame (a host with FeatureStartAck; omitted when false).
	Started bool `json:"started,omitempty"`
}

// PlayerFinish is one player's result. Stats keys: docs/HOST_CONTROL.md (won, team, kills, deaths,
// assists, creeps, gold, level, bestStreak, doubleKills, tripleKills, tetraKills, omniKills,
// durationMs, noun). Rewards is optional (B7c): the host's own proposal; dgserver decides the rewards
// either way and answers with PlayerRewards.
type PlayerFinish struct {
	User    int64            `json:"user"`
	Stats   map[string]int64 `json:"stats,omitempty"`
	Rewards *Rewards         `json:"rewards,omitempty"`
}

// Rewards is what a player gets for a game, as the post-game's C1 04 carries it (MATCH_FLOW.md *Match
// end and post-game (D8-static)*: loot bag asset id, Destiny, the bag points, at most 4 items, the FTUE
// byte) plus the crafting currency the duplicates give (B7c).
type Rewards struct {
	LootBag        uint32       `json:"lootBag"`
	Destiny        uint32       `json:"destiny"`
	CC             uint32       `json:"cc"`
	Items          []RewardItem `json:"items"`
	FTUE           bool         `json:"ftue"`
	BaseRoll       int          `json:"baseRoll"`
	WinPoints      int          `json:"winPoints"`
	WinAltPoints   int          `json:"winAltPoints"`
	FirstWinPoints int          `json:"firstWinPoints"`
	// Karma (D8c) is the karma part of C1 04 as dgserver counted it into the bag score: present in a matchmade
	// game's playerRewards (decided after the host's playerKarma), absent otherwise (omitted).
	Karma *Karma `json:"karma,omitempty"`
}

// Karma is C1 04's karma part (MATCH_FLOW.md *Surrender and the karma vote (D8b-core)* §4): +0x18 the bag
// points for karma, +0x1C/+0x20/+0x24 the karma votes the player got from its party, its team and the enemy team.
type Karma struct {
	Points int `json:"points"`
	Party  int `json:"party"`
	Team   int `json:"team"`
	Enemy  int `json:"enemy"`
}

// RewardItem is one item of C1 04: {catalogID, isDuplicate, duplicationAlternate}.
type RewardItem struct {
	CatalogID uint32 `json:"catalogId"`
	Duplicate bool   `json:"duplicate"`
	Alternate uint32 `json:"alternate"`
}

// PlayerRewards (server -> host, B7c) answers a finished game for one player: the rewards dgserver
// decided and stored, for the host's C1 04. Sent once per roster player who joined, after finishGame.
type PlayerRewards struct {
	User    int64   `json:"user"`
	Rewards Rewards `json:"rewards"`
}

// PlayerKarma (host -> server, D8c) is one player's karma votes in a matchmade game's post-game: the votes the
// other players' C1 03 masks gave it, by the voter's relation (party, team, enemy; the host's postgame TallyKarma).
// The host sends one per player in the post-game once the vote has closed (KarmaVotingDuration + grace after C1 02,
// so after finishGame); dgserver then decides that player's loot bag with the karma points and answers
// playerRewards (with Karma). A practice game has no karma vote and no playerKarma.
type PlayerKarma struct {
	User  int64 `json:"user"`
	Party int   `json:"party"`
	Team  int   `json:"team"`
	Enemy int   `json:"enemy"`
}

// FinishGame is the match result. Bindings (WINBIND-B) are team 1's and team 2's destructions of enemy Bindings, only
// when a Binding race ran (omitted otherwise), whatever ended the match; the reason "bindings" is that race's end.
type FinishGame struct {
	WinnerTeam int    `json:"winnerTeam"` // 0 = none
	DurationMs int64  `json:"durationMs"`
	Reason     string `json:"reason"`
	Bindings   []int  `json:"bindings,omitempty"`
}

// SeatStats (host -> server, M18) is one seat's statistics at the match's end, for every seat, bots included, sent
// before the playerFinish lines. Index is the gameplay index (0-9); User the Blaze user (persona) id as in
// playerFinish.user, 0 for a bot; Team, Noun and Role carry what playerFinish's team, noun and role stats carry. Stats
// is an object of integers (a bot's carries playerFinish's keys too, kills, deaths, assists, creeps, gold and level,
// so its seat gets the list's columns); an unknown key is stored and shown as it is. Sources is damage and heal by source, at
// most 24 entries, the largest first. Each map and list is left out when empty.
//
// M32 (MITEMS1): Inventory is the seat's final inventory, MaxInventory item asset ids by slot (0 = empty; slots 0-5
// items, 6-8 battle spells, 9-10 consumables), left out when empty or all 0 (Encode drops an all-zero list). Purchases
// is the seat's shop transactions in match order, at most MaxPurchases (the host drops later ones and counts them in
// the stat purchasesDropped). An older host sends neither; an older server ignores both.
type SeatStats struct {
	Index     int              `json:"index"`
	User      int64            `json:"user"`
	Bot       bool             `json:"bot"`
	Team      int              `json:"team"`
	Noun      int64            `json:"noun"`
	Role      int              `json:"role"`
	Stats     map[string]int64 `json:"stats,omitempty"`
	Sources   []StatSource     `json:"sources,omitempty"`
	Inventory []int64          `json:"inventory,omitempty"`
	Purchases []ItemEvent      `json:"purchases,omitempty"`
}

// MarshalJSON writes SeatStats with the contract's rule for Inventory: a list of empty slots only is left out, as an
// empty one.
func (m SeatStats) MarshalJSON() ([]byte, error) {
	type plain SeatStats
	p := plain(m)
	if allZero(p.Inventory) {
		p.Inventory = nil
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

func allZero(v []int64) bool {
	for _, x := range v {
		if x != 0 {
			return false
		}
	}
	return true
}

// The item fields' limits (M32): a seatStats inventory has MaxInventory slots, its purchases at most MaxPurchases
// entries (the server keeps no more of either).
const (
	MaxInventory = 11
	MaxPurchases = 150
)

// Kinds of an ItemEvent (M32).
const (
	ItemBuy  = "buy"  // a purchase, an upgrade or a consume-on-purchase
	ItemSell = "sell" // a sale
	ItemUndo = "undo" // the sale that undid the last purchase (REFUND1)
)

// ItemEvent is one row of seatStats.purchases (M32): Ms the match time in ms, Kind buy, sell or undo, ID the item's
// asset id (content.AssetID(name+".Item"), as in StatSource). Refused transactions, uses and swaps aren't sent.
type ItemEvent struct {
	Ms   int64  `json:"ms"`
	Kind string `json:"kind"`
	ID   int64  `json:"id"`
}

// StatSource is one row of seatStats.sources. Kind: basic, ability (Slot 0-3 = Q/W/E/R, 4 = passive), item and spell
// (ID = the match item's asset id, content.AssetID(name+".Item"); 0 = unknown), perk (ID = the stone modifier's SPID),
// role, other. Slot is written for an ability only (nil = left out); ID always.
type StatSource struct {
	Kind   string `json:"kind"`
	Slot   *int   `json:"slot,omitempty"`
	ID     int64  `json:"id"`
	Damage int64  `json:"damage"`
	Heal   int64  `json:"heal"`
}

// MatchTimeline (host -> server, M18) is the match's course, sent once after the seatStats lines: one sample per match
// minute (Sec, at most 180), each seat's and each team's arrays lined up with Sec, and the events (at most 300). Every
// list is left out when empty (a match under a minute has no samples).
type MatchTimeline struct {
	StepSec int             `json:"stepSec"`
	Sec     []int64         `json:"sec,omitempty"`
	Seats   []TimelineSeat  `json:"seats,omitempty"`
	Teams   []TimelineTeam  `json:"teams,omitempty"`
	Events  []TimelineEvent `json:"events,omitempty"`
}

// TimelineSeat is one seat's samples: total gold, XP, level and CS at each of MatchTimeline.Sec.
type TimelineSeat struct {
	Index int     `json:"index"`
	Gold  []int64 `json:"gold,omitempty"`
	XP    []int64 `json:"xp,omitempty"`
	Level []int64 `json:"level,omitempty"`
	CS    []int64 `json:"cs,omitempty"`
}

// TimelineTeam is one team's samples: its gold and kills at each of MatchTimeline.Sec.
type TimelineTeam struct {
	Team  int     `json:"team"`
	Gold  []int64 `json:"gold,omitempty"`
	Kills []int64 `json:"kills,omitempty"`
}

// TimelineEvent is one event of the match at Ms: kill (A the killer's seat or -1, B the victim's seat), structure (A the
// destroying team, B the structure's kind), well (A the team, B the well), guardian (A the winning team); MSTATS1 fixes
// the set.
type TimelineEvent struct {
	Ms   int64  `json:"ms"`
	Kind string `json:"kind"`
	A    int    `json:"a"`
	B    int    `json:"b"`
}

// GMSError is an error report; Fatal means the host gives up: since H5 the match ends as aborted
// (Outcome.Error) unless finishGame came first, and a host that hasn't exited within the exit
// timeout is killed.
type GMSError struct {
	Code  int    `json:"code"`
	Text  string `json:"text"`
	Fatal bool   `json:"fatal"`
}

// reportGMSError's codes (H5; gms/core/control/messages.h kErr*, the same numbers and names;
// docs/HOST_CONTROL.md *A frozen host (H5)*).
const (
	ErrGMSEndpoint   = 1 // the GMS port could not be bound (gms_script's host mode, the host DLL since PORTSTUCK; fatal, exit code 2)
	ErrTickStalled   = 2 // the host's watchdog: no server tick for [host] watchdog_s (fatal; the host exits with code 6)
	ErrStepFailing   = 3 // a step of the host's frame threw in every run for [host] step_fail_s (fatal; exit code 7)
	ErrStepException = 4 // a step of the host's frame threw; that run was skipped and the tick went on (not fatal)
	ErrLevelLoad     = 5 // the host DLL's level did not load (PORTSTUCK; fatal, exit code 2, but not the port's fault)
)

// ErrorName names a reportGMSError code as both sides do: "GMS endpoint", "tick stalled", "step
// failing", "step exception", "level load"; "error" for any other.
func ErrorName(code int) string {
	switch code {
	case ErrGMSEndpoint:
		return "GMS endpoint"
	case ErrTickStalled:
		return "tick stalled"
	case ErrStepFailing:
		return "step failing"
	case ErrStepException:
		return "step exception"
	case ErrLevelLoad:
		return "level load"
	}
	return "error"
}

// LogoutGMS is the host's last line before it exits.
type LogoutGMS struct{}

// RemovePlayer says a player left on the Blaze side.
type RemovePlayer struct {
	User   int64  `json:"user"`
	Reason string `json:"reason"`
}

// AbortGame tells the host to end the match without a result and exit.
type AbortGame struct {
	Reason string `json:"reason"`
}

// VerifyHello is the host asking who is behind a GMS connection: Addr is the connection's address as the host sees it
// ("ip:port"), User the id its HelloReq claims. The host holds the HelloReq until the verdict.
type VerifyHello struct {
	Addr string `json:"addr"`
	User int64  `json:"user"`

	// Flow is a host machine's relay annotation (REGION5, region_link.go): who is behind Addr at its match gateway.
	// Only the relay adds it (it drops a host's own); the main server reads it only for a match on such a machine.
	Flow *HelloFlow `json:"flow,omitempty"`
}

// HelloVerdict answers VerifyHello, echoing its Addr and User.
type HelloVerdict struct {
	Addr string `json:"addr"`
	User int64  `json:"user"`
	OK   bool   `json:"ok"`

	// Skins (SKINFALL, only to a host that names FeatureSkinFall) are the custom skins of the game (CreateGame's
	// SkinFallback names) the connection's client holds in the server's version; omitted when none. The host shows a
	// client the default for every skin of the game it doesn't name here.
	Skins []string `json:"skins,omitempty"`
}

// AgentHello is an agent's first line (H2). Name identifies the host machine in the logs and in
// Match.Site; Nonce (32 hex digits, fresh per connection) is the agent's challenge to the server.
type AgentHello struct {
	Name  string `json:"name"`
	Nonce string `json:"nonce"`
	Build string `json:"build"`
}

// AgentChallenge answers AgentHello: the server's own fresh nonce, and its proof that it knows the
// key (agentProof over both nonces), so an agent never works for a server without the key.
type AgentChallenge struct {
	Nonce string `json:"nonce"`
	Proof string `json:"proof"`
}

// AgentAuth is the agent's proof (agentProof over both nonces, its name and the three fields here)
// and what it offers: Bind is the address its hosts' GMS ports bind (DGGMS_BIND's host), Public the
// address clients are told (NotifyGameSetup's HNET), Ports its GMS port range ("10042-10051").
type AgentAuth struct {
	Proof  string `json:"proof"`
	Bind   string `json:"bind"`
	Public string `json:"public"`
	Ports  string `json:"ports"`

	// REGION1, the TLS link only (link.go): the host machine's match gateway ("IPv4:port") and its key's
	// pin (64 hex), and its host copy's map archives (lower-case archive name -> SHA-256 hex)
	Gateway string            `json:"gateway,omitempty"`
	Pin     string            `json:"pin,omitempty"`
	Maps    map[string]string `json:"maps,omitempty"`
	// SKINHOSTM, the TLS link only: its host copy's custom skins with their versions, from the copy's setup record
	// (skinset; at most MaxOfferedSkins, each name once). Not in the proof (link.go checkLinkOffer). Absent = none.
	Skins []OfferedSkin `json:"skins,omitempty"`
	// MOD4, the TLS link only: its host copy's mods with their builds' versions (mods.go; at most MaxOfferedMods, each
	// id once). Not in the proof. Absent = none: a modded game never runs on such a machine.
	Mods []OfferedMod `json:"mods,omitempty"`
}

// OfferedSkin is a custom skin and its version (skinc's per-skin SHA-256, 64 lower-case hex) as a host machine's
// agentAuth and the main server's agentReady name them (SKINHOSTM).
type OfferedSkin struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// AgentReady says the agent is registered. Addr is the agent's address as the server sees it: the
// hosts it starts must dial in from that address.
type AgentReady struct {
	Addr string `json:"addr"`

	// REGION1, the TLS link only: the main server's clock (Unix ms) and its start ("20061102-150405",
	// UTC), which names the agent's match folders
	Now     int64  `json:"now,omitempty"`
	Started string `json:"started,omitempty"`
	// SKINHOSTM: the custom skins this server offers with its versions, so the agent's log can name what its own copy
	// lacks or holds in another version (an agent before SKINHOSTM ignores it)
	Skins []OfferedSkin `json:"skins,omitempty"`
}

// AgentStatus is the agent's heartbeat (every 5 s): the matches whose hosts run there.
type AgentStatus struct {
	Hosts []int64 `json:"hosts"`
}

// LaunchHost asks an agent to start a host for a match: DGGMS_MATCH, DGGMS_TOKEN and the port of
// DGGMS_BIND (on the agent's bind address). DGGMS_CONTROL is the address the agent itself dialed.
type LaunchHost struct {
	Match int64  `json:"match"`
	Token string `json:"token"`
	Port  int    `json:"port"`

	// REGION1, the TLS link only: the main server's host options (DGGMS_OPTIONS); the agent replaces
	// only its own net_limit_shared_ips
	Options string `json:"options,omitempty"`
}

// HostStarted answers LaunchHost: the process runs (PID on the agent's machine).
type HostStarted struct {
	Match int64 `json:"match"`
	PID   int   `json:"pid"`
}

// HostFailed answers LaunchHost: no process was started.
type HostFailed struct {
	Match int64  `json:"match"`
	Error string `json:"error"`
}

// KillHost asks the agent to kill a match's host.
type KillHost struct {
	Match int64 `json:"match"`
}

// HostExited says a match's host has exited (Code is its exit code).
type HostExited struct {
	Match int64 `json:"match"`
	Code  int   `json:"code"`
}

func (Hello) Type() string            { return THello }
func (CreateGame) Type() string       { return TCreateGame }
func (GameReady) Type() string        { return TGameReady }
func (AddPlayer) Type() string        { return TAddPlayer }
func (DisconnectPlayer) Type() string { return TDisconnectPlayer }
func (GMSUpdate) Type() string        { return TReportGMSUpdate }
func (PlayerFinish) Type() string     { return TPlayerFinish }
func (FinishGame) Type() string       { return TFinishGame }
func (GMSError) Type() string         { return TReportGMSError }
func (LogoutGMS) Type() string        { return TLogoutGMS }
func (RemovePlayer) Type() string     { return TRemovePlayer }
func (AbortGame) Type() string        { return TAbortGame }
func (PlayerRewards) Type() string    { return TPlayerRewards }
func (PlayerKarma) Type() string      { return TPlayerKarma }
func (UpdateRoster) Type() string     { return TUpdateRoster }
func (StartGame) Type() string        { return TStartGame }
func (SeatStats) Type() string        { return TSeatStats }
func (MatchTimeline) Type() string    { return TMatchTimeline }
func (VerifyHello) Type() string      { return TVerifyHello }
func (HelloVerdict) Type() string     { return THelloVerdict }
func (AgentHello) Type() string       { return TAgentHello }
func (AgentChallenge) Type() string   { return TAgentChallenge }
func (AgentAuth) Type() string        { return TAgentAuth }
func (AgentReady) Type() string       { return TAgentReady }
func (AgentStatus) Type() string      { return TAgentStatus }
func (LaunchHost) Type() string       { return TLaunchHost }
func (HostStarted) Type() string      { return THostStarted }
func (HostFailed) Type() string       { return THostFailed }
func (KillHost) Type() string         { return TKillHost }
func (HostExited) Type() string       { return THostExited }

// Encode returns msg as one line: {"t":"<type>",<fields>}\n, the fields in struct order, map keys
// sorted, strings as raw UTF-8 (only '"', '\\', control characters, U+2028 and U+2029 escaped; the
// C++ writer does the same, so both sides write identical lines).
func Encode(msg Message) ([]byte, error) {
	var body bytes.Buffer
	enc := json.NewEncoder(&body)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(msg); err != nil {
		return nil, err
	}
	fields := bytes.TrimRight(body.Bytes(), "\n")
	var b bytes.Buffer
	b.WriteString(`{"t":"`)
	b.WriteString(msg.Type()) // plain ASCII names
	b.WriteByte('"')
	if len(fields) > 2 { // not "{}"
		b.WriteByte(',')
		b.Write(fields[1:])
	} else {
		b.WriteByte('}')
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// ErrUnknownType is returned by Decode for a well-formed line with an unknown "t".
var ErrUnknownType = errors.New("gmshost: unknown message type")

// messageTypes are the decodable messages, one zero value each, by "t".
var messageTypes = func() map[string]Message {
	out := map[string]Message{}
	for _, m := range []Message{Hello{}, CreateGame{}, GameReady{}, AddPlayer{}, DisconnectPlayer{}, GMSUpdate{},
		PlayerFinish{}, FinishGame{}, GMSError{}, LogoutGMS{}, RemovePlayer{}, AbortGame{}, PlayerRewards{},
		PlayerKarma{}, UpdateRoster{}, StartGame{}, SeatStats{}, MatchTimeline{}, VerifyHello{}, HelloVerdict{}, PauseEvent{}, AgentHello{}, AgentChallenge{}, AgentAuth{}, AgentReady{}, AgentStatus{}, LaunchHost{}, HostStarted{},
		HostFailed{}, KillHost{}, HostExited{}} {
		out[m.Type()] = m
	}
	return out
}()

// Decode parses one line (without or with its newline). Unknown fields are ignored, so either side
// can add fields first. The message comes back as its value type (Hello, not *Hello), so callers
// switch on values.
func Decode(line []byte) (Message, error) {
	var head struct {
		T *string `json:"t"`
	}
	if err := json.Unmarshal(line, &head); err != nil {
		return nil, fmt.Errorf("gmshost: bad line: %w", err)
	}
	if head.T == nil {
		return nil, errors.New(`gmshost: line without "t"`)
	}
	zero, ok := messageTypes[*head.T]
	if !ok {
		return nil, fmt.Errorf("%w %q", ErrUnknownType, *head.T)
	}
	p := reflect.New(reflect.TypeOf(zero)) // a *T for the T registered under this "t"
	if err := json.Unmarshal(line, p.Interface()); err != nil {
		return nil, fmt.Errorf("gmshost: bad %s: %w", *head.T, err)
	}
	return p.Elem().Interface().(Message), nil
}

// ErrTooLong is LineReader's error for a line over its limit; it ends the reader.
var ErrTooLong = bufio.ErrTooLong

// LineReader reads control lines of at most its limit: PreAuthMaxLine until SetMax raises it (after the peer's
// authentication), so a connection's first lines can't make the server buffer much. Unlike a bufio.Scanner, whose
// buffer can't grow after its first read, the limit may change between lines; what was read ahead stays buffered.
type LineReader struct {
	br  *bufio.Reader
	max int
	buf []byte
	err error // sticky: ErrTooLong or the read error
}

// NewLineReader reads lines from r, at most PreAuthMaxLine bytes each until SetMax.
func NewLineReader(r io.Reader) *LineReader {
	return &LineReader{br: bufio.NewReaderSize(r, 4096), max: PreAuthMaxLine}
}

// SetMax sets the longest line Next returns (bytes, without "\r\n"), from the next line on.
func (r *LineReader) SetMax(n int) { r.max = n }

// Max is the reader's limit.
func (r *LineReader) Max() int { return r.max }

// Next returns the next non-empty line, without "\r\n"; it is valid until the next call. At the end it returns
// io.EOF (or the read error; ErrTooLong for a line over the limit, which ends the reader).
func (r *LineReader) Next() ([]byte, error) {
	for {
		line, err := r.readLine()
		if err != nil {
			r.err = err
			return nil, err
		}
		line = bytes.TrimRight(line, "\r")
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if len(line) > r.max {
			r.err = ErrTooLong
			return nil, ErrTooLong
		}
		return line, nil
	}
}

// readLine reads up to the next "\n" (dropped) or the end, holding at most the limit plus "\r\n".
func (r *LineReader) readLine() ([]byte, error) {
	if r.err != nil {
		return nil, r.err
	}
	r.buf = r.buf[:0]
	for {
		frag, err := r.br.ReadSlice('\n')
		if len(r.buf)+len(frag) > r.max+2 {
			return nil, ErrTooLong
		}
		r.buf = append(r.buf, frag...)
		switch {
		case err == nil:
			return r.buf[:len(r.buf)-1], nil
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(r.buf) > 0:
			return r.buf, nil // the last line without its newline
		default:
			return nil, err
		}
	}
}
