package skinset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func ver(c string) string { return strings.Repeat(c, 64) }

// The set file: written and read back (the server line, the order), every refusal of the parser.
func TestSetFile(t *testing.T) {
	s := Set{Server: "Test server (127.0.0.4:42128)", Skins: []Skin{{"kindra_b", ver("b")}, {"kindra_a", ver("a")}}}
	got, err := ParseSet(s.Text("a comment"))
	if err != nil || !got.Equal(s) || got.Server != s.Server || strings.Join(got.Names(), ",") != "kindra_b,kindra_a" {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	if got.Version("kindra_a") != ver("a") || got.Version("kindra_x") != "" {
		t.Error("Version")
	}
	if e, err := ParseSet([]byte("# only\nformat 1\r\n")); err != nil || len(e.Skins) != 0 || e.Server != "" {
		t.Errorf("an empty set: %+v %v", e, err)
	}
	for _, bad := range []string{
		"",                                 // no format line
		"skin kindra_a " + ver("a") + "\n", // format not first
		"format 2\n",                       // another format
		"format 1\nskin kindra_a\n",        // no version
		"format 1\nskin kindra_a abc\n",    // not a SHA-256
		"format 1\nskin Kindra_A " + ver("a") + "\n",
		"format 1\nskin kindra__a " + ver("a") + "\n",
		"format 1\nskin kindra_a " + ver("A") + "\n", // upper-case hex
		"format 1\nskin kindra_a " + ver("a") + "\nskin kindra_a " + ver("b") + "\n",
		"format 1\nserver a\nserver b\n",
		"format 1\nserver\n",
		"format 1\nmode on\n",
		"format 1\nserver a\x00b\n",
		strings.Repeat("#", maxFile+1),
	} {
		if _, err := ParseSet([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad[:min(len(bad), 60)])
		}
	}
}

// A copy's record: none, written, read by the copy and by its game folder, removed (twice is fine); a broken one is
// an error.
func TestCopyRecord(t *testing.T) {
	copy := t.TempDir()
	if err := os.MkdirAll(filepath.Join(copy, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadCopy(copy); ok || err != nil {
		t.Fatalf("no record: %v %v", ok, err)
	}
	s := Set{Skins: []Skin{{"kindra_a", ver("a")}}}
	if err := WriteCopy(copy, s); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := ReadCopy(copy); !ok || err != nil || !got.Equal(s) {
		t.Errorf("read: %+v %v %v", got, ok, err)
	}
	if got, ok, err := ReadGame(filepath.Join(copy, "game")); !ok || err != nil || !got.Equal(s) {
		t.Errorf("read by the game folder: %+v %v %v", got, ok, err)
	}
	if _, err := os.Stat(RecordPath(copy) + ".partial"); err == nil {
		t.Error("the partial file is left")
	}
	if err := RemoveCopy(copy); err != nil {
		t.Fatal(err)
	}
	if err := RemoveCopy(copy); err != nil {
		t.Errorf("removed twice: %v", err)
	}
	if err := os.WriteFile(RecordPath(copy), []byte("format 1\nskin x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := ReadCopy(copy); ok || err == nil {
		t.Errorf("a broken record: %v %v", ok, err)
	}
}

// The last server's record: the delivery writes it only with a server's name and at least one skin.
func TestServerRecord(t *testing.T) {
	dir := t.TempDir()
	if _, ok, err := ReadServer(dir); ok || err != nil {
		t.Fatalf("none: %v %v", ok, err)
	}
	s := Set{Server: "A (127.0.0.4)", Skins: []Skin{{"kindra_a", ver("a")}}}
	for _, bad := range []Set{{Skins: s.Skins}, {Server: "A\nB", Skins: s.Skins}, {Server: "A"},
		{Server: "A", Skins: []Skin{{"kindra_a", "x"}}}} {
		if err := WriteServer(dir, bad); err == nil {
			t.Errorf("written: %+v", bad)
		}
	}
	if err := WriteServer(dir, s); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := ReadServer(dir); !ok || err != nil || !got.Equal(s) || got.Server != s.Server {
		t.Errorf("read: %+v %v %v", got, ok, err)
	}
}

// The marker: written as the delivery will, read back; a folder without one is the player's own; a broken marker
// still marks the folder delivered.
func TestMarker(t *testing.T) {
	dir := t.TempDir()
	m := Marker{Server: "A (127.0.0.4)", Skin: "kindra_a", Package: ver("0"), Version: ver("a")}
	if _, d, err := Delivered(dir); d || err != nil {
		t.Fatalf("no marker: %v %v", d, err)
	}
	if err := os.WriteFile(filepath.Join(dir, MarkerFile), MarkerText(m, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)), 0o644); err != nil {
		t.Fatal(err)
	}
	got, d, err := Delivered(dir)
	if !d || err != nil || got != m {
		t.Errorf("read: %+v %v %v", got, d, err)
	}
	for _, bad := range []string{"format 1\nserver A\nskin kindra_a\n", "format 1\nserver A\nskin kindra_a\nversion " + ver("a") +
		"\nversion " + ver("a") + "\n", "format 1\nserver A\nskin K\nversion " + ver("a") + "\n", "hello"} {
		if _, err := ParseMarker([]byte(bad)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, MarkerFile), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, d, err := Delivered(dir); !d || err == nil {
		t.Errorf("a broken marker: %v %v", d, err)
	}
}

// folder makes a skins folder with packages (name → marker server, "" for the player's own).
func folder(t *testing.T, pkgs map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, from := range pkgs {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if from != "" {
			m := Marker{Server: from, Skin: name, Package: ver("0"), Version: ver("1")}
			if err := os.WriteFile(filepath.Join(p, MarkerFile), MarkerText(m, time.Now()), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("not a package"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".incoming"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func names(dirs []string) string {
	var out []string
	for _, d := range dirs {
		out = append(out, filepath.Base(d))
	}
	return strings.Join(out, ",")
}

func leftNames(l []Left) string {
	var out []string
	for _, x := range l {
		out = append(out, x.Name)
	}
	return strings.Join(out, ",")
}

// Start-Server's set: on = every own package by name (a delivered one left out, files and dot folders no packages);
// a list = its packages in its order, a missing name and the unnamed packages left out; no folder = none.
func TestForServer(t *testing.T) {
	dir := folder(t, map[string]string{"kindra_c": "", "kindra_a": "", "kindra_b": "", "kindra_d": "Other (1.2.3.4)"})
	sel, err := ForServer(dir, nil)
	if err != nil || names(sel.Dirs) != "kindra_a,kindra_b,kindra_c" || leftNames(sel.Left) != "kindra_d" || sel.Want != nil {
		t.Errorf("on: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
	sel, err = ForServer(dir, []string{"kindra_c", "kindra_x", "kindra_a", "kindra_d"})
	if err != nil || names(sel.Dirs) != "kindra_c,kindra_a" || leftNames(sel.Left) != "kindra_x,kindra_d,kindra_b" {
		t.Errorf("a list: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
	if sel, err := ForServer(filepath.Join(dir, "missing"), nil); err != nil || len(sel.Dirs)+len(sel.Left) != 0 {
		t.Errorf("no folder: %+v %v", sel, err)
	}
}

// Start-Client's set: without a last server only the player's own packages (every delivered one left out); with one
// its skins first in its order (a delivered one must build to its version, an own one of the same name keeps its own),
// then the own ones by name; a skin it names that isn't delivered yet is a left line; another server's record changes
// the set; a broken record leaves the delivered ones out.
func TestForPlayer(t *testing.T) {
	dir := folder(t, map[string]string{"kindra_own": "", "kindra_mine": "", "kindra_a": "A (127.0.0.4)",
		"kindra_b": "A (127.0.0.4)", "kindra_z": "B (127.0.0.9)"})
	sel, err := ForPlayer(dir)
	if err != nil || names(sel.Dirs) != "kindra_mine,kindra_own" || leftNames(sel.Left) != "kindra_a,kindra_b,kindra_z" || sel.Server != "" {
		t.Errorf("no last server: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
	a := Set{Server: "A (127.0.0.4)", Skins: []Skin{{"kindra_b", ver("b")}, {"kindra_own", ver("e")}, {"kindra_a", ver("a")},
		{"kindra_new", ver("f")}}}
	if err := WriteServer(dir, a); err != nil {
		t.Fatal(err)
	}
	sel, err = ForPlayer(dir)
	if err != nil || names(sel.Dirs) != "kindra_b,kindra_own,kindra_a,kindra_mine" || leftNames(sel.Left) != "kindra_new,kindra_z" ||
		sel.Server != a.Server || len(sel.Want) != 2 || sel.Want["kindra_a"] != ver("a") || sel.Want["kindra_b"] != ver("b") {
		t.Errorf("server A: %v %s left %+v want %v", err, names(sel.Dirs), sel.Left, sel.Want)
	}
	if !strings.Contains(sel.Left[1].Why, "B (127.0.0.9)") || !strings.Contains(sel.Left[1].Why, "A (127.0.0.4)") {
		t.Errorf("another server's package: %q", sel.Left[1].Why)
	}
	b := Set{Server: "B (127.0.0.9)", Skins: []Skin{{"kindra_z", ver("9")}}}
	if err := WriteServer(dir, b); err != nil {
		t.Fatal(err)
	}
	sel, err = ForPlayer(dir)
	if err != nil || names(sel.Dirs) != "kindra_z,kindra_mine,kindra_own" || leftNames(sel.Left) != "kindra_a,kindra_b" ||
		sel.Want["kindra_z"] != ver("9") {
		t.Errorf("server B: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
	if err := os.WriteFile(filepath.Join(dir, ServerFile), []byte("format 1\nskin x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sel, err = ForPlayer(dir)
	if err != nil || names(sel.Dirs) != "kindra_mine,kindra_own" || !strings.HasPrefix(leftNames(sel.Left), ",") {
		t.Errorf("a broken record: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
}

// Start-Client's set with skin downloads off (SKINFALL5): only the player's own packages, an own one the last server
// names in that server's order (its own version, no Want), every delivered package left out with the switch's reason
// and still on disk; no "not in the folder yet" line for the server's skins it lacks; no server named for the set.
func TestForPlayerOwn(t *testing.T) {
	dir := folder(t, map[string]string{"kindra_own": "", "kindra_mine": "", "kindra_a": "A (127.0.0.4)",
		"kindra_b": "A (127.0.0.4)", "kindra_z": "B (127.0.0.9)"})
	sel, err := ForPlayerOwn(dir)
	if err != nil || names(sel.Dirs) != "kindra_mine,kindra_own" || leftNames(sel.Left) != "kindra_a,kindra_b,kindra_z" || sel.Server != "" {
		t.Errorf("no last server: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
	a := Set{Server: "A (127.0.0.4)", Skins: []Skin{{"kindra_b", ver("b")}, {"kindra_own", ver("e")}, {"kindra_a", ver("a")},
		{"kindra_new", ver("f")}}}
	if err := WriteServer(dir, a); err != nil {
		t.Fatal(err)
	}
	sel, err = ForPlayerOwn(dir)
	if err != nil || names(sel.Dirs) != "kindra_own,kindra_mine" || leftNames(sel.Left) != "kindra_a,kindra_b,kindra_z" ||
		sel.Server != "" || len(sel.Want) != 0 {
		t.Errorf("server A: %v %s left %+v want %v server %q", err, names(sel.Dirs), sel.Left, sel.Want, sel.Server)
	}
	for _, l := range sel.Left {
		if !strings.Contains(l.Why, "skin downloads are off (skin_download = off)") || !strings.Contains(l.Why, "stays in the skins folder") {
			t.Errorf("%s: %q", l.Name, l.Why)
		}
	}
	if !strings.Contains(sel.Left[0].Why, "delivered by A (127.0.0.4)") {
		t.Errorf("the server's name: %q", sel.Left[0].Why)
	}
	for _, n := range []string{"kindra_a", "kindra_b", "kindra_z"} {
		if _, ok, err := Delivered(filepath.Join(dir, n)); !ok || err != nil {
			t.Errorf("%s: no longer a delivered package on disk (%v)", n, err)
		}
	}
	// on again: the server's set is back (ForPlayer as before)
	if sel, err := ForPlayer(dir); err != nil || names(sel.Dirs) != "kindra_b,kindra_own,kindra_a,kindra_mine" || sel.Server != a.Server {
		t.Errorf("on again: %v %s", err, names(sel.Dirs))
	}
}

// The ini keys.
func TestParseKeys(t *testing.T) {
	for v, want := range map[string]string{"": "on", "on": "on", " ON ": "on", "all": "on", "off": "off", "none": "off",
		"kindra_b, Kindra_A": "kindra_b,kindra_a"} {
		on, n, err := ParseCustomSkins(v)
		got := strings.Join(n, ",")
		if !on {
			got = "off"
		} else if n == nil {
			got = "on"
		}
		if err != nil || got != want {
			t.Errorf("custom_skins %q: %q %v", v, got, err)
		}
	}
	for _, bad := range []string{"kindra_a,", "kindra_a,kindra_a", "kindra-a", "1kindra"} {
		if _, _, err := ParseCustomSkins(bad); err == nil {
			t.Errorf("custom_skins %q accepted", bad)
		}
		if _, _, err := ParseSkinsFree(bad); err == nil {
			t.Errorf("skins_free %q accepted", bad)
		}
	}
	if all, n, err := ParseSkinsFree("ALL"); !all || n != nil || err != nil {
		t.Error("skins_free all")
	}
	if all, n, err := ParseSkinsFree(""); all || n != nil || err != nil {
		t.Error("skins_free empty")
	}
	if all, n, err := ParseSkinsFree("kindra_a"); all || len(n) != 1 || err != nil {
		t.Error("skins_free a name")
	}
}
