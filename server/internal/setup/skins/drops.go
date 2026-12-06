package skins

// SKINPKG1: a skin package's dropped-in textures (content.TextureDrop) and its card picture, and the shaper's base
// textures a maker draws over (skinc textures).
//
// A drop is a PNG of the shipped texture's size. Whole, it is laid over the shipped texture by its alpha (opaque: the
// PNG's colour, transparent: the shipped texel; the texture's own alpha channel stays the shipped one). Packed (Delta,
// what skinc pack writes so that no package carries the game's picture), a texel of alpha 0 is the shipped one and a
// texel of alpha 255 the shipped RGB plus the PNG's RGB, each modulo 256: without the player's own texture the
// packed file is noise where it changes something and empty elsewhere. Both forms of one picture build the same
// bytes (DropPixels, DeltaPixels).

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"path"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/snap"
)

// DecodePNG reads a PNG into straight-alpha RGBA bytes (rows top to bottom).
func DecodePNG(raw []byte) (w, h int, px []byte, err error) {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return 0, 0, nil, err
	}
	b := img.Bounds()
	w, h = b.Dx(), b.Dy()
	if n, ok := img.(*image.NRGBA); ok && n.Stride == 4*w && b.Min == (image.Point{}) {
		return w, h, n.Pix, nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return w, h, out.Pix, nil
}

// EncodePNG writes straight-alpha RGBA bytes as a PNG.
func EncodePNG(w, h int, px []byte) ([]byte, error) {
	img := &image.NRGBA{Pix: px, Stride: 4 * w, Rect: image.Rect(0, 0, w, h)}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// DropPixels lays a drop's pixels over the shipped ones (base, changed in place; both RGBA of one size). Delta: the
// packed form, whose alpha must be 0 or 255.
func DropPixels(base, drop []byte, delta bool) error {
	if len(base) != len(drop) {
		return fmt.Errorf("skins: a drop of %d bytes over %d", len(drop), len(base))
	}
	for i := 0; i+3 < len(base); i += 4 {
		a := int(drop[i+3])
		switch {
		case a == 0:
		case delta && a == 255:
			for k := 0; k < 3; k++ {
				base[i+k] += drop[i+k] // modulo 256
			}
		case delta:
			return fmt.Errorf("skins: a packed texture's texel %d has alpha %d (0 or 255 only)", i/4, a)
		default:
			for k := 0; k < 3; k++ {
				base[i+k] = byte((int(base[i+k])*(255-a) + int(drop[i+k])*a + 127) / 255)
			}
		}
	}
	return nil
}

// DeltaPixels is the packed form of a texture whose texels are result over the shipped ones (base): alpha 0 and no
// colour where the RGB is the shipped one, else alpha 255 and the difference modulo 256.
func DeltaPixels(base, result []byte) []byte {
	out := make([]byte, len(base))
	for i := 0; i+3 < len(base); i += 4 {
		if base[i] == result[i] && base[i+1] == result[i+1] && base[i+2] == result[i+2] {
			continue
		}
		for k := 0; k < 3; k++ {
			out[i+k] = result[i+k] - base[i+k]
		}
		out[i+3] = 255
	}
	return out
}

// dropFor is the drop that replaces a texture path of the model (its file name, case-insensitive), or nil.
func dropFor(drops []content.TextureDrop, p string) *content.TextureDrop {
	base := strings.ToLower(path.Base(p))
	for i := range drops {
		if strings.ToLower(drops[i].Texture) == base {
			return &drops[i]
		}
	}
	return nil
}

// applyDrop is the shipped texture src with the drop laid over it, in the shipped format and mip count.
func applyDrop(fsys fs.FS, d content.TextureDrop, src []byte) ([]byte, error) {
	if fsys == nil {
		return nil, fmt.Errorf("skins: the drop %s has no folder to read from", d.File)
	}
	raw, err := fs.ReadFile(fsys, d.File)
	if err != nil {
		return nil, fmt.Errorf("skins: %w", err)
	}
	dw, dh, dpx, err := DecodePNG(raw)
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", d.File, err)
	}
	in, err := dds.ReadInfo(src)
	if err != nil {
		return nil, err
	}
	w, h, px, err := dds.Decode(src)
	if err != nil {
		return nil, err
	}
	if dw != w || dh != h {
		return nil, fmt.Errorf("skins: %s is %d x %d, %s is %d x %d", d.File, dw, dh, d.Texture, w, h)
	}
	if err := DropPixels(px, dpx, d.Delta); err != nil {
		return nil, fmt.Errorf("skins: %s: %w", d.File, err)
	}
	return dds.Encode(w, h, px, in.Format, in.Mips)
}

// packageCard is a package's card picture (file in fsys) as a DDS like the shipped card (cardPicture).
func packageCard(fsys fs.FS, file string, shipped []byte) ([]byte, error) {
	if fsys == nil {
		return nil, fmt.Errorf("skins: the card %s has no folder to read from", file)
	}
	raw, err := fs.ReadFile(fsys, file)
	if err != nil {
		return nil, fmt.Errorf("skins: %w", err)
	}
	return cardPicture(file, raw, shipped)
}

// BaseTexture is one texture a shaper's base model draws from its hero folder (the ones a skin's art copies).
type BaseTexture struct {
	Name     string `json:"name"` // the file name ("Shadow_Assassin_D.dds")
	Path     string `json:"path"` // the shipped path
	Slot     string `json:"slot"` // "diffuseMap", "specularMap", "normalMap", ...
	Material int    `json:"material"`
	W        int    `json:"w"`
	H        int    `json:"h"`
	Format   string `json:"format"`
	Mips     int    `json:"mips"`
}

// BaseTextures lists the textures under the hero's folder that the model at modelPath draws (in the hero archive
// raw), in material order, each file once (its first material and slot).
func BaseTextures(raw []byte, modelPath string) ([]BaseTexture, error) {
	hero, err := openHero(raw)
	if err != nil {
		return nil, err
	}
	hd, err := heroDir(modelPath)
	if err != nil {
		return nil, err
	}
	mb, err := hero.read(modelPath)
	if err != nil {
		return nil, err
	}
	tree, err := bmdl.Parse(mb)
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", modelPath, err)
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	if model == nil {
		return nil, fmt.Errorf("skins: %s has no model", modelPath)
	}
	mats, _ := model.F["materials"].([]*bmdl.Node)
	var out []BaseTexture
	seen := map[string]bool{}
	for mi, m := range mats {
		texs, _ := m.F["textures"].([]*bmdl.Node)
		for _, t := range texs {
			p, _ := t.F["path"].(string)
			if _, ok := moveTo(p, hd, hd+"/x"); !ok || seen[strings.ToLower(path.Base(p))] {
				continue
			}
			seen[strings.ToLower(path.Base(p))] = true
			src, err := hero.read(p)
			if err != nil {
				return nil, err
			}
			in, err := dds.ReadInfo(src)
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", p, err)
			}
			slot, _ := t.F["slot"].(string)
			out = append(out, BaseTexture{Name: path.Base(p), Path: p, Slot: slot, Material: mi, W: in.W, H: in.H,
				Format: in.Format, Mips: in.Mips})
		}
	}
	return out, nil
}

// ReadHeroFile reads one file of a hero archive (raw) by path, case-insensitive.
func ReadHeroFile(raw []byte, p string) ([]byte, error) {
	hero, err := openHero(raw)
	if err != nil {
		return nil, err
	}
	return hero.read(p)
}

// CheckRecipe reads and checks a paint recipe (dir/name in fsys) as the build will.
func CheckRecipe(fsys fs.FS, dir, name string) error {
	_, err := loadRecipe(fsys, dir, name)
	return err
}

// CheckParts reads and checks a parts folder's manifest, piece files and .glb files (dir in fsys) with the rules
// that need no game, and returns its warnings. An error is a *PartsIssue when a rule of its own refuses it (else
// skinc's parts.manifest).
func CheckParts(fsys fs.FS, dir string) ([]*PartsIssue, error) {
	ps, err := readParts(fsys, dir, nil)
	if err != nil {
		return nil, err
	}
	return ps.warnings, nil
}

// ArchiveNames are the entry names of a shipped archive (raw).
func ArchiveNames(raw []byte) ([]string, error) {
	a, err := snap.Parse(raw)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(a.Entries))
	for i, e := range a.Entries {
		out[i] = e.Name
	}
	return out, nil
}
