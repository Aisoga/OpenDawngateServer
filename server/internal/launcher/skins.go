package launcher

import (
	"fmt"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/skinset"
)

// Start-Server.ini's custom skin keys (SKINDIST2):
//   - custom_skins: on (the default: every skin package in the skins folder beside Start-Server, by name), off (none:
//     the setup takes them out of both copies and the server offers none), or package names, comma-separated (only
//     these, in this order: the order of the five-skin cap);
//   - skins_free: the custom skins every account owns (names, comma-separated, or all; default none: admins and the
//     accounts an admin granted one on the website own it);
//   - skins_required (the skin guard): on refuses join and queue to a player whose copy lacks one of the offered skins
//     in this server's version (dgserver --skins-required); off (the default) lets it play, and nobody in its game is
//     offered the skin it lacks.
const (
	CustomSkinsKey   = "custom_skins"
	SkinsFreeKey     = "skins_free"
	SkinsRequiredKey = "skins_required"
)

func init() { serverKeys = append(serverKeys, CustomSkinsKey, SkinsFreeKey, SkinsRequiredKey) }

// skinsRequired reads skins_required: on or off (empty: off).
func skinsRequired(cfg Config) (bool, error) {
	switch v := strings.ToLower(strings.TrimSpace(cfg[SkinsRequiredKey])); v {
	case "on":
		return true, nil
	case "", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s %q: on or off", SkinsRequiredKey, v)
	}
}

// SkinsDir is the skins folder beside the programs (exeDir\skins): Start-Server's skin packages, a player's own ones
// and (SKINDIST1) the ones a server delivered.
func SkinsDir(exeDir string) string { return filepath.Join(exeDir, skinset.FolderName) }

// ServerSkinSetup is the setup's skins for Start-Server and a host machine: the skins folder beside the programs and
// the set custom_skins picks from it (skinset.ForServer); "" and nil with custom_skins = off (the setup then removes
// the skins from both copies). A bad key value is the error; so is a skins_free that doesn't read.
func ServerSkinSetup(cfg Config, exeDir string) (dir string, sel *skinset.Selection, err error) {
	if _, _, err := skinset.ParseSkinsFree(cfg[SkinsFreeKey]); err != nil {
		return "", nil, err
	}
	if _, err := skinsRequired(cfg); err != nil {
		return "", nil, err
	}
	return HostMachineSkinSetup(cfg, exeDir) // custom_skins: the same rule on both
}

// HostMachineSkinSetup is a host machine's skins for its match-host copy: custom_skins over the skins folder beside its
// Start-Server, as the main server's (the operator copies the main server's packages and value there); skins_free,
// skins_required and serve_skins are the main server's and aren't read (runHostMachine notes them).
func HostMachineSkinSetup(cfg Config, exeDir string) (dir string, sel *skinset.Selection, err error) {
	on, names, err := skinset.ParseCustomSkins(cfg[CustomSkinsKey])
	if err != nil || !on {
		return "", nil, err
	}
	dir = SkinsDir(exeDir)
	s, err := skinset.ForServer(dir, names)
	if err != nil {
		return "", nil, fmt.Errorf("the skins folder %s: %v", dir, err)
	}
	return dir, &s, nil
}

// PlayerSkinSetup is the setup's skins for a player copy (Start-Client) and This PC's match-host copy: the skins
// folder beside the programs and its player set (skinset.ForPlayer: the skins of the server last logged in to that
// offers skins, then the player's own packages).
func PlayerSkinSetup(exeDir string) (dir string, sel *skinset.Selection, err error) {
	dir = SkinsDir(exeDir)
	s, err := skinset.ForPlayer(dir)
	if err != nil {
		return "", nil, fmt.Errorf("the skins folder %s: %v", dir, err)
	}
	return dir, &s, nil
}

// SkinsFlags are dgserver's --skins and --skins-free after the setup: --skins=<dir> when the match-host copy holds
// at least one custom skin (rec, the setup's record: dgserver offers exactly those), and skins_free's names among
// them (a name it doesn't hold is a note, not a stop: the setup may have left its package out) or all; and
// --skins-required=on with skins_required = on. Nothing without skins. The lines are what Start-Server prints.
func SkinsFlags(cfg Config, dir string, rec skinset.Set) (flags, lines []string) {
	if dir == "" {
		return nil, []string{"custom skins: off (custom_skins = off)"}
	}
	if len(rec.Skins) == 0 {
		return nil, []string{"custom skins: none (no package in " + dir + " was built)"}
	}
	flags = []string{"--skins=" + dir}
	line := fmt.Sprintf("custom skins: %d offered (%s)", len(rec.Skins), strings.Join(rec.Names(), ", "))
	all, names, _ := skinset.ParseSkinsFree(cfg[SkinsFreeKey]) // checked by ServerSkinSetup
	var free, unknown []string
	for _, n := range names {
		if rec.Version(n) != "" {
			free = append(free, n)
		} else {
			unknown = append(unknown, n)
		}
	}
	switch {
	case all:
		flags = append(flags, "--skins-free=all")
		line += "; free for everyone"
	case len(free) > 0:
		flags = append(flags, "--skins-free="+strings.Join(free, ","))
		line += "; free for everyone: " + strings.Join(free, ", ")
	default:
		line += "; owned by admins and the accounts an admin granted them (the website's admin page)"
	}
	if on, _ := skinsRequired(cfg); on { // checked by ServerSkinSetup
		flags = append(flags, "--skins-required=on")
		line += "; required: a player whose copy lacks one can't join or queue (skins_required = on)"
	}
	lines = append(lines, line)
	if len(unknown) > 0 {
		lines = append(lines, fmt.Sprintf("note: skins_free names %s, which this start doesn't offer", strings.Join(unknown, ", ")))
	}
	return flags, lines
}

// setupSkins gives a setup its skins (Skins and SkinSet).
func setupSkins(s *setup.Setup, dir string, sel *skinset.Selection) {
	s.Skins, s.SkinSet = dir, sel
}
