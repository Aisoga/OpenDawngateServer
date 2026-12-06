package skins

// SKINGEO: a skin's extra geometry from glTF binary files (parts/*.glb), for every shaper. A .glb's skinned meshes are
// read by the strict reader (setup/glb), converted from glTF's Y-up space to the game's Z-up model space, posed at
// the file's rest pose (which must be the shaper's bind pose: the export, ExportBody, writes exactly that) and turned
// into today's piece files (partFile), which parts.go writes into the model copy as before. The checks are an
// allow-list with rule ids (skinc rules lists them): what the game's hero meshes can't hold, or what would
// look broken, is refused before anything is built.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"math"
	"path"
	"sort"
	"strings"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/glb"
	"dawngate/server/internal/setup/skinlimit"
)

// The geometry rules' ids (skinc's table has them with their texts).
const (
	RuleGLBFormat       = "glb.format"       // not a well-formed .glb (bounds, accessors, JSON)
	RuleGLBContent      = "glb.content"      // a camera, an animation, a morph target, an extension, points or lines, an external file
	RulePartsBones      = "parts.bones"      // a mesh not skinned, a bone the shaper hasn't, too many bones for the body's palette
	RulePartsWeights    = "parts.weights"    // more than four influences, a negative weight, weights not summing to 1
	RulePartsLimits     = "parts.limits"     // too many pieces, vertices or triangles
	RulePartsDegenerate = "parts.degenerate" // a triangle with a vertex twice or no area
	RulePartsCoords     = "parts.coords"     // a coordinate that isn't a number or is huge
	RulePartsUV         = "parts.uv"         // no UV map, or UVs outside the range the mesh form holds
	RulePartsAtlas      = "parts.atlas"      // an atlas side not a power of two up to 2048, textures in both forms, a pack too big
	RulePartsBind       = "parts.bind"       // the file's armature isn't at the shaper's bind pose
	RulePartsBounds     = "parts.bounds"     // the pieces reach far outside the body
	RulePartsBase       = "parts.base"       // the pieces hold the base model's geometry, or an atlas a base texture
	RulePartsSides      = "parts.sides"      // a warning: a vertex weighted to a left and a right bone
)

// The geometry limits.
const (
	MaxPieces        = skinlimit.Pieces        // piece files and .glb primitives together
	MaxPartVertices  = skinlimit.PartVertices  // all pieces together (the mesh's indices are 16-bit)
	MaxPartTriangles = skinlimit.PartTriangles // all pieces together
	MaxCoord         = skinlimit.Coord         // a coordinate's size, game units (Kindra is about 7 tall)
	MaxAtlasSide     = skinlimit.AtlasSide     // an atlas side (a power of two)
	MaxPalette       = skinlimit.Palette       // the bones one palette mesh's pieces may use (the shipped palettes hold up to 63)
	MaxGLBBytes      = skinlimit.GLBBytes      // one .glb
	CustomPartsMesh  = "custom_parts"
)

// PartsIssue is a refused or doubtful piece: its rule, the file (in the parts folder) and the message; Warning
// findings don't stop a build.
type PartsIssue struct {
	Rule, File, Msg string
	Warning         bool
}

func (e *PartsIssue) Error() string {
	if e.File == "" {
		return e.Msg
	}
	return e.File + ": " + e.Msg
}

func issue(rule, file, format string, a ...any) *PartsIssue {
	return &PartsIssue{Rule: rule, File: file, Msg: fmt.Sprintf(format, a...)}
}

// IssueOf is an error's rule (a PartsIssue's, "" for any other error).
func IssueOf(err error) *PartsIssue {
	var pi *PartsIssue
	if errors.As(err, &pi) {
		return pi
	}
	return nil
}

// Skeleton is a model's skeleton: the bones' names and parents and their bind pose, each bone's world matrix in
// glTF's space (Y up, column-major).
type Skeleton struct {
	Names  []string
	Parent []int
	Bind   [][16]float64
}

// The game is Z up, glTF Y up: a game point (x, y, z) is glTF's (x, z, -y) (a rotation, so windings and handedness
// stay).
var (
	toGL   = [16]float64{1, 0, 0, 0, 0, 0, -1, 0, 0, 1, 0, 0, 0, 0, 0, 1}
	fromGL = [16]float64{1, 0, 0, 0, 0, 0, 1, 0, 0, -1, 0, 0, 0, 0, 0, 1}
)

func glPoint(p [3]float64) [3]float64   { return [3]float64{p[0], p[2], -p[1]} }
func gamePoint(q [3]float64) [3]float64 { return [3]float64{q[0], -q[2], q[1]} }

// skeletonOf reads a model tree's skeleton. A bone's inverse bind matrix is stored for row vectors (v' = v M, the
// translation in the last row); its 16 floats read column-major are the same matrix for column vectors.
func skeletonOf(tree *bmdl.Tree) (*Skeleton, error) {
	sk, _ := tree.Root.F["skeleton"].(*bmdl.Node)
	if sk == nil {
		return nil, fmt.Errorf("skins: the model has no skeleton")
	}
	bones, _ := sk.F["bones"].([]*bmdl.Node)
	out := &Skeleton{}
	for i, b := range bones {
		name, _ := b.F["name"].(string)
		par := -1
		switch p := b.F["parent"].(type) {
		case int32:
			par = int(p)
		case int:
			par = p
		}
		if par >= i || par < -1 {
			return nil, fmt.Errorf("skins: bone %d's parent %d", i, par)
		}
		ib, _ := b.F["inverse_bind"].([]float32)
		if len(ib) != 16 {
			return nil, fmt.Errorf("skins: bone %s has no inverse bind matrix", name)
		}
		var m [16]float64
		for k, x := range ib {
			m[k] = float64(x)
		}
		w, ok := invert(m)
		if !ok {
			return nil, fmt.Errorf("skins: bone %s's inverse bind matrix can't be inverted", name)
		}
		out.Names = append(out.Names, name)
		out.Parent = append(out.Parent, par)
		out.Bind = append(out.Bind, glb.Mul(glb.Mul(toGL, w), fromGL))
	}
	return out, nil
}

// index is a bone's index by name (-1 none).
func (s *Skeleton) index(name string) int {
	for i, n := range s.Names {
		if n == name {
			return i
		}
	}
	return -1
}

// invert is an affine matrix's inverse (column-major).
func invert(m [16]float64) ([16]float64, bool) {
	a := [9]float64{m[0], m[4], m[8], m[1], m[5], m[9], m[2], m[6], m[10]} // row-major 3x3
	det := a[0]*(a[4]*a[8]-a[5]*a[7]) - a[1]*(a[3]*a[8]-a[5]*a[6]) + a[2]*(a[3]*a[7]-a[4]*a[6])
	if math.Abs(det) < 1e-12 || math.IsNaN(det) {
		return glb.Identity, false
	}
	inv := [9]float64{
		(a[4]*a[8] - a[5]*a[7]) / det, (a[2]*a[7] - a[1]*a[8]) / det, (a[1]*a[5] - a[2]*a[4]) / det,
		(a[5]*a[6] - a[3]*a[8]) / det, (a[0]*a[8] - a[2]*a[6]) / det, (a[2]*a[3] - a[0]*a[5]) / det,
		(a[3]*a[7] - a[4]*a[6]) / det, (a[1]*a[6] - a[0]*a[7]) / det, (a[0]*a[4] - a[1]*a[3]) / det}
	var out [16]float64
	for r := 0; r < 3; r++ {
		for c := 0; c < 3; c++ {
			out[4*c+r] = inv[3*r+c]
		}
		out[12+r] = -(inv[3*r]*m[12] + inv[3*r+1]*m[13] + inv[3*r+2]*m[14])
	}
	out[15] = 1
	return out, true
}

func apply(m [16]float64, p [3]float64, w float64) [3]float64 {
	return [3]float64{m[0]*p[0] + m[4]*p[1] + m[8]*p[2] + m[12]*w, m[1]*p[0] + m[5]*p[1] + m[9]*p[2] + m[13]*w,
		m[2]*p[0] + m[6]*p[1] + m[10]*p[2] + m[14]*w}
}

func nearIdentity(m [16]float64, tol float64) bool {
	for k, x := range m {
		if math.Abs(x-glb.Identity[k]) > tol {
			return false
		}
	}
	return true
}

// glbPiece is one primitive of a .glb as a piece file, with its material (the file's, -1 none) for the atlas pack.
type glbPiece struct {
	part     partFile
	material int
}

// importGLB reads a .glb (file: its name in the parts folder) into pieces in the game's model space. sk nil: the
// checks that need no game (the bones keep the file's joint names and the bind pose isn't compared).
func importGLB(raw []byte, file string, sk *Skeleton) ([]glbPiece, *glb.File, error) {
	if len(raw) > MaxGLBBytes {
		return nil, nil, issue(RulePartsLimits, file, "%d bytes: a .glb is at most %d MB", len(raw), MaxGLBBytes>>20)
	}
	f, err := glb.Read(raw, glb.Limits{File: MaxGLBBytes, Elements: 4 * MaxPartVertices, Meshes: 4 * MaxPieces,
		Prims: 4 * MaxPieces, ImageSide: MaxAtlasSide}) // the pieces' own limits are checkPieces' (parts.limits)
	if err != nil {
		var ge *glb.Error
		if errors.As(err, &ge) && ge.Content {
			return nil, nil, issue(RuleGLBContent, file, "%s", ge.Msg)
		}
		return nil, nil, issue(RuleGLBFormat, file, "%v", err)
	}
	var out []glbPiece
	worlds := make([][16]float64, len(f.Nodes))
	for i := range f.Nodes {
		worlds[i] = f.World(i)
	}
	meshes := 0
	for ni, n := range f.Nodes {
		if n.Mesh < 0 {
			continue
		}
		meshes++
		me := f.Meshes[n.Mesh]
		label := me.Name
		if label == "" {
			label = n.Name
		}
		if n.Skin < 0 {
			return nil, nil, issue(RulePartsBones, file, "mesh %q (node %d) isn't skinned: give it an Armature modifier on the shaper's armature and vertex groups named as its bones", label, ni)
		}
		skin := f.Skins[n.Skin]
		// each joint: its bone name, its skinning matrix at rest (world times inverse bind)
		jm := make([][16]float64, len(skin.Joints))
		names := make([]string, len(skin.Joints))
		rest := true
		for k, j := range skin.Joints {
			jm[k] = glb.Mul(worlds[j], skin.InverseBind[k])
			names[k] = f.Nodes[j].Name
			rest = rest && nearIdentity(jm[k], 1e-5)
		}
		checked := map[int]bool{}
		for pi, p := range me.Prims {
			where := fmt.Sprintf("mesh %q primitive %d", label, pi)
			if p.Joints == nil {
				return nil, nil, issue(RulePartsBones, file, "%s has no joints and weights: skin it to the shaper's armature", where)
			}
			if p.MoreInfluences {
				return nil, nil, issue(RulePartsWeights, file, "%s has more than four bone influences per vertex: limit them to 4 (the game's count) and normalise", where)
			}
			if p.UVs == nil {
				return nil, nil, issue(RulePartsUV, file, "%s has no UV map", where)
			}
			nv := len(p.Positions)
			pf := partFile{Name: file + "/" + label, Vertices: make([][]float64, nv)}
			bone := map[string]int{} // a bone name -> its index in pf.Bones
			pos := make([][3]float64, nv)
			nrm := make([][3]float64, nv)
			var joints [][4]int
			var weights [][4]float64
			var blend [][16]float64 // each vertex's skinning matrix at rest when the file's bind shape isn't its rest
			if !rest {
				blend = make([][16]float64, nv)
			}
			for v := 0; v < nv; v++ {
				var jw [4]int
				var ww [4]float64
				sum := 0.0
				m := [16]float64{}
				for k := 0; k < 4; k++ {
					w := float64(p.Weights[v][k])
					if w < 0 {
						return nil, nil, issue(RulePartsWeights, file, "%s vertex %d: a negative weight", where, v)
					}
					if w == 0 {
						continue
					}
					j := int(p.Joints[v][k])
					if j >= len(skin.Joints) {
						return nil, nil, issue(RuleGLBFormat, file, "%s vertex %d: joint %d of %d", where, v, j, len(skin.Joints))
					}
					name := names[j]
					if sk != nil && !checked[j] {
						bi := sk.index(name)
						if bi < 0 {
							return nil, nil, issue(RulePartsBones, file, "%s: the bone %q isn't the shaper's (vertex groups must be named as the armature's bones; skinc export writes it)", where, name)
						}
						// the joint's head where the shaper's bone is in its bind pose
						a, b := worlds[skin.Joints[j]], sk.Bind[bi]
						if d := math.Hypot(math.Hypot(a[12]-b[12], a[13]-b[13]), a[14]-b[14]); d > 2e-3 {
							return nil, nil, issue(RulePartsBind, file, "the joint %q's rest position is %.3f off the shaper's bind pose: keep the armature as skinc export wrote it (not moved, rotated, scaled or re-posed in its rest pose)", name, d)
						}
						checked[j] = true
					}
					bi, ok := bone[name]
					if !ok {
						bi = len(pf.Bones)
						bone[name] = bi
						pf.Bones = append(pf.Bones, name)
					}
					merged := false
					for q := 0; q < 4; q++ {
						if ww[q] > 0 && jw[q] == bi {
							ww[q] += w
							merged = true
						}
					}
					if !merged {
						for q := 0; q < 4; q++ {
							if ww[q] == 0 {
								jw[q], ww[q] = bi, w
								break
							}
						}
					}
					sum += w
					for e := range m {
						m[e] += w * jm[j][e]
					}
				}
				if sum == 0 {
					return nil, nil, issue(RulePartsWeights, file, "%s vertex %d is weighted to no bone", where, v)
				}
				if math.Abs(sum-1) > 0.01 {
					return nil, nil, issue(RulePartsWeights, file, "%s vertex %d: the weights sum to %.4f (normalise them to 1)", where, v, sum)
				}
				p3 := [3]float64{float64(p.Positions[v][0]), float64(p.Positions[v][1]), float64(p.Positions[v][2])}
				if !finite3(p3) {
					return nil, nil, issue(RulePartsCoords, file, "%s vertex %d: a coordinate isn't a number", where, v)
				}
				if !rest {
					for e := range m {
						m[e] /= sum
					}
					p3 = apply(m, p3, 1)
					blend[v] = m
				}
				pos[v] = gamePoint(p3)
				if p.Normals != nil {
					n3 := [3]float64{float64(p.Normals[v][0]), float64(p.Normals[v][1]), float64(p.Normals[v][2])}
					if !rest {
						n3 = apply(m, n3, 0)
					}
					nrm[v] = gamePoint(n3)
				}
				joints = append(joints, jw)
				weights = append(weights, ww)
			}
			tris := make([][3]int, len(p.Indices)/3)
			for t := range tris {
				tris[t] = [3]int{int(p.Indices[3*t]), int(p.Indices[3*t+1]), int(p.Indices[3*t+2])}
			}
			if p.Normals == nil {
				nrm = smoothNormals(pos, tris)
			}
			uv := make([][2]float64, nv)
			for v := range uv {
				uv[v] = [2]float64{float64(p.UVs[v][0]), float64(p.UVs[v][1])}
			}
			var tan [][3]float64
			var sign []float64
			if p.Tangents != nil {
				tan, sign = make([][3]float64, nv), make([]float64, nv)
				for v := range tan {
					t3 := [3]float64{float64(p.Tangents[v][0]), float64(p.Tangents[v][1]), float64(p.Tangents[v][2])}
					if !rest {
						t3 = apply(blend[v], t3, 0)
					}
					tan[v] = gamePoint(t3)
					if !rest {
						tan[v] = tangentAt(tan[v], norm3(nrm[v]))
					}
					sign[v] = 1
					if p.Tangents[v][3] < 0 {
						sign[v] = -1
					}
				}
			} else {
				tan, sign = tangents(pos, nrm, uv, tris)
			}
			for v := 0; v < nv; v++ {
				x := make([]float64, 20)
				copy(x[0:3], pos[v][:])
				copy(x[3:6], nrm[v][:])
				copy(x[6:9], tan[v][:])
				x[9] = sign[v]
				x[10], x[11] = uv[v][0], uv[v][1]
				for k := 0; k < 4; k++ {
					x[12+k] = float64(joints[v][k])
					x[16+k] = weights[v][k]
				}
				pf.Vertices[v] = x
			}
			pf.Triangles = tris
			out = append(out, glbPiece{part: pf, material: p.Material})
		}
	}
	if meshes == 0 {
		return nil, nil, issue(RulePartsBones, file, "no mesh in the file")
	}
	return out, f, nil
}

func finite3(p [3]float64) bool {
	for _, x := range p {
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return false
		}
	}
	return true
}

func sub3(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func dot3(a, b [3]float64) float64    { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func cross3(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func norm3(a [3]float64) [3]float64 { u := unit(a[0], a[1], a[2]); return u }

// tangentAt is t made perpendicular to n and of unit length.
func tangentAt(t, n [3]float64) [3]float64 {
	d := dot3(t, n)
	return norm3([3]float64{t[0] - n[0]*d, t[1] - n[1]*d, t[2] - n[2]*d})
}

// smoothNormals are area-weighted vertex normals (counter-clockwise triangles face out).
func smoothNormals(pos [][3]float64, tris [][3]int) [][3]float64 {
	acc := make([][3]float64, len(pos))
	for _, t := range tris {
		c := cross3(sub3(pos[t[1]], pos[t[0]]), sub3(pos[t[2]], pos[t[0]]))
		for _, v := range t {
			for k := 0; k < 3; k++ {
				acc[v][k] += c[k]
			}
		}
	}
	for i := range acc {
		acc[i] = norm3(acc[i])
	}
	return acc
}

// tangents are per-vertex tangents along the UVs' u and their sign (the bitangent's side), as the private pieces'
// script computed them (Lengyel's method; D3D UVs).
func tangents(pos, nrm [][3]float64, uv [][2]float64, tris [][3]int) ([][3]float64, []float64) {
	tan := make([][3]float64, len(pos))
	bit := make([][3]float64, len(pos))
	for _, t := range tris {
		a, b, c := t[0], t[1], t[2]
		e1, e2 := sub3(pos[b], pos[a]), sub3(pos[c], pos[a])
		d1 := [2]float64{uv[b][0] - uv[a][0], uv[b][1] - uv[a][1]}
		d2 := [2]float64{uv[c][0] - uv[a][0], uv[c][1] - uv[a][1]}
		r := d1[0]*d2[1] - d2[0]*d1[1]
		if math.Abs(r) < 1e-12 {
			continue
		}
		for k := 0; k < 3; k++ {
			tk := (e1[k]*d2[1] - e2[k]*d1[1]) / r
			bk := (e2[k]*d1[0] - e1[k]*d2[0]) / r
			for _, v := range t {
				tan[v][k] += tk
				bit[v][k] += bk
			}
		}
	}
	sign := make([]float64, len(pos))
	for i := range tan {
		n := nrm[i]
		t := sub3(tan[i], [3]float64{n[0] * dot3(tan[i], n), n[1] * dot3(tan[i], n), n[2] * dot3(tan[i], n)})
		if math.Sqrt(dot3(t, t)) < 1e-9 {
			t = cross3(n, [3]float64{0, 0, 1})
			if math.Sqrt(dot3(t, t)) < 1e-9 {
				t = [3]float64{1, 0, 0}
			}
		}
		tan[i] = norm3(t)
		sign[i] = 1
		if dot3(cross3(n, tan[i]), bit[i]) < 0 {
			sign[i] = -1
		}
	}
	return tan, sign
}

// checkPieces is the rules on a parts folder's pieces that need no game: the limits, the coordinates, degenerate
// triangles, the UV range of the mesh form (SHORT2N: -1..1) and the side warning (which needs the bone names only).
func checkPieces(files []partFile, file func(i int) string) ([]*PartsIssue, error) {
	var warn []*PartsIssue
	if len(files) > MaxPieces {
		return nil, issue(RulePartsLimits, "", "%d pieces (piece files and .glb primitives): at most %d", len(files), MaxPieces)
	}
	nv, nt := 0, 0
	for i, pf := range files {
		nv += len(pf.Vertices)
		nt += len(pf.Triangles)
		if nv > MaxPartVertices || nt > MaxPartTriangles {
			return nil, issue(RulePartsLimits, file(i), "the pieces have %d vertices and %d triangles so far: at most %d and %d together", nv, nt, MaxPartVertices, MaxPartTriangles)
		}
		for v, x := range pf.Vertices {
			for k := 0; k < 3; k++ {
				if math.IsNaN(x[k]) || math.Abs(x[k]) > MaxCoord {
					return nil, issue(RulePartsCoords, file(i), "%s vertex %d: coordinate %v (at most %v from the model's origin)", pf.Name, v, x[k], MaxCoord)
				}
			}
			for k := 10; k < 12; k++ {
				if x[k] < -1 || x[k] > 1 {
					return nil, issue(RulePartsUV, file(i), "%s vertex %d: UV %.3f, %.3f outside -1..1 (the mesh form holds no more)", pf.Name, v, x[10], x[11])
				}
			}
		}
		for t, tr := range pf.Triangles {
			if tr[0] == tr[1] || tr[1] == tr[2] || tr[0] == tr[2] {
				return nil, issue(RulePartsDegenerate, file(i), "%s triangle %d uses a vertex twice", pf.Name, t)
			}
			ok := true
			for _, x := range tr {
				ok = ok && x >= 0 && x < len(pf.Vertices)
			}
			if !ok {
				continue // checkPart refuses it
			}
			var p [3][3]float64
			for k, x := range tr {
				copy(p[k][:], pf.Vertices[x][:3])
			}
			c := cross3(sub3(p[1], p[0]), sub3(p[2], p[0]))
			if dot3(c, c) < 1e-20 {
				return nil, issue(RulePartsDegenerate, file(i), "%s triangle %d has no area (merge or dissolve it)", pf.Name, t)
			}
		}
		if w := sidesWarning(pf, file(i)); w != nil {
			warn = append(warn, w)
		}
	}
	return warn, nil
}

// boneSide is a bone name's side: 'L' or 'R' when one of its _-separated parts is L or R (the shipped skeletons'
// naming: hair_1_L_1), 0 otherwise.
func boneSide(name string) byte {
	for _, p := range strings.Split(name, "_") {
		switch p {
		case "L", "l", "Left", "left":
			return 'L'
		case "R", "r", "Right", "right":
			return 'R'
		}
	}
	return 0
}

// sidesWarning is SKINB's lesson as a warning: a piece on a limb takes only its own side's weights. Per connected
// part of a piece (vertices joined by triangles) whose left-bone weights are at least four times its right-bone
// weights (or the other way round), a vertex with a weight of at least 0.05 on the other side is counted. Parts in
// the middle (a skirt, hair) weigh both sides alike and aren't reported.
func sidesWarning(pf partFile, file string) *PartsIssue {
	nv := len(pf.Vertices)
	parent := make([]int, nv)
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	for _, t := range pf.Triangles {
		ok := true
		for _, x := range t {
			ok = ok && x >= 0 && x < nv
		}
		if !ok {
			continue
		}
		for _, x := range t[1:] {
			if a, b := find(t[0]), find(x); a != b {
				parent[a] = b
			}
		}
	}
	side := func(v int) (l, r float64) {
		x := pf.Vertices[v]
		for k := 0; k < 4; k++ {
			j := int(x[12+k])
			if j < 0 || j >= len(pf.Bones) {
				continue
			}
			switch boneSide(pf.Bones[j]) {
			case 'L':
				l += x[16+k]
			case 'R':
				r += x[16+k]
			}
		}
		return l, r
	}
	sumL, sumR := map[int]float64{}, map[int]float64{}
	for v := 0; v < nv; v++ {
		l, r := side(v)
		c := find(v)
		sumL[c] += l
		sumR[c] += r
	}
	n, first := 0, -1
	for v := 0; v < nv; v++ {
		c := find(v)
		l, r := side(v)
		if sumL[c] >= 4*sumR[c] && sumL[c] > 0 && r >= 0.05 || sumR[c] >= 4*sumL[c] && sumR[c] > 0 && l >= 0.05 {
			if first < 0 {
				first = v
			}
			n++
		}
	}
	if n == 0 {
		return nil
	}
	return &PartsIssue{Rule: RulePartsSides, File: file, Warning: true, Msg: fmt.Sprintf(
		"%s: %d vertices (the first %d) of a part on one side are weighted to the other side's bones too; a piece on a limb should take only its own side's weights (it tears when the limbs move apart)", pf.Name, n, first)}
}

// isPow2 says whether n is a power of two from 4 to MaxAtlasSide.
func isPow2(n int) bool { return n >= 4 && n <= MaxAtlasSide && n&(n-1) == 0 }

// atlasTile is one picture of the packed atlas: an embedded image (img >= 0) or a material's flat colour.
type atlasTile struct {
	img        int
	colour     [4]byte
	w, h, x, y int
}

// packAtlas packs the .glb pieces' textures into one diffuse and one specular atlas and moves their UVs into it.
// Each material's base colour image (times its factor) or flat colour gets a tile; the specular atlas holds each
// tile's specular grey (127 times one minus the roughness, alpha 255) [assumed: the game's specular maps' meaning is
// not decoded]. The diffuse alpha (the emission mask) is 0. A piece's UVs must lie in 0..1 (no tiling).
func packAtlas(pieces []glbPiece, files []*glb.File, owner []int) (diffuse, specular *image.NRGBA, err error) {
	type key struct{ file, mat int }
	tiles := map[key]*atlasTile{}
	var order []key
	decoded := map[[2]int]*image.NRGBA{}
	for i, p := range pieces {
		k := key{owner[i], p.material}
		if _, ok := tiles[k]; ok {
			continue
		}
		f := files[owner[i]]
		t := &atlasTile{img: -1, w: 4, h: 4, colour: [4]byte{200, 200, 200, 0}}
		if p.material >= 0 {
			m := f.Materials[p.material]
			for c := 0; c < 3; c++ {
				t.colour[c] = byte(math.Round(255 * m.BaseColor[c]))
			}
			if m.Image >= 0 { // its size from the header; decoded only once the tiles fit (SKINSEC: 16 images of
				// 2048 x 2048 were decoded, 521 MB, before the pack refused them)
				t.img = m.Image
				t.w, t.h = f.Images[m.Image].W, f.Images[m.Image].H
			}
		}
		tiles[k] = t
		order = append(order, k)
	}
	// shelf packing, tallest first, 4 texels of gutter round every tile
	const g = 4
	sorted := append([]key(nil), order...)
	sort.SliceStable(sorted, func(a, b int) bool { return tiles[sorted[a]].h > tiles[sorted[b]].h })
	side := 0
	for s := 4; s <= MaxAtlasSide; s *= 2 {
		x, y, row, ok := 0, 0, 0, true
		for _, k := range sorted {
			t := tiles[k]
			w, h := t.w+2*g, t.h+2*g
			if x+w > s {
				x, y, row = 0, y+row, 0
			}
			if w > s || y+h > s {
				ok = false
				break
			}
			t.x, t.y = x+g, y+g
			x += w
			row = max(row, h)
		}
		if ok {
			side = s
			break
		}
	}
	if side == 0 {
		return nil, nil, issue(RulePartsAtlas, "", "the pieces' textures don't fit one %d x %d atlas", MaxAtlasSide, MaxAtlasSide)
	}
	diffuse = image.NewNRGBA(image.Rect(0, 0, side, side))
	specular = image.NewNRGBA(image.Rect(0, 0, side, side))
	for _, k := range order {
		t := tiles[k]
		spec := byte(127)
		if k.mat >= 0 {
			spec = byte(math.Round(127 * (1 - files[k.file].Materials[k.mat].Roughness)))
		}
		src := decoded[[2]int{k.file, t.img}]
		if src == nil && t.img >= 0 {
			im, err := png.Decode(bytes.NewReader(files[k.file].Images[t.img].PNG))
			if err != nil {
				return nil, nil, issue(RuleGLBFormat, "", "image %d: %v", t.img, err)
			}
			src = toNRGBA(im)
			decoded[[2]int{k.file, t.img}] = src
		}
		for y := -g; y < t.h+g; y++ {
			for x := -g; x < t.w+g; x++ {
				sx, sy := min(max(x, 0), t.w-1), min(max(y, 0), t.h-1) // the gutter repeats the edge
				px := t.colour
				if src != nil {
					o := src.PixOffset(sx, sy)
					for c := 0; c < 3; c++ {
						px[c] = byte(math.Round(float64(src.Pix[o+c]) * float64(t.colour[c]) / 255))
					}
				}
				px[3] = 0
				o := diffuse.PixOffset(t.x+x, t.y+y)
				copy(diffuse.Pix[o:o+4], px[:])
				copy(specular.Pix[o:o+4], []byte{spec, spec, spec, 255})
			}
		}
	}
	for i := range pieces {
		t := tiles[key{owner[i], pieces[i].material}]
		for v, x := range pieces[i].part.Vertices {
			for k := 10; k < 12; k++ {
				if x[k] < -1e-3 || x[k] > 1+1e-3 {
					return nil, nil, issue(RulePartsUV, pieces[i].part.Name, "vertex %d: UV %.3f, %.3f outside 0..1: a texture packed into the atlas can't tile", v, x[10], x[11])
				}
			}
			u, w := min(max(x[10], 0), 1), min(max(x[11], 0), 1)
			x[10] = (float64(t.x) + u*float64(t.w)) / float64(side)
			x[11] = (float64(t.y) + w*float64(t.h)) / float64(side)
		}
	}
	return diffuse, specular, nil
}

func toNRGBA(im image.Image) *image.NRGBA {
	b := im.Bounds()
	out := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Set(x, y, im.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out
}

// partsSet is a parts folder read for a build or a check: the manifest (made up for a folder of .glb files without
// one), the pieces in order and the atlas: the manifest's PNGs, or packed from the .glb files' own textures.
type partsSet struct {
	man      *partsManifest
	files    []partFile
	file     []string     // each piece's file in the folder
	diffuse  *image.NRGBA // the packed atlas (nil: man.Diffuse and man.Specular are files)
	specular *image.NRGBA
	images   [][]byte // every picture the folder brings (the atlas PNGs, the .glb images), for parts.base
	warnings []*PartsIssue
}

// readParts reads a parts folder: parts.json and its pieces (.json piece files and .glb files), or without parts.json
// every .glb in it. sk is the model's skeleton (nil: the checks that need no game).
// runningTotals is checkPieces' count bounds over the pieces read so far (parts.limits).
func runningTotals(files []partFile) error {
	v, t := 0, 0
	for _, f := range files {
		v, t = v+len(f.Vertices), t+len(f.Triangles)
	}
	if len(files) > MaxPieces || v > MaxPartVertices || t > MaxPartTriangles {
		return fmt.Errorf("the pieces before it hold %d pieces, %d vertices and %d triangles; at most %d, %d and %d",
			len(files), v, t, MaxPieces, MaxPartVertices, MaxPartTriangles)
	}
	return nil
}

func readParts(fsys fs.FS, dir string, sk *Skeleton) (*partsSet, error) {
	ps := &partsSet{}
	b, err := fs.ReadFile(fsys, path.Join(dir, "parts.json"))
	switch {
	case err == nil:
		man, err := decodeManifest(b, dir)
		if err != nil {
			return nil, err
		}
		ps.man = man
	case errors.Is(err, fs.ErrNotExist):
		ents, err := fs.ReadDir(fsys, dir)
		if err != nil {
			return nil, fmt.Errorf("skins: parts: %w", err)
		}
		ps.man = &partsManifest{Mesh: CustomPartsMesh, Base: -1}
		for _, e := range ents {
			if strings.HasSuffix(strings.ToLower(e.Name()), ".glb") {
				ps.man.Parts = append(ps.man.Parts, e.Name())
			} else if !e.IsDir() {
				return nil, issue(RulePartsManifest, e.Name(), "parts/ without parts.json holds only .glb files (their own textures make the atlas)")
			}
		}
		if len(ps.man.Parts) == 0 {
			return nil, fmt.Errorf("skins: parts %s: no parts.json and no .glb", dir)
		}
	default:
		return nil, fmt.Errorf("skins: parts: %w", err)
	}
	man := ps.man
	atlas := man.Diffuse != "" || man.Specular != ""
	if atlas && (man.Diffuse == "" || man.Specular == "") {
		return nil, fmt.Errorf("skins: parts %s/parts.json: diffuse and specular are given together", dir)
	}
	var pieces []glbPiece
	var files []*glb.File
	var owner []int
	for _, name := range man.Parts {
		// SKINSEC: the pieces' totals as they are read, so a folder of many big pieces stops at the first bound passed
		// instead of holding every piece until checkPieces
		if err := runningTotals(ps.files); err != nil {
			return nil, issue(RulePartsLimits, name, "%v", err)
		}
		if path.Base(name) != name {
			return nil, fmt.Errorf("skins: parts %s/parts.json: %s isn't a file of the folder", dir, name)
		}
		raw, err := fs.ReadFile(fsys, path.Join(dir, name))
		if err != nil {
			return nil, fmt.Errorf("skins: parts: %w", err)
		}
		if strings.HasSuffix(strings.ToLower(name), ".glb") {
			got, f, err := importGLB(raw, name, sk)
			if err != nil {
				return nil, err
			}
			if atlas && len(f.Images) > 0 {
				return nil, issue(RulePartsAtlas, name, "the file has its own textures but parts.json names an atlas: use one or the other")
			}
			for _, im := range f.Images {
				ps.images = append(ps.images, im.PNG)
			}
			for _, p := range got { // the pieces share their vertex slices: packAtlas moves the UVs of both
				pieces = append(pieces, p)
				owner = append(owner, len(files))
				ps.files = append(ps.files, p.part)
				ps.file = append(ps.file, name)
			}
			files = append(files, f)
			continue
		}
		if !atlas {
			return nil, issue(RulePartsAtlas, name, "a piece file (.json) needs parts.json's atlas (diffuse and specular)")
		}
		pf, err := decodePart(raw, dir, name)
		if err != nil {
			return nil, err
		}
		ps.files = append(ps.files, *pf)
		ps.file = append(ps.file, name)
	}
	if !atlas {
		if ps.diffuse, ps.specular, err = packAtlas(pieces, files, owner); err != nil {
			return nil, err
		}
	} else {
		for _, f := range []string{man.Diffuse, man.Specular} {
			raw, err := fs.ReadFile(fsys, path.Join(dir, f))
			if err != nil {
				return nil, fmt.Errorf("skins: parts: the atlas %s: %w", f, err)
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(raw))
			if err != nil {
				return nil, fmt.Errorf("skins: parts %s/%s: %w", dir, f, err)
			}
			if !isPow2(cfg.Width) || !isPow2(cfg.Height) {
				return nil, issue(RulePartsAtlas, f, "%d x %d: an atlas side is a power of two from 4 to %d", cfg.Width, cfg.Height, MaxAtlasSide)
			}
			ps.images = append(ps.images, raw)
		}
	}
	warn, err := checkPieces(ps.files, func(i int) string { return ps.file[i] })
	if err != nil {
		return nil, err
	}
	for i := range ps.files {
		if err := checkPart(&ps.files[i]); err != nil {
			return nil, issue(RulePartsManifest, ps.file[i], "%s: %v", ps.files[i].Name, err)
		}
	}
	ps.warnings = warn
	return ps, nil
}

// RulePartsManifest is skinc's parts.manifest (a manifest or piece file refused).
const RulePartsManifest = "parts.manifest"

// The body's mesh forms the pieces can be written in: the shipped heroes' 32-byte vertex (partsDecl) and Flin's
// and Kensu's 36-byte one, the same with the UV as FLOAT2 (partsDeclF2).
var partsDeclF2 = []byte{
	0, 0, 0, 0, 2, 0, 0, 0, 0, 0, 12, 0, 8, 0, 1, 0, 0, 0, 16, 0, 8, 0, 2, 0, 0, 0, 20, 0, 1, 0, 4, 0,
	0, 0, 28, 0, 8, 0, 6, 0, 0, 0, 32, 0, 5, 0, 7, 0, 255, 0, 0, 0, 0, 0, 0, 0}

// declStride is the vertex size of the forms parts.go writes (0: another form).
func declStride(d []byte) int {
	switch {
	case bytes.Equal(d, partsDecl):
		return 32
	case bytes.Equal(d, partsDeclF2):
		return 36
	}
	return 0
}

// palettes are a mesh's submeshes' bone palettes: for each part's submesh drawing mesh, its palette (nil: none, the
// joints are skeleton indices). The submesh's material holds the palette's size in its high half; the palette is 64
// bytes of skeleton indices (16 u32, little-endian), 0xFF after the last.
type palSub struct {
	start, count int
	pal          []int // nil: no palette
}

func palettesOf(model *bmdl.Node, mesh int) ([]palSub, error) {
	parts, _ := model.F["parts"].([]*bmdl.Node)
	var out []palSub
	for _, p := range parts {
		if int(bmdl.U32(p.F["mesh"])) != mesh {
			continue
		}
		subs, _ := p.F["submeshes"].([]*bmdl.Node)
		for _, s := range subs {
			ps := palSub{start: int(bmdl.U32(s.F["index_start"])), count: int(bmdl.U32(s.F["index_count"]))}
			n := int(bmdl.U32(s.F["material"]) >> 16)
			if n > 0 {
				words, _ := s.F["palette"].([]uint32)
				if n > 64 || len(words) != 16 {
					return nil, fmt.Errorf("skins: a palette of %d bones", n)
				}
				for k := 0; k < n; k++ {
					ps.pal = append(ps.pal, int(words[k/4]>>(8*(k%4))&0xFF))
				}
			}
			out = append(out, ps)
		}
	}
	return out, nil
}

// usesPalette says whether any of a mesh's submeshes draws through a bone palette.
func usesPalette(subs []palSub) bool {
	for _, s := range subs {
		if s.pal != nil {
			return true
		}
	}
	return false
}

// skeletonMesh is a decoded mesh with its joints as skeleton indices (through its submeshes' palettes). A vertex
// that two palettes would read differently is refused.
func skeletonMesh(me bmdl.Mesh, subs []palSub) (bmdl.Mesh, error) {
	if !usesPalette(subs) {
		return me, nil
	}
	out := me
	out.Joints = make([][4]uint8, len(me.Joints))
	done := make([]int, len(me.Joints)) // the submesh +1 that mapped a vertex
	for si, s := range subs {
		for q := s.start; q < s.start+s.count && q < len(me.Indices); q++ {
			v := int(me.Indices[q])
			var j [4]uint8
			for k := 0; k < 4; k++ {
				x := int(me.Joints[v][k])
				if s.pal != nil {
					if x >= len(s.pal) {
						if me.Weights[v][k] > 0 {
							return out, fmt.Errorf("skins: a vertex's joint %d past its palette of %d", x, len(s.pal))
						}
						x = s.pal[0]
					} else {
						x = s.pal[x]
					}
				}
				j[k] = uint8(x)
			}
			if done[v] != 0 && out.Joints[v] != j {
				return out, fmt.Errorf("skins: a vertex is in two submeshes with other palettes")
			}
			out.Joints[v], done[v] = j, si+1
		}
	}
	return out, nil
}

// The body forms the pieces are written in (PartsForm): the vertex size and whether the body draws through bone
// palettes. Every shipped hero body is one of these three (build 854: 25 hero32, 9 hero32pal, Kensu hero36pal).
const (
	FormHero32    = "hero32"    // the 32-byte vertex, joints are skeleton indices (at most 64 bones)
	FormHero32Pal = "hero32pal" // the 32-byte vertex drawn through bone palettes (skeletons over 64 bones)
	FormHero36Pal = "hero36pal" // the 36-byte vertex (FLOAT2 UV) through palettes (Kensu)
)

// PartsForm is the form a shaper's body takes pieces in, or why it can't (the body mesh's vertex form is neither
// form parts.go writes, the body material lacks a diffuse, specular or normal map, or a palette mesh's vertices are
// read by two palettes).
func PartsForm(raw []byte, modelPath string) (string, error) {
	hero, err := openHero(raw)
	if err != nil {
		return "", err
	}
	mb, err := hero.read(modelPath)
	if err != nil {
		return "", err
	}
	tree, err := bmdl.Parse(mb)
	if err != nil {
		return "", err
	}
	dm, err := bmdl.Decode(mb)
	if err != nil {
		return "", err
	}
	body, err := bodyOf(hero, tree, dm)
	if err != nil {
		return "", err
	}
	return partsForm(tree, dm, body)
}

func partsForm(tree *bmdl.Tree, dm *bmdl.Model, body Body) (string, error) {
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	meshes, _ := model.F["meshes"].([]*bmdl.Node)
	if body.Mesh >= len(meshes) {
		return "", fmt.Errorf("no body mesh")
	}
	d, _ := meshes[body.Mesh].F["decl"].([]byte)
	stride := declStride(d)
	if stride == 0 {
		return "", fmt.Errorf("the body mesh's vertex form (%d bytes) is none of the two the pieces are written in", bmdl.DeclStride(d))
	}
	if body.Diffuse == "" || body.Specular == "" || body.Normal == "" {
		return "", fmt.Errorf("the body material lacks a diffuse, specular or normal map")
	}
	if len(dm.BoneNames) > 255 {
		return "", fmt.Errorf("%d bones: a joint is a byte", len(dm.BoneNames))
	}
	subs, err := palettesOf(model, body.Mesh)
	if err != nil {
		return "", err
	}
	pal := usesPalette(subs)
	if !pal && len(dm.BoneNames) > 64 {
		return "", fmt.Errorf("%d bones without a palette (the shader takes 64)", len(dm.BoneNames))
	}
	if _, err := skeletonMesh(dm.Meshes[body.Mesh], subs); err != nil {
		return "", err
	}
	switch {
	case stride == 32 && !pal:
		return FormHero32, nil
	case stride == 32:
		return FormHero32Pal, nil
	case pal:
		return FormHero36Pal, nil
	}
	return "", fmt.Errorf("the 36-byte vertex without palettes (no shipped body has it)")
}
