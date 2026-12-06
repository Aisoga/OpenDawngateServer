package blaze

import (
	"sort"
	"strconv"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/store"
)

// Who owns a cosmetic (M36, ECON2): one rule,
// economy.Table.Ownership, read by every place that asks. Owner is one account as that rule sees it; the server builds
// it with ownerOf (the role from the store, the server's custom-skin access, and the skin guard's lacking skins of one
// game).
//
// The readers: ShaperContent (the roster createGame carries: the shapers' owned flag as before, the skins, the wards
// with the economy on, the saved skins), InventoryOf (getCompleteData's ITEM: the rows plus what the rule owns),
// getCatalog (a held item's offer only for its owners: CatalogFor), purchase (already owned), dropUnownedChoices
// (the saved choices at login, the economy on), and the admin page (ECON5: Ownership's reason per cosmetic).

// Owner is one account for the ownership rule.
type Owner struct {
	Account store.Account
	Admin   bool       // the account's role is admin (every cosmetic is its)
	Access  SkinAccess // the server's custom-skin access (SkinsFree), with the game's Lacking skins (the skin guard)
}

// Holder is the owner as economy.Table.Ownership takes it.
func (o Owner) Holder() economy.Holder {
	return economy.Holder{Items: o.Account.Items, Admin: o.Admin, Covers: o.Access.Owns, Lacking: o.Access.withheld}
}

// ownerOf is the account as the rule sees it: its role (one store read) and the server's access to the custom skins,
// with lacking (the skin guard's, of one game; nil outside a game).
func (s *Server) ownerOf(a store.Account, lacking map[string]bool) Owner {
	acc := s.SkinsFree
	acc.Lacking = lacking
	return Owner{Account: a, Admin: s.isAdmin(a.UserID), Access: acc}
}

// OwnsItem reports whether the server's rule gives the account this item (the admin page, ECON5; a store read for the
// role).
func (s *Server) OwnsItem(a store.Account, it content.Item) economy.Why {
	return s.econ().Ownership(s.ownerOf(a, nil).Holder(), it)
}

// EconomyTable is the server's effective economy (Economy, or the table of the economy off: never nil).
func (s *Server) EconomyTable() *economy.Table { return s.econ() }

// AccountHolder is the account as the ownership rule sees it outside a game: its rows, its role (a store read: call it
// outside a store transaction) and the server's custom-skin access (the admin page, ECON5).
func (s *Server) AccountHolder(a store.Account) economy.Holder { return s.ownerOf(a, nil).Holder() }

// UnownedChoices are the keys of a's saved choices of shipped cosmetics h doesn't own (unownedChoices; the admin page's
// revoke passes h with the account's rows as the revoke leaves them, inside its store transaction).
func (s *Server) UnownedChoices(a store.Account, h economy.Holder) []string {
	return unownedKeys(s.Content, s.econ(), h, a.Settings)
}

// savedChoice is the catalogID a saved choice names: SKIN_0x<default skin> = <skin>, WARD, ANNOUNCER (catalogIDs the
// client writes at EnterGame and preselects in the next shaper select); false for any
// other setting.
func savedChoice(key, value string) (uint32, bool) {
	k := strings.ToUpper(key)
	if !strings.HasPrefix(k, "SKIN_0X") && k != "WARD" && k != "ANNOUNCER" {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
	return uint32(id), err == nil
}

// unownedChoices are the keys of the account's saved choices that name a shipped cosmetic the owner doesn't own, in
// key order (ECON2, R4.D3). A custom skin's choice is never one: its ownership depends on the role, skins_free, the
// skin guard and whether its package loaded, so ShaperContent ignores it while it isn't owned and it stays for later.
// An id the content doesn't hold is left to withhold (a withheld item) or kept (another build's).
func unownedChoices(c *content.Content, t *economy.Table, o Owner) []string {
	return unownedKeys(c, t, o.Holder(), o.Account.Settings)
}

func unownedKeys(c *content.Content, t *economy.Table, h economy.Holder, settings map[string]string) []string {
	var keys []string
	for k, v := range settings {
		id, ok := savedChoice(k, v)
		if !ok {
			continue
		}
		it, known := c.Item(id)
		if !known || it.Custom || !it.Cosmetic() || t.Owns(h, it) {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// dropUnownedChoices drops, with the economy on, the saved choices of shipped cosmetics the account doesn't own (at
// login, after withhold), so the client preselects the default instead of an unowned ward or skin (ECON-R1 §3: its
// preselection asks only whether the item is visible). One log line; nothing changes at a second login, nor with the
// economy off (every shipped cosmetic is default then).
func (s *Server) dropUnownedChoices(acct store.Account) store.Account {
	t := s.econ()
	if s.Content.Empty() || !t.On() || s.Store == nil {
		return acct
	}
	o := s.ownerOf(acct, nil)
	if len(unownedChoices(s.Content, t, o)) == 0 {
		return acct
	}
	var names []string
	got, err := s.Store.Update(acct.UserID, func(a *store.Account) {
		o.Account = *a
		names = nil
		for _, k := range unownedChoices(s.Content, t, o) {
			id, _ := savedChoice(k, a.Settings[k])
			it, _ := s.Content.Item(id)
			names = append(names, k+"="+it.Name)
			delete(a.Settings, k)
		}
	})
	if err != nil {
		s.Log.Logf("blaze", "   (unowned saved choices: %v)", err)
		return acct
	}
	s.Log.Logf("blaze", "   account %d: saved choices of unowned items dropped: %s", got.UserID, strings.Join(names, ", "))
	return got
}
