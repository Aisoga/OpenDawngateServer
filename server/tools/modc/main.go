// Command modc is the mod compiler's command line for a checkout: it checks and describes a mod package (a folder
// mods/<id>/ with mod.json, format 1), reports what its build does, and answers what a mod can change. The code is
// internal/modctool, whose package comment lists the commands; Start-Client.exe --modc runs the same.
//
//	go run ./tools/modc check <mod folder>     (from server\)
package main

import (
	"os"

	"dawngate/server/internal/modctool"
)

func main() { os.Exit(modctool.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
