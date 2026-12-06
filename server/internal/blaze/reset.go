package blaze

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/store"
)

// The economy reset with a Waypoints gift (M36, ECON7): the operator's one-time switch for a server updated to the skin
// economy. Accounts made before it hold an inventory row for every shipped skin and ward (the old --owned all grant),
// so they still own everything; with the switch on, each such account is reset at its next login, once:
//   - its rows of every shipped shaper skin and ward skin whose state isn't default (sold and held ones, the
//     promotional wards too) are removed; custom skins' rows (an admin granted those), shapers, perk shapes, gems,
//     pages, avatars, announcer packs, Destiny and the rows of default items stay;
//   - the saved choices that are then unowned are dropped (unownedChoices), so shaper select falls back to the default;
//   - the gift is added to the Waypoints the account already has: Gift + PerGame × its finished games in the match
//     history (store.FinishedGames: every kind of game played to the end, practice too), at most GamesCap for the games;
//   - its marker (accounts.econ_epoch) becomes ResetEpoch, so it never runs again;
//   - the ledger gets a "reset" row per removed item (currency item, delta −count) and one for the gift (currency
//     waypoints, Ref ResetRef: a second gift fails with store.ErrLedgerDone).
//
// All of it is one store update (one transaction). Never reset: an account made while the economy is on (grant sets
// its marker; one made under the economy before ECON7 is known by its start balance's ledger row and only marked), and
// one already reset. An admin is reset like anyone (and still owns every cosmetic by its role). Nothing happens with the
// switch off, and nothing runs over all accounts at the start: only a login resets. UndoEconomyReset grants the
// removed items back from the ledger.

// EconomyReset is the reset's settings (dgserver --economy-reset, --economy-reset-gift, --economy-reset-gift-per-game,
// --economy-reset-gift-games-cap).
type EconomyReset struct {
	Enabled  bool   // the operator's switch (only with the economy on)
	Gift     uint32 // the flat part of the gift, in Waypoints
	PerGame  uint32 // Waypoints per finished game in the match history
	GamesCap uint32 // the most the per-game part pays
}

// The reset's defaults (the plan's numbers, 2026-12-06).
const (
	DefaultResetGift     = 1500
	DefaultResetPerGame  = 30
	DefaultResetGamesCap = 3000
)

// DefaultEconomyReset is the switch off, with the default gift.
func DefaultEconomyReset() EconomyReset {
	return EconomyReset{Gift: DefaultResetGift, PerGame: DefaultResetPerGame, GamesCap: DefaultResetGamesCap}
}

// GiftFor is the gift of an account with this many finished games: Gift + min(PerGame × games, GamesCap), at most
// the largest balance.
func (r EconomyReset) GiftFor(games int) uint32 {
	perGame := uint64(r.PerGame) * uint64(max(games, 0))
	return uint32(min(uint64(r.Gift)+min(perGame, uint64(r.GamesCap)), math.MaxUint32))
}

// Describe is the start-up line's text of the reset.
func (r EconomyReset) Describe() string {
	gift := fmt.Sprintf("%d Waypoints + %d for each finished game (at most %d for the games)", r.Gift, r.PerGame, r.GamesCap)
	if !r.Enabled {
		return "off: accounts made before the economy keep their skins and wards (--economy-reset switches it on; its gift: " + gift + ")"
	}
	return "ON: at its next login, once, an account made before the economy loses its shipped skins and wards that " +
		"aren't everyone's and gets " + gift
}

// ResetEpoch is the reset's marker (store.Account.EconEpoch): an account at it is never reset. New accounts get it
// while the economy is on (grant).
const ResetEpoch = 1

// ResetRef is the gift's ledger ref (kind reset): once per account.
const ResetRef = "epoch 1"

// resetRemoves reports whether a reset takes the item's row: a shipped shaper skin or ward skin whose state isn't
// default (sold, held, or testing-only). An id the content doesn't hold stays (withhold handles a withheld one).
func resetRemoves(c *content.Content, t *economy.Table, id uint32) (content.Item, bool) {
	it, ok := c.Item(id)
	if !ok || it.Custom || (it.ItemType != content.ItemShaperSkin && it.ItemType != content.ItemWardSkin) {
		return it, false
	}
	return it, t.State(id) != economy.Default
}

// resetDone is what one reset did.
type resetDone struct {
	Removed []string // the removed items' names, by catalogID
	Choices []string // the dropped saved choices, KEY=name
	Before  uint32   // the Waypoints before the gift
	Gift    uint32
}

// resetFrom resets a (in a store update): the rows, the saved choices, the gift, the marker and the ledger rows. o is
// the account's owner (role and access; its Account is set here).
func resetFrom(a *store.Account, c *content.Content, t *economy.Table, o Owner, gift uint32) resetDone {
	var d resetDone
	ids := make([]uint32, 0, len(a.Items))
	for id := range a.Items {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	for _, id := range ids {
		it, remove := resetRemoves(c, t, id)
		if !remove {
			continue
		}
		n := a.Items[id]
		delete(a.Items, id)
		d.Removed = append(d.Removed, it.Name)
		a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerReset, Currency: store.CurrencyItem,
			Delta: -int64(max(n, 1)), CatalogID: id, Note: "economy reset: " + it.Name})
	}
	o.Account = *a
	for _, k := range unownedChoices(c, t, o) {
		id, _ := savedChoice(k, a.Settings[k])
		it, _ := c.Item(id)
		d.Choices = append(d.Choices, k+"="+it.Name)
		delete(a.Settings, k)
	}
	d.Before = a.PC
	d.Gift = uint32(min(uint64(a.PC)+uint64(gift), math.MaxUint32) - uint64(a.PC))
	a.PC += d.Gift
	a.EconEpoch = ResetEpoch
	a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerReset, Currency: store.CurrencyWaypoints,
		Delta: int64(d.Gift), Ref: ResetRef, Note: "economy reset gift"})
	return d
}

// economyReset runs the reset for an account at its login (after withhold, before dropUnownedChoices), once; any
// other account is returned as it is. A store error leaves the account unchanged (the next login tries again).
func (s *Server) economyReset(acct store.Account) store.Account {
	t := s.econ()
	if !s.Reset.Enabled || !t.On() || s.Content.Empty() || s.Store == nil || acct.EconEpoch >= ResetEpoch {
		return acct
	}
	// made under the economy before grant set the marker: its start balance's row says so (ECON4)
	made, err := s.Store.LedgerHas(acct.UserID, store.LedgerStart, StartRef)
	if err != nil {
		s.Log.Logf("blaze", "   (economy reset: %v)", err)
		return acct
	}
	if made {
		return s.markReset(acct, "made under the economy (its start balance), not reset")
	}
	games, err := s.Store.FinishedGames(acct.UserID)
	if err != nil {
		s.Log.Logf("blaze", "   (economy reset: the finished games: %v)", err)
		return acct
	}
	gift := s.Reset.GiftFor(games)
	o := s.ownerOf(acct, nil)
	var d resetDone
	var skipped bool
	got, err := s.Store.Update(acct.UserID, func(a *store.Account) {
		d, skipped = resetDone{}, a.EconEpoch >= ResetEpoch // another login of the account reset it first
		if !skipped {
			d = resetFrom(a, s.Content, t, o, gift)
		}
	})
	if errors.Is(err, store.ErrLedgerDone) { // the gift was paid before (a marker set back by hand): only the marker
		return s.markReset(acct, "already given its reset gift (the ledger), not reset again")
	}
	if err != nil {
		s.Log.Logf("blaze", "   (economy reset: %v)", err)
		return acct
	}
	if skipped {
		return got
	}
	removed, choices := "none", "none"
	if len(d.Removed) > 0 {
		removed = strings.Join(d.Removed, ", ")
	}
	if len(d.Choices) > 0 {
		choices = strings.Join(d.Choices, ", ")
	}
	s.Log.Logf("blaze", "   account %d: economy reset: %d skins and wards removed (%s); saved choices dropped: %s; "+
		"Waypoints %d + gift %d (%d finished games) = %d", got.UserID, len(d.Removed), removed, choices, d.Before, d.Gift,
		games, got.PC)
	return got
}

// markReset sets an account's marker without resetting it, with a log line why.
func (s *Server) markReset(acct store.Account, why string) store.Account {
	got, err := s.Store.Update(acct.UserID, func(a *store.Account) { a.EconEpoch = max(a.EconEpoch, ResetEpoch) })
	if err != nil {
		s.Log.Logf("blaze", "   (economy reset: %v)", err)
		return acct
	}
	s.Log.Logf("blaze", "   account %d: economy reset: %s", got.UserID, why)
	return got
}

// UndoEconomyReset grants an account back the items its economy reset removed (the ledger's reset rows of currency
// item), in one store update with a ledger row "admin" per item given back (Note: "undo of the economy reset" and
// note, the admin's reason). An item the account holds again (bought, granted, or given back before) is skipped, so a
// second undo gives nothing. The gift and the marker stay (the account isn't reset again), and the dropped saved
// choices aren't restored (the player picks again). It returns the catalogIDs given back, in order.
func (s *Server) UndoEconomyReset(userID int64, note string) ([]uint32, error) {
	if s.Store == nil {
		return nil, errors.New("no account store")
	}
	want := map[uint32]uint32{}
	for before := int64(0); ; {
		rows, err := s.Store.Ledger(userID, before, store.MaxMatchPage)
		if err != nil {
			return nil, err
		}
		for _, e := range rows {
			if e.Kind == store.LedgerReset && e.Currency == store.CurrencyItem && e.Delta < 0 && e.CatalogID != 0 {
				want[e.CatalogID] = max(want[e.CatalogID], uint32(min(-e.Delta, math.MaxUint32)))
			}
		}
		if len(rows) < store.MaxMatchPage {
			break
		}
		before = rows[len(rows)-1].ID
	}
	ids := make([]uint32, 0, len(want))
	for id := range want {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	why := "undo of the economy reset"
	if note = strings.TrimSpace(note); note != "" {
		why += ": " + note
	}
	var back []uint32
	_, err := s.Store.Update(userID, func(a *store.Account) {
		back = nil
		for _, id := range ids {
			if have := a.Items[id]; have < want[id] {
				a.Items[id] = want[id]
				back = append(back, id)
				a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerAdmin, Currency: store.CurrencyItem,
					Delta: int64(want[id] - have), CatalogID: id, Note: why})
			}
		}
	})
	if err != nil {
		return nil, err
	}
	if s.Log != nil {
		s.Log.Logf("blaze", "   account %d: economy reset undone: %d items given back", userID, len(back))
	}
	return back, nil
}
