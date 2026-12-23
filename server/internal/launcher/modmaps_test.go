package launcher

import (
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/testgame"
)

// MODMAPS: a mod's own maps on a player's copy.

// TestModRowTitleAndDescription (MODTEXT R2): a mod's row shows only its title, its own description as one line (none
// without one) and its state: no generated line (the maps it brings, its ranks, its rules, where it is played), no note
// on its build; the same for a mod with bundled maps (tm_maps), one with rules and no description (tm_rules) and one
// with a description (tm_ranks), installed or the player's own.
func TestModRowTitleAndDescription(t *testing.T) {
	exe := t.TempDir()
	dir := ModsDir(exe)
	for _, id := range []string{"tm_maps", "tm_rules", "tm_ranks"} {
		copyTree(t, modFixture(id), filepath.Join(dir, id))
	}
	ranks, err := modc.Load(filepath.Join(dir, "tm_ranks"))
	if err != nil || ranks.Description == "" || len(modc.DescribeMod(ranks)) < 2 {
		t.Fatalf("the fixture tm_ranks: %v", err)
	}
	want := map[string]struct {
		title string
		lines []string
	}{
		"tm_maps":  {"Test Own Maps", nil},
		"tm_rules": {"Test Rules", nil},
		"tm_ranks": {"Test Ranks", []string{ranks.Description}},
	}
	copyDir := t.TempDir()
	for _, thisPC := range []bool{false, true} {
		rows := buildMods(thisPC, nil, dir, copyDir, DefaultContentChoice(), map[string]string{})
		if len(rows) != 3 {
			t.Fatalf("rows %+v", rows)
		}
		for _, r := range rows {
			w := want[r.Name]
			if r.Title != w.title || strings.Join(r.Lines, "|") != strings.Join(w.lines, "|") || r.About != "" ||
				r.Why != "" || r.State != itemOwn {
				t.Errorf("%s: %+v", r.Name, r)
			}
		}
	}
	// the description is cleaned and cut to the row's line
	if got := modLines("Two\nlines " + strings.Repeat("x", 300)); len(got) != 1 || len([]rune(got[0])) != modLineMax ||
		strings.ContainsAny(got[0], "\n") {
		t.Errorf("a long description: %q", got)
	}
	if got := modLines("  "); got != nil {
		t.Errorf("a blank description: %q", got)
	}
}

// TestRealModDeliveryMaps is R7 end to end on the untouched build (testgame, only read; skipped without it): a real
// dgserver whose host copy's manifest holds tm_maps' build with its bundled map offers the mod and hands it out
// through its tunnel; a front delivers it into a player's mods folder, verified by building it with the setup's own
// game of the copy (the bundled map built by the setup's map builder) to the server's version; built again from the
// delivered folder, the mod holds its map as one of its levels, with the map's Level and catalog entry in its build.
func TestRealModDeliveryMaps(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.98's ports")
	}
	lockAddresses(t)
	game := testgame.Dir(t)
	newSetup := func() *setup.Setup { return &setup.Setup{Out: &bytes.Buffer{}} }
	g, err := newSetup().ModGame(game)
	if err != nil {
		t.Fatal(err)
	}
	serverMods := t.TempDir()
	copyTree(t, modFixture("tm_maps"), filepath.Join(serverMods, "tm_maps"))
	_, mod := modc.Check(filepath.Join(serverMods, "tm_maps"))
	b, _, err := modc.BuildMod(mod, g, nil)
	g.Close()
	if err != nil || modc.Errors(b.Findings) > 0 {
		t.Fatalf("the server's build: %v %v", err, b.Findings)
	}
	rec := b.Record()
	gw, pin := serveModsFrom(t, "127.0.9.98", serverMods, []modc.Installed{rec})

	modsDir := filepath.Join(t.TempDir(), "mods")
	var mu sync.Mutex
	var lines []string
	var log bytes.Buffer
	f := &Front{Log: logging.New(&log), listCopy: game, Ports: DefaultFrontPorts, TunnelIP: net.ParseIP("127.0.0.1"),
		ModDownload: &ModDownload{Dir: modsDir, Limits: moddist.DefaultLimits(), BeforeStart: true,
			Want:   func(id string) bool { return id == "tm_maps" },
			Verify: func(copy string) (moddist.Verifier, func()) { return setupVerifier(newSetup(), copy) },
			Notify: func(l string) { mu.Lock(); lines = append(lines, l); mu.Unlock() }}}
	deliverModsOnce(t, f, gw, "srv", pin)
	mk, ok := moddist.Delivered(modsDir, "tm_maps")
	if !ok || mk.Version != rec.Version {
		t.Fatalf("tm_maps not delivered (%+v, the server's %s)\n%s\n%s", mk, rec.Version, strings.Join(lines, "\n"), log.String())
	}
	if _, err := os.Stat(filepath.Join(modsDir, "tm_maps", "maps", "TM_ModMap", mapc.FileName)); err != nil {
		t.Errorf("the delivered mod lacks its map: %v", err)
	}
	// built again from the delivered folder, as the player's setup does
	g, err = newSetup().ModGame(game)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	_, got := modc.Check(filepath.Join(modsDir, "tm_maps"))
	pb, _, err := modc.BuildMod(got, g, nil)
	if err != nil || pb.Version != rec.Version {
		t.Fatalf("the player's build %v: %s, the server's %s", err, pb.Version, rec.Version)
	}
	level := false
	for _, l := range pb.Levels {
		level = level || (l.Base == "TM_ModMap" && l.Kind == modc.LevelBundled)
	}
	file, entry := false, false
	for _, fl := range pb.Source.Files {
		file = file || strings.EqualFold(fl.Name, mapc.AssetEntry("TM_ModMap.Level"))
	}
	for _, e := range pb.Source.Entries {
		entry = entry || strings.EqualFold(e.Name, "TM_ModMap.Level")
	}
	if !level || !file || !entry {
		t.Errorf("the player's build: level %v, the Level's file %v, its catalog entry %v (%d files)", level, file, entry,
			len(pb.Source.Files))
	}
	t.Logf("tm_maps delivered at version %s: %d files of its own", pb.Version, len(pb.Source.Files))
}
