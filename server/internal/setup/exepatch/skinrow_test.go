package exepatch

import (
	"bytes"
	"strings"
	"testing"
)

func TestSkinRowSynthetic(t *testing.T) {
	if len(skinRowOrig) != 29 || len(skinRowNew) != 29 {
		t.Fatalf("%d bytes for %d", len(skinRowNew), len(skinRowOrig))
	}
	orig := SyntheticExe()
	on, summary, err := Patch(orig, modB, Options{NoAllShapers: true, NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	off, offSummary, err := Patch(orig, modB, Options{NoSkinRow: true, NoAllShapers: true, NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary != offSummary+"; the Collection's row of skins shows a shaper's default skin too" {
		t.Errorf("summary %q", summary)
	}
	// on and off differ only at the site
	o := synthOffset(skinRowSite)
	for _, r := range diffRanges(off, on) {
		if r[0] < o || r[1] > o+len(skinRowNew) {
			t.Errorf("unexpected change at %#x..%#x", r[0], r[1])
		}
	}
	if !bytes.Equal(on[o:o+29], skinRowNew) || !bytes.Equal(off[o:o+29], skinRowOrig) {
		t.Errorf("on % x, off % x", on[o:o+29], off[o:o+29])
	}
	half := bytes.Clone(on)
	half[o] = 0xCC
	for _, c := range []struct {
		b    []byte
		want string
	}{{orig, "as-shipped"}, {off, "as-shipped"}, {on, "on"}, {half, "unknown"}} {
		if d, err := Describe(c.b); err != nil || d["skinrow"] != c.want {
			t.Errorf("describe skinrow %q, want %q (%v)", d["skinrow"], c.want, err)
		}
	}
	wrong := bytes.Clone(orig)
	wrong[o] = 0xCC
	if _, _, err := Patch(wrong, modB, Options{NoSkinRow: true}); err == nil ||
		!strings.Contains(err.Error(), "the Collection's default skin at 0x0041f342") {
		t.Errorf("a wrong build: %v", err)
	}
}

// On the real exe, what the patch relies on: the call of Collection_IsOwned with the stores of its answer before the
// site (the owned byte at [esp+0x33]), the store of the offer right after it, the owned byte's jump past everything
// that reads the offer, and past that only the offer's test against null.
func TestSkinRowOnTheGame(t *testing.T) {
	orig := gameExe(t)
	img, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		va   uint32
		want string
		what string
	}{
		{0x0041F32B, "8bf0753d", "mov esi,eax; jnz the other skins"},
		{0x0041F33A, "8844245f8844243f", "mov [esp+0x5f],al; mov [esp+0x3f],al (0x33 after the add)"},
		{0x0041F35F, "89442410889c2484000000eb67", "mov [esp+0x10],eax; mov [esp+0x84],bl; jmp 0x0041F3D3"},
		{0x0041F3EE, "385c24330f85d1020000", "cmp [esp+0x33],bl; jnz 0x0041F6C9 (owned)"},
		{0x0041F6FD, "8b4424103bc30f84fc050000", "mov eax,[esp+0x10]; cmp eax,ebx; jz 0x0041FD05 (dropped)"},
		{0x0041F709, "6a018d942470010000", "push 1; lea edx,[esp+0x170]: the name, the offer no longer needed"},
	} {
		o, err := img.offset(c.va, len(c.want)/2)
		if err != nil {
			t.Fatal(err)
		}
		if b := orig[o : o+len(c.want)/2]; !bytes.Equal(b, mustHex(c.want)) {
			t.Errorf("%#x: % x, want %s (%s)", c.va, b, c.want, c.what)
		}
	}
	o, err := img.offset(0x0041F335, 5)
	if err != nil || !bytes.Equal(orig[o:o+5], callRel(0x0041F335, collectionIsOwned)) {
		t.Errorf("the call before the site: % x %v", orig[o:o+5], err)
	}
}
