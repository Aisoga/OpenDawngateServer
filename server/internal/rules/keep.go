package rules

// LOBBYKEEP: a custom game's lobby opens with the settings of its creator's last custom game. What the server stored
// then may no longer be valid now (the catalog changed, the map has its own win condition, the bots are on, the match
// host is older): each setting that doesn't fit drops back to its default, the others stay, and the create is never
// refused.

// Lenient reads a stored combination (category id to option id): every category whose option the catalog has, the
// others (missing, or an option the catalog no longer has) at their defaults; dropped names the categories whose
// stored option was unknown. Unknown categories are ignored.
func Lenient(m map[string]string) (c Combination, dropped []string) {
	for _, cat := range catalog {
		v, ok := m[cat.ID]
		if !ok || v == "" {
			continue
		}
		if _, known := option(cat.ID, v); !known {
			dropped = append(dropped, cat.ID)
			continue
		}
		c.set(cat.ID, v)
	}
	return c.Normal(), dropped
}

// Fit is c with each category Check refuses in ctx back at its default, the others kept; dropped names the
// categories set back, each once, in the order they were. A finding about the bots and the pool's size drops the pool;
// one about the host (an older build without rules) or one that dropping can't cure gives the standard game.
func Fit(c Combination, ctx Context) (Combination, []string) {
	c = c.Normal()
	var dropped []string
	drop := func(id string) bool {
		k, ok := category(id)
		if !ok || c.Get(id) == k.Default {
			return false
		}
		c.set(id, k.Default)
		dropped = append(dropped, id)
		return true
	}
	standard := func() (Combination, []string) {
		for _, k := range catalog {
			drop(k.ID)
		}
		return c, dropped
	}
	for range len(catalog) + 1 {
		fs := Check(c, ctx)
		if len(fs) == 0 {
			return c, dropped
		}
		changed := false
		for _, f := range fs {
			switch f.Category {
			case FindingHost:
				return standard()
			case FindingBots:
				changed = drop(ShaperPool) || changed
			default:
				changed = drop(f.Category) || changed
			}
		}
		if !changed {
			return standard()
		}
	}
	return standard()
}
