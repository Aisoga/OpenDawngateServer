package mapedit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/mapdist"
)

// fakeGame is a Game that records its requests and says it runs until Stop.
type fakeGame struct {
	mu      sync.Mutex
	refusal string
	reqs    []TestRequest
	st      *TestStatus
	forced  bool
}

func (g *fakeGame) Refusal() string { g.mu.Lock(); defer g.mu.Unlock(); return g.refusal }

func (g *fakeGame) Test(req TestRequest) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.refusal != "" {
		return errors.New(g.refusal)
	}
	g.reqs = append(g.reqs, req)
	g.st = &TestStatus{Name: "fake_" + req.Map, Pkg: req.Pkg, Map: req.Map, Phase: "building", Text: "Building your map", Pct: -1,
		Running: true, Started: time.Now(), Lines: []string{"checked", "the game starts"}}
	return nil
}

func (g *fakeGame) Stop(force bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.st == nil || !g.st.Running {
		return ErrNoTest
	}
	g.st.Running, g.st.Stopped, g.st.Phase, g.forced = false, true, "done", force
	return nil
}

func (g *fakeGame) Status() *TestStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.st == nil {
		return nil
	}
	cp := *g.st
	return &cp
}

func (g *fakeGame) count() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.reqs) }

// TestTestGame: Test hands the checked package to the Game (its folder, the map's names, the page's options as they
// came), and Stop, the state and the Game's refusal reach the page.
func TestTestGame(t *testing.T) {
	e := newEnv(t, false)
	g := &fakeGame{}
	c := e.c
	c.Game = g
	e = serve(t, c, e.maps)

	type stateReply struct {
		Test struct {
			Enabled bool
			Reason  string
		}
	}
	var st stateReply
	if code := e.call("GET", "/api/state", nil, &st); code != 200 || !st.Test.Enabled || st.Test.Reason != "" {
		t.Fatalf("state: %d %+v", code, st)
	}
	var none struct{ Test *TestStatus }
	if e.call("GET", "/api/test", nil, &none); none.Test != nil {
		t.Errorf("before a Test: %+v", none.Test)
	}
	if code := e.call("POST", "/api/test/CM_Ring", `[1, 2]`, nil); code != 400 {
		t.Errorf("options not an object: %d, want 400", code)
	}
	if code := e.call("POST", "/api/test-stop", nil, nil); code != 409 {
		t.Errorf("stop before a Test: %d, want 409", code)
	}
	var started struct {
		OK   bool
		Test TestStatus
	}
	if code := e.call("POST", "/api/test/CM_Ring", `{"seconds": 30, "x": [1]}`, &started); code != 200 || !started.OK ||
		started.Test.Map != "CM_Ring" || !started.Test.Running || started.Test.Text != "Building your map" || started.Test.Pct != -1 {
		t.Fatalf("test: %d %+v", code, started)
	}
	r := g.reqs[0]
	if r.Pkg != "CM_Ring" || r.Map != "CM_Ring" || r.Title == "" || r.Title == "CM_Ring" || r.Dir != filepath.Join(e.maps, "CM_Ring") ||
		string(r.Options) != `{"seconds": 30, "x": [1]}` {
		t.Errorf("the request %+v", r)
	}
	var ts struct {
		Test TestStatus
		Tail []string
	}
	if e.call("GET", "/api/test", nil, &ts); ts.Test.Phase != "building" || len(ts.Tail) != 2 {
		t.Errorf("status: %+v", ts)
	}
	if code := e.call("POST", "/api/test-stop?force=1", nil, nil); code != 200 || !g.forced {
		t.Errorf("stop: %d forced %v", code, g.forced)
	}
	if e.call("GET", "/api/test", nil, &ts); ts.Test.Running || !ts.Test.Stopped {
		t.Errorf("after Stop: %+v", ts)
	}

	// something is in the way: the state says it, and a Test is refused with it
	g.mu.Lock()
	g.refusal = "A game is running."
	g.mu.Unlock()
	var refused struct{ Error string }
	if e.call("GET", "/api/state", nil, &st); st.Test.Enabled || st.Test.Reason != "A game is running." {
		t.Errorf("the state: %+v", st)
	}
	if code := e.call("POST", "/api/test/CM_Ring", nil, &refused); code != 409 || refused.Error != "A game is running." || g.count() != 1 {
		t.Errorf("a Test in the way: %d %q", code, refused.Error)
	}
	g.mu.Lock()
	g.refusal = ""
	g.mu.Unlock()

	// a saved package with an error starts nothing and says which, in a sentence
	p := filepath.Join(e.maps, "CM_Ring", "map.json")
	b, _ := os.ReadFile(p)
	for text, want := range map[string]string{
		strings.Replace(string(b), `"tag": "ring"`, `"tag": "Ring!"`, 1): "The map has an error: ",
		`{"format": 1, "name": "CM_Ring", "nonsense": 1}`:                "The map has an error: ",
		`{"format": 1}`: "The map has no name that the game can use. ",
		`{`:             "The map has no name that the game can use. ",
	} {
		os.WriteFile(p, []byte(text), 0o644)
		code := e.call("POST", "/api/test/CM_Ring", nil, &refused)
		if code != 409 || !strings.HasPrefix(refused.Error, want) || !strings.HasSuffix(refused.Error, ". Fix it and save, then press Test again.") &&
			!strings.HasSuffix(refused.Error, "use. Fix it and save, then press Test again.") || g.count() != 1 {
			t.Errorf("%.60s: %d %q, %d tests", text, code, refused.Error, g.count())
		}
		t.Logf("the player reads: %s", refused.Error)
	}
}

// slowMapc makes the test binary a mapc that says it runs and takes a minute (TestMain): a check that is ended.
const slowMapc = "slow-mapc"

// TestTestWhileChecking: while a Test's map is checked a second Test is refused; Stop, the page's end and the Server's
// end the check, its process with it, and no game was started.
func TestTestWhileChecking(t *testing.T) {
	e := newEnv(t, false)
	g := &fakeGame{}
	c := e.c
	c.Game, c.MapcArgs, c.Work = g, []string{slowMapc}, ""
	started := filepath.Join(t.TempDir(), "started")
	t.Setenv("MAPEDIT_SLOW_STARTED", started)
	s, err := NewServer(c)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	defer srv.Close()
	e.srv = srv
	begin := func(ctx context.Context) chan string {
		t.Helper()
		os.Remove(started)
		answer := make(chan string, 1)
		go func() {
			req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/api/test/CM_Ring", nil)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				answer <- "no answer"
				return
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			answer <- fmt.Sprint(res.StatusCode, " ", string(b))
		}()
		waitUntil(t, "the check's process", func() bool { return isFile(started) })
		return answer
	}
	idle := func() bool { s.testing.mu.Lock(); defer s.testing.mu.Unlock(); return s.testing.cancel == nil }

	answer := begin(context.Background())
	var a struct{ Error string }
	if code := e.call("POST", "/api/test/CM_Ring", nil, &a); code != 409 || a.Error != textChecking {
		t.Errorf("a second Test: %d %q", code, a.Error)
	}
	if code := e.call("POST", "/api/test-stop", nil, nil); code != 200 {
		t.Errorf("Stop: %d", code)
	}
	if got := <-answer; !strings.HasPrefix(got, "409 ") || !strings.Contains(got, textTestStopped) {
		t.Errorf("the stopped one: %s", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	answer = begin(ctx)
	cancel() // the window closed
	<-answer
	waitUntil(t, "the check's end", idle)
	answer = begin(context.Background())
	if err := s.Close(); err != nil { // the editor's end; its scratch folder goes
		t.Errorf("Close: %v", err)
	}
	<-answer
	if _, err := os.Stat(s.c.Work); !os.IsNotExist(err) {
		t.Errorf("the scratch folder stays: %v", err)
	}
	if code := e.call("GET", "/api/state", nil, nil); code != 503 {
		t.Errorf("after Close: %d", code)
	}
	if g.count() != 0 {
		t.Errorf("%d games started", g.count())
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// TestPagesLayout: the editor's folder is what the zip unpacks and what a checkout has: web\, templates\ and
// editor.json. The layout up to 0.3 (the page's files beside editor.json) isn't read any more.
func TestPagesLayout(t *testing.T) {
	dir := testPages(t, API)
	p, err := LoadPages(dir)
	if err != nil || p.Web != filepath.Join(dir, "web") || p.Templates != filepath.Join(dir, "templates") || p.Manifest.Version != "0.1.0-test" {
		t.Errorf("the editor's folder: %+v %v", p, err)
	}
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, "index.html"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(old, ManifestFile), []byte(`{"version": "0.3.0", "api": 3}`), 0o644)
	bare := testPages(t, API)
	os.Remove(filepath.Join(bare, ManifestFile))
	broken := testPages(t, API)
	os.WriteFile(filepath.Join(broken, ManifestFile), []byte("{"), 0o644)
	for _, bad := range []struct{ dir, want string }{
		{"", "no folder"},
		{t.TempDir(), "index.html"},
		{old, "index.html"},
		{filepath.Join(dir, "web"), "index.html"},
		{bare, ManifestFile},
		{broken, ManifestFile},
	} {
		if _, err := LoadPages(bad.dir); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("LoadPages(%q): %v, want %q", bad.dir, err, bad.want)
		}
	}
}

// TestPageVersion: a page made for another API is refused, naming both versions: PageError for the program that
// serves it, and /api/state's pageError.
func TestPageVersion(t *testing.T) {
	e := newEnv(t, false)
	c := e.c
	c.Pages = testPages(t, API+1)
	s, err := NewServer(c)
	if err != nil {
		t.Fatal(err)
	}
	var ve *VersionError
	if err := s.PageError(); !errors.As(err, &ve) || ve.Page.API != API+1 || ve.Backend != API ||
		!strings.Contains(err.Error(), "version 0.1.0-test") || !strings.Contains(err.Error(), fmt.Sprintf("interface %d", API+1)) ||
		!strings.Contains(err.Error(), fmt.Sprintf("interface %d", API)) {
		t.Fatalf("PageError: %v", err)
	}
	e = serve(t, c, e.maps)
	var st struct{ PageError string }
	if e.call("GET", "/api/state", nil, &st); !strings.Contains(st.PageError, fmt.Sprintf("interface %d", API+1)) {
		t.Errorf("state's pageError %q", st.PageError)
	}
	c.Pages = ""
	if s, err := NewServer(c); err != nil || s.PageError() == nil {
		t.Errorf("no page folder: %v %v", err, s.PageError())
	}
}

// TestNewFromTemplates: New from template takes the page's templates as well as the maps folder's packages.
func TestNewFromTemplates(t *testing.T) {
	e := newEnv(t, false)
	var res struct {
		OK    bool
		Pkg   string
		Error string
	}
	q := map[string]string{"template": "CM_Grove", "source": "templates", "name": "CM_Mine", "display": "Mine", "tag": "mine"}
	if code := e.call("POST", "/api/new", q, &res); code != 200 || !res.OK {
		t.Fatalf("new from the templates: %d %+v", code, res)
	}
	doc, _, _ := e.open("CM_Mine")
	if doc["name"] != "CM_Mine" || doc["tag"] != "mine" {
		t.Errorf("the copy: %v %v", doc["name"], doc["tag"])
	}
	if r := e.check("CM_Mine", doc); !r.Report.OK {
		t.Errorf("the copy fails: %+v", r.Report.Findings)
	}
	q = map[string]string{"template": "CM_Grove", "name": "CM_Mine2"} // not in the maps folder
	if code := e.call("POST", "/api/new", q, nil); code != 404 {
		t.Errorf("a template from the maps folder that isn't there: %d", code)
	}
	q["source"] = "elsewhere"
	if code := e.call("POST", "/api/new", q, nil); code != 400 {
		t.Errorf("another source: %d", code)
	}
}

// TestDeliveredReadOnly: a package map delivery put into the maps folder (delivered.txt) opens read-only, saying
// where it came from; Save refuses it; Save as my own copy (newMap with it as the template, keepAdded) makes a
// package without the marker that saves, with the pictures added to the delivered one in this run.
func TestDeliveredReadOnly(t *testing.T) {
	e := newEnv(t, false)
	dir := filepath.Join(e.maps, "CM_Ring")
	marker := "This map package was downloaded by Start-Client from the server Test Server (127.0.0.1:42128) on 2026-10-31 12:00 UTC.\nmap CM_Ring\n"
	if err := os.WriteFile(filepath.Join(dir, mapdist.MarkerFile), []byte(marker), 0o644); err != nil {
		t.Fatal(err)
	}
	var m struct {
		Text, Sha256 string
		Delivered    *struct{ Server, Why string }
	}
	if code := e.call("GET", "/api/map/CM_Ring", nil, &m); code != 200 || m.Delivered == nil ||
		m.Delivered.Server != "Test Server (127.0.0.1:42128)" || !strings.Contains(m.Delivered.Why, "Save as my own copy") {
		t.Fatalf("open: %d %+v", code, m.Delivered)
	}
	var st struct{ Maps []mapInfo }
	if e.call("GET", "/api/state", nil, &st); len(st.Maps) != 1 || !st.Maps[0].Delivered {
		t.Errorf("state: %+v", st.Maps)
	}
	orig, _ := os.ReadFile(filepath.Join(dir, "map.json"))
	var doc map[string]any
	json.Unmarshal([]byte(m.Text), &doc)
	doc["display"] = "Edited"
	var sv struct {
		OK        bool
		Delivered bool
		Error     string
	}
	if code := e.call("POST", "/api/save/CM_Ring?force=1", doc, &sv); code != http.StatusForbidden || sv.OK ||
		!sv.Delivered || !strings.Contains(sv.Error, "map delivery") {
		t.Errorf("save: %d %+v", code, sv)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "map.json")); string(b) != string(orig) {
		t.Error("the delivered package was written")
	}
	// a picture added to it in this run goes with Save as my own copy
	var a struct{ File string }
	if e.call("POST", "/api/asset/CM_Ring?name=ground/moss.png", grey(t, 32, 100), &a); a.File != "ground/moss.png" {
		t.Fatalf("added %q", a.File)
	}
	q := map[string]any{"template": "CM_Ring", "name": "CM_MyRing", "display": "My Ring", "tag": "myring", "keepAdded": true}
	if code := e.call("POST", "/api/new", q, nil); code != 200 {
		t.Fatalf("save as my own copy: %d", code)
	}
	if _, err := os.Stat(filepath.Join(e.maps, "CM_MyRing", mapdist.MarkerFile)); err == nil {
		t.Error("the copy has the marker")
	}
	cdoc, _, sha := e.open("CM_MyRing")
	for _, k := range []string{"name", "display", "tag", "prefix"} {
		if v, ok := cdoc[k]; ok {
			doc[k] = v
		}
	}
	doc["display"] = "Edited"
	gr, _ := doc["ground"].(map[string]any)
	if gr == nil {
		gr = map[string]any{}
		doc["ground"] = gr
	}
	gr["picture"] = []any{"ground/moss.png"}
	if code := e.call("POST", "/api/save/CM_MyRing?base="+sha, doc, &sv); code != 200 || !sv.OK {
		t.Fatalf("save the copy: %d %+v", code, sv)
	}
	if _, err := os.Stat(filepath.Join(e.maps, "CM_MyRing", "ground", "moss.png")); err != nil {
		t.Errorf("the added picture didn't go with the copy: %v", err)
	}
}
