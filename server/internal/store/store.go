// Package store keeps the server's accounts, personas and player content (roadmap B5, B7a).
//
// Login accepts any credentials: the first login with an email address creates the account and one
// persona on the fly. Ids are handed out in order from fixed bases, so a fresh store gives the first
// account the same ids every time.
//
// Persistence (ADR-4): a store opened with Open keeps everything in an SQLite database (dgserver:
// <data>\accounts.db; modernc.org/sqlite, pure Go) with a versioned schema (schema.go: a schema_version
// table and migrations applied at Open), WAL journal, synchronous writes and one connection, the one
// writer. Every method runs under the store's lock and in one transaction, reads the account from the
// database and returns copies; Update and UpdatePair write only the parts of an account that changed.
// The first Open of a folder that still has the JSON store of B7a-B13b (accounts.json) imports it and
// renames it to accounts.json.imported (legacy.go). New keeps a store in an in-memory database.
package store

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Id bases. Blaze ids are int64; the persona id doubles as the Blaze user id (BUID), as in other
// BlazeSDK 3.x emulators.
const (
	FirstUserID    int64 = 1000000001
	FirstPersonaID int64 = 2000000001
)

// MaxPersonaName is the longest persona name we make up from an email address.
const MaxPersonaName = 16

// FlagFTUEDone is bit 0 of an account's Flags (BGABasicData.FLAG): the player has completed the
// first-time-user experience, so PLAY opens the normal play screen instead of the Practice-only one
// (B7a: cGameEntryManager vtable +0xF0, 0x006816B0, returns account data +0xD10 & 1, and
// SetClientBasicInfo 0x00ACE210 stores FLAG there).
const FlagFTUEDone uint64 = 1

// Persona is one persona (display name) of an account.
type Persona struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Account is one user account and its player content.
type Account struct {
	UserID    int64     `json:"userID"`
	Email     string    `json:"email"`
	Personas  []Persona `json:"personas"`
	Created   time.Time `json:"created"`
	LastLogin time.Time `json:"lastLogin"` // the previous login (zero on the first one)

	// Player content (B7a). Granted is set once the new-account content (inventory, avatar,
	// currencies) has been given; an account created while the server had no content file gets it at
	// its next login with content.
	Granted bool   `json:"granted"`
	Level   uint32 `json:"level"`  // BGABasicData.ALEV (accounts start at 1)
	XP      uint32 `json:"xp"`     // BGABasicData.ALXP
	Flags   uint64 `json:"flags"`  // BGABasicData.FLAG; FlagFTUEDone
	Avatar  uint32 `json:"avatar"` // BGABasicData.AVTR: the avatar item's catalogID
	// Currencies: EC earned ("Destiny"), PC paid ("Waypoints"), CC (unknown; GetBalanceResponse CCBL).
	EC uint32 `json:"ec"`
	PC uint32 `json:"pc"`
	CC uint32 `json:"cc"`
	// Items is the inventory: catalogID -> count.
	Items map[uint32]uint32 `json:"items"`
	// Settings is the client's user settings (getUserSettings/saveUserSettings USET).
	Settings map[string]string `json:"settings"`
	// UserInfo is the user info attribute (UserSessions::setUserInfoAttribute; UserSessionExtendedData
	// UATT). The client sets bit 62 when the player dismisses the main menu's news overlay (B8).
	UserInfo uint64 `json:"userInfo"`
	// Stats holds stat values by group and name (Stats getStatsByGroupAsync); missing ones are "0".
	Stats map[string]map[string]string `json:"stats,omitempty"`

	// B7c: perk pages (BattlegroundsAccounts getPerkPageData/updatePerkPage, getCompleteData's PERK),
	// in page id order.
	PerkPages []PerkPage `json:"perkPages,omitempty"`
	// Commerce is the commerce profile the purchases add to (BGEcommerce getCommerceProfile).
	Commerce Commerce `json:"commerce,omitzero"`
	// FirstWinDay is the UTC day ("2006-01-02") of the last first-win-of-the-day bonus; "" = never.
	FirstWinDay string `json:"firstWinDay,omitempty"`

	// B7d: the profile's shaper and role history (Stats ShaperStats, ShaperHistoryStats, RoleHistoryStats).
	History History `json:"history,omitzero"`

	// B13b: the account's association lists (AssociationLists getLists, addUsersToList, removeUsersFromList).
	Lists Lists `json:"lists,omitzero"`

	// EconEpoch is the economy reset the account has had (M36, ECON3; schema 14): 0 = none. ECON7's login-time reset
	// runs for an account whose epoch is below the operator's economy_reset and then sets it.
	EconEpoch int64 `json:"econEpoch,omitempty"`
	// HideName is the player's opt-out of the public website (schema 15, accounts.public_name = 0): the site's public
	// JSON shows the account's display name as a placeholder and never finds it by name. false (the default) = shown.
	// Read with the account; changed only by SetPublicName (an Update never writes it, so a game's update that loaded
	// the account before the change can't undo it).
	HideName bool `json:"hideName,omitempty"`
	// NewLedger are the ledger rows this change adds (ECON3, ledger.go): a fn of Update (UpdateGroup, UpdatePair,
	// UpdateMany) appends them next to the balance or inventory change they record, and they are written in the same
	// transaction (or nothing is). Never loaded (Ledger reads the stored rows); the copy an update returns carries them
	// with their ID, Time and Balance filled in.
	NewLedger []LedgerEntry `json:"-"`
}

// ListMember is one member of an association list (B13b): a persona by its id (the Blaze user id, ListMemberId
// BLID), the name it had when it was added (PNAM) and when that was (ListMemberInfo TIME).
type ListMember struct {
	ID    int64     `json:"id"`
	Name  string    `json:"name"`
	Added time.Time `json:"added"`
}

// Lists are an account's association lists (B13b; server/internal/blaze/associationlists.go keeps them): its
// friends (mutual: each friend has this account's persona in its own Friends), the recent players (the other
// humans of its last games) and the users it blocked. Each is in the order the members were added, oldest first.
type Lists struct {
	Friends []ListMember `json:"friends,omitempty"`
	Recent  []ListMember `json:"recentPlayers,omitempty"`
	Blocked []ListMember `json:"blocked,omitempty"`
}

// Clone returns a deep copy of l.
func (l Lists) Clone() Lists {
	return Lists{Friends: slices.Clone(l.Friends), Recent: slices.Clone(l.Recent), Blocked: slices.Clone(l.Blocked)}
}

// IndexOf returns the index of the member with persona id in members, or -1.
func IndexOf(members []ListMember, id int64) int {
	return slices.IndexFunc(members, func(m ListMember) bool { return m.ID == id })
}

// History is an account's game history by shaper and by role (B7d; server/internal/progress fills it after
// each hosted game, server/internal/blaze/stats.go answers the profile's three keyed stat groups from it).
type History struct {
	// Shapers holds every game ever played, by the shaper's catalogID (Stats group ShaperStats, which the
	// client asks for all time: STAT_PERIOD_ALL_TIME, one period).
	Shapers map[uint32]GamesWon `json:"shapers,omitempty"`
	// Days holds the last days' games, one entry per UTC day with games, oldest first (ShaperHistoryStats
	// and RoleHistoryStats, which the client asks for by day: STAT_PERIOD_DAILY, 7 periods).
	Days []HistoryDay `json:"days,omitempty"`
	// Ranked counts the games the main menu's Leaderboard ranks by (LBMIN): PvP (matchmade) and custom games, never
	// practice games (solo or a practice group). Counted from the build that added it; earlier games aren't in it.
	Ranked GamesWon `json:"ranked,omitzero"`
	// Rating is the account's skill rating (RATING1, internal/rating): Glicko-2 from its rated games, the balanced PvP
	// and custom games. The zero value is an account without a rated game (the store reads the start values back as
	// it): use OrStart.
	Rating Rating `json:"rating,omitzero"`

	// ModeRatings are the ratings of the other game types (M30, MMR1): ModeDraft's and ModeCustom's, by type; a type
	// without a rated game has no entry (RatingIn gives the zero Rating). The standard rating is Rating.
	ModeRatings map[string]Rating `json:"modeRatings,omitempty"`
}

// Rating is a skill rating on the Glicko scale (internal/rating updates it): the rating, its deviation (RD) and the
// Glicko-2 volatility, and the rated games and wins it was made from.
type Rating struct {
	Value float64 `json:"value"`
	RD    float64 `json:"rd"`
	Vol   float64 `json:"vol"`
	Games uint32  `json:"games,omitempty"`
	Wins  uint32  `json:"wins,omitempty"`
}

// StartRating is a new account's rating (Glickman's defaults: 1500, RD 350, volatility 0.06; the schema's column
// defaults are the same).
var StartRating = Rating{Value: 1500, RD: 350, Vol: 0.06}

// OrStart is r, or StartRating's rating, RD and volatility when r has none (an RD of 0: an account made in memory, or
// read from the JSON store of the earlier builds); the games and wins are r's.
func (r Rating) OrStart() Rating {
	if r.RD <= 0 {
		r.Value, r.RD, r.Vol = StartRating.Value, StartRating.RD, StartRating.Vol
	}
	return r
}

// GamesWon is a count of games and of the wins among them.
type GamesWon struct {
	Games uint32 `json:"games"`
	Wins  uint32 `json:"wins"`
}

// HistoryDay is one UTC day of games.
type HistoryDay struct {
	Day     string               `json:"day"`               // "2006-01-02"
	Shapers map[uint32]ShaperDay `json:"shapers,omitempty"` // by the shaper's catalogID
	Roles   map[uint8]GamesWon   `json:"roles,omitempty"`   // by role: 1 gladiator, 2 tactician, 3 hunter, 4 predator
	Ranked  GamesWon             `json:"ranked,omitzero"`   // the day's part of History.Ranked (the daily ranking)
	// Rated is the day's part of History.Rating's games and wins, RatingBefore the rating before the day's first rated
	// game (the rating at the end of the day before; valid when Rated.Games > 0): the daily ranking by rating.
	Rated        GamesWon `json:"rated,omitzero"`
	RatingBefore float64  `json:"ratingBefore,omitempty"`

	// ModeRated is the same for the other game types (M30, MMR1), by type: only the types the day has rated games of.
	ModeRated map[string]ModeDay `json:"modeRated,omitempty"`
}

// ShaperDay is one shaper's games of one day: the eight values of a ShaperHistoryStats row, as totals (the
// client averages them over Games).
type ShaperDay struct {
	Games   uint32 `json:"games"`
	Wins    uint32 `json:"wins"`
	Kills   uint32 `json:"kills"`
	Deaths  uint32 `json:"deaths"`
	Assists uint32 `json:"assists"`
	Creeps  uint32 `json:"creeps"`  // creep score ("CS")
	Gold    uint32 `json:"gold"`    // "Vim", Dawngate's gold
	Seconds uint32 `json:"seconds"` // match time
}

// Clone returns a deep copy of h.
func (h History) Clone() History {
	c := History{Shapers: maps.Clone(h.Shapers), Ranked: h.Ranked, Rating: h.Rating, ModeRatings: maps.Clone(h.ModeRatings)}
	if h.Days != nil {
		c.Days = make([]HistoryDay, len(h.Days))
		for i, d := range h.Days {
			c.Days[i] = HistoryDay{Day: d.Day, Shapers: maps.Clone(d.Shapers), Roles: maps.Clone(d.Roles), Ranked: d.Ranked,
				Rated: d.Rated, RatingBefore: d.RatingBefore, ModeRated: maps.Clone(d.ModeRated)}
		}
	}
	return c
}

// Commerce is a Blaze::BGEcommerce::CommerceProfile's stored part: what the account spent and how many
// purchases it made, per currency (ASEC/ASPC, CTEC/CTPC; R11: the client keeps these four).
type Commerce struct {
	SpentEC uint32 `json:"spentEC,omitempty"`
	SpentPC uint32 `json:"spentPC,omitempty"`
	CountEC uint32 `json:"countEC,omitempty"`
	CountPC uint32 `json:"countPC,omitempty"`
}

// PerkPage is one stored perk page (Blaze::BattlegroundsAccounts::BGACompletePerkPage; R11's reading in
// docs/ACCOUNT_CONTENT.md §7).
type PerkPage struct {
	ID      uint32      `json:"id"`      // SUMM.PID: the page id, unique per account
	Name    string      `json:"name"`    // SUMM.NAME
	Version uint32      `json:"version"` // SUMM.VERS: the page's save version, >= 1
	Status  uint8       `json:"status"`  // SUMM.STAT: echoed by the client (1 for a new page; meaning open)
	Shapes  []PerkShape `json:"shapes,omitempty"`
}

// PerkShape is one placed perk shape (BGAPerkPageShape).
type PerkShape struct {
	ID       uint32    `json:"id"`       // PID: the PerkShape item's catalogID
	Cell     uint8     `json:"cell"`     // GIDX: row * 4 + column on the 4 x 4 board
	Rotation uint8     `json:"rotation"` // ROT: quarter turns, 0-3
	Gems     []PerkGem `json:"gems,omitempty"`
}

// PerkGem is one gem in a shape's socket (BGAPerkPageGem).
type PerkGem struct {
	ID     uint32 `json:"id"`     // GID: the Gem item's catalogID
	Socket uint8  `json:"socket"` // SIDX: index into PerkShape.socket
}

// Page returns the account's perk page with this id.
func (a *Account) Page(id uint32) *PerkPage {
	for i := range a.PerkPages {
		if a.PerkPages[i].ID == id {
			return &a.PerkPages[i]
		}
	}
	return nil
}

// IsSharedPage reports whether id is a shared perk page's (1 up, at most 255 of them), one that every shaper can use;
// an id over that is a shaper's own page (M45; blaze.ShaperPageID).
func IsSharedPage(id uint32) bool { return id <= 0xFF }

// SharedPages are the shared pages among pages, in their order (pages itself when all of them are).
func SharedPages(pages []PerkPage) []PerkPage {
	if !slices.ContainsFunc(pages, func(p PerkPage) bool { return !IsSharedPage(p.ID) }) {
		return pages
	}
	var out []PerkPage
	for _, p := range pages {
		if IsSharedPage(p.ID) {
			out = append(out, p)
		}
	}
	return out
}

// AddPage adds a new empty shared perk page ("Page <n>", the next id after the highest shared one, version 1, status 1)
// behind the other shared ones and before the shapers' own, and returns it.
func (a *Account) AddPage() PerkPage {
	var id uint32
	at, n := 0, 0
	for i, p := range a.PerkPages {
		if IsSharedPage(p.ID) {
			id, at, n = max(id, p.ID), i+1, n+1
		}
	}
	p := PerkPage{ID: id + 1, Name: "Page " + strconv.Itoa(n+1), Version: 1, Status: 1}
	a.PerkPages = slices.Insert(a.PerkPages, at, p)
	return p
}

// ClonePages returns a deep copy of pages.
func ClonePages(pages []PerkPage) []PerkPage {
	if pages == nil {
		return nil
	}
	out := make([]PerkPage, len(pages))
	for i, p := range pages {
		out[i] = p
		if p.Shapes != nil {
			out[i].Shapes = make([]PerkShape, len(p.Shapes))
			for j, s := range p.Shapes {
				out[i].Shapes[j] = s
				out[i].Shapes[j].Gems = append([]PerkGem(nil), s.Gems...)
			}
		}
	}
	return out
}

// PersonaName makes a persona name from an email address: the part before '@', letters, digits, '_'
// and '-' only, at most MaxPersonaName characters; "Player" if nothing is left.
func PersonaName(email string) string {
	local, _, _ := strings.Cut(strings.TrimSpace(email), "@")
	var b strings.Builder
	for _, r := range local {
		if r < 0x80 && (unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-') {
			b.WriteRune(r)
			if b.Len() == MaxPersonaName {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "Player"
	}
	return b.String()
}
