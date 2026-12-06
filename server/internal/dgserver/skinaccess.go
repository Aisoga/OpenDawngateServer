package dgserver

import (
	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
)

// skinAccess is who owns a custom skin besides the accounts granted it and the admins (SKINOWN; blaze/skinaccess.go):
// --skins-free, and with --local-trust (This PC: the player's own machine and folder) every custom skin.
func skinAccess(cfg config, c *content.Content) (blaze.SkinAccess, error) {
	if cfg.accounts.LocalTrust {
		return blaze.SkinAccess{All: true}, nil
	}
	return blaze.ParseSkinsFree(cfg.skinsFree, c)
}
