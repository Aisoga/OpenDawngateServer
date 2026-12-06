package skins

// SKINPKG3: a shaper's body, the per-shaper values that SKIN5b's geometry (parts.go) took from Kindra: which mesh and
// material are the body, whether every mesh has the vertex layout the pieces are written in (partsDecl), and a flat
// texel of the body's normal map in that shaper's encoding (flatNormal: Kindra's medians). Since SKINGEO parts.go
// writes the pieces with these (addParts).

import (
	"bytes"
	"fmt"
	"path"

	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
)

// Body is a hero model's body.
type Body struct {
	Mesh     int    `json:"mesh"`     // the mesh with the most triangles (Kindra 0; Zeri 1, mesh 0 her brush)
	Material int    `json:"material"` // the material of that mesh's largest submesh (Planeswalker 1: 0 is her foliage)
	Meshes   int    `json:"meshes"`
	Diffuse  string `json:"diffuse"` // the body material's maps, file names ("Shadow_Assassin_D.dds"); "" none
	Specular string `json:"specular,omitempty"`
	Normal   string `json:"normal,omitempty"`
	// Decl: every mesh has the shipped hero meshes' 32-byte vertex layout (partsDecl).
	Decl bool `json:"decl"`
	// FlatNormal is a texel without relief in the body normal map's encoding: its per-channel medians (RGBA), the
	// tangent-space X and Y (green, alpha) the neutral 128 when their medians are within 3 of it (Kindra: medians 255,
	// 127, 41, 128, so 255, 128, 41, 128, parts.go's flatNormal); zero without a normal map.
	FlatNormal [4]byte `json:"flatNormal"`
}

// BodyOf reads the body of the model at modelPath in the hero archive raw.
func BodyOf(raw []byte, modelPath string) (Body, error) {
	hero, err := openHero(raw)
	if err != nil {
		return Body{}, err
	}
	mb, err := hero.read(modelPath)
	if err != nil {
		return Body{}, err
	}
	tree, err := bmdl.Parse(mb)
	if err != nil {
		return Body{}, fmt.Errorf("skins: %s: %w", modelPath, err)
	}
	dm, err := bmdl.Decode(mb)
	if err != nil {
		return Body{}, fmt.Errorf("skins: %s: %w", modelPath, err)
	}
	return bodyOf(hero, tree, dm)
}

// bodyOf is the body of a parsed and decoded model of the hero archive (the normal map read from it).
func bodyOf(hero *heroArchive, tree *bmdl.Tree, dm *bmdl.Model) (Body, error) {
	if len(dm.Meshes) == 0 {
		return Body{}, fmt.Errorf("skins: %s has no mesh", dm.Name)
	}
	b := Body{Meshes: len(dm.Meshes), Decl: true}
	for i, me := range dm.Meshes {
		if len(me.Indices) > len(dm.Meshes[b.Mesh].Indices) {
			b.Mesh = i
		}
	}
	best := -1
	for _, pt := range dm.Parts {
		if pt.Mesh != b.Mesh {
			continue
		}
		for _, sm := range pt.Submeshes {
			if sm.Count > best {
				best, b.Material = sm.Count, sm.Material&0xFFFF // the high half is the bone palette's size
			}
		}
	}
	if best < 0 || b.Material >= len(dm.Materials) {
		return Body{}, fmt.Errorf("skins: %s: no part draws mesh %d", dm.Name, b.Mesh)
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	meshes, _ := model.F["meshes"].([]*bmdl.Node)
	for _, me := range meshes {
		if d, _ := me.F["decl"].([]byte); !bytes.Equal(d, partsDecl) {
			b.Decl = false
		}
	}
	for _, t := range dm.Materials[b.Material].Textures {
		switch t.Slot {
		case "diffuseMap":
			b.Diffuse = path.Base(SlashPath(t.Path))
		case "specularMap":
			b.Specular = path.Base(SlashPath(t.Path))
		case "normalMap":
			b.Normal = path.Base(SlashPath(t.Path))
			src, err := hero.read(t.Path)
			if err != nil {
				return Body{}, err
			}
			_, _, px, err := dds.Decode(src)
			if err != nil {
				return Body{}, fmt.Errorf("skins: %s: %w", t.Path, err)
			}
			b.FlatNormal = medians(px)
			for _, c := range []int{1, 3} {
				if d := int(b.FlatNormal[c]) - 128; d >= -3 && d <= 3 {
					b.FlatNormal[c] = 128
				}
			}
		}
	}
	return b, nil
}

// medians are an RGBA image's per-channel medians.
func medians(px []byte) [4]byte {
	var out [4]byte
	n := len(px) / 4
	for c := 0; c < 4; c++ {
		var hist [256]int
		for i := 0; i < n; i++ {
			hist[px[4*i+c]]++
		}
		acc := 0
		for v := 0; v < 256; v++ {
			acc += hist[v]
			if 2*acc >= n {
				out[c] = byte(v)
				break
			}
		}
	}
	return out
}
