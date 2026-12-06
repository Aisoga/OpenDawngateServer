package dgserver

import (
	"bytes"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// ECON9: the asking player's own seat carries its earnings ("earned"), with the economy on and only to a request from
// where that player is logged in (loggedInAt); nobody else's seat ever does, and me= alone shows nothing.
func TestHistoryEarned(t *testing.T) {
	s := store.New()
	var users, personas []int64
	for _, name := range []string{"Alpha", "Bravo"} {
		a, _, err := s.Login(strings.ToLower(name)+"@example.com", historyNow.Add(-48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.Update(a.UserID, func(a *store.Account) { a.Personas[0].Name = name }); err != nil {
			t.Fatal(err)
		}
		users, personas = append(users, a.UserID), append(personas, a.Personas[0].ID)
	}
	ember := content.AssetID("ember.Noun")
	at := historyNow.Add(-time.Hour)
	seats := func(alpha, bravo *store.SeatEarned) []store.MatchSeat {
		return []store.MatchSeat{
			{Seat: 0, PersonaID: personas[0], UserID: users[0], Team: 1, Noun: ember, Won: true, Earned: alpha},
			{Seat: 5, PersonaID: personas[1], UserID: users[1], Team: 2, Noun: ember, Earned: bravo},
			{Seat: 6, Team: 2, Bot: true}}
	}
	insert := func(m store.Match) int64 {
		id, err := s.InsertMatch(m)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	// 1: a practice game paid at its end; 2: a matchmade game whose rewards are held (its seats filled later); 3: a
	// game from before the economy (nothing recorded); 4: a game that paid nothing
	paid := insert(store.Match{GameID: 1, Kind: "practice", Mode: "practice", Level: "SM_Map_v5", Winner: 1,
		Started: at, Ended: at.Add(25 * time.Minute), DurationMs: 1500000,
		Seats: seats(&store.SeatEarned{Destiny: 12, Waypoints: 87}, &store.SeatEarned{Destiny: 9, Waypoints: 62})})
	held := insert(store.Match{GameID: 2, Kind: "pvp", Mode: "pvp", Level: "SM_Map_v5", Winner: 1,
		Started: at, Ended: at.Add(30 * time.Minute), DurationMs: 1800000, Seats: seats(nil, nil)})
	old := insert(store.Match{GameID: 3, Kind: "practice", Mode: "practice", Level: "SM_Map_v5", Winner: 2,
		Started: at, Ended: at.Add(20 * time.Minute), DurationMs: 1200000, Seats: seats(nil, nil)})
	none := insert(store.Match{GameID: 4, Kind: "practice", Mode: "practice", Level: "SM_Map_v5", Winner: 2,
		Started: at, Ended: at.Add(9 * time.Minute), DurationMs: 540000,
		Seats: seats(&store.SeatEarned{}, &store.SeatEarned{})})

	alphaAt := &net.TCPAddr{IP: net.ParseIP("203.0.113.5"), Port: 50000}
	bravoAt := &net.TCPAddr{IP: net.ParseIP("198.51.100.7"), Port: 50000}
	elsewhere := &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 50000}
	var log bytes.Buffer
	h := newHistory(s, historyContent(t), true, func() time.Time { return historyNow },
		func(who, f string, a ...any) { log.WriteString(who + ": " + f + "\n") })
	h.economy = true
	h.loggedInAt = func(user int64, from net.Addr) bool {
		a, _ := from.(*net.TCPAddr)
		return a != nil && (user == users[0] && a.IP.Equal(alphaAt.IP) || user == users[1] && a.IP.Equal(bravoAt.IP))
	}
	type earnedSeat struct {
		Seat   int            `json:"seat"`
		Earned *historyEarned `json:"earned"`
	}
	type answer struct {
		Earnings bool `json:"earnings"`
		Match    struct {
			Seats []earnedSeat `json:"seats"`
		} `json:"match"`
		Matches []struct {
			ID    int64        `json:"id"`
			Seats []earnedSeat `json:"seats"`
		} `json:"matches"`
	}
	get := func(kind, query string, from net.Addr) (answer, string) {
		t.Helper()
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		code, b := h.Serve(kind, q, from)
		if code != 200 {
			t.Fatalf("%s %s: %d %s", kind, query, code, b)
		}
		var a answer
		if err := json.Unmarshal(b, &a); err != nil {
			t.Fatal(err)
		}
		return a, string(b)
	}
	// earned is the match's seats' earnings in game.json as text ("0:87/12 5:- 6:-").
	earned := func(seats []earnedSeat) string {
		var out []string
		for _, s := range seats {
			e := "-"
			if s.Earned != nil {
				e = itoa(s.Earned.Waypoints) + "/" + itoa(s.Earned.Destiny)
			}
			out = append(out, strconv.Itoa(s.Seat)+":"+e)
		}
		return strings.Join(out, " ")
	}
	game := func(id int64, me string, from net.Addr) (bool, string, string) {
		t.Helper()
		a, raw := get("game", "id="+strconv.FormatInt(id, 10)+"&me="+me, from)
		return a.Earnings, earned(a.Match.Seats), raw
	}

	for _, c := range []struct {
		name     string
		id       int64
		me       string
		from     net.Addr
		earnings bool
		seats    string
	}{
		{"the own seat, from where the player is logged in", paid, "Alpha", alphaAt, true, "0:87/12 5:- 6:-"},
		{"the other player's own seat, from theirs", paid, "bravo", bravoAt, true, "0:- 5:62/9 6:-"},
		{"another's seat: me= names a player not logged in there", paid, "Bravo", alphaAt, false, "0:- 5:- 6:-"},
		{"me= alone, from elsewhere (a browser on another machine)", paid, "Alpha", elsewhere, false, "0:- 5:- 6:-"},
		{"no me=", paid, "", alphaAt, false, "0:- 5:- 6:-"},
		{"no address", paid, "Alpha", nil, false, "0:- 5:- 6:-"},
		{"a held game, not filled yet: none, but the page may wait for it", held, "Alpha", alphaAt, true, "0:- 5:- 6:-"},
		{"a game from before the economy", old, "Alpha", alphaAt, true, "0:- 5:- 6:-"},
		{"a game that paid nothing: recorded as 0 (the page shows no line)", none, "Alpha", alphaAt, true, "0:0/0 5:- 6:-"},
	} {
		earnings, seats, raw := game(c.id, c.me, c.from)
		if earnings != c.earnings || seats != c.seats {
			t.Errorf("%s: earnings %v, seats %s; want %v, %s", c.name, earnings, seats, c.earnings, c.seats)
		}
		if !c.earnings && (strings.Contains(raw, `"earned"`) || strings.Contains(raw, `"earnings"`)) {
			t.Errorf("%s: the JSON names earnings: %s", c.name, raw)
		}
	}

	// the held game's seats are filled at the karma grant (SetSeatEarned): the next read shows the own one
	if err := s.SetSeatEarned(held, users[0], store.SeatEarned{Destiny: 15, Waypoints: 112}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSeatEarned(held, users[1], store.SeatEarned{Destiny: 10, Waypoints: 75}); err != nil {
		t.Fatal(err)
	}
	if earnings, seats, _ := game(held, "Alpha", alphaAt); !earnings || seats != "0:112/15 5:- 6:-" {
		t.Errorf("the held game filled: earnings %v, seats %s", earnings, seats)
	}

	// games.json: the same rule on every listed match (everyone's list and a player's own)
	for _, query := range []string{"player=all&me=Alpha", "player=Alpha&me=Alpha"} {
		a, _ := get("games", query, alphaAt)
		got := map[int64]string{}
		for _, m := range a.Matches {
			got[m.ID] = earned(m.Seats)
		}
		if !a.Earnings || got[paid] != "0:87/12 5:- 6:-" || got[held] != "0:112/15 5:- 6:-" || got[old] != "0:- 5:- 6:-" ||
			got[none] != "0:0/0 5:- 6:-" {
			t.Errorf("games.json %s: earnings %v, %v", query, a.Earnings, got)
		}
	}
	if _, raw := get("games", "player=Alpha&me=Alpha", elsewhere); strings.Contains(raw, `"earned"`) ||
		strings.Contains(raw, `"earnings"`) {
		t.Errorf("games.json from elsewhere names earnings: %s", raw)
	}

	// the economy off: nothing, also for the logged-in player and recorded earnings
	h.economy = false
	if earnings, seats, raw := game(paid, "Alpha", alphaAt); earnings || seats != "0:- 5:- 6:-" || strings.Contains(raw, `"earn`) {
		t.Errorf("economy off: earnings %v, seats %s", earnings, seats)
	}
	if a, raw := get("games", "player=all&me=Alpha", alphaAt); a.Earnings || strings.Contains(raw, `"earn`) {
		t.Errorf("economy off: games.json %s", raw)
	}
	// without the session check (no Blaze server) nobody sees earnings
	h.economy, h.loggedInAt = true, nil
	if earnings, seats, _ := game(paid, "Alpha", alphaAt); earnings || seats != "0:- 5:- 6:-" {
		t.Errorf("no session check: earnings %v, seats %s", earnings, seats)
	}
	if log.Len() != 0 {
		t.Errorf("log: %s", log.String())
	}
}
