package dgserver

import (
	"fmt"
	"path/filepath"
	"strings"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// offerMods makes the mods folder dir's packages the server's mods (MOD4: mods in dgserver):
// mods.Offer over the server's maps (SM_Map_v5, --map and --custom-maps, with the maps folder's packages for their
// own rules), the host copy's builds from versions (modsources.go), --custom-mods' selection, and --test-mod's mod
// (testID; "" = none; an id the folder doesn't offer is an error). notes are the start-up lines.
func offerMods(dir string, sel mods.Selection, testID, level string, custom []string, mapsDir string,
	versions mods.ModVersions) (offered []*mods.PlayableMod, test *mods.PlayableMod, notes []string, err error) {
	if dir == "" {
		if testID != "" {
			return nil, nil, nil, fmt.Errorf("--test-mod %s needs --mods (the mods folder)", testID)
		}
		if sel.All || len(sel.IDs) > 0 {
			notes = append(notes, fmt.Sprintf("WARNING: --custom-mods %s without --mods: no mods offered", sel))
		}
		return nil, nil, notes, nil
	}
	pkgs := map[string]*mapc.Map{}
	if mapsDir != "" {
		ps, _ := mapc.ReadFolder(mapsDir) // addFolderMaps notes their errors
		for _, p := range ps {
			pkgs[strings.ToLower(p.Label.Name)] = p.Map
		}
	}
	sm, _ := blaze.FindLevel(blaze.HostedLevel)
	levels := []mods.Level{{Name: blaze.HostedLevel, Tag: "sm", Display: sm.Display}}
	offeredLevel := map[string]bool{strings.ToLower(blaze.HostedLevel): true}
	for _, l := range blaze.OfferedLevels(level, custom) {
		levels = append(levels, mods.Level{Name: l.Name, Tag: l.Tag, Map: pkgs[strings.ToLower(l.Name)], Display: l.Display})
		offeredLevel[strings.ToLower(l.Name)] = true
	}
	for _, l := range blaze.PlayableLevels { // MODMAPS: a bundled map may take no name or tag the server knows
		if l.Mod == "" && !offeredLevel[strings.ToLower(l.Name)] {
			levels = append(levels, mods.Level{Name: l.Name, Tag: l.Tag, Display: l.Display, KnownOnly: true})
		}
	}
	var host map[string]mods.Installed
	if versions != nil {
		host = versions.HostMods()
	}
	offered, notes = mods.Offer(dir, levels, host, sel)
	own, ownNotes, err := modLevels(dir, offered)
	if err != nil {
		return nil, nil, notes, err
	}
	notes = append(notes, ownNotes...)
	if err := blaze.ReplaceModLevels(own...); err != nil {
		return nil, nil, notes, fmt.Errorf("--mods: %v", err)
	}
	if testID != "" {
		for _, pm := range offered {
			if pm.ID == strings.ToLower(testID) {
				test = pm
			}
		}
		if test == nil {
			return nil, nil, notes, fmt.Errorf("--test-mod %s: the mods folder %s offers no such mod (%s)", testID, dir,
				mods.Describe(offered))
		}
		if test.Version == "" { // MOD4FIX: a mod without a build in the host copy is played by no game
			return nil, nil, notes, fmt.Errorf("--test-mod %s: the host copy (--gms-dir) has no build of this mod, so no "+
				"game can play it (build it into the host copy with the setup's mods step)", test.ID)
		}
	}
	notes = append(notes, fmt.Sprintf("mods folder %s: %s; custom games may pick %s (--custom-mods)", dir,
		mods.Describe(offered), sel))
	if test != nil {
		notes = append(notes, fmt.Sprintf("TEST: every custom and practice game is played with the mod %s (%q) "+
			"(--test-mod, a test aid)", test.ID, test.Title))
	}
	return offered, test, notes, nil
}

// modLevels are the offered mods' own maps as levels the server knows (MODMAPS): each as its maps folder's package
// would be (FolderLevel: name, tag, prefix, display, its own rules) with the mod's id and without an archive (its
// files are in the mod's build). notes are the start-up lines.
func modLevels(dir string, offered []*mods.PlayableMod) (out []blaze.PlayableLevel, notes []string, err error) {
	for _, pm := range offered {
		if len(pm.OwnMaps) == 0 {
			continue
		}
		ps, _ := mapc.ReadFolder(filepath.Join(dir, pm.ID, modc.MapsDir))
		var names []string
		for _, o := range pm.OwnMaps {
			for _, p := range ps {
				if !strings.EqualFold(p.Label.Name, o.Level) {
					continue
				}
				l := FolderLevel(p)
				l.Archive, l.Mod = "", pm.ID
				out = append(out, l)
				names = append(names, fmt.Sprintf("%s (%q)", l.Name, l.Display))
			}
		}
		notes = append(notes, fmt.Sprintf("mod %s brings the map(s) %s: played only with the mod (a custom game's "+
			"creator picks them with it in the create dialog)", pm.ID, strings.Join(names, ", ")))
	}
	return out, notes, nil
}
