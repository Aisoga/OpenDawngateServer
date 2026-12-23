package launcher

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/web"
)

// strikeFront is a real server with accounts on disk and rules, and a front that trusts it.
type strikeFront struct {
	t      *testing.T
	f      *Front
	b      Bookmark
	data   string
	path   string // the kept login's file
	rules  string // the server's rules.txt
	logS   string
	logF   string
	events *eventLog
}

func newStrikeFront(t *testing.T) *strikeFront {
	t.Helper()
	if testing.Short() {
		t.Skip("binds 127.0.9.148-149's ports")
	}
	if runtime.GOOS != "windows" {
		t.Skip("DPAPI is Windows' only")
	}
	sf := &strikeFront{t: t, data: t.TempDir(), rules: filepath.Join(t.TempDir(), RulesFileName), events: &eventLog{}}
	port, logS := serveTunnelLogged(t, keptServer, "--signup", "open", "--data", sf.data, "--rules-file="+sf.rules)
	l := setup.Layout{Root: t.TempDir()}
	bm, err := LoadBookmarks(BookmarksPath(l))
	if err != nil {
		t.Fatal(err)
	}
	if sf.b, err = bm.Add(Bookmark{Name: "Kara's Server", Address: keptServer, GatewayPort: port}); err != nil {
		t.Fatal(err)
	}
	_, tlsCfg, err := tunnelCertSet(l, keptLocal, false)
	if err != nil {
		t.Fatal(err)
	}
	sf.logS, sf.logF = logS, t.TempDir()
	lf, err := os.Create(filepath.Join(sf.logF, "front.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lf.Close() })
	sf.f = &Front{Log: logging.New(lf), Layout: l, Bookmarks: bm, TunnelIP: net.ParseIP(keptLocal), RedirectorTLS: tlsCfg,
		ConnectTimeout: 3 * time.Second, Default: sf.b.Tag, Launcher: &LauncherLogin{Report: sf.events.add}}
	if err := sf.f.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sf.f.Close() })
	pin, err := tunnel.ProbePin(sf.b.Gateway(), 3*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(TrustedGateway(l, keptServer)), 0o755)
	os.WriteFile(TrustedGateway(l, keptServer), []byte(pin.String()+"\n"), 0o644)
	sf.path = KeptLoginPath(l, keptServer)
	return sf
}

func (sf *strikeFront) fileStays() bool { _, err := os.Stat(sf.path); return err == nil }

// strike gives launchName's account a strike in the server's database.
func (sf *strikeFront) strike(points int, reason string) {
	sf.t.Helper()
	st, err := store.Open(filepath.Join(sf.data, store.FileName))
	if err != nil {
		sf.t.Fatal(err)
	}
	defer st.Close()
	c, ok, err := st.Credentials(launchName)
	if err != nil || !ok {
		sf.t.Fatalf("the account: %v %v", ok, err)
	}
	if _, _, _, err := st.GiveStrike(store.Strike{UserID: c.UserID, Points: points, Reason: reason}, time.Now(), nil); err != nil {
		sf.t.Fatal(err)
	}
}

// endBan moves the ban's end into the past.
func (sf *strikeFront) endBan() {
	sf.t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(sf.data, store.FileName))
	if err != nil {
		sf.t.Fatal(err)
	}
	defer db.Close()
	r, err := db.Exec(`UPDATE accounts SET ban_until = ? WHERE ban_until <> ''`, time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05Z"))
	if err != nil {
		sf.t.Fatal(err)
	}
	if n, _ := r.RowsAffected(); n != 1 {
		sf.t.Fatalf("%d bans ended", n)
	}
}

// A 3-day ban and the saved login, against a real server: the check keeps the file and says until when and why; so does
// the game's own login, which knows only the code; after the ban's end the same saved login passes. A permanent ban
// deletes it at the check. A password login gets the same ban.
func TestKeptLoginBan(t *testing.T) {
	sf := newStrikeFront(t)
	f, b := sf.f, sf.b
	if c := f.CheckLoginStay(b, launchName, launchPass, "Desk PC"); !c.OK || !c.Kept || c.Ban != nil || c.Warning != nil {
		t.Fatalf("stay: %+v", c)
	}
	sf.strike(2, "Left the lane again and again")
	banned := func(what string, c LoginCheck, kept bool) {
		t.Helper()
		if c.OK || c.Code != 0x002B || c.Kept != kept || c.Ban == nil || c.Ban.Reason != "Left the lane again and again" || c.Ban.Strikes != 2 ||
			time.Until(c.Ban.Until) < 71*time.Hour || time.Until(c.Ban.Until) > 73*time.Hour {
			t.Fatalf("%s: %+v %+v\n%s", what, c, c.Ban, readLogs(t, sf.logF))
		}
		if !sf.fileStays() {
			t.Fatalf("%s: the saved login is gone", what)
		}
	}
	banned("the check of the saved login", f.CheckKeptLogin(b), true)
	banned("the login by password", f.CheckLogin(b, launchName, launchPass), false)

	// the game's own login by the saved login: refused with the bare code, the file stays, the next check decides
	if !f.UseKeptLogin(b) {
		t.Fatal("UseKeptLogin")
	}
	g := fakeGame{t: t, ip: keptLocal}
	empty := tdf.NewWriter().String("MAIL", "").String("PASS", "").String("TOKN", "").Int("TYPE", 0).Bytes()
	gameLogin := func() fire.Frame {
		c := g.dial(DefaultFrontPorts.Blaze)
		defer c.Close()
		g.start(c)
		return g.call(c, 1, 0x28, 2, empty)
	}
	if rep := gameLogin(); rep.Type != fire.ErrorReply || rep.Error != 0x002B {
		t.Fatalf("the game's login while banned: %v %#x", rep.Type, rep.Error)
	}
	if evs := sf.events.wait(t, 1); evs[0] != (LauncherEvent{Kind: LauncherRefused, Code: 0x002B, Server: b.Tag, Kept: true}) {
		t.Fatalf("events %+v", evs)
	}
	banned("the check after the game's refusal", f.CheckKeptLogin(b), true)

	// the end has come: the same saved login passes, at the check and in the game
	sf.endBan()
	if c := f.CheckKeptLogin(b); !c.OK || !c.Kept || c.Persona != launchName || c.Ban != nil {
		t.Fatalf("after the ban's end: %+v\n%s", c, readLogs(t, sf.logF))
	}
	if !f.UseKeptLogin(b) {
		t.Fatal("UseKeptLogin after the ban")
	}
	if rep := gameLogin(); rep.Type != fire.Reply {
		t.Fatalf("the game's login after the ban: %v %#x", rep.Type, rep.Error)
	}

	// a permanent ban: the game's refusal still leaves the file, the check deletes it
	sf.strike(1, "Threats")
	sf.f.UseKeptLogin(b)
	if rep := gameLogin(); rep.Type != fire.ErrorReply || rep.Error != 0x002B || !sf.fileStays() {
		t.Fatalf("the game's login, banned for good: %v %#x, the file stays: %v", rep.Type, rep.Error, sf.fileStays())
	}
	c := f.CheckKeptLogin(b)
	if c.OK || c.Kept || c.Code != 0x002B || c.Ban == nil || !c.Ban.Until.IsZero() || c.Ban.Strikes != 3 || c.Ban.Reason != "Threats" {
		t.Fatalf("banned for good: %+v %+v", c, c.Ban)
	}
	if sf.fileStays() {
		t.Error("a permanent ban left the saved login")
	}
}

// A warning against a real server: in every answer that passes until it was confirmed, by the saved login and by the
// password; then not again.
func TestWarningUntilSeen(t *testing.T) {
	sf := newStrikeFront(t)
	f, b := sf.f, sf.b
	if c := f.CheckLoginStay(b, launchName, launchPass, "Desk PC"); !c.OK || !c.Kept {
		t.Fatalf("stay: %+v", c)
	}
	sf.strike(1, "Insults in the match chat")
	var id int64
	for i, c := range []LoginCheck{f.CheckKeptLogin(b), f.CheckLogin(b, launchName, launchPass), f.CheckKeptLogin(b)} {
		if !c.OK || c.Warning == nil || c.Warning.Reason != "Insults in the match chat" || c.Warning.Strikes != 1 || c.Warning.ID == 0 {
			t.Fatalf("answer %d: %+v %+v", i, c, c.Warning)
		}
		id = c.Warning.ID
	}
	if c := f.launcherSeenWarning(b.Tag, launchName, "", true, id); !c.OK || c.Warning != nil || !c.Kept {
		t.Fatalf("the warning confirmed by the saved login: %+v", c)
	}
	if c := f.CheckKeptLogin(b); !c.OK || c.Warning != nil {
		t.Errorf("after the OK: %+v", c)
	}
}

// The rules against a real server: none without a file, a file made and changed while it runs, none again when broken.
func TestFrontRules(t *testing.T) {
	sf := newStrikeFront(t)
	step := func(what, content, want string) {
		t.Helper()
		if content != "" {
			os.WriteFile(sf.rules, []byte(content), 0o644)
		}
		if got, ok := sf.f.launcherRules(sf.b.Tag); !ok || got != want {
			t.Errorf("%s: %q %v, want %q\n%s", what, got, ok, want, readLogs(t, sf.logF))
		}
	}
	step("no file (404)", "", "")
	hostile := "# Fair <b>play</b>\n\n<script>alert(1)</script> & <a href=\"x\">y</a>\n"
	step("a file", hostile, hostile)
	step("changed", "Be **decent**.", "Be **decent**.")
	full := strings.Repeat("<", web.MaxLauncherRules)
	step("16 KB of what JSON writes longest", full, full)
	step("over 16 KB", full+"<", "")
	step("not UTF-8", "f\xFCr", "")
	if log := readLogs(t, sf.logS); !strings.Contains(log, "WARNING: rules: ") || !strings.Contains(log, "it isn't UTF-8 text") {
		t.Errorf("the server's log doesn't say why:\n%s", log)
	}
}

// noticeRig is loginRig with a saved login for the servers a and e, rules, and every ask counted.
type noticeRig struct {
	*loginRig
	k     *noticeKept
	clock time.Time
	cmu   sync.Mutex
}

// noticeKept is fakeKept that answers per server, counts its checks, and knows rules and warnings.
type noticeKept struct {
	*fakeKept
	nmu    sync.Mutex
	answer map[string]LoginCheck
	kChecks,
	rulesAsked map[string]int
	rules map[string]string
	seen  []string
	hold  chan struct{} // checks wait for it (nil: not)
}

func (k *noticeKept) launcherCheckKept(tag string) LoginCheck {
	k.nmu.Lock()
	k.kChecks[tag]++
	c, hold := k.answer[tag], k.hold
	k.nmu.Unlock()
	if hold != nil {
		<-hold
	}
	return c
}

func (k *noticeKept) launcherSeenWarning(tag, name, password string, kept bool, id int64) LoginCheck {
	k.nmu.Lock()
	defer k.nmu.Unlock()
	k.seen = append(k.seen, fmt.Sprintf("%s %s %q %v %d", tag, name, password, kept, id))
	c := k.answer[tag]
	c.Warning = nil
	return c
}

func (k *noticeKept) launcherRules(tag string) (string, bool) {
	k.nmu.Lock()
	defer k.nmu.Unlock()
	k.rulesAsked[tag]++
	text, ok := k.rules[tag]
	return text, ok
}

func (k *noticeKept) set(tag string, c LoginCheck) {
	k.nmu.Lock()
	k.answer[tag] = c
	k.nmu.Unlock()
}

func (k *noticeKept) checks(tag string) int {
	k.nmu.Lock()
	defer k.nmu.Unlock()
	return k.kChecks[tag]
}

func newNoticeRig(t *testing.T, answer LoginCheck) *noticeRig {
	r := &noticeRig{loginRig: newLoginRig(t), clock: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)}
	e := r.servers.sts[1]
	e.Tag, e.Name = "e", "Server e"
	r.servers.sts = append(r.servers.sts, e)
	r.k = &noticeKept{fakeKept: &fakeKept{fakeLogins: r.logins, kept: map[string]string{"a": "kara", "e": "kara"}},
		answer: map[string]LoginCheck{"a": answer, "e": {OK: true, Persona: "Kara", Kept: true}}, kChecks: map[string]int{},
		rulesAsked: map[string]int{}, rules: map[string]string{"a": "# Fair", "e": ""}}
	r.app.mu.Lock()
	r.app.logins, r.app.servers = r.k, r.k
	r.app.list = r.app.pageList(r.servers.sts)
	r.app.clock = func() time.Time { r.cmu.Lock(); defer r.cmu.Unlock(); return r.clock }
	r.app.mu.Unlock()
	return r
}

func (r *noticeRig) at(t time.Time) { r.cmu.Lock(); r.clock = t; r.cmu.Unlock() }

// until waits for a state that ok accepts.
func (r *noticeRig) until(what string, ok func(st pageState) bool) pageState {
	r.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		st := r.app.State()
		if ok(st) {
			return st
		}
		if time.Now().After(deadline) {
			b, _ := json.Marshal(st)
			r.t.Fatalf("%s: never came: %s", what, b)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (r *noticeRig) selectServer(tag string) {
	r.t.Helper()
	if err := r.app.Select(tag); err != nil {
		r.t.Fatal(err)
	}
}

// The background check of a saved login: once a start for the server that is selected, however often servers are
// selected back and forth and the list is probed; never for a server that isn't selected; once more when a ban's end has
// come, and not again after it.
func TestSavedLoginCheckCount(t *testing.T) {
	until := time.Date(2026, 12, 25, 19, 40, 0, 0, time.UTC)
	ban := LoginCheck{Code: 0x002B, Kept: true, Ban: &LoginBan{Until: until, Reason: "Again", Strikes: 2}}
	r := newNoticeRig(t, ban)
	settle := func() { time.Sleep(30 * time.Millisecond) }
	r.app.Probe()
	r.until("the ban", func(st pageState) bool { return st.Ban != nil && st.Ban.Blocks })
	if n := r.k.checks("e"); n != 0 {
		t.Errorf("a server that isn't selected was checked %d times", n)
	}
	for i := 0; i < 10; i++ {
		for _, tag := range []string{"e", "b", ThisPCTag, "d", "a"} {
			r.selectServer(tag)
			r.app.Probe()
		}
	}
	settle()
	if a, e := r.k.checks("a"), r.k.checks("e"); a != 1 || e != 1 {
		t.Fatalf("checks after selecting back and forth: a %d, e %d, want 1 and 1", a, e)
	}
	for _, tag := range []string{"b", "d", ThisPCTag} {
		if n := r.k.checks(tag); n != 0 {
			t.Errorf("%s was checked %d times", tag, n)
		}
	}
	r.at(until.Add(-time.Second))
	r.app.Probe()
	settle()
	if n := r.k.checks("a"); n != 1 {
		t.Errorf("checked %d times before the ban's end", n)
	}
	// the end has come, the server (its clock behind) still says banned: one check, no loop
	r.at(until.Add(time.Second))
	for i := 0; i < 5; i++ {
		r.app.Probe()
		settle()
	}
	if n := r.k.checks("a"); n != 2 {
		t.Errorf("checked %d times after the ban's end, want 2", n)
	}
	// the rules: asked once for each selected server
	r.k.nmu.Lock()
	defer r.k.nmu.Unlock()
	if r.k.rulesAsked["a"] != 1 || r.k.rulesAsked["e"] != 1 || len(r.k.rulesAsked) != 2 {
		t.Errorf("the rules asked: %v", r.k.rulesAsked)
	}
}

// While a ban with an end runs: the page has the ban with its end in this PC's time, Play is refused, the account and
// its saved login stay; when the end has come the login is back by itself.
func TestLauncherBanWithEnd(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("test", 3600)
	t.Cleanup(func() { time.Local = old })
	until := time.Date(2026, 12, 25, 18, 40, 0, 0, time.UTC)
	r := newNoticeRig(t, LoginCheck{Code: 0x002B, Kept: true, Ban: &LoginBan{Until: until, Reason: "Again <b>", Strikes: 2}})
	r.app.Probe()
	st := r.until("the ban", func(st pageState) bool { return st.Ban != nil })
	want := pageBan{N: 1, Name: "kara", Server: "Server a", Until: "25 December 2026, 19:40", Reason: "Again <b>", Strikes: 2,
		Text: "kara can't play on Server a until 25 December 2026, 19:40.", Blocks: true}
	if *st.Ban != want || st.Account == nil || !st.Account.Kept || st.Error != "" {
		t.Fatalf("banned: %+v, account %+v, error %q", *st.Ban, st.Account, st.Error)
	}
	if err := r.app.Play(); err == nil || err.Error() != want.Text || asBan(err) == nil || r.app.State().State != launcherMain {
		t.Errorf("Play while banned: %v", err)
	}
	r.k.set("a", LoginCheck{OK: true, Persona: "Kara", Kept: true})
	r.at(until)
	r.app.Probe()
	r.until("the login after the ban", func(st pageState) bool {
		return st.Ban == nil && st.Error == "" && st.Account != nil && st.Account.Persona == "Kara"
	})
	if err := r.app.Play(); err != nil {
		t.Fatalf("Play after the ban: %v", err)
	}
	r.waitState(launcherInGame)
}

// Refresh asks again about a saved login under a ban: a ban that still runs shows again, one the server's admin has
// lifted before its end is gone and Play works. Without a ban Refresh checks no login.
func TestRefreshAsksAboutBan(t *testing.T) {
	until := time.Date(2026, 12, 25, 18, 40, 0, 0, time.UTC)
	r := newNoticeRig(t, LoginCheck{Code: 0x002B, Kept: true, Ban: &LoginBan{Until: until, Reason: "Again", Strikes: 2}})
	refresh := func(tag string) { // the page's Refresh, with a server's list already on its way
		content := &contentEngine{servers: map[string]*serverContent{tag: {fetching: true}}}
		set := func(e *contentEngine) { r.app.mu.Lock(); r.app.game.content = e; r.app.mu.Unlock() }
		set(content)
		defer set(nil)
		if err := r.app.ContentRefresh(tag); err != nil {
			t.Fatal(err)
		}
	}
	r.app.Probe()
	r.until("the ban", func(st pageState) bool { return st.Ban != nil && st.Ban.Blocks && st.Ban.Name == "kara" })
	r.k.set("a", LoginCheck{Code: 0x002B, Persona: "Kara", Kept: true, Ban: &LoginBan{Until: until, Reason: "Again", Strikes: 2}})
	refresh("a")
	r.until("the ban again, with the name the server says", func(st pageState) bool {
		return st.Ban != nil && st.Ban.Blocks && st.Ban.N == 2 && st.Ban.Name == "Kara" && st.Account.Persona == "Kara"
	})
	if n := r.k.checks("a"); n != 2 {
		t.Errorf("checked %d times after one Refresh, want 2", n)
	}
	r.k.set("a", LoginCheck{OK: true, Persona: "Kara", Kept: true})
	refresh("a")
	r.until("the login after the lifted ban", func(st pageState) bool {
		return st.Ban == nil && st.Error == "" && st.Account != nil && st.Account.Persona == "Kara"
	})
	refresh("a")
	time.Sleep(30 * time.Millisecond)
	if n := r.k.checks("a"); n != 3 {
		t.Errorf("checked %d times, want 3: Refresh without a ban asks nothing", n)
	}
	if err := r.app.Play(); err != nil {
		t.Fatalf("Play after the lifted ban: %v", err)
	}
	r.waitState(launcherInGame)
}

// A permanent ban at the check of the saved login: the ban on the page, the account gone (the Log in form); a ban at
// Play's check, before any game; a ban by hand without a reason; a login by password; the bare code of an older server
// keeps today's texts.
func TestLauncherBanTexts(t *testing.T) {
	forGood := LoginCheck{Code: 0x002B, Ban: &LoginBan{Reason: "Threats", Strikes: 3}}
	r := newNoticeRig(t, forGood)
	r.app.Probe()
	st := r.until("the ban", func(st pageState) bool { return st.Ban != nil })
	if st.Ban.Text != "kara is permanently banned from Server a." || st.Ban.Until != "" || st.Ban.Blocks || st.Account != nil || st.Error != "" {
		t.Errorf("banned for good: %+v, account %+v, error %q", *st.Ban, st.Account, st.Error)
	}
	// Play's own check: no game, the ban in the state, no line that would outlive it
	r = newNoticeRig(t, LoginCheck{Code: 0x002B, Kept: true, Ban: &LoginBan{Until: r.clock.Add(time.Hour)}})
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	st = r.until("the ban at Play", func(st pageState) bool { return st.State == launcherMain && st.Ban != nil })
	if !st.Ban.Blocks || st.Ban.Reason != "" || st.Ban.Strikes != 0 || st.Error != "" || st.Account == nil || r.k.checks("a") != 1 {
		t.Errorf("the ban at Play: %+v, error %q, account %+v, %d checks", *st.Ban, st.Error, st.Account, r.k.checks("a"))
	}
	if n := len(r.games); n != 0 {
		t.Errorf("%d games started", n)
	}
	// an older server: the code alone
	r = newNoticeRig(t, LoginCheck{Code: 0x002B})
	r.app.Probe()
	st = r.until("the end of the saved login", func(st pageState) bool { return st.Error != "" })
	if st.Error != "This account has been banned." || st.Ban != nil || st.Account != nil {
		t.Errorf("an older server's ban: %+v %q", st.Ban, st.Error)
	}
	// the login by password: with the ban its dialog and no line; without it today's line
	r.logins.answer = LoginCheck{Code: 0x002B}
	if err := r.app.Login("a", "kara", "made-up-1", false); err == nil || err.Error() != "This account has been banned." || asBan(err) != nil ||
		r.app.State().Error != "This account has been banned." {
		t.Errorf("an older server's refusal: %v", err)
	}
	r.logins.answer = forGood
	if err := r.app.Login("a", "kara", "made-up-1", false); asBan(err) == nil || asBan(err).Text != "kara is permanently banned from Server a." ||
		r.app.State().Error != "" || r.app.State().Account != nil {
		t.Errorf("a banned login: %v, error %q", err, r.app.State().Error)
	}
	// a server that says who it is: the player's name, not the login name
	named := forGood
	named.Persona = "Kara of the Vale"
	r.logins.answer = named
	if err := r.app.Login("a", "kara@x.io", "made-up-1", false); asBan(err) == nil || asBan(err).Text != "Kara of the Vale is permanently banned from Server a." ||
		asBan(err).Name != "Kara of the Vale" {
		t.Errorf("a banned login with the player's name: %v", err)
	}
	r.logins.answer = forGood
	// the page's call gets the ban's parts for its dialog
	rec := httptest.NewRecorder()
	token := strings.Repeat("0", 64)
	newLauncherPage("127.0.0.1:1", token, r.app, nil).ServeHTTP(rec, launcherRequest("POST", "127.0.0.1:1", "/api/login", token,
		`{"tag":"a","name":"kara","password":"made-up-1"}`))
	if rec.Code != 403 || !strings.Contains(rec.Body.String(), `"ban":{"n":0,"name":"kara","server":"Server a","until":"","reason":"Threats","strikes":3,`) {
		t.Errorf("the page's login while banned: %d %s", rec.Code, rec.Body)
	}
	// busy or no answer: nothing on the page changes
	for _, c := range []LoginCheck{{Code: accounts.CodeBusy, Kept: true}, {Code: FrontErrUnreachable, Kept: true}} {
		r = newNoticeRig(t, c)
		before, _ := json.Marshal(r.app.State())
		r.k.rules = map[string]string{} // the rules can't be asked either
		r.app.Probe()
		for r.k.checks("a") == 0 {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(20 * time.Millisecond)
		if after, _ := json.Marshal(r.app.State()); string(after) != string(before) {
			t.Errorf("%#x changed the page:\n%s\n%s", c.Code, before, after)
		}
	}
}

// A player banned while in the game: its login is refused as banned, the game is closed, and the page shows the ban with
// its end and reason without another Play. The saved login stays for a ban with an end and goes for one without. From
// a server that says nothing more the bare line stays and the account goes (checkKeptLogin deletes the saved login).
func TestLauncherGameRefusedBanned(t *testing.T) {
	refused := func(answer LoginCheck) *noticeRig {
		r := newNoticeRig(t, LoginCheck{OK: true, Persona: "Kara", Kept: true})
		if err := r.app.Play(); err != nil {
			t.Fatal(err)
		}
		r.waitState(launcherInGame)
		r.k.set("a", answer)
		r.app.loginEvent(LauncherEvent{Kind: LauncherRefused, Code: 0x002B, Server: "a", Kept: true})
		if st := r.waitState(launcherMain); r.game(0).closes != 1 || st.Exit != "The game was closed: its login was refused." {
			t.Errorf("after the refusal: %d closes, exit %q", r.game(0).closes, st.Exit)
		}
		return r
	}
	until := time.Date(2026, 12, 25, 18, 40, 0, 0, time.UTC)
	r := refused(LoginCheck{Code: 0x002B, Kept: true, Ban: &LoginBan{Until: until, Reason: "Again", Strikes: 2}})
	st := r.until("the 3-day ban", func(st pageState) bool { return st.Ban != nil })
	if st.Error != "" || st.Account == nil || !st.Account.Kept || !st.Ban.Blocks || st.Ban.Reason != "Again" || st.Ban.Name != "Kara" {
		t.Errorf("banned in the game: error %q, account %+v, ban %+v", st.Error, st.Account, st.Ban)
	}
	if err := r.app.Play(); asBan(err) == nil {
		t.Errorf("Play after it: %v", err)
	}
	r = refused(LoginCheck{Code: 0x002B, Ban: &LoginBan{Reason: "Threats", Strikes: 3}})
	st = r.until("the ban for good", func(st pageState) bool { return st.Ban != nil })
	if st.Error != "" || st.Account != nil || st.Ban.Blocks || st.Ban.Until != "" {
		t.Errorf("banned for good in the game: error %q, account %+v, ban %+v", st.Error, st.Account, st.Ban)
	}
	r = refused(LoginCheck{Code: 0x002B})
	if st = r.until("the login's end", func(st pageState) bool { return st.Account == nil }); st.Error != "This account has been banned." || st.Ban != nil {
		t.Errorf("an older server: error %q, account %+v, ban %+v", st.Error, st.Account, st.Ban)
	}
}

// The same without a saved login: the account goes back to the Log in form, and the dialog comes from a check with the
// password of this run.
func TestLauncherGameRefusedBannedNotKept(t *testing.T) {
	r := newNoticeRig(t, LoginCheck{OK: true, Persona: "Kara", Kept: true})
	if err := r.app.Logout("a"); err != nil {
		t.Fatal(err)
	}
	r.logins.answer = LoginCheck{OK: true, Persona: "Kara"}
	if err := r.app.Login("a", "kara", "made-up-1", false); err != nil {
		t.Fatal(err)
	}
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	r.logins.answer = LoginCheck{Code: 0x002B, Ban: &LoginBan{Reason: "Threats", Strikes: 3}}
	r.app.loginEvent(LauncherEvent{Kind: LauncherRefused, Code: 0x002B, Server: "a"})
	r.waitState(launcherMain)
	st := r.until("the ban", func(st pageState) bool { return st.Ban != nil })
	if st.Error != "" || st.Account != nil || st.Ban.Blocks || st.Ban.Name != "Kara" || st.Ban.Reason != "Threats" {
		t.Errorf("banned in the game: error %q, account %+v, ban %+v", st.Error, st.Account, st.Ban)
	}
}

// A slow server's check holds up neither the page nor Play's start.
func TestSavedLoginCheckSlow(t *testing.T) {
	r := newNoticeRig(t, LoginCheck{OK: true, Persona: "Kara", Kept: true})
	r.k.hold = make(chan struct{})
	t0 := time.Now()
	r.app.Probe()
	r.app.State()
	r.selectServer("e")
	r.selectServer("a")
	if d := time.Since(t0); d > time.Second {
		t.Errorf("the page waited %s for the check", d)
	}
	r.k.nmu.Lock()
	hold := r.k.hold
	r.k.hold = nil // Play's own check answers, the background's still hangs
	r.k.nmu.Unlock()
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	r.waitState(launcherInGame)
	close(hold)
}

// A warning that the background check brings: on the page until its OK, which tells the server once and only a server
// that sent a warning; a restart without the OK shows it again; an OK for another warning is refused.
func TestLauncherWarning(t *testing.T) {
	warned := LoginCheck{OK: true, Persona: "Kara", Kept: true, Warning: &LoginWarning{ID: 7, Reason: "Insults", Strikes: 1}}
	for start := 1; start <= 2; start++ { // two starts without an OK
		r := newNoticeRig(t, warned)
		r.app.Probe()
		st := r.until("the warning", func(st pageState) bool { return st.Warning != nil })
		if *st.Warning != (pageWarning{ID: 7, Server: "Server a", Reason: "Insults", Strikes: 1}) || len(r.k.seen) != 0 {
			t.Fatalf("start %d: %+v, told %v", start, *st.Warning, r.k.seen)
		}
	}
	r := newNoticeRig(t, warned)
	r.app.Probe()
	r.until("the warning", func(st pageState) bool { return st.Warning != nil })
	if err := r.app.SeenWarning("a", 8); err == nil {
		t.Error("an OK for a warning that isn't there")
	}
	r.selectServer("e")
	if st := r.app.State(); st.Warning != nil {
		t.Error("another server shows the warning")
	}
	if err := r.app.SeenWarning("e", 7); err == nil {
		t.Error("an OK for a server that sent no warning")
	}
	r.selectServer("a")
	// the OK as the page sends it
	const host = "127.0.0.1:1"
	token := strings.Repeat("0", 64)
	page := newLauncherPage(host, token, r.app, nil)
	rec := httptest.NewRecorder()
	page.ServeHTTP(rec, launcherRequest("POST", host, "/api/warning/seen", token, `{"tag":"a","warning":7}`))
	if rec.Code != 200 || r.app.State().Warning != nil {
		t.Fatalf("the OK: %d %s, still %+v", rec.Code, rec.Body, r.app.State().Warning)
	}
	told := func() []string { r.k.nmu.Lock(); defer r.k.nmu.Unlock(); return append([]string(nil), r.k.seen...) }
	for i := 0; len(told()) == 0 && i < 1000; i++ {
		time.Sleep(time.Millisecond)
	}
	// Play's check still brings it (the OK is on its way): not shown again
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	if st := r.waitState(launcherInGame); st.Warning != nil {
		t.Error("a confirmed warning came back")
	}
	if got := told(); len(got) != 1 || got[0] != `a kara "" true 7` {
		t.Errorf("told: %q", got)
	}
	// a login by password: told by the password
	r = newNoticeRig(t, LoginCheck{})
	r.k.kept = map[string]string{}
	w := warned
	w.Kept = false
	r.logins.answer = w
	r.k.set("a", w)
	if err := r.app.Login("a", "kara", "made-up-1", false); err != nil || r.app.State().Warning == nil {
		t.Fatalf("a login with a warning: %v", err)
	}
	r.app.SeenWarning("a", 7)
	for i := 0; len(told()) == 0 && i < 1000; i++ {
		time.Sleep(time.Millisecond)
	}
	if got := told(); len(got) != 1 || got[0] != `a kara "made-up-1" false 7` {
		t.Errorf("told by the password: %q", got)
	}
}

// The rules on the page: only the selected server's; Refresh asks again; a server that couldn't be asked is asked at most
// rulesTries times.
func TestLauncherRulesState(t *testing.T) {
	r := newNoticeRig(t, LoginCheck{OK: true, Kept: true})
	r.app.Probe()
	r.until("the rules", func(st pageState) bool { return st.Rules == "# Fair" })
	r.selectServer("e")
	if st := r.app.State(); st.Rules != "" {
		t.Errorf("a server without rules: %q", st.Rules)
	}
	r.selectServer("a")
	r.k.nmu.Lock()
	r.k.rules["a"] = "# Fairer"
	r.k.nmu.Unlock()
	r.app.refreshRules("a")
	r.until("the changed rules", func(st pageState) bool { return st.Rules == "# Fairer" })
	r = newNoticeRig(t, LoginCheck{OK: true, Kept: true})
	delete(r.k.rules, "a")
	for i := 0; i < 8; i++ {
		r.app.Probe()
		time.Sleep(10 * time.Millisecond)
	}
	r.k.nmu.Lock()
	defer r.k.nmu.Unlock()
	if r.k.rulesAsked["a"] != rulesTries {
		t.Errorf("asked %d times", r.k.rulesAsked["a"])
	}
}

// The check's answer as a server writes it: the ban and the warning read, texts without control characters, a strike's
// number only from 1 to 3; an end that isn't a time is a fault of the server (the saved login stays); an older server's
// answer has neither.
func TestLoginAnswerNotices(t *testing.T) {
	ask := func(body string) (LoginCheck, error) {
		a, b := net.Pipe()
		defer a.Close()
		go func() {
			defer b.Close()
			if req, err := http.ReadRequest(bufio.NewReader(b)); err == nil {
				buf := make([]byte, req.ContentLength)
				req.Body.Read(buf)
			}
			fmt.Fprintf(b, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
		}()
		return postLoginCheck(a, web.LauncherLoginRequest{Name: "kara", Password: "x"})
	}
	c, err := ask(`{"ok":false,"code":43,"ban":{"until":"2026-12-25T19:40:00Z","reason":"a\u0007b","strikes":9}}`)
	if err != nil || c.Ban == nil || c.Ban.Reason != "a?b" || c.Ban.Strikes != 0 || !c.Ban.Until.Equal(time.Date(2026, 12, 25, 19, 40, 0, 0, time.UTC)) {
		t.Errorf("a ban: %+v %+v %v", c, c.Ban, err)
	}
	if c, err := ask(`{"ok":false,"code":43,"ban":{}}`); err != nil || c.Ban == nil || *c.Ban != (LoginBan{}) {
		t.Errorf("a ban by hand: %+v %v", c.Ban, err)
	}
	if c, err := ask(`{"ok":false,"code":43,"ban":{"until":"tomorrow"}}`); err == nil {
		t.Errorf("an end that isn't a time: %+v", c)
	}
	if c, err := ask(`{"ok":false,"code":43}`); err != nil || c.Ban != nil || c.Code != 0x2B {
		t.Errorf("an older server: %+v %v", c, err)
	}
	if c, err := ask(`{"ok":true,"persona":"Kara","warning":{"id":7,"reason":"Spam","strikes":1}}`); err != nil || c.Warning == nil ||
		*c.Warning != (LoginWarning{ID: 7, Reason: "Spam", Strikes: 1}) {
		t.Errorf("a warning: %+v %v", c.Warning, err)
	}
	if c, err := ask(`{"ok":true,"persona":"Kara"}`); err != nil || c.Warning != nil {
		t.Errorf("no warning: %+v %v", c.Warning, err)
	}
}

// The page's own rule reader (launcher.js ruleNodes), run by Node with a document that only knows elements and text
// nodes: headings, paragraphs and bold; everything a server writes as HTML stays text.
func TestRuleNodesScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node.js")
	}
	raw, _ := launcherWeb.ReadFile("launcherweb/launcher.js")
	js := strings.ReplaceAll(string(raw), "\r\n", "\n")
	cut := func(from string) string {
		_, rest, ok := strings.Cut(js, "\n  "+from)
		body, _, ok2 := strings.Cut(rest, "\n  }\n")
		if !ok || !ok2 {
			t.Fatalf("launcher.js has no %s", from)
		}
		return from + body + "\n}\n"
	}
	text := "# Playing <i>fair</i>\r\n\r\n**No <script>alert(1)</script>.** See <a href=\"https://x.example\">this</a> & that,\r\nsame paragraph.\r\n" +
		"\r\n\r\n#no heading, **open\r\n# Strikes\nhttps://x.example/ [a](b)"
	want := `[["h3.cap",["Playing <i>fair</i>"]],` +
		`["p",[["b",["No <script>alert(1)</script>."]]," See <a href=\"https://x.example\">this</a> & that, same paragraph."]],` +
		`["p",["#no heading, **open"]],["h3.cap",["Strikes"]],["p",["https://x.example/ [a](b)"]]]`
	in, _ := json.Marshal(text)
	prog := `"use strict";
var document = { createTextNode: function (s) { return String(s); }, createElement: function (tag) {
  return { tag: tag, className: "", kids: [], appendChild: function (k) { this.kids.push(k); }, set textContent(s) { this.kids = [String(s)]; } }; } };
` + cut("function el(") + cut("function ruleNodes(") + `
function dump(n) { return typeof n === "string" ? n : [n.tag + (n.className ? "." + n.className : ""), n.kids.map(dump)]; }
console.log(JSON.stringify(ruleNodes(` + string(in) + `).map(dump)));`
	file := filepath.Join(t.TempDir(), "rules_test.js")
	os.WriteFile(file, []byte(prog), 0o644)
	out, err := exec.Command(node, file).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != want {
		t.Errorf("%v\n got %s\nwant %s", err, out, want)
	}
}

// The dialogs' words and the server's texts: the approved pictures' words in the page, nothing that reads a server's text
// as HTML (TestLauncherPageFiles), no link opened for the rules.
func TestNoticePageWords(t *testing.T) {
	html, _ := launcherWeb.ReadFile("launcherweb/index.html")
	js, _ := launcherWeb.ReadFile("launcherweb/launcher.js")
	for _, want := range []string{`id="srules" hidden>Rules</button>`, `For everyone who plays on <b id="rserver"></b>.`, ">Account banned</h2>",
		">Warning</h2>", `You got a warning on <b id="nserver"></b>.`, `<span class="lbl">Reason</span>`} {
		if !strings.Contains(string(html), want) {
			t.Errorf("index.html lacks %s", want)
		}
	}
	for _, want := range []string{`" can't play on " + b.server + " until "`, `" is permanently banned from " + b.server + "."`,
		`"This is strike " + n + " of 3."`, `$("srules").hidden = !(state.state === "main" && s && state.rules);`} {
		if !strings.Contains(string(js), want) {
			t.Errorf("launcher.js lacks %s", want)
		}
	}
}
