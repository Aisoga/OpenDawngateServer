package skins

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

var testFire = content.FireRecolor{Hue: [2]float64{75, 345}, Feather: 10, Chroma: [2]float64{0.04, 0.10},
	Stops: []content.FireStop{{V: 0, Hue: 8}, {V: 0.3, Hue: 14}, {V: 0.55, Hue: 24}, {V: 0.8, Hue: 34}, {V: 1, Hue: 44}}}

// A key in the window takes the hue of its value, its saturation and value kept (above 1 too); greys, reds and
// oranges stay; the feather blends.
func TestFireKey(t *testing.T) {
	for _, c := range []struct {
		in   [3]float64
		want [3]float64
	}{
		{rgb(300, 1, 1), rgb(44, 1, 1)},               // bright magenta: yellow-orange
		{rgb(258, 0.88, 0.26), rgb(13.2, 0.88, 0.26)}, // dark indigo: red-orange (14 at 0.3, 8 at 0)
		{rgb(311, 0.8, 0.96), rgb(42, 0.8, 0.96)},
		{rgb(219, 1, 2), rgb(44, 1, 2)}, // over 1: the top stop's hue, the value kept
		{[3]float64{0.5, 0.5, 0.5}, [3]float64{0.5, 0.5, 0.5}},
		{[3]float64{}, [3]float64{}},
		{rgb(20, 0.9, 0.8), rgb(20, 0.9, 0.8)},   // already fire
		{rgb(350, 0.9, 0.8), rgb(350, 0.9, 0.8)}, // red, past the feather (345 + 10 > 350? no: 5 inside it)
	} {
		got := fireKey(c.in, testFire)
		if c.in == rgb(350, 0.9, 0.8) {
			// 5 degrees past the window: half the fire colour
			n := rgb(fireHue(0.8, testFire), 0.9, 0.8)
			for i := range n {
				n[i] = c.in[i] + 0.5*(n[i]-c.in[i])
			}
			c.want = n
		}
		if !near(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
	if h := fireHue(0.55, testFire); h != 24 {
		t.Errorf("hue at 0.55: %v", h)
	}
	px := []byte{80, 20, 160, 255, 128, 128, 128, 7, 3, 1, 5, 255} // purple, grey, near-black noise
	if !FirePixels(px, testFire) || px[0] <= px[2] || !bytes.Equal(px[4:8], []byte{128, 128, 128, 7}) ||
		!bytes.Equal(px[8:], []byte{3, 1, 5, 255}) {
		t.Errorf("pixels %v", px)
	}
}

// With Dark, a dark key keeps the original's luminance and DarkSat of its saturation (a dark indigo becomes a faint
// warm charcoal, not a brown haze), a bright one its value and saturation, one between a blend.
func TestFireKeyDark(t *testing.T) {
	rc := testFire
	rc.Dark = [2]float64{0.35, 0.75}
	rc.DarkSat = 0.25
	indigo := rgb(258, 0.88, 0.26)
	got := fireKey(indigo, rc)
	if math.Abs(luma(got)-luma(indigo)) > 1e-9 {
		t.Errorf("dark indigo: %v, luminance %v, want %v", got, luma(got), luma(indigo))
	}
	if h, s, _ := hsv(got); math.Abs(h-13.2) > 1e-6 || math.Abs(s-0.22) > 1e-6 { // charcoal with a warm hint
		t.Errorf("dark indigo: hue %v saturation %v", h, s)
	}
	if !near(fireKey(rgb(300, 1, 1), rc), rgb(44, 1, 1)) {
		t.Errorf("bright magenta: %v", fireKey(rgb(300, 1, 1), rc))
	}
	mid := rgb(280, 0.9, 0.55)
	plain, dark := fireKey(mid, testFire), fireKey(mid, rc)
	if !(luma(dark) < luma(plain) && luma(dark) > luma(mid)) {
		t.Errorf("mid key: %v (plain %v, original luminance %v)", dark, plain, luma(mid))
	}
	if g := fireKey(rgb(20, 0.9, 0.2), rc); !near(g, rgb(20, 0.9, 0.2)) {
		t.Errorf("a dark orange changed: %v", g)
	}
}

// tan is the zone fire must avoid (fix round 3): a light warm colour of low saturation (tan, beige, khaki, olive).
func tan(c [3]float64) bool {
	h, s, v := hsv(c)
	return h >= 10 && h <= 75 && s >= 0.16 && s <= 0.6 && v >= 0.45
}

// The fire recolour (SKIN2h's, skin2lRecolor) never lands a key or a palette entry in the tan zone nor past hue 42 (yellow-green over the grass):
// every cold input of a grid (and every input at all for a palette) comes out saturated or neutral (fix round 3).
func TestFireNoTan(t *testing.T) {
	rc := skin2lRecolor
	bad := 0
	for h := 0.0; h < 360; h += 5 {
		for sat := 0.05; sat <= 1.0001; sat += 0.05 {
			for v := 0.05; v <= 1.2001; v += 0.05 {
				in := rgb(h, sat, v)
				outs := [][3]float64{fireColorAll(in, rc, 1)} // a palette entry: every input
				if fireWeight(h, rc) == 1 {                   // a key fully in the window (the feather blends)
					outs = append(outs, fireKey(in, rc))
				}
				for _, out := range outs {
					if near(out, in) { // left alone (outside the window, grey)
						continue
					}
					oh, os, _ := hsv(out)
					if tan(out) || (os > 0.05 && oh > 42 && oh < 340) {
						if bad < 10 {
							t.Errorf("%v (h %v s %.2f v %.2f) -> %v", in, h, sat, v, out)
						}
						bad++
					}
				}
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d recoloured colours tan or past hue 42", bad)
	}
	// the round-3 cases: pale lavender becomes amber or yellow, not peach; a near-white stays near white
	if _, s, _ := hsv(fireKey(rgb(270, 0.3, 0.9), rc)); s < 0.75 {
		t.Errorf("pale lavender: saturation %v", s)
	}
	if _, s, _ := hsv(fireKey(rgb(270, 0.1, 0.95), rc)); s > 0.1001 {
		t.Errorf("near white: saturation %v", s)
	}
}

// redFlame is SKIN2k's target for a dark key of a red-flame copy: a saturated red to red-orange (hue 0-15, saturation
// 0.9 or more), never black, charcoal, brown, maroon, violet, tan or olive.
func redFlame(c [3]float64) bool {
	h, s, v := hsv(c)
	return (h <= 15 || h >= 359.5) && s >= 0.9 && v > 0
}

// SKIN2k: in the red-flame style every dark key of a component that draws dark (alpha-blended smoke, a spawner's
// tint) becomes a bright saturated red, black included (deep red at 0, red-orange towards Dark[1]); an additive
// component's dark key a red of its own value (black stays black); bright keys as in the charcoal style; and no
// red-flame colour, key, texel or palette entry, lands in the tan zone, past hue 42 or in violet.
func TestFireRedFlame(t *testing.T) {
	rc := skin2lRecolor
	for _, in := range [][3]float64{{}, {0.01, 0.003, 0.01}, rgb(296, 0.88, 0.16), rgb(258, 0.88, 0.26),
		rgb(11, 0.22, 0.07), {0.2, 0.2, 0.2}, rgb(30, 0.9, 0.25), rgb(0, 1, 0.3)} {
		out := styledKey(in, rc, styleRedFlame, true)
		if !redFlame(out) {
			t.Errorf("smoke key %v -> %v, not a red flame", in, out)
		}
		if _, _, v := hsv(out); v < rc.RedFlame.Value[0]-1e-9 {
			t.Errorf("smoke key %v -> %v: value %v, want at least %v", in, out, v, rc.RedFlame.Value[0])
		}
		light := styledKey(in, rc, styleRedFlame, false)
		if _, _, v := hsv(in); v > 0.02 && !redFlame(light) {
			t.Errorf("light key %v -> %v, not a red", in, light)
		}
		if _, _, v := hsv(light); math.Abs(v-func() float64 { _, _, v := hsv(in); return v }()) > 1e-9 {
			t.Errorf("light key %v -> %v: its value changed", in, light)
		}
	}
	if out := styledKey([3]float64{}, rc, styleRedFlame, false); out != [3]float64{} {
		t.Errorf("an additive black key: %v, want black", out)
	}
	if h, _, v := hsv(styledKey([3]float64{}, rc, styleRedFlame, true)); h != rc.RedFlame.Hue[0] || v != rc.RedFlame.Value[0] {
		t.Errorf("black smoke: hue %v value %v", h, v)
	}
	for _, in := range [][3]float64{rgb(300, 1, 1), rgb(311, 0.8, 0.96), {1, 1, 1}, rgb(40, 1, 1)} { // bright: as before
		for _, smoke := range []bool{false, true} {
			if a, b := styledKey(in, rc, styleRedFlame, smoke), fireKey(in, rc); !near(a, b) {
				t.Errorf("bright key %v: %v, charcoal style %v", in, a, b)
			}
		}
	}
	if a, b := styledKey(rgb(258, 0.88, 0.26), rc, styleCharcoal, true), fireKey(rgb(258, 0.88, 0.26), rc); a != b {
		t.Errorf("the charcoal style changed: %v, %v", a, b)
	}
	bad := 0
	for h := 0.0; h < 360; h += 5 {
		for sat := 0.0; sat <= 1.0001; sat += 0.05 {
			for v := 0.0; v <= 1.2001; v += 0.05 {
				in := rgb(h, sat, v)
				outs := [][3]float64{redFlameColor(in, rc, 1, false, true)} // a palette entry: every input
				if fireWeight(h, rc) == 1 || v < rc.Dark[1] {               // a key in the window or dark (the feather blends)
					outs = append(outs, redFlameColor(in, rc, 1, true, false), redFlameColor(in, rc, 1, false, false))
				}
				for _, out := range outs {
					if near(out, in) {
						continue
					}
					oh, os, _ := hsv(out)
					if tan(out) || (os > 0.05 && oh > 42 && oh < 340) {
						if bad < 10 {
							t.Errorf("%v (h %v s %.2f v %.2f) -> %v", in, h, sat, v, out)
						}
						bad++
					}
				}
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d red-flame colours tan, past hue 42 or violet", bad)
	}
}

// recordOf is a minimal record of a component reader (every count 0) with the colour keys put into its first
// Vec3Vector, and its offsets.
func recordOf(t *testing.T, read func(r *reader) compRec, keys ...[3]float32) ([]byte, compRec) {
	t.Helper()
	r := &reader{d: make([]byte, 4096)}
	c := read(r)
	if r.err != nil {
		t.Fatal(r.err)
	}
	b := append([]byte(nil), r.d[:r.p]...)
	if len(keys) > 0 {
		at := c.colors[0]
		var k []byte
		for _, key := range keys {
			for _, f := range key {
				k = binary.LittleEndian.AppendUint32(k, math.Float32bits(f))
			}
		}
		binary.BigEndian.PutUint32(b[at:], uint32(len(keys)))
		b = append(b[:at+4], append(k, b[at+4:]...)...)
	}
	r = &reader{d: append(b, make([]byte, 64)...)}
	c = read(r)
	c.start, c.end = 0, r.p
	return b, c
}

func particleRec(r *reader) compRec {
	col := r.particle()
	return compRec{colors: []int{col}, texture: col + 4 + 12*int(binary.BigEndian.Uint32(r.d[col:])) + 12, effect: -1, model: -1}
}

// madeUpFireDir is a made-up directory: sections 1, 2, 14, 49 and 5 (5 unread), the materials, the effects, exports.
func madeUpFireDir(sections map[int][][]byte, mats [][]byte, effects [][][]byte, exports map[int]string) []byte {
	be := binary.BigEndian
	d := be.AppendUint16(nil, 4)
	for _, typ := range []int{1, 2, 5, 14, 49} {
		sec := be.AppendUint32(nil, uint32(len(sections[typ])))
		for _, r := range sections[typ] {
			sec = append(sec, r...)
		}
		d = be.AppendUint16(d, uint16(typ))
		d = be.AppendUint16(d, 2)
		d = be.AppendUint32(d, uint32(len(sec)))
		d = append(d, sec...)
	}
	d = be.AppendUint16(d, 0xFFFF)
	sec := be.AppendUint32(nil, uint32(len(mats)))
	for _, m := range mats {
		sec = append(sec, m...)
	}
	d = be.AppendUint16(d, 1)
	d = be.AppendUint16(d, 0)
	d = be.AppendUint32(d, uint32(len(sec)))
	d = append(d, sec...)
	d = be.AppendUint16(d, 0xFFFF)
	d = be.AppendUint16(d, 1)
	d = be.AppendUint32(d, uint32(len(effects)))
	for _, blocks := range effects {
		d = append(d, make([]byte, 25)...)
		d = be.AppendUint32(d, 0)
		d = append(d, make([]byte, 16)...)
		d = be.AppendUint32(d, uint32(len(blocks)))
		for _, b := range blocks {
			d = append(d, b...)
		}
	}
	for i := 0; i < len(effects); i++ {
		if n, ok := exports[i]; ok {
			d = be.AppendUint32(d, uint32(i))
			d = be.AppendUint64(d, uint64(bmdl.FNV1(n)))
		}
	}
	d = be.AppendUint32(d, 0xFFFFFFFF)
	d = be.AppendUint32(d, 0xFFFFFFFF)
	return be.AppendUint32(d, 0)
}

// madeUpMaterial is a MaterialDescription with one param: name 2 (the texture), type 6.
func madeUpMaterial(id uint64, texture uint64) []byte {
	be := binary.BigEndian
	b := be.AppendUint64(nil, id)
	b = be.AppendUint64(b, 0xABCD)
	b = be.AppendUint32(b, 2)
	b = be.AppendUint64(b, 0x10040) // a type-1 param first
	b = append(b, 1)
	b = be.AppendUint32(b, 7)
	b = be.AppendUint64(b, 2)
	b = append(b, 6)
	return be.AppendUint64(b, texture)
}

var testFireSkin = content.CustomSkin{
	Art: &content.SkinArt{Folder: "ember"},
	Fire: &content.SkinFire{Hero: "Heroes/X", Recolor: testFire,
		Textures: []content.FxFile{{Archive: "t.snap", Path: "textures/effects/vfx_bubble.dds"}},
		Models:   []string{"Heroes/X/shared/models/m.bmdl"}},
}

// A fire copy of a made-up effect: its whole tree copied (particles, a spawner and the effect it spawns, a nested
// effect, a ribbon, the swapped model; a particle two of its effects name copied once), every curve recoloured, the
// swapped texture and a material naming it copied, the other model and the unread type-5 block shared; every shipped
// byte where it was; refusals.
func TestFireEffdir(t *testing.T) {
	be := binary.BigEndian
	purple := [3]float32{0.8, 0.1, 1}
	bubble := uint64(bmdl.FNV1("textures/effects/vfx_bubble.dds"))
	p0, p0c := recordOf(t, particleRec, purple, [3]float32{})
	be.PutUint64(p0[p0c.texture:], bubble)
	p1, p1c := recordOf(t, particleRec, [3]float32{1, 1, 1})
	be.PutUint64(p1[p1c.texture:], 0x1234) // the material naming the bubble
	p2, p2c := recordOf(t, particleRec, [3]float32{0.5, 0.5, 0.5})
	be.PutUint64(p2[p2c.texture:], 0x5678) // a material naming another texture
	s0, s0c := recordOf(t, func(r *reader) compRec { return r.spawner(2) }, purple)
	be.PutUint32(s0[s0c.effect:], 1) // spawns effect 1
	r0, r0c := recordOf(t, func(r *reader) compRec { return r.ribbon(2) }, purple)
	be.PutUint64(r0[r0c.texture:], uint64(bmdl.FNV1("textures/effects/vfx_ribbon03.dds")))
	m0, m0c := recordOf(t, func(r *reader) compRec { return r.modelComp() })
	copy(m0[m0c.model:], "Heroes/X/shared/models/m.bmdl")
	m1, m1c := recordOf(t, func(r *reader) compRec { return r.modelComp() })
	copy(m1[m1c.model:], "Heroes/X/shared/models/other.bmdl")
	d := madeUpFireDir(map[int][][]byte{1: {p0, p1, p2}, 2: {s0}, 5: {{0xEE}}, 14: {r0}, 49: {m0, m1}},
		[][]byte{madeUpMaterial(0x1234, bubble), madeUpMaterial(0x5678, 0x9999)},
		[][][]byte{
			{madeUpBlock(1, 0), madeUpBlock(2, 0), madeUpBlock(0, 2), madeUpBlock(14, 0), madeUpBlock(49, 0),
				madeUpBlock(49, 1), madeUpBlock(5, 0)},
			{madeUpBlock(1, 1)},
			{madeUpBlock(1, 2), madeUpBlock(1, 0)},
			{madeUpBlock(1, 2)},
		}, map[int]string{0: "fx_a", 3: "fx_b"})
	ol, err := readFull(d)
	if err != nil {
		t.Fatal(err)
	}
	out, err := fireEffdir(d, testFireSkin, []FireEffect{{From: "fx_a", Name: "fx_a_fire"}})
	if err != nil {
		t.Fatal(err)
	}
	nl, err := readFull(out)
	if err != nil {
		t.Fatal(err)
	}
	for typ, want := range map[int]int{1: 3, 2: 1, 14: 1, 49: 1} {
		if got := len(nl.sections[typ].recs) - len(ol.sections[typ].recs); got != want {
			t.Errorf("type %d: %d copies, want %d", typ, got, want)
		}
		for i, r := range ol.sections[typ].recs {
			q := nl.sections[typ].recs[i]
			if !bytes.Equal(d[r.start:r.end], out[q.start:q.end]) {
				t.Errorf("type %d record %d changed", typ, i)
			}
		}
	}
	if len(nl.effects) != 7 || len(nl.mats) != 3 || len(nl.exports) != 3 {
		t.Fatalf("%d effects, %d materials, %d exports", len(nl.effects), len(nl.mats), len(nl.exports))
	}
	for i, e := range ol.effects {
		if q := nl.effects[i]; !bytes.Equal(d[e.start:e.end], out[q.start:q.end]) {
			t.Errorf("effect %d changed", i)
		}
	}
	if x := nl.exports[2]; x != [2]uint64{4, uint64(bmdl.FNV1("fx_a_fire"))} {
		t.Errorf("export %v", x)
	}
	idx := func(e effectSpan, k int) int { return int(be.Uint32(out[e.blocks[k][2]:])) }
	e0 := nl.effects[4]
	want := []int{3, 1, 6, 1, 2, 1, 0} // particle 3, spawner 1, nested effect 6, ribbon 1, model 2, model 1, type 5 0
	for k, w := range want {
		if got := idx(e0, k); got != w {
			t.Errorf("the copy's block %d names %d, want %d", k, got, w)
		}
	}
	if sp := nl.sections[2].recs[1]; be.Uint32(out[sp.effect:]) != 5 {
		t.Errorf("the spawner's copy spawns %d, want 5 (effect 1's copy)", be.Uint32(out[sp.effect:]))
	}
	if e2 := nl.effects[6]; idx(e2, 0) != 5 || idx(e2, 1) != 3 {
		t.Errorf("the nested copy names %d, %d (want 5, 3: particle 0 copied once)", idx(e2, 0), idx(e2, 1))
	}
	// colours: the purple keys fire, the white and grey ones kept
	key := func(r compRec, k int) [3]float64 {
		var c [3]float64
		for j := range c {
			c[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[r.colors[0]+4+12*k+4*j:])))
		}
		return c
	}
	for _, r := range []compRec{nl.sections[1].recs[3], nl.sections[2].recs[1], nl.sections[14].recs[1]} {
		if h, s, v := hsv(key(r, 0)); h < 40 || h > 46 || s < 0.85 || v != 1 {
			t.Errorf("a purple key became %v/%v/%v", h, s, v)
		}
	}
	if c := key(nl.sections[1].recs[4], 0); c != [3]float64{1, 1, 1} {
		t.Errorf("the white key became %v", c)
	}
	// textures: the bubble swapped, the material naming it copied, the other material and the ribbon's texture kept
	nb := uint64(bmdl.FNV1("Heroes/X/ember/textures/fire_vfx_bubble.dds"))
	if k := be.Uint64(out[nl.sections[1].recs[3].texture:]); k != nb {
		t.Errorf("the bubble's copy draws %#x", k)
	}
	mid := be.Uint64(out[nl.sections[1].recs[4].texture:])
	m := nl.mats[2]
	if mid == 0x1234 || nl.matByID[mid] != 2 || be.Uint64(out[m.texAt:]) != nb ||
		!bytes.Equal(out[m.start+8:m.texAt], d[ol.mats[0].start+8:ol.mats[0].texAt]) {
		t.Errorf("the material's copy: id %#x", mid)
	}
	if k := be.Uint64(out[nl.sections[1].recs[5].texture:]); k != 0x5678 {
		t.Errorf("the other material became %#x", k)
	}
	if k := be.Uint64(out[nl.sections[14].recs[1].texture:]); k != uint64(bmdl.FNV1("textures/effects/vfx_ribbon03.dds")) {
		t.Errorf("the ribbon's texture became %#x", k)
	}
	mp := out[nl.sections[49].recs[2].model:]
	if !bytes.HasPrefix(mp, []byte("Heroes/X/ember/models/fire_m.bmdl\x00")) {
		t.Errorf("the model's copy: %q", mp[:40])
	}
	// refusals
	for _, f := range [][]FireEffect{{{From: "fx_a", Name: "fx_b"}}, {{From: "fx_c", Name: "fx_d"}},
		{{From: "fx_a", Name: "x"}, {From: "fx_b", Name: "x"}}} {
		if _, err := fireEffdir(d, testFireSkin, f); err == nil {
			t.Errorf("%v taken", f)
		}
	}
	if _, err := FireEffects(content.CustomSkin{Events: []content.SkinEvent{{Look: content.LookFire}}}); err == nil {
		t.Error("a fire event without the skin's Fire taken")
	}
	two := content.CustomSkin{Art: testFireSkin.Art, Fire: testFireSkin.Fire, Events: []content.SkinEvent{
		{Look: content.LookFire, Effects: []content.EffectAlias{{From: "a", Name: "n"}}},
		{Look: content.LookFire, Effects: []content.EffectAlias{{From: "b", Name: "n"}}}}}
	if _, err := FireEffects(two); err == nil {
		t.Error("one name from two sources taken")
	}
}

// SKIN2j: a spawner names a component by type and index (+0x110, +0x10C); a fire copy of one that spawns another
// type than an effect (build 854: Kindra's powerup spawns light 77, type 0xA) keeps the index, so the copy shares the
// component (SKIN2h treated every index as an effect's and wrote a copy's index past the light table: the crash). A
// spawned component past its table, or a directory with a dangling index, is refused.
func TestFireEffdirSpawnedComponent(t *testing.T) {
	be := binary.BigEndian
	purple := [3]float32{0.8, 0.1, 1}
	spawner := func(typ, idx uint32) []byte {
		s, sc := recordOf(t, func(r *reader) compRec { return r.spawner(2) }, purple)
		be.PutUint32(s[sc.effect:], idx)
		be.PutUint32(s[sc.etype:], typ)
		return s
	}
	dir := func(typ, idx uint32) []byte {
		return madeUpFireDir(map[int][][]byte{2: {spawner(typ, idx)}, 5: {{0xEE}}},
			[][]byte{madeUpMaterial(0x1234, 0x9999)},
			[][][]byte{{madeUpBlock(2, 0)}, {madeUpBlock(5, 0)}, {madeUpBlock(5, 0)}}, map[int]string{0: "fx_a"})
	}
	d := dir(5, 0) // spawns component 0 of type 5 (one record)
	out, err := fireEffdir(d, testFireSkin, []FireEffect{{From: "fx_a", Name: "fx_a_fire"}})
	if err != nil {
		t.Fatal(err)
	}
	nl, err := readFull(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(nl.effects) != 4 || len(nl.sections[typeSpawner].recs) != 2 {
		t.Fatalf("%d effects, %d spawners (want 4, 2: only the effect and its spawner copied)", len(nl.effects), len(nl.sections[typeSpawner].recs))
	}
	sp := nl.sections[typeSpawner].recs[1]
	if typ, idx := be.Uint32(out[sp.etype:]), be.Uint32(out[sp.effect:]); typ != 5 || idx != 0 {
		t.Errorf("the spawner's copy spawns component %d of type %d, want 0 of type 5 (shared)", idx, typ)
	}
	if bad := danglingIndexes(out, nl); len(bad) > 0 {
		t.Errorf("dangling: %v", bad)
	}
	for _, c := range [][2]uint32{{5, 1}, {0xA, 0}} { // past type 5's one record; a type with no section
		if _, err := fireEffdir(dir(c[0], c[1]), testFireSkin, []FireEffect{{From: "fx_a", Name: "fx_a_fire"}}); err == nil {
			t.Errorf("a spawner of component %d of type %d taken", c[1], c[0])
		}
	}
	// the check itself: a spawner of type 5 component 3 in a directory refused, the shipped-like one taken
	l, err := readFull(dir(5, 3))
	if err != nil {
		t.Fatal(err)
	}
	if err := checkIndexes(dir(5, 3), l); err == nil {
		t.Error("a spawner past its table passed checkIndexes")
	}
	if l, err = readFull(d); err != nil || checkIndexes(d, l) != nil {
		t.Errorf("the made-up directory: %v", err)
	}
}

// fireTree walks an effect's tree in the shipped directory and its copy in step: the same blocks (the same bytes
// before each index), each component copied (indexes past the shipped ones) but the shared ones (models not
// swapped, other types), each copy the source's bytes but for its colour keys (fireKey of the source's), its texture
// key (swapped or the source's), its spawned effect and its model path. style is the copy's dark style (SKIN2k):
// its keys are styledKey's, its textures the style's copies; a red-flame copy drawing a texture's charcoal copy, or
// with a dark key outside the red-flame range, is reported (stats "redflame dark keys" counts the dark keys met).
func fireTree(t *testing.T, old, d []byte, ol, nl *fullLayout, style, src, cp int, texs [nStyles]map[uint64]uint64, models map[string]string, seen map[[2]int]bool, stats map[string]int) {
	be := binary.BigEndian
	tex := texs[style]
	rc := skin2lRecolor
	if seen[[2]int{style, src}] {
		return
	}
	seen[[2]int{style, src}] = true
	stats["effects"]++
	if cp < len(ol.effects) {
		t.Fatalf("effect %d's copy is shipped effect %d", src, cp)
	}
	se, ce := ol.effects[src], nl.effects[cp]
	if len(se.blocks) != len(ce.blocks) {
		t.Fatalf("effect %d: %d blocks, copy %d", src, len(se.blocks), len(ce.blocks))
	}
	for k, b := range se.blocks {
		cb := ce.blocks[k]
		if !bytes.Equal(old[b[1]:b[2]], d[cb[1]:cb[2]]) {
			t.Errorf("effect %d block %d differs before its index", src, k)
		}
		si, ci := int(be.Uint32(old[b[2]:])), int(be.Uint32(d[cb[2]:]))
		typ := b[0]
		if typ == typeNested {
			fireTree(t, old, d, ol, nl, style, si, ci, texs, models, seen, stats)
			continue
		}
		sec, nsec := ol.sections[typ], nl.sections[typ]
		if sec == nil {
			if si != ci {
				t.Errorf("effect %d: the type-%d block isn't shared", src, typ)
			}
			stats["shared"]++
			continue
		}
		r := sec.recs[si]
		if typ == typeModel {
			p := string(bytes.TrimRight(old[r.model:r.model+modelPathSize], "\x00"))
			if _, ok := models[strings.ToLower(p)]; !ok {
				if si != ci {
					t.Errorf("effect %d: model %s isn't shared", src, p)
				}
				stats["shared"]++
				continue
			}
		}
		if ci < len(sec.recs) {
			t.Fatalf("effect %d: its type-%d component %d isn't copied", src, typ, si)
		}
		stats[map[int]string{1: "particles", 2: "spawners", 14: "ribbons", 49: "models"}[typ]]++
		q := nsec.recs[ci]
		a, c := append([]byte(nil), old[r.start:r.end]...), append([]byte(nil), d[q.start:q.end]...)
		if len(a) != len(c) {
			t.Fatalf("effect %d: component %d/%d's copy has %d bytes, %d", src, typ, si, len(c), len(a))
		}
		for _, at := range r.colors {
			at -= r.start
			for k := 0; k < int(be.Uint32(a[at:])); k++ {
				var x, y [3]float64
				for j := range x {
					o := at + 4 + 12*k + 4*j
					x[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(a[o:])))
					y[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(c[o:])))
					copy(a[o:o+4], c[o:o+4])
				}
				smoke := drawsDark(old, r)
				if f := styledKey(x, rc, style, smoke); math.Abs(f[0]-y[0])+math.Abs(f[1]-y[1])+math.Abs(f[2]-y[2]) > 1e-5 {
					t.Errorf("component %d/%d key %d: %v, want %v", typ, si, k, y, f)
				}
				if _, _, v := hsv(x); style == styleRedFlame && v < rc.Dark[0] && (smoke || v > 0.02) {
					stats["redflame dark keys"]++
					if !redFlame(y) {
						t.Errorf("component %d/%d key %d: the dark key %v became %v, not a red flame", typ, si, k, x, y)
					}
				}
				if _, _, v := hsv(x); style == styleCharcoal && v < rc.Dark[0] && v > 0.02 { // SKIN2l: charcoal stays
					stats["charcoal dark keys"]++
					if _, s, _ := hsv(y); s > 0.3 {
						t.Errorf("component %d/%d key %d: the dark key %v became %v, not a charcoal", typ, si, k, x, y)
					}
				}
				if h, s, v := hsv(y); s > 0.3 && v > 0.05 && h > 60 && h < 340 {
					t.Errorf("component %d/%d key %d still cold: %v", typ, si, k, y)
					stats["cold"]++
				}
			}
		}
		if r.texture >= 0 {
			at := r.texture - r.start
			ok, nk := be.Uint64(a[at:]), be.Uint64(c[at:])
			want := ok
			if w, sw := tex[ok]; sw {
				want = w
				stats["swapped textures"]++
				stats[fmt.Sprintf("draws %d %#x", style, ok)]++
				if style == styleRedFlame && w == texs[styleCharcoal][ok] {
					t.Errorf("component %d/%d: a red-flame copy draws %#x's charcoal copy (add it to RedFlameTextures)", typ, si, ok)
				}
			} else if mi, isMat := ol.matByID[ok]; isMat {
				om := ol.mats[mi]
				swapped := false
				for _, tat := range om.texAts { // every texture param: param 3 is a palette (fix round 2)
					if w, sw := tex[be.Uint64(old[tat:])]; sw {
						swapped = true
						stats[fmt.Sprintf("draws %d %#x", style, be.Uint64(old[tat:]))]++
						if style == styleRedFlame && w == texs[styleCharcoal][be.Uint64(old[tat:])] {
							t.Errorf("component %d/%d: a red-flame copy's material %#x draws %#x's charcoal copy (add it to RedFlameTextures)", typ, si, ok, be.Uint64(old[tat:]))
						}
					}
				}
				if swapped {
					m := nl.mats[nl.matByID[nk]]
					if nk == ok || len(m.texAts) != len(om.texAts) {
						t.Errorf("component %d/%d: material %#x not copied", typ, si, ok)
					} else {
						for j, tat := range om.texAts {
							w, sw := tex[be.Uint64(old[tat:])]
							if !sw {
								w = be.Uint64(old[tat:])
							}
							if be.Uint64(d[m.texAts[j]:]) != w {
								t.Errorf("component %d/%d: material %#x param %d draws %#x, want %#x", typ, si, ok, j,
									be.Uint64(d[m.texAts[j]:]), w)
							}
						}
					}
					want = nk
					stats["swapped materials"]++
				}
			}
			if nk != want {
				t.Errorf("component %d/%d draws key %#x, want %#x", typ, si, nk, want)
			}
			copy(a[at:at+8], c[at:at+8])
		}
		if r.effect >= 0 { // SKIN2j: an effect it spawns is copied, a light (or another type) shared
			at := r.effect - r.start
			if child := be.Uint32(a[at:]); child != 0xFFFFFFFF {
				switch ct := be.Uint32(a[r.etype-r.start:]); ct {
				case typeNested:
					fireTree(t, old, d, ol, nl, style, int(child), int(be.Uint32(c[at:])), texs, models, seen, stats)
				case 1, 2, 14, 49:
					t.Errorf("component %d/%d spawns a type-%d component (none in build 854)", typ, si, ct)
				default:
					if got := be.Uint32(c[at:]); got != child {
						t.Errorf("component %d/%d spawns type-%d component %d, the copy %d (shared: the same)", typ, si, ct, child, got)
					}
					stats[fmt.Sprintf("spawned type %d shared", ct)]++
				}
			}
			copy(a[at:at+4], c[at:at+4])
		}
		if r.model >= 0 {
			at := r.model - r.start
			p := string(bytes.TrimRight(a[at:at+modelPathSize], "\x00"))
			np := string(bytes.TrimRight(c[at:at+modelPathSize], "\x00"))
			if np != models[strings.ToLower(p)] {
				t.Errorf("model %s's copy draws %s", p, np)
			}
			copy(a[at:at+modelPathSize], c[at:at+modelPathSize])
		}
		if !bytes.Equal(a, c) {
			t.Errorf("component %d/%d's copy differs beyond its colours, texture, effect and model", typ, si)
		}
	}
}

// danglingIndexes lists every index of a directory past its table (SKIN2j), with the tables' sizes read here from the
// component sections' headers (not readFull's counts): each effect block's (type, index), each spawner's (+0x110
// type, +0x10C index), each export's effect.
func danglingIndexes(d []byte, l *fullLayout) []string {
	be := binary.BigEndian
	size := map[int]int{0: len(l.effects)}
	for p := 2; be.Uint16(d[p:]) != 0xFFFF; {
		t, n := int(be.Uint16(d[p:])), int(be.Uint32(d[p+4:]))
		size[t] = int(be.Uint32(d[p+8:]))
		p += 8 + n
	}
	var bad []string
	check := func(what string, typ int, idx uint32) {
		if n, ok := size[typ]; !ok || int(idx) >= n {
			bad = append(bad, fmt.Sprintf("%s: type %d index %d of %d", what, typ, idx, n))
		}
	}
	for i, e := range l.effects {
		for k, b := range e.blocks {
			check(fmt.Sprintf("effect %d block %d", i, k), b[0], be.Uint32(d[b[2]:]))
		}
	}
	for i, r := range l.sections[typeSpawner].recs {
		if idx := be.Uint32(d[r.effect:]); idx != 0xFFFFFFFF {
			check(fmt.Sprintf("spawner %d", i), int(be.Uint32(d[r.etype:])), idx)
		}
	}
	for _, x := range l.exports {
		check(fmt.Sprintf("export %#x", x[1]), 0, uint32(x[0]))
	}
	return bad
}

// Build 854, Ember's fire effects (SKIN2h): in every quality group the shipped directory read to its end with the
// copies appended: every shipped record, material, effect and export byte for byte where it was; each fire effect
// exported at a copy of its source, its whole tree copied in step (fireTree) with every key recoloured and no cold
// key left, the six textures and eight models swapped; the default's effects untouched (skipped without the game
// files). DAWNGATE_SKINS_OUT=<folder> also writes the package there.
func TestEffectsPackageFireGame(t *testing.T) {
	in := testgame.Read(t, "Effects.package")
	s := skin2lEmber()
	fires, err := FireEffects(s)
	if err != nil {
		t.Fatal(err)
	}
	if len(fires) != 26 {
		t.Errorf("%d fire effects (Kindra's 25 ability effects and the red-flame copy of the basic hit the Q and the W's minion hit play)", len(fires))
	}
	out, err := EffectsPackage(in, []content.CustomSkin{s})
	if err != nil {
		t.Fatal(err)
	}
	if n := EffectCount([]content.CustomSkin{s}); n != 8+26 {
		t.Errorf("%d effects", n)
	}
	tex, models, err := fireMaps(s)
	if err != nil {
		t.Fatal(err)
	}
	shipped, _ := dbpf.Parse(in)
	made, err := dbpf.Parse(out)
	if err != nil || len(made.Entries) != 4 {
		t.Fatalf("%v", err)
	}
	groups := map[uint32][]byte{}
	for _, e := range shipped.Entries {
		if e.Type == effdirType && e.Instance == effdirInstance {
			groups[e.Group], _ = shipped.Read(e)
		}
	}
	for _, e := range made.Entries {
		d, _ := made.Read(e)
		old := groups[e.Group]
		ol, err := readFull(old)
		if err != nil {
			t.Fatal(err)
		}
		nl, err := readFull(d)
		if err != nil {
			t.Fatalf("group %08x: %v", e.Group, err)
		}
		for typ, sec := range ol.sections {
			for i, r := range sec.recs {
				if q := nl.sections[typ].recs[i]; !bytes.Equal(old[r.start:r.end], d[q.start:q.end]) {
					t.Fatalf("group %08x: type %d record %d changed", e.Group, typ, i)
				}
			}
		}
		for i, m := range ol.mats {
			if q := nl.mats[i]; !bytes.Equal(old[m.start:m.end], d[q.start:q.end]) {
				t.Fatalf("group %08x: material %d changed", e.Group, i)
			}
		}
		for i, x := range ol.effects {
			if y := nl.effects[i]; !bytes.Equal(old[x.start:x.end], d[y.start:y.end]) {
				t.Fatalf("group %08x: effect %d changed", e.Group, i)
			}
		}
		for i, x := range ol.exports {
			if nl.exports[i] != x {
				t.Fatalf("group %08x: export %d changed", e.Group, i)
			}
		}
		if !bytes.Equal(old[ol.exportsEnd:], d[nl.exportsEnd:]) {
			t.Errorf("group %08x: the bytes after the exports changed", e.Group)
		}
		byKey, newKey := map[uint64]int{}, map[uint64]int{}
		for _, x := range ol.exports {
			byKey[x[1]] = int(x[0])
		}
		for _, x := range nl.exports {
			newKey[x[1]] = int(x[0])
		}
		stats := map[string]int{}
		seen := map[[2]int]bool{}
		for _, f := range fires {
			src, ok := byKey[uint64(bmdl.FNV1(f.From))]
			cp, ok2 := newKey[uint64(bmdl.FNV1(f.Name))]
			if !ok || !ok2 {
				t.Fatalf("group %08x: %s or %s not exported", e.Group, f.From, f.Name)
			}
			fireTree(t, old, d, ol, nl, f.Dark, src, cp, tex, models, seen, stats)
		}
		if got := len(nl.effects) - len(ol.effects); got != stats["effects"] {
			t.Errorf("group %08x: %d effects appended, %d in the trees", e.Group, got, stats["effects"])
		}
		for typ, name := range map[int]string{1: "particles", 2: "spawners", 14: "ribbons", 49: "models"} {
			if got := len(nl.sections[typ].recs) - len(ol.sections[typ].recs); got > stats[name] || got == 0 {
				t.Errorf("group %08x: %d %s appended, %d copies met in the trees", e.Group, got, name, stats[name])
			}
		}
		// SKIN2l: no charcoal copy draws a red-flame-only texture; per ability, the dark keys of the Q, W, E and R red
		// flame, those of her basic attacks and her passive charcoal
		only, _ := redFlameOnly(s)
		for k := range only {
			if stats[fmt.Sprintf("draws %d %#x", styleCharcoal, k)] > 0 {
				t.Errorf("group %08x: a charcoal copy draws %#x, which has only a red-flame copy", e.Group, k)
			}
		}
		perAbility := map[string]map[string]int{}
		for _, ev := range s.Events {
			if ev.Look != content.LookFire {
				continue
			}
			ab := emberAbility(ev.Event)
			want := styleRedFlame
			if ab == "basic" || ab == "passive" {
				want = styleCharcoal
			}
			if got, _ := darkStyle(ev.Dark); got != want {
				t.Errorf("%s (%s): dark style %d, want %d", ev.Event, ab, got, want)
			}
			if perAbility[ab] == nil {
				perAbility[ab] = map[string]int{}
			}
			for _, a := range ev.Effects {
				one := map[string]int{}
				fireTree(t, old, d, ol, nl, want, byKey[uint64(bmdl.FNV1(a.From))], newKey[uint64(bmdl.FNV1(a.Name))],
					tex, models, map[[2]int]bool{}, one)
				perAbility[ab]["red"] += one["redflame dark keys"]
				perAbility[ab]["charcoal"] += one["charcoal dark keys"]
			}
		}
		for ab, n := range perAbility {
			if red := ab != "basic" && ab != "passive"; (red && (n["red"] == 0 || n["charcoal"] > 0)) || (!red && (n["charcoal"] == 0 || n["red"] > 0)) {
				t.Errorf("group %08x: %s: %d red-flame and %d charcoal dark keys", e.Group, ab, n["red"], n["charcoal"])
			}
		}
		if e.Group == 0x40450202 {
			t.Logf("group %08x: dark keys per ability %v", e.Group, perAbility)
			t.Logf("group %08x: %d effects, %d particles, %d spawners, %d ribbons, %d models copied (records met: %v); "+
				"%d materials", e.Group, len(nl.effects)-len(ol.effects), len(nl.sections[1].recs)-len(ol.sections[1].recs),
				len(nl.sections[2].recs)-len(ol.sections[2].recs), len(nl.sections[14].recs)-len(ol.sections[14].recs),
				len(nl.sections[49].recs)-len(ol.sections[49].recs), stats, len(nl.mats)-len(ol.mats))
			if stats["models"] != 8 || stats["swapped textures"] == 0 || stats["swapped materials"] != 6 || len(nl.mats)-len(ol.mats) != 5 { // 5 materials (SKIN2j: 8 before, 3 of them in the tree of effect 77, copied by mistake for the powerup's light 77)
				t.Errorf("models %d, textures %d, materials %d", stats["models"], stats["swapped textures"], stats["swapped materials"])
			}
		}
		// SKIN2j: the powerup effect's spawner of light 77 (type 0xA) shares the light; SKIN2h wrote an effect copy's
		// index there (4686 of 108 lights) and the client crashed when the passive played on a kill.
		if stats["spawned type 10 shared"] != 1 {
			t.Errorf("group %08x: %d light spawners met in the trees, want 1 (the powerup's)", e.Group, stats["spawned type 10 shared"])
		}
		for _, p := range danglingIndexes(d, nl) {
			t.Errorf("group %08x: %s", e.Group, p)
		}
	}
	if dir := os.Getenv("DAWNGATE_SKINS_OUT"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, EffectsFile), out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Build 854, Ember's fire art (SKIN2h): the six textures recoloured (their saturated texels fire-coloured), the eight
// models copied with every texture path either the shipped one outside the hero's folder or a grey one, the Art's
// knife (the Q knife) or a fire copy, nothing else of the model changed (skipped without the game files).
// DAWNGATE_SKINS_OUT=<folder> also writes the files below it (for the previews).
func TestFireArtGame(t *testing.T) {
	s := skin2lEmber()
	archive := gameArchive(t)
	raw, _ := archive(s.Art.Archive)
	hero, err := openHero(raw)
	if err != nil {
		t.Fatal(err)
	}
	knife := "Heroes/ShadowAssassin/skin2l/textures/knife.dds" // the Art's (SKIN2: her knives' blades)
	files, err := fireArt(s, hero, archive, []snap.File{{Name: knife}})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string][]byte{}
	for _, f := range files {
		if !strings.HasPrefix(f.Name, "Heroes/ShadowAssassin/skin2l/textures/fire_") &&
			!strings.HasPrefix(f.Name, "Heroes/ShadowAssassin/skin2l/textures/redflame_") &&
			!strings.HasPrefix(f.Name, "Heroes/ShadowAssassin/skin2l/models/fire_") {
			t.Errorf("file %s outside the skin's fire names", f.Name)
		}
		if byName[strings.ToLower(f.Name)] != nil {
			t.Errorf("file %s twice", f.Name)
		}
		byName[strings.ToLower(f.Name)] = f.Data
	}
	only, err := redFlameOnly(s)
	if err != nil {
		t.Fatal(err)
	}
	mstyle, err := modelStyle(s)
	if err != nil {
		t.Fatal(err)
	}
	charcoal := 0
	for _, f := range s.Fire.Textures {
		b := byName[strings.ToLower(FireTexture(s, f.Path))]
		if only[uint64(bmdl.FNV1(f.Path))] { // SKIN2l: only the red-flame copy
			if b != nil {
				t.Errorf("%s: a charcoal copy, though red-flame only", f.Path)
			}
			continue
		}
		if b == nil {
			t.Fatalf("no copy of %s", f.Path)
		}
		checkFireTexture(t, f.Path, b)
		charcoal++
	}
	for _, p := range s.Fire.RedFlameTextures { // SKIN2k: the red-flame copies, their dark texels red
		b := byName[strings.ToLower(RedFlameTexture(s, p))]
		if b == nil {
			t.Fatalf("no red-flame copy of %s", p)
		}
		checkFireTexture(t, RedFlameTexture(s, p), b)
		checkRedFlameTexture(t, RedFlameTexture(s, p), b, s.Fire.Recolor)
	}
	modelTex := map[string]bool{}
	for _, m := range s.Fire.Models {
		b := byName[strings.ToLower(FireModel(s, m))]
		if b == nil {
			t.Fatalf("no copy of %s", m)
		}
		orig, _ := hero.read(m)
		om, err := bmdl.Decode(orig)
		if err != nil {
			t.Fatal(err)
		}
		nm, err := bmdl.Decode(b)
		if err != nil {
			t.Fatalf("%s's copy: %v", m, err)
		}
		if len(om.Materials) != len(nm.Materials) || len(om.Meshes) != len(nm.Meshes) {
			t.Fatalf("%s's copy has %d materials, %d meshes", m, len(nm.Materials), len(nm.Meshes))
		}
		swapped := 0
		for i, mat := range om.Materials {
			for k, tx := range mat.Textures {
				np := nm.Materials[i].Textures[k].Path
				switch {
				case np == tx.Path && !strings.HasPrefix(strings.ToLower(tx.Path), "heroes/shadowassassin/"):
				case np == tx.Path: // grey: kept
					src, _ := hero.read(tx.Path)
					if _, changed, _ := fireDDS(src, s.Fire.Recolor, mstyle); changed {
						t.Errorf("%s: %s kept though the recolour changes it", m, tx.Path)
					}
				case strings.EqualFold(np, knife):
					if !strings.HasSuffix(strings.ToLower(tx.Path), "/knife.dds") {
						t.Errorf("%s: %s takes the Art's knife", m, tx.Path)
					}
					swapped++
				case byName[strings.ToLower(np)] != nil:
					checkFireTexture(t, np, byName[strings.ToLower(np)])
					swapped++
					if !strings.EqualFold(np, fireTextureCopy(s, tx.Path, mstyle)) {
						t.Errorf("%s: %s -> %s, not its copy in the models' style", m, tx.Path, np)
					}
					if !modelTex[strings.ToLower(np)] && mstyle == styleRedFlame { // SKIN2l: red-flame model textures
						src, _ := hero.read(tx.Path)
						if _, _, px, err := dds.Decode(src); err == nil && coloredDark(px, s.Fire.Recolor) > 0 {
							checkRedFlameModelTexture(t, np, src, byName[strings.ToLower(np)], s.Fire.Recolor)
						}
					}
					modelTex[strings.ToLower(np)] = true
				default:
					t.Errorf("%s: %s -> %s, a file nobody makes", m, tx.Path, np)
				}
			}
		}
		if swapped == 0 {
			t.Errorf("%s: no texture swapped", m)
		}
		for i := range om.Meshes {
			if len(om.Meshes[i].Indices) != len(nm.Meshes[i].Indices) || len(om.Meshes[i].Positions) != len(nm.Meshes[i].Positions) {
				t.Errorf("%s: mesh %d changed", m, i)
			}
		}
		// nothing but the texture paths changed: the copy with the shipped paths put back is the shipped model
		tree, err := bmdl.Parse(b)
		if err != nil {
			t.Fatal(err)
		}
		mats, _ := tree.Root.F["model"].(*bmdl.Node).F["materials"].([]*bmdl.Node)
		for i, mat := range mats {
			texs, _ := mat.F["textures"].([]*bmdl.Node)
			for k, tx := range texs {
				tx.F["path"] = om.Materials[i].Textures[k].Path
				tx.F["path_hash"] = bmdl.FNV1(om.Materials[i].Textures[k].Path)
			}
		}
		back, err := bmdl.Write(tree)
		if err != nil || !bytes.Equal(back, orig) {
			t.Errorf("%s's copy differs from the shipped model beyond its texture paths (%v)", m, err)
		}
	}
	if len(files) != charcoal+len(s.Fire.RedFlameTextures)+len(s.Fire.Models)+len(modelTex) {
		t.Errorf("%d files", len(files))
	}
	t.Logf("%d fire files: %d charcoal textures, %d red-flame textures, %d models, %d model textures", len(files),
		charcoal, len(s.Fire.RedFlameTextures), len(s.Fire.Models), len(modelTex))
	if out := os.Getenv("DAWNGATE_SKINS_OUT"); out != "" {
		for _, f := range files {
			p := filepath.Join(out, "fire", filepath.FromSlash(f.Name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, f.Data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// coloredDark counts the coloured dark texels checkRedFlameTexture looks at (chroma 0.10 or more, value 0.05 to below
// Dark[1]).
func coloredDark(px []byte, rc content.FireRecolor) int {
	n := 0
	for i := 0; i+3 < len(px); i += 4 {
		c := [3]float64{float64(px[i]) / 255, float64(px[i+1]) / 255, float64(px[i+2]) / 255}
		mx, mn := math.Max(c[0], math.Max(c[1], c[2])), math.Min(c[0], math.Min(c[1], c[2]))
		if _, _, v := hsv(c); mx-mn >= 0.10 && v >= 0.05 && v < rc.Dark[1]-0.01 {
			n++
		}
	}
	return n
}

// checkRedFlameTexture (SKIN2k): a red-flame copy's coloured dark texels (chroma 0.10 or more, value 0.05 to below
// Dark[1]) are red (hue 340 to 15), none charcoal, brown or violet.
func checkRedFlameTexture(t *testing.T, name string, b []byte, rc content.FireRecolor) {
	t.Helper()
	_, _, px, err := dds.Decode(b)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	checkRedFlamePixels(t, name, px, rc, 15)
}

// checkRedFlamePixels: at most 5 % of the coloured dark texels (chroma 0.10 or more, value 0.05 to below Dark[1])
// outside hue 340 to maxHue.
func checkRedFlamePixels(t *testing.T, name string, px []byte, rc content.FireRecolor, maxHue float64) {
	t.Helper()
	n, bad := 0, 0
	for i := 0; i+3 < len(px); i += 4 {
		c := [3]float64{float64(px[i]) / 255, float64(px[i+1]) / 255, float64(px[i+2]) / 255}
		mx, mn := math.Max(c[0], math.Max(c[1], c[2])), math.Min(c[0], math.Min(c[1], c[2]))
		if h, _, v := hsv(c); mx-mn >= 0.10 && v >= 0.05 && v < rc.Dark[1]-0.01 {
			n++
			if h > maxHue && h < 340 { // 340-360: a crimson the 5:6:5 block colours make of a dark red (blue 8 of 255)
				if bad < 5 {
					t.Logf("%s texel %d: %v", name, i/4, px[i:i+4])
				}
				bad++
			}
		}
	}
	if n == 0 || bad*20 > n {
		t.Errorf("%s: %d of its %d coloured dark texels outside hue 340-%.0f", name, bad, n, maxHue)
	}
	t.Logf("%s: %d coloured dark texels, %d outside hue 340-%.0f", name, n, bad, maxHue)
}

// checkRedFlameModelTexture (SKIN2l): a model texture's red-flame copy before the block compression is
// checkRedFlamePixels' red (the recolour); the encoded copy only within the fire's hue cap (340 to 42: the swipe arcs'
// dark-red-to-orange gradients come out of the 4x4 blocks with dark texels at hue 15 to 39, the bright orange
// interpolated in; red at hue 0 to 12 before it).
func checkRedFlameModelTexture(t *testing.T, name string, src, b []byte, rc content.FireRecolor) {
	t.Helper()
	_, _, px, err := dds.Decode(src)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	firePixels(px, rc, false, styleRedFlame)
	checkRedFlamePixels(t, name+" (before the compression)", px, rc, 15)
	_, _, q, err := dds.Decode(b)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	checkRedFlamePixels(t, name, q, rc, 42)
}

// checkFireTexture: a copy decodes, and its saturated texels (s > 0.4, v > 0.2, weighted by alpha) are at least 95 %
// fire-coloured (hue 0 to 60 or above 340).
func checkFireTexture(t *testing.T, name string, b []byte) {
	t.Helper()
	w, h, px, err := dds.Decode(b)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if w == 1 || h == 1 { // a palette: every entry saturated fire or neutral, none tan or past hue 42 (fix round 3)
		bad := 0
		for i := 0; i+3 < len(px); i += 4 {
			c := [3]float64{float64(px[i]) / 255, float64(px[i+1]) / 255, float64(px[i+2]) / 255}
			if ph, ps, pv := hsv(c); pv >= 0.1 && (tan(c) || (ps > 0.12 && ph > 42 && ph < 340)) {
				if bad < 4 {
					t.Logf("%s entry %d: %v", name, i/4, px[i:i+4])
				}
				bad++
			}
		}
		if bad > 0 {
			t.Errorf("%s: %d of its %d entries tan or past hue 42", name, bad, len(px)/4)
		}
	}
	var fire, all float64
	for i := 0; i+3 < len(px); i += 4 {
		h, s, v := hsv([3]float64{float64(px[i]) / 255, float64(px[i+1]) / 255, float64(px[i+2]) / 255})
		if s <= 0.4 || v <= 0.2 {
			continue
		}
		w := float64(px[i+3]) / 255
		all += w
		if h <= 60 || h >= 340 {
			fire += w
		}
	}
	if all > 0 && fire/all < 0.95 {
		t.Errorf("%s: %.1f %% of its saturated texels in fire colours", name, 100*fire/all)
	}
}

// SKIN2k: one effect copied in both dark styles: a copy per style (its particles twice), the charcoal copy as before,
// the red-flame copy's dark keys red (a black key of an alpha-blended particle a bright red, one of an additive
// particle still black), its texture the red-flame copy and its material a copy of its own; without a red-flame
// texture the red-flame copy shares the charcoal material copy. Two styles for one name are refused.
func TestFireEffdirRedFlame(t *testing.T) {
	be := binary.BigEndian
	bubble := uint64(bmdl.FNV1("textures/effects/vfx_bubble.dds"))
	purple, black := [3]float32{0.25, 0.03, 0.3}, [3]float32{}
	p0, p0c := recordOf(t, particleRec, purple, black) // alpha-blended (slot byte +9 is 0): smoke
	be.PutUint64(p0[p0c.texture:], bubble)
	p1, p1c := recordOf(t, particleRec, purple, black)
	be.PutUint64(p1[p1c.texture:], 0x1234) // a material naming the bubble
	p1[p1c.texture+9] = 4                  // additive
	d := madeUpFireDir(map[int][][]byte{1: {p0, p1}}, [][]byte{madeUpMaterial(0x1234, bubble)},
		[][][]byte{{madeUpBlock(1, 0), madeUpBlock(1, 1)}}, map[int]string{0: "fx_a"})
	fires := []FireEffect{{From: "fx_a", Name: "fx_a_fire"}, {From: "fx_a", Name: "fx_a_red", Dark: styleRedFlame}}
	key := func(out []byte, r compRec, k int) [3]float64 {
		var c [3]float64
		for j := range c {
			c[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[r.colors[0]+4+12*k+4*j:])))
		}
		return c
	}
	for _, withTex := range []bool{true, false} {
		s := testFireSkin
		f := *s.Fire
		f.Recolor = skin2lRecolor // Ember's: Dark and RedFlame set
		if withTex {
			f.RedFlameTextures = []string{"textures/effects/vfx_bubble.dds"}
		}
		s.Fire = &f
		out, err := fireEffdir(d, s, fires)
		if err != nil {
			t.Fatal(err)
		}
		nl, err := readFull(out)
		if err != nil {
			t.Fatal(err)
		}
		if len(nl.sections[1].recs) != 6 || len(nl.effects) != 3 || len(nl.exports) != 3 {
			t.Fatalf("%d particles, %d effects, %d exports", len(nl.sections[1].recs), len(nl.effects), len(nl.exports))
		}
		ch, red := nl.sections[1].recs[2:4], nl.sections[1].recs[4:6]
		if c := key(out, ch[0], 1); c != [3]float64{} {
			t.Errorf("the charcoal copy's black smoke became %v", c)
		}
		if c := key(out, red[0], 1); !redFlame(c) {
			t.Errorf("the red-flame copy's black smoke became %v", c)
		}
		if c := key(out, red[0], 0); !redFlame(c) {
			t.Errorf("the red-flame copy's dark purple smoke became %v", c)
		}
		if c := key(out, red[1], 1); c != [3]float64{} {
			t.Errorf("the red-flame copy's additive black became %v", c)
		}
		if c := key(out, red[1], 0); !redFlame(c) {
			t.Errorf("the red-flame copy's additive dark purple became %v", c)
		}
		fire, rf := uint64(bmdl.FNV1("Heroes/X/ember/textures/fire_vfx_bubble.dds")), uint64(bmdl.FNV1("Heroes/X/ember/textures/redflame_vfx_bubble.dds"))
		wantTex, wantMats := fire, 3
		if withTex {
			wantTex, wantMats = rf, 4
		}
		if k := be.Uint64(out[ch[0].texture:]); k != fire {
			t.Errorf("the charcoal copy draws %#x", k)
		}
		if k := be.Uint64(out[red[0].texture:]); k != wantTex {
			t.Errorf("the red-flame copy draws %#x, want %#x", k, wantTex)
		}
		if len(nl.mats) != wantMats-1 {
			t.Errorf("%d materials, want %d", len(nl.mats), wantMats-1)
		}
		cm, rm := be.Uint64(out[ch[1].texture:]), be.Uint64(out[red[1].texture:])
		if withTex == (cm == rm) {
			t.Errorf("materials: charcoal %#x, red flame %#x", cm, rm)
		}
		if m := nl.mats[nl.matByID[rm]]; be.Uint64(out[m.texAt:]) != wantTex {
			t.Errorf("the red-flame material draws %#x", be.Uint64(out[m.texAt:]))
		}
	}
	bad := content.CustomSkin{Art: testFireSkin.Art, Fire: testFireSkin.Fire, Events: []content.SkinEvent{
		{Look: content.LookFire, Effects: []content.EffectAlias{{From: "fx_a", Name: "fx_x"}}},
		{Look: content.LookFire, Dark: content.DarkRedFlame, Effects: []content.EffectAlias{{From: "fx_a", Name: "fx_x"}}}}}
	if _, err := FireEffects(bad); err == nil {
		t.Error("one name in two dark styles taken")
	}
	bad.Events = bad.Events[1:]
	bad.Events[0].Dark = "purple"
	if _, err := FireEffects(bad); err == nil {
		t.Error("an unknown dark style taken")
	}
	s := testFireSkin
	f := *s.Fire
	f.RedFlameTextures = []string{"textures/effects/other.dds"}
	s.Fire = &f
	if _, err := fireEffdir(d, s, fires); err == nil {
		t.Error("a red-flame texture that is no fire texture taken")
	}
}

// emberAbility is the ability a Kindra event belongs to (SKIN2l): basic, passive, Q, W, E or R.
func emberAbility(event string) string {
	e := strings.TrimPrefix(event, "shadow_assassin_")
	switch {
	case strings.HasPrefix(e, "basic_"):
		return "basic"
	case strings.HasPrefix(e, "powerup"):
		return "passive"
	case strings.HasPrefix(e, "spike_"), strings.HasPrefix(e, "forward_spike"), strings.HasPrefix(e, "return_spike"),
		strings.HasPrefix(e, "Q_"), strings.HasPrefix(e, "absorb"):
		return "Q"
	case strings.HasPrefix(e, "W_"):
		return "W"
	case strings.HasPrefix(e, "E_"):
		return "E"
	case strings.HasPrefix(e, "R"):
		return "R"
	}
	return "?" + e
}

func TestHotCore(t *testing.T) {
	px := []byte{32, 13, 1, 80, 225, 225, 225, 255, 255, 137, 5, 0, 255, 170, 50, 220, 180, 85, 12, 100}
	original := bytes.Clone(px)
	hotCore(px)
	if !bytes.Equal(original[:12], px[:12]) || px[12] != 255 || px[13] < 235 || px[14] < 200 || px[15] != 220 || px[16] <= 180 || px[19] != 100 {
		t.Errorf("unexpected fire gradient %v", px)
	}
}
