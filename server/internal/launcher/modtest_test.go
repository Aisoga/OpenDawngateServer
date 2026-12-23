package launcher

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/dgserver"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/modedit"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/modc/modctest"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/synthzip"
	"dawngate/server/internal/store"
)

// The mod editor's Test (modtest.go), on a whole Start-Client: the launcher and the editor over their pages, a made-up
// game in which mods really build, both copies' real setups, This PC's real server. Only the windows and the game
// process are fakes.

// testClientEnv makes the test binary a Start-Client for the tests that kill it (runTests): a testClient as JSON.
const testClientEnv = "DG_LAUNCHER_TEST_START_CLIENT"

// testClient is one Start-Client on the release folder Dir.
type testClient struct {
	Dir, URLFile, Manifest string
	Editor                 string // the editor it opens ("": the mod editor)
	KillAt                 string // the process ends itself, as TerminateProcess does, when the console shows this
	Extra                  []string
}

func (c testClient) args() []string {
	k := extensionByID(firstNonEmpty(c.Editor, modEditorID))
	return append([]string{"--launcher", "on", "--" + LauncherURLFlag, c.URLFile, "--launcher-addr", pgPage + ":0",
		"--" + k.flag, "--" + k.flag + "-addr", "127.0.9.195:0", "--" + k.flag + "-pages", filepath.Join(c.Dir, "checkout", "web"),
		"--tunnel-address", pgClient, "--skin-download", "off", "--map-download", "off", "--discord", "off", "--test-lane", "Q"}, c.Extra...)
}

// watchedOut is the console; at is called once, on the goroutine that writes, when text shows.
type watchedOut struct {
	syncBuffer
	wmu  sync.Mutex
	text string
	from int // what was there before when doesn't count
	at   func()
}

func (w *watchedOut) Write(p []byte) (int, error) {
	n, err := w.syncBuffer.Write(p)
	w.wmu.Lock()
	var at func()
	if w.at != nil && strings.Contains(w.String()[w.from:], w.text) {
		at, w.at = w.at, nil
	}
	w.wmu.Unlock()
	if at != nil {
		at()
	}
	return n, err
}

func (w *watchedOut) when(text string, at func()) {
	w.wmu.Lock()
	w.text, w.from, w.at = text, len(w.String()), at
	w.wmu.Unlock()
}

// clientChild is the killed Start-Client's process.
func clientChild(spec string) int {
	var c testClient
	if err := json.Unmarshal([]byte(spec), &c); err != nil {
		panic(err)
	}
	b, err := os.ReadFile(c.Manifest)
	if err != nil {
		panic(err)
	}
	var files []archive.File
	if err := json.Unmarshal(b, &files); err != nil {
		panic(err)
	}
	manifest = archive.NewManifest(files)
	if c.Editor == mapEditorID {
		setupMapBuild = madeUpMap
	}
	clientRunning = func() bool { return false }
	launcherOpenWindow = func(io.Writer, string, string) *appWindow { return &appWindow{closed: make(chan struct{})} }
	editorOpenWindow = func(out io.Writer, url string, spec windowSpec) editorWindow {
		spec.started(4711)
		spec.revealed()
		return &fakeEditorWindow{spec: spec, url: url, closed: make(chan struct{}), unseen: make(chan struct{})}
	}
	launcherStartGame = func(string, StartOptions) (gameProcess, error) { return newFakeProcess(301), nil }
	out := &watchedOut{}
	if c.KillAt != "" {
		out.when(c.KillAt, func() {
			os.Stdout.WriteString(out.String())
			p, _ := os.FindProcess(os.Getpid())
			p.Kill()
			select {}
		})
	}
	code := RunClient(c.args(), IO{In: strings.NewReader(""), Out: io.MultiWriter(out, os.Stdout), ExeDir: c.Dir})
	return code
}

// modTestRig is a release folder with a made-up game that mods build in, and a player's own mods.
type modTestRig struct {
	t        *testing.T
	k        knownExtension // the editor whose Test it is
	saved    string         // what is open in it: tm_edit, or the map CM_Ring
	dir      string
	l        setup.Layout
	manifest string

	mu     sync.Mutex
	games  []*fakeProcess
	inCopy []map[string]string // the player copy's mods at each game's start
	inHost []map[string]string
	maps   []map[string]string // the player copy's maps then
	inPC   []map[string]string // the host copy's
	wins   []*appWindow
	eds    []*fakeEditorWindow
}

const ownMod = `{"format": 1, "id": "tm_own", "title": "The Player's Own", "interface": 1, "maps": "all",
  "rules": {"startLevel": 2}}`

const editedMod = `{
  "format": 1,
  "id": "tm_edit",
  "title": "In the Editor",
  "interface": 1,
  "maps": "all",
  "rules": {"gold": {"start": 700}, "respawn": {"base": 8}}
}
`

// newModTestRig: tm_edit is the mod in the editor; tm_own the player's own, played before.
func newModTestRig(t *testing.T) *modTestRig {
	t.Helper()
	return newTestRig(t, extensionByID(modEditorID))
}

// newTestRig is the rig for one editor. The map editor's (maptest_test.go) has two maps too: CM_Ring in the editor, and
// CM_Grove, which the player shows.
func newTestRig(t *testing.T, k knownExtension) *modTestRig {
	t.Helper()
	if testing.Short() {
		t.Skip("sets up made-up copies and binds test addresses")
	}
	r := &modTestRig{t: t, k: k, saved: "tm_edit", dir: release(t)}
	r.l = setup.Layout{Root: filepath.Join(r.dir, DefaultFolder)}
	if k.id == mapEditorID {
		r.putMaps()
	}
	r.zip()
	maps := `"all"`
	if k.id == mapEditorID { // the made-up archives have no level that a mod's rules could change
		maps = fmt.Sprintf("[%q]", modc.ShippedTags[blaze.HostedLevel])
	}
	r.mod("tm_edit", strings.Replace(editedMod, `"all"`, maps, 1))
	r.mod("tm_own", strings.Replace(ownMod, `"all"`, maps, 1))
	web := filepath.Join(r.dir, "checkout", "web")
	os.MkdirAll(web, 0o755)
	os.WriteFile(filepath.Join(web, "index.html"), []byte("<!doctype html>"), 0o644)
	os.WriteFile(filepath.Join(r.dir, "checkout", extensionManifest), []byte(goodEditor(k)), 0o644)
	ow, oe, og := launcherOpenWindow, editorOpenWindow, launcherStartGame
	t.Cleanup(func() { launcherOpenWindow, editorOpenWindow, launcherStartGame = ow, oe, og })
	launcherOpenWindow = func(io.Writer, string, string) *appWindow {
		w := &appWindow{closed: make(chan struct{})}
		r.mu.Lock()
		r.wins = append(r.wins, w)
		r.mu.Unlock()
		return w
	}
	editorOpenWindow = func(out io.Writer, url string, spec windowSpec) editorWindow {
		w := &fakeEditorWindow{spec: spec, url: url, closed: make(chan struct{}), unseen: make(chan struct{})}
		spec.started(4711)
		spec.revealed()
		r.mu.Lock()
		r.eds = append(r.eds, w)
		r.mu.Unlock()
		return w
	}
	launcherStartGame = func(copy string, o StartOptions) (gameProcess, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		g := newFakeProcess(300 + len(r.games))
		r.games = append(r.games, g)
		r.inCopy = append(r.inCopy, installedModVersions(copy))
		r.inHost = append(r.inHost, installedModVersions(r.l.HostCopy()))
		r.maps = append(r.maps, installedMaps(copy))
		r.inPC = append(r.inPC, installedMaps(r.l.HostCopy()))
		return g, nil
	}
	return r
}

// zip replaces the release's archive with one of the synthetic build and modctest's made-up game data.
func (r *modTestRig) zip() {
	r.t.Helper()
	files := synthzip.Files(r.t)
	made := r.t.TempDir()
	if err := modctest.Write(made); err != nil {
		r.t.Fatal(err)
	}
	filepath.WalkDir(made, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(made, p)
			files[filepath.ToSlash(rel)], _ = os.ReadFile(p)
		}
		return err
	})
	files["game/Data/AssetData.snap"] = withMarkerset(r.t, files["game/Data/AssetData.snap"])
	if r.k.id == mapEditorID {
		for _, n := range mapc.Sources { // madeUpMap doesn't read them
			if files[n] == nil {
				files[n] = snap.Pack([]snap.File{{Name: "made-up.txt", Data: []byte(n)}})
			}
		}
	}
	var names []string
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	var mf []archive.File
	for _, n := range names {
		e, _ := w.CreateHeader(&zip.FileHeader{Name: archive.Top + "/" + n, Method: zip.Deflate, Modified: synthzip.When})
		e.Write(files[n])
		sum := sha256.Sum256(files[n])
		mf = append(mf, archive.File{Path: archive.Top + "/" + n, Size: int64(len(files[n])), SHA256: hex.EncodeToString(sum[:])})
	}
	w.Close()
	if err := os.WriteFile(filepath.Join(r.dir, archive.GameZipName), b.Bytes(), 0o644); err != nil {
		r.t.Fatal(err)
	}
	manifest = archive.NewManifest(mf)
	r.manifest = filepath.Join(r.t.TempDir(), "manifest.json")
	j, _ := json.Marshal(mf)
	os.WriteFile(r.manifest, j, 0o644)
}

// withMarkerset gives the made-up level the list the Halloween step extends.
func withMarkerset(t *testing.T, b []byte) []byte {
	t.Helper()
	ts, err := assetdata.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(b)
	if err != nil {
		t.Fatal(err)
	}
	var out []snap.File
	for _, e := range a.Entries {
		d, err := a.Read(e)
		if err != nil {
			t.Fatal(err)
		}
		if e.Name == "AssetData/Binary/SM_Map_v5.Level.bin" {
			o, err := ts.ParseExact(ts.Type("Level"), d)
			if err != nil {
				t.Fatal(err)
			}
			m := assetdata.NewObject()
			m.Set("markersetAsset", "Made_Up.Markerset")
			o.Set("markersets", []any{m})
			if d, err = ts.Write(ts.Type("Level"), o, assetdata.WriteOptions{}); err != nil {
				t.Fatal(err)
			}
		}
		out = append(out, snap.File{Name: e.Name, Data: d})
	}
	return snap.Pack(out)
}

func (r *modTestRig) mod(id, doc string) {
	r.t.Helper()
	dir := filepath.Join(ModsDir(r.dir), id)
	os.MkdirAll(dir, 0o755)
	if err := os.WriteFile(filepath.Join(dir, "mod.json"), []byte(doc), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *modTestRig) modFile(id string) string {
	b, err := os.ReadFile(filepath.Join(ModsDir(r.dir), id, "mod.json"))
	if err != nil {
		r.t.Fatal(err)
	}
	return string(b)
}

func (r *modTestRig) game(n int) *fakeProcess {
	r.t.Helper()
	r.until("a game's start", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.games) >= n })
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.games[n-1]
}

func (r *modTestRig) gameCount() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.games) }

func (r *modTestRig) lastEditor() *fakeEditorWindow {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.eds[len(r.eds)-1]
}

func (r *modTestRig) until(what string, ok func() bool) {
	r.t.Helper()
	for deadline := time.Now().Add(60 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			r.t.Fatalf("waited in vain for %s", what)
		}
	}
}

// client is a running Start-Client.
type client struct {
	r            *modTestRig
	out          *watchedOut
	done         chan int
	page, editor [2]string // address, token
}

func pageOf(file string) (p [2]string) {
	if b, err := os.ReadFile(file); err == nil {
		p[0], p[1], _ = strings.Cut(strings.TrimSpace(string(b)), "/#t=")
	}
	return p
}

// start runs Start-Client in this process.
func (r *modTestRig) start(extra ...string) *client {
	r.t.Helper()
	tc := testClient{Dir: r.dir, Editor: r.k.id, URLFile: filepath.Join(r.t.TempDir(), "url.txt"), Extra: extra}
	c := &client{r: r, out: &watchedOut{}, done: make(chan int, 1)}
	go func() { c.done <- RunClient(tc.args(), IO{In: strings.NewReader(""), Out: c.out, ExeDir: r.dir}) }()
	r.t.Cleanup(func() {
		if r.t.Failed() {
			r.t.Logf("the console:\n%s", c.out.String())
		}
	})
	r.until("the pages", func() bool {
		c.page, c.editor = pageOf(tc.URLFile), pageOf(editorURLFile(tc.URLFile, r.k.id))
		select {
		case code := <-c.done:
			r.t.Fatalf("Start-Client ended: %d\n%s", code, c.out.String())
		default:
		}
		return c.page[1] != "" && c.editor[1] != ""
	})
	c.firstLook()
	return c
}

// firstLook waits for the launcher's first look at This PC: before it a login doesn't know that no password is needed,
// and a kept login doesn't count yet.
func (c *client) firstLook() {
	c.r.t.Helper()
	c.r.until("the first look at This PC", func() bool {
		for _, s := range c.state().Servers {
			if s.Tag == ThisPCTag {
				return s.Signup != ""
			}
		}
		return false
	})
}

// quit ends Start-Client by its page.
func (c *client) quit() {
	c.r.t.Helper()
	c.call("POST", "/api/quit", "{}", nil)
	c.r.mu.Lock()
	for _, w := range c.r.eds {
		w.shut()
	}
	c.r.mu.Unlock()
	c.ended()
}

func (c *client) ended() {
	c.r.t.Helper()
	select {
	case code := <-c.done:
		if code != 0 {
			c.r.t.Fatalf("Start-Client: exit %d", code)
		}
	case <-time.After(60 * time.Second):
		c.r.t.Fatal("Start-Client didn't end")
	}
	// The run lock names its program's process, which a real Start-Client's end takes along. Here that is the test, which
	// goes on: a lock that couldn't be deleted (Windows refuses while a look at This PC reads the file) would hold the
	// folder against the next Start-Client in a process of its own.
	lock := filepath.Join(c.r.l.Root, setup.RunLockFile)
	c.r.until("the run lock's end", func() bool {
		err := os.Remove(lock)
		return err == nil || errors.Is(err, os.ErrNotExist)
	})
}

func httpCall(p [2]string, header, method, path, body string, v any) (int, string) {
	var rd io.Reader
	if method == "POST" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, p[0]+path, rd)
	if err != nil {
		return 0, err.Error()
	}
	req.Header.Set(header, p[1])
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if v != nil {
		json.Unmarshal(raw, v)
	}
	return resp.StatusCode, string(raw)
}

func (c *client) call(method, path, body string, v any) (int, string) {
	return httpCall(c.page, launcherTokenHeader, method, path, body, v)
}

func (c *client) edit(method, path, body string, v any) (int, string) {
	return httpCall(c.editor, c.r.k.header, method, path, body, v)
}

func (c *client) modSwitch(id string, on bool) { c.r.t.Helper(); c.contentSwitch("mod", id, on) }

func (c *client) contentSwitch(kind, id string, on bool) {
	c.r.t.Helper()
	if code, raw := c.call("POST", "/api/switch", fmt.Sprintf(`{"tag":"pc","kind":%q,"name":%q,"on":%v}`, kind, id, on), nil); code != 200 {
		c.r.t.Fatalf("the switch of %s: %d %s", id, code, raw)
	}
}

func (c *client) state() pageState {
	var st pageState
	c.call("GET", "/api/state", "", &st)
	return st
}

func (c *client) waitState(want string) pageState {
	c.r.t.Helper()
	var st pageState
	c.r.until("the launcher's state "+want, func() bool { st = c.state(); return st.State == want })
	return st
}

func (c *client) test(body string) {
	c.r.t.Helper()
	if code, raw := c.edit("POST", "/api/test/"+c.r.saved, body, nil); code != 200 {
		c.r.t.Fatalf("Test: %d %s", code, raw)
	}
}

// shownTest is a Test's status on either editor's page.
type shownTest struct {
	ID, Name, Pkg, Step, Phase, Text, Note, Error string
	Pct                                           int
	Running, Stopped                              bool
}

func (c *client) status() *shownTest {
	var v struct{ Test *shownTest }
	c.edit("GET", "/api/test", "", &v)
	return v.Test
}

// over waits for the Test's end.
func (c *client) over() shownTest {
	c.r.t.Helper()
	var st *shownTest
	c.r.until("the test's end", func() bool { st = c.status(); return st != nil && !st.Running })
	c.waitState(launcherMain)
	return *st
}

// play is a normal Play on This PC: a game with the player's own mods, a server without the test's arguments.
func (c *client) play() {
	t := c.r.t
	t.Helper()
	n := c.r.gameCount()
	if code, raw := c.call("POST", "/api/play", "{}", nil); code != 200 {
		t.Fatalf("Play: %d %s", code, raw)
	}
	g := c.r.game(n + 1)
	c.waitState(launcherInGame)
	c.r.until("This PC's server", func() bool {
		return strings.Count(c.out.String(), "the server runs on") > strings.Count(c.out.String(), "stopping the server")
	})
	c.r.mu.Lock()
	have, maps := c.r.inCopy[n], c.r.maps[n]
	c.r.mu.Unlock()
	host := installedModVersions(c.r.l.HostCopy())
	if len(have) != 1 || have["tm_own"] == "" {
		t.Errorf("the game copy's mods at a normal Play: %v", have)
	}
	if host["tm_edit"] != c.r.savedVersion() || host["tm_own"] != have["tm_own"] {
		t.Errorf("the match host's mods at a normal Play: %v", host)
	}
	if c.r.k.id == mapEditorID {
		if host := installedMaps(c.r.l.HostCopy()); len(maps) != 1 || maps["CM_Grove"] == "" || len(host) != 2 || host["CM_Grove"] != maps["CM_Grove"] {
			t.Errorf("the maps at a normal Play: the game's %v, the match host's %v", maps, host)
		}
	}
	g.end(0)
	c.waitState(launcherMain)
}

var savedVersions sync.Map

// savedVersion is the version of the saved tm_edit as a normal setup builds it ("" before the first Play).
func (r *modTestRig) savedVersion() string {
	v, _ := savedVersions.Load(r.dir)
	s, _ := v.(string)
	return s
}

// before plays once as a player does, with tm_own on and tm_edit off, and takes what a Test must not change.
func (r *modTestRig) before(c *client) (check func()) {
	r.t.Helper()
	if code, raw := c.call("POST", "/api/login", `{"tag":"pc","name":"kara","password":""}`, nil); code != 200 {
		r.t.Fatalf("login: %d %s", code, raw)
	}
	c.modSwitch("tm_edit", false)
	if r.k.id == mapEditorID {
		c.contentSwitch("map", "CM_Ring", false)
		c.contentSwitch("map", "CM_Grove", true)
	}
	c.r.until("This PC's server", func() bool { return strings.Contains(c.out.String(), "the server runs on") })
	savedVersions.Store(r.dir, installedModVersions(r.l.HostCopy())["tm_edit"])
	if r.savedVersion() == "" {
		r.t.Fatalf("tm_edit didn't build in the host copy: %v\n%s", installedModVersions(r.l.HostCopy()), c.out.String())
	}
	c.play()
	want := r.kept()
	return func() {
		r.t.Helper()
		if got := r.kept(); got != want {
			r.t.Errorf("a test changed the player's files:\n%s\nbefore:\n%s", got, want)
		}
		if fileExists(testDir(r.l.Root, r.k.id)) {
			r.t.Errorf("the test's folder is still there")
		}
	}
}

// kept is what belongs to the player: the mods and the launcher's choices, by their bytes.
func (r *modTestRig) kept() string {
	var out []string
	for _, dir := range []string{ModsDir(r.dir), MapsDir(r.dir), filepath.Join(r.l.Root, "servers"), filepath.Join(r.l.Root, "launcher")} {
		filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && !strings.HasPrefix(p, filepath.Join(r.l.Root, "launcher", "art")) {
				b, _ := os.ReadFile(p)
				b = lastUsed.ReplaceAll(b, nil)
				rel, _ := filepath.Rel(r.dir, p)
				out = append(out, fmt.Sprintf("%s %x", rel, sha256.Sum256(b)))
			}
			return nil
		})
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// a normal Play's own marks in bookmarks.json
var lastUsed = regexp.MustCompile(`"(last_used|lastUsed|used|checked|seen)": *"[^"]*",?`)

func dbBytes(t *testing.T, l setup.Layout) string {
	t.Helper()
	var out string
	for _, n := range []string{store.FileName, store.FileName + "-wal"} {
		b, err := os.ReadFile(filepath.Join(l.Data(), n))
		if err != nil && n == store.FileName {
			t.Fatal(err)
		}
		out += fmt.Sprintf("%s %d %x\n", n, len(b), sha256.Sum256(b))
	}
	return out
}

// child runs Start-Client in a process of its own that kills itself when text shows, after a Test was started.
func (r *modTestRig) child(text string) string {
	r.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		r.t.Fatal(err)
	}
	tc := testClient{Dir: r.dir, URLFile: filepath.Join(r.t.TempDir(), "url.txt"), Editor: r.k.id, Manifest: r.manifest, KillAt: text}
	spec, _ := json.Marshal(tc)
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(), testClientEnv+"="+string(spec))
	var out syncBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		cmd.Process.Kill()
		if r.t.Failed() {
			r.t.Logf("the child:\n%s", out.String())
		}
	}()
	c := &client{r: r}
	r.until("the child's pages", func() bool {
		select {
		case err := <-done:
			r.t.Fatalf("the child ended before its pages were there: %v", err)
		default:
		}
		c.page, c.editor = pageOf(tc.URLFile), pageOf(editorURLFile(tc.URLFile, r.k.id))
		return c.page[1] != "" && c.editor[1] != ""
	})
	c.firstLook()
	if code, raw := c.edit("POST", "/api/test/"+r.saved, `{"level": 9}`, nil); code != 200 {
		if code != 0 { // 0: killed before the answer
			r.t.Fatalf("the child's Test: %d %s\n%s", code, raw, out.String())
		}
	}
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		r.t.Fatalf("the child wasn't killed at %q\n%s", text, out.String())
	}
	return out.String()
}

// testSteps are the console's words at which a Test is cut off: in each step, before, in and after each copy's setup.
var testSteps = []string{
	": building", "stopping the server for a test", "the test's server plays with a copy", "client copy    Start-Client.exe makes",
	": preparing", "Setting up the game copy for", "is in both copies", ": starting", ": running",
}

func (c *client) gameLogin() {
	t := c.r.t
	t.Helper()
	g := fakeGame{t: t, ip: pgClient}
	conn := g.dial(DefaultFrontPorts.Blaze)
	defer conn.Close()
	g.start(conn)
	if rep := g.call(conn, 1, 0x28, 2, loginBody("")); rep.Type != fire.Reply {
		t.Fatalf("the game's login: %v %#x", rep.Type, rep.Error)
	}
	c.waitMessage("Playing on ")
}

func (c *client) waitMessage(prefix string) {
	c.r.t.Helper()
	c.r.until("the message "+prefix, func() bool { return strings.HasPrefix(c.state().Message, prefix) })
}

// Two Tests of a mod and a normal Play before and after them, on one Start-Client; then a second Start-Client.
func TestModTest(t *testing.T) {
	lockAddresses(t)
	r := newModTestRig(t)
	c := r.start()
	check := r.before(c)
	var db string
	c.out.when("the test's server plays with a copy", func() { db = dbBytes(t, r.l) }) // no server has it open now
	if code, raw := c.edit("GET", "/api/state", "", nil); code != 200 || !strings.Contains(raw, `"test":{"enabled":true}`) {
		t.Fatalf("the editor's state: %d %s", code, raw)
	}
	c.test(`{"level": 5, "vim": 3000}`)
	r.game(2)
	st := c.waitState(launcherInGame)
	if st.Game == nil || !strings.HasSuffix(st.Message, "This PC (testing In the Editor) as kara") {
		t.Errorf("the launcher while a test runs: %q %+v", st.Message, st.Game)
	}
	if s := c.status(); s.Step != modedit.StepRunning || !s.Running || s.Pct != 100 || s.ID != "tm_edit" {
		t.Errorf("the test's status: %+v", s)
	}
	r.mu.Lock()
	inCopy, inHost, ed := r.inCopy[1], r.inHost[1], r.eds[0]
	r.mu.Unlock()
	if len(inCopy) != 1 || inCopy["tm_edit"] == "" || inCopy["tm_edit"] == r.savedVersion() || fmt.Sprint(inCopy) != fmt.Sprint(inHost) {
		t.Errorf("the copies' mods in the test: the game's %v, the host's %v, the saved one %s", inCopy, inHost, r.savedVersion())
	}
	b, err := os.ReadFile(filepath.Join(testDir(r.l.Root, r.k.id), "check", "tm_edit", "mod.json"))
	var made struct {
		Rules struct {
			StartLevel float64
			Gold       struct{ Start float64 }
			Respawn    struct{ Base float64 }
		}
	}
	if json.Unmarshal(b, &made); err != nil || made.Rules.StartLevel != 5 || made.Rules.Gold.Start != 3000 || made.Rules.Respawn.Base != 8 {
		t.Errorf("the test's mod: %v %s", err, b)
	}
	if ents, _ := os.ReadDir(filepath.Join(testDir(r.l.Root, r.k.id), "check")); len(ents) != 1 {
		t.Errorf("the test's mods folder: %v", ents)
	}
	ed.mu.Lock()
	if ed.front == 0 || ed.focus != 0 {
		t.Errorf("the editor's window at the game's start: %d %d", ed.front, ed.focus)
	}
	ed.mu.Unlock()
	c.gameLogin()
	// a second Test and a Play while one runs
	for _, call := range []func() (int, string){
		func() (int, string) { return c.edit("POST", "/api/test/tm_edit", "{}", nil) },
		func() (int, string) { return c.call("POST", "/api/play", "{}", nil) }} {
		if code, raw := call(); code != 409 {
			t.Errorf("a second start while a test runs: %d %s", code, raw)
		}
	}
	// the game ends with a result: in the copy
	st2, err := store.Open(filepath.Join(testDir(r.l.Root, r.k.id), "data", store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	if all, err := st2.FindAccounts("", 10); err != nil || len(all) != 1 {
		t.Errorf("the accounts in the test: %v %+v", err, all)
	} else if a, _ := st2.Account(all[0].UserID); a.Settings[blaze.SettingGuided] != "off" {
		t.Errorf("the Guided experience in the test, account %s: %q", all[0].Name, a.Settings)
	}
	now := time.Now()
	if _, err := st2.InsertMatch(store.Match{GameID: 1, Kind: "practice", Mode: "practice", Level: "SM_Map_v5", Winner: 1,
		Started: now, Ended: now, Seats: []store.MatchSeat{{Seat: 0, Bot: true, Team: 1}}}); err != nil {
		t.Fatal(err)
	}
	st2.Close()
	r.game(2).end(0)
	if s := c.over(); s.Error != "" || s.Stopped || s.Step != modedit.StepDone {
		t.Errorf("the test's end: %+v", s)
	}
	ed.mu.Lock()
	if ed.focus != 1 {
		t.Errorf("the editor came forward %d times after the game", ed.focus)
	}
	ed.mu.Unlock()
	if got := dbBytes(t, r.l); db == "" || got != db {
		t.Errorf("the player's accounts after a test with a finished game:\n%sbefore:\n%s", got, db)
	}
	check()

	// the second one with the mod's own values: the saved mod itself
	c.test(`{"level": 1, "vim": 700}`)
	r.game(3)
	c.waitState(launcherInGame)
	r.mu.Lock()
	inCopy = r.inCopy[2]
	r.mu.Unlock()
	if len(inCopy) != 1 || inCopy["tm_edit"] != r.savedVersion() {
		t.Errorf("a test at the normal values: %v, the saved mod %s", inCopy, r.savedVersion())
	}
	if code, raw := c.call("POST", "/api/game/close", "{}", nil); code != 200 { // the launcher's Close game ends it too
		t.Errorf("Close game: %d %s", code, raw)
	}
	c.over()
	check()
	c.play()
	check()
	c.quit()

	// the kept login, and local_trust: the next start plays without a login
	c = r.start()
	st = c.waitState(launcherMain)
	if st.Account == nil || st.Account.Name != "kara" {
		t.Errorf("the account after a test and a new start: %+v", st.Account)
	}
	n := r.gameCount()
	if code, raw := c.call("POST", "/api/play", "{}", nil); code != 200 {
		t.Fatalf("Play: %d %s", code, raw)
	}
	r.game(n + 1)
	c.waitState(launcherInGame)
	c.gameLogin()
	r.game(n + 1).end(0)
	c.waitState(launcherMain)
	c.quit()
}

// Stop in every step.
func TestEditorTestStop(t *testing.T) { forEditors(t, testEditorTestStop) }

func testEditorTestStop(t *testing.T, k knownExtension) {
	lockAddresses(t)
	r := newTestRig(t, k)
	c := r.start()
	check := r.before(c)
	for _, at := range testSteps {
		games := r.gameCount()
		stopped := make(chan string, 1)
		c.out.when(at, func() {
			go func() {
				code, raw := c.edit("POST", "/api/test-stop", "{}", nil)
				stopped <- fmt.Sprint(code, " ", raw)
			}()
			time.Sleep(30 * time.Millisecond) // the step waits for the stop
		})
		c.test(`{"level": 7}`)
		s := c.over()
		if got := <-stopped; !strings.HasPrefix(got, "200 ") {
			t.Errorf("stop at %q: %s", at, got)
		}
		if !s.Stopped || s.Error != "" {
			t.Errorf("stopped at %q: %+v", at, s)
		}
		if st := c.state(); st.Error != "" || st.Game != nil {
			t.Errorf("the launcher after a stop at %q: %q %+v", at, st.Error, st.Game)
		}
		if n := r.gameCount(); n > games && at != ": running" && at != ": starting" {
			t.Errorf("a game started after a stop at %q", at)
		}
		check()
		c.play()
	}
	if code, raw := c.edit("POST", "/api/test-stop", "{}", nil); code != 409 || !strings.Contains(raw, "No test is running.") {
		t.Errorf("Stop without a test: %d %s", code, raw)
	}
	c.quit()
}

// Quit in every step, and the windows closed during a test.
func TestEditorTestQuit(t *testing.T) { forEditors(t, testEditorTestQuit) }

func testEditorTestQuit(t *testing.T, k knownExtension) {
	lockAddresses(t)
	r := newTestRig(t, k)
	c := r.start()
	check := r.before(c)
	for _, at := range testSteps {
		quit := make(chan bool, 1)
		c.out.when(at, func() {
			go func() { c.call("POST", "/api/quit", "{}", nil); quit <- true }()
			time.Sleep(30 * time.Millisecond)
		})
		c.edit("POST", "/api/test/"+r.saved, `{"level": 7}`, nil)
		<-quit
		r.lastEditor().shut()
		c.ended()
		check()
		c = r.start()
		c.waitState(launcherMain)
		c.play()
		check()
	}
	// the launcher's window, then the editor's: Start-Client goes on until the game ends, then ends itself
	n := r.gameCount()
	c.test("{}")
	r.game(n + 1)
	c.waitState(launcherInGame)
	r.mu.Lock()
	w := r.wins[len(r.wins)-1]
	r.mu.Unlock()
	close(w.closed)
	r.lastEditor().shut()
	select {
	case <-c.done:
		t.Fatal("Start-Client ended while a test's game runs")
	case <-time.After(300 * time.Millisecond):
	}
	r.game(n + 1).end(0)
	c.ended()
	check()
	c = r.start()
	c.waitState(launcherMain)
	c.play()
	c.quit()
}

// Start-Client killed in every step (a process of its own), then started again.
func TestEditorTestKilled(t *testing.T) { forEditors(t, testEditorTestKilled) }

func testEditorTestKilled(t *testing.T, k knownExtension) {
	lockAddresses(t)
	r := newTestRig(t, k)
	c := r.start()
	check := r.before(c)
	c.quit()
	for _, at := range testSteps {
		if at == "stopping the server for a test" { // a start without a Play has none to stop
			continue
		}
		out := r.child(at)
		if !strings.Contains(out, at) || strings.Contains(out, "everything put back") {
			t.Errorf("killed at %q:\n%s", at, out)
		}
		left := fileExists(testDir(r.l.Root, r.k.id))
		c = r.start()
		c.waitState(launcherMain)
		if left && !strings.Contains(c.out.String(), "a test of "+k.name()+" was cut off") {
			t.Errorf("the start after a kill at %q doesn't say so", at)
		}
		check()
		c.play()
		check()
		c.quit()
		if at != ": building" && !left {
			t.Errorf("a kill at %q left no folder", at)
		}
	}
}

// Other mods with errors, two with the same map: the test starts all the same (A3).
func TestModTestBrokenNeighbours(t *testing.T) {
	lockAddresses(t)
	r := newModTestRig(t)
	maps := filepath.Join("..", "..", "testdata", "mods", "tm_maps", "maps")
	for _, id := range []string{"tm_twin", "tm_twine"} { // the made-up game can't build a map: the mod in the editor has none
		copyTree(t, maps, filepath.Join(ModsDir(r.dir), id, "maps"))
		r.mod(id, fmt.Sprintf(`{"format": 1, "id": %q, "title": "The Same Map", "maps": "own"}`, id))
	}
	r.mod("tm_broken", `{"format": 1, "id": "tm_broken", "title": "Broken", "rules": {"startLevel": 900}}`)
	r.mod("tm_noread", `{"format": 1,`)
	c := r.start()
	if code, raw := c.call("POST", "/api/login", `{"tag":"pc","name":"kara","password":""}`, nil); code != 200 {
		t.Fatalf("login: %d %s", code, raw)
	}
	for _, id := range []string{"tm_twin", "tm_twine", "tm_broken", "tm_own"} {
		c.modSwitch(id, true)
	}
	r.until("This PC's server", func() bool { return strings.Contains(c.out.String(), "the server runs on") })
	kept := r.kept()
	c.test(`{"level": 3}`)
	r.game(1)
	c.waitState(launcherInGame)
	r.mu.Lock()
	inCopy, inHost := r.inCopy[0], r.inHost[0]
	r.mu.Unlock()
	if len(inCopy) != 1 || inCopy["tm_edit"] == "" || fmt.Sprint(inCopy) != fmt.Sprint(inHost) {
		t.Errorf("the copies' mods: %v %v", inCopy, inHost)
	}
	r.game(1).end(0)
	if s := c.over(); s.Error != "" {
		t.Errorf("the end: %+v", s)
	}
	if got := r.kept(); got != kept {
		t.Errorf("the player's files:\n%s\nbefore:\n%s", got, kept)
	}
	c.quit()
}

// What can't be copied stops a test before a copy or a setting changed; a mod with a mistake names its field.
func TestModTestRefused(t *testing.T) {
	lockAddresses(t)
	r := newModTestRig(t)
	c := r.start()
	refused := func(id, body string, code int, name, want string) {
		t.Helper()
		var v struct {
			Code, Error string
			Finding     *struct{ Path string }
		}
		got, raw := c.edit("POST", "/api/test/"+id, body, &v)
		if got != code || v.Code != name || !strings.Contains(v.Error+" "+raw, want) {
			t.Errorf("Test %s %s: %d %s, want %d %s %q", id, body, got, raw, code, name, want)
		}
	}
	check := r.before(c)
	c.quit() // This PC's own server ends: its database is whole in its file
	c = r.start()
	c.waitState(launcherMain)
	db := dbBytes(t, r.l)
	refused("tm_edit", `{"level": 21}`, 422, "level", "from 1 to 20")
	refused("tm_edit", `{"level": 1.5}`, 422, "level", "from 1 to 20")
	refused("tm_edit", `{"vim": 20001}`, 422, "vim", "0 to 20000")
	refused("tm_edit", `{"base": "0000"}`, 409, "changed", "")
	refused("tm_none", "{}", 404, "gone", "")
	r.mod("tm_bad", `{"format": 1, "id": "tm_bad", "title": "Bad", "rules": {"startLevel": 900}}`)
	refused("tm_bad", "{}", 422, "errors", "startLevel")
	os.RemoveAll(filepath.Join(ModsDir(r.dir), "tm_bad"))
	if out := c.out.String(); strings.Contains(out, "launcher test tm_") {
		t.Errorf("a refused test did something:\n%s", out)
	}
	check()

	// This PC is the folder's own Start-Server
	lock := filepath.Join(r.l.Root, setup.RunLockFile)
	if err := os.WriteFile(lock, []byte(fmt.Sprintf("pid = %d\nprogram = Start-Server.exe\n", os.Getppid())), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("tm_edit", "{}", 409, "test", "Start-Server.exe is running")
	os.Remove(lock)

	orig := copyServerData
	t.Cleanup(func() { copyServerData = orig })
	copyServerData = func(from, to string) error { return errors.New("There is not enough space on the disk.") }
	host := treeStamp(r.l.HostCopy())
	player := treeStamp(r.l.ClientCopy())
	c.test("{}")
	s := c.over()
	if !strings.HasPrefix(s.Error, "Building your mod didn't work. "+errTestData) {
		t.Errorf("a failed copy of the accounts: %q", s.Error)
	}
	if treeStamp(r.l.HostCopy()) != host || treeStamp(r.l.ClientCopy()) != player || dbBytes(t, r.l) != db {
		t.Error("a failed copy of the accounts changed something")
	}
	if st := c.state(); st.Error != "" {
		t.Errorf("the launcher's page shows the test's failure: %q", st.Error)
	}
	copyServerData = orig
	check()
	c.play()
	c.quit()
}

// treeStamp is a folder's files with their sizes and times.
func treeStamp(dir string) string {
	var b strings.Builder
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			st, _ := d.Info()
			fmt.Fprintf(&b, "%s %d %d\n", p, st.Size(), st.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

// This PC with a server that doesn't end when it is told to: no login and no Play gets it again.
func TestThisPCServerStays(t *testing.T) {
	dir := release(t)
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	orig := stopWait
	stopWait = 50 * time.Millisecond
	t.Cleanup(func() { stopWait = orig })
	pc := newThisPC(IO{Out: io.Discard}, l, thisPCFront, filepath.Join(dir, "host"), Config{}, bm, false, true)
	pc.findZip = func() (string, error) { return filepath.Join(dir, "Dawngate.zip"), nil }
	var mu sync.Mutex
	var runs []string
	end := make(chan struct{})
	pc.run = func(flags []string, h dgserver.Hooks) int {
		mu.Lock()
		runs = append(runs, strings.Join(flags, " "))
		first := len(runs) == 1
		mu.Unlock()
		h.Started(dgserver.Info{})
		<-h.Stop
		if first {
			<-end
		}
		return 0
	}
	defer pc.Close()
	if _, err := pc.Ensure(60 * time.Second); err != nil {
		t.Fatal(err)
	}
	pc.SetTest(&serverTest{id: "tm_edit", mods: "T", level: "SM_Map_v5", data: "D"})
	if f := strings.Join(pc.flags(), " "); !strings.Contains(f, " --mods=T --test-mod=tm_edit --custom-mods=none --reset-mod-rating= "+
		"--map=SM_Map_v5 --custom-maps=none --data=D --discord-webhook=") {
		t.Errorf("a test's flags: %s", f)
	}
	pc.SetTest(nil)
	if f := strings.Join(pc.flags(), " "); strings.Contains(f, "--test-mod") || strings.Contains(f, "--data=D") {
		t.Errorf("the flags without a test: %s", f)
	}
	if err := pc.stopServer("the end of the test"); !errors.Is(err, errServerStays) {
		t.Errorf("stopServer: %v", err)
	}
	if _, err := pc.Ensure(time.Millisecond); err == nil || asFrontError(err).code != FrontErrThisPCFailed ||
		!strings.Contains(err.Error(), "hasn't ended yet") {
		t.Errorf("a login while it stays: %v", err)
	}
	if err := pc.gone(); !errors.Is(err, errServerStays) {
		t.Errorf("Play while it stays: %v", err)
	}
	close(end)
	eventually(t, "its end", func() bool { return pc.gone() == nil })
	if _, err := pc.Ensure(60 * time.Second); err != nil {
		t.Errorf("the next login: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(runs) != 2 {
		t.Errorf("%d starts", len(runs))
	}
}

// testServer's fake for the launcher's own refusals and texts.
type fakeTestServer struct {
	mu      sync.Mutex
	held    *setup.RunLock
	test    *serverTest
	stopErr error
	err     error
	state   string
	pct     int
	failure string
}

func (f *fakeTestServer) SetTest(t *serverTest) { f.mu.Lock(); f.test = t; f.mu.Unlock() }
func (f *fakeTestServer) stopServer(string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopErr
}
func (f *fakeTestServer) folderServer() (setup.RunLock, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.held != nil {
		return *f.held, true
	}
	return setup.RunLock{}, false
}
func (f *fakeTestServer) ensureTest(*serverTest, time.Duration) (Bookmark, error) {
	return Bookmark{}, f.err
}
func (f *fakeTestServer) status() (string, int) { return f.state, f.pct }
func (f *fakeTestServer) whyFailed() string     { return f.failure }

func newFakeTestRig(t *testing.T) (*loginRig, *fakeTestServer) {
	r := newLoginRig(t)
	pc := &fakeTestServer{}
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "copy", "game"), 0o755)
	os.WriteFile(filepath.Join(dir, "copy", "game", "Dawngate.exe"), nil, 0o644)
	r.app.game.test = &launcherTest{data: dir, mapsDir: filepath.Join(dir, "maps"), copy: filepath.Join(dir, "copy"),
		pc: pc, endSession: func(string) bool { return false }}
	return r, pc
}

func fakeRequest() modedit.TestRequest {
	return modedit.TestRequest{ID: "tm_edit", Title: "In the Editor", Mod: &modc.Mod{},
		Make: func(dir string) (string, error) { return filepath.Join(dir, "check"), nil }}
}

func TestModTestRefusals(t *testing.T) {
	r, pc := newFakeTestRig(t)
	g := modGame{r.app}
	want := func(text string) {
		t.Helper()
		if got := g.Refusal(); !strings.Contains(got, text) || text == "" && got != "" {
			t.Errorf("refusal %q, want %q", got, text)
		}
		if text != "" {
			if err := g.Start(fakeRequest()); err == nil || err.Error() != g.Refusal() {
				t.Errorf("a start with %q: %v", text, err)
			}
		}
	}
	want("Log in to This PC in the launcher first")
	if err := r.app.Login(ThisPCTag, "kara", "", false); err != nil {
		t.Fatal(err)
	}
	want("")
	pc.held = &setup.RunLock{Program: "Start-Server.exe", Pid: 12}
	want("This folder's Start-Server.exe is running (pid 12)")
	pc.held = nil
	r.app.game.otherGame = func() bool { return true }
	want("A game from an earlier start still runs")
	r.app.game.otherGame = nil
	exe := filepath.Join(r.app.game.test.copy, "game", "Dawngate.exe")
	os.Remove(exe)
	want("isn't set up yet")
	os.WriteFile(exe, nil, 0o644)
	r.app.mu.Lock()
	r.app.state = launcherPreparing
	r.app.mu.Unlock()
	want("The launcher is starting a game")
	r.app.mu.Lock()
	r.app.state, r.app.busy = launcherMain, true
	r.app.mu.Unlock()
	want("changing its server list")
	r.app.mu.Lock()
	r.app.busy = false
	r.app.mu.Unlock()
	game := r.play("made-up")
	want("A game is running")
	game.end(0)
	r.waitState(launcherMain)
	if st := g.Status(); st != nil {
		t.Errorf("refused tests left a status: %+v", st)
	}
	r.app.game.test = nil
	want("Test needs the server on this PC")
}

// A failed step names itself and what to do; the launcher selects nothing else, and a server that stays is said there.
func TestModTestFailures(t *testing.T) {
	r, pc := newFakeTestRig(t)
	g := modGame{r.app}
	over := func() modedit.TestStatus {
		t.Helper()
		eventually(t, "the test's end", func() bool { s := g.Status(); return s != nil && !s.Running })
		r.waitState(launcherMain)
		return *g.Status()
	}
	r.app.Login(ThisPCTag, "kara", "", false)
	pc.err, pc.failure = errors.New("x"), "The match host's copy: a step FAILED"
	if err := g.Start(fakeRequest()); err != nil {
		t.Fatal(err)
	}
	if s := over(); s.Error != "Building your mod didn't work. The match host's copy: a step FAILED. Then press Test again." {
		t.Errorf("the server's failure: %q", s.Error)
	}
	pc.err, pc.failure = nil, ""
	r.app.game.prepare = func(string, io.Writer) error { return errors.New("the disk is full") }
	g.Start(fakeRequest())
	if s := over(); s.Error != "Preparing the game didn't work. The disk is full. Then press Test again." {
		t.Errorf("the copy's failure: %q", s.Error)
	}
	r.app.game.prepare = func(string, io.Writer) error { return nil }
	start := r.app.game.start
	r.app.game.start = func() (gameProcess, error) { return nil, errors.New("The game didn't start") }
	g.Start(fakeRequest())
	if s := over(); !strings.HasPrefix(s.Error, "Starting the game didn't work. ") {
		t.Errorf("the start's failure: %q", s.Error)
	}
	r.app.game.start = start
	if st := r.app.State(); st.Error != "" || st.Selected != "a" {
		t.Errorf("the launcher after failed tests: %q, %s selected", st.Error, st.Selected)
	}
	// a crash: said on the editor's page
	g.Start(fakeRequest())
	r.waitState(launcherInGame)
	if pc.test == nil || pc.test.level != "SM_Map_v5" {
		t.Errorf("the server's test: %+v", pc.test)
	}
	r.launcherRig.mu.Lock()
	last := r.games[len(r.games)-1]
	r.launcherRig.mu.Unlock()
	last.end(0xC0000005)
	if s := over(); !strings.Contains(s.Error, "Press Test to try it again.") {
		t.Errorf("a crash: %+v", s)
	}
	// the server doesn't end after the test
	g.Start(fakeRequest())
	r.waitState(launcherInGame)
	pc.mu.Lock()
	pc.stopErr = errServerStays
	pc.mu.Unlock()
	if err := g.Stop(); err != nil {
		t.Fatal(err)
	}
	if s := over(); s.Error != errServerStays.Error() || !s.Stopped {
		t.Errorf("a server that stays: %+v", s)
	}
	if st := r.app.State(); !strings.Contains(st.Error, "hasn't ended yet") || pc.test != nil {
		t.Errorf("the launcher then: %q, the server's test %+v", st.Error, pc.test)
	}
}

func TestTestLevel(t *testing.T) {
	maps := t.TempDir()
	copyTree(t, filepath.Join("..", "..", "testdata", "maps", "CM_Grove"), filepath.Join(maps, "CM_Grove"))
	folder, _ := mapc.ReadFolder(maps)
	if len(folder) != 1 {
		t.Fatalf("the maps folder: %v", folder)
	}
	list := func(names ...string) *modc.Mod {
		return &modc.Mod{Maps: &modc.MapSet{Mode: modc.MapsList, List: names}}
	}
	for _, c := range []struct {
		m    *modc.Mod
		want string
		err  string
	}{
		{&modc.Mod{}, "SM_Map_v5", ""},
		{list("sm"), "SM_Map_v5", ""},
		{list("mm"), "MM_Map_v3", ""},
		{list("CM_Grove", "mm"), "MM_Map_v3", ""},
		{list("cm_grove"), "CM_Grove", ""},
		{list("CM_Elsewhere"), "", "None of the maps"},
	} {
		got, err := testLevel(maps, c.m)
		if got != c.want || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%+v: %q %v", c.m.Maps, got, err)
		}
	}
	own, err := modc.Load(filepath.Join("..", "..", "testdata", "mods", "tm_maps"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testLevel(maps, own); err == nil || !strings.Contains(err.Error(), "only be played on its own maps") {
		t.Errorf("a mod of its own maps: %v", err)
	}
}

func TestCopyServerData(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "a", "b")
	for _, n := range []string{"accounts.db", "accounts.db-wal", "accounts.db-shm", "accounts.db.schema-16.bak", "content.json"} {
		os.WriteFile(filepath.Join(from, n), []byte(n), 0o644)
	}
	os.MkdirAll(filepath.Join(from, "site"), 0o755)
	if err := copyServerData(from, to); err != nil {
		t.Fatal(err)
	}
	var got []string
	ents, _ := os.ReadDir(to)
	for _, e := range ents {
		got = append(got, e.Name())
	}
	if strings.Join(got, " ") != "accounts.db accounts.db-wal content.json" {
		t.Errorf("copied: %v", got)
	}
	if err := copyServerData(filepath.Join(from, "none"), to); err != nil {
		t.Errorf("no data folder yet: %v", err)
	}
	if ents, _ := os.ReadDir(to); len(ents) != 0 {
		t.Errorf("an older copy stayed: %v", ents)
	}
}

// A test starts with the Guided experience off, for a new player and for one who ticked the box; ticking it in the test
// (guided.set stores "" or "on") and the test itself leave the player's own accounts as they were.
func TestGuidedOffInTest(t *testing.T) {
	from, to := t.TempDir(), filepath.Join(t.TempDir(), "data")
	setting := func(dir, name, set string) string {
		s, err := store.Open(filepath.Join(dir, store.FileName))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		a, first, err := s.Login(name, time.Now())
		if err != nil || first && dir == to {
			t.Fatalf("%s: %v %v", name, first, err)
		}
		if set != "" {
			if a, err = s.Update(a.UserID, func(a *store.Account) { a.Settings[blaze.SettingGuided], a.XP = set, 100 }); err != nil {
				t.Fatal(err)
			}
		}
		return a.Settings[blaze.SettingGuided]
	}
	setting(from, "new", "")
	setting(from, "ticked", "on")
	if err := copyServerData(from, to); err != nil {
		t.Fatal(err)
	}
	if err := (&thisPC{localTrust: true}).guidedOffIn(to, "first", ""); err != nil { // logged in to in the launcher only, never in a game
		t.Fatal(err)
	}
	for _, n := range []string{"new", "ticked", "first"} {
		if v := setting(to, n, ""); v != "off" {
			t.Errorf("%s in the test: %q", n, v)
		}
	}
	setting(to, "new", "on") // ticked in the test
	for n, want := range map[string]string{"new": "", "ticked": "on"} {
		if v := setting(from, n, ""); v != want {
			t.Errorf("%s's own setting after the test: %q, want %q", n, v, want)
		}
	}
	bad := t.TempDir()
	os.WriteFile(filepath.Join(bad, store.FileName), []byte(strings.Repeat("not a database ", 100)), 0o644)
	if err := (&thisPC{localTrust: true}).guidedOffIn(bad, "first", ""); err == nil {
		t.Error("a file that is no database: no error")
	}
}

// Test as the first use of This PC (a player copy, no match host and no data folder), and after an update that left an old
// content.json: the test's server gets the content this start's setup made.
func TestModTestFirstUse(t *testing.T) {
	lockAddresses(t)
	r := newModTestRig(t)
	c := r.start()
	r.before(c)
	c.quit()
	content := r.l.Content()
	made, err := os.ReadFile(content)
	if err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"", `{"format": "an earlier release's"}`} {
		os.RemoveAll(r.l.HostCopy())
		os.RemoveAll(r.l.Data())
		if old != "" {
			os.MkdirAll(r.l.Data(), 0o755)
			os.WriteFile(content, []byte(old), 0o644)
		}
		c = r.start() // the name last played with is the login
		c.waitState(launcherMain)
		if isThere(filepath.Join(r.l.HostCopy(), "game")) {
			t.Fatal("the start already set up the match host")
		}
		n := r.gameCount()
		c.test("{}")
		r.game(n + 1)
		c.waitState(launcherInGame)
		got, err := os.ReadFile(filepath.Join(testDir(r.l.Root, r.k.id), "data", filepath.Base(content)))
		if err != nil || !bytes.Equal(got, made) {
			t.Errorf("content.json was %q: the test's is %.80q (%v)", old, got, err)
		}
		r.game(n + 1).end(0)
		if s := c.over(); s.Error != "" {
			t.Errorf("the test: %+v", s)
		}
		c.quit()
	}
}

func isThere(path string) bool { _, err := os.Stat(path); return err == nil }

// A Test that was stopped starts no server after its end, however late its wait for the server goes on.
func TestModTestStartsNothingLater(t *testing.T) {
	lockAddresses(t)
	var held atomic.Pointer[chan struct{}]
	orig := ensureWoke
	ensureWoke = func() {
		if h := held.Load(); h != nil {
			<-*h
		}
	}
	t.Cleanup(func() { ensureWoke = orig })
	r := newModTestRig(t)
	c := r.start()
	check := r.before(c)
	for _, at := range []string{"client copy    Start-Client.exe makes", ": preparing", ": starting"} {
		hold := make(chan struct{})
		held.Store(&hold)
		c.out.when(at, func() {
			go c.edit("POST", "/api/test-stop", "{}", nil)
			time.Sleep(30 * time.Millisecond)
		})
		c.test("{}")
		if s := c.over(); !s.Stopped || s.Error != "" {
			t.Errorf("stopped at %q: %+v", at, s)
		}
		n := len(c.out.String())
		held.Store(nil)
		close(hold)
		time.Sleep(time.Second)
		if later := c.out.String()[n:]; strings.Contains(later, "starting the server on this PC") {
			t.Errorf("stopped at %q: a server started after the test's end:\n%s", at, later)
		}
		if isThere(filepath.Join(r.l.Root, setup.RunLockFile)) {
			t.Errorf("stopped at %q: the folder's server lock is held", at)
		}
		for _, s := range c.state().Servers {
			if s.Tag == ThisPCTag && s.Status != thisPCLocal {
				t.Errorf("stopped at %q: This PC is %q", at, s.Status)
			}
		}
		check()
	}
	c.play()
	c.quit()
}

// With passwords on This PC (local_trust = off) and open sign-up a new name's account is made at the game's login too:
// in a test it is there already, with the Guided experience off.
func TestModTestGuidedPasswords(t *testing.T) {
	lockAddresses(t)
	r := newModTestRig(t)
	c := r.start("--local-trust", "off")
	c.waitState(launcherMain)
	if code, raw := c.call("POST", "/api/login", `{"tag":"pc","name":"nell","password":"Quiet-River-7"}`, nil); code != 200 {
		t.Fatalf("login: %d %s", code, raw)
	}
	c.test("{}")
	r.game(1)
	c.waitState(launcherInGame)
	c.gameLogin()
	guided := func(data string) string {
		s, err := store.Open(filepath.Join(data, store.FileName))
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		all, err := s.FindAccounts("", 10)
		if err != nil {
			t.Fatal(err)
		}
		var out string
		for _, a := range all {
			acct, _ := s.Account(a.UserID)
			out += a.Name + " " + acct.Settings[blaze.SettingGuided] + ";"
		}
		return out
	}
	if got := guided(filepath.Join(testDir(r.l.Root, r.k.id), "data")); got != "nell off;" {
		t.Errorf("the accounts in the test: %q", got)
	}
	r.game(1).end(0)
	c.over()
	c.quit()
	if got := guided(r.l.Data()); got != "" {
		t.Errorf("the player's own accounts after it: %q", got)
	}
}

// The starts without the launcher's Play, right after a Start-Client was killed in a Test: each installs what it did
// before there was a Test (launcher = off: the mods folder's mods as saved; picker = off: none).
func TestModTestOtherStarts(t *testing.T) {
	lockAddresses(t)
	r := newModTestRig(t)
	c := r.start()
	r.before(c)
	c.quit()
	port, _ := serveTunnelLogged(t, launchServer)
	for _, s := range []struct {
		flags []string
		want  string
	}{
		{[]string{"--launcher", "off"}, "tm_edit tm_own"},
		{[]string{"--picker", "off", "--server", launchServer, "--tunnel", "on", "--gateway-port", strconv.Itoa(port), "--trust"}, ""},
	} {
		r.child(": starting")
		if v := installedModVersions(r.l.ClientCopy()); len(v) != 1 || v["tm_edit"] == "" || v["tm_edit"] == r.savedVersion() {
			t.Fatalf("the copy after the kill: %v", v)
		}
		code, out := run(t, RunClient, r.dir, append([]string{"--setup-only", "--non-interactive", "--test-lane", "Q", "--tunnel-address", pgClient,
			"--skin-download", "off", "--map-download", "off"}, s.flags...)...)
		have := installedModVersions(r.l.ClientCopy())
		if code != 0 || strings.Join(sortedKeys(have), " ") != s.want || s.want != "" && have["tm_edit"] != r.savedVersion() {
			t.Errorf("%v after a killed test: exit %d, the copy's mods %v\n%s", s.flags, code, have, out)
		}
	}
}
