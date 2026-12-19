package modc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/mapc"
)

// MODFIX2-GO round 2: the review MODFIX2-GO-f52601f3's F3 (archive paths by the depot's key) and F4 (links).

// TestPathKey (F3): the depot's key is FNV-1 of the lower-cased path with `\` read as `/` (Package_HashPath).
func TestPathKey(t *testing.T) {
	if PathKey(`AssetData\Binary\X.Level.bin`) != PathKey("assetdata/binary/x.level.bin") {
		t.Error("case or separator changes the key")
	}
	if PathKey("a") == PathKey("b") {
		t.Error("no hash")
	}
}

// TestPathCollisionAdded (F3): a mod whose bundled map's Level file has the depot key of a file of another of the
// copy's archives (a setup-added zz_*.snap, Game.AddedFiles) is left out with build.path-collision.
func TestPathCollisionAdded(t *testing.T) {
	g := madeUpGame(t)
	g.BuildMap = madeUpBundledBuild(t, g)
	added := "UI/Scaleform/Test/added.gfx"
	name := "TM_" + fnvSearch(t, "assetdata/binary/tm_", ".level.bin", PathKey(added))
	if PathKey(mapc.AssetEntry(name+".Level")) != PathKey(added) {
		t.Fatalf("the search: %s", name)
	}
	g.AddedFiles = map[uint32]string{PathKey(added): added + " (zz_TestAdded.snap)"}
	m := modWithMap(t, "tm_padd", modJSON("tm_padd", "Path Added", `"maps": "own"`), name, "tmpadd")
	built, left, err := BuildSet([]Package{{Mod: m}}, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 0 || len(left) != 1 || !strings.Contains(left[0].Why, "zz_TestAdded.snap") {
		t.Fatalf("built %d, left %+v", len(built), left)
	}
}

// TestPathCollisionTwoMods (F3): two mods whose bundled maps' files share a depot key: the later is left out with
// build.path-collision, naming the earlier by its title.
func TestPathCollisionTwoMods(t *testing.T) {
	g := madeUpGame(t)
	g.BuildMap = madeUpBundledBuild(t, g)
	first := "TM_PathOne"
	second := "TM_" + fnvSearch(t, "assetdata/binary/tm_", ".level.bin", PathKey(mapc.AssetEntry(first+".Level")))
	a := modWithMap(t, "tm_pa", modJSON("tm_pa", "Path One", `"maps": "own"`), first, "tmpa")
	b := modWithMap(t, "tm_pb", modJSON("tm_pb", "Path Two", `"maps": "own"`), second, "tmpb")
	built, left, err := BuildSet([]Package{{Mod: a}, {Mod: b}}, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(built) != 1 || built[0].ID != "tm_pa" || len(left) != 1 || left[0].ID != "tm_pb" {
		t.Fatalf("built %d, left %+v", len(built), left)
	}
	if title, ok := TogetherWith(left[0].Why); !ok || title != "Path One" || !strings.Contains(left[0].Why, "path key") {
		t.Errorf("the reason %q", left[0].Why)
	}
}

// junction makes link a directory junction to target (cmd's mklink /J; no admin right needed). Skips where it can't.
func junction(t *testing.T, link, target string) {
	t.Helper()
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("no junction: %v %s", err, out)
	}
}

// TestLinkRefused (F4): a mod folder whose maps\ is a junction is refused by Check (mod.files) before anything behind
// the link is read (the package there is broken: reading it would give maps.check), and Load refuses it too; a mod
// folder that is itself a junction as well.
func TestLinkRefused(t *testing.T) {
	behind := t.TempDir()
	if err := os.MkdirAll(filepath.Join(behind, "TM_Broken"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(behind, "TM_Broken", mapc.FileName), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := writeRaw(t, "tm_link", modJSON("tm_link", "Link", `"maps": "own"`))
	junction(t, filepath.Join(dir, MapsDir), behind)
	r, m := Check(dir)
	if r.OK || m != nil || !hasRule(r.Findings, RuleFiles) {
		t.Fatalf("Check: %v (mod read: %v)", r.Findings, m != nil)
	}
	for _, f := range r.Findings {
		if f.Rule != RuleFiles || !strings.Contains(f.Message, "link") {
			t.Errorf("read behind the link: %s", f)
		}
	}
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "link") {
		t.Errorf("Load: %v", err)
	}
	// the mod's folder itself a junction
	real := writeRaw(t, "tm_real", modJSON("tm_real", "Real", ""))
	outer := filepath.Join(t.TempDir(), "tm_real")
	junction(t, outer, real)
	if r, _ := Check(outer); r.OK || !hasRule(r.Findings, RuleFiles) {
		t.Errorf("a junction as the folder: %v", r.Findings)
	}
}
