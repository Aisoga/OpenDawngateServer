package luac

import (
	"bytes"
	"errors"
	"testing"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/testgame"
)

// TestDump: Dump writes what the test encoder writes, Parse reads it back, and the code helpers agree with the
// unexported ones.
func TestDump(t *testing.T) {
	f := testScript()
	if got, want := Dump(f), dump(f); !bytes.Equal(got, want) {
		t.Fatalf("Dump differs from the test encoder (%d vs %d bytes)", len(got), len(want))
	}
	g, err := Parse(Dump(f))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Dump(g), Dump(f)) {
		t.Fatal("parse and dump again changed the chunk")
	}
	i := ABC(OpCall, 3, 2, 1)
	if Op(i) != OpCall || A(i) != 3 || B(i) != 2 || C(i) != 1 {
		t.Errorf("ABC fields %d %d %d %d", Op(i), A(i), B(i), C(i))
	}
	j := AsBx(OpJmp, 0, -5)
	if SBx(j) != -5 || SBx(WithSBx(j, 7)) != 7 || Op(WithSBx(j, 7)) != OpJmp {
		t.Errorf("sBx %d", SBx(j))
	}
	for _, c := range []struct{ n, fb int }{{0, 0}, {5, 5}, {7, 7}, {8, 8}, {15, 15}, {16, 16}, {17, 17}, {50, 0x1D}} {
		if got := Int2fb(c.n); got != c.fb {
			t.Errorf("Int2fb(%d) = %#x, want %#x", c.n, got, c.fb)
		}
		if got := Fb2int(Int2fb(c.n)); got < c.n {
			t.Errorf("Fb2int(Int2fb(%d)) = %d", c.n, got)
		}
	}
}

// TestDumpRoundTripGame (A4 of MOD3): every Lua chunk of the copy's ServerData.package (type FNV-1 "lua", every
// group) parses and Dump gives it back byte for byte. The one script shipped as source text is counted apart.
func TestDumpRoundTripGame(t *testing.T) {
	p, err := dbpf.Parse(testgame.Read(t, "ServerData.package"))
	if err != nil {
		t.Fatal(err)
	}
	n, source := 0, 0
	for _, e := range p.Entries {
		if e.Type != 0x3681D755 {
			continue
		}
		b, err := p.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		f, err := Parse(b)
		if errors.Is(err, ErrNotBinary) {
			source++
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", e.Key(), err)
		}
		if out := Dump(f); !bytes.Equal(out, b) {
			t.Fatalf("%s: the dump differs (%d vs %d bytes)", e.Key(), len(out), len(b))
		}
		n++
	}
	if n != 1382 || source != 1 {
		t.Fatalf("%d chunks and %d source scripts, want 1,382 and 1", n, source)
	}
	t.Logf("PASS: %d chunks of ServerData.package's Lua group written back byte for byte (%d source script)", n, source)
}
