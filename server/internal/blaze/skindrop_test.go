package blaze

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
)

// seqRand returns its values in turn, then the last one again.
type seqRand struct {
	v []float64
	i int
}

func (r *seqRand) Float64() float64 {
	x := r.v[min(r.i, len(r.v)-1)]
	r.i++
	return x
}

// skinDropFixture is a logged-in session with the fixture content, its ward (the lantern) sold instead of always
// owned, the two made-up custom skins (fixture_ember sold for 900, fixture_ash held), the economy and its income on,
// and the skin drop's chance.
type skinDropFixture struct {
	ps                    *pipeSession
	s                     *Server
	lantern, frost, ember uint32
	now                   atomic.Int64
}

func newSkinDropFixture(t *testing.T, chance float64) *skinDropFixture {
	t.Helper()
	f := &skinDropFixture{}
	f.now.Store(testTime)
	f.ps = incomeSession(t, true, &f.now, func(s *Server) {
		c := s.Content
		for i := range c.Items {
			switch c.Items[i].Name {
			case "lantern":
				c.Items[i].Status = content.StatusNone
				f.lantern = c.Items[i].CatalogID
			case "ember_frost":
				f.frost = c.Items[i].CatalogID
			}
		}
		var shaper string
		for _, it := range c.Items {
			if it.ItemType == content.ItemShaper {
				shaper = it.Shaper
				break
			}
		}
		ember := content.CustomSkin{Name: "fixture_ember", Shaper: shaper, CatalogID: content.SkinCatalogID("fixture_ember"),
			Title: "Ember Fixture"}
		ash := content.CustomSkin{Name: "fixture_ash", Shaper: shaper, CatalogID: content.SkinCatalogID("fixture_ash"),
			Title: "Ash Fixture"}
		if err := c.AddCustomSkins([]content.CustomSkin{ember, ash}); err != nil {
			t.Fatal(err)
		}
		f.ember = ember.CatalogID
		sf, err := economy.ParseStoreFile(strings.NewReader("[custom]\nfixture_ember = 900\n"), "store.ini")
		if err != nil {
			t.Fatal(err)
		}
		if s.Economy, err = economy.Build(c, economy.Settings{On: true, File: sf}); err != nil {
			t.Fatal(err)
		}
		s.SkinDropChance = chance
		s.SkinTrust = MapTrust{All: true} // the client (no connection in these games) holds every custom skin
		s.Rand = fixedRand(0)             // every roll hits (draw 0 < any chance above 0), the pick takes the first
	})
	f.s = f.ps.srv
	t.Cleanup(func() { f.ps.close() })
	return f
}

// practice is a 12-minute practice game (k 0.5, a Bronze bag without items) with its ledger key.
func practice(ref string) progress.Game {
	return progress.Game{Descriptors: progress.DescSoloPractice, Seconds: 720, PaidMinutes: 12, Ref: ref}
}

// play stores one game for the first account, the skin drop read as persist reads it (no connection).
func (f *skinDropFixture) play(t *testing.T, g progress.Game, host *gmshost.Rewards) (store.Account, GameResult, error) {
	t.Helper()
	return f.s.applyGame(store.FirstUserID, g, nil, host, true, false, false, true,
		f.s.skinDropFor(store.FirstUserID, nil))
}

// itemRows are the account's ledger rows of items, newest first.
func itemRows(t *testing.T, s *Server) []store.LedgerEntry {
	t.Helper()
	var out []store.LedgerEntry
	for _, e := range ledgerOf(t, s, store.FirstUserID) {
		if e.Currency == store.CurrencyItem {
			out = append(out, e)
		}
	}
	return out
}

// Off: no chance, the economy off or its income off: nothing is read or drawn, and the rewards are the same.
func TestSkinDropOff(t *testing.T) {
	f := newSkinDropFixture(t, 0)
	if f.s.skinDropFor(store.FirstUserID, nil) != nil {
		t.Error("chance 0: the player was read")
	}
	f.s.SkinDropChance = 1
	tb := f.s.Economy
	f.s.Economy = economy.Off(f.s.Content)
	if f.s.skinDropFor(store.FirstUserID, nil) != nil {
		t.Error("the economy off: the player was read")
	}
	f.s.Economy = nil
	if f.s.skinDropOn() {
		t.Error("no economy table: on")
	}
	f.s.Economy = tb
	f.s.Income.Enabled = false
	if f.s.skinDropOn() {
		t.Error("the income off: on")
	}
	// a drop read while on finds the switch off at the grant: nothing
	f.s.Income.Enabled = true
	d := f.s.skinDropFor(store.FirstUserID, nil)
	f.s.SkinDropChance = 0
	r := &seqRand{v: []float64{0.5}}
	f.s.Rand = r
	_, res, err := f.s.applyGame(store.FirstUserID, practice("game r/1"), nil, nil, true, false, false, true, d)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rewards.Skin != 0 || len(res.Rewards.Items) != 0 || res.SkinDrop != "" || r.i != 1 {
		t.Errorf("off: skin %#x, items %v, %q, %d draws (the base roll only)", res.Rewards.Skin, res.Rewards.Items,
			res.SkinDrop, r.i)
	}
	if rows := itemRows(t, f.s); len(rows) != 0 {
		t.Errorf("off: item rows %+v", rows)
	}
}

// A ward drops into a practice game's empty bag: the item, the account's row, the ledger row with the game's key,
// the log text; then nothing is left to drop (no duplicate). Shaper skins (shipped and custom) never drop.
func TestSkinDropWard(t *testing.T) {
	f := newSkinDropFixture(t, 1)
	acct, res, err := f.play(t, practice("game r/1"), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := res.Rewards
	if r.Skin != f.lantern || len(r.Items) != 1 || r.Items[0] != (progress.Item{CatalogID: f.lantern}) ||
		acct.Items[f.lantern] != 1 {
		t.Fatalf("drop: skin %#x, items %v, row %d", r.Skin, r.Items, acct.Items[f.lantern])
	}
	if want := "lantern (0x10000008), one of 1 (chance 1 x k 0.5 = 0.5)"; res.SkinDrop != want {
		t.Errorf("log %q, want %q", res.SkinDrop, want)
	}
	rows := itemRows(t, f.s)
	if len(rows) != 1 || rows[0].Kind != store.LedgerReward || rows[0].Delta != 1 || rows[0].Balance != 1 ||
		rows[0].CatalogID != f.lantern || rows[0].Ref != "game r/1 skin" || rows[0].Note != "skin drop: "+res.SkinDrop {
		t.Errorf("ledger %+v", rows)
	}
	if w := toWire(r); len(w.Items) != 1 || w.Items[0].CatalogID != f.lantern || w.Items[0].Duplicate {
		t.Errorf("C1 04's items %+v", w.Items)
	}
	// the ward owned: Frost Ember and the sold custom skin are unowned but can't drop
	acct, res, err = f.play(t, practice("game r/2"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rewards.Skin != 0 || len(res.Rewards.Items) != 0 || acct.Items[f.lantern] != 1 ||
		!strings.HasPrefix(res.SkinDrop, "none: no skin left") {
		t.Errorf("nothing left: skin %#x, items %v, row %d, %q", res.Rewards.Skin, res.Rewards.Items,
			acct.Items[f.lantern], res.SkinDrop)
	}
	if rows := itemRows(t, f.s); len(rows) != 1 {
		t.Errorf("nothing left: item rows %+v", rows)
	}
}

// When: only a game that pays Waypoints (not left early, not under the minimum minutes); the chance times k.
func TestSkinDropChanceAndRule(t *testing.T) {
	f := newSkinDropFixture(t, 0.5)
	for _, tc := range []struct {
		name string
		g    progress.Game
		draw float64
		want bool
	}{
		{"left early", progress.Game{PaidMinutes: 30, FullRate: true, LeftEarly: true, Ref: "game r/1"}, 0, false},
		{"under 10 minutes", progress.Game{PaidMinutes: 9.5, FullRate: true, Ref: "game r/2"}, 0, false},
		{"no length seen", progress.Game{FullRate: true, Ref: "game r/3"}, 0, false},
		{"practice, k 0.5: 0.25, drawn 0.25", practice("game r/4"), 0.25, false},
		{"practice, k 0.5: 0.25, drawn 0.2", practice("game r/5"), 0.2, true},
	} {
		f.s.Rand = fixedRand(tc.draw)
		_, res, err := f.play(t, tc.g, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Rewards.Skin != 0; got != tc.want {
			t.Errorf("%s: dropped %v (%q)", tc.name, got, res.SkinDrop)
		}
	}
	// k 1 (humans on both teams in a game that counts): the chance as set
	f2 := newSkinDropFixture(t, 0.5)
	f2.s.Rand = &seqRand{v: []float64{0.5, 0.49, 0}}
	g := progress.Game{PaidMinutes: 20, Seconds: 1200, FullRate: true, Ref: "game r/1"}
	if _, res, err := f2.s.applyGame(store.FirstUserID, g, nil, nil, false, true, false, true,
		f2.s.skinDropFor(store.FirstUserID, nil)); err != nil || res.Rewards.Skin != f2.lantern ||
		!strings.Contains(res.SkinDrop, "chance 0.5 x k 1 = 0.5") {
		t.Errorf("k 1: %v, %#x, %q", err, res.Rewards.Skin, res.SkinDrop)
	}
}

// Who: an admin owns every cosmetic (nothing drops); with shaper skins allowed, a custom skin drops only to a client
// that holds it, a held one never, an owned one never; the pick is uniform over the candidates in content order.
func TestSkinDropEligibility(t *testing.T) {
	f := newSkinDropFixture(t, 1)
	f.s.dropShaperSkins = true
	f.s.Income.PracticeFactor = 1 // k 1: every roll hits, the draw picks
	frost, _ := f.s.Content.Item(f.frost)
	// candidates in content order: ember_frost, the lantern, fixture_ember (ghost_mist is testing-only, fixture_ash held)
	cands := func(d *skinDrop, a store.Account) []uint32 {
		owner := Owner{Account: a, Admin: d.admin, Access: f.s.SkinsFree}
		var out []uint32
		for _, it := range f.s.Economy.Droppable(owner.Holder(), func(it content.Item) bool {
			return f.s.droppableKind(it) && !(it.Custom && d.lack[strings.ToLower(it.Name)])
		}) {
			out = append(out, it.CatalogID)
		}
		return out
	}
	acct, _ := f.s.Store.Account(store.FirstUserID)
	all := f.s.skinDropFor(store.FirstUserID, nil)
	if got := cands(all, acct); len(got) != 3 || got[0] != f.frost || got[1] != f.lantern || got[2] != f.ember {
		t.Fatalf("a client holding every custom skin: %#x", got)
	}
	f.s.SkinTrust = MapTrust{} // a client the server can't ask: it holds no custom skin
	none := f.s.skinDropFor(store.FirstUserID, nil)
	if !none.lack["fixture_ember"] {
		t.Fatalf("the client's lacking skins %v", none.lack)
	}
	if got := cands(none, acct); len(got) != 2 || got[0] != f.frost || got[1] != f.lantern {
		t.Errorf("a client without the custom skins: %#x", got)
	}
	// the last third of the draw picks the custom skin when the client holds it, never when it doesn't
	f.s.Rand = fixedRand(0.9)
	_, res, err := f.s.applyGame(store.FirstUserID, practice("game r/1"), nil, nil, true, false, false, true, none)
	if err != nil || res.Rewards.Skin != f.lantern {
		t.Errorf("lacking: %v, %#x (%q)", err, res.Rewards.Skin, res.SkinDrop)
	}
	_, res, err = f.s.applyGame(store.FirstUserID, practice("game r/2"), nil, nil, true, false, false, true, all)
	if err != nil || res.Rewards.Skin != f.ember {
		t.Errorf("holding: %v, %#x (%q)", err, res.Rewards.Skin, res.SkinDrop)
	}
	f.s.Rand = fixedRand(0)
	_, res, err = f.s.applyGame(store.FirstUserID, practice("game r/3"), nil, nil, true, false, false, true, all)
	if err != nil || res.Rewards.Skin != frost.CatalogID {
		t.Errorf("the first: %v, %#x (%q)", err, res.Rewards.Skin, res.SkinDrop)
	}
	acct, _ = f.s.Store.Account(store.FirstUserID)
	if got := cands(all, acct); len(got) != 0 {
		t.Errorf("everything dropped once: %#x left", got)
	}
	// an admin: nothing (every cosmetic is its)
	if err := f.s.Store.SetRole(store.FirstUserID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	admin := f.s.skinDropFor(store.FirstUserID, nil)
	if !admin.admin {
		t.Fatal("the admin role not read")
	}
	if got := cands(admin, store.Account{Items: map[uint32]uint32{}}); len(got) != 0 {
		t.Errorf("an admin: %#x", got)
	}
}

// C1 04's four items: the skin first, the last ordinary item gives way; a host's proposal can't carry a cosmetic
// (it is dropped from it with the economy on), nor stop the server's drop.
func TestSkinDropItemsAndHost(t *testing.T) {
	f := newSkinDropFixture(t, 1)
	var perks []uint32
	for _, it := range f.s.Content.Items {
		if it.ItemType == content.ItemPerkShape || it.ItemType == content.ItemPerkGem {
			perks = append(perks, it.CatalogID)
		}
	}
	if len(perks) < 2 {
		t.Fatalf("fixture perks %v", perks)
	}
	host := &gmshost.Rewards{LootBag: 1, Destiny: 5, Items: []gmshost.RewardItem{{CatalogID: perks[0]},
		{CatalogID: f.lantern}, {CatalogID: perks[1]}, {CatalogID: perks[0]}, {CatalogID: perks[1]}}}
	acct, res, err := f.play(t, practice("game r/1"), host)
	if err != nil {
		t.Fatal(err)
	}
	items := res.Rewards.Items
	if len(items) != progress.MaxLootItems || items[0].CatalogID != f.lantern || items[1].CatalogID != perks[0] ||
		items[2].CatalogID != perks[1] || items[3].CatalogID != perks[0] {
		t.Errorf("items %+v", items)
	}
	if acct.Items[f.lantern] != 1 || res.Rewards.Destiny != 5 {
		t.Errorf("the ward's row %d (once: the host's copy dropped), Destiny %d", acct.Items[f.lantern], res.Rewards.Destiny)
	}
	// the economy off: a host's item stays as before
	f.s.Economy = economy.Off(f.s.Content)
	if !f.s.hostLootItem(f.lantern) {
		t.Error("economy off: the host's ward dropped")
	}
	f.s.Economy = nil
	if !f.s.hostLootItem(f.lantern) {
		t.Error("no economy table: the host's ward dropped")
	}
}

// A held reward (D8c, the karma vote) gets the skin at its grant, once: a second grant stores nothing, also when the
// game paid no Waypoints (the skin's own ledger key).
func TestSkinDropHeldOnce(t *testing.T) {
	f := newSkinDropFixture(t, 1)
	f.s.dropShaperSkins = true    // two candidates, so a second grant would find another
	f.s.Income.PerMinute = 0      // no Waypoints row: the skin's row alone keys the grant
	f.s.Income.PracticeFactor = 1 // k 1: the second grant's roll hits too
	s := f.s
	start := time.Unix(testTime, 0)
	hg := incomeGame(s, 3, gmshost.ModePvP, "1", start)
	f.now.Store(start.Add(30 * time.Minute).Unix())
	hg.persist(nil, gmshost.FinishGame{WinnerTeam: 2, DurationMs: 30 * 60000, Reason: "guardian"})
	if rows := itemRows(t, s); len(rows) != 0 {
		t.Fatalf("held: item rows at finishGame %+v", rows)
	}
	h := hg.held[store.FirstPersonaID]
	if h == nil {
		t.Fatal("no held rewards")
	}
	s.Rand = fixedRand(0)
	hg.grantHeld(nil, h, "the karma vote")
	acct, _ := s.Store.Account(store.FirstUserID)
	if acct.Items[f.frost] != 1 || acct.PC != DefaultStartPC {
		t.Fatalf("after the vote: Frost Ember %d, PC %d", acct.Items[f.frost], acct.PC)
	}
	s.Rand = fixedRand(0.9)
	hg.grantHeld(nil, h, "the host's end")
	again, _ := s.Store.Account(store.FirstUserID)
	if again.EC != acct.EC || len(again.Items) != len(acct.Items) || again.Items[f.ember] != 0 ||
		again.Items[f.lantern] != 0 {
		t.Errorf("a second grant: EC %d (was %d), items %v", again.EC, acct.EC, again.Items)
	}
	if rows := itemRows(t, s); len(rows) != 1 || rows[0].Ref != s.gameRef(3)+" skin" {
		t.Errorf("item rows %+v", rows)
	}
	if !strings.Contains(f.ps.log.String(), "skin drop: ember_frost \"Frost Ember\"") {
		t.Error("no skin drop line in the log")
	}
	_, _, _, err := s.applyRewards(store.FirstUserID, h.game, nil, s.skinDropFor(store.FirstUserID, nil))
	if !errors.Is(err, store.ErrLedgerDone) {
		t.Errorf("a third grant: %v, want ErrLedgerDone", err)
	}
}
