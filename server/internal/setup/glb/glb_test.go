package glb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"testing"
)

func testModel(t testing.TB) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 2))); err != nil {
		t.Fatal(err)
	}
	m := &Model{Generator: "test", Images: [][]byte{buf.Bytes()},
		Joints: []Joint{{Name: "root", Parent: -1, Local: Identity, InverseBind: Identity},
			{Name: "child", Parent: 0, Local: TRS([]float64{0, 1, 0}, []float64{0, 0, 0, 1}, []float64{1, 1, 1}),
				InverseBind: TRS([]float64{0, -1, 0}, []float64{0, 0, 0, 1}, []float64{1, 1, 1})}},
		Meshes: []OutMesh{{Name: "tri", Prims: []OutPrim{{
			Positions: [][3]float32{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
			Normals:   [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}},
			Tangents:  [][4]float32{{1, 0, 0, 1}, {1, 0, 0, 1}, {1, 0, 0, -1}},
			UVs:       [][2]float32{{0, 0}, {1, 0}, {0, 1}},
			Joints:    [][4]uint8{{0}, {1}, {0, 1}},
			Weights:   [][4]float32{{1}, {1}, {0.5, 0.5}},
			Indices:   []uint32{0, 1, 2}, Image: 0, Material: "m"}}}}}
	b, err := Write(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Write and Read agree: the joints' tree and matrices, the primitive's attributes, the material's image.
func TestRoundTrip(t *testing.T) {
	f, err := Read(testModel(t), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Nodes) != 3 || f.Nodes[1].Parent != 0 || f.Nodes[1].Name != "child" || f.Nodes[2].Mesh != 0 || f.Nodes[2].Skin != 0 {
		t.Fatalf("nodes %+v", f.Nodes)
	}
	if w := f.World(1); w[13] != 1 || Mul(w, f.Skins[0].InverseBind[1]) != Identity {
		t.Errorf("child's world %v", w)
	}
	p := f.Meshes[0].Prims[0]
	if len(p.Positions) != 3 || p.Positions[1] != [3]float32{1, 0, 0} || p.Tangents[2][3] != -1 || p.UVs[2] != [2]float32{0, 1} ||
		p.Joints[2] != [4]uint16{0, 1} || p.Weights[2] != [4]float32{0.5, 0.5} || len(p.Indices) != 3 || p.MoreInfluences {
		t.Errorf("prim %+v", p)
	}
	if f.Materials[p.Material].Image != 0 || f.Images[0].W != 4 || f.Images[0].H != 2 {
		t.Errorf("material %+v image %dx%d", f.Materials[p.Material], f.Images[0].W, f.Images[0].H)
	}
}

// edit rewrites the JSON chunk of a .glb.
func edit(t *testing.T, b []byte, f func(d map[string]any)) []byte {
	t.Helper()
	le := binary.LittleEndian
	jl := int(le.Uint32(b[12:]))
	var d map[string]any
	if err := json.Unmarshal(b[20:20+jl], &d); err != nil {
		t.Fatal(err)
	}
	f(d)
	js, _ := json.Marshal(d)
	return rejoin(js, b[20+jl:])
}

func rejoin(js, rest []byte) []byte {
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	le := binary.LittleEndian
	out := le.AppendUint32(nil, magic)
	out = le.AppendUint32(out, 2)
	out = le.AppendUint32(out, uint32(20+len(js)+len(rest)))
	out = le.AppendUint32(out, uint32(len(js)))
	out = le.AppendUint32(out, chunkJSON)
	out = append(out, js...)
	return append(out, rest...)
}

func at(d map[string]any, keys ...any) map[string]any {
	var v any = d
	for _, k := range keys {
		switch x := k.(type) {
		case string:
			v = v.(map[string]any)[x]
		case int:
			v = v.([]any)[x]
		}
	}
	return v.(map[string]any)
}

// Every malformed or refused file is an Error of its kind (Content for what a well-formed file may hold but the
// compiler doesn't take).
func TestRefused(t *testing.T) {
	good := testModel(t)
	le := binary.LittleEndian
	jl := int(le.Uint32(good[12:]))
	cases := []struct {
		name    string
		b       []byte
		content bool
	}{
		{"not a glb", []byte("glTF but not really, a text file of some length"), false},
		{"cut", good[:len(good)-4], false},
		{"version 1", append(append(append([]byte(nil), good[:4]...), 1, 0, 0, 0), good[8:]...), false},
		{"member twice", rejoin(append([]byte(`{"asset":{"version":"2.0"},"asset":{"version":"2.0"}`), '}'), good[20+jl:]), false},
		{"unknown member", edit(t, good, func(d map[string]any) { d["foo"] = 1 }), false},
		{"deep JSON", rejoin([]byte(`{"asset":{"version":"2.0"},"extras":`+string(bytes.Repeat([]byte("["), 40))+string(bytes.Repeat([]byte("]"), 40))+`}`), good[20+jl:]), false},
		{"accessor past its view", edit(t, good, func(d map[string]any) { at(d, "accessors", 1)["count"] = 99 }), false},
		{"huge count", edit(t, good, func(d map[string]any) { at(d, "accessors", 1)["count"] = 1 << 40 }), false},
		{"view past the buffer", edit(t, good, func(d map[string]any) { at(d, "bufferViews", 1)["byteLength"] = 1 << 30 }), false},
		{"index past the vertices", edit(t, good, func(d map[string]any) { at(d, "meshes", 0, "primitives", 0)["indices"] = 3 }), false},
		{"node cycle", edit(t, good, func(d map[string]any) { at(d, "nodes", 1)["children"] = []int{0} }), false},
		{"two parents", edit(t, good, func(d map[string]any) { at(d, "nodes", 2)["children"] = []int{1} }), false},
		{"a buffer URI", edit(t, good, func(d map[string]any) { at(d, "buffers", 0)["uri"] = "x.bin" }), true},
		{"sparse", edit(t, good, func(d map[string]any) { at(d, "accessors", 1)["sparse"] = map[string]any{"count": 1} }), true},
		{"camera", edit(t, good, func(d map[string]any) { d["cameras"] = []any{map[string]any{"type": "orthographic"}} }), true},
		{"animation", edit(t, good, func(d map[string]any) { d["animations"] = []any{map[string]any{}} }), true},
		{"morph target", edit(t, good, func(d map[string]any) {
			at(d, "meshes", 0, "primitives", 0)["targets"] = []any{map[string]any{"POSITION": 1}}
		}), true},
		{"lines", edit(t, good, func(d map[string]any) { at(d, "meshes", 0, "primitives", 0)["mode"] = 1 }), true},
		{"required extension", edit(t, good, func(d map[string]any) { d["extensionsRequired"] = []string{"KHR_draco_mesh_compression"} }), true},
		{"unknown extension", edit(t, good, func(d map[string]any) { d["extensionsUsed"] = []string{"KHR_lights_punctual"} }), true},
		{"light on a node", edit(t, good, func(d map[string]any) {
			at(d, "nodes", 0)["extensions"] = map[string]any{"KHR_lights_punctual": map[string]any{"light": 0}}
		}), true},
		{"texture transform", edit(t, good, func(d map[string]any) {
			at(d, "materials", 0, "pbrMetallicRoughness", "baseColorTexture")["extensions"] = map[string]any{"KHR_texture_transform": map[string]any{}}
		}), true},
		{"a JPEG", edit(t, good, func(d map[string]any) { at(d, "images", 0)["mimeType"] = "image/jpeg" }), true},
		{"an image URI", edit(t, good, func(d map[string]any) { at(d, "images", 0)["uri"] = "a.png" }), true},
	}
	for _, c := range cases {
		_, err := Read(c.b, Limits{})
		var ge *Error
		if !errors.As(err, &ge) || ge.Content != c.content {
			t.Errorf("%s: %v (content %v)", c.name, err, c.content)
		}
	}
	// a shading-only material extension is taken (and ignored); a second joint set is flagged, not refused here
	ok := edit(t, good, func(d map[string]any) {
		d["extensionsUsed"] = []string{"KHR_materials_specular"}
		at(d, "materials", 0)["extensions"] = map[string]any{"KHR_materials_specular": map[string]any{"specularFactor": 0.5}}
		at(d, "meshes", 0, "primitives", 0, "attributes")["JOINTS_1"] = at(d, "meshes", 0, "primitives", 0, "attributes")["JOINTS_0"]
	})
	f, err := Read(ok, Limits{})
	if err != nil || !f.Meshes[0].Prims[0].MoreInfluences {
		t.Errorf("shading extension and JOINTS_1: %v", err)
	}
	if _, err := Read(good, Limits{File: 100}); err == nil {
		t.Errorf("the file limit")
	}
	// one accessor named by many primitives: the read budget (32 x the element limit) stops the copies
	if _, err := Read(good, Limits{Elements: 4}); err != nil {
		t.Errorf("the model within the budget: %v", err)
	}
	many := edit(t, good, func(d map[string]any) {
		p := at(d, "meshes", 0)["primitives"].([]any)
		at(d, "meshes", 0)["primitives"] = []any{p[0], p[0], p[0]}
	})
	if _, err := Read(many, Limits{Elements: 4}); err == nil {
		t.Errorf("the read budget")
	}
}
