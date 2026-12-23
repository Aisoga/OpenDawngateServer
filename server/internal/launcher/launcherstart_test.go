package launcher

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/setup"
)

// startRig runs Start-Client's launcher on the synthetic release with a window that opens nothing, and drives its
// page while the start runs.
type startRig struct {
	t    *testing.T
	dir  string
	mu   sync.Mutex
	wins []*appWindow
	hook func(r *startRun) // before the copy's setup, with the page up (nil: none)
}

type startRun struct {
	rig         *startRig
	out         *syncBuffer
	done        chan int
	urlFile     string
	base, token string
}

func newStartRig(t *testing.T) *startRig {
	t.Helper()
	r := &startRig{t: t, dir: release(t)}
	origW, origH := launcherOpenWindow, launcherBeforeSetup
	launcherOpenWindow = func(out io.Writer, url, profile string) *appWindow {
		w := &appWindow{closed: make(chan struct{})}
		r.mu.Lock()
		r.wins = append(r.wins, w)
		r.mu.Unlock()
		return w
	}
	t.Cleanup(func() { launcherOpenWindow, launcherBeforeSetup = origW, origH })
	return r
}

func (r *startRig) windows() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.wins)
}

// closeWindow closes the newest window, as the player's click on its X does.
func (r *startRig) closeWindow() {
	r.mu.Lock()
	w := r.wins[len(r.wins)-1]
	r.mu.Unlock()
	close(w.closed)
}

// start runs Start-Client (a test lane's, unless noLane) and waits for its page.
func (r *startRig) start(noLane bool, extra ...string) *startRun {
	r.t.Helper()
	run := &startRun{rig: r, out: &syncBuffer{}, done: make(chan int, 1), urlFile: filepath.Join(r.t.TempDir(), "url.txt")}
	args := []string{"--launcher", "on", "--" + LauncherURLFlag, run.urlFile, "--launcher-addr", pgPage + ":0",
		"--tunnel-address", pgClient, "--skin-download", "off", "--map-download", "off", "--discord", "off"}
	if !noLane {
		args = append(args, "--test-lane", "Q", "--test-park")
	}
	args = append(args, extra...)
	launcherBeforeSetup = nil
	if r.hook != nil {
		launcherBeforeSetup = func() { r.hook(run) }
	}
	go func() { run.done <- RunClient(args, IO{In: strings.NewReader(""), Out: run.out, ExeDir: r.dir}) }()
	deadline := time.Now().Add(60 * time.Second)
	page := func() bool {
		if b, err := os.ReadFile(run.urlFile); err == nil && strings.Contains(string(b), "#t=") {
			run.base, run.token, _ = strings.Cut(strings.TrimSpace(string(b)), "/#t=")
		}
		return run.base != ""
	}
	for !page() {
		select {
		case code := <-run.done:
			// A start whose hook closes the window at once can bring its page up and end between two looks here:
			// the page's address is then in the file, and the exit code goes back for the test's exit().
			if page() {
				run.done <- code
				return run
			}
			r.t.Fatalf("Start-Client ended before its page was up: %d\n%s", code, run.out.String())
		default:
		}
		if time.Now().After(deadline) {
			r.t.Fatalf("no page\n%s", run.out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return run
}

func (run *startRun) call(method, path string) (int, firstPageState, string) {
	run.rig.t.Helper()
	var body io.Reader
	if method == "POST" {
		body = strings.NewReader("{}")
	}
	req, _ := http.NewRequest(method, run.base+path, body)
	req.Header.Set(launcherTokenHeader, run.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, firstPageState{}, err.Error()
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var st firstPageState
	json.Unmarshal(raw, &st)
	return resp.StatusCode, st, string(raw)
}

func (run *startRun) wait(want string) firstPageState {
	run.rig.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		_, st, _ := run.call("GET", "/api/state")
		if st.State == want {
			return st
		}
		if time.Now().After(deadline) {
			run.rig.t.Fatalf("state %q, want %s\n%s", st.State, want, run.out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (run *startRun) exit() int {
	run.rig.t.Helper()
	select {
	case code := <-run.done:
		return code
	case <-time.After(60 * time.Second):
		run.rig.t.Fatalf("Start-Client didn't end\n%s", run.out.String())
		return -1
	}
}

// The launcher's window is there before the player copy is set up: the page answers (loading, then its bar) while the
// setup hasn't begun, refuses Log in and Play until the copy is ready, and becomes the launcher on the same address
// in the same, single window. Closing the window while the copy is set up stops the setup after the step it is at
// and ends Start-Client; the next start finishes the copy.
func TestLauncherStartWindowFirst(t *testing.T) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	r := newStartRig(t)
	l := setup.Layout{Root: filepath.Join(r.dir, DefaultFolder)}
	var during firstPageState
	var playCode, loginCode int
	var playText string
	r.hook = func(run *startRun) {
		_, during, _ = run.call("GET", "/api/state")
		playCode, _, playText = run.call("POST", "/api/play")
		loginCode, _, _ = run.call("POST", "/api/login")
	}
	run := r.start(false)
	st := run.wait(launcherMain)
	if during.State != firstLoading || during.Message != textGettingReady || during.First.Ready != -1 {
		t.Errorf("the page before the copy's setup: %+v", during)
	}
	if playCode != http.StatusConflict || !strings.Contains(playText, "Not before the game is set up") || loginCode != http.StatusConflict {
		t.Errorf("Play and Log in before the copy is ready: %d %q, %d", playCode, playText, loginCode)
	}
	if r.windows() != 1 {
		t.Errorf("%d windows opened, want one", r.windows())
	}
	out := run.out.String()
	if at, setupAt := strings.Index(out, "The launcher runs: http://"), strings.Index(out, "Checking the game copy"); at < 0 || setupAt < at {
		t.Errorf("the page wasn't up before the copy's setup:\n%s", out)
	}
	_ = st
	r.closeWindow()
	if code := run.exit(); code != 0 {
		t.Fatalf("the start: exit %d\n%s", code, run.out.String())
	}

	// the window closed while the copy is set up: one of the copy's files is gone, so the setup has work to do
	added := filepath.Join(l.ClientCopy(), "game", "Data", "zz_Chat.snap")
	if err := os.Remove(added); err != nil {
		t.Fatalf("the fixture copy has no %s: %v", added, err)
	}
	r.hook = func(run *startRun) { r.closeWindow() }
	run = r.start(false)
	if code := run.exit(); code != 0 || !strings.Contains(run.out.String(), "The launcher ends (the window was closed).") {
		t.Fatalf("the window closed during the setup: exit %d\n%s", code, run.out.String())
	}
	if isFilePath(added) {
		t.Error("the setup went on after the window was closed")
	}
	if isFilePath(filepath.Join(l.Root, setup.LockFile)) {
		t.Error("the stopped setup left the folder's lock")
	}
	if strings.Contains(run.out.String(), "The launcher is ready") {
		t.Errorf("the launcher went on after its window was closed:\n%s", run.out.String())
	}
	// the next start finishes it
	r.hook = nil
	run = r.start(false)
	run.wait(launcherMain)
	if !isFilePath(added) {
		t.Error("the next start didn't finish the copy")
	}
	r.closeWindow()
	if code := run.exit(); code != 0 {
		t.Fatalf("the next start: exit %d\n%s", code, run.out.String())
	}
}

func isFilePath(p string) bool { st, err := os.Stat(p); return err == nil && st.Mode().IsRegular() }

// What stops a launcher's start is said in its window, in words, and Start-Client ends when the player has read it:
// the setup folder held by another setup, a copy that isn't ready (a missing file and no Dawngate.zip), another
// Dawngate client already running.
func TestLauncherStartFailuresOnThePage(t *testing.T) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	lockAddresses(t)
	r := newStartRig(t)
	l := setup.Layout{Root: filepath.Join(r.dir, DefaultFolder)}
	// a good copy first
	run := r.start(false)
	run.wait(launcherMain)
	r.closeWindow()
	if code := run.exit(); code != 0 {
		t.Fatalf("the first start: exit %d\n%s", code, run.out.String())
	}
	failed := func(what string, run *startRun, want string) {
		t.Helper()
		st := run.wait(firstFailed)
		if !strings.Contains(st.Error, want) || strings.Contains(st.Error, "\n") {
			t.Errorf("%s: the page says %q, want %q in it", what, st.Error, want)
		}
		if code, _, raw := run.call("POST", "/api/play"); code != http.StatusConflict {
			t.Errorf("%s: Play on the failed page: %d %s", what, code, raw)
		}
		if code, _, raw := run.call("POST", "/api/quit"); code != http.StatusOK { // the page's Close
			t.Errorf("%s: the page's Close: %d %s", what, code, raw)
		}
		if code := run.exit(); code != 1 {
			t.Errorf("%s: exit %d, want 1\n%s", what, code, run.out.String())
		}
		if !strings.Contains(run.out.String(), want) {
			t.Errorf("%s: the console doesn't say it:\n%s", what, run.out.String())
		}
	}

	// the setup folder's lock is held by another running process (the one that started this test)
	lock := filepath.Join(l.Root, setup.LockFile)
	if err := os.WriteFile(lock, []byte(fmt.Sprintf("pid=%d\n", os.Getppid())), 0o644); err != nil {
		t.Fatal(err)
	}
	run = r.start(false)
	failed("the folder's lock", run, "another setup is running in this folder")
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	// a file of the game is gone and zip = names an archive that isn't there
	gone := filepath.Join(l.ClientCopy(), "game", "Dawngate.exe")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	os.Remove(gone + ".orig")
	run = r.start(false, "--zip", filepath.Join(r.dir, "nowhere", "Dawngate.zip"))
	failed("a copy that isn't ready", run, "The game copy is not ready")

	// another Dawngate client runs (a start that is no test lane's): said before anything is touched
	orig := clientRunning
	clientRunning = func() bool { return true }
	defer func() { clientRunning = orig }()
	before := r.windows()
	run = r.start(true)
	failed("another client", run, "The game is already running")
	if r.windows() != before+1 {
		t.Errorf("another client: %d windows opened, want one", r.windows()-before)
	}
}

// pageFailText makes one paragraph of a console failure; IO.fail hands it to the page's hook instead of waiting for
// Enter.
func TestPageFailText(t *testing.T) {
	got := pageFailText("The game copy is not ready:\n  [missing] client copy  x\n  [stale] client exe  y\n\nStart it again.\n")
	if want := "The game copy is not ready: [missing] client copy x; [stale] client exe y Start it again."; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	var said string
	o := IO{Out: io.Discard, OwnConsole: true, Interactive: true, In: strings.NewReader("")}
	o.onFail = func(text string) { said = text }
	if code := o.fail("no %s", "luck"); code != 1 || said != "no luck" {
		t.Errorf("fail: %d %q", code, said)
	}
}
