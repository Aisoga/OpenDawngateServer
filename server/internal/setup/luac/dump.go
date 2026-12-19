package luac

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Header is the game's chunk header (Signature, Lua 5.1, official format, little endian, 4-byte int, size_t,
// Instruction and float lua_Number, integral flag 0): Parse accepts only this one.
const Header = Signature + "\x51\x00\x01\x04\x04\x04\x04\x00"

// Dump writes f as a binary chunk with the game's header: Parse's inverse. The game's chunks are stripped (no
// source name, line info, local or upvalue names), so Dump writes none of those but the source name when f has one;
// every shipped chunk of ServerData.package comes back byte for byte (MOD3, the round trip test). A number
// constant is written as a float32. A constant of another Go type panics (Parse makes none).
func Dump(f *Function) []byte {
	return dumpFunction([]byte(Header), f)
}

func putU32(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }

func putStr(b []byte, s string) []byte {
	b = putU32(b, uint32(len(s)+1))
	b = append(b, s...)
	return append(b, 0)
}

func dumpFunction(b []byte, f *Function) []byte {
	if f.Source == "" {
		b = putU32(b, 0)
	} else {
		b = putStr(b, f.Source)
	}
	b = putU32(b, uint32(f.LineDefined))
	b = putU32(b, uint32(f.LastLine))
	b = append(b, f.NumUpvalues, f.NumParams, f.IsVararg, f.MaxStackSize)
	b = putU32(b, uint32(len(f.Code)))
	for _, i := range f.Code {
		b = putU32(b, i)
	}
	b = putU32(b, uint32(len(f.Constants)))
	for _, k := range f.Constants {
		switch v := k.(type) {
		case nil:
			b = append(b, 0)
		case bool:
			if v {
				b = append(b, 1, 1)
			} else {
				b = append(b, 1, 0)
			}
		case float64:
			b = append(b, 3)
			b = putU32(b, math.Float32bits(float32(v)))
		case string:
			b = append(b, 4)
			b = putStr(b, v)
		default:
			panic(fmt.Sprintf("luac: constant of type %T", k))
		}
	}
	b = putU32(b, uint32(len(f.Protos)))
	for _, p := range f.Protos {
		b = dumpFunction(b, p)
	}
	b = putU32(b, 0) // line info
	b = putU32(b, 0) // local variables
	return putU32(b, 0)
}
