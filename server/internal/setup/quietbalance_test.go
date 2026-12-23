package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"dawngate/server/internal/setup/exepatch"
)

// A player copy an older release patched (its exe without quietbalance, NP5) is out of date: a check says so, and the
// next Start-Client patches it again.
func TestClientExeGetsTheQuietBalance(t *testing.T) {
	s, _ := newSetup(t)
	modulus := bytes.Repeat([]byte{0x5A}, 128)
	if err := s.Client(Local, modulus); err != nil {
		t.Fatalf("Client: %v\n%s", err, s.Out.(*bytes.Buffer))
	}
	exe := filepath.Join(s.ClientCopy(), "game", "Dawngate.exe")
	want, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if d, _ := exepatch.Describe(want); d["quietbalance"] != "on" {
		t.Fatalf("a new copy: %v", d)
	}
	older, _, err := exepatch.Patch(exepatch.SyntheticExe(), modulus, exepatch.Options{ServerHost: Local, NoQuietBalance: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, older, 0o644); err != nil {
		t.Fatal(err)
	}
	check := again(s)
	check.Check = true
	check.Client(Local, modulus)
	expect(t, check, map[string]Status{"client exe": Stale})
	next := again(s)
	if err := next.Client(Local, modulus); err != nil {
		t.Fatal(err)
	}
	expect(t, next, map[string]Status{"client exe": Done})
	if got, _ := os.ReadFile(exe); !bytes.Equal(got, want) {
		t.Error("the copy isn't the one a new setup makes")
	}
}
