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
