package blaze

import (
	"fmt"
	"maps"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// What a client is told about custom skins (ECON8b). Build 854 asserts when the server names a catalogID its copy
// has no collection item for: Collection_GetAssetFromCatalogId (0x0087A000) checks its catalog map and reports
// CollectionData.cpp 1103 "Attempting to lookup a catalogID (0x…) that doesn't exist in the Catalog Map" (a log-only
// assert; the caller then falls back). The live proof met it at shaper select's skin phase: ShaperSelect_SetPhase
// (0x005201B0, phase 3) reads the saved choice SKIN_0x<shaper> and asks Collection_GetTypeFromCatalogId for its value,
// and the account's saved choice named a bought custom skin whose package the operator had removed (econ8b_gone1d).
// The same lookups take the login's item list, the catalog's offers and the game items, so a custom skin may be named
// to a client only when (1) the server has its package loaded (the content holds the item) and (2) this client holds
// it in the server's version (the skin guard's knowledge: the Start-Client's tunnel hello, --client-skins, or
// --trust-skins for a direct client; holdsSkin). Shipped items are in every client's copy. Nothing is removed from the
// store: a dormant row or saved choice counts again once both hold.

// clientLacks are the server's custom skins (lower-case names) c's client doesn't hold in the server's version: the
// login's replies leave them out (nil when it holds every one, or the server has none).
func (s *Server) clientLacks(c *Conn) map[string]bool {
	var lack map[string]bool
	for _, it := range s.Content.CustomSkinItems() {
		name := strings.ToLower(it.Name)
		if !s.holdsSkin(c, name, skinTitle(it)).ok {
			if lack == nil {
				lack = map[string]bool{}
			}
			lack[name] = true
		}
	}
	return lack
}

// clientKnows reports whether a client lacking the custom skins lack may be told catalogID id: the content holds the
// item (a shipped one, or a custom skin whose package is loaded) and it isn't a custom skin the client lacks.
func clientKnows(c *content.Content, lack map[string]bool, id uint32) bool {
	it, ok := c.Item(id)
	if !ok {
		return false
	}
	return !it.Custom || !lack[strings.ToLower(it.Name)]
}

// clientSettings are the stored settings as getUserSettings sends them to that client: a saved choice (SKIN_0x…, WARD,
// ANNOUNCER) whose catalogID clientKnows refuses is left out of the reply, never out of the store (it counts again when
// the package is back and the client holds it). Without content every setting goes as stored.
func clientSettings(c *content.Content, lack map[string]bool, stored map[string]string) map[string]string {
	if c.Empty() {
		return stored
	}
	var drop []string
	for k, v := range stored {
		if id, ok := savedChoice(k, v); ok && !clientKnows(c, lack, id) {
			drop = append(drop, k)
		}
	}
	if len(drop) == 0 {
		return stored
	}
	out := maps.Clone(stored)
	for _, k := range drop {
		delete(out, k)
	}
	return out
}

// keepLackedChoices (SKINFALL) takes out of settings, a saveUserSettings request of c's client, every key whose stored
// value is a saved choice of a custom skin that client lacks: getUserSettings never told it that choice
// (clientSettings), and a match showed it the default, so its game saves the default (SKIN_0x… at EnterGame) or what
// it picked instead without knowing the account's choice; the choice stays for the account's next game on a copy that
// holds the skin. Each kept key is logged.
func (s *Server) keepLackedChoices(c *Conn, acct store.Account, settings map[string]string) {
	if len(settings) == 0 || s.Content.Empty() {
		return
	}
	lack := s.clientLacks(c)
	if len(lack) == 0 {
		return
	}
	var kept []string
	for k := range settings {
		old, ok := acct.Settings[k]
		if !ok {
			continue
		}
		id, ok := savedChoice(k, old)
		if !ok {
			continue
		}
		if it, ok := s.Content.Item(id); ok && it.Custom && lack[strings.ToLower(it.Name)] {
			kept = append(kept, fmt.Sprintf("%s (%s, which this client lacks; it sent %q)", k, strings.ToLower(it.Name), settings[k]))
			delete(settings, k)
		}
	}
	if len(kept) > 0 {
		sort.Strings(kept)
		s.Log.Logf("blaze", "   saveUserSettings of account %d: kept the saved choice %s (skin fallback)", acct.UserID,
			strings.Join(kept, ", "))
	}
}

// clientOffers are the offers without those of a custom skin the client can't know (a sold one too: the client
// couldn't show it, and a purchase of it finds no offer, 0x05).
func clientOffers(c *content.Content, lack map[string]bool, offers []Offer) []Offer {
	if len(lack) == 0 || c.Empty() {
		return offers
	}
	out := make([]Offer, 0, len(offers))
	for _, o := range offers {
		if it, ok := c.Item(o.CatalogID); ok && it.Custom && lack[strings.ToLower(it.Name)] {
			continue
		}
		out = append(out, o)
	}
	return out
}

// clientGameItems are getGameItems' list without the custom skins the client can't know.
func clientGameItems(c *content.Content, lack map[string]bool, items []GameItem) []GameItem {
	if len(lack) == 0 || c.Empty() {
		return items
	}
	out := make([]GameItem, 0, len(items))
	for _, g := range items {
		if clientKnows(c, lack, g.CatalogID) {
			out = append(out, g)
		}
	}
	return out
}
