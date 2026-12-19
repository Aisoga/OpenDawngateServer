package dgserver

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/mods"
	"dawngate/server/internal/store"
)

// MODRATE R5: --reset-mod-rating's ids: comma-separated mod ids, each once.
func TestParseModResets(t *testing.T) {
	if ids, err := parseModResets(" tm_ranks, other_mod "); err != nil || !slices.Equal(ids, []string{"tm_ranks", "other_mod"}) {
		t.Errorf("%v %v", ids, err)
	}
	if ids, err := parseModResets(""); err != nil || ids != nil {
		t.Errorf("none: %v %v", ids, err)
	}
	for _, bad := range []string{",", "TM", "t", "tm_ranks,tm_ranks", "mod:tm_ranks", "a b"} {
		if _, err := parseModResets(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// MODRATE R5: the reset clears the mod's board once per version of the mod, with its mark and a line; the same version
// again does nothing (a line says so); a new version resets again; the other boards and types stay.
func TestResetModRating(t *testing.T) {
	st := store.New()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	rate := func() int64 {
		a, _, err := st.Login("m@x.io", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Update(a.UserID, func(a *store.Account) {
			a.History.SetRatingIn("mod:tm_ranks", store.Rating{Value: 1700, RD: 90, Vol: 0.06, Games: 10})
			a.History.SetRatingIn("mod:other_mod", store.Rating{Value: 1600, RD: 90, Vol: 0.06, Games: 10})
			a.History.SetRatingIn(store.ModeDraft, store.Rating{Value: 1550, RD: 90, Vol: 0.06, Games: 10})
		}); err != nil {
			t.Fatal(err)
		}
		return a.UserID
	}
	id := rate()
	offer := []*mods.PlayableMod{{ID: "tm_ranks", Title: "Test Ranks", Version: "aaaa"}}
	lines := resetModRatings(st, []string{"tm_ranks"}, offer, now)
	if len(lines) != 1 || lines[0] != "mod rating: the board mod:tm_ranks reset: 1 account(s) lose their rating in it "+
		"(--reset-mod-rating, mod version aaaa)" {
		t.Errorf("first: %q", lines)
	}
	a, _ := st.Account(id)
	if a.History.RatingIn("mod:tm_ranks") != (store.Rating{}) || a.History.RatingIn("mod:other_mod").Value != 1600 ||
		a.History.RatingIn(store.ModeDraft).Value != 1550 {
		t.Errorf("after the reset: %+v", a.History.ModeRatings)
	}
	if v, _, found, _ := st.Setting("mod_rating_reset:tm_ranks"); !found || !strings.HasPrefix(v, "version aaaa; the board mod:tm_ranks reset, at 2026-12-18T12:00:00Z (1 account(s)") {
		t.Errorf("the mark %q", v)
	}
	// the same version again: nothing reset
	rate()
	lines = resetModRatings(st, []string{"tm_ranks"}, offer, now.Add(time.Hour))
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "mod rating: the board mod:tm_ranks was reset before at this version (version aaaa;") {
		t.Errorf("again: %q", lines)
	}
	if a, _ := st.Account(id); a.History.RatingIn("mod:tm_ranks").Value != 1700 {
		t.Errorf("reset again at the same version")
	}
	// a new version: reset again; a mod the server doesn't offer: nothing (MODFIX2 R7)
	offer[0].Version = "bbbb"
	lines = resetModRatings(st, []string{"tm_ranks", "other_mod"}, offer, now.Add(2*time.Hour))
	if len(lines) != 2 || !strings.HasSuffix(lines[0], "(--reset-mod-rating, mod version bbbb)") ||
		!strings.Contains(lines[1], "the server doesn't offer the mod other_mod") {
		t.Errorf("a new version: %q", lines)
	}
	if a, _ := st.Account(id); len(a.History.ModeRatings) != 2 || a.History.RatingIn("mod:other_mod").Value != 1600 {
		t.Errorf("after the second reset: %+v", a.History.ModeRatings)
	}
}

// TestResetModRatingUnknownVersion (MODFIX2 R7, the review's B-F3, its sequence): v1 resets; rows added; a start with
// the mod absent, or offered without a version, deletes nothing and keeps v1 stored; a start with v1 deletes nothing; a
// start with v2 resets.
func TestResetModRatingUnknownVersion(t *testing.T) {
	st := store.New()
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	rate := func() int64 {
		a, _, err := st.Login("u@x.io", now)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Update(a.UserID, func(a *store.Account) {
			a.History.SetRatingIn("mod:x_mod", store.Rating{Value: 1700, RD: 90, Vol: 0.06, Games: 10})
		}); err != nil {
			t.Fatal(err)
		}
		return a.UserID
	}
	rated := func(id int64) bool {
		a, _ := st.Account(id)
		return a.History.RatingIn("mod:x_mod").Value == 1700
	}
	stored := func() string {
		v, _, _, _ := st.Setting("mod_rating_reset:x_mod")
		return v
	}
	v1 := []*mods.PlayableMod{{ID: "x_mod", Version: "v1"}}
	id := rate()
	resetModRatings(st, []string{"x_mod"}, v1, now)
	if rated(id) || !strings.HasPrefix(stored(), "version v1;") {
		t.Fatalf("v1: rated %v, stored %q", rated(id), stored())
	}
	rate()
	for i, offer := range [][]*mods.PlayableMod{nil, {{ID: "x_mod", Version: ""}}} {
		resetModRatings(st, []string{"x_mod"}, offer, now.Add(time.Duration(i+1)*time.Hour))
		if !rated(id) || !strings.HasPrefix(stored(), "version v1;") {
			t.Errorf("unknown version %d: rated %v, stored %q", i, rated(id), stored())
		}
	}
	resetModRatings(st, []string{"x_mod"}, v1, now.Add(3*time.Hour))
	if !rated(id) {
		t.Errorf("v1 again deleted the board")
	}
	resetModRatings(st, []string{"x_mod"}, []*mods.PlayableMod{{ID: "x_mod", Version: "v2"}}, now.Add(4*time.Hour))
	if rated(id) || !strings.HasPrefix(stored(), "version v2;") {
		t.Errorf("v2: rated %v, stored %q", rated(id), stored())
	}
}

// MODRATE R5: the flag at a real start, logged. The test aid seeds a mod's board (the live check's way); this server
// offers no mod, so the version is unknown and the board stays (MODFIX2 R7).
func TestResetModRatingAtStart(t *testing.T) {
	data := t.TempDir()
	log := runBriefly(t, data, "--test-rating", "mr@x.io=1700:mod:tm_ranks")
	if !strings.Contains(log, ") 1700 mod:tm_ranks (--test-rating, a test aid)") {
		t.Fatalf("start:\n%s", log)
	}
	// the server offers no mod here: the version is unknown, nothing is reset (MODFIX2 R7)
	log = runBriefly(t, data, "--reset-mod-rating", "tm_ranks")
	if !strings.Contains(log, "mod rating: the server doesn't offer the mod tm_ranks or has no build of it at this "+
		"start: nothing reset") {
		t.Fatalf("the reset:\n%s", log)
	}
	st, err := store.Open(filepath.Join(data, store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if boards, err := st.RatedModBoards(); err != nil || len(boards) != 1 || boards[0] != "tm_ranks" {
		t.Errorf("boards %v %v (the board stays)", boards, err)
	}
}
