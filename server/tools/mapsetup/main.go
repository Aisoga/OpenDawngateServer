// Command mapsetup makes (or checks) a game copy's map files with the release setup's own code (setup.MapSteps): the
// archive of MM_Map_v3 (zz_MM_Map_v3.snap), the archive of every map in a maps folder (zz_<name>.snap, compiled from
// its package), the bot profiles' archive with those maps' catalog entries (zz_BotProfiles.snap) and, for a player
// copy, the create dialog with its map list (zz_MatchOptions.snap). The developers' setups run it for their copies, so
// they hold the same bytes as a release install.
//
// Usage (from server\):
//
//	go run ./tools/mapsetup [--check] [--maps <dir>] [--client] [--skins <dir> | --custom-skins] [--mods <dir>] <copy>
//	go run ./tools/mapsetup --server-list <address> [--maps <dir>] <copy>
//
// <copy> is the folder with game\ (e.g. client\run_854\Dawngate); --maps the maps folder (the repository's maps\, which holds only the packages copied in);
// --client for a player copy (the dialog), else a match-host copy; --skins a folder of skin packages (a sub-folder
// <shaper>_<skin> each, built into the copy; without it a run removes them), --custom-skins the checkout's skins
// folder (..\skins from server\); --mods a folder of mod packages (a sub-folder <id> each, setup/modc: compiled
// against the copy after its maps and skins by modc.BuildMod, the whole build: the variant records into the bot
// profiles' archive, a mod's ability scripts as game\Data\DG_Mod_<id>.package, the copy's manifest
// game\DG_Mods.txt; without it a run removes them, the script packages too). --server-list only rewrites a player copy's create
// dialog list for the server at <address> played without the tunnel (its /dawngate/maps.txt and
// /dawngate/mapversions.txt on the HTTP port): the copy's maps that the server offers, without one the copy has in
// another version than the server's, as Start-Client.exe's front does at a login through the tunnel. A checkout's
// Start-Client.cmd runs it before the game starts, so the dialog lists only the maps the local server offers.
// Exit 0: current or written; 1: not current (--check) or a step failed; 2: wrong arguments.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"dawngate/server/internal/launcher"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/setup/mapc"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, nil))
}

// run is the command: args without the program's name; the exit code. manifest is the build's file list the setup
// checks the copy against (nil: the embedded build 854's; the tests give a made-up copy's).
func run(args []string, stdout, stderr io.Writer, manifest *archive.Manifest) int {
	fl := flag.NewFlagSet("mapsetup", flag.ContinueOnError)
	fl.SetOutput(stderr)
	check := fl.Bool("check", false, "only report; write nothing")
	maps := fl.String("maps", "", "the maps folder (map packages, a sub-folder with map.json each)")
	client := fl.Bool("client", false, "a player copy: also the create dialog's map list")
	skins := fl.String("skins", "", "a folder of skin packages (a sub-folder <shaper>_<skin> each): build them into the copy; without it a run removes them")
	customSkins := fl.Bool("custom-skins", false, "the same as --skins with the checkout's skins folder (..\\skins from server\\); --skins wins")
	mods := fl.String("mods", "", "a folder of mod packages (a sub-folder <id> each): build them into the copy; without it a run removes them")
	serverList := fl.String("server-list", "", "only rewrite a player copy's create dialog list for the server at this address (no tunnel)")
	fl.Usage = func() {
		fmt.Fprintln(stderr, "usage: mapsetup [--check] [--maps <dir>] [--client] <copy with game\\>")
		fmt.Fprintln(stderr, "       mapsetup --server-list <address> [--maps <dir>] <copy with game\\>")
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err == flag.ErrHelp {
		return 0
	} else if err != nil {
		return 2
	}
	if fl.NArg() != 1 {
		fl.Usage()
		return 2
	}
	if *serverList != "" {
		var folder []mapc.Package
		if *maps != "" {
			folder, _ = mapc.ReadFolder(*maps)
		}
		line, err := launcher.WriteServerMapList(fl.Arg(0), setup.DialogMaps(folder), *serverList, launcher.HTTPPort, 5*time.Second)
		if err != nil {
			fmt.Fprintln(stderr, "mapsetup: the create dialog's maps:", err)
			return 1
		}
		fmt.Fprintln(stdout, line)
		return 0
	}
	if *skins == "" && *customSkins {
		*skins = filepath.Join("..", "skins")
	}
	s := &setup.Setup{Out: stdout, Check: *check, Maps: *maps, Skins: *skins, Mods: *mods, Manifest: manifest}
	if err := s.MapSteps(fl.Arg(0), *client); err != nil {
		return 1
	}
	return 0
}
