package tunnel

import (
	"bytes"
	"reflect"
	"testing"
)

// FuzzSessionHelloMods (MOD6FIX R4): the hello's mod list on any bytes, alone (readMods) and in a version 7 session
// hello as a whole (readHello, readSessionHello). Nothing may panic, and every list that parses writes back
// (appendMods, the hello's encode) to bytes that parse to the same list (and the same rankgate flag). A run:
// go test -run=^$ -fuzz=^FuzzSessionHelloMods$ -fuzztime=30s ./internal/tunnel
func FuzzSessionHelloMods(f *testing.F) {
	var v [32]byte
	for i := range v {
		v[i] = byte(i)
	}
	m := InstalledMod{ID: "tm_rules", Version: v}
	for _, h := range []sessionHello{
		{ver: modsVersion, release: "v1", skins: []InstalledSkin{}, flags: flagRankGate, mods: []InstalledMod{m}},
		{ver: modsVersion, release: "v1", skins: []InstalledSkin{}, mods: []InstalledMod{}},
		{ver: modsVersion, release: "v1", maps: []InstalledMap{{Archive: "zz_A.snap"}}, ticket: []byte("tk"),
			skins: []InstalledSkin{{Name: "kindra_kit"}}, flags: flagContentChosen,
			mods: []InstalledMod{m, {ID: "tm_ranks", Version: v}}},
	} {
		f.Add(h.encode())
	}
	f.Add(appendMods(nil, []InstalledMod{m}))
	f.Fuzz(func(t *testing.T, b []byte) {
		// the list alone
		if list, err := readMods(bytes.NewReader(b)); err == nil {
			again, err := readMods(bytes.NewReader(appendMods(nil, list)))
			if err != nil || !reflect.DeepEqual(again, list) {
				t.Fatalf("readMods: %+v written back reads %+v, %v", list, again, err)
			}
		}
		// in a whole session hello
		r := bytes.NewReader(b)
		ver, kind, err := readHello(r)
		if err != nil || kind != kindSession || ver < modsVersion {
			return
		}
		h, err := readSessionHello(r, ver)
		if err != nil {
			return
		}
		if h.mods == nil || len(h.mods) > MaxHelloMods {
			t.Fatalf("a version %d hello read with the mods %+v", ver, h.mods)
		}
		r2 := bytes.NewReader(h.encode())
		ver2, _, err := readHello(r2)
		if err != nil || ver2 != ver {
			t.Fatalf("written back: version %d, %v", ver2, err)
		}
		back, err := readSessionHello(r2, ver2)
		if err != nil || !reflect.DeepEqual(back.mods, h.mods) || back.flags&flagRankGate != h.flags&flagRankGate {
			t.Fatalf("written back: mods %+v (flags %x), %v; read %+v (flags %x)", back.mods, back.flags, err, h.mods, h.flags)
		}
	})
}
