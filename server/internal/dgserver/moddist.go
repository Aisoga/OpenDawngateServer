package dgserver

import (
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/mods"
)

// serveMods is mod delivery on the server's side (MOD6, R1): the mods offered for play (a custom game's creator may
// pick them, --custom-mods, or --test-mod plays one) that the host copy holds a build of (MOD4FIX: a mod without a
// version is played by no game), each handed out as its folder in the mods folder is, with the host copy's version,
// to the players' Start-Clients on the HTTP port (through the tunnel; web.ModPackagesPath). Fixed at the start. nil:
// none handed out (the list's path answers 404, as a release before mod delivery does).
func serveMods(dir string, offered []*mods.PlayableMod, test *mods.PlayableMod) (*moddist.Served, []string) {
	if dir == "" {
		return nil, nil
	}
	var offer []moddist.Offer
	for _, pm := range offered {
		if pm.Version == "" || !(pm.Custom || pm == test) {
			continue
		}
		offer = append(offer, moddist.Offer{ID: pm.ID, Version: pm.Version})
	}
	if len(offer) == 0 {
		return nil, nil
	}
	s, notes := moddist.NewServed(dir, offer, moddist.DefaultLimits())
	if len(s.Entries()) == 0 {
		return nil, notes
	}
	return s, notes
}
