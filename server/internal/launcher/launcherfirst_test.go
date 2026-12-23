package launcher

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/gamedl"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/archive"
)

// The first start as a page (LAUNCH3): the phase before main driven through its API, every source a local test
// server (gamedl.DefaultSource is pre-entered and never fetched), the game synthzip's synthetic one, no window and no
// dialog (the dialogs are replaced; launcherPickZip, launcherPickFolder).

// fsPage is the first start's page address in these tests (no other test binds it).
const fsPage = "127.0.9.195"

// firstRig runs launcherFirstStart in a goroutine on a release-like folder and drives its page.
type firstRig struct {
	t      *testing.T
	exe    string // the program's folder
	out    *syncBuffer
	urlF   string
	base   string
	token  string
	result chan firstResult
}

func newFirstRig(t *testing.T, c firstConfig) *firstRig {
	t.Helper()
	r := &firstRig{t: t, exe: c.o.ExeDir, out: &syncBuffer{}, urlF: filepath.Join(t.TempDir(), "url.txt"), result: make(chan firstResult, 1)}
	c.o.Out = r.out
	if c.clientIni == "" {
		c.clientIni = filepath.Join(c.o.ExeDir, ClientConfigName)
	}
	if c.root == "" {
		c.root = filepath.Join(c.o.ExeDir, DefaultFolder)
	}
	c.addr, c.urlFile = fsPage+":0", r.urlF
	go func() { r.result <- launcherFirstStart(c) }()
	deadline := time.Now().Add(20 * time.Second)
	for r.base == "" {
		if b, err := os.ReadFile(r.urlF); err == nil && strings.Contains(string(b), "#t=") {
			r.base, r.token, _ = strings.Cut(strings.TrimSpace(string(b)), "/#t=")
		}
		select {
		case res := <-r.result:
			r.result <- res
			if r.base == "" {
				t.Fatalf("the first start ended without a page: %+v\n%s", res, r.out.String())
			}
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("no page\n%s", r.out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return r
}

func (r *firstRig) call(method, path, body string) (int, map[string]any) {
	r.t.Helper()
	var rd io.Reader
	if method == "POST" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, r.base+path, rd)
	req.Header.Set(launcherTokenHeader, r.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var a map[string]any
	json.NewDecoder(resp.Body).Decode(&a)
	return resp.StatusCode, a
}

func (r *firstRig) state() firstPageState {
	r.t.Helper()
	req, _ := http.NewRequest("GET", r.base+"/api/state", nil)
	req.Header.Set(launcherTokenHeader, r.token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	var st firstPageState
	json.NewDecoder(resp.Body).Decode(&st)
	return st
}

// wait waits for a state of the page; "error" also stops at a shown error.
func (r *firstRig) wait(want string) firstPageState {
	r.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		st := r.state()
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("state %+v, want %s\n%s", st, want, r.out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// waitError waits until the page is back at its question with an error.
func (r *firstRig) waitError() firstPageState {
	r.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		st := r.state()
		if st.State == firstAsk && st.Error != "" {
			return st
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("no error: %+v\n%s", st, r.out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// done waits for the phase's end.
func (r *firstRig) done() firstResult {
	r.t.Helper()
	select {
	case res := <-r.result:
		if res.early != nil {
			r.t.Cleanup(res.early.stop)
		}
		return res
	case <-time.After(60 * time.Second):
		r.t.Fatalf("the first start didn't end\n%s", r.out.String())
	}
	return firstResult{}
}

func post(source, zip, folder string) string {
	b, _ := json.Marshal(map[string]string{"source": source, "zip": zip, "folder": folder})
	return string(b)
}

// firstCase is a player's folder without the game: the program's folder (no zip), the synthetic game served by a
// local test server; sources as Start-Client makes them (the default first, never fetched, unless named).
func firstCase(t *testing.T) (exe string, body []byte) {
	t.Helper()
	noDownloads(t)
	body = gameZip(t)
	exe = filepath.Join(t.TempDir(), "release")
	os.MkdirAll(exe, 0o755)
	return exe, body
}

// rangeServer serves body like zipServer and records each request's Range header.
func rangeServer(t *testing.T, body []byte) (string, *[]string, *sync.Mutex) {
	t.Helper()
	var mu sync.Mutex
	var ranges []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		mu.Unlock()
		http.ServeContent(w, r, archive.GameZipName, time.Time{}, bytes.NewReader(body))
	}))
	t.Cleanup(s.Close)
	return s.URL + "/" + archive.GameZipName, &ranges, &mu
}

// The whole first start: the page shows the default source (not fetched) and the folder; the player types the
// mirror and another folder; Download, Check, Set up; the folder in Start-Client.ini; the copy there; nothing left.
func TestFirstStartDownload(t *testing.T) {
	exe, body := firstCase(t)
	url, n := zipServer(t, body)
	gs, err := newGameSources("", "", gameCopiesSpace)
	if err != nil {
		t.Fatal(err)
	}
	var seenMu sync.Mutex
	var between [3]int // per step: how many values between 0 and 100 (exclusive) were set while it ran
	firstStepSeen = func(step, pct int) {
		seenMu.Lock()
		defer seenMu.Unlock()
		if pct > 0 && pct < 100 {
			between[step]++
		}
	}
	t.Cleanup(func() { firstStepSeen = nil })
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gs, test: true})
	st := r.wait(firstAsk)
	if st.First.Source != gamedl.DefaultSource || len(st.First.Then) != 0 || st.First.Folder != filepath.Join(exe, DefaultFolder) ||
		st.First.Steps != [3]int{-1, -1, -1} || len(st.Servers) != 0 {
		t.Fatalf("the First start screen: %+v", st)
	}
	folder := filepath.Join(exe, "Game")
	if code, a := r.call("POST", "/api/first", post(url, "", folder)); code != 200 {
		t.Fatalf("confirm: %d %v", code, a)
	}
	res := r.done()
	if res.done || res.early == nil || res.root != folder || res.zip != filepath.Join(exe, archive.GameZipName) {
		t.Fatalf("result %+v\n%s", res, r.out.String())
	}
	st = r.state()
	if st.State != firstLoading || st.First.Steps != [3]int{100, 100, 100} || st.First.Zip != res.zip {
		t.Fatalf("after the copy: %+v", st)
	}
	seenMu.Lock()
	t.Logf("values between 0 and 100: %v", between)
	if between[stepDownload] == 0 || between[stepCheck] == 0 || between[stepSetUp] == 0 {
		t.Errorf("progress between 0 and 100 per step (Download, Check, Set up): %v; each step must move while it runs", between)
	}
	seenMu.Unlock()
	if b, _ := os.ReadFile(res.zip); !bytes.Equal(b, body) || exists(res.zip+".part") || n.Load() != 1 {
		t.Errorf("the zip: same %v, part left %v, %d requests", bytes.Equal(b, body), exists(res.zip+".part"), n.Load())
	}
	if !isDirPath(setup.Layout{Root: folder}.ClientCopy()) || exists(setup.Layout{Root: filepath.Join(exe, DefaultFolder)}.ClientCopy()) {
		t.Error("the copy isn't in the chosen folder only")
	}
	cfg, err := ReadConfig(filepath.Join(exe, ClientConfigName))
	if err != nil || cfg["folder"] != "Game" || cfg["launcher"] != "on" {
		t.Errorf("Start-Client.ini: %v %v", cfg, err)
	}
	text := strings.Join(st.Lines, "\n") + r.out.String()
	for _, want := range []string{"Downloading Dawngate.zip from " + url, "Start-Client.ini: folder = Game", "checked: build 1.0.903.854",
		"Checking every file of it against build 1.0.903.854", "launcher download from " + url + " (confirmed on the page)",
		"extracted from"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	// after the first start the page belongs to main: its calls are refused there, the main page answers
	app := newLauncherApp(fakeServerList(), launcherGame{}, "a")
	main := res.early.handOver(app, nil)
	if main.token != r.token || main.host != strings.TrimPrefix(r.base, "http://") {
		t.Error("the main page has another address or token")
	}
	if code, a := r.call("GET", "/api/state", ""); code != 200 || a["state"] != launcherMain {
		t.Errorf("main's state: %d %v", code, a)
	}
	for path := range firstCalls { // serveFirst answers them in main (no longer launcherLater's 501: LAUNCH3b)
		if launcherLater[path] {
			t.Errorf("%s is still in launcherLater", path)
		}
		if code, a := r.call("POST", path, post(url, "", folder)); code != http.StatusConflict || !strings.Contains(a["error"].(string), "set up already") {
			t.Errorf("%s in main: %d %v", path, code, a)
		}
	}
}

// An interrupted download resumes with a Range request; the source's first try cut short.
func TestFirstStartResume(t *testing.T) {
	exe, body := firstCase(t)
	os.WriteFile(filepath.Join(exe, archive.GameZipName+".part"), body[:len(body)/3], 0o644)
	url, ranges, mu := rangeServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{url}, named: true}, test: true})
	if st := r.wait(firstAsk); st.First.Source != url {
		t.Fatalf("the named source isn't pre-entered: %+v", st.First)
	}
	r.call("POST", "/api/first", post(url, "", filepath.Join(exe, DefaultFolder)))
	res := r.done()
	mu.Lock()
	defer mu.Unlock()
	if res.zip == "" || len(*ranges) != 1 || (*ranges)[0] != "bytes="+strconv.Itoa(len(body)/3)+"-" {
		t.Fatalf("result %+v, ranges %v\n%s", res, *ranges, r.out.String())
	}
	if b, _ := os.ReadFile(res.zip); !bytes.Equal(b, body) {
		t.Error("the resumed zip differs")
	}
	if res.root != "" {
		t.Errorf("the folder changed: %q", res.root)
	}
	if _, err := os.Stat(filepath.Join(exe, ClientConfigName)); err == nil {
		t.Error("Start-Client.ini written although the folder stayed")
	}
}

// A source with another file: back at the question with the file named, nothing half-installed (no zip, no .part,
// no copy, no .partial); a zip the player has that is wrong: the same. Then the right source.
func TestFirstStartWrongFile(t *testing.T) {
	exe, body := firstCase(t)
	bad, nb := zipServer(t, otherZip(t))
	good, ng := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{bad}, named: true}, test: true})
	r.wait(firstAsk)
	root := filepath.Join(exe, DefaultFolder)
	r.call("POST", "/api/first", post(bad, "", root))
	st := r.waitError()
	if !strings.Contains(st.Error, "The download failed") || !strings.Contains(st.Error, "Dawngate/game/Data/AssetData.snap is missing") || nb.Load() != 1 {
		t.Errorf("the wrong file's error: %q (%d requests)", st.Error, nb.Load())
	}
	nothingLeft := func(what string) {
		t.Helper()
		for _, p := range []string{filepath.Join(exe, archive.GameZipName), filepath.Join(exe, archive.GameZipName+".part"),
			setup.Layout{Root: root}.ClientCopy(), filepath.Join(root, "client.partial"), filepath.Join(root, "client")} {
			if exists(p) {
				t.Errorf("%s: %s left", what, p)
			}
		}
	}
	nothingLeft("the wrong download")
	// the player's own zip, not the build's: refused by the check, with the file named
	other := filepath.Join(t.TempDir(), archive.GameZipName)
	os.WriteFile(other, otherZip(t), 0o644)
	if code, a := r.call("POST", "/api/first", post("", other, root)); code != 200 {
		t.Fatalf("the zip: %d %v", code, a)
	}
	st = r.waitError()
	if !strings.Contains(st.Error, other+" isn't build 854's Dawngate.zip") || !strings.Contains(st.Error, "Dawngate/game/Data/AssetData.snap is missing") ||
		st.First.Steps[stepDownload] != stepSkipped || st.First.Replace != "" { // not next to the program: a download doesn't replace it
		t.Errorf("the wrong zip: %q %v", st.Error, st.First.Steps)
	}
	nothingLeft("the wrong zip")
	// not a zip at all: refused at once
	notZip := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notZip, []byte("hello"), 0o644)
	if code, a := r.call("POST", "/api/first", post("", notZip, root)); code != http.StatusBadRequest || !strings.Contains(a["error"].(string), "not a zip") {
		t.Errorf("not a zip: %d %v", code, a)
	}
	r.call("POST", "/api/first", post(good, "", root))
	if res := r.done(); res.zip == "" || ng.Load() != 1 {
		t.Fatalf("the good source after: %+v %d\n%s", res, ng.Load(), r.out.String())
	}
}

// No space: refused before any request, the page says how much is free; the question stays.
func TestFirstStartNoSpace(t *testing.T) {
	exe, body := firstCase(t)
	gameFree = func(string) (uint64, error) { return 1 << 30, nil }
	url, n := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{url}, named: true}, test: true})
	r.wait(firstAsk)
	r.call("POST", "/api/first", post(url, "", filepath.Join(exe, DefaultFolder)))
	st := r.waitError()
	if !strings.Contains(st.Error, "not enough disk space") ||
		!strings.Contains(st.Error, "1.0 GB free") || n.Load() != 0 {
		t.Errorf("no space: %q, %d requests", st.Error, n.Load())
	}
	r.call("POST", "/api/quit", "{}")
	if res := r.done(); !res.done || res.code != 0 || !strings.Contains(r.out.String(), "The launcher ends (the page's Quit).") {
		t.Errorf("quit: %+v\n%s", res, r.out.String())
	}
}

// A zip next to the program skips the question: Check and Set up at once, no request to any source.
func TestFirstStartZipFound(t *testing.T) {
	exe, body := firstCase(t)
	os.WriteFile(filepath.Join(exe, archive.GameZipName), body, 0o644)
	url, n := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{url}}, test: true})
	res := r.done()
	if res.done || res.zip != filepath.Join(exe, archive.GameZipName) || n.Load() != 0 || res.root != "" {
		t.Fatalf("result %+v, %d requests\n%s", res, n.Load(), r.out.String())
	}
	st := r.state()
	if st.First.Steps != [3]int{stepSkipped, 100, 100} || !isDirPath(setup.Layout{Root: filepath.Join(exe, DefaultFolder)}.ClientCopy()) {
		t.Errorf("the steps %v", st.First.Steps)
	}
	if out := r.out.String(); strings.Contains(out, "state first") || !strings.Contains(out, "Dawngate.zip found: ") {
		t.Errorf("the question was shown:\n%s", out)
	}
	// with a copy and no update to offer the page has no question: it stays in loading for the rest of the start
	c := firstConfig{o: IO{ExeDir: exe, Out: io.Discard}, root: filepath.Join(exe, DefaultFolder), sources: gameSources{list: []string{url}},
		addr: fsPage + ":0"}
	noQuestion(t, "the copy there", launcherFirstStart(c))
	// zip = names the archive: the console's way, no question
	c.root = filepath.Join(exe, "elsewhere")
	c.zipConf = "D:\\x\\Dawngate.zip"
	noQuestion(t, "zip =", launcherFirstStart(c))
}

// noQuestion checks a first phase that has nothing to ask: its page is up in loading (no update offer, no first start),
// ready to be handed to the launcher; then it ends the page.
func noQuestion(t *testing.T, what string, res firstResult) {
	t.Helper()
	if res.done || res.early == nil {
		t.Fatalf("%s: %+v", what, res)
	}
	defer res.early.stop()
	st := res.early.State()
	if st.State != firstLoading || st.Message != textGettingReady || st.First.Update != nil || st.Error != "" ||
		st.First.Ready != -1 || res.zip != "" || res.root != "" {
		t.Errorf("%s: the page %+v, result %+v", what, st, res)
	}
}

// What the page refuses: a source that isn't http(s), one off this PC in a test run (never fetched), control
// characters, folders that can't hold the game; calls out of turn; calls of main before it.
func TestFirstStartRefusals(t *testing.T) {
	exe, body := firstCase(t)
	url, n := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{gamedl.DefaultSource, url}}, test: true})
	if st := r.wait(firstAsk); st.First.Source != gamedl.DefaultSource || len(st.First.Then) != 1 || st.First.Then[0] != url {
		t.Fatalf("the sources shown: %+v", st.First)
	}
	root := filepath.Join(exe, DefaultFolder)
	file := filepath.Join(exe, "a-file")
	os.WriteFile(file, []byte("x"), 0o644)
	for _, c := range []struct{ source, folder, want string }{
		{"ftp://127.0.0.1/Dawngate.zip", root, "is not an http:// or https:// address"},
		{`D:\Dawngate.zip`, root, "is not an http:// or https:// address"},
		{gamedl.DefaultSource, root, "A test run downloads only from this PC"},
		{"http://user:secret@example.com/x.zip?k=1", root, "not from http://example.com/x.zip"},
		{url + "\x1b[31m", root, "control character"},
		{"", root, "Type the address"},
		{url, "", "Choose a folder"},
		{url, filepath.VolumeName(exe) + string(filepath.Separator), "is a whole drive"},
		{url, exe, "a folder of its own"},
		{url, file, "is a file, not a folder"},
		{url, root + "\x07", "control character"},
		{url, strings.Repeat("x", 300), "too long"},
	} {
		if code, a := r.call("POST", "/api/first", post(c.source, "", c.folder)); code != 200 {
			t.Fatalf("%q: %d %v", c.source, code, a)
		}
		st := r.waitError()
		if !strings.Contains(st.Error, c.want) || strings.Contains(st.Error, "secret") || strings.Contains(st.Error, "\x1b") {
			t.Errorf("%q %q: %q, want %q", c.source, c.folder, st.Error, c.want)
		}
	}
	if n.Load() != 0 {
		t.Errorf("%d requests to the source", n.Load())
	}
	for path, want := range map[string]int{"/api/play": http.StatusConflict, "/api/select": http.StatusConflict,
		"/api/update": http.StatusConflict, "/api/nothing": http.StatusConflict} {
		if code, a := r.call("POST", path, "{}"); code != want {
			t.Errorf("%s before main: %d %v", path, code, a)
		}
	}
	// the guard holds before main too: no token, another site
	req, _ := http.NewRequest("GET", r.base+"/api/state", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("no token: %v %v", resp, err)
	}
	req, _ = http.NewRequest("POST", r.base+"/api/first", strings.NewReader(post(url, "", root)))
	req.Header.Set(launcherTokenHeader, r.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site: %v %v", resp, err)
	}
	if code, a := r.call("POST", "/focus", `{"extension": "mod-editor"}`); code != 200 || a["refused"] == nil {
		t.Errorf("a second start with --mod-editor: %d %v", code, a)
	}
	if code, a := r.call("POST", "/focus", "{}"); code != 200 || a["launcher"] != launcherMarker {
		t.Errorf("focus: %d %v", code, a)
	}
	// the page's files are served before main too
	if resp, err := http.Get(r.base + "/"); err != nil || resp.StatusCode != 200 {
		t.Errorf("GET /: %v %v", resp, err)
	}
	// a confirm while one runs: refused (the work waits on a slow source)
	gate := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		<-gate
		http.ServeContent(w, q, archive.GameZipName, time.Time{}, bytes.NewReader(body))
	}))
	defer slow.Close()
	r.call("POST", "/api/first", post(slow.URL+"/Dawngate.zip", "", root))
	r.wait(firstSetup)
	if code, _ := r.call("POST", "/api/first", post(url, "", root)); code != http.StatusConflict {
		t.Errorf("a second confirm: %d", code)
	}
	close(gate)
	if res := r.done(); res.zip == "" {
		t.Errorf("the slow source: %+v\n%s", res, r.out.String())
	}
}

// The dialogs behind their seams: Browse returns a folder (a cancel nothing); "I already have Dawngate.zip" takes the
// picked file (no download) into the folder the page shows. No dialog opens in a test.
func TestFirstStartDialogs(t *testing.T) {
	exe, body := firstCase(t)
	have := filepath.Join(t.TempDir(), archive.GameZipName)
	os.WriteFile(have, body, 0o644)
	picked := filepath.Join(t.TempDir(), "Games", "Dawngate")
	var calls atomic.Int32
	cancel := true
	origZ, origF := launcherPickZip, launcherPickFolder
	t.Cleanup(func() { launcherPickZip, launcherPickFolder = origZ, origF })
	launcherPickFolder = func(owner uintptr, start string) (string, error) {
		calls.Add(1)
		if cancel {
			return "", errDialogCancelledTest
		}
		return picked, nil
	}
	launcherPickZip = func(owner uintptr, start string) (string, error) {
		calls.Add(1)
		if cancel {
			return "", errDialogCancelledTest
		}
		return have, nil
	}
	url, n := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{url}}, test: true})
	r.wait(firstAsk)
	if code, a := r.call("POST", "/api/pick-folder", `{"folder":""}`); code != 200 || a["folder"] != "" {
		t.Errorf("a cancelled Browse: %d %v", code, a)
	}
	if code, a := r.call("POST", "/api/pick-zip", `{"folder":""}`); code != 200 || a["zip"] != "" || r.state().State != firstAsk {
		t.Errorf("a cancelled pick: %d %v", code, a)
	}
	cancel = false
	code, a := r.call("POST", "/api/pick-folder", `{"folder":""}`)
	if code != 200 || a["folder"] != picked {
		t.Fatalf("Browse: %d %v", code, a)
	}
	if code, a := r.call("POST", "/api/pick-zip", post("", "", picked)); code != 200 || a["zip"] != have {
		t.Fatalf("the pick: %d %v", code, a)
	}
	res := r.done()
	if res.zip != have || res.root != picked || n.Load() != 0 || calls.Load() != 4 {
		t.Fatalf("result %+v, %d requests, %d dialogs\n%s", res, n.Load(), calls.Load(), r.out.String())
	}
	if !isDirPath(setup.Layout{Root: picked}.ClientCopy()) {
		t.Error("no copy in the picked folder")
	}
	cfg, _ := ReadConfig(filepath.Join(exe, ClientConfigName))
	if cfg["folder"] != picked { // outside the program's folder: the full path
		t.Errorf("folder = %q", cfg["folder"])
	}
	if st := r.state(); st.First.Steps != [3]int{stepSkipped, 100, 100} {
		t.Errorf("steps %v", st.First.Steps)
	}
}

var errDialogCancelledTest = errors.New("cancelled")

// A folder that holds a game copy already: it is used (no download); the folder used before keeps everything in it.
func TestFirstStartExistingCopy(t *testing.T) {
	exe, body := firstCase(t)
	url, n := zipServer(t, body)
	old := filepath.Join(exe, DefaultFolder)
	os.MkdirAll(filepath.Join(old, "servers"), 0o755)
	os.WriteFile(filepath.Join(old, "servers", "keep.txt"), []byte("mine"), 0o644)
	other := filepath.Join(t.TempDir(), "Data")
	copyDir := wholeCopy(t, other, body) // every file of the build (LAUNCH3b: a copy that misses files is repaired)
	os.WriteFile(filepath.Join(copyDir, "marker"), []byte("a copy"), 0o644)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{url}}, test: true})
	r.wait(firstAsk)
	r.call("POST", "/api/first", post(url, "", other))
	res := r.done()
	if res.root != other || res.zip != "" || n.Load() != 0 {
		t.Fatalf("result %+v, %d requests\n%s", res, n.Load(), r.out.String())
	}
	st := r.state()
	if !strings.Contains(strings.Join(st.Lines, "\n"), "A game copy is in "+other+" already: it is checked and used, nothing is downloaded.") ||
		!strings.Contains(strings.Join(st.Lines, "\n"), "nothing in "+old+" was moved or deleted") {
		t.Errorf("the lines: %v", st.Lines)
	}
	if b, _ := os.ReadFile(filepath.Join(old, "servers", "keep.txt")); string(b) != "mine" {
		t.Error("the old folder's file is gone")
	}
	if b, _ := os.ReadFile(filepath.Join(copyDir, "marker")); string(b) != "a copy" {
		t.Error("the copy there changed")
	}
}

// The update on the page: Not now goes on to the first start; Update now installs and starts the new program (its
// exit code is Start-Client's), after the page said so and stopped.
func TestFirstStartUpdate(t *testing.T) {
	noDownloads(t)
	orig := firstRestartPause
	firstRestartPause = 10 * time.Millisecond
	t.Cleanup(func() { firstRestartPause = orig })
	fx := newUpdateFixture(t, "v0.5")
	c := firstConfig{o: IO{ExeDir: fx.dir, Interactive: true}, sources: gameSources{list: []string{"http://127.0.0.1:9/Dawngate.zip"}},
		test: true, updateOn: true, update: updateOptions{args: []string{"--launcher", "on"}, root: filepath.Join(fx.dir, DefaultFolder), page: true}}
	r := newFirstRig(t, c)
	st := r.wait(firstUpdate)
	if st.First.Update == nil || st.First.Update.Tag != "v0.6" || st.First.Update.Own != "v0.5" {
		t.Fatalf("the offer: %+v", st.First)
	}
	if code, _ := r.call("POST", "/api/first", post("http://127.0.0.1:9/Dawngate.zip", "", fx.dir)); code != http.StatusConflict {
		t.Errorf("first during the offer: %d", code)
	}
	r.call("POST", "/api/update", `{"now":false}`)
	r.wait(firstAsk) // no copy in the fixture: the first start follows
	if fx.file("Start-Client.exe") != "client v0.5" || len(fx.started) != 0 || fx.fake.Count() != 1 {
		t.Fatalf("Not now changed something (%d requests)", fx.fake.Count())
	}
	r.call("POST", "/api/quit", "{}")
	r.done()
	// again, Update now
	r = newFirstRig(t, c)
	r.wait(firstUpdate)
	r.call("POST", "/api/update", `{"now":true}`)
	res := r.done()
	if !res.done || res.code != 7 || len(fx.started) != 1 || strings.Join(fx.started[0][2:], " ") != "--launcher on" ||
		fx.file("Start-Client.exe") != "client v0.6" {
		t.Fatalf("Update now: %+v, started %v\n%s", res, fx.started, r.out.String())
	}
	if !strings.Contains(r.out.String(), "v0.6 installed") {
		t.Errorf("no install line\n%s", r.out.String())
	}
	if _, err := http.Get(r.base + "/"); err == nil {
		t.Error("the page still answers after the new program started")
	}
}

// Start-Client in launcher mode on a release folder without the game: the page's first start (the named source
// pre-entered), then the same page (address, token) in main; Quit ends it. With launcher off nothing of this runs:
// the console's question and AskZip are gamezip_test.go's (TestDownloadAfterTheQuestion, TestDownloadDeclined,
// TestReleaseSetupWithGameSource) and upd3_test.go's (TestUpdateYes, TestUpdateNotNow, TestRunClientUpdates).
func TestRunClientFirstStart(t *testing.T) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	noDownloads(t)
	dir := release(t)
	body, err := os.ReadFile(filepath.Join(dir, archive.GameZipName))
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, archive.GameZipName))
	url, n := zipServer(t, body)
	urlFile := filepath.Join(t.TempDir(), "url.txt")
	out := &syncBuffer{}
	done := make(chan int, 1)
	args := []string{"--launcher", "on", "--non-interactive", "--test-lane", "Q", "--test-park", "--" + LauncherURLFlag, urlFile,
		"--launcher-addr", fsPage + ":0", "--tunnel-address", pgClient, "--skin-download", "off", "--map-download", "off",
		"--game-source", url}
	go func() { done <- RunClient(args, IO{In: strings.NewReader(""), Out: out, ExeDir: dir}) }()
	r := &firstRig{t: t, out: out, urlF: urlFile}
	deadline := time.Now().Add(60 * time.Second)
	for r.base == "" {
		if b, err := os.ReadFile(urlFile); err == nil && strings.Contains(string(b), "#t=") {
			r.base, r.token, _ = strings.Cut(strings.TrimSpace(string(b)), "/#t=")
		}
		select {
		case code := <-done:
			t.Fatalf("Start-Client ended: %d\n%s", code, out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("no page\n%s", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	st := r.wait(firstAsk)
	if st.First.Source != url || st.First.Folder != filepath.Join(dir, DefaultFolder) {
		t.Fatalf("the screen: %+v", st.First)
	}
	r.call("POST", "/api/first", post(url, "", filepath.Join(dir, DefaultFolder)))
	deadline = time.Now().Add(60 * time.Second)
	for {
		code, a := r.call("GET", "/api/state", "")
		if code == 200 && a["state"] == launcherMain {
			if _, ok := a["first"]; ok {
				t.Error("main's state carries first")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no main: %v\n%s", a, out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, a := r.call("POST", "/api/quit", "{}"); code != 200 {
		t.Fatalf("quit: %d %v", code, a)
	}
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d\n%s", code, out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("Start-Client didn't end\n%s", out.String())
	}
	text := out.String()
	for _, want := range []string{"The game isn't set up yet", "state first", "launcher download from " + url,
		"[done]     client exe", "launcher the front runs for the game", "The launcher is ready (the same page: http://",
		"The launcher ends (the page's Quit)."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if c := strings.Count(text, "The launcher runs: "); c != 1 {
		t.Errorf("%d lines 'The launcher runs: ' (one page for the whole start)\n%s", c, text)
	}
	if strings.Contains(text, "[Y/n]") || strings.Contains(text, "Drag Dawngate.zip") || n.Load() != 1 {
		t.Errorf("the console asked, or %d requests\n%s", n.Load(), text)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, archive.GameZipName)); !bytes.Equal(b, body) {
		t.Error("no Dawngate.zip next to Start-Client")
	}
}
