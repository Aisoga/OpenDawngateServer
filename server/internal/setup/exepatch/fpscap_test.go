package exepatch

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"math"
	"strings"
	"testing"
)

// The fpscap and framepace pieces' golden bytes, the same constants as the Python patcher's tests pin (their assembly
// is in the Python patcher's docstrings, where its tests also disassemble and model them). fpscap: the code, zeros,
// the table 100, 60, 120, 144, 165, 240, 100, 100. framepace: 258 bytes of code, zeros, the margin 0.02f at +0x104.
const (
	fpsCapCodeHex = "8b462885c0745cf680d80100001f75535333db68fe3d52448b0d1841ba01e85df2dffe84c0740380cb0168ff3d5244" +
		"8b0d1841ba01e846f2dffe84c0740380cb0268fc3d52448b0d1841ba01e82ff2dffe84c0740380cb048b049df045c801" +
		"8946245be9d8b2defe" + "0000000000000000" +
		"640000003c0000007800000090000000a5000000f00000006400000064000000"
	framePaceCodeHex = "535783ec08ff15a8c81a0185c00f84e50000008bcc5150ff159cc81a01ff15d4c01a013b04240f85cc0000008b4424" +
		"1885c07f05b864000000f30f2ac8f30f1005e84e1c01f30f5ec1f30f2cc0f30f2ad0f30f58158447c801f30f5fc2f30f" +
		"59461cf30f2dd8f30f2c7e1c54ff158cc01a018b0df001c0018b15f401c00103cb83d2002b0c241b542404755585c974" +
		"513bcb774d8b04248b54240403c183d200a3f001c0018915f401c0018bc133d2f7f7487e096a0150ff1514c21a0154ff" +
		"158cc01a018b4424043b05f401c001720d770f8b04243b05f001c0017304f390ebdc8b0424a3f001c0018b442404a3f4" +
		"01c00183c4085f5bc383c4085f5be9ced2a2fe" + "0000" + "0ad7a33c"
)

func TestFpsCapGolden(t *testing.T) {
	code := fpsCapCode()
	if hex.EncodeToString(code) != fpsCapCodeHex {
		t.Errorf("fpscap piece %x", code)
	}
	va, room, _ := dgxPieceAt("fpscap")
	if va != 0x01C84580 || int(room) < len(code) || len(code) != 144 {
		t.Errorf("piece at %#x, room %d, %d bytes", va, room, len(code))
	}
	if fpsKeys != [3]uint32{0x44523DFE, 0x44523DFF, 0x44523DFC} {
		t.Errorf("keys %x", fpsKeys)
	}
	for i := 0; i < 8; i++ { // the choice itself, never 0 (the shipped limiter would keep its last cap)
		want := uint32(100)
		if i < len(fpsChoices) {
			want = fpsChoices[i]
		}
		if got := binary.LittleEndian.Uint32(code[fpsTableOffset+4*i:]); got != want {
			t.Errorf("table[%d] = %d, want %d", i, got, want)
		}
	}
	s := fpsCapSite()
	if s.va != 0x006B1C1F || len(s.orig) != 5 || len(s.new) != 5 || s.new[0] != 0xE8 ||
		s.va+5+binary.LittleEndian.Uint32(s.new[1:5]) != va {
		t.Errorf("site %#x % x", s.va, s.new)
	}
	// the shipped call's target is the getter the piece jumps on to
	if s.va+5+binary.LittleEndian.Uint32(s.orig[1:5]) != fpsGetter {
		t.Error("the shipped call doesn't call the getter")
	}
}

func TestFramePaceGolden(t *testing.T) {
	code := framePaceCode()
	if hex.EncodeToString(code) != framePaceCodeHex {
		t.Errorf("framepace piece %x", code)
	}
	va, room, _ := dgxPieceAt("framepace")
	if va != 0x01C84680 || int(room) < len(code) || len(code) != 264 {
		t.Errorf("piece at %#x, room %d, %d bytes", va, room, len(code))
	}
	if m := math.Float32frombits(binary.LittleEndian.Uint32(code[framePaceMarginOffset:])); m != 0.02 {
		t.Errorf("margin %v", m)
	}
	s := framePaceSite()
	if s.va != 0x006B1BD2 || len(s.new) != 5 || s.new[0] != 0xE8 || s.va+5+binary.LittleEndian.Uint32(s.new[1:5]) != va {
		t.Errorf("site %#x % x", s.va, s.new)
	}
	if s.va+5+binary.LittleEndian.Uint32(s.orig[1:5]) != frameLimiter {
		t.Error("the shipped call doesn't call the limiter")
	}
	// the piece ends in the jump on to the shipped limiter (the background)
	end := 258
	if code[end-5] != 0xE9 || va+uint32(end)+binary.LittleEndian.Uint32(code[end-4:end]) != frameLimiter {
		t.Errorf("the piece's last jump % x", code[end-5:end])
	}
	// the state lies in .tls's slack after the drag grab's (0x01C000C0-0x01C000EF)
	if framePaceState < 0x01C000F0 || framePaceState+8 > 0x01C00200 {
		t.Errorf("state at %#x", framePaceState)
	}
}

func TestFpsCapDescribe(t *testing.T) {
	orig := SyntheticExe()
	on, summary, err := Patch(orig, modB, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary, "; the frame rate limit follows the Options menu's choice (cave at 0x01c84580) "+
		"and holds the frames at a fixed length (cave at 0x01c84680)") {
		t.Errorf("summary %q", summary)
	}
	off, offSummary, err := Patch(orig, modB, Options{NoFpsCap: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(offSummary, "frame rate limit") {
		t.Errorf("summary without the cap %q", offSummary)
	}
	nodgx, _, err := Patch(orig, modB, Options{NoDgx: true})
	if err != nil {
		t.Fatal(err)
	}
	broken := bytes.Clone(on)
	broken[0x110A800+0x580+0x70] ^= 0xFF // the table changed
	brokenPace := bytes.Clone(on)
	brokenPace[0x110A800+0x680+0x104] ^= 0xFF // the margin changed
	oneSite := bytes.Clone(on)
	copy(oneSite[synthOffset(framePaceSiteVA):], framePaceSiteOrig) // the limiter's call as shipped
	for _, c := range []struct {
		name string
		b    []byte
		want string
	}{{"orig", orig, "as-shipped"}, {"on", on, "on"}, {"off", off, "as-shipped"}, {"nodgx", nodgx, "as-shipped"},
		{"broken", broken, "unknown"}, {"brokenPace", brokenPace, "unknown"}, {"oneSite", oneSite, "unknown"}} {
		if d, err := Describe(c.b); err != nil || d["fpscap"] != c.want {
			t.Errorf("%s: fpscap %q, want %q (%v)", c.name, d["fpscap"], c.want, err)
		}
	}
	// off is on without the two sites and the two pieces
	sites := []int{synthOffset(fpsSite), synthOffset(framePaceSiteVA)}
	for _, r := range diffRanges(on, off) {
		ok := false
		for _, s := range sites {
			ok = ok || (s <= r[0] && r[1] <= s+5)
		}
		ok = ok || (0x110A800+0x580 <= r[0] && r[1] <= 0x110A800+0x680+0x108)
		if !ok {
			t.Errorf("unexpected difference at %#x..%#x", r[0], r[1])
		}
	}
	for _, va := range []uint32{fpsSite, framePaceSiteVA} {
		bad := bytes.Clone(orig)
		bad[synthOffset(va)+1] ^= 0xFF
		if _, _, err := Patch(bad, modB, Options{}); err == nil {
			t.Errorf("a wrong build's call site %#x accepted", va)
		}
	}
}
