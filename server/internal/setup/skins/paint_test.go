package skins

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"testing"
	"testing/fstest"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
)

func greyPNG(t *testing.T, w, h int, v []uint8) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	copy(img.Pix, v)
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func rgbaPNG(t *testing.T, w, h int, px [][4]uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i, c := range px {
		img.SetNRGBA(i%w, i/w, color.NRGBA{c[0], c[1], c[2], c[3]})
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func paintTest(t *testing.T, recipe string, files map[string][]byte, w, h int, ref []byte) (*painter, *paintRecipe) {
	t.Helper()
	fsys := fstest.MapFS{"x/r.json": {Data: []byte(recipe)}}
	for k, v := range files {
		fsys["x/"+k] = &fstest.MapFile{Data: v}
	}
	r, err := loadRecipe(fsys, "x", "r.json")
	if err != nil {
		t.Fatal(err)
	}
	return newPainter(fsys, "x", w, h, ref), r
}

func px4(c ...[4]uint8) []byte {
	var b []byte
	for _, v := range c {
		b = append(b, v[:]...)
	}
	return b
}

func near8(a, b byte, d int) bool { return int(a)-int(b) <= d && int(b)-int(a) <= d }

// A ramp layer gated on the shipped hue: the purple texel inside its mask takes the ramp's colour by its luminance;
// a trim outside the hue window and its feather, the skin and a texel outside the mask stay; alpha stays; the
// strength and a "minus" mask scale the weight; "src": "current" ramps what the layers before left.
func TestPaintRamp(t *testing.T) {
	ref := px4([4]uint8{92, 40, 150, 7}, [4]uint8{220, 40, 140, 8}, [4]uint8{240, 200, 170, 9}, [4]uint8{92, 40, 150, 10},
		[4]uint8{92, 40, 150, 11}, [4]uint8{92, 40, 150, 12})
	recipe := `{"layers": [
	  {"name": "black", "mask": ["m"], "gate": {"hue": [235, 305], "feather": 5},
	   "ramp": {"lum": [0, 1], "stops": [[0, 0, 0, 0], [1, 100, 100, 100]]}},
	  {"name": "half", "mask": ["half"], "minus": ["cut"], "strength": 0.5,
	   "ramp": {"lum": [0, 1], "stops": [[0, 200, 0, 0], [1, 200, 0, 0]]}},
	  {"name": "current", "mask": ["last"], "ramp": {"src": "current", "lum": [0, 0.5], "stops": [[0, 0, 0, 0], [1, 0, 0, 250]]}}
	], "overlays": []}`
	files := map[string][]byte{
		"m.png":    greyPNG(t, 6, 1, []uint8{255, 255, 255, 0, 0, 255}),
		"half.png": greyPNG(t, 6, 1, []uint8{0, 0, 0, 0, 255, 255}),
		"cut.png":  greyPNG(t, 6, 1, []uint8{0, 0, 0, 0, 0, 255}),
		"last.png": greyPNG(t, 6, 1, []uint8{0, 0, 0, 0, 0, 0}),
	}
	p, r := paintTest(t, recipe, files, 6, 1, ref)
	out, err := p.paintDiffuse(r)
	if err != nil {
		t.Fatal(err)
	}
	L := 0.299*92 + 0.587*40 + 0.114*150 // the purple's luminance, 0..255
	want := byte(math.Round(L / 255 * 100))
	if out[0] != want || out[1] != want || out[2] != want {
		t.Errorf("purple: %v, want grey %d", out[0:3], want)
	}
	if !bytes.Equal(out[4:7], ref[4:7]) || !bytes.Equal(out[8:11], ref[8:11]) || !bytes.Equal(out[12:15], ref[12:15]) {
		t.Errorf("trim, skin or the unmasked texel changed: %v", out[4:16])
	}
	// texel 4: half (strength 0.5) of red over the purple; texel 5: black first, then cut out of the red layer
	if !near8(out[16], byte(math.Round((92+200)/2.0)), 1) || !near8(out[17], 20, 1) || !near8(out[18], 75, 1) {
		t.Errorf("half: %v", out[16:19])
	}
	if out[20] != want {
		t.Errorf("minus: %v", out[20:23])
	}
	for i := 0; i < 6; i++ {
		if out[4*i+3] != ref[4*i+3] {
			t.Errorf("alpha %d: %d", i, out[4*i+3])
		}
	}
	// "current": the ramp reads the texel as left before it
	files["last.png"] = greyPNG(t, 6, 1, []uint8{255, 0, 0, 0, 0, 0})
	p, r = paintTest(t, recipe, files, 6, 1, ref)
	out, _ = p.paintDiffuse(r)
	cl := float64(want) / 255 // the black layer's grey
	if wb := byte(math.Round(math.Min(1, cl/0.5) * 250)); !near8(out[2], wb, 1) || out[0] != 0 {
		t.Errorf("current: %v, want blue %d", out[0:3], wb)
	}
}

// The gates: hue (with its feather, across 0), saturation rising, value falling, chroma.
func TestPaintGate(t *testing.T) {
	p := newPainter(nil, "", 4, 1, px4([4]uint8{255, 0, 20, 0}, [4]uint8{255, 60, 0, 0}, [4]uint8{100, 90, 90, 0},
		[4]uint8{200, 100, 100, 0}))
	hue := &paintGate{Hue: &[2]float64{340, 10}, Feather: 20}
	if w := p.gate(hue, 0); w != 1 { // hue 355: inside the wrapped window
		t.Errorf("wrapped hue: %v", w)
	}
	if w := p.gate(hue, 1); w <= 0 || w >= 1 { // hue 14: in the feather
		t.Errorf("feather: %v", w)
	}
	sat := &paintGate{Sat: &[2]float64{0.2, 0.4}}
	if w := p.gate(sat, 2); w != 0 { // saturation 0.1
		t.Errorf("low saturation: %v", w)
	}
	if w := p.gate(sat, 3); w != 1 { // saturation 0.5
		t.Errorf("high saturation: %v", w)
	}
	val := &paintGate{Val: &[2]float64{0.6, 0.4}}
	if p.gate(val, 2) != 1 || p.gate(val, 3) != 0 { // values 0.39 and 0.78, falling
		t.Errorf("value falling: %v %v", p.gate(val, 2), p.gate(val, 3))
	}
	chroma := &paintGate{Chroma: &[2]float64{0.05, 0.1}}
	if p.gate(chroma, 2) != 0 || p.gate(chroma, 3) != 1 {
		t.Errorf("chroma: %v %v", p.gate(chroma, 2), p.gate(chroma, 3))
	}
}

// A fill: the tattoo texels in the middle of a skin strip take the skin's colour (the nearest known texels, grown
// inwards), the texel outside "within" stays.
func TestPaintFill(t *testing.T) {
	skinA, skinB, tattoo := [4]uint8{240, 200, 170, 0}, [4]uint8{220, 180, 150, 0}, [4]uint8{170, 120, 200, 0}
	ref := px4(skinA, tattoo, tattoo, skinB, tattoo)
	recipe := `{"layers": [{"name": "fill", "mask": ["m"], "gate": {"hue": [250, 320]},
	  "fill": {"hue": [0, 45], "sat": [0.1, 0.15], "within": ["w"]}}], "overlays": []}`
	files := map[string][]byte{
		"m.png": greyPNG(t, 5, 1, []uint8{255, 255, 255, 255, 255}),
		"w.png": greyPNG(t, 5, 1, []uint8{255, 255, 255, 255, 0}),
	}
	p, r := paintTest(t, recipe, files, 5, 1, ref)
	out, err := p.paintDiffuse(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out[4:7], skinA[:3]) || !bytes.Equal(out[8:11], skinB[:3]) {
		t.Errorf("filled: %v %v", out[4:7], out[8:11])
	}
	if !bytes.Equal(out[0:4], ref[0:4]) || !bytes.Equal(out[12:20], ref[12:20]) {
		t.Errorf("the skin or the texel outside the region changed: %v", out)
	}
}

// A rim: along the edge of the alpha the colour comes in, inside a solid area and outside the shape it doesn't;
// an overlay draws over the diffuse map by its alpha and its spec colour over the specular map; a "spec" ramp paints
// the specular map by the layer's weight.
func TestPaintRimOverlaySpec(t *testing.T) {
	const w = 12
	var ref []byte
	for x := 0; x < w; x++ {
		a := uint8(0)
		if x >= 3 {
			a = 255
		}
		ref = append(ref, 20, 20, 20, a)
	}
	recipe := `{"layers": [{"name": "rim", "mask": ["all"], "rim": {"radius": 2, "gain": 4, "color": [255, 128, 0]},
	  "spec": {"lum": [0, 1], "stops": [[0, 9, 9, 9], [1, 9, 9, 9]]}}],
	  "overlays": [{"file": "o.png", "spec": [255, 200, 100]}]}`
	ov := make([][4]uint8, w)
	ov[w-1] = [4]uint8{250, 210, 60, 255}
	p, r := paintTest(t, recipe, map[string][]byte{"o.png": rgbaPNG(t, w, 1, ov)}, w, 1, ref)
	out, err := p.paintDiffuse(r)
	if err != nil {
		t.Fatal(err)
	}
	if out[4*3] <= 20 || out[4*3+1] <= 20 {
		t.Errorf("the edge texel has no rim colour: %v", out[12:16])
	}
	if out[4*8] != 20 || out[4*0] != 20 {
		t.Errorf("rim away from the edge: %v %v", out[32:36], out[0:4])
	}
	if !bytes.Equal(out[4*(w-1):4*(w-1)+3], []byte{250, 210, 60}) {
		t.Errorf("overlay: %v", out[4*(w-1):4*w])
	}
	spec := bytes.Repeat([]byte{100, 100, 100, 77}, w)
	so, err := p.paintSpecular(r, spec)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(so[0:4], []byte{9, 9, 9, 77}) || !bytes.Equal(so[4*(w-1):4*w], []byte{255, 200, 100, 77}) {
		t.Errorf("specular: %v ... %v", so[0:4], so[4*(w-1):])
	}
}

// An overlay with a gate is drawn only where the shipped texel passes it (SKIN5a v2: the chest's embroidery on
// the dark cloth, not on the skin), on the diffuse and the specular map alike.
func TestPaintOverlayGate(t *testing.T) {
	ref := px4([4]uint8{40, 30, 60, 255}, [4]uint8{230, 190, 160, 255}) // dark violet cloth, light skin
	recipe := `{"layers": [], "overlays": [{"file": "o.png", "spec": [255, 200, 100],
	  "gate": {"hue": [200, 359], "feather": 15, "val": [0.7, 0.6]}}]}`
	ov := [][4]uint8{{250, 210, 60, 255}, {250, 210, 60, 255}}
	p, r := paintTest(t, recipe, map[string][]byte{"o.png": rgbaPNG(t, 2, 1, ov)}, 2, 1, ref)
	out, err := p.paintDiffuse(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out[0:3], []byte{250, 210, 60}) || !bytes.Equal(out[4:7], []byte{230, 190, 160}) {
		t.Errorf("gated overlay: %v", out)
	}
	so, err := p.paintSpecular(r, bytes.Repeat([]byte{100, 100, 100, 77}, 2))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(so, []byte{255, 200, 100, 77, 100, 100, 100, 77}) {
		t.Errorf("gated overlay's specular: %v", so)
	}
}

// "emit" (SKIN5c): the diffuse map's alpha is the maximum of the shipped alpha, a layer's weight times its emit and
// an overlay's alpha times its emit; the specular map keeps its alpha. The recipe's "material" sets the painted
// material's parameters by name (its offset and size); an unknown name or a wrong count is refused.
func TestPaintEmit(t *testing.T) {
	ref := px4([4]uint8{100, 100, 100, 0}, [4]uint8{100, 100, 100, 0}, [4]uint8{100, 100, 100, 200})
	recipe := `{"layers": [{"name": "glow", "mask": ["m"], "emit": 0.5}],
	  "overlays": [{"file": "o.png", "emit": 1}], "material": {"EmissiveLevel": [1]}}`
	files := map[string][]byte{"m.png": greyPNG(t, 3, 1, []uint8{255, 0, 0}),
		"o.png": rgbaPNG(t, 3, 1, [][4]uint8{{0, 0, 0, 0}, {255, 0, 0, 102}, {0, 0, 0, 0}})}
	p, r := paintTest(t, recipe, files, 3, 1, ref)
	out, err := p.paintDiffuse(r)
	if err != nil {
		t.Fatal(err)
	}
	if a := []byte{out[3], out[7], out[11]}; !bytes.Equal(a, []byte{128, 102, 200}) {
		t.Errorf("emission alpha %v, want 128 (the layer), 102 (the overlay), 200 (shipped)", a)
	}
	so, err := p.paintSpecular(r, bytes.Repeat([]byte{50, 50, 50, 77}, 3))
	if err != nil {
		t.Fatal(err)
	}
	if so[3] != 77 || so[7] != 77 || so[11] != 77 {
		t.Errorf("specular alpha %v", so)
	}
	mat := &bmdl.Node{Type: "Material", F: map[string]any{
		"values": []float32{1, 1, 1, 0.1, 0, 0},
		"params": []*bmdl.Node{
			{Type: "Param", F: map[string]any{"name": "DiffuseTint", "offset": uint32(0), "size": uint32(3)}},
			{Type: "Param", F: map[string]any{"name": "EmissiveLevel", "offset": uint32(4), "size": uint32(1)}},
		}}}
	sp := &content.SkinPaint{Dir: "x"}
	pt := &content.PaintTexture{Recipe: "r.json"}
	for name, rec := range map[string]string{
		"ok":      `{"layers": [], "material": {"EmissiveLevel": [1]}}`,
		"unknown": `{"layers": [], "material": {"GlowLevel": [1]}}`,
		"count":   `{"layers": [], "material": {"EmissiveLevel": [1, 2]}}`,
	} {
		sp.FS = fstest.MapFS{"x/r.json": {Data: []byte(rec)}}
		m := &bmdl.Node{Type: "Material", F: map[string]any{"values": append([]float32(nil), mat.F["values"].([]float32)...),
			"params": mat.F["params"]}}
		err := paintMaterial(sp, pt, m)
		vals := m.F["values"].([]float32)
		switch {
		case name == "ok" && (err != nil || vals[4] != 1 || vals[3] != 0.1):
			t.Errorf("material: %v %v", vals, err)
		case name != "ok" && err == nil:
			t.Errorf("material %s accepted", name)
		}
	}
	for _, bad := range []string{`{"layers": [{"name": "x", "mask": ["all"], "emit": 1.5}]}`,
		`{"layers": [], "overlays": [{"file": "o.png", "emit": -0.1}]}`} {
		if _, err := loadRecipe(fstest.MapFS{"x/r.json": {Data: []byte(bad)}}, "x", "r.json"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// Bad recipes and data are refused: an unknown field, a layer without a mask, a ramp without stops, a mask of
// another size, a missing mask.
func TestPaintRefused(t *testing.T) {
	for _, bad := range []string{
		`{"layers": [{"name": "x", "mask": ["all"], "colour": 1}]}`,
		`{"layers": [{"name": "x", "ramp": {"lum": [0, 1], "stops": [[0, 0, 0, 0]]}}]}`,
		`{"layers": [{"name": "x", "mask": ["all"], "ramp": {"lum": [0, 1], "stops": []}}]}`,
		`{"layers": [], "overlays": [{"file": "o.png", "map": "normal"}]}`,
	} {
		if _, err := loadRecipe(fstest.MapFS{"x/r.json": {Data: []byte(bad)}}, "x", "r.json"); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	recipe := `{"layers": [{"name": "x", "mask": ["m"], "ramp": {"lum": [0, 1], "stops": [[0, 0, 0, 0]]}}]}`
	p, r := paintTest(t, recipe, map[string][]byte{"m.png": greyPNG(t, 2, 2, make([]uint8, 4))}, 4, 1, make([]byte, 16))
	if _, err := p.paintDiffuse(r); err == nil || !strings.Contains(err.Error(), "2x2") {
		t.Errorf("a mask of another size: %v", err)
	}
	p, r = paintTest(t, recipe, nil, 4, 1, make([]byte, 16))
	if _, err := p.paintDiffuse(r); err == nil {
		t.Error("a missing mask accepted")
	}
}

// iconSizes are the pictures' sizes (SKIN5e), by their recipe: the card 64 x 128.
var iconSizes = map[string][2]int{"card.json": {64, 128}}
