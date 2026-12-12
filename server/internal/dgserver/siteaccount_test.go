package dgserver

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
)

// SITEACCOUNT: a player who hid the name is "Hidden player" in every public answer (games, games/{id}, the
// leaderboard), never found by player= (answered as an unknown name) or q=, and keeps the row and the rank; the names
// setting still wins (off = "" for everyone).
func TestSiteDataHiddenNames(t *testing.T) {
	f := newSiteFix(t, true)
	if err := f.st.SetPublicName(f.ids[1], false); err != nil { // Bravo
		t.Fatal(err)
	}
	body := asJSONf(t)(f.d.Games(site.GamesQuery{N: 20}))
	if strings.Contains(body, "Bravo") || !strings.Contains(body, `"name":"`+site.HiddenName+`"`) ||
		!strings.Contains(body, `"name":"Alpha"`) {
		t.Errorf("games: %s", body)
	}
	noPrivate(t, "games", body, f)
	for _, id := range []int64{1, 2, 3} {
		if body := asJSONf(t)(f.d.Game(id)); strings.Contains(body, "Bravo") {
			t.Errorf("game %d names Bravo", id)
		}
	}
	if body := asJSONf(t)(f.d.Game(3)); !strings.Contains(body, site.HiddenName) {
		t.Errorf("game 3 (Bravo's): %s", body)
	}
	for _, name := range []string{"Bravo", "bravo", site.HiddenName} {
		v, err := f.d.Games(site.GamesQuery{N: 20, Player: name})
		wantDataError(t, "player="+name, v, err, 404, "no player of that name")
	}
	// the leaderboard: the row and its rank stay, the name doesn't; q finds neither the name nor the placeholder
	v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50})
	if err != nil {
		t.Fatal(err)
	}
	lb := v.(siteLeaderboard)
	if len(lb.Rows) != 3 || lb.Rows[1].Rank != 2 || lb.Rows[1].Name != site.HiddenName || lb.Rows[1].Games != 3 {
		t.Errorf("leaderboard: %+v", lb.Rows)
	}
	for q, want := range map[string]int{"br": 0, "BRAVO": 0, "hidden": 0, "player": 0, "a": 2} {
		v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50, Q: q})
		if err != nil {
			t.Fatal(err)
		}
		rows := v.(siteLeaderboard).Rows
		if len(rows) != want {
			t.Errorf("q=%s: %+v", q, rows)
		}
		for _, r := range rows {
			if r.Name == site.HiddenName {
				t.Errorf("q=%s found the hidden player", q)
			}
		}
	}
	// shown again: everything as before
	f.st.SetPublicName(f.ids[1], true)
	if body := asJSONf(t)(f.d.Games(site.GamesQuery{N: 20, Player: "bravo"})); !strings.Contains(body, `"name":"Bravo"`) {
		t.Errorf("shown again: %s", body)
	}
	// names off: "" for every human, hidden or not
	off := newSiteFix(t, false)
	off.st.SetPublicName(off.ids[1], false)
	if body := asJSONf(t)(off.d.Games(site.GamesQuery{N: 20})); strings.Contains(body, site.HiddenName) ||
		strings.Contains(body, "Bravo") {
		t.Errorf("names off: %s", body)
	}
}

// me's part: the ratings per type with the in-game rule for a shown rating, the last games with the player's own name
// in its seats (also hidden, also with the names off), the others by the public rule.
func TestSitePlayer(t *testing.T) {
	for _, names := range []bool{true, false} {
		f := newSiteFix(t, names)
		f.st.SetPublicName(f.ids[1], false) // Bravo hidden
		f.st.SetPublicName(f.ids[0], false) // Alpha hidden too: its own page still names it
		alpha, _ := f.st.Account(f.ids[0])
		info, err := f.d.Player(alpha)
		if err != nil {
			t.Fatal(err)
		}
		body := asJSON(t, info, nil)
		// Alpha: standard 1620 from 12 rated games (shown from 10), draft 1555 from 10, no custom game
		want := `"ratings":[{"type":"standard","games":12,"wins":7,"rating":1620},` +
			`{"type":"draft","games":10,"wins":6,"rating":1555},{"type":"custom","games":0,"wins":0}]`
		if !strings.Contains(body, want) {
			t.Errorf("names %v: ratings %s", names, body)
		}
		games := info.Games.([]siteMatch)
		if len(games) == 0 {
			t.Fatalf("names %v: no games", names)
		}
		own := 0
		for _, m := range games {
			for _, s := range m.Seats {
				switch {
				case s.Name == "Alpha":
					own++
				case s.Name == "Bravo":
					t.Errorf("names %v: Bravo named in match %d", names, m.ID)
				case !names && s.Name != "" && s.Name != historyBot:
					t.Errorf("names off: %q in match %d", s.Name, m.ID)
				}
			}
		}
		if own != len(games) {
			t.Errorf("names %v: Alpha's own seat named in %d of %d games", names, own, len(games))
		}
		// Bravo: 3 rated games, below the shown minimum: no rating
		bravo, _ := f.st.Account(f.ids[1])
		info, _ = f.d.Player(bravo)
		if body := asJSON(t, info, nil); !strings.Contains(body, `{"type":"standard","games":3,"wins":3}`) {
			t.Errorf("Bravo's ratings: %s", body)
		}
	}
	// without a history: ratings, no games
	d := &siteData{shown: func(store.LeaderRow) (int64, bool) { return 0, false }}
	info, err := d.Player(store.Account{})
	if err != nil || asJSON(t, info, nil) != `{"ratings":[{"type":"standard","games":0,"wins":0},`+
		`{"type":"draft","games":0,"wins":0},{"type":"custom","games":0,"wins":0}],"games":[]}` {
		t.Errorf("no history: %s %v", asJSON(t, info, nil), err)
	}
}

// Through the website: a player logs in with JSON, hides the name, and the next public answers (within their cache
// time) hide it; me shows the own games with the own name.
func TestSiteAccountThroughSite(t *testing.T) {
	f := newSiteFix(t, true)
	h, err := accounts.Hash("dawngate1")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.st.SetPassword(f.ids[1], h); err != nil {
		t.Fatal(err)
	}
	cred, _, _ := f.st.CredentialsByID(f.ids[1])
	s, err := site.New(site.Config{Store: f.st, Public: f.d, Version: "v0.26"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewTLSServer(s)
	defer srv.Close()
	c := srv.Client()
	jar, _ := cookiejar.New(nil)
	c.Jar = jar
	do := func(method, path, body string) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != "" {
			rd = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rd)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("Origin", srv.URL)
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if code, body := do("GET", "/api/site/leaderboard", ""); code != 200 || !strings.Contains(body, `"name":"Bravo"`) {
		t.Fatalf("before: %d %s", code, body)
	}
	if code, body := do("POST", "/api/site/account/login", `{"name": "`+cred.Name+`", "password": "dawngate1"}`); code != 200 {
		t.Fatalf("login: %d %s", code, body)
	}
	if code, body := do("POST", "/api/site/account/privacy", `{"publicName": false}`); code != 200 {
		t.Fatalf("privacy: %d %s", code, body)
	}
	for _, path := range []string{"/api/site/leaderboard", "/api/site/games", "/api/site/games/3"} {
		code, body := do("GET", path, "")
		if code != 200 || strings.Contains(body, "Bravo") || !strings.Contains(body, site.HiddenName) {
			t.Errorf("%s after hiding: %d %s", path, code, body)
		}
		noPrivate(t, path, body, f)
	}
	if code, body := do("GET", "/api/site/games?player=Bravo", ""); code != 404 {
		t.Errorf("player=Bravo: %d %s", code, body)
	}
	code, body := do("GET", "/api/site/account/me", "")
	var me map[string]any
	json.Unmarshal([]byte(body), &me)
	if code != 200 || me["displayName"] != "Bravo" || me["publicName"] != false || !strings.Contains(body, `"name":"Bravo"`) ||
		strings.Contains(body, site.HiddenName) {
		t.Errorf("me: %d %s", code, body)
	}
}
