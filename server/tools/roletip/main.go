// Command roletip installs (or checks) a game copy's role-vim tooltip files with the release setup's own code
// (setup.RoleVim): game\Data\DG_RoleVim.package (the scripts: the carriers the match host sets and the text the HUD's
// class asks for) and, in a player copy, game\Data\zz_RoleVim.snap (the class's settings saying the scripts are
// there). The developers' setups run it for their copies, so they hold the same bytes as a release install.
//
// Usage (from server\):
//
//	go run ./tools/roletip [--check] [--host] <copy>
//
// <copy> is the folder with game\ (e.g. client\run_854\Dawngate); --host for a match host's copy (only the scripts).
// Exit 0: current or written; 1: not current (--check) or the step failed; 2: wrong arguments.
package main

import (
	"flag"
	"fmt"
	"os"

	"dawngate/server/internal/setup"
)

func main() {
	check := flag.Bool("check", false, "only report; write nothing")
	host := flag.Bool("host", false, "a match host's copy: only the scripts")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: roletip [--check] [--host] <copy with game\\>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	step := "role vim tooltip"
	if *host {
		step = "host role vim tooltip"
	}
	s := &setup.Setup{Out: os.Stdout, Check: *check}
	if err := s.RoleVim(step, flag.Arg(0), !*host); err != nil {
		os.Exit(1)
	}
}
