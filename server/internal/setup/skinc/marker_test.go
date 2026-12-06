package skinc

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawngate/server/internal/setup/skinset"
)

// SKINDIST2: the delivery's marker (skinset.MarkerFile) beside a package's files is not the package's: Load neither
// reads nor counts it, so a delivered package checks and builds (and versions) as the same folder without it; a
// folder of that name is still refused, as is the marker inside a sub-folder.
func TestMarkerIgnored(t *testing.T) {
	dir := emptyPackage(t, "kindra_marked")
	m := skinset.MarkerText(skinset.Marker{Server: "Test (127.0.0.1)", Skin: "kindra_marked",
		Package: "0000000000000000000000000000000000000000000000000000000000000000",
		Version: "1111111111111111111111111111111111111111111111111111111111111111"}, time.Unix(0, 0))
	if err := os.WriteFile(filepath.Join(dir, skinset.MarkerFile), m, 0o644); err != nil {
		t.Fatal(err)
	}
	p, fs := Load(dir)
	if len(fs) != 0 || len(p.Files) != 0 {
		t.Fatalf("with the marker: %v, files %v", fs, p.Files)
	}
	if err := os.MkdirAll(filepath.Join(dir, "paint"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "paint", skinset.MarkerFile), m, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, fs := Load(dir); len(fs) != 1 || fs[0].Rule != RuleFilesUnknown {
		t.Errorf("the marker in paint/: %v", fs)
	}
	other := emptyPackage(t, "kindra_dirmark")
	if err := os.MkdirAll(filepath.Join(other, skinset.MarkerFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, fs := Load(other); len(fs) != 1 || fs[0].Rule != RuleFilesUnknown {
		t.Errorf("a folder named like the marker: %v", fs)
	}
}
