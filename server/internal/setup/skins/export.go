package skins

// SKINGEO's exports: a shaper's default model as a .glb for the maker's own modelling (ExportBody: every mesh,
// skinned to the skeleton in its bind pose, the materials' diffuse maps embedded; from the player's own game files,
// never part of a package: the compiler refuses its geometry and textures in one, parts.base), and a parts
// folder's piece files as a .glb (PiecesGLB: the two private skins' pieces, for a maker to carry on in Blender).

import (
	"fmt"
	"io/fs"
	"path"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/glb"
)

// Generator is the .glb exports' asset.generator.
const Generator = "Dawngate skinc"

// GLBJoints are a skeleton's joints for glb.Write: each bone's local matrix in its bind pose (glTF space) and its
// inverse bind matrix, the game's own (moved to glTF's axes, exact). A mesh skinned to them stands as the shaper
// does in the game's model space.
func GLBJoints(sk *Skeleton, tree *bmdl.Tree) ([]glb.Joint, error) {
	skn, _ := tree.Root.F["skeleton"].(*bmdl.Node)
	bones, _ := skn.F["bones"].([]*bmdl.Node)
	out := make([]glb.Joint, len(sk.Names))
	for i := range sk.Names {
		local := sk.Bind[i]
		if p := sk.Parent[i]; p >= 0 {
			ip, ok := invert(sk.Bind[p])
			if !ok {
				return nil, fmt.Errorf("skins: bone %s's bind pose can't be inverted", sk.Names[p])
			}
			local = glb.Mul(ip, local)
		}
		ib, _ := bones[i].F["inverse_bind"].([]float32)
		var m [16]float64
		for k, x := range ib {
			m[k] = float64(x)
		}
		out[i] = glb.Joint{Name: sk.Names[i], Parent: sk.Parent[i], Local: local,
			InverseBind: glb.Mul(glb.Mul(toGL, m), fromGL)}
	}
	return out, nil
}

// ModelJoints are the joints (GLBJoints) of the model at modelPath in the hero archive raw.
func ModelJoints(raw []byte, modelPath string) ([]glb.Joint, error) {
	_, tree, _, err := readModel(raw, modelPath)
	if err != nil {
		return nil, err
	}
	sk, err := skeletonOf(tree)
	if err != nil {
		return nil, err
	}
	return GLBJoints(sk, tree)
}

func readModel(raw []byte, modelPath string) (*heroArchive, *bmdl.Tree, *bmdl.Model, error) {
	hero, err := openHero(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	mb, err := hero.read(modelPath)
	if err != nil {
		return nil, nil, nil, err
	}
	tree, err := bmdl.Parse(mb)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("skins: %s: %w", modelPath, err)
	}
	dm, err := bmdl.Decode(mb)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("skins: %s: %w", modelPath, err)
	}
	return hero, tree, dm, nil
}

func glVec(p [3]float32) [3]float32 { return [3]float32{p[0], p[2], -p[1]} }

// ExportBody writes the model at modelPath of the hero archive raw as a .glb: every mesh, one primitive per submesh
// with its material's diffuse map embedded as PNG (the top level), skinned to the whole skeleton in its bind pose.
func ExportBody(raw []byte, modelPath string) ([]byte, error) {
	hero, tree, dm, err := readModel(raw, modelPath)
	if err != nil {
		return nil, err
	}
	sk, err := skeletonOf(tree)
	if err != nil {
		return nil, err
	}
	joints, err := GLBJoints(sk, tree)
	if err != nil {
		return nil, err
	}
	m := &glb.Model{Generator: Generator, Joints: joints}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	images := map[string]int{}
	image := func(mat int) (int, error) {
		if mat < 0 || mat >= len(dm.Materials) {
			return -1, nil
		}
		for _, t := range dm.Materials[mat].Textures {
			if t.Slot != "diffuseMap" {
				continue
			}
			if i, ok := images[t.Path]; ok {
				return i, nil
			}
			src, err := hero.read(t.Path)
			if err != nil {
				return -1, nil // a texture outside the hero's archive: the primitive goes without
			}
			w, h, px, err := dds.Decode(src)
			if err != nil {
				return -1, fmt.Errorf("skins: %s: %w", t.Path, err)
			}
			b, err := EncodePNG(w, h, px)
			if err != nil {
				return -1, err
			}
			m.Images = append(m.Images, b)
			images[t.Path] = len(m.Images) - 1
			return len(m.Images) - 1, nil
		}
		return -1, nil
	}
	for mi, me := range dm.Meshes {
		subs, err := palettesOf(model, mi)
		if err != nil {
			return nil, err
		}
		sm, err := skeletonMesh(me, subs)
		if err != nil {
			return nil, err
		}
		out := glb.OutMesh{Name: me.Name}
		for _, pt := range dm.Parts {
			if pt.Mesh != mi {
				continue
			}
			for _, s := range pt.Submeshes {
				remap := map[uint16]uint32{}
				var p glb.OutPrim
				for q := s.Start; q < s.Start+s.Count; q++ {
					v := me.Indices[q]
					k, ok := remap[v]
					if !ok {
						k = uint32(len(p.Positions))
						remap[v] = k
						p.Positions = append(p.Positions, glVec(me.Positions[v]))
						if me.Normals != nil {
							p.Normals = append(p.Normals, glVec(me.Normals[v]))
						}
						if me.UVs != nil {
							p.UVs = append(p.UVs, me.UVs[v])
						}
						var j [4]uint8
						var w [4]float32
						if sm.Joints != nil && sm.Weights != nil {
							j, w = sm.Joints[v], sm.Weights[v]
						}
						if sum := w[0] + w[1] + w[2] + w[3]; sum > 0 { // the shipped bytes sum to 250..255: glTF's sum to 1
							for k := range w {
								w[k] /= sum
							}
						} else {
							w = [4]float32{1}
						}
						p.Joints = append(p.Joints, j)
						p.Weights = append(p.Weights, w)
					}
					p.Indices = append(p.Indices, k)
				}
				mat := s.Material & 0xFFFF
				if p.Image, err = image(mat); err != nil {
					return nil, err
				}
				p.Material = fmt.Sprintf("material%d", mat)
				if mat < len(dm.Materials) {
					for _, t := range dm.Materials[mat].Textures {
						if t.Slot == "diffuseMap" {
							p.Material = path.Base(SlashPath(t.Path))
						}
					}
				}
				out.Prims = append(out.Prims, p)
			}
		}
		if len(out.Prims) > 0 {
			m.Meshes = append(m.Meshes, out)
		}
	}
	return glb.Write(m)
}

// PiecesGLB writes a parts folder's pieces (dir in fsys; piece files or .glb files) as one .glb skinned to the
// shaper's skeleton (raw its hero archive, modelPath the default model), one mesh a piece, without images: the UVs
// point into the folder's atlas (parts.json's diffuse). Re-imported with that parts.json it builds the same pieces
// within the vertex form's precision (TestPrivatePiecesGLBGame).
func PiecesGLB(raw []byte, modelPath string, fsys fs.FS, dir string) ([]byte, error) {
	_, tree, _, err := readModel(raw, modelPath)
	if err != nil {
		return nil, err
	}
	sk, err := skeletonOf(tree)
	if err != nil {
		return nil, err
	}
	joints, err := GLBJoints(sk, tree)
	if err != nil {
		return nil, err
	}
	ps, err := readParts(fsys, dir, sk)
	if err != nil {
		return nil, err
	}
	m := &glb.Model{Generator: Generator, Joints: joints}
	for _, pf := range ps.files {
		local := make([]uint8, len(pf.Bones))
		for i, b := range pf.Bones {
			k := sk.index(b)
			if k < 0 || k > 255 {
				return nil, fmt.Errorf("skins: parts %s: the model has no bone %q", pf.Name, b)
			}
			local[i] = uint8(k)
		}
		var p glb.OutPrim
		p.Image, p.Material = -1, ps.man.Mesh
		for _, v := range pf.Vertices {
			p.Positions = append(p.Positions, [3]float32{float32(v[0]), float32(v[2]), -float32(v[1])})
			p.Normals = append(p.Normals, [3]float32{float32(v[3]), float32(v[5]), -float32(v[4])})
			sign := float32(1)
			if v[9] < 0 {
				sign = -1
			}
			p.Tangents = append(p.Tangents, [4]float32{float32(v[6]), float32(v[8]), -float32(v[7]), sign})
			p.UVs = append(p.UVs, [2]float32{float32(v[10]), float32(v[11])})
			var j [4]uint8
			var w [4]float32
			for k := 0; k < 4; k++ {
				j[k], w[k] = local[int(v[12+k])], float32(v[16+k])
			}
			p.Joints = append(p.Joints, j)
			p.Weights = append(p.Weights, w)
		}
		for _, t := range pf.Triangles {
			p.Indices = append(p.Indices, uint32(t[0]), uint32(t[1]), uint32(t[2]))
		}
		m.Meshes = append(m.Meshes, glb.OutMesh{Name: pf.Name, Prims: []glb.OutPrim{p}})
	}
	return glb.Write(m)
}
