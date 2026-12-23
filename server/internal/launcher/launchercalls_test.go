package launcher

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/blaze"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/mapdist"
	"dawngate/server/internal/tdf"
)

// fakeCalls is a server that hands out calls, behind the listener's seams.
type fakeCalls struct {
	mu      sync.Mutex
	servers []listenServer
	status  map[string]int    // by address: the HTTP status (0: 200)
	bans    map[string]string // by address: a refusal's ban ends then
	refuse  map[string]uint16 // by address: the login is refused
	code    uint16            // listenOpen's
	send    chan playerCall   // to whoever polls
	coming_ comingAnswer
	opens   int
	starts  []string // "address kinds"
	stops   int
	coming  []string
	dead    []string
	banned  int // refusals with a ban
}

type fakeCallLine struct {
	f       *fakeCalls
	address string
	closed  chan struct{}
	once    sync.Once
}

func (f *fakeCalls) listenServers() []listenServer {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.servers
}
func (f *fakeCalls) listenLogin(string) (string, string, bool) {
	return "kara", strings.Repeat("t", 43), true
}
func (f *fakeCalls) listenLoginDead(address string, _ uint16) {
	f.mu.Lock()
	f.dead = append(f.dead, address)
	f.servers = nil
	f.mu.Unlock()
}
func (f *fakeCalls) listenOpen(address string) (listenLine, uint16, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.opens++
	if f.code != 0 {
		return nil, f.code, nil
	}
	return &fakeCallLine{f: f, address: address, closed: make(chan struct{})}, 0, nil
}

func (l *fakeCallLine) Close() { l.once.Do(func() { close(l.closed) }) }
func (l *fakeCallLine) post(ctx context.Context, path string, body any, wait time.Duration) (int, []byte, error) {
	m := body.(map[string]any)
	answer := func(v any) (int, []byte, error) { b, _ := json.Marshal(v); return 200, b, nil }
	l.f.mu.Lock()
	if s := l.f.status[l.address]; s != 0 {
		l.f.mu.Unlock()
		return s, nil, nil
	}
	if path == comingPath {
		defer l.f.mu.Unlock()
		l.f.coming = append(l.f.coming, fmt.Sprint(m["call"]))
		return answer(l.f.coming_)
	}
	if _, ok := m["name"]; ok {
		defer l.f.mu.Unlock()
		if u, ok := l.f.bans[l.address]; ok {
			l.f.banned++
			return answer(map[string]any{"ok": false, "code": accounts.CodeBanned, "ban": map[string]string{"until": u}})
		}
		if c := l.f.refuse[l.address]; c != 0 {
			return answer(listenAnswer{Code: c})
		}
		l.f.starts = append(l.f.starts, l.address+" "+strings.Join(m["kinds"].([]string), ","))
		return answer(listenAnswer{OK: true, Ticket: "ticket", Next: 1})
	}
	if m["stop"] == true {
		defer l.f.mu.Unlock()
		l.f.stops++
		return answer(listenAnswer{OK: true})
	}
	l.f.mu.Unlock()
	select {
	case c := <-l.f.send:
		return answer(listenAnswer{OK: true, Next: c.N + 1, Calls: []playerCall{c}})
	case <-ctx.Done():
		return 0, nil, ctx.Err()
	case <-time.After(50 * time.Millisecond):
		return answer(listenAnswer{OK: true, Next: 1})
	}
}

func testCall(n int64) playerCall {
	return playerCall{ID: fmt.Sprint("call", n), N: n, Kind: noteCustom, By: "Kara", MapName: "The Ring", Map: "tag1", Players: 3, Seats: 10, Code: "code-0123456789ab"}
}

// listenRig runs a listener.
type listenRig struct {
	t     *testing.T
	f     *fakeCalls
	l     *callListener
	mu    sync.Mutex
	kinds []string
	mute  map[string]bool
	got   chan string
}

func newListenRig(t *testing.T, servers ...string) *listenRig {
	r := &listenRig{t: t, f: &fakeCalls{status: map[string]int{}, refuse: map[string]uint16{}, send: make(chan playerCall)},
		kinds: []string{noteCustom}, mute: map[string]bool{}, got: make(chan string, 16)}
	for _, a := range servers {
		r.f.servers = append(r.f.servers, listenServer{Tag: a[:1], Name: "Server " + a[:1], Address: a})
	}
	r.l = newCallListener(r.f, t.Logf)
	r.l.kinds = func() []string { r.mu.Lock(); defer r.mu.Unlock(); return r.kinds }
	r.l.muted = func(a string) bool { r.mu.Lock(); defer r.mu.Unlock(); return r.mute[a] }
	r.l.got = func(s listenServer, c playerCall) { r.got <- s.Tag + " " + c.ID }
	return r
}

func (r *listenRig) run() {
	min, max, every := listenRetryMin, listenRetryMax, listenLookEvery
	listenRetryMin, listenRetryMax, listenLookEvery = 20*time.Millisecond, 100*time.Millisecond, 50*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.l.run(ctx); close(done) }()
	r.t.Cleanup(func() {
		cancel()
		<-done
		listenRetryMin, listenRetryMax, listenLookEvery = min, max, every
	})
}

func (r *listenRig) until(what string, ok func(f *fakeCalls) bool) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(3 * time.Millisecond) {
		r.f.mu.Lock()
		yes := ok(r.f)
		r.f.mu.Unlock()
		if yes {
			return
		}
		if time.Now().After(end) {
			r.t.Fatalf("not within 5 s: %s (%+v)", what, r.f)
		}
	}
}

// A call reaches the launcher; what is muted, paused or switched off isn't listened for, and the server is told.
func TestListen(t *testing.T) {
	r := newListenRig(t, "a.example", "b.example")
	r.mute["b.example"] = true
	r.run()
	r.until("a is listened to", func(f *fakeCalls) bool { return len(f.starts) == 1 && f.starts[0] == "a.example custom" })
	r.f.send <- testCall(7)
	if got := <-r.got; got != "a call7" {
		t.Errorf("got %s", got)
	}
	bad := testCall(8)
	bad.Kind = "something new"
	r.f.send <- bad
	r.f.send <- testCall(9)
	if got := <-r.got; got != "a call9" {
		t.Errorf("a call this launcher can't use got through: %s", got)
	}
	r.mu.Lock()
	r.kinds = nil
	r.mu.Unlock()
	r.l.look()
	r.until("the server hears that nobody listens", func(f *fakeCalls) bool { return f.stops == 1 })
	r.mu.Lock()
	r.kinds, r.mute["b.example"] = []string{noteCustom}, false
	r.mu.Unlock()
	r.l.look()
	r.until("both are listened to", func(f *fakeCalls) bool { return len(f.starts) == 3 })
	if line := r.l.line("A.example"); line != "" {
		t.Errorf("a's line: %s", line)
	}
}

// A server without calls is asked once, a dead login goes, another version says so, an outage is tried again.
func TestListenRefused(t *testing.T) {
	t.Run("an older server", func(t *testing.T) {
		r := newListenRig(t, "a.example")
		r.f.status["a.example"] = 404
		r.run()
		for r.l.line("a.example") != lineNoCalls {
			time.Sleep(time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		r.until("asked once", func(f *fakeCalls) bool { return f.opens == 1 })
	})
	t.Run("a dead login", func(t *testing.T) {
		r := newListenRig(t, "a.example")
		r.f.refuse["a.example"] = 0x000C
		if !keptLoginDead(0x000C) {
			t.Skip("another code means that")
		}
		r.run()
		r.until("the login goes", func(f *fakeCalls) bool { return len(f.dead) == 1 })
	})
	t.Run("a ban with an end", func(t *testing.T) { // the login stays, and the calls come again after it
		r := newListenRig(t, "a.example")
		r.f.bans = map[string]string{"a.example": "2026-12-26T18:00:00Z"}
		r.run()
		r.until("asked again", func(f *fakeCalls) bool { return f.banned >= 2 })
		if got := r.l.line("a.example"); got != lineBanned {
			t.Errorf("the line: %q", got)
		}
		r.until("the login stays", func(f *fakeCalls) bool { return len(f.dead) == 0 && len(f.starts) == 0 })
		r.f.mu.Lock()
		r.f.bans = nil
		r.f.mu.Unlock()
		r.until("listened to after the ban", func(f *fakeCalls) bool { return len(f.starts) == 1 })
	})
	t.Run("a ban without an end", func(t *testing.T) {
		r := newListenRig(t, "a.example")
		r.f.bans = map[string]string{"a.example": ""}
		r.run()
		r.until("the login goes", func(f *fakeCalls) bool { return len(f.dead) == 1 })
	})
	t.Run("another version", func(t *testing.T) {
		r := newListenRig(t, "a.example")
		r.f.code = FrontErrVersion
		r.run()
		for r.l.line("a.example") != lineUpdate {
			time.Sleep(time.Millisecond)
		}
	})
	t.Run("an outage", func(t *testing.T) {
		r := newListenRig(t, "a.example")
		r.f.code = FrontErrUnreachable
		r.run()
		r.until("tried again", func(f *fakeCalls) bool { return f.opens >= 3 })
		r.f.mu.Lock()
		r.f.code = 0
		r.f.mu.Unlock()
		r.until("listened to when it is back", func(f *fakeCalls) bool { return len(f.starts) == 1 })
	})
}

// A server's words are cut and cleaned before they are shown.
func TestCallWords(t *testing.T) {
	c := testCall(1)
	c.By, c.MapName, c.ModTitle = "Ka\nra\x1b[31m", strings.Repeat("m", 400), "\u202eevil"
	if !c.clean() || strings.ContainsAny(c.By+c.MapName+c.ModTitle, "\n\x1b\u202e") || len(c.MapName) > 48 {
		t.Errorf("%+v", c)
	}
	for _, f := range []func(*playerCall){func(c *playerCall) { c.Code = "" }, func(c *playerCall) { c.By = " \u202e" }, func(c *playerCall) { c.ID = strings.Repeat("x", 65) },
		func(c *playerCall) { c.Kind = noteMatch }, func(c *playerCall) { c.StartsS = -1 }, func(c *playerCall) { c.StartsS = 1 << 20 }, func(c *playerCall) { c.Players = -1 }, func(c *playerCall) { c.Seats = 1 << 20 }} {
		c := testCall(1)
		if f(&c); c.clean() {
			t.Errorf("taken: %+v", c)
		}
	}
}

// queueCall is the call "somebody waits in the PvP queue": it has no code.
func queueCall(n int64) playerCall {
	c := testCall(n)
	c.Kind, c.Code, c.Players, c.StartsS = noteQueue, "", 2, 84
	return c
}

// From the queue's notification to the game on that server with one click; the player queues there themselves.
func TestQueueCallFollowed(t *testing.T) {
	r, f := newCallRig(t)
	f.mu.Lock()
	f.coming_ = comingAnswer{OK: true, State: "open", Call: queueCall(1)}
	f.mu.Unlock()
	c := queueCall(1)
	if !c.clean() {
		t.Fatal("the launcher drops the queue's call")
	}
	r.app.gotCall(srvA, c)
	n := r.icon.shown()
	if len(n) != 1 || n[0].Title != "Kara waits in the PvP queue" ||
		n[0].Text != "2 of 10 players, the match starts in 1:24.\nClick to open the game on Server a, then press PLAY there." {
		t.Fatalf("the notification: %+v", n)
	}
	r.click()
	r.waitState(launcherInGame)
	if j := r.joins(); len(j) != 0 {
		t.Errorf("the front got a code: %+v", j)
	}
	// again with the game open there: it comes forward, and isn't started again
	r.app.followCall(srvA, c)
	r.until("the game comes forward", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.focused) == 1 })
	if len(r.tags) != 1 || r.dropped != 0 {
		t.Errorf("started %v, dropped %d", r.tags, r.dropped)
	}
	// on another server: asked first
	r.app.followCall(srvD, c)
	if q := r.app.State().Question; q == nil || !strings.Contains(q.Text, "Your game is on Server a, and Kara waits in the PvP queue on Server d") {
		t.Errorf("the question: %+v", q)
	}
	r.mu.Lock()
	r.busy = true
	r.mu.Unlock()
	r.app.followCall(srvA, c)
	if st := r.app.State(); !strings.Contains(st.Error, "You are in a match") {
		t.Errorf("in a match: %q", st.Error)
	}
}

func TestQueueCallTooLate(t *testing.T) {
	for state, want := range map[string]string{"gone": "Nobody waits in the PvP queue on Server a any more", "started": "too late for this one"} {
		r, f := newCallRig(t)
		f.mu.Lock()
		f.coming_ = comingAnswer{OK: true, State: state}
		f.mu.Unlock()
		r.app.gotCall(srvA, queueCall(1))
		r.click()
		r.until("the page says it", func() bool { return strings.Contains(r.app.State().Error, want) })
		if st := r.app.State(); st.State != launcherMain {
			t.Errorf("%s: %+v", state, st)
		}
	}
}

// callRig is a launcher with an icon that listens to a and b.
func newCallRig(t *testing.T) (*trayRig, *fakeCalls) {
	r := newTrayRig(t)
	r.set(settingsChange{Kinds: map[string]bool{noteCustom: true, noteQueue: true}})
	f := &fakeCalls{status: map[string]int{}, refuse: map[string]uint16{}, send: make(chan playerCall),
		servers: []listenServer{{"a", "Server a", "a.example"}, {"d", "Server d", "d.example"}}}
	f.coming_ = comingAnswer{OK: true, State: "open", Call: testCall(1)}
	r.app.calls = newCallListener(f, t.Logf)
	r.app.calls.kinds, r.app.calls.muted = r.app.wantedCalls, func(a string) bool { return r.settings.get().muted(a) }
	r.app.calls.got = func(s listenServer, c playerCall) { r.app.gotCall(s, c) }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.app.calls.run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	r.until("both servers are listened to", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return len(f.starts) == 2 })
	return r, f
}

var srvA, srvD = listenServer{"a", "Server a", "a.example"}, listenServer{"d", "Server d", "d.example"}

func (r *trayRig) click() {
	r.t.Helper()
	notes := r.icon.shown()
	if len(notes) == 0 {
		r.t.Fatal("no notification")
	}
	r.icon.o.NoteClick(notes[len(notes)-1].ID)
}

func (r *trayRig) joins() []playerCallJoin {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]playerCallJoin(nil), r.joined...)
}

// From the notification into the lobby with one click: the server hears it, the game starts, the front gets the code.
func TestCallFollowed(t *testing.T) {
	r, f := newCallRig(t)
	r.app.gotCall(srvA, testCall(1))
	n := r.icon.shown()
	if len(n) != 1 || n[0].Title != "Kara is looking for players" || n[0].Text != "Custom game on The Ring, 3 of 10 players.\nClick to join on Server a." {
		t.Fatalf("the notification: %+v", n)
	}
	r.click()
	r.waitState(launcherInGame)
	if j := r.joins(); len(j) != 1 || j[0] != (playerCallJoin{"a", "code-0123456789ab", "Kara"}) {
		t.Errorf("the front got %+v", j)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.coming) != 1 || f.coming[0] != "call1" {
		t.Errorf("the server heard %v", f.coming)
	}
}

// A lobby that is no longer open says so and starts nothing.
func TestCallTooLate(t *testing.T) {
	for state, want := range map[string]string{"gone": "isn't open any more", "full": "is full by now", "started": "has started by now", "private": "isn't open any more"} {
		r, f := newCallRig(t)
		f.mu.Lock()
		f.coming_ = comingAnswer{OK: true, State: state}
		f.mu.Unlock()
		r.app.gotCall(srvA, testCall(1))
		r.click()
		r.until("the page says it", func() bool { return strings.Contains(r.app.State().Error, want) })
		if st := r.app.State(); st.State != launcherMain || len(r.joins()) != 0 {
			t.Errorf("%s: %+v", state, st)
		}
	}
}

// With the game running: at once on the same server, a question first when it has to restart, nothing in a match.
func TestCallDuringAGame(t *testing.T) {
	r, f := newCallRig(t)
	g := r.play()
	r.app.gotCall(srvA, testCall(1))
	r.click()
	r.until("the code goes to the running game", func() bool { return len(r.joins()) == 1 })
	r.until("the game comes forward", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.focused) == 1 })
	if len(r.tags) != 1 {
		t.Error("the game was started again")
	}

	// another server: the player is asked, and a no changes nothing
	r.app.followCall(srvD, testCall(1))
	q := r.app.State().Question
	if q == nil || !strings.Contains(q.Text, "Your game is on Server a, and Kara's game is on Server d") {
		t.Fatalf("the question: %+v", q)
	}
	if err := r.app.Answer("99", true); err == nil {
		t.Error("another question's answer was taken")
	}
	if err := r.app.Answer(q.ID, false); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if closes, _ := g.counts(); closes != 0 || r.app.State().Question != nil {
		t.Error("a no closed the game, or the question stays")
	}

	r.mu.Lock()
	r.busy = true
	r.mu.Unlock()
	r.app.followCall(srvA, testCall(1))
	if st := r.app.State(); !strings.Contains(st.Error, "You are in a match") || len(r.joins()) != 1 {
		t.Errorf("in a match: %q", st.Error)
	}
	if kinds := r.app.wantedCalls(); kinds != nil {
		t.Errorf("listening during a match: %v", kinds)
	}
	r.app.calls.look()
	r.until("the servers hear it", func() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.stops == 2 })
}

// A yes closes the game and goes on from there.
func TestCallRestarts(t *testing.T) {
	r, _ := newCallRig(t)
	g := r.play()
	r.app.gameName = "Server b"
	r.app.gameTag = "b"
	r.app.followCall(srvA, testCall(1))
	q := r.app.State().Question
	if q == nil {
		t.Fatal("no question")
	}
	r.app.Answer(q.ID, true)
	r.until("the game is closed and another runs", func() bool {
		closes, _ := g.counts()
		r.mu.Lock()
		defer r.mu.Unlock()
		return closes == 1 && len(r.games) == 2
	})
	if j := r.joins(); len(j) != 1 || j[0].Tag != "a" {
		t.Errorf("the front got %+v", j)
	}
}

// A Play that is refused takes the code back.
func TestCallPlayRefused(t *testing.T) {
	r, _ := newCallRig(t)
	r.app.playCall(srvD, testCall(1)) // d runs another version
	if st := r.app.State(); !strings.Contains(st.Error, "another version") {
		t.Errorf("the page says %q", st.Error)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dropped != 1 {
		t.Error("the front keeps the code")
	}
}

// A map or mod the player switched off for the server means no notification; one that isn't there yet is got first.
func TestCallContent(t *testing.T) {
	e := &contentEngine{servers: map[string]*serverContent{"a": {maps: map[string]mapdist.Entry{"tag1": {Name: "ring"}},
		page: pageContent{State: contentReady,
			Maps: []pageItem{{Name: "ring", On: true, State: itemInstalled}, {Name: "grove", On: true, State: itemDownload}},
			Mods: []pageItem{{Name: "chapter", On: false, State: itemOff}}}}}}
	for _, c := range []struct {
		m, mod string
		off    string
		ready  bool
	}{{"tag1", "", "", true}, {"grove", "", "", false}, {"classic", "", "", true}, {"", "", "", true}, {"tag1", "chapter", "The Chapter", false}} {
		call := playerCall{Map: c.m, Mod: c.mod, ModTitle: "The Chapter"}
		if off, ready := e.callContent("a", call); off != c.off || ready != c.ready {
			t.Errorf("%+v: off %q ready %v", c, off, ready)
		}
	}
}

// TestCallInviteRepeats: a followed call's invite comes again sooner and more often than a Join from Discord's.
func TestCallInviteRepeats(t *testing.T) {
	f := &Front{}
	call, discord := &pendingJoin{by: "Mira"}, &pendingJoin{}
	if f.answerWait(call) != callAnswerWait || call.maxTries() != callTries {
		t.Error("a call:", f.answerWait(call), call.maxTries())
	}
	if f.answerWait(discord) != JoinAnswerWait || discord.maxTries() != joinTries {
		t.Error("from Discord:", f.answerWait(discord), discord.maxTries())
	}
}

// The front redeems a call's code without anything of Discord's, on the server it came from, and speaks of the game
// and not of Discord.
func TestFrontFollowsCall(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.80-82's ports")
	}
	lockAddresses(t)
	port, _ := serveTunnelLogged(t, joinServerAddr)
	_, _, _, actsA := joinFront(t, joinFrontA, Bookmark{Address: joinServerAddr, GatewayPort: port})
	ga := newJoinGame(t, joinFrontA)
	if rep := ga.call(1, 0x28, loginBody("alpha#a")); rep.Error != FrontErrNewKey {
		t.Fatalf("A's first login: %#x", rep.Error)
	}
	ga.login("alpha#a")
	ga.call(blaze.ComponentPlaygroups, blaze.CmdPlaygroupsCreatePlaygroup, tdf.NewWriter().Int("JOIN", 0).Struct("PGRP",
		func(w *tdf.Writer) { w.Int("MLIM", 5).String("NAME", "party") }).Bytes())
	var code string
	for end := time.Now().Add(15 * time.Second); code == ""; time.Sleep(20 * time.Millisecond) {
		for _, a := range actsA() {
			if s, err := parseJoinSecret(a.JoinSecret); err == nil {
				code = s.Code
			}
		}
		if time.Now().After(end) {
			t.Fatal("no code")
		}
	}
	fb, _, _, _ := joinFront(t, joinFrontB, Bookmark{Address: joinServerAddr, GatewayPort: port})
	fb.DiscordJoin = false // the loop runs already: what it asks for from now on is what a player without Discord has
	gb := newJoinGame(t, joinFrontB)
	gb.call(1, 0x28, loginBody("bravo#a")) // the key confirmed
	gb.login("bravo#a")
	if rep := gb.call(blaze.ComponentUserSessions, blaze.CmdUserSessionsSetUserInfoAttribute,
		tdf.NewWriter().Int("ATTV", int64(blaze.UserInfoNewsSeen)).Int("MASK", 0).Bytes()); rep.Type != fire.Reply {
		t.Fatalf("setUserInfoAttribute: %#x", rep.Error)
	}
	fb.FollowCall("a", code, "Alpha")
	gb.wait("the invite", func(fire.Frame) bool { return strings.Contains(strings.Join(gb.messages(), "\n"), "type 0x176A0D2B") })
	fb.FollowCall("a", "gone-0123456789abcdef", "Alpha")
	gb.wait("the line for a lobby that is gone", func(fire.Frame) bool {
		return strings.Contains(strings.Join(gb.messages(), "\n"), "Alpha's game: that party or lobby doesn't exist any more")
	})
	if s := strings.Join(gb.messages(), "\n"); strings.Contains(s, "Discord") {
		t.Errorf("a player who clicked a call reads of Discord: %s", s)
	}
	fb.FollowCall("a", code, "Alpha")
	fb.DropCall()
	fb.join.mu.Lock()
	p := fb.join.pending
	fb.join.mu.Unlock()
	if p != nil {
		t.Error("DropCall keeps it")
	}
}
