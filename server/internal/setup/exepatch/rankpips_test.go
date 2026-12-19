package exepatch

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"testing"
)

// The bytes the pips' site and the two parts must be (MOD7, MOD7PIPS; the assembly in rankpips.go, the same in
// patch_client.py's rank_pips_code and rank_pips_tail_code): the head at .dgx + 0xF50, the tail at + 0xFE0, the site
// 0x004080AD.
func TestRankPipsPieces(t *testing.T) {
	ps := rankPipsPatches()
	if len(ps) != 2 || ps[0].name != "rankpips" || ps[1].name != "rankpips_tail" || len(ps[1].sites) != 0 {
		t.Fatalf("parts %v", ps)
	}
	head, tail := ps[0].code, ps[1].code
	wantHead := "509c60e8" + "78b7c8fe" + "31c985c0741a8b406885c074138b480883e905837c2404067506" + "8b480c83e903" + "e9 63000000"
	wantTail := "85c97f0231c98b4424682bc1730231c08944242461" + "9d8b08" + "e9 b73078fe"
	if got := fmt.Sprintf("%x", head); got != stripSpaces(wantHead) {
		t.Errorf("head %s, want %s", got, stripSpaces(wantHead))
	}
	if got := fmt.Sprintf("%x", tail); got != stripSpaces(wantTail) {
		t.Errorf("tail %s, want %s", got, stripSpaces(wantTail))
	}
	if len(head) != 45 || len(tail) != 29 {
		t.Errorf("lengths %d %d", len(head), len(tail))
	}
	hva, hroom, _ := dgxPieceAt("rankpips")
	tva, troom, _ := dgxPieceAt("rankpips_tail")
	if hva != 0x01C84F50 || hroom != 0x30 || tva != 0x01C84FE0 || troom != 0x20 {
		t.Errorf("rooms %#x %#x %#x %#x", hva, hroom, tva, troom)
	}
	// the call's target, the head's jump to the tail, the tail's way back
	if to := hva + 8 + binary.LittleEndian.Uint32(head[4:]); to != 0x009106D0 {
		t.Errorf("call %#x", to)
	}
	if to := hva + 45 + binary.LittleEndian.Uint32(head[41:]); to != tva {
		t.Errorf("head jumps to %#x", to)
	}
	if to := tva + 29 + binary.LittleEndian.Uint32(tail[25:]); to != 0x004080B4 {
		t.Errorf("tail jumps to %#x", to)
	}
	s := ps[0].sites
	if len(s) != 1 || s[0].va != 0x004080AD || !bytes.Equal(s[0].orig, mustHex("8b4c2440518b08")) ||
		len(s[0].new) != 7 || s[0].new[0] != 0xE9 || !bytes.Equal(s[0].new[5:], []byte{0x90, 0x90}) {
		t.Fatalf("site %+v", s)
	}
	if to := uint32(0x004080AD) + 5 + binary.LittleEndian.Uint32(s[0].new[1:]); to != hva {
		t.Errorf("site jumps to %#x", to)
	}
}

func stripSpaces(s string) string { return string(bytes.ReplaceAll([]byte(s), []byte(" "), nil)) }

// MOD7's cave of 7edb1256, which saved only eax (the head 41 bytes at the same place, its call and jumps right for
// it): the weakened copy TestRankPipsVectors must catch (R5).
const (
	rankPipsWeakHead = "50e87ab7c8fe31c985c074188b406885c074118b480883e90583fe0675068b480c83e903e967000000"
	rankPipsWeakTail = "85c97f0231c98b4424442bc1730231c059508b09e9bb3078fe"
)

// The memory image 0x009106D0 (LabsLevel_GetActiveLevelUpTuning) reads (its listing: the mods notes' *The mod in the
// client's UI (MOD7)*): FUN_008EF090 the thread's context [[fs:0x2C] + [0x01BFED30]*4] + 0x34, FUN_008EF1E0 its level
// (+0x19DF0), the level's record (+0x68) and its own tuning handle (+0x60C); none of them: the static handle object
// 0x01B4116C (guard bit 0 of 0x01B41178, made by 0x008D4EC0 on the first call), whose first word is the handle of the
// shipped Tuning.LevelUpTuning (0x006C19A0: mov eax,[ecx]). A handle's data is its +0x68: maxAbilityRank +8,
// maxUltimateRank +0xC.
const (
	pipFS       = 0x7FFD0000 // fs's base (the TEB): fs:[0] the SEH chain, fs:[0x2C] the TLS array
	pipTLSIndex = 0x01BFED30
	pipTLSArray = 0x31000000
	pipTLSBlock = 0x31001000
	pipContext  = 0x31002000
	pipLevel    = 0x31003000
	pipLevelRec = 0x31004000
	pipGuard    = 0x01B41178
	pipStatic   = 0x01B4116C
	pipCtor     = 0x008D4EC0 // the static's constructor (thiscall, ret 8)
	pipHandle   = 0x30002000
	pipData     = 0x30003000
	pipSEH      = 0x1FFFFF00 // fs:[0] before
)

// pipTuning is a memory image for 0x009106D0: nullHandle Tuning.LevelUpTuning's handle null ("its global null": no
// level, the static's handle 0), nullData a handle whose data (+0x68) is null, level the level's own handle (+0x60C)
// rather than the static's; maxRank and maxUlt the data's maxima.
type pipTuning struct {
	nullHandle, nullData, level bool
	maxRank, maxUlt             uint32
}

func (tu pipTuning) handle() uint32 {
	if tu.nullHandle {
		return 0
	}
	return pipHandle
}

// image writes the memory image: the TLS chain to a context without a level (or, tu.level, to the level whose record
// holds the handle; the static then a different, empty handle), the static's guard set (the state at the site:
// TestRankPipsFromEntry), the handle's data.
func (tu pipTuning) image(m *x86) {
	m.fs = pipFS
	m.wr(pipFS, pipSEH)
	m.wr(pipFS+0x2C, pipTLSArray)
	m.wr(pipTLSIndex, 2)
	m.wr(pipTLSArray+8, pipTLSBlock)
	m.wr(pipGuard, 1)
	if tu.level {
		m.wr(pipTLSBlock+0x34, pipContext)
		m.wr(pipContext+0x19DF0, pipLevel)
		m.wr(pipLevel+0x68, pipLevelRec)
		m.wr(pipLevelRec+0x60C, tu.handle())
		m.wr(pipStatic, 0x3000F000)
	} else {
		m.zero(pipTLSBlock+0x34, 4) // no context
		m.wr(pipStatic, tu.handle())
	}
	if tu.nullData {
		m.zero(pipHandle+0x68, 4)
	} else {
		m.wr(pipHandle+0x68, pipData)
	}
	m.wr(pipData+8, tu.maxRank)
	m.wr(pipData+0xC, tu.maxUlt)
}

// pipMode is how the vectors answer 0x009106D0: its real bytes over the image (R3), or a stub that answers the handle
// and clobbers eax, ecx, edx and the flags (the caller-saved set), or one that clobbers ebx, esi, edi, ebp too (R5).
type pipMode int

const (
	pipReal pipMode = iota
	pipStub
	pipHostile
)

func (p pipMode) String() string { return [...]string{"real 0x009106D0", "stub", "hostile stub"}[p] }

// clobber is what a stub does to the registers and flags a callee may change: eax, ecx, edx and the flags, and with
// all also ebx, esi, edi and ebp.
func clobber(m *x86, all bool) {
	m.r[rEAX], m.r[rECX], m.r[rEDX] = 0xEAEAEAEA, 0xCCCCCCCC, 0xDDDDDDDD
	m.cf, m.zf, m.sf, m.of = !m.cf, !m.zf, !m.sf, !m.of
	if all {
		m.r[rEBX], m.r[rESI], m.r[rEDI], m.r[rEBP] = 0xBBBBBBBB, 0x55555555, 0x77777777, 0x99999999
	}
}

// pipState is the machine at 0x004080B4: every register, the flags, the value pushed, and every byte at or above
// [esp + 4] or outside the stack (the words below esp are dead).
type pipState struct {
	r      [8]uint32
	flags  uint32
	pushed uint32
	mem    string
}

const pipStackLo, pipESP0 = 0x1F000000, 0x20000000

// pips runs the exe image from 0x004080AD to 0x004080B4 for slot (3-6) at rank over tu's image, 0x009106D0 run as mode
// says, with every register and flag set to a known value at the site.
func pips(t *testing.T, img *peImage, slot, rank uint32, tu pipTuning, mode pipMode) pipState {
	t.Helper()
	st, _ := pipsRun(t, img, slot, rank, tu, mode, false)
	return st
}

// pipsRun is pips; with allowFault a read fault ends the run and is returned instead of failing the test.
func pipsRun(t *testing.T, img *peImage, slot, rank uint32, tu pipTuning, mode pipMode, allowFault bool) (pipState, *memFault) {
	t.Helper()
	const helper, slotPtr = 0x30000000, 0x30001000
	m := &x86{mem: map[uint32]byte{}, img: img, stopAt: 0x004080B4, stubs: map[uint32]func(*x86){},
		allowFault: allowFault}
	tu.image(m)
	if mode != pipReal {
		m.stubs[rankPipsTune] = func(m *x86) {
			clobber(m, mode == pipHostile)
			m.r[rEAX] = tu.handle()
		}
	}
	m.stubs[pipCtor] = func(m *x86) { t.Fatal("0x008D4EC0 called with the guard set") }
	m.wr(slotPtr, helper)
	m.wr(pipESP0-4+0x40, rank) // call pushes its return address first: the frame's [esp+0x40] then
	m.r = [8]uint32{slotPtr, 0xC0C0C0C0, 0x0D0D0D0D, 0xB1B1B1B1, pipESP0, 0xA1A1A1A1, slot, 0xE1E1E1E1}
	m.cf, m.zf, m.sf, m.of = true, false, true, false
	m.call(t, 0x004080AD)
	if m.fault != nil {
		return pipState{}, m.fault
	}
	return m.state(), nil
}

func (m *x86) state() pipState {
	esp := m.r[rESP]
	var keys []uint32
	for a := range m.mem {
		if a < pipStackLo || a >= esp+4 {
			keys = append(keys, a)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	var sb strings.Builder
	for _, a := range keys {
		if m.mem[a] != 0 {
			fmt.Fprintf(&sb, "%x=%x;", a, m.mem[a])
		}
	}
	return pipState{r: m.r, flags: m.eflags(), pushed: m.rd(esp, 4), mem: sb.String()}
}

// noNullChecks is the patched exe with the head's two null checks (jz .tail at +12 and +19: 74 1A, 74 13) made nops.
func noNullChecks(t *testing.T, patched []byte) *peImage {
	t.Helper()
	data := bytes.Clone(patched)
	img, err := parsePE(data)
	if err != nil {
		t.Fatal(err)
	}
	va, _, _ := dgxPieceAt("rankpips")
	off, err := img.offset(va, 45)
	if err != nil {
		t.Fatal(err)
	}
	for _, at := range []int{12, 19} {
		if data[off+at] != 0x74 {
			t.Fatalf("head +%d: %#x, not jz", at, data[off+at])
		}
		data[off+at], data[off+at+1] = 0x90, 0x90
	}
	if img, err = parsePE(data); err != nil {
		t.Fatal(err)
	}
	return img
}

// The null checks are seen (MOD7PIPS review 2, F1): the emulator faults on a read nothing wrote outside the image, so
// a head without its two jz reads [0+0x68] (a null handle) or [0+8] / [0+0xC] (null data) and fails, with the real
// 0x009106D0 and with both stubs; with a handle and data it runs as the cave does. The real cave never faults
// (TestRankPipsVectors runs every vector with faulting reads).
func TestRankPipsNullChecksSeen(t *testing.T) {
	orig := gameExe(t)
	patched, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	img, err := parsePE(patched)
	if err != nil {
		t.Fatal(err)
	}
	weak := noNullChecks(t, patched)
	for _, c := range []struct {
		what  string
		tu    pipTuning
		fault uint32 // the address read; 0 = no fault
	}{
		{"a null handle", pipTuning{nullHandle: true, maxRank: 6, maxUlt: 4}, 0x68},
		{"null data", pipTuning{nullData: true, maxRank: 6, maxUlt: 4}, 8},
		{"the mod (6, 4)", pipTuning{maxRank: 6, maxUlt: 4}, 0},
	} {
		for slot := uint32(3); slot <= 6; slot++ {
			for _, mode := range []pipMode{pipReal, pipStub, pipHostile} {
				good, gf := pipsRun(t, img, slot, 4, c.tu, mode, true)
				w, wf := pipsRun(t, weak, slot, 4, c.tu, mode, true)
				switch {
				case gf != nil:
					t.Errorf("%s, %v, slot %d: the cave faults (%#x at %#x)", c.what, mode, slot, gf.addr, gf.eip)
				case c.fault == 0 && (wf != nil || w != good):
					t.Errorf("%s, %v, slot %d: without the checks %+v %v, want %+v", c.what, mode, slot, w, wf, good)
				case c.fault != 0 && (wf == nil || wf.addr != c.fault):
					t.Errorf("%s, %v, slot %d: without the checks no fault at [%#x] (%v)", c.what, mode, slot, c.fault, wf)
				}
			}
		}
	}
}

// weakImage is the patched exe with MOD7's weakened cave (no save and restore) in the two parts' rooms.
func weakImage(t *testing.T, patched []byte) *peImage {
	t.Helper()
	data := bytes.Clone(patched)
	img, err := parsePE(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct{ name, code string }{{"rankpips", rankPipsWeakHead}, {"rankpips_tail", rankPipsWeakTail}} {
		va, room, _ := dgxPieceAt(p.name)
		off, err := img.offset(va, int(room))
		if err != nil {
			t.Fatal(err)
		}
		copy(data[off:off+int(room)], make([]byte, room))
		copy(data[off:], mustHex(p.code))
	}
	if img, err = parsePE(data); err != nil {
		t.Fatal(err)
	}
	return img
}

// The vectors (R3, R5), run on the bytes from 0x004080AD to 0x004080B4: the untouched exe pushes the rank as it is; the
// patched exe pushes the same for classic's tuning (5, 3) at ranks 0-5 and 0-3 (and above), for a tuning within the
// bar's pips (3, 2), for a null handle and for null data; a mod's (6, 4) pushes rank - 1, (8, 8) rank - 3 and rank - 5,
// never below 0; and everything else at 0x004080B4 (eax, ebx, ecx, edx, esi, edi, ebp, esp, the flags, the memory at
// and above esp + 4) is the untouched exe's. Each vector runs with the real 0x009106D0 over its memory image, with a
// stub that clobbers the caller-saved set and with one that clobbers every register: the cave passes all three. MOD7's
// cave without the save and restore fails every vector under the hostile stub (a callee-saved register differs) and
// under the plain stub (eax or edx differs), which shows the comparison sees both.
func TestRankPipsVectors(t *testing.T) {
	orig := gameExe(t)
	patched, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := Describe(patched); d["rankpips"] != "on" {
		t.Fatalf("rankpips %q", d["rankpips"])
	}
	if d, _ := Describe(orig); d["rankpips"] != "as-shipped" {
		t.Fatalf("untouched rankpips %q", d["rankpips"])
	}
	img, err := parsePE(patched)
	if err != nil {
		t.Fatal(err)
	}
	untouched, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	weak := weakImage(t, patched)
	classic := pipTuning{maxRank: 5, maxUlt: 3}
	floor := func(r, off uint32) uint32 {
		if r < off {
			return 0
		}
		return r - off
	}
	runs := 0
	for _, c := range []struct {
		what   string
		tu     pipTuning
		offQWE uint32
		offR   uint32
	}{
		{"classic (5, 3)", classic, 0, 0},
		{"classic (5, 3), the level's own", pipTuning{level: true, maxRank: 5, maxUlt: 3}, 0, 0},
		{"within the bar's pips (3, 2)", pipTuning{maxRank: 3, maxUlt: 2}, 0, 0},
		{"none (0, 0)", pipTuning{}, 0, 0},
		{"a huge maximum (0xFFFFFFFF: negative, never an offset)", pipTuning{maxRank: 0xFFFFFFFF, maxUlt: 0xFFFFFFFF}, 0, 0},
		{"a null handle (no level, the static's handle null)", pipTuning{nullHandle: true, maxRank: 6, maxUlt: 4}, 0, 0},
		{"null data (the handle set, its record null)", pipTuning{nullData: true, maxRank: 6, maxUlt: 4}, 0, 0},
		{"the mod (6, 4)", pipTuning{maxRank: 6, maxUlt: 4}, 1, 1},
		{"the mod (6, 4), the level's own", pipTuning{level: true, maxRank: 6, maxUlt: 4}, 1, 1},
		{"(8, 8)", pipTuning{maxRank: 8, maxUlt: 8}, 3, 5},
	} {
		for slot := uint32(3); slot <= 6; slot++ {
			off := c.offQWE
			if slot == 6 {
				off = c.offR
			}
			for rank := uint32(0); rank <= 8; rank++ {
				for _, mode := range []pipMode{pipReal, pipStub, pipHostile} {
					ship := pips(t, untouched, slot, rank, c.tu, mode)
					if ship.pushed != rank {
						t.Fatalf("untouched exe pushes %d for rank %d", ship.pushed, rank)
					}
					want := ship
					want.pushed = floor(rank, off)
					if got := pips(t, img, slot, rank, c.tu, mode); got != want {
						t.Errorf("%s, %v, slot %d, rank %d: %+v, want %+v", c.what, mode, slot, rank, got, want)
					}
					w := pips(t, weak, slot, rank, c.tu, mode)
					switch {
					case w == want:
						t.Errorf("%s, %v, slot %d, rank %d: the weakened cave passes", c.what, mode, slot, rank)
					case mode == pipHostile && w.r[rEBX] == want.r[rEBX] && w.r[rESI] == want.r[rESI] &&
						w.r[rEDI] == want.r[rEDI] && w.r[rEBP] == want.r[rEBP]:
						t.Errorf("%s, slot %d, rank %d: the hostile stub doesn't show in the weakened cave", c.what, slot, rank)
					case mode == pipStub && w.r[rEAX] == want.r[rEAX] && w.r[rEDX] == want.r[rEDX]:
						t.Errorf("%s, slot %d, rank %d: eax and edx as shipped in the weakened cave", c.what, slot, rank)
					}
					runs++
				}
			}
		}
	}
	// the user's rule for the test mod and the user's mod: rank 6 = five pips, R rank 4 = three, rank 1 = none
	mod := pipTuning{maxRank: 6, maxUlt: 4}
	if pips(t, img, 3, 6, mod, pipReal).pushed != 5 || pips(t, img, 6, 4, mod, pipReal).pushed != 3 ||
		pips(t, img, 3, 1, mod, pipReal).pushed != 0 || pips(t, img, 6, 1, mod, pipReal).pushed != 0 {
		t.Error("the mod's pips")
	}
	t.Logf("%d vector runs, each against the untouched exe's state and the weakened cave's", runs)
}

// 0x009106D0 run alone on its real bytes (R3): over each memory image it returns the level's own handle, else the
// static's (also when the static's handle is null); it reads no register before writing it (two runs with different
// values in ecx, edx, ebx, esi, edi and ebp give the same result), it changes only eax, ecx and edx (and the flags),
// keeps the stack and fs:[0]; on the first call (the guard clear) it makes the static through 0x008D4EC0 once.
func TestRankPipsTuningGetter(t *testing.T) {
	img, err := parsePE(gameExe(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what  string
		setup func(m *x86)
		want  uint32
		ctor  bool
	}{
		{"no context, the static's handle null", func(m *x86) { m.wr(pipStatic, 0) }, 0, false},
		{"no context, the static's handle set", func(m *x86) {}, pipHandle, false},
		{"a context without a level", func(m *x86) {
			m.wr(pipTLSBlock+0x34, pipContext)
			m.zero(pipContext+0x19DF0, 4)
		}, pipHandle, false},
		{"a level without a record", func(m *x86) {
			m.wr(pipTLSBlock+0x34, pipContext)
			m.wr(pipContext+0x19DF0, pipLevel)
			m.zero(pipLevel+0x68, 4)
		}, pipHandle, false},
		{"a level record without a tuning", func(m *x86) {
			m.wr(pipTLSBlock+0x34, pipContext)
			m.wr(pipContext+0x19DF0, pipLevel)
			m.wr(pipLevel+0x68, pipLevelRec)
			m.zero(pipLevelRec+0x60C, 4)
		}, pipHandle, false},
		{"the level's own tuning", func(m *x86) {
			m.wr(pipTLSBlock+0x34, pipContext)
			m.wr(pipContext+0x19DF0, pipLevel)
			m.wr(pipLevel+0x68, pipLevelRec)
			m.wr(pipLevelRec+0x60C, 0x3000A000)
		}, 0x3000A000, false},
		{"the first call: the guard clear", func(m *x86) { m.wr(pipGuard, 0); m.wr(pipStatic, 0) }, pipHandle, true},
	} {
		var results []uint32
		for _, junk := range []uint32{0x11111111, 0xFFFFFFF0} {
			m := &x86{mem: map[uint32]byte{}, img: img, stubs: map[uint32]func(*x86){}}
			pipTuning{maxRank: 6, maxUlt: 4}.image(m)
			c.setup(m)
			ctors := 0
			m.stubs[pipCtor] = func(m *x86) {
				name, _ := img.bytesAt(m.rd(m.r[rESP], 4), 21)
				if m.r[rECX] != pipStatic || string(name) != "Tuning.LevelUpTuning\x00" || m.rd(m.r[rESP]+4, 4) != 0 {
					t.Errorf("%s: 0x008D4EC0(ecx %#x, %q, %d)", c.what, m.r[rECX], name, m.rd(m.r[rESP]+4, 4))
				}
				ctors++
				clobber(m, false)
				m.wr(pipStatic, pipHandle) // the handle made for the name
				m.r[rEAX] = pipStatic
				m.r[rESP] += 8
			}
			m.r = [8]uint32{junk, junk + 1, junk + 2, junk + 3, pipESP0, junk + 5, junk + 6, junk + 7}
			before := m.r
			got := m.call(t, rankPipsTune)
			results = append(results, got)
			if got != c.want {
				t.Errorf("%s: %#x, want %#x", c.what, got, c.want)
			}
			for _, r := range []int{rEBX, rESP, rEBP, rESI, rEDI} {
				if m.r[r] != before[r] {
					t.Errorf("%s: register %d %#x, was %#x", c.what, r, m.r[r], before[r])
				}
			}
			if m.rd(pipFS, 4) != pipSEH {
				t.Errorf("%s: fs:[0] %#x", c.what, m.rd(pipFS, 4))
			}
			if (ctors == 1) != c.ctor || ctors > 1 || m.rd(pipGuard, 4)&1 != 1 {
				t.Errorf("%s: %d constructor calls, guard %#x", c.what, ctors, m.rd(pipGuard, 4))
			}
		}
		if results[0] != results[1] {
			t.Errorf("%s: the result depends on the registers (%#x, %#x)", c.what, results[0], results[1])
		}
	}
}

// FUN_00407EB0 run from its entry on its real bytes (R2), the slot its third argument as FUN_00408130's loop pushes it
// (edi = 3..6 at 0x004081EC), the local player the first: the function's own instructions, FUN_00911B50 (the rank),
// FUN_0048F920 (the panel maps' lookups, the key present), LabsPlayer_GetMaxAbilityRank 0x009136A0 with 0x00910FC0
// and 0x009106D0 (its TLS, level and static path) run on the exe's bytes; the other callees, which need the game's
// objects (the ability lookup, the UI movie's helpers), are stubs that pop their arguments (the ret n of their bytes)
// and clobber eax, ecx, edx and the flags; the x87 instructions only store zeros, fcomi answers both ways. Checked:
// esi is the slot at the site and so is the key [esp+0x44]; [esp+0x40] is FUN_00911B50's rank; the guard of
// 0x009106D0's static is set before the site (the first call makes the static inside 0x009136A0, before the cave's
// call); the pip helper gets the shipped helper and the rank (untouched) or rank - offset (patched) with ebx, esi, edi,
// ebp as on the untouched exe; the function returns with its ret 0xC, the stack balanced and ebx, esi, edi, ebp as
// they came.
func TestRankPipsFromEntry(t *testing.T) {
	orig := gameExe(t)
	patched, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	imgs := map[string]*peImage{}
	for name, b := range map[string][]byte{"patched": patched, "untouched": orig} {
		if imgs[name], err = parsePE(b); err != nil {
			t.Fatal(err)
		}
	}
	const (
		this, player, noun, ext, classRef, class, rec = 0x40000000, 0x10000000, 0x10001000, 0x10002000, 0x10003000, 0x10004000, 0x10006000
		nodeA, nodeB, valA, helper                    = 0x40010000, 0x40011000, 0x40020000, 0x40030000
	)
	type pipCall struct {
		ecx, rank uint32
		r         [8]uint32
	}
	run := func(exe string, slot, rank uint32, tu tuning, above bool) (pipCall, bool) {
		m := &x86{mem: map[uint32]byte{}, img: imgs[exe], stubs: map[uint32]func(*x86){}, hooks: map[uint32]func(*x86){},
			fcomiAbove: above}
		pipTuning{nullHandle: true}.image(m) // no level: the static
		m.wr(pipGuard, 0)                    // nothing made the static yet
		for at, v := range map[uint32]uint32{player + 0xB0: 10, player + 4: noun, noun + 0x68: ext, ext + 0x1D8: classRef,
			classRef + 0x68: class, pipHandle + 0x68: rec, player + 0x2A8 + 4*slot: rank,
			this + 0x1E30 + 0xC: nodeA, nodeA + 0x10: slot, nodeA + 0x14: valA,
			this + 0x1E4C + 0xC: nodeB, nodeB + 0x10: slot, nodeB + 0x14: helper} {
			m.wr(at, v)
		}
		m.zero(class+0x14C, 1) // no startWithAbility4
		m.zero(nodeA, 8)       // the maps' one node: no children
		for o := uint32(0x41000000); o <= 0x41004000; o += 0x1000 {
			m.zero(o, 0x100) // the objects the stubs answer: fields the function reads, all zero
		}
		m.zero(nodeB, 8)
		for i, v := range []uint32{0, 21, tu.maxRank, tu.maxUlt, tu.freq, tu.ufreq} {
			m.wr(rec+4*uint32(i), v)
		}
		ctorBeforeSite, atSite := false, false
		m.stubs[pipCtor] = func(m *x86) {
			ctorBeforeSite = !atSite
			clobber(m, false)
			m.wr(pipStatic, pipHandle)
			m.r[rEAX] = pipStatic
			m.r[rESP] += 8
		}
		var got pipCall
		stub := func(ret, eax uint32) func(*x86) {
			return func(m *x86) {
				clobber(m, false)
				m.r[rEAX] = eax
				m.r[rESP] += ret
			}
		}
		for at, s := range map[uint32]func(*x86){
			0x00911B80: stub(0, 0x41000000), 0x0090E430: stub(0, 0x41001000), 0x00671F10: stub(0, 0x41002000),
			0x00404DA0: stub(4, 0x41003000), 0x00658A10: stub(0, 0x41004000), 0x00658BC0: stub(0, 2),
			0x00424480: stub(0xC, 0), 0x00901C40: stub(0x14, 0), 0x004241E0: stub(0x24, 0), 0x00423FE0: stub(4, 0),
			0x006A9B30: stub(0, 0), 0x00664D50: stub(0, 0), 0x00665940: stub(0, 0), 0x004236F0: stub(4, 0),
		} {
			m.stubs[at] = s
		}
		m.stubs[0x00402E60] = func(m *x86) {
			got = pipCall{ecx: m.r[rECX], rank: m.rd(m.r[rESP], 4), r: m.r}
			clobber(m, false)
			m.r[rESP] += 4
		}
		m.hooks[0x004080AD] = func(m *x86) {
			atSite = true
			if m.r[rESI] != slot || m.rd(m.r[rESP]+0x44, 4) != slot || m.rd(m.r[rESP]+0x40, 4) != rank ||
				m.rd(m.r[rEAX], 4) != helper || m.rd(pipGuard, 4)&1 != 1 {
				t.Errorf("%s slot %d: at the site esi %#x, [esp+0x44] %#x, [esp+0x40] %d, [eax] %#x, guard %#x", exe, slot,
					m.r[rESI], m.rd(m.r[rESP]+0x44, 4), m.rd(m.r[rESP]+0x40, 4), m.rd(m.r[rEAX], 4), m.rd(pipGuard, 4))
			}
		}
		m.r = [8]uint32{0xEEEEEEEE, this, 0xDDDDDDDD, 0xB0B0B0B0, pipESP0, 0xB9B9B9B9, 0x5E5E5E5E, 0xD1D1D1D1}
		in := m.r
		m.call(t, 0x00407EB0, player, 0x50000000, slot)
		for _, r := range []int{rEBX, rEBP, rESI, rEDI} {
			if m.r[r] != in[r] {
				t.Errorf("%s slot %d: register %d %#x at the return, was %#x", exe, slot, r, m.r[r], in[r])
			}
		}
		if !atSite || !ctorBeforeSite {
			t.Errorf("%s slot %d: site reached %v, the static made before it %v", exe, slot, atSite, ctorBeforeSite)
		}
		return got, atSite
	}
	floor := func(r, off uint32) uint32 {
		if r < off {
			return 0
		}
		return r - off
	}
	for _, c := range []struct {
		what   string
		tu     tuning
		offQWE uint32
		offR   uint32
	}{
		{"classic", tuning{5, 3, 2, 5}, 0, 0},
		{"the mod", tuning{6, 4, 0x00020002, 0x00010005}, 1, 1},
		{"(8, 8)", tuning{8, 8, 2, 5}, 3, 5},
	} {
		for slot := uint32(3); slot <= 6; slot++ {
			off := c.offQWE
			if slot == 6 {
				off = c.offR
			}
			for _, rank := range []uint32{0, 1, 4, 6, 8} {
				for _, above := range []bool{true, false} {
					ship, _ := run("untouched", slot, rank, c.tu, above)
					got, _ := run("patched", slot, rank, c.tu, above)
					if ship.ecx != helper || ship.rank != rank {
						t.Errorf("%s slot %d rank %d: untouched helper %#x rank %d", c.what, slot, rank, ship.ecx, ship.rank)
					}
					want := ship
					want.rank = floor(rank, off)
					if got != want {
						t.Errorf("%s slot %d rank %d: %+v, want %+v", c.what, slot, rank, got, want)
					}
				}
			}
		}
	}
}

// R4: nothing in the untouched exe branches into the bytes the site replaces after its first (0x004080AE-0x004080B3):
// at every byte offset of every executable section no rel8 jump (jcc, jmp, jecxz, loop) and no rel32 call, jmp or jcc
// decodes to a target there (a superset of every instruction that really is there, FUN_00407EB0's included), and no
// four bytes anywhere in the file's sections hold such an address (jump tables, pushed or stored addresses). The
// branch targets inside FUN_00407EB0 are listed by the pips test's capstone sweep (re/scripts).
func TestRankPipsNoBranchIntoSite(t *testing.T) {
	img, err := parsePE(gameExe(t))
	if err != nil {
		t.Fatal(err)
	}
	found, scanned := branchesInto(img, rankPipsSite+1, rankPipsBack-1)
	if scanned < 0x00C00000 {
		t.Fatalf("only %#x executable bytes scanned", scanned)
	}
	if len(found) != 0 {
		t.Fatalf("the site must move: %s", strings.Join(found, "; "))
	}
	// the positive control: widened to 0x004080B9, the same scan finds FUN_00407EB0's je 0x004080B9 at 0x0040807A
	wide, _ := branchesInto(img, rankPipsSite+1, rankPipsBack+5)
	if !strings.Contains(strings.Join(wide, "; "), ".text 0x40807a: a branch (74 3d) to 0x4080b9") {
		t.Fatalf("the scan doesn't see je 0x004080B9 at 0x0040807A: %s", strings.Join(wide, "; "))
	}
	t.Logf("%#x executable bytes and every section scanned: 0 targets inside %#x-%#x (widened to %#x: %d candidates, "+
		"the je at 0x0040807a among them)", scanned, rankPipsSite+1, rankPipsBack-1, rankPipsBack+5, len(wide))
}

// branchesInto is the scan: every rel8/rel32 branch encoding at every byte offset of the executable sections and every
// four bytes of every section, whose target or value lies in lo..hi; and the number of executable bytes scanned.
func branchesInto(img *peImage, lo, hi uint32) ([]string, int) {
	var found []string
	scanned := 0
	for _, s := range img.sections {
		raw := img.data[s.rawPtr : s.rawPtr+s.rawSize]
		va0 := ImageBase + s.va
		for i := 0; i+4 <= len(raw); i++ {
			if v := binary.LittleEndian.Uint32(raw[i:]); v >= lo && v <= hi {
				found = append(found, fmt.Sprintf("%s %#x: the address %#x", s.name, va0+uint32(i), v))
			}
		}
		if s.characteristics&0x20000000 == 0 { // IMAGE_SCN_MEM_EXECUTE
			continue
		}
		scanned += len(raw)
		for i := 0; i+2 <= len(raw); i++ {
			va, b := va0+uint32(i), raw[i]
			var to []uint32
			if b == 0xEB || b >= 0x70 && b <= 0x7F || b >= 0xE0 && b <= 0xE3 {
				to = append(to, va+2+uint32(int32(int8(raw[i+1]))))
			}
			if (b == 0xE8 || b == 0xE9) && i+5 <= len(raw) {
				to = append(to, va+5+binary.LittleEndian.Uint32(raw[i+1:]))
			}
			if b == 0x0F && raw[i+1] >= 0x80 && raw[i+1] <= 0x8F && i+6 <= len(raw) {
				to = append(to, va+6+binary.LittleEndian.Uint32(raw[i+2:]))
			}
			for _, x := range to {
				if x >= lo && x <= hi {
					found = append(found, fmt.Sprintf("%s %#x: a branch (% x) to %#x", s.name, va, raw[i:i+2], x))
				}
			}
		}
	}
	return found, scanned
}
