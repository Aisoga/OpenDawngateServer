package modedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeTest is a Game that starts nothing.
type fakeTest struct {
	mu      sync.Mutex
	why     string
	startEr error
	got     []TestRequest
	status  *TestStatus
}

func (g *fakeTest) Refusal() string { g.mu.Lock(); defer g.mu.Unlock(); return g.why }
func (g *fakeTest) Start(q TestRequest) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.startEr != nil {
		return g.startEr
	}
	g.got, g.status = append(g.got, q), &TestStatus{ID: q.ID, Title: q.Title, Step: StepBuilding, Text: "x", Pct: -1, Running: true}
	return nil
}
func (g *fakeTest) Stop() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.status == nil {
		return errors.New("No test is running.")
	}
	g.status.Step, g.status.Running, g.status.Stopped = StepDone, false, true
	return nil
}
func (g *fakeTest) Status() *TestStatus { g.mu.Lock(); defer g.mu.Unlock(); return g.status }

func TestTestCalls(t *testing.T) {
	r := newRig(t, "", false)
	write := func(id, doc string) string {
		p := filepath.Join(r.c.Mods, id, "mod.json")
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	doc := "{\"format\": 1, \"id\": \"tm_a\", \"title\": \"A\",\r\n  \"rules\": {\"gold\": {\"start\": 700}}}"
	p := write("tm_a", doc)
	var pic bytes.Buffer
	png.Encode(&pic, image.NewGray(image.Rect(0, 0, 64, 64)))
	card := filepath.Join(filepath.Dir(p), "card.png")
	os.WriteFile(card, pic.Bytes(), 0o644)

	// a program without a game
	if s := r.ok("/api/state", nil)["test"].(object); s["enabled"] != false || s["reason"] != noTest {
		t.Errorf("no game: %v", s)
	}
	r.refused("/api/test/tm_a", object{}, 409, "test")
	r.refused("/api/test-stop", object{}, 409, "test")
	if s := r.ok("/api/test", nil); s["test"] != nil {
		t.Errorf("no game: %v", s)
	}

	g := &fakeTest{why: "A game is running. Quit it, then press Test again."}
	r.c.Test = g
	r.start()
	r.ready()
	if s := r.ok("/api/state", nil)["test"].(object); s["enabled"] != false || s["reason"] != g.why {
		t.Errorf("refused: %v", s)
	}
	if msg := r.refused("/api/test/tm_a", object{}, 409, "test"); msg != g.why {
		t.Errorf("refused: %q", msg)
	}
	g.why = ""
	if s := r.ok("/api/state", nil)["test"].(object); s["enabled"] != true || len(s) != 1 {
		t.Errorf("ready: %v", s)
	}
	r.refused("/api/test/tm_none", object{}, 404, "gone")
	r.refused("/api/test/con", object{}, 400, "id")
	r.refused("/api/test/tm_a", object{"base": strings.Repeat("0", 64)}, 409, "changed")
	r.refused("/api/test/tm_a", object{"level": 0}, 422, "level")
	r.refused("/api/test/tm_a", object{"vim": 0.5}, 422, "vim")
	r.refused("/api/test/tm_a", object{"vim": -1}, 422, "vim")
	write("tm_noread", `{"format": 1,`)
	r.refused("/api/test/tm_noread", object{}, 422, "unreadable")
	write("tm_bad", `{"format": 1, "id": "tm_bad", "title": "B", "rules": {"startLevel": 900}}`)
	code, o := r.call("/api/test/tm_bad", object{})
	if f, _ := o["finding"].(object); code != 422 || o["code"] != "errors" || f["path"] != "rules.startLevel" {
		t.Errorf("a mistake: %d %v", code, o)
	}
	g.startEr = errors.New("This mod can only be played on its own maps.")
	r.refused("/api/test/tm_a", object{}, 409, "test")
	g.startEr = nil
	if len(g.got) != 0 {
		t.Fatalf("a refused test started: %v", g.got)
	}

	// the mod as it is played: a folder that holds nothing else, the player's own untouched
	made := func(i int) string {
		t.Helper()
		if len(g.got) != i+1 {
			t.Fatalf("%d starts, want %d", len(g.got), i+1)
		}
		dir := filepath.Join(t.TempDir(), "test")
		mods, err := g.got[i].Make(dir)
		if err != nil {
			t.Fatal(err)
		}
		if ents, _ := os.ReadDir(mods); len(ents) != 1 || ents[0].Name() != "tm_a" {
			t.Errorf("the test's mods folder %s: %v", mods, ents)
		}
		b, err := os.ReadFile(filepath.Join(mods, "tm_a", "mod.json"))
		if err != nil {
			t.Fatal(err)
		}
		if extra, _ := os.ReadFile(filepath.Join(mods, "tm_a", "card.png")); !bytes.Equal(extra, pic.Bytes()) {
			t.Errorf("the mod's other file: %q", extra)
		}
		if own, _ := os.ReadFile(p); string(own) != doc {
			t.Errorf("the saved mod changed: %q", own)
		}
		os.RemoveAll(dir)
		if own, _ := os.ReadFile(card); !bytes.Equal(own, pic.Bytes()) {
			t.Errorf("the mod's own file after the test's folder went: %q", own)
		}
		return string(b)
	}
	if s := r.ok("/api/test/tm_a", object{"level": 1, "vim": 700, "base": sum([]byte(doc))})["test"].(object); s["step"] != StepBuilding || s["running"] != true {
		t.Errorf("the start's answer: %v", s)
	}
	if got := made(0); got != doc {
		t.Errorf("a test at the mod's own values: %q", got)
	}
	r.ok("/api/test/tm_a", object{"level": 5, "vim": 500})
	var m struct{ Rules json.RawMessage }
	if json.Unmarshal([]byte(made(1)), &m); string(m.Rules) != `{"gold":{"start":500},"startLevel":5}` {
		t.Errorf("a test at level 5 with 500 vim: %s", m.Rules)
	}
	if q := g.got[1]; q.Title != "A" || q.Mod == nil || q.Mod.ID != "tm_a" {
		t.Errorf("the request: %+v", q)
	}
	if s := r.ok("/api/test-stop", object{})["test"].(object); s["running"] != false || s["stopped"] != true {
		t.Errorf("stopped: %v", s)
	}
	if s := r.ok("/api/test", nil)["test"].(object); s["step"] != StepDone || s["pct"] != -1.0 {
		t.Errorf("the status: %v", s)
	}
	r.deliver("tm_a")
	r.refused("/api/test/tm_a", object{}, 403, "server")
}

func TestWithStart(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		doc        string
		level, vim *float64
		want       string
	}{
		{`{"title": "x"}`, nil, nil, `{"title": "x"}`},
		{`{"title": "x"}`, f(1), f(500), `{"title": "x"}`},
		{`{"title": "x"}`, f(20), nil, `{"rules":{"startLevel":20},"title":"x"}`},
		{`{"rules": {"startLevel": 6}}`, f(1), f(0), `{"rules":{"gold":{"start":0},"startLevel":1}}`},
		{`{"rules": {"startLevel": 6}}`, f(6), nil, `{"rules": {"startLevel": 6}}`},
		{`{"rules": {"gold": null}}`, nil, f(20000), `{"rules":{"gold":{"start":20000}}}`},
	} {
		got, err := withStart([]byte(c.doc), c.level, c.vim)
		if err != nil || string(got) != c.want {
			t.Errorf("%s: %s %v, want %s", c.doc, got, err, c.want)
		}
	}
}
