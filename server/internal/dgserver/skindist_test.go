package dgserver

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/skindist"
)

// TestSkinServe: --serve-skins off and bad values; without the host copy's record nothing is handed out (a line says
// why); with it, the recorded skins whose package is in --skins, in the record's order (a recorded skin without a
// package is a warning); the host copy here has no game files, so they go as they are.
func TestSkinServe(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	good := filepath.Join(filepath.Dir(file), "..", "..", "testdata", "skins", "good")
	skins := t.TempDir()
	for _, n := range []string{"kindra_kit", "kindra_fx"} {
		if err := os.CopyFS(filepath.Join(skins, n), os.DirFS(filepath.Join(good, n))); err != nil {
			t.Fatal(err)
		}
	}
	host := filepath.Join(t.TempDir(), "Dawngate")
	os.MkdirAll(filepath.Join(host, "game"), 0o755)
	os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), nil, 0o644)

	for _, c := range []struct {
		mode  string
		maxMB int
		bad   bool
	}{{"maybe", 64, true}, {"on", 0, true}, {"on", 65, true}, {"off", 64, false}} {
		s := skinServe{mode: c.mode, maxMB: c.maxMB}
		err := s.start(&config{skinsDir: skins, gmsDir: host})
		if (err != nil) != c.bad || s.served != nil {
			t.Errorf("%+v: %v %v", c, err, s.served)
		}
		if c.mode == "off" && (len(s.notes) != 1 || !strings.Contains(s.notes[0], "off (--serve-skins off)")) {
			t.Errorf("off: %q", s.notes)
		}
	}

	s := skinServe{mode: "on", maxMB: 64}
	if err := s.start(&config{skinsDir: skins, gmsDir: host}); err != nil || s.served != nil ||
		!strings.Contains(strings.Join(s.notes, "\n"), "hands out none") {
		t.Errorf("no record: %v %q", err, s.notes)
	}
	v := func(c string) string { return strings.Repeat(c, 64) }
	rec := skinset.Set{Skins: []skinset.Skin{{Name: "kindra_fx", Version: v("a")}, {Name: "kindra_gone", Version: v("b")},
		{Name: "kindra_kit", Version: v("c")}}}
	if err := skinset.WriteCopy(host, rec); err != nil {
		t.Fatal(err)
	}
	s = skinServe{mode: "on", maxMB: 64}
	if err := s.start(&config{skinsDir: skins, gmsDir: host}); err != nil || s.served == nil {
		t.Fatalf("%v %q", err, s.notes)
	}
	es := s.served.Entries()
	if len(es) != 2 || es[0].Name != "kindra_fx" || es[0].Version != v("a") || es[1].Name != "kindra_kit" {
		t.Errorf("entries %+v", es)
	}
	notes := strings.Join(s.notes, "\n")
	for _, want := range []string{"skin delivery: hands out kindra_fx (", "unchecked", "WARNING: skin delivery: kindra_gone"} {
		if !strings.Contains(notes, want) {
			t.Errorf("no %q in %q", want, notes)
		}
	}
	if list, err := skindist.ParseManifest(string(s.served.Manifest())); err != nil || len(list) != 2 {
		t.Errorf("the list %v %v", list, err)
	}
}
