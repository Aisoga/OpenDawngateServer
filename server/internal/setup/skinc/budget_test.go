package skinc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"testing"
	"time"

	"dawngate/server/internal/setup/glb"
	"dawngate/server/internal/setup/skinlimit"
)

// TestHostileBudgetGame (SKINSEC): the check and build of packages made to cost the most within the bounds, timed and
// their heap's peak measured (runtime/metrics, sampled every 5 ms). A delivered package runs through exactly this on
// every player's machine. The numbers are in the test's log; the test fails past 60 s or 1.5 GB a package.
func TestHostileBudgetGame(t *testing.T) {
	g := game(t)
	cases := []struct {
		name  string
		files func(t *testing.T) map[string][]byte
	}{
		{"kindra_paintmax", paintMax},
		{"kindra_glbimages", glbImages},
		{"kindra_deltamax", deltaMax},
	}
	for _, c := range cases {
		dir := filepath.Join(t.TempDir(), c.name)
		for rel, b := range c.files(t) {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			os.MkdirAll(filepath.Dir(p), 0o755)
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		runtime.GC()
		peak, d, sk := measure(func() *Skin { return Check([]string{dir}, g)[0] })
		var errs []string
		for _, f := range sk.Findings {
			if f.Severity == Error {
				errs = append(errs, f.Rule)
			}
		}
		t.Logf("%-18s %6.1f s, heap peak %5d MB, version %.8s, errors %v", c.name, d.Seconds(), peak>>20, sk.Version, errs)
		if d > time.Minute || peak > 1536<<20 {
			t.Errorf("%s: %v and %d MB", c.name, d, peak>>20)
		}
	}
}

// measure runs f, sampling the live heap's peak.
func measure(f func() *Skin) (peak uint64, d time.Duration, s *Skin) {
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	done := make(chan struct{})
	go func() {
		for {
			metrics.Read(sample)
			if v := sample[0].Value.Uint64(); v > peak {
				peak = v
			}
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	start := time.Now()
	s = f()
	d = time.Since(start)
	close(done)
	time.Sleep(10 * time.Millisecond)
	return peak, d, s
}

// pngOf encodes a w x h picture (16 bits a channel when wide, the costliest form to decode) of a gradient.
func pngOf(w, h int, wide bool) []byte {
	var im image.Image
	if wide {
		m := image.NewNRGBA64(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				m.SetNRGBA64(x, y, color.NRGBA64{uint16(x * 16), uint16(y * 16), 0x8000, 0xffff})
			}
		}
		im = m
	} else {
		m := image.NewGray(image.Rect(0, 0, w, h))
		for i := range m.Pix {
			m.Pix[i] = uint8(i)
		}
		im = m
	}
	var b bytes.Buffer
	png.Encode(&b, im)
	return b.Bytes()
}

// paintMax paints Kindra's 1024 x 1024 diffuse map and its specular map with a recipe at every bound: the most
// layers, the most masks (with "all"), a fill blurred by the largest radius and a rim of it on every layer, ramps of
// the most stops, the most overlays in 16-bit RGBA.
func paintMax(t *testing.T) map[string][]byte {
	files := map[string][]byte{}
	mask := pngOf(1024, 1024, false)
	var names []string
	for i := 0; i < skinlimit.PaintMasks-1; i++ {
		n := fmt.Sprintf("m%02d", i)
		names = append(names, n)
		files["paint/"+n+".png"] = mask
	}
	stops := [][4]float64{}
	for i := 0; i < skinlimit.PaintStops; i++ {
		stops = append(stops, [4]float64{float64(i) / 15, 200, 100, 50})
	}
	var layers []any
	for i := 0; i < skinlimit.PaintLayers; i++ {
		ms := []string{"all"}
		if i*skinlimit.PaintNames < len(names) {
			ms = names[i*skinlimit.PaintNames : min(len(names), (i+1)*skinlimit.PaintNames)]
		}
		layers = append(layers, map[string]any{"mask": ms, "minus": names[:min(len(names), skinlimit.PaintNames)],
			"fill": map[string]any{"blur": skinlimit.PaintRadius, "within": names[len(names)-min(len(names), skinlimit.PaintNames):]},
			"rim":  map[string]any{"radius": skinlimit.PaintRadius, "gain": 4, "color": []float64{255, 0, 0}},
			"ramp": map[string]any{"lum": []float64{0, 1}, "stops": stops}, "spec": map[string]any{"lum": []float64{0, 1}, "stops": stops}})
	}
	over := pngOf(1024, 1024, true)
	var overlays []any
	for i := 0; i < skinlimit.PaintOverlays; i++ {
		n := fmt.Sprintf("o%02d.png", i)
		files["paint/"+n] = over
		overlays = append(overlays, map[string]any{"file": n, "spec": []float64{50, 50, 50}})
	}
	r, _ := json.Marshal(map[string]any{"layers": layers, "overlays": overlays})
	files["paint/recipe.json"] = r
	files["skin.json"] = []byte(`{"paint": [{"texture": "Shadow_Assassin_D.dds", "specular": "Shadow_Assassin_S.dds", "recipe": "recipe.json"}]}`)
	return files
}

// glbImages is a .glb of 16 primitives, each with its own 2048 x 2048 16-bit image, the reader's image bounds.
func glbImages(t *testing.T) map[string][]byte {
	img := pngOf(2048, 2048, true)
	m := &glb.Model{Generator: "skinsec", Joints: []glb.Joint{{Name: "root", Parent: -1, Local: glb.Identity, InverseBind: glb.Identity}}}
	var prims []glb.OutPrim
	for i := 0; i < 16; i++ {
		m.Images = append(m.Images, img)
		x := float32(i) * 0.1
		prims = append(prims, glb.OutPrim{Positions: [][3]float32{{x, 0, 0}, {x + 0.1, 0, 0}, {x, 0.1, 0}},
			UVs: [][2]float32{{0, 0}, {1, 0}, {0, 1}}, Joints: [][4]uint8{{0}, {0}, {0}}, Weights: [][4]float32{{1}, {1}, {1}},
			Indices: []uint32{0, 1, 2}, Image: i, Material: fmt.Sprintf("m%d", i)})
	}
	m.Meshes = []glb.OutMesh{{Name: "pieces", Prims: prims}}
	b, err := glb.Write(m)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"parts/images.glb": b}
}

// deltaMax is 63 packed textures of 4096 x 4096 in 16-bit RGBA: the check decodes a .delta.png whole without the
// game (its alpha rule) before the game says its size is wrong.
func deltaMax(t *testing.T) map[string][]byte {
	d := pngOf(4096, 4096, true)
	files := map[string][]byte{}
	for i := 0; i < skinlimit.Files-1; i++ {
		files[fmt.Sprintf("t%02d.delta.png", i)] = d
	}
	if n := len(d) * 63; n > skinlimit.Bytes {
		t.Logf("deltaMax: %d MB over the package bound: fewer files", n>>20)
		for i := skinlimit.Bytes / len(d); i < 63; i++ {
			delete(files, fmt.Sprintf("t%02d.delta.png", i))
		}
	}
	return files
}
