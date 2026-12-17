package skinset

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestForPlayerChoice (LAUNCH2a): the launcher's set for one server is that server's skins in its order less the
// switched-off ones (their packages stay on disk, each a left line naming the launcher), then the player's own
// packages; two servers in turn give each its own set without last_server.txt; downloads off keeps ForPlayerOwn's
// rule; a server without skins leaves the own packages alone; nil off is ForPlayer's set for that server.
func TestForPlayerChoice(t *testing.T) {
	dir := folder(t, map[string]string{"kindra_own": "", "kindra_mine": "", "kindra_a": "A (127.0.0.4)",
		"kindra_b": "A (127.0.0.4)", "kindra_z": "B (127.0.0.9)"})
	a := Set{Server: "A (127.0.0.4)", Skins: []Skin{{"kindra_b", ver("b")}, {"kindra_own", ver("e")}, {"kindra_a", ver("a")},
		{"kindra_new", ver("f")}}}
	b := Set{Server: "B (127.0.0.9)", Skins: []Skin{{"kindra_z", ver("9")}}}
	offA := func(n string) bool { return n == "kindra_a" }
	sel, err := ForPlayerChoice(dir, a, offA, true)
	if err != nil || names(sel.Dirs) != "kindra_b,kindra_own,kindra_mine" || leftNames(sel.Left) != "kindra_a,kindra_new,kindra_z" ||
		sel.Server != a.Server || sel.Want["kindra_b"] != ver("b") || sel.Want["kindra_a"] != "" {
		t.Errorf("server A, kindra_a off: %v %s left %+v want %v", err, names(sel.Dirs), sel.Left, sel.Want)
	}
	if w := sel.Left[0].Why; w != "switched off for A (127.0.0.4) in the launcher; the package stays in the skins folder" {
		t.Errorf("the switched-off reason: %q", w)
	}
	if _, ok, _ := Delivered(filepath.Join(dir, "kindra_a")); !ok {
		t.Error("kindra_a's package is gone")
	}
	// the same server with nothing off: ForPlayer's set for its last_server.txt
	sel, err = ForPlayerChoice(dir, a, nil, true)
	if err := WriteServer(dir, a); err != nil {
		t.Fatal(err)
	}
	want, _ := ForPlayer(dir)
	if err != nil || names(sel.Dirs) != names(want.Dirs) || leftNames(sel.Left) != leftNames(want.Left) || sel.Server != want.Server {
		t.Errorf("nothing off: %s left %+v; ForPlayer %s left %+v", names(sel.Dirs), sel.Left, names(want.Dirs), want.Left)
	}
	os.Remove(filepath.Join(dir, ServerFile))
	// an own package the server names, switched off: out of the set too
	sel, _ = ForPlayerChoice(dir, a, func(n string) bool { return n == "kindra_own" }, true)
	if names(sel.Dirs) != "kindra_b,kindra_a,kindra_mine" {
		t.Errorf("kindra_own off: %s", names(sel.Dirs))
	}
	// server B in turn: its skin, A's left out as another server's
	sel, err = ForPlayerChoice(dir, b, offA, true)
	if err != nil || names(sel.Dirs) != "kindra_z,kindra_mine,kindra_own" || leftNames(sel.Left) != "kindra_a,kindra_b" ||
		sel.Server != b.Server || sel.Want["kindra_z"] != ver("9") {
		t.Errorf("server B: %v %s left %+v", err, names(sel.Dirs), sel.Left)
	}
	if strings.Contains(sel.Left[0].Why, "launcher") {
		t.Errorf("server B names A's skin switched off: %q", sel.Left[0].Why)
	}
	// downloads off: the own packages only, a switched-off own one out
	sel, _ = ForPlayerChoice(dir, a, func(n string) bool { return n == "kindra_own" }, false)
	if names(sel.Dirs) != "kindra_mine" || sel.Server != "" {
		t.Errorf("downloads off: %s server %q", names(sel.Dirs), sel.Server)
	}
	// a server without skins: the own packages
	sel, _ = ForPlayerChoice(dir, Set{Server: "C"}, nil, true)
	if names(sel.Dirs) != "kindra_mine,kindra_own" || sel.Server != "" {
		t.Errorf("no skins: %s server %q", names(sel.Dirs), sel.Server)
	}
}

// TestForCopy: the set a copy holds, taken from the skins folder again, is the set the launcher's Play installed
// there (ForPlayerChoice): the same packages in the same order, the same versions asked for, the same server. So a
// setup with it after a Play changes nothing in the copy, where ForPlayer brings a switched-off skin back. A recorded
// skin whose package is gone is left out; a copy without a record holds none.
func TestForCopy(t *testing.T) {
	dir := folder(t, map[string]string{"kindra_own": "", "kindra_mine": "", "kindra_a": "A (127.0.0.4)",
		"kindra_b": "A (127.0.0.4)", "kindra_z": "B (127.0.0.9)"})
	a := Set{Server: "A (127.0.0.4)", Skins: []Skin{{"kindra_b", ver("b")}, {"kindra_own", ver("e")}, {"kindra_a", ver("a")}}}
	play, err := ForPlayerChoice(dir, a, func(n string) bool { return n == "kindra_a" }, true)
	if err != nil {
		t.Fatal(err)
	}
	// the copy's record after that Play's setup: every package of the set, with the version its build gave
	rec := Set{Server: play.Server}
	for _, d := range play.Dirs {
		n := filepath.Base(d)
		v := play.Want[n]
		if v == "" {
			v = ver("1") // a player's own package: its own version
		}
		rec.Skins = append(rec.Skins, Skin{n, v})
	}
	kept, err := ForCopy(dir, rec)
	if err != nil || names(kept.Dirs) != names(play.Dirs) || kept.Server != play.Server || len(kept.Want) != len(play.Want) {
		t.Fatalf("the kept set %s (server %q, want %v), Play's %s (server %q, want %v): %v", names(kept.Dirs), kept.Server,
			kept.Want, names(play.Dirs), play.Server, play.Want, err)
	}
	for n, v := range play.Want {
		if kept.Want[n] != v {
			t.Errorf("the version asked of %s: %q, Play's %q", n, kept.Want[n], v)
		}
	}
	if leftNames(kept.Left) != "kindra_a,kindra_z" || !strings.Contains(kept.Left[0].Why, "Play installs") {
		t.Errorf("the kept set's left: %+v", kept.Left)
	}
	// ForPlayer (the start without the launcher) is another set: the switched-off skin is in it again
	if err := WriteServer(dir, a); err != nil {
		t.Fatal(err)
	}
	if old, _ := ForPlayer(dir); names(old.Dirs) == names(play.Dirs) {
		t.Errorf("ForPlayer gives Play's set (%s): the test shows nothing", names(old.Dirs))
	}
	// a server that offers no skin: Play's set is the own packages under no server, and so is the kept one, whatever
	// last_server.txt says
	play, _ = ForPlayerChoice(dir, Set{Server: "C"}, nil, true)
	rec = Set{Server: play.Server}
	for _, d := range play.Dirs {
		rec.Skins = append(rec.Skins, Skin{filepath.Base(d), ver("1")})
	}
	if kept, _ = ForCopy(dir, rec); names(kept.Dirs) != names(play.Dirs) || kept.Server != "" || len(kept.Want) != 0 {
		t.Errorf("no server's skins: the kept set %s (server %q), Play's %s", names(kept.Dirs), kept.Server, names(play.Dirs))
	}
	// a recorded skin without its package, and no record at all
	kept, _ = ForCopy(dir, Set{Skins: []Skin{{"kindra_gone", ver("2")}, {"kindra_mine", ver("1")}}})
	if names(kept.Dirs) != "kindra_mine" || kept.Left[0].Name != "kindra_gone" || !strings.Contains(kept.Left[0].Why, "is gone") {
		t.Errorf("a recorded skin without a package: %s, left %+v", names(kept.Dirs), kept.Left)
	}
	if kept, err = ForCopy(dir, Set{}); err != nil || len(kept.Dirs) != 0 || len(kept.Left) != 5 {
		t.Errorf("no record: %v %s, %d left", err, names(kept.Dirs), len(kept.Left))
	}
	if kept, err = ForCopy(filepath.Join(dir, "missing"), rec); err != nil || len(kept.Dirs) != 0 {
		t.Errorf("no skins folder: %v %s", err, names(kept.Dirs))
	}
}
