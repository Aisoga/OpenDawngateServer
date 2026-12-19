// Command modc checks and describes a mod package (a folder mods/<id>/ with mod.json, format 1): the developers'
// and operators' way to run the mod compiler's front half from a checkout. The code is in internal/setup/modc.
//
// Usage (from server\):
//
//	go run ./tools/modc check    [--json] <mod folder>
//	go run ./tools/modc describe [--json] <mod folder>
//	go run ./tools/modc rules    [--json]
//	go run ./tools/modc report   [--json] <mod folder> --copy <game copy>
//
// report (MOD3) builds the mod's ability script variants on a game copy (the folder that holds game\Data) and
// prints what the build does to every number table of the scripts the shapers reach.
package main

import (
	"os"

	"dawngate/server/internal/setup/modc"
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "report" {
		os.Exit(modc.RunReport(args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(modc.Run(args, os.Stdout, os.Stderr))
}
