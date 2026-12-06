package blaze

import (
	"fmt"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// Who owns a custom skin (SKINOWN). A custom skin (content.Item's
// Custom, added by dgserver --custom-skins) is in an account's skin list only if
//  1. the account has it in its inventory (store table items: an admin granted it on the website's admin page, or a
//     row an earlier test build wrote, which counts as a grant),
//  2. the account is an admin (accounts.role = 1),
//  3. the operator listed it as free for everyone (dgserver --skins-free <name>,...), or every skin is free
//     (--skins-free all), or
//  4. the server runs with local trust (This PC, --local-trust: every skin of the player's own folder is theirs).
//
// New accounts get none (content.Grant leaves custom items out under every --owned policy), the store sells none
// (OffersOf lists each without a price, which the skin page needs to draw its card; purchase refuses it), and the
// match host accepts only a skin of the list ShaperContent builds (D3-live), so a skin outside these rules can't be
// picked.
//
// Since M36 (ECON2) these rules are part of the one ownership rule for every cosmetic (economy.Table.Ownership,
// ownership.go): the admin role there owns every cosmetic, shipped ones too, SkinAccess is its custom-skin access
// (Holder.Covers) and the skin guard's lacking skins (Holder.Lacking); the economy's store.ini may sell a custom skin
// or make it default.

// SkinAccess says which custom skins an account owns besides those in its inventory.
type SkinAccess struct {
	All  bool            // every custom skin: an admin, --skins-free all, --local-trust
	Free map[string]bool // these custom skins, by lower-cased name (--skins-free)
	// Lacking are the custom skins the skin guard withholds in one game (a client of it doesn't hold them, by
	// lower-cased name; skinguard.go): owned by nobody there, whatever the rules above and the inventory say
	Lacking map[string]bool
}

// withheld reports whether the skin guard withholds the item in this game: only a custom skin can be withheld.
func (k SkinAccess) withheld(it content.Item) bool {
	return it.Custom && k.Lacking[strings.ToLower(it.Name)]
}

// Owns reports whether the access covers the item: only a custom skin can be covered.
func (k SkinAccess) Owns(it content.Item) bool {
	return it.Custom && !k.withheld(it) && (k.All || k.Free[strings.ToLower(it.Name)])
}

// ForRole is the access of an account with this role: an admin owns every custom skin.
func (k SkinAccess) ForRole(r store.Role) SkinAccess {
	if r == store.RoleAdmin {
		return SkinAccess{All: true}
	}
	return k
}

// SkinAll is --skins-free's value for every custom skin.
const SkinAll = "all"

// ParseSkinsFree reads --skins-free: "all", or custom skin names, comma-separated (any case). Every name must be one
// of the content's custom skins (a typo would leave a skin locked unnoticed); without custom skins only "" is valid.
func ParseSkinsFree(s string, c *content.Content) (SkinAccess, error) {
	var k SkinAccess
	s = strings.TrimSpace(s)
	if s == "" {
		return k, nil
	}
	if strings.EqualFold(s, SkinAll) {
		k.All = true
		return k, nil
	}
	custom := map[string]bool{}
	for _, it := range c.CustomSkinItems() {
		custom[strings.ToLower(it.Name)] = true
	}
	for _, n := range strings.Split(s, ",") {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if !custom[n] {
			return SkinAccess{}, fmt.Errorf("--skins-free: %q is no custom skin of this server (custom skins: %s)", n,
				describeNames(custom))
		}
		if k.Free == nil {
			k.Free = map[string]bool{}
		}
		k.Free[n] = true
	}
	return k, nil
}

func describeNames(m map[string]bool) string {
	if len(m) == 0 {
		return "none; --custom-skins adds them"
	}
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Describe is the access for the start-up line.
func (k SkinAccess) Describe() string {
	switch {
	case k.All:
		return "every custom skin is everyone's"
	case len(k.Free) > 0:
		names := make([]string, 0, len(k.Free))
		for n := range k.Free {
			names = append(names, n)
		}
		sort.Strings(names)
		return "free for everyone: " + strings.Join(names, ", ") + "; the others: admins and the accounts granted them"
	}
	return "admins and the accounts granted them"
}

// isAdmin reports whether the account's role is admin (read from the store; false without one).
func (s *Server) isAdmin(userID int64) bool {
	if s.Store == nil {
		return false
	}
	c, found, err := s.Store.CredentialsByID(userID)
	return err == nil && found && c.Role == store.RoleAdmin
}
