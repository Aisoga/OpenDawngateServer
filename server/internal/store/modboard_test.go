package store

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// MODRATE: a mod's board is "mod:<id>" with modc's id rule; IsRatingBoard takes the three types and such a board only.
func TestModBoardNames(t *testing.T) {
	if b := ModBoard("tm_ranks"); b != "mod:tm_ranks" {
		t.Errorf("ModBoard %q", b)
	}
	for board, ok := range map[string]bool{"mod:tm_ranks": true, "mod:ab": true, "mod:a": false, "mod:": false,
		"mod:TM": false, "mod:tm ranks": false, "mod:" + "abcdefghijklmnopqrstuvwxy": false, "tm_ranks": false,
		"standard": false, "": false} {
		if IsModBoard(board) != ok {
			t.Errorf("IsModBoard(%q) = %v", board, !ok)
		}
		if IsRatingBoard(board) != (ok || board == ModeStandard) {
			t.Errorf("IsRatingBoard(%q)", board)
		}
	}
	for _, m := range RatingModes {
		if !IsRatingBoard(m) || IsModBoard(m) {
			t.Errorf("%s", m)
		}
	}
}

// MODRATE R2 (A2): a schema-17 database with rows needs no migration for a mod's board (SchemaVersion stays 17; the
// open's line names no migration), and a mod's board round-trips through the MMR1 tables (rating and days) beside the
// standard and draft ratings, read back after the database is opened again; RatedModBoards lists the board,
// RatingLeaderboard ranks it as the other types and refuses a malformed board; ResetModBoard clears only that board
// with its mark.
func TestModBoardStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	today := now.Format("2006-01-02")
	var ids []int64
	for i, v := range []float64{1710, 1620, 1580} {
		a, _ := login(t, s, fmt.Sprintf("m%d@example.com", i+1), now)
		ids = append(ids, a.UserID)
		if _, err := s.Update(a.UserID, func(a *Account) {
			a.History.Rating = Rating{Value: 1500 + float64(i), RD: 100, Vol: 0.06, Games: 10, Wins: 5}
			a.History.SetRatingIn(ModeDraft, Rating{Value: 1400, RD: 100, Vol: 0.06, Games: 10, Wins: 5})
			a.History.SetRatingIn(ModBoard("tm_ranks"), Rating{Value: v, RD: 90, Vol: 0.06, Games: 12, Wins: 7})
			a.History.Days = []HistoryDay{{Day: today, ModeRated: map[string]ModeDay{
				ModBoard("tm_ranks"): {Rated: GamesWon{Games: 2, Wins: 1}, RatingBefore: v - 10}}}}
			if i == 2 { // a second mod's board for the last one only
				a.History.SetRatingIn(ModBoard("other_mod"), Rating{Value: 1550, RD: 90, Vol: 0.06, Games: 3, Wins: 1})
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	s.Close()

	s = openT(t, path)
	if want := fmt.Sprintf("3 accounts, schema %d", SchemaVersion()); s.Info() != want {
		t.Errorf("info %q, want %q (schema %d): a mod's board needs no migration", s.Info(), want, SchemaVersion())
	}
	a, _ := s.Account(ids[0])
	if got := a.History.RatingIn(ModBoard("tm_ranks")); got != (Rating{Value: 1710, RD: 90, Vol: 0.06, Games: 12, Wins: 7}) {
		t.Errorf("the board's rating read back: %+v", got)
	}
	if a.History.Rating.Value != 1500 || a.History.RatingIn(ModeDraft).Value != 1400 {
		t.Errorf("the other types: %+v %+v", a.History.Rating, a.History.RatingIn(ModeDraft))
	}
	if len(a.History.Days) != 1 || a.History.Days[0].RatedIn(ModBoard("tm_ranks")).Rated.Games != 2 {
		t.Errorf("the board's day read back: %+v", a.History.Days)
	}
	if got, err := s.RatedModBoards(); err != nil || !reflect.DeepEqual(got, []string{"other_mod", "tm_ranks"}) {
		t.Errorf("RatedModBoards %v %v", got, err)
	}
	rows, err := s.RatingLeaderboard(ModBoard("tm_ranks"), "", 10, 10, nil)
	if err != nil || len(rows) != 3 || rows[0].Skill != 1710 || rows[1].Skill != 1620 || rows[2].Skill != 1580 ||
		rows[0].RatedGames != 12 {
		t.Errorf("the board's ranking: %+v %v", rows, err)
	}
	// as it stood before today: the day's games out, the rating before them
	if rows, err := s.RatingLeaderboard(ModBoard("tm_ranks"), today, 10, 10, nil); err != nil || len(rows) != 3 ||
		rows[0].Skill != 1700 || rows[0].Games != 10 {
		t.Errorf("before today: %+v %v", rows, err)
	}
	for _, bad := range []string{"mod:", "mod:X", "mods", "mod:tm ranks"} {
		if _, err := s.RatingLeaderboard(bad, "", 1, 10, nil); err == nil {
			t.Errorf("RatingLeaderboard(%q) took it", bad)
		}
	}
	// the reset: only tm_ranks, with its mark; the other boards and types stay
	n, err := s.ResetModBoard("tm_ranks", "mod_rating_reset:tm_ranks", func(n int) string { return fmt.Sprintf("x %d", n) }, now)
	if err != nil || n != 3 {
		t.Fatalf("ResetModBoard %d %v", n, err)
	}
	if v, _, found, err := s.Setting("mod_rating_reset:tm_ranks"); err != nil || !found || v != "x 3" {
		t.Errorf("the mark %q %v %v", v, found, err)
	}
	if got, err := s.RatedModBoards(); err != nil || !reflect.DeepEqual(got, []string{"other_mod"}) {
		t.Errorf("after the reset: %v %v", got, err)
	}
	a, _ = s.Account(ids[2])
	if a.History.RatingIn(ModBoard("tm_ranks")) != (Rating{}) || a.History.RatingIn(ModBoard("other_mod")).Value != 1550 ||
		a.History.RatingIn(ModeDraft).Value != 1400 || a.History.Days[0].RatedIn(ModBoard("tm_ranks")).Rated.Games != 0 {
		t.Errorf("after the reset: %+v", a.History)
	}
	if _, err := s.ResetModBoard("Bad Id", "", nil, now); err == nil {
		t.Errorf("a malformed id was reset")
	}
}
