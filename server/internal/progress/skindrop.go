package progress

import "math"

// The skin drop (our own rule, not the original's): with the skin economy on, a game that pays a player Waypoints
// (WaypointRules.Eligible) gives that player, with a small chance, one cosmetic the server sells and the account
// doesn't own, as an extra item of the post-game's loot. The chance is the operator's (dgserver --skin-drop-chance,
// DefaultSkinDropChance) times the game's income factor k (WaypointRules.K: 1, or the practice factor for a practice,
// bots, unrated or rules game). The candidates are the caller's (economy.Table.Droppable); the pick among them is
// uniform. At most one per game and player.

// DefaultSkinDropChance is a game's chance of a skin drop at k = 1 (dgserver's default).
const DefaultSkinDropChance = 0.02

// SkinDropChance is one game's chance: chance × k, within 0 to 1 (0 for a chance or k that isn't a number).
func SkinDropChance(chance, k float64) float64 {
	p := chance * k
	if math.IsNaN(p) || p <= 0 {
		return 0
	}
	return min(p, 1)
}

// RollSkinDrop decides whether a game with this chance drops a skin: one draw of rnd (none for a chance of 0, so a
// server with the drop off draws nothing).
func RollSkinDrop(chance float64, rnd Rand) bool {
	if chance <= 0 {
		return false
	}
	return chance >= 1 || rnd.Float64() < chance
}

// PickSkin draws one of n candidates (uniform; one draw of rnd); false when there are none.
func PickSkin(n int, rnd Rand) (int, bool) {
	if n <= 0 {
		return 0, false
	}
	return int(rnd.Float64()*float64(n)) % n, true
}

// WithSkin puts the dropped skin first among the reward items (C1 04 carries at most MaxLootItems: the last ordinary
// item gives way when there would be one more) and returns the items and the crafting currency of the duplicates left.
func WithSkin(items []Item, skin uint32) ([]Item, uint32) {
	out := append([]Item{{CatalogID: skin}}, items...)
	if len(out) > MaxLootItems {
		out = out[:MaxLootItems]
	}
	var cc uint32
	for _, it := range out {
		if it.Duplicate {
			cc += it.Alternate
		}
	}
	return out, cc
}
