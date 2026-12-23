package exepatch

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// The pieces' places and sizes (patch_client.py's DGX_PAGE2, pinned in its tests too): behind the first page, in order,
// below 0x1800, where another patch's room begins.
func TestShopSetsLayout(t *testing.T) {
	want := []dgxPiece{{"shopnoun", 0x1000, 0x040}, {"shopsets", 0x1040, 0x280}, {"shopname", 0x12C0, 0x080}}
	if len(dgxPage2) != len(want) {
		t.Fatalf("page 2: %v", dgxPage2)
	}
	end := uint32(dgxSize)
	for i, p := range dgxPage2 {
		if p != want[i] || p.offset%16 != 0 || p.offset < end {
			t.Errorf("piece %v, want %v after %#x", p, want[i], end)
		}
		end = p.offset + p.room
	}
	if end > 0x1800 {
		t.Errorf("the pieces end at %#x", end)
	}
	for i, p := range shopSetsPatches() {
		if p.name != want[i].name || uint32(len(p.code)) > want[i].room {
			t.Errorf("%s: %d bytes, room %d", p.name, len(p.code), want[i].room)
		}
	}
	if !bytes.Equal(shopNameCode[0x78:], []byte("shaper\x00")) {
		t.Error("the member's name")
	}
}

// With the patch .dgx has a second page with the three pieces and the two handler entries point to them; nothing else
// of the exe differs from one without it.
func TestShopSetsSynthetic(t *testing.T) {
	orig := SyntheticExe()
	on, _, err := Patch(orig, modB, Options{})
	if err != nil {
		t.Fatal(err)
	}
	off, _, err := Patch(orig, modB, Options{NoShopSets: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(on) != len(off)+0x1000 {
		t.Fatalf("lengths %#x %#x", len(on), len(off))
	}
	want := map[int]uint32{synthOpt + 4: 0xDAC200, synthOpt + 56: 0x1886000, dgxHeaderAt + 8: 0x2000, dgxHeaderAt + 16: 0x2000,
		synthOffset(shopSetsSite): 0x01C85040, synthOffset(shopNameSite): 0x01C852C0}
	for _, r := range diffRanges(off, on[:len(off)]) {
		if _, ok := want[r[0]&^3]; !ok || r[1] > r[0]&^3+4 {
			t.Errorf("unexpected change at %#x..%#x", r[0], r[1])
		}
	}
	for at, v := range want {
		if got := binary.LittleEndian.Uint32(on[at:]); got != v {
			t.Errorf("%#x: %#x, want %#x", at, got, v)
		}
	}
	page := make([]byte, 0x1000)
	for i, p := range shopSetsPatches() {
		copy(page[dgxPage2[i].offset-0x1000:], p.code)
	}
	if !bytes.Equal(on[len(off):], page) {
		t.Error("the second page")
	}
	half, piece := bytes.Clone(on), bytes.Clone(on)
	copy(half[synthOffset(shopNameSite):], shopSetsOrig)
	piece[len(off)+0x50] ^= 1
	for _, c := range []struct {
		b    []byte
		want string
	}{{orig, "as-shipped"}, {off, "as-shipped"}, {on, "on"}, {half, "unknown"}, {piece, "unknown"}} {
		if d, err := Describe(c.b); err != nil || d["shopsets"] != c.want {
			t.Errorf("describe %q, want %q (%v)", d["shopsets"], c.want, err)
		}
	}
	wrong := bytes.Clone(orig)
	wrong[synthOffset(shopSetsSite)] = 0xCC
	if _, _, err := Patch(wrong, modB, Options{}); err == nil {
		t.Error("another build's handler table is patched")
	}
}

// A copy patched by the last release (v1.3) is brought up to date at the next setup run, a second run writes nothing;
// a match host's copy without the patch stays as it is.
func TestShopSetsUpgrade(t *testing.T) {
	orig := SyntheticExe()
	older, _, _ := Patch(orig, modA, Options{NoShopSets: true, NoAllShapers: true})
	want, _, _ := Patch(orig, modA, Options{})
	exe := filepath.Join(t.TempDir(), "Dawngate.exe")
	if os.WriteFile(exe, older, 0o644) != nil || os.WriteFile(exe+OrigSuffix, orig, 0o644) != nil {
		t.Fatal("write")
	}
	fo := FileOptions{BaseSHA256: sha256Hex(orig)}
	if why, err := State(exe, modA, fo, nil); err != nil || why != "allshapers as-shipped (want on); shopsets as-shipped (want on)" {
		t.Errorf("state: %q %v", why, err)
	}
	if why, err := State(exe, modA, fo, HostKeys); err != nil || why != "" {
		t.Errorf("a host's state: %q %v", why, err)
	}
	if res, err := PatchFile(exe, modA, fo); err != nil || !res.Changed {
		t.Errorf("upgrade: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, want) {
		t.Error("the upgraded exe is not Patch's output")
	}
	if res, err := PatchFile(exe, modA, fo); err != nil || res.Changed {
		t.Errorf("again: %+v %v", res, err)
	}
	if why, err := State(exe, modA, fo, nil); err != nil || why != "" {
		t.Errorf("state after: %q %v", why, err)
	}
}
