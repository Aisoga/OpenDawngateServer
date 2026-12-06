package skinc

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/glb"
	"dawngate/server/internal/setup/skins"
)

// SKINGEO's tests: our own tiny piece, a box on one bone, written as a .glb by the test (no committed binary), and
// one generated package per geometry rule.

// box is a box of side s centred at c (the game's space): 24 vertices (four a face, flat normals, each face's UVs
// 0..1), counter-clockwise from outside, every vertex on joint j.
func box(c [3]float32, s float32, j uint8) glb.OutPrim {
	p := glb.OutPrim{Image: -1, Material: "box"}
	for a := 0; a < 3; a++ {
		for _, sg := range []float32{1, -1} {
			var n, u, v [3]float32
			n[a] = sg
			if sg > 0 {
				u[(a+1)%3], v[(a+2)%3] = 1, 1
			} else {
				u[(a+2)%3], v[(a+1)%3] = 1, 1
			}
			base := uint32(len(p.Positions))
			for _, d := range [][2]float32{{-1, -1}, {1, -1}, {1, 1}, {-1, 1}} {
				var q [3]float32
				for k := 0; k < 3; k++ {
					q[k] = c[k] + s/2*(n[k]+d[0]*u[k]+d[1]*v[k])
				}
				p.Positions = append(p.Positions, [3]float32{q[0], q[2], -q[1]}) // game to glTF
				p.Normals = append(p.Normals, [3]float32{n[0], n[2], -n[1]})
				p.UVs = append(p.UVs, [2]float32{(d[0] + 1) / 2, (1 - d[1]) / 2})
				p.Joints = append(p.Joints, [4]uint8{j})
				p.Weights = append(p.Weights, [4]float32{1})
			}
			p.Indices = append(p.Indices, base, base+1, base+2, base, base+2, base+3)
		}
	}
	return p
}

// stubJoints is a one-bone skeleton (spine_1_C_1 at the origin) for the rules that need no game.
func stubJoints() []glb.Joint {
	return []glb.Joint{{Name: "spine_1_C_1", Parent: -1, Local: glb.Identity, InverseBind: glb.Identity}}
}

// jointWorld is a joint's world matrix (glTF space) from the locals.
func jointWorld(js []glb.Joint, i int) [16]float64 {
	m := js[i].Local
	for p := js[i].Parent; p >= 0; p = js[p].Parent {
		m = glb.Mul(js[p].Local, m)
	}
	return m
}

// jointGame is a joint's bind position in the game's space.
func jointGame(js []glb.Joint, i int) [3]float32 {
	w := jointWorld(js, i)
	return [3]float32{float32(w[12]), float32(-w[14]), float32(w[13])}
}

func writeGLB(t *testing.T, m *glb.Model) []byte {
	t.Helper()
	b, err := glb.Write(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// editGLB rewrites a .glb's JSON chunk (the binary chunk kept).
func editGLB(t *testing.T, b []byte, edit func(doc map[string]any)) []byte {
	t.Helper()
	le := binary.LittleEndian
	jl := int(le.Uint32(b[12:]))
	var doc map[string]any
	if err := json.Unmarshal(b[20:20+jl], &doc); err != nil {
		t.Fatal(err)
	}
	edit(doc)
	js, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	rest := b[20+jl:]
	out := le.AppendUint32(nil, 0x46546C67)
	out = le.AppendUint32(out, 2)
	out = le.AppendUint32(out, uint32(20+len(js)+len(rest)))
	out = le.AppendUint32(out, uint32(len(js)))
	out = le.AppendUint32(out, 0x4E4F534A)
	out = append(out, js...)
	return append(out, rest...)
}

// geoPackage makes a package folder name with parts/ holding files (name -> bytes).
func geoPackage(t *testing.T, name string, files map[string][]byte) string {
	t.Helper()
	dir := emptyPackage(t, name)
	if err := os.Mkdir(filepath.Join(dir, "parts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(dir, "parts", n), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func stubBox(t *testing.T, edit func(p *glb.OutPrim)) []byte {
	p := box([3]float32{0, -0.3, 4.4}, 0.2, 0)
	if edit != nil {
		edit(&p)
	}
	return writeGLB(t, &glb.Model{Joints: stubJoints(), Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{p}}}})
}

func solidPNG(t *testing.T, w, h int, c [4]byte) []byte {
	b, err := skins.EncodePNG(w, h, bytes.Repeat(c[:], w*h))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// geoCases are the failing packages of the geometry rules that need no game (each fails with its rule alone; with
// the game too, TestGeoRulesGame).
func geoCases(t *testing.T) map[string]map[string][]byte {
	good := stubBox(t, nil)
	glbOf := func(b []byte) map[string][]byte { return map[string][]byte{"box.glb": b} }
	many := &glb.Model{Joints: stubJoints()}
	for i := 0; i <= skins.MaxPieces; i++ {
		many.Meshes = append(many.Meshes, glb.OutMesh{Name: "b", Prims: []glb.OutPrim{box([3]float32{0, -0.3, 4.4}, 0.2, 0)}})
	}
	return map[string]map[string][]byte{
		RuleGLBFormat: glbOf(append([]byte(nil), good[:len(good)-8]...)), // cut: the header's length is wrong
		RuleGLBContent: glbOf(editGLB(t, good, func(d map[string]any) {
			d["cameras"] = []any{map[string]any{"type": "perspective", "perspective": map[string]any{"yfov": 1, "znear": 0.1}}}
		})),
		RulePartsWeights: glbOf(stubBox(t, func(p *glb.OutPrim) { p.Weights[3] = [4]float32{0.5} })),
		RulePartsLimits:  glbOf(writeGLB(t, many)),
		RulePartsDegenerate: glbOf(stubBox(t, func(p *glb.OutPrim) {
			p.Positions[2] = p.Positions[1]
			p.Positions[3] = p.Positions[1]
		})),
		RulePartsCoords: glbOf(stubBox(t, func(p *glb.OutPrim) { p.Positions[5][0] = 1000 })),
		RulePartsUV:     glbOf(stubBox(t, func(p *glb.OutPrim) { p.UVs[7] = [2]float32{1.5, 0} })),
		RulePartsAtlas: {"box.glb": good, "parts.json": []byte(`{"mesh": "x", "diffuse": "a.png", "specular": "a.png", "parts": ["box.glb"]}`),
			"a.png": solidPNG(t, 12, 12, [4]byte{1, 2, 3, 255})},
	}
}

// Each geometry rule that needs no game has a failing package (made here), and it fails with that rule alone; the
// good box passes; a mesh across both sides is a warning (parts.sides), not an error.
func TestGeoRules(t *testing.T) {
	for rule, files := range geoCases(t) {
		s := Check([]string{geoPackage(t, "kindra_geo", files)}, nil)[0]
		if got := errorRules(s); len(got) != 1 || got[0] != rule {
			t.Errorf("%s: fails with %v: %v", rule, got, s.Findings)
		}
	}
	s := Check([]string{geoPackage(t, "kindra_geo", map[string][]byte{"box.glb": stubBox(t, nil)})}, nil)[0]
	if len(s.Findings) != 0 {
		t.Errorf("the box: %v", s.Findings)
	}
	two := []glb.Joint{{Name: "leg_1_L_1", Parent: -1, Local: glb.Identity, InverseBind: glb.Identity},
		{Name: "leg_1_R_1", Parent: -1, Local: glb.Identity, InverseBind: glb.Identity}}
	p := box([3]float32{0.2, 0, 2}, 0.1, 0)
	p.Joints[0], p.Weights[0] = [4]uint8{0, 1}, [4]float32{0.7, 0.3}
	b := writeGLB(t, &glb.Model{Joints: two, Meshes: []glb.OutMesh{{Name: "band", Prims: []glb.OutPrim{p}}}})
	s = Check([]string{geoPackage(t, "kindra_geo", map[string][]byte{"band.glb": b})}, nil)[0]
	if len(s.Findings) != 1 || s.Findings[0].Rule != RulePartsSides || s.Findings[0].Severity != Warning {
		t.Errorf("sides: %v", s.Findings)
	}
}

// shaperJoints are a shaper's joints and a joint to put the box on (the first spine bone, else the second joint).
func shaperJoints(t *testing.T, g *Game, sh Shaper) ([]glb.Joint, int) {
	t.Helper()
	raw, err := g.Archive(sh.Archive)
	if err != nil {
		t.Fatal(err)
	}
	js, err := skins.ModelJoints(raw, sh.ModelPath)
	if err != nil {
		t.Fatal(err)
	}
	at := min(1, len(js)-1)
	for i, j := range js {
		if strings.Contains(strings.ToLower(j.Name), "spine") {
			at = i
			break
		}
	}
	return js, at
}

// With the game: the rules that need it (each fails alone), the ones that don't (as without it), and parts.shaper
// for a form that isn't proven (made so here by taking it off ProvenForms for the test).
func TestGeoRulesGame(t *testing.T) {
	g := game(t)
	for rule, files := range geoCases(t) {
		s := Check([]string{geoPackage(t, "kindra_geo", files)}, g)[0]
		if got := errorRules(s); len(got) != 1 || got[0] != rule {
			t.Errorf("%s: fails with %v: %v", rule, got, s.Findings)
		}
	}
	sh, _ := g.Shaper("kindra")
	js, at := shaperJoints(t, g, sh)
	c := jointGame(js, at)
	on := func(js []glb.Joint, c [3]float32) []byte {
		return writeGLB(t, &glb.Model{Joints: js, Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{box(c, 0.2, uint8(at))}}}})
	}
	renamed := append([]glb.Joint(nil), js...)
	renamed[at].Name = "nobone"
	moved := append([]glb.Joint(nil), js...)
	moved[0].Local[12] += 0.5 // the armature moved half a unit
	raw, err := g.Archive(sh.Archive)
	if err != nil {
		t.Fatal(err)
	}
	body, err := skins.ExportBody(raw, sh.ModelPath)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		RulePartsBones:  on(renamed, c),
		RulePartsBind:   on(moved, c),
		RulePartsBounds: on(js, [3]float32{c[0] + 30, c[1], c[2]}),
		RulePartsBase:   body, // the export itself dropped in
	}
	for rule, b := range cases {
		s := Check([]string{geoPackage(t, "kindra_geo", map[string][]byte{"box.glb": b})}, g)[0]
		if got := errorRules(s); len(got) != 1 || got[0] != rule {
			t.Errorf("%s: fails with %v: %v", rule, got, s.Findings)
		}
	}
	// a base texture as a picture of a .glb: the box with the body's diffuse map as its image
	tex, err := skins.ReadHeroFile(raw, "Heroes/ShadowAssassin/default/textures/Shadow_Assassin_D.dds")
	if err != nil {
		t.Fatal(err)
	}
	w, h, px, err := dds.Decode(tex)
	if err != nil {
		t.Fatal(err)
	}
	png, err := skins.EncodePNG(w, h, px)
	if err != nil {
		t.Fatal(err)
	}
	p := box(c, 0.2, uint8(at))
	p.Image = 0
	b := writeGLB(t, &glb.Model{Joints: js, Images: [][]byte{png}, Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{p}}}})
	s := Check([]string{geoPackage(t, "kindra_geo", map[string][]byte{"box.glb": b})}, g)[0]
	if got := errorRules(s); len(got) != 1 || got[0] != RulePartsBase {
		t.Errorf("a base texture: %v", s.Findings)
	}
}

// parts.shaper: a skin of a shaper whose body form isn't proven in the game is refused with that rule alone. Build
// 854 has no body that can't take pieces at all (skins.TestPartsFormRefused makes one), and since SKINGEO every form
// is proven, so the test takes Flin's off ProvenForms for its run.
func TestPartsShaperGame(t *testing.T) {
	g := game(t)
	sh, _ := g.Shaper("flinsgtbuttersworth")
	form, err := g.PartsForm(sh)
	if err != nil || form != skins.FormHero32Pal {
		t.Fatalf("Flin's form %s: %v", form, err)
	}
	delete(ProvenForms, form)
	defer func() { ProvenForms[form] = true }()
	js, at := shaperJoints(t, g, sh)
	b := writeGLB(t, &glb.Model{Joints: js, Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{box(jointGame(js, at), 0.2, uint8(at))}}}})
	s := Check([]string{geoPackage(t, "hutank_geo", map[string][]byte{"box.glb": b})}, g)[0]
	if got := errorRules(s); len(got) != 1 || got[0] != RulePartsShaper || s.OK() {
		t.Errorf("%v", s.Findings)
	}
}

// The box round-trips through the compiler for every shaper with room: imported from the .glb, checked and built,
// the model copy holds one mesh more in the body mesh's own vertex form, its 24 vertices where the box is (to the
// float), every joint on the box's bone (through a palette of that one bone on the shapers that draw through
// palettes), its UVs in the packed atlas, and its own three textures (the normal map the body's flat texel).
func TestGeoBuildGame(t *testing.T) {
	g := game(t)
	forms := map[string]int{}
	for _, sh := range g.Shapers {
		if sh.Why != "" || sh.Room() == 0 {
			continue
		}
		js, at := shaperJoints(t, g, sh)
		c := jointGame(js, at)
		c[1] -= 0.3
		b := writeGLB(t, &glb.Model{Joints: js, Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{box(c, 0.2, uint8(at))}}}})
		dir := geoPackage(t, sh.Key+"_geo", map[string][]byte{"box.glb": b})
		s := Check([]string{dir}, g)[0]
		if !s.OK() || len(s.Findings) != 0 {
			t.Errorf("%s: %v", sh.Key, s.Findings)
			continue
		}
		form, _ := g.PartsForm(sh)
		forms[form]++
		_, files := buildFiles(t, g, s)
		var model []byte
		for n, d := range files {
			if strings.HasSuffix(n, "/"+sh.Key+"_geo.bmdl") {
				model = d
			}
		}
		raw, _ := g.Archive(sh.Archive)
		shipped, err := skins.ReadHeroFile(raw, sh.ModelPath)
		if err != nil || model == nil {
			t.Fatalf("%s: no model copy (%v)", sh.Key, err)
		}
		checkBox(t, sh, model, shipped, files, c, at, form, g)
	}
	if forms[skins.FormHero32] == 0 || forms[skins.FormHero32Pal] == 0 || forms[skins.FormHero36Pal] == 0 {
		t.Errorf("forms built: %v", forms)
	}
}

func checkBox(t *testing.T, sh Shaper, model, shipped []byte, files map[string][]byte, c [3]float32, at int, form string, g *Game) {
	t.Helper()
	ot, err := bmdl.Parse(shipped)
	if err != nil {
		t.Fatal(err)
	}
	nt, err := bmdl.Parse(model)
	if err != nil {
		t.Fatal(err)
	}
	dm, err := bmdl.Decode(model)
	if err != nil {
		t.Fatal(err)
	}
	body, err := g.Body(sh)
	if err != nil {
		t.Fatal(err)
	}
	om := ot.Root.F["model"].(*bmdl.Node)
	nm := nt.Root.F["model"].(*bmdl.Node)
	oms, nms := om.F["meshes"].([]*bmdl.Node), nm.F["meshes"].([]*bmdl.Node)
	if len(nms) != len(oms)+1 {
		t.Fatalf("%s: %d meshes, shipped %d", sh.Key, len(nms), len(oms))
	}
	me := nms[len(nms)-1]
	if !bytes.Equal(me.F["decl"].([]byte), oms[body.Mesh].F["decl"].([]byte)) || me.F["name"] != skins.CustomPartsMesh {
		t.Errorf("%s: the new mesh %v isn't in the body mesh's form", sh.Key, me.F["name"])
	}
	m := dm.Meshes[len(dm.Meshes)-1]
	if len(m.Positions) != 24 || len(m.Indices) != 36 {
		t.Fatalf("%s: %d vertices, %d indices", sh.Key, len(m.Positions), len(m.Indices))
	}
	for i, p := range m.Positions {
		for k := 0; k < 3; k++ {
			if d := math.Abs(float64(p[k] - c[k])); math.Abs(d-0.1) > 1e-5 {
				t.Fatalf("%s: vertex %d at %v, the box's centre %v", sh.Key, i, p, c)
			}
		}
	}
	pt := dm.Parts[len(dm.Parts)-1]
	sub := nm.F["parts"].([]*bmdl.Node)[len(dm.Parts)-1].F["submeshes"].([]*bmdl.Node)[0]
	n := bmdl.U32(sub.F["material"]) >> 16
	pal := sub.F["palette"].([]uint32)
	want := uint8(at)
	if form == skins.FormHero32 {
		if n != 0 || pal[0] != 0 {
			t.Errorf("%s: a palette of %d on a body without", sh.Key, n)
		}
	} else {
		if n != 1 || pal[0] != 0xFFFFFF00|uint32(at) {
			t.Errorf("%s: palette %d %08x, want 1 bone %d", sh.Key, n, pal[0], at)
		}
		want = 0
	}
	if int(pt.Submeshes[0].Material&0xFFFF) != len(dm.Materials)-1 {
		t.Errorf("%s: the submesh's material %d", sh.Key, pt.Submeshes[0].Material)
	}
	for i, j := range m.Joints {
		if j[0] != want || m.Weights[i][0] != 1 {
			t.Fatalf("%s: vertex %d joints %v weights %v, want %d", sh.Key, i, j, m.Weights[i], want)
		}
	}
	for i, uv := range m.UVs { // one 4 x 4 flat tile at (4, 4) of a 16 x 16 atlas
		for k := 0; k < 2; k++ {
			if uv[k] < 0.25-1e-4 || uv[k] > 0.5+1e-4 {
				t.Fatalf("%s: vertex %d UV %v outside the box's tile", sh.Key, i, uv)
			}
		}
	}
	n2 := 0
	for name, d := range files {
		switch {
		case strings.HasSuffix(name, "/textures/custom_parts_N.dds"):
			_, _, px, err := dds.Decode(d)
			if err != nil || !bytes.Equal(px[:4], body.FlatNormal[:]) && math.Abs(float64(px[2])-float64(body.FlatNormal[2])) > 4 {
				t.Errorf("%s: the normal map's texel %v, the body's flat %v", sh.Key, px[:4], body.FlatNormal)
			}
			n2++
		case strings.HasSuffix(name, "/textures/custom_parts_D.dds"), strings.HasSuffix(name, "/textures/custom_parts_S.dds"):
			n2++
		}
	}
	if n2 != 3 {
		t.Errorf("%s: %d of the pieces' three textures", sh.Key, n2)
	}
}

// parts.clearance (check --clearance, a warning): a box round Kindra's spine bone is inside her body in her idle; a
// box well in front of her chest isn't.
func TestClearanceGame(t *testing.T) {
	g := game(t)
	sh, _ := g.Shaper("kindra")
	js, at := shaperJoints(t, g, sh)
	c := jointGame(js, at)
	for _, tc := range []struct {
		dy   float32
		warn bool
	}{{0, true}, {-1.2, false}} {
		b := writeGLB(t, &glb.Model{Joints: js, Meshes: []glb.OutMesh{{Name: "box", Prims: []glb.OutPrim{
			box([3]float32{c[0], c[1] + tc.dy, c[2]}, 0.1, uint8(at))}}}})
		set := Check([]string{geoPackage(t, "kindra_geo", map[string][]byte{"box.glb": b})}, g)
		if err := CheckClearance(set, g, 3, []string{"_idle"}); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, f := range set[0].Findings {
			if f.Rule == RulePartsClearance && f.Severity == Warning && f.Clearance != nil && f.Clearance.Piece != "" {
				n++
			}
		}
		if (n > 0) != tc.warn || !set[0].OK() {
			t.Errorf("box %.1f in front: %d clearance warnings: %v", -tc.dy, n, set[0].Findings)
		}
	}
}
