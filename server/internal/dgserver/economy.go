package dgserver

import (
	"fmt"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
)

// buildEconomy is the server's skin economy table (ECON1; economy package): --economy on|off (off by default, so a
// server started by hand, the tests and the lane recipes keep the fixed catalog) and the operator's --store-file. A
// store file that is missing, unreadable or names something it can't set stops the start; a line about a custom skin
// the server hasn't loaded is only a note. skins_free (and --local-trust's every skin) makes those custom skins
// default.
func buildEconomy(cfg config, c *content.Content, free blaze.SkinAccess) (*economy.Table, error) {
	s := economy.Settings{On: cfg.economy, FreeAll: free.All, Free: free.Free}
	if cfg.storeFile != "" {
		f, err := economy.ReadStoreFile(cfg.storeFile)
		if err != nil {
			return nil, fmt.Errorf("--store-file: %w", err)
		}
		s.File = f
	}
	return economy.Build(c, s)
}
