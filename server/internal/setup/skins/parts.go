package skins

// SKIN5b: a skin's own pieces of geometry (content.SkinArt.Parts; Vesper's kimono pieces). They are our own
// meshes, modelled in Blender around the default model (its body only a reference:
// the cloth draped from its surface) and skinned to its bones by name, with our own texture atlas; nothing of the
// game's geometry or art is in them. makeArt appends them to the model copy as one mesh, one part (one submesh)
// and one material, a copy of the manifest's base material (the body's labsHero: its shader, technique, values and
// environment map) with the atlas's diffuse and specular maps and a flat normal map in the skin's folder.
//
// The manifest's "drop" bones take shipped geometry away (a code rule, no stored mesh): the body mesh's UV islands
// where enough triangles have their dominant bone (dropBones) among them are left out of its index list
// (Vesper: the default's hanging flap on the ribbon chain, which her skirt replaces).
//
// SKINGEO: everything follows the shaper's body (Body: its mesh, material, vertex form, bone palettes and flat normal
// texel), so any shaper's body takes pieces; and a piece may be a .glb (geo.go), read into the same piece form.
//
// The data is in the skin package's parts/ (content.SkinArt.FS): parts.json, the manifest, and one JSON per piece group. A piece file:
// "bones" (names of the model's skeleton) and per vertex 20 numbers: position (3), normal (3), tangent (3) and its
// sign, UV (v down, D3D's), four joints into "bones" and four weights (summing to 1); "triangles" (vertex indices,
// counter-clockwise seen from the front as the shipped meshes).

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"path"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/snap"
)

type partsManifest struct {
	Mesh        string               `json:"mesh"`                  // the new mesh's name
	Base        int                  `json:"base"`                  // the model's material the pieces' material copies
	Diffuse     string               `json:"diffuse"`               // the atlas's diffuse map (an RGBA PNG; alpha the emission mask)
	Specular    string               `json:"specular"`              // its specular map (an RGBA PNG)
	Material    map[string][]float32 `json:"material"`              // parameters set on the copy (by name)
	Parts       []string             `json:"parts"`                 // the piece files
	DropPercent int                  `json:"dropPercent,omitempty"` // minimum dominant triangle share per island, 0 defaults to 50
	Drop        []string             `json:"drop"`                  // bones whose islands of mesh 0 are dropped
	Swell       []partsSwell         `json:"swell"`                 // SKINB: bones whose vertices of mesh 0 are moved away from a centre
}

// partsSwell reshapes the shipped body by a rule (SKINB; a shipped mesh is never stored): every vertex of mesh 0 with
// a weight w on Bone moves from p to p + (p - Centre) * Scale * w, per axis. The mesh's own data (normals, UVs,
// weights, triangles) stays.
type partsSwell struct {
	Bone   string     `json:"bone"`
	Centre [3]float64 `json:"centre"`
	Scale  [3]float64 `json:"scale"`
}

type partFile struct {
	Name      string      `json:"name"`
	Bones     []string    `json:"bones"`
	Vertices  [][]float64 `json:"vertices"`
	Triangles [][3]int    `json:"triangles"`
}

// partsDecl is the vertex layout the pieces are written in: nearly every mesh of the shipped hero models has it (32 bytes:
// FLOAT3 position, UBYTE4N normal, UBYTE4N tangent and its sign, SHORT2N UV, UBYTE4N weights, UBYTE4 joints; the
// engine's own usage codes).
var partsDecl = []byte{
	0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 12, 0, 8, 0, 1, 0, 0, 0, 16, 0, 8, 0, 2, 0, 0, 0, 20, 0, 9, 0, 4, 0,
	0, 0, 24, 0, 8, 0, 6, 0, 0, 0, 28, 0, 5, 0, 7, 0, 255, 0, 0, 0, 0, 0, 0, 0}

// flatNormal is a normal map texel with no relief in the shipped heroes' encoding (Kindra's N map: red 255, the
// tangent-space X and Y in alpha and green at 128, blue about 41, the medians).
var flatNormal = [4]byte{255, 128, 41, 128}

// partsTexSize is the flat normal map's side.
const partsTexSize = 64

// loadParts reads a parts folder's manifest and pieces with the checks that need no game (readParts without a
// skeleton: a .glb's bones keep the file's joint names).
func loadParts(fsys fs.FS, dir string) (*partsManifest, []partFile, error) {
	ps, err := readParts(fsys, dir, nil)
	if err != nil {
		return nil, nil, err
	}
	return ps.man, ps.files, nil
}

// decodeManifest reads parts.json: strict, mesh and parts required, diffuse and specular together or neither (the
// .glb files' own textures make the atlas), base -1 when not given (the body's material).
func decodeManifest(b []byte, dir string) (*partsManifest, error) {
	man := partsManifest{Base: -1}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&man); err != nil {
		return nil, fmt.Errorf("skins: parts %s/parts.json: %w", dir, err)
	}
	if man.Mesh == "" || len(man.Parts) == 0 {
		return nil, fmt.Errorf("skins: parts %s/parts.json: mesh and parts are required", dir)
	}
	if man.Base < -1 {
		return nil, fmt.Errorf("skins: parts %s/parts.json: base %d", dir, man.Base)
	}
	if err := man.check(); err != nil {
		return nil, issue(RulePartsManifest, "parts.json", "%v", err)
	}
	return &man, nil
}

// decodePart reads one piece file (JSON) and checks its numbers.
// meshNameRE is the pieces' mesh name: it names the new mesh and the atlas textures (<mesh>_D.dds) in the skin's folder.
var meshNameRE = regexp.MustCompile(`\A[A-Za-z][A-Za-z0-9_]*\z`)

// check is the manifest's bounds (SKINSEC; skinlimit): the mesh's name, the pieces named (at most skinlimit.Pieces,
// each once: readParts reads every one before the pieces' own limits apply, and one 270 KB piece named 2000 times
// held 3.3 GB), the bones dropped, the swell rules (a centre within the coordinates' bound, a scale that neither
// collapses nor throws the body away: positions of 1e30 made the model's bounds infinite) and the material's values.
func (m *partsManifest) check() error {
	if len(m.Mesh) > skinlimit.MeshName || !meshNameRE.MatchString(m.Mesh) {
		return fmt.Errorf("mesh %.40q: A-Z, a-z, 0-9 and _, a letter first, at most %d characters", m.Mesh, skinlimit.MeshName)
	}
	if len(m.Parts) > skinlimit.Pieces {
		return fmt.Errorf("%d pieces named, at most %d", len(m.Parts), skinlimit.Pieces)
	}
	seen := map[string]bool{}
	for _, p := range m.Parts {
		if seen[strings.ToLower(p)] {
			return fmt.Errorf("the piece %.40q twice", p)
		}
		seen[strings.ToLower(p)] = true
	}
	if m.DropPercent < 0 || m.DropPercent > 100 {
		return fmt.Errorf("dropPercent: expected 0..100, got %d", m.DropPercent)
	}
	if len(m.Drop) > skinlimit.DropBones {
		return fmt.Errorf("drop: %d bones, at most %d", len(m.Drop), skinlimit.DropBones)
	}
	if len(m.Swell) > skinlimit.Swells {
		return fmt.Errorf("swell: %d rules, at most %d", len(m.Swell), skinlimit.Swells)
	}
	for i, r := range m.Swell {
		for k := 0; k < 3; k++ {
			if !(math.Abs(r.Centre[k]) <= skinlimit.Coord) || !(r.Scale[k] >= skinlimit.SwellMin && r.Scale[k] <= skinlimit.SwellMax) {
				return fmt.Errorf("swell[%d]: a centre within %v of the origin, a scale %v..%v", i, skinlimit.Coord,
					skinlimit.SwellMin, skinlimit.SwellMax)
			}
		}
	}
	return checkParams(m.Material)
}

func decodePart(b []byte, dir, name string) (*partFile, error) {
	var pf partFile
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&pf); err != nil {
		return nil, fmt.Errorf("skins: parts %s/%s: %w", dir, name, err)
	}
	if err := checkPart(&pf); err != nil {
		return nil, fmt.Errorf("skins: parts %s/%s: %w", dir, name, err)
	}
	return &pf, nil
}

// checkPart refuses a piece file whose numbers the mesh can't hold.
func checkPart(pf *partFile) error {
	if len(pf.Bones) == 0 || len(pf.Vertices) == 0 || len(pf.Triangles) == 0 {
		return fmt.Errorf("no bones, vertices or triangles")
	}
	for i, v := range pf.Vertices {
		if len(v) != 20 {
			return fmt.Errorf("vertex %d: %d numbers, want 20", i, len(v))
		}
		for _, x := range v {
			if math.IsNaN(x) || math.IsInf(x, 0) {
				return fmt.Errorf("vertex %d: not a number", i)
			}
		}
		if v[10] < -1 || v[10] > 1 || v[11] < -1 || v[11] > 1 {
			return fmt.Errorf("vertex %d: UV %.3f, %.3f outside -1..1 (SHORT2N)", i, v[10], v[11])
		}
		sum := 0.0
		for k := 0; k < 4; k++ {
			j, w := v[12+k], v[16+k]
			if j != math.Trunc(j) || j < 0 || int(j) >= len(pf.Bones) {
				return fmt.Errorf("vertex %d: joint %v not one of the %d bones", i, j, len(pf.Bones))
			}
			if w < 0 {
				return fmt.Errorf("vertex %d: weight %v", i, w)
			}
			sum += w
		}
		if math.Abs(sum-1) > 0.01 {
			return fmt.Errorf("vertex %d: weights sum to %.4f", i, sum)
		}
	}
	for i, t := range pf.Triangles {
		for _, x := range t {
			if x < 0 || x >= len(pf.Vertices) {
				return fmt.Errorf("triangle %d: vertex %d of %d", i, x, len(pf.Vertices))
			}
		}
	}
	return nil
}

// normByte is a UBYTE4N component of a value in -1..1 (the shipped meshes' rounding, rezen's encoder).
func normByte(x float64) byte { return byte(max(0, min(255, int(math.RoundToEven((x+1)*127.5))))) }

// encodePartVertex writes one vertex in partsDecl's layout (out 32 bytes) or partsDeclF2's (36: the UV as FLOAT2);
// joints are the model's bone indices (or a palette's).
func encodePartVertex(v []float64, joints [4]int, out []byte) {
	le := binary.LittleEndian
	for k := 0; k < 3; k++ {
		le.PutUint32(out[4*k:], math.Float32bits(float32(v[k])))
	}
	n := unit(v[3], v[4], v[5])
	t := unit(v[6], v[7], v[8])
	out[12], out[13], out[14], out[15] = normByte(n[0]), normByte(n[1]), normByte(n[2]), 0
	sign := byte(254) // the shipped tangents' sign byte: 254 or 0
	if v[9] < 0 {
		sign = 0
	}
	out[16], out[17], out[18], out[19] = normByte(t[0]), normByte(t[1]), normByte(t[2]), sign
	wo := 24 // the weights' offset, the joints' 4 more
	if len(out) == 36 {
		le.PutUint32(out[20:], math.Float32bits(float32(v[10])))
		le.PutUint32(out[24:], math.Float32bits(float32(v[11])))
		wo = 28
	} else {
		le.PutUint16(out[20:], uint16(int16(max(-32767, min(32767, int(math.RoundToEven(v[10]*32767)))))))
		le.PutUint16(out[22:], uint16(int16(max(-32767, min(32767, int(math.RoundToEven(v[11]*32767)))))))
	}
	// the weights in bytes summing to 255 (the remainder on the largest), as the shipped data
	var wb [4]int
	tot, kmax := 0, 0
	sum := v[16] + v[17] + v[18] + v[19]
	for k := 0; k < 4; k++ {
		wb[k] = int(math.RoundToEven(v[16+k] / sum * 255))
		tot += wb[k]
		if wb[k] > wb[kmax] {
			kmax = k
		}
	}
	wb[kmax] += 255 - tot
	for k := 0; k < 4; k++ {
		out[wo+k] = byte(wb[k])
		out[wo+4+k] = byte(joints[k])
	}
}

func unit(x, y, z float64) [3]float64 {
	l := math.Sqrt(x*x + y*y + z*z)
	if l < 1e-12 {
		return [3]float64{0, 0, 1}
	}
	return [3]float64{x / l, y / l, z / l}
}

func dropIsland(matches, total, percent int) bool {
	if percent == 0 {
		percent = 50
	}
	return 100*matches >= percent*total
}

// dropBones leaves out of the body mesh's index list (and its submeshes' ranges) the UV islands where the specified percentage
// of triangles have their dominant bone in bones; me is the body mesh decoded with skeleton joints (skeletonMesh).
// It returns the number of triangles dropped.
func dropBones(tree *bmdl.Tree, me *bmdl.Mesh, mesh int, boneNames, bones []string, percent int) (int, error) {
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	meshes, _ := model.F["meshes"].([]*bmdl.Node)
	parts, _ := model.F["parts"].([]*bmdl.Node)
	if mesh >= len(meshes) {
		return 0, fmt.Errorf("skins: parts: no mesh to drop from")
	}
	set := map[int]bool{}
	for _, b := range bones {
		found := false
		for i, n := range boneNames {
			if n == b {
				set[i], found = true, true
			}
		}
		if !found {
			return 0, fmt.Errorf("skins: parts: drop: the model has no bone %q", b)
		}
	}
	var tris [][3]uint16
	for t := 0; t+2 < len(me.Indices); t += 3 {
		tris = append(tris, [3]uint16{me.Indices[t], me.Indices[t+1], me.Indices[t+2]})
	}
	drop := make([]bool, len(tris))
	n := 0
	for _, isl := range uvIslands(me, tris) {
		hit := 0
		for _, ti := range isl {
			if set[dominantBone(me, tris[ti])] {
				hit++
			}
		}
		if dropIsland(hit, len(isl), percent) {
			for _, ti := range isl {
				drop[ti] = true
				n++
			}
		}
	}
	if n == 0 {
		return 0, fmt.Errorf("skins: parts: drop %v takes no island of the body mesh", bones)
	}
	if 2*n > len(tris) { // SKINSEC: a drop takes islands (ribbons, a cape), never most of the body
		return 0, fmt.Errorf("skins: parts: drop %v takes %d of the body's %d triangles, more than half", bones, n, len(tris))
	}
	var ib []byte
	kept := make([]int, len(tris)+1) // kept[t]: the triangles kept before triangle t
	for ti, t := range tris {
		kept[ti+1] = kept[ti]
		if !drop[ti] {
			kept[ti+1]++
			for _, x := range t {
				ib = binary.LittleEndian.AppendUint16(ib, x)
			}
		}
	}
	meshes[mesh].F["indices"] = ib
	meshes[mesh].F["index_count"] = uint32(len(ib) / 2)
	for _, p := range parts {
		if int(bmdl.U32(p.F["mesh"])) != mesh {
			continue
		}
		subs, _ := p.F["submeshes"].([]*bmdl.Node)
		for _, sm := range subs {
			start, count := int(bmdl.U32(sm.F["index_start"])), int(bmdl.U32(sm.F["index_count"]))
			if start%3 != 0 || count%3 != 0 || (start+count)/3 > len(tris) {
				return 0, fmt.Errorf("skins: parts: a submesh's range %d+%d isn't whole triangles of the mesh", start, count)
			}
			a, b := kept[start/3], kept[(start+count)/3]
			if count > 0 && b == a { // SKINSEC: a submesh drawing nothing (the client checks no index range)
				return 0, fmt.Errorf("skins: parts: drop %v takes every triangle of a submesh of the body", bones)
			}
			sm.F["index_start"] = uint32(3 * a)
			sm.F["index_count"] = uint32(3 * (b - a))
		}
	}
	return n, nil
}

// swellBones applies the manifest's swell rules to the body mesh's positions (in the tree's vertex blob: FLOAT3 at
// offset 0 of both vertex forms) and grows the bounds of the mesh, of its parts and submeshes and of the model to
// hold the moved vertices; me is the body mesh with skeleton joints. It returns the number of vertices moved.
func swellBones(tree *bmdl.Tree, me *bmdl.Mesh, mesh int, boneNames []string, rules []partsSwell) (int, error) {
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	if model == nil {
		return 0, fmt.Errorf("skins: parts: no mesh to swell")
	}
	meshes, _ := model.F["meshes"].([]*bmdl.Node)
	parts, _ := model.F["parts"].([]*bmdl.Node)
	if mesh >= len(meshes) {
		return 0, fmt.Errorf("skins: parts: no mesh to swell")
	}
	d, _ := meshes[mesh].F["decl"].([]byte)
	stride := declStride(d)
	if stride == 0 {
		return 0, fmt.Errorf("skins: parts: swell: the body mesh's vertex layout isn't a hero mesh's")
	}
	old, _ := meshes[mesh].F["vertices"].([]byte)
	if len(old) != stride*len(me.Positions) || len(me.Joints) != len(me.Positions) || len(me.Weights) != len(me.Positions) {
		return 0, fmt.Errorf("skins: parts: swell: the body mesh has %d bytes for %d vertices", len(old), len(me.Positions))
	}
	vb := append([]byte(nil), old...)
	lo := [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	moved := map[int]bool{}
	for _, r := range rules {
		bone := -1
		for i, n := range boneNames {
			if n == r.Bone {
				bone = i
			}
		}
		if bone < 0 {
			return 0, fmt.Errorf("skins: parts: swell: the model has no bone %q", r.Bone)
		}
		hit := 0
		for i := range me.Positions {
			w := 0.0
			for k := 0; k < 4; k++ {
				if int(me.Joints[i][k]) == bone {
					w += float64(me.Weights[i][k])
				}
			}
			if w <= 0 {
				continue
			}
			hit++
			moved[i] = true
			for k := 0; k < 3; k++ {
				o := i*stride + 4*k
				p := float64(math.Float32frombits(binary.LittleEndian.Uint32(vb[o:])))
				p += (p - r.Centre[k]) * r.Scale[k] * w
				binary.LittleEndian.PutUint32(vb[o:], math.Float32bits(float32(p)))
			}
		}
		if hit == 0 {
			return 0, fmt.Errorf("skins: parts: swell: no vertex of the body mesh is on %q", r.Bone)
		}
	}
	for i := range me.Positions {
		for k := 0; k < 3; k++ {
			p := math.Float32frombits(binary.LittleEndian.Uint32(vb[i*stride+4*k:]))
			lo[k], hi[k] = min(lo[k], p), max(hi[k], p)
		}
	}
	meshes[mesh].F["vertices"] = vb
	grow := func(n *bmdl.Node, origin bool) {
		b, _ := n.F["bounds"].([]float32)
		if len(b) != 8 {
			return
		}
		l, h := lo, hi
		for k := 0; k < 3; k++ {
			l[k], h[k] = min(l[k], b[k]-b[4+k]), max(h[k], b[k]+b[4+k])
			if origin {
				l[k], h[k] = min(l[k], 0), max(h[k], 0)
			}
		}
		n.F["bounds"] = boundsOf(l, h)
	}
	grow(meshes[mesh], false)
	for _, p := range parts {
		if int(bmdl.U32(p.F["mesh"])) != mesh {
			continue
		}
		grow(p, true)
		subs, _ := p.F["submeshes"].([]*bmdl.Node)
		for _, sm := range subs {
			grow(sm, false)
		}
	}
	grow(model, false)
	return len(moved), nil
}

// partsPalette is the bone palette the pieces are drawn through on a body that draws through palettes: the sorted
// skeleton indices of every bone a piece's joint names (at most MaxPalette), nil on a body without palettes.
func partsPalette(files []partFile, file []string, sk *Skeleton, palette bool) ([]int, error) {
	if !palette {
		return nil, nil
	}
	used := map[int]bool{}
	for i, pf := range files {
		ref := make([]bool, len(pf.Bones))
		for _, v := range pf.Vertices {
			for k := 0; k < 4; k++ {
				ref[int(v[12+k])] = true
			}
		}
		for j, b := range pf.Bones {
			if !ref[j] {
				continue
			}
			k := sk.index(b)
			if k < 0 {
				return nil, issue(RulePartsBones, file[i], "%s: the model has no bone %q", pf.Name, b)
			}
			used[k] = true
		}
	}
	if len(used) > MaxPalette {
		return nil, issue(RulePartsBones, "", "the pieces use %d bones: this shaper's meshes draw through bone palettes of at most %d", len(used), MaxPalette)
	}
	var pal []int
	for k := range used {
		pal = append(pal, k)
	}
	sort.Ints(pal)
	return pal, nil
}

// addParts appends the folder's pieces to tree (the model copy; dm its decoded shipped model, hero its archive) as a
// mesh, a part and a material, after dropping the manifest's bones' islands and swelling, and returns the atlas's
// textures in skinDir/textures. Everything follows the shaper's body (Body, SKINGEO): its mesh is the one dropped from,
// swollen and cloned for the pieces' mesh (its vertex form and, when it draws through palettes, a palette of the
// pieces' own), its material the one copied (unless parts.json names another) and its normal map's flat texel the
// pieces' normal map.
func addParts(tree *bmdl.Tree, dm *bmdl.Model, hero *heroArchive, fsys fs.FS, dir, skinDir string) ([]snap.File, error) {
	body, err := bodyOf(hero, tree, dm)
	if err != nil {
		return nil, err
	}
	if _, err := partsForm(tree, dm, body); err != nil {
		return nil, fmt.Errorf("skins: parts: %w", err)
	}
	sk, err := skeletonOf(tree)
	if err != nil {
		return nil, err
	}
	ps, err := readParts(fsys, dir, sk)
	if err != nil {
		return nil, err
	}
	man, files := ps.man, ps.files
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	if model == nil {
		return nil, fmt.Errorf("skins: parts: no model")
	}
	subs, err := palettesOf(model, body.Mesh)
	if err != nil {
		return nil, err
	}
	bm, err := skeletonMesh(dm.Meshes[body.Mesh], subs)
	if err != nil {
		return nil, err
	}
	boneNames := dm.BoneNames
	if len(man.Drop) > 0 {
		if _, err := dropBones(tree, &bm, body.Mesh, boneNames, man.Drop, man.DropPercent); err != nil {
			return nil, err
		}
	}
	if len(man.Swell) > 0 { // SKINB: the body reshaped by a rule
		if _, err := swellBones(tree, &bm, body.Mesh, boneNames, man.Swell); err != nil {
			return nil, err
		}
	}
	base := man.Base
	if base < 0 {
		base = body.Material
	}
	meshes, _ := model.F["meshes"].([]*bmdl.Node)
	parts, _ := model.F["parts"].([]*bmdl.Node)
	mats, _ := model.F["materials"].([]*bmdl.Node)
	if len(meshes) == 0 || len(parts) == 0 || base >= len(mats) {
		return nil, fmt.Errorf("skins: parts: the model has %d meshes, %d parts, no material %d", len(meshes),
			len(parts), base)
	}
	d, _ := meshes[body.Mesh].F["decl"].([]byte)
	stride := declStride(d)
	if stride == 0 {
		return nil, fmt.Errorf("skins: parts: the body mesh's vertex layout isn't a hero mesh's")
	}
	pal, err := partsPalette(files, ps.file, sk, usesPalette(subs))
	if err != nil {
		return nil, err
	}
	slot := map[int]int{} // a skeleton index -> its joint value (the palette's position, or itself)
	for i, k := range pal {
		slot[k] = i
	}
	boneIdx := map[string]int{}
	for i, n := range boneNames {
		boneIdx[n] = i
	}
	var vb, ib []byte
	lo := [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	nv := 0
	for _, pf := range files {
		local := make([]int, len(pf.Bones))
		for i, b := range pf.Bones {
			k, ok := boneIdx[b]
			if !ok || k > 255 {
				return nil, fmt.Errorf("skins: parts %s: the model has no bone %q", pf.Name, b)
			}
			if pal != nil {
				if k, ok = slot[k]; !ok {
					k = 0 // a bone no vertex names (its joints all point elsewhere)
				}
			}
			local[i] = k
		}
		base := nv
		for _, v := range pf.Vertices {
			var j [4]int
			for k := 0; k < 4; k++ {
				j[k] = local[int(v[12+k])]
			}
			out := make([]byte, stride)
			encodePartVertex(v, j, out)
			vb = append(vb, out...)
			for k := 0; k < 3; k++ {
				lo[k] = min(lo[k], float32(v[k]))
				hi[k] = max(hi[k], float32(v[k]))
			}
			nv++
		}
		for _, t := range pf.Triangles {
			for _, x := range t {
				ib = binary.LittleEndian.AppendUint16(ib, uint16(base+x))
			}
		}
	}
	if nv > 65535 {
		return nil, fmt.Errorf("skins: parts: %d vertices (16-bit indices)", nv)
	}
	for _, m := range meshes { // SKINSEC: a mesh of its own name, not one of the model's
		if n, _ := m.F["name"].(string); strings.EqualFold(n, man.Mesh) {
			return nil, fmt.Errorf("skins: parts: the mesh name %s is the model's own mesh's", man.Mesh)
		}
	}
	box := boundsOf(lo, hi)
	me := meshes[body.Mesh].Clone()
	me.F["name"] = man.Mesh
	me.F["name_hash"] = bmdl.FNV1(man.Mesh)
	me.F["material"] = uint32(0)
	me.F["vertices"] = vb
	me.F["indices"] = ib
	me.F["vertex_count"] = uint32(nv)
	me.F["index_count"] = uint32(len(ib) / 2)
	me.F["bounds"] = box
	if _, ok := me.F["target_count"]; ok {
		me.F["target_count"] = uint32(0)
		me.F["targets"] = nil
	}
	mat := mats[base].Clone()
	if err := setParams(mat, man.Material, dir+"/parts.json"); err != nil {
		return nil, err
	}
	var out []snap.File
	texs, _ := mat.F["textures"].([]*bmdl.Node)
	set := 0
	for _, t := range texs {
		slot, _ := t.F["slot"].(string)
		var name string
		var data []byte
		switch slot {
		case "diffuseMap", "specularMap":
			src, img := man.Diffuse, ps.diffuse
			if slot == "specularMap" {
				src, img = man.Specular, ps.specular
			}
			if img != nil { // packed from the .glb files' own textures
				data, err = dds.Encode(img.Rect.Dx(), img.Rect.Dy(), img.Pix, "dxt5", 0)
			} else {
				data, err = partsTexture(fsys, dir, src)
			}
			if err != nil {
				return nil, err
			}
			name = man.Mesh + map[string]string{"diffuseMap": "_D.dds", "specularMap": "_S.dds"}[slot]
		case "normalMap":
			px := bytes.Repeat(body.FlatNormal[:], partsTexSize*partsTexSize)
			if data, err = dds.Encode(partsTexSize, partsTexSize, px, "dxt5", 0); err != nil {
				return nil, err
			}
			name = man.Mesh + "_N.dds"
		default:
			continue // the environment map stays the base material's
		}
		p := skinDir + "/textures/" + name
		t.F["path"] = p
		t.F["path_hash"] = bmdl.FNV1(p)
		out = append(out, snap.File{Name: p, Data: data})
		set++
	}
	if set != 3 {
		return nil, fmt.Errorf("skins: parts: the base material has %d of the diffuse, specular and normal maps", set)
	}
	matRef := uint32(len(mats))
	palette := make([]uint32, 16)
	if pal != nil { // the shipped palette form: 64 bytes of skeleton indices, 0xFF after the last; the size in the high half
		matRef |= uint32(len(pal)) << 16
		for k := 0; k < 64; k++ {
			b := uint32(0xFF)
			if k < len(pal) {
				b = uint32(pal[k])
			}
			palette[k/4] |= b << (8 * (k % 4))
		}
	}
	sub := &bmdl.Node{Type: "Submesh", F: map[string]any{"bounds": box, "index_start": uint32(0),
		"index_count": uint32(len(ib) / 2), "material": matRef, "palette": palette}}
	plo, phi := lo, hi // a part's bounds hold the origin too (as the shipped models' bounds)
	for k := 0; k < 3; k++ {
		plo[k], phi[k] = min(plo[k], 0), max(phi[k], 0)
	}
	part := &bmdl.Node{Type: "Part", F: map[string]any{"bounds": boundsOf(plo, phi), "mesh": uint32(len(meshes)),
		"submesh_count": uint32(1), "submeshes": []*bmdl.Node{sub}}}
	model.F["materials"] = append(mats, mat)
	model.F["material_count"] = uint32(len(mats) + 1)
	model.F["meshes"] = append(meshes, me)
	model.F["mesh_count"] = uint32(len(meshes) + 1)
	model.F["parts"] = append(parts, part)
	model.F["part_count"] = uint32(len(parts) + 1)
	if mb, _ := model.F["bounds"].([]float32); len(mb) == 8 {
		for k := 0; k < 3; k++ {
			lo[k] = min(lo[k], mb[k]-mb[4+k])
			hi[k] = max(hi[k], mb[k]+mb[4+k])
		}
		model.F["bounds"] = boundsOf(lo, hi)
	}
	return out, nil
}

// partsTexture encodes one of the atlas's PNGs (dir/file in fsys) as a DXT5 texture with the shipped chain of mips.
func partsTexture(fsys fs.FS, dir, file string) ([]byte, error) {
	b, err := fs.ReadFile(fsys, path.Join(dir, file))
	if err != nil {
		return nil, fmt.Errorf("skins: parts: %w", err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("skins: parts %s/%s: %w", dir, file, err)
	}
	bd := img.Bounds()
	w, h := bd.Dx(), bd.Dy()
	nrgba := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			nrgba.Set(x, y, img.At(bd.Min.X+x, bd.Min.Y+y))
		}
	}
	return dds.Encode(w, h, nrgba.Pix, "dxt5", 0)
}

// boundsOf is a bmdl bounds record for a box: centre, radius (the half diagonal), half extents, radius squared.
func boundsOf(lo, hi [3]float32) []float32 {
	b := make([]float32, 8)
	r2 := float32(0)
	for k := 0; k < 3; k++ {
		b[4+k] = (hi[k] - lo[k]) / 2
		b[k] = lo[k] + b[4+k]
		r2 += b[4+k] * b[4+k]
	}
	b[3] = float32(math.Sqrt(float64(r2)))
	b[7] = r2
	return b
}
