// Package glb reads and writes the small part of glTF 2.0 binary files (.glb) the skin compiler takes (SKINGEO):
// skinned triangle meshes with positions, normals, tangents, one UV set, four joints and weights per vertex, the
// node tree they are skinned to, and PNG images embedded in the file's binary chunk. A .glb is hostile input: the
// reader is an allow-list with strict bounds. Every index is checked, every count is capped before anything is
// allocated, every accessor is checked against its buffer view and the view against the buffer; external URIs,
// sparse accessors, extensions other than a short list of shading-only material extensions (which are ignored),
// cameras, animations, morph targets and primitives other than triangle lists are refused. Matrices are column-major
// as in glTF; the caller converts coordinates (glTF is Y up, the game Z up).
package glb

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"math"
	"sort"

	"dawngate/server/internal/setup/skinlimit"
)

// Limits are the reader's caps. Zero fields take DefaultLimits'.
type Limits struct {
	File      int // the whole file, bytes
	JSON      int // the JSON chunk, bytes
	Nodes     int
	Meshes    int
	Prims     int // primitives in total
	Joints    int // joints of one skin
	Elements  int // elements of one accessor
	Images    int
	ImageSide int // an image's side, pixels
}

// DefaultLimits are the compiler's caps.
var DefaultLimits = Limits{File: skinlimit.GLBBytes, JSON: skinlimit.GLBJSON, Nodes: skinlimit.GLBNodes, Meshes: 32,
	Prims: 64, Joints: skinlimit.GLBJoints, Elements: 1 << 18, Images: skinlimit.GLBImages, ImageSide: skinlimit.AtlasSide}

func (l Limits) or() Limits {
	d := DefaultLimits
	pick := func(a, b int) int {
		if a > 0 {
			return a
		}
		return b
	}
	return Limits{pick(l.File, d.File), pick(l.JSON, d.JSON), pick(l.Nodes, d.Nodes), pick(l.Meshes, d.Meshes),
		pick(l.Prims, d.Prims), pick(l.Joints, d.Joints), pick(l.Elements, d.Elements), pick(l.Images, d.Images),
		pick(l.ImageSide, d.ImageSide)}
}

// Error is a refused file. Content: the file is a well-formed .glb but holds something the compiler doesn't take
// (a camera, an animation, a morph target, points or lines, an extension); otherwise the file itself is malformed.
type Error struct {
	Content bool
	Msg     string
}

func (e *Error) Error() string { return "glb: " + e.Msg }

func bad(format string, a ...any) error { return &Error{Msg: fmt.Sprintf(format, a...)} }
func refuse(format string, a ...any) error {
	return &Error{Content: true, Msg: fmt.Sprintf(format, a...)}
}

// File is a read .glb.
type File struct {
	Generator string
	Nodes     []Node
	Meshes    []Mesh
	Skins     []Skin
	Materials []Material
	Images    []Image
}

// Node is one node: its name, parent (-1 a root), local matrix (column-major), mesh and skin (-1 none).
type Node struct {
	Name   string
	Parent int
	Local  [16]float64
	Mesh   int
	Skin   int
}

// Skin is a skin's joints (node indices) and their inverse bind matrices (column-major).
type Skin struct {
	Joints      []int
	InverseBind [][16]float64
}

// Mesh is a mesh's name and primitives.
type Mesh struct {
	Name  string
	Prims []Prim
}

// Prim is one triangle-list primitive. Normals, Tangents, UVs, Joints and Weights are nil when the primitive has
// none; Indices are 0..n-1 for a primitive without an index list. MoreInfluences: the primitive has a second joint
// set (JOINTS_1 or WEIGHTS_1), more than four influences per vertex.
type Prim struct {
	Positions      [][3]float32
	Normals        [][3]float32
	Tangents       [][4]float32
	UVs            [][2]float32
	Joints         [][4]uint16
	Weights        [][4]float32
	Indices        []uint32
	Material       int
	MoreInfluences bool
}

// Material is what the compiler reads of a material: its base colour (factor and image, -1 none) and roughness.
type Material struct {
	Name      string
	BaseColor [4]float64
	Image     int
	Roughness float64
}

// Image is an embedded PNG and its size (not decoded).
type Image struct {
	Name string
	PNG  []byte
	W, H int
}

// ShadingExtensions are the material extensions a file may use: they change only how a viewer shades the material,
// which the game doesn't take, so they are ignored. Any other extension is refused.
var ShadingExtensions = map[string]bool{
	"KHR_materials_emissive_strength": true, "KHR_materials_ior": true, "KHR_materials_specular": true,
	"KHR_materials_clearcoat": true, "KHR_materials_sheen": true, "KHR_materials_transmission": true,
	"KHR_materials_volume": true, "KHR_materials_unlit": true, "KHR_materials_iridescence": true,
	"KHR_materials_anisotropy": true,
}

// The JSON chunk's members (unknown members refused; extras anywhere taken and ignored).
type gDoc struct {
	Asset              gAsset            `json:"asset"`
	Scene              *int              `json:"scene"`
	Scenes             []gScene          `json:"scenes"`
	Nodes              []gNode           `json:"nodes"`
	Meshes             []gMesh           `json:"meshes"`
	Skins              []gSkin           `json:"skins"`
	Accessors          []gAccessor       `json:"accessors"`
	BufferViews        []gView           `json:"bufferViews"`
	Buffers            []gBuffer         `json:"buffers"`
	Materials          []gMaterial       `json:"materials"`
	Textures           []gTexture        `json:"textures"`
	Images             []gImage          `json:"images"`
	Samplers           []gSampler        `json:"samplers"`
	Animations         []json.RawMessage `json:"animations"`
	Cameras            []json.RawMessage `json:"cameras"`
	ExtensionsUsed     []string          `json:"extensionsUsed"`
	ExtensionsRequired []string          `json:"extensionsRequired"`
	Extensions         json.RawMessage   `json:"extensions"`
	Extras             json.RawMessage   `json:"extras"`

	spent int // the accessor components read so far (an accessor may be named many times: the budget caps the copies)
}

type gAsset struct {
	Version    string          `json:"version"`
	MinVersion string          `json:"minVersion"`
	Generator  string          `json:"generator"`
	Copyright  string          `json:"copyright"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gScene struct {
	Name       string          `json:"name"`
	Nodes      []int           `json:"nodes"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gNode struct {
	Name        string          `json:"name"`
	Children    []int           `json:"children"`
	Matrix      []float64       `json:"matrix"`
	Translation []float64       `json:"translation"`
	Rotation    []float64       `json:"rotation"`
	Scale       []float64       `json:"scale"`
	Mesh        *int            `json:"mesh"`
	Skin        *int            `json:"skin"`
	Camera      *int            `json:"camera"`
	Weights     []float64       `json:"weights"`
	Extensions  json.RawMessage `json:"extensions"`
	Extras      json.RawMessage `json:"extras"`
}

type gMesh struct {
	Name       string          `json:"name"`
	Primitives []gPrim         `json:"primitives"`
	Weights    []float64       `json:"weights"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gPrim struct {
	Attributes map[string]int    `json:"attributes"`
	Indices    *int              `json:"indices"`
	Material   *int              `json:"material"`
	Mode       *int              `json:"mode"`
	Targets    []json.RawMessage `json:"targets"`
	Extensions json.RawMessage   `json:"extensions"`
	Extras     json.RawMessage   `json:"extras"`
}

type gSkin struct {
	Name                string          `json:"name"`
	InverseBindMatrices *int            `json:"inverseBindMatrices"`
	Skeleton            *int            `json:"skeleton"`
	Joints              []int           `json:"joints"`
	Extensions          json.RawMessage `json:"extensions"`
	Extras              json.RawMessage `json:"extras"`
}

type gAccessor struct {
	Name          string          `json:"name"`
	BufferView    *int            `json:"bufferView"`
	ByteOffset    int             `json:"byteOffset"`
	ComponentType int             `json:"componentType"`
	Normalized    bool            `json:"normalized"`
	Count         int             `json:"count"`
	Type          string          `json:"type"`
	Max           []float64       `json:"max"`
	Min           []float64       `json:"min"`
	Sparse        json.RawMessage `json:"sparse"`
	Extensions    json.RawMessage `json:"extensions"`
	Extras        json.RawMessage `json:"extras"`
}

type gView struct {
	Name       string          `json:"name"`
	Buffer     int             `json:"buffer"`
	ByteOffset int             `json:"byteOffset"`
	ByteLength int             `json:"byteLength"`
	ByteStride int             `json:"byteStride"`
	Target     int             `json:"target"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gBuffer struct {
	Name       string          `json:"name"`
	URI        *string         `json:"uri"`
	ByteLength int             `json:"byteLength"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gTexInfo struct {
	Index      int             `json:"index"`
	TexCoord   int             `json:"texCoord"`
	Scale      *float64        `json:"scale"`
	Strength   *float64        `json:"strength"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gPBR struct {
	BaseColorFactor          []float64       `json:"baseColorFactor"`
	BaseColorTexture         *gTexInfo       `json:"baseColorTexture"`
	MetallicFactor           *float64        `json:"metallicFactor"`
	RoughnessFactor          *float64        `json:"roughnessFactor"`
	MetallicRoughnessTexture *gTexInfo       `json:"metallicRoughnessTexture"`
	Extensions               json.RawMessage `json:"extensions"`
	Extras                   json.RawMessage `json:"extras"`
}

type gMaterial struct {
	Name             string                     `json:"name"`
	PBR              *gPBR                      `json:"pbrMetallicRoughness"`
	NormalTexture    *gTexInfo                  `json:"normalTexture"`
	OcclusionTexture *gTexInfo                  `json:"occlusionTexture"`
	EmissiveTexture  *gTexInfo                  `json:"emissiveTexture"`
	EmissiveFactor   []float64                  `json:"emissiveFactor"`
	AlphaMode        string                     `json:"alphaMode"`
	AlphaCutoff      *float64                   `json:"alphaCutoff"`
	DoubleSided      bool                       `json:"doubleSided"`
	Extensions       map[string]json.RawMessage `json:"extensions"`
	Extras           json.RawMessage            `json:"extras"`
}

type gTexture struct {
	Name       string          `json:"name"`
	Sampler    *int            `json:"sampler"`
	Source     *int            `json:"source"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gImage struct {
	Name       string          `json:"name"`
	URI        *string         `json:"uri"`
	MimeType   string          `json:"mimeType"`
	BufferView *int            `json:"bufferView"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

type gSampler struct {
	Name       string          `json:"name"`
	MagFilter  int             `json:"magFilter"`
	MinFilter  int             `json:"minFilter"`
	WrapS      int             `json:"wrapS"`
	WrapT      int             `json:"wrapT"`
	Extensions json.RawMessage `json:"extensions"`
	Extras     json.RawMessage `json:"extras"`
}

const (
	magic     = 0x46546C67 // "glTF"
	chunkJSON = 0x4E4F534A
	chunkBIN  = 0x004E4942
)

// Read parses a .glb under the limits.
func Read(b []byte, lim Limits) (*File, error) {
	lim = lim.or()
	le := binary.LittleEndian
	if len(b) > lim.File {
		return nil, bad("%d bytes: a .glb is at most %d MB", len(b), lim.File>>20)
	}
	if len(b) < 20 || le.Uint32(b) != magic {
		return nil, bad("not a binary glTF file (.glb): export glTF Binary")
	}
	if v := le.Uint32(b[4:]); v != 2 {
		return nil, bad("glTF container version %d; only 2", v)
	}
	if int(le.Uint32(b[8:])) != len(b) {
		return nil, bad("the header's length %d isn't the file's %d", le.Uint32(b[8:]), len(b))
	}
	jl, jt := int(le.Uint32(b[12:])), le.Uint32(b[16:])
	if jt != chunkJSON || jl > len(b)-20 || jl%4 != 0 {
		return nil, bad("the first chunk isn't the JSON chunk, or its length is out of bounds")
	}
	if jl > lim.JSON {
		return nil, bad("the JSON chunk is %d bytes (at most %d)", jl, lim.JSON)
	}
	js := b[20 : 20+jl]
	var bin []byte
	rest := b[20+jl:]
	if len(rest) > 0 {
		if len(rest) < 8 {
			return nil, bad("a cut chunk after the JSON")
		}
		bl, bt := int(le.Uint32(rest)), le.Uint32(rest[4:])
		if bt != chunkBIN || bl != len(rest)-8 || bl%4 != 0 {
			return nil, bad("after the JSON only one binary chunk filling the file")
		}
		bin = rest[8:]
	}
	if err := checkJSON(js); err != nil {
		return nil, err
	}
	var d gDoc
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimRight(js, " \x00")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return nil, bad("the JSON: %v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, bad("the JSON: data after the document")
	}
	return d.read(bin, lim)
}

// checkJSON refuses invalid JSON, a member twice in an object and nesting deeper than 32.
func checkJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimRight(b, " \x00")))
	dec.UseNumber()
	type frame struct {
		obj  bool
		keys map[string]bool
		key  bool // the next string token is a key
	}
	var st []*frame
	for {
		t, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return bad("the JSON: %v", err)
		}
		if t == json.Delim('}') || t == json.Delim(']') {
			st = st[:len(st)-1]
			if len(st) > 0 && st[len(st)-1].obj {
				st[len(st)-1].key = true
			}
			continue
		}
		var top *frame
		if len(st) > 0 {
			top = st[len(st)-1]
		}
		if top != nil && top.obj && top.key {
			k, _ := t.(string)
			if top.keys[k] {
				return bad("the JSON: member %q twice in an object", k)
			}
			top.keys[k] = true
			top.key = false
			continue
		}
		switch t {
		case json.Delim('{'):
			st = append(st, &frame{obj: true, keys: map[string]bool{}, key: true})
		case json.Delim('['):
			st = append(st, &frame{})
		default:
			if top != nil && top.obj {
				top.key = true
			}
		}
		if len(st) > skinlimit.GLBJSONDepth {
			return bad("the JSON is nested deeper than %d", skinlimit.GLBJSONDepth)
		}
	}
	return nil
}

func ext(where string, raw json.RawMessage) error {
	if len(raw) > 0 && string(raw) != "null" && string(raw) != "{}" {
		return refuse("%s has extensions: the compiler takes no glTF extension there (export without them)", where)
	}
	return nil
}

// component types
const (
	cByte   = 5120
	cUByte  = 5121
	cShort  = 5122
	cUShort = 5123
	cUInt   = 5125
	cFloat  = 5126
)

var compSize = map[int]int{cByte: 1, cUByte: 1, cShort: 2, cUShort: 2, cUInt: 4, cFloat: 4}
var typeComps = map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT4": 16}

func (d *gDoc) read(bin []byte, lim Limits) (*File, error) {
	if d.Asset.Version != "2.0" {
		return nil, bad("asset.version %q; only 2.0", d.Asset.Version)
	}
	if d.Asset.MinVersion != "" && d.Asset.MinVersion != "2.0" {
		return nil, bad("asset.minVersion %q", d.Asset.MinVersion)
	}
	if len(d.ExtensionsRequired) > 0 {
		return nil, refuse("the file requires the extensions %v: the compiler takes none", d.ExtensionsRequired)
	}
	for _, e := range d.ExtensionsUsed {
		if !ShadingExtensions[e] {
			return nil, refuse("the file uses the extension %s: the compiler takes only shading-only material extensions (export without it)", e)
		}
	}
	if err := ext("the file", d.Extensions); err != nil {
		return nil, err
	}
	if err := ext("asset", d.Asset.Extensions); err != nil {
		return nil, err
	}
	if len(d.Animations) > 0 {
		return nil, refuse("the file holds %d animation(s): export without animations (the shaper's own play)", len(d.Animations))
	}
	if len(d.Cameras) > 0 {
		return nil, refuse("the file holds %d camera(s): export the selected meshes and the armature only", len(d.Cameras))
	}
	switch {
	case len(d.Nodes) > lim.Nodes:
		return nil, bad("%d nodes (at most %d)", len(d.Nodes), lim.Nodes)
	case len(d.Meshes) > lim.Meshes:
		return nil, bad("%d meshes (at most %d)", len(d.Meshes), lim.Meshes)
	case len(d.Images) > lim.Images:
		return nil, bad("%d images (at most %d)", len(d.Images), lim.Images)
	case len(d.Accessors) > 16*lim.Prims+lim.Meshes+8 || len(d.BufferViews) > 16*lim.Prims+lim.Images+lim.Meshes+8 ||
		len(d.Materials) > lim.Prims || len(d.Textures) > 4*lim.Images+4 || len(d.Samplers) > 4*lim.Images+4 ||
		len(d.Skins) > lim.Meshes || len(d.Scenes) > 8:
		return nil, bad("too many accessors, views, materials, textures, samplers, skins or scenes")
	}
	if len(d.Buffers) > 1 {
		return nil, bad("%d buffers: a .glb has one, its binary chunk", len(d.Buffers))
	}
	if len(d.Buffers) == 1 {
		bf := d.Buffers[0]
		if bf.URI != nil {
			return nil, refuse("the buffer names a URI: everything must be inside the .glb")
		}
		if err := ext("the buffer", bf.Extensions); err != nil {
			return nil, err
		}
		if bf.ByteLength < 0 || bf.ByteLength > len(bin) || len(bin)-bf.ByteLength > 3 {
			return nil, bad("the buffer's length %d doesn't fit the binary chunk's %d", bf.ByteLength, len(bin))
		}
		bin = bin[:bf.ByteLength]
	} else {
		bin = nil
	}
	for i, v := range d.BufferViews {
		if err := ext(fmt.Sprintf("bufferView %d", i), v.Extensions); err != nil {
			return nil, err
		}
		if len(d.Buffers) != 1 || v.Buffer != 0 || v.ByteOffset < 0 || v.ByteLength < 1 ||
			v.ByteOffset > len(bin) || v.ByteLength > len(bin)-v.ByteOffset {
			return nil, bad("bufferView %d is outside the buffer", i)
		}
		if v.ByteStride != 0 && (v.ByteStride < 4 || v.ByteStride > 252 || v.ByteStride%4 != 0) {
			return nil, bad("bufferView %d: byteStride %d", i, v.ByteStride)
		}
	}
	for i, s := range d.Scenes {
		if err := ext(fmt.Sprintf("scene %d", i), s.Extensions); err != nil {
			return nil, err
		}
		for _, n := range s.Nodes {
			if n < 0 || n >= len(d.Nodes) {
				return nil, bad("scene %d names node %d", i, n)
			}
		}
	}
	if d.Scene != nil && (*d.Scene < 0 || *d.Scene >= len(d.Scenes)) {
		return nil, bad("scene %d of %d", *d.Scene, len(d.Scenes))
	}
	for i, s := range d.Samplers {
		if err := ext(fmt.Sprintf("sampler %d", i), s.Extensions); err != nil {
			return nil, err
		}
	}
	f := &File{Generator: d.Asset.Generator}
	// images
	for i, im := range d.Images {
		if err := ext(fmt.Sprintf("image %d", i), im.Extensions); err != nil {
			return nil, err
		}
		if im.URI != nil {
			return nil, refuse("image %d names a URI: embed the textures in the .glb", i)
		}
		if im.BufferView == nil || im.MimeType != "image/png" {
			return nil, refuse("image %d isn't an embedded PNG (mimeType %q): only PNG textures", i, im.MimeType)
		}
		if *im.BufferView < 0 || *im.BufferView >= len(d.BufferViews) {
			return nil, bad("image %d names bufferView %d", i, *im.BufferView)
		}
		v := d.BufferViews[*im.BufferView]
		data := bin[v.ByteOffset : v.ByteOffset+v.ByteLength]
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return nil, bad("image %d: not a PNG: %v", i, err)
		}
		if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > lim.ImageSide || cfg.Height > lim.ImageSide {
			return nil, refuse("image %d is %d x %d: at most %d a side", i, cfg.Width, cfg.Height, lim.ImageSide)
		}
		f.Images = append(f.Images, Image{Name: im.Name, PNG: data, W: cfg.Width, H: cfg.Height})
	}
	for i, t := range d.Textures {
		if err := ext(fmt.Sprintf("texture %d", i), t.Extensions); err != nil {
			return nil, err
		}
		if t.Source == nil || *t.Source < 0 || *t.Source >= len(d.Images) {
			return nil, bad("texture %d has no image of the file", i)
		}
		if t.Sampler != nil && (*t.Sampler < 0 || *t.Sampler >= len(d.Samplers)) {
			return nil, bad("texture %d names sampler %d", i, *t.Sampler)
		}
	}
	texInfo := func(where string, ti *gTexInfo) error {
		if ti == nil {
			return nil
		}
		if err := ext(where, ti.Extensions); err != nil {
			return err
		}
		if ti.Index < 0 || ti.Index >= len(d.Textures) {
			return bad("%s names texture %d", where, ti.Index)
		}
		return nil
	}
	for i, m := range d.Materials {
		for name := range m.Extensions {
			if !ShadingExtensions[name] {
				return nil, refuse("material %d uses the extension %s: the compiler takes only shading-only material extensions", i, name)
			}
		}
		out := Material{Name: m.Name, BaseColor: [4]float64{1, 1, 1, 1}, Image: -1, Roughness: 1}
		where := fmt.Sprintf("material %d", i)
		for _, ti := range []*gTexInfo{m.NormalTexture, m.OcclusionTexture, m.EmissiveTexture} {
			if err := texInfo(where, ti); err != nil {
				return nil, err
			}
		}
		switch m.AlphaMode {
		case "", "OPAQUE", "MASK", "BLEND":
		default:
			return nil, bad("%s: alphaMode %q", where, m.AlphaMode)
		}
		if p := m.PBR; p != nil {
			if err := ext(where, p.Extensions); err != nil {
				return nil, err
			}
			if err := texInfo(where, p.MetallicRoughnessTexture); err != nil {
				return nil, err
			}
			if p.BaseColorFactor != nil {
				if len(p.BaseColorFactor) != 4 {
					return nil, bad("%s: baseColorFactor of %d numbers", where, len(p.BaseColorFactor))
				}
				for k, x := range p.BaseColorFactor {
					if !(x >= 0 && x <= 1) {
						return nil, bad("%s: baseColorFactor %v outside 0..1", where, p.BaseColorFactor)
					}
					out.BaseColor[k] = x
				}
			}
			if p.RoughnessFactor != nil {
				if !(*p.RoughnessFactor >= 0 && *p.RoughnessFactor <= 1) {
					return nil, bad("%s: roughnessFactor %v", where, *p.RoughnessFactor)
				}
				out.Roughness = *p.RoughnessFactor
			}
			if bt := p.BaseColorTexture; bt != nil {
				if err := texInfo(where, bt); err != nil {
					return nil, err
				}
				if bt.TexCoord != 0 {
					return nil, refuse("%s: the base colour texture reads UV set %d; only the first", where, bt.TexCoord)
				}
				out.Image = *d.Textures[bt.Index].Source
			}
		}
		f.Materials = append(f.Materials, out)
	}
	// accessors are read on demand, each once
	for i, a := range d.Accessors {
		if err := ext(fmt.Sprintf("accessor %d", i), a.Extensions); err != nil {
			return nil, err
		}
		if len(a.Sparse) > 0 && string(a.Sparse) != "null" {
			return nil, refuse("accessor %d is sparse: the compiler takes plain accessors only", i)
		}
	}
	// skins
	for i, s := range d.Skins {
		if err := ext(fmt.Sprintf("skin %d", i), s.Extensions); err != nil {
			return nil, err
		}
		if len(s.Joints) < 1 || len(s.Joints) > lim.Joints {
			return nil, bad("skin %d has %d joints (1 to %d)", i, len(s.Joints), lim.Joints)
		}
		seen := map[int]bool{}
		for _, j := range s.Joints {
			if j < 0 || j >= len(d.Nodes) || seen[j] {
				return nil, bad("skin %d: joint node %d", i, j)
			}
			seen[j] = true
		}
		sk := Skin{Joints: append([]int(nil), s.Joints...)}
		if s.InverseBindMatrices == nil {
			sk.InverseBind = make([][16]float64, len(s.Joints))
			for k := range sk.InverseBind {
				sk.InverseBind[k] = Identity
			}
		} else {
			vals, n, err := d.floats(bin, *s.InverseBindMatrices, lim, "MAT4", cFloat)
			if err != nil {
				return nil, err
			}
			if n != len(s.Joints) {
				return nil, bad("skin %d: %d inverse bind matrices for %d joints", i, n, len(s.Joints))
			}
			for k := 0; k < n; k++ {
				var m [16]float64
				for e := 0; e < 16; e++ {
					m[e] = float64(vals[16*k+e])
				}
				sk.InverseBind = append(sk.InverseBind, m)
			}
		}
		f.Skins = append(f.Skins, sk)
	}
	// nodes
	f.Nodes = make([]Node, len(d.Nodes))
	for i := range f.Nodes {
		f.Nodes[i].Parent = -1
	}
	for i, n := range d.Nodes {
		where := fmt.Sprintf("node %d (%s)", i, n.Name)
		if err := ext(where, n.Extensions); err != nil {
			return nil, err
		}
		if n.Camera != nil {
			return nil, refuse("%s holds a camera: export the selected meshes and the armature only", where)
		}
		if len(n.Weights) > 0 {
			return nil, refuse("%s has morph target weights: shape keys aren't taken", where)
		}
		out := &f.Nodes[i]
		out.Name, out.Mesh, out.Skin = n.Name, -1, -1
		if n.Mesh != nil {
			if *n.Mesh < 0 || *n.Mesh >= len(d.Meshes) {
				return nil, bad("%s names mesh %d", where, *n.Mesh)
			}
			out.Mesh = *n.Mesh
		}
		if n.Skin != nil {
			if *n.Skin < 0 || *n.Skin >= len(d.Skins) || n.Mesh == nil {
				return nil, bad("%s names skin %d", where, *n.Skin)
			}
			out.Skin = *n.Skin
		}
		m, err := localMatrix(n)
		if err != nil {
			return nil, bad("%s: %v", where, err)
		}
		out.Local = m
		for _, c := range n.Children {
			if c < 0 || c >= len(d.Nodes) || c == i {
				return nil, bad("%s names child %d", where, c)
			}
			if f.Nodes[c].Parent >= 0 {
				return nil, bad("node %d has two parents", c)
			}
			f.Nodes[c].Parent = i
		}
	}
	for i := range f.Nodes { // no cycle: every chain of parents ends within the node count
		p, steps := f.Nodes[i].Parent, 0
		for p >= 0 {
			if steps++; steps > len(f.Nodes) {
				return nil, bad("the node tree has a cycle at node %d", i)
			}
			p = f.Nodes[p].Parent
		}
	}
	// meshes
	prims := 0
	for i, m := range d.Meshes {
		where := fmt.Sprintf("mesh %d (%s)", i, m.Name)
		if err := ext(where, m.Extensions); err != nil {
			return nil, err
		}
		if len(m.Weights) > 0 {
			return nil, refuse("%s has morph targets: shape keys aren't taken (apply them)", where)
		}
		if len(m.Primitives) == 0 {
			return nil, bad("%s has no primitive", where)
		}
		prims += len(m.Primitives)
		if prims > lim.Prims {
			return nil, bad("more than %d primitives", lim.Prims)
		}
		out := Mesh{Name: m.Name}
		for k, p := range m.Primitives {
			pr, err := d.prim(bin, p, lim, fmt.Sprintf("%s primitive %d", where, k))
			if err != nil {
				return nil, err
			}
			out.Prims = append(out.Prims, pr)
		}
		f.Meshes = append(f.Meshes, out)
	}
	return f, nil
}

// Identity is the identity matrix.
var Identity = [16]float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}

func finite(xs []float64) bool {
	for _, x := range xs {
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) > 1e6 {
			return false
		}
	}
	return true
}

// localMatrix is a node's matrix, or its translation, rotation and scale as one (column-major).
func localMatrix(n gNode) ([16]float64, error) {
	if n.Matrix != nil {
		if n.Translation != nil || n.Rotation != nil || n.Scale != nil {
			return Identity, fmt.Errorf("both a matrix and translation, rotation or scale")
		}
		if len(n.Matrix) != 16 || !finite(n.Matrix) {
			return Identity, fmt.Errorf("a matrix of %d numbers or not finite", len(n.Matrix))
		}
		var m [16]float64
		copy(m[:], n.Matrix)
		if m[3] != 0 || m[7] != 0 || m[11] != 0 || m[15] != 1 {
			return Identity, fmt.Errorf("a matrix that isn't affine")
		}
		return m, nil
	}
	t, r, s := []float64{0, 0, 0}, []float64{0, 0, 0, 1}, []float64{1, 1, 1}
	if n.Translation != nil {
		t = n.Translation
	}
	if n.Rotation != nil {
		r = n.Rotation
	}
	if n.Scale != nil {
		s = n.Scale
	}
	if len(t) != 3 || len(r) != 4 || len(s) != 3 || !finite(t) || !finite(r) || !finite(s) {
		return Identity, fmt.Errorf("translation, rotation or scale of the wrong length or not finite")
	}
	l := math.Sqrt(r[0]*r[0] + r[1]*r[1] + r[2]*r[2] + r[3]*r[3])
	if math.Abs(l-1) > 1e-3 {
		return Identity, fmt.Errorf("a rotation that isn't a unit quaternion (%.4f)", l)
	}
	return TRS(t, r, s), nil
}

// TRS is the column-major matrix of a translation, a rotation (quaternion x, y, z, w) and a scale.
func TRS(t, q, s []float64) [16]float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	r := [9]float64{ // row-major rotation
		1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w),
		2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w),
		2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y)}
	var m [16]float64
	for c := 0; c < 3; c++ {
		for row := 0; row < 3; row++ {
			m[4*c+row] = r[3*row+c] * s[c]
		}
	}
	m[12], m[13], m[14], m[15] = t[0], t[1], t[2], 1
	return m
}

// view returns an accessor's checked element layout: the bytes of its view, its offset into them, the stride, the
// count and the number of components.
func (d *gDoc) access(bin []byte, idx int, lim Limits, where string) (data []byte, off, stride int, a gAccessor, err error) {
	if idx < 0 || idx >= len(d.Accessors) {
		return nil, 0, 0, a, bad("%s names accessor %d", where, idx)
	}
	a = d.Accessors[idx]
	nc, ok := typeComps[a.Type]
	cs, ok2 := compSize[a.ComponentType]
	if !ok || !ok2 {
		return nil, 0, 0, a, bad("%s: accessor %d of type %s/%d", where, idx, a.Type, a.ComponentType)
	}
	if a.Count < 1 || a.Count > lim.Elements {
		return nil, 0, 0, a, bad("%s: accessor %d counts %d (1 to %d)", where, idx, a.Count, lim.Elements)
	}
	if a.BufferView == nil || *a.BufferView < 0 || *a.BufferView >= len(d.BufferViews) {
		return nil, 0, 0, a, bad("%s: accessor %d has no buffer view", where, idx)
	}
	v := d.BufferViews[*a.BufferView]
	elem := nc * cs
	stride = elem
	if v.ByteStride != 0 {
		stride = v.ByteStride
	}
	if stride < elem || a.ByteOffset < 0 || a.ByteOffset%cs != 0 || (v.ByteOffset+a.ByteOffset)%cs != 0 || stride%cs != 0 {
		return nil, 0, 0, a, bad("%s: accessor %d is misaligned or its stride is too small", where, idx)
	}
	if int64(a.ByteOffset)+int64(stride)*int64(a.Count-1)+int64(elem) > int64(v.ByteLength) {
		return nil, 0, 0, a, bad("%s: accessor %d runs past its buffer view", where, idx)
	}
	return bin[v.ByteOffset : v.ByteOffset+v.ByteLength], a.ByteOffset, stride, a, nil
}

// floats reads an accessor of the given type as floats (normalized integers as 0..1 or -1..1) with its count; the
// component types allowed are listed (the float type always).
func (d *gDoc) floats(bin []byte, idx int, lim Limits, typ string, allowed ...int) ([]float32, int, error) {
	data, off, stride, a, err := d.access(bin, idx, lim, "")
	if err != nil {
		return nil, 0, err
	}
	if a.Type != typ {
		return nil, 0, bad("accessor %d is %s, want %s", idx, a.Type, typ)
	}
	ok := false
	for _, c := range allowed {
		ok = ok || c == a.ComponentType
	}
	if !ok || (a.ComponentType != cFloat && !a.Normalized) || (a.ComponentType == cFloat && a.Normalized) {
		return nil, 0, bad("accessor %d: component type %d (normalized %v) not allowed for %s", idx, a.ComponentType, a.Normalized, typ)
	}
	nc, cs := typeComps[typ], compSize[a.ComponentType]
	if err := d.spend(a.Count*nc, lim); err != nil {
		return nil, 0, err
	}
	out := make([]float32, a.Count*nc)
	le := binary.LittleEndian
	for e := 0; e < a.Count; e++ {
		p := data[off+e*stride:]
		for c := 0; c < nc; c++ {
			q := p[c*cs:]
			var x float32
			switch a.ComponentType {
			case cFloat:
				x = math.Float32frombits(le.Uint32(q))
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					return nil, 0, refuse("accessor %d holds a value that isn't a number", idx)
				}
			case cUByte:
				x = float32(q[0]) / 255
			case cUShort:
				x = float32(le.Uint16(q)) / 65535
			case cByte:
				x = max(float32(int8(q[0]))/127, -1)
			case cShort:
				x = max(float32(int16(le.Uint16(q)))/32767, -1)
			}
			out[e*nc+c] = x
		}
	}
	return out, a.Count, nil
}

// uints reads an integer accessor (not normalized) of the given type.
func (d *gDoc) uints(bin []byte, idx int, lim Limits, typ string, allowed ...int) ([]uint32, int, error) {
	data, off, stride, a, err := d.access(bin, idx, lim, "")
	if err != nil {
		return nil, 0, err
	}
	ok := false
	for _, c := range allowed {
		ok = ok || c == a.ComponentType
	}
	if a.Type != typ || !ok || a.Normalized {
		return nil, 0, bad("accessor %d: %s of component type %d isn't allowed here", idx, a.Type, a.ComponentType)
	}
	nc, cs := typeComps[typ], compSize[a.ComponentType]
	if err := d.spend(a.Count*nc, lim); err != nil {
		return nil, 0, err
	}
	out := make([]uint32, a.Count*nc)
	le := binary.LittleEndian
	for e := 0; e < a.Count; e++ {
		p := data[off+e*stride:]
		for c := 0; c < nc; c++ {
			q := p[c*cs:]
			switch cs {
			case 1:
				out[e*nc+c] = uint32(q[0])
			case 2:
				out[e*nc+c] = uint32(le.Uint16(q))
			case 4:
				out[e*nc+c] = le.Uint32(q)
			}
		}
	}
	return out, a.Count, nil
}

// spend takes n components from the file's read budget (32 times the element limit in all: memory is capped before
// anything is allocated, however often a file names one accessor).
func (d *gDoc) spend(n int, lim Limits) error {
	d.spent += n
	if d.spent > skinlimit.GLBValuesPerElement*lim.Elements {
		return bad("the accessors read come to more than %d values", skinlimit.GLBValuesPerElement*lim.Elements)
	}
	return nil
}

func (d *gDoc) prim(bin []byte, p gPrim, lim Limits, where string) (Prim, error) {
	var out Prim
	if err := ext(where, p.Extensions); err != nil {
		return out, err
	}
	if p.Mode != nil && *p.Mode != 4 {
		return out, refuse("%s: mode %d; only triangle lists (4)", where, *p.Mode)
	}
	if len(p.Targets) > 0 {
		return out, refuse("%s has morph targets: shape keys aren't taken (apply them)", where)
	}
	out.Material = -1
	if p.Material != nil {
		if *p.Material < 0 || *p.Material >= len(d.Materials) {
			return out, bad("%s names material %d", where, *p.Material)
		}
		out.Material = *p.Material
	}
	names := make([]string, 0, len(p.Attributes))
	for k := range p.Attributes {
		names = append(names, k)
	}
	sort.Strings(names)
	pos, ok := p.Attributes["POSITION"]
	if !ok {
		return out, bad("%s has no POSITION", where)
	}
	v, n, err := d.floats(bin, pos, lim, "VEC3", cFloat)
	if err != nil {
		return out, bad("%s POSITION: %v", where, err)
	}
	out.Positions = make([][3]float32, n)
	for i := range out.Positions {
		out.Positions[i] = [3]float32{v[3*i], v[3*i+1], v[3*i+2]}
	}
	count := func(name string, c int) error {
		if c != n {
			return bad("%s: %s has %d elements for %d positions", where, name, c, n)
		}
		return nil
	}
	for _, name := range names {
		idx := p.Attributes[name]
		switch name {
		case "POSITION":
		case "NORMAL":
			v, c, err := d.floats(bin, idx, lim, "VEC3", cFloat)
			if err == nil {
				err = count(name, c)
			}
			if err != nil {
				return out, err
			}
			out.Normals = make([][3]float32, n)
			for i := range out.Normals {
				out.Normals[i] = [3]float32{v[3*i], v[3*i+1], v[3*i+2]}
			}
		case "TANGENT":
			v, c, err := d.floats(bin, idx, lim, "VEC4", cFloat)
			if err == nil {
				err = count(name, c)
			}
			if err != nil {
				return out, err
			}
			out.Tangents = make([][4]float32, n)
			for i := range out.Tangents {
				out.Tangents[i] = [4]float32{v[4*i], v[4*i+1], v[4*i+2], v[4*i+3]}
			}
		case "TEXCOORD_0":
			v, c, err := d.floats(bin, idx, lim, "VEC2", cFloat, cUByte, cUShort)
			if err == nil {
				err = count(name, c)
			}
			if err != nil {
				return out, err
			}
			out.UVs = make([][2]float32, n)
			for i := range out.UVs {
				out.UVs[i] = [2]float32{v[2*i], v[2*i+1]}
			}
		case "JOINTS_0":
			v, c, err := d.uints(bin, idx, lim, "VEC4", cUByte, cUShort)
			if err == nil {
				err = count(name, c)
			}
			if err != nil {
				return out, err
			}
			out.Joints = make([][4]uint16, n)
			for i := range out.Joints {
				out.Joints[i] = [4]uint16{uint16(v[4*i]), uint16(v[4*i+1]), uint16(v[4*i+2]), uint16(v[4*i+3])}
			}
		case "WEIGHTS_0":
			v, c, err := d.floats(bin, idx, lim, "VEC4", cFloat, cUByte, cUShort)
			if err == nil {
				err = count(name, c)
			}
			if err != nil {
				return out, err
			}
			out.Weights = make([][4]float32, n)
			for i := range out.Weights {
				out.Weights[i] = [4]float32{v[4*i], v[4*i+1], v[4*i+2], v[4*i+3]}
			}
		case "JOINTS_1", "WEIGHTS_1", "JOINTS_2", "WEIGHTS_2", "JOINTS_3", "WEIGHTS_3":
			out.MoreInfluences = true
		case "TEXCOORD_1", "TEXCOORD_2", "TEXCOORD_3", "COLOR_0", "COLOR_1":
			// not read (the game's hero meshes have one UV set and no colours here); the index must still be valid
			if _, _, _, _, err := d.access(bin, idx, lim, where+" "+name); err != nil {
				return out, err
			}
		default:
			return out, refuse("%s has the attribute %s, which the compiler doesn't take", where, name)
		}
	}
	if (out.Joints == nil) != (out.Weights == nil) {
		return out, bad("%s has JOINTS_0 without WEIGHTS_0 or the other way round", where)
	}
	if p.Indices == nil {
		if n%3 != 0 {
			return out, bad("%s: %d vertices without indices isn't a triangle list", where, n)
		}
		out.Indices = make([]uint32, n)
		for i := range out.Indices {
			out.Indices[i] = uint32(i)
		}
		return out, nil
	}
	ix, c, err := d.uints(bin, *p.Indices, lim, "SCALAR", cUByte, cUShort, cUInt)
	if err != nil {
		return out, bad("%s indices: %v", where, err)
	}
	if c%3 != 0 {
		return out, bad("%s: %d indices isn't a triangle list", where, c)
	}
	for _, x := range ix {
		if int(x) >= n {
			return out, bad("%s: index %d past %d vertices", where, x, n)
		}
	}
	out.Indices = ix
	return out, nil
}

// World is node i's global matrix (column-major): its parents' locals times its own.
func (f *File) World(i int) [16]float64 {
	m := f.Nodes[i].Local
	for p := f.Nodes[i].Parent; p >= 0; p = f.Nodes[p].Parent {
		m = Mul(f.Nodes[p].Local, m)
	}
	return m
}

// Mul is a times b (column-major 4x4).
func Mul(a, b [16]float64) [16]float64 {
	var m [16]float64
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			s := 0.0
			for k := 0; k < 4; k++ {
				s += a[4*k+r] * b[4*c+k]
			}
			m[4*c+r] = s
		}
	}
	return m
}
