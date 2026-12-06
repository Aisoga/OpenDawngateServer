package dgserver

import (
	"encoding/hex"
	"fmt"
	"strings"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
)

// skinGuard gives Blaze the skin guard's setup (blaze/skinguard.go): the server's version of each custom skin it offers
// (the host copy's record, which the setup wrote and from which the offer comes: serverSkins), --trust-skins,
// --client-skins, --skins-required, and skin delivery's skins for the refusals' text. Without a record (no --gms-dir,
// a copy set up before the record existed) no version is known: only --trust-skins' direct clients hold a skin then.
func (cfg config) skinGuard(bz *blaze.Server, c *content.Content) error {
	bz.SkinTrust, bz.ClientSkins, bz.SkinsRequired = cfg.skinTrust, cfg.clientSkins, cfg.skinsRequired
	served := cfg.skinServe.served
	bz.SkinServed = func(name string) bool {
		if served == nil {
			return false
		}
		_, _, ok := served.Package(name)
		return ok
	}
	customs := c.CustomSkinItems()
	if len(customs) == 0 {
		return nil
	}
	rec, ok, _, err := hostSkins(cfg.gmsDir)
	if err != nil {
		return fmt.Errorf("the skin guard: the host copy's record of its skins: %w", err)
	}
	if !ok {
		return nil
	}
	offered := map[string]bool{}
	for _, it := range customs {
		offered[strings.ToLower(it.Name)] = true
	}
	bz.SkinVersions = map[string][32]byte{}
	for _, k := range rec.Skins {
		b, err := hex.DecodeString(k.Version)
		if err != nil || len(b) != 32 || !offered[k.Name] {
			continue
		}
		var v [32]byte
		copy(v[:], b)
		bz.SkinVersions[k.Name] = v
	}
	if bz.Hosts != nil { // SKINHOSTM: a host machine's registration is logged against these (gmshost/skins.go)
		var ours []gmshost.OfferedSkin
		for _, it := range customs {
			if v, ok := bz.SkinVersions[strings.ToLower(it.Name)]; ok {
				ours = append(ours, gmshost.OfferedSkin{Name: strings.ToLower(it.Name), Version: hex.EncodeToString(v[:])})
			}
		}
		bz.Hosts.SetServerSkins(ours)
	}
	return nil
}
