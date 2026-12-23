package modedit

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"time"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// Test (MODED6): the saved mod, played in a practice game on this PC by the program that serves the page (Config.Test:
// Start-Client's launcher). The backend checks the request and the mod, before anything is changed; the Game does the
// rest and says how far it is.

// Game starts a Test: the launcher's (internal/launcher/modtest.go), or a test's fake.
type Game interface {
	// Refusal is why no Test can start now, in a sentence for the player ("": one can).
	Refusal() string
	// Start starts a Test and returns at once; an error is a sentence for the player, and nothing was changed.
	Start(TestRequest) error
	// Stop ends the running Test; an error when none runs.
	Stop() error
	// Status is the last Test's (nil: none yet).
	Status() *TestStatus
}

// TestRequest is one Test.
type TestRequest struct {
	ID, Title string
	Mod       *modc.Mod // the mod as it will be played (its Dir is gone by now)
	// Make writes the mod, with the Test's own level and vim, into a new mods folder below dir that holds nothing else,
	// and gives that folder.
	Make func(dir string) (mods string, err error)
}

// A Test's steps.
const (
	StepBuilding  = "building"
	StepPreparing = "preparing"
	StepStarting  = "starting"
	StepRunning   = "running"
	StepEnding    = "ending" // stopped or failed: what it changed is put back
	StepDone      = "done"
)

// TestStatus is GET /api/test's "test".
type TestStatus struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Step    string    `json:"step"`
	Text    string    `json:"text"`           // the step for the page
	Note    string    `json:"note,omitempty"` // more about it (the first setup of the match host)
	Pct     int       `json:"pct"`            // of this step, 0 to 100; -1: not known
	Running bool      `json:"running"`        // false: over, the dialog can go
	Stopped bool      `json:"stopped,omitempty"`
	Error   string    `json:"error,omitempty"` // why it ended ("": the game was quit, or the player stopped it)
	Started time.Time `json:"started"`
}

const noTest = "Test starts the game from the launcher: open the mod editor there."

func refuseTest(why string) error { return refuse(409, "test", "%s", why) }

// testState is the state's "test".
type testState struct {
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason,omitempty"` // why not now
}

func (s *Server) testState() testState {
	why := noTest
	if s.c.Test != nil {
		why = s.c.Test.Refusal()
	}
	return testState{why == "", why}
}

// startTest is POST /api/test/{id}: the mod as it is on the disk (the page saves first).
func (s *Server) startTest(r *http.Request) (any, error) {
	q, err := body[struct {
		Base  string   `json:"base"`  // the saved mod's sha256: another file on the disk is refused ("": not asked)
		Level *float64 `json:"level"` // left out: the mod's own
		Vim   *float64 `json:"vim"`
	}](r)
	if err != nil {
		return nil, err
	}
	if t := s.testState(); !t.Enabled {
		return nil, refuseTest(t.Reason)
	}
	id, file, err := s.mod(r)
	if err != nil {
		return nil, err
	}
	if err := s.own(id); err != nil {
		return nil, err
	}
	if q.Base != "" && q.Base != sum(file) {
		return nil, changedOnDisk()
	}
	if p := readProblem(file); p != "" {
		return nil, refuse(422, "unreadable", "This mod can't be played. %s", p)
	}
	doc, err := withStart(file, q.Level, q.Vim)
	if err != nil {
		return nil, err
	}
	v, err := s.comp.run(r.Context(), "", true, func(p *process) (any, error) { return s.playable(p, id, doc) })
	if err != nil {
		return nil, s.comp.failed(err)
	}
	t := v.(playable)
	if t.finding != nil {
		return nil, &mistake{refuse(422, "errors", "One thing has to be fixed before this can be played."), t.finding}
	}
	err = s.c.Test.Start(TestRequest{ID: id, Title: t.mod.Title, Mod: t.mod, Make: func(dir string) (string, error) {
		s.files.Lock()
		defer s.files.Unlock()
		made, err := (&scratch{dir: dir}).put(id, s.modDir(id), t.text)
		return filepath.Dir(made), err
	}})
	if err != nil {
		return nil, refuseTest(err.Error())
	}
	return map[string]any{"test": s.c.Test.Status()}, nil
}

// mistake is the refusal of a mod with a mistake (code "errors"): the first one goes along, so the page can go to its
// field.
type mistake struct {
	error
	finding *modc.Finding
}

func (m *mistake) Unwrap() error { return m.error }

// playable is a mod checked for a Test: its document, or the first mistake.
type playable struct {
	text    []byte
	mod     *modc.Mod
	finding *modc.Finding
}

func (s *Server) playable(p *process, id string, doc []byte) (playable, error) {
	v, err := s.vet(p, id, doc)
	if err != nil {
		return playable{}, err
	}
	dir, err := s.scratch.put(id, s.modDir(id), v.text)
	if err != nil {
		return playable{}, err
	}
	b, err := p.ask(request{Cmd: "inspect", Mod: dir})
	if err != nil {
		return playable{}, err
	}
	var in struct {
		Findings []modc.Finding `json:"findings"`
	}
	if err := json.Unmarshal(s.scratch.clean(b, id), &in); err != nil {
		return playable{}, err
	}
	for i, f := range in.Findings {
		if f.Severity == modc.Error {
			return playable{finding: &in.Findings[i]}, nil
		}
	}
	m, err := modc.Load(dir)
	return playable{text: v.text, mod: m}, err
}

// withStart is doc with the Test's own starting level and vim. A value the mod has anyway (its own, else the game's:
// level 1, 500 vim) changes nothing.
func withStart(doc []byte, level, vim *float64) ([]byte, error) {
	var own struct {
		Rules struct {
			StartLevel *float64 `json:"startLevel"`
			Gold       struct {
				Start *float64 `json:"start"`
			} `json:"gold"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(doc, &own); err != nil {
		return nil, err
	}
	orElse := func(v *float64, d float64) float64 {
		if v == nil {
			return d
		}
		return *v
	}
	whole := func(v, lo, hi float64) bool { return v == math.Trunc(v) && v >= lo && v <= hi }
	if level != nil && !whole(*level, mapc.MinStartLevel, mapc.MaxStartLevel) {
		return nil, refuse(422, "level", "Start at a level from %d to %d.", mapc.MinStartLevel, mapc.MaxStartLevel)
	}
	if vim != nil && !whole(*vim, 0, mapc.MaxStartGold) {
		return nil, refuse(422, "vim", "Start with 0 to %.0f vim, without decimals.", mapc.MaxStartGold)
	}
	var err error
	if level != nil && *level != orElse(own.Rules.StartLevel, mapc.MinStartLevel) {
		doc, err = withMember(doc, *level, "rules", "startLevel")
	}
	if err == nil && vim != nil && *vim != orElse(own.Rules.Gold.Start, 500) {
		doc, err = withMember(doc, *vim, "rules", "gold", "start")
	}
	return doc, err
}

// withMember is the object doc with the member at path set to v.
func withMember(doc []byte, v float64, path ...string) ([]byte, error) {
	if len(path) == 0 {
		return []byte(fmt.Sprintf("%.0f", v)), nil
	}
	m := map[string]json.RawMessage{}
	if len(doc) > 0 {
		if err := json.Unmarshal(doc, &m); err != nil {
			return nil, err
		}
	}
	if m == nil { // null
		m = map[string]json.RawMessage{}
	}
	in, err := withMember(m[path[0]], v, path[1:]...)
	if err != nil {
		return nil, err
	}
	m[path[0]] = in
	return json.Marshal(m)
}

func (s *Server) testStatus(*http.Request) (any, error) {
	var t *TestStatus
	if s.c.Test != nil {
		t = s.c.Test.Status()
	}
	return map[string]any{"test": t}, nil
}

func (s *Server) stopTest(*http.Request) (any, error) {
	if s.c.Test == nil {
		return nil, refuseTest(noTest)
	}
	if err := s.c.Test.Stop(); err != nil {
		return nil, refuseTest(err.Error())
	}
	return map[string]any{"test": s.c.Test.Status()}, nil
}
