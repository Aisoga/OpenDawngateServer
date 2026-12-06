package skinc

import (
	"os"
	"path/filepath"
	"testing"
)

// skinFolders are the repository's skin packages (skins/<name>, beside server/): none in the public repository, where
// the test that reads them skips.
func skinFolders(t *testing.T) []string {
	t.Helper()
	dirs, err := SetDirs(filepath.Join("..", "..", "..", "..", "skins"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Skip("no skin package in the repository's skins folder")
	}
	return dirs
}

// Build 854: every skin package of the repository's skins folder passes every rule, and the folder builds as one set
// (the setup's mapsetup --skins), its effects too.
func TestSkinFoldersGame(t *testing.T) {
	dirs := skinFolders(t)
	g := game(t)
	set := Check(dirs, g)
	for _, s := range set {
		if !s.OK() || len(s.Findings) != 0 {
			t.Errorf("%s: %v", s.Name, s.Findings)
		}
	}
	b, err := BuildSet(g, OKSkins(set))
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Skins) != len(dirs) {
		t.Errorf("%d of %d skins built", len(b.Skins), len(dirs))
	}
}
