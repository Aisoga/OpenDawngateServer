package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/mapedit"
	"dawngate/server/internal/modedit"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/testmaps"
)

// The launcher's extensions (MODED3a, MAPLAUNCH1), with windows that open nothing. What both editors have in common is
// tested for both (forEditors).

// forEditors runs a test for each editor.
func forEditors(t *testing.T, test func(t *testing.T, k knownExtension)) {
	for _, k := range knownExtensions {
		t.Run(k.id, func(t *testing.T) { test(t, k) })
	}
}

// goodEditor is an editor's manifest that this launcher takes.
func goodEditor(k knownExtension) string {
	return fmt.Sprintf(`{"version": "0.1.0", "api": %d}`, k.api)
}

// fakeEditorWindow is an editor's window: keep says that its page refuses a close.
type fakeEditorWindow struct {
	spec           windowSpec
	url            string
	closed, unseen chan struct{}
	once           sync.Once
	mu             sync.Mutex
	focus, asks    int
	front          int // the game that was given the foreground
	keep           bool
}

func (w *fakeEditorWindow) Focus()                  { w.mu.Lock(); w.focus++; w.mu.Unlock() }
func (w *fakeEditorWindow) Closed() <-chan struct{} { return w.closed }
func (w *fakeEditorWindow) GameToFront(pid int, done <-chan struct{}) {
	w.mu.Lock()
	w.front = pid
	w.mu.Unlock()
}
func (w *fakeEditorWindow) Unseen() <-chan struct{} { return w.unseen }
func (w *fakeEditorWindow) shut()                   { w.once.Do(func() { close(w.closed) }) }
func (w *fakeEditorWindow) Ask() {
	w.mu.Lock()
	w.asks++
	keep := w.keep
	w.mu.Unlock()
	if !keep {
		w.shut()
	}
}
func (w *fakeEditorWindow) counts() (focus, asks int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.focus, w.asks
}

// editorWindows collects the windows a test opens.
type editorWindows struct {
	mu      sync.Mutex
	wins    []*fakeEditorWindow
	keep    bool // their pages refuse a close
	browser bool // the page goes to a browser whose close isn't seen
	// gate holds a window back while it opens (nil: it opens at once); a value for each window
	gate chan struct{}
}

func fakeEditorWindows(t *testing.T) *editorWindows {
	t.Helper()
	f := &editorWindows{}
	orig := editorOpenWindow
	editorOpenWindow = func(out io.Writer, url string, spec windowSpec) editorWindow {
		w := &fakeEditorWindow{spec: spec, url: url, closed: make(chan struct{}), unseen: make(chan struct{}), keep: f.keep}
		if f.gate != nil {
			<-f.gate
		}
		spec.started(4711)
		if f.browser {
			close(w.unseen)
		} else {
			spec.revealed()
		}
		f.mu.Lock()
		f.wins = append(f.wins, w)
		f.mu.Unlock()
		return w
	}
	t.Cleanup(func() { editorOpenWindow = orig })
	return f
}

// wait waits for the n-th window (from 1).
func (f *editorWindows) wait(t *testing.T, n int) *fakeEditorWindow {
	t.Helper()
	eventually(t, "the editor's window", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.wins) >= n })
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.wins) != n {
		t.Fatalf("%d windows, want %d", len(f.wins), n)
	}
	return f.wins[n-1]
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(3 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
	}
}

// putEditor writes an extension's folder.
func putEditor(t *testing.T, exeDir string, k knownExtension, manifest string) string {
	t.Helper()
	dir := filepath.Join(exeDir, k.id)
	if err := os.MkdirAll(filepath.Join(dir, "web", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"web/index.html": "<!doctype html><title>The editor</title>", "web/app.js": "1;",
		"web/sub/a.css": "a{}", "web/program.exe": "MZ", "secret.json": `"outside"`} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if manifest != "" {
		if err := os.WriteFile(filepath.Join(dir, extensionManifest), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// extEditorRig is a launcher app with the editors beside it; k is the one the test is about.
type extEditorRig struct {
	*launcherRig
	k                knownExtension
	dir              string
	wins             *editorWindows
	lmu              sync.Mutex
	lines            []string
	minimised, yield int
}

func newExtEditorRig(t *testing.T, k knownExtension) *extEditorRig {
	r := &extEditorRig{k: k, launcherRig: newLauncherRig(t), dir: t.TempDir(), wins: fakeEditorWindows(t)}
	logf := func(f string, a ...any) {
		r.lmu.Lock()
		r.lines = append(r.lines, strings.TrimSpace(fmt.Sprintf(f, a...)))
		r.lmu.Unlock()
	}
	r.app.game.logf = logf
	r.app.ext = &extensionFinder{exeDir: r.dir, logf: logf}
	for _, k := range knownExtensions {
		ed := &extEditor{k: k, addr: "127.0.9.195:0", exeDir: r.dir, data: filepath.Join(r.dir, DefaultFolder), window: true, out: io.Discard,
			logf: logf, minimise: func() { r.lmu.Lock(); r.minimised++; r.lmu.Unlock() },
			yield: func(pid int) { r.lmu.Lock(); r.yield = pid; r.lmu.Unlock() }, unseenBy: r.app.extensionUnseen, closed: r.app.extensionClosed}
		r.app.editors = append(r.app.editors, ed)
		t.Cleanup(ed.end)
	}
	return r
}

// ed is the test's editor.
func (r *extEditorRig) ed() *extEditor { return r.app.editor(r.k.id) }

func (r *extEditorRig) log() string {
	r.lmu.Lock()
	defer r.lmu.Unlock()
	return strings.Join(r.lines, "\n")
}

func (r *extEditorRig) focused() int { r.mu.Lock(); defer r.mu.Unlock(); return r.launcherRig.focus }

// open opens the editor and waits for its window.
func (r *extEditorRig) open(n int) *fakeEditorWindow { r.t.Helper(); return r.openThe(r.k, n) }

func (r *extEditorRig) openThe(k knownExtension, n int) *fakeEditorWindow {
	r.t.Helper()
	if err := r.app.OpenExtension(k.id); err != nil {
		r.t.Fatal(err)
	}
	w, ed := r.wins.wait(r.t, n), r.app.editor(k.id)
	eventually(r.t, "the editor's window being known", func() bool {
		ed.mu.Lock()
		defer ed.mu.Unlock()
		return ed.win == editorWindow(w) || ed.unseen // a browser's page: nothing to bring forward
	})
	return w
}

func quits(a *launcherApp, d time.Duration) bool {
	select {
	case <-a.Quitting():
		return true
	case <-time.After(d):
		return false
	}
}

func TestExtensionDetection(t *testing.T) { forEditors(t, testExtensionDetection) }

func testExtensionDetection(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	state := func() string {
		r.app.Probe()
		b, _ := json.Marshal(r.app.State())
		return string(b)
	}
	// without the folder: byte for byte what the launcher without extensions says, and not a line in the log
	with := state()
	ext := r.app.ext
	r.app.ext = nil
	if without := state(); with != without || strings.Contains(with, "extension") {
		t.Errorf("without the folder:\n%s\nwant\n%s", with, without)
	}
	r.app.ext = ext
	if r.log() != "" {
		t.Errorf("the log without the folder:\n%s", r.log())
	}
	if err := r.app.OpenExtension(k.id); err == nil || !strings.Contains(err.Error(), "isn't here") {
		t.Errorf("opened without its folder: %v", err)
	}
	r.app.mu.Lock()
	if !strings.Contains(r.app.errText, "isn't here") {
		t.Errorf("the page's line: %q", r.app.errText)
	}
	r.app.errText = ""
	r.app.mu.Unlock()
	// the folder added while the launcher runs: State alone doesn't look, the next refresh does
	dir := putEditor(t, r.dir, k, goodEditor(k))
	if b, _ := json.Marshal(r.app.State()); strings.Contains(string(b), "extensions") {
		t.Error("State looked at the disk")
	}
	line := map[string]string{modEditorID: "Change shapers, items and rules", mapEditorID: "Make your own maps"}[k.id]
	title := map[string]string{modEditorID: "Mod editor", mapEditorID: "Map editor"}[k.id]
	entry := fmt.Sprintf(`"extensions":[{"id":%q,"title":%q,"line":%q,"state":"ok"}]`, k.id, title, line)
	if s := state(); !strings.Contains(s, entry) {
		t.Errorf("the entry: %s", s)
	}
	n := len(r.log())
	state()
	if len(r.log()) != n {
		t.Error("a line at every refresh")
	}
	// the manifest's cases
	for _, c := range []struct{ manifest, state, line, log string }{
		{`{"version": "0.0.9", "api": 0}`, "", "", "names no interface number"},
		{fmt.Sprintf(`{"version": "9.2.0", "api": %d}`, k.api+1), extensionNew, "Made for a newer launcher: update the launcher", "newer launcher"},
		{`{"version": `, "", "", "isn't readable"},
		{`[]`, "", "", "isn't readable"},
		{goodEditor(k), extensionOK, line, "0.1.0 is there"},
	} {
		putEditor(t, r.dir, k, c.manifest)
		before := len(r.log())
		state()
		got := r.app.State().Extensions
		if c.state == "" && len(got) != 0 || c.state != "" && (len(got) != 1 || got[0].State != c.state || got[0].Line != c.line) {
			t.Errorf("%s: %+v", c.manifest, got)
		}
		if l := r.log()[before:]; !strings.Contains(l, c.log) || strings.Count(strings.TrimSpace(l), "\n") != 0 {
			t.Errorf("%s: the log says %q", c.manifest, l)
		}
		if err := r.app.OpenExtension(k.id); c.state != extensionOK && err == nil {
			t.Errorf("%s: opened", c.manifest)
		} else if c.state == extensionOK {
			r.wins.wait(t, 1).shut()
			eventually(t, "the editor's end", func() bool { return strings.HasSuffix(r.log(), "back to the launcher") })
		}
	}
	// an older page than the launcher's interface
	if e, err := loadExtension(knownExtension{id: "x", api: k.api + 1}, filepath.Join(dir, "web"), filepath.Join(dir, extensionManifest)); err != nil ||
		e.State != extensionOld || e.Line != "Too old for this launcher: get the new version" {
		t.Errorf("an older page: %+v %v", e, err)
	}
	// a missing file is named, the zip unpacked one folder too deep among them
	index := filepath.Join(dir, "web", "index.html")
	os.Remove(index)
	state()
	if !strings.HasSuffix(r.log(), index+" is missing") || r.app.State().Extensions != nil {
		t.Errorf("no index.html: %+v\n%s", r.app.State().Extensions, r.log())
	}
	os.RemoveAll(dir)
	os.MkdirAll(filepath.Join(dir, k.id, "web"), 0o755)
	state()
	if !strings.HasSuffix(r.log(), filepath.Join(dir, extensionManifest)+" is missing") {
		t.Errorf("one folder too deep:\n%s", r.log())
	}
	os.RemoveAll(dir)
	r.app.mu.Lock()
	r.app.errText = "" // the refused clicks' line
	r.app.mu.Unlock()
	if state() != with {
		t.Error("the folder removed: the state isn't as before")
	}
}

// Open, a second click, close; the launcher's window minimised and back.
func TestEditorOpenClose(t *testing.T) { forEditors(t, testEditorOpenClose) }

func testEditorOpenClose(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	w := r.open(1)
	if r.minimised != 1 || r.yield != 4711 || r.focused() != 0 {
		t.Errorf("minimised %d, yielded to %d, focused %d", r.minimised, r.yield, r.focused())
	}
	o := w.spec.options
	if !o.Resizable || !o.AskClose || !o.Splash || o.Width != 1440 || o.Height != 900 || o.MinWidth != 1000 || o.MinHeight != 640 ||
		o.Title != k.title || o.Place != filepath.Join(r.dir, DefaultFolder, "launcher", k.id+"-window.json") ||
		filepath.Base(w.spec.data) != "webview-"+k.id || filepath.Base(w.spec.profile) != "edge-"+k.id {
		t.Errorf("the window: %+v", w.spec)
	}
	r.open(1) // the same one
	if f, _ := w.counts(); f != 1 {
		t.Errorf("a second click brought it forward %d times", f)
	}
	base, token, _ := strings.Cut(w.url, "/#t=")
	get := func() (int, string) {
		req, _ := http.NewRequest("GET", base+"/api/state", nil)
		req.Header.Set(k.header, token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get(); code != 200 || !strings.HasPrefix(body, fmt.Sprintf(`{"api":%d,`, k.api)) {
		t.Errorf("its API: %d %s", code, body)
	}
	w.shut()
	eventually(t, "the launcher coming back", func() bool { return r.focused() == 1 })
	if code, _ := get(); code != 0 {
		t.Error("its page is still served")
	}
	if quits(r.app, 30*time.Millisecond) {
		t.Error("the launcher ended with the editor")
	}
	w2 := r.open(2) // again: another run, another token
	if w2.url == w.url || r.minimised != 2 {
		t.Errorf("the second run: %s, minimised %d", w2.url, r.minimised)
	}
	w2.shut()
	eventually(t, "the launcher coming back again", func() bool { return r.focused() == 2 })
	for _, want := range []string{k.name() + " opens (version 0.1.0)", "the launcher's window is minimised", "its window is brought forward",
		k.name() + "'s window was closed", "back to the launcher"} {
		if !strings.Contains(r.log(), want) {
			t.Errorf("the log lacks %q:\n%s", want, r.log())
		}
	}
}

// A running game keeps the foreground when the editor closes; the entry works while it runs.
func TestEditorBesideGame(t *testing.T) { forEditors(t, testEditorBesideGame) }

func testEditorBesideGame(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	w := r.open(1)
	w.shut()
	eventually(t, "the editor's end", func() bool {
		return !r.ed().running() && strings.Contains(r.log(), "the game keeps the foreground")
	})
	if r.focused() != 0 {
		t.Error("the launcher came before the game")
	}
	r.game(0).end(0)
	r.waitState(launcherMain)
	eventually(t, "the launcher after the game", func() bool { return r.focused() == 1 })
}

// The launcher's window closed first: Start-Client ends when neither the editor nor a game is left.
func TestEditorOutlivesLauncher(t *testing.T) { forEditors(t, testEditorOutlivesLauncher) }

func testEditorOutlivesLauncher(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	w := r.open(1)
	r.app.WindowClosed()
	if quits(r.app, 60*time.Millisecond) || r.app.State().State != launcherMain {
		t.Fatal("Start-Client ended with the editor open")
	}
	r.app.Focus() // a second Start-Client: what is left of this start comes forward
	if f, _ := w.counts(); f != 1 || r.focused() != 0 {
		t.Errorf("a second start: the editor %d, the launcher %d", f, r.focused())
	}
	w.shut()
	if !quits(r.app, 5*time.Second) || r.focused() != 0 {
		t.Error("Start-Client didn't end with the editor")
	}

	// a game too: the editor's end waits for it, and the other way round
	for _, gameFirst := range []bool{false, true} {
		r := newExtEditorRig(t, k)
		putEditor(t, r.dir, k, goodEditor(k))
		r.app.Probe()
		if err := r.app.Play(); err != nil {
			t.Fatal(err)
		}
		r.waitState(launcherInGame)
		w := r.open(1)
		r.app.WindowClosed()
		first, second := func() { w.shut() }, func() { r.game(0).end(0) }
		if gameFirst {
			first, second = second, first
		}
		first()
		if quits(r.app, 60*time.Millisecond) {
			t.Fatalf("ended with one of the two left (the game first: %v)", gameFirst)
		}
		second()
		if !quits(r.app, 5*time.Second) {
			t.Errorf("didn't end with both gone (the game first: %v)\n%s", gameFirst, r.log())
		}
	}

	// the window closed while Play prepares, the editor closed, then Play fails: nobody is left
	r = newExtEditorRig(t, k)
	putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	w = r.open(1)
	r.gate, r.prepErr = make(chan struct{}), io.ErrUnexpectedEOF
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.app.WindowClosed()
	w.shut()
	eventually(t, "the editor's end", func() bool { return !r.ed().running() })
	close(r.gate)
	if !quits(r.app, 5*time.Second) {
		t.Error("Start-Client stays without a window")
	}
}

// A page in a browser whose close isn't seen: the launcher isn't minimised, nothing waits for it.
func TestEditorInBrowser(t *testing.T) { forEditors(t, testEditorInBrowser) }

func testEditorInBrowser(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	r.wins.browser = true
	putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	w := r.open(1)
	if r.minimised != 0 || r.ed().running() {
		t.Errorf("minimised %d, waited for %v", r.minimised, r.ed().running())
	}
	// a click opens the page again, at the same address: a tab, or Edge's window whose close is seen this time
	if w2 := r.open(2); w2.url != w.url || r.focused() != 0 {
		t.Errorf("a second click: %q, first %q; the launcher in front of it %d times", w2.url, w.url, r.focused())
	}
	r.wins.browser = false
	w3 := r.open(3)
	if !r.ed().running() || w3.url != w.url || r.minimised != 1 {
		t.Errorf("a third click: running %v, %q, minimised %d", r.ed().running(), w3.url, r.minimised)
	}
	w3.shut()
	eventually(t, "the launcher's return", func() bool { return r.focused() == 1 })
	resp, err := http.Get(strings.SplitN(w.url, "#", 2)[0]) // the first tab is perhaps still there: its server stays
	if err != nil || resp.StatusCode != 200 {
		t.Errorf("the page's server after the window's close: %v", err)
	} else {
		resp.Body.Close()
	}
	r.wins.browser = true
	if w4 := r.open(4); w4.url != w.url {
		t.Errorf("a click after the close: %q", w4.url)
	}
	r.app.WindowClosed()
	if !quits(r.app, 5*time.Second) {
		t.Error("Start-Client waits for a browser's tab")
	}
}

// The launcher is closed while the editor opens, and the page then goes to a browser whose close isn't seen: nothing
// of Start-Client's is left on the screen, so it ends. With a game running it ends with the game.
func TestEditorOpeningLauncherClosed(t *testing.T) { forEditors(t, testEditorOpeningLauncherClosed) }

func testEditorOpeningLauncherClosed(t *testing.T, k knownExtension) {
	for _, game := range []bool{false, true} {
		r := newExtEditorRig(t, k)
		r.wins.browser, r.wins.gate = true, make(chan struct{})
		putEditor(t, r.dir, k, goodEditor(k))
		r.app.Probe()
		if game {
			if err := r.app.Play(); err != nil {
				t.Fatal(err)
			}
			r.waitState(launcherInGame)
		}
		if err := r.app.OpenExtension(k.id); err != nil {
			t.Fatal(err)
		}
		r.app.WindowClosed()
		if quits(r.app, 60*time.Millisecond) {
			t.Fatal("ended while the editor opened")
		}
		close(r.wins.gate)
		if game {
			if eventually(t, "the browser", func() bool { return !r.ed().running() }); quits(r.app, 60*time.Millisecond) {
				t.Fatal("ended with the game running")
			}
			r.game(0).end(0)
		}
		if !quits(r.app, 5*time.Second) {
			t.Errorf("Start-Client stays without a window (a game: %v)\n%s", game, r.log())
		}
		if r.focused() != 0 {
			t.Error("the closed launcher was brought forward")
		}
	}
}

// The page's server: its files, nothing outside web\, and the two pages' tokens and origins kept apart.
func TestEditorPageGuard(t *testing.T) { forEditors(t, testEditorPageGuard) }

func testEditorPageGuard(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	dir := putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	e, _ := r.app.ext.find(k.id)
	var got []string
	api := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, err := io.ReadAll(q.Body)
		got = append(got, q.Method+" "+q.URL.Path+" "+fmt.Sprintf("%d %v", len(b), err))
	})
	p, stop, err := serveEditorPage(k, "127.0.9.195:0", e, api, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	launcher := newLauncherPage("127.0.0.1:17880", newLauncherToken(), r.app, nil)
	do := func(h http.Handler, req *http.Request, set ...string) *httptest.ResponseRecorder {
		for i := 0; i+1 < len(set); i += 2 {
			req.Header.Set(set[i], set[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w
	}
	for path, typ := range map[string]string{"/": "text/html; charset=utf-8", "/index.html": "text/html; charset=utf-8",
		"/app.js": "text/javascript; charset=utf-8", "/sub/a.css": "text/css; charset=utf-8"} {
		w := do(p, launcherRequest("GET", p.host, path, "", ""))
		if w.Code != 200 || w.Header().Get("Content-Type") != typ || w.Header().Get("Content-Security-Policy") != launcherCSP ||
			w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("GET %s: %d %v", path, w.Code, w.Header())
		}
	}
	// no listing, nothing outside, no other kinds of file
	for _, path := range []string{"/sub", "/sub/", "/program.exe", "/nothing.js", "/../secret.json", "/..%2fsecret.json", "/%2e%2e/secret.json",
		"/..%5csecret.json", "/sub/../../secret.json", "//secret.json", "/C:/Windows/win.txt", "/index.html::$DATA", "/app.js:x.js", "/./app.js"} {
		if w := do(p, launcherRequest("GET", p.host, path, "", "")); w.Code != http.StatusNotFound || strings.Contains(w.Body.String(), "outside") {
			t.Errorf("GET %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	// a link out of web\ (a junction needs no rights on Windows)
	link := filepath.Join(dir, "web", "link")
	if runtime.GOOS == "windows" {
		exec.Command("cmd", "/c", "mklink", "/J", link, dir).Run()
	} else {
		os.Symlink(dir, link)
	}
	if _, err := os.Stat(filepath.Join(link, "secret.json")); err != nil {
		t.Errorf("the test's link: %v", err)
	}
	if w := do(p, launcherRequest("GET", p.host, "/link/secret.json", "", "")); w.Code != http.StatusNotFound {
		t.Errorf("through a link: %d %s", w.Code, w.Body.String())
	}

	// its API: its own token in its own header, GET or POST, JSON only, a body's end cut off
	own := []string{k.header, p.token}
	if w := do(p, launcherRequest("GET", p.host, "/api/x", "", ""), own...); w.Code != 200 {
		t.Errorf("the own token: %d", w.Code)
	}
	if w := do(p, launcherRequest("POST", p.host, "/api/y", "", `{"a":1}`), own...); w.Code != 200 {
		t.Errorf("a POST: %d", w.Code)
	}
	do(p, launcherRequest("POST", p.host, "/api/big", "", strings.Repeat(" ", int(k.bodyMax)+1)), own...)
	if len(got) != 3 || got[0] != "GET /api/x 0 <nil>" || got[1] != "POST /api/y 7 <nil>" || !strings.Contains(got[2], "too large") {
		t.Errorf("the handler got %q", got)
	}
	got = nil
	for name, w := range map[string]*httptest.ResponseRecorder{
		"no token":                 do(p, launcherRequest("GET", p.host, "/api/x", "", "")),
		"the launcher's token":     do(p, launcherRequest("GET", p.host, "/api/x", launcher.token, "")),
		"it in the own header":     do(p, launcherRequest("GET", p.host, "/api/x", "", ""), k.header, launcher.token),
		"the own in the other's":   do(p, launcherRequest("GET", p.host, "/api/x", p.token, "")),
		"the launcher's origin":    do(p, launcherRequest("POST", p.host, "/api/x", "", "{}"), append(own, "Origin", "http://"+launcher.host)...),
		"another port's page":      do(p, launcherRequest("GET", p.host, "/api/x", "", ""), append(own, "Sec-Fetch-Site", "same-site")...),
		"the launcher's host":      do(p, launcherRequest("GET", launcher.host, "/api/x", "", ""), own...),
		"DELETE":                   do(p, launcherRequest("DELETE", p.host, "/api/x", "", ""), own...),
		"text":                     do(p, launcherRequest("POST", p.host, "/api/x", "", "{}"), append(own, "Content-Type", "text/plain")...),
		"launcher: its token":      do(launcher, launcherRequest("GET", launcher.host, "/api/state", p.token, "")),
		"launcher: its header":     do(launcher, launcherRequest("GET", launcher.host, "/api/state", "", ""), own...),
		"launcher: its origin":     do(launcher, launcherRequest("POST", launcher.host, "/api/quit", launcher.token, "{}"), "Origin", "http://"+p.host),
		"launcher: another port's": do(launcher, launcherRequest("GET", launcher.host, "/api/state", launcher.token, ""), "Sec-Fetch-Site", "same-site"),
	} {
		if w.Code < 400 || w.Code == http.StatusNotFound {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if len(got) != 0 {
		t.Errorf("the handler got refused requests: %q", got)
	}
	picture := map[string]string{modEditorID: "/art/a.png", mapEditorID: "/api/asset/CM_Ring/ground/a.png"}[k.id]
	// its pictures: without the token, with every other check, never written to
	for _, method := range []string{"GET", "HEAD"} {
		if w := do(p, launcherRequest(method, p.host, picture, "", ""), "Sec-Fetch-Site", "same-origin"); w.Code != 200 {
			t.Errorf("%s of a picture: %d", method, w.Code)
		}
	}
	if len(got) != 2 || got[0] != "GET "+picture+" 0 <nil>" || got[1] != "HEAD "+picture+" 0 <nil>" {
		t.Errorf("the handler got %q", got)
	}
	got = nil
	for name, w := range map[string]*httptest.ResponseRecorder{
		"another site's page": do(p, launcherRequest("GET", p.host, picture, "", ""), "Sec-Fetch-Site", "cross-site"),
		"another port's page": do(p, launcherRequest("GET", p.host, picture, "", ""), "Sec-Fetch-Site", "same-site"),
		"the launcher's host": do(p, launcherRequest("GET", launcher.host, picture, "", "")),
		"a POST without it":   do(p, launcherRequest("POST", p.host, picture, "", "{}")),
	} {
		if w.Code < 400 || w.Code == http.StatusNotFound || len(got) != 0 {
			t.Errorf("a picture, %s: %d %q", name, w.Code, got)
		}
	}
	// the port taken: the next one
	ln, err := listenLoopback("x", "127.0.9.195:17992", "", editorPorts)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ln2, err := listenLoopback("x", "127.0.9.195:17992", "", editorPorts)
	if err != nil || ln2.Addr().String() != "127.0.9.195:17993" {
		t.Errorf("the next port: %v %v", ln2, err)
	} else {
		ln2.Close()
	}
}

// The real backend behind the opened window: the player's mods beside Start-Client, the starting points beside web\, its
// own folder in the data folder, and one interface number.
func TestModEditorBackend(t *testing.T) {
	if ModEditorAPI != modedit.API {
		t.Errorf("the launcher's interface is %d, the backend's %d", ModEditorAPI, modedit.API)
	}
	k := extensionByID(modEditorID)
	r := newExtEditorRig(t, k)
	dir := putEditor(t, r.dir, k, goodEditor(k))
	os.Mkdir(filepath.Join(dir, "templates"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "templates", "templates.json"), []byte(`[{"id": "empty", "title": "Empty", "line": "x"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	r.app.Probe()
	w := r.open(1)
	base, token, _ := strings.Cut(w.url, "/#t=")
	call := func(method, path, body string) (out map[string]any) {
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		req.Header.Set(k.header, token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != 200 {
			t.Fatalf("%s: %d %v %v", path, resp.StatusCode, out, err)
		}
		return out
	}
	st := call("GET", "/api/state", "")
	if n := len(st["templates"].([]any)); n != 1 || st["compiler"].(map[string]any)["state"] != "off" { // no copy is set up
		t.Errorf("%d starting points, the compiler %v", n, st["compiler"])
	}
	id := call("POST", "/api/new", `{"title": "Mine", "from": "empty"}`)["id"].(string)
	if !fileExists(filepath.Join(ModsDir(r.dir), id, "mod.json")) {
		t.Errorf("the new mod %q isn't beside Start-Client", id)
	}
	call("POST", "/api/delete/"+id, "{}")
	if d, err := os.ReadDir(filepath.Join(r.dir, DefaultFolder, "mod-editor", "deleted")); err != nil || len(d) == 0 {
		t.Errorf("the deleted mod: %v %v", d, err)
	}
	w.shut()
	eventually(t, "the launcher coming back", func() bool { return r.focused() == 1 })
	if _, err := os.Stat(filepath.Join(r.dir, DefaultFolder, "mod-editor", "work")); !os.IsNotExist(err) {
		t.Errorf("its scratch folder is left: %v", err)
	}
}

// The same for the map editor: the player's maps beside Start-Client (the folder is made), its starting points beside
// web\, its files in the data folder where they were before.
func TestMapEditorBackend(t *testing.T) {
	k := extensionByID(mapEditorID)
	r := newExtEditorRig(t, k)
	dir := putEditor(t, r.dir, k, goodEditor(k))
	copyTree(t, testmaps.Pkg("CM_Grove"), filepath.Join(dir, "templates", "CM_Grove"))
	r.app.Probe()
	w := r.open(1)
	base, token, _ := strings.Cut(w.url, "/#t=")
	page := [2]string{base, token}
	var st struct{ Templates []struct{ Pkg string } }
	if code, raw := httpCall(page, k.header, "GET", "/api/state", "", &st); code != 200 || len(st.Templates) != 1 {
		t.Errorf("the starting points: %d %s", code, raw)
	}
	if code, raw := httpCall(page, k.header, "POST", "/api/new", `{"template": "CM_Grove", "source": "templates", "name": "CM_Mine", "tag": "mine", "display": "Mine"}`, nil); code != 200 ||
		!fileExists(filepath.Join(MapsDir(r.dir), "CM_Mine", mapc.FileName)) {
		t.Errorf("a new map beside Start-Client: %d %s", code, raw)
	}
	w.shut()
	eventually(t, "the launcher coming back", func() bool { return r.focused() == 1 })
	c := mapedit.ReleaseConfig("x", MapsDir(r.dir), setup.Layout{Root: "D"}, dir)
	if c.Out != filepath.Join("D", "editor", "out") || c.Cache != filepath.Join("D", "editor", "cache") {
		t.Errorf("its folders: %s, %s", c.Out, c.Cache)
	}
}

// Every route the map editor's backend knows, without its token and with another one: 403 but for the pictures and the
// 3-D view's files, which an <img> asks for, and nothing changes (A5).
func TestMapEditorRoutesNeedToken(t *testing.T) {
	k := extensionByID(mapEditorID)
	dir := putEditor(t, t.TempDir(), k, goodEditor(k))
	exe := t.TempDir()
	copyTree(t, testmaps.Pkg("CM_Grove"), filepath.Join(MapsDir(exe), "CM_Grove"))
	h, err := mapEditorBackend(editorContext{ExeDir: exe, Data: filepath.Join(exe, DefaultFolder), Pages: dir})
	if err != nil {
		t.Fatal(err)
	}
	e, err := loadExtension(k, filepath.Join(dir, "web"), filepath.Join(dir, extensionManifest))
	if err != nil {
		t.Fatal(err)
	}
	p, stop, err := serveEditorPage(k, "127.0.9.195:0", e, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	routes := h.(*mapedit.Server).Routes()
	before := treeStamp(exe)
	param := regexp.MustCompile(`\{[^}]*\}`)
	gets, posts, free := 0, 0, 0
	for _, route := range routes {
		method, path, _ := strings.Cut(route, " ")
		path = param.ReplaceAllString(path, "CM_Grove")
		noToken := method == "GET" && (strings.HasPrefix(path, "/api/asset/") || !strings.HasPrefix(path, "/api/"))
		for _, token := range []string{"", strings.Repeat("0", 64)} {
			code, raw := httpCall([2]string{"http://" + p.host, token}, k.header, method, path, "{}", nil)
			if (code == 403) == noToken {
				t.Errorf("%s %s with the token %.4q: %d %s", method, path, token, code, raw)
			}
		}
		switch {
		case noToken:
			free++
		case method == "GET":
			gets++
		case method == "POST":
			posts++
		default:
			t.Errorf("%s: neither GET nor POST", route)
		}
	}
	if posts < 13 || gets < 8 || free < 5 || len(routes) != posts+gets+free {
		t.Errorf("%d routes: %d POST, %d GET, %d without the token", len(routes), posts, gets, free)
	}
	if after := treeStamp(exe); after != before {
		t.Errorf("a refused call changed something:\n%s\nbefore:\n%s", after, before)
	}
	if code, raw := httpCall([2]string{"http://" + p.host, p.token}, k.header, "POST", "/api/check/CM_Grove", "{}", nil); code == 403 {
		t.Errorf("with the token: %d %s", code, raw)
	}
}

// Both editors open beside each other: two windows, pages and tokens; the launcher comes back with the last one's end.
func TestBothEditors(t *testing.T) {
	mod, maps := extensionByID(modEditorID), extensionByID(mapEditorID)
	begin := func() (*extEditorRig, *fakeEditorWindow, *fakeEditorWindow) {
		t.Helper()
		r := newExtEditorRig(t, mod)
		for _, k := range []knownExtension{maps, mod} {
			putEditor(t, r.dir, k, goodEditor(k))
		}
		r.app.Probe()
		return r, r.openThe(mod, 1), r.openThe(maps, 2)
	}
	r, w1, w2 := begin()
	if x := r.app.State().Extensions; len(x) != 2 || x[0].ID != modEditorID || x[1].ID != mapEditorID {
		t.Errorf("the entries: %+v", x)
	}
	host1, token1, _ := strings.Cut(w1.url, "/#t=")
	host2, token2, _ := strings.Cut(w2.url, "/#t=")
	if host1 == host2 || token1 == token2 || w1.spec.data == w2.spec.data || w1.spec.profile == w2.spec.profile || w1.spec.options.Place == w2.spec.options.Place {
		t.Errorf("the two share something: %+v %+v", w1.spec, w2.spec)
	}
	for _, header := range []string{mod.header, maps.header} { // the one's token on the other's page
		if code, _ := httpCall([2]string{host2, token1}, header, "GET", "/api/state", "", nil); code != 403 {
			t.Errorf("the mod editor's token on the map editor's page (%s): %d", header, code)
		}
	}
	if err := r.app.OpenExtension(modEditorID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the mod editor coming forward", func() bool { f, _ := w1.counts(); return f == 1 })
	if f2, _ := w2.counts(); f2 != 0 {
		t.Errorf("a second click on the mod editor brought the map editor forward")
	}
	w1.shut()
	eventually(t, "the log's line", func() bool {
		return strings.Contains(r.log(), "the mod editor was closed: the map editor is still open")
	})
	if r.focused() != 0 || quits(r.app, 60*time.Millisecond) {
		t.Error("the launcher came back with an editor open")
	}
	w2.shut()
	eventually(t, "the launcher's return", func() bool { return r.focused() == 1 })

	// the launcher closed first: Start-Client ends with the last one
	r, w1, w2 = begin()
	r.app.WindowClosed()
	if !strings.Contains(r.log(), "Start-Client ends when") {
		t.Errorf("the log:\n%s", r.log())
	}
	r.app.Focus() // a second start: the one opened last
	if f1, _ := w1.counts(); f1 != 0 {
		t.Error("the mod editor came forward, opened first")
	}
	if f2, _ := w2.counts(); f2 != 1 {
		t.Errorf("the map editor came forward %d times", f2)
	}
	w2.shut()
	if quits(r.app, 60*time.Millisecond) {
		t.Fatal("ended with the mod editor open")
	}
	w1.shut()
	if !quits(r.app, 5*time.Second) || r.focused() != 0 {
		t.Error("Start-Client didn't end with the last editor")
	}

	// Quit and Ctrl+C: both are waited for, both are asked
	r, w1, w2 = begin()
	for _, w := range []*fakeEditorWindow{w1, w2} {
		w.mu.Lock()
		w.keep = true
		w.mu.Unlock()
	}
	quit, done := make(chan os.Signal, 1), make(chan struct{})
	r.app.Quit("the page")
	go func() { waitEditors(r.app, quit, false); close(done) }()
	quit <- os.Interrupt
	for _, w := range []*fakeEditorWindow{w1, w2} {
		eventually(t, "the question", func() bool { _, asks := w.counts(); return asks == 1 })
	}
	w1.shut()
	select {
	case <-done:
		t.Fatal("Quit didn't wait for the map editor")
	case <-time.After(60 * time.Millisecond):
	}
	w2.shut()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Quit still waits")
	}

	// one of them in a browser whose close isn't seen, the launcher closed: the other one is what is left
	r = newExtEditorRig(t, mod)
	putEditor(t, r.dir, mod, goodEditor(mod))
	putEditor(t, r.dir, maps, goodEditor(maps))
	r.app.Probe()
	w1 = r.openThe(mod, 1)
	r.wins.mu.Lock()
	r.wins.browser = true
	r.wins.mu.Unlock()
	r.app.WindowClosed()
	r.openThe(maps, 2)
	if quits(r.app, 60*time.Millisecond) {
		t.Fatal("ended with the mod editor open")
	}
	w1.shut()
	if !quits(r.app, 5*time.Second) {
		t.Error("Start-Client waits for a browser's tab")
	}
}

// Only the folder of a map editor up to release 0.3 (editor\): the entry says so, unless the new folder is there or the
// page comes from another one (R2).
func TestOldMapEditorFolder(t *testing.T) {
	k := extensionByID(mapEditorID)
	r := newExtEditorRig(t, k)
	entries := func() []pageExtension { r.app.ext.look(); return r.app.State().Extensions }
	old := filepath.Join(r.dir, "editor")
	os.MkdirAll(old, 0o755)
	if x := entries(); len(x) != 0 { // any folder of that name
		t.Errorf("an empty editor\\: %+v", x)
	}
	os.WriteFile(filepath.Join(old, "index.html"), []byte("old"), 0o644)
	os.WriteFile(filepath.Join(old, extensionManifest), []byte(`{"version": "0.3.0", "api": 3}`), 0o644)
	x := entries()
	if len(x) != 1 || x[0].ID != mapEditorID || x[0].Title != "Map editor" || x[0].State != extensionOld || x[0].Line != "Too old for this launcher: get the new version" {
		t.Errorf("only the old folder: %+v", x)
	}
	if entries(); strings.Count(r.log(), "an earlier release of the map editor is there") != 1 {
		t.Errorf("the log:\n%s", r.log())
	}
	if err := r.app.OpenExtension(mapEditorID); err == nil || err.Error() != "Map editor: Too old for this launcher: get the new version." {
		t.Errorf("opened: %v", err)
	}
	dir := putEditor(t, r.dir, k, goodEditor(k))
	if x := entries(); len(x) != 1 || x[0].State != extensionOK || x[0].Line != "Make your own maps" {
		t.Errorf("both folders: %+v", x)
	}
	os.WriteFile(filepath.Join(dir, extensionManifest), []byte("{"), 0o644)
	if x := entries(); len(x) != 0 { // the new folder's fault is told, not the old one's
		t.Errorf("a broken new folder beside the old one: %+v", x)
	}
	os.RemoveAll(dir)
	r.app.ext.pages = map[string]string{mapEditorID: filepath.Join(r.dir, "checkout", "web")}
	if x := entries(); len(x) != 0 {
		t.Errorf("--editor-pages without a page: %+v", x)
	}
}

// The page without a launcher (tools/modedit, tools/mapedit).
func TestServeEditor(t *testing.T) { forEditors(t, testServeEditor) }

func testServeEditor(t *testing.T, k knownExtension) {
	dir := putEditor(t, t.TempDir(), k, goodEditor(k))
	closed := 0
	api := func(version string) (http.Handler, error) {
		return closingHandler{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, version) }), &closed}, nil
	}
	url, stop, err := serveEditor(k, "127.0.9.195:0", dir, api, nil)
	if err != nil {
		t.Fatal(err)
	}
	base, token, _ := strings.Cut(url, "/#t=")
	req, _ := http.NewRequest("GET", base+"/api/state", nil)
	req.Header.Set(k.header, token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "0.1.0" {
		t.Errorf("its API: %d %s", resp.StatusCode, b)
	}
	if stop(); closed != 1 {
		t.Errorf("the backend was closed %d times", closed)
	}
	for addr, pages := range map[string]string{"0.0.0.0:17892": dir, "127.0.9.195:0": t.TempDir()} {
		if _, _, err := serveEditor(k, addr, pages, api, nil); err == nil {
			t.Errorf("served %s on %s", pages, addr)
		}
	}
	// no address of this PC: the backend is closed with the error
	h, _ := api("")
	if _, _, err := serveEditorPage(k, "192.0.2.1:17892", extension{web: filepath.Join(dir, "web")}, h, nil); err == nil || closed != 2 {
		t.Errorf("served on another PC's address: %v, closed %d times", err, closed)
	}
}

type closingHandler struct {
	http.Handler
	n *int
}

func (c closingHandler) Close() error { *c.n++; return nil }

func TestEditorFlags(t *testing.T) { forEditors(t, testEditorFlags) }

func testEditorFlags(t *testing.T, k knownExtension) {
	open, none := "--"+k.flag, errNoLauncher(k).Error()
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		ini  string
		want string
	}{
		{[]string{"--mod-editor", "--editor"}, "", "don't go together"},
		{[]string{open, "--launcher", "off"}, "", none},
		{[]string{open, "--picker", "off"}, "", none},
		{[]string{open, "--tunnel", "off"}, "", none},
		{[]string{open, "--check"}, "", none},
		{[]string{open, "--setup-only"}, "", none},
		{[]string{open, "--non-interactive"}, "", none},
		{[]string{open}, "launcher = off\n", none},
		{[]string{open}, "picker = off\n", none},
		{[]string{open + "-addr", "0.0.0.0:17892"}, "", "a loopback address"},
		{[]string{open + "-addr", "192.0.2.1:17892"}, "", "a loopback address"},
		{[]string{open + "-addr", "127.0.0.1"}, "", "an address with a port"},
	} {
		os.WriteFile(filepath.Join(dir, ClientConfigName), []byte(c.ini), 0o644)
		code, out := run(t, RunClient, dir, append(c.args, "--test-lane", "Q")...)
		if code == 0 || !strings.Contains(out, c.want) {
			t.Errorf("%v with %q: exit %d\n%s", c.args, c.ini, code, out)
		}
	}
	if k.id == modEditorID && none != "--mod-editor opens the mod editor from the launcher, and this start shows no launcher (launcher = off, "+
		"picker = off, tunnel = off, --check, --setup-only or --non-interactive keep it away)." ||
		k.id == mapEditorID && !strings.HasSuffix(none, "set launcher, picker and tunnel back in Start-Client.ini, then start it again.") {
		t.Errorf("without a launcher: %s", none)
	}
	// a setting that can't be read has a message of its own
	os.WriteFile(filepath.Join(dir, ClientConfigName), []byte("launcher = perhaps\n"), 0o644)
	if launcherKeptAway(dir, "", "", "", false, false) {
		t.Error("an unreadable setting counts as no launcher")
	}
}

// Start-Client's whole run with an editor: its flag opens it, the launcher's window closed first keeps the
// process, a page that says no keeps it at a Quit, Ctrl+C asks the page.
func TestRunClientEditor(t *testing.T) { forEditors(t, testRunClientEditor) }

func testRunClientEditor(t *testing.T, k knownExtension) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	wins := fakeEditorWindows(t)
	r := newStartRig(t)
	addr, open := []string{"--" + k.flag + "-addr", "127.0.9.195:0"}, "--"+k.flag
	// not installed: the launcher shows and says so
	run := r.start(false, append(addr, open)...)
	st := run.wait(launcherMain)
	for end := time.Now().Add(5 * time.Second); st.Error == "" && time.Now().Before(end); { // said a moment after the main screen
		time.Sleep(20 * time.Millisecond)
		_, st, _ = run.call("GET", "/api/state")
	}
	if want := "The" + strings.TrimPrefix(k.name(), "the") + " isn't here: unpack its zip beside Start-Client.exe"; !strings.Contains(st.Error, want) {
		t.Errorf("%s without the folder: %q", open, st.Error)
	}
	r.closeWindow()
	if code := run.exit(); code != 0 {
		t.Fatalf("exit %d", code)
	}

	pages := filepath.Join(putEditor(t, r.dir, k, goodEditor(k)), "web")
	os.Rename(filepath.Dir(pages), filepath.Join(r.dir, "checkout")) // --<flag>-pages: a checkout's web folder
	run = r.start(false, append(addr, open, open+"-pages", filepath.Join(r.dir, "checkout", "web"))...)
	w := wins.wait(t, 1)
	if b, err := os.ReadFile(editorURLFile(run.urlFile, k.id)); err != nil || strings.TrimSpace(string(b)) != w.url {
		t.Errorf("the test hook's file: %q %v, the window's %q", b, err, w.url)
	}
	r.closeWindow() // the launcher's X
	select {
	case code := <-run.done:
		t.Fatalf("ended with the editor open: %d\n%s", code, run.out.String())
	case <-time.After(300 * time.Millisecond):
	}
	if code, st, _ := run.call("GET", "/api/state"); code != 200 || st.State != launcherMain {
		t.Errorf("behind the editor: %d %s", code, st.State)
	}
	w.shut()
	if code := run.exit(); code != 0 || !strings.Contains(run.out.String(), "The launcher ends ("+k.name()+" was closed") {
		t.Errorf("exit %d\n%s", code, run.out.String())
	}

	// Quit with an editor that stays
	os.Rename(filepath.Join(r.dir, "checkout"), filepath.Join(r.dir, k.id))
	wins.keep = true
	run = r.start(false, append(addr, open)...)
	w = wins.wait(t, 2)
	run.wait(launcherMain)
	run.call("POST", "/api/quit")
	select {
	case code := <-run.done:
		t.Fatalf("Quit ended the editor: %d", code)
	case <-time.After(300 * time.Millisecond):
	}
	if _, asks := w.counts(); asks != 0 {
		t.Error("Quit asked the editor to close")
	}
	w.shut()
	if code := run.exit(); code != 0 {
		t.Errorf("exit %d", code)
	}
}

// A second start's call for an editor (POST /focus) that the launcher refuses: its window comes forward and the
// answer says why. The call has the guard of every /focus.
func TestFocusEditorRefused(t *testing.T) { forEditors(t, testFocusEditorRefused) }

func testFocusEditorRefused(t *testing.T, k knownExtension) {
	r := newExtEditorRig(t, k)
	page, stop, err := serveLauncherPage("127.0.9.195:0", func(host string) *launcherPage { return newLauncherPage(host, "tok", r.app, nil) })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for i, c := range []struct{ manifest, want string }{{"", "isn't here"}, {fmt.Sprintf(`{"version": "9", "api": %d}`, k.api+1), "Made for a newer launcher"}} {
		if c.manifest != "" {
			putEditor(t, r.dir, k, c.manifest)
			r.app.Probe()
		}
		if ok, refused := focusRunningLauncher(page.host, k.id); !ok || !strings.Contains(refused, c.want) || r.focused() != i+1 {
			t.Errorf("%v %q, want %q; focused %d", ok, refused, c.want, r.focused())
		}
	}
	putEditor(t, r.dir, k, goodEditor(k))
	r.app.Probe()
	req, _ := http.NewRequest("POST", "http://"+page.host+"/focus", strings.NewReader(fmt.Sprintf(`{"extension": %q}`, k.id)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden || r.ed().running() {
		t.Errorf("a web page's call: %v %v", resp, err)
	} else {
		resp.Body.Close()
	}
	if ok, refused := focusRunningLauncher(page.host, k.id); !ok || refused != "" {
		t.Errorf("the good one: %v %q", ok, refused)
	}
	r.wins.wait(t, 1).shut()
}

// Start-Client --mod-editor or --editor while a launcher runs: that launcher opens its editor or brings the open one
// forward.
func TestSecondStartEditor(t *testing.T) { forEditors(t, testSecondStartEditor) }

func testSecondStartEditor(t *testing.T, k knownExtension) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	wins := fakeEditorWindows(t)
	r := newStartRig(t)
	putEditor(t, r.dir, k, goodEditor(k))
	first := r.start(false, "--"+k.flag+"-addr", "127.0.9.195:0")
	first.wait(launcherMain)
	second := func(want string) {
		t.Helper()
		code, out := run(t, RunClient, r.dir, "--launcher", "on", "--launcher-addr", strings.TrimPrefix(first.base, "http://"),
			"--test-lane", "Q", "--tunnel-address", pgClient, "--"+k.flag)
		if code != 0 || !strings.Contains(out, "The launcher runs already") || !strings.Contains(out, want) {
			t.Errorf("exit %d, want %q\n%s", code, want, out)
		}
	}
	second("it opens " + k.name())
	w := wins.wait(t, 1)
	eventually(t, "the open editor brought forward", func() bool {
		second("it opens " + k.name())
		f, _ := w.counts()
		return f > 0
	})
	wins.wait(t, 1)
	// what is left after the launcher's X is brought forward too
	r.closeWindow()
	before, _ := w.counts()
	second("it opens " + k.name())
	if f, _ := w.counts(); f != before+1 {
		t.Errorf("behind a closed launcher: %d, before %d", f, before)
	}
	w.shut()
	if code := first.exit(); code != 0 {
		t.Errorf("exit %d\n%s", code, first.out.String())
	}
}

// Ctrl+C asks the editor's page; a second one doesn't wait for it.
func TestEditorCtrlC(t *testing.T) { forEditors(t, testEditorCtrlC) }

func testEditorCtrlC(t *testing.T, k knownExtension) {
	for _, keep := range []bool{false, true} {
		r := newExtEditorRig(t, k)
		r.wins.keep = keep
		putEditor(t, r.dir, k, goodEditor(k))
		r.app.Probe()
		w := r.open(1)
		quit, done := make(chan os.Signal, 1), make(chan struct{})
		r.app.Quit("Ctrl+C")
		go func() { waitEditors(r.app, quit, true); close(done) }()
		eventually(t, "the question", func() bool { _, asks := w.counts(); return asks == 1 })
		select {
		case <-done:
			if keep {
				t.Fatal("a page that stays didn't hold Start-Client")
			}
		case <-time.After(200 * time.Millisecond):
			if !keep {
				t.Fatal("still waiting")
			}
			quit <- os.Interrupt
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("a second Ctrl+C still waits")
			}
			w.shut()
		}
	}
}
