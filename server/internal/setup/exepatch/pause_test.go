package exepatch

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"testing"
)

// The three pause pieces' golden bytes, the same constants as the Python patcher's tests pin (the
// assembly is in the Python patcher's docstrings, where its tests also disassemble them).
const (
	pauseKeyCodeHex = "837c240413750751e81300000059e9dd7a9efe00000000000000000000000000" +
		"a1c068970185c0742d8b481485c97426837904057520833dc4689701007417e8bca8c6fe85c0740ee833889efe84c07505e8ea0ca3fec3"
	pauseMenuCodeHex = "e81b000000e98a8186fe00000000000000000000000000000000000000000000" +
		"a1c068970185c0742d8b481485c97426837904057520833dc4689701007417e85ca8c6fe85c0740ee8d3879efe84c07505e88a0ca3fec3"
	afkHoldCodeHex = "50e83aa8c6fe85c0741580781f00740f586a006a00e8167a9efee9217f9efe588b8828610000e9b57e9efe"
)

func TestPauseGolden(t *testing.T) {
	for _, c := range []struct {
		name string
		code []byte
		want string
		va   uint32
	}{{"pausekey", pauseKeyCode(), pauseKeyCodeHex, 0x01C84790}, {"pausemenu", pauseMenuCode(), pauseMenuCodeHex, 0x01C847F0},
		{"afkhold", afkHoldCode(), afkHoldCodeHex, 0x01C84850}} {
		if hex.EncodeToString(c.code) != c.want {
			t.Errorf("%s piece %x", c.name, c.code)
		}
		va, room, err := dgxPieceAt(c.name)
		if err != nil || va != c.va || int(room) < len(c.code) {
			t.Errorf("%s at %#x, room %d, %d bytes (%v)", c.name, va, room, len(c.code), err)
		}
	}
	// the sites: the listener's key-down slot, the menu's bound and sixth table entry, the AFK check's jump
	key := pauseKeySites()
	if len(key) != 1 || key[0].va != 0x011F03E0 || binary.LittleEndian.Uint32(key[0].orig) != 0x0066C280 ||
		binary.LittleEndian.Uint32(key[0].new) != 0x01C84790 {
		t.Errorf("key site %+v", key)
	}
	menu := pauseMenuSites()
	if len(menu) != 2 || menu[0].va != 0x004EC8E5 || !bytes.Equal(menu[0].orig, []byte{4}) || !bytes.Equal(menu[0].new, []byte{5}) ||
		menu[1].va != 0x004EC998+5*4 || !bytes.Equal(menu[1].orig, []byte{0xCC, 0xCC, 0xCC, 0xCC}) ||
		binary.LittleEndian.Uint32(menu[1].new) != 0x01C847F0 {
		t.Errorf("menu sites %+v", menu)
	}
	afk := afkHoldSites()
	if len(afk) != 1 || afk[0].va != 0x0066C72A || len(afk[0].new) != 6 || afk[0].new[0] != 0xE9 || afk[0].new[5] != 0x90 ||
		afk[0].va+5+binary.LittleEndian.Uint32(afk[0].new[1:5]) != 0x01C84850 {
		t.Errorf("afk site %+v", afk)
	}
}

func TestPauseDescribe(t *testing.T) {
	orig := SyntheticExe()
	on, _, err := Patch(orig, modB, Options{})
	if err != nil {
		t.Fatal(err)
	}
	nodgx, _, err := Patch(orig, modB, Options{NoDgx: true})
	if err != nil {
		t.Fatal(err)
	}
	pieces := map[string]int{"pausekey": 0x790, "pausemenu": 0x7F0, "afkhold": 0x850, "pauseline": 0x890}
	offs := map[string]Options{"pausekey": {NoPauseKey: true}, "pausemenu": {NoPauseMenu: true}, "afkhold": {NoAFKHold: true},
		"pauseline": {NoPauseLine: true}}
	for _, p := range pausePatches() {
		off, _, err := Patch(orig, modB, offs[p.name])
		if err != nil {
			t.Fatal(err)
		}
		broken := bytes.Clone(on)
		broken[0x110A800+pieces[p.name]] ^= 0xFF
		for _, c := range []struct {
			name string
			b    []byte
			want string
		}{{"orig", orig, "as-shipped"}, {"on", on, "on"}, {"off", off, "as-shipped"}, {"nodgx", nodgx, "as-shipped"},
			{"broken", broken, "unknown"}} {
			if d, err := Describe(c.b); err != nil || d[p.name] != c.want {
				t.Errorf("%s %s: %q, want %q (%v)", p.name, c.name, d[p.name], c.want, err)
			}
		}
		// each switch leaves out its own sites and piece only; the other two stay on
		if d, _ := Describe(off); func() bool {
			for _, q := range pausePatches() {
				if q.name != p.name && d[q.name] != "on" {
					return true
				}
			}
			return false
		}() {
			t.Errorf("%s off: %v", p.name, d)
		}
		for _, r := range diffRanges(on, off) {
			ok := 0x110A800+pieces[p.name] <= r[0] && r[1] <= 0x110A800+pieces[p.name]+len(p.code)
			for _, s := range p.sites {
				ok = ok || synthOffset(s.va) <= r[0] && r[1] <= synthOffset(s.va)+len(s.new)
			}
			if !ok {
				t.Errorf("%s: unexpected difference at %#x..%#x", p.name, r[0], r[1])
			}
		}
		bad := bytes.Clone(orig)
		bad[synthOffset(p.sites[0].va)] ^= 0xFF
		if _, _, err := Patch(bad, modB, Options{}); err == nil {
			t.Errorf("%s: a wrong build's site accepted", p.name)
		}
	}
}
