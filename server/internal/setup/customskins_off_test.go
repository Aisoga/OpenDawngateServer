package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/testgame"
)

// SKINFALL5, build 854 (skipped without the game files): a player copy's set from one skins folder holding a server's
// delivered kindra_kit (in the server's version, last_server.txt naming it) and the player's own kindra_fx. With skin
// downloads on the build holds both (the server's first); with them off (skinset.ForPlayerOwn) only the player's own,
// the delivered package left out with the switch's reason and still on disk; on again, both are back. The copy's
// record is the build's set (stepSkinsRecord, TestSkinSetChanges), so the hello names exactly that.
func TestPlayerSetDownloadsOffGame(t *testing.T) {
	game := testgame.Dir(t)
	fixtures := filepath.Join("..", "..", "testdata", "skins", "good")
	dir := t.TempDir()
	for _, n := range []string{"kindra_kit", "kindra_fx"} {
		copyTree(t, filepath.Join(fixtures, n), filepath.Join(dir, n))
	}
	build := func(sel skinset.Selection) *skinBuild {
		t.Helper()
		s := &Setup{Out: &bytes.Buffer{}, Skins: dir, SkinSet: &sel}
		b := s.customSkins(game)
		if b.err != nil {
			t.Fatal(b.err)
		}
		return b
	}
	kit := build(skinset.Selection{Dir: dir, Dirs: []string{filepath.Join(dir, "kindra_kit")}}).set.Version("kindra_kit")
	if !skinset.ValidVersion(kit) {
		t.Fatalf("kindra_kit's version %q", kit)
	}
	const server = "A (127.0.0.4)"
	m := skinset.Marker{Server: server, Skin: "kindra_kit", Package: strings.Repeat("0", 64), Version: kit}
	if err := os.WriteFile(filepath.Join(dir, "kindra_kit", skinset.MarkerFile), skinset.MarkerText(m, time.Now()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := skinset.WriteServer(dir, skinset.Set{Server: server, Skins: []skinset.Skin{{Name: "kindra_kit", Version: kit}}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		what   string
		off    bool
		names  string
		server string
	}{{"on", false, "kindra_kit,kindra_fx", server}, {"off", true, "kindra_fx", ""}, {"on again", false, "kindra_kit,kindra_fx", server}} {
		pick := skinset.ForPlayer
		if step.off {
			pick = skinset.ForPlayerOwn
		}
		sel, err := pick(dir)
		if err != nil {
			t.Fatal(err)
		}
		b := build(sel)
		if got := strings.Join(b.set.Names(), ","); got != step.names || b.set.Server != step.server {
			t.Errorf("%s: the copy's set %s (server %q), want %s (%q)", step.what, got, b.set.Server, step.names, step.server)
		}
		if step.off && (len(b.left) != 1 || b.left[0].Name != "kindra_kit" || !strings.Contains(b.left[0].Why, "skin downloads are off")) {
			t.Errorf("off: left %+v", b.left)
		}
		if _, ok, err := skinset.Delivered(filepath.Join(dir, "kindra_kit")); !ok || err != nil {
			t.Errorf("%s: the delivered package is gone from the folder (%v)", step.what, err)
		}
	}
}
