package dgserver

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/setup/skinset"
)

// SKINFALL1: dgserver reads the host copy's fallback table with its record: the offered skins' pairs in the record's
// version reach Blaze (bz.SkinFallback, names and ids), a recorded skin the content doesn't offer is left out, the
// start-up line names the pairs per skin; no table leaves none (a line says so), a table of another version gives
// that skin none (a note), a broken table stops the start, and without a record nothing is read.
func TestSkinFallbackSetup(t *testing.T) {
	c, err := content.Build(filepath.Join(golden.Dir(), "assetdata"))
	if err != nil {
		t.Fatal(err)
	}
	var shaper string
	for _, it := range c.Items {
		if it.ItemType == content.ItemShaper && !it.TestingOnly && it.Asset != "" {
			shaper = it.Shaper
			break
		}
	}
	if err := c.AddCustomSkins([]content.CustomSkin{{Name: "fixture_one", Shaper: shaper, CatalogID: content.SkinCatalogID("fixture_one")}}); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(t.TempDir(), "Dawngate")
	if err := os.MkdirAll(filepath.Join(host, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{gmsDir: host}
	start := func() (*blaze.Server, string, error) {
		t.Helper()
		bz := &blaze.Server{Content: c}
		if err := cfg.skinGuard(bz, c); err != nil {
			t.Fatal(err)
		}
		line, err := cfg.skinFallback(bz)
		return bz, line, err
	}
	// no record: nothing read
	if bz, line, err := start(); err != nil || line != "" || bz.SkinFallback != nil {
		t.Errorf("no record: %q %v %v", line, err, bz.SkinFallback)
	}
	one, other := sha256.Sum256([]byte("one")), sha256.Sum256([]byte("other"))
	rec := skinset.Set{Skins: []skinset.Skin{{Name: "fixture_one", Version: hex.EncodeToString(one[:])},
		{Name: "fixture_other", Version: hex.EncodeToString(other[:])}}}
	if err := skinset.WriteCopy(host, rec); err != nil {
		t.Fatal(err)
	}
	// a record without a table
	if bz, line, err := start(); err != nil || bz.SkinFallback != nil || !strings.Contains(line, "none in the host copy") {
		t.Errorf("no table: %q %v %v", line, err, bz.SkinFallback)
	}
	pairs := func(name string) []skinset.FallbackPair {
		return []skinset.FallbackPair{
			skinset.NewFallbackPair(name, name+".Noun", "shadow_assassin.Noun"),
			skinset.NewFallbackPair(name, name+"_DollGhost.Noun", "shadow_assassin_DollGhost.Noun"),
			skinset.NewFallbackPair(name, name+"_mantle_smoke_effect.ServerEventDef", "shadow_assassin_mantle_smoke_effect.ServerEventDef"),
		}
	}
	table := skinset.Fallback{Skins: []skinset.FallbackSkin{
		{Name: "fixture_one", Version: rec.Skins[0].Version, Pairs: pairs("fixture_one")},
		{Name: "fixture_other", Version: rec.Skins[1].Version, Pairs: pairs("fixture_other")},
	}}
	if err := skinset.WriteFallback(host, table); err != nil {
		t.Fatal(err)
	}
	bz, line, err := start()
	if err != nil {
		t.Fatal(err)
	}
	if line != "skin fallback table: fixture_one 3 pairs (1 Noun, 1 ghost, 0 per-skin nouns, 1 defs)" {
		t.Errorf("the start-up line: %s", line)
	}
	got := bz.SkinFallback["fixture_one"]
	if len(bz.SkinFallback) != 1 || len(got) != 3 || got[0].Asset != "fixture_one.Noun" ||
		got[0].AssetID != content.AssetID("fixture_one.Noun") || got[0].TwinID != 0x3BB11B9B || got[2].Kind != skinset.FallbackDef {
		t.Errorf("the pairs: %+v", bz.SkinFallback)
	}
	// the table of another version: no pairs for that skin
	table.Skins[0].Version = strings.Repeat("f", 64)
	if err := skinset.WriteFallback(host, table); err != nil {
		t.Fatal(err)
	}
	if bz, line, err := start(); err != nil || len(bz.SkinFallback) != 0 ||
		line != "skin fallback table: none; no pairs for fixture_one: the table's version ffffffffffffffff isn't the record's "+
			hex.EncodeToString(one[:8]) {
		t.Errorf("another version: %q %v %v", line, err, bz.SkinFallback)
	}
	// a broken table stops the start
	if err := os.WriteFile(skinset.FallbackPath(host), []byte("format 1\npair x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := start(); err == nil {
		t.Error("a broken table taken")
	}
}
