package skins

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"math"
	"strings"
	"testing"
	"testing/fstest"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
)

// A vertex is written as the shipped meshes': the normal's fourth byte 0, the tangent's sign 254 or 0, the UV as
// SHORT2N, the weights in bytes summing to 255 (the remainder on the largest), the joints the model's indices.
func TestEncodePartVertex(t *testing.T) {
	v := []float64{1, 2, 3, 0, 0, 2, 1, 0, 0, -1, 0.5, -0.25, 0, 1, 0, 0, 0.5, 0.25, 0.25, 0}
	out := make([]byte, 32)
	encodePartVertex(v, [4]int{7, 42, 0, 0}, out)
	le := binary.LittleEndian
	for k, want := range []float32{1, 2, 3} {
		if got := math.Float32frombits(le.Uint32(out[4*k:])); got != want {
			t.Errorf("position %d: %v", k, got)
		}
	}
	if !bytes.Equal(out[12:16], []byte{128, 128, 255, 0}) {
		t.Errorf("normal %v (unit length taken)", out[12:16])
	}
	if !bytes.Equal(out[16:20], []byte{255, 128, 128, 0}) {
		t.Errorf("tangent %v (sign -1: 0)", out[16:20])
	}
	v[9] = 1
	encodePartVertex(v, [4]int{7, 42, 0, 0}, out)
	if out[19] != 254 {
		t.Errorf("sign +1: %d", out[19])
	}
	if u, w := int16(le.Uint16(out[20:])), int16(le.Uint16(out[22:])); u != 16384 || w != -8192 {
		t.Errorf("UV %d %d", u, w)
	}
	if w := out[24:28]; int(w[0])+int(w[1])+int(w[2])+int(w[3]) != 255 || w[0] != 127 {
		t.Errorf("weights %v", w)
	}
	if !bytes.Equal(out[28:32], []byte{7, 42, 0, 0}) {
		t.Errorf("joints %v", out[28:32])
	}
}

// Pieces the mesh can't hold are refused.
func TestCheckPart(t *testing.T) {
	good := func() partFile {
		return partFile{Name: "x", Bones: []string{"a"}, Triangles: [][3]int{{0, 1, 2}}, Vertices: [][]float64{
			{0, 0, 0, 0, 0, 1, 1, 0, 0, 1, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0},
			{1, 0, 0, 0, 0, 1, 1, 0, 0, 1, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0},
			{0, 1, 0, 0, 0, 1, 1, 0, 0, 1, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0}}}
	}
	p := good()
	if err := checkPart(&p); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]func(p *partFile){
		"short vertex": func(p *partFile) { p.Vertices[0] = p.Vertices[0][:19] },
		"uv":           func(p *partFile) { p.Vertices[1][10] = 1.5 },
		"joint":        func(p *partFile) { p.Vertices[1][12] = 1 },
		"weights":      func(p *partFile) { p.Vertices[2][16] = 0.5 },
		"negative":     func(p *partFile) { p.Vertices[2][17] = -0.1; p.Vertices[2][16] = 1.1 },
		"triangle":     func(p *partFile) { p.Triangles[0][2] = 3 },
		"nan":          func(p *partFile) { p.Vertices[0][3] = math.NaN() },
		"no bones":     func(p *partFile) { p.Bones = nil },
	} {
		p := good()
		bad(&p)
		if err := checkPart(&p); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	for name, man := range map[string]string{
		"unknown field": `{"mesh": "m", "diffuse": "d.png", "specular": "s.png", "parts": ["p.json"], "x": 1}`,
		"no parts":      `{"mesh": "m", "diffuse": "d.png", "specular": "s.png", "parts": []}`,
		"missing file":  `{"mesh": "m", "diffuse": "d.png", "specular": "s.png", "parts": ["q.json"]}`,
	} {
		fsys := fstest.MapFS{"v/parts.json": {Data: []byte(man)}, "v/p.json": {Data: []byte(`{"name": "p"}`)}}
		if _, _, err := loadParts(fsys, "v"); err == nil {
			t.Errorf("manifest %s accepted", name)
		}
	}
}

// checkParts (TestArtGame's model check): the copy has one material, mesh and part more than the shipped model,
// in that order at the end. The material is the base's copy (shader, technique, parameters but the manifest's,
// the environment map) with the three textures in the skin's folder, each made by the art; the mesh has the
// shipped vertex layout, the pieces' vertex and index counts, positions, UVs and weights as the files give them
// and every joint on the bone the file names; the part draws all of it with the new material. The model's bounds
// hold the old ones and the pieces. Afterwards the three are taken off nt again (and the model bounds put back), so
// the rest of the check compares the shipped content.
func checkParts(t *testing.T, ot, nt *bmdl.Tree, fsys fs.FS, dir string, art map[string][2]string) {
	t.Helper()
	om, nm := ot.Root.F["model"].(*bmdl.Node), nt.Root.F["model"].(*bmdl.Node)
	count := func(m *bmdl.Node, k string) int { return len(m.F[k].([]*bmdl.Node)) }
	counts := map[string]string{"materials": "material_count", "meshes": "mesh_count", "parts": "part_count"}
	for k, c := range counts {
		if count(nm, k) != count(om, k)+1 || int(bmdl.U32(nm.F[c])) != count(nm, k) {
			t.Fatalf("%s: %d (count %v), shipped %d", k, count(nm, k), nm.F[c], count(om, k))
		}
	}
	man, files, err := loadParts(fsys, dir)
	if err != nil {
		t.Fatal(err)
	}
	nmats := nm.F["materials"].([]*bmdl.Node)
	base, mat := om.F["materials"].([]*bmdl.Node)[man.Base], nmats[len(nmats)-1]
	for _, k := range []string{"shader", "technique", "flags", "params"} {
		if !sameValue(base.F[k], mat.F[k]) {
			t.Errorf("the pieces' material's %s differs from the base's", k)
		}
	}
	ownTex := 0
	for i, tx := range mat.F["textures"].([]*bmdl.Node) {
		bx := base.F["textures"].([]*bmdl.Node)[i]
		p, slot := tx.F["path"].(string), tx.F["slot"].(string)
		if slot == "envMap" {
			if p != bx.F["path"].(string) {
				t.Errorf("envMap %s", p)
			}
			continue
		}
		if a, ok := art[p]; !ok || a[1] != "own" || tx.F["path_hash"] != bmdl.FNV1(p) {
			t.Errorf("the pieces' %s %s isn't one of the art's own textures (hash %v)", slot, p, tx.F["path_hash"])
		}
		ownTex++
	}
	if ownTex != 3 {
		t.Errorf("%d own textures, want 3", ownTex)
	}
	b, _ := bmdl.Write(nt)
	dm, err := bmdl.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	me := dm.Meshes[len(dm.Meshes)-1]
	if me.Name != man.Mesh {
		t.Errorf("mesh %q", me.Name)
	}
	vi, ii := 0, 0
	for _, pf := range files {
		for _, tr := range pf.Triangles {
			for k, x := range tr {
				if int(me.Indices[ii+k]) != vi+x {
					t.Fatalf("%s: index %d is %d, want %d", pf.Name, ii+k, me.Indices[ii+k], vi+x)
				}
			}
			ii += 3
		}
		for _, v := range pf.Vertices {
			p, uv, w, j := me.Positions[vi], me.UVs[vi], me.Weights[vi], me.Joints[vi]
			for k := 0; k < 3; k++ {
				if p[k] != float32(v[k]) {
					t.Fatalf("%s: vertex position %v, want %v", pf.Name, p, v[:3])
				}
			}
			if math.Abs(float64(uv[0])-v[10]) > 1e-4 || math.Abs(float64(uv[1])-v[11]) > 1e-4 {
				t.Fatalf("%s: UV %v, want %v", pf.Name, uv, v[10:12])
			}
			sum := float32(0)
			for k := 0; k < 4; k++ {
				sum += w[k]
				if math.Abs(float64(w[k])-v[16+k]) > 1.5/255 {
					t.Fatalf("%s: weights %v, want %v", pf.Name, w, v[16:20])
				}
				if v[16+k] > 0 && dm.BoneNames[j[k]] != pf.Bones[int(v[12+k])] {
					t.Fatalf("%s: joint %d is %s, want %s", pf.Name, k, dm.BoneNames[j[k]], pf.Bones[int(v[12+k])])
				}
			}
			if math.Abs(float64(sum)-1) > 1e-6 {
				t.Fatalf("%s: weights sum to %v", pf.Name, sum)
			}
			vi++
		}
	}
	if vi != len(me.Positions) || ii != len(me.Indices) {
		t.Errorf("%d vertices, %d indices; the files give %d, %d", len(me.Positions), len(me.Indices), vi, ii)
	}
	pt := dm.Parts[len(dm.Parts)-1]
	if pt.Mesh != len(dm.Meshes)-1 || len(pt.Submeshes) != 1 || pt.Submeshes[0] != (bmdl.Submesh{Start: 0,
		Count: len(me.Indices), Material: len(nmats) - 1}) {
		t.Errorf("part %+v", pt)
	}
	ob, nb := om.F["bounds"].([]float32), nm.F["bounds"].([]float32)
	for k := 0; k < 3; k++ {
		if nb[k]-nb[4+k] > ob[k]-ob[4+k]+1e-5 || nb[k]+nb[4+k] < ob[k]+ob[4+k]-1e-5 {
			t.Errorf("the model bounds %v don't hold the shipped %v", nb, ob)
		}
		for _, p := range me.Positions {
			if p[k] < nb[k]-nb[4+k]-1e-4 || p[k] > nb[k]+nb[4+k]+1e-4 {
				t.Fatalf("a piece's vertex %v is outside the model bounds %v", p, nb)
			}
		}
	}
	// the drop (SKIN5b: the default's flap on the ribbon chain): mesh 0 keeps the shipped triangles in order but for
	// whole islands, no kept triangle has a vertex led by a dropped bone, and three quarters of the dropped touch one
	if len(man.Drop) > 0 {
		checkDrop(t, ot, nt, man.Drop)
	}
	// take them off again
	for k, c := range counts {
		l := nm.F[k].([]*bmdl.Node)
		nm.F[k] = l[:len(l)-1]
		nm.F[c] = uint32(len(l) - 1)
	}
	nm.F["bounds"] = ob
}

func sameValue(a, b any) bool {
	switch x := a.(type) {
	case []*bmdl.Node:
		y, ok := b.([]*bmdl.Node)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			for k, v := range x[i].F {
				if !sameValue(v, y[i].F[k]) {
					return false
				}
			}
		}
		return true
	default:
		return a == b
	}
}

// checkOwnTexture: one of the pieces' textures, DXT5 with the shipped chain of mips (the atlas 1024 x 1024 down to
// 8 x 8, the flat normal map 64 x 64).
func checkOwnTexture(t *testing.T, name string, b []byte) {
	t.Helper()
	in, err := dds.ReadInfo(b)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	side := 1024
	if strings.HasSuffix(name, "_N.dds") {
		side = partsTexSize
	}
	if in.W != side || in.H != side || in.Mips != dds.DefaultMips(side, side) || !strings.EqualFold(in.Format, "dxt5") {
		t.Errorf("%s: %+v", name, in)
	}
}

// checkDrop compares mesh 0 of the copy (nt) with the shipped one (ot) and then puts the shipped index list back
// into nt for the rest of the comparison.
func checkDrop(t *testing.T, ot, nt *bmdl.Tree, bones []string) {
	t.Helper()
	ob, _ := bmdl.Write(ot)
	od, err := bmdl.Decode(ob)
	if err != nil {
		t.Fatal(err)
	}
	drop := map[int]bool{}
	for _, b := range bones {
		for i, n := range od.BoneNames {
			if n == b {
				drop[i] = true
			}
		}
	}
	me := od.Meshes[0]
	nm := nt.Root.F["model"].(*bmdl.Node)
	nmesh := nm.F["meshes"].([]*bmdl.Node)[0]
	ni := nmesh.F["indices"].([]byte)
	led := func(v uint16) bool { // the vertex's largest weight is on a dropped bone
		k := 0
		for q := 1; q < 4; q++ {
			if me.Weights[v][q] > me.Weights[v][k] {
				k = q
			}
		}
		return drop[int(me.Joints[v][k])]
	}
	touches := func(v uint16) bool {
		for q := 0; q < 4; q++ {
			if me.Weights[v][q] > 0 && drop[int(me.Joints[v][q])] {
				return true
			}
		}
		return false
	}
	at, dropped, touching := 0, 0, 0
	for k := 0; k+2 < len(me.Indices); k += 3 {
		tri := me.Indices[k : k+3]
		kept := at+6 <= len(ni)
		for q := 0; kept && q < 3; q++ {
			kept = binary.LittleEndian.Uint16(ni[at+2*q:]) == tri[q]
		}
		if kept {
			at += 6
			if led(tri[0]) || led(tri[1]) || led(tri[2]) {
				t.Fatalf("kept triangle %d has a vertex led by a dropped bone", k/3)
			}
			continue
		}
		dropped++
		if touches(tri[0]) || touches(tri[1]) || touches(tri[2]) {
			touching++
		}
	}
	if at != len(ni) {
		t.Fatalf("mesh 0's index list isn't the shipped one less whole triangles (%d of %d bytes matched)", at, len(ni))
	}
	// Build 854 has two flap islands and five hair islands including the fringe.
	const expected = 2*109 + 343 + 113 + 76 + 69 + 35
	if dropped != expected || touching*4 < dropped*3 {
		t.Errorf("dropped %d triangles, %d touching the dropped bones", dropped, touching)
	}
	t.Logf("drop: %d of %d triangles, %d touching %v", dropped, len(me.Indices)/3, touching, bones)
	om := ot.Root.F["model"].(*bmdl.Node)
	omesh := om.F["meshes"].([]*bmdl.Node)[0]
	nmesh.F["indices"], nmesh.F["index_count"] = omesh.F["indices"], omesh.F["index_count"]
	for i, p := range nm.F["parts"].([]*bmdl.Node) {
		if bmdl.U32(p.F["mesh"]) == 0 {
			os := om.F["parts"].([]*bmdl.Node)[i].F["submeshes"].([]*bmdl.Node)
			for j, sm := range p.F["submeshes"].([]*bmdl.Node) {
				sm.F["index_count"] = os[j].F["index_count"]
			}
		}
	}
}

// windingAgainst counts a piece's triangles whose winding (counter-clockwise, the right-hand rule) points away from
// the sum of their vertices' normals.
func windingAgainst(pf partFile) int {
	n := 0
	for _, tr := range pf.Triangles {
		a, b, c := pf.Vertices[tr[0]], pf.Vertices[tr[1]], pf.Vertices[tr[2]]
		var e1, e2, nn [3]float64
		for q := 0; q < 3; q++ {
			e1[q], e2[q] = b[q]-a[q], c[q]-a[q]
			nn[q] = a[3+q] + b[3+q] + c[3+q]
		}
		cr := [3]float64{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
		if cr[0]*nn[0]+cr[1]*nn[1]+cr[2]*nn[2] <= 0 {
			n++
		}
	}
	return n
}

func TestDropIslandPercent(t *testing.T) {
	if dropIsland(14, 69, 0) || !dropIsland(1, 2, 0) {
		t.Error("default should require at least half the triangles")
	}
	if !dropIsland(14, 69, 20) || dropIsland(13, 69, 20) || !dropIsland(1, 5, 20) {
		t.Error("custom threshold must include exactly 20 percent")
	}
	for _, percent := range []int{-1, 101} {
		m := partsManifest{Mesh: "test", DropPercent: percent}
		if err := m.check(); err == nil || !strings.Contains(err.Error(), "dropPercent") {
			t.Errorf("dropPercent %d: %v", percent, err)
		}
	}
}
