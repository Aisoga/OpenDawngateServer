package dgserver

import (
	"fmt"
	"path/filepath"
	"strings"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/setup/skinset"
)

// skinFallback (SKINFALL) gives Blaze the host copy's fallback table for the skins the server offers in the
// record's version (bz.SkinVersions, which skinGuard filled from the same copy's record): bz.SkinFallback, by
// lower-cased name, the pairs a match host swaps for a client that lacks the skin. A skin the table lacks, or holds
// in another version, gets none (a note); no table at all (a host copy set up before it existed) leaves the map nil.
// A table that doesn't read stops the start, as a broken record does. line is the start-up line: the pairs per skin.
func (cfg config) skinFallback(bz *blaze.Server) (line string, err error) {
	if len(bz.SkinVersions) == 0 {
		return "", nil
	}
	rec, ok, _, err := hostSkins(cfg.gmsDir)
	if err != nil || !ok {
		return "", err
	}
	exe, err := gmshost.ResolveExe(cfg.gmsDir)
	if err != nil {
		return "", nil // hostSkins read the record through the same exe
	}
	table, ok, err := skinset.ReadFallback(filepath.Dir(exe))
	if err != nil {
		return "", fmt.Errorf("the host copy's fallback table of its skins: %w", err)
	}
	if !ok {
		return "skin fallback table: none in the host copy (set up before the table existed; its next setup writes it)", nil
	}
	var offered skinset.Set
	for _, k := range rec.Skins {
		if _, ok := bz.SkinVersions[k.Name]; ok {
			offered.Skins = append(offered.Skins, k)
		}
	}
	pairs, notes := table.For(offered)
	bz.SkinFallback = map[string][]skinset.FallbackPair{}
	var parts []string
	for _, k := range offered.Skins {
		p, ok := pairs[k.Name]
		if !ok {
			continue
		}
		bz.SkinFallback[k.Name] = p
		parts = append(parts, k.Name+" "+skinset.FallbackSkin{Name: k.Name, Pairs: p}.Describe())
	}
	line = "skin fallback table: " + describeList(parts)
	if len(notes) > 0 {
		line += "; no pairs for " + strings.Join(notes, ", ")
	}
	return line, nil
}

func describeList(parts []string) string {
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}
