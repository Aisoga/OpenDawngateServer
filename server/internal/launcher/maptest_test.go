package launcher

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	_ "unsafe" // setupMapBuild

	"dawngate/server/internal/mapedit"
	"dawngate/server/internal/modedit"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/store"
	"dawngate/server/internal/testmaps"
)

// The map editor's Test (maptest.go), on the rig of the mod editor's (modtest_test.go). The made-up game can't build a
// map, so the setup's builder is replaced: everything around it is the real one (the check by mapc, both copies' setups
// and their records, This PC's server).

// setupMapBuild is internal/setup's builder of a maps folder's archive.
//
//go:linkname setupMapBuild dawngate/server/internal/setup.mapBuild
var setupMapBuild func(*mapc.Map, mapc.Inputs, mapc.MeshSource, []mapc.Other) ([]byte, *mapc.Report, error)

// madeUpMap is an archive that differs with the map's file.
func madeUpMap(m *mapc.Map, _ mapc.Inputs, _ mapc.MeshSource, _ []mapc.Other) ([]byte, *mapc.Report, error) {
	b, err := json.Marshal(m)
	if err != nil || strings.Contains(string(b), "Unbuildable") {
		return nil, nil, fmt.Errorf("the ground has no height at its middle")
	}
	return snap.Pack([]snap.File{{Name: "made-up-" + m.Name + ".txt", Data: []byte(fmt.Sprintf("%x", sha256.Sum256(b)))}}), nil, nil
}

// installedMaps are the maps' archives in a copy, by the map's name.
func installedMaps(copy string) map[string]string {
	out := map[string]string{}
	all, _ := filepath.Glob(filepath.Join(copy, "game", "Data", "zz_CM_*.snap"))
	for _, p := range all {
		b, _ := os.ReadFile(p)
		out[strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "zz_"), ".snap")] = fmt.Sprintf("%x", sha256.Sum256(b))[:16]
	}
	return out
}

func (r *modTestRig) putMaps() {
	build := setupMapBuild
	r.t.Cleanup(func() { setupMapBuild = build })
	setupMapBuild = madeUpMap
	r.saved = "CM_Ring"
	for _, n := range []string{"CM_Ring", "CM_Grove"} {
		copyTree(r.t, testmaps.Pkg(n), filepath.Join(MapsDir(r.dir), n))
	}
}

// saveMap changes a map's file as the editor's Save does, by its description.
func (r *modTestRig) saveMap(name, display string) {
	r.t.Helper()
	p := filepath.Join(MapsDir(r.dir), name, mapc.FileName)
	var doc map[string]any
	b, err := os.ReadFile(p)
	if err == nil {
		err = json.Unmarshal(b, &doc)
	}
	if err != nil {
		r.t.Fatal(err)
	}
	doc["display"] = display
	b, _ = json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

// editors: how often the editor's window came forward, and the game it brought there last.
func (r *modTestRig) editors() (focus, front int) {
	w := r.lastEditor()
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.focus, w.front
}

// The saved map on This PC, with the player's own mods; Test again; a map with an error; and all is as before.
func TestMapTest(t *testing.T) {
	lockAddresses(t)
	r := newTestRig(t, extensionByID(mapEditorID))
	c := r.start()
	r.before(c)
	var db string
	c.out.when("the test's server plays with a copy", func() { db = dbBytes(t, r.l) }) // no server has it open now
	if code, raw := c.edit("GET", "/api/state", "", nil); code != 200 || !strings.Contains(raw, `"test":{"enabled":true,"reason":""}`) {
		t.Fatalf("the editor's state: %d %s", code, raw)
	}
	c.test("{}")
	r.game(2)
	st := c.waitState(launcherInGame)
	if !strings.Contains(st.Message, "This PC (testing ") || !strings.HasSuffix(st.Message, " as kara") {
		t.Errorf("the launcher while a test runs: %q", st.Message)
	}
	if s := c.status(); s.Phase != modedit.StepRunning || !s.Running || s.Pct != 100 || s.Pkg != "CM_Ring" ||
		s.Text != "The game is running: PLAY, then PRACTICE plays your map" {
		t.Errorf("the test's status: %+v", s)
	}
	copies := func(n int) (game, host, mods, hostMods map[string]string) {
		r.mu.Lock()
		defer r.mu.Unlock()
		return r.maps[n-1], r.inPC[n-1], r.inCopy[n-1], r.inHost[n-1]
	}
	game, host, mods, hostMods := copies(2)
	if len(game) != 2 || game["CM_Ring"] == "" || game["CM_Ring"] != host["CM_Ring"] || game["CM_Grove"] != host["CM_Grove"] {
		t.Errorf("the maps in the test: the game's %v, the match host's %v", game, host)
	}
	if len(mods) != 1 || mods["tm_own"] == "" || len(hostMods) != 2 { // as in a normal Play
		t.Errorf("the mods in a map's test: the game's %v, the match host's %v", mods, hostMods)
	}
	if focus, front := r.editors(); front != r.game(2).ID() || focus != 0 {
		t.Errorf("the editor's window at the game's start: %d %d", front, focus)
	}
	c.gameLogin()
	if code, raw := c.call("POST", "/api/play", "{}", nil); code != 409 {
		t.Errorf("a Play while a test runs: %d %s", code, raw)
	}
	// the game ends with a result: in the copy
	dir := testDir(r.l.Root, mapEditorID)
	if dir != filepath.Join(r.l.Root, "editor", "test") {
		t.Errorf("the test's folder: %s", dir)
	}
	st2, err := store.Open(filepath.Join(dir, "data", store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := st2.InsertMatch(store.Match{GameID: 1, Kind: "practice", Mode: "practice", Level: "CM_Ring", Winner: 1,
		Started: now, Ended: now, Seats: []store.MatchSeat{{Seat: 0, Bot: true, Team: 1}}}); err != nil {
		t.Fatal(err)
	}
	st2.Close()

	// Test again while the game runs: it is closed and the saved map starts anew, one run for the player
	r.saveMap("CM_Ring", "Another Ring")
	seen := map[string]bool{}
	c.test("{}")
	for deadline := time.Now().Add(60 * time.Second); r.gameCount() < 3; time.Sleep(time.Millisecond) {
		s := c.status()
		seen[s.Text] = true
		if !s.Running || s.Stopped || s.Error != "" || s.Phase == modedit.StepEnding {
			t.Fatalf("between the two games: %+v", s)
		}
		if time.Now().After(deadline) {
			t.Fatal("no second game")
		}
	}
	c.waitState(launcherInGame)
	if !seen[textClosing] || !seen["Preparing the game"] {
		t.Errorf("the page's texts between the two games: %v", seen)
	}
	if focus, front := r.editors(); focus != 0 || front != r.game(3).ID() {
		t.Errorf("the editor came forward between the two games: %d %d", focus, front)
	}
	again, host, _, _ := copies(3)
	if again["CM_Ring"] == game["CM_Ring"] || again["CM_Ring"] != host["CM_Ring"] {
		t.Errorf("the map after Test again: %v, before %v", again, game)
	}
	c.gameLogin()

	// a saved map with an error: nothing starts, and the running game stays
	r.saveMap("CM_Ring", "")
	var refused struct{ Error string }
	if code, raw := c.edit("POST", "/api/test/CM_Ring", "{}", &refused); code != 409 || !strings.HasPrefix(refused.Error, "The map has an error: ") {
		t.Errorf("a map with an error: %d %s", code, raw)
	}
	if s := c.status(); !s.Running || r.gameCount() != 3 || c.state().State != launcherInGame {
		t.Errorf("after a refused Test again: %+v, %d games", s, r.gameCount())
	}
	r.saveMap("CM_Ring", "Another Ring")
	r.game(3).end(0)
	if s := c.over(); s.Error != "" || s.Stopped || s.Phase != modedit.StepDone {
		t.Errorf("the test's end: %+v", s)
	}
	if focus, _ := r.editors(); focus != 1 {
		t.Errorf("the editor came forward %d times after the game", focus)
	}
	if got := dbBytes(t, r.l); db == "" || got != db {
		t.Errorf("the player's accounts after a test with a finished game:\n%sbefore:\n%s", got, db)
	}
	want := r.kept()
	c.play()
	if r.kept() != want || fileExists(dir) {
		t.Error("a test left something")
	}
	c.quit()
}

// Test again that is stopped, quit or cut off while the last game closes.
func TestMapTestAgainEnds(t *testing.T) {
	lockAddresses(t)
	r := newTestRig(t, extensionByID(mapEditorID))
	c := r.start()
	check := r.before(c)
	begin := func(how func()) {
		t.Helper()
		c.test("{}")
		c.waitState(launcherInGame)
		c.out.when("CM_Ring again: closing the game", func() { go how(); time.Sleep(30 * time.Millisecond) })
		c.test("{}")
	}
	stopped := make(chan string, 1)
	begin(func() {
		code, raw := c.edit("POST", "/api/test-stop", "", nil)
		stopped <- fmt.Sprint(code, " ", raw)
	})
	if got := <-stopped; !strings.HasPrefix(got, "200 ") {
		t.Errorf("Stop: %s", got)
	}
	if s := c.over(); !s.Stopped || s.Error != "" || r.gameCount() != 2 {
		t.Errorf("Stop during Test again: %+v, %d games", s, r.gameCount())
	}
	check()
	c.play()
	begin(func() { c.call("POST", "/api/quit", "{}", nil) })
	r.lastEditor().shut()
	c.ended()
	if n := r.gameCount(); n != 4 {
		t.Errorf("Quit during Test again: %d games", n)
	}
	check()
	c = r.start()
	c.waitState(launcherMain)
	c.play()
	c.quit()
}

// Another map that can't be built is left out of a test (named in the log); the tested one that can't be built says why.
func TestMapTestBrokenNeighbours(t *testing.T) {
	lockAddresses(t)
	r := newTestRig(t, extensionByID(mapEditorID))
	c := r.start()
	r.before(c)
	r.saveMap("CM_Grove", "Unbuildable")
	c.test("{}")
	r.game(2)
	c.waitState(launcherInGame)
	r.game(2).end(0)
	if s := c.over(); s.Error != "" {
		t.Errorf("a broken neighbour: %+v", s)
	}
	if !strings.Contains(c.out.String(), "the test runs without the map CM_Grove: left out: its build fails: the ground has no height") {
		t.Error("the log doesn't name the neighbour")
	}
	r.saveMap("CM_Ring", "Unbuildable")
	c.test("{}")
	if s := c.over(); s.Error != "Building your map didn't work. The map couldn't be built into the game: the ground has no height at its middle. "+
		"Then press Test again." || r.gameCount() != 2 {
		t.Errorf("the tested map: %q", s.Error)
	}
	c.quit()
}

// The map editor as the Game of its backend: refusals, and that a Test belongs to one editor.
func TestMapTestRefusals(t *testing.T) {
	r, pc := newFakeTestRig(t)
	maps, mods := mapGame{r.app}, modGame{r.app}
	req := mapedit.TestRequest{Pkg: "CM_Ring", Map: "CM_Ring", Title: "The Ring"}
	want := func(text string) {
		t.Helper()
		if got := maps.Refusal(); !strings.Contains(got, text) || text == "" && got != "" || got != "" && got != mods.Refusal() {
			t.Errorf("refusal %q, want %q as the mod editor says it (%q)", got, text, mods.Refusal())
		}
		if text != "" {
			if err := maps.Test(req); err == nil || err.Error() != maps.Refusal() {
				t.Errorf("a start with %q: %v", text, err)
			}
		}
	}
	want("Log in to This PC in the launcher first")
	if err := r.app.Login(ThisPCTag, "kara", "", false); err != nil {
		t.Fatal(err)
	}
	want("")
	game := r.play("made-up")
	want("A game is running")
	game.end(0)
	r.waitState(launcherMain)

	// a mod's test: not the map editor's to see or stop, and none beside it
	if err := mods.Start(fakeRequest()); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	want(textRunning)
	if maps.Status() != nil || maps.Stop(false) != mapedit.ErrNoTest {
		t.Error("the map editor sees or stops the mod editor's test")
	}
	mods.Stop()
	eventually(t, "the mod's test's end", func() bool { return !mods.Status().Running })
	r.waitState(launcherMain)

	// and the other way round; for the map editor itself its running test is no hindrance (Test again)
	if err := maps.Test(req); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	eventually(t, "the running step", func() bool { return maps.Refusal() == "" })
	if mods.Refusal() != textRunning || mods.Start(fakeRequest()) == nil || mods.Stop() == nil {
		t.Errorf("the mod editor beside a map's test: %q", mods.Refusal())
	}
	if st := mods.Status(); st.Running || !st.Stopped {
		t.Errorf("the mod editor's own last test: %+v", st)
	}
	pc.mu.Lock()
	if pc.test == nil || pc.test.level != "CM_Ring" || !pc.test.isMap() {
		t.Errorf("the server's test: %+v", pc.test)
	}
	pc.stopErr = errServerStays // This PC's server doesn't end: a Test again can't follow
	pc.mu.Unlock()
	if err := maps.Test(req); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the end", func() bool { return !maps.Status().Running })
	r.waitState(launcherMain)
	if s := maps.Status(); s.Error == "" || s.Stopped {
		t.Errorf("Test again with a server that stays: %+v", s)
	}
	if pc.test != nil {
		t.Errorf("the server's test stays: %+v", pc.test)
	}
}

// This PC's server with a map's test: its flags, after the folder's own server_flags, and none of it afterwards.
func TestThisPCMapTest(t *testing.T) {
	pc := newThisPC(IO{}, setup.Layout{Root: t.TempDir()}, thisPCFront, "host", Config{"custom_maps": "MM_Map_v3", "server_flags": "--map=SM_Map_v5"},
		&Bookmarks{}, false, true)
	plain := strings.Join(pc.flags(), " ")
	pc.SetTest(&serverTest{id: "CM_Ring", level: "CM_Ring", data: "D"})
	f := strings.Join(pc.flags(), " ")
	if !strings.Contains(f, " --map=CM_Ring --custom-maps=CM_Ring,MM_Map_v3 --data=D ") ||
		strings.LastIndex(f, "--map=CM_Ring") < strings.LastIndex(f, "--map=SM_Map_v5") ||
		strings.Contains(f, "--test-mod") || strings.Contains(f, "--custom-mods=none") || !strings.Contains(f, "--data=D --discord-webhook= ") {
		t.Errorf("a map's test: %s", f)
	}
	pc.SetTest(nil)
	if got := strings.Join(pc.flags(), " "); got != plain {
		t.Errorf("the flags after it: %s, before %s", got, plain)
	}
}
