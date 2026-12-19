package luac

// The instruction format for readers and writers outside the package (modc's chunk rewriter and its analysis):
// the opcodes of Lua 5.1 and the fields of an instruction (lopcodes.h).

// The opcodes, exported (the same numbers as the unexported op* constants).
const (
	OpMove      = opMOVE
	OpLoadK     = opLOADK
	OpLoadBool  = opLOADBOOL
	OpLoadNil   = opLOADNIL
	OpGetUpval  = opGETUPVAL
	OpGetGlobal = opGETGLOBAL
	OpGetTable  = opGETTABLE
	OpSetGlobal = opSETGLOBAL
	OpSetUpval  = opSETUPVAL
	OpSetTable  = opSETTABLE
	OpNewTable  = opNEWTABLE
	OpSelf      = opSELF
	OpAdd       = opADD
	OpSub       = opSUB
	OpMul       = opMUL
	OpDiv       = opDIV
	OpMod       = opMOD
	OpPow       = opPOW
	OpUnm       = opUNM
	OpNot       = opNOT
	OpLen       = opLEN
	OpConcat    = opCONCAT
	OpJmp       = opJMP
	OpEq        = opEQ
	OpLt        = opLT
	OpLe        = opLE
	OpTest      = opTEST
	OpTestSet   = opTESTSET
	OpCall      = opCALL
	OpTailCall  = opTAILCALL
	OpReturn    = opRETURN
	OpForLoop   = opFORLOOP
	OpForPrep   = opFORPREP
	OpTForLoop  = opTFORLOOP
	OpSetList   = opSETLIST
	OpClose     = opCLOSE
	OpClosure   = opCLOSURE
	OpVararg    = opVARARG
)

// BitRK marks an RK operand that names a constant (index x & 0xFF).
const BitRK = bitRK

// MaxArgSBx is the bias of an sBx operand.
const MaxArgSBx = 131071

// Op, A, B, C, Bx and SBx read an instruction's fields (op 6 bits, A 8, C 9, B 9; Bx = B:C; sBx = Bx - 131071).
func Op(i uint32) int  { return op(i) }
func A(i uint32) int   { return ia(i) }
func B(i uint32) int   { return ib(i) }
func C(i uint32) int   { return ic(i) }
func Bx(i uint32) int  { return ibx(i) }
func SBx(i uint32) int { return isbx(i) }

// ABC, ABx and AsBx make instructions; WithSBx replaces an instruction's sBx.
func ABC(o, a, b, c int) uint32 { return uint32(o) | uint32(a)<<6 | uint32(c)<<14 | uint32(b)<<23 }
func ABx(o, a, bx int) uint32   { return uint32(o) | uint32(a)<<6 | uint32(bx)<<14 }
func AsBx(o, a, sbx int) uint32 { return ABx(o, a, sbx+MaxArgSBx) }
func WithSBx(i uint32, sbx int) uint32 {
	return i&0x3FFF | uint32(sbx+MaxArgSBx)<<14
}

// Int2fb is luaO_int2fb: NEWTABLE's sizes as a "floating point byte" (eeeeexxx: (1xxx) * 2^(eeeee-1) when
// eeeee > 0, else xxx).
func Int2fb(x int) int {
	e := 0
	for x >= 16 {
		x = (x + 1) >> 1
		e++
	}
	if x < 8 {
		return x
	}
	return (e+1)<<3 | (x - 8)
}

// Fb2int is luaO_fb2int, Int2fb's inverse (rounded up).
func Fb2int(x int) int {
	e := x >> 3 & 31
	if e == 0 {
		return x
	}
	return (x&7 + 8) << (e - 1)
}
