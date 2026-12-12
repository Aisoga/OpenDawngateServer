package skins

import (
	"bytes"
	"image"
	"math"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/glb"
)

// The axes: a game point goes to glTF and back unchanged, and both conversions are rotations (a triangle keeps its
// winding: the cross product turns with the points).
func TestAxes(t *testing.T) {
	p := [3]float64{1, 2, 3}
	if q := glPoint(p); q != [3]float64{1, 3, -2} || gamePoint(q) != p {
		t.Errorf("%v", q)
	}
	a, b := [3]float64{1, 0, 0}, [3]float64{0, 1, 0}
	if c := cross3(glPoint(a), glPoint(b)); c != glPoint(cross3(a, b)) {
		t.Errorf("winding: %v", c)
	}
	if m := glb.Mul(toGL, fromGL); m != glb.Identity {
		t.Errorf("%v", m)
	}
}

// A palette's bytes read back (the high half the count, 64 bytes, 0xFF padding) and a vertex's joints through it.
func TestPalettes(t *testing.T) {
	words := make([]uint32, 16)
	pal := []int{3, 7, 40}
	for k := 0; k < 64; k++ {
		b := uint32(0xFF)
		if k < len(pal) {
			b = uint32(pal[k])
		}
		words[k/4] |= b << (8 * (k % 4))
	}
	model := &bmdl.Node{F: map[string]any{"parts": []*bmdl.Node{{F: map[string]any{"mesh": uint32(0),
		"submeshes": []*bmdl.Node{{F: map[string]any{"index_start": uint32(0), "index_count": uint32(3),
			"material": uint32(3) << 16, "palette": words}}}}}}}} // three bones, material 0
	subs, err := palettesOf(model, 0)
	if err != nil || len(subs) != 1 || len(subs[0].pal) != 3 || subs[0].pal[2] != 40 {
		t.Fatalf("%+v %v", subs, err)
	}
	me := bmdl.Mesh{Indices: []uint16{0, 1, 2}, Joints: [][4]uint8{{0, 1, 2, 0}, {2, 0, 0, 0}, {1, 0, 0, 0}},
		Weights: [][4]float32{{0.5, 0.25, 0.25, 0}, {1}, {1}}}
	sm, err := skeletonMesh(me, subs)
	if err != nil || sm.Joints[0] != [4]uint8{3, 7, 40, 3} || sm.Joints[1][0] != 40 || sm.Joints[2][0] != 7 {
		t.Errorf("%v %v", sm.Joints, err)
	}
}

// The packed atlas: two images and a flat colour in one power-of-two square, every piece's UVs moved into its tile,
// the diffuse alpha 0 (no emission), the specular grey from the roughness; UVs outside 0..1 refused.
func TestPackAtlas(t *testing.T) {
	img := func(w, h int, c byte) []byte {
		px := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range px.Pix {
			px.Pix[i] = c
		}
		b, err := EncodePNG(w, h, px.Pix)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	f := &glb.File{Images: []glb.Image{{PNG: img(64, 32, 200), W: 64, H: 32}, {PNG: img(16, 16, 50), W: 16, H: 16}},
		Materials: []glb.Material{{BaseColor: [4]float64{1, 1, 1, 1}, Image: 0, Roughness: 0},
			{BaseColor: [4]float64{1, 0.5, 1, 1}, Image: 1, Roughness: 1}, {BaseColor: [4]float64{1, 0, 0, 1}, Image: -1, Roughness: 0.5}}}
	piece := func(mat int) glbPiece {
		return glbPiece{material: mat, part: partFile{Vertices: [][]float64{
			{0, 0, 0, 0, 0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0},
			{0, 0, 0, 0, 0, 1, 1, 0, 0, 1, 1, 1, 0, 0, 0, 0, 1, 0, 0, 0}}}}
	}
	ps := []glbPiece{piece(0), piece(1), piece(2), piece(0)}
	d, s, err := packAtlas(ps, []*glb.File{f}, []int{0, 0, 0, 0})
	if err != nil {
		t.Fatal(err)
	}
	side := d.Rect.Dx()
	if side != 128 || d.Rect.Dy() != 128 || s.Rect.Dx() != 128 {
		t.Fatalf("atlas %v", d.Rect)
	}
	for i, p := range ps {
		lo, hi := p.part.Vertices[0], p.part.Vertices[1]
		x0, y0 := int(math.Round(lo[10]*128)), int(math.Round(lo[11]*128))
		x1 := int(math.Round(hi[10] * 128))
		o := d.PixOffset(x0, y0)
		want := map[int][3]byte{0: {200, 200, 200}, 1: {50, 25, 50}, 2: {255, 0, 0}, 3: {200, 200, 200}}[i]
		if !bytes.Equal(d.Pix[o:o+3], want[:]) || d.Pix[o+3] != 0 {
			t.Errorf("piece %d: the tile at %d,%d is %v, want %v", i, x0, y0, d.Pix[o:o+4], want)
		}
		if w := []int{64, 16, 4, 64}[i]; x1-x0 != w {
			t.Errorf("piece %d: tile %d wide", i, x1-x0)
		}
		if sp := s.Pix[s.PixOffset(x0, y0)]; sp != []byte{127, 0, 64, 127}[i] {
			t.Errorf("piece %d: specular %d", i, sp)
		}
	}
	bad := []glbPiece{piece(0)}
	bad[0].part.Vertices[1][10] = 1.2
	if _, _, err := packAtlas(bad, []*glb.File{f}, []int{0}); IssueOf(err) == nil || IssueOf(err).Rule != RulePartsUV {
		t.Errorf("a UV past 1: %v", err)
	}
}

// A body whose mesh is in another vertex form can't take pieces (parts.shaper; no shipped body is: Kindra's body
// mesh made into one here).
func TestPartsFormRefused(t *testing.T) {
	raw, err := gameArchive(t)("ShadowAssassin.snap")
	if err != nil {
		t.Fatal(err)
	}
	hero, tree, dm, err := readModel(raw, "Heroes/ShadowAssassin/default/models/Shadow_Assassin.bmdl")
	if err != nil {
		t.Fatal(err)
	}
	body, err := bodyOf(hero, tree, dm)
	if err != nil {
		t.Fatal(err)
	}
	if form, err := partsForm(tree, dm, body); err != nil || form != FormHero32 {
		t.Fatalf("Kindra: %s %v", form, err)
	}
	me := tree.Root.F["model"].(*bmdl.Node).F["meshes"].([]*bmdl.Node)[0]
	d := append([]byte(nil), me.F["decl"].([]byte)...)
	d[4] = 1 // the position a FLOAT2
	me.F["decl"] = d
	if _, err := partsForm(tree, dm, body); err == nil {
		t.Errorf("another vertex form taken")
	}
}

// Kindra's animations: the 41 the default skin plays (shared and default folders), and the poses in glTF's axes
// compose to the game's own world matrices (row vectors, Z up) moved to glTF's axes, for every bone and frame.
func TestPosesGame(t *testing.T) {
	raw, err := gameArchive(t)("ShadowAssassin.snap")
	if err != nil {
		t.Fatal(err)
	}
	const model = "Heroes/ShadowAssassin/default/models/Shadow_Assassin.bmdl"
	files, err := AnimFiles(raw, model)
	if err != nil || len(files) != 41 {
		t.Fatalf("%d animations: %v", len(files), err)
	}
	ps, err := ModelPoses(raw, model, 3, []string{"_run"})
	if err != nil || len(ps.Animations) != 1 || len(ps.Animations[0].Frames) != 3 {
		t.Fatalf("%v", err)
	}
	hero, tree, _, err := readModel(raw, model)
	if err != nil {
		t.Fatal(err)
	}
	rig, _ := rigOf(tree)
	anims, err := readAnims(hero, raw, model, []string{"_run"})
	if err != nil {
		t.Fatal(err)
	}
	for _, fr := range ps.Animations[0].Frames {
		gl := make([][16]float64, len(rig.Names))
		game := make([][16]float64, len(rig.Names))
		for i, b := range fr.Bones {
			v := func(k int) float64 { return float64(b[k]) }
			l := glb.TRS([]float64{v(0), v(1), v(2)}, []float64{v(3), v(4), v(5), v(6)}, []float64{v(7), v(8), v(9)})
			q, tr, sc := rig.local(i, anims[0], fr.Time)
			g := rowLocal(q, tr, sc)
			if p := rig.Parent[i]; p >= 0 {
				l = glb.Mul(gl[p], l)
				g = mulRow(g, game[p])
			}
			gl[i], game[i] = l, g
			// the game's row-major row-vector matrix read column-major is the column-vector one; then to glTF's axes
			want := glb.Mul(glb.Mul(toGL, g), fromGL)
			for k := range want {
				if math.Abs(want[k]-l[k]) > 1e-3 {
					t.Fatalf("bone %s at %.2f: %v, want %v", rig.Names[i], fr.Time, l, want)
				}
			}
		}
	}
}

// TestPoseAnimGame: PoseAnim (one file at given times, any folder of the hero) gives ModelPoses' frames for the same
// file and times, and reads a skin folder's own animation (The Nine's select idle) on that skin's model.
func TestPoseAnimGame(t *testing.T) {
	raw, err := gameArchive(t)("ShadowAssassin.snap")
	if err != nil {
		t.Fatal(err)
	}
	const model = "Heroes/ShadowAssassin/default/models/Shadow_Assassin.bmdl"
	ps, err := ModelPoses(raw, model, 4, []string{"_select_idle1"})
	if err != nil || len(ps.Animations) == 0 {
		t.Fatalf("%v", err)
	}
	a := ps.Animations[0]
	var times []float64
	for _, f := range a.Frames {
		times = append(times, f.Time)
	}
	one, err := PoseAnim(raw, model, strings.ToUpper(a.File), times)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(one.Animations[0].Frames, a.Frames) || one.Animations[0].Length != a.Length {
		t.Fatal("PoseAnim differs from ModelPoses")
	}
	own, err := PoseAnim(raw, "Heroes/ShadowAssassin/thenine/models/shadowassassin_thenine.bmdl",
		"Heroes/ShadowAssassin/thenine/animations/ShadowAssassin_thenine_select_idle1.banim", []float64{0, 0.5})
	if err != nil || len(own.Animations[0].Frames) != 2 || len(own.Animations[0].Frames[1].Bones) != len(own.Bones) {
		t.Fatalf("the skin's own animation: %v", err)
	}
	if _, err := PoseAnim(raw, model, "Heroes/ShadowAssassin/shared/animations/none.banim", times); err == nil {
		t.Fatal("a missing file was read")
	}
}
