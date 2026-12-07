package economy

import "dawngate/server/internal/content"

// Droppable are the cosmetics a game's loot may give the holder (the skin drop of the post-game): the items the table
// sells (state Sold: a price in Waypoints) that the holder doesn't own by the ownership rule, and that allow accepts
// (the caller's limits: which kinds the client's reward reveal can show, and the custom skins the player's client
// holds), in content order. Never a default, held or withheld item, never one the holder owns (no duplicate); with
// the economy off nothing is sold, so nothing is droppable. Pass a Holder without Lacking: a custom skin the skin
// guard withholds in one game is still owned when the account has its row.
func (t *Table) Droppable(h Holder, allow func(content.Item) bool) []content.Item {
	var out []content.Item
	for _, e := range t.entries {
		if e.State != Sold || (allow != nil && !allow(e.Item)) || t.Owns(h, e.Item) {
			continue
		}
		out = append(out, e.Item)
	}
	return out
}
