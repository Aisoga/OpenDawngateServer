package skins

// SKINFX: a skin's ability effects recoloured by a mapping (content.LookMap, content.FxMap), the rule form of
// effects.json compiled by setup/skinc. The copies are SKIN2h's fire copies (fire.go: every effect, particle, spawner,
// ribbon and model component an effect reaches, appended, nothing shipped moved, every index checked), with the fire
// colours replaced by the body's hue windows (content.Recolor) and an optional smoke colour. A map is a look after the
// three dark styles: look nStyles+k is Fire.Maps[k], its textures' copies are named by the compiler (FxFile.Copy), its
// models' copies <Hero>/<Art.Folder>/models/fx<k>_<name>, their textures' copies fx<k>_<name> beside them.
//
// What is rewritten, by component type (the allow-list, as fire.go): particles (type 1: the colour curve, the texture
// or material), spawners (2: the tint; what they spawn by its type, SKIN2j: an effect or a copied type is the copy,
// any other type shared with its index), ribbons (14: three colour curves, the texture), models (49: the path, when
// the model is copied), nested effects (0). Every other type (lights 0xA, sounds, decals, type 3, ...) stays shared,
// drawn as the default draws it.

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

// FxModel is the path of a map's model copy.
func FxModel(s content.CustomSkin, k int, p string) string {
	return fmt.Sprintf("%s/models/fx%d_%s", fireDir(s), k, path.Base(p))
}

// FxTextureName is the copy path the compiler gives a map's texture: fx<k>_<name> in the skin's textures folder, with
// the path's FNV-1 before the extension when another texture of the map has the same file name (unique: the names
// of all paths, lower case, are taken).
func FxTextureName(s content.CustomSkin, k int, p string, taken map[string]bool) string {
	base := path.Base(p)
	np := fmt.Sprintf("%s/textures/fx%d_%s", fireDir(s), k, base)
	if taken[strings.ToLower(np)] {
		ext := path.Ext(base)
		np = fmt.Sprintf("%s/textures/fx%d_%s_%08x%s", fireDir(s), k, strings.TrimSuffix(base, ext), bmdl.FNV1(p), ext)
	}
	taken[strings.ToLower(np)] = true
	return np
}

// mapKey is a curve key of a map look: with the map's smoke, a key below Smoke.Below of a component that draws dark
// becomes the smoke colour (whatever its hue, also a black one); any other key takes the hue windows (mapColor).
func mapKey(c [3]float64, m content.FxMap, smoke bool) [3]float64 {
	if sm := m.Smoke; sm != nil && smoke && sm.Below > 0 {
		if _, _, v := hsv(c); v < sm.Below {
			x := math.Max(0, v) / sm.Below
			return rgb(sm.Hue, sm.Sat, sm.Value[0]+x*(sm.Value[1]-sm.Value[0]))
		}
	}
	return mapColor(c, m.Recolor)
}

// mapColor is a colour (RGB; a curve key may pass 1) under the hue windows: the window of the largest weight (its hue
// weight times the rise of the chroma, saturation times value capped at 1, from Chroma[0] to Chroma[1]) moves the hue
// linearly onto To, sets the saturation to s*SatScale+SatAdd (0..1) and lifts the value (1-(1-v)^Lift, a value past 1
// scaled with it), blended with the original by the weight: RecolorPixels' rule per window. Greys, whites and blacks
// (no chroma) stay.
func mapColor(c [3]float64, rules []content.Recolor) [3]float64 {
	h, s, v := hsv(c)
	if v <= 0 || s <= 0 {
		return c
	}
	vv := math.Min(v, 1)
	best, w := -1, 0.0
	for i, r := range rules {
		if x := hueWeight(h, r) * ramp(s*vv, r.Chroma[0], r.Chroma[1]); x > w {
			best, w = i, x
		}
	}
	if best < 0 {
		return c
	}
	r := rules[best]
	t := 0.0
	if r.Hue[1] > r.Hue[0] {
		t = (math.Min(math.Max(h, r.Hue[0]), r.Hue[1]) - r.Hue[0]) / (r.Hue[1] - r.Hue[0])
	}
	nh := r.To[0] + t*(r.To[1]-r.To[0])
	ns := math.Max(0, math.Min(1, s*r.SatScale+r.SatAdd))
	nv := v
	if r.Lift != 1 && r.Lift > 0 {
		nv = v * (1 - math.Pow(1-vv, r.Lift)) / vv
	}
	n := rgb(nh, ns, nv)
	for i := range n {
		n[i] = c[i] + w*(n[i]-c[i])
	}
	return n
}

// mapPixels recolours RGBA pixels in place by the hue windows; it reports whether any changed. Alpha stays.
func mapPixels(px []byte, rules []content.Recolor) bool {
	changed := false
	for i := 0; i+3 < len(px); i += 4 {
		c := [3]float64{float64(px[i]) / 255, float64(px[i+1]) / 255, float64(px[i+2]) / 255}
		n := mapColor(c, rules)
		if n == c {
			continue
		}
		for k := range n {
			b := byte(math.Round(math.Max(0, math.Min(1, n[k])) * 255))
			if b != px[i+k] {
				changed = true
			}
			px[i+k] = b
		}
	}
	return changed
}

// mapDDS is a texture recoloured by a map's windows, or with the map's drop for it laid over it, encoded again in
// its own format and mip count; changed is false when neither changes a texel (the texture is then not copied).
func mapDDS(raw []byte, m content.FxMap, p string) (out []byte, changed bool, err error) {
	if d := mapDrop(m, p); d != nil {
		out, err = applyDrop(m.FS, *d, raw)
		return out, err == nil, err
	}
	if NeverRecolor(p) {
		return nil, false, nil
	}
	in, err := dds.ReadInfo(raw)
	if err != nil {
		return nil, false, err
	}
	w, h, px, err := dds.Decode(raw)
	if err != nil {
		return nil, false, err
	}
	if !mapPixels(px, m.Recolor) {
		return nil, false, nil
	}
	out, err = dds.Encode(w, h, px, in.Format, in.Mips)
	return out, true, err
}

// NeverRecolor says a texture is not a colour picture, so a mapping never recolours it (a drop may still replace
// it): a normal map, by its file name ("normal" in it, or ending _n / _nrm).
func NeverRecolor(p string) bool {
	base := strings.ToLower(strings.TrimSuffix(path.Base(p), path.Ext(p)))
	return strings.Contains(base, "normal") || strings.HasSuffix(base, "_n") || strings.HasSuffix(base, "_nrm")
}

// mapDrop is the map's drop for a texture path (case-insensitive), or nil.
func mapDrop(m content.FxMap, p string) *content.TextureDrop {
	for i := range m.Drops {
		if strings.EqualFold(m.Drops[i].Texture, p) {
			return &m.Drops[i]
		}
	}
	return nil
}

// MapChanges says whether a map changes a texture (its windows change a texel, or a drop replaces it): the textures a
// map lists (the compiler's plan) are exactly those, so the effects and the art agree on which copies exist. A texture
// in a format the codec doesn't read (uncompressed but not A8R8G8B8: luminance or alpha masks) is not changed.
func MapChanges(raw []byte, m content.FxMap, p string) (bool, error) {
	if mapDrop(m, p) != nil {
		return true, nil
	}
	if NeverRecolor(p) {
		return false, nil
	}
	_, _, px, err := dds.Decode(raw)
	if err != nil {
		if strings.Contains(err.Error(), "unsupported format") {
			return false, nil // a format the codec doesn't read (L8, A8, ...: grey masks): drawn as shipped
		}
		return false, err
	}
	return mapPixels(px, m.Recolor), nil
}

// mapLooks are the maps' swaps (fireMaps' for the dark styles): per map, texture key -> its copy's key (FxFile.Copy)
// and model path (lower case) -> its copy's path.
func mapLooks(s content.CustomSkin) ([]map[uint64]uint64, []map[string]string, error) {
	var texs []map[uint64]uint64
	var models []map[string]string
	seen := map[string]string{}
	for k, m := range s.Fire.Maps {
		tex, mod := map[uint64]uint64{}, map[string]string{}
		for _, f := range m.Textures {
			if f.Copy == "" {
				return nil, nil, fmt.Errorf("skins: map %d's texture %s has no copy's name", k, f.Path)
			}
			if o, ok := seen[strings.ToLower(f.Copy)]; ok {
				return nil, nil, fmt.Errorf("skins: %s and %s both copy to %s", o, f.Path, f.Copy)
			}
			seen[strings.ToLower(f.Copy)] = f.Path
			tex[uint64(bmdl.FNV1(f.Path))] = uint64(bmdl.FNV1(f.Copy))
		}
		for _, p := range m.Models {
			np := FxModel(s, k, p)
			if len(np) >= modelPathSize {
				return nil, nil, fmt.Errorf("skins: %s is longer than a model component's %d bytes", np, modelPathSize-1)
			}
			mod[strings.ToLower(p)] = np
		}
		texs, models = append(texs, tex), append(models, mod)
	}
	return texs, models, nil
}

// mapArt are a skin's map files: each map's texture copies (FxFile.Copy) and model copies, each model's textures
// below the hero's folder recoloured into the skin's folder (fx<k>_<name>; a texture the skin's Art made at the same
// moved path is taken from the Art, as fireArt does; a texture the map doesn't change keeps its path).
func mapArt(s content.CustomSkin, hero *heroArchive, archive func(string) ([]byte, error), artFiles []snap.File) ([]snap.File, error) {
	if _, _, err := mapLooks(s); err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, f := range artFiles {
		have[strings.ToLower(f.Name)] = true
	}
	archives := map[string]*heroArchive{strings.ToLower(s.Art.Archive): hero}
	open := func(name string) (*heroArchive, error) {
		if a, ok := archives[strings.ToLower(name)]; ok {
			return a, nil
		}
		raw, err := archive(name)
		if err != nil {
			return nil, err
		}
		a, err := openHero(raw)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", name, err)
		}
		archives[strings.ToLower(name)] = a
		return a, nil
	}
	var out []snap.File
	skinDir := fireDir(s)
	for k, m := range s.Fire.Maps {
		made := map[string]string{} // a source path (lower case) -> its copy in this map
		taken := map[string]bool{}
		for _, f := range m.Textures {
			taken[strings.ToLower(f.Copy)] = true
		}
		for _, f := range m.Textures {
			a, err := open(f.Archive)
			if err != nil {
				return nil, err
			}
			src, err := a.read(f.Path)
			if err != nil {
				return nil, err
			}
			b, changed, err := mapDDS(src, m, f.Path)
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", f.Path, err)
			}
			if !changed {
				return nil, fmt.Errorf("skins: map %d: %s has no texel the mapping changes", k, f.Path)
			}
			made[strings.ToLower(f.Path)] = f.Copy
			out = append(out, snap.File{Name: f.Copy, Data: b})
		}
		for _, mp := range m.Models {
			raw, err := hero.read(mp)
			if err != nil {
				return nil, err
			}
			tree, err := bmdl.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", mp, err)
			}
			model, _ := tree.Root.F["model"].(*bmdl.Node)
			if model == nil {
				return nil, fmt.Errorf("skins: %s has no model", mp)
			}
			mats, _ := model.F["materials"].([]*bmdl.Node)
			swapped := 0
			for _, mat := range mats {
				texs, _ := mat.F["textures"].([]*bmdl.Node)
				for _, t := range texs {
					p, _ := t.F["path"].(string)
					moved, ok := moveTo(p, s.Fire.Hero, skinDir)
					if !ok {
						continue // outside the hero's folder: kept
					}
					np := ""
					switch {
					case have[strings.ToLower(moved)]: // the Art's copy of the same file (the body's knife)
						np = moved
					case made[strings.ToLower(p)] != "":
						np = made[strings.ToLower(p)]
					default:
						src, err := hero.read(p)
						if err != nil {
							return nil, err
						}
						b, changed, err := mapDDS(src, m, p)
						if err != nil {
							return nil, fmt.Errorf("skins: %s: %w", p, err)
						}
						if !changed {
							continue // the mapping changes nothing: the shipped texture
						}
						np = FxTextureName(s, k, p, taken)
						made[strings.ToLower(p)] = np
						out = append(out, snap.File{Name: np, Data: b})
					}
					t.F["path"] = np
					t.F["path_hash"] = bmdl.FNV1(np)
					swapped++
				}
			}
			if swapped == 0 {
				return nil, fmt.Errorf("skins: map %d: %s: no texture of it changes", k, mp)
			}
			mb, err := bmdl.Write(tree)
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", mp, err)
			}
			out = append(out, snap.File{Name: FxModel(s, k, mp), Data: mb})
		}
	}
	return out, nil
}

// MapModelChanges says whether map k copies a model of the hero archive (heroRaw): mapArt's rule, so the plan and the
// art agree. A texture of it below the hero's folder counts when the skin's Art has a copy at the same moved path (one
// of the base model's textures, basePaths) or the map changes it; n is how many new texture copies it takes.
func MapModelChanges(s content.CustomSkin, m content.FxMap, heroRaw []byte, modelPath string, basePaths []string) (changes bool, n int, err error) {
	hero, err := openHero(heroRaw)
	if err != nil {
		return false, 0, err
	}
	raw, err := hero.read(modelPath)
	if err != nil {
		return false, 0, err
	}
	texs, err := ModelTextures(raw)
	if err != nil {
		return false, 0, err
	}
	skinDir := fireDir(s)
	have := map[string]bool{}
	for _, p := range basePaths {
		if moved, ok := moveTo(p, s.Fire.Hero, skinDir); ok {
			have[strings.ToLower(moved)] = true
		}
	}
	for _, p := range texs {
		moved, ok := moveTo(p, s.Fire.Hero, skinDir)
		if !ok {
			continue
		}
		if have[strings.ToLower(moved)] {
			changes = true
			continue
		}
		src, err := hero.read(p)
		if err != nil {
			return false, 0, err
		}
		c, err := MapChanges(src, m, p)
		if err != nil {
			return false, 0, fmt.Errorf("%s: %w", p, err)
		}
		if c {
			changes = true
			n++
		}
	}
	return changes, n, nil
}

// ModelTextures are the texture paths a model's materials name.
func ModelTextures(raw []byte) ([]string, error) {
	tree, err := bmdl.Parse(raw)
	if err != nil {
		return nil, err
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	if model == nil {
		return nil, fmt.Errorf("skins: no model")
	}
	var out []string
	mats, _ := model.F["materials"].([]*bmdl.Node)
	for _, mat := range mats {
		texs, _ := mat.F["textures"].([]*bmdl.Node)
		for _, t := range texs {
			if p, _ := t.F["path"].(string); p != "" {
				out = append(out, p)
			}
		}
	}
	return out, nil
}
