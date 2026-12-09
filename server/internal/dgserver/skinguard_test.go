package dgserver

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/tunnel"
)

// SKINGUARD: the server's versions are the host copy's record's, for the skins it offers only (a recorded skin the
// content doesn't offer is left out); without a record none is known; the flags reach Blaze; a broken record stops
// the start.
func TestSkinGuardSetup(t *testing.T) {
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
	if err := c.AddCustomSkins([]content.CustomSkin{{Name: "fixture_ember", Shaper: shaper, CatalogID: content.SkinCatalogID("fixture_ember")}}); err != nil {
		t.Fatal(err)
	}
	host := filepath.Join(t.TempDir(), "Dawngate")
	if err := os.MkdirAll(filepath.Join(host, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	trust, _ := blaze.ParseSkinTrust("127.0.0.3")
	cs, _ := blaze.ParseClientSkins("127.0.4.2=")
	cfg := config{gmsDir: host, skinTrust: trust, clientSkins: cs}
	bz := &blaze.Server{}
	if err := cfg.skinGuard(bz, c); err != nil {
		t.Fatal(err)
	}
	if len(bz.SkinVersions) != 0 || bz.SkinTrust.String() != "127.0.0.3" ||
		len(bz.ClientSkins[netip.MustParseAddr("127.0.4.2")]) != 0 || bz.SkinServed("fixture_ember") {
		t.Errorf("no record: %+v", bz)
	}
	ember, other := sha256.Sum256([]byte("ember")), sha256.Sum256([]byte("other"))
	if err := skinset.WriteCopy(host, skinset.Set{Skins: []skinset.Skin{{Name: "fixture_ember", Version: hex.EncodeToString(ember[:])},
		{Name: "fixture_other", Version: hex.EncodeToString(other[:])}}}); err != nil {
		t.Fatal(err)
	}
	bz = &blaze.Server{Content: c}
	if err := cfg.skinGuard(bz, c); err != nil {
		t.Fatal(err)
	}
	if len(bz.SkinVersions) != 1 || bz.SkinVersions["fixture_ember"] != ember {
		t.Errorf("the record's versions: %v", bz.SkinVersions)
	}
	bz.ClientSkins = map[netip.Addr][]tunnel.InstalledSkin{}
	if line := bz.DescribeSkinGuard(); line != "skin guard: a custom skin enters a player's lists when its own client holds "+
		"the server's version; a client that lacks it is shown the shaper's default skin (a skin without a fallback table, or "+
		"a match host without the feature: offered only when every client of the game holds it); by version: fixture_ember "+
		hex.EncodeToString(ember[:8])+" (the host copy's record); clients without the tunnel: --trust-skins 127.0.0.3" {
		t.Errorf("the start-up line: %s", line)
	}
	if err := os.WriteFile(skinset.RecordPath(host), []byte("broken\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := cfg.skinGuard(&blaze.Server{}, c); err == nil {
		t.Error("a broken record taken")
	}
}
