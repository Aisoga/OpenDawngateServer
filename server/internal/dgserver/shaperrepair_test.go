package dgserver

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/store"
)

// The first start of the release on a v1.2 database (SHAPERFIX): without the content file it says why the repair waits
// and starts all the same; with it the modded match's shaper is repaired, before the home page reads the last results;
// the next start only finds the mark. The log names no player.
func TestModShaperRepairAtStart(t *testing.T) {
	data := t.TempDir()
	db := filepath.Join(data, store.FileName)
	st, err := store.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	a, _, err := st.Login("shaperfix@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	noun := content.AssetID("ember_mod_tm_old.Noun")
	if _, err := st.InsertMatch(store.Match{Kind: "custom", Mode: "custom", Level: "SM_Map_v5", Winner: 1, Reason: "guardian",
		Started: now.Add(-time.Hour), Ended: now.Add(-time.Minute), DurationMs: 3000000,
		Mod: store.ModRecord{ID: "tm_old", Title: "A Test Mod"}.Record(), Seats: []store.MatchSeat{
			{Seat: 0, PersonaID: a.Personas[0].ID, UserID: a.UserID, Team: 1, Won: true, Noun: noun, Role: 1, Stats: map[string]int64{"noun": int64(noun)}},
			{Seat: 5, Team: 2, Bot: true, Noun: content.AssetID("nobody_mod_tm_old.Noun"), Role: 2},
		}}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	log := runBriefly(t, data)
	if !strings.Contains(log, "profiles: the repair of the modded matches' shapers (SHAPERFIX) NOT DONE, nothing changed: no content to tell the shapers by") {
		t.Errorf("a start without the content:\n%s", log)
	}
	c, err := content.Build(filepath.Join(golden.Dir(), "assetdata"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(filepath.Join(data, "content.json")); err != nil {
		t.Fatal(err)
	}
	log = runBriefly(t, data)
	repaired := strings.Index(log, "profiles: shapers of modded matches (SHAPERFIX): 1 matches with a mod, 1 seats repaired, 1 left for good, 1 accounts changed, at ")
	if repaired < 0 || repaired > strings.Index(log, "result(s) from the match history") ||
		!strings.Contains(log, "; left for good, for example: match 1 seat 5 noun ") || strings.Contains(log[repaired:repaired+300], "shaperfix") {
		t.Errorf("the first start with the content:\n%s", log)
	}
	log = runBriefly(t, data)
	if !strings.Contains(log, "profiles: shapers of modded matches (SHAPERFIX): repaired before (1 matches with a mod, ") {
		t.Errorf("the next start:\n%s", log)
	}

	if st, err = store.Open(db); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	m, _, _ := st.Match(1)
	if got := blaze.ShaperTitle(m.Seats[0].Noun, c); got != "Ember" {
		t.Errorf("the seat's shaper %q", got)
	}
	if b, _ := st.Account(a.UserID); b.History.Shapers[0x10000001] != (store.GamesWon{Games: 1, Wins: 1}) {
		t.Errorf("the account's shapers %+v", b.History.Shapers)
	}
}
