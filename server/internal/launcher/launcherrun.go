package launcher

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/moviepatch"
)

// Start-Client's launcher mode (LAUNCH1): with launcher = on Start-Client sets the copy up and starts
// the front as in picker mode, then serves the launcher's page and opens its window instead of starting the game;
// the page's Play starts the game (launcherapp.go), its exit returns to the page, Quit (or the window's close without
// a game) ends Start-Client. launcher = off is the flow before it, unchanged.

// LauncherKey is Start-Client.ini's launcher key.
const LauncherKey = "launcher"

// LauncherURLFlag is the test hook that writes the page's address with its token into a file (a test client then
// drives the page; never needed by a player).
const LauncherURLFlag = "test-launcher-url"

// launcherSetting reads --launcher and Start-Client.ini's launcher: on (the default) or off. --non-interactive (a
// script's start) keeps the console flow unless --launcher on is given: the launcher waits for a person's clicks.
func launcherSetting(flagValue string, ccfg Config, nonInteractive bool) (bool, error) {
	v, from := strings.ToLower(strings.TrimSpace(flagValue)), "--launcher"
	if v == "" {
		if nonInteractive {
			return false, nil
		}
		v, from = strings.ToLower(strings.TrimSpace(ccfg[LauncherKey])), ClientConfigName+"'s launcher"
	}
	switch v {
	case "", "on", "yes", "true", "1":
		return true, nil
	case "off", "no", "false", "0":
		return false, nil
	}
	return false, fmt.Errorf("%s = %s: use on or off", from, v)
}

// launcherRun is what runLauncher needs from RunClient.
type launcherRun struct {
	addr     string // the page's address (--launcher-addr)
	urlFile  string // the test hook's file for the page's address ("": none)
	window   bool   // open the window (false: a test client drives the page)
	profile  string // Edge's profile folder for the window
	front    *Front
	selected string // the server selected at the start (a tag; "": the first of the list)
	game     launcherGame
	quit     <-chan os.Signal // Ctrl+C, the console closed
	early    *firstPhase      // the page served before main (the first start, the update offer): kept with its window

	// the tray icon (launchertray.go): settings nil = none; hidden starts in the tray (--tray), trayTest is the test
	// hook's file, tracker the front's view of the game, rest what rests while the launcher sits there unused
	settings *launcherSettings
	hidden   bool
	trayTest string
	tracker  *presenceTracker
	rest     func()
	// findUpdate looks for a newer release while the launcher runs (launcherready.go; nil: update_check = off); then is
	// given what starts it once this Start-Client has ended
	findUpdate func() *readyUpdate
	then       func(start func() int)

	art   *launcherArt   // the pictures from the player copy (launcherart.go; nil: none)
	music *launcherMusic // the login music's switch (launchermusic.go; nil: none)

	exeDir  string         // Start-Client.exe's folder, where the extensions are looked for (extensions.go; "": none)
	data    string         // Start-Client's data folder (Dawngate-Data)
	editors []*editorFlags // the editors' flags (exteditor.go)
}

// runLauncher serves the page until the launcher quits; it returns Start-Client's exit code.
func runLauncher(o IO, r launcherRun) int {
	win := &launcherWindows{}
	r.game.focus = win.show
	r.game.gameFront = func(pid int, done <-chan struct{}) {
		if w := win.get(); w != nil {
			w.GameToFront(pid, done)
		}
	}
	r.game.logf = func(format string, a ...any) { fmt.Fprintf(o.Out, "  launcher "+format+"\n", a...) }
	if r.art != nil { // the copy's art (launcherart.go): made off the page's goroutine; Play's setup waits for it
		r.art.start(r.game.logf)
		defer r.art.end()
		if prepare := r.game.prepare; prepare != nil {
			r.game.prepare = func(tag string, w io.Writer) error { r.art.wait(); return prepare(tag, w) }
		}
	}
	app := newLauncherApp(r.front, r.game, r.selected)
	if r.front != nil && r.front.Launcher != nil { // set before any game runs: the front reads it from the game's connections
		r.front.Launcher.Report = app.loginEvent
	}
	app.art, app.music, app.windows = r.art, r.music, win
	win.closed = app.WindowClosed
	if r.exeDir != "" {
		app.ext = &extensionFinder{exeDir: r.exeDir, pages: map[string]string{}, logf: r.game.logf}
		for _, f := range r.editors {
			app.ext.pages[f.k.id] = f.pages
			ed := &extEditor{k: f.k, addr: f.addr, exeDir: r.exeDir, data: r.data,
				window: r.window, out: o.Out, logf: r.game.logf, unseenBy: app.extensionUnseen, closed: app.extensionClosed,
				minimise: func() {
					if w := win.get(); w != nil {
						w.Minimise()
					}
				},
				yield: func(pid int) {
					if w := win.get(); w != nil {
						w.Yield(pid)
					}
				}}
			if app.game.test != nil {
				ed.tests = app
			}
			if r.urlFile != "" {
				ed.urlFile = editorURLFile(r.urlFile, f.k.id)
			}
			app.editors = append(app.editors, ed)
			defer ed.end()
		}
		app.ext.look() // before the page's first state
		if app.game.test != nil {
			removeTestFolders(app.game.test.data, r.game.logf)
		}
	}
	var page *launcherPage
	var stop func()
	var err error
	win.opening.Lock() // the icon is there before the window: a click on it waits for that one
	defer app.withTray(r, func() *appWindow { return launcherOpenWindow(o.Out, page.URL(), r.profile) })()
	if r.early != nil { // the same address, token and window as the first start's page
		page, stop = r.early.handOver(app, r.game.logf), r.early.stop
	} else if page, stop, err = serveLauncherPage(r.addr, func(host string) *launcherPage {
		return newLauncherPage(host, newLauncherToken(), app, r.game.logf)
	}); err != nil {
		win.opening.Unlock()
		return o.fail("The launcher didn't start: %v", err)
	}
	defer stop()
	go app.probeLoop()
	if r.early != nil { // the first start's page goes on: the same address, token and window (handOver)
		fmt.Fprintf(o.Out, "\nThe launcher is ready (the same page: http://%s/)\n", page.host)
	} else {
		fmt.Fprintf(o.Out, "\nThe launcher runs: http://%s/\n", page.host)
	}
	fmt.Fprintln(o.Out, "  Pick the server in its window and press Play; the game's exit brings the window back. Quit there (or "+
		"Ctrl+C here) ends Start-Client and the game.")
	if r.urlFile != "" {
		if err := os.WriteFile(r.urlFile, []byte(page.URL()+"\n"), 0o600); err != nil {
			fmt.Fprintf(o.Out, "  launcher the test hook's file %s: %v\n", r.urlFile, err)
		} else {
			fmt.Fprintf(o.Out, "  launcher test hook: the page's address is in %s (--%s)\n", r.urlFile, LauncherURLFlag)
		}
	}
	var early *appWindow
	if r.early != nil {
		early = r.early.window()
	}
	switch {
	case early != nil:
		win.adopt(early)
	case !r.window:
		fmt.Fprintln(o.Out, "  launcher no window (--non-interactive): the page waits for its calls")
	case r.hidden && app.hasTray():
		fmt.Fprintf(o.Out, "  launcher no window (--%s): its tray icon opens it\n", TrayFlag)
		app.idle()
	default:
		win.adopt(launcherOpenWindow(o.Out, page.URL(), r.profile))
	}
	win.opening.Unlock()
	var earlyQuit <-chan struct{} // a Quit on the first start's page while the launcher got ready
	if r.early != nil {
		earlyQuit = r.early.quit
	}
	if f := editorToOpen(r.editors); f != nil {
		app.OpenExtension(f.k.id) // a refusal shows on the page
	}
	interrupted := false
	for {
		select {
		case <-earlyQuit:
			earlyQuit = nil
			app.Quit(r.early.QuitReason())
		case <-app.Quitting():
			win.end()
			if len(app.openEditors()) > 0 {
				waitEditors(app, r.quit, interrupted)
			}
			fmt.Fprintf(o.Out, "The launcher ends (%s).\n", app.QuitReason())
			app.mu.Lock()
			u := app.updated
			app.mu.Unlock()
			if u != nil && r.then != nil {
				r.then(u.start)
			}
			return 0
		case <-r.quit:
			interrupted = true
			app.Quit("Ctrl+C or the console closed")
		}
	}
}

// waitEditors waits after a Quit until the open editors have closed. Ctrl+C asks them to close (a page may keep its
// window for unsaved changes); a second Ctrl+C doesn't wait any longer.
func waitEditors(app *launcherApp, quit <-chan os.Signal, interrupted bool) {
	open := app.openEditors()
	for _, ed := range open {
		app.logf("%s is still open: Start-Client ends when it closes", ed.k.name())
		if interrupted {
			ed.Ask()
		}
	}
	for ; len(open) > 0; open = app.openEditors() {
		select {
		case <-open[0].Idle():
		case <-quit:
			if interrupted {
				app.logf("Ctrl+C again: Start-Client doesn't wait for %s", open[0].k.name())
				return
			}
			interrupted = true
			for _, ed := range open {
				ed.Ask()
			}
		}
	}
}

// launcherStartGame starts the game for Play (StartGame; the tests' synthetic game replaces it).
var launcherStartGame = func(copy string, o StartOptions) (gameProcess, error) {
	g, err := StartGame(copy, o)
	if err != nil {
		return nil, err
	}
	return g, nil
}

// launcherSelected is the server selected at the start: the one Start-Client was started for (or the ini's, the
// default server's), else the one used last.
func launcherSelected(bm *Bookmarks, preselect string) string {
	if preselect != "" {
		return preselect
	}
	if b, ok := bm.Last(); ok {
		return b.Tag
	}
	return ""
}

// launcherPlaySetup is what Play's steps need from RunClient.
type launcherPlaySetup struct {
	o          IO
	l          setup.Layout
	newSetup   func(out io.Writer, findZip func() (string, error)) (*setup.Setup, error)
	findZip    func() (string, error)
	patchFor   string
	ca         []byte
	bookmarks  *Bookmarks
	md         *MapDownload
	sd         *SkinDownload
	mo         *ModDownload // MOD6: mod delivery (nil: none)
	log        *logging.Log
	front      *Front
	park       bool
	gameMutex  string // what the game holds while it runs (OwnGameMutex; "" in a test lane)
	presence   func(pid int) func()
	checkOther bool // refuse Play while an earlier start's game runs (not in a test lane)
	browser    bool // the page's links open the player's browser (false: --non-interactive, only logged)
	coverOff   bool // test hook --test-login-cover-off: the cover's status stays off (the game's own form shows)
	coverNotes bool // test hook --test-login-notes: the cover notes its facts in the game's log (never for a player)
}

// launcherPlayGame is Play's work in Start-Client (LAUNCH2b): the selected server's maps and skins that are switched on
// and missing downloaded (PREFETCH's session, the content engine: launchercontent.go), the copy set up with that
// server's selection (LAUNCH2a's PlayerContentSetup: only the switched-on maps and skins), the front told the server
// and the copy; then the game started. The front's login delivers nothing in launcher mode (Play did), and every
// login's hello says the launcher chose the content (Front.ContentChosen).
func launcherPlayGame(c launcherPlaySetup) launcherGame {
	room := func() (int, int, error) {
		s, err := c.newSetup(io.Discard, c.findZip)
		if err != nil {
			return 0, 0, err
		}
		base, room := s.MapRoom(c.l.ClientCopy())
		return base, room, nil
	}
	ce := &contentEngine{l: c.l, exeDir: c.o.ExeDir, bm: c.bookmarks, tunnelIP: net.ParseIP(c.patchFor), md: c.md, sd: c.sd,
		mo: c.mo, log: c.log, room: room, logf: func(format string, a ...any) { fmt.Fprintf(c.o.Out, "  launcher "+format+"\n", a...) }}
	c.front.MapDownload, c.front.SkinDownload, c.front.ModDownload, c.front.ContentChosen = nil, nil, nil, true
	g := launcherGame{park: c.park, foreground: ForegroundWindow, presence: c.presence, content: ce,
		prepare: func(tag string, w io.Writer) error {
			out := io.MultiWriter(c.o.Out, w)
			b, ok := c.bookmarks.Find(tag)
			if !ok || b.Tag != tag {
				return fmt.Errorf("the server isn't in the list any more")
			}
			if tag == ThisPCTag { // a server that was told to stop and stays: said before a game starts
				if err := c.front.ThisPC.gone(); err != nil {
					return err
				}
			}
			t0 := time.Now()
			if b.Tag != ThisPCTag {
				playStep(w, "Checking "+displayName(b)+"'s "+ce.listWords(b.Tag))
			}
			cs, err := ce.play(b, out)
			if err != nil {
				return err
			}
			t1 := time.Now()
			playStep(w, "Setting up the game")
			fmt.Fprintf(out, "Setting up the game copy for %s:\n", displayName(b))
			again, err := c.newSetup(out, c.findZip)
			if err != nil {
				return err
			}
			test := c.testOf(tag)
			if test != nil { // an editor's Test: its mod in place of the player's, or its map
				applyTest(&cs, test)
				again.Stop, again.SkipFailedMaps = test.stopped, test.isMap()
			}
			cs.Apply(again)
			// the server on this PC may be setting its match host up just now (warm): Play waits for that
			release, err := setup.LockWait(c.l.Root, 3*time.Minute)
			if err != nil {
				return err
			}
			err = again.Client(c.patchFor, c.ca)
			release()
			if test == nil {
				ce.built(tag, again.LeftMods(c.l.ClientCopy()), installedModVersions(c.l.ClientCopy())) // MOD6: the mods' rows
				ce.modsFailed(again.ModsFailed(c.l.ClientCopy()))                                       // MODFIX2 R4
			}
			ce.played(tag)
			fmt.Fprintf(c.o.Out, "  launcher Play's steps: the server's content %s, the copy's setup %s\n",
				t1.Sub(t0).Round(time.Millisecond), time.Since(t1).Round(time.Millisecond))
			if errors.Is(err, setup.ErrStopped) {
				return errPlayCancelled
			}
			if err == nil && test != nil {
				if err := c.front.ThisPC.checkTest(test, c.l.ClientCopy(), again); err != nil {
					return err
				}
			}
			if err != nil {
				return fmt.Errorf("%s; %s", strings.ReplaceAll(lines(again.Bad()), "\n", "; "), setupAdvice(again.Bad(), c.l.Root))
			}
			c.front.SetMaps(folderDialogMaps(c.o.ExeDir))
			return c.front.launcherPlay(tag, c.l.ClientCopy())
		},
		start: func() (gameProcess, error) {
			return launcherStartGame(c.l.ClientCopy(), StartOptions{Args: gameArgs, Mutex: c.gameMutex, NoActivate: c.park})
		},
		loginStatus: func(on bool, server, name string) error {
			_, err := moviepatch.WriteLoginStatusNotes(c.l.ClientCopy(), on && !c.coverOff, on && c.coverNotes, server, name)
			return err
		}}
	if c.browser {
		g.openURL = startBrowser
	}
	if pc := c.front.ThisPC; pc != nil {
		g.test = &launcherTest{data: c.l.Root, mapsDir: MapsDir(c.o.ExeDir), copy: c.l.ClientCopy(), pc: pc, endSession: c.front.EndSession}
		// This PC's own server starts as soon as the player logs in to it or presses Play, not only when the game's
		// login arrives: it is up, or nearly, by the time the game has started
		g.warm = func(tag string) {
			if tag == ThisPCTag {
				go pc.Ensure(0)
			}
		}
		g.waiting = func(tag string) (string, int) {
			if tag != ThisPCTag {
				return "", 0
			}
			switch st, pct := pc.status(); st {
			case thisPCSetup:
				return "Setting up the server on this PC", pct
			case thisPCStarting:
				return "Starting the server on this PC", -1
			}
			return "", 0
		}
	}
	nameFile := filepath.Join(c.l.Root, "launcher", "thispc-name.txt")
	g.localName = func() string { // the name played with last, else the Windows user's
		if b, err := os.ReadFile(nameFile); err == nil && strings.TrimSpace(string(b)) != "" {
			return strings.TrimSpace(string(b))
		}
		return localDefaultName(os.Getenv("USERNAME"))
	}
	g.setLocalName = func(name string) {
		if name == "" {
			os.Remove(nameFile)
			return
		}
		if os.MkdirAll(filepath.Dir(nameFile), 0o755) == nil {
			os.WriteFile(nameFile, []byte(name+"\n"), 0o600)
		}
	}
	if c.park {
		g.parkEvents = func() ParkEvents { return parkEvents(c.o.Out) }
	}
	if c.checkOther {
		g.otherGame = clientRunning
	}
	return g
}

// testOf is an editor's Test that Play's steps set the copy up for (nil: none).
func (c launcherPlaySetup) testOf(tag string) *serverTest {
	if tag != ThisPCTag {
		return nil
	}
	return c.front.ThisPC.testing()
}

// localDefaultName is the name This PC's player starts with: the Windows user's, as far as a login name takes it
// (letters, digits, - and _; at most 16), else Player.
func localDefaultName(user string) string {
	var b strings.Builder
	for _, r := range user {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
		if b.Len() >= 16 {
			break
		}
	}
	if b.Len() < 3 {
		return "Player"
	}
	return b.String()
}
