package skindist

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/skinc"
)

// The delivery's readers on any bytes (SKINSEC): what a server sends reaches them on every player's machine before
// anything else does. CI runs each for a few seconds (build.yml); a longer local run:
// go test -run=^$ -fuzz=^FuzzUnpack$ -fuzztime=5m ./internal/skindist

// FuzzUnpack: a bundle through Unpack and, when it unpacks, the compiler's checks without the game (skinc.Check, as
// the client's verify-build runs them first). Nothing may be written outside the package's folder. Seeds: the public
// good fixtures' bundles.
func FuzzUnpack(f *testing.F) {
	for _, n := range []string{"kindra_kit", "kindra_swap", "kindra_fx", "kindra_fxrules", "basko_fxrules", "kindra_geo"} {
		p, ok := FolderPackage(fixture("good/" + n))
		if !ok {
			continue
		}
		var b bytes.Buffer
		p.WriteTo(&b)
		f.Add(b.Bytes())
	}
	lim := DefaultLimits()
	lim.Total, lim.File = 4<<20, 4<<20 // keep an input's writes small; the bounds' own tests are TestUnpackRefuses'
	f.Fuzz(func(t *testing.T, b []byte) {
		root := t.TempDir()
		dir := filepath.Join(root, "pkg", "kindra_fuzz")
		os.MkdirAll(filepath.Dir(dir), 0o755)
		u, err := Unpack(bytes.NewReader(b), dir, lim)
		filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err == nil && p != root && p != filepath.Dir(dir) && !strings.HasPrefix(p, dir) {
				t.Fatalf("wrote %s outside the package", p)
			}
			return nil
		})
		if err != nil {
			return
		}
		for _, n := range u.Files {
			if CheckName(n) != nil {
				t.Fatalf("unpacked a name the rule refuses: %q", n)
			}
		}
		skinc.Check([]string{dir}, nil)
	})
}

// FuzzManifest: a server's skin list. What parses holds only valid names, sizes, hashes and versions, at most
// MaxSkins, each name once, and formats back to the same list.
func FuzzManifest(f *testing.F) {
	h := strings.Repeat("ab", 32)
	f.Add(FormatManifest([]Entry{{Name: "kindra_kit", Size: 12, Version: strings.Repeat("0", 64)}}))
	f.Add("kindra_kit 12 " + h + " " + h + "\nkindra_swap 1 " + h + " " + h + "\n")
	f.Fuzz(func(t *testing.T, text string) {
		list, err := ParseManifest(text)
		if err != nil {
			return
		}
		if len(list) > MaxSkins {
			t.Fatalf("%d skins", len(list))
		}
		again, err := ParseManifest(FormatManifest(list))
		if err != nil || len(again) != len(list) {
			t.Fatalf("formatted back: %v", err)
		}
		for i := range list {
			if again[i] != list[i] || list[i].Size < 0 {
				t.Fatalf("entry %d: %+v vs %+v", i, list[i], again[i])
			}
		}
	})
}

// TestNoPanic: a panic in the compiler on a delivered package is that package's refusal (the delivery runs in
// Start-Client's process, beside the running game's tunnel).
func TestNoPanic(t *testing.T) {
	_, err := noPanic(func() (Checked, error) {
		var m map[string]int
		m["x"]++
		return Checked{}, nil
	})
	if err == nil || !strings.Contains(err.Error(), "the compiler failed on it") {
		t.Fatalf("%v", err)
	}
	if c, err := noPanic(func() (Checked, error) { return Checked{Version: "v"}, nil }); err != nil || c.Version != "v" {
		t.Fatalf("%v %v", c, err)
	}
}
