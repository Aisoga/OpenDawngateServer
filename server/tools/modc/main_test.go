package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/testgame"
)

// The command is modc.Run (its own tests are in internal/setup/modc): the fixture checks and describes from here too.
func TestCommand(t *testing.T) {
	var out, errb bytes.Buffer
	dir := filepath.Join("..", "..", "testdata", "mods", "tm_ranks")
	if c := modc.Run([]string{"check", dir}, &out, &errb); c != 0 || !strings.Contains(out.String(), "ok") {
		t.Errorf("check: %d %s %s", c, out.String(), errb.String())
	}
	out.Reset()
	if c := modc.Run([]string{"describe", dir}, &out, &errb); c != 0 || !strings.HasPrefix(out.String(), "Test Ranks") {
		t.Errorf("describe: %d %s", c, out.String())
	}
}

// TestReportCommand: the report's usage errors (exit 2) and a failing mod (exit 1) need no game copy; with the copy
// (testgame) the fixture's report names Fenmore's Q and R damage and ends with the totals (A3 of MOD3).
func TestReportCommand(t *testing.T) {
	var out, errb bytes.Buffer
	dir := filepath.Join("..", "..", "testdata", "mods", "tm_ranks")
	for _, args := range [][]string{{}, {dir}, {"--copy", "x"}, {dir, "--copy"}, {dir, "--copy", "x", "--nope"}} {
		if c := modc.RunReport(args, &out, &errb); c != 2 {
			t.Errorf("%v: exit %d", args, c)
		}
	}
	bad := filepath.Join("..", "..", "testdata", "mods", "bad", "mod.format", "tm_bad")
	if c := modc.RunReport([]string{bad, "--copy", "x"}, &out, &errb); c != 1 {
		t.Errorf("a failing mod: exit %d", c)
	}
	game := testgame.Find()
	if game == "" {
		t.Skip("no game copy (testgame)")
	}
	out.Reset()
	if c := modc.RunReport([]string{dir, "--copy", game}, &out, &errb); c != 0 {
		t.Fatalf("exit %d: %s", c, errb.String())
	}
	text := out.String()
	for _, want := range []string{
		"    damage 65/115/165/215/265 -> 60/100/140/180/220/260  exception (Q) (linear: 65/105/145/185/225/265)",
		"  modifier_Alpha_R_WolfPackHandler -> modifier_Alpha_R_WolfPackHandler_mod_tm_ranks\n    damage 45/75/105 -> 45/65/85/105  linear (R)",
		"abilities.exception-unused (abilities.exceptions[1])",
		"\nTotals: ",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
}
