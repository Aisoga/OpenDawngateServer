package blaze

import (
	"fmt"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
)

// The skin drop (our own rule; the operator's chance, dgserver --skin-drop-chance): with the skin economy and its
// Waypoints income on, a game that pays a player Waypoints (progress.WaypointRules.Eligible: finished, not left early,
// at least the minimum minutes; the daily cap doesn't matter) drops, with the chance × the game's income factor k, one
// cosmetic the server sells (a price in Waypoints) that the account doesn't own (economy.Table.Droppable): never a
// default, held or withheld item, never a duplicate. The pick among them is uniform; at most one per game and player.
//
//   - Which kinds: ward skins only. Build 854's reward reveal (GameEndRewardsUI_AddLootItem 0x0043A7E0) shows a loot
//     row by the item's collection type; a ward (type 5) takes the generic branch (name, description and icon from its
//     collection item), but a shaper skin (type 1) only asserts "We are trying to drop a skin from a loot bag and
//     haven't done the work to display it in the rewards ui yet" (GameEndRewardsUI.cpp line 821) after adding an
//     empty row. So shaper skins, shipped or custom, stay out (dropShaperSkins, off) until the client can show one.
//   - A custom skin (when shaper skins drop) only to a player whose client holds its files in the server's version
//     (clientLacks, the skin guard's knowledge): a catalogID the client's copy has no item for asserts in its
//     Collection lookups (ECON8b's defect).
//   - The skin goes first among C1 04's items (at most four: the last ordinary item gives way), so the client adds it
//     to its inventory at once (GameOverState_OnRewards 0x00543A80), also in a game whose bag has no items. It is
//     granted in grantRewards's store update with the rewards, with a ledger row (reward, the item +1) whose ref is the
//     game's key and " skin", so a held reward granted twice (D8c) can't give it twice.
//   - The server decides it alone: a host's own rewards never carry a cosmetic (grantRewards drops them).

// DefaultSkinDropChance is dgserver's --skin-drop-chance default (a Server's zero value is off).
const DefaultSkinDropChance = progress.DefaultSkinDropChance

// skinDropRefSuffix makes the skin's ledger row's ref: the game's key (the Waypoints row's ref) and this. A ref of its
// own, since the ledger allows one row per account, kind and ref.
const skinDropRefSuffix = " skin"

// skinDrop is what the skin drop knows of the receiving player besides its account, read before the store update:
// the role (a store read) and the custom skins its client doesn't hold in the server's version (lower-case names).
type skinDrop struct {
	admin bool
	lack  map[string]bool
}

// skinDropOn reports whether games can drop skins: a chance above 0, the economy on with its income.
func (s *Server) skinDropOn() bool {
	return s.SkinDropChance > 0 && s.Income.Enabled && s.Economy != nil && s.Economy.On()
}

// skinDropFor reads a finished game's player for the skin drop (c its Blaze connection; nil = none, which holds no
// custom skin unless --trust-skins all); nil when the drop is off.
func (s *Server) skinDropFor(userID int64, c *Conn) *skinDrop {
	if !s.skinDropOn() {
		return nil
	}
	return &skinDrop{admin: s.isAdmin(userID), lack: s.clientLacks(c)}
}

// droppableKind reports whether the client can show this kind of item in the reward reveal (above).
func (s *Server) droppableKind(it content.Item) bool {
	switch it.ItemType {
	case content.ItemWardSkin:
		return true
	case content.ItemShaperSkin:
		return s.dropShaperSkins
	}
	return false
}

// dropSkin decides a game's skin drop for the account and adds it to r and the account with its ledger row
// (grantRewards, inside the store update; r's items already decided). It returns the log text: "" when nothing was
// rolled or the roll missed.
func (s *Server) dropSkin(a *store.Account, g progress.Game, r *progress.Rewards, d *skinDrop) string {
	if d == nil || !s.skinDropOn() || !s.Income.Eligible(g) {
		return ""
	}
	k := s.Income.K(g)
	p := progress.SkinDropChance(s.SkinDropChance, k)
	if !progress.RollSkinDrop(p, s.random()) {
		return ""
	}
	chance := fmt.Sprintf("chance %g x k %g = %g", s.SkinDropChance, k, p)
	owner := Owner{Account: *a, Admin: d.admin, Access: s.SkinsFree}
	owner.Access.Lacking = nil // the account's own ownership, not one game's skin guard
	cands := s.Economy.Droppable(owner.Holder(), func(it content.Item) bool {
		return s.droppableKind(it) && !(it.Custom && d.lack[strings.ToLower(it.Name)])
	})
	i, ok := progress.PickSkin(len(cands), s.random())
	if !ok {
		return fmt.Sprintf("none: no skin left that is sold, can drop and isn't owned (%s)", chance)
	}
	it := cands[i]
	r.Items, r.CC = progress.WithSkin(r.Items, it.CatalogID)
	r.Skin = it.CatalogID
	text := fmt.Sprintf("%s (%#x), one of %d (%s)", itemLabel(it), it.CatalogID, len(cands), chance)
	ref := ""
	if g.Ref != "" {
		ref = g.Ref + skinDropRefSuffix
	}
	// the item itself is counted by grantRewards's loop over r.Items (the skin is no duplicate: not owned); the row
	// records it with the balance after the update
	a.NewLedger = append(a.NewLedger, store.LedgerEntry{Time: s.Now(), Kind: store.LedgerReward,
		Currency: store.CurrencyItem, Delta: 1, CatalogID: it.CatalogID, Ref: ref, Note: "skin drop: " + text})
	return text
}

// itemLabel is an item's name and, when it has one, its title, for the log.
func itemLabel(it content.Item) string {
	if it.Title != "" && it.Title != it.Name {
		return fmt.Sprintf("%s %q", it.Name, it.Title)
	}
	return it.Name
}

// hostLootItem reports whether a host's own reward item (playerFinish.rewards) may be kept: with the economy on, never
// a cosmetic (a skin drop is the server's alone).
func (s *Server) hostLootItem(id uint32) bool {
	if s.Economy == nil || !s.Economy.On() || s.Content == nil {
		return true
	}
	it, ok := s.Content.Item(id)
	return !ok || !it.Cosmetic()
}
