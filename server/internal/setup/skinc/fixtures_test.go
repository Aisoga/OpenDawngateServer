package skinc

import (
	"bytes"
	"flag"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"dawngate/server/internal/setup/glb"
	"dawngate/server/internal/setup/skins"
)

// The fixtures in server/testdata/skins are our own tiny packages: their pictures are generated patterns
// (fixturePNGs), their JSON written by hand. go test ./internal/setup/skinc -run TestFixturePictures -update writes
// the pictures anew; without -update the test checks that the files hold the patterns (by pixel).
var update = flag.Bool("update", false, "write the fixtures' generated pictures")

// fixtureDir is server/testdata/skins.
func fixtureDir(t testing.TB) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "..", "testdata", "skins")
}

type pattern struct {
	w, h int
	px   func(x, y int) [4]byte
}

func (p pattern) pixels() []byte {
	out := make([]byte, 4*p.w*p.h)
	for y := 0; y < p.h; y++ {
		for x := 0; x < p.w; x++ {
			c := p.px(x, y)
			copy(out[4*(y*p.w+x):], c[:])
		}
	}
	return out
}

// knifeSwap: transparent where the base stays, a band of diagonal orange and teal stripes across the middle.
var knifeSwap = pattern{256, 256, func(x, y int) [4]byte {
	if y < 96 || y >= 160 {
		return [4]byte{}
	}
	if ((x+y)/16)%2 == 0 {
		return [4]byte{255, 128, 0, 255}
	}
	return [4]byte{0, 160, 160, 255}
}}

// cardPattern: a vertical gradient from deep blue to gold with a white diamond.
var cardPattern = pattern{64, 128, func(x, y int) [4]byte {
	dx, dy := x-32, y-64
	if dx < 0 {
		dx = -dx
	}
	if dy < 0 {
		dy = -dy
	}
	if dx+dy < 14 {
		return [4]byte{250, 250, 240, 255}
	}
	t := y * 255 / 127
	return [4]byte{byte(20 + t*210/255), byte(30 + t*150/255), byte(120 - t*90/255), 255}
}}

func solid(w, h int, c [4]byte) pattern {
	return pattern{w, h, func(int, int) [4]byte { return c }}
}

// fixturePNGs are the fixtures' pictures by path under server/testdata/skins.
var fixturePNGs = map[string]pattern{
	"good/kindra_swap/knife.png": knifeSwap,
	"good/kindra_kit/card.png":   cardPattern,
	"good/kindra_kit/paint/stripes.png": {256, 256, func(x, y int) [4]byte {
		if (y/32)%2 == 0 {
			return [4]byte{255, 255, 255, 255}
		}
		return [4]byte{0, 0, 0, 255}
	}},
	"good/kindra_kit/parts/tag_d.png":                       solid(16, 16, [4]byte{220, 170, 60, 0}),
	"good/kindra_kit/parts/tag_s.png":                       solid(16, 16, [4]byte{90, 80, 60, 255}),
	"bad/png.size/kindra_huge/knife.png":                    solid(4097, 1, [4]byte{1, 2, 3, 255}),
	"bad/textures.size/kindra_small/knife.png":              solid(16, 16, [4]byte{200, 0, 0, 255}),
	"bad/textures.name/kindra_noname/shadow_assassin_x.png": solid(16, 16, [4]byte{0, 200, 0, 255}),
	"bad/textures.delta/kindra_delta/knife.delta.png": {256, 256, func(x, y int) [4]byte {
		if x < 8 && y < 8 {
			return [4]byte{10, 10, 10, 128}
		}
		return [4]byte{}
	}},
	"bad/textures.twice/kindra_twice/card.png": cardPattern,
	"bad/card.size/kindra_card/card.png":       solid(32, 32, [4]byte{0, 0, 200, 255}),
	// SKINFX: the rule form's own effect texture (the W shield's and R buff's bubble, 128 x 128: a teal ring,
	// transparent elsewhere) and one naming no texture the effects draw
	"good/kindra_fxrules/effects/vfx_bubble.png": {128, 128, func(x, y int) [4]byte {
		r := math.Hypot(float64(x)-63.5, float64(y)-63.5)
		if r > 40 && r < 60 {
			return [4]byte{40, 220, 200, 255}
		}
		return [4]byte{}
	}},
	"bad/effects.textures/kindra_fxtex/effects/vfx_nosuchtexture.png": solid(16, 16, [4]byte{0, 200, 200, 255}),
}

// The fixtures' pictures are the generated patterns (-update writes them).
func TestFixturePictures(t *testing.T) {
	root := fixtureDir(t)
	for rel, p := range fixturePNGs {
		name := filepath.Join(root, filepath.FromSlash(rel))
		want := p.pixels()
		if *update {
			b, err := skins.EncodePNG(p.w, p.h, want)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, b, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("%s: %v (go test -run TestFixturePictures -update writes it)", rel, err)
		}
		w, h, px, err := skins.DecodePNG(raw)
		if err != nil || w != p.w || h != p.h || !bytes.Equal(px, want) {
			t.Errorf("%s isn't its pattern (%d x %d, %v)", rel, w, h, err)
		}
	}
}

// fixtureGLBs are the fixtures' .glb files (SKINGEO), written by the package's own writer: our own box on a stub
// one-bone skeleton (spine_1_C_1 at the origin; no game data), with a 16 x 16 two-colour image of our own that the
// compiler packs into the atlas. It passes every rule that needs no game; with the game it is refused by parts.bind
// (the stub joint isn't at Kindra's bind pose), which the game tests make their own boxes for (geo_test.go).
func fixtureGLBs(t *testing.T) map[string][]byte {
	img, err := skins.EncodePNG(16, 16, solid(16, 16, [4]byte{200, 60, 40, 255}).pixels())
	if err != nil {
		t.Fatal(err)
	}
	p := box([3]float32{0, -0.3, 4.4}, 0.2, 0)
	p.Image = 0
	b, err := glb.Write(&glb.Model{Generator: "skinc test fixture", Joints: stubJoints(), Images: [][]byte{img},
		Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{p}}}})
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"good/kindra_geo/parts/box.glb": b}
}

// readFixtureGLB reads a .glb with its images decoded: the file's own bytes depend on the Go version that wrote it
// (image/png's compressed stream differs between Go 1.24 and 1.27, and with it the buffer's length in the JSON), so
// two files are compared by what they hold, the way TestFixturePictures compares pictures by pixel.
func readFixtureGLB(b []byte) (*glb.File, error) {
	f, err := glb.Read(b, glb.Limits{})
	if err != nil {
		return nil, err
	}
	for i := range f.Images {
		w, h, px, err := skins.DecodePNG(f.Images[i].PNG)
		if err != nil {
			return nil, err
		}
		f.Images[i].W, f.Images[i].H, f.Images[i].PNG = w, h, px
	}
	return f, nil
}

// The fixtures' .glb files hold what the generated ones hold (-update writes them).
func TestFixtureGLBs(t *testing.T) {
	root := fixtureDir(t)
	for rel, want := range fixtureGLBs(t) {
		name := filepath.Join(root, filepath.FromSlash(rel))
		if *update {
			if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Errorf("%s: %v (go test -run TestFixtureGLBs -update writes it)", rel, err)
			continue
		}
		wantFile, err := readFixtureGLB(want)
		if err != nil {
			t.Fatalf("%s: the generated file: %v", rel, err)
		}
		gotFile, err := readFixtureGLB(raw)
		if err != nil || !reflect.DeepEqual(gotFile, wantFile) {
			t.Errorf("%s doesn't hold what the generated file holds (%v; go test -run TestFixtureGLBs -update writes it)", rel, err)
		}
	}
}
