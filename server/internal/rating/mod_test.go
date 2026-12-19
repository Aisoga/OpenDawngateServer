package rating

import (
	"reflect"
	"testing"
	"time"

	"dawngate/server/internal/store"
)

const testModRecord = `{"id":"tm_ranks","title":"Test Ranks","version":"0123456789abcdef"}`

// MOD4 (R7), kept by MODRATE: a game played with a mod is never rated in a Standard, Draft or Custom rating, whatever
// its type and rules; it says so with the distinct reason ReasonMod, and since MODRATE a balanced one rates in its mod's
// own board "mod:<id>" (Verdict.Mode), the title in Verdict.Title; a practice game stays "a practice game"; without a mod
// the same game rates in its type.
func TestJudgeMod(t *testing.T) {
	for _, c := range []struct {
		kind, rules, mode string
	}{{"pvp", "", Standard}, {"custom", "", Standard}, {"custom", `{"pick":"draft"}`, Draft},
		{"custom", `{"pick":"random"}`, Custom}} {
		m := match(c.kind, 1, 1, 1)
		m.Rules = c.rules
		if v := Judge(m); !v.Rated || v.Reason != "" || v.Mode != c.mode {
			t.Errorf("%s %s without a mod: %+v", c.kind, c.rules, v)
		}
		m.Mod = testModRecord
		if v := Judge(m); !v.Rated || v.Reason != ReasonMod || v.Mode != "mod:tm_ranks" || v.Title != "Test Ranks" ||
			v.Why != "1 v 1 humans" {
			t.Errorf("%s %s with a mod: %+v", c.kind, c.rules, v)
		}
		if b := BoardOf(m); b != "mod:tm_ranks" {
			t.Errorf("%s %s: BoardOf %q", c.kind, c.rules, b)
		}
	}
	m := match("practice", 1, 1, 0)
	m.Mod = testModRecord
	if v := Judge(m); v.Rated || v.Reason != "" || v.Why != "a practice game" {
		t.Errorf("practice with a mod: %+v", v)
	}
	// a record this build can't read, an id that isn't one: never rated anywhere
	for _, rec := range []string{`{"id":`, `{"id":"X Y","title":"t"}`, `{"title":"no id"}`} {
		m := match("custom", 1, 1, 1)
		m.Mod = rec
		if v := Judge(m); v.Rated || v.Reason != ReasonMod || v.Mode != "" || BoardOf(m) != "" {
			t.Errorf("record %s: %+v", rec, v)
		}
	}
}

// MODRATE R1 (A2): a modded game under the custom game's rules: unbalanced, Unrated by the admin, a map's or the
// lobby's own victory, no winner, practice and a practice group's: none rates, in no board.
func TestJudgeModUnbalancedUnrated(t *testing.T) {
	mod := func(m store.Match) store.Match { m.Mod = testModRecord; return m }
	unrated := mod(match("custom", 1, 2, 2))
	unrated.Unrated = true
	race := mod(match("custom", 1, 2, 2))
	race.MapRules = `{"kills":20}`
	group := mod(match("practiceGroup", 1, 1, 1))
	for name, m := range map[string]store.Match{
		"2 v 3":           mod(match("custom", 1, 2, 3)),
		"humans v bots":   mod(match("custom", 1, 2, 0)),
		"unrated":         unrated,
		"kill race":       race,
		"no winner":       mod(match("custom", 0, 2, 2)),
		"practice":        mod(match("practice", 1, 1, 1)),
		"practice group":  group,
		"pvp no winner":   mod(match("pvp", 3, 1, 1)),
		"pvp 1 v 2":       mod(match("pvp", 1, 1, 2)),
		"custom 2 v 2 ok": mod(match("custom", 1, 2, 2)),
	} {
		v, cs := Rate(m, func(int64, string) store.Rating { return store.Rating{} })
		want := name == "custom 2 v 2 ok"
		if v.Rated != want || (len(cs) > 0) != want {
			t.Errorf("%s: %+v %d changes", name, v, len(cs))
		}
	}
}

// MODRATE R1 (A2): a balanced modded game changes only its mod's board's ratings (Rate asks for no other type), and a
// Standard game asks for and changes no mod's board.
func TestRateModBoardOnly(t *testing.T) {
	asked := map[string]int{}
	ratings := map[string]store.Rating{Standard: {Value: 1900, RD: 50, Vol: 0.06}, "mod:tm_ranks": {Value: 1600, RD: 80,
		Vol: 0.06}}
	m := match("custom", 1, 2, 2)
	m.Rules, m.Mod = `{"pick":"draft"}`, testModRecord
	v, cs := Rate(m, func(_ int64, mode string) store.Rating { asked[mode]++; return ratings[mode] })
	if !v.Rated || v.Mode != "mod:tm_ranks" || len(cs) != 4 || !reflect.DeepEqual(asked, map[string]int{"mod:tm_ranks": 4}) ||
		cs[0].Before != ratings["mod:tm_ranks"] || cs[0].After.Value <= 1600 {
		t.Errorf("modded: %+v %+v asked %v", v, cs, asked)
	}
	clear(asked)
	v, cs = Rate(match("pvp", 2, 2, 2), func(_ int64, mode string) store.Rating { asked[mode]++; return ratings[mode] })
	if !v.Rated || v.Mode != Standard || len(cs) != 4 || !reflect.DeepEqual(asked, map[string]int{Standard: 4}) {
		t.Errorf("standard: %+v asked %v", v, asked)
	}
}

// MODRATE: the activity rule counts a rated modded game as any rated game (the orchestrator's answer: like a Draft
// game), an unrated one not; the seeds never replay a modded game (its board isn't theirs) and don't fail on one.
func TestModGamesActivityAndSeed(t *testing.T) {
	rated := match("custom", 1, 1, 1)
	rated.Mod = testModRecord
	unbalanced := match("custom", 1, 1, 2)
	unbalanced.Mod = testModRecord
	got := RatedGamesBy([]store.Match{rated, unbalanced})
	if got[1] != 1 || got[101] != 1 || got[102] != 0 || len(got) != 2 {
		t.Errorf("RatedGamesBy %v", got)
	}

	st := store.New()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	var seats []store.MatchSeat
	for i, name := range []string{"a", "b"} {
		a, err := st.Create(store.NewAccount{Name: name + "@example.com"}, now.AddDate(0, 0, -3))
		if err != nil {
			t.Fatal(err)
		}
		seats = append(seats, store.MatchSeat{Seat: i, Team: i + 1, UserID: a.UserID, PersonaID: a.Personas[0].ID})
	}
	for _, m := range []store.Match{{Kind: "custom", Mode: "custom", Winner: 1, Mod: testModRecord, Seats: seats},
		{Kind: "pvp", Mode: "pvp", Winner: 1, Mod: testModRecord, Seats: seats}} {
		m.Started, m.Ended = now.Add(-time.Hour), now.Add(-30*time.Minute)
		if _, err := st.InsertMatch(m); err != nil {
			t.Fatal(err)
		}
	}
	for name, seed := range map[string]func(*store.Store, time.Time) (SeedReport, error){"Seed": Seed, "SeedModes": SeedModes} {
		rep, err := seed(st, now)
		if err != nil || rep.Rated != 0 || rep.Matches != 2 {
			t.Errorf("%s: %+v %v", name, rep, err)
		}
	}
	for _, s := range seats {
		a, _ := st.Account(s.UserID)
		if a.History.Rating != (store.Rating{}) || len(a.History.ModeRatings) != 0 {
			t.Errorf("account %d after the seeds: %+v %v", s.UserID, a.History.Rating, a.History.ModeRatings)
		}
	}
}
