package skins

import (
	"bytes"
	"encoding/binary"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/testgame"
)

// madeUpEffdir is a made-up effect directory: no sections, n empty effects, effect i exported as FNV-1(names[i]).
func madeUpEffdir(names ...string) []byte {
	be := binary.BigEndian
	d := be.AppendUint16(nil, 4)
	d = be.AppendUint16(d, 0xFFFF) // the component sections end
	d = be.AppendUint16(d, 0xFFFF) // the aux sections end
	d = be.AppendUint16(d, 1)
	d = be.AppendUint32(d, uint32(len(names)))
	for range names {
		d = append(d, make([]byte, 25)...)
		d = be.AppendUint32(d, 0) // the vector
		d = append(d, make([]byte, 16)...)
		d = be.AppendUint32(d, 0) // no blocks
	}
	for i, n := range names {
		d = be.AppendUint32(d, uint32(i))
		d = be.AppendUint64(d, uint64(bmdl.FNV1(n)))
	}
	d = be.AppendUint32(d, 0xFFFFFFFF) // the exports end
	d = be.AppendUint32(d, 0xFFFFFFFF) // the named exports end
	return be.AppendUint32(d, 0)       // no imports
}

// An alias is one export {the donor's index, FNV-1(name)} before the exports' end marker, nothing else changes; a
// name exported already, given twice, or an unknown donor is refused; a directory with bytes after its imports too.
func TestAliasEffdir(t *testing.T) {
	d := madeUpEffdir("fire_a", "Smoke_B")
	out, err := aliasEffdir(d, [][2]string{{"Ember_Smoke", "smoke_b"}, {"ember_fire", "FIRE_A"}})
	if err != nil {
		t.Fatal(err)
	}
	ex, end, count, err := effdirExports(out)
	if err != nil || count != 2 || len(ex) != 4 {
		t.Fatalf("%v %d %v", ex, count, err)
	}
	if ex[2] != [2]uint64{1, uint64(bmdl.FNV1("ember_smoke"))} || ex[3] != [2]uint64{0, uint64(bmdl.FNV1("ember_fire"))} {
		t.Errorf("the aliases: %v", ex[2:])
	}
	if !bytes.Equal(out[:end-24], d[:end-24]) || !bytes.Equal(out[end:], d[end-24:]) {
		t.Error("more than the two exports changed")
	}
	for _, bad := range [][][2]string{
		{{"fire_a", "smoke_b"}},                 // exported already
		{{"new", "smoke_b"}, {"NEW", "fire_a"}}, // twice
		{{"new", "no_such_effect"}},             // unknown donor
	} {
		if _, err := aliasEffdir(d, bad); err == nil {
			t.Errorf("%v: taken", bad)
		}
	}
	if _, _, _, err := effdirExports(append(append([]byte(nil), d...), 0)); err == nil {
		t.Error("a byte after the imports: taken")
	}
}

// Build 854, Ember's effects in the donor look (SKIN2b): the package holds the four quality groups' directories, each
// the shipped one with exactly Ember's eight aliases appended, each pointing at the donor's index in that group (skipped without the game files).
// DAWNGATE_SKINS_OUT=<folder> also writes the package there.
func TestEffectsPackageGame(t *testing.T) {
	in := testgame.Read(t, "Effects.package")
	// Ember's look since SKIN2f (the user's choice: SKIN2b's fire smoke); her own recoloured smoke stays the alternative
	if ev := skin2lEmber().Events[0]; ev.Look != content.LookDonor || ev.Recolor == nil {
		t.Errorf("Ember's look %q, own recolour kept %v", ev.Look, ev.Recolor != nil)
	}
	skins := withLook(content.LookDonor)
	out, err := EffectsPackage(in, skins)
	if err != nil {
		t.Fatal(err)
	}
	aliases := Aliases(skins)
	if len(aliases) != 8 {
		t.Fatalf("%d aliases", len(aliases))
	}
	shipped, _ := dbpf.Parse(in)
	made, err := dbpf.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(made.Entries) != 4 {
		t.Fatalf("%d entries", len(made.Entries))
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
		if e.Type != effdirType || e.Instance != effdirInstance || old == nil {
			t.Fatalf("entry %08x/%08x/%x", e.Type, e.Group, e.Instance)
		}
		oex, _, _, err := effdirExports(old)
		if err != nil {
			t.Fatal(err)
		}
		nex, _, _, err := effdirExports(d)
		if err != nil {
			t.Fatal(err)
		}
		if len(nex) != len(oex)+8 || len(d) != len(old)+8*12 {
			t.Fatalf("group %08x: %d exports, %d bytes", e.Group, len(nex), len(d))
		}
		byKey := map[uint64]uint64{}
		for _, x := range oex {
			byKey[x[1]] = x[0]
		}
		for i, a := range aliases {
			x := nex[len(oex)+i]
			if x[1] != uint64(bmdl.FNV1(a[0])) || x[0] != byKey[uint64(bmdl.FNV1(a[1]))] {
				t.Errorf("group %08x: %s -> %v", e.Group, a[0], x)
			}
		}
	}
}
