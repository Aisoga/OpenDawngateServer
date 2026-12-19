package skins

// SKIN2h: a skin's abilities in fire colours (content.LookFire, content.SkinFire). An ability's effect is a tree: its
// blocks name particles (type 1), nested effects (type 0), spawners (type 2: a component that spawns another effect of
// the directory, its +0x10C, tinted by its colour curve), ribbons (type 14) and models (type 49, "labsModel": a .bmdl
// by path). Kindra's purple sits in the particles' and ribbons' colour curves, in the spawners' tints (her basic
// swipes are a white model tinted purple), in a few textures (the W's spinning knives, the bubbles, the Q's ring) and
// in her swipe models' textures. So a fire copy of an effect is the whole tree copied: every effect, particle,
// spawner, ribbon and (for the models of SkinFire.Models) model component it reaches, appended to its section with
// its colour curves recoloured (FireRecolor), the copies' indexes rewritten, a texture of SkinFire.Textures swapped
// for its recoloured copy (a material naming one copied with a new id), a model swapped for its copy; then the new
// names exported. Shapes, sizes, timing and bones are the copied bytes. Nothing shipped moves (SKIN2h).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/snap"
)

// FireEffect is one effect a skin's LookFire events draw: a fire copy of the effect From (the base def's, or the
// alias's Donor), exported as Name, its dark keys in the style Dark (styleCharcoal, styleRedFlame, SKIN2k, or
// styleSteam, SKIN6), its particles' rates times Rate (0: as shipped).
type FireEffect struct {
	From, Name string
	Dark       int
	Rate       float64
}

// The dark keys' styles of a fire copy (content.DarkCharcoal, content.DarkRedFlame, SKIN2k; content.DarkSteam, SKIN6).
const (
	styleCharcoal = iota
	styleRedFlame
	styleSteam
	nStyles
)

// darkStyle is a SkinEvent.Dark's style.
func darkStyle(s string) (int, error) {
	switch s {
	case "", content.DarkCharcoal:
		return styleCharcoal, nil
	case content.DarkRedFlame:
		return styleRedFlame, nil
	case content.DarkSteam:
		return styleSteam, nil
	}
	return 0, fmt.Errorf("skins: dark style %q (want %q, %q or %q)", s, content.DarkCharcoal, content.DarkRedFlame, content.DarkSteam)
}

// FireEffects are a skin's fire effects, each name once (several events may name one effect; a name with two
// sources or two dark styles is refused).
func FireEffects(s content.CustomSkin) ([]FireEffect, error) {
	var out []FireEffect
	from := map[string]FireEffect{}
	for _, ev := range s.Events {
		if ev.Look != content.LookFire && ev.Look != content.LookMap {
			continue
		}
		if s.Fire == nil || s.Art == nil {
			return nil, fmt.Errorf("skins: %s: look %q without the skin's Fire and Art", ev.Def, ev.Look)
		}
		dark, err := darkStyle(ev.Dark)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", ev.Def, err)
		}
		if ev.Look == content.LookMap && ev.Dark != "" {
			return nil, fmt.Errorf("skins: %s: a map event has no dark style", ev.Def)
		}
		for _, a := range ev.Effects {
			if ev.Look == content.LookMap { // SKINFX: the look nStyles+k is Fire.Maps[k]
				if a.Map < 0 || a.Map >= len(s.Fire.Maps) {
					return nil, fmt.Errorf("skins: %s: map %d of %d", a.Name, a.Map, len(s.Fire.Maps))
				}
				dark = nStyles + a.Map
			}
			k := strings.ToLower(a.Name)
			src := a.From
			if a.Donor != "" { // SKIN6: a fire copy of a shipped donor effect instead of the base def's own
				src = a.Donor
			}
			if a.Rate < 0 {
				return nil, fmt.Errorf("skins: fire effect %s: rate %v", a.Name, a.Rate)
			}
			if f, ok := from[k]; ok {
				if !strings.EqualFold(f.From, src) {
					return nil, fmt.Errorf("skins: fire effect %s is a copy of %s and of %s", a.Name, f.From, src)
				}
				if f.Dark != dark {
					return nil, fmt.Errorf("skins: fire effect %s has two dark styles", a.Name)
				}
				if f.Rate != a.Rate {
					return nil, fmt.Errorf("skins: fire effect %s has two rates", a.Name)
				}
				continue
			}
			f := FireEffect{From: src, Name: a.Name, Dark: dark, Rate: a.Rate}
			from[k] = f
			out = append(out, f)
		}
	}
	return out, nil
}

func fireCount(skins []content.CustomSkin) int {
	n := 0
	for _, s := range skins {
		f, _ := FireEffects(s)
		n += len(f)
	}
	return n
}

// fireDir is the skin's folder, where its fire textures and models go (the skin cache loads it with the skin).
func fireDir(s content.CustomSkin) string { return s.Fire.Hero + "/" + s.Art.Folder }

// FireTexture is the path of a texture's fire copy, RedFlameTexture its red-flame copy's (SKIN2k), FireModel a
// model's.
func FireTexture(s content.CustomSkin, p string) string {
	return fireDir(s) + "/textures/fire_" + path.Base(p)
}
func RedFlameTexture(s content.CustomSkin, p string) string {
	return fireDir(s) + "/textures/redflame_" + path.Base(p)
}
func FireModel(s content.CustomSkin, p string) string {
	return fireDir(s) + "/models/fire_" + path.Base(p)
}

// fireMaps are the swaps the copies make: per dark style texture key (FNV-1 of the lower-cased path) -> the copy's
// key (a red-flame copy draws a texture's red-flame copy where SkinFire.RedFlameTextures has one, else its fire
// copy), model path (lower case) -> the copy's path (the same in both styles).
func fireMaps(s content.CustomSkin) ([nStyles]map[uint64]uint64, map[string]string, error) {
	var texs [nStyles]map[uint64]uint64
	tex, models := map[uint64]uint64{}, map[string]string{}
	seen := map[string]string{}
	add := func(p, np string) error {
		if o, ok := seen[strings.ToLower(np)]; ok && !strings.EqualFold(o, p) {
			return fmt.Errorf("skins: %s and %s both copy to %s", o, p, np)
		}
		seen[strings.ToLower(np)] = p
		return nil
	}
	for _, f := range s.Fire.Textures {
		np := FireTexture(s, f.Path)
		if err := add(f.Path, np); err != nil {
			return texs, nil, err
		}
		tex[uint64(bmdl.FNV1(f.Path))] = uint64(bmdl.FNV1(np))
	}
	for _, m := range s.Fire.Models {
		np := FireModel(s, m)
		if err := add(m, np); err != nil {
			return texs, nil, err
		}
		if len(np) >= modelPathSize {
			return texs, nil, fmt.Errorf("skins: %s is longer than a model component's %d bytes", np, modelPathSize-1)
		}
		models[strings.ToLower(m)] = np
	}
	texs[styleCharcoal] = tex
	red := map[uint64]uint64{}
	for k, v := range tex {
		red[k] = v
	}
	for _, p := range s.Fire.RedFlameTextures {
		k := uint64(bmdl.FNV1(p))
		if _, ok := tex[k]; !ok {
			return texs, nil, fmt.Errorf("skins: red-flame texture %s is not one of the fire textures", p)
		}
		np := RedFlameTexture(s, p)
		if err := add(p, np); err != nil {
			return texs, nil, err
		}
		red[k] = uint64(bmdl.FNV1(np))
	}
	only, err := redFlameOnly(s)
	if err != nil {
		return texs, nil, err
	}
	for k := range only { // SKIN2l: no charcoal copy of these (a charcoal effect drawing one is refused)
		delete(tex, k)
	}
	texs[styleRedFlame] = red
	texs[styleSteam] = tex // SKIN6: a steam copy draws the charcoal copies (only its curves' dark keys differ)
	return texs, models, nil
}

// redFlameOnly are the keys of SkinFire.RedFlameOnly (SKIN2l), each one of RedFlameTextures.
func redFlameOnly(s content.CustomSkin) (map[uint64]bool, error) {
	only := map[uint64]bool{}
	for _, p := range s.Fire.RedFlameOnly {
		in := false
		for _, rp := range s.Fire.RedFlameTextures {
			in = in || strings.EqualFold(rp, p)
		}
		if !in {
			return nil, fmt.Errorf("skins: red-flame-only texture %s is not one of the red-flame textures", p)
		}
		only[uint64(bmdl.FNV1(p))] = true
	}
	return only, nil
}

// modelStyle is the dark style of a skin's fire models' textures (SkinFire.ModelDark, SKIN2l).
func modelStyle(s content.CustomSkin) (int, error) { return darkStyle(s.Fire.ModelDark) }

// fireTextureCopy is the path of a texture's copy in a dark style.
func fireTextureCopy(s content.CustomSkin, p string, style int) string {
	if style == styleRedFlame {
		return RedFlameTexture(s, p)
	}
	return FireTexture(s, p)
}

// fireHue is the hue the stops give for value v (linear between them, clamped at the ends).
func fireHue(v float64, rc content.FireRecolor) float64 {
	st := rc.Stops
	if len(st) == 0 {
		return 0
	}
	if v <= st[0].V {
		return st[0].Hue
	}
	for i := 1; i < len(st); i++ {
		if v <= st[i].V {
			t := (v - st[i-1].V) / (st[i].V - st[i-1].V)
			return st[i-1].Hue + t*(st[i].Hue-st[i-1].Hue)
		}
	}
	return st[len(st)-1].Hue
}

// fireWeight is 1 for a hue inside the window, falling linearly to 0 over Feather degrees outside it (around the
// circle).
func fireWeight(h float64, rc content.FireRecolor) float64 {
	if h >= rc.Hue[0] && h <= rc.Hue[1] || h+360 >= rc.Hue[0] && h+360 <= rc.Hue[1] { // Hue[1] past 360 wraps (SKIN6)
		return 1
	}
	dist := func(a, b float64) float64 {
		d := math.Mod(math.Abs(a-b), 360)
		return math.Min(d, 360-d)
	}
	d := math.Min(dist(h, rc.Hue[0]), dist(h, rc.Hue[1]))
	if rc.Feather <= 0 || d >= rc.Feather {
		return 0
	}
	return 1 - d/rc.Feather
}

// fireColor is one colour (RGB, a curve key may exceed 1) in fire colours: a saturated colour in the window gets the
// hue of its value, its saturation and value kept; weight blends it with the original (greys, whites, blacks and the
// colours outside the window stay).
func fireColor(c [3]float64, rc content.FireRecolor, weight float64) [3]float64 {
	h, s, v := hsv(c)
	if s < 0.05 || v <= 0 {
		return c
	}
	return fireColorAll(c, rc, weight*fireWeight(h, rc))
}

// fireColorAll is fireColor without the hue window (weight w): the palettes take it for every texel (fix round 3,
// so a shipped olive or tan band turns fire too).
func fireColorAll(c [3]float64, rc content.FireRecolor, w float64) [3]float64 {
	_, s, v := hsv(c)
	if s < 0.05 || v <= 0 || w <= 0 {
		return c
	}
	ns := s
	if rc.MinSat > 0 && s >= rc.PaleSat { // saturated or near-white, never the tan, beige or khaki between (round 3)
		ns = math.Max(s, rc.MinSat)
	}
	t := 1.0
	if rc.Dark[1] > 0 {
		t = ramp(v, rc.Dark[0], rc.Dark[1])
		ns *= rc.DarkSat + (1-rc.DarkSat)*t // dark keys: charcoal smoke with a warm hint (fix round 2)
	}
	n := rgb(fireHue(math.Min(v, 1), rc), ns, v)
	if rc.Dark[1] > 0 { // a dark key keeps the original's luminance, so a dark purple stays as faint (fix round 1)
		if lo, ln := luma(c), luma(n); ln > lo && ln > 0 {
			f := lo / ln
			k := f + (1-f)*t
			for i := range n {
				n[i] *= k
			}
		}
	}
	for i := range n {
		n[i] = c[i] + w*(n[i]-c[i])
	}
	return n
}

// redFlameColor is a colour of a red-flame copy (SKIN2k, content.FireRedFlame): below Dark[1] a saturated red of any
// input hue, smoke (a key of a component that draws dark) lifted to RedFlame.Value, light (additive keys, texels,
// palette entries) at its own value; from Dark[1] up the fire colour without the charcoal rule (no blend between: a
// bright red blended into a grey or an olive the hue window leaves is a pink-brown or khaki). all is fireColorAll's (a
// palette entry: no hue window); w the weight (a texel's chroma).
func redFlameColor(c [3]float64, rc content.FireRecolor, w float64, smoke, all bool) [3]float64 {
	plain := rc
	plain.Dark, plain.DarkSat = [2]float64{}, 0
	f := fireColor(c, plain, w)
	if all {
		f = fireColorAll(c, plain, w)
	}
	_, _, v := hsv(c)
	d1 := rc.Dark[1]
	if d1 <= 0 || v >= d1 || w <= 0 {
		return f
	}
	rf := rc.RedFlame
	x := math.Max(0, v) / d1
	nv := v
	if smoke {
		nv = rf.Value[0] + x*(rf.Value[1]-rf.Value[0])
	}
	n := rgb(rf.Hue[0]+x*(rf.Hue[1]-rf.Hue[0]), rf.Sat, nv)
	for i := range n {
		n[i] = c[i] + w*(n[i]-c[i])
	}
	return n
}

// steamColor is a curve key of a steam copy (SKIN6, content.FireSteam): a key below Dark[1] of a component that draws
// dark (smoke: an alpha-blended particle or ribbon, a spawner's tint), whatever its hue and also a black one, becomes
// a light warm grey, Steam.Value[0] at value 0 to Value[1] at Dark[1], so a black smoke turns into steam; any other key
// is the charcoal style's (a dark additive key stays a faint near-neutral light, a bright one takes the fire colour).
func steamColor(c [3]float64, rc content.FireRecolor, smoke bool) [3]float64 {
	_, _, v := hsv(c)
	d1 := rc.Dark[1]
	if !smoke || d1 <= 0 || v >= d1 {
		return fireKey(c, rc)
	}
	st := rc.Steam
	x := math.Max(0, v) / d1
	return rgb(st.Hue, st.Sat, st.Value[0]+x*(st.Value[1]-st.Value[0]))
}

// styledKey is a curve key's colour in a dark style; smoke says the key's component draws dark.
func styledKey(c [3]float64, rc content.FireRecolor, style int, smoke bool) [3]float64 {
	switch style {
	case styleRedFlame:
		return redFlameColor(c, rc, 1, smoke, false)
	case styleSteam:
		return steamColor(c, rc, smoke)
	}
	return fireKey(c, rc)
}

// luma is a colour's Rec. 709 luminance.
func luma(c [3]float64) float64 { return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2] }

// fireKey recolours one curve key.
func fireKey(c [3]float64, rc content.FireRecolor) [3]float64 { return fireColor(c, rc, 1) }

// FirePixels recolours RGBA pixels in place; it reports whether any changed. A texel's weight also rises with its
// chroma (FireRecolor.Chroma).
func FirePixels(px []byte, rc content.FireRecolor) bool {
	return firePixels(px, rc, false, styleCharcoal)
}

// firePixels is FirePixels; with palette every texel with any chroma is recoloured whatever its hue (a 256 x 1
// gradient a material maps its texture through, fix round 3); in the red-flame style a dark texel of any hue becomes
// a red of its own value (redFlameColor's light; SKIN2k).
func firePixels(px []byte, rc content.FireRecolor, palette bool, style int) bool {
	changed := false
	for i := 0; i+3 < len(px); i += 4 {
		c := [3]float64{float64(px[i]) / 255, float64(px[i+1]) / 255, float64(px[i+2]) / 255}
		mx, mn := math.Max(c[0], math.Max(c[1], c[2])), math.Min(c[0], math.Min(c[1], c[2]))
		w := ramp(mx-mn, rc.Chroma[0], rc.Chroma[1])
		if palette && mx-mn >= 0.02 { // a palette's entries in full (no blend of the old and new hue, fix round 3)
			w = 1
		}
		if w <= 0 {
			continue
		}
		n := fireColor(c, rc, w)
		switch {
		case style == styleRedFlame:
			n = redFlameColor(c, rc, w, false, palette)
		case palette:
			n = fireColorAll(c, rc, w)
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

// fireDDS is a texture recoloured (FirePixels) and encoded again in its own format and mip count; changed is false
// when no texel is in the window (the texture is then not copied).
func fireDDS(raw []byte, rc content.FireRecolor, style int) (out []byte, changed bool, err error) {
	return fireDDSCore(raw, rc, style, false)
}

// The leading edges on a swipe are much brighter than the trailing wisps.
// Keep the original alpha, black background, neutral masks and dim falloff.
func hotCore(px []byte) {
	for i := 0; i+3 < len(px); i += 4 {
		hi := max(px[i], px[i+1], px[i+2])
		lo := min(px[i], px[i+1], px[i+2])
		if hi <= 120 || hi-lo < 16 || px[i+3] == 0 {
			continue
		}
		v := float64(hi) / 255
		lift := .25 * ramp(v, .47, .86)
		white := .83 * ramp(v, .79, 1)
		for k := 0; k < 3; k++ {
			c := float64(px[i+k]) / 255
			c *= 1 + lift*(1-v)/v
			px[i+k] = byte(math.Round(255 * (c + (1-c)*white)))
		}
	}
}

func fireDDSCore(raw []byte, rc content.FireRecolor, style int, core bool) (out []byte, changed bool, err error) {
	in, err := dds.ReadInfo(raw)
	if err != nil {
		return nil, false, err
	}
	w, h, px, err := dds.Decode(raw)
	if err != nil {
		return nil, false, err
	}
	if !firePixels(px, rc, w == 1 || h == 1, style) { // a 256 x 1 palette: every texel (fix round 3)
		return nil, false, nil
	}
	if core && w > 1 && h > 1 {
		hotCore(px)
	}
	out, err = dds.Encode(w, h, px, in.Format, in.Mips)
	return out, true, err
}

// fireArt are a skin's fire files: the recoloured copies of SkinFire.Textures and of SkinFire.Models, each model's
// textures below the hero's folder recoloured into the skin's folder (a texture the skin's Art already made at the
// same moved path, like her knives' knife.dds, is taken from the Art; a texture the recolour doesn't change and the
// textures outside the hero's folder keep their paths). artFiles are the Art's files.
func fireArt(s content.CustomSkin, hero *heroArchive, archive func(string) ([]byte, error), artFiles []snap.File) ([]snap.File, error) {
	if _, _, err := fireMaps(s); err != nil {
		return nil, err
	}
	rc := s.Fire.Recolor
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
	only, err := redFlameOnly(s)
	if err != nil {
		return nil, err
	}
	mstyle, err := modelStyle(s)
	if err != nil {
		return nil, err
	}
	var out []snap.File
	made := map[string]bool{}
	for _, f := range s.Fire.Textures {
		a, err := open(f.Archive)
		if err != nil {
			return nil, err
		}
		src, err := a.read(f.Path)
		if err != nil {
			return nil, err
		}
		if !only[uint64(bmdl.FNV1(f.Path))] { // SKIN2l: a red-flame-only texture has no charcoal copy
			b, changed, err := fireDDS(src, rc, styleCharcoal)
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", f.Path, err)
			}
			if !changed {
				return nil, fmt.Errorf("skins: %s has no texel the fire recolour changes", f.Path)
			}
			np := FireTexture(s, f.Path)
			made[strings.ToLower(np)] = true
			out = append(out, snap.File{Name: np, Data: b})
		}
		for _, rp := range s.Fire.RedFlameTextures { // SKIN2k: its red-flame copy too
			if !strings.EqualFold(rp, f.Path) {
				continue
			}
			b, changed, err := fireDDS(src, rc, styleRedFlame)
			if err != nil || !changed {
				return nil, fmt.Errorf("skins: %s: no red-flame copy (%v)", f.Path, err)
			}
			np := RedFlameTexture(s, f.Path)
			made[strings.ToLower(np)] = true
			out = append(out, snap.File{Name: np, Data: b})
		}
	}
	skinDir := fireDir(s)
	for _, m := range s.Fire.Models {
		raw, err := hero.read(m)
		if err != nil {
			return nil, err
		}
		tree, err := bmdl.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", m, err)
		}
		model, _ := tree.Root.F["model"].(*bmdl.Node)
		if model == nil {
			return nil, fmt.Errorf("skins: %s has no model", m)
		}
		mats, _ := model.F["materials"].([]*bmdl.Node)
		swapped := 0
		for _, mat := range mats {
			texs, _ := mat.F["textures"].([]*bmdl.Node)
			for _, t := range texs {
				p, _ := t.F["path"].(string)
				moved, ok := moveTo(p, s.Fire.Hero, skinDir)
				if !ok {
					continue // outside the hero's folder (Heroes/shared/...): white masks, kept
				}
				np := ""
				switch {
				case have[strings.ToLower(moved)]: // the Art's copy of the same file (her knives)
					np = moved
				case made[strings.ToLower(fireTextureCopy(s, p, mstyle))]:
					np = fireTextureCopy(s, p, mstyle)
				default:
					src, err := hero.read(p)
					if err != nil {
						return nil, err
					}
					b, changed, err := fireDDSCore(src, rc, mstyle, s.Fire.ModelHotCore) // SKIN2l: in the models' dark style
					if err != nil {
						return nil, fmt.Errorf("skins: %s: %w", p, err)
					}
					if !changed {
						continue // grey: the shipped texture
					}
					np = fireTextureCopy(s, p, mstyle)
					made[strings.ToLower(np)] = true
					out = append(out, snap.File{Name: np, Data: b})
				}
				t.F["path"] = np
				t.F["path_hash"] = bmdl.FNV1(np)
				swapped++
			}
		}
		if swapped == 0 {
			return nil, fmt.Errorf("skins: %s: no texture of it changes colour", m)
		}
		mb, err := bmdl.Write(tree)
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", m, err)
		}
		out = append(out, snap.File{Name: FireModel(s, m), Data: mb})
	}
	return out, nil
}

// The component sections a fire copy reads record by record (besides the particles, type 1).
const (
	typeNested  = 0
	typeParts   = 1
	typeSpawner = 2
	typeRibbon  = 14
	typeModel   = 49
	// modelPathSize is a model component's path field (+0x24, 0x80 bytes, NUL-padded).
	modelPathSize = 0x80
)

// compRec is one component record: its span and the offsets of what a fire copy changes (-1: none).
type compRec struct {
	start, end int
	rate       int   // a particle's rate curve (a u32 count, then big-endian floats; -1 none)
	sizeCurve  int   // size keys of a particle, count followed by big-endian floats
	speed      int   // a particle's rate by the emitter's speed (+0x80, a big-endian float; 0 or -1 none)
	colors     []int // the Vec3Vectors recoloured (each a u32 count, then RGB float keys)
	texture    int   // a u64 texture key (a path's FNV-1 or a material's id)
	effect     int   // a spawner's u32 component index (+0x10C; -1 none)
	etype      int   // a spawner's u32 component type (+0x110, version 2; -1 not stored): 0 names an effect
	model      int   // a model component's path
}

// compSection is a component section: the offsets of its size and count fields, its end, its records.
type compSection struct {
	sizeAt, countAt, end int
	recs                 []compRec
}

// material is a MaterialDescription of the aux section (0x006F05A0): its span, id and the offset of its texture's
// key (param 2, type 6; -1 none).
type material struct {
	start, end int
	id         uint64
	texAt      int   // param 2's texture key (the drawn texture), -1 for none
	texAts     []int // every texture param's key (SKIN2h: param 3 is a palette the shader maps the texture through)
}

// fullLayout is an effect directory with the particle, spawner, ribbon and model sections and the materials read
// record by record (readLayout's walk, extended).
type fullLayout struct {
	sections              map[int]*compSection
	counts                map[int]int // every component section's record count, by type (SKIN2j)
	matSizeAt, matCountAt int
	matEnd                int
	mats                  []material
	matByID               map[uint64]int
	effCount, effEnd      int
	effects               []effectSpan
	exports               [][2]uint64
	exportsEnd            int
}

// spawner skips one spawner (type 2, 0x00722430) and returns its record's offsets.
func (r *reader) spawner(version int) compRec {
	c := compRec{texture: -1, model: -1, rate: -1}
	r.skip(8)
	r.skip(8 + 4 + 8 + 8 + 12 + 12 + 8 + 12 + 12)
	r.skip(4)
	r.vec(4) // +0x64, +0x68
	r.skip(8)
	r.vec(4) // +0x78, +0x7C, +0x80
	r.skip(4)
	r.vec(4)
	r.vec(4)
	r.vec(4)      // +0x90 .. +0xB4
	r.skip(6 * 4) // +0xC4 .. +0xD8
	c.colors = []int{r.p}
	r.vec(12) // +0xDC, the tint
	r.skip(12)
	r.vec(4) // +0xEC, +0xF8
	r.skip(4)
	c.effect = r.p
	r.skip(4) // +0x10C, the spawned component's index (MetaParticlesEffect: mComponentIndex)
	c.etype = -1
	if version > 1 {
		c.etype = r.p // +0x110, its type (SKIN2j: 0 a visual effect, 0xA a light, 3 ...)
		r.skip(4)
	}
	r.skip(4 + 1 + 24 + 12 + 12 + 8)
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x0071CCF0
		r.skip(4 + 24)
	}
	r.skip(4)
	r.vec(12)
	r.vec(4)
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x007051B0
		r.skip(4 + 8 + 28)
		r.vec(12)
	}
	r.skip(28 + 8 + 24)
	for k := 0; k < 2; k++ { // 0x006F3600
		r.skip(16 + 12)
		r.vec(4)
		r.skip(1)
	}
	r.skip(12 + 12 + 12)
	r.vec(4)
	r.skip(8)                                      // 0x006F3670
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x006F0940
		r.skip(28)
	}
	r.skip(4)
	return c
}

// ribbon skips one ribbon (type 14, 0x00740FA0).
func (r *reader) ribbon(version int) compRec {
	c := compRec{effect: -1, model: -1, rate: -1}
	r.skip(4 + 8)
	r.vec(4)
	r.vec(4)
	r.skip(12)
	c.colors = []int{r.p}
	r.vec(12) // +0x40 (white in Kindra's)
	r.vec(4)
	c.colors = append(c.colors, r.p)
	r.vec(12) // +0x60, the colour over the ribbon (SKIN2h's fix: Kindra's purple and magenta curves)
	r.vec(4)
	c.colors = append(c.colors, r.p)
	r.vec(12) // +0x80, a second colour (magenta in Kindra's) [inferred: an edge or end colour]
	r.vec(4)
	r.vec(4)
	r.vec(4)
	r.skip(8)
	c.texture = r.p
	r.skip(8 + 4 + 2 + 4 + 8) // TextureSlot_Read (+0xC8)
	r.skip(12)
	if version >= 2 {
		r.skip(4)
	}
	r.skip(12 + 8 + 8 + 8 + 4)
	return c
}

// modelComp skips one model component (type 49, 0x0059A950).
func (r *reader) modelComp() compRec {
	c := compRec{texture: -1, effect: -1, rate: -1}
	r.skip(4 + 4 + 12 + 4)
	c.model = r.p
	r.skip(modelPathSize + 0x40)
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x0059A790
		r.skip(8)
		r.vec(4)
		r.skip(12 + 1)
	}
	return c
}

// materialRec skips one MaterialDescription.
func (r *reader) materialRec() material {
	m := material{start: r.p, texAt: -1}
	if r.p+8 <= len(r.d) {
		m.id = binary.BigEndian.Uint64(r.d[r.p:])
	}
	r.skip(16)
	for n := r.u32(); n > 0 && r.err == nil; n-- {
		var name uint64
		if r.p+8 <= len(r.d) {
			name = binary.BigEndian.Uint64(r.d[r.p:])
		}
		r.skip(8)
		switch t := r.u8(); t {
		case 0, 1:
			r.skip(4)
		case 2:
			r.skip(1)
		case 3, 4:
			r.skip(4 * r.u16())
		case 5:
			r.skip(r.u16())
		case 6:
			if name == 2 {
				m.texAt = r.p
			}
			m.texAts = append(m.texAts, r.p)
			r.skip(8)
		default:
			if r.err == nil {
				r.err = fmt.Errorf("skins: material param type %d", t)
			}
		}
	}
	m.end = r.p
	return m
}

// readFull reads an effect directory to its last byte with the sections a fire copy needs record by record.
func readFull(d []byte) (*fullLayout, error) {
	r := &reader{d: d}
	if r.u16() != 4 {
		return nil, errors.New("skins: effect directory version is not 4")
	}
	l := &fullLayout{sections: map[int]*compSection{}, counts: map[int]int{}, matSizeAt: -1, matByID: map[uint64]int{}}
	for section := 0; section < 2 && r.err == nil; section++ {
		for r.err == nil {
			t := r.u16()
			if t == 0xFFFF {
				break
			}
			v := r.u16()
			sizeAt := r.p
			size := r.u32()
			start := r.p
			if section == 0 && r.err == nil && start+4 <= len(d) {
				l.counts[t] = int(binary.BigEndian.Uint32(d[start:])) // every component section opens with its count
			}
			switch {
			case section == 0 && (t == typeParts || t == typeSpawner || t == typeRibbon || t == typeModel):
				if t == typeParts && v != 2 {
					return nil, fmt.Errorf("skins: particle section version %d (not 2)", v)
				}
				sec := &compSection{sizeAt: sizeAt, countAt: r.p}
				for n := r.u32(); n > 0 && r.err == nil; n-- {
					s := r.p
					var c compRec
					switch t {
					case typeParts:
						col := r.particle()
						c = compRec{colors: []int{col}, effect: -1, model: -1, rate: r.rate, speed: r.speed, sizeCurve: r.sizeCurve}
						if r.err == nil { // the texture key follows the curve and 12 bytes
							c.texture = col + 4 + 12*int(binary.BigEndian.Uint32(d[col:])) + 12
						}
					case typeSpawner:
						c = r.spawner(v)
					case typeRibbon:
						c = r.ribbon(v)
					default:
						c = r.modelComp()
					}
					c.start, c.end = s, r.p
					sec.recs = append(sec.recs, c)
				}
				if r.err == nil && r.p != start+size {
					return nil, fmt.Errorf("skins: the section of type %d was not read to its end", t)
				}
				sec.end = r.p
				l.sections[t] = sec
			case section == 1 && t == 1:
				l.matSizeAt, l.matCountAt = sizeAt, r.p
				for n := r.u32(); n > 0 && r.err == nil; n-- {
					m := r.materialRec()
					l.matByID[m.id] = len(l.mats)
					l.mats = append(l.mats, m)
				}
				if r.err == nil && r.p != start+size {
					return nil, errors.New("skins: the material section was not read to its end")
				}
				l.matEnd = r.p
			}
			r.p = start
			r.skip(size)
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	for _, t := range []int{typeParts, typeSpawner, typeRibbon, typeModel} {
		if l.sections[t] == nil {
			return nil, fmt.Errorf("skins: the effect directory has no section of type %d", t)
		}
	}
	if l.matSizeAt < 0 {
		return nil, errors.New("skins: the effect directory has no materials")
	}
	base, err := readLayout(d) // the effects and exports, as SKIN2c reads them
	if err != nil {
		return nil, err
	}
	l.effCount, l.effEnd, l.effects = base.effCount, base.effEnd, base.effects
	l.exports, l.exportsEnd = base.exports, base.exportsEnd
	return l, nil
}

// checkIndexes refuses a directory with an index that resolves outside its table (SKIN2j): every effect block's
// (type, index), every spawner's (+0x110 type, +0x10C index) and every export. The client looks a component up as
// collection->table[type][index] with no range check (0x006F9110, the creator in 0x006E5290), so an index past the
// table reads heap memory: SKIN2h's spawner of Kindra's powerup light written with an effect's index (4686 of 108
// lights) gave LabsLightEffect a NULL description (0x00598640). Type 0 is the effects; an index 0x7Fxxxxxx there is a
// by-name import, not checked here.
func checkIndexes(d []byte, l *fullLayout) error {
	in := func(typ int, idx uint32) bool {
		if typ == typeNested {
			return idx>>24 == 0x7F || int(idx) < len(l.effects)
		}
		n, ok := l.counts[typ]
		return ok && int(idx) < n
	}
	be := binary.BigEndian
	for i, e := range l.effects {
		for k, blk := range e.blocks {
			if typ, idx := blk[0], be.Uint32(d[blk[2]:]); !in(typ, idx) {
				return fmt.Errorf("skins: effect %d block %d names component %d of type %d, past its table", i, k, idx, typ)
			}
		}
	}
	for i, r := range l.sections[typeSpawner].recs {
		idx := be.Uint32(d[r.effect:])
		if idx == 0xFFFFFFFF {
			continue
		}
		if r.etype < 0 {
			return fmt.Errorf("skins: spawner %d stores no type for what it spawns (section version 1)", i)
		}
		if typ := int(be.Uint32(d[r.etype:])); !in(typ, idx) {
			return fmt.Errorf("skins: spawner %d spawns component %d of type %d, past its table", i, idx, typ)
		}
	}
	for _, x := range l.exports {
		if int(x[0]) >= len(l.effects) {
			return fmt.Errorf("skins: export %#x names effect %d of %d", x[1], x[0], len(l.effects))
		}
	}
	return nil
}

// drawsDark says whether a copied component's colour keys may draw dark (SKIN2k): a particle's or ribbon's texture
// slot byte +9 is its blend mode [inferred from the data, the renderer unread: of build 854's 7,963 particles none in
// modes 4 (1,485) and 6 (1,044) has an all-dark curve, mode 0 (alpha-blended: Kindra's black smokes) 120 of 1,014, mode
// 2 13 of 228, mode 0xF (the material's shader decides) 29 of 960; the ribbons alike]; modes 0 and 2 draw dark (black is
// smoke), the others add light (black draws nothing). A spawner's tint (no texture) multiplies what it spawns: dark
// (the Q's gather spawner tints its alpha-blended ribbon black).
func drawsDark(d []byte, r compRec) bool {
	if r.texture < 0 {
		return true
	}
	if r.texture+9 >= len(d) {
		return false
	}
	m := d[r.texture+9]
	return m == 0 || m == 2
}

// darkMaterial says a component draws through a material's shader (its texture slot's mode 0xF) with a curve that is
// dark in every key (below Dark[1]): a dark smoke, since a shader that adds light draws nothing for it [inferred as
// drawsDark's modes: Kindra's black band and whirls on shader 0x1CDF939C, the one EA's fire smokes draw their dark
// smoke with, and her magenta-black smoke on 0x92FE76C4]. The steam style turns these to steam too (SKIN6); the
// red-flame style left them (SKIN2k).
func (c *fireCopier) darkMaterial(r compRec, below float64) bool {
	if r.texture < 0 || r.texture+9 >= len(c.d) || c.d[r.texture+9] != 0xF || len(r.colors) == 0 {
		return false
	}
	be := binary.BigEndian
	keys := 0
	for _, at := range r.colors {
		for k, n := 0, int(be.Uint32(c.d[at:])); k < n; k++ {
			o := at + 4 + 12*k
			for j := 0; j < 3; j++ {
				if float64(math.Float32frombits(binary.LittleEndian.Uint32(c.d[o+4*j:]))) >= below {
					return false
				}
			}
			keys++
		}
	}
	return keys > 0
}

// fireCopier makes the fire copies of one directory.
type fireCopier struct {
	wardFire uint64
	d        []byte
	l        *fullLayout
	rc       content.FireRecolor
	tex      []map[uint64]uint64 // per look: the dark styles (SKIN2k), then the maps (SKINFX)
	models   []map[string]string // per look (the dark styles share one)
	nLooks   int                 // nStyles + len(maps)
	maps     []content.FxMap     // SKINFX: the look nStyles+k recolours by maps[k]
	ns       string              // the materials' new id namespace (the skin's folder)
	memo     map[[3]int]int      // (variant, type, index) -> the copy's index; type -1 an effect
	rates    []float64           // the variants' rates (variant: a dark style and a rate, SKIN6); rates[0] is 1
	recs     map[int][][]byte    // per section type, the appended records
	effs     [][]byte
	mats     [][]byte
	matNew   map[[2]uint64]uint64 // (style, material id) -> the copy's id
	used     map[uint64]bool      // ids and keys taken (materials, textures)
	only     map[uint64]bool      // the red-flame-only textures (SKIN2l): a charcoal copy may not draw one
	mstyle   int                  // the models' dark style (SKIN2l): a model component copied in another is refused
	// key, when set, recolours a curve key instead of the fire colours (ownTrees: a LookOwn effect's spawners and
	// ribbons take its EffectRecolor); smoke says the key's component draws dark
	key func(c [3]float64, smoke bool) [3]float64
}

// colour is a curve key's colour in the copy: key's when set, else the fire colour in the dark style, or a map
// look's mapping (SKINFX).
func (c *fireCopier) colour(style int, col [3]float64, smoke bool) [3]float64 {
	if c.key != nil {
		return c.key(col, smoke)
	}
	if style >= nStyles {
		return mapKey(col, c.maps[style-nStyles], smoke)
	}
	return styledKey(col, c.rc, style, smoke)
}

// looks is the number of looks (the dark styles, then the maps).
func (c *fireCopier) looks() int {
	if c.nLooks < nStyles {
		return nStyles
	}
	return c.nLooks
}

// variant is a copy's kind: its look (a dark style or a map) and the scale of its particles' rates (0 or 1: as
// shipped). A component is copied once per variant; a look alone is the variant of that look at the shipped rates.
func (c *fireCopier) variant(style int, rate float64) int {
	if rate == 0 {
		rate = 1
	}
	if len(c.rates) == 0 {
		c.rates = []float64{1}
	}
	for k, r := range c.rates {
		if r == rate {
			return style + c.looks()*k
		}
	}
	c.rates = append(c.rates, rate)
	return style + c.looks()*(len(c.rates)-1)
}

// rateOf is a variant's rate scale.
func (c *fireCopier) rateOf(variant int) float64 {
	if k := variant / c.looks(); k > 0 && k < len(c.rates) {
		return c.rates[k]
	}
	return 1
}

// effect is the index of effect i's fire copy in a variant (made once per variant).
func (c *fireCopier) effect(variant, i int) (int, error) {
	style := variant
	if n, ok := c.memo[[3]int{style, -1, i}]; ok {
		return n, nil
	}
	if i < 0 || i >= len(c.l.effects) {
		return 0, fmt.Errorf("skins: effect %d of %d", i, len(c.l.effects))
	}
	n := len(c.l.effects) + len(c.effs)
	c.memo[[3]int{style, -1, i}] = n
	c.effs = append(c.effs, nil)
	e := c.l.effects[i]
	b := append([]byte(nil), c.d[e.start:e.end]...)
	be := binary.BigEndian
	for _, blk := range e.blocks {
		typ, at := blk[0], blk[2]
		old := int(be.Uint32(c.d[at:]))
		var ni int
		var err error
		switch typ {
		case typeNested:
			ni, err = c.effect(style, old)
		case typeParts, typeSpawner, typeRibbon, typeModel:
			ni, err = c.component(style, typ, old)
		default:
			continue // another component type: shared with the shipped effect
		}
		if err != nil {
			return 0, err
		}
		be.PutUint32(b[at-e.start:], uint32(ni))
	}
	c.effs[n-len(c.l.effects)] = b
	return n, nil
}

// A material can wrap the smoke image. Look through its diffuse slot without
// changing the original material or other effects sharing it.
func (c *fireCopier) particleImage(r compRec) uint64 {
	key := binary.BigEndian.Uint64(c.d[r.texture:])
	if i, ok := c.l.matByID[key]; ok {
		if at := c.l.mats[i].texAt; at >= 0 {
			key = binary.BigEndian.Uint64(c.d[at:])
		}
	}
	return key
}

const (
	wardMist   = "textures/effects/vfx_mist_pm.dds"
	sparkSpray = "textures/effects/vfx_bg_fireSparkCloud.dds"
)

// Resolve the Blazing Waystone fire material in this quality group. The ward
// also has a glow, light, halogen and distortion that don't belong on a hero.
func (c *fireCopier) wardMaterial(idx int) (uint64, error) {
	sec := c.l.sections[typeParts]
	if idx >= 0 && idx < len(c.l.effects) && sec != nil {
		for _, blk := range c.l.effects[idx].blocks {
			if blk[0] != typeParts {
				continue
			}
			i := int(binary.BigEndian.Uint32(c.d[blk[2]:]))
			if i >= len(sec.recs) {
				continue
			}
			r := sec.recs[i]
			if r.texture < 0 || c.particleImage(r) != uint64(bmdl.FNV1(wardMist)) {
				continue
			}
			key := binary.BigEndian.Uint64(c.d[r.texture:])
			if mi, ok := c.l.matByID[key]; ok {
				for _, at := range c.l.mats[mi].texAts {
					if binary.BigEndian.Uint64(c.d[at:]) == uint64(bmdl.FNV1("textures/effects/Palettes/vfx_regular_fire_pal.dds")) {
						return key, nil
					}
				}
			}
		}
	}
	return 0, fmt.Errorf("skins: missing Blazing Waystone fire material")
}

func flameSprite(key uint64) string {
	switch key {
	case uint64(bmdl.FNV1("textures/effects/vfx_wispy_smoke.dds")):
		return wardMist
	case uint64(bmdl.FNV1("textures/effects/vfx_cloud_shadow01.dds")),
		uint64(bmdl.FNV1("textures/effects/vfx_ef_dustpuff2_pm.dds")),
		uint64(bmdl.FNV1("textures/effects/vfx_smoke1.dds")):
		return sparkSpray
	}
	return ""
}

// Reuse the emitter position, trajectory, orientation and opacity. Change only
// the private copy of the particle, keeping the variable-length records intact.
func (c *fireCopier) lightFlame(b []byte, r compRec, sprite string) {
	be, le := binary.BigEndian, binary.LittleEndian
	at := r.texture - r.start
	if sprite == wardMist {
		be.PutUint64(b[at:], c.wardFire)
		b[at+9] = 0x0f // material controls blending
	} else {
		be.PutUint64(b[at:], uint64(bmdl.FNV1(sprite)))
		b[at+9] = 4 // additive sparks
	}
	// Lifetimes are little-endian seconds. A smoke puff can linger for two
	// seconds, far longer than a blade stroke.
	for _, off := range []int{8, 12} {
		life := math.Float32frombits(le.Uint32(b[off:]))
		le.PutUint32(b[off:], math.Float32bits(min(life*.58, .46)))
	}
	// A broad spark spray needs room. Flames contract into a thin tip.
	scale, fade, peak := .53, .74, .94
	if sprite == sparkSpray {
		scale, fade, peak = .85, .28, .94
	}
	at = r.sizeCurve - r.start
	count := int(be.Uint32(b[at:]))
	var radius float64
	for i := 0; i < count; i++ {
		radius = max(radius, float64(math.Float32frombits(be.Uint32(b[at+4+4*i:]))))
	}
	for i := 0; i < count; i++ {
		t := float64(i) / float64(max(1, count-1))
		size := min(radius, 4) * scale * (1 - fade*t)
		be.PutUint32(b[at+4+4*i:], math.Float32bits(float32(size)))
	}
	for _, offset := range r.colors {
		at = offset - r.start
		n := int(be.Uint32(b[at:]))
		for i := 0; i < n; i++ {
			t := float64(i) / float64(max(1, n-1))
			col := rgb(39-18*t, .84+.15*t, peak*(1-.88*t))
			if sprite == wardMist {
				// Let the fire palette supply the highlights, then cool to orange.
				col = rgb(36-15*t, .12+.68*t, .95-.38*t)
			}
			for j, v := range col {
				le.PutUint32(b[at+4+12*i+4*j:], math.Float32bits(float32(v)))
			}
		}
	}
}

// component is the index of a component's fire copy in a variant (made once per variant); a model component whose
// model isn't swapped stays shared.
func (c *fireCopier) component(variant, typ, i int) (int, error) {
	if n, ok := c.memo[[3]int{variant, typ, i}]; ok {
		return n, nil
	}
	style := variant % c.looks()
	sec := c.l.sections[typ]
	if i < 0 || i >= len(sec.recs) {
		return 0, fmt.Errorf("skins: component %d of type %d (%d)", i, typ, len(sec.recs))
	}
	r := sec.recs[i]
	var model string
	if typ == typeModel {
		p := c.d[r.model : r.model+modelPathSize]
		if z := bytes.IndexByte(p, 0); z >= 0 {
			p = p[:z]
		}
		np, ok := c.models[style][strings.ToLower(string(p))]
		if !ok {
			c.memo[[3]int{variant, typ, i}] = i
			return i, nil
		}
		// SKIN2l: one copy of a model, its textures in the models' style (the charcoal and steam styles draw the same
		// texture copies, SKIN6, so either may draw the other's model); a map's models are its own (SKINFX)
		if style < nStyles && style != c.mstyle && (style == styleRedFlame || c.mstyle == styleRedFlame) {
			return 0, fmt.Errorf("skins: model %s drawn by an effect of another dark style than SkinFire.ModelDark", p)
		}
		model = np
	}
	n := len(sec.recs) + len(c.recs[typ])
	c.memo[[3]int{variant, typ, i}] = n
	c.recs[typ] = append(c.recs[typ], nil)
	b := append([]byte(nil), c.d[r.start:r.end]...)
	be := binary.BigEndian
	if rate := c.rateOf(variant); rate != 1 && typ == typeParts && r.rate >= 0 { // SKIN6: fewer (or more) particles
		at := r.rate - r.start
		for k, cnt := 0, int(be.Uint32(b[at:])); k < cnt; k++ {
			o := at + 4 + 4*k
			be.PutUint32(b[o:], math.Float32bits(math.Float32frombits(be.Uint32(b[o:]))*float32(rate)))
		}
		if r.speed > 0 { // what it emits while its emitter moves (the trail behind a walking Kindra)
			o := r.speed - r.start
			be.PutUint32(b[o:], math.Float32bits(math.Float32frombits(be.Uint32(b[o:]))*float32(rate)))
		}
	}
	smoke := drawsDark(c.d, r)
	if style == styleSteam && !smoke && c.darkMaterial(r, c.rc.Dark[1]) {
		smoke = true
	}
	if style >= nStyles && !smoke { // SKINFX: a map's smoke takes the dark material particles too, as steam does
		if sm := c.maps[style-nStyles].Smoke; sm != nil && c.darkMaterial(r, sm.Below) {
			smoke = true
		}
	}
	for _, at := range r.colors {
		at -= r.start
		cnt := int(be.Uint32(b[at:]))
		for k := 0; k < cnt; k++ {
			o := at + 4 + 12*k
			var col [3]float64
			for j := range col {
				col[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(b[o+4*j:])))
			}
			col = c.colour(style, col, smoke)
			for j := range col {
				binary.LittleEndian.PutUint32(b[o+4*j:], math.Float32bits(float32(col[j])))
			}
		}
	}
	var sprite string
	if c.wardFire != 0 && typ == typeParts && style < nStyles && r.texture >= 0 {
		sprite = flameSprite(c.particleImage(r))
	}
	if sprite != "" {
		c.lightFlame(b, r, sprite)
	} else if r.texture >= 0 {
		k, err := c.texKey(style, be.Uint64(c.d[r.texture:]))
		if err != nil {
			return 0, err
		}
		be.PutUint64(b[r.texture-r.start:], k)
	}
	if r.effect >= 0 { // SKIN2j: what a spawner spawns has a type; only an effect's index is an effect's
		if child := be.Uint32(c.d[r.effect:]); child != 0xFFFFFFFF {
			if r.etype < 0 {
				return 0, fmt.Errorf("skins: spawner %d stores no type for what it spawns (section version 1)", i)
			}
			var ni int
			var err error
			switch ct := int(be.Uint32(c.d[r.etype:])); ct {
			case typeNested:
				ni, err = c.effect(variant, int(child))
			case typeParts, typeSpawner, typeRibbon, typeModel:
				ni, err = c.component(variant, ct, int(child))
			default: // a light (0xA) or another type: shared, its index unchanged
				ni = int(child)
				if n, ok := c.l.counts[ct]; !ok || ni >= n {
					err = fmt.Errorf("skins: spawner %d spawns component %d of type %d (%d)", i, ni, ct, n)
				}
			}
			if err != nil {
				return 0, err
			}
			be.PutUint32(b[r.effect-r.start:], uint32(ni))
		}
	}
	if typ == typeModel {
		f := b[r.model-r.start : r.model-r.start+modelPathSize]
		for k := range f {
			f[k] = 0
		}
		copy(f, model)
	}
	c.recs[typ][n-len(sec.recs)] = b
	return n, nil
}

// texKey is the key a copy in a dark style draws: a swapped texture's copy, a material naming one copied with a new
// id (once per style; a red-flame copy whose textures are all the charcoal copy's is the charcoal copy), else the key
// itself.
func (c *fireCopier) texKey(style int, k uint64) (uint64, error) {
	tex := c.tex[style]
	fire := style < nStyles // SKINFX: a map look draws its own copies or the shipped textures
	if fire && style != styleRedFlame && c.only[k] {
		return 0, fmt.Errorf("skins: a charcoal effect draws texture %#x, which has only a red-flame copy (SkinFire.RedFlameOnly)", k)
	}
	if nk, ok := tex[k]; ok {
		return nk, nil
	}
	mi, ok := c.l.matByID[k]
	if !ok {
		return k, nil
	}
	if nk, ok := c.matNew[[2]uint64{uint64(style), k}]; ok {
		return nk, nil
	}
	m := c.l.mats[mi]
	swap := map[int]uint64{} // the texture params whose texture has a fire copy
	same := true             // all of them the charcoal copy's
	for _, at := range m.texAts {
		old := binary.BigEndian.Uint64(c.d[at:])
		if fire && style != styleRedFlame && c.only[old] {
			return 0, fmt.Errorf("skins: a charcoal effect's material %#x draws texture %#x, which has only a red-flame copy (SkinFire.RedFlameOnly)", k, old)
		}
		if nt, ok := tex[old]; ok {
			swap[at] = nt
			same = same && nt == c.tex[styleCharcoal][old]
		}
	}
	if len(swap) == 0 {
		return k, nil
	}
	if fire && style != styleCharcoal && same {
		id, err := c.texKey(styleCharcoal, k)
		c.matNew[[2]uint64{uint64(style), k}] = id
		return id, err
	}
	name := "fire_material"
	switch {
	case style == styleRedFlame:
		name = "fire_redflame_material"
	case !fire:
		name = fmt.Sprintf("fx%d_material", style-nStyles)
	}
	id := uint64(bmdl.FNV1(fmt.Sprintf("%s/%s_%016x", c.ns, name, k)))
	if c.used[id] {
		return 0, fmt.Errorf("skins: the fire copy of material %#x takes the id %#x, which is taken", k, id)
	}
	c.used[id] = true
	b := append([]byte(nil), c.d[m.start:m.end]...)
	binary.BigEndian.PutUint64(b, id)
	for at, nt := range swap {
		binary.BigEndian.PutUint64(b[at-m.start:], nt)
	}
	c.mats = append(c.mats, b)
	c.matNew[[2]uint64{uint64(style), k}] = id
	return id, nil
}

// fireEffdir is the directory with each fire effect appended as a fire copy of its whole tree and exported under its
// name. A name already exported or a source not exported is refused.
func fireEffdir(d []byte, s content.CustomSkin, fires []FireEffect) ([]byte, error) {
	tex, models, err := fireMaps(s)
	if err != nil {
		return nil, err
	}
	l, err := readFull(d)
	if err != nil {
		return nil, err
	}
	only, err := redFlameOnly(s)
	if err != nil {
		return nil, err
	}
	mstyle, err := modelStyle(s)
	if err != nil {
		return nil, err
	}
	looks, lookModels, err := mapLooks(s) // SKINFX: the maps' copies, after the dark styles
	if err != nil {
		return nil, err
	}
	c := &fireCopier{d: d, l: l, rc: s.Fire.Recolor, tex: append(tex[:], looks...), ns: strings.ToLower(fireDir(s)),
		memo: map[[3]int]int{}, recs: map[int][][]byte{}, matNew: map[[2]uint64]uint64{}, used: map[uint64]bool{},
		only: only, mstyle: mstyle, nLooks: nStyles + len(s.Fire.Maps), maps: s.Fire.Maps}
	for range nStyles {
		c.models = append(c.models, models)
	}
	c.models = append(c.models, lookModels...)
	for id := range l.matByID {
		c.used[id] = true
	}
	for _, t := range c.tex {
		for _, nk := range t {
			c.used[nk] = true
		}
	}
	byKey := map[uint64]uint64{}
	for _, e := range l.exports {
		byKey[e[1]] = e[0]
	}
	if s.Fire.FlameParticles {
		idx, ok := byKey[uint64(bmdl.FNV1("wardskin_wsmagma_effects"))]
		if !ok {
			return nil, fmt.Errorf("skins: missing Blazing Waystone effect")
		}
		c.wardFire, err = c.wardMaterial(int(idx))
		if err != nil {
			return nil, err
		}
	}
	be := binary.BigEndian
	var exps []byte
	seen := map[uint64]bool{}
	for _, f := range fires {
		name, from := uint64(bmdl.FNV1(f.Name)), uint64(bmdl.FNV1(f.From))
		if _, ok := byKey[name]; ok || seen[name] {
			return nil, fmt.Errorf("skins: effect %s is already exported", f.Name)
		}
		seen[name] = true
		idx, ok := byKey[from]
		if !ok {
			return nil, fmt.Errorf("skins: effect %s is not exported", f.From)
		}
		n, err := c.effect(c.variant(f.Dark, f.Rate), int(idx))
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", f.From, err)
		}
		exps = be.AppendUint32(exps, uint32(n))
		exps = be.AppendUint64(exps, name)
	}
	return c.write(append([]byte(nil), d...), exps, len(fires))
}

// write is the directory with the copier's copies appended: out is a copy of the directory (a caller may have
// patched indexes in it), exps the new exports (n of them). The patches (counts and sizes, on the shipped offsets),
// then the inserts (at the sections' ends); the result is read back and its indexes checked.
func (c *fireCopier) write(out, exps []byte, n int) ([]byte, error) {
	d, l := c.d, c.l
	be := binary.BigEndian
	type insert struct {
		at   int
		data []byte
	}
	var ins []insert
	grow := func(sizeAt, countAt, end int, recs [][]byte) {
		if len(recs) == 0 {
			return
		}
		data := bytes.Join(recs, nil)
		be.PutUint32(out[countAt:], be.Uint32(d[countAt:])+uint32(len(recs)))
		if sizeAt >= 0 {
			be.PutUint32(out[sizeAt:], be.Uint32(d[sizeAt:])+uint32(len(data)))
		}
		ins = append(ins, insert{end, data})
	}
	for _, t := range []int{typeParts, typeSpawner, typeRibbon, typeModel} {
		sec := l.sections[t]
		grow(sec.sizeAt, sec.countAt, sec.end, c.recs[t])
	}
	grow(l.matSizeAt, l.matCountAt, l.matEnd, c.mats)
	grow(-1, l.effCount, l.effEnd, c.effs)
	ins = append(ins, insert{l.exportsEnd, exps})
	sort.SliceStable(ins, func(a, b int) bool { return ins[a].at < ins[b].at })
	res := make([]byte, 0, len(out)+len(exps)+1<<16)
	p := 0
	for _, in := range ins {
		res = append(res, out[p:in.at]...)
		res = append(res, in.data...)
		p = in.at
	}
	res = append(res, out[p:]...)
	back, err := readFull(res)
	if err != nil {
		return nil, fmt.Errorf("skins: the directory with fire effects does not read back: %w", err)
	}
	for _, t := range []int{typeParts, typeSpawner, typeRibbon, typeModel} {
		if len(back.sections[t].recs) != len(l.sections[t].recs)+len(c.recs[t]) {
			return nil, fmt.Errorf("skins: the directory with fire effects does not read back (type %d)", t)
		}
	}
	if len(back.effects) != len(l.effects)+len(c.effs) || len(back.exports) != len(l.exports)+n ||
		len(back.mats) != len(l.mats)+len(c.mats) {
		return nil, errors.New("skins: the directory with fire effects does not read back")
	}
	if err := checkIndexes(res, back); err != nil {
		return nil, fmt.Errorf("skins: the directory with fire effects: %w", err)
	}
	return res, nil
}
