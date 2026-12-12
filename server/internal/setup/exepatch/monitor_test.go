package exepatch

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// monitorSHA256 is the piece's hash, the same as the Python patcher's.
const monitorSHA256 = "866b1ef4d64a3ff22c0710dd6ef14fbb9dcbd63cd7a255d6246f44d45a14b40d"

func TestMonitorPiece(t *testing.T) {
	code := monitorCode()
	va, room, err := dgxPieceAt("monitor")
	if err != nil || va != 0x01C84C50 || room != 0x200 || len(code) != 448 || uint32(len(code)) > room {
		t.Fatalf("piece at %#x room %#x, %d bytes (%v)", va, room, len(code), err)
	}
	if sha256Hex(code) != monitorSHA256 {
		t.Errorf("piece %s, want %s", sha256Hex(code), monitorSHA256)
	}
	// the calls inside the piece reach the shipped getters
	rel := func(at int) uint32 { return va + uint32(at) + 5 + binary.LittleEndian.Uint32(code[at+1:]) }
	for _, c := range []struct {
		at   int
		want uint32
	}{{0x7A, 0x00996230}, {0x164, 0x0096A360}, {0x1B4, 0x0096A2E0}} {
		if code[c.at] != 0xE8 || rel(c.at) != c.want {
			t.Errorf("call at +%#x: % x -> %#x, want %#x", c.at, code[c.at:c.at+5], rel(c.at), c.want)
		}
	}
	// each entry starts where the sites go
	starts := map[uint32][]byte{
		monitorEntrySize:    mustHex("a1a8bcbc01"),   // mov eax,[g_RwWindowHandle]
		monitorEntryPlace:   mustHex("837c240800"),   // cmp dword [esp+8],0 (hWndInsertAfter)
		monitorEntryWork:    mustHex("837c240430"),   // cmp dword [esp+4],0x30 (SPI_GETWORKAREA)
		monitorEntryFull:    mustHex("c6050001c001"), // mov byte [monitorFlag],0
		monitorEntryBorders: mustHex("e8"),           // call the Borderless Window getter
	}
	for off, want := range starts {
		if !bytes.Equal(code[off:off+uint32(len(want))], want) {
			t.Errorf("entry +%#x: % x", off, code[off:off+uint32(len(want))])
		}
	}
	// the state lies in .tls's free slack, between the drag grab's state and the paused line's
	if monitorState < dragState+dragStateRoom || monitorFlag+1 > pauseLineState || monitorFlag != monitorState+16 {
		t.Errorf("state %#x..%#x", monitorState, monitorFlag)
	}
}

func TestMonitorSites(t *testing.T) {
	va, _, _ := dgxPieceAt("monitor")
	sites := monitorSites()
	if len(sites) != 5 {
		t.Fatalf("%d sites", len(sites))
	}
	entries := []uint32{monitorEntrySize, monitorEntryPlace, monitorEntryWork, monitorEntryFull, monitorEntryBorders}
	for i, s := range sites {
		if len(s.new) != len(s.orig) {
			t.Errorf("site %#x: %d bytes for %d", s.va, len(s.new), len(s.orig))
		}
		target := s.va + 5 + binary.LittleEndian.Uint32(s.new[1:])
		if target != va+entries[i] {
			t.Errorf("site %#x -> %#x, want %#x", s.va, target, va+entries[i])
		}
		for _, b := range s.new[5:] {
			if b != 0x90 {
				t.Errorf("site %#x: % x", s.va, s.new)
			}
		}
	}
	// the size slot is a jump (its callers' return addresses stay theirs), the rest are calls
	if sites[0].new[0] != 0xE9 || sites[1].new[0] != 0xE8 || sites[4].new[0] != 0xE8 {
		t.Error("opcodes")
	}
}

func TestMonitorOnTheGame(t *testing.T) {
	orig := gameExe(t)
	img, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range monitorSites() {
		got, err := img.bytesAt(s.va, len(s.orig))
		if err != nil || !bytes.Equal(got, s.orig) {
			t.Errorf("site %#x: % x (%v)", s.va, got, err)
		}
	}
	// the size slot's whole shipped body, which the piece's fallback repeats
	body, _ := img.bytesAt(monSizeSite, 0x1A)
	if !bytes.Equal(body, mustHex("8b44240c8b4c24088b542404505152e81cffffff83c40cc20c00")) {
		t.Errorf("the size slot: % x", body)
	}
	if !bytes.Equal(monitorCode()[0x6B:0x6B+15], body[:15]) {
		t.Errorf("the fallback: % x", monitorCode()[0x6B:0x6B+15])
	}
	// the render manager's vtable slot +0x2C is the size slot
	slot, _ := img.bytesAt(0x012A899C, 4)
	if binary.LittleEndian.Uint32(slot) != monSizeSite {
		t.Errorf("render manager slot +0x2C: % x", slot)
	}
	patched, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := Describe(patched)
	off, _, _ := Patch(orig, modA, Options{NoMonitor: true})
	d2, _ := Describe(off)
	if d["monitor"] != "on" || d2["monitor"] != "as-shipped" {
		t.Errorf("describe %q %q", d["monitor"], d2["monitor"])
	}
}
