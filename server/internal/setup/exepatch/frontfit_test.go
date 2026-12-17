package exepatch

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// frontFitSHA256 is the piece's hash, the same as the Python patcher's (whose tests run the piece in an
// emulator against front_fit_size; frontFitSize below is the same model).
const frontFitSHA256 = "ca7d27f0efe82d495fc842e1d3f84c82d2c1f505ac0d3b848cd92fd8a804ec41"

// frontFitSize is what the piece answers (patch_client.py's front_fit_size): frame is AdjustWindowRectEx's left, top,
// right, bottom of an empty rectangle, work the work area's. The window is centred, so the larger of the frame's two
// sides counts on both.
func frontFitSize(w, h int32, frame, work [4]int32) (int32, int32) {
	fx := 2 * max(-frame[0], frame[2])
	fy := 2 * max(-frame[1], frame[3])
	aw := work[2] - work[0] - fx
	ah := work[3] - work[1] - fy
	if (w <= aw && h <= ah) || aw <= 0 || ah <= 0 {
		return w, h
	}
	if k := min(aw>>4, ah/9); k > 0 {
		return 16 * k, 9 * k
	}
	return w, h
}

func TestFrontFitPiece(t *testing.T) {
	code := frontFitCode()
	va, room, err := dgxPieceAt("frontfit")
	if err != nil || va != 0x01C84E50 || room != 0x100 || len(code) != 203 {
		t.Fatalf("piece at %#x room %#x, %d bytes (%v)", va, room, len(code), err)
	}
	if sha256Hex(code) != frontFitSHA256 {
		t.Errorf("piece %s, want %s", sha256Hex(code), frontFitSHA256)
	}
	// the two imports it calls: AdjustWindowRectEx, SystemParametersInfoA
	for _, c := range []struct {
		at   int
		want uint32
	}{{0x2D, 0x011AC83C}, {0x42, 0x011AC8A4}} {
		if !bytes.Equal(code[c.at:c.at+2], []byte{0xFF, 0x15}) || binary.LittleEndian.Uint32(code[c.at+2:]) != c.want {
			t.Errorf("call at +%#x: % x", c.at, code[c.at:c.at+6])
		}
	}
	// the style and extended style it asks the frame of: flags 0x1B's (WS_CAPTION | WS_SYSMENU | WS_THICKFRAME |
	// WS_MINIMIZEBOX, WS_EX_WINDOWEDGE | WS_EX_CLIENTEDGE)
	if !bytes.Contains(code, mustHex("680003000050680000ce00")) {
		t.Error("the frame's style")
	}
	// pushad ... popad; ret
	if code[0] != 0x60 || !bytes.Equal(code[len(code)-2:], []byte{0x61, 0xC3}) {
		t.Error("pushad / popad ret")
	}
}

func TestFrontFitSite(t *testing.T) {
	s := frontFitSite()
	va, _, _ := dgxPieceAt("frontfit")
	if s.va != 0x0096B32F || len(s.orig) != 12 || len(s.new) != 12 || s.new[0] != 0xE8 {
		t.Fatalf("site %#x % x -> % x", s.va, s.orig, s.new)
	}
	if target := s.va + 5 + binary.LittleEndian.Uint32(s.new[1:]); target != va {
		t.Errorf("site -> %#x, want %#x", target, va)
	}
	if !bytes.Equal(s.new[5:], bytes90(7)) {
		t.Errorf("site % x", s.new)
	}
}

func TestFrontFitModel(t *testing.T) {
	framed := [4]int32{-10, -33, 10, 10}
	for _, c := range []struct {
		w, h   int32
		frame  [4]int32
		work   [4]int32
		ww, wh int32
	}{
		{1440, 810, framed, [4]int32{0, 0, 1920, 1040}, 1440, 810}, // this PC: kept
		{2580, 1451, framed, [4]int32{0, 0, 1920, 1040}, 1728, 972},
		{1920, 1080, framed, [4]int32{0, 0, 2560, 1040}, 1728, 972},  // 2560 x 1080
		{2580, 1451, framed, [4]int32{0, 0, 3440, 1400}, 2368, 1332}, // 3440 x 1440
		{3840, 2160, framed, [4]int32{0, 0, 5120, 1400}, 2368, 1332}, // 5120 x 1440
		{1920, 1080, framed, [4]int32{0, 0, 2560, 1400}, 1920, 1080}, // 2560 x 1440: kept
		{3000, 900, framed, [4]int32{0, 0, 1920, 1040}, 1728, 972},   // too wide
		{2580, 1451, framed, [4]int32{0, 0, 100, 70}, 2580, 1451},    // nothing fits: kept
	} {
		if w, h := frontFitSize(c.w, c.h, c.frame, c.work); w != c.ww || h != c.wh {
			t.Errorf("%d x %d in %v: %d x %d, want %d x %d", c.w, c.h, c.work, w, h, c.ww, c.wh)
		}
	}
}

func TestFrontFitOnTheGame(t *testing.T) {
	orig := gameExe(t)
	img, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	s := frontFitSite()
	if got, err := img.bytesAt(s.va, len(s.orig)); err != nil || !bytes.Equal(got, s.orig) {
		t.Errorf("site %#x: % x (%v)", s.va, got, err)
	}
	// what follows the site: mov edi,[esp+0x4c]; mov [esi],eax; mov [edi],ecx (the loads it replaces feed them)
	if got, _ := img.bytesAt(s.va+12, 8); !bytes.Equal(got, mustHex("8b7c244c"+"8906"+"890f")) {
		t.Errorf("after the site: % x", got)
	}
	on, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	off, _, _ := Patch(orig, modA, Options{NoFrontFit: true})
	nodgx, _, _ := Patch(orig, modA, Options{NoDgx: true})
	d, _ := Describe(on)
	d2, _ := Describe(off)
	d3, _ := Describe(nodgx)
	if d["frontfit"] != "on" || d2["frontfit"] != "as-shipped" || d3["frontfit"] != "as-shipped" {
		t.Errorf("describe %q %q %q", d["frontfit"], d2["frontfit"], d3["frontfit"])
	}
}
