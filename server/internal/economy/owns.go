package economy

import "dawngate/server/internal/content"

// The ownership rule (M36, ECON2): the one answer
// to "does this account own this item", used by every reader of the server (the shaper select roster createGame
// carries, the login's item list, the per-account catalog, the purchase's "already owned" check, the saved choices
// at login, and the admin page).
//
// In this order:
//  1. withheld (testing-only, content.withheldItems, an id the content doesn't hold: a custom skin whose package
//     isn't loaded) → not owned, whatever the inventory says (its row stays, dormant);
//  2. a custom skin the skin guard withholds in this game (Holder.Lacking) → not owned there;
//  3. an inventory row (items) → owned;
//  4. state default (every shipped cosmetic with the economy off; The Lantern, the announcer packs, store.ini's
//     default lines and skins_free's custom skins with it on) → owned;
//  5. the admin role → owned, for every cosmetic, shipped or custom (the held admin-only test skins);
//  6. a custom skin the server's access covers (--skins-free, --local-trust: Holder.Covers) → owned;
//  7. specialStatus alwaysOwned → owned (also for an item that isn't a cosmetic, as before).
//
// Shapers, perk shapes, gems, the loadout page and avatars are not cosmetics: only 3 and 7 apply to them, as before
// the economy (shapers stay free through the --owned policy's rows).

// Holder is what the rule knows about one account.
type Holder struct {
	Items map[uint32]uint32 // the inventory rows (store table items)
	Admin bool              // the admin role
	// Covers reports whether the server's access to the custom skins covers this one (--skins-free, --local-trust);
	// nil = none.
	Covers func(content.Item) bool
	// Lacking reports whether the skin guard withholds this custom skin in one game (a client of the game doesn't hold
	// it); nil = none (outside a game).
	Lacking func(content.Item) bool
}

// Why is the reason an account owns an item (or doesn't).
type Why int

const (
	NotOwned    Why = iota // none of the rules
	ByRow                  // an inventory row: a purchase, an admin's grant, an older account's grant
	ByDefault              // the item's state is default
	ByAdmin                // the account is an admin (every cosmetic)
	ByAccess               // a custom skin the server's access covers (skins_free, local trust)
	ByAlwaysOwn            // specialStatus alwaysOwned
)

func (w Why) String() string {
	switch w {
	case NotOwned:
		return "not owned"
	case ByRow:
		return "owned"
	case ByDefault:
		return "owned (default)"
	case ByAdmin:
		return "owned (admin)"
	case ByAccess:
		return "owned (free)"
	case ByAlwaysOwn:
		return "owned (always owned)"
	}
	return "Why(?)"
}

// Ownership is the rule: why the holder owns the item, NotOwned if it doesn't.
func (t *Table) Ownership(h Holder, it content.Item) Why {
	st := t.State(it.CatalogID)
	switch {
	case st == Withheld:
		return NotOwned
	case it.Custom && h.Lacking != nil && h.Lacking(it):
		return NotOwned
	case h.Items[it.CatalogID] > 0:
		return ByRow
	case st == Default:
		return ByDefault
	case h.Admin && Cosmetic(it):
		return ByAdmin
	case it.Custom && h.Covers != nil && h.Covers(it):
		return ByAccess
	case it.Status == content.StatusAlwaysOwned:
		return ByAlwaysOwn
	}
	return NotOwned
}

// Owns reports whether the holder owns the item (Ownership is not NotOwned).
func (t *Table) Owns(h Holder, it content.Item) bool { return t.Ownership(h, it) != NotOwned }

// OwnedByRule are the cosmetics of the content the holder owns without an inventory row (default, admin, a free
// custom skin, always owned), in content order: what the login's item list adds to the rows.
func (t *Table) OwnedByRule(c *content.Content, h Holder) []content.Item {
	var out []content.Item
	for _, it := range c.Items {
		if !Cosmetic(it) || h.Items[it.CatalogID] > 0 {
			continue
		}
		if t.Owns(h, it) {
			out = append(out, it)
		}
	}
	return out
}

// CatalogFor is the holder's catalog (OffersFor with the rule): a held item's offer (without a price) only for its
// owners (its holders by row, the admins), every other offer for everyone; the same Version for all.
func (t *Table) CatalogFor(h Holder) []Offer {
	return t.OffersFor(func(id uint32) bool {
		e, ok := t.Entry(id) // a held offer is always a cosmetic's
		return ok && t.Owns(h, e.Item)
	})
}
