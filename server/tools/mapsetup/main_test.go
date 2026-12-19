package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
)

// tree is every file of a folder by its path, with its bytes.
func tree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// TestModsInstallAndRemove is MODGLUE's R4: mapsetup --mods installs tm_ranks' whole build into modctest's made-up
// copy (a host copy and a player copy): the variant records, the script package game\Data\DG_Mod_tm_ranks.package and
// the manifest with its file line; a second run changes nothing; a run without --mods takes all of it out again,
// the script package too, and gives back the copy's bytes.
func TestModsInstallAndRemove(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mods", "tm_ranks", modc.FileName))
	if err != nil {
		t.Fatal(err)
	}
	mods := t.TempDir()
	if err := os.MkdirAll(filepath.Join(mods, "tm_ranks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mods, "tm_ranks", modc.FileName), src, 0o644); err != nil {
		t.Fatal(err)
	}
	pkg := "game/Data/" + modc.ScriptPackageName("tm_ranks")
	for _, client := range []bool{false, true} {
		t.Run(map[bool]string{false: "host", true: "client"}[client], func(t *testing.T) {
			copyDir := t.TempDir()
			if err := modctest.Write(copyDir); err != nil {
				t.Fatal(err)
			}
			m, err := modctest.Manifest(copyDir)
			if err != nil {
				t.Fatal(err)
			}
			mapsetup := func(args ...string) string {
				t.Helper()
				if client {
					args = append([]string{"--client"}, args...)
				}
				var out, errb bytes.Buffer
				if c := run(append(args, copyDir), &out, &errb, m); c != 0 {
					t.Fatalf("mapsetup %v: exit %d\n%s%s", args, c, out.String(), errb.String())
				}
				return out.String()
			}
			mapsetup() // the copy without mods
			before := tree(t, copyDir)
			if before[pkg] != nil || before[modc.ManifestRel] != nil {
				t.Fatalf("mods before --mods")
			}

			out := mapsetup("--mods", mods)
			after := tree(t, copyDir)
			if len(after[pkg]) == 0 {
				t.Fatalf("no %s after --mods:\n%s", pkg, out)
			}
			recs, ok, err := modc.ReadInstalled(copyDir)
			if err != nil || !ok || len(recs) != 1 || len(recs[0].Files) != 1 || recs[0].Files[0].Rel != pkg {
				t.Fatalf("the manifest: %v %v %+v", ok, err, recs)
			}
			if !strings.Contains(string(after[modc.ManifestRel]), "\nfile "+pkg+" "+recs[0].Files[0].SHA256+"\n") {
				t.Errorf("the manifest's file line:\n%s", after[modc.ManifestRel])
			}
			for _, step := range []string{"mods", "mods' files", "mods manifest"} {
				if !strings.Contains(out, " "+step+":") && !strings.Contains(out, " "+step+" ") {
					t.Errorf("no %q step line:\n%s", step, out)
				}
			}
			for p := range after {
				if _, ok := before[p]; !ok && p != pkg && p != modc.ManifestRel {
					t.Errorf("a new file %s", p)
				}
			}

			mapsetup("--mods", mods)
			if again := tree(t, copyDir); !bytes.Equal(again[pkg], after[pkg]) || len(again) != len(after) {
				t.Errorf("a second run changed the copy")
			}

			mapsetup() // without --mods: every mod out again
			gone := tree(t, copyDir)
			if gone[pkg] != nil || gone[modc.ManifestRel] != nil {
				t.Errorf("the script package or the manifest is still there")
			}
			if len(gone) != len(before) {
				t.Errorf("%d files, before %d", len(gone), len(before))
			}
			for p, b := range before {
				if !bytes.Equal(gone[p], b) {
					t.Errorf("%s isn't as before the mod", p)
				}
			}
		})
	}
}
