package skinc

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzLoad (SKINSEC): a package's JSON files (skin.json, effects.json in either format, a paint recipe skin.json may
// name, parts.json with a piece) through Load, the compiler's checks that need no game. A delivered package reaches
// them on every player's machine: refuse or read, never panic. Seeds: the public good fixtures' files. CI runs it for
// a few seconds (build.yml); a longer local run: go test -run=^$ -fuzz=^FuzzLoad$ -fuzztime=5m ./internal/setup/skinc
func FuzzLoad(f *testing.F) {
	read := func(rel string) []byte {
		b, _ := os.ReadFile(filepath.Join(fixtureDir(f), filepath.FromSlash(rel)))
		return b
	}
	kit := func(rel string) []byte { return read("good/kindra_kit/" + rel) }
	f.Add(kit("skin.json"), []byte(nil), kit("paint/knife.json"), kit("parts/parts.json"), kit("parts/tag.json"))
	f.Add([]byte(`{"title": "T", "paint": [{"texture": "knife.dds", "recipe": "r.json"}]}`), read("good/kindra_fx/effects.json"),
		[]byte(`{"layers": [{"mask": ["all"]}]}`), []byte(nil), []byte(nil))
	f.Add([]byte(`{}`), read("good/kindra_fxrules/effects.json"), []byte(nil), []byte(nil), []byte(nil))
	f.Add([]byte(`{}`), read("good/basko_fxrules/effects.json"), []byte(nil), []byte(nil), []byte(nil))
	f.Fuzz(func(t *testing.T, skin, effects, recipe, manifest, piece []byte) {
		dir := filepath.Join(t.TempDir(), "kindra_fuzz")
		write := func(rel string, b []byte) {
			if len(b) == 0 {
				return
			}
			p := filepath.Join(dir, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, b, 0o644)
		}
		os.MkdirAll(dir, 0o755)
		write("skin.json", skin)
		write("effects.json", effects)
		write("paint/r.json", recipe)
		write("paint/knife.json", recipe)
		write("parts/parts.json", manifest)
		write("parts/tag.json", piece)
		write("parts/tag_d.png", read("good/kindra_kit/parts/tag_d.png"))
		write("parts/tag_s.png", read("good/kindra_kit/parts/tag_s.png"))
		p, fs := Load(dir)
		if p == nil {
			t.Fatal("no package")
		}
		for _, x := range fs {
			if x.Rule == "" || x.Severity == "" {
				t.Fatalf("a finding without its rule: %+v", x)
			}
		}
	})
}
