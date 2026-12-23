package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// MOD4: a match's mod as the column's JSON; none is "".
func TestModRecord(t *testing.T) {
	if got := (ModRecord{}).Record(); got != "" {
		t.Errorf("none: %q", got)
	}
	r := ModRecord{ID: "tm_ranks", Title: "Test Ranks", Version: "ab12"}
	rec := r.Record()
	if rec != `{"id":"tm_ranks","title":"Test Ranks","version":"ab12"}` {
		t.Errorf("record %q", rec)
	}
	if back, err := ParseModRecord(rec); err != nil || back != r {
		t.Errorf("read back %+v %v", back, err)
	}
	if back, err := ParseModRecord(""); err != nil || back != (ModRecord{}) {
		t.Errorf("empty: %+v %v", back, err)
	}
}

// MOD4 (A4): a database of schema 16 with rows migrates to 17: its matches get an empty mod (none), a new match's mod
// reads back from every read path (Match, MatchesAfter, MatchesOf, RecentMatches, MatchesEnded); a fresh database
// has the column.
func TestMigrateFromVersion16(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied TEXT NOT NULL, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:16] {
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO schema_version VALUES (?, '', ?)`, m.version, m.note); err != nil {
			t.Fatal(err)
		}
	}
	tx, _ := db.Begin()
	insertOldAccount(t, tx)
	if _, err := tx.Exec(`INSERT INTO matches (id, game_id, kind, mode, level, winner, reason, started, ended,
		duration_ms, rules, unrated, map_rules) VALUES (1, 7, 'custom', 'custom', 'SM_Map_v5', 1, 'guardian',
		'2026-12-17T10:00:00Z', '2026-12-17T10:20:00Z', 1200000, '', 0, '{"tuned":true}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO match_seats (match_id, seat, team, persona_id, user_id) VALUES (1, 0, 1, ?, ?)`,
		FirstPersonaID, FirstUserID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s := openT(t, path)
	if want := fmt.Sprintf("1 accounts, schema 16 -> %d", SchemaVersion()); s.Info() != want || SchemaVersion() < 17 {
		t.Errorf("info %q, want %q (schema %d)", s.Info(), want, SchemaVersion())
	}
	m, found, err := s.Match(1)
	if err != nil || !found || m.Mod != "" || m.MapRules != `{"tuned":true}` {
		t.Fatalf("the old match: %+v %v %v", m, found, err)
	}
	rec := ModRecord{ID: "tm_ranks", Title: "Test Ranks", Version: "ab12"}.Record()
	id, err := s.InsertMatch(Match{GameID: 8, Kind: "custom", Mode: "custom", Level: "SM_Map_v5", Winner: 2,
		Reason: "guardian", Started: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		Ended: time.Date(2026, 12, 18, 9, 20, 0, 0, time.UTC), Mod: rec, Seats: m.Seats})
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := s.Match(id); err != nil || got.Mod != rec {
		t.Errorf("Match: %+v %v", got, err)
	}
	if ms, err := s.MatchesAfter(0, 10); err != nil || len(ms) != 2 || ms[0].Mod != "" || ms[1].Mod != rec {
		t.Errorf("MatchesAfter: %+v %v", ms, err)
	}
	if ms, err := s.MatchesOf(FirstPersonaID, 0, 10); err != nil || len(ms) != 2 || ms[0].Mod != rec {
		t.Errorf("MatchesOf: %+v %v", ms, err)
	}
	if ms, err := s.RecentMatches(0, 10); err != nil || len(ms) != 2 || ms[0].Mod != rec || ms[1].Mod != "" {
		t.Errorf("RecentMatches: %+v %v", ms, err)
	}
	if ms, err := s.MatchesEnded("2026-12-18", "2026-12-19"); err != nil || len(ms) != 1 || ms[0].Mod != rec {
		t.Errorf("MatchesEnded: %+v %v", ms, err)
	}
	s.Close()

	fresh := openT(t, filepath.Join(t.TempDir(), FileName))
	if fresh.Info() != fmt.Sprintf("new database (schema %d)", SchemaVersion()) {
		t.Errorf("a fresh database: %q", fresh.Info())
	}
	var n int
	if err := fresh.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('matches') WHERE name = 'mod'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the fresh database's mod column: %d %v", n, err)
	}
}
