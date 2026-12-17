package store

import (
	"fmt"
	"reflect"
	"testing"
	"time"
)

// The activity rule's filter (LBACTIVE): only lists exactly the accounts named in it, in all three rankings (by wins,
// by the standard rating, by a type's rating), with the ranking before a day too; nil is every account (the lists
// unchanged), an empty set nobody.
func TestLeaderboardOnly(t *testing.T) {
	s := New()
	users := make([]int64, 3)
	personas := make([]int64, 3)
	for i := range users {
		a, _ := login(t, s, fmt.Sprintf("p%d@example.com", i+1), time.Unix(0, 0))
		users[i], personas[i] = a.UserID, a.Personas[0].ID
		if _, err := s.Update(a.UserID, func(a *Account) {
			a.History.Ranked = GamesWon{Games: 12, Wins: uint32(3 + i)}
			a.History.Rating = Rating{Value: 1500 + 100*float64(i), RD: 80, Vol: 0.06, Games: 12, Wins: 6}
			a.History.ModeRatings = map[string]Rating{ModeDraft: {Value: 1400 + 50*float64(i), RD: 90, Vol: 0.06, Games: 11,
				Wins: 5}}
		}); err != nil {
			t.Fatal(err)
		}
	}
	rankings := map[string]func(only map[int64]bool) ([]LeaderRow, error){
		"wins": func(only map[int64]bool) ([]LeaderRow, error) { return s.Leaderboard("", 10, 200, only) },
		"standard": func(only map[int64]bool) ([]LeaderRow, error) {
			return s.RatingLeaderboard(ModeStandard, "", 10, 200, only)
		},
		"draft": func(only map[int64]bool) ([]LeaderRow, error) {
			return s.RatingLeaderboard(ModeDraft, "", 10, 200, only)
		},
		"standard before a day": func(only map[int64]bool) ([]LeaderRow, error) {
			return s.RatingLeaderboard(ModeStandard, "2026-12-01", 10, 200, only)
		},
	}
	for name, rank := range rankings {
		all, err := rank(nil)
		if err != nil || len(all) != 3 || all[0].PersonaID != personas[2] {
			t.Fatalf("%s, nil: %v %v", name, all, err)
		}
		got, err := rank(map[int64]bool{users[0]: true, users[1]: true, users[2]: false})
		if err != nil || !reflect.DeepEqual(got, all[1:]) {
			t.Errorf("%s, the first two: %v %v, want %v", name, got, err, all[1:])
		}
		if got, err := rank(map[int64]bool{}); err != nil || len(got) != 0 {
			t.Errorf("%s, nobody: %v %v", name, got, err)
		}
	}
}

// MatchesEnded: the matches that ended on the UTC days from..to-1, by the day of their end in UTC (a time in another
// zone counts by its UTC day), oldest first, each with its seats' ids, teams and bots only.
func TestMatchesEnded(t *testing.T) {
	s := New()
	a, _ := login(t, s, "a@example.com", time.Unix(0, 0))
	b, _ := login(t, s, "b@example.com", time.Unix(0, 0))
	pa, pb := a.Personas[0].ID, b.Personas[0].ID
	at := func(v string) time.Time {
		tm, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			t.Fatal(err)
		}
		return tm
	}
	ends := []string{
		"2026-11-16T23:59:59.999Z",       // 1: the day before the window
		"2026-11-17T00:00:00Z",           // 2: the window's first moment
		"2026-11-17T01:30:00+02:00",      // 3: 23:30 UTC on 11-16: before
		"2026-12-14T23:59:59.5Z",         // 4: the window's last day
		"2026-12-15T00:00:00Z",           // 5: after
		"2026-12-14T22:00:00-05:00",      // 6: 03:00 UTC on 12-15: after
		"2026-11-30T12:00:00.123456789Z", // 7: inside
	}
	for i, e := range ends {
		if _, err := s.InsertMatch(testMatch(int64(i+1), at(e), pa, pb)); err != nil {
			t.Fatal(err)
		}
	}
	ms, err := s.MatchesEnded("2026-11-17", "2026-12-15")
	if err != nil {
		t.Fatal(err)
	}
	if got := matchIDs(ms); !reflect.DeepEqual(got, []int64{2, 4, 7}) {
		t.Fatalf("matches %v, want [2 4 7]", got)
	}
	want := []MatchSeat{{Seat: 0, PersonaID: pa, UserID: a.UserID, Team: 1}, {Seat: 1, PersonaID: pb, UserID: b.UserID, Team: 2},
		{Seat: 9, Team: 2, Bot: true}}
	if m := ms[0]; !reflect.DeepEqual(m.Seats, want) || m.Kind != "pvp" || m.Winner != 1 || !m.Ended.Equal(at(ends[1])) {
		t.Errorf("match 2: %+v", m)
	}
	if ms, err := s.MatchesEnded("2026-12-15", "2026-12-16"); err != nil || !reflect.DeepEqual(matchIDs(ms), []int64{5, 6}) {
		t.Errorf("12-15: %v %v", matchIDs(ms), err)
	}
	if ms, err := s.MatchesEnded("2026-12-16", "2027-01-01"); err != nil || len(ms) != 0 {
		t.Errorf("later: %v %v", ms, err)
	}
}
