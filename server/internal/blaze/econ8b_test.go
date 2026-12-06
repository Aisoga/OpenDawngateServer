package blaze

import (
	"fmt"
	"maps"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// ECON8b (econ8b_gone1d): the client asserts CollectionData.cpp 1103 when the server names a catalogID its copy has
// no collection item for. The saved choices a client gets leave out every id the content doesn't hold (a removed
// package's skin) and every custom skin the client lacks; the store keeps them.
func TestClientSettings(t *testing.T) {
	f := newEcon2Fixture(t, true, true, "", "")
	ember, ash := fmt.Sprint(f.ember.CatalogID), fmt.Sprint(f.ash.CatalogID)
	stored := map[string]string{f.frostKey: ember, "SKIN_0x1": ash, "SKIN_0x2": f.frostChoice, "SKIN_0x3": "346385966",
		"WARD": "4294967295", "ANNOUNCER": fmt.Sprint(f.herald.CatalogID), "LOADOUT_0x1": "1", "GameServerRegionId": "eu"}
	keep := maps.Clone(stored)
	lack := map[string]bool{"fixture_ash": true}
	got := clientSettings(f.c, lack, stored)
	want := map[string]string{f.frostKey: ember, "SKIN_0x2": f.frostChoice, "ANNOUNCER": fmt.Sprint(f.herald.CatalogID),
		"LOADOUT_0x1": "1", "GameServerRegionId": "eu"}
	if !maps.Equal(got, want) {
		t.Errorf("clientSettings:\n got %v\nwant %v", got, want)
	}
	if !maps.Equal(stored, keep) {
		t.Errorf("the stored settings changed: %v", stored)
	}
	if got := clientSettings(f.c, nil, map[string]string{"SKIN_0x2": f.frostChoice}); len(got) != 1 {
		t.Errorf("a shipped choice: %v", got)
	}
	if got := clientSettings(nil, lack, stored); !maps.Equal(got, stored) {
		t.Errorf("without content: %v", got)
	}
	if !clientKnows(f.c, lack, f.ember.CatalogID) || clientKnows(f.c, lack, f.ash.CatalogID) || clientKnows(f.c, nil, 346385966) ||
		!clientKnows(f.c, lack, f.frost.CatalogID) {
		t.Error("clientKnows")
	}
	offers := []Offer{{CatalogID: f.frost.CatalogID}, {CatalogID: f.ash.CatalogID}, {CatalogID: f.ember.CatalogID}}
	if got := clientOffers(f.c, lack, offers); len(got) != 2 || got[1].CatalogID != f.ember.CatalogID {
		t.Errorf("clientOffers: %v", got)
	}
	items := []GameItem{{CatalogID: f.frost.CatalogID}, {CatalogID: f.ash.CatalogID}}
	if got := clientGameItems(f.c, lack, items); len(got) != 1 || got[0].CatalogID != f.frost.CatalogID {
		t.Errorf("clientGameItems: %v", got)
	}
}

// The login's replies through the handlers (getCompleteData, getUserSettings, getCatalog, getGameItems) for an
// account that bought Ember (its row and its saved choice): a custom skin reaches the client only when the server has
// its package and the client holds it (the skin guard's knowledge: here --trust-skins all, or none for a direct
// client); also an admin's custom skins (owned by the rule) and a free one; nothing is removed from the store, and a
// client that lacks a sold custom skin can't buy it (no offer).
func TestClientNeverToldUnknownSkins(t *testing.T) {
	f := newEcon2Fixture(t, true, true, "[custom]\nfixture_ash = 900\n", "")
	gone := newEcon2Fixture(t, true, false, "[custom]\nfixture_ash = 900\n", "") // both packages removed
	emberID, ashID := int64(f.ember.CatalogID), int64(f.ash.CatalogID)
	for _, tc := range []struct {
		name       string
		c          *content.Content
		econ       *economy.Table
		trust      MapTrust
		free       SkinAccess
		admin      bool
		ember, ash bool // told: ember (the row), ash (sold: its offer; owned by the admin or free)
	}{
		{"holds both", f.c, f.s.Economy, MapTrust{All: true}, SkinAccess{}, false, true, true},
		{"a direct client holds none", f.c, f.s.Economy, MapTrust{}, SkinAccess{}, false, false, false},
		{"an admin holds both", f.c, f.s.Economy, MapTrust{All: true}, SkinAccess{}, true, true, true},
		{"an admin holds none", f.c, f.s.Economy, MapTrust{}, SkinAccess{}, true, false, false},
		{"free for everyone, held by none", f.c, f.s.Economy, MapTrust{}, SkinAccess{All: true}, false, false, false},
		{"the packages removed", gone.c, gone.s.Economy, MapTrust{All: true}, SkinAccess{}, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := store.New()
			ps := newPipeSessionWith(t, func(s *Server) {
				s.Store, s.Content, s.Economy, s.Policy, s.SkinTrust, s.SkinsFree = st, tc.c, tc.econ, f.s.Policy, tc.trust, tc.free
			})
			ps.login(0, "extendeddataupdate_notification")
			settings := map[string]string{f.frostKey: fmt.Sprint(emberID), "WARD": fmt.Sprint(f.lantern.CatalogID)}
			if _, err := st.Update(store.FirstUserID, func(a *store.Account) {
				a.Items[uint32(emberID)] = 1
				maps.Copy(a.Settings, settings)
			}); err != nil {
				t.Fatal(err)
			}
			if tc.admin {
				if err := st.SetRole(store.FirstUserID, store.RoleAdmin); err != nil {
					t.Fatal(err)
				}
			}
			told := func(what string, ids map[int64]bool) {
				t.Helper()
				if ids[emberID] != tc.ember || ids[ashID] != tc.ash {
					t.Errorf("%s: ember %v ash %v, want %v %v", what, ids[emberID], ids[ashID], tc.ember, tc.ash)
				}
				if !ids[int64(f.frost.CatalogID)] && what != "ITEM" {
					t.Errorf("%s: the shipped skin is missing", what)
				}
			}

			ps.send(ComponentBattlegroundsAccounts, CmdBGAGetCompleteData, 2, nil)
			body := decodeBytes(t, ps.next("getCompleteData").Payload)
			lf, _ := body.Get("LIST")
			ids := map[int64]bool{}
			for _, it := range structs(lf.Value.(*tdf.List).Items[0].(*tdf.Struct), "ITEM") {
				id, _ := it.Int("ITID")
				ids[id] = true
			}
			wantAsh := tc.ash && (tc.admin || tc.free.All) // ash in ITEM only when owned by the rule
			if ids[emberID] != tc.ember || ids[ashID] != wantAsh {
				t.Errorf("ITEM: ember %v ash %v, want %v %v", ids[emberID], ids[ashID], tc.ember, wantAsh)
			}

			want := map[string]string{"WARD": settings["WARD"]}
			if tc.ember {
				want[f.frostKey] = settings[f.frostKey]
			}
			ps.send(ComponentBattlegroundsAccounts, CmdBGAGetUserSettings, 3, nil)
			ps.expectPayload(ComponentBattlegroundsAccounts, CmdBGAGetUserSettings, fire.Reply, 3, GetUserSettingsReply(want))

			ps.send(ComponentBGEcommerce, CmdBGEGetCatalog, 4, nil)
			body = decodeBytes(t, ps.next("getCatalog").Payload)
			ids = map[int64]bool{}
			if cf, ok := body.Get("CATA"); ok {
				for _, o := range cf.Value.(*tdf.List).Items {
					if l, ok := o.(*tdf.Struct).Get("ITMI"); ok {
						for _, v := range l.Value.(*tdf.List).Items {
							ids[v.(int64)] = true
						}
					}
				}
			}
			told("CATA", ids)

			ps.send(ComponentBGEcommerce, CmdBGEGetGameItems, 5, nil)
			body = decodeBytes(t, ps.next("getGameItems").Payload)
			ids = map[int64]bool{}
			lf, _ = body.Get("ITMS")
			for _, it := range lf.Value.(*tdf.List).Items {
				id, _ := it.(*tdf.Struct).Int("ITID")
				ids[id] = true
			}
			// the game items describe every loaded item the client holds (not who owns it)
			if ids[emberID] != tc.ember || ids[ashID] != tc.ember {
				t.Errorf("ITMS: ember %v ash %v, want %v", ids[emberID], ids[ashID], tc.ember)
			}

			if !tc.ash && tc.c == f.c && !tc.admin && !tc.free.All {
				// a sold custom skin the client lacks: no offer, no purchase
				ps.send(ComponentBGEcommerce, CmdBGEPurchaseWithPC, 6, purchaseRequest(fmt.Sprint(ashID), uint32(ashID), 0,
					tc.econ.Version(), 1))
				ps.expectError(ComponentBGEcommerce, CmdBGEPurchaseWithPC, 6, ErrBGEProductNotFound)
			}
			ps.close()
			a, _ := st.Account(store.FirstUserID)
			if a.Items[uint32(emberID)] != 1 || a.Settings[f.frostKey] != settings[f.frostKey] {
				t.Errorf("the store changed: row %d, saved choice %q", a.Items[uint32(emberID)], a.Settings[f.frostKey])
			}
		})
	}
}
