package dgserver

// The loadout editor's pictures (LOADWEB4): the PNGs beside the content file (content.LoadoutArtDir), which
// --make-content and the setup's content step write from the game copy (gamecontent.WriteArt). The website serves
// the listed names only (site.LoadoutArt): a picture the content names for a listed Spiritstone or Spark, or a socket
// colour, whose file is there at start. The editor's read names them (blaze.Server.LoadoutArt).

import (
	"fmt"
	"os"
	"path/filepath"

	"dawngate/server/internal/content"
	"dawngate/server/internal/site"
)

// loadoutArtSite is the pictures the website serves: nil without content or a content file (every name is then 404,
// and the read has no picture fields).
func loadoutArtSite(c *content.Content, contentFile string) *site.LoadoutArt {
	if c.Empty() || contentFile == "" {
		return nil
	}
	dir := content.LoadoutArtDir(contentFile)
	names := map[string]bool{}
	for _, f := range c.LoadoutArt() {
		if st, err := os.Stat(filepath.Join(dir, f.File)); err == nil && st.Mode().IsRegular() {
			names[f.File] = true
		}
	}
	return &site.LoadoutArt{Dir: dir, Names: names}
}

// loadoutArtNote is the start-up line about the pictures.
func loadoutArtNote(a *site.LoadoutArt, c *content.Content) string {
	switch {
	case a == nil:
		return "loadout pictures: no content file, the website's loadout editor draws outlines"
	case len(c.LoadoutArt()) == 0:
		return "loadout pictures: the content file names none (from before they were added; the website's loadout " +
			"editor draws outlines until the setup rebuilds it, or --make-content <game folder>)"
	case len(a.Names) == 0:
		return fmt.Sprintf("loadout pictures: none in %s (the website's loadout editor draws outlines; run the setup, "+
			"or --make-content <game folder>)", a.Dir)
	}
	return fmt.Sprintf("loadout pictures: %d of %d from %s, served under %s", len(a.Names), len(c.LoadoutArt()), a.Dir,
		site.LoadoutArtPath)
}
