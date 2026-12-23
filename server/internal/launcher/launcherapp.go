package launcher

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/modedit"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/version"
)

// The launcher's state and calls (LAUNCH1): one state object in Start-Client, which the page
// renders from GET /api/state. Version 1 has the states main, preparing, starting and ingame (first and setup are
// the first start's, LAUNCH3):
//
//	main       the servers (bookmarks.json with This PC and the default server), the selected one, Play
//	preparing  Play's steps: the copy set up again for the selected server, its skins and maps fetched (PREFETCH)
//	starting   the game process starts
//	ingame     the game runs; its exit returns to main with the reason
//
// A call answers at once (an add or a trust after one probe of the server, at most the front's connect timeout);
// Play's steps run in their own goroutine and show in the state.

// The launcher's states.
const (
	launcherMain      = "main"
	launcherPreparing = "preparing"
	launcherStarting  = "starting"
	launcherInGame    = "ingame"
	launcherQuitting  = "quitting"
)

// launcherServers is what the launcher needs of the server list (the front, launcherfront.go; the tests' fakes).
type launcherServers interface {
	// launcherStatuses probes every server of the list (at most the front's probe timeout).
	launcherStatuses() []serverStatus
	// launcherServedKey is the whole key a server's last probe saw ("": none).
	launcherServedKey(b Bookmark) string
	launcherList() []Bookmark
	launcherFind(tag string) (Bookmark, bool)
	launcherAdd(address, name string) (Bookmark, error)
	launcherRemove(tag string) (Bookmark, error)
	// launcherTrust pins the key the page showed for a server, only when a fresh probe still shows it (its fingerprint).
	launcherTrust(tag, key string) (string, error)
}

// launcherGame is Play's work (RunClient's closures; the tests' fakes).
type launcherGame struct {
	// prepare gets the player copy ready for the server tag (the setup, the fetch, the front's preselect); its lines
	// go to out.
	prepare    func(tag string, out io.Writer) error
	start      func() (gameProcess, error)
	park       bool                    // --test-park: the game kept parked
	foreground func() uintptr          // ForegroundWindow (nil: none), given back by Park
	presence   func(pid int) func()    // the Discord status for a game (nil: none)
	otherGame  func() bool             // a game of an earlier start runs (OwnGameMutex; nil: not checked)
	focus      func()                  // brings the launcher's window forward (nil: nothing)
	parkEvents func() ParkEvents       // the test hook's lines (nil: none)
	logf       func(string, ...any)    // Start-Client's console (nil: none)
	closeGame  func(gameProcess, bool) // closeGame (nil: the package's)
	// loginStatus turns the login screen's cover on for a game (the server's display name, the login name) or off
	// again after it (moviepatch.WriteLoginStatus; nil: none)
	loginStatus func(on bool, server, name string) error
	// openURL opens a server's page in the player's browser (nil: only logged)
	openURL func(url string) error
	content *contentEngine // the content column and Play's downloads (launchercontent.go; nil: none)
	// gameFront gives a started game's window the foreground (the launcher's window has it; nil: nothing); done is
	// closed at the game's exit. Not called for a parked game.
	gameFront func(pid int, done <-chan struct{})
	// warm gets a server ready ahead of the game's login (This PC's own server starts; nil: nothing): at the page's
	// login to it and at Play
	warm func(tag string)
	// waiting is what a server still does before a game's login can pass ("" nothing: This PC's first setup; nil: none)
	waiting func(tag string) (text string, pct int)
	// localName keeps the name last played with on This PC between starts (nil: not kept)
	localName    func() string
	setLocalName func(string)
	// test is what an editor's Test needs beside these (modtest.go; nil: no Test)
	test *launcherTest
}

// pageServer is a server as the page shows it. Every text a server could have chosen (the version) is cleaned and
// capped here; the page puts texts in with textContent only.
type pageServer struct {
	Tag     string `json:"tag"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Port    int    `json:"port"`
	Fixed   bool   `json:"fixed"` // This PC: never removed
	// Status is the list file's word (front_list.go): ok, new, changed, unreachable, no_gateway, unknown, or This PC's
	// local, setup, starting, failed; "" before the first probe.
	Status string `json:"status"`
	PingMS int64  `json:"ping_ms"`
	// Key is ok, new, changed or unknown; Fingerprint the served key's, Trusted the trusted one's; ServedKey the whole
	// served key while it is new (the page's Review sends it back with POST /api/trust).
	Key          string `json:"key"`
	Fingerprint  string `json:"fingerprint"`
	Trusted      string `json:"trusted"`
	ServedKey    string `json:"served_key"`
	Version      string `json:"version"`
	VersionState string `json:"version_state"`
	Signup       string `json:"signup"`
	// Hosts are the regions of the server's match hosts, each with the machines that are there now (nil: the server
	// names none: a release before the fact, no match hosts, not reached, This PC)
	Hosts []tunnel.HostRegion `json:"hosts,omitempty"`
}

// pageGame is the running game.
type pageGame struct {
	Pid    int    `json:"pid"`
	Server string `json:"server"` // its tag
	Name   string `json:"name"`
	// LoggedIn: the game's login passed (always true without the launcher's login: the game's own screen decides)
	LoggedIn bool   `json:"logged_in"`
	Login    string `json:"login"` // the login name the game logs in with ("": the game's own login screen)
}

// pageProgress is what the page's one progress bar shows while Play's steps run and until the game is logged in.
type pageProgress struct {
	Text   string `json:"text"`   // the step: "Downloading Grove", "Setting up the game", "Starting the game"
	Detail string `json:"detail"` // its measure in words ("1.2 of 4.1 MB"; "" none)
	Pct    int    `json:"pct"`    // 0 to 100; -1: no measure (the bar runs)
}

// pageState is GET /api/state's answer.
type pageState struct {
	State    string       `json:"state"`
	Version  string       `json:"version"`
	Selected string       `json:"selected"`
	Servers  []pageServer `json:"servers"`
	Probed   bool         `json:"probed"` // the list has been probed at least once
	// Message is the step that runs (preparing, starting), Lines its last lines
	Message string    `json:"message"`
	Lines   []string  `json:"lines"`
	Error   string    `json:"error"` // the last call's or Play's failure ("": none)
	Exit    string    `json:"exit"`  // how the last game ended
	Game    *pageGame `json:"game"`
	Plays   int       `json:"plays"`
	// Content is the selected server's content list (launchercontent.go; null without one).
	Content any `json:"content"`
	// Login: Play needs a login on the page (the front's launcher mode); Account is the selected server's (null: not
	// logged in).
	Login   bool         `json:"login"`
	Account *pageAccount `json:"account"`

	// Rules is the selected server's rules ("": none; launcherrules.go), Ban why its account can't play there, Warning
	// a warning to confirm (null: none; launchernotice.go)
	Rules   string       `json:"rules"`
	Ban     *pageBan     `json:"ban"`
	Warning *pageWarning `json:"warning"`

	// Progress is Play's running step for the page's bar (null: nothing runs)
	Progress *pageProgress `json:"progress"`

	// Art is what of the player copy's art the page may show (launcherart.go; null: none, the plain look)
	Art *pageArt `json:"art"`
	// MusicOn: the player wants the login music (launchermusic.go; it plays when Art's music is there too)
	MusicOn bool `json:"music_on"`

	// Extensions are the launcher's extensions that are installed (extensions.go; left out: none)
	Extensions []pageExtension `json:"extensions,omitempty"`

	// The launcher with its tray icon (launchertray.go; all left out without one): its settings, what the page opens
	// once for the icon's menu ("settings"), a question for the player, and the version of an update that is ready
	Settings *pageSettings `json:"settings,omitempty"`
	Show     string        `json:"show,omitempty"`
	Question *pageQuestion `json:"question,omitempty"`
	Update   string        `json:"update_ready,omitempty"`
}

// launcherApp is the launcher's state.
type launcherApp struct {
	servers    launcherServers
	game       launcherGame
	version    string
	probeEvery time.Duration // the list's probe while main shows (0: 10 s)

	mu       sync.Mutex
	state    string
	selected string
	list     []pageServer
	probed   bool
	message  string
	step     string // Play's running step, as prepare said it ("": none)
	// the setup's items within the step (its lines "[ok] <item> ..."): the one that ran last, how many ran, and how
	// many the last whole setup had (the bar's measure; 0: not known yet)
	stepItem               string
	stepItems, stepItemsOf int
	lines                  []string
	errText                string
	exit                   string
	g                      gameProcess
	gameTag                string
	gameName               string
	gdone                  chan struct{}
	plays                  int
	busy                   bool // a call that changes the list runs (add, remove, trust)
	quitAfter              bool // the window closed: quit once neither a game nor an editor runs
	closeAsked             bool // the page (Close the game, Quit) asked the running game to close
	quitOnce               sync.Once
	quit                   chan struct{} // closed at Quit
	quitReason             string
	wake                   chan struct{}

	launcherTray // the tray icon, the settings and the notifications (launchertray.go)

	// the login (launcheraccount.go): logins nil = none (Play with the game's own login screen)
	logins          launcherLogins
	accounts        map[string]*runLogin // per server tag, this run only
	forgot          map[string]bool      // servers logged out of in this run: a kept login isn't taken up again
	gameLogin       string               // the running game's login name
	loginsPassed    int                  // the running game's logins that passed
	loggedOutInGame bool                 // the running game logged out
	exitWhy         string               // the page's line for the running game's end, when the login decided it
	endedSeq        int                  // the running game's lost connections so far (endedWait's check)
	art             *launcherArt         // the pictures from the player copy (nil: none)
	rules           map[string]string    // the servers' rules by tag (launcherrules.go)
	rulesAsked      map[string]int
	bans            map[string]*serverBan // by server tag (launchernotice.go)
	banCount        int
	warnings        map[string]*pageWarning
	seen            map[string]map[int64]bool // the warnings confirmed in this run
	savedChecked    map[string]bool           // the saved login was checked in this run
	clock           func() time.Time          // nil: time.Now (the tests)
	music           *launcherMusic            // the login music's switch (nil: none, the page shows no speaker)

	ext        *extensionFinder       // the launcher's extensions (nil: none looked for)
	editors    []*extEditor           // their windows, in the list's order (nil: none)
	lastEditor string                 // the one opened last
	test       *editorTest            // the last Test (nil: none)
	tests      map[string]*editorTest // each editor's last one
}

const launcherMaxLines = 40

func newLauncherApp(servers launcherServers, game launcherGame, selected string) *launcherApp {
	a := &launcherApp{servers: servers, game: game, version: version.String(), state: launcherMain, selected: selected,
		quit: make(chan struct{}), wake: make(chan struct{}, 1), tests: map[string]*editorTest{}}
	if a.game.closeGame == nil {
		a.game.closeGame = closeGame
	}
	if l, ok := servers.(launcherLogins); ok && l.launcherLoginOn() {
		a.logins = l
	}
	a.list = a.pageList(nil)
	a.fixSelection()
	return a
}

func (a *launcherApp) logf(format string, args ...any) {
	if a.game.logf != nil {
		a.game.logf(format, args...)
	}
}

// Quitting is closed when the launcher ends (the page's Quit, the window closed without a game, Ctrl+C).
func (a *launcherApp) Quitting() <-chan struct{} { return a.quit }

// QuitReason says why it ended.
func (a *launcherApp) QuitReason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.quitReason
}

// pageList is the list for the page from a probe's statuses (nil: the bookmarks, not probed yet).
func (a *launcherApp) pageList(sts []serverStatus) []pageServer {
	probed := sts != nil
	if !probed {
		for _, b := range a.servers.launcherList() {
			sts = append(sts, serverStatus{Bookmark: b})
		}
	}
	out := make([]pageServer, 0, len(sts))
	for _, s := range sts {
		ps := pageServer{Tag: s.Tag, Name: capText(cleanLine(s.Name), 64), Address: capText(cleanLine(s.Address), 128),
			Port: s.GatewayPort, Fixed: s.Tag == ThisPCTag, PingMS: s.PingMS, Key: s.Key, Fingerprint: s.Served,
			Trusted: s.Trusted, Version: capText(cleanLine(version.Clean(s.Version)), 40), VersionState: s.VState,
			Signup: s.Signup}
		if !ps.Fixed {
			for _, h := range s.Hosts { // a server's own words: cleaned and capped like its other texts
				ps.Hosts = append(ps.Hosts, tunnel.HostRegion{Alias: h.Alias, Name: capText(cleanLine(h.Name), 40), Machines: h.Machines})
			}
		}
		if probed {
			ps.Status = s.status()
		}
		if ps.Key == "new" && s.Reachable {
			ps.ServedKey = a.servers.launcherServedKey(s.Bookmark)
		}
		out = append(out, ps)
	}
	return out
}

// sizeText is a size in the unit that fits it.
func sizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

// capText cuts a text to n runes.
func capText(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// fixSelection keeps the selection on a server of the list (under a.mu, or before the app is shared): after a
// removal the first server that isn't This PC, else This PC.
func (a *launcherApp) fixSelection() {
	if _, ok := a.server(a.selected); ok {
		return
	}
	a.selected = ""
	for _, s := range a.list {
		if a.selected == "" && !s.Fixed {
			a.selected = s.Tag
		}
	}
	if a.selected == "" && len(a.list) > 0 {
		a.selected = a.list[0].Tag
	}
}

// Probe probes the list now and keeps the result.
func (a *launcherApp) Probe() {
	a.ext.look()
	sts := a.servers.launcherStatuses()
	list := a.pageList(sts)
	a.mu.Lock()
	a.list, a.probed, a.probedAt = list, true, time.Now()
	a.fixSelection()
	a.mu.Unlock()
	a.lookUp()
}

// wakeProbe asks probeLoop for a probe now.
func (a *launcherApp) wakeProbe() {
	select {
	case a.wake <- struct{}{}:
	default:
	}
}

// probeLoop probes the list at once, then every probeEvery while main shows and when asked, until Quit. It rests while
// no window is there to show it (the tray).
func (a *launcherApp) probeLoop() {
	every := a.probeEvery
	if every == 0 {
		every = 10 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		a.mu.Lock()
		show := a.state == launcherMain
		a.mu.Unlock()
		if show && a.watched() {
			a.Probe()
		}
		select {
		case <-a.quit:
			return
		case <-t.C:
		case <-a.wake:
		}
	}
}

// State is the page's view, a copy.
func (a *launcherApp) State() pageState {
	settings := a.pageSettings()
	a.mu.Lock()
	defer a.mu.Unlock()
	st := pageState{State: a.state, Version: version.Clean(a.version), Selected: a.selected,
		Servers: append([]pageServer{}, a.list...), Probed: a.probed, Message: a.message,
		Lines: append([]string{}, a.lines...), Error: a.errText, Exit: a.exit, Plays: a.plays, Login: a.logins != nil,
		Account: a.account(), Rules: a.rules[a.selected], Ban: a.pageBan(), Warning: a.warnings[a.selected]}
	if a.g != nil {
		st.Game = &pageGame{Pid: a.g.ID(), Server: a.gameTag, Name: a.gameName, Login: a.gameLogin,
			LoggedIn: a.logins == nil || a.loginsPassed > 0}
	}
	var pc *pageContent
	if s, ok := a.server(a.selected); ok && a.game.content != nil {
		pc = a.game.content.page(s)
		st.Content = pc
	}
	st.Progress = a.progress(pc)
	st.Art = a.art.state()
	st.MusicOn = a.music != nil && a.music.on()
	st.Extensions = a.ext.state()
	st.Settings, st.Show, st.Question, st.Update = settings, a.showing, a.question, a.update
	return st
}

// progress is the page's bar (under a.mu): Play's downloads with their measure, else the running step; the game's
// start; then the wait for the game's login. Nothing in main, and nothing once the game is logged in.
func (a *launcherApp) progress(pc *pageContent) *pageProgress {
	switch a.state {
	case launcherPreparing:
		if pc != nil && pc.Cancel {
			var done, size int64
			var n, finished int
			title := ""
			for _, d := range pc.Downloads {
				n++
				size += d.Size
				done += min(d.Done, max(d.Size, d.Done))
				if d.State != "downloading" {
					finished++
				} else if title == "" {
					title = d.Title
				}
			}
			if n > 0 && finished == n { // all here: they are checked and put into the folders
				return &pageProgress{Text: "Checking what was downloaded", Pct: -1}
			}
			if n > 0 {
				p := &pageProgress{Text: "Downloading " + firstNonEmpty(title, "content"), Pct: -1,
					Detail: sizeText(done) + " of " + sizeText(size)}
				if n > 1 {
					p.Detail += fmt.Sprintf(" · %d of %d", min(finished+1, n), n)
				}
				if size > 0 {
					p.Pct = int(min(done*100/size, 100))
				}
				return p
			}
		}
		p := &pageProgress{Text: firstNonEmpty(a.step, "Getting the game ready"), Pct: -1}
		if a.stepItems > 0 {
			if of := max(a.stepItemsOf, playSetupItems); of > 0 {
				p.Pct = min(a.stepItems*100/of, 99)
			}
		}
		return p
	case launcherStarting:
		return &pageProgress{Text: "Starting the game", Pct: -1}
	case launcherInGame:
		if a.logins == nil || a.loginsPassed > 0 {
			return nil
		}
		if a.game.waiting != nil {
			if text, pct := a.game.waiting(a.gameTag); text != "" {
				return &pageProgress{Text: text, Pct: pct}
			}
		}
		return &pageProgress{Text: "Logging in as " + a.gameLogin, Pct: -1}
	}
	return nil
}

func (a *launcherApp) setState(state, message string) {
	a.mu.Lock()
	a.state, a.message = state, message
	a.mu.Unlock()
	a.logf("state %s%s", state, map[bool]string{true: "", false: ": " + message}[message == ""])
}

// say adds a line of Play's steps.
func (a *launcherApp) say(line string) {
	line = cleanLine(strings.TrimSpace(line))
	if line == "" {
		return
	}
	a.mu.Lock()
	a.lines = append(a.lines, line)
	if n := len(a.lines); n > launcherMaxLines {
		a.lines = append([]string(nil), a.lines[n-launcherMaxLines:]...)
	}
	a.mu.Unlock()
}

// failed records a call's failure for the page (and returns it). A ban leaves no line, which would outlive it: the page
// shows it by itself (pageState.Ban, the login's answer).
func (a *launcherApp) failed(err error) error {
	if asBan(err) != nil {
		a.logf("%v", err)
		return err
	}
	if err != nil {
		a.mu.Lock()
		a.errText = cleanLine(err.Error())
		a.mu.Unlock()
		a.logf("%v", err)
	}
	return err
}

// mainOnly refuses a call that changes the list or starts the game outside main.
func (a *launcherApp) mainOnly(what string) error {
	switch a.state {
	case launcherMain:
		return nil
	case launcherQuitting:
		return callErr(http.StatusConflict, "The launcher is quitting.")
	}
	return callErr(http.StatusConflict, "%s isn't possible while the game starts or runs.", what)
}

// server is a server of the page's list by tag.
func (a *launcherApp) server(tag string) (pageServer, bool) {
	for _, s := range a.list {
		if s.Tag == tag {
			return s, true
		}
	}
	return pageServer{}, false
}

// Select selects a server (POST /api/select): Play goes there.
func (a *launcherApp) Select(tag string) error {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if err := a.choose(tag); err != nil {
		return err
	}
	a.lookUp()
	return nil
}

func (a *launcherApp) choose(tag string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.server(tag); !ok {
		return callErr(http.StatusNotFound, "No server %q in the list.", capText(tag, 20))
	}
	if a.state == launcherQuitting {
		return callErr(http.StatusConflict, "The launcher is quitting.")
	}
	if a.selected != tag {
		a.selected, a.errText = tag, ""
		a.logf("selected %s", tag)
	}
	return nil
}

// begin marks a list call as running (one at a time, in main only).
func (a *launcherApp) begin(what string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.mainOnly(what); err != nil {
		return err
	}
	if a.busy {
		return callErr(http.StatusConflict, "Wait until the last change is done.")
	}
	a.busy, a.errText = true, ""
	return nil
}

func (a *launcherApp) end() {
	a.mu.Lock()
	a.busy = false
	a.mu.Unlock()
}

// Add adds a server (POST /api/add) once its gateway answers, and selects it; a server in the list already is
// selected. It returns the server's tag.
func (a *launcherApp) Add(address, name string) (string, error) {
	if err := a.begin("Adding a server"); err != nil {
		return "", err
	}
	defer a.end()
	if strings.TrimSpace(address) == "" {
		return "", a.failed(callErr(http.StatusBadRequest, "Type the server's address."))
	}
	if strings.ContainsAny(name, "=\r\n\t") {
		return "", a.failed(callErr(http.StatusBadRequest, "The name can't hold = or line breaks."))
	}
	b, err := a.servers.launcherAdd(address, name)
	if err != nil {
		return "", a.failed(callErr(http.StatusBadRequest, "%v", err))
	}
	a.Probe()
	a.mu.Lock()
	a.selected = b.Tag
	a.mu.Unlock()
	a.logf("added %s (%s): selected", b.Tag, b.Gateway())
	return b.Tag, nil
}

// Remove removes a server (POST /api/remove); This PC stays.
func (a *launcherApp) Remove(tag string) error {
	if err := a.begin("Removing a server"); err != nil {
		return err
	}
	defer a.end()
	b, err := a.servers.launcherRemove(strings.ToLower(strings.TrimSpace(tag)))
	if errors.Is(err, ErrFixed) {
		return a.failed(callErr(http.StatusForbidden, "This PC is always in the list."))
	}
	if errors.Is(err, ErrNoBookmark) {
		return a.failed(callErr(http.StatusNotFound, "No server %q in the list.", capText(tag, 20)))
	}
	if err != nil {
		return a.failed(err)
	}
	a.logf("removed %s (%s)", b.Tag, b.Gateway())
	a.mu.Lock() // its tag may name another server later
	delete(a.rules, b.Tag)
	delete(a.rulesAsked, b.Tag)
	delete(a.bans, b.Tag)
	delete(a.warnings, b.Tag)
	delete(a.seen, b.Tag)
	delete(a.savedChecked, b.Tag)
	a.mu.Unlock()
	a.Probe()
	return nil
}

// Trust pins a server's key that the player reviewed on the page (POST /api/trust): only the key a fresh probe still
// shows, only a new one (a changed key is never replaced here).
func (a *launcherApp) Trust(tag, key string) error {
	if err := a.begin("Trusting a key"); err != nil {
		return err
	}
	defer a.end()
	fp, err := a.servers.launcherTrust(strings.ToLower(strings.TrimSpace(tag)), strings.TrimSpace(key))
	if err != nil {
		return a.failed(err)
	}
	a.logf("trusting %s's tunnel key %s (reviewed on the page)", tag, fp)
	a.Probe()
	return nil
}

// Play starts Play's steps for the selected server (POST /api/play): refused outside main, for a server whose key
// isn't trusted (Review first) or changed, of another version, and while another client runs.
func (a *launcherApp) Play() error { return a.play(nil) }

// play is Play, or with t an editor's Test (modtest.go): on This PC, whatever is selected. A Test's refusal goes to the
// editor's page only. A Test that waited for the last one's end (Test again) starts from the launcher's preparing.
func (a *launcherApp) play(t *editorTest) error {
	failed := a.failed
	if t != nil {
		failed = func(err error) error { return err }
	}
	a.mu.Lock()
	again := t != nil && t.waiting && a.state == launcherPreparing
	if !again {
		if err := a.mainOnly("Play"); err != nil {
			a.mu.Unlock()
			return err
		}
	}
	if a.busy {
		a.mu.Unlock()
		return callErr(http.StatusConflict, "Wait until the last change is done.")
	}
	tag := a.selected
	if t != nil {
		tag = ThisPCTag
	}
	s, ok := a.server(tag)
	a.mu.Unlock()
	var err error
	switch {
	case !ok:
		err = callErr(http.StatusConflict, "Select a server first.")
	case s.Key == "new" && !s.Fixed:
		err = callErr(http.StatusConflict, "%s shows a key you haven't trusted yet: Review it first.", s.Name)
	case s.Key == "changed" && !s.Fixed:
		err = callErr(http.StatusConflict, "%s shows another key than the one you trusted: it can't be played on until "+
			"its operator explains why (see the troubleshooting guide, The server's key has changed).", s.Name)
	case (s.VersionState == versionOther || s.VersionState == versionUnknown) && !s.Fixed:
		v := s.Version
		if v == "" {
			v = "an older one"
		}
		err = callErr(http.StatusConflict, "%s runs another version (%s): it takes only Start-Client of its own release.", s.Name, v)
	case a.game.otherGame != nil && a.game.otherGame():
		err = callErr(http.StatusConflict, "A game from an earlier start still runs on this PC (Start-Client runs only one at a time): close it, then press Play again.")
	}
	if err != nil {
		return failed(err)
	}
	a.mu.Lock()
	if a.state != launcherMain && !(again && a.state == launcherPreparing) || a.busy { // changed meanwhile
		a.mu.Unlock()
		return callErr(http.StatusConflict, "Play isn't possible now.")
	}
	if err := a.playLogin(s); err != nil {
		a.mu.Unlock()
		return failed(err)
	}
	if t != nil {
		a.test, a.tests[t.editor], t.waiting = t, t, false
		s.Name += " (testing " + cleanLine(t.title) + ")" // what the launcher's page shows
	}
	a.loginsPassed, a.loggedOutInGame, a.exitWhy = 0, false, ""
	a.state, a.message, a.lines, a.errText, a.exit = launcherPreparing, "Getting the game ready for "+s.Name, nil, "", ""
	a.step = ""
	a.plays++
	ready := a.readying
	a.mu.Unlock()
	a.logf("Play: %s (%s)", s.Tag, s.Address)
	go a.run(s, t, ready)
	return nil
}

// lineSink passes Play's step lines to the page.
type lineSink struct{ a *launcherApp }

// playSetupItems is how many items the player copy's setup has about (the bar's measure before one whole setup ran
// in this start).
const playSetupItems = 34

// Step names Play's running step for the page's bar (playStep).
func (w lineSink) Step(text string) {
	a := w.a
	a.mu.Lock()
	if a.stepItems > 0 {
		a.stepItemsOf = a.stepItems
	}
	a.step, a.stepItem, a.stepItems = cleanLine(text), "", 0
	a.mu.Unlock()
}

// setupItem is the item of one of the setup's lines ("  [done]     client texts   client\...": client texts; "": not
// such a line).
func setupItem(line string) string {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "[") {
		return ""
	}
	i := strings.Index(line, "]")
	if i < 0 {
		return ""
	}
	rest := strings.TrimSpace(line[i+1:])
	if j := strings.Index(rest, "  "); j > 0 { // the item's column ends at two blanks
		rest = rest[:j]
	} else if f := strings.Fields(rest); len(f) > 2 {
		rest = strings.Join(f[:2], " ")
	}
	return capText(strings.TrimPrefix(rest, "client "), 40)
}

// playStep tells the page which step of Play runs, when w is the page's sink.
func playStep(w io.Writer, text string) {
	if s, ok := w.(interface{ Step(string) }); ok {
		s.Step(text)
	}
}

func (w lineSink) Write(p []byte) (int, error) {
	for _, l := range strings.Split(string(p), "\n") {
		w.a.say(l)
		if item := setupItem(l); item != "" {
			w.a.mu.Lock()
			w.a.stepItem = item
			w.a.stepItems++
			w.a.mu.Unlock()
		}
	}
	return len(p), nil
}

// run is Play's steps (its own goroutine); t: a Test's; ready: a preparation ahead that runs still (launcherready.go).
func (a *launcherApp) run(s pageServer, t *editorTest, ready *readyRun) {
	back := func(err error) {
		if t != nil {
			if errors.Is(err, errPlayCancelled) || a.testStopped(t) {
				err = nil
			} else {
				err = t.testFailure(a.testStep(t), err)
			}
			a.endTest(t, err)
			err = nil // the editor's page has it
		}
		a.mu.Lock()
		quitting := a.state == launcherQuitting
		if !quitting {
			a.state, a.message = launcherMain, ""
		}
		gone := a.quitAfter
		a.mu.Unlock()
		if t == nil {
			a.failed(err)
		}
		if gone && len(a.openEditors()) == 0 { // nobody is left to see the page
			a.Quit("the window was closed and the game didn't start")
			return
		}
		if err != nil && !errors.Is(err, errPlayCancelled) && !a.watched() { // the window was closed meanwhile: it says why
			a.showWindow()
		}
		a.wakeProbe()
	}
	if err := a.waitReady(ready, s.Tag); err != nil {
		back(err)
		return
	}
	t0 := time.Now()
	var up *testServerUp
	if t != nil {
		var err error
		lineSink{a}.Step(t.stepText(modedit.StepBuilding))
		if up, err = a.buildTest(t); err == nil && !a.testStepTo(t, modedit.StepPreparing) {
			err = errPlayCancelled
		}
		if err != nil {
			back(err)
			return
		}
	} else if a.game.warm != nil {
		a.game.warm(s.Tag)
	}
	if err := a.checkKept(s); err != nil {
		back(err)
		return
	}
	if err := a.game.prepare(s.Tag, lineSink{a}); err != nil {
		if !errors.Is(err, errPlayCancelled) && !errors.Is(err, errServerStays) {
			err = fmt.Errorf("The game copy isn't ready: %v", err)
		}
		back(err)
		return
	}
	if t != nil {
		err := errPlayCancelled
		if a.testStepTo(t, modedit.StepStarting) {
			lineSink{a}.Step(t.stepText(modedit.StepStarting))
			err = up.wait(a, t)
		}
		if err != nil {
			back(err)
			return
		}
	}
	a.mu.Lock()
	if a.state == launcherQuitting {
		a.mu.Unlock()
		if t != nil {
			back(errPlayCancelled)
		}
		return
	}
	login := a.gameLogin
	a.mu.Unlock()
	if a.logins != nil && a.game.loginStatus != nil {
		server := s.Name
		if t != nil {
			server = ThisPCName
		}
		if err := a.game.loginStatus(true, server, login); err != nil {
			back(fmt.Errorf("The game's login screen couldn't be covered: %v", err))
			return
		}
	}
	a.logf("Play's preparation took %s", time.Since(t0).Round(time.Millisecond))
	a.setState(launcherStarting, "Starting the game")
	var prev uintptr
	if a.game.foreground != nil {
		prev = a.game.foreground()
	}
	g, err := a.game.start()
	if err != nil {
		back(fmt.Errorf("The game didn't start: %v", err))
		return
	}
	done := make(chan struct{})
	a.mu.Lock()
	a.g, a.gdone, a.gameTag, a.gameName, a.gameTest = g, done, s.Tag, s.Name, t != nil
	quitting := a.state == launcherQuitting || t != nil && t.stop // a Test stopped just now
	a.closeAsked = t != nil && t.stop
	if !quitting {
		a.state, a.message = launcherInGame, "Playing on "+s.Name
		if a.logins != nil { // the front's report of the passed login says Playing
			a.message = "Logging in to " + s.Name + " as " + login
		}
	}
	a.mu.Unlock()
	a.logf("the game runs (pid %d) for %s", g.ID(), s.Tag)
	a.tip()
	if a.logins == nil { // no login to wait for: the game's own screen decides
		a.hideForGame()
	}
	parkStop := make(chan struct{})
	if t != nil {
		a.testStepTo(t, modedit.StepRunning)
	}
	switch {
	case a.game.park || quitting:
	case t != nil && a.editor(t.editor).running(): // Test was pressed in the editor's window, so that one has the foreground
		go a.editor(t.editor).GameToFront(g.ID(), done)
	case a.game.gameFront != nil:
		go a.game.gameFront(g.ID(), done)
	}
	if a.game.park {
		var ev ParkEvents
		if a.game.parkEvents != nil {
			ev = a.game.parkEvents()
		}
		go g.Park(parkStop, prev, ev)
	}
	var clear func()
	if a.game.presence != nil {
		clear = a.game.presence(g.ID())
	}
	go func() {
		code, _ := g.Wait()
		close(parkStop)
		if clear != nil {
			clear()
		}
		g.Release()
		a.mu.Lock()
		why := gameExitText(code, a.closeAsked)
		if a.exitWhy != "" && !crashCode(code) { // a crash is told as one
			why = a.exitWhy
		}
		quit := a.loggedOutInGame && a.exitWhy == "" // logged out and ended without a login in between: the game's Quit
		tag := a.gameTag
		a.g, a.gdone, a.gameTag, a.gameName = nil, nil, "", ""
		a.exit = why
		var wrong error // what the editor's page says of a Test's end
		if t != nil && !t.stop && (crashCode(code) || a.exitWhy != "") {
			wrong = fmt.Errorf("%s Press Test to try it again.", why)
		}
		back := func() {
			if a.state != launcherQuitting {
				a.state, a.message = launcherMain, ""
			}
		}
		if t == nil {
			back()
		}
		a.mu.Unlock()
		if a.logins != nil && a.game.loginStatus != nil {
			if err := a.game.loginStatus(false, "", ""); err != nil {
				a.logf("the login screen's cover stays on in the copy: %v", err)
			}
		}
		var next *editorTest // Test again: closing, putting back and starting is one run
		if t != nil {        // the editor comes forward at once; the launcher is free when everything is put back
			a.mu.Lock()
			next = t.next
			a.mu.Unlock()
			if next == nil {
				a.afterGame(t)
			}
			a.endTest(t, wrong)
			if next == nil {
				a.mu.Lock()
				back()
				a.mu.Unlock()
			}
		}
		a.mu.Lock()
		quitAfter := a.quitAfter
		a.mu.Unlock()
		close(done)
		if quit {
			a.logf("the game ended after its logout without logging in again: the login on %s stays", tag)
		}
		a.logf("%s: back to the page (exit code %d, 0x%08X)", strings.TrimSuffix(why, "."), int32(code), code)
		a.wakeProbe()
		a.tip()
		open := a.openEditors()
		switch {
		case next != nil:
			a.playNext(next)
		case quitAfter && len(open) > 0:
			a.logf("the window was closed: %s", whenClosed(open))
		case quitAfter:
			a.Quit("the window was closed while the game ran")
		case t == nil:
			a.afterGame(nil)
		}
	}()
	if quitting {
		a.game.closeGame(g, false)
	}
}

// CloseGame closes the running game (POST /api/game/close).
func (a *launcherApp) CloseGame() error {
	a.mu.Lock()
	g := a.g
	if g != nil {
		a.closeAsked = true
	}
	a.mu.Unlock()
	if g == nil {
		return callErr(http.StatusConflict, "No game runs.")
	}
	a.logf("closing the game (pid %d) for the page", g.ID())
	go a.game.closeGame(g, false)
	return nil
}

// gameExitText is the page's line for a game's end. A close the page asked for reads as such whatever the code
// (closeGame kills a game that doesn't end within 4 s of WM_CLOSE: exit code 1). Code 0 is the game's own quit. A
// code in the NTSTATUS error range (0xC0000000 and up, e.g. 0xC0000005 for an access violation) is a crash; -1
// (0xFFFFFFFF) is not, it is what PowerShell's Stop-Process and many tools kill with. Any other code is a process
// ended from outside (Task Manager's End task: 1): it is reported with its code, not as an error. [the game's codes
// for its own quit and for a crash under CrashRpt: assumed]
func gameExitText(code uint32, asked bool) string {
	switch {
	case asked:
		return "The game was closed."
	case code == 0:
		return "The game ended."
	case crashCode(code):
		return fmt.Sprintf("The game crashed (code 0x%08X).", code)
	default:
		return fmt.Sprintf("The game ended (code %d).", int32(code))
	}
}

// crashCode: an exit code in the NTSTATUS error range, but not -1 (gameExitText).
func crashCode(code uint32) bool { return code >= 0xC0000000 && code != 0xFFFFFFFF }

// WindowClosed is the launcher's window closing: the launcher quits, or with a game running or an editor open
// when none is left. With the tray icon it may stay there instead (closedToTray).
func (a *launcherApp) WindowClosed() {
	a.mu.Lock()
	running := a.g != nil || a.state == launcherPreparing || a.state == launcherStarting
	a.mu.Unlock()
	if a.closedToTray(running) {
		return
	}
	a.mu.Lock()
	a.quitAfter = true
	a.mu.Unlock()
	if running {
		a.logf("the window was closed: Start-Client ends when the game does")
		return
	}
	if open := a.openEditors(); len(open) > 0 {
		a.logf("the window was closed: %s", whenClosed(open))
		return
	}
	a.Quit("the window was closed")
}

// Quit ends the launcher: a running game is closed (waited for up to 5 s), then Quitting is closed.
func (a *launcherApp) Quit(reason string) {
	a.mu.Lock()
	if a.state == launcherQuitting {
		a.mu.Unlock()
		return
	}
	a.state, a.message, a.quitReason = launcherQuitting, "", reason
	g, done := a.g, a.gdone
	a.closeAsked = g != nil
	test := a.test
	a.mu.Unlock()
	a.logf("Quit (%s)", reason)
	go func() {
		if g != nil {
			a.logf("closing the game (pid %d)", g.ID())
			a.game.closeGame(g, false)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
			}
		}
		if test != nil { // a Test puts everything back; what it doesn't get to, the next start does
			select {
			case <-test.over:
			case <-time.After(testQuitWait):
			}
		}
		a.quitOnce.Do(func() { close(a.quit) })
	}()
}

// SetMusic turns the login music on or off (the page's speaker button) and keeps the choice.
func (a *launcherApp) SetMusic(on bool) error {
	if a.music == nil {
		return callErr(http.StatusConflict, "This launcher keeps no music setting.")
	}
	if err := a.music.set(on); err != nil && a.game.logf != nil {
		a.game.logf("the music setting isn't kept: %v (it holds until the launcher ends)", err)
	}
	return nil // the state's poll shows it
}

// Focus brings the launcher's window forward (a second Start-Client's start).
func (a *launcherApp) Focus() {
	a.mu.Lock()
	gone := a.quitAfter || a.state == launcherQuitting
	a.mu.Unlock()
	if open := a.openEditors(); gone && len(open) > 0 { // the launcher's window is closed: the editors are what is left of this start
		ed := open[len(open)-1]
		a.logf("a second start: %s's window brought forward", ed.k.name())
		ed.Focus()
		return
	}
	a.logf("a second start: the window brought forward")
	a.showWindow()
}
