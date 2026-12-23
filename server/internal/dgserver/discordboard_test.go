package dgserver

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/discordhook"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/matchmaker"
)

// boardWorld is a server's state for the board.
type boardWorld struct {
	mu      sync.Mutex
	on, in  int
	q       matchmaker.QueueState
	noMM    bool
	lobbies []blaze.CustomLobby
	matches []blaze.HostedMatch
}

func (w *boardWorld) set(f func()) { w.mu.Lock(); f(); w.mu.Unlock() }

func (w *boardWorld) source() boardSource {
	return boardSource{online: func() int { w.mu.Lock(); defer w.mu.Unlock(); return w.on },
		inMatches: func() int { w.mu.Lock(); defer w.mu.Unlock(); return w.in },
		queue:     func() (matchmaker.QueueState, bool) { w.mu.Lock(); defer w.mu.Unlock(); return w.q, !w.noMM },
		botsFill:  func() bool { return true },
		lobbies:   func() []blaze.CustomLobby { w.mu.Lock(); defer w.mu.Unlock(); return w.lobbies },
		matches:   func() []blaze.HostedMatch { w.mu.Lock(); defer w.mu.Unlock(); return w.matches }}
}

func ticket(names ...string) matchmaker.TicketState {
	var ts matchmaker.TicketState
	for i, n := range names {
		ts.Players = append(ts.Players, matchmaker.Player{ID: int64(i + 1), Name: n})
	}
	return ts
}

func fullWorld() *boardWorld {
	at := time.Unix(1792600000, 0)
	seat := func(team int64, left bool) blaze.HostedMatchPlayer {
		return blaze.HostedMatchPlayer{Team: team, Left: left}
	}
	return &boardWorld{on: 7, in: 3,
		q: matchmaker.QueueState{Mode: "pvp", Capacity: 10, Players: 3, StartsAt: at, Tickets: []matchmaker.TicketState{ticket("Kara"), ticket("Tom", "Una")}},
		lobbies: []blaze.CustomLobby{
			{Creator: "Vik", Level: "SM_Map_v5", Mod: "Night Shift", Players: 2, Seats: 10},
			{Creator: "@everyone", Level: "MM_Map_v3", Private: true, Players: 1, Seats: 6},
			{Creator: "Wim", Level: "SM_Map_v5", Started: true},
		},
		matches: []blaze.HostedMatch{
			{Kind: "Custom game", Mode: gmshost.ModeCustom, Level: "SM_Map_v5", Lobby: true},
			{Kind: "PvP match", Mode: gmshost.ModePvP, Level: "SM_Map_v5", Bots: [2]int{4, 4}, InGameAt: at, Players: []blaze.HostedMatchPlayer{seat(0, false), seat(1, false), seat(1, true), seat(2, false)}},
			{Kind: "Custom game", Mode: gmshost.ModeCustom, Level: "SM_Map_v5", Mod: "A *Test* Mod", Players: []blaze.HostedMatchPlayer{seat(0, false)}},
			{Kind: "Practice match", Mode: gmshost.ModePractice, Level: "SM_Map_v5"},
			{Kind: "Practice match", Mode: gmshost.ModePractice, Level: "SM_Map_v5"},
		}}
}

// The message's text: what waits, what is open, what runs; the map and the mod of each; no lobby's title.
func TestBoardText(t *testing.T) {
	w := fullWorld()
	ring, vale := blaze.LevelDisplay("SM_Map_v5"), blaze.LevelDisplay("MM_Map_v3")
	head, body := boardText(w.source(), true)
	if head != "**7 players online**, 3 in a match" {
		t.Errorf("the first line: %s", head)
	}
	esc := discordhook.Escape
	want := "**PvP queue**\nKara, Tom + 1 · 3 of 10 · starts <t:1792600000:R>, bots fill the open seats\n\n" +
		"**Open custom games**\nVik's game · " + esc(ring) + " · mod: **Night Shift** · 2 of 10\n" +
		esc("@everyone") + "'s game · " + esc(vale) + " · 1 of 6 · needs a password\n\n" +
		"**Running matches**\nPvP match · " + esc(ring) + " · 2 players + 8 bots · started <t:1792600000:R>\n" +
		"Custom game · " + esc(ring) + " · mod: **" + esc("A *Test* Mod") + "** · 1 player · starting\n2 practice matches"
	if body != want {
		t.Errorf("the text:\n%s\nwant\n%s", body, want)
	}

	_, body = boardText(w.source(), false)
	for _, n := range []string{"Kara", "Tom", "Vik", "everyone"} {
		if strings.Contains(body, n) {
			t.Errorf("without names it says %q:\n%s", n, body)
		}
	}
	if !strings.Contains(body, "3 players · 3 of 10") || !strings.Contains(body, "A custom game · "+esc(ring)+" · mod: **Night Shift**") {
		t.Errorf("without names:\n%s", body)
	}

	head, body = boardText((&boardWorld{on: 1}).source(), true)
	if head != "**1 player online**" || body != "**PvP queue**\nnobody is waiting\n\n**Open custom games**\nnone\n\n**Running matches**\nnone" {
		t.Errorf("an empty server: %s\n%s", head, body)
	}
	if _, body = boardText((&boardWorld{noMM: true}).source(), true); strings.Contains(body, "queue") {
		t.Errorf("without a matchmaker: %s", body)
	}
}

// However many there are, the text stays inside Discord's limit (4096 characters), with the longest names and mods.
func TestBoardTextBounded(t *testing.T) {
	w := fullWorld()
	long := strings.Repeat("*", 200)
	w.q.Tickets = nil
	for i := 0; i < 10; i++ {
		w.q.Tickets = append(w.q.Tickets, ticket(long))
	}
	w.lobbies, w.matches = nil, nil
	for i := 0; i < 40; i++ {
		w.lobbies = append(w.lobbies, blaze.CustomLobby{Creator: long, Level: "SM_Map_v5", Mod: long, Private: true, Seats: 10})
		w.matches = append(w.matches, blaze.HostedMatch{Kind: "Custom game", Level: "SM_Map_v5", Mod: long, Bots: [2]int{5, 4}, InGameAt: time.Unix(1792600000, 0)})
	}
	head, body := boardText(w.source(), true)
	if n := len([]rune(head + body)); n > 4000 {
		t.Errorf("%d characters", n)
	}
	if strings.Count(body, "and 32 more") != 2 {
		t.Errorf("the rest isn't counted:\n%s", body)
	}
}

// fakeBoardHook keeps the texts sent.
type fakeBoardHook struct{ texts []string }

func (f *fakeBoardHook) Edit(_ *discordhook.Ref, m discordhook.Message) {
	f.texts = append(f.texts, m.Embeds[0].Description)
	if !m.Silent {
		f.texts = append(f.texts, "NOT SILENT")
	}
}

// Edits come at least boardEvery apart, and rarer when only the number of players online changed.
func TestBoardPace(t *testing.T) {
	w := &boardWorld{on: 1}
	now := time.Unix(1792600000, 0)
	f := &fakeBoardHook{}
	b := &discordBoard{src: w.source(), names: true, hook: f, now: func() time.Time { return now }}
	step := func(what string, d time.Duration, change func(), want int) {
		t.Helper()
		now = now.Add(d)
		if change != nil {
			w.set(change)
		}
		b.look()
		if len(f.texts) != want {
			t.Errorf("%s: %d edits, want %d", what, len(f.texts), want)
		}
	}
	lobby := func(n int) func() {
		return func() { w.lobbies = []blaze.CustomLobby{{Creator: "Vik", Level: "SM_Map_v5", Players: n, Seats: 10}} }
	}
	step("the start", 0, nil, 1)
	step("nothing new", time.Hour, nil, 1)
	step("a lobby", 5*time.Second, lobby(1), 2)
	step("another change at once", 5*time.Second, lobby(2), 2)
	step("the change waits", 5*time.Second, nil, 3)
	step("one more online", 30*time.Second, func() { w.on = 2 }, 3)
	step("a change brings it too", time.Second, lobby(3), 4)
	if !strings.HasPrefix(f.texts[3], "**2 players online**") || !strings.Contains(f.texts[3], "3 of 10") {
		t.Errorf("the text: %s", f.texts[3])
	}
	step("one more online", 30*time.Second, func() { w.on = 3 }, 4)
	step("two minutes later", 90*time.Second, nil, 5)
}

// boardReceiver is a fake Discord for one webhook.
type boardReceiver struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []string // "POST", "PATCH 1001": and the text
	fail int      // the status it answers with (0: takes them)
}

func newBoardReceiver(t *testing.T) *boardReceiver {
	r := &boardReceiver{}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		b, _ := io.ReadAll(q.Body)
		var m struct{ Embeds []discordhook.Embed }
		json.Unmarshal(b, &m)
		r.mu.Lock()
		defer r.mu.Unlock()
		what := q.Method
		if i := strings.Index(q.URL.Path, "/messages/"); i >= 0 {
			what += " " + q.URL.Path[i+len("/messages/"):]
		}
		if len(m.Embeds) == 1 {
			what += ": " + strings.SplitN(m.Embeds[0].Description, "\n", 2)[0]
		}
		r.reqs = append(r.reqs, what)
		if r.fail != 0 {
			w.WriteHeader(r.fail)
			return
		}
		fmt.Fprintf(w, `{"id":"%d"}`, 1000+len(r.reqs))
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *boardReceiver) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.reqs...)
}

func (r *boardReceiver) until(t *testing.T, n int) []string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if g := r.got(); len(g) >= n {
			return g
		}
	}
	t.Fatalf("not %d requests: %q", n, r.got())
	return nil
}

// Over a restart the message stays the same one; another webhook starts its own; "offline" at a clean stop.
func TestBoardKeepsItsMessage(t *testing.T) {
	r, dir := newBoardReceiver(t), t.TempDir()
	var out strings.Builder
	log := logging.New(&out)
	set := discordhook.DefaultSettings()
	set.AllowLocal = true
	run := func(id string, w *boardWorld, n int) {
		t.Helper()
		set.URLs.Board = r.URL + "/api/webhooks/" + id + "/" + hookToken
		hs, err := discordhook.Open(set, discordhook.Options{})
		if err != nil {
			t.Fatal(err)
		}
		b := startBoard(dir, hs.Hook(discordhook.Board), set, w.source(), log)
		r.until(t, n)
		b.end(true)
		b.end(false) // the stop's own, after the clean one
		hs.Close(5 * time.Second)
	}
	run("4242", &boardWorld{on: 1}, 1)
	run("4242", &boardWorld{on: 2}, 3)
	run("4343", &boardWorld{on: 3}, 5)
	want := []string{"POST: **1 player online**", "PATCH 1001: The server is offline.",
		"PATCH 1001: **2 players online**", "PATCH 1001: The server is offline.",
		"POST: **3 players online**", "PATCH 1005: The server is offline."}
	if got := r.got(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("requests:\n%s", strings.Join(got, "\n"))
	}
	b, _ := os.ReadFile(filepath.Join(dir, boardFile))
	if string(b) != `{"webhook":"4343","message":"1005"}`+"\n" {
		t.Errorf("%s: %s", boardFile, b)
	}
	if l := out.String(); strings.Contains(l, hookToken) || !strings.Contains(l, "discord board: message 1005") {
		t.Errorf("the log:\n%s", l)
	}
	var off *discordBoard
	off.end(true)
	if startBoard(dir, nil, set, boardSource{}, log) != nil {
		t.Error("a board without a webhook")
	}
}

// A whole run: the message is posted at the start and says "offline" after a clean stop.
func TestBoardRun(t *testing.T) {
	r := newBoardReceiver(t)
	stop, started, done := make(chan struct{}), make(chan Info, 1), make(chan int, 1)
	go func() {
		done <- Run([]string{"--bind", "127.0.9.73", "--certs", testCerts(t), "--log", t.TempDir(), "--data", t.TempDir(), "--broadcast-file", "",
			"--plain", "off", "--tunnel", "on", "--gateway-port", "0", "--test-discord-local",
			"--discord-webhook-board", r.URL + "/api/webhooks/4242/" + hookToken},
			Hooks{Stop: stop, Quiet: true, Started: func(i Info) { started <- i }, StartFailed: func(error) { started <- Info{} }})
	}()
	if (<-started).Log == "" {
		t.Fatal("dgserver didn't start")
	}
	r.until(t, 1)
	close(stop)
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("dgserver didn't stop")
	}
	if got := r.got(); strings.Join(got, "|") != "POST: **0 players online**|PATCH 1001: The server is offline." {
		t.Errorf("requests: %q", got)
	}
}

// Discord doesn't take it: again after a minute, then later and later, with the state as it is by then.
func TestBoardRetries(t *testing.T) {
	r := newBoardReceiver(t)
	r.fail = http.StatusForbidden
	h, err := discordhook.New(r.URL+"/api/webhooks/1/"+hookToken, discordhook.Options{AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close(time.Second)
	w := &boardWorld{on: 1}
	now := time.Unix(1792600000, 0)
	b := &discordBoard{src: w.source(), hook: h, ref: h.Keep("", nil), now: func() time.Time { return now }}
	settled := func(n int, failed bool) {
		t.Helper()
		r.until(t, n)
		for end := time.Now().Add(5 * time.Second); b.ref.Failed() != failed; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("no answer came through")
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	quiet := func(what string) {
		t.Helper()
		n := len(r.got())
		b.look()
		time.Sleep(20 * time.Millisecond)
		if len(r.got()) != n {
			t.Errorf("%s: sent at once", what)
		}
	}
	b.look()
	settled(1, true)
	quiet("after the failure")
	now = now.Add(59 * time.Second)
	quiet("before the minute is over")
	now = now.Add(time.Second)
	b.look()
	settled(2, true)
	quiet("after the second failure")
	now = now.Add(time.Minute)
	quiet("a minute after the second")
	r.mu.Lock()
	r.fail = 0
	r.mu.Unlock()
	w.set(func() { w.on = 4 })
	now = now.Add(time.Minute)
	b.look()
	settled(3, false)
	if g := r.got(); g[2] != "POST: **4 players online**" {
		t.Errorf("%q", g)
	}
	now = now.Add(time.Hour)
	quiet("nothing new")
	if b.retry != 0 {
		t.Errorf("the wait stays %s", b.retry)
	}
}
