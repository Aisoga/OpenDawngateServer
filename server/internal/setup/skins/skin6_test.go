package skins

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
)

// steamRecolor is a fire recolour with a steam (SKIN6's style): amber to gold stops, a light warm grey for the dark
// smoke (made-up values near the ones that read as steam in the game).
var steamRecolor = content.FireRecolor{Hue: [2]float64{75, 378}, Feather: 10, Chroma: [2]float64{0.04, 0.10},
	Stops: []content.FireStop{{V: 0, Hue: 22}, {V: 0.5, Hue: 30}, {V: 1, Hue: 40}}, Dark: [2]float64{0.3, 0.42},
	DarkSat: 0.25, MinSat: 0.75, PaleSat: 0.15, Steam: content.FireSteam{Hue: 34, Sat: 0.1, Value: [2]float64{0.1, 0.18}}}

// The steam style's keys: a dark key of a component that draws dark, black included, is a light near-neutral grey
// between Steam.Value[0] and [1]; a dark key of a component that adds light, and every bright key, is the charcoal
// style's; nothing lands in the tan zone.
func TestSteamKey(t *testing.T) {
	rc := steamRecolor
	for _, in := range [][3]float64{{}, {0.01, 0.003, 0.01}, rgb(296, 0.88, 0.16), rgb(258, 0.88, 0.26),
		{0.2, 0.2, 0.2}, rgb(30, 0.9, 0.25), rgb(0, 1, 0.3), rgb(271, 0.92, 0.36)} {
		out := styledKey(in, rc, styleSteam, true)
		h, s, v := hsv(out)
		if s > 0.15 || v < rc.Steam.Value[0]-1e-9 || v > rc.Steam.Value[1]+1e-9 || math.Abs(h-rc.Steam.Hue) > 0.5 {
			t.Errorf("smoke key %v -> %v (hue %.0f sat %.2f value %.2f), not steam", in, out, h, s, v)
		}
		if a, b := styledKey(in, rc, styleSteam, false), fireKey(in, rc); a != b {
			t.Errorf("light key %v: %v, the charcoal style's %v", in, a, b)
		}
	}
	if out := styledKey([3]float64{}, rc, styleSteam, false); out != [3]float64{} {
		t.Errorf("an additive black key: %v, want black", out)
	}
	for _, in := range [][3]float64{rgb(300, 1, 1), rgb(311, 0.8, 0.96), {1, 1, 1}, rgb(40, 1, 1), rgb(258, 0.9, 0.5)} {
		for _, smoke := range []bool{false, true} {
			if a, b := styledKey(in, rc, styleSteam, smoke), fireKey(in, rc); !near(a, b) {
				t.Errorf("bright key %v: %v, the charcoal style's %v", in, a, b)
			}
		}
	}
	for h := 0.0; h < 360; h += 5 {
		for sat := 0.0; sat <= 1.0001; sat += 0.1 {
			for v := 0.0; v <= 1.2001; v += 0.05 {
				for _, smoke := range []bool{false, true} {
					in := rgb(h, sat, v)
					if fireWeight(h, rc) != 1 && !(smoke && v < rc.Dark[1]) { // the feather blends
						continue
					}
					out := styledKey(in, rc, styleSteam, smoke)
					if near(out, in) {
						continue
					}
					if oh, os, _ := hsv(out); tan(out) || (os > 0.16 && oh > 42 && oh < 340) {
						t.Fatalf("%v -> %v: tan or past hue 42", in, out)
					}
				}
			}
		}
	}
}

// withRate is a particle record with a rate curve (the Vec at +0x68, big-endian floats) put in.
func withRate(t *testing.T, rec []byte, rates ...float32) []byte {
	t.Helper()
	r := &reader{d: append(append([]byte(nil), rec...), make([]byte, 64)...)}
	r.particle()
	if r.err != nil {
		t.Fatal(r.err)
	}
	be := binary.BigEndian
	var k []byte
	for _, f := range rates {
		k = be.AppendUint32(k, math.Float32bits(f))
	}
	out := append([]byte(nil), rec[:r.rate]...)
	out = be.AppendUint32(out, uint32(len(rates)))
	out = append(out, k...)
	return append(out, rec[r.rate+4:]...)
}

// A fire copy at a rate (EffectAlias.Rate): its particles' rate curves scaled, everything else the plain copy's; the
// same effect copied at the shipped rate beside it is its own copy with the shipped curve; a dark particle drawn
// through a material's shader (mode 0xF) turns to steam in the steam style and stays black in the charcoal style.
func TestFireEffdirRateAndSteam(t *testing.T) {
	be := binary.BigEndian
	p0, _ := recordOf(t, particleRec, [3]float32{0.8, 0.1, 1})
	p0 = withRate(t, p0, 25, 15)
	p1, p1c := recordOf(t, particleRec, [3]float32{}) // black, through a material's shader
	p1[p1c.texture+9] = 0xF
	p2, p2c := recordOf(t, particleRec, [3]float32{}) // black, additive
	p2[p2c.texture+9] = 4
	d := madeUpFireDir(map[int][][]byte{1: {p0, p1, p2}, 2: nil, 5: {{0xEE}}, 14: nil, 49: nil}, nil,
		[][][]byte{{madeUpBlock(1, 0), madeUpBlock(1, 1), madeUpBlock(1, 2)}}, map[int]string{0: "fx_a"})
	s := testFireSkin
	fire := *s.Fire
	fire.Recolor = steamRecolor
	fire.Textures, fire.Models = nil, nil
	s.Fire = &fire
	out, err := fireEffdir(d, s, []FireEffect{
		{From: "fx_a", Name: "fx_few", Dark: styleSteam, Rate: 0.1},
		{From: "fx_a", Name: "fx_all", Dark: styleSteam},
		{From: "fx_a", Name: "fx_coal", Dark: styleCharcoal, Rate: 0.1}})
	if err != nil {
		t.Fatal(err)
	}
	ol, _ := readFull(d)
	nl, err := readFull(out)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(nl.sections[typeParts].recs); n != 3+9 {
		t.Fatalf("%d particles (three copies of three)", n)
	}
	for i, r := range ol.sections[typeParts].recs {
		if q := nl.sections[typeParts].recs[i]; !bytes.Equal(d[r.start:r.end], out[q.start:q.end]) {
			t.Errorf("shipped particle %d changed", i)
		}
	}
	byKey := map[uint64]int{}
	for _, x := range nl.exports {
		byKey[x[1]] = int(x[0])
	}
	part := func(name string, block int) compRec {
		e := nl.effects[byKey[uint64(bmdl.FNV1(name))]]
		return nl.sections[typeParts].recs[be.Uint32(out[e.blocks[block][2]:])]
	}
	rates := func(r compRec) []float32 {
		var v []float32
		for k, n := 0, int(be.Uint32(out[r.rate:])); k < n; k++ {
			v = append(v, math.Float32frombits(be.Uint32(out[r.rate+4+4*k:])))
		}
		return v
	}
	key := func(r compRec) [3]float64 {
		var c [3]float64
		for m := range c {
			c[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[r.colors[0]+4+4*m:])))
		}
		return c
	}
	if v := rates(part("fx_few", 0)); len(v) != 2 || math.Abs(float64(v[0])-2.5) > 1e-5 || math.Abs(float64(v[1])-1.5) > 1e-5 {
		t.Errorf("fx_few's rates %v, want 2.5 and 1.5", v)
	}
	if v := rates(part("fx_all", 0)); len(v) != 2 || v[0] != 25 || v[1] != 15 {
		t.Errorf("fx_all's rates %v, the shipped 25 and 15", v)
	}
	if v := rates(part("fx_coal", 0)); len(v) != 2 || math.Abs(float64(v[0])-2.5) > 1e-5 {
		t.Errorf("fx_coal's rates %v", v)
	}
	st := fire.Recolor.Steam
	if _, sat, v := hsv(key(part("fx_all", 1))); sat > 0.15 || math.Abs(v-st.Value[0]) > 1e-6 {
		t.Errorf("the dark material particle in steam: %v", key(part("fx_all", 1)))
	}
	if c := key(part("fx_all", 2)); c != [3]float64{} {
		t.Errorf("the additive black particle in steam: %v", c)
	}
	if c := key(part("fx_coal", 1)); c != [3]float64{} {
		t.Errorf("the dark material particle in charcoal: %v", c)
	}
	// a negative rate is refused
	bad := content.CustomSkin{Art: s.Art, Fire: s.Fire, Events: []content.SkinEvent{{Look: content.LookFire,
		Effects: []content.EffectAlias{{From: "fx_a", Name: "fx_x", Rate: -1}}}}}
	if _, err := FireEffects(bad); err == nil {
		t.Error("a negative rate was accepted")
	}
	// a donor is the copy's source
	don := content.CustomSkin{Art: s.Art, Fire: s.Fire, Events: []content.SkinEvent{{Look: content.LookFire,
		Effects: []content.EffectAlias{{From: "fx_a", Name: "fx_x", Donor: "fx_d", Rate: 0.5}}}}}
	if f, err := FireEffects(don); err != nil || len(f) != 1 || f[0].From != "fx_d" || f[0].Rate != 0.5 {
		t.Errorf("a donor alias: %+v (%v)", f, err)
	}
}

// treeKey is one colour key of an effect's tree: its component and whether that draws dark.
type treeKey struct {
	c        [3]float64
	typ, idx int
	dark     bool
}

// treeKeys are the colour keys of an effect's whole tree with their components (treeColours with the components).
func treeKeys(t *testing.T, d []byte, l *fullLayout, effect int, rc content.FireRecolor) []treeKey {
	t.Helper()
	be := binary.BigEndian
	var out []treeKey
	seen := map[[2]int]bool{}
	cp := &fireCopier{d: d, l: l, rc: rc}
	var comp func(typ, i int)
	var eff func(i int)
	comp = func(typ, i int) {
		sec, ok := l.sections[typ]
		if !ok || seen[[2]int{typ, i}] {
			return
		}
		seen[[2]int{typ, i}] = true
		r := sec.recs[i]
		dark := drawsDark(d, r)
		for _, at := range r.colors {
			for k, n := 0, int(be.Uint32(d[at:])); k < n; k++ {
				var c [3]float64
				for m := range c {
					c[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(d[at+4+12*k+4*m:])))
				}
				out = append(out, treeKey{c, typ, i, dark})
			}
		}
		_ = cp
		if r.effect >= 0 && r.etype >= 0 {
			if child := be.Uint32(d[r.effect:]); child != 0xFFFFFFFF {
				if ct := int(be.Uint32(d[r.etype:])); ct == typeNested {
					eff(int(child))
				} else {
					comp(ct, int(child))
				}
			}
		}
	}
	eff = func(i int) {
		if seen[[2]int{-1, i}] {
			return
		}
		seen[[2]int{-1, i}] = true
		for _, b := range l.effects[i].blocks {
			if idx := int(be.Uint32(d[b[2]:])); b[0] == typeNested {
				eff(idx)
			} else {
				comp(b[0], idx)
			}
		}
	}
	eff(effect)
	return out
}
