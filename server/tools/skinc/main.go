// Command skinc checks, builds and packs skin packages (a folder skins/<name>/, format 1): the developers' way to
// run the skin compiler from a checkout. The code and the full usage are in internal/setup/skinc (Run); the release
// will run the same code as Start-Client.exe --skinc <args>.
//
// Usage (from server\):
//
//	go run ./tools/skinc version [--json]
//	go run ./tools/skinc shapers  --copy <game> [--json]
//	go run ./tools/skinc textures --copy <game> [--out <dir>] <shaper>
//	go run ./tools/skinc check    [--json] [--copy <game>] [--set <dir>] [<package>...]
//	go run ./tools/skinc build    --copy <game> --out <dir> [--set <dir>] [<package>...]
//	go run ./tools/skinc pack     --copy <game> --out <dir> <package>
package main

import (
	"os"

	"dawngate/server/internal/setup/skinc"
)

func main() {
	os.Exit(skinc.Run(os.Args[1:], os.Stdout, os.Stderr))
}
