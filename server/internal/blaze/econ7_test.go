package blaze

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// ECON7 (M36): the operator's one-time reset of the accounts made before the economy, with a Waypoints gift.

// econ7Fixture is ECON2's fixture with the economy on, the two custom skins, Eastern Harmony held (a promotional ward)
// and the reset switched on with the default gift.
func newEcon7Fixture(t *testing.T) *econ2Fixture {
	f := newEcon2Fixture(t, true, true, "Eastern Harmony = held\n", "")
	f.s.Reset = DefaultEconomyReset()
	f.s.Reset.Enabled = true
	return f
}

// oldAccount seeds an account as a server before the economy left it: every shipped item as a row (the old --owned
// all grant), a custom skin an admin granted, a saved shipped skin, ward and announcer pack, pc Waypoints, the marker
// 0 and no ledger row; then finished games in the match history (and one it left, which doesn't count).
func (f *econ2Fixture) oldAccount(name string, pc uint32, finished int) store.Account {
	f.t.Helper()
	a, _, err := f.s.Store.Login(name, time.Unix(1_700_000_000, 0))
	if err != nil {
		f.t.Fatal(err)
	}
	a = f.update(a.UserID, func(x *store.Account) {
		for _, it := range f.c.Items {
			if it.ItemType != content.ItemInvalid && !it.TestingOnly && !it.Custom {
				x.Items[it.CatalogID] = max(it.MaxOwnable, 1)
			}
		}
		x.Items[f.ember.CatalogID] = 1
		maps.Copy(x.Settings, map[string]string{f.frostKey: f.frostChoice, "WARD": fmt.Sprint(f.east.CatalogID),
			"ANNOUNCER": fmt.Sprint(f.herald.CatalogID), "Video.Width": "1280"})
		x.Granted, x.PC, x.EC, x.EconEpoch = true, pc, 777, 0
	})
	t0 := time.Unix(1_700_000_000, 0)
	for i := 0; i <= finished; i++ {
		kind := []string{"pvp", "practice"}[i%2] // practice games count too
		if _, err := f.s.Store.InsertMatch(store.Match{GameID: int64(i + 1), Kind: kind, Mode: kind, Started: t0, Ended: t0,
			Seats: []store.MatchSeat{{Seat: 0, PersonaID: a.Personas[0].ID, UserID: a.UserID, Team: 1, Left: i == finished}}}); err != nil {
			f.t.Fatal(err)
		}
	}
	return a
}

// shippedCosmeticRows are the account's rows of shipped skins and wards (the ones a reset can take).
func (f *econ2Fixture) shippedCosmeticRows(a store.Account) []string {
	var names []string
	for id := range a.Items {
		if it, ok := f.c.Item(id); ok && !it.Custom && (it.ItemType == content.ItemShaperSkin || it.ItemType == content.ItemWardSkin) {
			names = append(names, it.Name)
		}
	}
	slices.Sort(names)
	return names
}

// The reset at an old account's login: the shipped skins and wards that aren't default go (the sold Frost Ember, the
// held promotional ward), The Lantern's row (default), the custom skin's row, the shapers, perks and announcer packs
// stay; the saved skin and ward are dropped, the announcer and other settings kept; the gift (1500 + 30 × 4 finished
// games, practice included, the left one not) is added to the Waypoints the account had, Destiny unchanged; the
// marker is set; the ledger has a reset row per removed item and the keyed gift; shaper select offers only the
// defaults (and the custom skin it still owns). A second login changes nothing.
func TestEcon7Reset(t *testing.T) {
	f := newEcon7Fixture(t)
	a := f.oldAccount("old@x.io", 420, 4)
	if got := f.shippedCosmeticRows(a); !slices.Equal(got, []string{"ember_frost", "lantern", "wardskin_east"}) {
		t.Fatalf("seeded rows %v", got)
	}
	before := len(a.Items)
	got := f.s.economyReset(a)
	stored, _ := f.s.Store.Account(a.UserID)
	if !reflect.DeepEqual(got.Items, stored.Items) || got.PC != stored.PC {
		t.Errorf("the returned account isn't the stored one")
	}
	if rows := f.shippedCosmeticRows(stored); !slices.Equal(rows, []string{"lantern"}) {
		t.Errorf("shipped skin and ward rows after: %v, want [lantern]", rows)
	}
	if len(stored.Items) != before-2 || stored.Items[f.ember.CatalogID] != 1 || stored.Items[f.herald.CatalogID] != 1 ||
		stored.Items[f.shaper.CatalogID] == 0 {
		t.Errorf("kept rows: %d of %d, custom %d, announcer %d, shaper %d", len(stored.Items), before,
			stored.Items[f.ember.CatalogID], stored.Items[f.herald.CatalogID], stored.Items[f.shaper.CatalogID])
	}
	if want := map[string]string{"ANNOUNCER": fmt.Sprint(f.herald.CatalogID), "Video.Width": "1280"}; !reflect.DeepEqual(stored.Settings, want) {
		t.Errorf("settings %v, want %v", stored.Settings, want)
	}
	if stored.PC != 420+1500+4*30 || stored.EC != 777 || stored.EconEpoch != ResetEpoch {
		t.Errorf("PC %d EC %d epoch %d", stored.PC, stored.EC, stored.EconEpoch)
	}
	rows := f.ledger(a.UserID) // newest first: the gift, then the items in catalogID order, newest first
	if len(rows) != 3 {
		t.Fatalf("ledger %+v", rows)
	}
	gift := rows[0]
	if gift.Kind != store.LedgerReset || gift.Currency != store.CurrencyWaypoints || gift.Delta != 1620 ||
		gift.Balance != 2040 || gift.Ref != ResetRef {
		t.Errorf("gift row %+v", gift)
	}
	removed := map[uint32]bool{}
	for _, e := range rows[1:] {
		if e.Kind != store.LedgerReset || e.Currency != store.CurrencyItem || e.Delta != -1 || e.Balance != 0 || e.Ref != "" {
			t.Errorf("item row %+v", e)
		}
		removed[e.CatalogID] = true
	}
	if !removed[f.frost.CatalogID] || !removed[f.east.CatalogID] {
		t.Errorf("item rows for %v", removed)
	}
	e := f.roster(a.UserID)
	if s := shippedOnly(e, f.ember, f.ash); len(s.Skins) != 0 || len(s.SavedSkins) != 0 ||
		!slices.Equal(e.Wards, []string{f.lantern.Asset}) || !slices.Contains(f.skinsOf(e), f.ember.Noun()) {
		t.Errorf("roster: skins %v, wards %v, saved %v", e.Skins, e.Wards, e.SavedSkins)
	}
	if items := f.items(a.UserID); items[f.frost.CatalogID] != 0 || items[f.east.CatalogID] != 0 || items[f.lantern.CatalogID] != 1 {
		t.Errorf("ITEM %v", items)
	}
	line := fmt.Sprintf("account %d: economy reset: 2 skins and wards removed (ember_frost, wardskin_east); saved choices "+
		"dropped: %s=ember_frost, WARD=wardskin_east; Waypoints 420 + gift 1620 (4 finished games) = 2040", a.UserID, f.frostKey)
	if !strings.Contains(f.log.String(), line) {
		t.Errorf("no %q in the log:\n%s", line, f.log)
	}

	// a second login: nothing
	logged := f.log.String()
	again := f.s.economyReset(stored)
	if after, _ := f.s.Store.Account(a.UserID); !reflect.DeepEqual(after.Items, stored.Items) || after.PC != stored.PC ||
		len(f.ledger(a.UserID)) != 3 || f.log.String() != logged || again.PC != stored.PC {
		t.Errorf("a second login changed something:\n%s", f.log.String()[len(logged):])
	}
	// the marker set back by hand: the keyed gift refuses a second one; only the marker is set again
	f.update(a.UserID, func(x *store.Account) { x.EconEpoch = 0; x.Items[f.frost.CatalogID] = 1 })
	cur, _ := f.s.Store.Account(a.UserID)
	f.s.economyReset(cur)
	if after, _ := f.s.Store.Account(a.UserID); after.EconEpoch != ResetEpoch || after.PC != 2040 || after.Items[f.frost.CatalogID] != 1 ||
		len(f.ledger(a.UserID)) != 3 || !strings.Contains(f.log.String(), "already given its reset gift") {
		t.Errorf("after the marker was set back: PC %d, epoch %d, frost %d, %d rows", after.PC, after.EconEpoch,
			after.Items[f.frost.CatalogID], len(f.ledger(a.UserID)))
	}
}

// The gift: flat plus per game, the games' part capped, never past the largest balance.
func TestEcon7Gift(t *testing.T) {
	r := DefaultEconomyReset()
	for _, c := range []struct {
		games int
		want  uint32
	}{{0, 1500}, {1, 1530}, {99, 1500 + 2970}, {100, 4500}, {101, 4500}, {100000, 4500}, {-3, 1500}} {
		if got := r.GiftFor(c.games); got != c.want {
			t.Errorf("%d games: %d, want %d", c.games, got, c.want)
		}
	}
	if got := (EconomyReset{Gift: 4_000_000_000, PerGame: 1_000_000_000, GamesCap: 4_000_000_000}).GiftFor(9); got != 4294967295 {
		t.Errorf("overflow: %d", got)
	}
	// the balance is capped too
	f := newEcon7Fixture(t)
	a := f.oldAccount("rich@x.io", 4294967000, 0)
	if got := f.s.economyReset(a); got.PC != 4294967295 || f.ledger(a.UserID)[0].Delta != 295 {
		t.Errorf("a full balance: PC %d, row %+v", got.PC, f.ledger(a.UserID)[0])
	}
}

// Two logins of one account at once reset it once: one gift, one set of item rows.
func TestEcon7ConcurrentLogins(t *testing.T) {
	f := newEcon7Fixture(t)
	a := f.oldAccount("twice@x.io", 100, 2)
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() { defer wg.Done(); f.s.economyReset(a) }()
	}
	wg.Wait()
	stored, _ := f.s.Store.Account(a.UserID)
	if stored.PC != 100+1500+60 || len(f.ledger(a.UserID)) != 3 || strings.Count(f.log.String(), "economy reset: 2 skins") != 1 {
		t.Errorf("PC %d, %d ledger rows, log:\n%s", stored.PC, len(f.ledger(a.UserID)), f.log)
	}
}

// Never reset: an account made while the economy is on (grant sets the marker), one made under the economy before
// the marker existed (its start row: only marked), and any account with the switch off or the economy off. An admin
// is reset like anyone and still owns every cosmetic by the role.
func TestEcon7WhoIsReset(t *testing.T) {
	f := newEcon7Fixture(t)
	f.s.Income.Enabled, f.s.Now = true, time.Now // ECON4's start row
	n := f.account("new@x.io", content.OwnAll)
	if n.EconEpoch != ResetEpoch {
		t.Errorf("a new account's marker: %d", n.EconEpoch)
	}
	n = f.update(n.UserID, func(x *store.Account) { x.Items[f.frost.CatalogID] = 1 }) // say, bought
	if got := f.s.economyReset(n); got.Items[f.frost.CatalogID] != 1 || got.PC != n.PC || len(f.ledger(n.UserID)) != 1 {
		t.Errorf("a new account was reset: %+v %v", got.Items, f.ledger(n.UserID))
	}

	// made under the economy before ECON7: a start row, the marker 0
	e := f.account("econ@x.io", content.OwnAll)
	e = f.update(e.UserID, func(x *store.Account) { x.EconEpoch = 0; x.Items[f.east.CatalogID] = 1 })
	got := f.s.economyReset(e)
	if got.EconEpoch != ResetEpoch || got.Items[f.east.CatalogID] != 1 || got.PC != e.PC || len(f.ledger(e.UserID)) != 1 ||
		!strings.Contains(f.log.String(), fmt.Sprintf("account %d: economy reset: made under the economy", e.UserID)) {
		t.Errorf("an account made under the economy: epoch %d, items %v, PC %d", got.EconEpoch, got.Items, got.PC)
	}

	// the switch off: an old account logs in and keeps everything
	old := f.oldAccount("old@x.io", 50, 3)
	f.s.Reset.Enabled = false
	if got := f.s.economyReset(old); !reflect.DeepEqual(got, old) || len(f.ledger(old.UserID)) != 0 {
		t.Errorf("the switch off changed the account")
	}
	// the economy off (dgserver refuses the start; the server checks again)
	off := newEcon2Fixture(t, false, true, "", "")
	off.s.Reset = DefaultEconomyReset()
	off.s.Reset.Enabled = true
	o := off.oldAccount("off@x.io", 50, 3)
	if got := off.s.economyReset(o); !reflect.DeepEqual(got, o) || len(off.ledger(o.UserID)) != 0 {
		t.Errorf("the economy off changed the account")
	}

	// an admin: reset, and still owns every cosmetic
	f.s.Reset.Enabled = true
	adm := f.oldAccount("admin@x.io", 0, 0)
	f.admin(adm.UserID)
	got = f.s.economyReset(adm)
	if rows := f.shippedCosmeticRows(got); !slices.Equal(rows, []string{"lantern"}) || got.PC != 1500 {
		t.Errorf("admin: rows %v, PC %d", rows, got.PC)
	}
	if items := f.items(adm.UserID); items[f.frost.CatalogID] != 1 || items[f.east.CatalogID] != 1 {
		t.Errorf("admin's ITEM %v", items)
	}
	if got.Settings[f.frostKey] != f.frostChoice || got.Settings["WARD"] != fmt.Sprint(f.east.CatalogID) {
		t.Errorf("admin's saved choices (still owned): %v", got.Settings)
	}
}

// Undo: the removed items come back from the ledger's reset rows (an admin row each); a second undo gives nothing; an
// item bought again since isn't given twice; the gift and the marker stay.
func TestEcon7Undo(t *testing.T) {
	f := newEcon7Fixture(t)
	a := f.oldAccount("undo@x.io", 10, 1)
	f.s.economyReset(a)
	back, err := f.s.UndoEconomyReset(a.UserID, "asked by the player")
	if err != nil || !slices.Equal(back, []uint32{f.frost.CatalogID, f.east.CatalogID}) && !slices.Equal(back, []uint32{f.east.CatalogID, f.frost.CatalogID}) {
		t.Fatalf("undo: %v %v", back, err)
	}
	stored, _ := f.s.Store.Account(a.UserID)
	if rows := f.shippedCosmeticRows(stored); !slices.Equal(rows, []string{"ember_frost", "lantern", "wardskin_east"}) ||
		stored.PC != 10+1530 || stored.EconEpoch != ResetEpoch {
		t.Errorf("after the undo: rows %v, PC %d, epoch %d", rows, stored.PC, stored.EconEpoch)
	}
	rows := f.ledger(a.UserID)
	for _, e := range rows[:2] {
		if e.Kind != store.LedgerAdmin || e.Currency != store.CurrencyItem || e.Delta != 1 || e.Balance != 1 ||
			e.Note != "undo of the economy reset: asked by the player" {
			t.Errorf("undo row %+v", e)
		}
	}
	if back, err := f.s.UndoEconomyReset(a.UserID, ""); err != nil || len(back) != 0 || len(f.ledger(a.UserID)) != len(rows) {
		t.Errorf("a second undo: %v %v", back, err)
	}
	if got := f.s.economyReset(stored); !reflect.DeepEqual(got.Items, stored.Items) {
		t.Error("the next login reset it again")
	}

	// only what is missing: one item bought back before the undo
	b := f.oldAccount("bought@x.io", 0, 0)
	f.s.economyReset(b)
	f.update(b.UserID, func(x *store.Account) { x.Items[f.frost.CatalogID] = 1 })
	if back, err := f.s.UndoEconomyReset(b.UserID, ""); err != nil || !slices.Equal(back, []uint32{f.east.CatalogID}) {
		t.Errorf("undo after a purchase: %v %v", back, err)
	}
	if back, err := f.s.UndoEconomyReset(999999, ""); err == nil || len(back) != 0 {
		t.Errorf("an unknown account: %v %v", back, err)
	}
}

// Through the login: an account that exists from an earlier login, made old by hand, is reset at its next login
// (after withhold, before the saved choices and the replies).
func TestEcon7AtLogin(t *testing.T) {
	f := newEcon7Fixture(t)
	st := store.New()
	setup := func(s *Server) {
		s.Store, s.Content, s.Economy, s.Policy, s.Reset = st, f.c, f.s.Economy, f.s.Policy, f.s.Reset
	}
	ps := newPipeSessionWith(t, setup)
	ps.login(0, "extendeddataupdate_notification")
	if log := ps.close(); strings.Contains(log, "economy reset") {
		t.Errorf("a new account was reset:\n%s", log)
	}
	if _, err := st.Update(store.FirstUserID, func(x *store.Account) {
		x.EconEpoch = 0
		x.Items[f.frost.CatalogID], x.Items[f.east.CatalogID] = 1, 1
		x.Settings["WARD"] = fmt.Sprint(f.east.CatalogID)
	}); err != nil {
		t.Fatal(err)
	}
	ps = newPipeSessionWith(t, setup)
	ps.login(0, "extendeddataupdate_notification")
	log := ps.close()
	if !strings.Contains(log, "economy reset: 2 skins and wards removed (ember_frost, wardskin_east); saved choices dropped: WARD=wardskin_east") {
		t.Errorf("login log:\n%s", log)
	}
	if a, _ := st.Account(store.FirstUserID); a.Items[f.frost.CatalogID] != 0 || a.EconEpoch != ResetEpoch || a.Settings["WARD"] != "" {
		t.Errorf("after the login: %v %d %v", a.Items, a.EconEpoch, a.Settings)
	}
}
