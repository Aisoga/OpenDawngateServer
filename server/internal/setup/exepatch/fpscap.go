package exepatch

import (
	"bytes"
	"encoding/binary"
	"math"
)

// The frame rate limit the player picks in the Options menu (patch_client.py's FPS_*, fps_cap_code, fps_cap_site,
// FRAME_PACE_*, frame_pace_code, frame_pace_site): 60, 100, 120, 144, 165 or 240 frames a second in the foreground,
// each frame held at a fixed length. MainLoop_LimitFrameRate (0x006B1A50, called by MainLoop_RunFrame at 0x006B1BD2
// with app +0x24 and +0x20) takes a non-zero app +0x24 as the foreground's cap (100 as shipped) and sleeps
// (uint)(1000 / cap - elapsed) whole milliseconds, so a frame time that isn't a whole number of ms comes out as
// alternating sleeps. The Options menu stores the choice as three booleans, OptionFpsCapBit0..2 (a 3-bit code, all off
// = 100; configpatch's gameOptions, the options table's 14th to 16th entries). Two sites:
//   - the frame's call of SP_GetMessageManager right after the frame clock calls .dgx's fpscap piece, which every 32nd
//     frame (the app system's frame count) reads the three app properties and writes the choice into app +0x24, then
//     jumps on to the getter;
//   - the frame's call of the limiter calls .dgx's framepace piece, which in the foreground waits until the last
//     frame's end plus the frame's length (a deadline on QueryPerformanceCounter: SleepEx for the bulk, a spin for the
//     rest) and in the background jumps on to the shipped limiter (30).
const (
	fpsSite        = 0x006B1C1F // call 0x00A6F8C0 (SP_GetMessageManager: mov eax,[0x01BA40A0]; ret)
	fpsGetter      = 0x00A6F8C0
	fpsTableOffset = 0x70 // the code -> app +0x24 table's offset in the piece (8 x uint32)

	framePaceSiteVA       = 0x006B1BD2 // call 0x006B1A50 (MainLoop_LimitFrameRate)
	frameLimiter          = 0x006B1A50
	framePaceState        = 0x01C001F0 // u64: the counter at the last foreground frame's end (.tls slack, writable)
	framePaceMarginOffset = 0x104      // the margin's offset in the piece (a float, ms)
	framePaceMargin       = 0.02       // a whole-ms frame (100: 10 ms) is held 20 us longer, so it hands on its whole ms
	float1000             = 0x011C4EE8 // 1000.0f in .rdata (the shipped limiter's)

	iatGetForegroundWindow      = 0x011AC8A8
	iatGetWindowThreadProcessID = 0x011AC89C
	iatGetCurrentProcessID      = 0x011AC0D4
	iatQueryPerformanceCounter  = 0x011AC08C
	iatSleepEx                  = 0x011AC214
)

var (
	fpsSiteOrig       = mustHex("e89cdc3b00")
	framePaceSiteOrig = mustHex("e879feffff")
	fpsKeys           = [3]uint32{fnv1("OptionFpsCapBit0"), fnv1("OptionFpsCapBit1"), fnv1("OptionFpsCapBit2")}
	// fpsChoices are the frame rates by code (6 and 7 are unused and give 100). The piece writes the choice itself:
	// the framepace piece turns it into the frame's length. (FPSCAP's table 94, 58, 111, 131, 148, 206 made up for
	// the shipped limiter's whole-millisecond sleeps measured from a counter the removed frame clock fix left behind.)
	fpsChoices = []uint32{100, 60, 120, 144, 165, 240}
)

// fpsCapCode is the fpscap piece (patch_client.py's fps_cap_code; its docstring has the assembly): the code, zeros,
// the 8-entry table at fpsTableOffset.
func fpsCapCode() []byte {
	va, _, _ := dgxPieceAt("fpscap")
	var bits []byte
	for i, key := range fpsKeys {
		bits = append(bits, 0x68)
		bits = append(bits, le32(key)...)
		bits = append(bits, 0x8B, 0x0D)
		bits = append(bits, le32(appPrefs)...)
		bits = append(bits, 0xE8, 0, 0, 0, 0)
		bits = append(bits, mustHex("84c0"+"7403"+"80cb")...)
		bits = append(bits, byte(1<<i))
	}
	body := append(mustHex("53"+"33db"), bits...)
	body = append(body, 0x8B, 0x04, 0x9D)
	body = append(body, le32(va+fpsTableOffset)...)
	body = append(body, mustHex("894624"+"5b")...)
	head := append(mustHex("8b4628"+"85c0"), 0x74, byte(7+2+len(body)))
	head = append(head, mustHex("f680d80100001f")...)
	head = append(head, 0x75, byte(len(body)))
	c := append(head, body...)
	for i := range fpsKeys { // the calls' rel32
		at := len(head) + 3 + i*len(bits)/3 + 5 + 6 + 1
		copy(c[at:], le32(appPrefsGetBool-(va+uint32(at)+4)))
	}
	c = append(c, 0xE9)
	c = append(c, le32(fpsGetter-(va+uint32(len(c))+4))...)
	if len(c) > fpsTableOffset {
		panic("fpscap: the code runs into its table")
	}
	c = append(c, make([]byte, fpsTableOffset-len(c))...)
	for i := 0; i < 8; i++ {
		v := fpsChoices[0]
		if i < len(fpsChoices) {
			v = fpsChoices[i]
		}
		c = append(c, le32(v)...)
	}
	return c
}

// fpsCapSite is the site and what it becomes: a call of the piece.
func fpsCapSite() dragGrabSite {
	va, _, _ := dgxPieceAt("fpscap")
	return dragGrabSite{fpsSite, fpsSiteOrig, append([]byte{0xE8}, le32(va-(fpsSite+5))...)}
}

// asmPart is one part of a piece assembled in two passes: bytes, a label, or a jump to a label (a short jcc by its
// opcode byte, or a near one by its two opcode bytes).
type asmPart struct {
	b     []byte
	label string
	jcc   []byte
	to    string
}

func asmBytes(b []byte) asmPart            { return asmPart{b: b} }
func asmLabel(name string) asmPart         { return asmPart{label: name} }
func asmJump(op []byte, to string) asmPart { return asmPart{jcc: op, to: to} }
func asmCall(iat uint32) asmPart           { return asmPart{b: append([]byte{0xFF, 0x15}, le32(iat)...)} }
func asmWith(pre string, v uint32, post string) []byte {
	b := append(mustHex(pre), le32(v)...)
	return append(b, mustHex(post)...)
}

// assemble is patch_client.py's _assemble.
func assemble(parts []asmPart) []byte {
	size := func(p asmPart) int {
		switch {
		case p.label != "":
			return 0
		case p.jcc != nil && len(p.jcc) == 2:
			return 6
		case p.jcc != nil:
			return 2
		}
		return len(p.b)
	}
	labels, at := map[string]int{}, 0
	for _, p := range parts {
		if p.label != "" {
			labels[p.label] = at
		}
		at += size(p)
	}
	var out []byte
	for _, p := range parts {
		switch {
		case p.label != "":
		case p.jcc != nil && len(p.jcc) == 2:
			out = append(out, p.jcc...)
			out = append(out, le32(uint32(int32(labels[p.to]-(len(out)+4))))...)
		case p.jcc != nil:
			d := labels[p.to] - (len(out) + 2)
			if d < -128 || d > 127 {
				panic("framepace: the jump to " + p.to + " is too far")
			}
			out = append(out, p.jcc[0], byte(int8(d)))
		default:
			out = append(out, p.b...)
		}
	}
	return out
}

// framePaceCode is the framepace piece (patch_client.py's frame_pace_code; its docstring has the assembly): the code,
// zeros, the margin as a float at framePaceMarginOffset.
func framePaceCode() []byte {
	va, _, _ := dgxPieceAt("framepace")
	state, stateHi, margin := uint32(framePaceState), uint32(framePaceState+4), va+framePaceMarginOffset
	short := func(op byte, to string) asmPart { return asmJump([]byte{op}, to) }
	parts := []asmPart{
		asmBytes(mustHex("53" + "57" + "83ec08")),
		asmCall(iatGetForegroundWindow), asmBytes(mustHex("85c0")), asmJump(mustHex("0f84"), "shipped"),
		asmBytes(mustHex("8bcc" + "51" + "50")), asmCall(iatGetWindowThreadProcessID),
		asmCall(iatGetCurrentProcessID), asmBytes(mustHex("3b0424")), asmJump(mustHex("0f85"), "shipped"),
		asmBytes(mustHex("8b442418" + "85c0" + "7f05" + "b864000000")),
		asmBytes(append(mustHex("f30f2ac8"), asmWith("f30f1005", float1000, "f30f5ec1")...)),
		asmBytes(append(mustHex("f30f2cc0"+"f30f2ad0"), asmWith("f30f5815", margin, "f30f5fc2")...)),
		asmBytes(mustHex("f30f59461c" + "f30f2dd8" + "f30f2c7e1c")),
		asmBytes(append([]byte{0x54}, asmCall(iatQueryPerformanceCounter).b...)),
		asmBytes(append(asmWith("8b0d", state, ""), asmWith("8b15", stateHi, "03cb"+"83d200")...)),
		asmBytes(mustHex("2b0c24" + "1b542404")), short(0x75, "store"),
		asmBytes(mustHex("85c9")), short(0x74, "store"), asmBytes(mustHex("3bcb")), short(0x77, "store"),
		asmBytes(append(asmWith("8b0424"+"8b542404"+"03c1"+"83d200"+"a3", state, ""), asmWith("8915", stateHi, "")...)),
		asmBytes(mustHex("8bc1" + "33d2" + "f7f7" + "48")), short(0x7E, "spin"),
		asmBytes(append(mustHex("6a01"+"50"), asmCall(iatSleepEx).b...)),
		asmLabel("spin"), asmBytes(append([]byte{0x54}, asmCall(iatQueryPerformanceCounter).b...)),
		asmBytes(asmWith("8b442404"+"3b05", stateHi, "")), short(0x72, "wait"), short(0x77, "store"),
		asmBytes(asmWith("8b0424"+"3b05", state, "")), short(0x73, "store"),
		asmLabel("wait"), asmBytes(mustHex("f390")), short(0xEB, "spin"),
		asmLabel("store"), asmBytes(append(asmWith("8b0424"+"a3", state, ""), asmWith("8b442404"+"a3", stateHi, "")...)),
		asmBytes(mustHex("83c408" + "5f" + "5b" + "c3")),
		asmLabel("shipped"), asmBytes(mustHex("83c408" + "5f" + "5b")),
	}
	c := assemble(parts)
	c = append(c, 0xE9)
	c = append(c, le32(frameLimiter-(va+uint32(len(c))+4))...)
	if len(c) > framePaceMarginOffset {
		panic("framepace: the code runs into its constant")
	}
	c = append(c, make([]byte, framePaceMarginOffset-len(c))...)
	var f [4]byte
	binary.LittleEndian.PutUint32(f[:], math.Float32bits(framePaceMargin))
	return append(c, f[:]...)
}

// framePaceSite is the limiter's call site and what it becomes: a call of the piece.
func framePaceSite() dragGrabSite {
	va, _, _ := dgxPieceAt("framepace")
	return dragGrabSite{framePaceSiteVA, framePaceSiteOrig, append([]byte{0xE8}, le32(va-(framePaceSiteVA+5))...)}
}

// describeFpsCap is Description["fpscap"]: "on", "as-shipped" or "unknown" (both sites and both pieces).
func describeFpsCap(img *peImage, dgx string) string {
	s, p := fpsCapSite(), framePaceSite()
	got, err := img.bytesAt(s.va, len(s.orig))
	gotP, errP := img.bytesAt(p.va, len(p.orig))
	switch {
	case err != nil || errP != nil:
		return "unknown"
	case bytes.Equal(got, s.orig) && bytes.Equal(gotP, p.orig):
		return "as-shipped"
	case dgx == "on" && bytes.Equal(got, s.new) && bytes.Equal(gotP, p.new):
		for _, piece := range []struct {
			name string
			code []byte
		}{{"fpscap", fpsCapCode()}, {"framepace", framePaceCode()}} {
			va, _, _ := dgxPieceAt(piece.name)
			if b, err := img.bytesAt(va, len(piece.code)); err != nil || !bytes.Equal(b, piece.code) {
				return "unknown"
			}
		}
		return "on"
	}
	return "unknown"
}
