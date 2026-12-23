package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// fullMatch is a finished match of humans humans (alternating teams, me first) and bots bots.
func fullMatch(me Account, humans, bots int, change func(m *Match)) Match {
	m := Match{GameID: 1, Kind: "custom", Mode: "custom", Level: "SM_Map_v5", Winner: 1, Reason: "guardian",
		Started: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC), Ended: time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC),
		DurationMs: 1800000}
	for i := range humans + bots {
		st := MatchSeat{Seat: i, Team: 1 + i%2, Bot: i >= humans}
		if !st.Bot {
			st.PersonaID, st.UserID = 2100000000+int64(i), 1100000000+int64(i)
		}
		m.Seats = append(m.Seats, st)
	}
	m.Seats[0].PersonaID, m.Seats[0].UserID = me.Personas[0].ID, me.UserID
	if change != nil {
		change(&m)
	}
	return m
}

// An account's full matches (M47, R2): ten humans, five a side, no bot, its own seat not left; custom, queued and
// modded games all count. A left match, one with a bot, nine humans and a 6 v 4 don't; somebody else leaving changes
// nothing. The fifth full match reaches the limit of 5. The test aid counts smaller matches and bots.
func TestFullMatches(t *testing.T) {
	s := New()
	a, _ := login(t, s, "ash@x", time.Unix(0, 0))
	b, _ := login(t, s, "birch@x", time.Unix(0, 0))
	want := func(what string, n int) {
		t.Helper()
		if got, err := s.FullMatches(a.UserID, 5, FullMatchRule{}); err != nil || got != n {
			t.Errorf("after %s: %d full matches (%v), want %d", what, got, err, n)
		}
	}
	want("nothing", 0)
	for _, c := range []struct {
		what         string
		humans, bots int
		change       func(m *Match)
		n            int
	}{
		{"a custom 5v5", 10, 0, nil, 1},
		{"a match left early", 10, 0, func(m *Match) { m.Seats[0].Left = true }, 1},
		{"a match with a bot", 9, 1, nil, 1},
		{"nine humans", 9, 0, nil, 1},
		{"six against four", 10, 0, func(m *Match) { m.Seats[1].Team = 1 }, 1},
		{"a modded match", 10, 0, func(m *Match) { m.Mod = ModRecord{ID: "tm_ranks", Title: "Test Ranks"}.Record() }, 2},
		{"a queued match", 10, 0, func(m *Match) { m.Kind, m.Mode = "pvp", "pvp" }, 3},
		{"a match somebody else left", 10, 0, func(m *Match) { m.Seats[3].Left = true }, 4},
		{"the fifth", 10, 0, nil, 5},
		{"a sixth (the count stops at the limit)", 10, 0, nil, 5},
	} {
		if _, err := s.InsertMatch(fullMatch(a, c.humans, c.bots, c.change)); err != nil {
			t.Fatal(err)
		}
		want(c.what, c.n)
	}
	if got, err := s.FullMatches(b.UserID, 5, FullMatchRule{}); err != nil || got != 0 {
		t.Errorf("another account: %d %v", got, err)
	}
	if got, err := s.FullMatches(a.UserID, 0, FullMatchRule{}); err != nil || got != 0 {
		t.Errorf("limit 0: %d %v", got, err)
	}
	// the test aid: at least two humans, bots or not
	if _, err := s.InsertMatch(fullMatch(b, 2, 8, nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertMatch(fullMatch(b, 1, 9, nil)); err != nil {
		t.Fatal(err)
	}
	if got, err := s.FullMatches(b.UserID, 5, FullMatchRule{TestHumans: 2}); err != nil || got != 1 {
		t.Errorf("--test-full-match 2: %d %v, want 1", got, err)
	}
	for _, c := range []struct {
		humans, bots, test int
		full               bool
	}{{10, 0, 0, true}, {9, 1, 0, false}, {2, 0, 2, true}, {2, 8, 2, true}, {1, 9, 2, false}, {10, 0, 2, true}} {
		if got := (FullMatchRule{TestHumans: c.test}).Full(fullMatch(a, c.humans, c.bots, nil).Seats); got != c.full {
			t.Errorf("%+v: full %v", c, got)
		}
	}
}

// The record's JSON; nobody is "".
func TestNewPlayersRecord(t *testing.T) {
	if got := (NewPlayers{}).Record(); got != "" {
		t.Errorf("none: %q", got)
	}
	r := NewPlayers{New: []int64{1}, Hidden: []int64{2}, Agreed: []int64{3, 4}, Unanswered: []int64{6}, Unasked: []int64{5}}
	rec := r.Record()
	if rec != `{"new":[1],"hidden":[2],"agreed":[3,4],"unanswered":[6],"unasked":[5]}` {
		t.Errorf("record %q", rec)
	}
	if back, err := ParseNewPlayers(rec); err != nil || !reflect.DeepEqual(back, r) {
		t.Errorf("read back %+v %v", back, err)
	}
	if back, err := ParseNewPlayers(""); err != nil || !reflect.DeepEqual(back, NewPlayers{}) {
		t.Errorf("empty: %+v %v", back, err)
	}
}

// A database of schema 17 (the last release's) or 18 (M46's) migrates to 20, and both steps are additive: its match stays, without
// a record of new players, and a new match's record reads back from Match and from no list (19); its banned account
// stays banned without an end, also after its strikes come and go (20).
func TestMigrateNewPlayers(t *testing.T) {
	for _, from := range []int{17, 18} {
		t.Run(fmt.Sprint("from ", from), func(t *testing.T) { testMigrateNewPlayers(t, from) })
	}
}

func testMigrateNewPlayers(t *testing.T, from int) {
	path := filepath.Join(t.TempDir(), FileName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied TEXT NOT NULL, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:from] {
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO schema_version VALUES (?, '', ?)`, m.version, m.note); err != nil {
			t.Fatal(err)
		}
	}
	tx, _ := db.Begin()
	insertOldAccount(t, tx)
	if _, err := tx.Exec(`UPDATE accounts SET password = 'made-up-hash', status = 2, pc = 120`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO matches (id, game_id, kind, mode, level, winner, reason, started, ended,
		duration_ms, rules, unrated, map_rules, mod) VALUES (1, 7, 'custom', 'custom', 'SM_Map_v5', 1, 'guardian',
		'2026-12-20T10:00:00Z', '2026-12-20T10:20:00Z', 1200000, '', 0, '', '{"id":"tm_ranks","title":"Test Ranks"}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO match_seats (match_id, seat, team, persona_id, user_id, kills) VALUES (1, 0, 1, ?, ?, 4)`,
		FirstPersonaID, FirstUserID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s := openT(t, path)
	if want := fmt.Sprintf("1 accounts, schema %d -> %d", from, SchemaVersion()); s.Info() != want || SchemaVersion() < 20 {
		t.Errorf("info %q, want %q", s.Info(), want)
	}
	m, found, err := s.Match(1)
	if err != nil || !found || m.NewPlayers != "" || m.Mod == "" || len(m.Seats) != 1 || m.Seats[0].Kills != 4 {
		t.Fatalf("the old match: %+v %v %v", m, found, err)
	}
	rec := NewPlayers{New: []int64{FirstPersonaID}}.Record()
	id, err := s.InsertMatch(Match{GameID: 8, Kind: "custom", Mode: "custom", Started: m.Started, Ended: m.Ended,
		NewPlayers: rec, Seats: m.Seats})
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.Match(id); err != nil || got.NewPlayers != rec {
		t.Errorf("Match: %q %v", got.NewPlayers, err)
	}
	if ms, err := s.RecentMatches(0, 10); err != nil || len(ms) != 2 || ms[0].NewPlayers != "" {
		t.Errorf("a list has the record: %+v %v", ms, err)
	}

	if a, ok := s.Account(FirstUserID); !ok || a.PC != 120 {
		t.Errorf("the old account: %+v %v", a, ok)
	}
	x := &strikes{t: t, s: s, id: FirstUserID}
	x.want("the old ban", 0, StatusBanned, 0, false)
	x.withdraw(x.give(2, false, 100*time.Hour))
	x.want("the old ban after a strike and its withdrawal", 0, StatusBanned, 0, false)
}
