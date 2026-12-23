// Package modctool is the mod compiler's command line, modc: it checks and describes a mod package (a folder with
// mod.json, format 1) and tells a program that edits mods what a mod can change and what a given mod does. Two
// programs run it: the developers' tools/modc and the release's Start-Client.exe --modc <args>; both hand their
// arguments to Run, so their output is the same byte for byte.
//
// `modc version --json` prints {"release", "format", "interface", "api"}: the release, the mod format and the
// interface this compiler builds, and API. **Bump API when a command's arguments, exit codes or JSON change
// incompatibly** (a removed or renamed member, a changed meaning); a new command or member that old callers can ignore
// keeps it.
//
// Usage (from server\; Start-Client.exe --modc takes the same arguments):
//
//	go run ./tools/modc version  [--json]
//	go run ./tools/modc check    [--json] <mod folder>
//	go run ./tools/modc describe [--json] <mod folder>
//	go run ./tools/modc rules    [--json]
//	go run ./tools/modc report   [--json] <mod folder> --copy <game copy>
//	go run ./tools/modc catalog  --json --copy <game copy>
//	go run ./tools/modc catalog  [--json] --art <folder> --copy <game copy>
//	go run ./tools/modc inspect  --json --copy <game copy> <mod folder>
//	go run ./tools/modc tooltip  --json --copy <game copy> <mod folder> <script>...
//	go run ./tools/modc serve    --copy <game copy>
//
// check, describe, rules and report are internal/setup/modc's own (cli.go, report.go). A game copy is the folder that
// holds game\Data; it is only read. The version in inspect's answer needs a copy the setup made.
//
// serve answers one JSON request a line ({"id", "cmd", "mod", "scripts"}) with one JSON line ({"id", "ok", "error",
// "result"}) until its input ends: opening a copy takes seconds, an answer after that a fraction of one.
//
// Exit 0: done (check, inspect: no error in the mod); 1: the mod has an error or the step failed; 2: wrong arguments or
// a copy that can't be read (report's own code for that is 1).
package modctool

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/version"
)

// API is the version of the command line for the programs that run it (the package comment has the rule).
const API = 1

// TipText is a text with its parts and their sources (gamecontent.Tooltip).
type TipText = gamecontent.Tooltip

const usage = modc.Usage + `
  modc version  [--json]                                the release, the format, the interface, this command line's version
  modc catalog  --json --copy <game copy>               everything a mod can change
  modc catalog  [--json] --art <folder> --copy <game copy>   its pictures, as PNG
  modc inspect  --json --copy <game copy> <mod folder>  what the mod does, and what is wrong with it
  modc tooltip  --json --copy <game copy> <mod folder> <script>...   abilities' texts with the mod's numbers
  modc serve    --copy <game copy>                      answers catalog, check, inspect and tooltip, a JSON line each`

// Run runs one modc command (argv without the program's name) and returns the exit code. in is serve's input.
func Run(argv []string, in io.Reader, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch cmd := argv[0]; cmd {
	case "check", "describe", "rules":
		return modc.Run(argv, stdout, stderr)
	case "report":
		return modc.RunReport(argv[1:], stdout, stderr)
	case "version", "catalog", "inspect", "tooltip", "serve":
		return run(cmd, argv[1:], in, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "modc: unknown command %s\n%s\n", cmd, usage)
		return 2
	}
}

type options struct {
	json         bool
	copyDir, art string
	args         []string
}

func parse(argv []string) (o options, err error) {
	for i := 0; i < len(argv); i++ {
		switch a := argv[i]; {
		case a == "--json":
			o.json = true
		case a == "--copy" || a == "--art":
			if i++; i == len(argv) || argv[i] == "" {
				return o, fmt.Errorf("%s needs a folder", a)
			}
			if a == "--copy" {
				o.copyDir = argv[i]
			} else {
				o.art = argv[i]
			}
		case len(a) > 1 && a[0] == '-':
			return o, fmt.Errorf("unknown option %s", a)
		default:
			o.args = append(o.args, a)
		}
	}
	return o, nil
}

// wrong says what is wrong with a command's arguments ("" nothing).
func (o options) wrong(cmd string) string {
	switch {
	case o.art != "" && cmd != "catalog":
		return cmd + " takes no --art"
	case cmd == "version":
		if o.copyDir != "" || len(o.args) > 0 {
			return "version takes only --json"
		}
		return ""
	case o.copyDir == "":
		return cmd + " needs --copy <game copy>"
	case cmd != "serve" && o.art == "" && !o.json:
		return cmd + " needs --json"
	case cmd == "serve" && o.json:
		return "serve takes only --copy"
	case (cmd == "catalog" || cmd == "serve") && len(o.args) > 0:
		return cmd + " takes no " + o.args[0]
	case cmd == "inspect" && len(o.args) != 1:
		return "inspect needs one mod folder"
	case cmd == "tooltip" && len(o.args) < 2:
		return "tooltip needs a mod folder and a script"
	}
	return ""
}

func run(cmd string, argv []string, in io.Reader, stdout, stderr io.Writer) int {
	fail := func(code int, format string, a ...any) int {
		fmt.Fprintf(stderr, "modc: "+format+"\n", a...)
		return code
	}
	o, err := parse(argv)
	if err != nil {
		return fail(2, "%v\n%s", err, usage)
	}
	if why := o.wrong(cmd); why != "" {
		return fail(2, "%s\n%s", why, usage)
	}
	emit := func(v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(stdout, string(b))
	}
	if cmd == "version" {
		v := CurrentVersion()
		if o.json {
			emit(v)
		} else {
			fmt.Fprintf(stdout, "modc %s: mod format %d, interface %d, command line %d\n", v.Release, v.Format, v.Interface, v.API)
		}
		return 0
	}
	if cmd == "inspect" || cmd == "tooltip" {
		if st, err := os.Stat(o.args[0]); err != nil || !st.IsDir() {
			return fail(2, "%s is no folder", o.args[0])
		}
	}
	c, err := openCopy(o.copyDir)
	if err != nil {
		return fail(2, "%s: %v", o.copyDir, err)
	}
	defer c.release()
	switch cmd {
	case "catalog":
		if o.art != "" {
			r, err := c.writeArt(o.art)
			if err != nil {
				return fail(1, "%v", err)
			}
			if o.json {
				emit(r)
			} else {
				fmt.Fprintf(stdout, "%d pictures, %d written\n", r.Pictures, r.Written)
			}
			return 0
		}
		v, err := c.getCatalog()
		if err != nil {
			return fail(1, "%v", err)
		}
		emit(v)
	case "inspect":
		v, err := c.inspect(o.args[0])
		if err != nil {
			return fail(1, "%v", err)
		}
		emit(v)
		if !v.OK {
			return 1
		}
	case "tooltip":
		v, err := c.tooltips(o.args[0], o.args[1:])
		if err != nil {
			return fail(1, "%v", err)
		}
		emit(v)
		for _, t := range v {
			if t.Error != "" {
				return fail(1, "%s", t.Error)
			}
		}
	case "serve":
		c.release()
		if err := c.serve(in, stdout, stderr); err != nil {
			return fail(1, "%v", err)
		}
	}
	return 0
}

// Version is `modc version --json`'s object.
type Version struct {
	Release   string `json:"release"`   // the release, as Start-Client.exe --version prints it ("dev" in a checkout)
	Format    int    `json:"format"`    // the mod package format this compiler reads (mod.json's "format")
	Interface int    `json:"interface"` // the highest "interface" it builds
	API       int    `json:"api"`       // the command line's version (API)
}

// CurrentVersion is this build's Version.
func CurrentVersion() Version {
	return Version{Release: version.String(), Format: modc.Format, Interface: modc.Interface, API: API}
}
