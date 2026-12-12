package site

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
)

// fakePublic is PublicData that records what it was asked and answers small maps (or err).
type fakePublic struct {
	mu    sync.Mutex
	calls []string
	games []GamesQuery
	lbs   []LeaderboardQuery
	ids   []int64
	err   error
}

func (p *fakePublic) note(c string) {
	p.mu.Lock()
	p.calls = append(p.calls, c)
	p.mu.Unlock()
}

func (p *fakePublic) Home() any { p.note("home"); return map[string]any{"version": 1, "home": true} }

func (p *fakePublic) Games(q GamesQuery) (any, error) {
	p.note("games")
	p.mu.Lock()
	p.games = append(p.games, q)
	p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	return map[string]any{"version": 1, "matches": []any{}}, nil
}

func (p *fakePublic) Game(id int64) (any, error) {
	p.note("game")
	p.mu.Lock()
	p.ids = append(p.ids, id)
	p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	return map[string]any{"version": 1, "match": map[string]any{"id": id}}, nil
}

func (p *fakePublic) Leaderboard(q LeaderboardQuery) (any, error) {
	p.note("leaderboard")
	p.mu.Lock()
	p.lbs = append(p.lbs, q)
	p.mu.Unlock()
	if p.err != nil {
		return nil, p.err
	}
	return map[string]any{"version": 1, "rows": []any{}}, nil
}

func (p *fakePublic) count(c string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, x := range p.calls {
		if x == c {
			n++
		}
	}
	return n
}

// clock is a test's movable Now.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func siteFixture(t *testing.T, p PublicData, mut func(*Config)) (*fixture, *clock) {
	t.Helper()
	clk := &clock{t: t0}
	f := newFixture(t, accounts.Open, func(c *Config) {
		c.Now = clk.now
		if p != nil {
			c.Public = p
		}
		if mut != nil {
			mut(c)
		}
	})
	return f, clk
}

// wantJSONError checks a refusal: the status, {"error": text} with nothing else, no-store.
func wantJSONError(t *testing.T, what string, code int, body string, hdr http.Header, wantCode int, wantText string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("%s: status %d, want %d (%s)", what, code, wantCode, body)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil || len(m) != 1 {
		t.Errorf("%s: body %q is not {\"error\": ...}", what, body)
	}
	if got, _ := m["error"].(string); wantText != "" && !strings.Contains(got, wantText) {
		t.Errorf("%s: error %q, want it to say %q", what, got, wantText)
	}
	if hdr.Get("Cache-Control") != "no-store" || !strings.HasPrefix(hdr.Get("Content-Type"), "application/json") {
		t.Errorf("%s: headers %v", what, hdr)
	}
}

// Every endpoint answers JSON with its own public cache time; status is /status.json's fields; the site's security
// headers stay.
func TestSiteDataEndpoints(t *testing.T) {
	p := &fakePublic{}
	f, _ := siteFixture(t, p, nil)
	for _, c := range []struct{ path, name, want string }{
		{"/api/site/home", "home", `"home":true`},
		{"/api/site/games", "games", `"matches":[]`},
		{"/api/site/games/7", "games/{id}", `"id":7`},
		{"/api/site/leaderboard", "leaderboard", `"rows":[]`},
		{"/api/site/download", "download", `"available":false`},
		{"/api/site/status", "status", `"playersOnline":2,"matchesRunning":1,"version":"test","signup":"open"`},
	} {
		code, body, hdr := f.get(f.c, c.path)
		if code != 200 || !strings.Contains(body, c.want) {
			t.Errorf("%s: %d %s, want %s", c.path, code, body, c.want)
		}
		want := fmt.Sprintf("public, max-age=%d", int(SiteMaxAge[c.name]/time.Second))
		if got := hdr.Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control %q, want %q", c.path, got, want)
		}
		if a := SiteMaxAge[c.name]; a < 2*time.Second || a > 10*time.Second {
			t.Errorf("%s: max-age %v outside 2-10 s", c.name, a)
		}
		if hdr.Get("Content-Type") != "application/json; charset=utf-8" || hdr.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(hdr.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: headers %v", c.path, hdr)
		}
		if !json.Valid([]byte(body)) {
			t.Errorf("%s: not JSON: %s", c.path, body)
		}
	}
	// status has /status.json's fields, the same values
	_, a, _ := f.get(f.c, "/api/site/status")
	_, b, _ := f.get(f.c, "/status.json")
	if a != b {
		t.Errorf("status %s, /status.json %s", a, b)
	}
	// HEAD answers too
	res, err := f.c.Head(f.srv.URL + "/api/site/home")
	if err != nil || res.StatusCode != 200 {
		t.Errorf("HEAD: %v %v", res, err)
	}
	if !strings.Contains(f.logText(), "GET /api/site/games/7 -> 200") {
		t.Errorf("log:\n%s", f.logText())
	}
}

// The parameters: defaults, values as PublicData gets them, and every refusal as {"error"} with no-store.
func TestSiteDataParams(t *testing.T) {
	p := &fakePublic{}
	f, _ := siteFixture(t, p, nil)
	f.get(f.c, "/api/site/games")
	f.get(f.c, "/api/site/games?before=5&n=7&type=Draft&player=%20Bravo%20")
	f.get(f.c, "/api/site/games?n=50")
	f.get(f.c, "/api/site/leaderboard")
	f.get(f.c, "/api/site/leaderboard?type=CUSTOM&n=200&q=br")
	f.get(f.c, "/api/site/games/123456789012")
	wantGames := []GamesQuery{{N: 20}, {Before: 5, N: 7, Type: "draft", Player: "Bravo"}, {N: 50}}
	wantLB := []LeaderboardQuery{{N: 50}, {Type: "custom", N: 200, Q: "br"}}
	if fmt.Sprint(p.games) != fmt.Sprint(wantGames) || fmt.Sprint(p.lbs) != fmt.Sprint(wantLB) ||
		fmt.Sprint(p.ids) != "[123456789012]" {
		t.Errorf("asked games %+v, leaderboard %+v, game %v", p.games, p.lbs, p.ids)
	}
	long := strings.Repeat("x", 65)
	for _, c := range []struct{ path, text string }{
		{"/api/site/games?before=-1", "before must be a match id"},
		{"/api/site/games?before=x", "before must be a match id"},
		{"/api/site/games?n=0", "n must be a number from 1 to 50"},
		{"/api/site/games?n=51", "n must be a number from 1 to 50"},
		{"/api/site/games?n=abc", "n must be"},
		{"/api/site/games?me=Alpha", `unknown parameter "me"`},
		{"/api/site/games?n=1&n=2", "more than once"},
		{"/api/site/games?player=" + long, "player is too long"},
		{"/api/site/games?player=%zz", "the query can't be read"},
		{"/api/site/home?x=1", `unknown parameter "x"`},
		{"/api/site/status?nocache=1", "unknown parameter"},
		{"/api/site/leaderboard?n=201", "n must be a number from 1 to 200"},
		{"/api/site/leaderboard?q=" + long, "q is too long"},
		{"/api/site/leaderboard?player=a", "unknown parameter"},
		{"/api/site/games/abc", "the id must be a match id"},
		{"/api/site/games/0", "the id must be a match id"},
		{"/api/site/games/-3", "the id must be a match id"},
		{"/api/site/games/99999999999999999999", "the id must be a match id"},
		{"/api/site/games/1?n=2", "unknown parameter"},
	} {
		code, body, hdr := f.get(f.c, c.path)
		wantJSONError(t, c.path, code, body, hdr, 400, c.text)
	}
	if n := len(p.games) + len(p.lbs) + len(p.ids); n != 6 {
		t.Errorf("PublicData asked %d times, want only the 6 good requests", n)
	}
	// a refusal's log line has its text
	if !strings.Contains(f.logText(), `GET /api/site/games -> 400: refused: unknown parameter "me"`) {
		t.Errorf("log:\n%s", f.logText())
	}
}

// PublicData's own refusals keep their status and text; another error is a 500 with a generic text (logged).
func TestSiteDataErrors(t *testing.T) {
	p := &fakePublic{err: NotFound("no such match")}
	f, _ := siteFixture(t, p, nil)
	code, body, hdr := f.get(f.c, "/api/site/games/4")
	wantJSONError(t, "not found", code, body, hdr, 404, "no such match")
	p.err = Forbidden("names off")
	code, body, hdr = f.get(f.c, "/api/site/games?player=Bravo")
	wantJSONError(t, "forbidden", code, body, hdr, 403, "names off")
	p.err = BadRequest("type must be")
	code, body, hdr = f.get(f.c, "/api/site/leaderboard?type=x")
	wantJSONError(t, "bad type", code, body, hdr, 400, "type must be")
	p.err = errors.New("disk on fire at C:\\data")
	code, body, hdr = f.get(f.c, "/api/site/leaderboard")
	wantJSONError(t, "store", code, body, hdr, 500, "the server could not read its data just now")
	if strings.Contains(body, "fire") || !strings.Contains(f.logText(), "-> 500: site data: disk on fire") {
		t.Errorf("500: body %s, log:\n%s", body, f.logText())
	}
	// a refusal isn't cached: the same request asks again
	n := p.count("leaderboard")
	f.get(f.c, "/api/site/leaderboard")
	if p.count("leaderboard") != n+1 {
		t.Error("a 500 was cached")
	}
}

// Only GET and HEAD; unknown paths under /api/site/ are a JSON 404, also with the issue tracker's token API on (its
// catch-all /api/ doesn't take /api/site/, and no token is asked for).
func TestSiteDataMethodsAndPaths(t *testing.T) {
	f, _ := siteFixture(t, &fakePublic{}, func(c *Config) { c.Issues = true })
	for _, path := range []string{"/api/site/home", "/api/site/games", "/api/site/games/3", "/api/site/leaderboard",
		"/api/site/download", "/api/site/status"} {
		code, body, hdr := f.post(f.c, path, nil, nil)
		wantJSONError(t, "POST "+path, code, body, hdr, 405, "only GET and HEAD")
		if hdr.Get("Allow") != "GET, HEAD" {
			t.Errorf("POST %s: Allow %q", path, hdr.Get("Allow"))
		}
	}
	for _, path := range []string{"/api/site/", "/api/site/nothing", "/api/site/games/1/x", "/api/site/Home"} {
		code, body, hdr := f.get(f.c, path)
		wantJSONError(t, path, code, body, hdr, 404, "no such data")
	}
	if code, body, _ := f.get(f.c, "/api/site/home"); code != 200 {
		t.Errorf("with the issue tracker: %d %s", code, body)
	}
	if code, _, _ := f.get(f.c, "/api/issues"); code != 401 { // the token API is as it was
		t.Errorf("/api/issues without a token: %d", code)
	}
}

// An answer is kept for its max-age: the same request within it doesn't ask PublicData again, a later one does; a
// different query is its own entry.
func TestSiteDataCache(t *testing.T) {
	p := &fakePublic{}
	f, clk := siteFixture(t, p, nil)
	f.get(f.c, "/api/site/home")
	f.get(f.c, "/api/site/home")
	clk.add(SiteMaxAge["home"] - time.Millisecond)
	f.get(f.c, "/api/site/home")
	if n := p.count("home"); n != 1 {
		t.Errorf("home asked %d times within its max-age, want 1", n)
	}
	clk.add(time.Millisecond)
	f.get(f.c, "/api/site/home")
	if n := p.count("home"); n != 2 {
		t.Errorf("home asked %d times after its max-age, want 2", n)
	}
	f.get(f.c, "/api/site/games?n=5")
	f.get(f.c, "/api/site/games?n=5")
	f.get(f.c, "/api/site/games?n=6")
	if n := p.count("games"); n != 2 {
		t.Errorf("games asked %d times, want 2", n)
	}
}

// The cache's bound: when full, the stale answers go; full of fresh ones, all of them.
func TestSiteCacheBound(t *testing.T) {
	c := &siteCache{m: map[string]siteCached{}}
	for i := range siteCacheEntries {
		until := t0.Add(time.Second)
		if i%2 == 0 {
			until = t0.Add(-time.Second)
		}
		c.put(fmt.Sprint(i), []byte("x"), t0, until)
	}
	c.put("new", []byte("y"), t0, t0.Add(time.Second))
	if c.size() != siteCacheEntries/2+1 {
		t.Errorf("after the stale ones went: %d entries", c.size())
	}
	for i := range siteCacheEntries {
		c.put(fmt.Sprint("f", i), []byte("x"), t0, t0.Add(time.Second))
	}
	if c.size() > siteCacheEntries {
		t.Errorf("%d entries, more than %d", c.size(), siteCacheEntries)
	}
	if b, _, ok := c.get("f1023", t0); !ok || string(b) != "x" {
		t.Error("the newest entry is gone")
	}
}

// Without PublicData: home, games and leaderboard 503; status and download answer.
func TestSiteDataWithoutData(t *testing.T) {
	f, _ := siteFixture(t, nil, nil)
	for _, path := range []string{"/api/site/home", "/api/site/games", "/api/site/games/1", "/api/site/leaderboard"} {
		code, body, hdr := f.get(f.c, path)
		wantJSONError(t, path, code, body, hdr, 503, "no match history")
	}
	for _, path := range []string{"/api/site/status", "/api/site/download"} {
		if code, body, _ := f.get(f.c, path); code != 200 {
			t.Errorf("%s: %d %s", path, code, body)
		}
	}
}

// download: none, a package with its state and size, a developer build's (no file, the reason).
func TestSiteDataDownload(t *testing.T) {
	read := func(f *fixture) SiteDownload {
		t.Helper()
		code, body, _ := f.get(f.c, "/api/site/download")
		var d SiteDownload
		if code != 200 || json.Unmarshal([]byte(body), &d) != nil {
			t.Fatalf("%d %s", code, body)
		}
		return d
	}
	f, _ := siteFixture(t, nil, nil)
	if d := read(f); d != (SiteDownload{Unavailable: siteNoPackage}) {
		t.Errorf("no package: %+v", d)
	}
	pkg := func(unavailable string, size int64) func(*Config) {
		return func(c *Config) {
			c.Download = &Download{Path: "/dawngate/download/OpenDawngate-play.example.org.zip",
				File: "OpenDawngate-play.example.org.zip", Handler: http.NotFoundHandler(),
				State: func() (string, string) { return "SHA256:ab:cd", unavailable },
				Info:  func() (string, int64) { return "v0.26", size }}
		}
	}
	f, _ = siteFixture(t, nil, pkg("", 123456))
	want := SiteDownload{Available: true, File: "OpenDawngate-play.example.org.zip",
		Path: "/dawngate/download/OpenDawngate-play.example.org.zip", Version: "v0.26", Size: 123456,
		Fingerprint: "SHA256:ab:cd"}
	if d := read(f); d != want {
		t.Errorf("package:\n got %+v\nwant %+v", d, want)
	}
	f, _ = siteFixture(t, nil, pkg("this server is a developer build", 0))
	want = SiteDownload{Version: "v0.26", Fingerprint: "SHA256:ab:cd", Unavailable: "this server is a developer build"}
	if d := read(f); d != want {
		t.Errorf("developer build:\n got %+v\nwant %+v", d, want)
	}
}
