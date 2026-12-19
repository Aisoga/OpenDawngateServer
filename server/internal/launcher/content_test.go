package launcher

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/skinset"
)

// TestContentChoiceFile (LAUNCH2a): launcher.json per server address. None: everything on; written whole through
// .tmp (none left) and read back; an item without a switch takes new_items; a broken file is an error naming it; an
// address that can't name a folder is refused.
func TestContentChoiceFile(t *testing.T) {
	l := setup.Layout{Root: t.TempDir()}
	c, err := LoadContentChoice(l, "play.example.org")
	if err != nil || !c.NewItems || !c.MapOn("CM_Ring") || !c.SkinOn("kindra_kit") {
		t.Fatalf("no file: %+v, %v", c, err)
	}
	c = ContentChoice{Maps: map[string]bool{"CM_Vale": true, "CM_Ring": false}, Skins: map[string]bool{"kindra_kit": true},
		NewItems: false, Login: "aisoga"}
	if err := SaveContentChoice(l, "play.example.org", c); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(l.Root, "servers", "play.example.org", LauncherFile)
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Errorf("the .tmp is left: %v", err)
	}
	back, err := LoadContentChoice(l, "play.example.org")
	if err != nil || !reflect.DeepEqual(back, c) {
		t.Errorf("read back %+v, %v", back, err)
	}
	if back.MapOn("cm_ring") || !back.MapOn("CM_Vale") || back.MapOn("CM_New") || back.SkinOn("other_skin") {
		t.Errorf("switches: %+v", back)
	}
	raw, _ := os.ReadFile(path)
	for _, want := range []string{`"format": 1`, `"CM_Ring": false`, `"new_items": false`, `"login": "aisoga"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the file lacks %s:\n%s", want, raw)
		}
	}
	// another server's file is its own
	if other, err := LoadContentChoice(l, "127.0.0.4"); err != nil || !other.MapOn("CM_Ring") {
		t.Errorf("another server: %+v, %v", other, err)
	}
	for _, bad := range []string{"not json", `{"format": 2}`, `{"format": 1, "items": {}}`, `{"format": 1, "mods": {"../x": true}}`, `{"format": 1, "maps": {"../x": true}}`,
		`{"format": 1, "maps": {"a": "yes"}}`, `{"format": 1} {}`} {
		if err := os.WriteFile(path, []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadContentChoice(l, "play.example.org"); err == nil || !strings.Contains(err.Error(), path) ||
			!strings.Contains(err.Error(), "fix or delete the file") {
			t.Errorf("%s: %v", bad, err)
		}
	}
	for _, addr := range []string{"", "..", "a/b", `a\b`, "c:x", "a..b", "-x"} {
		if _, err := LoadContentChoice(l, addr); err == nil {
			t.Errorf("address %q taken", addr)
		}
		if err := SaveContentChoice(l, addr, c); err == nil {
			t.Errorf("address %q written", addr)
		}
	}
	if err := SaveContentChoice(l, "x.example", ContentChoice{Maps: map[string]bool{"a b": true}}); err == nil {
		t.Error("a bad name written")
	}
}

// TestPlayerContentSetup (LAUNCH2a): the selection for two servers in turn: each server's skins less the switched-off
// ones and the player's own, last_server.txt written for that server first; the maps the server offers that are on;
// downloads off: no last_server.txt, the own packages alone; Apply sets the setup's fields.
func TestPlayerContentSetup(t *testing.T) {
	exe := t.TempDir()
	dir := SkinsDir(exe)
	for name, from := range map[string]string{"kindra_mine": "", "kindra_a": "A", "kindra_z": "B"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if from != "" {
			m := skinset.Marker{Server: from, Skin: name, Package: strings.Repeat("0", 64), Version: strings.Repeat("1", 64)}
			if err := os.WriteFile(filepath.Join(p, skinset.MarkerFile), skinset.MarkerText(m, time.Now()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := skinset.Set{Server: "A", Skins: []skinset.Skin{{Name: "kindra_a", Version: strings.Repeat("a", 64)}}}
	b := skinset.Set{Server: "B", Skins: []skinset.Skin{{Name: "kindra_z", Version: strings.Repeat("b", 64)}}}
	choiceA := ContentChoice{Maps: map[string]bool{"CM_Ring": false}, NewItems: true}
	cs, err := PlayerContentSetup(exe, a, []string{"CM_Ring", "CM_Vale"}, choiceA, true)
	if err != nil {
		t.Fatal(err)
	}
	if got := contentDirNames(cs.SkinSet.Dirs); got != "kindra_a,kindra_mine" || cs.SkinSet.Server != "A" {
		t.Errorf("server A's skins: %s (%s)", got, cs.SkinSet.Server)
	}
	if !reflect.DeepEqual(cs.MapSet, &setup.MapSelection{Server: "A", Names: []string{"CM_Vale"}}) {
		t.Errorf("server A's maps: %+v", cs.MapSet)
	}
	if last, ok, err := skinset.ReadServer(dir); !ok || err != nil || last.Server != "A" {
		t.Errorf("last_server.txt: %+v %v %v", last, ok, err)
	}
	// server B, its skin off: the own package alone; its maps all on
	cs, err = PlayerContentSetup(exe, b, []string{"CM_Ring"}, ContentChoice{Skins: map[string]bool{"kindra_z": false}, NewItems: true}, true)
	if err != nil || contentDirNames(cs.SkinSet.Dirs) != "kindra_mine" || len(cs.MapSet.Names) != 1 {
		t.Errorf("server B: %v %s %+v", err, contentDirNames(cs.SkinSet.Dirs), cs.MapSet)
	}
	if last, _, _ := skinset.ReadServer(dir); last.Server != "B" {
		t.Errorf("last_server.txt after B: %q", last.Server)
	}
	// downloads off: last_server.txt stays B's, the own package alone
	cs, err = PlayerContentSetup(exe, a, nil, DefaultContentChoice(), false)
	if err != nil || contentDirNames(cs.SkinSet.Dirs) != "kindra_mine" || cs.MapSet == nil || len(cs.MapSet.Names) != 0 {
		t.Errorf("downloads off: %v %s %+v", err, contentDirNames(cs.SkinSet.Dirs), cs.MapSet)
	}
	if last, _, _ := skinset.ReadServer(dir); last.Server != "B" {
		t.Errorf("downloads off wrote last_server.txt: %q", last.Server)
	}
	s := &setup.Setup{}
	cs.Apply(s)
	if s.Skins != dir || s.SkinSet != cs.SkinSet || s.MapSet != cs.MapSet {
		t.Errorf("Apply: %+v", s)
	}
}

func contentDirNames(dirs []string) string {
	var out []string
	for _, d := range dirs {
		out = append(out, filepath.Base(d))
	}
	return strings.Join(out, ",")
}
