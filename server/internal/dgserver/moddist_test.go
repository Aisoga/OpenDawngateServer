package dgserver

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/tunnel"
)

// TestServeMods (R1): the server hands out the mods offered for play (custom games' or --test-mod's) that the host
// copy has a build of, each with the host copy's version; a mod without a version or offered to nobody is not; no
// mods folder or none left: nil (the list's path 404).
func TestServeMods(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"tm_rules", "tm_ranks"} {
		src := filepath.Join("..", "..", "testdata", "mods", id, modc.FileName)
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Join(dir, id), 0o755)
		os.WriteFile(filepath.Join(dir, id, modc.FileName), b, 0o644)
	}
	rules := &mods.PlayableMod{ID: "tm_rules", Version: ver("rules"), Custom: true}
	ranks := &mods.PlayableMod{ID: "tm_ranks", Version: ver("ranks")}
	unbuilt := &mods.PlayableMod{ID: "tm_maps", Custom: true}
	s, notes := serveMods(dir, []*mods.PlayableMod{rules, ranks, unbuilt}, nil)
	if s == nil || len(s.Entries()) != 1 || s.Entries()[0].ID != "tm_rules" || s.Entries()[0].Version != ver("rules") {
		t.Fatalf("served %v %q", s, notes)
	}
	if !strings.Contains(strings.Join(notes, "\n"), "mod delivery: hands out tm_rules (") {
		t.Errorf("notes %q", notes)
	}
	if s, _ := serveMods(dir, []*mods.PlayableMod{rules, ranks}, ranks); s == nil || len(s.Entries()) != 2 {
		t.Errorf("with --test-mod tm_ranks: %v", s)
	}
	if s, _ := serveMods("", []*mods.PlayableMod{rules}, nil); s != nil {
		t.Error("served without a mods folder")
	}
	if s, _ := serveMods(dir, []*mods.PlayableMod{unbuilt}, nil); s != nil {
		t.Error("served a mod without a build")
	}
}

// TestClientModsFromHello (R5): the server's ModVersions reads a client's mods from its tunnel session's hello
// (version 7: named, the versions, rankgate); an older hello and a client without the tunnel name nothing.
func TestClientModsFromHello(t *testing.T) {
	var v [32]byte
	v[0] = 0xAB
	lo := net.ParseIP("127.0.0.1").To4()
	src := modSources{}
	got := src.ClientMods(mods.ClientRef{Tunnel: tunnel.FakeSessionModsAddr(lo, 1, "rel", true,
		[]tunnel.InstalledMod{{ID: "tm_rules", Version: v}}, true)})
	want := mods.ClientMods{Named: true, Mods: map[string]string{"tm_rules": tunnel.InstalledMod{Version: v}.Hex()}, RankGate: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("version 7: %+v", got)
	}
	if got := src.ClientMods(mods.ClientRef{Tunnel: tunnel.FakeSessionModsAddr(lo, 1, "rel", true, []tunnel.InstalledMod{}, false)}); !got.Named || len(got.Mods) != 0 {
		t.Errorf("an empty list: %+v", got)
	}
	if got := src.ClientMods(mods.ClientRef{Tunnel: tunnel.FakeSessionAddr(lo, 1, "rel", true)}); got.Named {
		t.Errorf("an older hello: %+v", got)
	}
	if got := src.ClientMods(mods.ClientRef{}); got.Named {
		t.Errorf("no tunnel: %+v", got)
	}
}

// TestAgentMods (R6): a host machine names its host copy's mods (its manifest, read at each registration) with their
// versions in id order; no manifest or a broken one: none, with a line.
func TestAgentMods(t *testing.T) {
	host := hostCopy(t)
	buf := &skinLog{}
	ag := &gmshost.Agent{Log: logging.New(buf)}
	report := config{gmsDir: host}.agentMods(ag)
	if got := report(); got != nil || !strings.Contains(buf.String(), "this host copy's mods: no mods built there") {
		t.Errorf("no manifest: %v\n%s", got, buf.String())
	}
	recs := []modc.Installed{{ID: "tm_ranks", Version: ver("ranks"), Title: "Test Ranks"},
		{ID: "tm_rules", Version: ver("rules"), Title: "Test Rules"}}
	if err := modc.WriteManifest(host, recs); err != nil {
		t.Fatal(err)
	}
	want := []gmshost.OfferedMod{{ID: "tm_ranks", Version: ver("ranks")}, {ID: "tm_rules", Version: ver("rules")}}
	if got := report(); !reflect.DeepEqual(got, want) {
		t.Errorf("the manifest: %v", got)
	}
	if !strings.Contains(buf.String(), "this host copy's mods named to the main server: tm_ranks "+ver("ranks")[:16]) {
		t.Errorf("the line:\n%s", buf.String())
	}
	if err := modc.WriteManifest(host, recs[1:]); err != nil { // another set at the next start
		t.Fatal(err)
	}
	if got := report(); !reflect.DeepEqual(got, want[1:]) {
		t.Errorf("the second manifest: %v", got)
	}
	os.WriteFile(modc.ManifestPath(host), []byte("broken\n"), 0o644)
	if got := report(); got != nil || !strings.Contains(buf.String(), "its manifest doesn't read") {
		t.Errorf("a broken manifest: %v\n%s", got, buf.String())
	}
}
