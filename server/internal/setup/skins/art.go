package skins

// SKIN2: a custom skin's own model and textures (content.SkinArt), made from the copy's own hero archive.
//
// The skin cache takes a skin's folders from the Noun's modelPath (SkinCache_PreloadNoun 0x004ED930) and loads every
// file of heroes/<hero>/<skin> and heroes/<hero>/shared (SkinCache_LoadSkin 0x00525C40), so the skin's files go to
// new paths under its own folder: the model copy, every texture it names below the hero's folder (the body's
// diffuse, normal and specular maps, the knives' blades, the mantle's shroud from shared/) and the icons. New paths
// only: a path an archive shares with a shipped one makes the skin cache assert for a .bmdl (SkinCache.cpp 77,
// the depot's rule).

import (
	"fmt"
	"math"
	"path"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/snap"
)

// SlashPath is a game path with its backslashes as slashes (SKINPKG3): four default skins name their model with
// backslashes (Gunman, HighHuntress, TidalQueen, WarlockKnight: "Heroes\Gunman\default\models\gunman.bmdl"), which the
// client reads as the slashed path (their default skins load); the archives name every entry with slashes.
func SlashPath(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// heroDir is the first two parts of a hero path ("Heroes/ShadowAssassin" of "Heroes/ShadowAssassin/default/...").
func heroDir(p string) (string, error) {
	parts := strings.Split(SlashPath(p), "/")
	if len(parts) < 4 || !strings.EqualFold(parts[0], "heroes") {
		return "", fmt.Errorf("skins: %q is not a path under heroes/<hero>/<skin>/", p)
	}
	return parts[0] + "/" + parts[1], nil
}

// moveTo is a hero file's path in the skin's folder: heroes/<hero>/<any skin or shared>/<rest> becomes
// <skinDir>/<rest>; ok is false for a path outside the hero's folder (e.g. textures/mayashaders/blackcube.dds).
func moveTo(p, hero, skinDir string) (string, bool) {
	p = SlashPath(p)
	if !strings.HasPrefix(strings.ToLower(p), strings.ToLower(hero)+"/") {
		return "", false
	}
	parts := strings.SplitN(p, "/", 4)
	if len(parts) < 4 {
		return "", false
	}
	return skinDir + "/" + parts[3], true
}

// heroArchive is a shipped archive read by lower-cased entry name.
type heroArchive struct {
	a      *snap.Archive
	byName map[string]snap.Entry
}

func openHero(raw []byte) (*heroArchive, error) {
	a, err := snap.Parse(raw)
	if err != nil {
		return nil, err
	}
	h := &heroArchive{a: a, byName: map[string]snap.Entry{}}
	for _, e := range a.Entries {
		h.byName[strings.ToLower(e.Name)] = e
	}
	return h, nil
}

func (h *heroArchive) read(p string) ([]byte, error) {
	e, ok := h.byName[strings.ToLower(SlashPath(p))]
	if !ok {
		return nil, fmt.Errorf("skins: the hero's archive has no %s", p)
	}
	return h.a.Read(e)
}

// art is a skin's made files and the paths its Noun and collection item name.
type art struct {
	files     []snap.File
	modelPath string
	modelKey  string
	icons     map[string]string // a shipped icon path (lower case) -> the skin's copy
}

// makeArt builds a skin's model copy, textures and icons. modelPath is the default skin Noun's, icons its iconData
// paths and the default item's thumbnail.
func makeArt(s content.CustomSkin, hero *heroArchive, modelPath string, icons []string) (*art, error) {
	a := s.Art
	// a skin's data is its package's (SKINPKG2: no embedded fallback)
	if a.FS == nil && (a.Parts != "" || a.Card != "" || len(a.Drops) > 0) ||
		a.Paint != nil && a.Paint.FS == nil || a.IconPaint != nil && a.IconPaint.FS == nil {
		return nil, fmt.Errorf("skins: %s: art data without its package's folder", s.Name)
	}
	hd, err := heroDir(modelPath)
	if err != nil {
		return nil, err
	}
	skinDir := hd + "/" + a.Folder
	out := &art{modelPath: skinDir + "/models/" + a.Model, modelKey: "models!" + a.Model, icons: map[string]string{}}
	raw, err := hero.read(modelPath)
	if err != nil {
		return nil, err
	}
	tree, err := bmdl.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", modelPath, err)
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	if model == nil {
		return nil, fmt.Errorf("skins: %s has no model", modelPath)
	}
	var dm *bmdl.Model // the decoded model, for the regions (SKIN2e)
	picked := make([]int, len(a.Regions))
	if len(a.Regions) > 0 {
		if dm, err = bmdl.Decode(raw); err != nil {
			return nil, fmt.Errorf("skins: %s: %w", modelPath, err)
		}
	}
	mats, _ := model.F["materials"].([]*bmdl.Node)
	done := map[string]bool{}
	dropped := map[string]bool{} // the drops used (SKINPKG1)
	needRef := false
	for _, r := range a.Regions {
		needRef = needRef || r.Texels != nil
	}
	for mi, m := range mats {
		texs, _ := m.F["textures"].([]*bmdl.Node)
		var ref *Ref // the material's shipped diffuse map, for the regions' texel tests (SKIN2f)
		if needRef {
			if ref, err = diffuseRef(hero, texs); err != nil {
				return nil, err
			}
		}
		shipped := map[string]string{} // a texture's file name (lower case) -> its shipped path, before any move
		for _, t := range texs {
			p, _ := t.F["path"].(string)
			shipped[strings.ToLower(path.Base(p))] = p
		}
		for _, t := range texs {
			p, _ := t.F["path"].(string)
			np, ok := moveTo(p, hd, skinDir)
			if !ok {
				continue
			}
			t.F["path"] = np
			t.F["path_hash"] = bmdl.FNV1(np)
			if done[strings.ToLower(np)] {
				continue
			}
			done[strings.ToLower(np)] = true
			src, err := hero.read(p)
			if err != nil {
				return nil, err
			}
			slot, _ := t.F["slot"].(string)
			var b []byte
			pt, spec := paintFor(a.Paint, p)
			drop := dropFor(a.Drops, p)
			switch {
			case drop != nil: // SKINPKG1: the package's own picture over the shipped one
				if pt != nil {
					return nil, fmt.Errorf("skins: %s is both painted (%s) and dropped in (%s)", p, pt.Recipe, drop.File)
				}
				dropped[strings.ToLower(drop.Texture)] = true
				b, err = applyDrop(a.FS, *drop, src)
			case pt != nil && slot != "normalMap": // SKIN5a: painted from our own data
				if !spec { // SKIN5c: the recipe's material parameters (the emission level)
					if err := paintMaterial(a.Paint, pt, m); err != nil {
						return nil, err
					}
				}
				diffuse := src
				if spec {
					dp, ok := shipped[strings.ToLower(pt.Texture)]
					if !ok {
						return nil, fmt.Errorf("skins: %s: its material has no %s", p, pt.Texture)
					}
					if diffuse, err = hero.read(dp); err != nil {
						return nil, err
					}
				}
				b, err = paintDDS(a.Paint, pt, spec, src, diffuse)
			case slot == "normalMap":
				b = src
			case a.Plain && len(a.Regions) == 0 && a.Specular == (content.Recolor{}) && slot == "specularMap",
				a.Plain && len(a.Regions) == 0 && a.Diffuse == (content.Recolor{}) && slot != "specularMap":
				b = src // SKINPKG1: no recolour given, the shipped bytes
			case slot == "specularMap":
				b, err = recolorDDS(src, a.Specular, regionPass(dm, mi, a.Regions, picked, true, ref))
			default:
				b, err = recolorDDS(src, a.Diffuse, regionPass(dm, mi, a.Regions, picked, false, ref))
			}
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", p, err)
			}
			out.files = append(out.files, snap.File{Name: np, Data: b})
		}
	}
	for _, d := range a.Drops {
		if !dropped[strings.ToLower(d.Texture)] {
			return nil, fmt.Errorf("skins: %s names %s, which the model doesn't draw from its hero folder", d.File, d.Texture)
		}
	}
	for k, r := range a.Regions {
		if picked[k] == 0 {
			return nil, fmt.Errorf("skins: region %q picks no triangle of %s", r.Name, modelPath)
		}
	}
	if a.Parts != "" { // SKIN5b: our own pieces, a mesh, part and material more
		if dm == nil {
			if dm, err = bmdl.Decode(raw); err != nil {
				return nil, fmt.Errorf("skins: %s: %w", modelPath, err)
			}
		}
		files, err := addParts(tree, dm, hero, a.FS, a.Parts, skinDir)
		if err != nil {
			return nil, err
		}
		out.files = append(out.files, files...)
	}
	mb, err := bmdl.Write(tree)
	if err != nil {
		return nil, fmt.Errorf("skins: %s: %w", out.modelPath, err)
	}
	out.files = append(out.files, snap.File{Name: out.modelPath, Data: mb})
	iconRecolor := a.Diffuse
	if a.Icons != nil { // SKINB: the icons' own recolour
		iconRecolor = *a.Icons
	}
	for _, p := range icons {
		np, ok := moveTo(p, hd, skinDir)
		if !ok || out.icons[strings.ToLower(p)] != "" {
			continue
		}
		src, err := hero.read(p)
		if err != nil {
			return nil, err
		}
		var b []byte
		if a.Card != "" { // SKINPKG1: the package's card.png (SKIN7's pictures of the skin from the game)
			b, err = packageCard(a.FS, a.Card, src)
		} else if pt, _ := paintFor(a.IconPaint, p); pt != nil { // SKIN5e: painted from our own masks
			b, err = paintIcon(a.IconPaint, pt, src)
		} else if a.Plain && iconRecolor == (content.Recolor{}) {
			b = src // SKINPKG1: no recolour given, the shipped card (at the skin's own path)
		} else {
			b, err = RecolorDDS(src, iconRecolor)
		}
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", p, err)
		}
		out.icons[strings.ToLower(p)] = np
		out.files = append(out.files, snap.File{Name: np, Data: b})
	}
	return out, nil
}

// RecolorDDS decodes a texture's top level, recolours it and encodes it again in its own format and mip count.
func RecolorDDS(raw []byte, r content.Recolor) ([]byte, error) { return recolorDDS(raw, r, nil) }

// recolorDDS is RecolorDDS with a second pass (the regions, SKIN2e) on the recoloured pixels before the encoding.
func recolorDDS(raw []byte, r content.Recolor, post func(w, h int, px []byte) error) ([]byte, error) {
	in, err := dds.ReadInfo(raw)
	if err != nil {
		return nil, err
	}
	w, h, px, err := dds.Decode(raw)
	if err != nil {
		return nil, err
	}
	RecolorPixels(px, r)
	if post != nil {
		if err := post(w, h, px); err != nil {
			return nil, err
		}
	}
	return dds.Encode(w, h, px, in.Format, in.Mips)
}

// diffuseRef decodes a material's shipped diffuse map (its "diffuseMap" texture, before any path is moved); nil when
// it has none.
func diffuseRef(hero *heroArchive, texs []*bmdl.Node) (*Ref, error) {
	for _, t := range texs {
		if slot, _ := t.F["slot"].(string); slot != "diffuseMap" {
			continue
		}
		p, _ := t.F["path"].(string)
		src, err := hero.read(p)
		if err != nil {
			return nil, err
		}
		w, h, px, err := dds.Decode(src)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", p, err)
		}
		return &Ref{W: w, H: h, Px: px}, nil
	}
	return nil, nil
}

// regionPass is the regions' pass for a texture of material mat (nil without regions): each region's mask at the
// texture's size, its diffuse or specular ramp applied inside it; picked counts each region's triangles. ref is the
// material's shipped diffuse map (nil without texel tests).
func regionPass(dm *bmdl.Model, mat int, regions []content.RegionRecolor, picked []int, spec bool, ref *Ref) func(int, int, []byte) error {
	if dm == nil || len(regions) == 0 {
		return nil
	}
	return func(w, h int, px []byte) error {
		for k, r := range regions {
			mk, err := RegionMask(dm, mat, w, h, r, ref)
			if err != nil {
				return err
			}
			if mk.Triangles == 0 {
				continue
			}
			picked[k] += mk.Triangles
			rp := r.Diffuse
			if spec {
				rp = r.Specular
			}
			ApplyRamp(px, mk, rp)
		}
		return nil
	}
}

// RecolorPixels applies r to RGBA pixels in place (content.Recolor).
func RecolorPixels(px []byte, r content.Recolor) {
	for i := 0; i+3 < len(px); i += 4 {
		R, G, B := float64(px[i])/255, float64(px[i+1])/255, float64(px[i+2])/255
		h, s, v := rgbToHSV(R, G, B)
		w := hueWeight(h, r) * ramp(s*v, r.Chroma[0], r.Chroma[1])
		if w <= 0 {
			continue
		}
		t := (math.Min(math.Max(h, r.Hue[0]), r.Hue[1]) - r.Hue[0]) / (r.Hue[1] - r.Hue[0])
		nh := r.To[0] + t*(r.To[1]-r.To[0])
		ns := math.Min(1, s*r.SatScale+r.SatAdd)
		nv := v
		if r.Lift != 1 && r.Lift > 0 {
			nv = 1 - math.Pow(1-v, r.Lift)
		}
		nr, ng, nb := hsvToRGB(math.Mod(nh+360, 360), ns, nv)
		px[i] = mix(px[i], nr, w)
		px[i+1] = mix(px[i+1], ng, w)
		px[i+2] = mix(px[i+2], nb, w)
	}
}

// hueWeight is 1 inside the window, falling linearly to 0 over Feather degrees outside it (around the circle).
func hueWeight(h float64, r content.Recolor) float64 {
	d := 0.0
	switch {
	case h >= r.Hue[0] && h <= r.Hue[1]:
		return 1
	case h < r.Hue[0]:
		d = math.Min(r.Hue[0]-h, h+360-r.Hue[1])
	default:
		d = math.Min(h-r.Hue[1], r.Hue[0]+360-h)
	}
	if r.Feather <= 0 || d >= r.Feather {
		return 0
	}
	return 1 - d/r.Feather
}

func ramp(x, lo, hi float64) float64 {
	switch {
	case x <= lo:
		return 0
	case x >= hi:
		return 1
	}
	return (x - lo) / (hi - lo)
}

func mix(old byte, nw, w float64) byte {
	x := float64(old)/255*(1-w) + nw*w
	return byte(math.Round(math.Min(1, math.Max(0, x)) * 255))
}

// rgbToHSV: hue in degrees [0, 360), saturation and value in [0, 1].
func rgbToHSV(r, g, b float64) (h, s, v float64) {
	mx := math.Max(r, math.Max(g, b))
	mn := math.Min(r, math.Min(g, b))
	v = mx
	if mx <= 0 {
		return 0, 0, 0
	}
	c := mx - mn
	s = c / mx
	if c == 0 {
		return 0, s, v
	}
	switch mx {
	case r:
		h = math.Mod((g-b)/c, 6)
	case g:
		h = (b-r)/c + 2
	default:
		h = (r-g)/c + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, v
}

func hsvToRGB(h, s, v float64) (r, g, b float64) {
	c := v * s
	hp := h / 60
	x := c * (1 - math.Abs(math.Mod(hp, 2)-1))
	switch {
	case hp < 1:
		r, g, b = c, x, 0
	case hp < 2:
		r, g, b = x, c, 0
	case hp < 3:
		r, g, b = 0, c, x
	case hp < 4:
		r, g, b = 0, x, c
	case hp < 5:
		r, g, b = x, 0, c
	default:
		r, g, b = c, 0, x
	}
	m := v - c
	return r + m, g + m, b + m
}
