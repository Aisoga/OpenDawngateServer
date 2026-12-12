package site

import (
	"net/http"
	"strings"
	"testing"

	"dawngate/server/internal/accounts"
)

// SITEREH: with the limits on, an address's requests to the site's own routes take from its request rate (a JSON 429
// with Retry-After under /api, text elsewhere), behind the proxy by the player's address; the site folder's files and
// the token API (its own rate per token) don't; another address has its own; without the limits nothing is counted.
func TestRequestRate(t *testing.T) {
	dir := t.TempDir()
	writeSite(t, dir, map[string]string{"index.html": "<p>home</p>", "assets/a-1.css": "body{}"})
	rate := Rate{PerMinute: 60, Burst: 3}
	f := newProxyFixture(t, func(c *Config) {
		c.Limits, c.RequestRate, c.SiteDir, c.PagesOff, c.Issues = &fakeLimiter{}, rate, dir, true, true
	})
	c := newBrowser().c
	for i := 0; i < 3; i++ {
		if code, body, _ := f.do(c, "GET", "/api/site/status", "203.0.113.9", nil); code != 200 {
			t.Fatalf("request %d: %d %s", i, code, body)
		}
	}
	code, body, h := f.do(c, "GET", "/api/site/status", "203.0.113.9", nil)
	wantJSONError(t, "over the rate", code, body, h, http.StatusTooManyRequests,
		"Too many requests from your address. Please wait a moment and try again.")
	if h.Get("Retry-After") != "1" {
		t.Errorf("Retry-After %q", h.Get("Retry-After"))
	}
	if code, body, _ = f.do(c, "GET", "/issues", "203.0.113.9", nil); code != 429 || !strings.Contains(body, "Too many") {
		t.Errorf("a page over the rate: %d", code)
	}
	for _, p := range []string{"/", "/assets/a-1.css", "/nothing"} { // the folder's files and its 404 page
		for i := 0; i < 5; i++ {
			if code, _, _ := f.do(c, "GET", p, "203.0.113.9", nil); code == 429 {
				t.Fatalf("%s refused", p)
			}
		}
	}
	if code, _, _ := f.do(c, "GET", "/api/issues", "203.0.113.9", nil); code != 401 { // the token API: its own rules
		t.Errorf("token API: %d", code)
	}
	if code, _, _ := f.do(c, "GET", "/api/site/status", "192.0.2.77", nil); code != 200 {
		t.Errorf("another address: %d", code)
	}
	if l := f.logText(); !strings.Contains(l, "203.0.113.9 GET /api/site/status -> 429: refused: the address's request rate (3 at once, then 60 a minute)") {
		t.Errorf("log:\n%s", l)
	}

	// directly on the network the same; without the limits no rate
	d := newFixture(t, accounts.Open, func(c *Config) { c.Limits, c.RequestRate = &fakeLimiter{}, rate })
	n := 0
	for i := 0; i < 6; i++ {
		if code, _, _ := d.get(d.c, "/status.json"); code == 429 {
			n++
		}
	}
	if n != 3 {
		t.Errorf("direct: %d refused, want 3", n)
	}
	off := newFixture(t, accounts.Open, func(c *Config) { c.RequestRate = rate })
	for i := 0; i < 6; i++ {
		if code, _, _ := off.get(off.c, "/status.json"); code != 200 {
			t.Fatalf("limits off: %d", code)
		}
	}
}
