package dgserver

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/project"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
	"dawngate/server/internal/web"
)

// siteFixture is the history fixture (Alpha, Bravo, Charlie deleted; matches 1 practice, 2 PvP, 3 custom) with a
// leaderboard: Alpha 12 ranked games (7 wins), standard rating 1620 from 12 rated games and a draft rating; Bravo 10
// ranked (3 wins), rating 1710 from 3 rated games (below the minimum of rated games for a shown rating); a fourth
// player, Delta, 4 ranked games (under the minimum of games).
type siteFix struct {
	d   *siteData
	st  *store.Store
	ps  []int64 // persona ids: Alpha, Bravo, Charlie, Delta
	ids []int64 // account ids
}

func newSiteFix(t *testing.T, names bool) *siteFix {
	t.Helper()
	s, ps := historyFixture(t)
	c := historyContent(t)
	f := &siteFix{st: s, ps: ps}
	a, _, err := s.Login("delta@example.com", historyNow.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(a.UserID, func(a *store.Account) { a.Personas[0].Name = "Delta" }); err != nil {
		t.Fatal(err)
	}
	f.ps = append(f.ps, a.Personas[0].ID)
	for i, name := range []string{"Alpha", "Bravo", "Charlie", "Delta"} {
		acc, p, ok := s.PersonaByName(name)
		if !ok {
			if i == 2 { // deleted
				f.ids = append(f.ids, 0)
				continue
			}
			t.Fatalf("no %s", name)
		}
		f.ids = append(f.ids, acc.UserID)
		_ = p
	}
	set := func(i int, ranked store.GamesWon, r store.Rating, modes map[string]store.Rating) {
		if _, err := s.Update(f.ids[i], func(a *store.Account) {
			a.History.Ranked, a.History.Rating, a.History.ModeRatings = ranked, r, modes
			a.History.Shapers = map[uint32]store.GamesWon{histEmber: {Games: 5}, histFenmore: {Games: uint32(2 + 4*i)}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	set(0, store.GamesWon{Games: 12, Wins: 7}, store.Rating{Value: 1620.4, RD: 80, Vol: 0.06, Games: 12, Wins: 7},
		map[string]store.Rating{store.ModeDraft: {Value: 1555, RD: 90, Vol: 0.06, Games: 10, Wins: 6}})
	set(1, store.GamesWon{Games: 10, Wins: 3}, store.Rating{Value: 1710, RD: 120, Vol: 0.06, Games: 3, Wins: 3}, nil)
	set(3, store.GamesWon{Games: 4, Wins: 4}, store.Rating{Value: 1800, RD: 120, Vol: 0.06, Games: 4, Wins: 4}, nil)
	h := newHistory(s, c, names, func() time.Time { return historyNow }, func(who, f string, a ...any) {})
	bz := &blaze.Server{ShowRating: true, LeaderboardMinGames: 10}
	f.d = &siteData{now: func() time.Time { return historyNow }, hist: h, rank: s, byRating: true, minGames: 3,
		shown: bz.ShownLeaderRating, c: c, hidden: s.HiddenPersonas,
		home: func() homeData {
			discord := ""
			return homeData{Version: homeVersion, ServerTime: historyNow.Unix(), Matches: []homeMatch{},
				CustomGames: []homeCustom{{Title: "Fun", Map: "The Dawngate", Players: 2, Seats: 10}},
				Results: []homeResult{{MatchID: 2, Mode: "pvp", Kind: "PvP match", Winner: 2,
					Teams: [2]homeResultSide{{Shapers: []string{"Ember"}}, {Shapers: []string{"Fenmore"}, Bots: 1}}}},
				Online: homeOnline{Players: 3, InMatches: 0},
				Server: homeServer{Release: "v0.26", Map: "The Dawngate", Halloween: true, CustomMaps: []string{"Anshavar"},
					Discord: &discord}}
		}}
	return f
}

func asJSON(t *testing.T, v any, err error) string {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// asJSONf is asJSON for a call's two results.
func asJSONf(t *testing.T) func(any, error) string {
	return func(v any, err error) string { t.Helper(); return asJSON(t, v, err) }
}

func wantDataError(t *testing.T, what string, v any, err error, status int, text string) {
	t.Helper()
	var de *site.DataError
	if !errors.As(err, &de) || de.Status != status || !strings.Contains(de.Text, text) {
		t.Errorf("%s: %v %v, want %d %q", what, v, err, status, text)
	}
}

// noPrivate checks an answer for the fields and values no public answer may carry: the asking player's parts of
// the game's pages, ids of accounts and personas, login names, e-mail addresses, IP addresses.
func noPrivate(t *testing.T, what, body string, f *siteFix) {
	t.Helper()
	var keys func(v any)
	bad := map[string]bool{"you": true, "earned": true, "earnings": true, "watched": true, "userId": true,
		"user": true, "personaId": true, "persona": true, "account": true, "accountId": true, "login": true,
		"email": true, "address": true, "ip": true, "halloween": true, "enid": true}
	keys = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, y := range x {
				if bad[k] {
					t.Errorf("%s: private field %q", what, k)
				}
				keys(y)
			}
		case []any:
			for _, y := range x {
				keys(y)
			}
		}
	}
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	keys(v)
	for i, id := range append(append([]int64{}, f.ps...), f.ids...) {
		if id != 0 && strings.Contains(body, strconv.FormatInt(id, 10)) {
			t.Errorf("%s: carries id %d (#%d)", what, id, i)
		}
	}
	if strings.Contains(body, "@") || strings.Contains(strings.ToLower(body), "example.com") {
		t.Errorf("%s: carries a login name or address: %s", what, body)
	}
	if regexp.MustCompile(`\b\d{1,3}\.\d{1,3}\.\d{1,3}\.\d{1,3}\b`).MatchString(body) {
		t.Errorf("%s: carries an IP address", what)
	}
}

// stripKeys removes keys from every object of a JSON text (the history's asking-player parts) and returns it
// compacted.
func stripKeys(t *testing.T, body string, drop ...string) string {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		t.Fatal(err)
	}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, k := range drop {
				delete(x, k)
			}
			for _, y := range x {
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(v)
	b, _ := json.Marshal(v)
	return string(b)
}

// home: home.json's data without the Halloween switch, the Discord box spelled out.
func TestSiteDataHome(t *testing.T) {
	f := newSiteFix(t, true)
	body := asJSON(t, f.d.Home(), nil)
	noPrivate(t, "home", body, f)
	for _, want := range []string{`"version":1`, `"online":{"players":3,"inMatches":0,"matches":0}`, `"queue":null`,
		`"customGames":[{"title":"Fun","map":"The Dawngate","players":2,"seats":10,"spectators":0,"bots":false,"private":false}]`,
		`"results":[{"matchId":2,`, `"shapers":["Fenmore"],"bots":1`,
		`"server":{"release":"v0.26","map":"The Dawngate","customMaps":["Anshavar"],"discord":""}`} {
		if !strings.Contains(body, want) {
			t.Errorf("home lacks %s:\n%s", want, body)
		}
	}
	// the community's invite (--discord-invite community) and an own one
	inner := f.d.home
	for _, c := range []struct {
		discord *string
		want    string
	}{{nil, project.DiscordInvite}, {ptr("https://discord.gg/abc123"), "https://discord.gg/abc123"}} {
		f.d.home = func() homeData { h := inner(); h.Server.Discord = c.discord; return h }
		if got := f.d.Home().(siteHome).Server.Discord; got != c.want {
			t.Errorf("discord %v: %q, want %q", c.discord, got, c.want)
		}
	}
}

func ptr(s string) *string { return &s }

// games and games/{id} are the game's games.json and game.json for a request without me=: the same fields and values
// but "you", "earned" and "earnings"; the names rule as in the game; no private field.
func TestSiteDataMirrorsHistory(t *testing.T) {
	for _, names := range []bool{true, false} {
		f := newSiteFix(t, names)
		for _, c := range []struct {
			kind, query string
			site        func() (any, error)
		}{
			{web.HistoryGames, "n=2", func() (any, error) { return f.d.Games(site.GamesQuery{N: 2}) }},
			{web.HistoryGames, "n=2&before=2", func() (any, error) { return f.d.Games(site.GamesQuery{N: 2, Before: 2}) }},
			{web.HistoryGames, "n=20&type=practice", func() (any, error) {
				return f.d.Games(site.GamesQuery{N: 20, Type: "practice"})
			}},
			{web.HistoryGame, "id=2", func() (any, error) { return f.d.Game(2) }},
			{web.HistoryGame, "id=3", func() (any, error) { return f.d.Game(3) }},
		} {
			q, _ := url.ParseQuery(c.query)
			code, hb := f.d.hist.Serve(c.kind, q, nil)
			if code != 200 {
				t.Fatalf("%s %s: %d %s", c.kind, c.query, code, hb)
			}
			v, err := c.site()
			body := asJSON(t, v, err)
			noPrivate(t, c.kind+"?"+c.query, body, f)
			if got, want := stripKeys(t, body), stripKeys(t, string(hb), "you", "earned", "earnings"); got != want {
				t.Errorf("names %v, %s %s:\n site %s\n game %s", names, c.kind, c.query, got, want)
			}
		}
	}
}

// The names: a human's display name as it is now, "Bot" for a bot, a deleted account's "Deleted player"; with the
// names off every human's name is "". player= lists one player's games, refused with the names off.
func TestSiteDataGamesNames(t *testing.T) {
	f := newSiteFix(t, true)
	body := asJSONf(t)(f.d.Games(site.GamesQuery{N: 20}))
	for _, want := range []string{`"name":"Alpha"`, `"name":"Bravo"`, `"name":"` + store.DeletedName + `"`, `"name":"Bot"`,
		`"names":true`, `"player":null`} {
		if !strings.Contains(body, want) {
			t.Errorf("names on: lacks %s", want)
		}
	}
	v, err := f.d.Games(site.GamesQuery{N: 20, Player: "bravo"})
	g := v.(siteGames)
	if err != nil || g.Player == nil || g.Player.Name != "Bravo" || len(g.Matches) != 2 || g.Matches[0].ID != 3 {
		t.Errorf("player=bravo: %+v %v", v, err)
	}
	v, err = f.d.Games(site.GamesQuery{N: 20, Player: "Nobody"})
	wantDataError(t, "unknown player", v, err, 404, "no player of that name")
	v, err = f.d.Games(site.GamesQuery{N: 20, Player: "Charlie"}) // deleted: no longer found by name
	wantDataError(t, "deleted player", v, err, 404, "no player of that name")
	v, err = f.d.Games(site.GamesQuery{N: 20, Type: "ranked"})
	wantDataError(t, "bad type", v, err, 400, "type must be all, practice, standard, draft or custom")

	off := newSiteFix(t, false)
	body = asJSONf(t)(off.d.Games(site.GamesQuery{N: 20}))
	for _, name := range []string{"Alpha", "Bravo", store.DeletedName} {
		if strings.Contains(body, name) {
			t.Errorf("names off: %s shows", name)
		}
	}
	if !strings.Contains(body, `"name":"Bot"`) || !strings.Contains(body, `"names":false`) {
		t.Errorf("names off: %s", body)
	}
	v, err = off.d.Games(site.GamesQuery{N: 20, Player: "Alpha"})
	wantDataError(t, "names off, player=", v, err, 403, "doesn't show players' names")
	if body := asJSONf(t)(off.d.Game(2)); strings.Contains(body, "Alpha") || strings.Contains(body, "Bravo") {
		t.Errorf("names off, game 2: %s", body)
	}
}

// Paging: n and before, more and nextBefore over every page; a missing match is a 404.
func TestSiteDataGamesPaging(t *testing.T) {
	f := newSiteFix(t, true)
	var ids []int64
	before := int64(0)
	for range 5 {
		v, err := f.d.Games(site.GamesQuery{N: 1, Before: before})
		if err != nil {
			t.Fatal(err)
		}
		g := v.(siteGames)
		for _, m := range g.Matches {
			ids = append(ids, m.ID)
		}
		if !g.More {
			if g.NextBefore != 0 {
				t.Errorf("last page with nextBefore %d", g.NextBefore)
			}
			break
		}
		before = g.NextBefore
	}
	if len(ids) != 3 || ids[0] != 3 || ids[1] != 2 || ids[2] != 1 {
		t.Errorf("pages gave %v, want [3 2 1]", ids)
	}
	v, err := f.d.Game(99)
	wantDataError(t, "game 99", v, err, 404, "no such match")
}

// The leaderboard: the in-game ranking by rating per type (or by wins), its minimum of games, the rating only where
// players see it, q= by a part of the name with the whole ranking's ranks, n and more, bad types.
func TestSiteDataLeaderboard(t *testing.T) {
	f := newSiteFix(t, true)
	lb := func(q site.LeaderboardQuery) siteLeaderboard {
		t.Helper()
		v, err := f.d.Leaderboard(q)
		if err != nil {
			t.Fatal(err)
		}
		noPrivate(t, "leaderboard", asJSON(t, v, nil), f)
		return v.(siteLeaderboard)
	}
	// by rating, standard: Delta 1800 (4 rated), Bravo 1710 (3 rated), Alpha 1620 (12 rated); minimum 3 rated games;
	// a rating shows from 10 rated games (the server's LeaderboardMinGames rule): Alpha's only
	got := asJSON(t, lb(site.LeaderboardQuery{N: 50}), nil)
	want := `{"version":1,"serverTime":` + strconv.FormatInt(historyNow.Unix(), 10) + `,"ranking":"rating",` +
		`"type":"standard","types":["standard","draft","custom"],"minGames":3,"activeGames":0,"activeDays":0,"rows":[` +
		`{"rank":1,"name":"Delta","games":4,"wins":4,"losses":0,"shaper":"Fenmore"},` +
		`{"rank":2,"name":"Bravo","games":3,"wins":3,"losses":0,"shaper":"Fenmore"},` +
		`{"rank":3,"name":"Alpha","games":12,"wins":7,"losses":5,"shaper":"Ember","rating":1620}],"more":false}`
	if got != want {
		t.Errorf("standard:\n got %s\nwant %s", got, want)
	}
	if l := lb(site.LeaderboardQuery{N: 50, Type: "draft"}); len(l.Rows) != 1 || l.Rows[0].Name != "Alpha" ||
		l.Rows[0].Rating == nil || *l.Rows[0].Rating != 1555 || l.Type != "draft" {
		t.Errorf("draft: %+v", l)
	}
	if l := lb(site.LeaderboardQuery{N: 50, Type: "custom"}); len(l.Rows) != 0 {
		t.Errorf("custom: %+v", l)
	}
	// n and more; q with the whole ranking's rank, any case
	if l := lb(site.LeaderboardQuery{N: 2}); len(l.Rows) != 2 || !l.More || l.Rows[1].Rank != 2 {
		t.Errorf("n=2: %+v", l)
	}
	if l := lb(site.LeaderboardQuery{N: 50, Q: "ALP"}); len(l.Rows) != 1 || l.Rows[0].Rank != 3 || l.Q != "ALP" || l.More {
		t.Errorf("q=ALP: %+v", l)
	}
	if l := lb(site.LeaderboardQuery{N: 1, Q: "a"}); len(l.Rows) != 1 || l.Rows[0].Name != "Delta" || !l.More {
		t.Errorf("q=a n=1: %+v", l) // Delta, Bravo, Alpha all have an a
	}
	if l := lb(site.LeaderboardQuery{N: 50, Q: "zzz"}); len(l.Rows) != 0 || l.More {
		t.Errorf("q=zzz: %+v", l)
	}
	v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "ranked"})
	wantDataError(t, "bad type", v, err, 400, "type must be standard, draft, custom")

	// --show-rating off: no rating anywhere
	f.d.shown = (&blaze.Server{ShowRating: false, LeaderboardMinGames: 10}).ShownLeaderRating
	if body := asJSON(t, lb(site.LeaderboardQuery{N: 50}), nil); strings.Contains(body, "rating\":1") {
		t.Errorf("show-rating off: %s", body)
	}
	// by wins (--rating-leaderboard off), at least 10 games: Alpha 7 of 12, Bravo 3 of 10; Delta has 4 games
	f.d.byRating, f.d.minGames = false, 10
	got = asJSON(t, lb(site.LeaderboardQuery{N: 50}), nil)
	want = `{"version":1,"serverTime":` + strconv.FormatInt(historyNow.Unix(), 10) + `,"ranking":"wins","type":"",` +
		`"types":[],"minGames":10,"activeGames":0,"activeDays":0,"rows":[` +
		`{"rank":1,"name":"Alpha","games":12,"wins":7,"losses":5,"shaper":"Ember"},` +
		`{"rank":2,"name":"Bravo","games":10,"wins":3,"losses":7,"shaper":"Fenmore"}],"more":false}`
	if got != want {
		t.Errorf("by wins:\n got %s\nwant %s", got, want)
	}
	if _, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "standard"}); err != nil {
		t.Errorf("by wins, type=standard: %v", err)
	}
	v, err = f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "draft"})
	wantDataError(t, "by wins, draft", v, err, 400, "ranks by wins")
}

// The leaderboard with the activity rule (LBACTIVE): only the accounts the rule names are listed, in both rankings and
// every type, the ranks counted among them; the answer names the rule's numbers; a failing rule is an error.
func TestSiteDataLeaderboardActive(t *testing.T) {
	f := newSiteFix(t, true)
	var asked []string
	f.d.activeGames, f.d.activeDays = 3, 28
	f.d.active = func(excludeFrom string) (map[int64]bool, error) {
		asked = append(asked, excludeFrom)
		return map[int64]bool{f.ids[0]: true}, nil // Alpha only
	}
	got := asJSONf(t)(f.d.Leaderboard(site.LeaderboardQuery{N: 50}))
	want := `{"version":1,"serverTime":` + strconv.FormatInt(historyNow.Unix(), 10) + `,"ranking":"rating",` +
		`"type":"standard","types":["standard","draft","custom"],"minGames":3,"activeGames":3,"activeDays":28,"rows":[` +
		`{"rank":1,"name":"Alpha","games":12,"wins":7,"losses":5,"shaper":"Ember","rating":1620}],"more":false}`
	if got != want {
		t.Errorf("standard:\n got %s\nwant %s", got, want)
	}
	if v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "draft"}); err != nil ||
		len(v.(siteLeaderboard).Rows) != 1 || v.(siteLeaderboard).Rows[0].Name != "Alpha" {
		t.Errorf("draft: %+v %v", v, err)
	}
	f.d.active = func(string) (map[int64]bool, error) { return map[int64]bool{f.ids[1]: true}, nil } // Bravo only
	f.d.byRating, f.d.minGames = false, 10
	if v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50}); err != nil || len(v.(siteLeaderboard).Rows) != 1 ||
		v.(siteLeaderboard).Rows[0].Name != "Bravo" || v.(siteLeaderboard).Rows[0].Rank != 1 {
		t.Errorf("by wins: %+v %v", v, err)
	}
	if len(asked) != 2 || asked[0] != "" || asked[1] != "" {
		t.Errorf("the rule was asked for %q, want now twice", asked)
	}
	f.d.active = func(string) (map[int64]bool, error) { return nil, errors.New("disk full") }
	if _, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50}); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("a failing rule: %v", err)
	}
}

// newSiteData takes the activity rule's numbers and its accounts from the Blaze server: off (0 games) names none.
func TestNewSiteDataActive(t *testing.T) {
	bz := &blaze.Server{LeaderboardActiveGames: 3, LeaderboardActiveDays: 28}
	if d := newSiteData(bz, nil, nil); d.activeGames != 3 || d.activeDays != 28 || d.active == nil {
		t.Errorf("on: %d %d %v", d.activeGames, d.activeDays, d.active == nil)
	}
	bz.LeaderboardActiveGames = 0
	if d := newSiteData(bz, nil, nil); d.activeGames != 0 || d.activeDays != 0 {
		t.Errorf("off: %d %d", d.activeGames, d.activeDays)
	}
	if only, err := bz.LeaderboardActive(""); only != nil || err != nil { // off and no store: everyone
		t.Errorf("off: %v %v", only, err)
	}
}

// Without a store: games, games/{id} and the leaderboard answer 503.
func TestSiteDataNoStore(t *testing.T) {
	d := &siteData{now: time.Now}
	for what, call := range map[string]func() (any, error){
		"games":       func() (any, error) { return d.Games(site.GamesQuery{N: 1}) },
		"game":        func() (any, error) { return d.Game(1) },
		"leaderboard": func() (any, error) { return d.Leaderboard(site.LeaderboardQuery{N: 1}) },
	} {
		v, err := call()
		wantDataError(t, what, v, err, 503, "keeps no match history")
	}
}

// Through the website: the data reach /api/site/ from dgserver's side (the wiring of websiteConfig.public).
func TestSiteDataThroughSite(t *testing.T) {
	f := newSiteFix(t, true)
	s, err := site.New(site.Config{Store: f.st, Public: f.d, Version: "v0.26"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ path, want string }{
		{"/api/site/games?n=1", `"nextBefore":3`},
		{"/api/site/games/2", `"itemInfo":{`},
		{"/api/site/leaderboard?q=br", `"name":"Bravo"`},
		{"/api/site/home", `"release":"v0.26"`},
	} {
		code, body := serveSite(s, c.path)
		if code != 200 || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s", c.path, code, body)
		}
		noPrivate(t, c.path, body, f)
	}
}

func serveSite(s *site.Site, path string) (int, string) {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w.Code, w.Body.String()
}
