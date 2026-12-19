package modc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/mapmm"
	"dawngate/server/internal/setup/testgame"
)

// realGame is the untouched build's game files (testgame: $DAWNGATE_GAME or the main checkout's
// client\ia_Dawngate\Dawngate, only read) with MM_Map_v3's archive built in memory as the setup builds it, and its
// map inputs for bundled maps. Skips without the game.
func realGame(t *testing.T) *Game {
	t.Helper()
	dir := testgame.Dir(t)
	g, err := OpenCopy(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	read := func(rel string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var in mapmm.Inputs
	for i, dst := range []*[]byte{&in.Images, &in.SMMap, &in.Anshavar3, &in.Anshavar4, &in.AssetData} {
		*dst = read(mapmm.Sources[i])
	}
	if g.MM, err = mapmm.Build(in); err != nil {
		t.Fatal(err)
	}
	g.BuildMap = func(m *mapc.Map, others []mapc.Other) ([]byte, error) {
		var bs [][]byte
		for _, rel := range mapc.Sources {
			bs = append(bs, read(rel))
		}
		min := mapc.Inputs{SMMap: bs[0], Anshavar3: bs[1], Anshavar4: bs[2], AssetData: bs[3]}
		min.Archive = func(name string) ([]byte, error) {
			return os.ReadFile(filepath.Join(dir, "game", "Data", name))
		}
		b, _, err := mapc.Build(m, min, mapc.SharedMesh{}, others)
		return b, err
	}
	return g
}

// TestRealCopy is R8's second half (A4): tm_ranks built against the untouched build, for every shaper, with its
// counts and version; the same build twice gives the same bytes.
func TestRealCopy(t *testing.T) {
	g := realGame(t)
	m := checkGood(t, "tm_ranks")
	b, err := Build(m, g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range b.Findings {
		t.Log(f)
	}
	if Errors(b.Findings) > 0 {
		t.Fatalf("the build has errors")
	}
	c := b.Counts
	t.Logf("tm_ranks on the build: Levels %d (tunings %d, level files %d), Nouns %d (ghosts %d), PlayerClasses %d, "+
		"ClassAttributes %d, collection items %d, files %d (%d bytes), version %s", c.Levels, c.Tunings, c.LevelFiles,
		c.Nouns, c.Ghosts, c.PlayerClasses, c.ClassAttributes, c.Items, c.Files, c.Bytes, b.Version)
	if len(g.shapers) < 30 || c.PlayerClasses != len(g.shapers) || c.ClassAttributes != len(g.shapers) {
		t.Errorf("%d shapers, %d PlayerClasses, %d ClassAttributes: want one each for every shaper", len(g.shapers),
			c.PlayerClasses, c.ClassAttributes)
	}
	if c.Levels != 2 || c.Items != c.Nouns || c.Ghosts != c.Nouns {
		t.Errorf("want 2 Levels and one item and ghost a Noun: %+v", c)
	}
	var shaperNouns int
	for _, s := range g.shapers {
		shaperNouns += len(s.Nouns)
	}
	if c.Nouns != shaperNouns {
		t.Errorf("%d variant Nouns, %d shipped shaper Nouns", c.Nouns, shaperNouns)
	}
	again, err := Build(m, realGame(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != b.Version {
		t.Errorf("a second build gives version %s, the first %s", again.Version, b.Version)
	}
	for _, l := range b.Levels {
		t.Logf("level %s -> %s (LevelId %d)", l.Base, l.Variant, l.LevelID)
	}
	for _, n := range b.Nouns {
		if strings.HasPrefix(n.Base, "alpha") {
			t.Logf("noun %s -> %s", n.Base, n.Variant)
		}
	}
}

// TestRealBundled: tm_maps (maps "own", one bundled map, one bundled skin) on the untouched build: its bundled map
// is built into the mod's own part (its archive's files and catalog entries, no archive slot), it changes none of
// the map's tunings (no variant Level), the bundled skin is left out with a warning.
func TestRealBundled(t *testing.T) {
	g := realGame(t)
	b, err := Build(checkGood(t, "tm_maps"), g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if Errors(b.Findings) != 0 || len(b.Findings) != 1 || b.Findings[0].Rule != RuleSkinsUnbuilt {
		t.Fatalf("findings %v", b.Findings)
	}
	if len(b.Levels) != 1 || b.Levels[0].Base != "TM_ModMap" || b.Levels[0].Kind != LevelBundled || b.Levels[0].Variant != "" {
		t.Errorf("levels %+v", b.Levels)
	}
	if b.Counts.BundledMaps != 1 || !hasFile(b, mapc.AssetEntry("TM_ModMap.Level")) {
		t.Errorf("counts %+v", b.Counts)
	}
	if _, ok := entry(b, "TM_ModMap.Level"); !ok {
		t.Errorf("no catalog entry for the bundled map's Level")
	}
	t.Logf("tm_maps: %d files (%d bytes), version %s", b.Counts.Files, b.Counts.Bytes, b.Version)
}
