package store

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

// ModdedMatches gives the matches with a mod alone, oldest first and paged; RepairSeatNouns changes a seat's noun and
// its stats' together with the accounts and the mark, refuses all of it for a seat that has another noun, and does
// nothing once marked.
func TestRepairSeatNouns(t *testing.T) {
	st, now := New(), time.Unix(1764500000, 0)
	a, _, err := st.Login("a@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	mod := ModRecord{ID: "tm_old", Title: "A Test Mod"}.Record()
	for i, m := range []string{mod, "", mod, mod} {
		seat := MatchSeat{Seat: 2, Team: 1, Bot: true, Noun: uint32(0xF0000000 + i), Stats: map[string]int64{"noun": int64(0xF0000000 + i), "kills": 4}}
		if i == 3 {
			seat.Stats = nil
		}
		if _, err := st.InsertMatch(Match{Kind: "custom", Started: now, Ended: now, Mod: m, Seats: []MatchSeat{seat}}); err != nil {
			t.Fatal(err)
		}
	}
	page1, _ := st.ModdedMatches(0, 2)
	page2, err := st.ModdedMatches(3, 2)
	if err != nil || len(page1) != 2 || page1[0].ID != 1 || page1[1].ID != 3 || len(page2) != 1 || page2[0].ID != 4 {
		t.Fatalf("pages %+v %+v %v", page1, page2, err)
	}

	xp := func(a *Account) { a.XP += 5 }
	good := []SeatNoun{{MatchID: 1, Seat: 2, Old: 0xF0000000, New: 7, StatsNew: 7}, {MatchID: 3, Seat: 2, Old: 0xF0000002, New: 8},
		{MatchID: 4, Seat: 2, Old: 0xF0000003, New: 9, StatsNew: 9}}
	bad := append(append([]SeatNoun{}, good...), SeatNoun{MatchID: 2, Seat: 2, Old: 1, New: 9})
	before, _ := st.RecentMatches(0, 10)
	if _, err := st.RepairSeatNouns(bad, []int64{a.UserID}, xp, "k", "v", now); !errors.Is(err, ErrSeatChanged) {
		t.Errorf("a seat with another noun: %v", err)
	}
	if _, err := st.RepairSeatNouns(good, []int64{a.UserID, 5}, xp, "k", "v", now); !errors.Is(err, ErrNoAccount) {
		t.Errorf("an unknown account: %v", err)
	}
	if after, _ := st.RecentMatches(0, 10); !reflect.DeepEqual(after, before) {
		t.Errorf("a refused repair changed %+v", after)
	}
	for i := 0; i < 2; i++ { // the second finds the mark
		if done, err := st.RepairSeatNouns(good, []int64{a.UserID}, xp, "k", "v", now); err != nil || done != (i == 0) {
			t.Errorf("run %d: %v %v", i, done, err)
		}
	}
	ms, _ := st.RecentMatches(0, 10) // newest first
	for i, want := range []MatchSeat{{Noun: 9}, {Noun: 8, Stats: map[string]int64{"noun": 0xF0000002, "kills": 4}},
		{Noun: 0xF0000001, Stats: map[string]int64{"noun": 0xF0000001, "kills": 4}}, {Noun: 7, Stats: map[string]int64{"noun": 7, "kills": 4}}} {
		if s := ms[i].Seats[0]; s.Noun != want.Noun || !reflect.DeepEqual(s.Stats, want.Stats) {
			t.Errorf("match %d: %+v, want %+v", ms[i].ID, s, want)
		}
	}
	if b, _ := st.Account(a.UserID); b.XP != a.XP+5 {
		t.Errorf("XP %d, was %d", b.XP, a.XP)
	}
	if v, _, found, _ := st.Setting("k"); !found || v != "v" {
		t.Errorf("the mark %q %v", v, found)
	}
}
