package dgserver

// SITEDATA: the running server's side of the website's public JSON (internal/site's /api/site/: home, games,
// games/{id}, leaderboard). The site parses and range-checks the parameters, caches and answers; siteData makes the
// answers from what the game's own pages read: home.json's data without the client's extras (home.go), the match
// history without the asking player's parts (history.go: no "you", no earnings, no watched match), and the main
// menu's Leaderboard ranking (blaze/leaderboard.go's choice: by rating per game type, or by wins, with its minimum of
// games and its rule for a shown rating). Every player name goes through publicName; no answer carries a login name,
// an account or persona id, an address or an e-mail address.

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/project"
	"dawngate/server/internal/rating"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
)

// siteDataVersion is the format of the public JSON's answers: a page checks it, and a change that breaks a page raises
// it.
const siteDataVersion = 1

// siteSearchRows is how far down the ranking the leaderboard's q= searches (the ranking's rows are read once per
// search: an account below it isn't found).
const siteSearchRows = 1000

// siteRanking is what the leaderboard reads (*store.Store).
type siteRanking interface {
	Leaderboard(excludeFrom string, minGames, limit int, only map[int64]bool) ([]store.LeaderRow, error)
	RatingLeaderboard(mode, excludeFrom string, minGames, limit int, only map[int64]bool) ([]store.LeaderRow, error)
}

// siteData is site.PublicData for the running server.
type siteData struct {
	now  func() time.Time
	home func() homeData
	hist *history    // the match history (nil without a store: games answer 503)
	rank siteRanking // nil without a store: the leaderboard answers 503
	// the Leaderboard's settings (blaze.Server's, fixed at the start): by rating (--rating-leaderboard) per game type,
	// else by wins; the fewest games a ranked account has; whether players see a row's rating
	byRating bool
	minGames int
	// the activity rule (LBACTIVE): its numbers (0 games: off) and the accounts it lets the ranking list now
	// (blaze.Server.LeaderboardActive; nil: everyone)
	activeGames, activeDays int
	active                  func(excludeFrom string) (map[int64]bool, error)
	shown                   func(store.LeaderRow) (int64, bool)
	c                       *content.Content
	// hidden returns the personas whose players opted out of the public site (store.HiddenPersonas; nil without a
	// store: nobody)
	hidden func() (map[int64]bool, error)
	// loadouts is the loadout editor's server (LOADWEB1, siteloadout.go; nil: the editor answers 503)
	loadouts *blaze.Server
	// mods are the mods' boards there are now (MODRATE: blaze.Server.LeaderboardMods, the in-game Mods tab's; nil:
	// none)
	mods func() []blaze.LeaderboardMod
}

// newSiteData reads bz's settings now (they don't change while the server runs); hist is the history's reader (nil
// without a store).
func newSiteData(bz *blaze.Server, home func() homeData, hist *history) *siteData {
	d := &siteData{now: bz.Now, home: home, hist: hist, byRating: bz.RatingLeaderboard, minGames: bz.LeaderboardMinGames,
		shown: bz.ShownLeaderRating, c: bz.Content, loadouts: bz, active: bz.LeaderboardActive, mods: bz.LeaderboardMods}
	if bz.LeaderboardActiveGames > 0 {
		d.activeGames, d.activeDays = bz.LeaderboardActiveGames, max(bz.LeaderboardActiveDays, 1)
	}
	if bz.Store != nil { // never a nil *Store in the interface
		d.rank = bz.Store
		d.hidden = bz.Store.HiddenPersonas
	}
	return d
}

// errSiteNoStore is games' and the leaderboard's answer on a server without an account store.
var errSiteNoStore = &site.DataError{Status: 503, Text: "this server keeps no match history or leaderboard"}

// publicName is the one way a player's name gets into a public answer: the persona's display name as it is now
// (a deleted account's is store.DeletedName), or site.HiddenName for a player who opted out (SITEACCOUNT: hid, the
// answer's hiddenSet). findable is false for a hidden player and an empty name: the row stays, and the player can't be
// looked up by it (games?player=, leaderboard?q=). Bots never come here (historyName).
func (d *siteData) publicName(hid map[int64]bool, persona int64, name string) (shown string, findable bool) {
	if hid[persona] {
		return site.HiddenName, false
	}
	return name, name != ""
}

// hiddenSet is the personas whose players opted out, read once per answer (none without a store).
func (d *siteData) hiddenSet() (map[int64]bool, error) {
	if d.hidden == nil {
		return nil, nil
	}
	hid, err := d.hidden()
	if err != nil {
		return nil, fmt.Errorf("the public names: %w", err)
	}
	return hid, nil
}

// historyName is a seat's name in games and games/{id}: "Bot" for a bot; with --match-history-names off "" for every
// human (the game's rule, without its exception for the asking player: the site has none); else publicName.
func (d *siteData) historyName(hid map[int64]bool, s store.MatchSeat) string {
	switch {
	case s.Bot:
		return historyBot
	case !d.hist.names:
		return ""
	}
	name, _ := d.publicName(hid, s.PersonaID, s.Name)
	return name
}

// ---- home ----

// siteHome is /api/site/home: home.json (home.go) without the client page's extras (the Halloween switch) and with
// the Discord invite spelled out.
type siteHome struct {
	Version     int          `json:"version"`
	ServerTime  int64        `json:"serverTime"`
	Online      homeOnline   `json:"online"`
	Queue       *homeQueue   `json:"queue"`
	Matches     []homeMatch  `json:"matches"`
	CustomGames []homeCustom `json:"customGames"`
	Results     []homeResult `json:"results"`
	Server      siteServer   `json:"server"`
}

type siteServer struct {
	Release    string   `json:"release"`
	Map        string   `json:"map"`
	CustomMaps []string `json:"customMaps"`
	Discord    string   `json:"discord"` // the server's Discord invite link, "" for none (--discord-invite off)
}

// Home is /api/site/home.
func (d *siteData) Home() any {
	h := d.home()
	out := siteHome{Version: siteDataVersion, ServerTime: h.ServerTime, Online: h.Online, Queue: h.Queue,
		Matches: h.Matches, CustomGames: h.CustomGames, Results: h.Results,
		Server: siteServer{Release: h.Server.Release, Map: h.Server.Map, CustomMaps: h.Server.CustomMaps}}
	switch {
	case h.Server.Discord == nil:
		out.Server.Discord = project.DiscordInvite // --discord-invite community: the project's
	default:
		out.Server.Discord = *h.Server.Discord
	}
	return out
}

// ---- games ----

// siteGames is /api/site/games: games.json's page without the asking player's parts.
type siteGames struct {
	Version    int            `json:"version"`
	ServerTime int64          `json:"serverTime"`
	Names      bool           `json:"names"`  // the server shows players' names (--match-history-names)
	Player     *historyPlayer `json:"player"` // the list's player (player=), null for everyone's games
	Matches    []siteMatch    `json:"matches"`
	More       bool           `json:"more"`
	NextBefore int64          `json:"nextBefore"`
}

type siteMatch struct {
	historyHead
	Seats []siteSeat `json:"seats"`
}

// siteSeat is games.json's seat without "you" and "earned".
type siteSeat struct {
	Seat     int    `json:"seat"`
	Team     int    `json:"team"`
	Name     string `json:"name"` // the player's name, "Bot", or "" (names off, or not shown)
	Bot      bool   `json:"bot"`
	Shaper   string `json:"shaper"`
	Noun     uint32 `json:"noun"`
	Role     int    `json:"role"`
	RoleName string `json:"roleName"`
	Won      bool   `json:"won"`
	Left     bool   `json:"left"`
	Kills    int64  `json:"kills"`
	Deaths   int64  `json:"deaths"`
	Assists  int64  `json:"assists"`
	CS       int64  `json:"cs"`
	Gold     int64  `json:"gold"`
	Level    int64  `json:"level"`
}

// siteGame is /api/site/games/{id}: game.json without the asking player's parts.
type siteGame struct {
	Version    int             `json:"version"`
	ServerTime int64           `json:"serverTime"`
	Names      bool            `json:"names"`
	Match      siteMatchDetail `json:"match"`
}

type siteMatchDetail struct {
	historyHead
	Seats    []siteSeatDetail            `json:"seats"`
	Timeline json.RawMessage             `json:"timeline"`
	ItemInfo map[string]*historyItemInfo `json:"itemInfo"`
}

type siteSeatDetail struct {
	siteSeat
	Stats     map[string]int64  `json:"stats"`
	Sources   []historySource   `json:"sources"`
	Items     []historyItem     `json:"items"`
	Purchases []historyPurchase `json:"purchases"`
}

// siteSeatOf is the history's seat with the site's name.
func (d *siteData) siteSeatOf(hid map[int64]bool, h historySeat, s store.MatchSeat) siteSeat {
	return siteSeat{Seat: h.Seat, Team: h.Team, Name: d.historyName(hid, s), Bot: h.Bot, Shaper: h.Shaper, Noun: h.Noun,
		Role: h.Role, RoleName: h.RoleName, Won: h.Won, Left: h.Left, Kills: h.Kills, Deaths: h.Deaths, Assists: h.Assists,
		CS: h.CS, Gold: h.Gold, Level: h.Level}
}

// Games is /api/site/games: a page of matches, newest first, of every type or one (type=), everyone's or one
// player's (player=, by the display name as it is now; refused with the names off, as the game refuses another
// player's list). Every stored game is in it, a custom game its admin made Unrated too (marked "unrated").
func (d *siteData) Games(q site.GamesQuery) (any, error) {
	if d.hist == nil {
		return nil, errSiteNoStore
	}
	typ := q.Type
	if typ == "" {
		typ = historyTypeAll
	}
	if !historyTypes[typ] {
		return nil, site.BadRequest("type must be all, practice, standard, draft or custom")
	}
	out := siteGames{Version: siteDataVersion, ServerTime: d.now().Unix(), Names: d.hist.names, Matches: []siteMatch{}}
	hid, err := d.hiddenSet()
	if err != nil {
		return nil, err
	}
	var persona int64
	if q.Player != "" {
		if !d.hist.names {
			return nil, site.Forbidden("this server doesn't show players' names, so it lists no player's games")
		}
		// a player who hid the name is answered as an unknown one (the answer tells nothing about the opt-out)
		_, p, ok := d.hist.st.PersonaByName(q.Player)
		name, findable := d.publicName(hid, p.ID, p.Name)
		if !ok || !findable {
			return nil, site.NotFound("no player of that name")
		}
		persona, out.Player = p.ID, &historyPlayer{Name: name}
	}
	ms, err := d.hist.st.MatchesWhere(persona, q.Before, q.N+1, historyKeep(typ, true))
	if err != nil {
		return nil, fmt.Errorf("match history: %w", err)
	}
	if len(ms) > q.N {
		ms, out.More = ms[:q.N], true
		out.NextBefore = ms[q.N-1].ID
	}
	for _, m := range ms {
		sm := siteMatch{historyHead: d.hist.head(m), Seats: []siteSeat{}}
		for _, s := range m.Seats {
			sm.Seats = append(sm.Seats, d.siteSeatOf(hid, d.hist.seat(s, 0, 0), s))
		}
		out.Matches = append(out.Matches, sm)
	}
	return out, nil
}

// Game is /api/site/games/{id}: one match with every seat's statistics, sources, items and purchases, the timeline
// and the items' tooltips.
func (d *siteData) Game(id int64) (any, error) {
	if d.hist == nil {
		return nil, errSiteNoStore
	}
	m, found, err := d.hist.st.Match(id)
	if err != nil {
		return nil, fmt.Errorf("match history: match %d: %w", id, err)
	}
	if !found {
		return nil, site.NotFound("no such match")
	}
	hid, err := d.hiddenSet()
	if err != nil {
		return nil, err
	}
	det := d.hist.detail(m, 0, 0)
	out := siteGame{Version: siteDataVersion, ServerTime: d.now().Unix(), Names: d.hist.names,
		Match: siteMatchDetail{historyHead: det.historyHead, Seats: []siteSeatDetail{}, Timeline: det.Timeline,
			ItemInfo: det.ItemInfo}}
	for i, sd := range det.Seats {
		out.Match.Seats = append(out.Match.Seats, siteSeatDetail{siteSeat: d.siteSeatOf(hid, sd.historySeat, m.Seats[i]),
			Stats: sd.Stats, Sources: sd.Sources, Items: sd.Items, Purchases: sd.Purchases})
	}
	return out, nil
}

// ---- the leaderboard ----

// siteLeaderboard is /api/site/leaderboard.
type siteLeaderboard struct {
	Version    int    `json:"version"`
	ServerTime int64  `json:"serverTime"`
	Ranking    string `json:"ranking"` // "rating" (--rating-leaderboard on) or "wins"
	// Type is the ranking's game type (standard, draft, custom) by rating, "" by wins; Types are the types there are
	// ([] by wins)
	Type  string   `json:"type"`
	Types []string `json:"types"`
	// Mods are the mods' boards there are (MODRATE: the in-game Leaderboard's Mods tab), each a type= of its own
	// ("mod:<id>") with the mod's title (left out by wins or without one, so the answer is as before)
	Mods     []blaze.LeaderboardMod `json:"mods,omitempty"`
	MinGames int                    `json:"minGames"` // the fewest games a ranked player has (rated games by rating)
	// ActiveGames and ActiveDays are the activity rule (LBACTIVE): a listed player has at least activeGames rated
	// games of any type in the last activeDays days; 0 and 0 when the server has no such rule
	ActiveGames int             `json:"activeGames"`
	ActiveDays  int             `json:"activeDays"`
	Q           string          `json:"q,omitempty"`
	Rows        []siteLeaderRow `json:"rows"`
	More        bool            `json:"more"` // more rows than n follow (by rank, or matching q)
}

type siteLeaderRow struct {
	Rank   int    `json:"rank"` // in the whole ranking, also when q= filters
	Name   string `json:"name"` // "" when not shown
	Games  uint32 `json:"games"`
	Wins   uint32 `json:"wins"`
	Losses uint32 `json:"losses"`
	Shaper string `json:"shaper"` // the shaper with the most games of any kind, "" none known
	// Rating is the skill rating when players see it (the in-game Leaderboard's Rating column: --show-rating on and
	// at least minGames rated games of the ranking's type), else left out
	Rating *int64 `json:"rating,omitempty"`
}

// Leaderboard is /api/site/leaderboard: the main menu's Leaderboard as a player on the type's tab sees it (now; no
// rank arrows).
func (d *siteData) Leaderboard(q site.LeaderboardQuery) (any, error) {
	if d.rank == nil {
		return nil, errSiteNoStore
	}
	out := siteLeaderboard{Version: siteDataVersion, ServerTime: d.now().Unix(), Ranking: "wins", Types: []string{},
		MinGames: max(d.minGames, 1), ActiveGames: d.activeGames, ActiveDays: d.activeDays, Q: q.Q, Rows: []siteLeaderRow{}}
	limit := q.N + 1
	if q.Q != "" {
		limit = siteSearchRows
	}
	var rows []store.LeaderRow
	var only map[int64]bool // LBACTIVE: the in-game Leaderboard's activity rule
	var err error
	if d.active != nil {
		if only, err = d.active(""); err != nil {
			return nil, fmt.Errorf("leaderboard: %w", err)
		}
	}
	if d.byRating {
		out.Ranking, out.Types, out.Type = "rating", rating.Modes(), q.Type
		if out.Type == "" {
			out.Type = store.ModeStandard
		}
		if ms := d.modBoards(); len(ms) > 0 { // MODRATE: the mods' boards
			out.Mods = ms
		}
		if !slices.Contains(out.Types, out.Type) && !slices.ContainsFunc(out.Mods, func(m blaze.LeaderboardMod) bool {
			return m.ID == out.Type
		}) {
			return nil, site.BadRequest("type must be " + strings.Join(out.Types, ", ") + " or a board of mods")
		}
		rows, err = d.rank.RatingLeaderboard(out.Type, "", d.minGames, limit, only)
	} else {
		if q.Type != "" && q.Type != store.ModeStandard {
			return nil, site.BadRequest("this server ranks by wins: there is no " + q.Type + " ranking")
		}
		rows, err = d.rank.Leaderboard("", d.minGames, limit, only)
	}
	if err != nil {
		return nil, fmt.Errorf("leaderboard: %w", err)
	}
	hid, err := d.hiddenSet()
	if err != nil {
		return nil, err
	}
	want := strings.ToLower(q.Q)
	for i, r := range rows {
		name, findable := d.publicName(hid, r.PersonaID, r.Name)
		if want != "" && (!findable || !strings.Contains(strings.ToLower(name), want)) {
			continue
		}
		if len(out.Rows) == q.N {
			out.More = true
			break
		}
		row := siteLeaderRow{Rank: i + 1, Name: name, Games: r.Games, Wins: r.Wins, Losses: r.Games - min(r.Wins, r.Games),
			Shaper: d.shaperTitle(r.Shaper)}
		if v, ok := d.shown(r); ok {
			row.Rating = &v
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// shaperTitle is a shaper's title by its catalog id ("" for 0 or one the content doesn't know).
func (d *siteData) shaperTitle(id uint32) string {
	it, ok := d.c.Item(id)
	if !ok || id == 0 {
		return ""
	}
	if t := strings.TrimSpace(it.Title); t != "" {
		return t
	}
	return strings.TrimSpace(it.Name)
}

// ---- the logged-in player's own page (SITEACCOUNT: /api/site/account/me) ----

// siteMeGames is how many of the player's last games me lists.
const siteMeGames = 10

// siteRating is one game type's rating in me: the rated games and wins, and the rating where the player sees it (the
// in-game rule: --show-rating on and at least the leaderboard's minimum of rated games).
type siteRating struct {
	Type   string `json:"type"`
	Games  uint32 `json:"games"`
	Wins   uint32 `json:"wins"`
	Rating *int64 `json:"rating,omitempty"`
}

// siteModRating is one mod's board in me (MODRATE): the board's id ("mod:<id>", also its Type), the mod's title, and
// the board's rated games, wins and shown rating as siteRating's.
type siteModRating struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	siteRating
}

// siteRatingOf is h's rating in board as me shows it.
func (d *siteData) siteRatingOf(h store.History, board string) siteRating {
	r := h.RatingIn(board)
	sr := siteRating{Type: board, Games: r.Games, Wins: r.Wins}
	v := math.Round(r.OrStart().Value)
	if shown, ok := d.shown(store.LeaderRow{Rating: uint32(max(v, 0)), RatedGames: r.Games}); ok {
		sr.Rating = &shown
	}
	return sr
}

// modBoards are the mods' boards there are (nil: none or no rating Leaderboard).
func (d *siteData) modBoards() []blaze.LeaderboardMod {
	if d.mods == nil || !d.byRating {
		return nil
	}
	return d.mods()
}

// Player is me's part from the running server (site.PlayerData): the account's ratings per game type and its last
// games, newest first, every type and the Unrated ones too. The player's own seats carry the own display name, also
// with the names off or the name hidden (the game's exception for the asking player); every other seat follows
// historyName.
func (d *siteData) Player(a store.Account) (site.PlayerInfo, error) {
	out := site.PlayerInfo{}
	ratings := []siteRating{}
	for _, mode := range rating.Modes() {
		ratings = append(ratings, d.siteRatingOf(a.History, mode))
	}
	out.Ratings = ratings
	if ms := d.modBoards(); len(ms) > 0 { // MODRATE: the player's rating in each mod's board there is
		mrs := []siteModRating{}
		for _, m := range ms {
			mrs = append(mrs, siteModRating{ID: m.ID, Title: m.Title, siteRating: d.siteRatingOf(a.History, m.ID)})
		}
		out.ModRatings = mrs
	}
	games := []siteMatch{}
	if d.hist != nil && len(a.Personas) > 0 {
		hid, err := d.hiddenSet()
		if err != nil {
			return out, err
		}
		me := a.Personas[0]
		ms, err := d.hist.st.MatchesWhere(me.ID, 0, siteMeGames, historyKeep(historyTypeAll, true))
		if err != nil {
			return out, fmt.Errorf("match history: %w", err)
		}
		for _, m := range ms {
			sm := siteMatch{historyHead: d.hist.head(m), Seats: []siteSeat{}}
			for _, s := range m.Seats {
				seat := d.siteSeatOf(hid, d.hist.seat(s, 0, 0), s)
				if !s.Bot && s.PersonaID == me.ID {
					seat.Name = me.Name
				}
				sm.Seats = append(sm.Seats, seat)
			}
			games = append(games, sm)
		}
	}
	out.Games = games
	return out, nil
}
