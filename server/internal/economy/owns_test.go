package economy

import (
	"reflect"
	"testing"

	"dawngate/server/internal/content"
)

// itemOf is the item with this catalogID in c (synthetic content has no index).
func itemOf(t *testing.T, c *content.Content, id uint32) content.Item {
	t.Helper()
	for _, it := range append(append([]content.Item(nil), c.Items...), c.Withheld...) {
		if it.CatalogID == id {
			return it
		}
	}
	t.Fatalf("no item %d", id)
	return content.Item{}
}

// ECON2 (R4.D3): every branch of the ownership rule, in its order, with the economy on and off.
func TestOwnershipRule(t *testing.T) {
	c := withCustom()
	on := build(t, c, Settings{On: true, File: parse(t, "Eastern Harmony = default\n")})
	off := Off(c)
	free := func(it content.Item) bool { return it.Name == "ember_coal" }
	lacking := func(it content.Item) bool { return it.Name == "ember_glow" }
	rows := map[uint32]uint32{idFrost: 1, idTestSkin: 1, idWithheld: 1, idShaper: 1, idEmber: 1}
	for _, tc := range []struct {
		name string
		tb   *Table
		h    Holder
		id   uint32
		want Why
	}{
		// 1. withheld: never, whatever the rows or the role
		{"withheld item with a row", on, Holder{Items: rows, Admin: true}, idWithheld, NotOwned},
		{"testing-only skin with a row", on, Holder{Items: rows, Admin: true}, idTestSkin, NotOwned},
		{"unknown id (a custom skin not loaded)", on, Holder{Items: map[uint32]uint32{999: 1}, Admin: true}, 999, NotOwned},
		// 2. the skin guard: a custom skin lacking in this game, also with a row, also for an admin
		{"lacking custom skin with a row", on, Holder{Items: rows, Admin: true, Lacking: lacking}, idEmber, NotOwned},
		{"lacking custom skin, off", off, Holder{Items: rows, Lacking: lacking}, idEmber, NotOwned},
		// 3. a row
		{"sold skin with a row", on, Holder{Items: rows}, idFrost, ByRow},
		{"custom skin with a row", on, Holder{Items: rows}, idEmber, ByRow},
		{"shaper with a row", on, Holder{Items: rows}, idShaper, ByRow},
		// 4. default
		{"store.ini default ward", on, Holder{}, idEast, ByDefault},
		{"announcer pack", on, Holder{}, idBold, ByDefault},
		{"the lantern", on, Holder{}, idLantern, ByDefault},
		{"every shipped skin, off", off, Holder{}, idAsh, ByDefault},
		{"a hidden skin, off", off, Holder{}, idPromo, ByDefault},
		// 5. admin: every cosmetic, shipped or custom, held or sold; not a shaper
		{"admin, sold skin", on, Holder{Admin: true}, idAsh, ByAdmin},
		{"admin, held skin", on, Holder{Admin: true}, idPromo, ByAdmin},
		{"admin, held ward", on, Holder{Admin: true}, idWaystone, ByAdmin},
		{"admin, custom skin", on, Holder{Admin: true}, idCoal, ByAdmin},
		{"admin, custom skin, off", off, Holder{Admin: true}, idCoal, ByAdmin},
		{"admin, shaper without a row", on, Holder{Admin: true}, idShaper, NotOwned},
		// 6. the custom-skin access (skins_free, local trust), never a shipped skin
		{"free custom skin", on, Holder{Covers: free}, idCoal, ByAccess},
		{"free custom skin, off", off, Holder{Covers: free}, idCoal, ByAccess},
		{"access covers no shipped skin", on, Holder{Covers: func(content.Item) bool { return true }}, idAsh, NotOwned},
		// 7. always owned, also a non-cosmetic
		{"nothing", on, Holder{}, idAsh, NotOwned},
		{"held skin", on, Holder{}, idPromo, NotOwned},
		{"held ward", on, Holder{}, idWaystone, NotOwned},
		{"custom skin, off, no access", off, Holder{}, idCoal, NotOwned},
		{"perk without a row", on, Holder{}, idPerk, NotOwned},
	} {
		it := content.Item{CatalogID: tc.id, ItemType: content.ItemShaperSkin, Custom: true}
		if tc.id != 999 {
			it = itemOf(t, c, tc.id)
		}
		if got := tc.tb.Ownership(tc.h, it); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
		if tc.tb.Owns(tc.h, it) != (tc.want != NotOwned) {
			t.Errorf("%s: Owns disagrees", tc.name)
		}
	}
	// an always-owned item that isn't a cosmetic (no such item in build 854; the rule keeps the status)
	odd := content.Item{CatalogID: idAvatar, ItemType: content.ItemPlayerAvatar, Status: content.StatusAlwaysOwned}
	if got := on.Ownership(Holder{}, odd); got != ByAlwaysOwn {
		t.Errorf("always owned avatar: %s", got)
	}
}

// ECON2: what the login's item list adds to the rows (cosmetics only, never a row twice), and the per-account catalog
// (a held item's offer only for its owners; the same version for all).
func TestOwnedByRuleAndCatalogFor(t *testing.T) {
	c := withCustom()
	on := build(t, c, Settings{On: true})
	ids := func(items []content.Item) []uint32 {
		var out []uint32
		for _, it := range items {
			out = append(out, it.CatalogID)
		}
		return out
	}
	if got := ids(on.OwnedByRule(c, Holder{})); !reflect.DeepEqual(got, []uint32{idLantern, idCurator, idBold}) {
		t.Errorf("a new account, on: %v", got)
	}
	if got := ids(on.OwnedByRule(c, Holder{Items: map[uint32]uint32{idLantern: 1}})); !reflect.DeepEqual(got, []uint32{idCurator, idBold}) {
		t.Errorf("a row isn't added twice: %v", got)
	}
	if got := ids(on.OwnedByRule(c, Holder{Admin: true})); !reflect.DeepEqual(got,
		[]uint32{idFrost, idAsh, idPromo, idLantern, idEast, idWaystone, idCurator, idBold, idEmber, idCoal}) {
		t.Errorf("an admin, on: %v", got)
	}
	if got := ids(Off(c).OwnedByRule(c, Holder{})); !reflect.DeepEqual(got,
		[]uint32{idFrost, idAsh, idPromo, idLantern, idEast, idWaystone, idCurator, idBold}) {
		t.Errorf("a new account, off: %v", got)
	}

	offerIDs := func(offers []Offer) map[uint32]bool {
		m := map[uint32]bool{}
		for _, o := range offers {
			m[o.CatalogID] = true
		}
		return m
	}
	player := offerIDs(on.CatalogFor(Holder{}))
	holder := offerIDs(on.CatalogFor(Holder{Items: map[uint32]uint32{idPromo: 1}}))
	admin := offerIDs(on.CatalogFor(Holder{Admin: true}))
	for _, id := range []uint32{idPromo, idWaystone, idEmber, idCoal} { // held: shipped and custom
		if player[id] {
			t.Errorf("a player has the held %d's offer", id)
		}
		if !admin[id] {
			t.Errorf("an admin lacks the held %d's offer", id)
		}
	}
	if !holder[idPromo] || holder[idWaystone] || !player[idFrost] || !player[idLantern] {
		t.Errorf("holder %v, player %v", holder, player)
	}
	if Version(on.CatalogFor(Holder{})) != on.Version() || Version(on.CatalogFor(Holder{Admin: true})) != on.Version() {
		t.Error("the version differs per account")
	}
	if off := Off(c); !reflect.DeepEqual(off.CatalogFor(Holder{}), off.Offers()) {
		t.Error("off: a player's catalog isn't everyone's")
	}
}
