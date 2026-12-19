package modc

import (
	"encoding/json"
	"fmt"
	"io"
)

// Usage is the command line's (server/tools/modc, whose main runs report with RunReport and the others with Run).
const Usage = `usage:
  modc check    [--json] <mod folder>   run every rule: the findings, exit 0 (no error) or 1
  modc describe [--json] <mod folder>   the text players read (and with --json the match host's block)
  modc rules    [--json]                the rules' table (the check's, then the build's findings)
` + reportLine

// Run is the modc command line: args without the program's name; the exit code (2: usage).
func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, Usage)
		return 2
	}
	cmd, rest := args[0], args[1:]
	asJSON := false
	var pos []string
	for _, a := range rest {
		switch a {
		case "--json":
			asJSON = true
		default:
			if len(a) > 1 && a[0] == '-' {
				fmt.Fprintf(stderr, "modc: unknown option %s\n%s\n", a, Usage)
				return 2
			}
			pos = append(pos, a)
		}
	}
	emit := func(v any) {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(stdout, string(b))
	}
	switch cmd {
	case "rules":
		if len(pos) != 0 {
			fmt.Fprintln(stderr, Usage)
			return 2
		}
		if asJSON {
			emit(append(append([]Rule(nil), Rules...), BuildRules...))
			return 0
		}
		for _, r := range Rules {
			fmt.Fprintf(stdout, "%-20s %s\n", r.ID, r.Text)
		}
		fmt.Fprintf(stdout, "%-20s mapc's rules of the rules block (map.json's)\n", "rules.*")
		fmt.Fprintln(stdout, "the build's findings on a game copy (the setup, modc report):")
		for _, r := range BuildRules {
			fmt.Fprintf(stdout, "%-27s %s\n", r.ID, r.Text)
		}
		return 0
	case "check", "describe":
		if len(pos) != 1 {
			fmt.Fprintln(stderr, Usage)
			return 2
		}
		r, m := Check(pos[0])
		if cmd == "check" {
			if asJSON {
				emit(r)
			} else {
				for _, f := range r.Findings {
					fmt.Fprintln(stdout, f)
				}
				if r.OK {
					fmt.Fprintf(stdout, "mod %s: ok (%d warning(s))\n", r.Mod, len(r.Findings))
				} else {
					fmt.Fprintf(stdout, "mod %s: %d error(s)\n", r.Mod, r.Errors())
				}
			}
			if !r.OK {
				return 1
			}
			return 0
		}
		if !r.OK {
			for _, f := range r.Findings {
				if f.Severity == Error {
					fmt.Fprintln(stderr, f)
				}
			}
			fmt.Fprintf(stderr, "mod %s: %d error(s): no description\n", r.Mod, r.Errors())
			return 1
		}
		lines := DescribeMod(m)
		if asJSON {
			emit(struct {
				ID    string   `json:"id"`
				Title string   `json:"title"`
				Lines []string `json:"lines"`
				Host  *HostMod `json:"host"`
			}{m.ID, m.Title, lines, m.HostMod()})
			return 0
		}
		fmt.Fprintln(stdout, m.Title)
		for _, l := range lines {
			fmt.Fprintln(stdout, l)
		}
		return 0
	}
	fmt.Fprintf(stderr, "modc: unknown command %s\n%s\n", cmd, Usage)
	return 2
}
