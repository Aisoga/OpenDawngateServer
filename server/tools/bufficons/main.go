// Command bufficons makes (or checks) a game copy's added files game\Data\zz_BuffIcons.snap and
// game\Data\DG_BuffIcons.package, the jungle, Parasite and MM buffs' own icons, with the release setup's own code
// (setup.BuffIcons): the developers' setups run it for their copies, so they hold the same bytes as a release install.
//
// Usage (from server\):
//
//	go run ./tools/bufficons [--check] <copy>
//
// <copy> is the folder with game\ (e.g. client\run_854\Dawngate).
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
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: bufficons [--check] <copy with game\\>")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	s := &setup.Setup{Out: os.Stdout, Check: *check}
	if err := s.BuffIcons("buff icons", flag.Arg(0)); err != nil {
		os.Exit(1)
	}
}
