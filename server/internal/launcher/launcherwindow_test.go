package launcher

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/tunnel"
)

// The launcher's window, second version: the state's long poll, the one progress bar's values, "Stay logged in" on
// the page, This PC's player name, and the page's markup and script naming the same elements.

// A waiting poll answers when the state changes, not before; without a mark, or with an old one, at once.
func TestLauncherStatePoll(t *testing.T) {
	r := newLauncherRig(t)
	const host, token = "127.0.0.1:17880", "tok"
	page := newLauncherPage(host, token, r.app, nil)
	get := func(after string) (*httptest.ResponseRecorder, time.Duration) {
		path := "/api/state"
		if after != "" {
			path += "?after=" + after
		}
		w := httptest.NewRecorder()
		t0 := time.Now()
		page.ServeHTTP(w, launcherRequest("GET", host, path, token, ""))
		return w, time.Since(t0)
	}
	w, took := get("")
	mark := w.Header().Get(launcherStateHeader)
	if w.Code != 200 || len(mark) != 16 || took > time.Second || !strings.Contains(w.Body.String(), `"state":"main"`) {
		t.Fatalf("the first state: %d %q after %s: %s", w.Code, mark, took, w.Body.String())
	}
	if w2, took := get("0000000000000000"); w2.Header().Get(launcherStateHeader) != mark || took > time.Second {
		t.Errorf("an old mark: %q after %s", w2.Header().Get(launcherStateHeader), took)
	}
	// the same mark waits; a change (another server selected) answers it
	done := make(chan *httptest.ResponseRecorder, 1)
	t0 := time.Now()
	go func() { w, _ := get(mark); done <- w }()
	select {
	case <-done:
		t.Fatal("a poll with the state's own mark answered at once")
	case <-time.After(250 * time.Millisecond):
	}
	if err := r.app.Select("d"); err != nil {
		t.Fatal(err)
	}
	select {
	case w := <-done:
		if took := time.Since(t0); took > 2*time.Second || w.Header().Get(launcherStateHeader) == mark ||
			!strings.Contains(w.Body.String(), `"selected":"d"`) {
			t.Errorf("the change's answer after %s: %q %s", took, w.Header().Get(launcherStateHeader), w.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the poll didn't answer the change")
	}
	// a poll whose page went away ends with its request
	req := launcherRequest("GET", host, "/api/state?after="+page.markNow(), token, "")
	ctx, cancel := contextWithCancel(req)
	gone := make(chan struct{})
	go func() { page.ServeHTTP(httptest.NewRecorder(), ctx); close(gone) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case <-gone:
	case <-time.After(3 * time.Second):
		t.Error("a cancelled poll kept waiting")
	}
}

// The bar's values through Play: the step prepare names, the setup's items as its measure, the downloads with their
// sizes, the check after them, the game's start, the wait for the game's login, nothing once it has passed.
func TestLauncherProgress(t *testing.T) {
	a := &launcherApp{state: launcherMain}
	if p := a.progress(nil); p != nil {
		t.Errorf("main: %+v", p)
	}
	a.state = launcherPreparing
	if p := a.progress(nil); p == nil || p.Text != "Getting the game ready" || p.Pct != -1 {
		t.Errorf("preparing, no step yet: %+v", p)
	}
	sink := lineSink{a}
	playStep(sink, "Setting up the game")
	io.WriteString(sink, "Setting up the game copy for Server a:\n  [ok]       client copy    client\\Dawngate (every file)\n")
	io.WriteString(sink, "  [done]     bot check box  client\\Dawngate\\game\\Data\\zz_MatchOptions.snap: the box\n")
	if p := a.progress(nil); p == nil || p.Text != "Setting up the game" || p.Pct != 2*100/playSetupItems {
		t.Errorf("two of the setup's items: %+v", p)
	}
	for i := 0; i < 3*playSetupItems; i++ {
		io.WriteString(sink, "  [ok]       client texts   x\n")
	}
	if p := a.progress(nil); p.Pct != 99 {
		t.Errorf("more items than expected stay under 100: %+v", p)
	}
	playStep(sink, "Checking Server a's maps and skins") // the next Play: the last setup's count is the measure now
	if a.stepItemsOf != 3*playSetupItems+2 || a.stepItems != 0 {
		t.Errorf("the count kept for the next setup: %d, %d", a.stepItemsOf, a.stepItems)
	}
	pc := &pageContent{Cancel: true, Downloads: []pageDownload{
		{Kind: "map", Title: "Grove", Done: 1 << 20, Size: 4 << 20, State: "downloading"},
		{Kind: "skin", Title: "Ember", Done: 0, Size: 4 << 20, State: "downloading"}}}
	if p := a.progress(pc); p == nil || p.Text != "Downloading Grove" || p.Pct != 12 || p.Detail != "1.0 MB of 8.0 MB · 1 of 2" {
		t.Errorf("two downloads: %+v", p)
	}
	pc.Downloads[0].Done, pc.Downloads[0].State = 4<<20, "done"
	if p := a.progress(pc); p.Text != "Downloading Ember" || p.Pct != 50 || !strings.HasSuffix(p.Detail, "2 of 2") {
		t.Errorf("the second download: %+v", p)
	}
	pc.Downloads[1].Done, pc.Downloads[1].State = 4<<20, "done"
	if p := a.progress(pc); p.Text != "Checking what was downloaded" || p.Pct != -1 {
		t.Errorf("all downloaded: %+v", p)
	}
	a.state = launcherStarting
	if p := a.progress(nil); p == nil || p.Text != "Starting the game" {
		t.Errorf("starting: %+v", p)
	}
	a.state, a.gameLogin, a.gameTag = launcherInGame, "kara", "a"
	if p := a.progress(nil); p != nil {
		t.Errorf("in a game without the launcher's login: %+v", p)
	}
	a.logins = &fakeLogins{}
	if p := a.progress(nil); p == nil || p.Text != "Logging in as kara" || p.Pct != -1 {
		t.Errorf("before the game's login: %+v", p)
	}
	a.game.waiting = func(tag string) (string, int) { return "Setting up the server on this PC", 40 }
	if p := a.progress(nil); p.Text != "Setting up the server on this PC" || p.Pct != 40 {
		t.Errorf("This PC's server still sets up: %+v", p)
	}
	a.loginsPassed = 1
	if p := a.progress(nil); p != nil {
		t.Errorf("logged in: %+v", p)
	}
}

func TestSetupItemAndSizes(t *testing.T) {
	for line, want := range map[string]string{
		"  [ok]       client copy    client\\Dawngate (every file of the build is there)":   "copy",
		"  [done]     bot check box  client\\Dawngate\\game\\Data\\zz_MatchOptions.snap: x": "bot check box",
		"  [ok]       chat rooms     client\\x":                                             "chat rooms",
		"Setting up the game copy for Server a:":                                            "",
		"  maps     b: downloading CM_Grove (4 KB)":                                         "",
		"  [broken": "",
	} {
		if got := setupItem(line); got != want {
			t.Errorf("setupItem(%q) = %q, want %q", line, got, want)
		}
	}
	for n, want := range map[int64]string{0: "0 B", 900: "900 B", 4096: "4 KB", 5 << 20: "5.0 MB", 3 << 29: "1.50 GB"} {
		if got := sizeText(n); got != want {
			t.Errorf("sizeText(%d) = %q, want %q", n, got, want)
		}
	}
	for user, want := range map[string]string{"alex": "alex", "": "Player", "ab": "Player", "Jörg Müller": "JrgMller",
		"a-very-long-windows-user-name": "a-very-long-wind", "x y;z": "xyz"} {
		if got := localDefaultName(user); got != want {
			t.Errorf("localDefaultName(%q) = %q, want %q", user, got, want)
		}
	}
}

// fakeKept is fakeLogins with "Stay logged in" (launcherKeptLogins).
type fakeKept struct {
	*fakeLogins
	kmu     sync.Mutex
	kept    map[string]string // tag → the login name kept
	check   LoginCheck        // launcherCheckKept's answer
	used    []string
	ended   []string
	stayPws []string
}

func (f *fakeKept) launcherKept(tag string) (string, bool) {
	f.kmu.Lock()
	defer f.kmu.Unlock()
	n, ok := f.kept[tag]
	return n, ok
}

func (f *fakeKept) launcherCheckStay(tag, name, password string) LoginCheck {
	c := f.fakeLogins.launcherCheckLogin(tag, name, password)
	f.kmu.Lock()
	defer f.kmu.Unlock()
	f.stayPws = append(f.stayPws, password)
	if c.OK {
		f.kept[tag] = name
		c.Kept, c.Days = true, 7
	}
	return c
}

func (f *fakeKept) launcherCheckKept(tag string) LoginCheck {
	f.kmu.Lock()
	defer f.kmu.Unlock()
	return f.check
}

func (f *fakeKept) launcherUseKept(tag string) bool {
	f.kmu.Lock()
	defer f.kmu.Unlock()
	_, ok := f.kept[tag]
	if ok {
		f.used = append(f.used, tag)
	}
	return ok
}

func (f *fakeKept) launcherLogOutKept(tag string) {
	f.kmu.Lock()
	delete(f.kept, tag)
	f.ended = append(f.ended, tag)
	f.kmu.Unlock()
}

// "Stay logged in": a login with it is kept; the next start shows the account without a password; Play checks the
// kept login with the server first and hands the game its token, never a password; a kept login the server has ended
// goes back to the form with the reason and starts no game; Log out ends it on the server too.
func TestLauncherStayLoggedIn(t *testing.T) {
	const pw = "made-up-pw-stay"
	newRig := func(kept map[string]string) (*loginRig, *fakeKept) {
		r := newLoginRig(t)
		fk := &fakeKept{fakeLogins: r.logins, kept: kept, check: LoginCheck{OK: true, Persona: "Kara", Kept: true}}
		r.app.logins = fk
		return r, fk
	}
	r, fk := newRig(map[string]string{})
	if st := r.app.State(); st.Account != nil {
		t.Fatalf("nothing kept: %+v", st.Account)
	}
	if err := r.app.Login("a", "kara", pw, true); err != nil {
		t.Fatal(err)
	}
	if st := r.app.State(); st.Account == nil || !st.Account.Kept || st.Account.Name != "kara" || st.Account.Persona != "Kara" {
		t.Fatalf("the kept account: %+v", st.Account)
	}
	if len(fk.stayPws) != 1 || fk.kept["a"] != "kara" {
		t.Fatalf("the check with stay: %v %v", fk.stayPws, fk.kept)
	}
	// a login without the box keeps nothing
	r2, fk2 := newRig(map[string]string{})
	if err := r2.app.Login("a", "kara", pw, false); err != nil || len(fk2.stayPws) != 0 || r2.app.State().Account.Kept {
		t.Fatalf("a login without stay: %v %v %+v", err, fk2.stayPws, r2.app.State().Account)
	}

	// the next start: the kept login is the account; Play uses its token
	r3, fk3 := newRig(map[string]string{"a": "kara"})
	if st := r3.app.State(); st.Account == nil || !st.Account.Kept || st.Account.Name != "kara" {
		t.Fatalf("the kept login at a start: %+v", st.Account)
	}
	if err := r3.app.Play(); err != nil {
		t.Fatal(err)
	}
	st := r3.waitState(launcherInGame)
	if len(fk3.used) != 1 || fk3.used[0] != "a" || len(r3.logins.set) != 0 {
		t.Errorf("the game's login: kept %v, passwords set %v", fk3.used, r3.logins.set)
	}
	if st.Game == nil || st.Game.Login != "kara" || st.Game.LoggedIn || st.Progress == nil || st.Progress.Text != "Logging in as kara" {
		t.Errorf("the game before its login: %+v %+v", st.Game, st.Progress)
	}
	if st.Account == nil || st.Account.Persona != "Kara" {
		t.Errorf("the persona from the check: %+v", st.Account)
	}
	r3.app.loginEvent(LauncherEvent{Kind: LauncherLoggedIn})
	if st := r3.app.State(); st.Game == nil || !st.Game.LoggedIn || st.Progress != nil {
		t.Errorf("after the game's login: %+v %+v", st.Game, st.Progress)
	}
	r3.game(0).end(0)
	r3.waitState(launcherMain)
	// Log out ends the kept login on the server and shows the form; the file isn't taken up again in this run
	if err := r3.app.Logout("a"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		fk3.kmu.Lock()
		n := len(fk3.ended)
		fk3.kmu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Log out didn't end the kept login")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st := r3.app.State(); st.Account != nil {
		t.Errorf("after Log out: %+v", st.Account)
	}

	// a kept login the server has ended: no game, the form, the reason
	r4, fk4 := newRig(map[string]string{"a": "kara"})
	fk4.check = LoginCheck{Code: 0x000C} // refused, not kept any more
	if err := r4.app.Play(); err != nil {
		t.Fatal(err)
	}
	st = r4.waitError()
	if !strings.Contains(st.Error, "log in again") || st.Account != nil || len(r4.games) != 0 || len(fk4.used) != 0 {
		t.Errorf("an ended kept login: %q, account %+v, %d game(s)", st.Error, st.Account, len(r4.games))
	}
	// the server doesn't answer: the kept login stays, Play says why
	r5, fk5 := newRig(map[string]string{"a": "kara"})
	fk5.check = LoginCheck{Code: FrontErrUnreachable, Kept: true}
	if err := r5.app.Play(); err != nil {
		t.Fatal(err)
	}
	st = r5.waitError()
	if !strings.Contains(st.Error, "doesn't answer") || st.Account == nil || !st.Account.Kept {
		t.Errorf("an unreachable server: %q, account %+v", st.Error, st.Account)
	}
}

// This PC without passwords: the player has a name from the start (the one kept, else the default), Play needs no
// login, the page's login changes and keeps the name; the server is warmed at the login and at Play.
func TestLauncherLocalName(t *testing.T) {
	r := newLoginRig(t)
	var mu sync.Mutex
	kept, warmed := "", []string{}
	r.app.game.localName = func() string {
		mu.Lock()
		defer mu.Unlock()
		if kept != "" {
			return kept
		}
		return "alex"
	}
	r.app.game.setLocalName = func(n string) { mu.Lock(); kept = n; mu.Unlock() }
	r.app.game.warm = func(tag string) { mu.Lock(); warmed = append(warmed, tag); mu.Unlock() }
	if err := r.app.Select(ThisPCTag); err != nil {
		t.Fatal(err)
	}
	st := r.app.State()
	if st.Account == nil || st.Account.Name != "alex" || !st.Account.Local || st.Account.Kept {
		t.Fatalf("This PC's account at the start: %+v", st.Account)
	}
	r.logins.mu.Lock()
	r.logins.answer = LoginCheck{OK: true, Skipped: SkippedLocal} // the front's answer for This PC without passwords
	r.logins.mu.Unlock()
	if err := r.app.Login(ThisPCTag, "Kara", "", false); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if kept != "Kara" || len(warmed) != 1 || warmed[0] != ThisPCTag {
		t.Errorf("the name kept %q, warmed %v", kept, warmed)
	}
	mu.Unlock()
	if st := r.app.State(); st.Account == nil || st.Account.Name != "Kara" {
		t.Errorf("the changed name: %+v", st.Account)
	}
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	mu.Lock()
	if len(warmed) != 2 {
		t.Errorf("Play warms the server: %v", warmed)
	}
	mu.Unlock()
	if len(r.logins.set) != 1 || r.logins.set[0] != "Kara " {
		t.Errorf("the game's login: %v", r.logins.set)
	}
}

// A started game is handed the foreground (the launcher's window has it, and another process starts the game); a
// parked game, which a test keeps off the desktop, is not.
func TestLauncherGameFront(t *testing.T) {
	for _, park := range []bool{false, true} {
		r := newLauncherRig(t)
		r.app.game.park = park
		var mu sync.Mutex
		var pids []int
		var dones []<-chan struct{}
		r.app.game.gameFront = func(pid int, done <-chan struct{}) {
			mu.Lock()
			pids, dones = append(pids, pid), append(dones, done)
			mu.Unlock()
		}
		if err := r.app.Play(); err != nil {
			t.Fatal(err)
		}
		st := r.waitState(launcherInGame)
		deadline := time.Now().Add(2 * time.Second)
		for !park && time.Now().Before(deadline) {
			mu.Lock()
			n := len(pids)
			mu.Unlock()
			if n > 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		mu.Lock()
		got := append([]int(nil), pids...)
		mu.Unlock()
		if park {
			if len(got) != 0 {
				t.Errorf("a parked game was given the foreground: %v", got)
			}
			r.game(0).end(0)
			r.waitState(launcherMain)
			continue
		}
		if len(got) != 1 || st.Game == nil || got[0] != st.Game.Pid {
			t.Fatalf("the game's hand-over: %v (game %+v)", got, st.Game)
		}
		select {
		case <-dones[0]:
			t.Error("the hand-over's wait ended before the game")
		default:
		}
		r.game(0).end(0)
		r.waitState(launcherMain)
		select {
		case <-dones[0]:
		case <-time.After(2 * time.Second):
			t.Error("the game's exit didn't end the hand-over's wait")
		}
	}
}

// The page's script and markup name the same elements, the page has no browser dialog, and nothing in it selects or
// scrolls like a document.
func TestLauncherPageElements(t *testing.T) {
	html, _ := launcherWeb.ReadFile("launcherweb/index.html")
	js, _ := launcherWeb.ReadFile("launcherweb/launcher.js")
	css, _ := launcherWeb.ReadFile("launcherweb/launcher.css")
	ids := map[string]bool{}
	for _, m := range regexp.MustCompile(`\sid="([^"]+)"`).FindAllSubmatch(html, -1) {
		if ids[string(m[1])] {
			t.Errorf("index.html has the id %q twice", m[1])
		}
		ids[string(m[1])] = true
	}
	for _, m := range regexp.MustCompile(`\$\("([^"]+)"\)`).FindAllSubmatch(js, -1) {
		if !ids[string(m[1])] {
			t.Errorf("launcher.js uses the element %q, which index.html doesn't have", m[1])
		}
	}
	for _, bad := range []string{"window.confirm", "window.alert", "window.prompt", "alert(", "confirm("} {
		if strings.Contains(string(js), bad) {
			t.Errorf("launcher.js opens a browser dialog (%s)", bad)
		}
	}
	for _, want := range []string{"user-select: none", "overflow: hidden", "1280px", "720px"} {
		if !strings.Contains(string(css), want) {
			t.Errorf("launcher.css: %q missing", want)
		}
	}
	if !strings.Contains(string(js), "?after=") || !strings.Contains(string(js), launcherStateHeader) {
		t.Error("launcher.js doesn't use the state's long poll")
	}
	if strings.Contains(string(html), "<a ") {
		t.Error("index.html has a link: every action is a button")
	}
}

// waitError waits for the page's error line after a Play that went back to main.
func (r *launcherRig) waitError() pageState {
	r.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		st := r.app.State()
		if (st.State == launcherMain && st.Error != "") || time.Now().After(deadline) {
			return st
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// markNow is the mark of the page's state now (the tests' way to a poll that waits).
func (p *launcherPage) markNow() string {
	w := httptest.NewRecorder()
	p.ServeHTTP(w, launcherRequest("GET", p.host, "/api/state", p.token, ""))
	return w.Header().Get(launcherStateHeader)
}

func contextWithCancel(r *http.Request) (*http.Request, func()) {
	ctx, cancel := context.WithCancel(r.Context())
	return r.WithContext(ctx), cancel
}

// The match host servers on the page: a server's regions from its probe reach the page's state with their numbers,
// the names cleaned and capped like a server's other words; This PC and a server that names none have none.
func TestLauncherHostRegions(t *testing.T) {
	r := newLauncherRig(t)
	for i := range r.servers.sts {
		switch r.servers.sts[i].Tag {
		case "a":
			r.servers.sts[i].Hosts = []tunnel.HostRegion{{Alias: "eu", Name: "Europe", Machines: 1},
				{Alias: "na", Name: "NA East\x1b[31m (Virginia)", Machines: 2}, {Alias: "naw", Name: strings.Repeat("W", 80), Machines: 0}}
		case ThisPCTag:
			r.servers.sts[i].Hosts = []tunnel.HostRegion{{Alias: "local", Name: "Local", Machines: 1}}
		}
	}
	r.app.Probe()
	for _, s := range r.app.State().Servers {
		switch s.Tag {
		case "a":
			if len(s.Hosts) != 3 || s.Hosts[0] != (tunnel.HostRegion{Alias: "eu", Name: "Europe", Machines: 1}) || s.Hosts[1].Machines != 2 ||
				strings.ContainsAny(s.Hosts[1].Name, "\x1b\x07") || !strings.Contains(s.Hosts[1].Name, "Virginia") ||
				len([]rune(s.Hosts[2].Name)) > 40 || s.Hosts[2].Machines != 0 {
				t.Errorf("server a's regions on the page: %+v", s.Hosts)
			}
		default:
			if s.Hosts != nil {
				t.Errorf("%s has regions on the page: %+v", s.Tag, s.Hosts)
			}
		}
	}
	b, _ := json.Marshal(r.app.State())
	if n := strings.Count(string(b), `"hosts"`); n != 1 {
		t.Errorf("the state names hosts %d times, want once (omitted where there are none): %s", n, b)
	}
	// the probe's facts become the status's regions
	facts := tunnel.HostFacts([]tunnel.HostRegion{{Alias: "eu", Name: "Europe", Machines: 1}})
	facts[tunnel.FactSignup] = signupOpen
	if got := tunnel.FactHostRegions(facts); len(got) != 1 || got[0].Name != "Europe" || signupFact(facts) != signupOpen {
		t.Errorf("a probe's facts: %v", got)
	}
}
