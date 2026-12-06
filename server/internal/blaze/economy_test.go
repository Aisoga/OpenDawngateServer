package blaze

import (
	"encoding/hex"
	"fmt"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// econ1Store is the store file of tdf_golden.py's econ1_getcatalog_reply.
const econ1Store = "Frost Ember = 1200\n[custom]\nfixture_ember = 900\n"

// econ1Table is the skin-own fixture's content (two custom skins) under the economy with this store file.
func econ1Table(t *testing.T, f *skinOwnFixture, file string) *economy.Table {
	t.Helper()
	sf, err := economy.ParseStoreFile(strings.NewReader(file), "store.ini")
	if err != nil {
		t.Fatal(err)
	}
	tb, err := economy.Build(f.s.Content, economy.Settings{On: true, File: sf})
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

// ECON1: the catalog with the economy on, against tdf_golden.py's independent encoding (prices by store.ini, the
// held custom skin without a price, Waypoints only for cosmetics, VERS the table's hash); with the economy off the
// handler sends today's b7a bytes.
func TestEconomyCatalogGolden(t *testing.T) {
	g := golden.Load(t)
	f := newSkinOwnFixture(t)
	tb := econ1Table(t, f, econ1Store)
	if got, want := hex.EncodeToString(GetCatalogReply(tb.Version(), tb.Offers())), g.WriterCase(t, "econ1_getcatalog_reply").Hex; got != want {
		t.Errorf("econ1_getcatalog_reply\n got %s\nwant %s", got, want)
	}
	// through the handler (ECON2: one catalog per account): on, a new player's catalog lacks the held custom skin's
	// offer; an admin's (and a holder's) is the golden's; off (no table), the fixed catalog for everyone
	player := tb.CatalogFor(economy.Holder{})
	if len(player) != len(tb.Offers())-1 {
		t.Fatalf("a player's catalog: %d offers of %d", len(player), len(tb.Offers()))
	}
	for _, tc := range []struct {
		econ  *economy.Table
		admin bool
		want  []byte
	}{
		{tb, false, GetCatalogReply(tb.Version(), player)},
		{tb, true, GetCatalogReply(tb.Version(), tb.Offers())},
		{nil, false, GetCatalogReply(CatalogVersion, OffersOf(f.s.Content, nil))},
	} {
		ps := newPipeSessionWith(t, func(s *Server) {
			s.SkinTrust = MapTrust{All: true} // the client holds the custom skins (ECON8b)
			s.Content, s.Economy = f.s.Content, tc.econ
		})
		ps.login(0, "extendeddataupdate_notification")
		if tc.admin {
			if err := ps.srv.Store.SetRole(store.FirstUserID, store.RoleAdmin); err != nil {
				t.Fatal(err)
			}
		}
		ps.send(ComponentBGEcommerce, CmdBGEGetCatalog, 1, nil)
		ps.expectPayload(ComponentBGEcommerce, CmdBGEGetCatalog, fire.Reply, 1, tc.want)
		ps.close()
	}
	b7a := newB7aFixture(t)
	if hex.EncodeToString(GetCatalogReply(CatalogVersion, OffersOf(b7a.content, nil))) != g.WriterCase(t, "b7a_getcatalog_reply").Hex {
		t.Error("the economy off changed the b7a catalog")
	}
}

// ECON1 (R4.D5): every refusal of a purchase with the economy on, in its order, and a purchase that works.
func TestEconomyPurchases(t *testing.T) {
	f := newSkinOwnFixture(t)
	tb := econ1Table(t, f, econ1Store)
	var frost, mist, gem content.Item
	for _, it := range f.s.Content.Items {
		switch it.Name {
		case "ember_frost":
			frost = it
		case "ghost_mist":
			mist = it
		case "RedGem":
			gem = it
		}
	}
	ps := newPipeSessionWith(t, func(s *Server) {
		s.SkinTrust = MapTrust{All: true} // the client holds the custom skins (ECON8b)
		s.Content, s.Economy = f.s.Content, tb
		s.Policy = Policy{Owned: content.OwnStarter, StartEC: DefaultStartEC, StartPC: DefaultStartPC}
	})
	ps.login(0, "extendeddataupdate_notification")
	id := uint32(10)
	buy := func(paid bool, it uint32, vers string, cnt int64) {
		cmd := uint16(CmdBGEPurchaseWithEC)
		if paid {
			cmd = CmdBGEPurchaseWithPC
		}
		id++
		ps.send(ComponentBGEcommerce, cmd, id, purchaseRequest(fmt.Sprint(it), it, 0, vers, cnt))
	}
	refused := func(paid bool, it uint32, vers string, cnt int64, code uint16) {
		t.Helper()
		buy(paid, it, vers, cnt)
		cmd := uint16(CmdBGEPurchaseWithEC)
		if paid {
			cmd = CmdBGEPurchaseWithPC
		}
		ps.expectError(ComponentBGEcommerce, cmd, id, code)
	}
	v := tb.Version()
	refused(true, frost.CatalogID, CatalogVersion, 1, ErrBGEBadVersion)     // a catalog of the economy off
	refused(true, 12345, v, 1, ErrBGEProductNotFound)                       // unknown
	refused(true, mist.CatalogID, v, 1, ErrBGEProductNotFound)              // testing-only: withheld
	refused(true, f.ash.CatalogID, v, 1, ErrBGEProductNotFound)             // held: no offer for a non-holder (ECON2)
	refused(false, frost.CatalogID, v, 1, ErrBGEPaymentMethodUnavailable)   // Destiny for a cosmetic
	refused(false, f.ember.CatalogID, v, 1, ErrBGEPaymentMethodUnavailable) // the same for a sold custom skin
	refused(true, frost.CatalogID, v, 2, ErrBGEInvalidItem)                 // a cosmetic is bought once
	buy(true, frost.CatalogID, v, 1)                                        // 1200 of 1000: too little
	ps.expectError(ComponentBGEcommerce, CmdBGEPurchaseWithPC, id, ErrBGEInsufficientFunds)
	if _, err := ps.srv.Store.Update(store.FirstUserID, func(a *store.Account) { a.PC = 2000 }); err != nil {
		t.Fatal(err)
	}
	buy(true, frost.CatalogID, v, 1)
	reply := ps.next("purchase reply")
	body, err := tdf.Decode(reply.Payload)
	if err != nil || reply.Type != fire.Reply {
		t.Fatalf("purchase: %s %v", reply.Type, err)
	}
	if pc, _ := body.Int("PCBL"); pc != 800 {
		t.Errorf("PCBL %d, want 800", pc)
	}
	refused(true, frost.CatalogID, v, 1, ErrBGEInvalidItem) // already owned (the row)
	if _, err := ps.srv.Store.Update(store.FirstUserID, func(a *store.Account) { a.Items[f.ash.CatalogID] = 1 }); err != nil {
		t.Fatal(err)
	}
	refused(true, f.ash.CatalogID, v, 1, ErrBGEPaymentMethodUnavailable) // held, its holder: the offer has no price
	refused(true, f.ember.CatalogID, v, 1, ErrBGEInsufficientFunds)      // 900 of 800
	buy(false, gem.CatalogID, v, 1)                                      // not a cosmetic: Destiny as before
	if r := ps.next("gem purchase"); r.Type != fire.Reply {
		t.Errorf("gem: %s error %#x", r.Type, r.Error)
	}
	if err := ps.srv.Store.SetRole(store.FirstUserID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	refused(true, f.ember.CatalogID, v, 1, ErrBGEInvalidItem) // an admin owns every cosmetic (before the balance)
	log := ps.close()
	for _, w := range []string{"has no PC price (held)", "a cosmetic is bought once", "an admin owns every cosmetic",
		"bought ember_frost (0x10000004) x1 for 1200 PC; PC 800 left"} {
		if !strings.Contains(log, w) {
			t.Errorf("no %q in the log", w)
		}
	}
}

// ECON1: a default cosmetic (store.ini, skins_free for a custom skin, alwaysOwned) has an offer without a price: 0x18.
func TestEconomyDefaultNotSold(t *testing.T) {
	f := newSkinOwnFixture(t)
	sf, _ := economy.ParseStoreFile(strings.NewReader("Frost Ember = default\n"), "store.ini")
	tb, err := economy.Build(f.s.Content, economy.Settings{On: true, File: sf, Free: map[string]bool{"fixture_ash": true}})
	if err != nil {
		t.Fatal(err)
	}
	ps := newPipeSessionWith(t, func(s *Server) {
		s.SkinTrust = MapTrust{All: true} // the client holds the custom skins (ECON8b)
		s.Content, s.Economy = f.s.Content, tb
		s.Policy = Policy{Owned: content.OwnStarter, StartEC: DefaultStartEC, StartPC: DefaultStartPC}
	})
	ps.login(0, "extendeddataupdate_notification")
	frost := uint32(0x10000004)
	// store.ini, skins_free, The Lantern (alwaysOwned)
	for i, it := range []uint32{frost, f.ash.CatalogID, 0x10000008} {
		ps.send(ComponentBGEcommerce, CmdBGEPurchaseWithPC, uint32(10+i), purchaseRequest(fmt.Sprint(it), it, 0, tb.Version(), 1))
		ps.expectError(ComponentBGEcommerce, CmdBGEPurchaseWithPC, uint32(10+i), ErrBGEPaymentMethodUnavailable)
	}
	if log := ps.close(); !strings.Contains(log, "(default)") || strings.Contains(log, "bought") {
		t.Errorf("log:\n%s", log)
	}
}
