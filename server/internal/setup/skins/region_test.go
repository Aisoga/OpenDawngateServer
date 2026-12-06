package skins

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/testgame"
)

// madeUp is a model of one mesh and one part: island A (two triangles on bone "shin", joined through a vertex copy
// with the same position and UV) in UV 0.1-0.4, island B (one triangle on bone "hip") in 0.6-0.9, and island C (one
// triangle, two vertices on "hip", one on "shin": dominant "hip") at 0.6, 0.1.
func madeUp() *bmdl.Model {
	me := bmdl.Mesh{
		Positions: [][3]float32{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {1, 1, 0}, {0, 1, 0}, {5, 5, 5}, {6, 5, 5}, {6, 6, 5},
			{9, 9, 9}, {9, 8, 9}, {8, 9, 9}},
		UVs: [][2]float32{{0.1, 0.1}, {0.4, 0.1}, {0.4, 0.4}, {0.4, 0.4}, {0.1, 0.4}, {0.6, 0.6}, {0.9, 0.6}, {0.9, 0.9},
			{0.6, 0.1}, {0.75, 0.1}, {0.6, 0.25}},
		Indices: []uint16{0, 1, 2, 3, 4, 0, 5, 6, 7, 8, 9, 10},
	}
	shin, hip := [4]uint8{1, 0, 0, 0}, [4]uint8{0, 1, 0, 0}
	one := [4]float32{1, 0, 0, 0}
	me.Joints = [][4]uint8{shin, shin, shin, shin, shin, hip, hip, hip, hip, hip, shin}
	me.Weights = make([][4]float32, len(me.Joints))
	for i := range me.Weights {
		me.Weights[i] = one
	}
	return &bmdl.Model{BoneNames: []string{"hip", "shin"}, Meshes: []bmdl.Mesh{me},
		Parts: []bmdl.Part{{Mesh: 0, Submeshes: []bmdl.Submesh{{Start: 0, Count: 12, Material: 0}}}}}
}

// The mask on a made-up model: island A (the shin's) is in it, B and C (the hip's) aren't; the grow and the feather
// around A; nothing on the other islands' texels; the ramp; a missing bone is refused.
func TestRegionMask(t *testing.T) {
	m := madeUp()
	r := content.RegionRecolor{Name: "shin", Bones: []string{"shin"}, Grow: 1, Feather: 2}
	mk, err := RegionMask(m, 0, 100, 100, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if mk.Islands != 1 || mk.Triangles != 2 || mk.Others != 2 || mk.Shared != 0 {
		t.Fatalf("islands %d, triangles %d, others %d, shared %d", mk.Islands, mk.Triangles, mk.Others, mk.Shared)
	}
	at := func(x, y int) float32 { return mk.Weight[y*100+x] }
	for _, c := range []struct {
		x, y int
		want float32
	}{{25, 25, 1}, {10, 10, 1}, {39, 39, 1}, {41, 25, 1}, {42, 25, 0.5}, {43, 25, 0}, {75, 75, 0}, {62, 12, 0}, {5, 5, 0}} {
		if got := at(c.x, c.y); math.Abs(float64(got-c.want)) > 1e-6 {
			t.Errorf("weight at %d,%d = %v, want %v", c.x, c.y, got, c.want)
		}
	}
	// the triangles' UVs are all inside; no texel away from A is
	for i, w := range mk.Weight {
		x, y := i%100, i/100
		inA := x >= 7 && x <= 43 && y >= 7 && y <= 43
		if w > 0 && !inA {
			t.Fatalf("weight %v at %d,%d, outside island A's reach", w, x, y)
		}
		if mk.Core[i] && w != 1 {
			t.Fatalf("a covered texel %d,%d has weight %v", x, y, w)
		}
	}
	// a texel another island covers stays out, even within the feather: C moved next to A
	m.Meshes[0].UVs[8], m.Meshes[0].UVs[9], m.Meshes[0].UVs[10] = [2]float32{0.415, 0.1}, [2]float32{0.6, 0.1}, [2]float32{0.415, 0.3}
	mk, _ = RegionMask(m, 0, 100, 100, r, nil)
	if w := mk.Weight[20*100+42]; w != 0 {
		t.Errorf("a texel of island C has weight %v", w)
	}
	// the ramp: luminance 0 the first stop, 1 the last, the middle between; alpha and weight-0 texels stay
	rp := content.RegionRamp{Lum: [2]float64{0, 1}, Gamma: 1, Stops: []content.RampStop{{At: 0, RGB: [3]uint8{0, 0, 0}},
		{At: 1, RGB: [3]uint8{200, 100, 50}}}}
	if c := rampColor(rp, 0.5); math.Abs(c[0]-100)+math.Abs(c[1]-50)+math.Abs(c[2]-25) > 1e-9 {
		t.Errorf("ramp at 0.5: %v", c)
	}
	px := []byte{255, 255, 255, 7, 255, 255, 255, 9}
	ApplyRamp(px, &Mask{W: 2, H: 1, Weight: []float32{1, 0}}, rp)
	if !bytes.Equal(px, []byte{200, 100, 50, 7, 255, 255, 255, 9}) {
		t.Errorf("ramp applied: %v", px)
	}
	if _, err := RegionMask(m, 0, 100, 100, content.RegionRecolor{Bones: []string{"knee"}}, nil); err == nil {
		t.Error("a missing bone was accepted")
	}
	// another material draws nothing of the mesh
	if mk, _ := RegionMask(m, 1, 100, 100, r, nil); mk.Triangles != 0 {
		t.Errorf("material 1: %d triangles", mk.Triangles)
	}
}

// madeUpStrip is one island of three quads in a row (UV v 0.1-0.3; A at u 0.1-0.3, B 0.3-0.5, C 0.5-0.7, two
// triangles each, neighbours sharing vertices) on bones "hip" and "chest": A and B bound to the hip alone, C's two
// outer vertices half on the chest (its triangles still dominated by the hip). Its reference texture (100 x 100) is
// purple left of u 0.3 and dark grey right of it.
func madeUpStrip() (*bmdl.Model, *Ref) {
	var me bmdl.Mesh
	for k := 0; k < 4; k++ { // vertex 2k at v 0.1, 2k+1 at v 0.3, u = 0.1 + 0.2k
		u := float32(0.1 + 0.2*float64(k))
		me.Positions = append(me.Positions, [3]float32{float32(k), 0, 0}, [3]float32{float32(k), 0, 1})
		me.UVs = append(me.UVs, [2]float32{u, 0.1}, [2]float32{u, 0.3})
	}
	for k := uint16(0); k < 3; k++ {
		a := 2 * k
		me.Indices = append(me.Indices, a, a+2, a+3, a, a+3, a+1)
	}
	hip := [4]float32{1, 0, 0, 0}
	half := [4]float32{0.5, 0.5, 0, 0}
	for v := 0; v < 8; v++ {
		me.Joints = append(me.Joints, [4]uint8{0, 1, 0, 0})
		if v >= 6 {
			me.Weights = append(me.Weights, half)
		} else {
			me.Weights = append(me.Weights, hip)
		}
	}
	ref := &Ref{W: 100, H: 100, Px: make([]byte, 4*100*100)}
	for i := 0; i < 100*100; i++ {
		c := []byte{40, 38, 42, 255}
		if i%100 < 30 {
			c = []byte{120, 40, 160, 255}
		}
		copy(ref.Px[4*i:], c)
	}
	return &bmdl.Model{BoneNames: []string{"hip", "chest"}, Meshes: []bmdl.Mesh{me},
		Parts: []bmdl.Part{{Mesh: 0, Submeshes: []bmdl.Submesh{{Start: 0, Count: len(me.Indices), Material: 0}}}}}, ref
}

// A run inside an island (SKIN2f): with Bound and the texel test only B's two triangles count (A is purple, C not
// bound to the hip alone), under half of the island, so they are taken as a run when MinRun allows it; the seams with
// A and C go by the texels' centres; the grow stays off A and C. Without Bound, C counts too: four of six, the island
// whole. A texel test without a reference counts nothing.
func TestRegionMaskRun(t *testing.T) {
	m, ref := madeUpStrip()
	r := content.RegionRecolor{Name: "band", Bones: []string{"hip"}, Bound: true,
		Texels: &content.TexelTest{MaxLum: 0.3, MaxChroma: 0.1}, MinRun: 2, Grow: 1, Feather: 2}
	mk, err := RegionMask(m, 0, 100, 100, r, ref)
	if err != nil {
		t.Fatal(err)
	}
	if mk.Islands != 0 || mk.Runs != 1 || mk.Triangles != 2 || mk.Others != 4 || mk.Shared != 0 || mk.Border == 0 {
		t.Fatalf("islands %d, runs %d, triangles %d, others %d, shared %d, seam %d", mk.Islands, mk.Runs, mk.Triangles,
			mk.Others, mk.Shared, mk.Border)
	}
	at := func(x, y int) float32 { return mk.Weight[y*100+x] }
	for _, c := range []struct {
		x, y int
		want float32
	}{{40, 20, 1}, {30, 20, 1}, {29, 20, 0}, {28, 20, 0}, {49, 20, 1}, {50, 20, 0}, {51, 20, 0}, {40, 9, 1}, {40, 8, 0.5},
		{40, 7, 0}, {40, 30, 1}, {40, 31, 1}, {40, 32, 0.5}} {
		if got := at(c.x, c.y); math.Abs(float64(got-c.want)) > 1e-6 {
			t.Errorf("weight at %d,%d = %v, want %v", c.x, c.y, got, c.want)
		}
	}
	for i, w := range mk.Weight { // on A's and C's texels (the padding around the strip may feather)
		if x, y := i%100, i/100; w > 0 && (x < 30 || x > 49) && y >= 10 && y <= 30 {
			t.Fatalf("weight %v at %d,%d, on A or C", w, x, y)
		}
	}
	r.MinRun = 3
	if mk, _ := RegionMask(m, 0, 100, 100, r, ref); mk.Triangles != 0 {
		t.Errorf("MinRun 3: %d triangles", mk.Triangles)
	}
	r.MinRun, r.Bound = 2, false
	if mk, _ := RegionMask(m, 0, 100, 100, r, ref); mk.Islands != 1 || mk.Runs != 0 || mk.Triangles != 6 {
		t.Errorf("without Bound: islands %d, runs %d, triangles %d", mk.Islands, mk.Runs, mk.Triangles)
	}
	if mk, _ := RegionMask(m, 0, 100, 100, r, nil); mk.Triangles != 0 {
		t.Errorf("no reference: %d triangles", mk.Triangles)
	}
}

// Build 854: Kindra's boots and belt (SKIN2e, SKIN2f). The boots' mask (at the diffuse's 1024 x 1024) takes the
// boot islands only: every triangle whose dominant bone is a shin, foot or toe bone is in it except the trousers'
// few at the knee (an island of the thigh's), no other triangle shares a boot texel, every texel a boot triangle
// covers has weight 1 and no texel another triangle covers has any. The belt's takes the buckle's three islands and
// one run of the torso's island, the band: every picked triangle bound to the hip bone alone or in a buckle island,
// all at the waist, none of the corset's panel above the band; no texel centre shared with another triangle, its
// seam with the corset split by the centres; its own texels dark grey in the shipped map. The masks don't meet.
// Texels outside both masks are SKIN2's output; inside them bronze to gold. With DAWNGATE_SKINS_OUT set the masks are
// written there as boots_mask.png and belt_mask.png.
func TestRegionMaskGame(t *testing.T) {
	hero, err := openHero(testgame.Read(t, "ShadowAssassin.snap"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hero.read("heroes/ShadowAssassin/default/models/shadow_assassin.bmdl")
	if err != nil {
		t.Fatal(err)
	}
	m, err := bmdl.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	src, err := hero.read("heroes/ShadowAssassin/default/textures/Shadow_Assassin_D.dds")
	if err != nil {
		t.Fatal(err)
	}
	_, _, shipped, err := dds.Decode(src)
	if err != nil {
		t.Fatal(err)
	}
	ref := &Ref{W: 1024, H: 1024, Px: shipped}
	art := content.SkinArt{Diffuse: orangeRecolor, Regions: skin2fRegions}
	if len(art.Regions) != 2 || art.Regions[0].Name != "boots" || art.Regions[1].Name != "belt" {
		t.Fatalf("regions %+v", art.Regions)
	}
	masks := make([]*Mask, len(art.Regions))
	for k, r := range art.Regions {
		if masks[k], err = RegionMask(m, 0, 1024, 1024, r, ref); err != nil {
			t.Fatal(err)
		}
		mk := masks[k]
		t.Logf("%s: %d islands, %d runs, %d triangles, %d others, %d shared texels, %d on a seam", r.Name, mk.Islands,
			mk.Runs, mk.Triangles, mk.Others, mk.Shared, mk.Border)
		// the mask owns its triangles' texels but those whose centre another triangle holds, and nothing beyond its
		// reach; a texel another triangle touches is in it only when its centre is the region's
		picked, others, _, _, _ := regionTris(m, 0, r, ref)
		in, pickCen := make([]bool, 1024*1024), make([]bool, 1024*1024)
		for _, tr := range picked {
			coverage(tr, 1024, 1024, func(i int) { in[i] = true })
			centres(tr, 1024, 1024, func(i int) { pickCen[i] = true })
		}
		for _, tr := range others {
			centres(tr, 1024, 1024, func(i int) {
				if mk.Weight[i] != 0 {
					t.Fatalf("%s: texel %d,%d holds another triangle's centre, weight %v", r.Name, i%1024, i/1024, mk.Weight[i])
				}
			})
			coverage(tr, 1024, 1024, func(i int) {
				if mk.Weight[i] != 0 && !pickCen[i] {
					t.Fatalf("%s: texel %d,%d of another part has weight %v", r.Name, i%1024, i/1024, mk.Weight[i])
				}
			})
		}
		for i, c := range mk.Core {
			if c && mk.Weight[i] != 1 {
				t.Fatalf("%s: an owned texel %d has weight %v", r.Name, i, mk.Weight[i])
			}
		}
		reach := r.Grow + r.Feather
		for i, w := range mk.Weight {
			if w > 0 && !in[i] && !nearSet(in, i, 1024, reach) {
				t.Fatalf("%s: texel %d,%d has weight %v away from the region", r.Name, i%1024, i/1024, w)
			}
		}
	}
	boots, belt := masks[0], masks[1]
	// the boots: both (371 triangles each: shin, foot, toes), the knee guards (22 each) and the sole pieces (13 and
	// 10); every triangle of a boot bone picked except the 60 of each shin bone on the thigh's island
	if boots.Islands != 8 || boots.Runs != 0 || boots.Triangles != 2*(371+22+13+10) || boots.Shared != 0 || boots.Border != 0 {
		t.Errorf("boots: islands %d, runs %d, triangles %d, shared %d, seam %d", boots.Islands, boots.Runs, boots.Triangles,
			boots.Shared, boots.Border)
	}
	want := map[string]bool{}
	for _, b := range art.Regions[0].Bones {
		want[b] = true
	}
	me := &m.Meshes[0]
	n := 0
	for q := 0; q+2 < len(me.Indices); q += 3 {
		if want[m.BoneNames[dominantBone(me, [3]uint16{me.Indices[q], me.Indices[q+1], me.Indices[q+2]})]] {
			n++
		}
	}
	if n != boots.Triangles+2*60 {
		t.Errorf("%d triangles have a boot bone, %d picked", n, boots.Triangles)
	}
	// the belt: the buckle's islands (43, 43 and 16 triangles) whole and the band (108 triangles of the torso's
	// island) as one run; no texel centre shared, a seam with the corset around the band
	if belt.Islands != 3 || belt.Runs != 1 || belt.Triangles != 43+43+16+108 || belt.Shared != 0 || belt.Border == 0 {
		t.Errorf("belt: islands %d, runs %d, triangles %d, shared %d, seam %d", belt.Islands, belt.Runs, belt.Triangles,
			belt.Shared, belt.Border)
	}
	// which triangles: by their UVs (the belt's are unique in the mesh)
	picked, _, _, _, _ := regionTris(m, 0, art.Regions[1], ref)
	isBelt := map[uvTri]bool{}
	for _, tr := range picked {
		isBelt[tr] = true
	}
	hip := -1
	for i, b := range m.BoneNames {
		if b == "spine_1_C_1" {
			hip = i
		}
	}
	got, bound := 0, 0
	for q := 0; q+2 < len(me.Indices); q += 3 {
		tri := [3]uint16{me.Indices[q], me.Indices[q+1], me.Indices[q+2]}
		var u uvTri
		var z float32
		for c, v := range tri {
			u[c] = me.UVs[v]
			z += me.Positions[v][2] / 3
		}
		if !isBelt[u] {
			continue
		}
		got++
		if dominantBone(me, tri) != hip || z < 4.0 || z > 4.6 {
			t.Errorf("belt triangle %d: dominant bone %s, height %.2f", q/3, m.BoneNames[dominantBone(me, tri)], z)
		}
		only := true
		for _, v := range tri {
			for j := 0; j < 4; j++ {
				if me.Weights[v][j] > 0 && int(me.Joints[v][j]) != hip {
					only = false
				}
			}
		}
		if only {
			bound++
		}
	}
	if got != belt.Triangles || bound < 108 {
		t.Errorf("belt: %d triangles found by UV, %d bound to the hip alone", got, bound)
	}
	// its owned texels in the shipped map: dark grey leather and metal (the seam's few may be the trim's)
	grey := 0
	core := 0
	for i, c := range belt.Core {
		if !c {
			continue
		}
		core++
		q := 4 * i
		r, g, b := float64(shipped[q])/255, float64(shipped[q+1])/255, float64(shipped[q+2])/255
		if math.Max(r, math.Max(g, b))-math.Min(r, math.Min(g, b)) < 0.15 {
			grey++
		}
	}
	t.Logf("belt: %d owned texels, %d grey in the shipped map", core, grey)
	if grey < core*95/100 {
		t.Errorf("belt: %d of %d owned texels grey in the shipped map", grey, core)
	}
	for i := range boots.Weight {
		if boots.Weight[i] > 0 && belt.Weight[i] > 0 {
			t.Fatalf("texel %d,%d in both masks", i%1024, i/1024)
		}
	}
	// the texture: outside the masks SKIN2's recolour alone, inside bronze to gold
	skin2 := append([]byte(nil), shipped...)
	RecolorPixels(skin2, art.Diffuse)
	px := append([]byte(nil), skin2...)
	for k, mk := range masks {
		ApplyRamp(px, mk, art.Regions[k].Diffuse)
	}
	for k, mk := range masks {
		changed, gold := 0, 0
		for i, c := range mk.Core {
			if !c {
				continue
			}
			changed++
			q := 4 * i
			h, s, _ := rgbToHSV(float64(px[q])/255, float64(px[q+1])/255, float64(px[q+2])/255)
			if h >= 20 && h <= 45 && s > 0.4 && px[q+3] == skin2[q+3] {
				gold++
			}
		}
		if gold < changed*99/100 {
			t.Errorf("%s: %d of %d texels bronze or gold", art.Regions[k].Name, gold, changed)
		}
	}
	inAny := func(i int) bool { return boots.Weight[i] > 0 || belt.Weight[i] > 0 }
	for i := range boots.Weight {
		if q := 4 * i; !inAny(i) && !bytes.Equal(px[q:q+4], skin2[q:q+4]) {
			t.Fatalf("texel %d outside the masks changed", i)
		}
	}
	// encoded (DXT5, the top level): every 4 x 4 block without a texel of a mask is SKIN2's block byte for byte
	encA, err := dds.EncodeLevel(1024, 1024, skin2, "dxt5")
	if err != nil {
		t.Fatal(err)
	}
	encB, _ := dds.EncodeLevel(1024, 1024, px, "dxt5")
	same, outside := 0, 0
	for by := 0; by < 256; by++ {
		for bx := 0; bx < 256; bx++ {
			in := false
			for k := 0; k < 16 && !in; k++ {
				in = inAny((4*by+k/4)*1024 + 4*bx + k%4)
			}
			if in {
				continue
			}
			outside++
			o := (by*256 + bx) * 16
			if bytes.Equal(encA[o:o+16], encB[o:o+16]) {
				same++
			}
		}
	}
	if same != outside {
		t.Errorf("%d of %d blocks outside the masks differ from SKIN2's", outside-same, outside)
	}
	if out := os.Getenv("DAWNGATE_SKINS_OUT"); out != "" {
		for k, mk := range masks {
			img := image.NewGray(image.Rect(0, 0, 1024, 1024))
			for i, w := range mk.Weight {
				img.SetGray(i%1024, i/1024, color.Gray{Y: uint8(math.Round(float64(w) * 255))})
			}
			var b bytes.Buffer
			if err := png.Encode(&b, img); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(out, art.Regions[k].Name+"_mask.png"), b.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// nearSet: a texel within d of a set one.
func nearSet(set []bool, i, w int, d float64) bool {
	x, y, r := i%w, i/w, int(math.Ceil(d))
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			px, py := x+dx, y+dy
			if px >= 0 && py >= 0 && px < w && py < len(set)/w && math.Hypot(float64(dx), float64(dy)) <= d && set[py*w+px] {
				return true
			}
		}
	}
	return false
}

// emberGold is Ember's boots' and belt's diffuse ramp (SKIN2f): the dark steel's luminance (the boots 0.07 to 0.40,
// median 0.13) onto dark bronze, bronze, gold and a rich gold a little deeper than the trims (SKIN2e's light gold
// top stop 250, 214, 134 read as cream on the stage); the folds dark bronze, the relief's highlights gold.
var emberGold = content.RegionRamp{Lum: [2]float64{0.04, 0.32}, Gamma: 0.75, Stops: []content.RampStop{
	{At: 0, RGB: [3]uint8{30, 15, 4}}, {At: 0.35, RGB: [3]uint8{100, 56, 16}}, {At: 0.7, RGB: [3]uint8{180, 124, 40}},
	{At: 1, RGB: [3]uint8{222, 170, 70}}}}

// skin2fRegions are SKIN2e/f's regions, a recipe until SKIN5a painted the body; kept for the region
// tests and as an example of RegionRecolor. SKIN2e (the user's choice of 2026-12-03): her dark steel
// boots, the shin pieces, feet, toes and the knee guards (the left and right share their texels), in bronze and gold
// like SKIN2's gold trims (about RGB 235, 189, 97). SKIN2f (the user's word of 2026-12-03: "a deeper gold", "make the
// belt fit the boots"): the ramp deeper (SKIN2e's top stop, a light gold 250, 214, 134, read as cream in the game's
// light), and her belt, the dark band under the corset with its crescent buckle, in the same bronze and gold.
var skin2fRegions = []content.RegionRecolor{{
	Name: "boots",
	Bones: []string{"leg_2_L_1", "leg_2_R_1", "leg_3_L_1", "leg_3_R_1", "leg_4_L_1", "leg_4_R_1",
		"leg_5_L_1", "leg_5_R_1"},
	Grow: 2, Feather: 3,
	Diffuse:  emberGold,
	Specular: emberGoldSheen,
}, {
	// The belt is a band of the torso's island (bound to the hip bone spine_1 alone, dark grey texels; the
	// corset's panel behind the lacing, joined to its top edge, is partly bound to spine_2 and stays), plus the
	// buckle's three islands (whole: most of their triangles pass).
	Name:   "belt",
	Bones:  []string{"spine_1_C_1"},
	Bound:  true,
	Texels: &content.TexelTest{MaxLum: 0.35, MaxChroma: 0.08},
	MinRun: 8,
	Grow:   2, Feather: 3,
	Diffuse:  emberGold,
	Specular: emberGoldSheen,
}}

// emberGoldSheen is their specular ramp: the body's blue sheen by its luminance onto a gold sheen (SKIN2e's
// 255, 214, 128 made warmer and a little weaker, SKIN2f).
var emberGoldSheen = content.RegionRamp{Lum: [2]float64{0, 1}, Gamma: 1, Stops: []content.RampStop{
	{At: 0, RGB: [3]uint8{0, 0, 0}}, {At: 1, RGB: [3]uint8{235, 175, 80}}}}
