package modedit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/testgame"
)

// The tests on the game's own files (testgame: skipped without them).

// R10: every starting point the page lists makes a mod that opens without a finding, and does what its line says.
func TestTemplates(t *testing.T) {
	if _, err := os.Stat(filepath.Join(pagesDir, "templates")); err != nil {
		t.Skip("no editor page here:", err)
	}
	r := newRig(t, testgame.Dir(t), false)
	list := r.ok("/api/state", nil)["templates"].([]any)
	var ids []string
	for _, x := range list {
		m := x.(object)
		id := m["id"].(string)
		ids = append(ids, id)
		if m["line"] == "" || m["title"] == "" {
			t.Errorf("%v", m)
		}
		n := r.ok("/api/new", object{"title": "New " + m["title"].(string), "from": id})["id"].(string)
		c := r.ok("/api/check/"+n, object{})
		if f := findings(c); len(f) != 0 || c["inspect"].(object)["ok"] != true {
			t.Errorf("%s: %v", id, f)
		}
		text := strings.ToLower(r.read(n))
		if strings.Contains(text, "gold: ") || strings.Contains(strings.ToLower(m["line"].(string)), "gold") {
			t.Errorf("%s says gold, not vim", id)
		}
	}
	if strings.Join(ids, " ") != "empty quick_games early_ranks ultimate_five" {
		t.Errorf("the starting points: %v", ids)
	}
	lv := r.ok("/api/check/new_ultimate_five", object{})["inspect"].(object)["levelling"].(object)
	if lv["ultimateRanks"] != 5.0 || lv["ultimateAuto"] != true || lv["abilityRanks"] != 5.0 {
		t.Errorf("Ultimate Five: %v", lv)
	}
}

// A copy of a mod with maps never pushes the original out: with both in one folder the setup's own set (BuildModSet
// in ReadFolder's order) builds the original and leaves the copy out; without the original it builds the copy.
func TestCopyBesideOriginal(t *testing.T) {
	game := testgame.Dir(t)
	r := newRig(t, game, false)
	id := r.put(filepath.Join(testMods, "tm_maps"))
	mine := r.ok("/api/copy/"+id, object{"title": "A First One"})["id"].(string)
	build := func() (built, left []string) {
		g, err := modc.OpenCopy(game, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer g.Close()
		g.BuildMap = func(m *mapc.Map, others []mapc.Other) ([]byte, error) {
			in, err := mapc.ReadInputs(game)
			if err != nil {
				return nil, err
			}
			b, _, err := mapc.Build(m, in, mapc.SharedMesh{}, others)
			return b, err
		}
		pkgs, errs := modc.ReadFolder(r.c.Mods)
		if len(errs) > 0 {
			t.Fatal(errs)
		}
		b, l, err := modc.BuildModSet(pkgs, g, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range b {
			built = append(built, x.ID)
		}
		for _, x := range l {
			left = append(left, x.ID)
			t.Logf("%s: %s", x.ID, x.Why)
		}
		return built, left
	}
	if b, l := build(); strings.Join(b, " ") != id || strings.Join(l, " ") != mine {
		t.Errorf("built %v, left out %v", b, l)
	}
	r.ok("/api/delete/"+id, object{})
	if b, l := build(); strings.Join(b, " ") != mine || len(l) != 0 {
		t.Errorf("without the original: built %v, left out %v", b, l)
	}
}
