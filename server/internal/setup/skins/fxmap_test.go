package skins

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"sort"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// teal moves purple to teal, as the rule form's fixture does.
var teal = []content.Recolor{{Hue: [2]float64{240, 330}, To: [2]float64{170, 195}, Chroma: [2]float64{0.04, 0.1},
	Feather: 15, SatScale: 1, Lift: 1}}

// SKINFX: a colour under the hue windows: inside the window its hue moves, its saturation and value stay (scale 1,
// lift 1; a key past 1 keeps its brightness); greys, whites, blacks and the hues outside stay; the feather blends;
// the window of the largest weight wins.
func TestMapColor(t *testing.T) {
	for _, c := range []struct {
		in  [3]float64
		hue float64 // the expected hue, -1: unchanged
	}{
		{[3]float64{0.8, 0.1, 1}, 0},        // purple 293°: 170 + (293-240)/90*25
		{[3]float64{0.5, 0.5, 0.5}, -1},     // grey
		{[3]float64{0, 0, 0}, -1},           // black
		{[3]float64{1, 0.5, 0}, -1},         // orange
		{[3]float64{1.6, 0.2, 2}, 0},        // HDR purple
		{[3]float64{0.02, 0.01, 0.03}, -1},  // near black: no chroma weight
		{[3]float64{0.95, 0.95, 0.96}, -1},  // near white
		{[3]float64{0.2, 0.2, 0.22}, -1},    // grey-blue under the chroma ramp's start
		{[3]float64{0.25, 0.25, 1.0}, 0},    // blue 240°: the window's start
		{[3]float64{1.0, 0.25, 0.6}, 0},     // 331.7°: inside the feather
		{[3]float64{1.0, 0.25, 0.25}, -1.0}, // red 0°: outside
	} {
		out := mapColor(c.in, teal)
		h, s, v := hsv(c.in)
		nh, ns, nv := hsv(out)
		if c.hue < 0 {
			if out != c.in {
				t.Errorf("%v became %v", c.in, out)
			}
			continue
		}
		w := hueWeight(h, teal[0])
		want := 170 + (math.Min(math.Max(h, 240), 330)-240)/90*25
		if w == 1 && (math.Abs(nh-want) > 0.5 || math.Abs(ns-s) > 1e-6 || math.Abs(nv-v) > 1e-6) {
			t.Errorf("%v (%.1f/%.2f/%.2f) became %.1f/%.2f/%.2f, want hue %.1f", c.in, h, s, v, nh, ns, nv, want)
		}
		if w < 1 && (out == c.in || nh < 170 && nh > 0) {
			t.Errorf("%v in the feather: %v", c.in, out)
		}
	}
	two := append([]content.Recolor{{Hue: [2]float64{0, 30}, To: [2]float64{100, 100}, Chroma: [2]float64{0.04, 0.1},
		SatScale: 1, Lift: 1}}, teal...)
	if h, _, _ := hsv(mapColor([3]float64{1, 0.3, 0}, two)); math.Abs(h-100) > 0.5 {
		t.Errorf("an orange under two windows: hue %v, want 100", h)
	}
	if h, _, _ := hsv(mapColor([3]float64{0.8, 0.1, 1}, two)); h < 170 || h > 195 {
		t.Errorf("a purple under two windows: hue %v", h)
	}
	px := []byte{204, 25, 255, 77, 128, 128, 128, 200}
	if !mapPixels(px, teal) || px[3] != 77 || px[4] != 128 || px[7] != 200 {
		t.Errorf("pixels %v", px)
	}
}

// The smoke: a dark key of a component that draws dark becomes the smoke colour (also black); the same key of an
// additive component takes the windows (a black stays black); a key from Below up takes the windows.
func TestMapKeySmoke(t *testing.T) {
	m := content.FxMap{Recolor: teal, Smoke: &content.FxSmoke{Hue: 190, Sat: 0.1, Below: 0.42, Value: [2]float64{0.08, 0.15}}}
	for _, c := range [][3]float64{{0, 0, 0}, {0.1, 0.03, 0.26}, {0.3, 0.3, 0.3}} {
		h, s, v := hsv(mapKey(c, m, true))
		_, _, v0 := hsv(c)
		want := 0.08 + v0/0.42*0.07
		if math.Abs(h-190) > 0.5 || math.Abs(s-0.1) > 1e-6 || math.Abs(v-want) > 1e-6 {
			t.Errorf("smoke %v became %.1f/%.2f/%.3f, want 190/0.1/%.3f", c, h, s, v, want)
		}
		if got := mapKey(c, m, false); got != mapColor(c, teal) {
			t.Errorf("light %v became %v", c, got)
		}
	}
	if got := mapKey([3]float64{0, 0, 0}, m, false); got != [3]float64{} {
		t.Errorf("an additive black became %v", got)
	}
	bright := [3]float64{0.8, 0.1, 1}
	if got := mapKey(bright, m, true); got != mapColor(bright, teal) {
		t.Errorf("a bright smoke key %v became %v (want the windows')", bright, got)
	}
}

var testMapSkin = content.CustomSkin{
	Art: &content.SkinArt{Folder: "teal"},
	Fire: &content.SkinFire{Hero: "Heroes/X", Maps: []content.FxMap{{Recolor: teal,
		Smoke:    &content.FxSmoke{Hue: 190, Sat: 0.1, Below: 0.42, Value: [2]float64{0.08, 0.15}},
		Textures: []content.FxFile{{Archive: "t.snap", Path: "textures/effects/vfx_bubble.dds", Copy: "Heroes/X/teal/textures/fx0_vfx_bubble.dds"}},
		Models:   []string{"Heroes/X/shared/models/m.bmdl"}}}},
}

// A map copy of a made-up effect (look nStyles): the whole tree copied as a fire copy is, each key mapKey's (the
// alpha black particle a smoke, the additive one's black kept), the texture swapped to the map's copy and the
// material naming it copied with an fx0 id, the model to its fx0 copy, a spawned type-5 component shared with its
// index; the shipped bytes where they were; FireEffects' map index refusals.
func TestMapEffdir(t *testing.T) {
	be := binary.BigEndian
	purple := [3]float32{0.8, 0.1, 1}
	bubble := uint64(bmdl.FNV1("textures/effects/vfx_bubble.dds"))
	p0, p0c := recordOf(t, particleRec, purple, [3]float32{})
	be.PutUint64(p0[p0c.texture:], bubble) // blend byte 0: alpha
	p1, p1c := recordOf(t, particleRec, [3]float32{})
	be.PutUint64(p1[p1c.texture:], 0x1234)
	p1[p1c.texture+9] = 6 // additive
	s0, s0c := recordOf(t, func(r *reader) compRec { return r.spawner(2) }, purple)
	be.PutUint32(s0[s0c.effect:], 0)
	be.PutUint32(s0[s0c.etype:], 5)
	m0, m0c := recordOf(t, func(r *reader) compRec { return r.modelComp() })
	copy(m0[m0c.model:], "Heroes/X/shared/models/m.bmdl")
	d := madeUpFireDir(map[int][][]byte{1: {p0, p1}, 2: {s0}, 5: {{0xEE}}, 49: {m0}},
		[][]byte{madeUpMaterial(0x1234, bubble)},
		[][][]byte{{madeUpBlock(1, 0), madeUpBlock(1, 1), madeUpBlock(2, 0), madeUpBlock(49, 0)}}, map[int]string{0: "fx_a"})
	ol, err := readFull(d)
	if err != nil {
		t.Fatal(err)
	}
	out, err := fireEffdir(d, testMapSkin, []FireEffect{{From: "fx_a", Name: "teal_fx_a", Dark: nStyles}})
	if err != nil {
		t.Fatal(err)
	}
	nl, err := readFull(out)
	if err != nil {
		t.Fatal(err)
	}
	for typ, want := range map[int]int{1: 2, 2: 1, 49: 1} {
		if got := len(nl.sections[typ].recs) - len(ol.sections[typ].recs); got != want {
			t.Errorf("type %d: %d copies, want %d", typ, got, want)
		}
	}
	for typ, sec := range ol.sections {
		for i, r := range sec.recs {
			if q := nl.sections[typ].recs[i]; !bytes.Equal(d[r.start:r.end], out[q.start:q.end]) {
				t.Errorf("shipped record %d/%d changed", typ, i)
			}
		}
	}
	key := func(r compRec, k int) [3]float64 {
		var c [3]float64
		for j := range c {
			c[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[r.colors[0]+4+12*k+4*j:])))
		}
		return c
	}
	m := testMapSkin.Fire.Maps[0]
	near3 := func(a, b [3]float64) bool {
		return math.Abs(a[0]-b[0])+math.Abs(a[1]-b[1])+math.Abs(a[2]-b[2]) < 1e-5
	}
	if c, w := key(nl.sections[1].recs[2], 0), mapColor([3]float64{0.8, 0.1, 1}, teal); !near3(c, w) {
		t.Errorf("the purple key: %v, want %v", c, w)
	}
	if c, w := key(nl.sections[1].recs[2], 1), mapKey([3]float64{}, m, true); !near3(c, w) || c == [3]float64{} {
		t.Errorf("the alpha black key: %v, want the smoke %v", c, w)
	}
	if c := key(nl.sections[1].recs[3], 0); c != [3]float64{} {
		t.Errorf("the additive black key became %v", c)
	}
	nb := uint64(bmdl.FNV1("Heroes/X/teal/textures/fx0_vfx_bubble.dds"))
	if k := be.Uint64(out[nl.sections[1].recs[2].texture:]); k != nb {
		t.Errorf("the bubble's copy draws %#x", k)
	}
	mid := be.Uint64(out[nl.sections[1].recs[3].texture:])
	if want := uint64(bmdl.FNV1(fmt.Sprintf("heroes/x/teal/fx0_material_%016x", 0x1234))); mid != want ||
		be.Uint64(out[nl.mats[1].texAt:]) != nb {
		t.Errorf("the material's copy %#x, want %#x", mid, want)
	}
	sp := nl.sections[2].recs[1]
	if typ, idx := be.Uint32(out[sp.etype:]), be.Uint32(out[sp.effect:]); typ != 5 || idx != 0 {
		t.Errorf("the spawner's copy spawns %d of type %d (want 0 of type 5: shared)", idx, typ)
	}
	if mp := out[nl.sections[49].recs[1].model:]; !bytes.HasPrefix(mp, []byte("Heroes/X/teal/models/fx0_m.bmdl\x00")) {
		t.Errorf("the model's copy: %q", mp[:40])
	}
	if bad := danglingIndexes(out, nl); len(bad) > 0 {
		t.Errorf("dangling: %v", bad)
	}
	bad := content.CustomSkin{Art: testMapSkin.Art, Fire: testMapSkin.Fire, Events: []content.SkinEvent{
		{Look: content.LookMap, Effects: []content.EffectAlias{{From: "a", Name: "n", Map: 1}}}}}
	if _, err := FireEffects(bad); err == nil {
		t.Error("a map index past the maps taken")
	}
	bad.Events[0].Effects[0].Map, bad.Events[0].Dark = 0, content.DarkSteam
	if _, err := FireEffects(bad); err == nil {
		t.Error("a map event with a dark style taken")
	}
	if !NeverRecolor("Heroes/X/shared/textures/vfx_sphere_normalmap.dds") || !NeverRecolor("a/b_N.dds") || NeverRecolor("a/vfx_bubble.dds") {
		t.Error("NeverRecolor")
	}
}

// mapTree walks an effect's tree in the shipped directory and its map copy in step (fireTree's walk for a map look):
// each copied component the source's bytes but for its keys (mapKey's), its texture (the map's copy, a material
// copy, or the source's), its spawned component (an effect or a copied type: the copy; any other type: the same
// index, SKIN2j) and its model.
func mapTree(t *testing.T, old, d []byte, ol, nl *fullLayout, m content.FxMap, tex map[uint64]uint64, src, cp int, seen map[int]bool, stats map[string]int) {
	be := binary.BigEndian
	if seen[src] {
		return
	}
	seen[src] = true
	stats["effects"]++
	if cp < len(ol.effects) {
		t.Fatalf("effect %d's copy is shipped effect %d", src, cp)
	}
	se, ce := ol.effects[src], nl.effects[cp]
	if len(se.blocks) != len(ce.blocks) {
		t.Fatalf("effect %d: %d blocks, copy %d", src, len(se.blocks), len(ce.blocks))
	}
	var comp func(typ, si, ci int)
	comp = func(typ, si, ci int) {
		if typ == typeNested {
			mapTree(t, old, d, ol, nl, m, tex, si, ci, seen, stats)
			return
		}
		sec, nsec := ol.sections[typ], nl.sections[typ]
		if sec == nil || typ == typeModel { // other types and the models (no model in this map) are shared
			if si != ci {
				t.Errorf("effect %d: the type-%d component %d isn't shared (%d)", src, typ, si, ci)
			}
			stats["shared "+typeName(typ)]++
			return
		}
		if ci < len(sec.recs) {
			t.Fatalf("effect %d: its type-%d component %d isn't copied", src, typ, si)
		}
		stats[typeName(typ)]++
		r, q := sec.recs[si], nsec.recs[ci]
		a, c := append([]byte(nil), old[r.start:r.end]...), append([]byte(nil), d[q.start:q.end]...)
		if len(a) != len(c) {
			t.Fatalf("component %d/%d: %d bytes, the copy %d", typ, si, len(a), len(c))
		}
		smoke := drawsDark(old, r)
		if !smoke && m.Smoke != nil {
			smoke = (&fireCopier{d: old}).darkMaterial(r, m.Smoke.Below)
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
				if f := mapKey(x, m, smoke); math.Abs(f[0]-y[0])+math.Abs(f[1]-y[1])+math.Abs(f[2]-y[2]) > 1e-4 {
					t.Errorf("component %d/%d key %d: %v, want %v", typ, si, k, y, f)
				}
				stats["keys"]++
				if x != y {
					stats["keys changed"]++
				}
			}
		}
		if r.texture >= 0 {
			at := r.texture - r.start
			ok, nk := be.Uint64(a[at:]), be.Uint64(c[at:])
			want := ok
			if w, sw := tex[ok]; sw {
				want = w
			} else if mi, isMat := ol.matByID[ok]; isMat {
				for _, tat := range ol.mats[mi].texAts {
					if _, sw := tex[be.Uint64(old[tat:])]; sw {
						want = nk // a material copy (its id checked by the copier's read-back)
					}
				}
			}
			if nk != want {
				t.Errorf("component %d/%d draws %#x, want %#x", typ, si, nk, want)
			}
			copy(a[at:at+8], c[at:at+8])
		}
		if r.effect >= 0 {
			at := r.effect - r.start
			if child := be.Uint32(a[at:]); child != 0xFFFFFFFF {
				ct := int(be.Uint32(a[r.etype-r.start:]))
				switch ct {
				case typeNested, typeParts, typeSpawner, typeRibbon:
					comp(ct, int(child), int(be.Uint32(c[at:])))
				default:
					if got := be.Uint32(c[at:]); got != child {
						t.Errorf("component %d/%d spawns type-%d component %d, the copy %d (shared: the same)", typ, si, ct, child, got)
					}
					stats[fmt.Sprintf("spawned %s shared", typeName(ct))]++
				}
			}
			copy(a[at:at+4], c[at:at+4])
		}
		if !bytes.Equal(a, c) {
			t.Errorf("component %d/%d's copy differs beyond its colours, texture and spawned component", typ, si)
		}
	}
	for k, b := range se.blocks {
		cb := ce.blocks[k]
		if !bytes.Equal(old[b[1]:b[2]], d[cb[1]:cb[2]]) {
			t.Errorf("effect %d block %d differs before its index", src, k)
		}
		comp(b[0], int(be.Uint32(old[b[2]:])), int(be.Uint32(d[cb[2]:])))
	}
}

// SKINFX, build 854: for every default skin with skinned event lists, every effect the rule form may copy (drawn, in
// an entry without per-viewer names) copied in a recolour-all map with a smoke, in every quality group: each written
// directory reads back to its end with every index in its table (danglingIndexes, the tables' sizes from the section
// headers), every shipped record where it was, and each copy's tree walked against its source (mapTree): every key
// mapKey's, every spawner's child by its type (a light or another shared type keeps its index, SKIN2j). Logs the
// spawned types met and what each shaper adds.
func TestMapEveryShaperGame(t *testing.T) {
	assetData := testgame.Read(t, "AssetData.snap")
	effects := testgame.Read(t, "Effects.package")
	dirs, groups, err := effdirs(effects)
	if err != nil {
		t.Fatal(err)
	}
	all := []content.Recolor{{Hue: [2]float64{0, 360}, To: [2]float64{120, 180}, Chroma: [2]float64{0.04, 0.1}, SatScale: 1, Lift: 1}}
	m := content.FxMap{Recolor: all, Smoke: &content.FxSmoke{Hue: 150, Sat: 0.1, Below: 0.42, Value: [2]float64{0.08, 0.15}}}
	bases := defaultSkins(t, assetData)
	if len(bases) < 20 {
		t.Fatalf("%d default skins with skinned lists", len(bases))
	}
	totals := map[string]int{}
	refused := 0
	for _, base := range bases {
		inv, err := Inventory(FxSource{AssetData: assetData, Effects: effects, BaseSkin: base, Hero: "Heroes/X"})
		if err != nil {
			t.Fatalf("%s: %v", base, err)
		}
		if inv.Refused != "" { // the testing-only Weaver: its lists name no exported effect
			t.Logf("%s refused: %s", base, inv.Refused)
			refused++
			continue
		}
		var fires []FireEffect
		seen := map[string]bool{}
		for _, ev := range inv.Events {
			for _, e := range ev.Effects {
				if e.Drawn && len(e.Viewer) == 0 && !seen[strings.ToLower(e.Name)] {
					seen[strings.ToLower(e.Name)] = true
					fires = append(fires, FireEffect{From: e.Name, Name: "fxall_" + e.Name, Dark: nStyles})
				}
			}
		}
		s := content.CustomSkin{Name: "fxall", Art: &content.SkinArt{Folder: "fxall"},
			Fire: &content.SkinFire{Hero: "Heroes/X", Maps: []content.FxMap{m}}}
		stats := map[string]int{}
		for _, grp := range groups {
			d := dirs[grp]
			out, err := fireEffdir(d, s, fires)
			if err != nil {
				t.Errorf("%s group %08x: %v", base, grp, err)
				continue
			}
			ol, _ := readFull(d)
			nl, err := readFull(out)
			if err != nil {
				t.Fatalf("%s group %08x: %v", base, grp, err)
			}
			if bad := danglingIndexes(out, nl); len(bad) > 0 {
				t.Errorf("%s group %08x: dangling %v", base, grp, bad)
			}
			for typ, sec := range ol.sections {
				for i, r := range sec.recs {
					q := nl.sections[typ].recs[i]
					if !bytes.Equal(d[r.start:r.end], out[q.start:q.end]) {
						t.Fatalf("%s: shipped record %d/%d changed", base, typ, i)
					}
				}
			}
			byKey := map[uint64]int{}
			for _, x := range ol.exports {
				byKey[x[1]] = int(x[0])
			}
			nk := map[uint64]int{}
			for _, x := range nl.exports {
				nk[x[1]] = int(x[0])
			}
			walked := map[int]bool{}
			for _, f := range fires {
				mapTree(t, d, out, ol, nl, m, nil, byKey[uint64(bmdl.FNV1(f.From))], nk[uint64(bmdl.FNV1(f.Name))], walked, stats)
			}
			if grp == fxMainGroup {
				stats["bytes added"] = len(out) - len(d)
			}
		}
		var parts []string
		for k, v := range stats {
			parts = append(parts, fmt.Sprintf("%s %d", k, v))
			if strings.HasPrefix(k, "spawned") || strings.HasPrefix(k, "shared") {
				totals[k] += v
			}
		}
		sort.Strings(parts)
		t.Logf("%s: %d effects copied: %s", base, len(fires), strings.Join(parts, ", "))
		if stats["keys changed"] == 0 {
			t.Errorf("%s: no key changed", base)
		}
	}
	t.Logf("shared over all shapers: %v", totals)
	if refused > 1 {
		t.Errorf("%d default skins refused (build 854: the Weaver's only)", refused)
	}
}

// defaultSkins are the skinNames ending _default that a ServerEventDef's SkinnedEvent list names.
func defaultSkins(t *testing.T, assetData []byte) []string {
	a, err := snap.Parse(assetData)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	typ := ts.Type("ServerEventDef")
	set := map[string]bool{}
	for _, e := range a.Entries {
		if !strings.HasSuffix(strings.ToLower(e.Name), ".servereventdef.bin") {
			continue
		}
		b, err := a.Read(e)
		if err != nil || !strings.Contains(strings.ToLower(string(b)), "_default") {
			continue
		}
		v, err := ts.ParseExact(typ, b)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := v.Get("SkinnedEvent")
		list, _ := raw.([]any)
		for _, el := range list {
			if o, ok := el.(*assetdata.Object); ok {
				if sk, ok := mustSkin(o); ok && strings.HasSuffix(strings.ToLower(sk), "_default") {
					set[strings.ToLower(sk)] = true
				}
			}
		}
	}
	var out []string
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func mustSkin(o *assetdata.Object) (string, bool) {
	v, _ := o.Get("skin")
	s, ok := v.(string)
	return s, ok
}
