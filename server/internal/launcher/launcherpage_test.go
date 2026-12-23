package launcher

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/moviepatch"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/tunnel"
)

// The launcher's tests (LAUNCH1): the page's guard, the state machine on a synthetic game, add/remove/trust on a real
// gateway, and Start-Client's whole launcher mode on the synthetic release.

const (
	pgServer  = "127.0.9.190" // a server with a gateway
	pgNothing = "127.0.9.191" // nothing listens
	pgFront   = "127.0.9.192" // the front's tunnel address
	pgPage    = "127.0.9.193" // the page's address
	pgClient  = "127.0.9.194" // RunClient's tunnel address
)

// fakeLauncherServers is a server list for the state machine's tests.
type fakeLauncherServers struct {
	mu      sync.Mutex
	sts     []serverStatus
	trusted map[string]bool
}

func (f *fakeLauncherServers) launcherStatuses() []serverStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]serverStatus(nil), f.sts...)
	for i := range out {
		if f.trusted[out[i].Tag] && out[i].Key == "new" {
			out[i].Key = "ok"
		}
	}
	return out
}
func (f *fakeLauncherServers) launcherServedKey(b Bookmark) string { return strings.Repeat("ab", 32) }
func (f *fakeLauncherServers) launcherList() []Bookmark {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Bookmark
	for _, s := range f.sts {
		out = append(out, s.Bookmark)
	}
	return out
}
func (f *fakeLauncherServers) launcherFind(tag string) (Bookmark, bool) {
	for _, b := range f.launcherList() {
		if b.Tag == tag {
			return b, true
		}
	}
	return Bookmark{}, false
}
func (f *fakeLauncherServers) launcherAdd(address, name string) (Bookmark, error) {
	return Bookmark{}, errors.New("no adds here")
}
func (f *fakeLauncherServers) launcherRemove(tag string) (Bookmark, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, s := range f.sts {
		if s.Tag == tag {
			if tag == ThisPCTag {
				return s.Bookmark, ErrFixed
			}
			f.sts = append(f.sts[:i], f.sts[i+1:]...)
			return s.Bookmark, nil
		}
	}
	return Bookmark{}, ErrNoBookmark
}
func (f *fakeLauncherServers) launcherTrust(tag, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.trusted == nil {
		f.trusted = map[string]bool{}
	}
	f.trusted[tag] = true
	return "abababababababab", nil
}

func fakeServerList() *fakeLauncherServers {
	st := func(tag, addr, key, vstate string) serverStatus {
		return serverStatus{Bookmark: Bookmark{Tag: tag, Name: "Server " + tag, Address: addr, GatewayPort: 42128},
			Reachable: key != "unknown", Key: key, VState: vstate, Version: "v1.0\x07\x1b[31m"}
	}
	return &fakeLauncherServers{sts: []serverStatus{
		{Bookmark: Bookmark{Tag: ThisPCTag, Name: ThisPCName, Address: "127.0.9.11", GatewayPort: 42128}, Local: "local", Key: "unknown"},
		st("a", "a.example", "ok", versionSame), st("b", "b.example", "new", versionSame),
		st("c", "c.example", "changed", versionSame), st("d", "d.example", "ok", versionOther)}}
}

// launcherRig is an app with a fake list and the synthetic game.
type launcherRig struct {
	t       *testing.T
	app     *launcherApp
	servers *fakeLauncherServers
	mu      sync.Mutex
	games   []*fakeProcess
	gate    chan struct{} // prepare waits for it (nil: no wait)
	prepErr error
	other   bool
	focus   int
	tags    []string
}

func newLauncherRig(t *testing.T) *launcherRig {
	r := &launcherRig{t: t, servers: fakeServerList()}
	r.app = newLauncherApp(r.servers, launcherGame{park: true,
		prepare: func(tag string, out io.Writer) error {
			r.mu.Lock()
			gate, err := r.gate, r.prepErr
			r.tags = append(r.tags, tag)
			r.mu.Unlock()
			io.WriteString(out, "Checking the game copy:\n  [ok] client copy\n")
			if gate != nil {
				<-gate
			}
			return err
		},
		start: func() (gameProcess, error) {
			r.mu.Lock()
			defer r.mu.Unlock()
			g := newFakeProcess(200 + len(r.games))
			r.games = append(r.games, g)
			return g, nil
		},
		otherGame: func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.other },
		focus:     func() { r.mu.Lock(); r.focus++; r.mu.Unlock() },
	}, "a")
	r.app.Probe()
	t.Cleanup(func() { r.app.Quit("the test's end") })
	return r
}

// waitState waits for the app's state.
func (r *launcherRig) waitState(want string) pageState {
	r.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st := r.app.State()
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("state %s, want %s (%+v)", st.State, want, st)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (r *launcherRig) game(i int) *fakeProcess {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i >= len(r.games) {
		r.t.Fatalf("game %d not started (%d)", i, len(r.games))
	}
	return r.games[i]
}

func TestLauncherStateMachine(t *testing.T) {
	r := newLauncherRig(t)
	st := r.app.State()
	if st.State != launcherMain || st.Selected != "a" || len(st.Servers) != 5 || !st.Probed {
		t.Fatalf("the start: %+v", st)
	}
	// a server's texts are cleaned: no control characters reach the page
	if v := st.Servers[1].Version; strings.ContainsAny(v, "\x07\x1b") {
		t.Errorf("version not cleaned: %q", v)
	}
	if st.Servers[2].ServedKey == "" || st.Servers[1].ServedKey != "" {
		t.Errorf("the served key only for a new key: %+v", st.Servers)
	}
	// Play refused: a new key (Review first), a changed key, another version, another client
	for tag, want := range map[string]string{"b": "Review it first", "c": "another key than the one you trusted", "d": "runs another version"} {
		if err := r.app.Select(tag); err != nil {
			t.Fatal(err)
		}
		if err := r.app.Play(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Play on %s: %v, want %q", tag, err, want)
		}
	}
	if err := r.app.Select("zz"); err == nil {
		t.Error("an unknown tag selected")
	}
	r.app.Select("a")
	r.mu.Lock()
	r.other = true
	r.mu.Unlock()
	if err := r.app.Play(); err == nil || !strings.Contains(err.Error(), "A game from an earlier start still runs") {
		t.Errorf("Play beside another client: %v", err)
	}
	r.mu.Lock()
	r.other = false
	r.gate = make(chan struct{})
	gate := r.gate
	r.mu.Unlock()
	// Play: preparing (the steps' lines on the page), starting, ingame; refusals meanwhile
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	st = r.waitState(launcherPreparing)
	if st.Error != "" || !strings.Contains(st.Message, "Server a") {
		t.Errorf("preparing: %+v", st)
	}
	if err := r.app.Play(); err == nil {
		t.Error("a second Play while preparing")
	}
	if _, err := r.app.Add("x.example", ""); err == nil {
		t.Error("an add while preparing")
	}
	close(gate)
	st = r.waitState(launcherInGame)
	if st.Game == nil || st.Game.Pid != 200 || st.Game.Server != "a" || len(st.Lines) != 2 || st.Lines[1] != "[ok] client copy" {
		t.Fatalf("ingame: %+v", st)
	}
	if err := r.app.Remove("d"); err == nil {
		t.Error("a remove while the game runs")
	}
	// the game's exit: back to main with the reason, the window brought forward
	r.game(0).end(0)
	st = r.waitState(launcherMain)
	if st.Exit != "The game ended." || st.Game != nil {
		t.Errorf("after the exit: %+v", st)
	}
	r.mu.Lock()
	focus := r.focus
	r.mu.Unlock()
	if focus != 1 {
		t.Errorf("focus %d after the exit", focus)
	}
	// Play again; the page's Close the game; a crash's reason
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	if err := r.app.CloseGame(); err != nil {
		t.Fatal(err)
	}
	st = r.waitState(launcherMain)
	if c, _ := r.game(1).counts(); c != 1 || st.Exit != "The game was closed." {
		t.Errorf("closed: %d closes, %+v", c, st)
	}
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	r.game(2).end(0xC0000005)
	if st = r.waitState(launcherMain); st.Exit != "The game crashed (code 0xC0000005)." {
		t.Errorf("a crash: %q", st.Exit)
	}
	// a game ended from outside (Task Manager) after a Close of an earlier game: not a crash, not "closed"
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	r.game(3).end(1)
	if st = r.waitState(launcherMain); st.Exit != "The game ended (code 1)." {
		t.Errorf("ended from outside: %q", st.Exit)
	}
	// a failed preparation returns to main with the error
	r.mu.Lock()
	r.prepErr = errors.New("[FAILED] client copy")
	r.mu.Unlock()
	r.app.Play()
	deadline := time.Now().Add(5 * time.Second)
	for st = r.app.State(); st.Error == "" && time.Now().Before(deadline); st = r.app.State() {
		time.Sleep(5 * time.Millisecond)
	}
	if st.State != launcherMain || !strings.Contains(st.Error, "The game copy isn't ready: [FAILED] client copy") {
		t.Errorf("a failed preparation: %+v", st)
	}
	if r.tags[0] != "a" || len(r.tags) != 5 {
		t.Errorf("prepared for %v", r.tags)
	}
	// remove: This PC stays; the selected one removed: the selection moves
	if err := r.app.Remove(ThisPCTag); err == nil || !strings.Contains(err.Error(), "always in the list") {
		t.Errorf("This PC removed: %v", err)
	}
	if err := r.app.Remove("a"); err != nil {
		t.Fatal(err)
	}
	if st = r.app.State(); st.Selected != "b" || len(st.Servers) != 4 {
		t.Errorf("after the removal: %s, %d servers", st.Selected, len(st.Servers))
	}
	// the review: trusted, then Play goes
	r.mu.Lock()
	r.prepErr = nil
	r.mu.Unlock()
	if err := r.app.Trust("b", strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	if err := r.app.Play(); err != nil {
		t.Fatalf("Play after the review: %v", err)
	}
	r.waitState(launcherInGame)
	// the window closed while the game runs: Start-Client ends at the game's exit
	r.app.WindowClosed()
	select {
	case <-r.app.Quitting():
		t.Fatal("quit while the game ran")
	case <-time.After(50 * time.Millisecond):
	}
	r.game(4).end(0)
	select {
	case <-r.app.Quitting():
	case <-time.After(5 * time.Second):
		t.Fatal("no quit after the game's exit")
	}
	if !strings.Contains(r.app.QuitReason(), "window was closed") {
		t.Errorf("quit reason %q", r.app.QuitReason())
	}
}

// Quit with a game running closes it first.
func TestLauncherQuitClosesGame(t *testing.T) {
	r := newLauncherRig(t)
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	r.app.Quit("the page's Quit")
	select {
	case <-r.app.Quitting():
	case <-time.After(5 * time.Second):
		t.Fatal("no quit")
	}
	if c, _ := r.game(0).counts(); c != 1 {
		t.Errorf("the game closed %d times", c)
	}
	if err := r.app.Play(); err == nil {
		t.Error("Play after Quit")
	}
	// the window closed without a game: quit at once
	r2 := newLauncherRig(t)
	r2.app.WindowClosed()
	select {
	case <-r2.app.Quitting():
	case <-time.After(5 * time.Second):
		t.Fatal("no quit at the window's close")
	}
}

// launcherRequest is a request as a browser on the page sends it.
func launcherRequest(method, host, path, token, body string) *http.Request {
	req := httptest.NewRequest(method, "http://"+host+path, strings.NewReader(body))
	req.Host = host
	if token != "" {
		req.Header.Set(launcherTokenHeader, token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func TestLauncherPageGuard(t *testing.T) {
	r := newLauncherRig(t)
	host := "127.0.0.1:17880"
	token := newLauncherToken()
	if len(token) != 64 {
		t.Fatalf("token %q", token)
	}
	var logged []string
	var lmu sync.Mutex
	p := newLauncherPage(host, token, r.app, func(f string, a ...any) {
		lmu.Lock()
		logged = append(logged, f)
		lmu.Unlock()
	})
	if !strings.HasSuffix(p.URL(), "/#t="+token) {
		t.Errorf("URL %s", p.URL())
	}
	do := func(req *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w
	}
	// the page's files: no token needed; the headers on every answer
	w := do(launcherRequest("GET", host, "/", "", ""))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `<script src="launcher.js" defer></script>`) {
		t.Fatalf("GET /: %d", w.Code)
	}
	for k, v := range map[string]string{"Content-Security-Policy": launcherCSP, "X-Content-Type-Options": "nosniff",
		"Cache-Control": "no-store", "X-Frame-Options": "DENY", "Content-Type": "text/html; charset=utf-8"} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s: %q, want %q", k, got, v)
		}
	}
	if !strings.Contains(launcherCSP, "default-src 'self'") || strings.Contains(launcherCSP, "unsafe") {
		t.Errorf("CSP %s", launcherCSP)
	}
	for path := range launcherFiles {
		if w := do(launcherRequest("GET", host, path, "", "")); w.Code != 200 || w.Body.Len() == 0 {
			t.Errorf("GET %s: %d", path, w.Code)
		}
	}
	if w := do(launcherRequest("GET", host, "/launcherweb/index.html", "", "")); w.Code != 404 {
		t.Errorf("an unknown file: %d", w.Code)
	}
	// refused before anything: a wrong Host (DNS rebinding), another site, a service worker, a foreign origin
	refusals := map[string]func(*http.Request){
		"localhost host":    func(q *http.Request) { q.Host = "localhost:17880" },
		"other port":        func(q *http.Request) { q.Host = "127.0.0.1:17881" },
		"rebinding":         func(q *http.Request) { q.Host = "evil.example:17880" },
		"cross-site":        func(q *http.Request) { q.Header.Set("Sec-Fetch-Site", "cross-site") },
		"same-site":         func(q *http.Request) { q.Header.Set("Sec-Fetch-Site", "same-site") },
		"service worker":    func(q *http.Request) { q.Header.Set("Service-Worker", "script") },
		"foreign origin":    func(q *http.Request) { q.Header.Set("Origin", "http://evil.example") },
		"other port origin": func(q *http.Request) { q.Header.Set("Origin", "http://127.0.0.1:17881") },
		"null origin":       func(q *http.Request) { q.Header.Set("Origin", "null") },
	}
	for name, change := range refusals {
		for _, path := range []string{"/", "/api/state"} {
			req := launcherRequest("GET", host, path, token, "")
			change(req)
			if w := do(req); w.Code != http.StatusForbidden {
				t.Errorf("%s on %s: %d", name, path, w.Code)
			}
		}
		req := launcherRequest("POST", host, "/api/play", token, "{}")
		change(req)
		if w := do(req); w.Code != http.StatusForbidden {
			t.Errorf("%s on POST /api/play: %d", name, w.Code)
		}
	}
	// the API: no token, a wrong one, then the right one
	for _, tok := range []string{"", strings.Repeat("0", 64), token[:63]} {
		if w := do(launcherRequest("GET", host, "/api/state", tok, "")); w.Code != http.StatusForbidden {
			t.Errorf("token %q: %d", tok, w.Code)
		}
		if w := do(launcherRequest("POST", host, "/api/quit", tok, "{}")); w.Code != http.StatusForbidden {
			t.Errorf("quit with token %q: %d", tok, w.Code)
		}
	}
	req := launcherRequest("GET", host, "/api/state", token, "")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	w = do(req)
	var st pageState
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &st) != nil || st.State != launcherMain || st.Selected != "a" ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("state: %d %s", w.Code, w.Body.String())
	}
	// a POST: JSON only, the page's own origin allowed, a body too big refused, GET refused
	req = launcherRequest("POST", host, "/api/select", token, `{"tag":"b"}`)
	req.Header.Set("Content-Type", "text/plain")
	if w := do(req); w.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain: %d", w.Code)
	}
	req = launcherRequest("POST", host, "/api/select", token, `{"tag":"b"}`)
	req.Header.Set("Origin", "http://"+host)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if w := do(req); w.Code != 200 || r.app.State().Selected != "b" {
		t.Errorf("select: %d %s", w.Code, w.Body.String())
	}
	if w := do(launcherRequest("POST", host, "/api/select", token, `{"tag":"`+strings.Repeat("x", 20000)+`"}`)); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a big body: %d", w.Code)
	}
	if w := do(launcherRequest("GET", host, "/api/play", token, "")); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/play: %d", w.Code)
	}
	if w := do(launcherRequest("POST", host, "/api/play", token, `{}`)); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "Review it first") {
		t.Errorf("Play on a new key: %d %s", w.Code, w.Body.String())
	}
	if w := do(launcherRequest("POST", host, "/api/login", token, `{}`)); w.Code != http.StatusNotImplemented {
		t.Errorf("a later call: %d", w.Code)
	}
	if w := do(launcherRequest("POST", host, "/api/nothing", token, `{}`)); w.Code != http.StatusNotFound {
		t.Errorf("an unknown call: %d", w.Code)
	}
	// /focus: no token, but the guard; answers with the marker
	if w := do(launcherRequest("POST", host, "/focus", "", `{}`)); w.Code != 200 || !strings.Contains(w.Body.String(), launcherMarker) {
		t.Errorf("focus: %d %s", w.Code, w.Body.String())
	}
	req = launcherRequest("POST", host, "/focus", "", `{}`)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := do(req); w.Code != http.StatusForbidden {
		t.Errorf("a cross-site focus: %d", w.Code)
	}
	if w := do(launcherRequest("GET", host, "/focus", "", "")); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /focus: %d", w.Code)
	}
	r.mu.Lock()
	focus := r.focus
	r.mu.Unlock()
	if focus != 1 {
		t.Errorf("focus called %d times", focus)
	}
	lmu.Lock()
	n := len(logged)
	lmu.Unlock()
	if n == 0 {
		t.Error("no refusal logged")
	}
}

// TestItemRowLongLine (LAUNCHSHOT): a row's middle column may shrink below its text, so a long line (a mod's
// description line, up to 200 characters) ends in an ellipsis instead of pushing the state and the switch out of the
// row. With "1fr" the column's minimum was its unwrapped text's width: the picture of a mod row showed the line over
// the state column and no switch (seen in a picture of the page).
func TestItemRowLongLine(t *testing.T) {
	css, err := launcherWeb.ReadFile("launcherweb/launcher.css")
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`(?m)^\.it \{[^}]*\}`).Find(css)
	if rule == nil {
		t.Fatal("no .it rule in launcher.css")
	}
	cols := regexp.MustCompile(`grid-template-columns:\s*([^;]+);`).FindSubmatch(rule)
	if cols == nil || !strings.Contains(string(cols[1]), "minmax(0, 1fr)") {
		t.Errorf(".it's columns %q: the middle one must be minmax(0, 1fr)", cols)
	}
	d := regexp.MustCompile(`(?m)^\.it \.d \{[^}]*\}`).Find(css)
	for _, want := range []string{"overflow: hidden", "text-overflow: ellipsis", "white-space: nowrap"} {
		if !strings.Contains(string(d), want) {
			t.Errorf(".it .d lacks %s: %s", want, d)
		}
	}
}

// The page's files keep the CSP: no inline script, style or handler; texts from the state only through textContent.
func TestLauncherPageFiles(t *testing.T) {
	html, _ := launcherWeb.ReadFile("launcherweb/index.html")
	js, _ := launcherWeb.ReadFile("launcherweb/launcher.js")
	if regexp.MustCompile(`<script(?:\s[^>]*)?>[^<]`).Match(html) || regexp.MustCompile(`(?i)\son[a-z]+=|\sstyle=|<style`).Match(html) {
		t.Error("inline script, style or handler in index.html")
	}
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write", "eval(", "new Function"} {
		if strings.Contains(string(js), bad) {
			t.Errorf("launcher.js uses %s", bad)
		}
	}
	if !strings.Contains(string(js), `"X-Dawngate-Launcher"`) || launcherTokenHeader != "X-Dawngate-Launcher" {
		t.Error("the page's token header")
	}
	for _, f := range []string{"fonts/OFL_cinzel.txt", "fonts/OFL_alegreyasans.txt"} {
		b, err := launcherWeb.ReadFile("launcherweb/" + f)
		if err != nil || !strings.Contains(string(b), "SIL OPEN FONT LICENSE Version 1.1") {
			t.Errorf("%s: the licence (%v)", f, err)
		}
	}
	// no picture of the game's and no emblem in the page
	entries, _ := launcherWeb.ReadDir("launcherweb")
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".png") || strings.HasSuffix(e.Name(), ".svg") {
			t.Errorf("a picture in the page: %s", e.Name())
		}
	}
}

func TestLauncherSetting(t *testing.T) {
	for _, c := range []struct {
		flag, ini                  string
		nonInteractive, want, fail bool
	}{
		{"", "", false, true, false}, {"", "off", false, false, false}, {"", "on", false, true, false},
		{"off", "on", false, false, false}, {"on", "off", false, true, false},
		{"", "on", true, false, false}, {"on", "", true, true, false}, {"maybe", "", false, false, true},
		{"", "maybe", false, false, true}, {"", "maybe", true, false, false},
	} {
		got, err := launcherSetting(c.flag, Config{LauncherKey: c.ini}, c.nonInteractive)
		if got != c.want || (err != nil) != c.fail {
			t.Errorf("launcherSetting(%q, %q, %v) = %v, %v", c.flag, c.ini, c.nonInteractive, got, err)
		}
	}
	if !strings.Contains(ClientConfigText, "\nlauncher = on\n") || !strings.Contains(strings.Join(clientKeys, " "), LauncherKey) {
		t.Error("launcher missing from Start-Client.ini's text or keys")
	}
}

// launcherFront is a front on the test addresses with a gateway's server in its list.
func launcherFront(t *testing.T) (*Front, setup.Layout, int, string) {
	t.Helper()
	port, fp := serveTunnelOn(t, pgServer)
	l := setup.Layout{Root: filepath.Join(t.TempDir(), DefaultFolder)}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	bm.SetThisPC("127.0.9.11", 0)
	_, tlsCfg, err := tunnelCertSet(l, pgFront, false)
	if err != nil {
		t.Fatal(err)
	}
	f := &Front{Log: logging.New(io.Discard), Layout: l, Bookmarks: bm, TunnelIP: net.ParseIP(pgFront), RedirectorTLS: tlsCfg,
		ConnectTimeout: 2 * time.Second, ProbeTimeout: time.Second, ListRefresh: -1}
	if err := f.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.Close)
	return f, l, port, fp
}

// Add, review and remove through the page's API on a real gateway (the front's probe, list and trust).
func TestLauncherAddTrustRemove(t *testing.T) {
	if testing.Short() {
		t.Skip("binds test addresses")
	}
	lockAddresses(t)
	f, l, port, fp := launcherFront(t)
	app := newLauncherApp(f, launcherGame{prepare: func(string, io.Writer) error { return nil },
		start: func() (gameProcess, error) { return newFakeProcess(1), nil }}, "")
	t.Cleanup(func() { app.Quit("the test's end") })
	page, stop, err := serveLauncherPage(pgPage+":0", func(host string) *launcherPage {
		return newLauncherPage(host, newLauncherToken(), app, nil)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if !strings.HasPrefix(page.host, pgPage+":") {
		t.Fatalf("page on %s", page.host)
	}
	call := func(method, path, body string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(method, "http://"+page.host+path, strings.NewReader(body))
		req.Header.Set(launcherTokenHeader, page.token)
		if method == "POST" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var m map[string]any
		json.NewDecoder(resp.Body).Decode(&m)
		return resp.StatusCode, m
	}
	state := func() pageState {
		t.Helper()
		req, _ := http.NewRequest("GET", "http://"+page.host+"/api/state", nil)
		req.Header.Set(launcherTokenHeader, page.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var st pageState
		json.NewDecoder(resp.Body).Decode(&st)
		return st
	}
	app.Probe()
	if st := state(); len(st.Servers) != 1 || st.Selected != ThisPCTag || !st.Servers[0].Fixed {
		t.Fatalf("the start: %+v", st)
	}
	// nothing answers: not added
	if code, m := call("POST", "/api/add", `{"address":"`+pgNothing+`"}`); code != 400 || !strings.Contains(m["error"].(string), pgNothing) {
		t.Errorf("an add of nothing: %d %v", code, m)
	}
	if code, m := call("POST", "/api/add", `{"address":"bad address!"}`); code != 400 {
		t.Errorf("a bad address: %d %v", code, m)
	}
	// added and selected; its key new, Play refused until the review
	gw := net.JoinHostPort(pgServer, strconv.Itoa(port))
	code, m := call("POST", "/api/add", `{"address":"`+gw+`","name":"Alpha"}`)
	if code != 200 {
		t.Fatalf("add: %d %v", code, m)
	}
	tag := m["tag"].(string)
	st := state()
	var srv pageServer
	for _, s := range st.Servers {
		if s.Tag == tag {
			srv = s
		}
	}
	if st.Selected != tag || srv.Name != "Alpha" || srv.Status != "new" || srv.Key != "new" || srv.Fingerprint != fp ||
		len(srv.ServedKey) != 64 || srv.Port != port {
		t.Fatalf("after the add: %+v", st)
	}
	if code, m := call("POST", "/api/add", `{"address":"`+gw+`"}`); code != 200 || m["tag"] != tag {
		t.Errorf("the same server again: %d %v", code, m)
	}
	if code, m := call("POST", "/api/play", `{}`); code != 409 || !strings.Contains(m["error"].(string), "Review it first") {
		t.Errorf("Play on the new key: %d %v", code, m)
	}
	// a key that isn't the served one: refused, nothing stored
	if code, m := call("POST", "/api/trust", `{"tag":"`+tag+`","key":"`+strings.Repeat("12", 32)+`"}`); code != 409 ||
		!strings.Contains(m["error"].(string), "review it again") || exists(TrustedGateway(l, pgServer)) {
		t.Errorf("a wrong key: %d %v", code, m)
	}
	if code, m := call("POST", "/api/trust", `{"tag":"`+tag+`","key":"`+srv.ServedKey+`"}`); code != 200 {
		t.Fatalf("trust: %d %v", code, m)
	}
	raw, err := os.ReadFile(TrustedGateway(l, pgServer))
	if err != nil || strings.TrimSpace(string(raw)) != srv.ServedKey {
		t.Fatalf("the trusted key: %q %v", raw, err)
	}
	st = state()
	for _, s := range st.Servers {
		if s.Tag == tag && (s.Key != "ok" || s.Status != "ok" || s.Trusted != fp || s.ServedKey != "") {
			t.Errorf("after the review: %+v", s)
		}
	}
	// a changed key: shown, not replaceable here, Play refused
	other := strings.Repeat("34", 32)
	os.WriteFile(TrustedGateway(l, pgServer), []byte(other+"\n"), 0o644)
	time.Sleep(probeFresh)
	app.Probe()
	for _, s := range state().Servers {
		if s.Tag == tag && (s.Key != "changed" || s.Status != "changed") {
			t.Errorf("a changed key: %+v", s)
		}
	}
	if code, m := call("POST", "/api/trust", `{"tag":"`+tag+`","key":"`+srv.ServedKey+`"}`); code != 403 {
		t.Errorf("trust over a changed key: %d %v", code, m)
	}
	if raw, _ := os.ReadFile(TrustedGateway(l, pgServer)); strings.TrimSpace(string(raw)) != other {
		t.Error("the changed key replaced")
	}
	if code, m := call("POST", "/api/play", `{}`); code != 409 || !strings.Contains(m["error"].(string), "another key") {
		t.Errorf("Play on the changed key: %d %v", code, m)
	}
	// remove: This PC refused, the server gone, the selection back on This PC
	if code, _ := call("POST", "/api/remove", `{"tag":"pc"}`); code != 403 {
		t.Errorf("This PC removed: %d", code)
	}
	if code, m := call("POST", "/api/remove", `{"tag":"`+tag+`"}`); code != 200 {
		t.Fatalf("remove: %d %v", code, m)
	}
	if st := state(); len(st.Servers) != 1 || st.Selected != ThisPCTag {
		t.Errorf("after the removal: %+v", st)
	}
	if _, ok := f.Bookmarks.Find(tag); ok {
		t.Error("still in bookmarks.json")
	}
	if code, _ := call("POST", "/api/remove", `{"tag":"`+tag+`"}`); code != 404 {
		t.Errorf("a second removal: %d", code)
	}
}

// launcherPlay hands the front the server: an untagged login goes there, and an earlier session ends, also one to the
// same server, so the next login's hello names the copy as Play left it.
func TestLauncherPlayPreselects(t *testing.T) {
	if testing.Short() {
		t.Skip("binds test addresses")
	}
	lockAddresses(t)
	f, l, port, _ := launcherFront(t)
	b, err := f.Bookmarks.Add(Bookmark{Address: pgServer, GatewayPort: port, Name: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	copy := l.ClientCopy()
	if err := f.launcherPlay(b.Tag, copy); err != nil {
		t.Fatal(err)
	}
	if f.preselected() != b.Tag {
		t.Errorf("preselected %q", f.preselected())
	}
	if got, err := f.resolve(""); err != nil || got.Tag != b.Tag {
		t.Errorf("an untagged login goes to %v (%v)", got, err)
	}
	if err := f.launcherPlay("nope", copy); err == nil {
		t.Error("an unknown server preselected")
	}
	if exists(filepath.Join(copy, filepath.FromSlash(ListArchive))) {
		t.Error("the login screen's list written")
	}
	// the first game's session (its key trusted), its hello without the map Play 2 adds
	pin, err := tunnel.ProbePin(b.Gateway(), 3*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(TrustedGateway(l, pgServer)), 0o755)
	os.WriteFile(TrustedGateway(l, pgServer), []byte(pin.String()+"\n"), 0o644)
	s1, err := f.session(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(s1.c.Maps) != 0 {
		t.Errorf("the first hello's maps: %+v", s1.c.Maps)
	}
	// LAUNCH2b: the copy is the front's (the hello's maps, the create dialog), but no list is written into it, also
	// when a login asks for one
	data := filepath.Join(copy, "game", "Data")
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, mapc.File("CM_Ring")), []byte("ring"), 0o644)
	f.SetMaps([]moviepatch.Map{{Tag: "ring", Archive: mapc.File("CM_Ring"), Label: "Test Ring"}})
	// LAUNCH4b: Play 2 sets the page's login (playLogin) before the front ends the earlier session; that end must
	// leave it, a kept one too (LAUNCH5), and report nothing to the page (no lost connection of the new game)
	var events []LauncherEvent
	f.Launcher = &LauncherLogin{Report: func(ev LauncherEvent) { events = append(events, ev) }}
	f.launcherSetLogin("kara", "pw2")
	if err := f.launcherPlay(b.Tag, copy); err != nil {
		t.Fatal(err)
	}
	if name, pw, tok, fe := f.Launcher.admit(); fe != nil || name != "kara" || pw != "pw2" || tok != "" {
		t.Errorf("the login after Play 2's session end: %q %q %q %v", name, pw, tok, fe)
	}
	if len(events) != 0 {
		t.Errorf("Play 2's session end reported %+v", events)
	}
	f.Launcher.SetToken("kara", "tok2")
	if err := f.launcherPlay(b.Tag, copy); err != nil {
		t.Fatal(err)
	}
	if name, pw, tok, fe := f.Launcher.admit(); fe != nil || name != "kara" || pw != "" || tok != "tok2" || !f.Launcher.Kept() {
		t.Errorf("the kept login after Play's session end: %q %q %q %v", name, pw, tok, fe)
	}
	f.Launcher = nil
	if got := f.installedMaps(); len(got) != 1 || got[0].Archive != mapc.File("CM_Ring") {
		t.Errorf("the hello's maps: %+v", got)
	}
	// Play on the same server ended the kept session; the next login's session names the copy as it is now
	if f.current() != nil || s1.c.Up() {
		t.Error("Play kept the earlier game's session to the same server")
	}
	s2, err := f.session(b)
	if err != nil {
		t.Fatal(err)
	}
	if s2 == s1 || len(s2.c.Maps) != 1 || s2.c.Maps[0].Archive != mapc.File("CM_Ring") {
		t.Errorf("the second game's hello: the same session %v, maps %+v", s2 == s1, s2.c.Maps)
	}
	if err := f.writeList(copy); err != nil || exists(filepath.Join(copy, filepath.FromSlash(ListArchive))) {
		t.Errorf("the login screen's list written in launcher mode (%v)", err)
	}
}

// Start-Client's launcher mode on the synthetic release: the copy without the picker, the page's address in the test
// hook's file, Play on This PC starting the (synthetic) game, its exit back to main, Play again (the copy checked
// again), Close the game, Quit: Start-Client ends with 0. A second start finds the running launcher.
func TestRunClientLauncher(t *testing.T) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	dir := release(t)
	var mu sync.Mutex
	var games []*fakeProcess
	orig := launcherStartGame
	launcherStartGame = func(copy string, o StartOptions) (gameProcess, error) {
		mu.Lock()
		defer mu.Unlock()
		if o.Args != "-multipleInstances" || !o.NoActivate {
			t.Errorf("game options %+v", o)
		}
		g := newFakeProcess(300 + len(games))
		games = append(games, g)
		return g, nil
	}
	t.Cleanup(func() { launcherStartGame = orig })
	urlFile := filepath.Join(t.TempDir(), "url.txt")
	out := &syncBuffer{}
	done := make(chan int, 1)
	args := []string{"--launcher", "on", "--non-interactive", "--test-lane", "Q", "--test-park", "--" + LauncherURLFlag, urlFile,
		"--launcher-addr", pgPage + ":0", "--tunnel-address", pgClient, "--skin-download", "off", "--map-download", "off"}
	go func() { done <- RunClient(args, IO{In: strings.NewReader(""), Out: out, ExeDir: dir}) }()
	var url string
	deadline := time.Now().Add(60 * time.Second)
	for url == "" {
		select {
		case code := <-done:
			t.Fatalf("Start-Client ended: %d\n%s", code, out.String())
		default:
		}
		if b, err := os.ReadFile(urlFile); err == nil && strings.Contains(string(b), "#t=") {
			url = strings.TrimSpace(string(b))
		}
		if time.Now().After(deadline) {
			t.Fatalf("no page\n%s", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	base, token, _ := strings.Cut(url, "/#t=")
	call := func(method, path string, jsonBody ...string) (int, pageState, string) {
		t.Helper()
		var body io.Reader
		if method == "POST" {
			body = strings.NewReader(append(jsonBody, "{}")[0])
		}
		req, _ := http.NewRequest(method, base+path, body)
		req.Header.Set(launcherTokenHeader, token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var st pageState
		json.Unmarshal(raw, &st)
		return resp.StatusCode, st, string(raw)
	}
	wait := func(want string) pageState {
		t.Helper()
		deadline := time.Now().Add(60 * time.Second)
		for {
			_, st, _ := call("GET", "/api/state")
			if st.State == want {
				return st
			}
			if time.Now().After(deadline) {
				t.Fatalf("state %+v, want %s\n%s", st, want, out.String())
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	st := wait(launcherMain)
	if st.Selected != ThisPCTag || len(st.Servers) != 1 {
		t.Fatalf("the page's list: %+v", st)
	}
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	if exists(filepath.Join(l.ClientCopy(), filepath.FromSlash(ListArchive))) {
		t.Error("the copy has the login screen's list")
	}
	// launcher mode logs in on the page (LAUNCH4b). This PC takes any name without a password, so it starts with one
	// (the Windows user's, else Player) and Play needs no login first; the page's login changes the name
	if !st.Login || st.Account == nil || !st.Account.Local || st.Account.Name == "" || st.Account.Tag != ThisPCTag {
		t.Fatalf("the page's login before it: %+v", st)
	}
	if code, st, raw := call("POST", "/api/login", `{"tag":"pc","name":"kara","password":"made-up-pw-4b"}`); code != 200 {
		t.Fatalf("login: %d %s %+v", code, raw, st)
	}
	if _, st, raw := call("GET", "/api/state"); st.Account == nil || st.Account.Name != "kara" || st.Account.Tag != ThisPCTag ||
		strings.Contains(raw, "made-up-pw-4b") {
		t.Fatalf("the account: %s", raw)
	}
	status := func() string {
		t.Helper()
		b, err := os.ReadFile(moviepatch.LoginStatusArchive(l.ClientCopy()))
		if err != nil {
			t.Fatalf("the cover's archive: %v", err)
		}
		a, err := snap.Parse(b)
		if err != nil || len(a.Entries) != 2 {
			t.Fatalf("the cover's archive: %v", err)
		}
		text, err := a.Read(a.Entries[1])
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	if got := status(); got != string(moviepatch.LoginStatus(false, "", "")) {
		t.Errorf("the cover's status after the start's setup: %q", got)
	}
	if code, _, raw := call("POST", "/api/play"); code != 200 {
		t.Fatalf("Play: %d %s", code, raw)
	}
	st = wait(launcherInGame)
	if st.Game == nil || st.Game.Pid != 300 {
		t.Fatalf("ingame: %+v", st)
	}
	if got := status(); got != string(moviepatch.LoginStatus(true, ThisPCName, "kara")) || strings.Contains(got, "\nnotes\t") {
		t.Errorf("the cover's status while the game runs (a player's Play: no test notes): %q", got)
	}
	mu.Lock()
	games[0].end(0)
	mu.Unlock()
	st = wait(launcherMain)
	if st.Exit != "The game ended." {
		t.Errorf("exit %q", st.Exit)
	}
	if got := status(); got != string(moviepatch.LoginStatus(false, "", "")) {
		t.Errorf("the cover's status after the game: %q", got)
	}
	// a second start while the launcher runs: its window forward, exit 0
	if code, out2 := run(t, RunClient, dir, "--launcher", "on", "--launcher-addr", strings.TrimPrefix(base, "http://"),
		"--test-lane", "Q", "--tunnel-address", pgClient); code != 0 || !strings.Contains(out2, "The launcher runs already") {
		t.Errorf("a second start: %d\n%s", code, out2)
	}
	if code, _, raw := call("POST", "/api/play"); code != 200 {
		t.Fatalf("Play again: %d %s", code, raw)
	}
	wait(launcherInGame)
	if code, _, raw := call("POST", "/api/game/close"); code != 200 {
		t.Fatalf("close: %d %s", code, raw)
	}
	wait(launcherMain)
	// This PC's own server has been starting in the background since the login, and its setup writes into the test's
	// folder: it has to be through before Start-Client ends and the folder is removed
	for until := time.Now().Add(60 * time.Second); time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		if text := out.String(); strings.Contains(text, "the server runs on") || strings.Contains(text, "FAILED:") {
			break
		}
	}
	if code, _, raw := call("POST", "/api/quit"); code != 200 {
		t.Fatalf("quit: %d %s", code, raw)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("Start-Client didn't end\n%s", out.String())
	}
	text := out.String()
	for _, want := range []string{"launcher the front runs for the game", "The launcher runs: " + strings.TrimPrefix(base, ""),
		"launcher no window (--non-interactive)", "launcher Play: pc", "launcher the game runs (pid 300) for pc",
		"launcher The game ended: back to the page (exit code 0, 0x00000000)", "Setting up the game copy for This PC:", "launcher a second start",
		"launcher the game runs (pid 301) for pc", "launcher Quit (the page's Quit)", "The launcher ends (the page's Quit)."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.Contains(text, "picker   pick the server on the login screen") {
		t.Error("the picker's line in launcher mode")
	}
}

func TestGameExitText(t *testing.T) {
	for _, c := range []struct {
		code  uint32
		asked bool
		want  string
	}{
		{0, false, "The game ended."},
		{1, true, "The game was closed."},          // the page's Close: WM_CLOSE, then killed after 4 s
		{0xFFFFFFFF, true, "The game was closed."}, // Quit
		{0, true, "The game was closed."},
		{0xFFFFFFFF, false, "The game ended (code -1)."}, // Stop-Process -Force (the test monitor's end)
		{1, false, "The game ended (code 1)."},           // Task Manager's End task
		{0xC0000005, false, "The game crashed (code 0xC0000005)."},
		{0xC0000409, false, "The game crashed (code 0xC0000409)."},
	} {
		if got := gameExitText(c.code, c.asked); got != c.want {
			t.Errorf("gameExitText(%#x, %v) = %q, want %q", c.code, c.asked, got, c.want)
		}
	}
}
