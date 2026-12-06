package dgserver

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/skindist"
)

// skinServe is skin delivery on the server's side (SKINDIST1): the skins the host copy's record holds, packed from
// the --skins folder and handed to the players' Start-Clients on the HTTP port (through the tunnel;
// web.SkinPackagesPath). Fixed at the start.
type skinServe struct {
	mode   string // --serve-skins: on (the default) or off
	maxMB  int    // --serve-skins-max-mb
	served *skindist.Served
	notes  []string
}

func (s *skinServe) flags(fs *flag.FlagSet) {
	fs.StringVar(&s.mode, "serve-skins", "on", "skin delivery: on hands the --skins packages the host copy (--gms-dir) "+
		"holds to the players' Start-Clients that lack them (packed: a dropped-in texture travels as its difference to "+
		"the player's own; through the tunnel; checked there against the host copy's version); off hands out none")
	fs.IntVar(&s.maxMB, "serve-skins-max-mb", 64, "skin delivery: the largest skin package handed out, in MB, 1 to 64 "+
		"(a bigger one isn't; a package's files are at most 64 MB)")
}

// start decides what the server hands out: the host copy's record (hostSkins) names the skins and their versions;
// without one nothing is handed out. The error is a bad flag value.
func (s *skinServe) start(cfg *config) error {
	switch strings.ToLower(strings.TrimSpace(s.mode)) {
	case "on", "":
	case "off":
		if cfg.skins() != "" {
			s.notes = []string{"skin delivery: off (--serve-skins off); players copy the skin packages by hand"}
		}
		return nil
	default:
		return fmt.Errorf("--serve-skins %q: on or off", s.mode)
	}
	if s.maxMB < 1 || s.maxMB > 64 {
		return fmt.Errorf("--serve-skins-max-mb %d: 1 to 64", s.maxMB)
	}
	dir := cfg.skins()
	if dir == "" {
		return nil
	}
	rec, ok, why, err := hostSkins(cfg.gmsDir)
	if err != nil || !ok {
		if err != nil {
			why = err.Error()
		}
		s.notes = []string{"skin delivery: hands out none: " + why}
		return nil
	}
	if len(rec.Skins) == 0 {
		return nil
	}
	var g *skinc.Game
	if exe, err := gmshost.ResolveExe(cfg.gmsDir); err == nil {
		if g, err = skinc.OpenGame(filepath.Dir(exe)); err != nil {
			g = nil
			s.notes = append(s.notes, fmt.Sprintf("skin delivery: the host copy's game files: %v", err))
		}
	}
	lim := skindist.DefaultLimits()
	lim.Total = min(lim.Total, int64(s.maxMB)<<20)
	var notes []string
	s.served, notes = skindist.NewServed(dir, rec, g, lim)
	s.notes = append(s.notes, notes...)
	return nil
}
