package site

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeEvents is EventsData: one list (counted) and one cover, of event 7 with the hash abc123.
type fakeEvents struct {
	mu     sync.Mutex
	asked  int
	covers int
}

var fakeCover = []byte("\x89PNG\r\n\x1a\n-a-cover-")

func (e *fakeEvents) Events() any {
	e.mu.Lock()
	e.asked++
	e.mu.Unlock()
	return map[string]any{"v": 1, "on": true, "events": []any{map[string]any{"id": "7", "name": "<b>Night</b> & day"}}}
}

func (e *fakeEvents) Cover(id string) ([]byte, string, string, bool) {
	e.mu.Lock()
	e.covers++
	e.mu.Unlock()
	if id != "7" {
		return nil, "", "", false
	}
	return fakeCover, "image/png", "abc123", true
}

// /api/site/events under SITEDATA's rules: public JSON with its cache time, kept in the site's cache, GET and HEAD
// only, no parameter; without the events' data the list says "on": false.
func TestSiteEvents(t *testing.T) {
	ev := &fakeEvents{}
	f, clk := siteFixture(t, &fakePublic{}, func(c *Config) { c.Events = ev })
	code, body, hdr := f.get(f.c, "/api/site/events")
	if code != 200 || !strings.HasPrefix(body, `{"events":[{"id":"7","name":"\u003cb\u003eNight\u003c/b\u003e \u0026 day"}],"on":true,"v":1}`) {
		t.Errorf("the list: %d %s", code, body)
	}
	if hdr.Get("Cache-Control") != "public, max-age=15" || hdr.Get("Content-Type") != "application/json; charset=utf-8" ||
		hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Access-Control-Allow-Origin") != "" || hdr.Get("Set-Cookie") != "" {
		t.Errorf("the list's headers: %v", hdr)
	}
	if a := SiteMaxAge["events"]; a < 5*time.Second || a > 30*time.Second {
		t.Errorf("max-age %v", a)
	}
	// the site's cache: asked once within the max-age, again after it
	f.get(f.c, "/api/site/events")
	clk.add(SiteMaxAge["events"] - time.Millisecond)
	f.get(f.c, "/api/site/events")
	if ev.asked != 1 {
		t.Errorf("asked %d times within the max-age", ev.asked)
	}
	clk.add(2 * time.Millisecond)
	if f.get(f.c, "/api/site/events"); ev.asked != 2 {
		t.Errorf("asked %d times after the max-age", ev.asked)
	}
	if res, err := f.c.Head(f.srv.URL + "/api/site/events"); err != nil || res.StatusCode != 200 {
		t.Errorf("HEAD: %v %v", res, err)
	}
	code, body, hdr = f.get(f.c, "/api/site/events?me=1")
	wantJSONError(t, "a parameter", code, body, hdr, 400, `unknown parameter "me"`)
	code, body, hdr = f.post(f.c, "/api/site/events", nil, nil)
	wantJSONError(t, "POST", code, body, hdr, 405, "only GET and HEAD")
	if hdr.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: Allow %q", hdr.Get("Allow"))
	}
	for _, path := range []string{"/api/site/events/", "/api/site/events/7", "/api/site/events/7/cover/x", "/api/site/events/7/Cover", "/api/site/nothing"} {
		code, body, hdr = f.get(f.c, path)
		wantJSONError(t, path, code, body, hdr, 404, "no such data: GET /api/site/home, games, games/{id}, leaderboard, download, status, events, events/{id}/cover")
	}

	// a server without the events: the list is off, as interface 1 says, and no cover
	f2, _ := siteFixture(t, &fakePublic{}, nil)
	code, body, hdr = f2.get(f2.c, "/api/site/events")
	if code != 200 || body != `{"v":1,"on":false,"updated":null,"stale":false,"events":[]}`+"\n" || hdr.Get("Cache-Control") != "public, max-age=15" {
		t.Errorf("without the events: %d %q %v", code, body, hdr)
	}
	code, body, hdr = f2.get(f2.c, "/api/site/events/7/cover")
	wantJSONError(t, "a cover without the events", code, body, hdr, 404, "no such cover")
}

// /api/site/events/{id}/cover: the picture with its kind, cacheable (for a day by its current hash), an ETag; GET and
// HEAD only, only the parameter h; not counted against the request rate.
func TestSiteEventCover(t *testing.T) {
	ev := &fakeEvents{}
	f, _ := siteFixture(t, &fakePublic{}, func(c *Config) { c.Events = ev })
	for path, cache := range map[string]string{
		"/api/site/events/7/cover?h=abc123": "public, max-age=86400, immutable",
		"/api/site/events/7/cover":          "public, max-age=60",
		"/api/site/events/7/cover?h=old000": "public, max-age=60",
	} {
		code, body, hdr := f.get(f.c, path)
		if code != 200 || body != string(fakeCover) || hdr.Get("Content-Type") != "image/png" || hdr.Get("Cache-Control") != cache ||
			hdr.Get("ETag") != `"abc123"` || hdr.Get("X-Content-Type-Options") != "nosniff" || hdr.Get("Content-Length") != "17" ||
			!strings.Contains(hdr.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Errorf("%s: %d, %d bytes, %v", path, code, len(body), hdr)
		}
	}
	req, _ := http.NewRequest("GET", f.srv.URL+"/api/site/events/7/cover?h=abc123", nil)
	req.Header.Set("If-None-Match", `"abc123"`)
	if res, err := f.c.Do(req); err != nil || res.StatusCode != http.StatusNotModified {
		t.Errorf("If-None-Match: %v %v", res, err)
	}
	res, err := f.c.Head(f.srv.URL + "/api/site/events/7/cover?h=abc123")
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || res.ContentLength != 17 {
		t.Errorf("HEAD: %v %v", res, err)
	}
	asked := ev.covers
	for path, want := range map[string][2]any{
		"/api/site/events/8/cover":                              {404, "no such cover"},
		"/api/site/events/7/cover?size=64":                      {400, `unknown parameter "size"`},
		"/api/site/events/7/cover?h=a&h=b":                      {400, "parameter h given more than once"},
		"/api/site/events/7/cover?h=%zz":                        {400, "the query can't be read"},
		"/api/site/events/x7/cover":                             {400, "the id must be an event id"},
		"/api/site/events/-7/cover":                             {400, "the id must be an event id"},
		"/api/site/events/123456789012345678901/cover":          {400, "the id must be an event id"},
		"/api/site/events/7/cover?h=" + strings.Repeat("a", 65): {400, "the id must be an event id"},
		"/api/site/events/..%2Fevents.json/cover":               {400, "the id must be an event id"},
	} {
		code, body, hdr := f.get(f.c, path)
		wantJSONError(t, path, code, body, hdr, want[0].(int), want[1].(string))
	}
	if ev.covers != asked+1 { // only the unknown event's cover reached the data
		t.Errorf("the refusals asked for %d covers", ev.covers-asked)
	}
	code, body, hdr := f.post(f.c, "/api/site/events/7/cover", nil, nil)
	wantJSONError(t, "POST", code, body, hdr, 405, "only GET and HEAD")

	// a picture like the site folder's: GET and HEAD of a cover are outside the request rate, nothing else is
	for method, path := range map[string]string{"GET": "/api/site/events/7/cover", "HEAD": "/api/site/events/12/cover"} {
		if r, _ := http.NewRequest(method, path+"?h=abc", nil); !isEventCover(r) {
			t.Errorf("%s %s is rated", method, path)
		}
	}
	for method, path := range map[string]string{"POST": "/api/site/events/7/cover", "GET": "/api/site/events", "HEAD": "/api/site/events/7/cover/x"} {
		if r, _ := http.NewRequest(method, path, nil); isEventCover(r) {
			t.Errorf("%s %s is not rated", method, path)
		}
	}
	var m map[string]any
	if _, body, _ := f.get(f.c, "/api/site/events"); json.Unmarshal([]byte(body), &m) != nil {
		t.Errorf("the list beside the covers: %s", body)
	}
}
