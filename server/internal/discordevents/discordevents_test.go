package discordevents

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/events_answer.json")

const (
	testToken = "MTE5OTk5.tok3n-must-never-be-logged_0123456789abcdefghijklmnopqrstuvwxyz"
	testGuild = "1000000000000000001"
)

var (
	pngBytes  = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{7}, 64)...)
	jpgBytes  = append([]byte("\xff\xd8\xff\xe0"), bytes.Repeat([]byte{8}, 64)...)
	webpBytes = []byte("RIFF\x40\x00\x00\x00WEBPVP8 ............")
	testNow   = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
)

// fakeDiscord is a local stand-in for Discord's API (under /api/v10) and CDN (at the root). No test ever asks Discord.
type fakeDiscord struct {
	srv *httptest.Server

	mu       sync.Mutex
	list     []byte
	status   int         // the API's status (0 = 200)
	apiBody  string      // the API's body when status isn't 200
	apiHead  http.Header // extra headers of the API's answer
	cover    func(w http.ResponseWriter, r *http.Request)
	apiHits  int
	cdnPaths []string
	auth, ua string
	query    string
	cdnAuth  bool
	other    int // requests to any other address (a followed redirect)
}

func newFake(t *testing.T) *fakeDiscord {
	t.Helper()
	list, err := os.ReadFile(filepath.Join("testdata", "scheduled_events.json"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDiscord{list: list}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/api/v10/guilds/"+testGuild+"/scheduled-events":
			f.apiHits++
			f.auth, f.ua, f.query = r.Header.Get("Authorization"), r.Header.Get("User-Agent"), r.URL.RawQuery
			for k, v := range f.apiHead {
				w.Header()[k] = v
			}
			if f.status != 0 && f.status != 200 {
				w.WriteHeader(f.status)
				w.Write([]byte(f.apiBody))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write(f.list)
		case strings.HasPrefix(r.URL.Path, "/guild-events/"):
			f.cdnPaths = append(f.cdnPaths, r.URL.RequestURI())
			if r.Header.Get("Authorization") != "" {
				f.cdnAuth = true
			}
			if f.cover != nil {
				f.cover(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(pngBytes)
		default:
			f.other++
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeDiscord) set(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) logf(format string, a ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, a...))
}

func (l *logLines) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

func (l *logLines) text() string { return strings.Join(l.all(), "\n") }

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// newPoller is a poller against f with a folder, a clock at testNow and a 2 minute poll time.
func newPoller(t *testing.T, f *fakeDiscord, dir string) (*Poller, *logLines, *clock) {
	t.Helper()
	lg, ck := &logLines{}, &clock{t: testNow}
	p, err := New(Settings{Token: " " + testToken + " ", Guild: testGuild, Poll: 2 * time.Minute, AllowLocal: true, LocalBase: f.srv.URL,
		Invite: "https://discord.gg/abc123"}, Options{Dir: dir, Logf: lg.logf, Now: ck.now, UserAgent: "DiscordBot (https://example.org, test)"})
	if err != nil || p == nil {
		t.Fatalf("New: %v, %v", p, err)
	}
	t.Cleanup(p.Close)
	return p, lg, ck
}

func answerOf(t *testing.T, p *Poller) Answer {
	t.Helper()
	a, ok := p.Events().(Answer)
	if !ok {
		t.Fatalf("Events() is %T", p.Events())
	}
	return a
}

func ids(a Answer) string {
	var s []string
	for _, e := range a.Events {
		s = append(s, strings.TrimPrefix(e.ID, "110000000000000000"))
	}
	return strings.Join(s, ",")
}

// A whole round against the fake: the request Discord's documentation asks for, the golden answer (interface 1) for a
// list in Discord's documented shape, the covers loaded once and served, the kept file without anything private.
func TestRoundGolden(t *testing.T) {
	f := newFake(t)
	dir := filepath.Join(t.TempDir(), "discord_events")
	p, lg, _ := newPoller(t, f, dir)
	if a := answerOf(t, p); !a.On || a.Updated != nil || a.Stale || len(a.Events) != 0 {
		t.Errorf("before the first read: %+v", a)
	}
	if wait := p.round(t.Context()); wait != 2*time.Minute {
		t.Errorf("the wait after a good read: %v", wait)
	}
	if f.auth != "Bot "+testToken || f.ua != "DiscordBot (https://example.org, test)" || f.query != "with_user_count=true" || f.apiHits != 1 {
		t.Errorf("the request: auth %q, agent %q, query %q, %d request(s)", f.auth, f.ua, f.query, f.apiHits)
	}
	want := []string{"/guild-events/1100000000000000003/0f1e2d3c4b5a69788796a5b4c3d2e1f0.png?size=1024",
		"/guild-events/1100000000000000002/6d2a1f0c9b8e7d6c5b4a39281706f5e4.png?size=1024"}
	if got := strings.Join(f.cdnPaths, " "); got != want[1]+" "+want[0] || f.cdnAuth || f.other != 0 {
		t.Errorf("the cover requests: %s (the token sent to the CDN: %v, other requests %d)", got, f.cdnAuth, f.other)
	}
	got, err := json.MarshalIndent(p.Events(), "", " ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	golden := filepath.Join("testdata", "events_answer.json")
	if *update {
		os.WriteFile(golden, got, 0o644)
	}
	wantJSON, _ := os.ReadFile(golden)
	if !bytes.Equal(got, bytes.ReplaceAll(wantJSON, []byte("\r\n"), []byte("\n"))) {
		t.Errorf("the answer:\n%s\nwant:\n%s", got, wantJSON)
	}
	// the compact form's key order is the interface's
	one, _ := json.Marshal(answerOf(t, p).Events[0])
	if !strings.HasPrefix(string(one), `{"id":"1100000000000000001","name":"Community game night","text":"","start":"2026-12-23T11:20:00Z","end":null,"live":true,"kind":"voice","place":null,"interested":14,"repeats":false,"cover":null,"link":"https://discord.gg/abc123?event=1100000000000000001"}`) {
		t.Errorf("the first event: %s", one)
	}
	// nothing of the creators, in the answer or in the kept file
	file, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"organiser_login", "The Organiser", "second_login", "80351110224678912", "creator", "8342729096ea", testToken, "channel_id",
		"1200000000000000001"} {
		if bytes.Contains(got, []byte(private)) || bytes.Contains(file, []byte(private)) {
			t.Errorf("%q is in the answer or the kept file", private)
		}
	}
	// the covers: the server's own copies, the picture's kind by its bytes
	body, ctype, hash, ok := p.Cover("1100000000000000002")
	if !ok || !bytes.Equal(body, pngBytes) || ctype != "image/png" || hash != "6d2a1f0c9b8e7d6c5b4a39281706f5e4" {
		t.Errorf("the cover: %v %q %q, %d bytes", ok, ctype, hash, len(body))
	}
	if _, _, _, ok := p.Cover("1100000000000000001"); ok {
		t.Error("a cover for an event without one")
	}
	if _, _, _, ok := p.Cover("../events"); ok {
		t.Error("a cover for a path")
	}
	// a second round asks for the list again and for no cover
	p.round(t.Context())
	if f.apiHits != 2 || len(f.cdnPaths) != 2 {
		t.Errorf("after the second round: %d list requests, %d cover requests", f.apiHits, len(f.cdnPaths))
	}
	if l := lg.all(); len(l) != 1 || l[0] != "discord events: read from Discord: 3 events, 1 live, 2 left out (not readable)" {
		t.Errorf("the log: %q", l)
	}
}

func TestClean(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"plain", "plain"},
		{"  two\r\nlines \t \n\n\n\nthree\rfour\u2028five  ", "two\nlines\n\nthree\nfour\nfive"},
		{"a\x00b\x07c\x1bd\u200be\u202ef\ufeffg\u2060h", "abcdefgh"},
		{"\U0001F468\u200d\U0001F469\u200d\U0001F467 family", "\U0001F468\u200d\U0001F469\u200d\U0001F467 family"},
		{"hi <@80351110224678912>, <@!80351110224678912>, <@&165511591545143296> in <#103735883630395392>", "hi @member, @member, @role in #channel"},
		{"<:mmLol:216154654256398347> <a:b1nzy:392938283556143104> \U0001F600", ":mmLol: :b1nzy: \U0001F600"},
		{"at <t:1798135200> <t:1798135200:t> <t:1798135200:T> <t:1798135200:d> <t:1798135200:D> <t:1798135200:f> <t:1798135200:F> <t:1798135200:R>",
			"at 2026-12-24 18:00 UTC 18:00 UTC 18:00 UTC 2026-12-24 2026-12-24 2026-12-24 18:00 UTC 2026-12-24 18:00 UTC 2026-12-24 18:00 UTC"},
		{"<t:999999999999> <t:-5>", ""},
		{"run </airhorn:816437322781949972> or </perm add user:1> then <id:customize> <id:browse> <id:guide> <id:linked-roles> <id:linked-roles:123> <@$1>",
			"run /airhorn or /perm add user then Channels & Roles Browse Channels Server Guide Linked Roles Linked Roles"},
		{"kept: <b>bold</b> <script> <@notanid> <t:soon> **md** [a](https://example.org) @everyone", "kept: <b>bold</b> <script> <@notanid> <t:soon> **md** [a](https://example.org) @everyone"},
		{"bad \xff utf8", "bad  utf8"},
	} {
		if got := CleanText(c.in); got != c.want {
			t.Errorf("CleanText(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if got := CleanLine(" a\r\nname\twith   <#1> \x00 breaks ", 100); got != "a name with #channel breaks" {
		t.Errorf("CleanLine: %q", got)
	}
	long := strings.Repeat("é", 1200)
	if got := []rune(CleanText(long)); len(got) != 1000 || got[999] != '…' || got[998] != 'é' {
		t.Errorf("a long text: %d characters, ends %q", len(got), string(got[990:]))
	}
	if got := []rune(CleanLine(long, 100)); len(got) != 100 || got[99] != '…' {
		t.Errorf("a long name: %d characters", len(got))
	}
	if got := CleanText(strings.Repeat("é", 1000)); len([]rune(got)) != 1000 || strings.HasSuffix(got, "…") {
		t.Errorf("a text of exactly 1000 characters is cut")
	}
}

func TestDecode(t *testing.T) {
	if _, _, err := decode([]byte(`{"message":"no list"}`), testGuild); err == nil {
		t.Error("an object is taken for a list")
	}
	if ev, skipped, err := decode([]byte(`[]`), testGuild); err != nil || ev == nil || len(ev) != 0 || skipped != 0 {
		t.Errorf("an empty list: %v %d %v", ev, skipped, err)
	}
	const ok = `{"id":"5","name":"\u0000","scheduled_start_time":"2026-12-24T18:00:00Z","scheduled_end_time":"2026-12-24T17:00:00Z","status":1,"entity_type":2,"user_count":-3,"image":"../x"}`
	ev, skipped, err := decode([]byte(`[`+ok+`,`+ok+`,7,{"id":"x","status":1,"entity_type":2,"scheduled_start_time":"2026-12-24T18:00:00Z"},
		{"id":"6","status":1,"entity_type":2,"scheduled_start_time":"tomorrow"},{"id":"7","status":"1"}]`), testGuild)
	if err != nil || len(ev) != 1 || skipped != 5 {
		t.Fatalf("decode: %+v, %d skipped, %v", ev, skipped, err)
	}
	// an empty name has a stand-in, an end before the start is none, a bad count and a bad hash are dropped; no
	// user_count is null, never 0
	if e := ev[0]; e.Name != "Event" || e.End != nil || e.Interested != nil || e.Image != "" || e.Place != "" || e.Repeats || e.Live {
		t.Errorf("the event: %+v", e)
	}
	// more than 200 events: the rest is not read
	many := "[" + strings.TrimSuffix(strings.Repeat(`{"id":"1","status":1,"entity_type":2,"scheduled_start_time":"2026-12-24T18:00:00Z"},`, 250), ",") + "]"
	if ev, skipped, _ := decode([]byte(many), testGuild); len(ev) != 1 || skipped != 50+199 {
		t.Errorf("250 events: %d kept, %d skipped", len(ev), skipped)
	}
}

// The drop-out rule at serving time, and the order and the limit of the list.
func TestDropOut(t *testing.T) {
	at := func(h float64) time.Time { return testNow.Add(time.Duration(h * float64(time.Hour))) }
	end := func(h float64) *time.Time { v := at(h); return &v }
	for _, c := range []struct {
		name         string
		e            event
		fresh, stale bool
	}{
		{"upcoming", event{Start: at(5)}, true, true},
		{"upcoming with an end", event{Start: at(5), End: end(7)}, true, true},
		{"not started, 2 h late, no end", event{Start: at(-2)}, true, true},
		{"not started, over the grace time", event{Start: at(-3.01)}, false, false},
		{"not started, its end passed", event{Start: at(-2), End: end(-0.5)}, false, false},
		{"not started, its end ahead", event{Start: at(-5), End: end(1)}, true, true},
		{"live, no end, within the grace time", event{Live: true, Start: at(-1)}, true, true},
		{"live, no end, over the grace time", event{Live: true, Start: at(-8)}, true, false},
		{"live, its end passed", event{Live: true, Start: at(-4), End: end(-1)}, true, false},
		{"live, its end ahead", event{Live: true, Start: at(-4), End: end(1)}, true, true},
	} {
		if got := shown(c.e, testNow, false); got != c.fresh {
			t.Errorf("%s, a fresh list: shown %v", c.name, got)
		}
		if got := shown(c.e, testNow, true); got != c.stale {
			t.Errorf("%s, a stale list: shown %v", c.name, got)
		}
	}

	// through the answer: 30 events, the live ones first, then by start, at most 25; the ended ones gone
	var list []map[string]any
	for i := 0; i < 30; i++ {
		e := map[string]any{"id": fmt.Sprint(100 + i), "name": fmt.Sprint("e", i), "status": 1, "entity_type": 2,
			"scheduled_start_time": at(float64(40 - i)).Format(time.RFC3339), "scheduled_end_time": nil}
		switch i {
		case 3, 17:
			e["status"] = 2
			e["scheduled_start_time"] = at(float64(3 - i - 1)).Format(time.RFC3339) // live for 1 hour and for 15 hours
		case 5:
			e["scheduled_start_time"] = at(-10).Format(time.RFC3339) // never started
		}
		list = append(list, e)
	}
	body, _ := json.Marshal(list)
	f := newFake(t)
	f.list = body
	p, _, ck := newPoller(t, f, "")
	p.round(t.Context())
	a := answerOf(t, p)
	if len(a.Events) != MaxEvents || a.Events[0].ID != "117" || a.Events[1].ID != "103" || a.Events[2].ID != "129" || a.Events[24].ID != "106" || a.Stale {
		t.Errorf("the list: %d events, %s", len(a.Events), ids(a))
	}
	for _, e := range a.Events {
		if e.ID == "105" || e.Live != (e.ID == "117" || e.ID == "103") {
			t.Errorf("event %s: live %v", e.ID, e.Live)
		}
	}
	// Discord silent for longer than three poll times: the list is stale, and the live event of 15 hours ago goes by
	// its times
	f.set(func() { f.status = 500 })
	p.round(t.Context())
	if a := answerOf(t, p); a.Stale || a.Events[0].ID != "117" {
		t.Errorf("one failed read: stale %v, first %s", a.Stale, a.Events[0].ID)
	}
	ck.add(6*time.Minute + time.Second)
	if a := answerOf(t, p); !a.Stale || a.Events[0].ID != "103" || !a.Events[0].Live || *a.Updated != "2026-12-23T12:00:00Z" {
		t.Errorf("a stale list: stale %v, first %s, updated %v", a.Stale, a.Events[0].ID, *a.Updated)
	}
	ck.add(5 * 24 * time.Hour)
	if a := answerOf(t, p); !a.Stale || len(a.Events) != 0 || a.Events == nil {
		t.Errorf("days later every event has ended: %s", ids(a))
	}
}

func TestSettings(t *testing.T) {
	ok := Settings{Token: testToken, Guild: testGuild, Poll: DefaultPoll}
	with := func(fn func(*Settings)) Settings { s := ok; fn(&s); return s }
	for _, c := range []struct {
		s    Settings
		want string // the error's start ("" = none)
	}{
		{Settings{}, ""},
		{Settings{Poll: time.Second}, ""}, // off: the poll time is not looked at
		{ok, ""},
		{with(func(s *Settings) { s.Poll = 0 }), ""},
		{with(func(s *Settings) { s.Poll = 30 * time.Second }), ""},
		{with(func(s *Settings) { s.Poll = 29 * time.Second }), "discord-events-poll: at least 30s"},
		{with(func(s *Settings) { s.Guild = "" }), "discord-events-guild: missing"},
		{with(func(s *Settings) { s.Token = " " }), "discord-bot-token: missing"},
		{with(func(s *Settings) { s.Guild = "my server" }), "discord-events-guild: a Discord server's id is digits only"},
		{with(func(s *Settings) { s.Guild = "123456789012345678901" }), "discord-events-guild:"},
		{with(func(s *Settings) { s.Token = "Bot " + testToken }), "discord-bot-token: leave out"},
		{with(func(s *Settings) { s.Token = "https://discord.com/api/webhooks/1/" + testToken }), "discord-bot-token: not a bot token"},
		{with(func(s *Settings) { s.Token = "two words" }), "discord-bot-token: not a bot token"},
		{with(func(s *Settings) { s.LocalBase = "http://127.0.0.1:8099" }), "test-discord-events-base: only with --test-discord-local"},
		{Settings{LocalBase: "http://127.0.0.1:8099"}, "test-discord-events-base: only with --test-discord-local"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase, s.Poll = true, "http://127.0.0.1:8099", time.Second }), ""},
		{with(func(s *Settings) { s.AllowLocal, s.Poll = true, time.Second }), "discord-events-poll: at least 30s"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://127.0.0.1:8099/" }), ""},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "https://127.0.0.1:8099" }), "test-discord-events-base: only http://127.x.x.x:<port>"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://127.0.0.1" }), "test-discord-events-base:"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://localhost:8099" }), "test-discord-events-base:"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://192.168.1.5:8099" }), "test-discord-events-base:"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://example.org:80" }), "test-discord-events-base:"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://127.0.0.1:8099/api?x=1" }), "test-discord-events-base:"},
		{with(func(s *Settings) { s.AllowLocal, s.LocalBase = true, "http://user@127.0.0.1:8099" }), "test-discord-events-base:"},
	} {
		err := c.s.Check()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%+v: %v", c.s, err)
		case c.want != "" && (err == nil || !strings.HasPrefix(err.Error(), c.want)):
			t.Errorf("guild %q, base %q, poll %v: error %v, want %q…", c.s.Guild, c.s.LocalBase, c.s.Poll, err, c.want)
		}
		if err != nil && (strings.Contains(err.Error(), testToken) || strings.Contains(err.Error(), "tok3n")) {
			t.Errorf("the token is in the error: %v", err)
		}
		if p, err2 := New(c.s, Options{}); (err2 == nil) != (err == nil) || (p != nil) != (err == nil && c.s.On()) {
			t.Errorf("New(%q, %q): %v, %v", c.s.Guild, c.s.LocalBase, p, err2)
		}
	}

	// without the test aid the requests can go nowhere but to Discord, whatever LocalBase holds
	s := with(func(s *Settings) { s.LocalBase = "http://127.0.0.1:8099" })
	if got := s.listURL(); got != "https://discord.com/api/v10/guilds/1000000000000000001/scheduled-events?with_user_count=true" {
		t.Errorf("the list's address: %s", got)
	}
	if got := s.coverURL("5", "abc"); got != "https://cdn.discordapp.com/guild-events/5/abc.png?size=1024" {
		t.Errorf("a cover's address: %s", got)
	}

	// the links
	if got := ok.link("5"); got != "https://discord.com/events/1000000000000000001/5" {
		t.Errorf("a link without an invite: %s", got)
	}
	for _, inv := range []string{"https://discord.gg/abc-123", " https://discord.com/invite/abc-123 "} {
		if got := with(func(s *Settings) { s.Invite = inv }).link("5"); got != "https://discord.gg/abc-123?event=5" {
			t.Errorf("a link with the invite %q: %s", inv, got)
		}
	}
	if got := with(func(s *Settings) { s.Invite = "https://example.org/abc" }).link("5"); !strings.HasPrefix(got, "https://discord.com/events/") {
		t.Errorf("a link with another address as the invite: %s", got)
	}

	// the start-up line: the server id, never the token
	for s, want := range map[*Settings]string{
		{}:  "off (no --discord-bot-token with --discord-events-guild)",
		&ok: "server id 1000000000000000001 read every 2m0s with the bot token (not shown); links to discord.com/events (members only: set --discord-invite to the server's own invite)",
		{Token: testToken, Guild: testGuild, Invite: "https://discord.gg/abc123", AllowLocal: true, LocalBase: "http://127.0.0.1:8099", Poll: 2 * time.Second}: "server id 1000000000000000001 read every 2s with the bot token (not shown), local test API 127.0.0.1:8099; links by the server's invite",
	} {
		if got := s.Describe(); got != want || strings.Contains(got, "tok3n") {
			t.Errorf("Describe:\n got %s\nwant %s", got, want)
		}
	}
}

// Discord's refusals and failures: the last list stays, the waits back off, a 429's wait is obeyed, one log line per
// change of state, never the token.
func TestFailures(t *testing.T) {
	f := newFake(t)
	p, lg, ck := newPoller(t, f, t.TempDir())
	p.round(t.Context())
	if got := ids(answerOf(t, p)); got != "1,2,3" {
		t.Fatalf("the list: %s", got)
	}
	step := func(name string, status int, body string, head http.Header, wantWait time.Duration, wantLog string) {
		t.Helper()
		f.set(func() { f.status, f.apiBody, f.apiHead = status, body, head })
		before := len(lg.all())
		wait := p.round(t.Context())
		if wait != wantWait {
			t.Errorf("%s: wait %v, want %v", name, wait, wantWait)
		}
		lines := lg.all()[before:]
		if wantLog == "" && len(lines) != 0 || wantLog != "" && (len(lines) != 1 || !strings.Contains(lines[0], wantLog)) {
			t.Errorf("%s: log %q, want %q", name, lines, wantLog)
		}
		if a := answerOf(t, p); ids(a) != "1,2,3" || *a.Updated != "2026-12-23T12:00:00Z" {
			t.Errorf("%s: the list is %s, updated %s", name, ids(a), *a.Updated)
		}
	}
	step("401", 401, `{"message":"401: Unauthorized","code":0}`, nil, 2*time.Minute,
		"discord events: FAILED: Discord refuses the bot token (401): check discord_bot_token; the last list (3 events) stays, next try in 2m0s")
	step("401 again", 401, "", nil, 4*time.Minute, "")
	step("403", 403, "", nil, 8*time.Minute, "the bot may not read this Discord server's events (403)")
	step("404", 404, `{"message":"Unknown Guild","code":10004}`, nil, 16*time.Minute, "Discord knows no such server for this bot (404)")
	step("500", 500, "upstream", nil, 30*time.Minute, "Discord has a problem (500)")
	step("503", 503, "", nil, 30*time.Minute, "")
	step("302", 302, "", http.Header{"Location": {f.srv.URL + "/elsewhere"}}, 30*time.Minute, "Discord answered 302")
	f.set(func() { f.status, f.list = 0, []byte(`{"message":"hello"}`) })
	if wait := p.round(t.Context()); wait != 30*time.Minute || !strings.Contains(lg.text(), "FAILED: an answer that is no list of events") {
		t.Errorf("no list: wait %v\n%s", wait, lg.text())
	}
	if f.other != 0 {
		t.Error("a redirect was followed")
	}
	// a 429: the body's retry_after, longer than the back-off; then the header's; a short one never shortens the wait
	step("429 body", 429, `{"message":"You are being rate limited.","retry_after":2400.5,"global":false}`, http.Header{"Retry-After": {"2401"}},
		2400500*time.Millisecond, "Discord's rate limit (429, wait 40m1s)")
	step("429 header", 429, `rate limited`, http.Header{"Retry-After": {"1900"}}, 1900*time.Second, "")
	step("429 short", 429, `{"retry_after":0.25}`, nil, 30*time.Minute, "")
	step("429 huge", 429, `{"retry_after":1e12}`, nil, time.Hour, "")

	// Discord answers again: one line, the wait back at the poll time
	list, _ := os.ReadFile(filepath.Join("testdata", "scheduled_events.json"))
	f.set(func() { f.status, f.list, f.apiHead = 0, list, nil })
	ck.add(time.Hour)
	if wait := p.round(t.Context()); wait != 2*time.Minute {
		t.Errorf("after the recovery: wait %v", wait)
	}
	if l := lg.all(); l[len(l)-1] != "discord events: works again: 3 events, 1 live, 2 left out (not readable)" {
		t.Errorf("the recovery's line: %q", l[len(l)-1])
	}
	if a := answerOf(t, p); *a.Updated != "2026-12-23T13:00:00Z" || a.Stale {
		t.Errorf("after the recovery: %+v", a)
	}
	// the bucket's headers: no request left → the next one waits for the reset
	f.set(func() { f.apiHead = http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset-After": {"200.5"}} })
	if wait := p.round(t.Context()); wait != 200500*time.Millisecond {
		t.Errorf("an empty bucket: wait %v", wait)
	}
	f.set(func() { f.apiHead = http.Header{"X-Ratelimit-Remaining": {"3"}, "X-Ratelimit-Reset-After": {"200.5"}} })
	if wait := p.round(t.Context()); wait != 2*time.Minute {
		t.Errorf("a bucket with requests left: wait %v", wait)
	}
	// no answer at all
	f.srv.Close()
	if wait := p.round(t.Context()); wait != 2*time.Minute || !strings.Contains(lg.text(), "FAILED: no answer from Discord (") {
		t.Errorf("no server: wait %v\n%s", wait, lg.text())
	}
	if text := lg.text(); strings.Contains(text, "tok3n") || strings.Contains(text, "/guilds/") {
		t.Errorf("the token or the request's address is in the log:\n%s", text)
	}

	// never an answer: stale from the first failed read, updated null
	f2 := newFake(t)
	f2.status = 401
	p2, _, _ := newPoller(t, f2, "")
	if a := answerOf(t, p2); a.Stale || a.Updated != nil {
		t.Errorf("before the first read: %+v", a)
	}
	p2.round(t.Context())
	if a := answerOf(t, p2); !a.On || !a.Stale || a.Updated != nil || len(a.Events) != 0 {
		t.Errorf("after a first failed read: %+v", a)
	}
}

func TestBackoff(t *testing.T) {
	for n, want := range map[int]time.Duration{1: 2 * time.Minute, 2: 4 * time.Minute, 4: 16 * time.Minute, 5: 30 * time.Minute, 60: 30 * time.Minute} {
		if got := backoff(2*time.Minute, n); got != want {
			t.Errorf("failure %d: %v, want %v", n, got, want)
		}
	}
	if got := backoff(time.Hour, 3); got != time.Hour {
		t.Errorf("a poll time over the cap: %v", got)
	}
}

// The kept file: a restart shows the last list before (and without) Discord's answer, its covers too; ended events
// drop out even then; another server's file is not used.
func TestKeptFile(t *testing.T) {
	f := newFake(t)
	dir := t.TempDir()
	p, _, _ := newPoller(t, f, dir)
	p.round(t.Context())
	want, _ := json.Marshal(p.Events())
	p.Close()

	f.set(func() { f.status = 503 })
	p2, lg, ck := newPoller(t, f, dir)
	if got, _ := json.Marshal(p2.Events()); !bytes.Equal(got, want) {
		t.Errorf("after a restart:\n%s\nwant\n%s", got, want)
	}
	if _, _, _, ok := p2.Cover("1100000000000000003"); !ok {
		t.Error("the kept cover is gone after a restart")
	}
	if l := lg.all(); len(l) != 1 || l[0] != "discord events: the kept list of 3 events (read 2026-12-23T12:00:00Z) shows until Discord answers" {
		t.Errorf("the log: %q", l)
	}
	hits := len(f.cdnPaths)
	p2.round(t.Context())
	if got, _ := json.Marshal(p2.Events()); !bytes.Equal(got, want) || len(f.cdnPaths) != hits {
		t.Errorf("after a failed read the kept list changed, or covers were asked for (%d)", len(f.cdnPaths)-hits)
	}
	ck.add(30 * time.Hour) // 2026-12-24 18:00: the game night's grace time is over, the tournament has not ended
	if a := answerOf(t, p2); !a.Stale || ids(a) != "2,3" {
		t.Errorf("30 hours later: stale %v, %s", a.Stale, ids(a))
	}
	ck.add(4 * time.Hour) // the tournament's end
	if a := answerOf(t, p2); ids(a) != "3" {
		t.Errorf("after the tournament's end: %s", ids(a))
	}

	// a restart long after: stale at once
	lg3, ck3 := &logLines{}, &clock{t: testNow.Add(7 * time.Minute)}
	s := Settings{Token: testToken, Guild: testGuild, AllowLocal: true, LocalBase: f.srv.URL}
	p3, err := New(s, Options{Dir: dir, Logf: lg3.logf, Now: ck3.now})
	if err != nil {
		t.Fatal(err)
	}
	if a := answerOf(t, p3); !a.Stale || ids(a) != "1,2,3" {
		t.Errorf("a restart after 7 minutes: stale %v, %s", a.Stale, ids(a))
	}
	// another Discord server, a broken file, no file: nothing kept
	s.Guild = "42"
	if p4, _ := New(s, Options{Dir: dir}); len(answerOf(t, p4).Events) != 0 || answerOf(t, p4).Updated != nil {
		t.Error("another server's kept list is shown")
	}
	s.Guild = testGuild
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"v":1,"guild":"1000000000000000001","updated":"2026-12-23T12:00:00Z","events":[{"id":"../x"`), 0o644)
	if p5, err := New(s, Options{Dir: dir}); err != nil || len(answerOf(t, p5).Events) != 0 {
		t.Errorf("a broken file: %v", err)
	}
	os.WriteFile(filepath.Join(dir, FileName), []byte(`{"v":2,"guild":"1000000000000000001","updated":"2026-12-23T12:00:00Z","events":[{"id":"5","name":"x","start":"2026-12-25T12:00:00Z"}]}`), 0o644)
	if p6, _ := New(s, Options{Dir: dir}); len(answerOf(t, p6).Events) != 0 {
		t.Error("a file of another version is used")
	}
	// a kept cover whose file is gone is loaded again
	os.Remove(filepath.Join(dir, FileName))
	f.set(func() { f.status = 0 })
	p7, _, _ := newPoller(t, f, dir)
	p7.round(t.Context())
	p7.Close()
	os.Remove(filepath.Join(dir, "1100000000000000003_0f1e2d3c4b5a69788796a5b4c3d2e1f0.png"))
	hits = len(f.cdnPaths)
	p8, _, _ := newPoller(t, f, dir)
	if a := answerOf(t, p8); a.Events[2].Cover != nil || a.Events[1].Cover == nil {
		t.Errorf("a cover without its file: %v %v", a.Events[2].Cover, a.Events[1].Cover)
	}
	p8.round(t.Context())
	if a := answerOf(t, p8); a.Events[2].Cover == nil || len(f.cdnPaths) != hits+1 {
		t.Errorf("the missing cover was not loaded again (%d requests)", len(f.cdnPaths)-hits)
	}
}

// The covers' checks: the size cap, the picture's kind by its first bytes, no redirect; a refused cover gives
// "cover": null and is not asked for again; a failure of the CDN is tried again; old files go, foreign files stay.
func TestCovers(t *testing.T) {
	const withCover = `[{"id":"7","name":"e","status":1,"entity_type":2,"scheduled_start_time":"2026-12-25T18:00:00Z","image":"%s"}]`
	type result struct {
		cover bool
		ctype string
		again bool   // asked for again in the next round
		log   string // a part of the one log line ("" = none)
	}
	big := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, MaxCover)...)
	for name, c := range map[string]struct {
		serve func(w http.ResponseWriter, r *http.Request)
		want  result
	}{
		"png": {func(w http.ResponseWriter, r *http.Request) { w.Write(pngBytes) }, result{cover: true, ctype: "image/png"}},
		"jpeg": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write(jpgBytes)
		}, result{cover: true, ctype: "image/jpeg"}},
		"webp":            {func(w http.ResponseWriter, r *http.Request) { w.Write(webpBytes) }, result{cover: true, ctype: "image/webp"}},
		"exactly the cap": {func(w http.ResponseWriter, r *http.Request) { w.Write(big[:MaxCover]) }, result{cover: true, ctype: "image/png"}},
		"too big, with its length": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(big)))
			w.Write(big[:64]) // the length alone refuses it: the rest is never read
		},
			result{log: "the cover of event 7 is not shown: larger than 4 MB"}},
		"too big, without a length": {func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush()
			w.Write(big)
		}, result{log: "the cover of event 7 is not shown: larger than 4 MB"}},
		"a web page called a picture": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("<!doctype html><script>alert(1)</script>"))
		}, result{log: "neither a PNG, a JPEG nor a WebP picture"}},
		"a GIF": {func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("GIF89a..........")) }, result{log: "neither a PNG"}},
		"an SVG": {func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
		}, result{log: "neither a PNG"}},
		"empty": {func(w http.ResponseWriter, r *http.Request) {}, result{log: "neither a PNG"}},
		"404":   {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }, result{log: "Discord's CDN answered 404"}},
		"a redirect": {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere.png", http.StatusFound) },
			result{log: "Discord's CDN answered 302"}},
		"500": {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }, result{again: true, log: "covers: Discord's CDN answered 500; tried again with the next read"}},
		"429": {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }, result{again: true, log: "covers: Discord's CDN answered 429"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.list, f.cover = []byte(fmt.Sprintf(withCover, "abc123")), c.serve
			dir := t.TempDir()
			p, lg, _ := newPoller(t, f, dir)
			p.round(t.Context())
			a := answerOf(t, p)
			body, ctype, hash, ok := p.Cover("7")
			if ok != c.want.cover || ctype != c.want.ctype || (a.Events[0].Cover != nil) != c.want.cover {
				t.Fatalf("cover %v (%q, %d bytes), in the list %v", ok, ctype, len(body), a.Events[0].Cover)
			}
			if ok && (*a.Events[0].Cover != "/api/site/events/7/cover?h=abc123" || hash != "abc123" || sniff(body) == "") {
				t.Errorf("the cover's address %s, hash %s", *a.Events[0].Cover, hash)
			}
			lines := lg.all()[1:] // after "read from Discord"
			if c.want.log == "" && len(lines) != 0 || c.want.log != "" && (len(lines) != 1 || !strings.Contains(lines[0], c.want.log)) {
				t.Errorf("the log: %q", lines)
			}
			p.round(t.Context())
			if again := len(f.cdnPaths) == 2; again != c.want.again || f.other != 0 || len(lg.all()) != 1+len(lines) {
				t.Errorf("%d cover requests after two rounds, %d other requests, log %q", len(f.cdnPaths), f.other, lg.all())
			}
			if f.cdnAuth {
				t.Error("the token went to the CDN")
			}
			entries, _ := os.ReadDir(dir)
			if wantFiles := map[bool]int{true: 2, false: 1}[c.want.cover]; len(entries) != wantFiles {
				t.Errorf("%d files in the folder, want %d", len(entries), wantFiles)
			}
		})
	}

	// a changed cover is loaded under its new hash and the old file goes; an event that is gone takes its file along;
	// files that are not this package's stay
	f := newFake(t)
	f.list = []byte(fmt.Sprintf(withCover, "abc123"))
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("mine"), 0o644)
	os.WriteFile(filepath.Join(dir, "holiday.png"), pngBytes, 0o644)
	os.WriteFile(filepath.Join(dir, "9_old0.jpg.tmp"), []byte("half a file"), 0o644)
	p, _, _ := newPoller(t, f, dir)
	p.round(t.Context())
	names := func() string {
		entries, _ := os.ReadDir(dir)
		var s []string
		for _, e := range entries {
			s = append(s, e.Name())
		}
		return strings.Join(s, " ")
	}
	if got := names(); got != "7_abc123.png events.json holiday.png notes.txt" {
		t.Errorf("the folder: %s", got)
	}
	f.set(func() {
		f.list, f.cover = []byte(fmt.Sprintf(withCover, "def456")), func(w http.ResponseWriter, r *http.Request) { w.Write(jpgBytes) }
	})
	p.round(t.Context())
	if got := names(); got != "7_def456.jpg events.json holiday.png notes.txt" {
		t.Errorf("the folder after the cover changed: %s", got)
	}
	if a := answerOf(t, p); *a.Events[0].Cover != "/api/site/events/7/cover?h=def456" {
		t.Errorf("the cover's address: %s", *a.Events[0].Cover)
	}
	if body, ctype, _, ok := p.Cover("7"); !ok || ctype != "image/jpeg" || !bytes.Equal(body, jpgBytes) {
		t.Errorf("the new cover: %v %s", ok, ctype)
	}
	f.set(func() { f.list = []byte(`[]`) })
	p.round(t.Context())
	if got := names(); got != "events.json holiday.png notes.txt" {
		t.Errorf("the folder after the event went: %s", got)
	}
	if _, _, _, ok := p.Cover("7"); ok {
		t.Error("a cover of an event that is gone")
	}

	// without a folder: no cover is asked for and none shown
	f = newFake(t)
	p, _, _ = newPoller(t, f, "")
	p.round(t.Context())
	if a := answerOf(t, p); len(f.cdnPaths) != 0 || a.Events[1].Cover != nil {
		t.Errorf("without a folder: %d cover requests, cover %v", len(f.cdnPaths), a.Events[1].Cover)
	}
}

// The goroutine: Start reads at once and again after the poll time; Close ends it; a nil poller is "off".
func TestStartClose(t *testing.T) {
	f := newFake(t)
	lg := &logLines{}
	p, err := New(Settings{Token: testToken, Guild: testGuild, Poll: time.Second, AllowLocal: true, LocalBase: f.srv.URL}, Options{Logf: lg.logf})
	if err != nil {
		t.Fatal(err)
	}
	p.Start()
	p.Start()
	deadline := time.Now().Add(10 * time.Second)
	for {
		f.mu.Lock()
		hits := f.apiHits
		f.mu.Unlock()
		if hits >= 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d reads in 10 s", hits)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if a := answerOf(t, p); len(a.Events) == 0 || a.Updated == nil {
		t.Errorf("the list: %+v", a)
	}
	done := make(chan struct{})
	go func() { p.Close(); p.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close hangs")
	}
	f.mu.Lock()
	hits := f.apiHits
	f.mu.Unlock()
	time.Sleep(1200 * time.Millisecond)
	f.mu.Lock()
	if f.apiHits != hits {
		t.Error("a read after Close")
	}
	f.mu.Unlock()

	// closed before it started: never starts
	p2, _ := New(Settings{Token: testToken, Guild: testGuild, Poll: time.Second, AllowLocal: true, LocalBase: f.srv.URL}, Options{})
	p2.Close()
	p2.Start()

	var none *Poller
	none.Start()
	none.Close()
	if b, _ := json.Marshal(none.Events()); string(b) != `{"v":1,"on":false,"updated":null,"stale":false,"events":[]}` {
		t.Errorf("a nil poller's list: %s", b)
	}
	if _, _, _, ok := none.Cover("5"); ok {
		t.Error("a nil poller's cover")
	}
}
