package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/mapedit"
	"dawngate/server/internal/modedit"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
)

// The map editor's Test (MAPLAUNCH1): the Test of modtest.go with the saved map in place of a mod. Every game of This
// PC's server is played on it (--map, PRACTICE too), and it is in the player copy whatever the launcher's switches say;
// the player's own mods and skins are as in a normal Play. Another map of the maps folder that can't be built is left
// out of the two copies instead of ending the test (setup.Setup.SkipFailedMaps), with a line in the log.
//
// Test again while the test's game runs: that game is closed, everything is put back and the saved map starts anew, one
// run for the player: the page has the new Test's status from the start.

// mapGame is the launcher as the map editor's Game.
type mapGame struct{ a *launcherApp }

func (g mapGame) Refusal() string {
	if g.a.mapTestAgain() != nil {
		return ""
	}
	return g.a.testRefusal()
}

func (g mapGame) Test(req mapedit.TestRequest) error { return g.a.startMapTest(req) }

func (g mapGame) Stop(force bool) error {
	if g.a.stopTest(mapEditorID, force) != nil {
		return mapedit.ErrNoTest
	}
	return nil
}

func (g mapGame) Status() *mapedit.TestStatus {
	v := g.a.testView(mapEditorID)
	if v == nil {
		return nil
	}
	if v.running && v.step == modedit.StepRunning {
		v.text = "The game is running: PLAY, then PRACTICE plays your map"
	}
	return &mapedit.TestStatus{Name: v.id, Pkg: v.pkg, Map: v.id, Phase: v.step, Text: v.text, Note: v.note, Pct: v.pct,
		Running: v.running, Started: v.started, Stopped: v.stopped, Error: v.err, Lines: v.lines}
}

// mapTestAgain is the map editor's Test whose game runs, which a new one may close (nil: none).
func (a *launcherApp) mapTestAgain() *editorTest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mapTestRunning()
}

// mapTestRunning is mapTestAgain for a caller that holds a.mu.
func (a *launcherApp) mapTestRunning() *editorTest {
	t := a.test
	if t == nil || t.editor != mapEditorID || t.status.step != modedit.StepRunning || t.stop || a.g == nil || a.state != launcherInGame {
		return nil
	}
	return t
}

// startMapTest starts a Test of a saved map, which passed its check. An error is a refusal: nothing was changed.
func (a *launcherApp) startMapTest(req mapedit.TestRequest) error {
	if a.game.test == nil {
		return errors.New(a.testRefusal())
	}
	t := a.game.test.newTest(mapEditorID, req.Map, req.Title, "your map", req.Map)
	t.pkg = req.Pkg
	a.mu.Lock()
	last, g := a.mapTestRunning(), a.g
	if last != nil {
		last.next, last.stop = t, true
		t.waiting = true
		a.test, a.tests[mapEditorID] = t, t
		a.closeAsked = true
	}
	a.mu.Unlock()
	if last != nil {
		a.logf("test %s again: closing the game (pid %d), which has the version before", t.id, g.ID())
		go a.game.closeGame(g, false)
		return nil
	}
	if why := a.testRefusal(); why != "" {
		return errors.New(why)
	}
	return a.play(t)
}

// playNext starts the Test that waited for the last one's end (Test again), or ends it when it can't start any more.
func (a *launcherApp) playNext(t *editorTest) {
	a.mu.Lock()
	stopped := t.stop
	a.mu.Unlock()
	err := errPlayCancelled
	if !stopped {
		err = a.play(t)
	}
	if err == nil {
		return
	}
	a.mu.Lock()
	quitting := a.state == launcherQuitting
	if !quitting {
		a.state, a.message = launcherMain, ""
	}
	if !stopped && !quitting {
		t.status.err = err.Error()
	}
	a.testDone(t)
	gone := a.quitAfter
	a.mu.Unlock()
	a.logf("test %s didn't start again: %v", t.id, err)
	if gone && len(a.openEditors()) == 0 { // nobody is left to see the page
		a.Quit("the window was closed and the test didn't start again")
		return
	}
	a.wakeProbe()
}

// isMap: a Test of the map editor's.
func (t *serverTest) isMap() bool { return t.mods == "" }

// mapBuilt says what a setup made of a map in a copy: the SHA-256 of its archive there, or the setup's own words for
// why it isn't in it.
func mapBuilt(s *setup.Setup, where, copy, name string) (version, why string) {
	l, ok := s.MapLine(where, name)
	switch {
	case !ok:
		return "", "the maps folder has no such map"
	case l.Status != setup.OK && l.Status != setup.Done:
		return "", l.Detail
	}
	f, err := os.Open(filepath.Join(copy, "game", "Data", mapc.File(name)))
	if err != nil {
		return "", err.Error()
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err.Error()
	}
	return hex.EncodeToString(h.Sum(nil))[:16], ""
}

// sayLeftMaps names the other maps of the folder that a test's setup left out because they couldn't be built.
func (p *thisPC) sayLeftMaps(s *setup.Setup, tested string) {
	for _, m := range s.FolderMaps() {
		if l, ok := s.MapLine("host", m.Map.Name); ok && l.Status == setup.Skipped && !strings.EqualFold(m.Map.Name, tested) {
			p.say("the test runs without the map %s: %s", m.Map.Name, cleanLine(l.Detail))
		}
	}
}

// mapLeftText is a setup's reason for the tested map's absence for the player.
func mapLeftText(why string) string {
	why = strings.TrimPrefix(strings.TrimPrefix(cleanLine(why), "left out: "), "its build fails: ")
	return fmt.Sprintf("The map couldn't be built into the game: %s.", strings.TrimRight(capText(why, 300), "."))
}
