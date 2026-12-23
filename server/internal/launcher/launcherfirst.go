package launcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"dawngate/server/internal/gamedl"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/archive"
	"dawngate/server/internal/update"
	"dawngate/server/internal/version"
)

// The launcher's page before main (LAUNCH3): in launcher mode Start-Client serves its page at once
// when there is something to settle before the launcher can show its servers:
//
//	update      a newer release (findUpdate): Update now or Not now, instead of the console's question
//	updating    the update installs (its lines); then restarting: the new Start-Client starts, this one's window closes
//	first       the First start screen, when the player copy doesn't exist or misses files of the build (a repair) and
//	            no Dawngate.zip is found in the usual places: Download from (gamedl.DefaultSource, else --game-source's list; then the ini's game_sources),
//	            Install to (the setup folder; Browse), I already have Dawngate.zip, Download and install
//	setup       the three steps with their percentages: Download (gamedl, into Dawngate.zip.part beside the program),
//	            Check (the known download's SHA-256, else every file against the manifest), Set up (the player copy
//	            extracted: setup.MakeClientCopy); a failure goes back to first with its text
//	loading     the copy exists; the rest of the start (the setup's other steps, the front) runs, then the page is
//	            runLauncher's (main), on the same address with the same token and window
//	failed      the start failed after the first start (its text); Quit or the window's close ends Start-Client
//
// The page is served and its window opened at once, in loading, before anything slow: the look for a newer release
// and for the player copy, then the rest of the start (the copy's setup with its lines and a bar, the front), so a
// start never runs with nothing on the screen. A start that can't go on says why on the page (failed): another client
// already running, the setup folder held by another setup, a copy that isn't ready (RunClient's fail, IO.onFail).
//
// A zip found in the usual places skips the question: the page goes to setup (Check, Set up). A repair restores only
// the missing files, after the zip has passed its check (nothing of the copy changes before). With a whole player copy
// and no update to offer the page stays in loading until it is main's (LAUNCH1). Nothing is downloaded before the player's
// confirm, and only from the addresses the page showed (the typed one, then the rest of the list); a test run
// (--test-lane, --test-park) downloads only from a loopback address. launcher = off keeps the console's question and
// AskZip unchanged (gamezip.go, server.go zipFinder).

// The states before main.
const (
	firstUpdate     = "update"
	firstUpdating   = "updating"
	firstRestarting = "restarting"
	firstAsk        = "first"
	firstSetup      = "setup"
	firstLoading    = "loading"
	firstFailed     = "failed"
	firstQuitting   = "quitting"
)

// firstCalls are the first start's calls; in main they answer 409.
var firstCalls = map[string]bool{"/api/first": true, "/api/pick-zip": true, "/api/pick-folder": true, "/api/update": true}

// The dialogs, replaced by the tests (no dialog ever opens in a test); owner is the launcher's window (0: none).
var (
	launcherPickZip    = pickZipFor
	launcherPickFolder = pickFolderFor
)

// The first start's limits on what the page sends.
const (
	firstSourceMax = 2000
	firstFolderMax = 240
)

// The steps' indexes in pageFirst.Steps, and their marks besides a percentage.
const (
	stepDownload = 0
	stepCheck    = 1
	stepSetUp    = 2
	stepNotBegun = -1
	stepSkipped  = -2 // not needed: no download for a zip found or picked, nothing for a copy already there
)

// firstConfig is what the first start needs from RunClient.
type firstConfig struct {
	o         IO
	clientIni string
	root      string // the setup folder as configured (clientFolder), absolute
	zipConf   string // zip = / --zip names the archive: the console's way, no first start screen
	sources   gameSources
	test      bool // --test-lane or --test-park: only loopback sources
	updateOn  bool // update_check
	update    updateOptions
	addr      string // the page's address (--launcher-addr)
	urlFile   string // the test hook's file for the page's address
	window    bool   // open the window (false: --non-interactive, a test client drives the page)
	hidden    bool   // --tray: no window until there is something to ask or to say (launchertray.go)
	profile   string // Edge's profile folder
	quit      <-chan os.Signal
	// blocked: this start can't go on (another client runs already): the page says so and Start-Client ends
	blocked string
}

// firstResult is the first start's outcome for RunClient.
type firstResult struct {
	early *firstPhase // the page, handed to runLauncher (nil only with done)
	root  string      // the setup folder the player chose ("" = the configured one)
	zip   string      // the archive the copy came from ("" = none)
	done  bool        // Start-Client ends now with code (Quit, the window closed, the update's new program ran)
	code  int
}

// pageUpdate is the update the page offers.
type pageUpdate struct {
	Tag string `json:"tag"`
	Own string `json:"own"`
}

// pageFirst is the first start's part of the state.
type pageFirst struct {
	Source string      `json:"source"` // pre-entered: the first source (cleaned)
	Then   []string    `json:"then"`   // tried after it, in order (cleaned)
	Folder string      `json:"folder"` // the setup folder
	Zip    string      `json:"zip"`    // the archive in use (found, picked or downloaded)
	Step   string      `json:"step"`   // download, check, setup ("" before)
	Steps  [3]int      `json:"steps"`  // Download, Check, Set up: a percentage, -1 not begun, -2 not needed
	Detail string      `json:"detail"` // the running step's line (sizes, speed, time left)
	Dialog bool        `json:"dialog"` // a file or folder dialog is open
	Update *pageUpdate `json:"update"`
	// LAUNCH3b: the repair's line ("" for a new copy); this window's Edge profile folder, which stays where it was made
	// when the game goes to another folder ("" without a window); a Dawngate.zip next to the program that failed its
	// check, which a passing download replaces ("" none)
	Repair  string `json:"repair"`
	Profile string `json:"profile"`
	Replace string `json:"replace"`
	// Ready: how far the copy's setup is while the page says loading, in percent (-1: not begun, the bar just runs)
	Ready int `json:"ready"`
}

// firstPageState is GET /api/state's answer before main: the fields the page's script reads in every state, and first.
type firstPageState struct {
	State   string       `json:"state"`
	Version string       `json:"version"`
	Servers []pageServer `json:"servers"`
	Message string       `json:"message"`
	Lines   []string     `json:"lines"`
	Error   string       `json:"error"`
	First   pageFirst    `json:"first"`
}

// firstDecision is the player's confirm: download from source (then the rest of the list), or the zip they have.
type firstDecision struct {
	source, zip, folder string
}

// firstPhase is the page and its state before main.
type firstPhase struct {
	c    firstConfig
	page *launcherPage
	stop func()

	winMu  sync.Mutex
	win    *appWindow    // window(); --tray's comes later, or not at all
	closed chan struct{} // closed when it closed

	mu       sync.Mutex
	state    string
	message  string
	sources  []string // the list as given: the first is pre-entered, the rest follow the typed one
	folder   string
	zip      string
	step     string
	steps    [3]int
	detail   string
	lines    []string
	errText  string
	update   *pageUpdate
	dialog   bool
	repair   string // the configured folder's copy misses files: the page's lead says so
	profile  string // the window's Edge profile folder (made under the configured folder before the question)
	replace  string // the wrong Dawngate.zip next to the program
	items    int    // the lines of the copy's setup so far (loading's bar)
	decide   chan firstDecision
	answer   chan bool
	quit     chan struct{}
	quitOnce sync.Once
	quitWhy  string
}

func (f *firstPhase) logf(format string, a ...any) {
	fmt.Fprintf(f.c.o.Out, "  launcher "+format+"\n", a...)
}

// openWindow opens the page's window unless one is open already, or this start has none.
func (f *firstPhase) openWindow() *appWindow {
	f.winMu.Lock()
	defer f.winMu.Unlock()
	if f.win == nil && f.c.window {
		w := launcherOpenWindow(f.c.o.Out, f.page.URL(), f.c.profile)
		f.win = w
		go func() {
			<-w.Closed()
			close(f.closed)
		}()
	}
	return f.win
}

// window is the page's window (nil: none now).
func (f *firstPhase) window() *appWindow {
	f.winMu.Lock()
	defer f.winMu.Unlock()
	return f.win
}

// showSource is a source as the page shows it: its address without credentials, query or fragment, cleaned.
func showSource(s string) string { return capText(cleanLine(gamedl.Name(s)), 300) }

// needsFirstStart says whether the start has a question for the page: the player copy is missing or misses files of
// the build (gaps: a repair) and no zip is found (first), or one is found (found: setup without a question). zip =
// names the archive: never (the console's way). A copy that can't be checked is left to the setup, which reports it.
func needsFirstStart(c firstConfig) (need bool, found string, gaps []string) {
	if c.zipConf != "" {
		return false, "", nil
	}
	if isDirPath(setup.Layout{Root: c.root}.ClientCopy()) {
		var err error
		if gaps, err = copyGaps(c.root); err != nil || len(gaps) == 0 {
			return false, "", nil
		}
	}
	return true, FirstFile(zipPlaces(c.o.ExeDir, "", c.sources)), gaps
}

// copyGaps are the build's files the player copy under root misses (the setup's own count; none without a copy).
func copyGaps(root string) ([]string, error) {
	return (&setup.Setup{Layout: setup.Layout{Root: root}, Manifest: manifest}).ClientCopyGaps()
}

// repairLine is what the page says about a copy that misses files.
func repairLine(root string, gaps []string) string {
	what := cleanLine(gaps[0])
	if len(gaps) > 1 {
		what += fmt.Sprintf(" and %d more", len(gaps)-1)
	}
	return fmt.Sprintf("The game copy in %s misses %d file(s) of the game (%s). Dawngate.zip restores them; nothing in the "+
		"copy changes before the zip has passed its check.", root, len(gaps), what)
}

func isDirPath(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

// offeredUpdate is a newer release the page offers.
type offeredUpdate struct {
	src update.Source
	r   update.Release
	own string
}

// launcherFirstStart serves the page before main and opens its window at once (loading), then looks behind it for an
// update to offer and for the player copy: with either the page asks (update, first) or works (setup) as the states
// above say; without, it stays in loading. The page then stays up for runLauncher (firstResult.early).
func launcherFirstStart(c firstConfig) firstResult {
	f := &firstPhase{c: c, state: firstLoading, message: textStarting, folder: c.root,
		steps:  [3]int{stepNotBegun, stepNotBegun, stepNotBegun},
		decide: make(chan firstDecision, 1), answer: make(chan bool, 1), quit: make(chan struct{}), closed: make(chan struct{})}
	f.sources = append([]string(nil), c.sources.list...)
	if c.window {
		f.profile = c.profile
	}
	page, stop, err := serveLauncherPage(c.addr, func(host string) *launcherPage {
		p := newLauncherPage(host, newLauncherToken(), nil, f.logf)
		p.first = f
		return p
	})
	if err != nil {
		return firstResult{done: true, code: c.o.fail("The launcher didn't start: %v", err)}
	}
	f.page, f.stop = page, stop
	fmt.Fprintf(c.o.Out, "\nThe launcher runs: http://%s/\n", page.host)
	if c.urlFile != "" {
		if err := os.WriteFile(c.urlFile, []byte(page.URL()+"\n"), 0o600); err != nil {
			f.logf("the test hook's file %s: %v", c.urlFile, err)
		} else {
			f.logf("test hook: the page's address is in %s (--%s)", c.urlFile, LauncherURLFlag)
		}
	}
	switch {
	case !c.window:
		f.logf("no window (--non-interactive): the page waits for its calls")
	case c.hidden:
		f.logf("no window yet (--%s): the tray icon follows", TrayFlag)
	default:
		f.openWindow()
	}
	end := func(why string) firstResult {
		f.Quit(why)
		stop()
		fmt.Fprintf(c.o.Out, "The launcher ends (%s).\n", why)
		return firstResult{done: true}
	}
	// wait waits for ch (the player's answer, the work), the page's Quit, the window's close or Ctrl+C
	wait := func(ch <-chan struct{}) (string, bool) {
		select {
		case <-ch:
			return "", true
		case <-f.quit:
			return f.QuitReason(), false
		case <-f.closed:
			return "the window was closed", false
		case <-c.quit:
			return "Ctrl+C or the console closed", false
		}
	}
	if c.blocked != "" { // nothing more to do but to say why
		f.logf("state failed: %s", c.blocked)
		f.fatal(c.blocked)
		fmt.Fprintln(c.o.Out, "The launcher ends (it couldn't start).")
		return firstResult{done: true, code: 1}
	}
	// behind the window: is the player copy there, is there a newer release
	var need bool
	var found string
	var gaps []string
	var upd *offeredUpdate
	looked := make(chan struct{})
	go func() {
		defer close(looked)
		need, found, gaps = needsFirstStart(c)
		if c.updateOn {
			if src, r, own, ok := findUpdate(c.o, c.update); ok {
				upd = &offeredUpdate{src: src, r: r, own: own}
			}
		}
	}()
	if why, ok := wait(looked); !ok {
		return end(why)
	}
	if !need && upd == nil {
		f.setState(firstLoading, textGettingReady)
		return firstResult{early: f}
	}
	f.openWindow() // --tray: there is something to ask
	f.mu.Lock()
	if len(gaps) > 0 {
		f.repair = repairLine(c.root, gaps)
	}
	switch {
	case upd != nil:
		f.state, f.message = firstUpdate, ""
		f.update = &pageUpdate{Tag: capText(cleanLine(upd.r.Tag), 40), Own: capText(cleanLine(upd.own), 40)}
	case found != "":
		f.state, f.message = firstSetup, ""
	default:
		f.state, f.message = firstAsk, ""
	}
	f.mu.Unlock()
	switch {
	case need && found == "" && len(gaps) > 0:
		fmt.Fprintf(c.o.Out, "  The game copy misses %d file(s): its window asks where to get Dawngate.zip from to restore them.\n", len(gaps))
	case need && found == "":
		fmt.Fprintln(c.o.Out, "  The game isn't set up yet: its window asks where to download it from and where to install it.")
	}
	if upd != nil {
		f.logf("state update: %s is available (you have %s)", upd.r.Tag, upd.own)
		var now bool
		got := make(chan struct{})
		go func() {
			select {
			case now = <-f.answer:
				close(got)
			case <-f.quit:
			}
		}()
		if why, ok := wait(got); !ok {
			return end(why)
		}
		if now {
			f.setState(firstUpdating, "Updating to "+f.update.Tag)
			done := make(chan struct{})
			installed := false
			go func() {
				o := c.o
				o.Out = io.MultiWriter(c.o.Out, firstSink{f})
				installed = installUpdate(o, c.update, upd.src, upd.r, upd.own)
				close(done)
			}()
			if why, ok := wait(done); !ok {
				return end(why)
			}
			if installed {
				// the new program serves the page itself: this one's page ends and its window closes first
				f.setState(firstRestarting, "Start-Client "+f.update.Tag+" starts: this window closes and the new one opens")
				time.Sleep(firstRestartPause) // the page sees it (it polls twice a second) and closes its window
				stop()
				if f.window() != nil {
					select {
					case <-f.closed:
					case <-time.After(5 * time.Second):
					}
				}
				return firstResult{done: true, code: startNewClient(c.o, c.update, upd.r, upd.own)}
			}
			f.fail(fmt.Errorf("The update didn't install (the lines below say why): Start-Client goes on with %s.", upd.own))
		} else {
			f.logf("update not now; Start-Client goes on with %s (update_check = off in %s stops the offer)", upd.own, ClientConfigName)
		}
		f.mu.Lock()
		f.update = nil
		f.mu.Unlock()
		switch {
		case !need:
			f.setState(firstLoading, textGettingReady)
			return firstResult{early: f}
		case found != "":
			f.setState(firstSetup, "")
		default:
			f.setState(firstAsk, "")
		}
	}
	next := firstDecision{}
	if found != "" {
		next = firstDecision{zip: found, folder: c.root}
		f.logf("Dawngate.zip found: %s (no question: Check, then Set up)", found)
	} else {
		f.logf("state first: the First start screen (Download from %s)", showSource(firstOf(f.sources)))
	}
	res := firstResult{early: f}
	for {
		if next == (firstDecision{}) {
			got := make(chan struct{})
			go func() {
				select {
				case next = <-f.decide:
					close(got)
				case <-f.quit:
				}
			}()
			if why, ok := wait(got); !ok {
				return end(why)
			}
		}
		d := next
		next = firstDecision{}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		var root, zip string
		var err error
		go func() {
			root, zip, err = f.work(ctx, d)
			close(done)
		}()
		if why, ok := wait(done); !ok {
			cancel()
			select { // a download stops at once (its .part kept); a check or an extraction ends with the program
			case <-done:
			case <-time.After(5 * time.Second):
			}
			return end(why)
		}
		cancel()
		if err == nil {
			res.zip = zip
			if !samePath(root, c.root) {
				res.root = root
			}
			break
		}
		f.fail(err)
		f.setState(firstAsk, "")
	}
	f.setState(firstLoading, textGettingReady)
	f.logf("the game copy is there: the launcher gets ready")
	return res
}

// launcherOpenWindow opens the launcher's window (openAppWindow); the tests give a window that opens nothing.
var launcherOpenWindow = openAppWindow

// launcherBeforeSetup (tests only) runs in launcher mode just before the player copy's setup, with the page up.
var launcherBeforeSetup func()

// The page's lines while it says loading: before the look for the copy and for an update, and while the copy is set
// up and the front starts.
const (
	textStarting     = "Starting"
	textGettingReady = "Getting the game ready"
)

// firstRestartPause is how long the page gets to see restarting before its server stops.
var firstRestartPause = 1500 * time.Millisecond

func firstOf(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

// samePath compares two folders as Windows does (case-insensitively, cleaned).
func samePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// work carries out a decision: the folder (written to Start-Client.ini when it changed), then a copy already there,
// or the download (or the zip given) with its check, then the player copy. Its errors are the page's texts.
func (f *firstPhase) work(ctx context.Context, d firstDecision) (root, zip string, err error) {
	f.mu.Lock()
	f.errText, f.lines, f.detail, f.step = "", nil, "", ""
	f.steps = [3]int{stepNotBegun, stepNotBegun, stepNotBegun}
	f.mu.Unlock()
	f.setState(firstSetup, "")
	if root, err = f.useFolder(d.folder); err != nil {
		return "", "", err
	}
	l := setup.Layout{Root: root}
	if isDirPath(l.ClientCopy()) {
		gaps, err := copyGaps(root)
		if err != nil {
			return "", "", fmt.Errorf("The game copy in %s can't be checked: %v", root, err)
		}
		if len(gaps) == 0 {
			f.say("A game copy is in " + root + " already: it is checked and used, nothing is downloaded.")
			f.mu.Lock()
			f.steps = [3]int{stepSkipped, stepSkipped, 100}
			f.mu.Unlock()
			return root, "", nil
		}
		// a repair: the zip first (downloaded or given) and its check, then only the missing files are restored
		f.say(repairLine(root, gaps))
		f.logf("the copy in %s misses %d file(s): repaired from Dawngate.zip", root, len(gaps))
	}
	if d.zip != "" {
		zip = d.zip
		f.setStep(stepDownload, stepSkipped, "")
		if err := f.checkZip(zip); err != nil {
			if samePath(zip, filepath.Join(f.c.o.ExeDir, archive.GameZipName)) {
				f.mu.Lock()
				f.replace = zip // a download goes to this path: the page says it replaces this file once it passed
				f.mu.Unlock()
			}
			return "", "", err
		}
	} else if zip, err = f.download(ctx, d.source, root); err != nil {
		return "", "", err
	}
	f.mu.Lock()
	f.zip = zip
	f.mu.Unlock()
	return root, zip, f.makeCopy(root, zip)
}

// useFolder checks the folder the page sent and makes it; a changed one is written to Start-Client.ini (folder =).
// Nothing in the folder used before is moved or deleted.
func (f *firstPhase) useFolder(folder string) (string, error) {
	c := f.c
	folder = strings.TrimSpace(strings.Trim(strings.TrimSpace(folder), `"`))
	switch {
	case folder == "":
		return "", errors.New("Choose a folder to install to.")
	case len(folder) > firstFolderMax:
		return "", fmt.Errorf("That folder's path is too long (at most %d characters).", firstFolderMax)
	case strings.ContainsFunc(folder, unicode.IsControl):
		return "", errors.New("That folder's path holds a control character.")
	}
	root := filepath.Clean(Resolve(c.o.ExeDir, folder))
	switch {
	case !filepath.IsAbs(root):
		return "", fmt.Errorf("%s is not a full path such as D:\\Games\\Dawngate-Data.", cleanLine(folder))
	case filepath.Dir(root) == root:
		return "", fmt.Errorf("%s is a whole drive: choose a folder on it, such as %s.", root, filepath.Join(root, "Dawngate-Data"))
	case samePath(root, c.o.ExeDir):
		return "", fmt.Errorf("Choose a folder of its own for the game, such as %s.", filepath.Join(root, DefaultFolder))
	}
	if st, err := os.Stat(root); err == nil && !st.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder.", root)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return "", fmt.Errorf("The folder %s can't be made: %v", root, err)
	}
	f.mu.Lock()
	old := f.folder
	f.folder = root
	f.mu.Unlock()
	if samePath(root, c.root) {
		return root, nil
	}
	value := root
	if rel, err := filepath.Rel(c.o.ExeDir, root); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		value = rel
	}
	if err := setClientKey(c.clientIni, "folder", value); err != nil {
		return "", fmt.Errorf("%s can't be written (folder = %s): %v", c.clientIni, value, err)
	}
	f.say(fmt.Sprintf("Start-Client.ini: folder = %s (the game goes there; nothing in %s was moved or deleted)", value, old))
	if f.profile != "" && !samePath(filepath.Dir(filepath.Dir(f.profile)), root) {
		f.say("This window keeps its own settings in " + f.profile + "; they stay there.")
	}
	f.logf("folder = %s written to %s", value, c.clientIni)
	return root, nil
}

// checkSource checks an address the page sent: http or https with a host; a test run takes only a loopback address.
func (f *firstPhase) checkSource(s string) error {
	switch {
	case len(s) > firstSourceMax:
		return fmt.Errorf("That address is too long (at most %d characters).", firstSourceMax)
	case strings.ContainsFunc(s, unicode.IsControl):
		return errors.New("That address holds a control character.")
	}
	if err := gamedl.CheckURL(s); err != nil {
		return fmt.Errorf("%s is not an http:// or https:// address.", showSource(s))
	}
	if f.c.test {
		u, _ := url.Parse(s)
		if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.IsLoopback() {
			return fmt.Errorf("A test run downloads only from this PC (a loopback address), not from %s.", showSource(s))
		}
	}
	return nil
}

// download gets Dawngate.zip beside the program from the typed source, then the rest of the list (gamedl: the .part
// file resumed, the free space checked first, every finished file checked against build 854).
func (f *firstPhase) download(ctx context.Context, typed, root string) (string, error) {
	c := f.c
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return "", errors.New("Type the address to download Dawngate.zip from.")
	}
	if err := f.checkSource(typed); err != nil {
		return "", err
	}
	list := []string{typed}
	for _, s := range f.sources {
		if s != typed && f.checkSource(s) == nil {
			list = append(list, s)
		}
	}
	// the copies need room where they go: beside the zip when it's the same drive, else checked there
	need := int64(gameCopiesSpace)
	if !strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(c.o.ExeDir)) {
		need = 0
		if free, err := gameFree(existingParent(root)); err == nil && free < uint64(gameCopiesSpace) {
			return "", fmt.Errorf("%w for %s: %.1f GB free, %.1f GB needed (the game copies)", gamedl.ErrNoSpace, root,
				float64(free)/(1<<30), float64(gameCopiesSpace)/(1<<30))
		}
	}
	dest := filepath.Join(c.o.ExeDir, archive.GameZipName)
	f.say("Downloading " + archive.GameZipName + " from " + showSource(typed) + " into " + c.o.ExeDir)
	f.logf("download from %s (confirmed on the page)", showSource(typed))
	f.setStep(stepDownload, 0, "")
	d := gamedl.Downloader{
		Fetcher: gamedl.Fetcher{Client: gameClient, UserAgent: "OpenDawngateServer/" + version.String(),
			Progress: func(g gamedl.Progress) {
				total := g.Total
				if total <= 0 {
					total = archive.GameZipSize
				}
				f.setStep(stepDownload, int(min(g.Done*100/max(total, 1), 99)), downloadLine(g))
			}},
		Sources: list, Dest: dest, Need: need, Size: archive.GameZipSize, Free: gameFree,
		Say: func(format string, a ...any) {
			line := fmt.Sprintf(format, a...)
			f.say(line)
			fmt.Fprintf(c.o.Out, "  download %s\n", line)
		},
		Check: func(path string, r gamedl.Result) error {
			f.setStep(stepDownload, 100, "")
			f.setStep(stepCheck, 0, "")
			if r.Size == archive.GameZipSize && r.SHA256 == archive.GameZipSHA256 {
				f.setStep(stepCheck, 100, "the known download (its SHA-256)")
				return nil
			}
			f.say("Checking every file of it against build 1.0.903.854")
			err := archive.CheckZipFiles(path, manifest, f.checkProgress)
			if err == nil {
				f.setStep(stepCheck, 100, "")
			}
			return err
		},
	}
	t0 := time.Now()
	src, err := d.Run(ctx)
	if err != nil {
		if errors.Is(err, gamedl.ErrNoSpace) {
			return "", err
		}
		return "", fmt.Errorf("The download failed: %v", err)
	}
	line := fmt.Sprintf("%s from %s: in %s, checked: build 1.0.903.854", archive.GameZipName, showSource(src), clock(time.Since(t0)))
	f.say(line)
	fmt.Fprintf(c.o.Out, "  download %s\n", line)
	return dest, nil
}

// checkZip checks an archive the player has (picked or found) the way a download is checked: every file of the
// build in it, by size and SHA-256.
func (f *firstPhase) checkZip(zip string) error {
	f.setStep(stepCheck, 0, "")
	f.say("Checking " + zip + " against build 1.0.903.854")
	if err := archive.CheckZipFiles(zip, manifest, f.checkProgress); err != nil {
		return fmt.Errorf("%s isn't build 854's %s: %v", zip, archive.GameZipName, err)
	}
	f.setStep(stepCheck, 100, "")
	return nil
}

func (f *firstPhase) checkProgress(phase string, done, total int64) {
	if total > 0 {
		f.setStep(stepCheck, int(min(done*100/total, 99)), fmt.Sprintf("%s of %s checked", mb(done), mb(total)))
	}
}

// makeCopy extracts the player copy (setup.MakeClientCopy, under the setup's lock): the Set up step.
func (f *firstPhase) makeCopy(root, zip string) error {
	c := f.c
	f.setStep(stepSetUp, 0, "")
	weights := map[string][2]int{archive.PhaseHashZip: {0, 20}, archive.PhaseExtract: {20, 85}, archive.PhaseVerify: {85, 100}}
	s := &setup.Setup{Layout: setup.Layout{Root: root}, Out: io.MultiWriter(c.o.Out, firstSink{f}), Live: c.o.Live,
		Manifest: manifest, FindZip: func() (string, error) { return zip, nil },
		Progress: func(step, phase string, pct int) {
			w, ok := weights[phase]
			if !ok {
				return
			}
			f.setStep(stepSetUp, min(w[0]+(w[1]-w[0])*pct/100, 99), phase)
		}}
	release, err := setup.Lock(root)
	if err != nil {
		return err
	}
	err = s.MakeClientCopy()
	release()
	if err != nil {
		var why []string
		for _, l := range s.Bad() {
			why = append(why, l.Detail)
		}
		return fmt.Errorf("The game copy couldn't be made: %s", strings.Join(why, "; "))
	}
	f.setStep(stepSetUp, 100, "")
	return nil
}

// existingParent is the nearest folder of p that exists (for the free space of a folder still to be made).
func existingParent(p string) string {
	for {
		if isDirPath(p) {
			return p
		}
		up := filepath.Dir(p)
		if up == p {
			return p
		}
		p = up
	}
}

// downloadLine is a download's progress as the page shows it.
func downloadLine(g gamedl.Progress) string {
	text := mb(g.Done)
	if g.Total > 0 {
		text += " of " + mb(g.Total)
	}
	if g.Speed > 0 {
		text += fmt.Sprintf(", %.1f MB/s", g.Speed/(1<<20))
	}
	if g.Left >= 0 {
		text += ", " + clock(g.Left) + " left"
	}
	return text
}

// --- the state

func (f *firstPhase) setState(state, message string) {
	f.mu.Lock()
	f.state, f.message = state, message
	if state == firstLoading { // its bar counts the steps of the setup that follows
		f.items = 0
	}
	f.mu.Unlock()
}

// firstStepSeen is the tests' view of every step's progress as it is set (nil outside tests): the page shows each
// value until the next, so a value between 0 and 100 here is one the window can show while the step runs.
var firstStepSeen func(step, pct int)

func (f *firstPhase) setStep(i, pct int, detail string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if firstStepSeen != nil {
		firstStepSeen(i, pct)
	}
	f.steps[i] = pct
	if pct >= 0 && pct < 100 {
		f.step, f.detail = [3]string{"download", "check", "setup"}[i], cleanLine(detail)
	} else if pct == 100 {
		f.detail = cleanLine(detail)
	}
}

// say adds a line of the steps.
func (f *firstPhase) say(line string) {
	line = capText(cleanLine(strings.TrimSpace(line)), 300)
	if line == "" {
		return
	}
	f.mu.Lock()
	f.lines = append(f.lines, line)
	if n := len(f.lines); n > launcherMaxLines {
		f.lines = append([]string(nil), f.lines[n-launcherMaxLines:]...)
	}
	f.mu.Unlock()
}

// fail shows an error on the page (its text cleaned).
func (f *firstPhase) fail(err error) {
	f.mu.Lock()
	f.errText = capText(cleanLine(err.Error()), 600)
	f.mu.Unlock()
	f.logf("%v", err)
}

// firstSink passes the setup's and the update's lines to the page (a console's progress line, rewritten with \r,
// counts as lines too; the page keeps the last ones).
type firstSink struct{ f *firstPhase }

func (w firstSink) Write(p []byte) (int, error) {
	for _, l := range strings.FieldsFunc(string(p), func(r rune) bool { return r == '\n' || r == '\r' }) {
		w.f.say(l)
		if setupItem(l) != "" { // one of the setup's steps is through: loading's bar
			w.f.mu.Lock()
			w.f.items++
			w.f.mu.Unlock()
		}
	}
	return len(p), nil
}

// State is the page's view, a copy.
func (f *firstPhase) State() firstPageState {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := firstPageState{State: f.state, Version: version.Clean(version.String()), Servers: []pageServer{}, Message: f.message,
		Lines: append([]string{}, f.lines...), Error: f.errText}
	st.First = pageFirst{Folder: f.folder, Zip: f.zip, Step: f.step, Steps: f.steps, Detail: f.detail, Dialog: f.dialog,
		Then: []string{}, Repair: f.repair, Profile: f.profile, Replace: f.replace, Ready: -1}
	if f.state == firstLoading && f.items > 0 {
		st.First.Ready = min(f.items*100/playSetupItems, 99)
	}
	for i, s := range f.sources {
		if i == 0 {
			st.First.Source = showSource(s)
		} else {
			st.First.Then = append(st.First.Then, showSource(s))
		}
	}
	if f.update != nil {
		u := *f.update
		st.First.Update = &u
	}
	return st
}

// First takes the player's confirm (POST /api/first): {source, folder} downloads, {zip, folder} uses the zip they have.
func (f *firstPhase) First(source, zip, folder string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != firstAsk {
		return callErr(http.StatusConflict, "Not now: the first start is past its question.")
	}
	if f.dialog {
		return callErr(http.StatusConflict, "Close the open dialog first.")
	}
	zip = strings.TrimSpace(strings.Trim(strings.TrimSpace(zip), `"`))
	if zip != "" {
		if len(zip) > firstFolderMax+40 || strings.ContainsFunc(zip, unicode.IsControl) {
			return callErr(http.StatusBadRequest, "That file's path isn't usable.")
		}
		if st, err := os.Stat(zip); err == nil && st.IsDir() {
			zip = filepath.Join(zip, archive.GameZipName)
		}
		if err := CheckZipFile(zip); err != nil {
			f.errText = capText(cleanLine(err.Error()), 600)
			return callErr(http.StatusBadRequest, "%s", f.errText)
		}
	}
	select {
	case f.decide <- firstDecision{source: source, zip: zip, folder: folder}:
	default:
		return callErr(http.StatusConflict, "Wait until the last choice is taken.")
	}
	f.state, f.errText = firstSetup, ""
	return nil
}

// PickZip opens the file dialog for Dawngate.zip (POST /api/pick-zip): a chosen file is taken as First's zip with the
// folder the page sent; a cancel changes nothing.
func (f *firstPhase) PickZip(folder string) (string, error) {
	if err := f.openDialog(); err != nil {
		return "", err
	}
	home, _ := os.UserHomeDir()
	p, err := launcherPickZip(f.owner(), filepath.Join(home, "Downloads"))
	f.closeDialog()
	if err != nil {
		return "", nil // cancelled
	}
	return p, f.First("", p, folder)
}

// PickFolder opens the folder dialog (POST /api/pick-folder) at the folder the page shows; "" when cancelled.
func (f *firstPhase) PickFolder(current string) (string, error) {
	if err := f.openDialog(); err != nil {
		return "", err
	}
	start := existingParent(filepath.Clean(Resolve(f.c.o.ExeDir, strings.TrimSpace(current))))
	p, err := launcherPickFolder(f.owner(), start)
	f.closeDialog()
	if err != nil {
		return "", nil
	}
	return p, nil
}

func (f *firstPhase) openDialog() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != firstAsk {
		return callErr(http.StatusConflict, "Not now: the first start is past its question.")
	}
	if f.dialog {
		return callErr(http.StatusConflict, "A dialog is open already.")
	}
	f.dialog = true
	return nil
}

func (f *firstPhase) closeDialog() {
	f.mu.Lock()
	f.dialog = false
	f.mu.Unlock()
}

func (f *firstPhase) owner() uintptr {
	return f.window().windowHandle()
}

// Update answers the page's update offer (POST /api/update {now}).
func (f *firstPhase) Update(now bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != firstUpdate {
		return callErr(http.StatusConflict, "No update is offered now.")
	}
	select {
	case f.answer <- now:
	default:
		return callErr(http.StatusConflict, "The answer is taken already.")
	}
	return nil
}

// Quit ends the launcher before main (POST /api/quit).
func (f *firstPhase) Quit(reason string) {
	f.quitOnce.Do(func() {
		f.mu.Lock()
		f.state, f.message, f.quitWhy = firstQuitting, "", reason
		f.mu.Unlock()
		close(f.quit)
	})
}

// QuitReason says why it ended.
func (f *firstPhase) QuitReason() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quitWhy
}

// Focus brings the window forward (a second Start-Client's start).
func (f *firstPhase) Focus() {
	f.logf("a second start: the window brought forward")
	if w := f.window(); w != nil {
		w.Focus()
		return
	}
	go f.openWindow() // --tray: the player started it again to see it
}

// handOver gives the page to the launcher's main state: the same address, token and window; the first start's page
// passes every request on from now on.
func (f *firstPhase) handOver(app *launcherApp, logf func(string, ...any)) *launcherPage {
	main := newLauncherPage(f.page.host, f.page.token, app, logf)
	f.page.next.Store(main)
	return main
}

// fatal shows a failure of the rest of the start on the page (failed) and, with a window, waits until the player has
// read it (Quit or the window's close); then the page ends. A page that is going already (Quit, the window closed)
// shows nothing more.
func (f *firstPhase) fatal(text string) {
	f.mu.Lock()
	if f.state != firstQuitting {
		f.state, f.message, f.errText = firstFailed, "", capText(cleanLine(text), 1200)
	}
	f.mu.Unlock()
	if w := f.openWindow(); w != nil {
		select {
		case <-f.quit:
		case <-w.Closed():
		case <-f.c.quit:
		case <-time.After(30 * time.Minute):
		}
		w.Close()
	}
	f.stop()
}

// gone says whether the player has left the page before main: its Quit, or the window closed. The start's setup
// asks it after every step and stops there (setup.Setup.Stop); the next start goes on where it stopped.
func (f *firstPhase) gone() bool {
	select {
	case <-f.quit:
		return true
	default:
	}
	if w := f.window(); w != nil {
		select {
		case <-w.Closed():
			return true
		default:
		}
	}
	return false
}

// leave ends the page and its window after the player left it before main (gone); it returns why.
func (f *firstPhase) leave() string {
	why := f.QuitReason()
	if why == "" {
		why = "the window was closed"
	}
	f.Quit(why)
	if w := f.window(); w != nil {
		w.Close()
	}
	f.stop()
	return why
}

// --- the page's calls before main

// serveFirst answers the first start's requests (true), or leaves the request to the page (false): before main the
// state, the first start's calls, Quit and /focus; in main its calls answer 409.
func (p *launcherPage) serveFirst(w http.ResponseWriter, r *http.Request) bool {
	path := r.URL.Path
	if p.first == nil {
		if !firstCalls[path] {
			return false
		}
		if !p.hasToken(w, r) {
			return true
		}
		launcherReply(w, http.StatusConflict, map[string]any{"ok": false, "error": "The game is set up already."})
		return true
	}
	f := p.first
	if path == "/focus" {
		if r.Method != http.MethodPost || !jsonBody(r) {
			p.refuse(w, r, http.StatusMethodNotAllowed, "POST with a JSON body")
			return true
		}
		a := map[string]any{"ok": true, "launcher": launcherMarker}
		if focusExtension(r) != "" {
			a["refused"] = "The launcher isn't ready yet: open it in the launcher's window in a moment."
		}
		f.Focus()
		launcherReply(w, http.StatusOK, a)
		return true
	}
	if !strings.HasPrefix(path, "/api/") {
		return false
	}
	if !p.hasToken(w, r) {
		return true
	}
	if path == "/api/state" {
		if r.Method != http.MethodGet {
			p.refuse(w, r, http.StatusMethodNotAllowed, "GET only")
			return true
		}
		p.serveState(w, r)
		return true
	}
	if r.Method != http.MethodPost {
		p.refuse(w, r, http.StatusMethodNotAllowed, "POST only")
		return true
	}
	if !jsonBody(r) {
		p.refuse(w, r, http.StatusUnsupportedMediaType, "a JSON body")
		return true
	}
	var req struct {
		Source string `json:"source"`
		Zip    string `json:"zip"`
		Folder string `json:"folder"`
		Now    bool   `json:"now"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, launcherBodyMax+1))
	if err != nil || len(body) > launcherBodyMax {
		p.refuse(w, r, http.StatusRequestEntityTooLarge, "the body is too big")
		return true
	}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			launcherReply(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "The call's body isn't JSON."})
			return true
		}
	}
	res := map[string]any{}
	switch path {
	case "/api/first":
		err = f.First(req.Source, req.Zip, req.Folder)
	case "/api/pick-zip":
		var zip string
		if zip, err = f.PickZip(req.Folder); err == nil {
			res["zip"] = zip
		}
	case "/api/pick-folder":
		var folder string
		if folder, err = f.PickFolder(req.Folder); err == nil {
			res["folder"] = folder
		}
	case "/api/update":
		err = f.Update(req.Now)
	case "/api/quit":
		f.Quit("the page's Quit")
	default:
		err = callErr(http.StatusConflict, "Not before the game is set up.")
	}
	if err != nil {
		code := http.StatusConflict
		var ce *launcherCallError
		if errors.As(err, &ce) {
			code = ce.code
		}
		launcherReply(w, code, map[string]any{"ok": false, "error": cleanLine(err.Error())})
		return true
	}
	res["ok"] = true
	launcherReply(w, http.StatusOK, res)
	return true
}

// launcherPageWanted says before the update's question whether this start runs the launcher (launcherSetting, and the
// settings that turn it off: --check, --setup-only, picker = off, tunnel = off, also a Start-Server.ini's),
// so the offer goes onto the page instead of the console.
func launcherPageWanted(flag string, ccfg, scfg Config, nonInteractive, other bool, pickerFlag, tunnelFlag string) bool {
	if on, err := launcherSetting(flag, ccfg, nonInteractive); err != nil || !on || other {
		return false
	}
	if p, err := pickerSetting(firstNonEmpty(pickerFlag, ccfg["picker"])); err != nil || p == PickerOff {
		return false
	}
	m, err := tunnelMode(firstNonEmpty(tunnelFlag, ccfg["tunnel"]))
	if err != nil || m == TunnelOff {
		return false
	}
	if m == TunnelAuto && scfg != nil {
		if sm, err := tunnelMode(scfg["tunnel"]); err == nil && sm == TunnelOff {
			return false
		}
	}
	return true
}
