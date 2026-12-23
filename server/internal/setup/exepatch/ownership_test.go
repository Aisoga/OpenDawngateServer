package exepatch

import (
	"bytes"
	"strings"
	"testing"
)

// The ownership patch's new bytes as written out by hand from the disassembly (the guards with mask 0x2E, the two
// calls to Collection_IsOwned 0x00878840), so a change to ownershipSites' builders shows.
var ownershipWant = map[uint32]string{
	0x0087886A: "ba2e0000000fa3c27205", // mov edx,0x2e; bt edx,eax; jc 0x878879 (the inventory path)
	0x00878914: "ba2e0000000fa3c27330", // jnc 0x87894e (not on sale)
	0x00878B4A: "ba2e0000000fa3c27204",
	0x00878BB1: "ba2e0000000fa3c2720b",
	0x00879457: "ba2e0000000fa3c27204",
	0x008794B7: "ba2e0000000fa3c27204",
	0x00879617: "ba2e0000000fa3c27204",
	0x0087967A: "ba2e0000000fa3c27204",
	0x0087A3D3: "ba2e0000000fa3c2735c",
	0x0087B3EE: "ba2e0000000fa3c27330",
	0x0087B5AF: "ba2e0000000fa3c27338",
	// mov [esp+0x48],eax; push 0; push esi; call 0x878840; add esp,8; 5 nops
	0x0051E35B: "894424486a0056e8d9a4350083c4089090909090",
	// push eax; push 0; push edi; call 0x878840; add esp,8; mov cl,al; pop eax; nop
	0x0051B680: "506a0057e8b7d1350083c4088ac85890",
}

func TestOwnershipSites(t *testing.T) {
	sites := ownershipSites()
	if len(sites) != len(ownershipWant) {
		t.Fatalf("%d sites", len(sites))
	}
	for _, s := range sites {
		if len(s.orig) != len(s.new) {
			t.Errorf("%s: %d bytes for %d", s.what, len(s.new), len(s.orig))
		}
		if want := ownershipWant[s.va]; want != "" && !bytes.Equal(s.new, mustHex(want)) {
			t.Errorf("%s at %#x: % x, want %s", s.what, s.va, s.new, want)
		}
		// shapers (bit 0) never follow the inventory: the user's rule
		if s.new[0] == 0xBA && s.new[1]&1 != 0 {
			t.Errorf("%s: mask %#x locks shapers", s.what, s.new[1])
		}
	}
	if ownershipMask&1 != 0 || ownershipMask&0x0C != 0x0C {
		t.Errorf("mask %#x: shapers must stay owned, perks and gems must follow the inventory", ownershipMask)
	}
}

func TestOwnershipSynthetic(t *testing.T) {
	orig := SyntheticExe()
	on, summary, err := Patch(orig, modB, Options{NoSkinRow: true, NoAllShapers: true, NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	off, offSummary, err := Patch(orig, modB, Options{NoOwnership: true, NoSkinRow: true, NoAllShapers: true, NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary != offSummary+"; skins and wards owned by the inventory (the Collection's locks, shaper select), shapers always" {
		t.Errorf("summary %q", summary)
	}
	// on and off differ only at the 13 sites
	var allowed [][2]int
	for _, s := range ownershipSites() {
		o := synthOffset(s.va)
		allowed = append(allowed, [2]int{o, o + len(s.new)})
		if !bytes.Equal(on[o:o+len(s.new)], s.new) || !bytes.Equal(off[o:o+len(s.orig)], s.orig) {
			t.Errorf("%s: on % x, off % x", s.what, on[o:o+len(s.new)], off[o:o+len(s.orig)])
		}
	}
	for _, r := range diffRanges(off, on) {
		ok := false
		for _, a := range allowed {
			ok = ok || a[0] <= r[0] && r[1] <= a[1]
		}
		if !ok {
			t.Errorf("unexpected change at %#x..%#x", r[0], r[1])
		}
	}
	// describe: on, as-shipped, and unknown for a copy with only some of the sites
	half := bytes.Clone(on)
	s := ownershipSites()[12]
	copy(half[synthOffset(s.va):], s.orig)
	for _, c := range []struct {
		b    []byte
		want string
	}{{orig, "as-shipped"}, {off, "as-shipped"}, {on, "on"}, {half, "unknown"}} {
		if d, err := Describe(c.b); err != nil || d["ownership"] != c.want {
			t.Errorf("describe ownership %q, want %q (%v)", d["ownership"], c.want, err)
		}
	}
	// a wrong build is refused at the first site that differs
	wrong := bytes.Clone(orig)
	wrong[synthOffset(ownershipWards)] = 0xCC
	if _, _, err := Patch(wrong, modB, Options{NoOwnership: true}); err == nil ||
		!strings.Contains(err.Error(), "shaper select's ward carousel (owned) at 0x0051b680") {
		t.Errorf("a wrong build: %v", err)
	}
}

// On the real exe: the bytes around each site are 854's (the call before every guard, the stores after the two
// rewrites), and the Shaper Gallery's details panel is left as shipped.
func TestOwnershipOnTheGame(t *testing.T) {
	orig := gameExe(t)
	img, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	at := func(va uint32, n int) []byte {
		o, err := img.offset(va, n)
		if err != nil {
			t.Fatal(err)
		}
		return orig[o : o+n]
	}
	for _, g := range ownershipGuards {
		// mov eax,[esi] right before the guard: eax is the item's collection type
		if pre := at(g.va-2, 2); !bytes.Equal(pre, []byte{0x8B, 0x06}) {
			t.Errorf("%s: % x before it", g.what, pre)
		}
	}
	// the skin page: call EcommerceManager_GetBestOffer before, the owned byte's store after
	if b := at(ownershipSkins-5, 5); !bytes.Equal(b, callRel(ownershipSkins-5, 0x00AB9840)) {
		t.Errorf("before the skin page's site: % x", b)
	}
	if b := at(ownershipSkins+20, 13); !bytes.Equal(b, mustHex("8b97e81f00008b4c242c880411")) {
		t.Errorf("after the skin page's site: % x", b)
	}
	if b := at(ownershipWards-5, 5); !bytes.Equal(b, callRel(ownershipWards-5, 0x00AB9840)) {
		t.Errorf("before the ward carousel's site: % x", b)
	}
	if b := at(ownershipWards+16, 4); !bytes.Equal(b, mustHex("3bc37409")) {
		t.Errorf("after the ward carousel's site: % x", b)
	}
	p, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	pi, err := parsePE(p)
	if err != nil {
		t.Fatal(err)
	}
	const details = 0x0050E7AF // ShaperDetails_Refresh's dead test: left as shipped on purpose
	o1, _ := img.offset(details, 31)
	o2, _ := pi.offset(details, 31)
	if !bytes.Equal(orig[o1:o1+31], p[o2:o2+31]) ||
		!bytes.Equal(orig[o1:o1+31], mustHex("8b942430010000"+"8b5224"+"3bc3"+"0f95c1"+"884c2417"+"3acb"+"7408"+"3bd3"+"7404"+"885c2417")) {
		t.Errorf("the Shaper Gallery's details: % x", p[o2:o2+31])
	}
}
