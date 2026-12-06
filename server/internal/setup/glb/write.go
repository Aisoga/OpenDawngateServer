package glb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
)

// Model is what Write writes: one skin over a joint tree, skinned meshes and their embedded PNG images.
type Model struct {
	Generator string
	Joints    []Joint // the skin's joints in order; a parent before its children
	Meshes    []OutMesh
	Images    [][]byte // PNG files
}

// Joint is one joint node: its name, parent (an index into Joints, -1 a root), local matrix and inverse bind matrix
// (column-major).
type Joint struct {
	Name        string
	Parent      int
	Local       [16]float64
	InverseBind [16]float64
}

// OutMesh is one mesh (a node skinned by the model's skin) and its primitives.
type OutMesh struct {
	Name  string
	Prims []OutPrim
}

// OutPrim is one primitive. Normals, Tangents and UVs may be nil; Joints index Model.Joints. Image is the base
// colour image (-1 none); Material its material's name.
type OutPrim struct {
	Positions [][3]float32
	Normals   [][3]float32
	Tangents  [][4]float32
	UVs       [][2]float32
	Joints    [][4]uint8
	Weights   [][4]float32
	Indices   []uint32
	Image     int
	Material  string
}

// Write encodes a model as a .glb. Its output is deterministic.
func Write(m *Model) ([]byte, error) {
	if len(m.Joints) == 0 {
		return nil, fmt.Errorf("glb: no joint")
	}
	type obj = map[string]any
	var bin bytes.Buffer
	var views, accs []obj
	le := binary.LittleEndian
	view := func(data []byte, target int) int {
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		v := obj{"buffer": 0, "byteOffset": bin.Len(), "byteLength": len(data)}
		if target != 0 {
			v["target"] = target
		}
		bin.Write(data)
		views = append(views, v)
		return len(views) - 1
	}
	floatAcc := func(vals []float32, n, count int, typ string, minmax bool) int {
		b := make([]byte, 4*len(vals))
		for i, x := range vals {
			le.PutUint32(b[4*i:], math.Float32bits(x))
		}
		target := 34962
		if typ == "MAT4" {
			target = 0
		}
		a := obj{"bufferView": view(b, target), "componentType": cFloat, "count": count, "type": typ}
		if minmax {
			lo, hi := make([]float32, n), make([]float32, n)
			for k := 0; k < n; k++ {
				lo[k], hi[k] = vals[k], vals[k]
			}
			for i := 0; i < count; i++ {
				for k := 0; k < n; k++ {
					lo[k], hi[k] = min(lo[k], vals[i*n+k]), max(hi[k], vals[i*n+k])
				}
			}
			a["min"], a["max"] = lo, hi
		}
		accs = append(accs, a)
		return len(accs) - 1
	}
	var nodes, meshes, mats, texs, imgs []obj
	jointIdx := make([]int, len(m.Joints))
	children := make([][]int, len(m.Joints))
	var roots []int
	for i, j := range m.Joints {
		if j.Parent >= i || j.Parent < -1 {
			return nil, fmt.Errorf("glb: joint %d's parent %d isn't before it", i, j.Parent)
		}
		jointIdx[i] = i
		if j.Parent >= 0 {
			children[j.Parent] = append(children[j.Parent], i)
		} else {
			roots = append(roots, i)
		}
	}
	for i, j := range m.Joints {
		n := obj{"name": j.Name}
		if j.Local != Identity {
			n["matrix"] = j.Local[:]
		}
		if len(children[i]) > 0 {
			n["children"] = children[i]
		}
		nodes = append(nodes, n)
	}
	ibm := make([]float32, 0, 16*len(m.Joints))
	for _, j := range m.Joints {
		for _, x := range j.InverseBind {
			ibm = append(ibm, float32(x))
		}
	}
	skin := obj{"joints": jointIdx, "inverseBindMatrices": floatAcc(ibm, 16, len(m.Joints), "MAT4", false),
		"skeleton": roots[0]}
	for i, png := range m.Images {
		imgs = append(imgs, obj{"bufferView": view(png, 0), "mimeType": "image/png", "name": fmt.Sprintf("image%d", i)})
		texs = append(texs, obj{"source": i})
	}
	matIdx := map[string]int{}
	for _, me := range m.Meshes {
		var prims []obj
		for _, p := range me.Prims {
			n := len(p.Positions)
			flat := func(k int, get func(i int) []float32) []float32 {
				out := make([]float32, 0, k*n)
				for i := 0; i < n; i++ {
					out = append(out, get(i)...)
				}
				return out
			}
			attrs := obj{"POSITION": floatAcc(flat(3, func(i int) []float32 { return p.Positions[i][:] }), 3, n, "VEC3", true)}
			if p.Normals != nil {
				attrs["NORMAL"] = floatAcc(flat(3, func(i int) []float32 { return p.Normals[i][:] }), 3, n, "VEC3", false)
			}
			if p.Tangents != nil {
				attrs["TANGENT"] = floatAcc(flat(4, func(i int) []float32 { return p.Tangents[i][:] }), 4, n, "VEC4", false)
			}
			if p.UVs != nil {
				attrs["TEXCOORD_0"] = floatAcc(flat(2, func(i int) []float32 { return p.UVs[i][:] }), 2, n, "VEC2", false)
			}
			jb := make([]byte, 4*n)
			for i := 0; i < n; i++ {
				copy(jb[4*i:], p.Joints[i][:])
			}
			accs = append(accs, obj{"bufferView": view(jb, 34962), "componentType": cUByte, "count": n, "type": "VEC4"})
			attrs["JOINTS_0"] = len(accs) - 1
			attrs["WEIGHTS_0"] = floatAcc(flat(4, func(i int) []float32 { return p.Weights[i][:] }), 4, n, "VEC4", false)
			ib := make([]byte, 4*len(p.Indices))
			for i, x := range p.Indices {
				le.PutUint32(ib[4*i:], x)
			}
			accs = append(accs, obj{"bufferView": view(ib, 34963), "componentType": cUInt, "count": len(p.Indices), "type": "SCALAR"})
			prim := obj{"attributes": attrs, "indices": len(accs) - 1, "mode": 4}
			key := fmt.Sprintf("%s/%d", p.Material, p.Image)
			mi, ok := matIdx[key]
			if !ok {
				mat := obj{"name": p.Material, "pbrMetallicRoughness": obj{"metallicFactor": 0, "roughnessFactor": 1}}
				if p.Image >= 0 {
					mat["pbrMetallicRoughness"].(obj)["baseColorTexture"] = obj{"index": p.Image}
				}
				mats = append(mats, mat)
				mi = len(mats) - 1
				matIdx[key] = mi
			}
			prim["material"] = mi
			prims = append(prims, prim)
		}
		nodes = append(nodes, obj{"name": me.Name, "mesh": len(meshes), "skin": 0})
		meshes = append(meshes, obj{"name": me.Name, "primitives": prims})
	}
	sceneNodes := append([]int(nil), roots...)
	for i := range m.Meshes {
		sceneNodes = append(sceneNodes, len(m.Joints)+i)
	}
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	doc := obj{
		"asset":       obj{"version": "2.0", "generator": m.Generator},
		"scene":       0,
		"scenes":      []obj{{"nodes": sceneNodes}},
		"nodes":       nodes,
		"skins":       []obj{skin},
		"accessors":   accs,
		"bufferViews": views,
		"buffers":     []obj{{"byteLength": bin.Len()}},
	}
	if len(meshes) > 0 {
		doc["meshes"] = meshes
	}
	if len(mats) > 0 {
		doc["materials"] = mats
	}
	if len(imgs) > 0 {
		doc["images"], doc["textures"] = imgs, texs
	}
	js, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	out := make([]byte, 0, 28+len(js)+bin.Len())
	out = le.AppendUint32(out, magic)
	out = le.AppendUint32(out, 2)
	out = le.AppendUint32(out, uint32(28+len(js)+bin.Len()))
	out = le.AppendUint32(out, uint32(len(js)))
	out = le.AppendUint32(out, chunkJSON)
	out = append(out, js...)
	out = le.AppendUint32(out, uint32(bin.Len()))
	out = le.AppendUint32(out, chunkBIN)
	out = append(out, bin.Bytes()...)
	return out, nil
}
