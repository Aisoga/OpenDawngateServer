package dgserver

import (
	"fmt"
	"strings"
	"time"

	"dawngate/server/internal/mods"
	"dawngate/server/internal/store"
)

// The operator's reset of a mod's board (MODRATE): dgserver --reset-mod-rating <id>[,<id>...] deletes every rating and
// history day of each mod's board ("mod:<id>", store.ResetModBoard) once, at the start, before the server takes
// players. A board is the mod's id, not its version, so a new version of a mod keeps its ratings; an operator who
// changed a mod's balance resets its board by hand with this flag. Like the other one-time maintenance at the start
// (the rating's seed, UNRATEDPROFILE's recount) it marks itself with a server setting, modResetKeyPrefix + id, whose
// value names the mod's version at the reset (the host copy's build): a later start with the same flag and the same
// version does nothing (a line says so), while a start after the mod's version changed resets the board again. A start
// at which the server doesn't offer the mod or has no build of it (its version unknown) resets nothing and keeps the
// stored version (MODFIX2 R7, the review's B-F3: a folder taken out for a day, or a failed build, never wipes the board
// twice). The flag can stay on the command line.

// modResetKeyPrefix is the server setting's key of a mod's reset, before the mod's id.
const modResetKeyPrefix = "mod_rating_reset:"

// parseModResets reads --reset-mod-rating's ids ("" = none): comma-separated mod ids (2-24 of a-z, 0-9, _), each once.
func parseModResets(spec string) ([]string, error) {
	var out []string
	if strings.TrimSpace(spec) == "" {
		return nil, nil
	}
	for _, id := range strings.Split(spec, ",") {
		id = strings.TrimSpace(id)
		if !store.IsModBoard(store.ModBoard(id)) {
			return nil, fmt.Errorf("--reset-mod-rating: %q is no mod id (2 to 24 of a-z, 0-9 and _)", id)
		}
		for _, o := range out {
			if o == id {
				return nil, fmt.Errorf("--reset-mod-rating: %s named twice", id)
			}
		}
		out = append(out, id)
	}
	return out, nil
}

// resetModRatings resets the boards of ids once per mod version (offered: the server's offer, for the versions) and
// returns one log line per id.
func resetModRatings(st *store.Store, ids []string, offered []*mods.PlayableMod, now time.Time) []string {
	var lines []string
	for _, id := range ids {
		version := ""
		for _, pm := range offered {
			if pm.ID == id && pm.Version != "" {
				version = pm.Version
			}
		}
		if version == "" { // MODFIX2 R7: only a known version resets, and the stored one stays
			lines = append(lines, fmt.Sprintf("mod rating: the server doesn't offer the mod %s or has no build of it at "+
				"this start: nothing reset, its board's reset waits for a known version (--reset-mod-rating)", id))
			continue
		}
		head := "version " + version + ";"
		key := modResetKeyPrefix + id
		v, _, found, err := st.Setting(key)
		if err != nil {
			lines = append(lines, fmt.Sprintf("mod rating: --reset-mod-rating %s FAILED (the board as it is): %v", id, err))
			continue
		}
		if found && strings.HasPrefix(v, head) {
			lines = append(lines, fmt.Sprintf("mod rating: the board %s was reset before at this version (%s); "+
				"nothing reset (--reset-mod-rating)", store.ModBoard(id), v))
			continue
		}
		mark := fmt.Sprintf("%s the board %s reset, at %s", head, store.ModBoard(id), now.UTC().Format(time.RFC3339))
		n, err := st.ResetModBoard(id, key, func(n int) string {
			return mark + fmt.Sprintf(" (%d account(s) had a rating)", n)
		}, now)
		if err != nil {
			lines = append(lines, fmt.Sprintf("mod rating: --reset-mod-rating %s FAILED (the board as it is): %v", id, err))
			continue
		}
		lines = append(lines, fmt.Sprintf("mod rating: the board %s reset: %d account(s) lose their rating in it "+
			"(--reset-mod-rating, mod version %s)", store.ModBoard(id), n, version))
	}
	return lines
}
