package skins

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"
)

// The skin package's parsers that need no game, on any input (SKINSEC). A delivered package reaches them on every
// player's machine: they must refuse or read, never panic or run away. CI runs each for a few seconds (build.yml); a
// longer local run: go test -run=^$ -fuzz=^FuzzPaint$ -fuzztime=5m ./internal/setup/skins

// fixtureFile reads a file of server/testdata/skins (the public fixtures; nil when it isn't there).
func fixtureFile(rel string) []byte {
	_, file, _, _ := runtime.Caller(0)
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "skins", filepath.FromSlash(rel)))
	return b
}

// grey8 is a w x h grey PNG of value v.
func grey8(w, h int, v uint8) []byte {
	im := image.NewGray(image.Rect(0, 0, w, h))
	for i := range im.Pix {
		im.Pix[i] = v
	}
	var b bytes.Buffer
	png.Encode(&b, im)
	return b.Bytes()
}

// FuzzPaint: a recipe through loadRecipe's rules and then, when they pass, the painter on an 8 x 8 texture (both
// passes, diffuse and specular). Two masks and an overlay are in the folder.
func FuzzPaint(f *testing.F) {
	for _, s := range []string{
		`{"layers": [{"mask": ["all"], "ramp": {"lum": [0, 1], "stops": [[0, 0, 0, 0], [1, 255, 128, 0]]}}]}`,
		`{"layers": [{"mask": ["m"], "minus": ["n"], "gate": {"hue": [300, 20], "feather": 10, "sat": [0.1, 0.3]},
		  "fill": {"hue": [0, 45], "sat": [0.1, 0.2], "within": ["m"], "blur": 3}, "rim": {"radius": 2, "gain": 4, "color": [255, 0, 0]},
		  "spec": {"lum": [0, 1], "gamma": 0.8, "stops": [[0, 10, 10, 10], [1, 200, 200, 200]], "src": "current"}, "emit": 0.5}],
		 "overlays": [{"file": "o.png", "spec": [50, 50, 50], "gate": {"val": [0.6, 0.7]}, "emit": 0.5}],
		 "material": {"EmissiveLevel": [1]}}`,
		`{"layers": [{"mask": ["missing"]}]}`,
		`{"layers": [{"mask": ["all"], "fill": {"blur": 33}}]}`,
	} {
		f.Add([]byte(s))
	}
	if b := fixtureFile("good/kindra_kit/paint/knife.json"); b != nil {
		f.Add(b)
	}
	ov := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	for i := 0; i < 64; i++ {
		ov.Set(i%8, i/8, color.NRGBA{uint8(i * 4), 0, 255, uint8(i * 3)})
	}
	var ob bytes.Buffer
	png.Encode(&ob, ov)
	ref := make([]byte, 4*64)
	for i := range ref {
		ref[i] = uint8(i * 7)
	}
	f.Fuzz(func(t *testing.T, recipe []byte) {
		fsys := fstest.MapFS{"paint/r.json": {Data: recipe}, "paint/m.png": {Data: grey8(8, 8, 200)},
			"paint/n.png": {Data: grey8(8, 8, 30)}, "paint/o.png": {Data: ob.Bytes()}, "paint/big.png": {Data: grey8(16, 8, 1)}}
		r, err := loadRecipe(fsys, "paint", "r.json")
		if err != nil {
			return
		}
		p := newPainter(fsys, "paint", 8, 8, ref)
		if px, err := p.paintDiffuse(r); err == nil && len(px) != 4*64 {
			t.Fatalf("diffuse: %d bytes", len(px))
		}
		if px, err := p.paintSpecular(r, ref); err == nil && len(px) != 4*64 {
			t.Fatalf("specular: %d bytes", len(px))
		}
	})
}

// FuzzParts: a parts folder's manifest and one piece file through readParts' rules without the game (CheckParts).
func FuzzParts(f *testing.F) {
	man, piece := fixtureFile("good/kindra_kit/parts/parts.json"), fixtureFile("good/kindra_kit/parts/tag.json")
	f.Add([]byte(`{"mesh": "m", "parts": ["tag.json"], "diffuse": "d.png", "specular": "s.png"}`), piece)
	if man != nil {
		f.Add(man, piece)
		f.Add(man, []byte(`{"name": "x", "bones": ["a"], "vertices": [[0,0,0, 0,0,1, 1,0,0,1, 0,0, 0,0,0,0, 1,0,0,0]], "triangles": [[0,0,0]]}`))
	}
	f.Add([]byte(`{"mesh": "m", "parts": ["tag.json", "tag.json"], "diffuse": "d.png", "specular": "s.png", "swell": [{"bone": "b", "centre": [0,0,1e30], "scale": [1e30,0,0]}]}`), piece)
	atlas := grey8(4, 4, 9)
	f.Fuzz(func(t *testing.T, manifest, part []byte) {
		fsys := fstest.MapFS{"parts/parts.json": {Data: manifest}, "parts/tag.json": {Data: part},
			"parts/d.png": {Data: atlas}, "parts/s.png": {Data: atlas}, "parts/tag_d.png": {Data: atlas}, "parts/tag_s.png": {Data: atlas}}
		CheckParts(fsys, "parts")
	})
}
