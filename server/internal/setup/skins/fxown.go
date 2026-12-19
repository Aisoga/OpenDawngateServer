package skins

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
)

// A skin's own effects (SKIN2c): copies of the base def's effects whose particles draw in other colours. An effect
// (VisualEffectDescription_Read 0x006FCBF0) is a list of blocks; a block's first byte is its component type and its
// last u32 the component's index in that type's section; type 1 is the particles (ParticlesDescription_Read
// 0x00730D20), whose colour curve, the Vec3Vector at +0xD8 (RGB float keys, little-endian), gives a particle its
// colour over its life (the textures of Kindra's smoke are grey). So a copy is: each
// particle record the effect names copied to the end of the particle section with its colour keys recoloured (the
// count and the section's size updated), the effect's description copied to the end of the effects with its type-1
// blocks pointing at the copies (other component types stay shared), and an export {its index, FNV-1(name)}.
// Nothing shipped moves: every shipped index and byte stays, only appended to.

// OwnEffect is a skin effect drawn as a recoloured copy of the base def's effect From.
type OwnEffect struct {
	From, Name string
	Recolor    content.EffectRecolor
}

// skinLook is a SkinEvent's look, LookDonor when unset; an unknown look is refused.
func skinLook(ev content.SkinEvent) (string, error) {
	switch ev.Look {
	case "", content.LookDonor:
		return content.LookDonor, nil
	case content.LookOwn:
		if ev.Recolor == nil {
			return "", fmt.Errorf("skins: %s: look %q without Recolor", ev.Def, ev.Look)
		}
		return content.LookOwn, nil
	case content.LookFire: // SKIN2h: the skin's Fire (fire.go)
		return content.LookFire, nil
	case content.LookMap: // SKINFX: one of the skin's Fire.Maps (fxmap.go)
		return content.LookMap, nil
	}
	return "", fmt.Errorf("skins: %s: unknown look %q", ev.Def, ev.Look)
}

// OwnEffects are the custom skins' recoloured effect copies, in content order.
func OwnEffects(skins []content.CustomSkin) []OwnEffect {
	var out []OwnEffect
	for _, s := range skins {
		for _, ev := range s.Events {
			if look, err := skinLook(ev); err != nil || look != content.LookOwn {
				continue
			}
			for _, a := range ev.Effects {
				out = append(out, OwnEffect{From: a.From, Name: a.Name, Recolor: *ev.Recolor})
			}
		}
	}
	return out
}

// EffectCount is the number of effect names the added effect package exports for the custom skins.
func EffectCount(skins []content.CustomSkin) int {
	return len(Aliases(skins)) + len(OwnEffects(skins)) + fireCount(skins)
}

// effdirLayout is where an effect directory's parts are: the particle section (the offset of its size field, of its
// count, each record's span and colour curve's offset, its end), the effects (the offset of their count, each
// effect's span and blocks), the exports' end marker.
type effdirLayout struct {
	partSize, partCount, partEnd int
	particles                    []particleSpan
	effCount, effEnd             int
	effects                      []effectSpan
	exports                      [][2]uint64
	exportsEnd                   int
}

type particleSpan struct{ start, end, color int }

type effectSpan struct {
	start, end int
	blocks     [][3]int // {type, the block's start, its index's offset}
}

// reader is a sticky-error big-endian reader over an effect directory.
type reader struct {
	d   []byte
	p   int
	err error
	// rate is the offset of the last particle()'s rate curve (+0x68), speed that of its rate by speed (+0x80)
	rate, speed, sizeCurve int
}

func (r *reader) skip(n int) {
	if r.err == nil && (n < 0 || r.p+n > len(r.d)) {
		r.err = errors.New("skins: effect directory truncated")
	}
	if r.err == nil {
		r.p += n
	}
}

func (r *reader) u8() int {
	r.skip(1)
	if r.err != nil {
		return 0
	}
	return int(r.d[r.p-1])
}

func (r *reader) u16() int {
	r.skip(2)
	if r.err != nil {
		return 0xFFFF
	}
	return int(binary.BigEndian.Uint16(r.d[r.p-2:]))
}

func (r *reader) u32() int {
	r.skip(4)
	if r.err != nil {
		return 0
	}
	return int(binary.BigEndian.Uint32(r.d[r.p-4:])) // a bad count fails the skip that follows
}

func (r *reader) vec(size int) { r.skip(size * r.u32()) }

// particle skips one ParticlesDescription (0x00730D20), version 2, and returns the offset of its colour curve
// (the particle record, field by field).
func (r *reader) particle() (color int) {
	r.skip(8) // Stream_ReadFlags64
	r.skip(8 + 4 + 8 + 8 + 12 + 12 + 8 + 12 + 12)
	r.skip(4)    // +0x64
	r.rate = r.p // +0x68, the rate curve: particles a second over the emitter's life (big-endian floats)
	r.vec(4)
	r.skip(4 + 2) // +0x78, +0x7C
	r.speed = r.p // +0x80: particles per distance the emitter moves (a big-endian float; Kindra's band 5880: 200)
	r.skip(4)
	r.vec(4)          // +0x84
	r.skip(4)         // +0x94
	r.sizeCurve = r.p // +0x98: particle size over its life
	r.vec(4)
	r.skip(4)  // +0xA8
	r.vec(4)   // +0xAC
	r.skip(12) // +0xBC, +0xD0, +0xD4
	r.vec(4)   // +0xC0
	r.vec(4)   // +0xF4
	r.skip(4)  // +0x104
	color = r.p
	r.vec(12)                 // +0xD8, the colour curve
	r.skip(12)                // +0xE8
	r.skip(8 + 4 + 2 + 4 + 8) // TextureSlot_Read 0x0058B9D0 (+0x108)
	r.skip(8 + 4 + 12 + 12 + 12 + 12)
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x0071CCF0: {u32, 12, 12}
		r.skip(4 + 24)
	}
	r.skip(4)                                      // +0x174..0x177
	r.vec(12)                                      // +0x178
	r.vec(4)                                       // +0x188
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x007051B0 -> 0x006F8670
		r.skip(4 + 8 + 28)
		r.vec(12)
	}
	r.skip(28 + 8 + 24)
	r.skip(16 + 12) // 0x006F3600
	r.vec(4)
	r.skip(1)
	r.skip(12)
	r.vec(4) // 0x006F3670
	r.skip(8)
	for n := r.u32(); n > 0 && r.err == nil; n-- { // 0x0071CD50: {12, 12, u32}
		r.skip(28)
	}
	return color
}

// readLayout reads an effect directory to its last byte (effdirExports' walk with the particle section read record
// by record).
func readLayout(d []byte) (*effdirLayout, error) {
	r := &reader{d: d}
	if r.u16() != 4 {
		return nil, errors.New("skins: effect directory version is not 4")
	}
	l := &effdirLayout{partSize: -1}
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
			if section == 0 && t == 1 {
				if v != 2 {
					return nil, fmt.Errorf("skins: particle section version %d (not 2)", v)
				}
				l.partSize, l.partCount = sizeAt, r.p
				for n := r.u32(); n > 0 && r.err == nil; n-- {
					s := r.p
					c := r.particle()
					l.particles = append(l.particles, particleSpan{s, r.p, c})
				}
				if r.err == nil && r.p != start+size {
					return nil, errors.New("skins: the particle section was not read to its end")
				}
				l.partEnd = r.p
			}
			r.p = start
			r.skip(size)
		}
	}
	if r.u16() != 1 || r.err != nil {
		return nil, errors.New("skins: visual effect version is not 1")
	}
	if l.partSize < 0 {
		return nil, errors.New("skins: the effect directory has no particle section")
	}
	l.effCount = r.p
	for n := r.u32(); n > 0 && r.err == nil; n-- {
		e := effectSpan{start: r.p}
		r.skip(25)
		r.vec(4)
		r.skip(16)
		for b := r.u32(); b > 0 && r.err == nil; b-- {
			s := r.p
			r.skip(1 + 4 + 2 + 4 + 0x24 + 0xC + 1 + 1)
			r.vec(12)
			r.skip(8*4 + 2 + 2 + 4 + 4)
			if r.err == nil {
				e.blocks = append(e.blocks, [3]int{int(d[s]), s, r.p - 4})
			}
		}
		e.end = r.p
		l.effects = append(l.effects, e)
	}
	l.effEnd = r.p
	if r.err != nil {
		return nil, r.err
	}
	ex, end, count, err := effdirExports(d)
	if err != nil {
		return nil, err
	}
	if int(count) != len(l.effects) || end < l.effEnd {
		return nil, errors.New("skins: the effect directory's two walks disagree")
	}
	l.exports, l.exportsEnd = ex, end
	return l, nil
}

// hsv and rgb convert a colour key (0..1) to hue (degrees), saturation, value and back.
func hsv(c [3]float64) (h, s, v float64) {
	mx, mn := math.Max(c[0], math.Max(c[1], c[2])), math.Min(c[0], math.Min(c[1], c[2]))
	v = mx
	if mx <= 0 {
		return 0, 0, 0
	}
	s = (mx - mn) / mx
	if mx == mn {
		return 0, s, v
	}
	switch d := mx - mn; mx {
	case c[0]:
		h = math.Mod((c[1]-c[2])/d, 6)
	case c[1]:
		h = (c[2]-c[0])/d + 2
	default:
		h = (c[0]-c[1])/d + 4
	}
	h *= 60
	if h < 0 {
		h += 360
	}
	return h, s, v
}

func rgb(h, s, v float64) [3]float64 {
	h = math.Mod(math.Mod(h, 360)+360, 360) / 60
	i := math.Floor(h)
	f := h - i
	p, q, t := v*(1-s), v*(1-s*f), v*(1-s*(1-f))
	switch int(i) {
	case 0:
		return [3]float64{v, t, p}
	case 1:
		return [3]float64{q, v, p}
	case 2:
		return [3]float64{p, v, t}
	case 3:
		return [3]float64{p, q, v}
	case 4:
		return [3]float64{t, p, v}
	}
	return [3]float64{v, p, q}
}

// recolorKey is one colour key recoloured by rc (content.EffectRecolor).
func recolorKey(c [3]float64, rc content.EffectRecolor) [3]float64 {
	cl := func(x float64) float64 { return math.Max(0, math.Min(1, x)) }
	c = [3]float64{cl(c[0]), cl(c[1]), cl(c[2])}
	if math.Max(c[0], math.Max(c[1], c[2])) < rc.Black {
		return rgb(rc.Dark[0], rc.Dark[1], rc.Dark[2])
	}
	h, s, v := hsv(c)
	if s < 0.05 {
		return c
	}
	t := math.Max(0, math.Min(1, (h-rc.Hue[0])/(rc.Hue[1]-rc.Hue[0])))
	return rgb(rc.To[0]+t*(rc.To[1]-rc.To[0]), math.Max(s, rc.SatMin), math.Min(1, v*rc.Value))
}

// recolorParticle is a copy of a particle record (its colour curve at offset color in it) with every key recoloured.
func recolorParticle(rec []byte, color int, rc content.EffectRecolor) []byte {
	out := append([]byte(nil), rec...)
	n := int(binary.BigEndian.Uint32(out[color:]))
	for k := 0; k < n; k++ {
		at := color + 4 + 12*k
		var c [3]float64
		for j := range c {
			c[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[at+4*j:])))
		}
		c = recolorKey(c, rc)
		for j := range c {
			binary.LittleEndian.PutUint32(out[at+4*j:], math.Float32bits(float32(c[j])))
		}
	}
	return out
}

// ownEffdir is the directory with each own effect appended as a recoloured copy (above) and exported under its name.
// A particle record that several copied effects name is copied once (per recolour), as the shipped effects share it.
// A name already exported, given twice, or a source not exported is refused.
func ownEffdir(d []byte, owns []OwnEffect) ([]byte, error) {
	l, err := readLayout(d)
	if err != nil {
		return nil, err
	}
	byKey := map[uint64]uint64{}
	for _, e := range l.exports {
		byKey[e[1]] = e[0]
	}
	be := binary.BigEndian
	var parts, effs, exps []byte
	nParts, nEffs := len(l.particles), len(l.effects)
	type copyKey struct {
		particle int
		rc       content.EffectRecolor
	}
	copied := map[copyKey]int{} // the copy's index
	seen := map[uint64]bool{}
	for _, o := range owns {
		name, from := uint64(bmdl.FNV1(o.Name)), uint64(bmdl.FNV1(o.From))
		if _, ok := byKey[name]; ok || seen[name] {
			return nil, fmt.Errorf("skins: effect %s is already exported", o.Name)
		}
		seen[name] = true
		idx, ok := byKey[from]
		if !ok {
			return nil, fmt.Errorf("skins: effect %s is not exported", o.From)
		}
		e := l.effects[idx]
		eff := append([]byte(nil), d[e.start:e.end]...)
		for _, b := range e.blocks {
			if b[0] != 1 {
				continue // another component type: shared with the shipped effect
			}
			pi := int(be.Uint32(d[b[2]:]))
			if pi >= len(l.particles) {
				return nil, fmt.Errorf("skins: effect %s names particle %d of %d", o.From, pi, len(l.particles))
			}
			key := copyKey{pi, o.Recolor}
			ni, ok := copied[key]
			if !ok {
				p := l.particles[pi]
				parts = append(parts, recolorParticle(d[p.start:p.end], p.color-p.start, o.Recolor)...)
				ni = nParts
				nParts++
				copied[key] = ni
			}
			be.PutUint32(eff[b[2]-e.start:], uint32(ni))
		}
		effs = append(effs, eff...)
		exps = be.AppendUint32(exps, uint32(nEffs))
		exps = be.AppendUint64(exps, name)
		nEffs++
	}
	out := make([]byte, 0, len(d)+len(parts)+len(effs)+len(exps))
	out = append(out, d[:l.partCount]...)
	out = be.AppendUint32(out, uint32(nParts))
	out = append(out, d[l.partCount+4:l.partEnd]...)
	out = append(out, parts...)
	out = append(out, d[l.partEnd:l.effCount]...)
	out = be.AppendUint32(out, uint32(nEffs))
	out = append(out, d[l.effCount+4:l.effEnd]...)
	out = append(out, effs...)
	out = append(out, d[l.effEnd:l.exportsEnd]...)
	out = append(out, exps...)
	out = append(out, d[l.exportsEnd:]...)
	be.PutUint32(out[l.partSize:], be.Uint32(d[l.partSize:])+uint32(len(parts)))
	back, err := readLayout(out)
	if err != nil {
		return nil, fmt.Errorf("skins: the directory with own effects does not read back: %w", err)
	}
	if len(back.particles) != nParts || len(back.effects) != nEffs || len(back.exports) != len(l.exports)+len(owns) {
		return nil, errors.New("skins: the directory with own effects does not read back")
	}
	return out, nil
}

// ownTrees gives the own effects (ownEffdir's copies, already in d under their names) the rest of their trees: a
// copy of every spawner, ribbon and nested effect a copy names, with what a spawner spawns followed (fireCopier's
// walk), their colours recoloured by the effect's EffectRecolor like the particles'. ownEffdir alone left them shared
// with the shipped effect, so the ribbon Kindra's mantle smoke spawns (spawner 1140 -> effect 3581 -> ribbon 244,
// dark magenta and magenta) trailed purple behind a recoloured skin as she walked. Lights, sounds and models stay
// shared. Nothing shipped moves; an effect with only particles leaves the directory as it is.
func ownTrees(d []byte, owns []OwnEffect) ([]byte, error) {
	var order []content.EffectRecolor
	groups := map[content.EffectRecolor][]OwnEffect{}
	for _, o := range owns {
		if _, ok := groups[o.Recolor]; !ok {
			order = append(order, o.Recolor)
		}
		groups[o.Recolor] = append(groups[o.Recolor], o)
	}
	for _, rc := range order { // a copy is made once per recolour
		var err error
		if d, err = ownTreesOf(d, rc, groups[rc]); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func ownTreesOf(d []byte, rc content.EffectRecolor, owns []OwnEffect) ([]byte, error) {
	l, err := readFull(d)
	if err != nil {
		return nil, err
	}
	c := &fireCopier{d: d, l: l, memo: map[[3]int]int{}, recs: map[int][][]byte{}, matNew: map[[2]uint64]uint64{},
		used: map[uint64]bool{}, key: func(col [3]float64, _ bool) [3]float64 { return recolorKey(col, rc) },
		tex: make([]map[uint64]uint64, nStyles), models: make([]map[string]string, nStyles)}
	byKey := map[uint64]uint64{}
	for _, e := range l.exports {
		byKey[e[1]] = e[0]
	}
	be := binary.BigEndian
	out := append([]byte(nil), d...)
	for _, o := range owns {
		idx, ok := byKey[uint64(bmdl.FNV1(o.Name))]
		if !ok || int(idx) >= len(l.effects) {
			return nil, fmt.Errorf("skins: own effect %s is not in the directory", o.Name)
		}
		for _, blk := range l.effects[idx].blocks {
			typ, at := blk[0], blk[2]
			old := int(be.Uint32(d[at:]))
			var ni int
			switch typ {
			case typeNested:
				ni, err = c.effect(styleCharcoal, old)
			case typeSpawner, typeRibbon:
				ni, err = c.component(styleCharcoal, typ, old)
			default:
				continue // the particles are ownEffdir's copies; any other type stays shared
			}
			if err != nil {
				return nil, fmt.Errorf("skins: %s: %w", o.Name, err)
			}
			be.PutUint32(out[at:], uint32(ni))
		}
	}
	if len(c.effs) == 0 && len(c.recs) == 0 {
		return d, nil
	}
	return c.write(out, nil, 0)
}
