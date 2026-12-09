package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skins_required is gone: a Start-Server.ini that still has it (any value) starts as before, with one note naming the
// key as gone; the ini a new start writes has no such key.
func TestSkinsRequiredGone(t *testing.T) {
	dir := release(t)
	ini := filepath.Join(dir, ServerConfigName)
	run(t, RunServer, dir, "--check", "--non-interactive") // writes the config file
	if raw, _ := os.ReadFile(ini); strings.Contains(string(raw), SkinsRequiredKey) {
		t.Errorf("the new config file has %s:\n%s", SkinsRequiredKey, raw)
	}
	code, before := run(t, RunServer, dir, "--check", "--non-interactive")
	note := "  note: " + ini + ": skins_required is gone and ignored: a player whose game lacks a custom skin now plays " +
		"and is shown the shaper's default skin instead (delete the line)\n"
	for _, v := range []string{"on", "off", "maybe"} {
		SetKey(ini, SkinsRequiredKey, v)
		got, out := run(t, RunServer, dir, "--check", "--non-interactive")
		if got != code || strings.Count(out, "skins_required") != 1 || !strings.Contains(out, note) {
			t.Errorf("skins_required = %s: exit %d (without it %d)\n%s", v, got, code, out)
		}
		if strings.Count(strings.ReplaceAll(out, note, ""), "\n") != strings.Count(before, "\n") {
			t.Errorf("skins_required = %s: more than the note changed\n--- without\n%s\n--- with\n%s", v, before, out)
		}
	}
}
