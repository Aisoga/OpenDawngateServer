package skindist

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/testgame"
)

// TestServedGame: with the game's files the server checks each record skin, packs it (kindra_swap's whole knife.png
// travels as knife.delta.png, its difference to the base texture) and hands it out; a Start-Client's real verifier
// (the compiler against the player's game files) builds both to the server's versions, and the next start's set holds
// them; a record whose version the package doesn't build isn't handed out, and a list whose version the build doesn't
// give is refused.
func TestServedGame(t *testing.T) {
	game := testgame.Dir(t)
	g, err := skinc.OpenGame(filepath.Join(game, "game", "Data"))
	if err != nil {
		t.Fatal(err)
	}
	srv := t.TempDir()
	var dirs []string
	for _, n := range []string{"kindra_swap", "kindra_kit"} {
		dirs = append(dirs, copyDir(t, fixture("good/"+n), filepath.Join(srv, n)))
	}
	var rec skinset.Set
	for _, sk := range skinc.Check(dirs, g) {
		if !sk.OK() {
			t.Fatalf("%s: %v", sk.Name, sk.Findings)
		}
		rec.Skins = append(rec.Skins, skinset.Skin{Name: sk.Name, Version: sk.Version})
	}
	s, notes := NewServed(srv, rec, g, DefaultLimits())
	if len(s.Entries()) != 2 || len(notes) != 1 || !strings.Contains(notes[0], "packed and checked") {
		t.Fatalf("served %v, notes %q", s.Entries(), notes)
	}
	_, write, _ := s.Package("kindra_swap")
	var b bytes.Buffer
	write(&b)
	if !bytes.Contains(b.Bytes(), []byte("knife.delta.png")) || bytes.Contains(b.Bytes(), []byte("\x00\x09knife.png")) {
		t.Error("kindra_swap travels with its whole texture")
	}

	skins := t.TempDir()
	d := &Delivery{SkinsDir: skins, Server: testServer, Limits: DefaultLimits(), Get: (&servedGetter{s: s}).get,
		Verify: BuildVerifier(game)}
	_, rs, err := d.Run()
	if err != nil || rs[0].Status != Installed || rs[1].Status != Installed {
		t.Fatalf("%v %+v", err, rs)
	}
	if _, err := os.Stat(filepath.Join(skins, "kindra_swap", "knife.delta.png")); err != nil {
		t.Error("no knife.delta.png delivered")
	}
	sel, err := skinset.ForPlayer(skins)
	if err != nil {
		t.Fatal(err)
	}
	for _, sk := range skinc.Check(sel.Dirs, g) {
		if sk.Version != rec.Version(sk.Name) || sel.Want[sk.Name] != sk.Version {
			t.Errorf("%s builds %.16s, the server's %.16s", sk.Name, sk.Version, rec.Version(sk.Name))
		}
	}

	// the record says another version: not handed out
	bad := skinset.Set{Skins: []skinset.Skin{{Name: "kindra_kit", Version: strings.Repeat("4", 64)}}}
	if s2, notes := NewServed(srv, bad, g, DefaultLimits()); len(s2.Entries()) != 0 ||
		!strings.Contains(strings.Join(notes, "\n"), "builds version") {
		t.Errorf("a record of another version: %v %q", s2.Entries(), notes)
	}
	// the list says another version: refused by the client's build
	list := strings.Replace(string(s.Manifest()), rec.Skins[1].Version, strings.Repeat("5", 64), 1)
	d = &Delivery{SkinsDir: t.TempDir(), Server: testServer, Limits: DefaultLimits(),
		Get: (&servedGetter{s: s, list: &list}).get, Verify: BuildVerifier(game)}
	if _, rs, _ := d.Run(); rs[1].Status != Refused || !strings.Contains(rs[1].Err.Error(), "builds to version") {
		t.Errorf("another version: %+v", rs[1])
	}
}
