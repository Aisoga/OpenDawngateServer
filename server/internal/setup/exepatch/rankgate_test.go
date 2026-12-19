package exepatch

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"dawngate/server/internal/setup/setuptest"
)

// The bytes the spike wrote and a live test proved (two rounds in a test lane, classic's caps unchanged on the patched
// exe): each site's 8 bytes and each piece. The release's pieces must be exactly these.
var (
	spikeQSite = mustHex("e92c183701909090")
	spikeQCave = mustHex("0fb741128d4403010fb7491031d2f7f1e9c2e7c8fe")
	spikeRSite = mustHex("e958183701909090")
	spikeRCave = mustHex("0fb7411685c0750d33d28d43fff77114e996e7c8fe" + "8d4403ff0fb7491433d2f7f103c73bf072028bf0e9fbe7c8fe")
)

// spikeApply writes the spike's bytes into an exe patched without rankgate, as the spike's tool does (its caves at
// .dgx + 0xFC0 and + 0xF80, its sites in .text).
func spikeApply(t *testing.T, data []byte) []byte {
	t.Helper()
	out := bytes.Clone(data)
	img, err := parsePE(out)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []struct {
		va uint32
		b  []byte
	}{{0x0091378F, spikeQSite}, {dgxVA + 0xFC0, spikeQCave}, {0x00913723, spikeRSite}, {dgxVA + 0xF80, spikeRCave}} {
		dst, err := img.bytesAt(w.va, len(w.b))
		if err != nil {
			t.Fatal(err)
		}
		copy(dst, w.b)
	}
	return out
}

func TestRankGatePieces(t *testing.T) {
	ps := rankGatePatches()
	if len(ps) != 2 {
		t.Fatalf("%d pieces", len(ps))
	}
	for _, c := range []struct {
		p          pausePatch
		name       string
		va, room   uint32
		site       uint32
		orig, new  []byte
		code       []byte
		codeLength int
	}{
		{ps[0], "rankgate_qwe", 0x01C84FC0, 0x20, 0x0091378F, mustHex("33d28d4301f77110"), spikeQSite, spikeQCave, 21},
		{ps[1], "rankgate_r", 0x01C84F80, 0x40, 0x00913723, mustHex("33d28d43fff77114"), spikeRSite, spikeRCave, 46},
	} {
		va, room, err := dgxPieceAt(c.name)
		if c.p.name != c.name || va != c.va || room != c.room || err != nil {
			t.Errorf("%s: piece %s at %#x room %#x (%v)", c.name, c.p.name, va, room, err)
		}
		if len(c.p.code) != c.codeLength || !bytes.Equal(c.p.code, c.code) {
			t.Errorf("%s: piece % x, want % x", c.name, c.p.code, c.code)
		}
		s := c.p.sites
		if len(s) != 1 || s[0].va != c.site || !bytes.Equal(s[0].orig, c.orig) || !bytes.Equal(s[0].new, c.new) {
			t.Errorf("%s: site %+v", c.name, s)
		}
		if target := c.site + 5 + binary.LittleEndian.Uint32(s[0].new[1:]); target != c.va {
			t.Errorf("%s: site jumps to %#x", c.name, target)
		}
	}
}

// The caves' room: in both builds of the layout (DGX_LAYOUT pins the same table, TestDgxLayout) no other piece reaches
// 0xF50-0xFFF than the two rankgate pieces and, since MOD7, rankpips' two parts (rankgate_qwe's room shrunk from 0x40
// to 0x20, which still holds its 21 bytes, for rankpips_tail; rankgate's bytes and addresses unchanged), and no other
// patch writes a byte there.
func TestRankGateRoom(t *testing.T) {
	ours := map[string]bool{"rankpips": true, "rankgate_r": true, "rankgate_qwe": true, "rankpips_tail": true}
	for _, p := range dgxLayout {
		inside := p.offset < 0x1000 && 0xF50 < p.offset+p.room
		if inside != ours[p.name] {
			t.Errorf("piece %v and 0xF50-0xFFF", p)
		}
	}
	n := len(dgxLayout)
	if got := dgxLayout[n-4:]; got[0] != (dgxPiece{"rankpips", 0xF50, 0x30}) || got[1] != (dgxPiece{"rankgate_r", 0xF80, 0x40}) ||
		got[2] != (dgxPiece{"rankgate_qwe", 0xFC0, 0x20}) || got[3] != (dgxPiece{"rankpips_tail", 0xFE0, 0x20}) ||
		got[3].offset+got[3].room != dgxSize {
		t.Errorf("the last pieces %v", got)
	}
	without, _, err := Patch(SyntheticExe(), modB, Options{NoRankGate: true, NoRankPips: true})
	if err != nil {
		t.Fatal(err)
	}
	if d := without[0x110A800+0xF50 : 0x110A800+0x1000]; !bytes.Equal(d, make([]byte, len(d))) {
		t.Error("another patch wrote into .dgx after 0xF50")
	}
}

// The three: Patch's bytes equal the spike's (its bytes written into the same exe patched without rankgate) and
// patch_client.py's (run when a Python with pefile is at hand: DG_PYTHON, else the main checkout's .venv), on the
// synthetic exe and, when it is here, the game's.
func TestRankGateThreeWay(t *testing.T) {
	exes := map[string][]byte{"synthetic": SyntheticExe()}
	if p := setuptest.Find(os.Getenv("DG_PATCH_EXE"), "client/ia_Dawngate/Dawngate/game/Dawngate.exe"); p != "" {
		if b, err := os.ReadFile(p); err == nil && sha256Hex(b) == Build854SHA256 {
			exes["game"] = b
		}
	}
	py := os.Getenv("DG_PYTHON")
	if py == "" {
		py = setuptest.Find(".venv/Scripts/python.exe", ".venv/bin/python")
	}
	scripts := filepath.Join(setuptest.Repo(), "re", "scripts")
	if _, err := os.Stat(filepath.Join(scripts, "patch_client.py")); err != nil {
		py = ""
	}
	for name, orig := range exes {
		on, _, err := Patch(orig, modB, Options{})
		if err != nil {
			t.Fatal(err)
		}
		off, _, err := Patch(orig, modB, Options{NoRankGate: true})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(spikeApply(t, off), on) {
			t.Errorf("%s: Patch's bytes are not the spike's", name)
		}
		if name == "synthetic" && sha256Hex(on) != synthDgxSHA256 {
			t.Errorf("synthetic: %s", sha256Hex(on))
		}
		if py == "" {
			t.Logf("%s: no Python with patch_client.py: compared with the spike's bytes only", name)
			continue
		}
		dir := t.TempDir()
		in := filepath.Join(dir, "in.exe")
		if err := os.WriteFile(in, orig, 0o644); err != nil {
			t.Fatal(err)
		}
		code := "import sys; sys.path.insert(0, sys.argv[1]); import patch_client as pc\n" +
			"o = open(sys.argv[2], 'rb').read()\n" +
			"for n, kw in (('on', {}), ('off', {'rankgate': False})):\n" +
			"    open(sys.argv[3] + '/' + n, 'wb').write(pc.patch_bytes(o, bytes(range(128)), **kw)[0])\n"
		if out, err := exec.Command(py, "-I", "-c", code, scripts, in, dir).CombinedOutput(); err != nil {
			t.Fatalf("%s: patch_client.py: %v %s", name, err, out)
		}
		for n, want := range map[string][]byte{"on": on, "off": off} {
			if got, err := os.ReadFile(filepath.Join(dir, n)); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: patch_client.py's %s bytes differ from Patch's (%v)", name, n, err)
			}
		}
	}
}

// x86 is enough of a 32-bit x86 for LabsPlayer_GetMaxAbilityRank, its callee 0x00910FC0 and the two pieces: the
// instructions they use, read from a patched (or untouched) exe image; calls into stubs answers by address. Since
// MOD7PIPS also for FUN_00407EB0, 0x009106D0 and their callees: the fs segment (fs is its base), pushad/popad,
// pushfd/popfd (EFLAGS' CF, ZF, SF and OF; bit 1 set, the others 0), 8-bit operands, and the x87 instructions as far as
// they touch the general state: a store writes zeros of its size, fcomi/fcomip answer fcomiAbove, the rest has no effect
// (no FPU value reaches a general register in the code run). A read of an address that nothing wrote and that no section
// of the image maps fails the test (memFault; allowFault turns it into a result), as the CPU would fault: a fixture
// writes every field it means as null (zero).
type x86 struct {
	r              [8]uint32 // eax ecx edx ebx esp ebp esi edi
	cf, zf, sf, of bool
	mem            map[uint32]byte
	img            *peImage
	stubs          map[uint32]func(*x86)
	stopAt         uint32                // call returns when eip reaches it (MOD7: a piece's way back), 0 = never
	fs             uint32                // the fs segment's base (MOD7PIPS)
	seg            uint32                // the current instruction's segment base (fs with the 0x64 prefix)
	hooks          map[uint32]func(*x86) // run when eip reaches the address, before its instruction
	fcomiAbove     bool                  // what fcomi/fcomip answer: ST(0) above ST(i), else below
	at             uint32                // the instruction being run (memFault's eip)
	allowFault     bool                  // a read fault ends call() with fault set instead of failing the test
	fault          *memFault             // the read fault that ended call(), if allowFault
}

// eflags packs the flags the emulator keeps as pushfd stores them; setEflags is popfd.
func (m *x86) eflags() uint32 {
	v := uint32(2)
	for _, f := range []struct {
		on  bool
		bit uint32
	}{{m.cf, 0}, {m.zf, 6}, {m.sf, 7}, {m.of, 11}} {
		if f.on {
			v |= 1 << f.bit
		}
	}
	return v
}

func (m *x86) setEflags(v uint32) {
	m.cf, m.zf, m.sf, m.of = v&1 != 0, v&(1<<6) != 0, v&(1<<7) != 0, v&(1<<11) != 0
}

// reg8 and setReg8 are the 8-bit registers al cl dl bl ah ch dh bh.
func (m *x86) reg8(i int) uint32 { return m.r[i&3] >> (8 * uint(i>>2)) & 0xFF }

func (m *x86) setReg8(i int, v uint32) {
	sh := 8 * uint(i>>2)
	m.r[i&3] = m.r[i&3]&^(0xFF<<sh) | (v&0xFF)<<sh
}

func (m *x86) get8(o operand) uint32 {
	if o.isReg {
		return m.reg8(o.reg)
	}
	return uint32(m.byteAt(o.addr))
}

func (m *x86) put8(o operand, v uint32) {
	if o.isReg {
		m.setReg8(o.reg, v)
	} else {
		m.mem[o.addr] = byte(v)
	}
}

// add returns a + b with the flags of add.
func (m *x86) add(a, b uint32) uint32 {
	r := a + b
	m.cf, m.zf, m.sf = r < a, r == 0, int32(r) < 0
	m.of = (int32(a) < 0) == (int32(b) < 0) && (int32(r) < 0) != (int32(a) < 0)
	return r
}

const (
	rEAX = iota
	rECX
	rEDX
	rEBX
	rESP
	rEBP
	rESI
	rEDI
)

// memFault is a read of an address the test never wrote that lies in no section of the image (MOD7PIPS: the null
// page, the junk values stubs leave in registers): the real CPU would fault there, so the emulator stops.
type memFault struct{ eip, addr uint32 }

// byteAt is a byte of memory: what the test or the emulated code wrote, else the image's (its file bytes, zero past a
// section's raw data), else a memFault.
func (m *x86) byteAt(a uint32) byte {
	if b, ok := m.mem[a]; ok {
		return b
	}
	if a >= ImageBase {
		rva := a - ImageBase
		for _, s := range m.img.sections {
			if rva >= s.va && rva-s.va < max(s.vsize, s.rawSize) {
				if off := rva - s.va; off < s.rawSize {
					return m.img.data[s.rawPtr+off]
				}
				return 0
			}
		}
	}
	panic(memFault{m.at, a})
}

// zero marks n bytes at a as written with zeros (a fixture's "this field is null").
func (m *x86) zero(a uint32, n int) {
	for i := 0; i < n; i++ {
		m.mem[a+uint32(i)] = 0
	}
}

func (m *x86) rd(a uint32, n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		v |= uint32(m.byteAt(a+uint32(i))) << (8 * i)
	}
	return v
}

func (m *x86) wr(a, v uint32) {
	for i := 0; i < 4; i++ {
		m.mem[a+uint32(i)] = byte(v >> (8 * i))
	}
}

func (m *x86) push(v uint32) { m.r[rESP] -= 4; m.wr(m.r[rESP], v) }

func (m *x86) pop() uint32 { v := m.rd(m.r[rESP], 4); m.r[rESP] += 4; return v }

// operand is a decoded ModRM operand: a register or a memory address.
type operand struct {
	isReg bool
	reg   int
	addr  uint32
}

// modrm decodes the ModRM bytes at b: the reg field, the r/m operand and the length.
func (m *x86) modrm(b []byte) (int, operand, int) {
	mod, reg, rm := b[0]>>6, int(b[0]>>3&7), int(b[0]&7)
	if mod == 3 {
		return reg, operand{isReg: true, reg: rm}, 1
	}
	n := 1
	var a uint32
	switch {
	case rm == 4: // SIB
		sib := b[1]
		n = 2
		scale, idx, base := sib>>6, int(sib>>3&7), int(sib&7)
		if idx != 4 {
			a += m.r[idx] << scale
		}
		if base == 5 && mod == 0 {
			a += binary.LittleEndian.Uint32(b[n:])
			n += 4
		} else {
			a += m.r[base]
		}
	case rm == 5 && mod == 0:
		return reg, operand{addr: m.seg + binary.LittleEndian.Uint32(b[1:])}, 5
	default:
		a = m.r[rm]
	}
	switch mod {
	case 1:
		a += uint32(int32(int8(b[n])))
		n++
	case 2:
		a += binary.LittleEndian.Uint32(b[n:])
		n += 4
	}
	return reg, operand{addr: m.seg + a}, n
}

func (m *x86) get(o operand, size int) uint32 {
	if o.isReg {
		return m.r[o.reg]
	}
	return m.rd(o.addr, size)
}

func (m *x86) put(o operand, v uint32) {
	if o.isReg {
		m.r[o.reg] = v
	} else {
		m.wr(o.addr, v)
	}
}

func (m *x86) sub(a, b uint32) uint32 {
	r := a - b
	m.cf, m.zf, m.sf = a < b, a == b, int32(r) < 0
	m.of = (int32(a) < 0) != (int32(b) < 0) && (int32(r) < 0) != (int32(a) < 0)
	return r
}

// logic sets the flags of test, and, xor: cf and of clear, zf and sf from the result.
func (m *x86) logic(v uint32) { m.cf, m.of, m.zf, m.sf = false, false, v == 0, int32(v) < 0 }

// call runs the function at eip with cdecl arguments until it returns; it returns eax.
func (m *x86) call(t *testing.T, eip uint32, args ...uint32) (ret uint32) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			f, ok := r.(memFault)
			if !ok {
				panic(r)
			}
			if !m.allowFault {
				t.Fatalf("%#x: read of %#x, an address nothing wrote and no section maps", f.eip, f.addr)
			}
			m.fault, ret = &f, m.r[rEAX]
		}
	}()
	const sentinel = 0xDEADBEEF
	for i := len(args) - 1; i >= 0; i-- {
		m.push(args[i])
	}
	sp := m.r[rESP]
	m.push(sentinel)
	for n := 0; n < 5000; n++ {
		if m.stopAt != 0 && eip == m.stopAt {
			return m.r[rEAX]
		}
		if h := m.hooks[eip]; h != nil {
			h(m)
		}
		b, err := m.img.bytesAt(eip, 16)
		for k := 15; err != nil && k >= 8; k-- { // the end of a section (.dgx's last piece): fewer bytes, zero-padded
			if b, err = m.img.bytesAt(eip, k); err == nil {
				b = append(b, make([]byte, 16-k)...)
			}
		}
		if err != nil {
			t.Fatalf("fetch %#x: %v", eip, err)
		}
		at := eip
		m.at = at
		m.seg = 0
		if b[0] == 0x64 { // fs:
			m.seg, b = m.fs, b[1:]
			eip++
		}
		cond := func(c byte) bool {
			switch c & 0xF {
			case 2:
				return m.cf
			case 3:
				return !m.cf
			case 4:
				return m.zf
			case 5:
				return !m.zf
			case 6:
				return m.cf || m.zf
			case 7:
				return !m.cf && !m.zf
			case 0xC:
				return m.sf != m.of
			case 0xD:
				return m.sf == m.of
			case 0xE:
				return m.zf || m.sf != m.of
			case 0xF:
				return !m.zf && m.sf == m.of
			}
			t.Fatalf("%#x: condition %#x", at, c)
			return false
		}
		switch op := b[0]; {
		case op >= 0x50 && op <= 0x57:
			m.push(m.r[op-0x50])
			eip++
		case op >= 0x58 && op <= 0x5F:
			m.r[op-0x58] = m.pop()
			eip++
		case op >= 0xB8 && op <= 0xBF:
			m.r[op-0xB8] = binary.LittleEndian.Uint32(b[1:])
			eip += 5
		case op == 0x90:
			eip++
		case op == 0xC3 || op == 0xC2:
			var n uint32
			if op == 0xC2 {
				n = uint32(binary.LittleEndian.Uint16(b[1:]))
			}
			if eip = m.pop(); eip == sentinel {
				if m.r[rESP] != sp || (n != 0 && n != uint32(4*len(args))) {
					t.Fatalf("stack %#x, want %#x (ret %d)", m.r[rESP], sp, n)
				}
				m.r[rESP] += uint32(4 * len(args))
				return m.r[rEAX]
			}
			m.r[rESP] += n
		case op == 0x60: // pushad
			sp := m.r[rESP]
			for _, r := range []int{rEAX, rECX, rEDX, rEBX} {
				m.push(m.r[r])
			}
			m.push(sp)
			for _, r := range []int{rEBP, rESI, rEDI} {
				m.push(m.r[r])
			}
			eip++
		case op == 0x61: // popad
			for _, r := range []int{rEDI, rESI, rEBP} {
				m.r[r] = m.pop()
			}
			m.pop()
			for _, r := range []int{rEBX, rEDX, rECX, rEAX} {
				m.r[r] = m.pop()
			}
			eip++
		case op == 0x9C:
			m.push(m.eflags())
			eip++
		case op == 0x9D:
			m.setEflags(m.pop())
			eip++
		case op == 0x6A:
			m.push(uint32(int32(int8(b[1]))))
			eip += 2
		case op == 0x68:
			m.push(binary.LittleEndian.Uint32(b[1:]))
			eip += 5
		case op == 0xA1: // mov eax, moffs32
			m.r[rEAX] = m.rd(m.seg+binary.LittleEndian.Uint32(b[1:]), 4)
			eip += 5
		case op == 0xC6 || op == 0xC7: // mov r/m, imm
			ext, o, n := m.modrm(b[1:])
			if ext != 0 {
				t.Fatalf("%#x: % x", at, b[:2+n])
			}
			if op == 0xC6 {
				m.put8(o, uint32(b[1+n]))
				eip += 2 + uint32(n)
			} else {
				m.put(o, binary.LittleEndian.Uint32(b[1+n:]))
				eip += 5 + uint32(n)
			}
		case op == 0x0F && b[1] == 0xB6: // movzx r32, r/m8
			reg, o, n := m.modrm(b[2:])
			m.r[reg] = m.get8(o)
			eip += 2 + uint32(n)
		case op == 0x84: // test r/m8, r8
			reg, o, n := m.modrm(b[1:])
			v := m.get8(o) & m.reg8(reg)
			m.logic(v)
			m.sf = v&0x80 != 0
			eip += 1 + uint32(n)
		case op == 0x09 || op == 0x39: // or r/m32, r32; cmp r/m32, r32
			reg, o, n := m.modrm(b[1:])
			if op == 0x09 {
				v := m.get(o, 4) | m.r[reg]
				m.put(o, v)
				m.logic(v)
			} else {
				m.sub(m.get(o, 4), m.r[reg])
			}
			eip += 1 + uint32(n)
		case op == 0x81: // add / sub / cmp r/m32, imm32
			ext, o, n := m.modrm(b[1:])
			imm := binary.LittleEndian.Uint32(b[1+n:])
			switch ext {
			case 0:
				m.put(o, m.add(m.get(o, 4), imm))
			case 5:
				m.put(o, m.sub(m.get(o, 4), imm))
			case 7:
				m.sub(m.get(o, 4), imm)
			default:
				t.Fatalf("%#x: % x", at, b[:6+n])
			}
			eip += 5 + uint32(n)
		case op >= 0xD8 && op <= 0xDF: // x87: only its effect on memory and EFLAGS
			ext, o, n := m.modrm(b[1:])
			eip += 1 + uint32(n)
			if o.isReg {
				if (op == 0xDB || op == 0xDF) && (ext == 5 || ext == 6) { // fucomi(p), fcomi(p)
					m.cf, m.zf, m.sf, m.of = !m.fcomiAbove, false, false, false
				} else if op == 0xDF && ext == 4 { // fnstsw ax
					t.Fatalf("%#x: fnstsw ax", at)
				}
				break
			}
			size := map[byte]map[int]int{0xD9: {2: 4, 3: 4, 6: 28, 7: 2}, 0xDB: {1: 4, 2: 4, 3: 4, 7: 10},
				0xDD: {1: 8, 2: 8, 3: 8, 6: 108, 7: 2}, 0xDF: {1: 2, 2: 2, 3: 2, 6: 10, 7: 8}}[op][ext]
			for i := 0; i < size; i++ {
				m.mem[o.addr+uint32(i)] = 0
			}
		case op == 0xE8:
			to := eip + 5 + binary.LittleEndian.Uint32(b[1:])
			if stub := m.stubs[to]; stub != nil {
				stub(m)
				eip += 5
			} else {
				m.push(eip + 5)
				eip = to
			}
		case op == 0xE9:
			eip += 5 + binary.LittleEndian.Uint32(b[1:])
		case op == 0xEB:
			eip += 2 + uint32(int32(int8(b[1])))
		case op >= 0x70 && op <= 0x7F:
			eip += 2
			if cond(op) {
				eip += uint32(int32(int8(b[1])))
			}
		case op == 0x0F && b[1] >= 0x80 && b[1] <= 0x8F:
			eip += 6
			if cond(b[1]) {
				eip += binary.LittleEndian.Uint32(b[2:])
			}
		case op == 0x0F && b[1] == 0xB7: // movzx r32, r/m16
			reg, o, n := m.modrm(b[2:])
			m.r[reg] = m.get(o, 2) & 0xFFFF
			eip += 2 + uint32(n)
		case op == 0x8B || op == 0x89 || op == 0x8D || op == 0x03 || op == 0x33 || op == 0x31 || op == 0x3B || op == 0x85 || op == 0x2B:
			reg, o, n := m.modrm(b[1:])
			eip += 1 + uint32(n)
			switch op {
			case 0x8B:
				m.r[reg] = m.get(o, 4)
			case 0x89:
				m.put(o, m.r[reg])
			case 0x8D:
				m.r[reg] = o.addr
			case 0x03:
				a, v := m.r[reg], m.get(o, 4)
				m.r[reg] = a + v
				m.cf, m.zf = a+v < a, a+v == 0
			case 0x33, 0x31:
				v := m.r[reg] ^ m.get(o, 4)
				if op == 0x33 {
					m.r[reg] = v
				} else {
					m.put(o, v)
				}
				m.logic(v)
			case 0x3B:
				m.sub(m.r[reg], m.get(o, 4))
			case 0x2B:
				m.r[reg] = m.sub(m.r[reg], m.get(o, 4))
			case 0x85:
				m.logic(m.r[reg] & m.get(o, 4))
			}
		case op == 0x83 || op == 0x80:
			ext, o, n := m.modrm(b[1:])
			size := 4
			if op == 0x80 {
				size = 1
			}
			imm := uint32(int32(int8(b[1+n])))
			if op == 0x80 {
				imm &= 0xFF
			}
			eip += 2 + uint32(n)
			switch {
			case ext == 7:
				m.sub(m.get(o, size), imm)
			case ext == 5 && op == 0x83:
				m.put(o, m.sub(m.get(o, 4), imm))
			case ext == 0 && op == 0x83:
				m.put(o, m.add(m.get(o, 4), imm))
			default:
				t.Fatalf("%#x: % x", at, b[:3+n])
			}
		case op == 0xF7:
			ext, o, n := m.modrm(b[1:])
			if ext != 6 {
				t.Fatalf("%#x: % x", at, b[:1+n])
			}
			d := uint64(m.get(o, 4))
			num := uint64(m.r[rEDX])<<32 | uint64(m.r[rEAX])
			if d == 0 || num/d > 0xFFFFFFFF {
				t.Fatalf("%#x: divide error", at)
			}
			m.r[rEAX], m.r[rEDX] = uint32(num/d), uint32(num%d)
			eip += 1 + uint32(n)
		default:
			t.Fatalf("%#x: the emulator lacks % x", at, b[:4])
		}
	}
	t.Fatal("no return")
	return 0
}

// tuning is a LevelUpTuning's caps: maxAbilityRank, maxUltimateRank, abilityRankFrequency, ultimateRankFrequency.
type tuning struct{ maxRank, maxUlt, freq, ufreq uint32 }

// maxRank runs LabsPlayer_GetMaxAbilityRank (0x009136A0) of the exe for a player at level in slot (3-5 Q/W/E, 6 R),
// s = 1 for a PlayerClass with startWithAbility4, with LabsLevel_GetActiveLevelUpTuning (0x009106D0) answering a
// 21-level tuning t.
func maxRank(t *testing.T, img *peImage, level, slot, s uint32, tu tuning) uint32 {
	t.Helper()
	const player, noun, ext, classRef, class, level0, data = 0x10000000, 0x10001000, 0x10002000, 0x10003000, 0x10004000, 0x10005000, 0x10006000
	m := &x86{mem: map[uint32]byte{}, img: img, stubs: map[uint32]func(*x86){
		0x009106D0: func(m *x86) { m.r[rEAX] = level0 },
	}}
	m.r[rESP] = 0x20000000
	m.wr(player+0xB0, level)
	m.wr(player+4, noun)
	m.wr(noun+0x68, ext)
	m.wr(ext+0x1D8, classRef)
	m.wr(classRef+0x68, class)
	m.mem[class+0x14C] = byte(s)
	m.wr(level0+0x68, data)
	for i, v := range []uint32{0, 21, tu.maxRank, tu.maxUlt, tu.freq, tu.ufreq} {
		m.wr(data+4*uint32(i), v)
	}
	return m.call(t, 0x009136A0, player, slot)
}

// The caps at levels 1-20, run on the bytes: classic's tuning (5, 3, 2, 5) gives the same caps on the patched and the
// untouched exe, the ones the game has always had (Q/W/E; R with and without startWithAbility4); a mod's
// (6, 4, 0x00020002, 0x00010005) opens Q/W/E rank r at level 2r - 3 and R's ranks 1-4 at 5, 10, 15, 20; on the untouched
// exe the mod's words cap Q/W/E at 0 (why a mod's tuning must never reach it).
func TestRankGateVectors(t *testing.T) {
	orig := gameExe(t)
	patched, _, err := Patch(orig, modA, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !HasRankGate(patched) || HasRankGate(orig) {
		t.Fatal("HasRankGate")
	}
	imgs := map[string]*peImage{}
	for name, b := range map[string][]byte{"patched": patched, "untouched": orig} {
		if imgs[name], err = parsePE(b); err != nil {
			t.Fatal(err)
		}
	}
	classic := tuning{5, 3, 2, 5}
	mod := tuning{6, 4, 0x00020002, 0x00010005}
	rep := func(parts ...[2]uint32) []uint32 {
		var out []uint32
		for _, p := range parts {
			for i := uint32(0); i < p[1]; i++ {
				out = append(out, p[0])
			}
		}
		return out
	}
	qweClassic := rep([2]uint32{1, 2}, [2]uint32{2, 2}, [2]uint32{3, 2}, [2]uint32{4, 2}, [2]uint32{5, 12})
	rClassic := rep([2]uint32{0, 5}, [2]uint32{1, 5}, [2]uint32{2, 5}, [2]uint32{3, 5})
	rClassic4 := rep([2]uint32{1, 5}, [2]uint32{2, 5}, [2]uint32{3, 5}, [2]uint32{4, 5})
	qweMod := rep([2]uint32{2, 2}, [2]uint32{3, 2}, [2]uint32{4, 2}, [2]uint32{5, 2}, [2]uint32{6, 12})
	rMod := rep([2]uint32{0, 4}, [2]uint32{1, 5}, [2]uint32{2, 5}, [2]uint32{3, 5}, [2]uint32{4, 1})
	rMod4 := rep([2]uint32{1, 4}, [2]uint32{2, 5}, [2]uint32{3, 5}, [2]uint32{4, 5}, [2]uint32{5, 1})
	for _, c := range []struct {
		exe       string
		tu        tuning
		slots     []uint32
		s         uint32
		want      []uint32
		upToLevel uint32
		what      string
	}{
		{"patched", classic, []uint32{3, 4, 5}, 0, qweClassic, 20, "Q/W/E classic"},
		{"untouched", classic, []uint32{3, 4, 5}, 0, qweClassic, 20, "Q/W/E classic"},
		{"patched", classic, []uint32{3, 4, 5}, 1, qweClassic, 20, "Q/W/E classic, startWithAbility4"},
		{"patched", classic, []uint32{6}, 0, rClassic, 20, "R classic"},
		{"untouched", classic, []uint32{6}, 0, rClassic, 20, "R classic"},
		{"patched", classic, []uint32{6}, 1, rClassic4, 20, "R classic, startWithAbility4"},
		{"untouched", classic, []uint32{6}, 1, rClassic4, 20, "R classic, startWithAbility4"},
		{"patched", mod, []uint32{3, 4, 5}, 0, qweMod, 20, "Q/W/E mod"},
		{"patched", mod, []uint32{6}, 0, rMod, 20, "R mod"},
		{"patched", mod, []uint32{6}, 1, rMod4, 20, "R mod, startWithAbility4"},
		{"untouched", mod, []uint32{3, 4, 5}, 0, make([]uint32, 20), 20, "Q/W/E mod on the untouched exe"},
		{"untouched", mod, []uint32{6}, 0, make([]uint32, 18), 18, "R mod on the untouched exe (0 until level 19)"},
	} {
		for _, slot := range c.slots {
			var got []uint32
			for lv := uint32(1); lv <= c.upToLevel; lv++ {
				got = append(got, maxRank(t, imgs[c.exe], lv, slot, c.s, c.tu))
			}
			if !equalU32(got, c.want) {
				t.Errorf("%s, %s exe, slot %d: %v, want %v", c.what, c.exe, slot, got, c.want)
			}
		}
	}
	// the mod's gate: Q/W/E rank r opens at level 2r - 3
	for r := uint32(2); r <= 6; r++ {
		lv := uint32(1)
		for maxRank(t, imgs["patched"], lv, 3, 0, mod) < r {
			lv++
		}
		if lv != 2*r-3 {
			t.Errorf("rank %d opens at level %d", r, lv)
		}
	}
	// slots outside 3-6 stay 0
	if maxRank(t, imgs["patched"], 10, 2, 0, mod) != 0 || maxRank(t, imgs["patched"], 10, 7, 0, mod) != 0 {
		t.Error("slots 2 and 7")
	}
}

func equalU32(a, b []uint32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A copy patched by the release before (everything but rankgate) is patched again at the next setup run, the host's
// copy too (HostKeys); a second run writes nothing; the patch without rankgate (the list's way back) puts the sites'
// shipped bytes back and leaves the caves zero.
func TestRankGateUpgrade(t *testing.T) {
	orig := SyntheticExe()
	older, _, _ := Patch(orig, modA, Options{NoRankGate: true})
	want, _, _ := Patch(orig, modA, Options{})
	if HasRankGate(older) || !HasRankGate(want) || HasRankGate(orig) || HasRankGate([]byte("MZ")) {
		t.Error("HasRankGate")
	}
	exe := filepath.Join(t.TempDir(), "Dawngate.exe")
	if os.WriteFile(exe, older, 0o644) != nil || os.WriteFile(exe+OrigSuffix, orig, 0o644) != nil {
		t.Fatal("write")
	}
	fo := FileOptions{BaseSHA256: sha256Hex(orig)}
	for _, keys := range [][]string{nil, HostKeys} {
		if why, err := State(exe, modA, fo, keys); err != nil || why != "rankgate as-shipped (want on)" {
			t.Errorf("state of the older copy (keys %v): %q %v", keys, why, err)
		}
	}
	if res, err := PatchFile(exe, modA, fo); err != nil || !res.Changed || res.SavedOrig {
		t.Errorf("upgrade: %+v %v", res, err)
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, want) {
		t.Error("the upgraded exe is not Patch's output")
	}
	if res, err := PatchFile(exe, modA, fo); err != nil || res.Changed {
		t.Errorf("again: %+v %v", res, err)
	}
	back := FileOptions{Options: Options{NoRankGate: true}, BaseSHA256: fo.BaseSHA256}
	if res, err := PatchFile(exe, modA, back); err != nil || !res.Changed {
		t.Errorf("back: %+v %v", res, err)
	}
	b, _ := os.ReadFile(exe)
	if !bytes.Equal(b, older) {
		t.Error("without rankgate the exe is not the older patch")
	}
	img, err := parsePE(b)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range rankGatePatches() {
		va, room, _ := dgxPieceAt(p.name)
		if got, _ := img.bytesAt(p.sites[0].va, 8); !bytes.Equal(got, p.sites[0].orig) {
			t.Errorf("%s: site % x", p.name, got)
		}
		if got, _ := img.bytesAt(va, int(room)); !bytes.Equal(got, make([]byte, room)) {
			t.Errorf("%s: piece % x", p.name, got)
		}
	}
	// half a patch (one site) is neither
	half := bytes.Clone(want)
	if img, err = parsePE(half); err != nil {
		t.Fatal(err)
	}
	site, _ := img.bytesAt(rankGateRSite, 8)
	copy(site, rankGateROrig)
	if d, _ := Describe(half); d["rankgate"] != "unknown" || HasRankGate(half) {
		t.Errorf("half: %q", d["rankgate"])
	}
}
