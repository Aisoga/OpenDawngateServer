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
//
// skins_required is gone: a player whose game lacks a custom skin plays and is shown the shaper's default skin, so
// nothing needs every player to hold the set. An ini that still has the key starts as before, with one note
// (goneKeyNote).
const (
	CustomSkinsKey = "custom_skins"
	SkinsFreeKey   = "skins_free"
	// SkinsRequiredKey is the removed key, read only to say that it is gone.
	SkinsRequiredKey = "skins_required"
)

func init() { serverKeys = append(serverKeys, CustomSkinsKey, SkinsFreeKey) }

// goneKeys are removed keys an older ini may still have, with what replaced them: noted once at the start, never read.
var goneKeys = map[string]string{
	SkinsRequiredKey: "a player whose game lacks a custom skin now plays and is shown the shaper's default skin instead",
}

// goneKeyNote is the start's note on key when it is a removed one ("" for any other key).
func goneKeyNote(path, key string) string {
	why, ok := goneKeys[key]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s: %s is gone and ignored: %s (delete the line)", path, key, why)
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
	return HostMachineSkinSetup(cfg, exeDir) // custom_skins: the same rule on both
}

// HostMachineSkinSetup is a host machine's skins for its match-host copy: custom_skins over the skins folder beside its
// Start-Server, as the main server's (the operator copies the main server's packages and value there); skins_free
// and serve_skins are the main server's and aren't read (runHostMachine notes them).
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
// offers skins, then the player's own packages). With skin downloads off (downloads false: Start-Client.ini's
// skin_download = off) only the player's own packages (skinset.ForPlayerOwn): the copy holds none of a server's
// delivered skins, whose packages stay in the folder for the day downloads are on again.
func PlayerSkinSetup(exeDir string, downloads bool) (dir string, sel *skinset.Selection, err error) {
	dir = SkinsDir(exeDir)
	forPlayer := skinset.ForPlayer
	if !downloads {
		forPlayer = skinset.ForPlayerOwn
	}
	s, err := forPlayer(dir)
	if err != nil {
		return "", nil, fmt.Errorf("the skins folder %s: %v", dir, err)
	}
	return dir, &s, nil
}

// KeptSkinSetup is the setup's skins for the launcher's player copy at Start-Client's start (and for --check and
// --setup-only of such a copy): the set the copy holds, by its record (what the last Play installed), taken from the
// skins folder again (skinset.ForCopy). So the start changes no skin; the launcher's Play installs the selected
// server's set (PlayerContentSetup). A copy without a record (a new one, or one whose last setup stopped half-way)
// holds no skin until then.
func KeptSkinSetup(exeDir, copy string) (dir string, sel *skinset.Selection, err error) {
	dir = SkinsDir(exeDir)
	rec, _, _ := skinset.ReadCopy(copy) // none, or one that doesn't read: no skin (the setup writes the record anew)
	s, err := skinset.ForCopy(dir, rec)
	if err != nil {
		return "", nil, fmt.Errorf("the skins folder %s: %v", dir, err)
	}
	return dir, &s, nil
}

// SkinsFlags are dgserver's --skins and --skins-free after the setup: --skins=<dir> when the match-host copy holds
// at least one custom skin (rec, the setup's record: dgserver offers exactly those), and skins_free's names among
// them (a name it doesn't hold is a note, not a stop: the setup may have left its package out) or all. Nothing
// without skins. The lines are what Start-Server prints.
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
