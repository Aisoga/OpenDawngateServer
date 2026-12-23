package mapedit

// Test: a practice match on the saved map, played by the game of the program that serves the editor (Config.Game:
// Start-Client's launcher, internal/launcher/maptest.go). The backend checks the request (a saved package with a map
// name, the options a JSON object) and the saved package (`mapc check`), so a map with an error starts nothing; the
// Game does the rest and says how far it is. Without a Game, Test is off and /api/state says why.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Game is Test's game: Start-Client's launcher, or a test's fake.
type Game interface {
	// Refusal is why no Test can start now, in a sentence for the player ("": one can, also while this editor's own
	// test game runs: that one is closed for the new Test).
	Refusal() string
	// Test starts a Test of the saved package, which passed its check, and returns at once; an error is a sentence for
	// the player, and nothing was changed.
	Test(req TestRequest) error
	// Stop ends the running Test (force: its processes at once); an error when none runs.
	Stop(force bool) error
	// Status is the last Test's state, nil before the first.
	Status() *TestStatus
}

// TestRequest is one Test: the saved package and the page's options.
type TestRequest struct {
	Pkg     string          // the package's folder name
	Dir     string          // its folder
	Map     string          // its map.json's name (the level CM_<name>)
	Title   string          // the name players see (its map.json's display, else Map)
	Options json.RawMessage // the page's options (a JSON object), nil without: the Game's to read
}

// TestStatus is a Test's state as the page polls it (GET /api/test).
type TestStatus struct {
	Name    string    `json:"name"` // the Game's name for this Test (its log's)
	Pkg     string    `json:"pkg"`
	Map     string    `json:"map"`
	Phase   string    `json:"phase"`          // building, preparing, starting, running, ending, done
	Text    string    `json:"text"`           // the phase for the page, shown as it is
	Note    string    `json:"note,omitempty"` // more about it (the first setup of the match host)
	Pct     int       `json:"pct"`            // of this phase, 0 to 100; -1: not known
	Running bool      `json:"running"`
	Started time.Time `json:"started"`
	Stopped bool      `json:"stopped,omitempty"`
	Error   string    `json:"error,omitempty"` // a sentence for the player
	Lines   []string  `json:"-"`               // the Test's last log lines (the reply's "tail")
}

// noGame is why Test is off without a Game.
const noGame = "Test starts the game from the launcher: open the map editor there."

// The Test's refusals of this package.
const (
	textChecking    = "Your map is being checked already. Wait a moment."
	textTestStopped = "The test was stopped before it started."
	textFixMap      = "Fix it and save, then press Test again."
)

// testCheck is the check of the Test that was asked for last, while it runs: one at a time.
type testCheck struct {
	mu     sync.Mutex
	cancel context.CancelFunc // nil: none runs
}

// start begins a check, which ends with ctx or with stop; false: one runs.
func (c *testCheck) start(ctx context.Context) (context.Context, func(), bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel != nil {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(ctx)
	c.cancel = cancel
	return ctx, func() {
		c.mu.Lock()
		c.cancel = nil
		c.mu.Unlock()
		cancel()
	}, true
}

// stop ends the check that runs; false: none.
func (c *testCheck) stop() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cancel == nil {
		return false
	}
	c.cancel()
	return true
}

func (s *Server) routesTest() {
	s.handle("POST /api/test/{pkg}", s.test)
	s.handle("GET /api/test", s.testStatus)
	s.handle("POST /api/test-stop", s.testStop)
}

// testReason says why Test can't start now, or "".
func (s *Server) testReason() string {
	if s.c.Game != nil {
		return s.c.Game.Refusal()
	}
	if s.c.TestOff != "" {
		return s.c.TestOff
	}
	return noGame
}

// test starts a Test of the saved package: the answer comes when the package was checked. Until then a test-stop, the
// page's end or the Server's (Close) ends it, and nothing was started.
func (s *Server) test(w http.ResponseWriter, r *http.Request) {
	pkg, dir := s.pkgDir(w, r)
	if pkg == "" {
		return
	}
	if why := s.testReason(); why != "" {
		fail(w, http.StatusConflict, "%s", why)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	var opts json.RawMessage
	if b = bytes.TrimSpace(b); len(b) > 0 {
		var o map[string]json.RawMessage
		if err := json.Unmarshal(b, &o); err != nil {
			fail(w, http.StatusBadRequest, "options: %v", err)
			return
		}
		opts = b
	}
	name, title := mapNamesOf(dir)
	if name == "" {
		fail(w, http.StatusConflict, "The map has no name that the game can use. %s", textFixMap)
		return
	}
	ctx, done, ok := s.testing.start(r.Context())
	if !ok {
		fail(w, http.StatusConflict, "%s", textChecking)
		return
	}
	defer done()
	err = s.checkSaved(ctx, pkg, dir)
	if ctx.Err() != nil {
		fail(w, http.StatusConflict, "%s", textTestStopped)
		return
	}
	if err != nil {
		fail(w, http.StatusConflict, "%v", err)
		return
	}
	if err := s.c.Game.Test(TestRequest{Pkg: pkg, Dir: dir, Map: name, Title: title, Options: opts}); err != nil {
		fail(w, http.StatusConflict, "%v", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"ok": true, "test": s.c.Game.Status()})
}

// mapNamesOf reads a package's map name ("": it has none that is one) and the name players see.
func mapNamesOf(dir string) (name, title string) {
	var m struct{ Name, Display string }
	b, err := os.ReadFile(filepath.Join(dir, "map.json"))
	if err != nil || json.Unmarshal(b, &m) != nil || !pkgName.MatchString(m.Name) {
		return "", ""
	}
	if title = strings.TrimSpace(m.Display); title == "" {
		title = m.Name
	}
	return m.Name, title
}

// checkSaved runs `mapc check --json` on the saved package, with the copy's catalog when the editor has a copy: nil
// when it passes, else the first error in a sentence for the player.
func (s *Server) checkSaved(ctx context.Context, pkg, dir string) error {
	defer s.lock(pkg)()
	args := []string{"check", "--json"}
	if s.c.Copy != "" {
		args = append(args, "--copy", s.c.Copy)
	}
	out, code, err := s.mapcIn(ctx, 3*time.Minute, append(args, "--maps", s.c.Maps, dir)...)
	if err != nil {
		return fmt.Errorf("The map couldn't be checked (%v). Press Test again.", err)
	}
	if code == 0 {
		return nil
	}
	var rep struct {
		Findings []struct{ Rule, Severity, Message string }
	}
	if json.Unmarshal(out, &rep) == nil {
		for _, f := range rep.Findings {
			if f.Severity == "error" {
				why := strings.ReplaceAll(f.Message, filepath.Join(dir, "map.json"), "map.json")
				return fmt.Errorf("The map has an error: %s. %s", strings.TrimRight(strings.TrimSpace(why), "."), textFixMap)
			}
		}
	}
	return fmt.Errorf("The map couldn't be read. %s", textFixMap)
}

func (s *Server) testStatus(w http.ResponseWriter, r *http.Request) {
	var st *TestStatus
	if s.c.Game != nil {
		st = s.c.Game.Status()
	}
	if st == nil {
		reply(w, http.StatusOK, map[string]any{"test": nil})
		return
	}
	reply(w, http.StatusOK, map[string]any{"test": st, "tail": st.Lines})
}

// testStop ends the running Test (?force=1: its processes at once), and one whose map is still being checked.
func (s *Server) testStop(w http.ResponseWriter, r *http.Request) {
	checking := s.testing.stop()
	err := ErrNoTest
	if s.c.Game != nil {
		err = s.c.Game.Stop(r.URL.Query().Get("force") == "1")
	}
	if err != nil && !checking {
		fail(w, http.StatusConflict, "%v", err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}

// ErrNoTest is what a Game's Stop returns when no Test runs.
var ErrNoTest = errors.New("No test is running.")
