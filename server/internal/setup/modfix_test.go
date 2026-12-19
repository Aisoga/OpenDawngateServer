package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
)

// TestModsFolderCheckFailNamesMod (MODFIX R3): a package of the mods folder that fails its check is left out under
// its id (LeftMods: the launcher's row), with modc.CheckFailed's text, whose first finding reads back
// (ParseCheckFailed); the SKIPPED line still names the mods folder; a second setup that takes the kept build gives
// the same single entry (the folder's own entries are never kept in the build record).
func TestModsFolderCheckFailNamesMod(t *testing.T) {
	copyDir, m := modsCopy(t)
	mods := t.TempDir()
	copyModFixture(t, mods, "tm_rules")
	scratch := t.TempDir()
	copyModFixture(t, scratch, filepath.Join("bad", "levelling.points", "tm_bad"))
	if err := os.Rename(filepath.Join(scratch, "bad", "levelling.points", "tm_bad"), filepath.Join(mods, "tm_bad")); err != nil {
		t.Fatal(err)
	}
	useBuildID(t, "modfix-test")
	root := t.TempDir()
	for run := 1; run <= 2; run++ {
		s := &Setup{Out: &bytes.Buffer{}, Manifest: m, Mods: mods, Layout: Layout{Root: root}}
		if err := s.MapSteps(copyDir, false); err != nil {
			t.Fatalf("%v %v", err, s.Lines())
		}
		if s.modBuilds[copyDir].kept != (run == 2) {
			t.Errorf("run %d: kept %v (the second run takes the kept build)", run, s.modBuilds[copyDir].kept)
		}
		left := s.LeftMods(copyDir)
		if len(left) != 1 || left[0].ID != "tm_bad" || !strings.HasPrefix(left[0].Why, "left out: mod tm_bad (") {
			t.Fatalf("run %d: left %+v", run, left)
		}
		rule, msg, ok := modc.ParseCheckFailed(left[0].Why)
		if !ok || rule != modc.RuleLevellingPoints || !strings.HasPrefix(msg, "at level 2 a player has had 4 points") {
			t.Errorf("run %d: the reason reads back as %q %q %v", run, rule, msg, ok)
		}
		out := s.Out.(*bytes.Buffer).String()
		if !strings.Contains(out, "the mods folder: left out: mod tm_bad (") {
			t.Errorf("run %d: the SKIPPED line:\n%s", run, out)
		}
		recs, _, _ := modc.ReadInstalled(copyDir)
		if len(recs) != 1 || recs[0].ID != "tm_rules" {
			t.Errorf("run %d: installed %+v", run, recs)
		}
	}
}
