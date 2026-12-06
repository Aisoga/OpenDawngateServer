package skins

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/testgame"
)

// madeUpParticle is a particle record (ParticlesDescription, version 2) with every count 0 but its colour curve:
// 154 bytes before the curve, 239 after (the layout reader.particle walks).
func madeUpParticle(keys ...[3]float32) []byte {
	d := make([]byte, 154)
	d = binary.BigEndian.AppendUint32(d, uint32(len(keys)))
	for _, k := range keys {
		for _, f := range k {
			d = binary.LittleEndian.AppendUint32(d, math.Float32bits(f))
		}
	}
	return append(d, make([]byte, 239)...)
}

// madeUpBlock is a visual effect block of 109 bytes: the component type first, its index last.
func madeUpBlock(typ byte, index uint32) []byte {
	b := append([]byte{typ}, make([]byte, 60)...)
	b = binary.BigEndian.AppendUint32(b, 0) // no triples
	b = append(b, make([]byte, 40)...)
	return binary.BigEndian.AppendUint32(b, index)
}

// madeUpOwnDir is a made-up effect directory with a particle section (parts), a type-2 section of one empty
// record, and effects of the given blocks, effect i exported as FNV-1(names[i]).
func madeUpOwnDir(parts [][]byte, effects [][][]byte, names []string) []byte {
	be := binary.BigEndian
	d := be.AppendUint16(nil, 4)
	sec := be.AppendUint32(nil, uint32(len(parts)))
	for _, p := range parts {
		sec = append(sec, p...)
	}
	d = be.AppendUint16(d, 1)
	d = be.AppendUint16(d, 2)
	d = be.AppendUint32(d, uint32(len(sec)))
	d = append(d, sec...)
	d = be.AppendUint16(d, 2) // a type-2 section, not read
	d = be.AppendUint16(d, 2)
	d = be.AppendUint32(d, 5)
	d = append(d, 0, 0, 0, 1, 0xAB)
	d = be.AppendUint16(d, 0xFFFF)
	d = be.AppendUint16(d, 0xFFFF) // no aux sections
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
	for i, n := range names {
		d = be.AppendUint32(d, uint32(i))
		d = be.AppendUint64(d, uint64(bmdl.FNV1(n)))
	}
	d = be.AppendUint32(d, 0xFFFFFFFF)
	d = be.AppendUint32(d, 0xFFFFFFFF)
	return be.AppendUint32(d, 0)
}

var testRecolor = content.EffectRecolor{Hue: [2]float64{258, 300}, To: [2]float64{28, 10}, SatMin: 0.8, Value: 1.6,
	Black: 0.02, Dark: [3]float64{18, 0.85, 0.10}}

func near(a, b [3]float64) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-4 {
			return false
		}
	}
	return true
}

// A key's hue maps from the window onto To (clamped), saturation at least SatMin, value scaled; black becomes Dark;
// grey stays.
func TestRecolorKey(t *testing.T) {
	for _, c := range []struct{ in, want [3]float64 }{
		{rgb(258, 0.88, 0.26), rgb(28, 0.88, 0.416)}, // Kindra's indigo
		{rgb(300, 0.40, 0.05), rgb(10, 0.80, 0.08)},  // her magenta-black
		{rgb(279, 0.92, 0.36), rgb(19, 0.92, 0.576)}, // the middle of the window
		{rgb(200, 0.9, 0.5), rgb(28, 0.9, 0.8)},      // below the window: its first hue
		{rgb(330, 0.9, 0.8), rgb(10, 0.9, 1)},        // above: its last, the value clamped
		{[3]float64{0, 0, 0}, rgb(18, 0.85, 0.10)},   // black
		{[3]float64{0.5, 0.5, 0.5}, [3]float64{0.5, 0.5, 0.5}},
	} {
		if got := recolorKey(c.in, testRecolor); !near(got, c.want) {
			t.Errorf("%v: %v, want %v", c.in, got, c.want)
		}
	}
	for _, h := range []float64{0, 59, 61, 179, 181, 239, 241, 299, 301, 359} {
		hh, s, v := hsv(rgb(h, 0.5, 0.7))
		if math.Abs(hh-h) > 1e-6 || math.Abs(s-0.5) > 1e-9 || math.Abs(v-0.7) > 1e-9 {
			t.Errorf("hsv(rgb(%v)) = %v %v %v", h, hh, s, v)
		}
	}
}

// Own effects: each source effect's description appended with its particle blocks pointing at recoloured copies
// (a particle two effects share copied once), other components shared, the section's count and size updated, the
// shipped bytes unchanged; taken, repeated and unknown names refused.
func TestOwnEffdir(t *testing.T) {
	indigo := [3]float32{0.1, 0.0312, 0.26}
	parts := [][]byte{madeUpParticle(indigo, [3]float32{}), madeUpParticle([3]float32{}), madeUpParticle([3]float32{1, 1, 1})}
	d := madeUpOwnDir(parts, [][][]byte{
		{madeUpBlock(1, 0), madeUpBlock(2, 0)},
		{madeUpBlock(1, 0), madeUpBlock(1, 1)},
		{madeUpBlock(1, 2)},
	}, []string{"smoke_a", "smoke_b", "glow"})
	out, err := ownEffdir(d, []OwnEffect{{"smoke_a", "ember_a", testRecolor}, {"SMOKE_B", "Ember_B", testRecolor}})
	if err != nil {
		t.Fatal(err)
	}
	l, err := readLayout(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.particles) != 5 || len(l.effects) != 5 || len(l.exports) != 5 {
		t.Fatalf("%d particles, %d effects, %d exports", len(l.particles), len(l.effects), len(l.exports))
	}
	if got := int(binary.BigEndian.Uint32(out[l.partSize:])); got != l.partEnd-l.partCount {
		t.Errorf("the section's size %d, its bytes %d", got, l.partEnd-l.partCount)
	}
	old, _ := readLayout(d)
	for i := range old.particles { // the shipped records and effects, byte for byte
		o, n := old.particles[i], l.particles[i]
		if !bytes.Equal(d[o.start:o.end], out[n.start:n.end]) {
			t.Errorf("particle %d changed", i)
		}
	}
	for i := range old.effects {
		o, n := old.effects[i], l.effects[i]
		if !bytes.Equal(d[o.start:o.end], out[n.start:n.end]) {
			t.Errorf("effect %d changed", i)
		}
	}
	want := map[uint64]uint64{uint64(bmdl.FNV1("ember_a")): 3, uint64(bmdl.FNV1("ember_b")): 4}
	for _, x := range l.exports[3:] {
		if want[x[1]] != x[0] {
			t.Errorf("export %v", x)
		}
	}
	blocks := func(e effectSpan) (got [][2]int) {
		for _, b := range e.blocks {
			got = append(got, [2]int{b[0], int(binary.BigEndian.Uint32(out[b[2]:]))})
		}
		return got
	}
	if g := blocks(l.effects[3]); len(g) != 2 || g[0] != [2]int{1, 3} || g[1] != [2]int{2, 0} {
		t.Errorf("ember_a's blocks %v", g)
	}
	if g := blocks(l.effects[4]); len(g) != 2 || g[0] != [2]int{1, 3} || g[1] != [2]int{1, 4} {
		t.Errorf("ember_b's blocks %v", g)
	}
	key := func(p particleSpan, k int) [3]float64 {
		var c [3]float64
		for j := range c {
			c[j] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[p.color+4+12*k+4*j:])))
		}
		return c
	}
	if c := key(l.particles[3], 0); !near(c, recolorKey([3]float64{float64(indigo[0]), float64(indigo[1]), float64(indigo[2])}, testRecolor)) {
		t.Errorf("the copy's first key %v", c)
	}
	if c := key(l.particles[3], 1); !near(c, rgb(18, 0.85, 0.10)) {
		t.Errorf("the copy's black key %v", c)
	}
	if c := key(l.particles[4], 0); !near(c, rgb(18, 0.85, 0.10)) {
		t.Errorf("the second copy %v", c)
	}
	// the copies are the records but for their colour keys
	p, q := l.particles[0], l.particles[3]
	if !bytes.Equal(out[p.start:p.color+4], out[q.start:q.color+4]) || !bytes.Equal(out[p.color+28:p.end], out[q.color+28:q.end]) {
		t.Error("a copy differs outside its colour curve")
	}
	for _, bad := range [][]OwnEffect{
		{{"smoke_a", "glow", testRecolor}},                                 // exported already
		{{"smoke_a", "new", testRecolor}, {"smoke_b", "NEW", testRecolor}}, // twice
		{{"no_such_effect", "new", testRecolor}},                           // unknown source
	} {
		if _, err := ownEffdir(d, bad); err == nil {
			t.Errorf("%v: taken", bad)
		}
	}
	if _, err := readLayout(append(append([]byte(nil), d...), 0)); err == nil {
		t.Error("a byte after the imports: taken")
	}
}

// skinLook: "" is the donor look, own needs its recolour, anything else is refused (by EffectsPackage too).
func TestSkinLook(t *testing.T) {
	for _, c := range []struct {
		ev   content.SkinEvent
		want string
	}{
		{content.SkinEvent{}, content.LookDonor},
		{content.SkinEvent{Look: content.LookDonor}, content.LookDonor},
		{content.SkinEvent{Look: content.LookOwn, Recolor: &testRecolor}, content.LookOwn},
		{content.SkinEvent{Look: content.LookOwn}, ""},
		{content.SkinEvent{Look: content.LookFire}, content.LookFire},
		{content.SkinEvent{Look: "flame"}, ""},
	} {
		got, err := skinLook(c.ev)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%+v: %q %v", c.ev, got, err)
		}
	}
	bad := []content.CustomSkin{{Events: []content.SkinEvent{{Def: "x", Look: "flame"}}}}
	if _, err := EffectsPackage(nil, bad); err == nil {
		t.Error("EffectsPackage took an unknown look")
	}
	bad = []content.CustomSkin{{Events: []content.SkinEvent{{Def: "x", Look: content.LookFire}}}}
	if _, err := EffectsPackage(nil, bad); err == nil {
		t.Error("EffectsPackage took the fire look without the skin's Fire")
	}
}

// withLook is the custom skins with the mantle event's look set to look, without the fire events (SKIN2h:
// TestEffectsPackageFireGame).
func withLook(look string) []content.CustomSkin {
	out := []content.CustomSkin{skin2lEmber()} // Ember with her mantle as SKIN2b/2c had it (skin2l_test.go)
	for i := range out {
		var evs []content.SkinEvent
		for _, ev := range out[i].Events {
			if ev.Look == content.LookFire {
				continue
			}
			ev.Look = look
			evs = append(evs, ev)
		}
		out[i].Events = evs
	}
	return out
}

// Build 854, Ember's own look (SKIN2c; the alternative since SKIN2f, set here): in every quality group the shipped directory read to its end with the copies appended:
// every shipped particle record, effect and export byte for byte where it was (only the particle count and the
// section's size changed before them), one copy per particle Kindra's eight effects name, recoloured (no indigo or
// magenta key left), the eight effects appended and exported at their new indexes; the mantle smoke's type-2 block
// names a copy of its spawner, which spawns a copy of its effect with a recoloured copy of its ribbon (ownTrees: the
// purple trail behind her as she walks) (skipped without the game files). DAWNGATE_SKINS_OUT=<folder> also writes the package there.
func TestEffectsPackageOwnGame(t *testing.T) {
	in := testgame.Read(t, "Effects.package")
	skins := withLook(content.LookOwn)
	owns := OwnEffects(skins)
	if len(owns) != 8 || len(Aliases(skins)) != 0 || EffectCount(skins) != 8 {
		t.Fatalf("%d own effects, %d aliases", len(owns), len(Aliases(skins)))
	}
	out, err := EffectsPackage(in, skins)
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
	be := binary.BigEndian
	for _, e := range made.Entries {
		d, _ := made.Read(e)
		old := groups[e.Group]
		ol, err := readLayout(old)
		if err != nil {
			t.Fatal(err)
		}
		nl, err := readLayout(d)
		if err != nil {
			t.Fatalf("group %08x: %v", e.Group, err)
		}
		if !bytes.Equal(d[:ol.partSize], old[:ol.partSize]) || !bytes.Equal(d[ol.partSize+4:ol.partCount], old[ol.partSize+4:ol.partCount]) {
			t.Errorf("group %08x: the bytes before the particle section changed", e.Group)
		}
		for i, p := range ol.particles {
			if q := nl.particles[i]; !bytes.Equal(old[p.start:p.end], d[q.start:q.end]) {
				t.Fatalf("group %08x: particle %d changed", e.Group, i)
			}
		}
		// the spawners and ribbons: every shipped record where it was, one copy of each appended (ownTrees: the
		// mantle smoke's spawner 1140 and the ribbon 244 of the effect it spawns)
		of, err := readFull(old)
		if err != nil {
			t.Fatal(err)
		}
		nf, err := readFull(d)
		if err != nil {
			t.Fatalf("group %08x: %v", e.Group, err)
		}
		for _, typ := range []int{typeSpawner, typeRibbon, typeModel} {
			orecs, nrecs := of.sections[typ].recs, nf.sections[typ].recs
			want := len(orecs) + 1
			if typ == typeModel {
				want = len(orecs)
			}
			if len(nrecs) != want {
				t.Fatalf("group %08x: %d records of type %d (shipped %d)", e.Group, len(nrecs), typ, len(orecs))
			}
			for i, r := range orecs {
				if q := nrecs[i]; !bytes.Equal(old[r.start:r.end], d[q.start:q.end]) {
					t.Fatalf("group %08x: type-%d record %d changed", e.Group, typ, i)
				}
			}
		}
		if len(nf.mats) != len(of.mats) {
			t.Errorf("group %08x: %d materials (shipped %d)", e.Group, len(nf.mats), len(of.mats))
		}
		for i, x := range ol.effects {
			if y := nl.effects[i]; !bytes.Equal(old[x.start:x.end], d[y.start:y.end]) {
				t.Fatalf("group %08x: effect %d changed", e.Group, i)
			}
		}
		if len(nl.exports) != len(ol.exports)+8 || len(nl.effects) != len(ol.effects)+9 { // the eight and the spawned effect's copy
			t.Fatalf("group %08x: %d exports, %d effects", e.Group, len(nl.exports), len(nl.effects))
		}
		for i, x := range ol.exports {
			if nl.exports[i] != x {
				t.Fatalf("group %08x: export %d changed", e.Group, i)
			}
		}
		if !bytes.Equal(old[ol.exportsEnd:], d[nl.exportsEnd:]) {
			t.Errorf("group %08x: the bytes after the exports changed", e.Group)
		}
		byKey := map[uint64]int{}
		for _, x := range ol.exports {
			byKey[x[1]] = int(x[0])
		}
		sources := map[int]bool{}
		for i, o := range owns {
			x := nl.exports[len(ol.exports)+i]
			if x != [2]uint64{uint64(len(ol.effects) + i), uint64(bmdl.FNV1(o.Name))} {
				t.Errorf("group %08x: %s exported as %v", e.Group, o.Name, x)
			}
			src, cp := ol.effects[byKey[uint64(bmdl.FNV1(o.From))]], nl.effects[len(ol.effects)+i]
			if src.end-src.start != cp.end-cp.start || len(src.blocks) != len(cp.blocks) {
				t.Fatalf("group %08x: %s is not a copy of %s", e.Group, o.Name, o.From)
			}
			for k, b := range src.blocks {
				si, ci := int(be.Uint32(old[b[2]:])), int(be.Uint32(d[cp.blocks[k][2]:]))
				switch {
				case !bytes.Equal(old[b[1]:b[2]], d[cp.blocks[k][1]:cp.blocks[k][2]]):
					t.Errorf("group %08x: %s block %d differs before its index", e.Group, o.Name, k)
				case b[0] == typeSpawner:
					// the spawner's copy spawns a copy of its effect, whose ribbon is a recoloured copy
					osp, nsp := of.sections[typeSpawner].recs, nf.sections[typeSpawner].recs
					if ci < len(osp) || ci >= len(nsp) {
						t.Fatalf("group %08x: %s's spawner block names %d (shipped %d spawners)", e.Group, o.Name, ci, len(osp))
					}
					sr, cr := osp[si], nsp[ci]
					se, ce := int(be.Uint32(old[sr.effect:])), int(be.Uint32(d[cr.effect:]))
					if be.Uint32(d[cr.etype:]) != typeNested || ce != len(ol.effects)+8 {
						t.Fatalf("group %08x: the spawner's copy spawns %d (type %d)", e.Group, ce, be.Uint32(d[cr.etype:]))
					}
					sb, cb := ol.effects[se].blocks, nl.effects[ce].blocks
					if len(sb) != 1 || len(cb) != 1 || sb[0][0] != typeRibbon || cb[0][0] != typeRibbon {
						t.Fatalf("group %08x: the spawned effect's blocks %v, its copy's %v", e.Group, sb, cb)
					}
					orb, nrb := of.sections[typeRibbon].recs, nf.sections[typeRibbon].recs
					ri := int(be.Uint32(d[cb[0][2]:]))
					if ri < len(orb) || ri >= len(nrb) {
						t.Fatalf("group %08x: the spawned effect's copy draws ribbon %d (shipped %d)", e.Group, ri, len(orb))
					}
					rs, rc := orb[int(be.Uint32(old[sb[0][2]:]))], nrb[ri]
					if rs.end-rs.start != rc.end-rc.start || len(rs.colors) != 3 {
						t.Fatalf("group %08x: the ribbon's copy has another size", e.Group)
					}
					cold := 0
					for v, at := range rs.colors {
						cat := rc.start + at - rs.start
						n := int(be.Uint32(old[at:]))
						for j := 0; j < n; j++ {
							var a, c [3]float64
							for m := range a {
								a[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(old[at+4+12*j+4*m:])))
								c[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(d[cat+4+12*j+4*m:])))
							}
							if h, s, _ := hsv(a); s > 0.3 && h > 60 && h < 340 {
								cold++
							}
							if !near(c, recolorKey(a, owns[i].Recolor)) {
								t.Errorf("group %08x: ribbon colour %d key %d: %v from %v", e.Group, v, j, c, a)
							}
							if h, s, _ := hsv(c); s > 0.3 && h > 60 && h < 340 {
								t.Errorf("group %08x: ribbon colour %d key %d still cold: %v", e.Group, v, j, c)
							}
						}
					}
					if cold < 2 {
						t.Errorf("group %08x: the shipped ribbon has %d cold keys (its dark magenta and its magenta)", e.Group, cold)
					}
				case b[0] != 1 && si != ci:
					t.Errorf("group %08x: %s's type-%d block not shared", e.Group, o.Name, b[0])
				case b[0] == 1 && ci < len(ol.particles):
					t.Errorf("group %08x: %s's particle block %d still names shipped particle %d", e.Group, o.Name, k, ci)
				case b[0] == 1:
					sources[si] = true
					p, q := ol.particles[si], nl.particles[ci]
					if !bytes.Equal(old[p.start:p.color+4], d[q.start:q.color+4]) {
						t.Errorf("group %08x: copy %d of particle %d differs before its colours", e.Group, ci, si)
					}
					n := int(be.Uint32(old[p.color:]))
					for j := 0; j < n; j++ {
						var a, c [3]float64
						for m := range a {
							a[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(old[p.color+4+12*j+4*m:])))
							c[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(d[q.color+4+12*j+4*m:])))
						}
						if !near(c, recolorKey(a, owns[i].Recolor)) {
							t.Errorf("group %08x: particle %d key %d: %v from %v", e.Group, si, j, c, a)
						}
						if h, s, _ := hsv(c); s > 0.3 && h > 60 && h < 340 {
							t.Errorf("group %08x: particle %d key %d still cold: %v", e.Group, si, j, c)
						}
					}
					if !bytes.Equal(old[p.color+4+12*n:p.end], d[q.color+4+12*n:q.end]) {
						t.Errorf("group %08x: copy of particle %d differs after its colours", e.Group, si)
					}
				}
			}
		}
		if len(nl.particles) != len(ol.particles)+len(sources) {
			t.Errorf("group %08x: %d particles copied for %d sources", e.Group, len(nl.particles)-len(ol.particles), len(sources))
		}
		if e.Group == 0x40450202 && len(sources) != 12 {
			t.Errorf("Kindra's smoke has %d particle records (12 seen in the data)", len(sources))
		}
	}
	if dir := os.Getenv("DAWNGATE_SKINS_OUT"); dir != "" {
		if err := os.WriteFile(dir+"/"+EffectsFile, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The rest of an own effect's tree (ownTrees): the spawner an own copy names is copied, the effect it spawns too,
// and that effect's ribbon with its three colours recoloured like the particles; a light the spawner's sibling
// names, the shipped records and the effect without a spawner stay; a directory whose own effects have only
// particles comes back as it was.
func TestOwnTrees(t *testing.T) {
	be := binary.BigEndian
	indigo, magenta := [3]float32{0.1, 0.03, 0.26}, [3]float32{1, 0, 1}
	p0, _ := recordOf(t, particleRec, indigo)
	s0, s0c := recordOf(t, func(r *reader) compRec { return r.spawner(2) }, [3]float32{1, 1, 1})
	be.PutUint32(s0[s0c.effect:], 1) // spawns effect 1 (type 0: the made-up record's type field is 0)
	r0, r0c := recordOf(t, func(r *reader) compRec { return r.ribbon(2) }, [3]float32{1, 1, 1})
	// the ribbon's second and third colours: one key each (dark magenta, magenta)
	put := func(b []byte, at int, key [3]float32) []byte {
		var k []byte
		for _, f := range key {
			k = binary.LittleEndian.AppendUint32(k, math.Float32bits(f))
		}
		be.PutUint32(b[at:], 1)
		return append(b[:at+4:at+4], append(k, b[at+4:]...)...)
	}
	r0 = put(r0, r0c.colors[2], magenta)
	r0 = put(r0, r0c.colors[1], [3]float32{0.1, 0.02, 0.1})
	d := madeUpFireDir(map[int][][]byte{1: {p0}, 2: {s0}, 5: {{0xEE}}, 14: {r0}}, nil,
		[][][]byte{
			{madeUpBlock(1, 0), madeUpBlock(2, 0), madeUpBlock(5, 0)},
			{madeUpBlock(14, 0)},
			{madeUpBlock(1, 0)},
		}, map[int]string{0: "smoke", 2: "wisp"})
	rc := content.EffectRecolor{Hue: [2]float64{258, 300}, To: [2]float64{357, 352}, SatMin: 0.9, Value: 1.25,
		Black: 0.02, Dark: [3]float64{352, 0.9, 0.03}}
	owns := []OwnEffect{{From: "smoke", Name: "smoke_own", Recolor: rc}, {From: "wisp", Name: "wisp_own", Recolor: rc}}
	own, err := ownEffdir(d, owns)
	if err != nil {
		t.Fatal(err)
	}
	out, err := ownTrees(own, owns)
	if err != nil {
		t.Fatal(err)
	}
	ol, err := readFull(own)
	if err != nil {
		t.Fatal(err)
	}
	nl, err := readFull(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := checkIndexes(out, nl); err != nil {
		t.Error(err)
	}
	for typ, want := range map[int]int{1: 0, 2: 1, 14: 1} {
		if got := len(nl.sections[typ].recs) - len(ol.sections[typ].recs); got != want {
			t.Errorf("type %d: %d records appended, want %d", typ, got, want)
		}
		for i, r := range ol.sections[typ].recs {
			if q := nl.sections[typ].recs[i]; !bytes.Equal(own[r.start:r.end], out[q.start:q.end]) {
				t.Errorf("type %d record %d changed", typ, i)
			}
		}
	}
	if len(nl.effects) != len(ol.effects)+1 || len(nl.exports) != len(ol.exports) {
		t.Fatalf("%d effects, %d exports", len(nl.effects), len(nl.exports))
	}
	byKey := map[uint64]int{}
	for _, x := range nl.exports {
		byKey[x[1]] = int(x[0])
	}
	smoke := nl.effects[byKey[uint64(bmdl.FNV1("smoke_own"))]]
	idx := func(b [3]int) int { return int(be.Uint32(out[b[2]:])) }
	if idx(smoke.blocks[0]) != 1 || idx(smoke.blocks[1]) != 1 || idx(smoke.blocks[2]) != 0 {
		t.Fatalf("smoke_own names particle %d, spawner %d, light %d", idx(smoke.blocks[0]), idx(smoke.blocks[1]), idx(smoke.blocks[2]))
	}
	sp := nl.sections[typeSpawner].recs[1]
	child := int(be.Uint32(out[sp.effect:]))
	if child != len(ol.effects) {
		t.Fatalf("the spawner's copy spawns effect %d", child)
	}
	if rb := idx(nl.effects[child].blocks[0]); rb != 1 {
		t.Fatalf("the spawned effect's copy draws ribbon %d", rb)
	}
	rr := nl.sections[typeRibbon].recs[1]
	key := func(at int) [3]float64 {
		var c [3]float64
		for m := range c {
			c[m] = float64(math.Float32frombits(binary.LittleEndian.Uint32(out[at+4+4*m:])))
		}
		return c
	}
	if c := key(rr.colors[0]); !near(c, [3]float64{1, 1, 1}) {
		t.Errorf("the ribbon's white became %v", c)
	}
	for _, at := range rr.colors[1:] {
		if h, s, _ := hsv(key(at)); s < 0.85 || (h > 10 && h < 345) {
			t.Errorf("a ribbon colour of the copy: hue %.0f sat %.2f (want crimson)", h, s)
		}
	}
	if wisp := nl.effects[byKey[uint64(bmdl.FNV1("wisp_own"))]]; idx(wisp.blocks[0]) != 1 {
		t.Errorf("wisp_own names particle %d", idx(wisp.blocks[0]))
	}
	// only particles: nothing to do
	onlyParts := []OwnEffect{{From: "wisp", Name: "wisp_own", Recolor: rc}}
	own2, err := ownEffdir(d, onlyParts)
	if err != nil {
		t.Fatal(err)
	}
	if out2, err := ownTrees(own2, onlyParts); err != nil || !bytes.Equal(out2, own2) {
		t.Errorf("a directory without spawners changed (%v)", err)
	}
}
