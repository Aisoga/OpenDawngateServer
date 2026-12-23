package exepatch

import (
	"bytes"
	"strings"
	"testing"
)

func TestQuietBalanceSynthetic(t *testing.T) {
	orig := SyntheticExe()
	on, summary, err := Patch(orig, modB, Options{})
	if err != nil {
		t.Fatal(err)
	}
	off, offSummary, err := Patch(orig, modB, Options{NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	if summary != offSummary+"; no Waypoints notification of the client's own (the server says where they came from)" {
		t.Errorf("summary %q", summary)
	}
	// on and off differ in the jump's two opcode bytes
	o := synthOffset(quietBalanceSite)
	if got := diffRanges(off, on); len(got) != 1 || got[0] != [2]int{o + 2, o + 4} ||
		!bytes.Equal(on[o+2:o+4], []byte{0x90, 0xE9}) || !bytes.Equal(off[o+2:o+4], []byte{0x0F, 0x86}) {
		t.Errorf("changes %v, want [[%d %d]]", got, o+2, o+4)
	}
	half := bytes.Clone(on)
	half[o+2] = 0x0F
	for _, c := range []struct {
		b    []byte
		want string
	}{{orig, "as-shipped"}, {off, "as-shipped"}, {on, "on"}, {half, "unknown"}} {
		if d, err := Describe(c.b); err != nil || d["quietbalance"] != c.want {
			t.Errorf("describe %q, want %q (%v)", d["quietbalance"], c.want, err)
		}
	}
	// another exe is refused, whether the patch is wanted or not
	wrong := bytes.Clone(orig)
	wrong[o+3] = 0x87
	for _, no := range []bool{false, true} {
		if _, _, err := Patch(wrong, modB, Options{NoQuietBalance: no}); err == nil ||
			!strings.Contains(err.Error(), "the client's own Waypoints notification at 0x00547267") {
			t.Errorf("a wrong build: %v", err)
		}
	}
}

// On the real exe, what the patch relies on: the branch is the balance message's (0x3D0A90A2), its three ways out go to
// the function's end, where the new jump goes too, and what is skipped is the notification with line 0x0B232000 alone.
func TestQuietBalanceOnTheGame(t *testing.T) {
	orig := gameExe(t)
	img, err := parsePE(orig)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		va   uint32
		want string
		what string
	}{
		{0x00547240, "3da2900a3d" + "0f8519010000", "cmp eax, 0x3D0A90A2; jne 0x00547364"},
		{0x0054725A, "8b08" + "8b4008" + "85c9" + "0f84fd000000", "ecx = the old Waypoints, eax = the new; old 0: jz 0x00547364"},
		{quietBalanceSite, "3bc1" + "0f86f5000000", "cmp eax, ecx; jbe 0x00547364"},
		{0x0054726F, "6880000000", "the notification's code starts"},
		{0x005472B1, "680020230b", "push 0x0B232000: its text"},
		{0x0054735F, "e86a52a900", "the notification's last call"},
		{0x00547364, "5f5d5b" + "8b8c24e8020000" + "32c0" + "5e", "the function's end: pops, answers 0"},
	} {
		o, err := img.offset(c.va, len(c.want)/2)
		if err != nil {
			t.Fatal(err)
		}
		if b := orig[o : o+len(c.want)/2]; !bytes.Equal(b, mustHex(c.want)) {
			t.Errorf("%#x: % x, want %s (%s)", c.va, b, c.want, c.what)
		}
	}
	// the jump's displacement counts from the same byte as shipped
	end := uint32(quietBalanceSite + len(quietBalanceNew))
	if to := end + uint32(quietBalanceNew[4]); to != 0x00547364 || quietBalanceSite+8 != 0x0054726F {
		t.Errorf("the jump goes to %#x", to)
	}
}
