package glb

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// FuzzRead (SKINSEC): the .glb reader on any bytes. A delivered package's .glb reaches it on every player's machine,
// so it must refuse or read, never panic, and what it reads stays within its caps. Seeds: the test model, the public
// fixture good/kindra_geo's box and the refused cases' starts. CI runs it for a few seconds (build.yml); a longer
// local run: go test -run=^$ -fuzz=^FuzzRead$ -fuzztime=5m ./internal/setup/glb
func FuzzRead(f *testing.F) {
	m := testModel(f)
	f.Add(m)
	_, file, _, _ := runtime.Caller(0)
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "skins", "good", "kindra_geo", "parts", "box.glb")); err == nil {
		f.Add(b)
	}
	f.Add([]byte("glTF\x02\x00\x00\x00\x14\x00\x00\x00\x00\x00\x00\x00JSON"))
	f.Add(m[:len(m)/2])
	lim := Limits{File: 1 << 20, Elements: 4096, Meshes: 8, Prims: 8, ImageSide: 256}
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := Read(b, lim)
		if err != nil {
			return
		}
		n := 0
		for _, me := range got.Meshes {
			for _, p := range me.Prims {
				n += len(p.Positions) + len(p.Indices)
			}
		}
		if n > 32*4096 {
			t.Fatalf("read %d values past the budget", n)
		}
	})
}
