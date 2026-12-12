package site

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/issues"
	"dawngate/server/internal/store"
)

// jlogin logs a new browser in through the JSON login and returns it.
func (xf *issuesFixture) jlogin(name, pw string) *http.Client {
	xf.t.Helper()
	c := xf.newClient()
	code, m, _ := xf.jpost(c, "login", map[string]string{"name": name, "password": pw}, nil)
	wantOK(xf.t, "login "+name, code, m)
	return c
}

// rules sends a request to /api/site/rules<path> as the site's own page does and decodes the answer into T.
func rulesGet[T any](xf *issuesFixture, c *http.Client, path string, hdr map[string]string) (int, T, http.Header) {
	xf.t.Helper()
	req, _ := http.NewRequest("GET", xf.srv.URL+rulesPrefix+path, nil)
	req.Header.Set("Origin", xf.srv.URL)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	res, err := c.Do(req)
	if err != nil {
		xf.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		xf.t.Fatalf("GET %s: not JSON (%d): %q", path, res.StatusCode, raw)
	}
	return res.StatusCode, v, res.Header
}

func ids(rows []RulesRow) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return strings.Join(out, " ")
}

// The tracker off: no /api/site/rules (the public data's 404); on: unknown paths and methods answered as JSON.
func TestRulesRoutes(t *testing.T) {
	f := newFixture(t, accounts.Open, nil)
	for _, p := range []string{"/rules", "/rules/MN1"} {
		code, m, _ := f.jdo(f.c, "GET", sitePrefix+p[1:], nil, nil)
		if code != 404 || m["error"] == nil {
			t.Errorf("GET %s without the tracker: %d %v", p, code, m)
		}
	}
	code, m, _ := f.jdo(f.c, "POST", rulesPrefix+"/MN1/claim", map[string]string{"stance": "correct"}, nil)
	if code != 404 {
		t.Errorf("a claim without the tracker: %d %v", code, m)
	}
	xf := newIssuesFixture(t)
	for _, c := range []struct{ method, path, allow string }{
		{"POST", "", "GET, HEAD"}, {"DELETE", "/MN1", "GET, HEAD"}, {"GET", "/MN1/claim", "POST"},
		{"PUT", "/MN1/claim/delete", "POST"},
	} {
		code, m, h := xf.jdo(xf.c, c.method, rulesPrefix+c.path, nil, nil)
		if code != 405 || h.Get("Allow") != c.allow || m["ok"] != false {
			t.Errorf("%s %s: %d %q %v", c.method, c.path, code, h.Get("Allow"), m)
		}
	}
	for _, p := range []string{"/", "/MN1/", "/MN1/x", "/MN1/claim/x", "/MN1/claim/delete/x"} {
		if code, m, _ := xf.jdo(xf.c, "GET", rulesPrefix+p, nil, nil); code != 404 || !strings.Contains(m["error"].(string), "no such request") {
			t.Errorf("GET %s: %d %v", p, code, m)
		}
	}
}

// The list without a login (the default filter, the counts, the most important, the areas), a player's own marks, a
// request from another site answered as for a visitor, and the refused parameters.
func TestRulesList(t *testing.T) {
	xf := newIssuesFixture(t)
	visitor := xf.newClient()
	code, l, h := rulesGet[RulesList](xf, visitor, "", nil)
	if code != 200 || !l.OK || l.LoggedIn || l.Player != nil || l.Filter != "needs-verification" || l.Shown != 5 {
		t.Fatalf("the list: %d %+v", code, l)
	}
	if h.Get("Cache-Control") != "no-store" || h.Get("Content-Type") != "application/json; charset=utf-8" ||
		h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", h)
	}
	if ids(l.Top) != "MN1 TW2" || len(l.Areas) != 2 || l.Areas[0].Name != "Minions" || ids(l.Areas[0].Rows) != "MN2 MN3" ||
		l.Areas[1].Name != "Towers" || ids(l.Areas[1].Rows) != "TW1" {
		t.Errorf("the sections: %+v", l)
	}
	if len(l.Filters) != 6 || l.Filters[0].Count != 5 || l.Filters[5].ID != "all" || l.Filters[5].Count != 5 {
		t.Errorf("the filters: %+v", l.Filters)
	}
	if r := l.Top[0]; r.Status != "needs-verification" || r.StatusLabel != "Needs verification" || r.Own != "" || !r.Top {
		t.Errorf("a row: %+v", r)
	}
	// a player's claim with a timed video, another's with a note only
	p1 := xf.jlogin("player1", xf.pw1)
	if _, err := xf.st.PutClaim("MN1", xf.p1.UserID, store.StanceCorrect, "", []store.ClaimVideo{{VideoID: "dQw4w9WgXcQ", Seconds: 83}}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := xf.st.PutClaim("TW1", xf.p2.UserID, store.StanceWrong, "No.", nil, t0); err != nil {
		t.Fatal(err)
	}
	code, l, _ = rulesGet[RulesList](xf, p1, "?filter=all", nil)
	if code != 200 || !l.LoggedIn || l.Player == nil || l.Player.LoginName != "player1" || l.Filter != "all" || l.Shown != 5 {
		t.Fatalf("logged in: %d %+v", code, l)
	}
	if r := l.Top[0]; r.ID != "MN1" || r.Own != "correct" || r.Videos != 1 || r.Status != "leaning-correct" {
		t.Errorf("the own row: %+v", r)
	}
	if r := l.Areas[1].Rows[0]; r.ID != "TW1" || r.Own != "" || r.Status != "needs-video" {
		t.Errorf("another's row: %+v", r)
	}
	counts := map[string]int{}
	for _, f := range l.Filters {
		counts[f.ID] = f.Count
	}
	if counts["needs-verification"] != 3 || counts["needs-video"] != 1 || counts["leaning"] != 1 || counts["all"] != 5 {
		t.Errorf("the counts: %v", counts)
	}
	_, l, _ = rulesGet[RulesList](xf, p1, "?filter=leaning", nil)
	if l.Shown != 1 || ids(l.Top) != "MN1" || len(l.Areas) != 0 {
		t.Errorf("leaning: %+v", l)
	}
	// the same browser from another site's page: a visitor's answer
	for _, hdr := range []map[string]string{{"Sec-Fetch-Site": "cross-site"}, {"Origin": "https://evil.example"}} {
		code, l, _ = rulesGet[RulesList](xf, p1, "?filter=all", hdr)
		if code != 200 || l.LoggedIn || l.Player != nil || l.Top[0].Own != "" {
			t.Errorf("cross-site %v: %d %+v", hdr, code, l)
		}
	}
	// a visitor sees no own mark
	if _, l, _ = rulesGet[RulesList](xf, visitor, "?filter=all", nil); l.Top[0].Own != "" || l.LoggedIn {
		t.Errorf("the visitor: %+v", l.Top[0])
	}
	// refused parameters
	for q, want := range map[string]string{"?x=1": `unknown parameter "x"`, "?filter=all&filter=closed": "more than once",
		"?filter=nope": "Unknown filter", "?filter=%zz": "can't be read"} {
		code, m, _ := rulesGet[map[string]any](xf, visitor, q, nil)
		wantField := ""
		if q == "?filter=nope" {
			wantField = "filter"
		}
		wantRefusal(t, q, code, m, 400, want, wantField)
	}
}

// One issue: the texts, the tally, the claims best first with names, a hidden name, an admin's hidden claim, the own
// claim, previous and next within the filter, an unknown id.
func TestRulesIssue(t *testing.T) {
	xf := newIssuesFixture(t)
	visitor := xf.newClient()
	code, a, _ := rulesGet[RulesIssueAnswer](xf, visitor, "/MN2", nil)
	is := a.Issue
	if code != 200 || !a.OK || a.LoggedIn || is.ID != "MN2" || is.Assumed != "Minions walk at 325." ||
		is.LookFor != "How fast they walk." || !is.Open || !is.Listed || is.Verdict != nil || len(is.Claims) != 0 ||
		is.OwnClaim != nil || is.Prev == nil || is.Prev.ID != "TW2" || is.Next == nil || is.Next.ID != "MN3" {
		t.Fatalf("MN2: %d %+v", code, a)
	}
	if code, m, _ := rulesGet[map[string]any](xf, visitor, "/NOPE", nil); code != 404 || m["error"] != "There is no such issue." {
		t.Errorf("an unknown issue: %d %v", code, m)
	}
	name1, name2 := xf.p1.Personas[0].Name, xf.p2.Personas[0].Name
	if _, err := xf.st.PutClaim("MN1", xf.p2.UserID, store.StanceWrong, "<b>no</b>", nil, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := xf.st.PutClaim("MN1", xf.p1.UserID, store.StanceCorrect, "Seen it.",
		[]store.ClaimVideo{{VideoID: "dQw4w9WgXcQ", Seconds: 83}, {VideoID: "abcdefghijk", Seconds: -1}}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	_, a, _ = rulesGet[RulesIssueAnswer](xf, visitor, "/MN1?filter=all", nil)
	is = a.Issue
	if len(is.Claims) != 2 || is.Claims[0].Name != name1 || is.Claims[0].Weight != 3 || is.Claims[1].Name != name2 ||
		is.Claims[1].Note != "<b>no</b>" || is.Claims[0].Own || is.OwnClaim != nil {
		t.Fatalf("the claims: %+v", is.Claims)
	}
	v := is.Claims[0].Videos
	if len(v) != 2 || v[0].URL != "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=83s" || v[0].Timestamp != "1:23" ||
		v[0].Seconds != 83 || v[1].Seconds != -1 || v[1].Timestamp != "" {
		t.Errorf("the videos: %+v", v)
	}
	if is.Tally != (RulesTally{CorrectWeight: 3, WrongWeight: 1, CorrectPct: 75, WrongPct: 25, CorrectClaims: 1,
		WrongClaims: 1, Videos: 2}) || is.Status != "leaning-correct" {
		t.Errorf("the tally: %+v %s", is.Tally, is.Status)
	}
	if is.Prev != nil || is.Next == nil || is.Next.ID != "TW2" {
		t.Errorf("prev/next with all: %+v %+v", is.Prev, is.Next)
	}
	// the JSON as sent: the note's markup as typed (no HTML escaping), no account id, no login name
	req, _ := http.NewRequest("GET", xf.srv.URL+rulesPrefix+"/MN1", nil)
	res, err := visitor.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	for _, bad := range []string{"loginName", "1000000", `\u003c`} {
		if strings.Contains(string(raw), bad) {
			t.Errorf("the answer holds %q: %s", bad, raw)
		}
	}
	// player2 hides the name: others see the placeholder, the player the own name, the API the name
	if err := xf.st.SetPublicName(xf.p2.UserID, false); err != nil {
		t.Fatal(err)
	}
	_, a, _ = rulesGet[RulesIssueAnswer](xf, visitor, "/MN1", nil)
	if a.Issue.Claims[1].Name != HiddenName || a.Issue.Claims[0].Name != name1 {
		t.Errorf("hidden name for a visitor: %+v", a.Issue.Claims)
	}
	p2 := xf.jlogin("player2", xf.pw2)
	_, a, _ = rulesGet[RulesIssueAnswer](xf, p2, "/MN1", nil)
	if a.Issue.Claims[1].Name != name2 || !a.Issue.Claims[1].Own || a.Issue.OwnClaim == nil || a.Issue.OwnClaim.Name != name2 ||
		a.Issue.Own != "wrong" || a.Player == nil || a.Player.LoginName != "player2" {
		t.Errorf("the own claim with the name hidden: %+v", a)
	}
	d, _, _ := xf.st.IssueDetail("MN1", 0)
	if api := apiIssueOf(d); api.Claims[1].Persona != name2 {
		t.Errorf("the API's name: %+v", api.Claims)
	}
	// an admin hides player1's claim: gone for others and uncounted, marked for its player
	if _, err := xf.st.SetClaimHidden(d.Claims[1].ID, true, t0); err != nil { // oldest first: player2's, then player1's
		t.Fatal(err)
	}
	_, a, _ = rulesGet[RulesIssueAnswer](xf, visitor, "/MN1", nil)
	if len(a.Issue.Claims) != 1 || a.Issue.Claims[0].Name != HiddenName || a.Issue.Tally.CorrectWeight != 0 {
		t.Errorf("a hidden claim for a visitor: %+v", a.Issue)
	}
	p1 := xf.jlogin("player1", xf.pw1)
	_, a, _ = rulesGet[RulesIssueAnswer](xf, p1, "/MN1", nil)
	if len(a.Issue.Claims) != 2 || a.Issue.OwnClaim == nil || !a.Issue.OwnClaim.Hidden || a.Issue.Claims[0].Name != HiddenName ||
		!a.Issue.Claims[1].Own || !a.Issue.Claims[1].Hidden { // visible ones first
		t.Errorf("a hidden claim for its player: %+v", a.Issue)
	}
}

// Making, changing and deleting the own claim: the guard, the session, every refused field, the 16-KB note, the answers
// and the log; a closed and a withdrawn issue are read-only; the form rate.
func TestRulesClaim(t *testing.T) {
	xf := newIssuesFixture(t)
	claim := map[string]any{"stance": "correct", "note": "Seen at <b>1:23</b>.",
		"links": []map[string]string{{"link": "https://youtu.be/dQw4w9WgXcQ?t=10", "time": "1:23"}}, "filter": "all"}
	// no session, not JSON, another site
	code, m, _ := xf.jdo(xf.newClient(), "POST", rulesPrefix+"/MN1/claim", claim, nil)
	wantRefusal(t, "no session", code, m, 401, "Not logged in.", "")
	p1 := xf.jlogin("player1", xf.pw1)
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim", claim, map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	wantRefusal(t, "a form", code, m, 415, "JSON", "")
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim", claim, map[string]string{"Sec-Fetch-Site": "cross-site"})
	wantRefusal(t, "cross-site", code, m, 403, "another site", "")
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/NOPE/claim", claim, nil)
	wantRefusal(t, "unknown issue", code, m, 404, "no such issue", "")
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim", `{"stance":"correct","extra":1}`, nil)
	wantRefusal(t, "unknown member", code, m, 400, "could not be read", "")
	// refused fields
	for _, c := range []struct {
		name  string
		body  map[string]any
		field string
	}{
		{"no stance", map[string]any{"note": "x"}, "stance"},
		{"a look-alike host", map[string]any{"stance": "wrong", "links": []map[string]string{{"link": "https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ"}}}, "link1"},
		{"a time without a link", map[string]any{"stance": "wrong", "links": []map[string]string{{}, {"time": "1:00"}}}, "link2"},
		{"a bad time", map[string]any{"stance": "wrong", "links": []map[string]string{{}, {}, {"link": "youtu.be/dQw4w9WgXcQ", "time": "soon"}}}, "link3"},
		{"four links", map[string]any{"stance": "wrong", "links": []map[string]string{{}, {}, {}, {}}}, "links"},
		{"a bidi mark", map[string]any{"stance": "wrong", "note": "a\u202eb"}, "note"},
		{"a long note", map[string]any{"stance": "wrong", "note": strings.Repeat("x", issues.MaxNote+1)}, "note"},
		{"a bad filter", map[string]any{"stance": "wrong", "filter": "nope"}, "filter"},
	} {
		code, m, _ := xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim", c.body, nil)
		wantRefusal(t, c.name, code, m, 400, "", c.field)
	}
	if d, _, _ := xf.st.IssueDetail("MN1", 0); len(d.Claims) != 0 {
		t.Fatalf("a refused claim was stored: %+v", d.Claims)
	}
	// saved
	code, raw := xf.rulesPost(p1, "/MN1/claim", claim)
	a := decode[RulesIssueAnswer](t, raw)
	own := a.Issue.OwnClaim
	if code != 200 || !a.OK || a.Done != "saved" || a.Filter != "all" || own == nil || own.Stance != "correct" ||
		own.Note != "Seen at <b>1:23</b>." || own.Weight != 3 || len(own.Videos) != 1 || own.Videos[0].Seconds != 83 ||
		own.Edited || a.Issue.Own != "correct" || a.Issue.Status != "leaning-correct" {
		t.Fatalf("saved: %d %s", code, raw)
	}
	d, _, _ := xf.st.IssueDetail("MN1", 0)
	first := d.Claims[0]
	// changed: the same claim, edited
	xf.advance(time.Hour)
	code, raw = xf.rulesPost(p1, "/MN1/claim", map[string]any{"stance": "wrong", "note": ""})
	a = decode[RulesIssueAnswer](t, raw)
	if code != 200 || a.Issue.OwnClaim == nil || a.Issue.OwnClaim.Stance != "wrong" || !a.Issue.OwnClaim.Edited ||
		a.Issue.OwnClaim.Weight != 1 || a.Filter != "needs-verification" {
		t.Fatalf("changed: %d %s", code, raw)
	}
	if d, _, _ = xf.st.IssueDetail("MN1", 0); len(d.Claims) != 1 || d.Claims[0].ID != first.ID || !d.Claims[0].Created.Equal(first.Created) {
		t.Errorf("the change made a new claim: %+v", d.Claims)
	}
	// a note of 1,000 four-byte characters, each \u-escaped: 12 KB, over the site's 8 KB, within the claim's 16 KB
	body := `{"stance":"correct","note":"` + strings.Repeat(`\ud83d\ude00`, issues.MaxNote) + `"}`
	code, raw = xf.rulesPost(p1, "/MN1/claim", body)
	if code != 200 || len([]rune(decode[RulesIssueAnswer](t, raw).Issue.OwnClaim.Note)) != issues.MaxNote {
		t.Errorf("the long note: %d %.200s", code, raw)
	}
	code, raw = xf.rulesPost(p1, "/MN1/claim", `{"stance":"correct","note":"`+strings.Repeat("x", 17<<10)+`"}`)
	if code != 413 {
		t.Errorf("over 16 KB: %d %.200s", code, raw)
	}
	// deleted (an empty body, then a filter); deleting again is no error
	code, raw = xf.rulesPost(p1, "/MN1/claim/delete", "")
	a = decode[RulesIssueAnswer](t, raw)
	if code != 200 || a.Done != "deleted" || a.Issue.OwnClaim != nil || len(a.Issue.Claims) != 0 || a.Issue.Own != "" {
		t.Fatalf("deleted: %d %s", code, raw)
	}
	if code, raw = xf.rulesPost(p1, "/MN1/claim/delete", map[string]string{"filter": "all"}); code != 200 ||
		decode[RulesIssueAnswer](t, raw).Filter != "all" {
		t.Errorf("deleted again: %d %s", code, raw)
	}
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim/delete", map[string]string{"x": "1"}, nil)
	wantRefusal(t, "a deletion with an unknown member", code, m, 400, "could not be read", "")
	// a closed issue and a withdrawn one: read-only
	if _, err := xf.st.PutClaim("TW1", xf.p1.UserID, store.StanceWrong, "No.", nil, xf.clock()); err != nil {
		t.Fatal(err)
	}
	if err := xf.st.SetVerdict("TW1", store.IssueDisproven, "Towers reach 700.", "api:ai", xf.clock()); err != nil {
		t.Fatal(err)
	}
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/TW1/claim", claim, nil)
	wantRefusal(t, "a closed issue", code, m, 409, "closed", "")
	log := xf.logText()
	for _, want := range []string{"POST /api/site/rules/MN1/claim -> 200: account " + strconv.FormatInt(xf.p1.UserID, 10) + ": claim on MN1 saved (correct, 1 video(s), a note of 20 characters)",
		"claim on MN1 refused (1 field(s): link1)", "claim on MN1 refused (4 links)", "claim on MN1 deleted",
		"POST /api/site/rules/MN1/claim -> 401", "claim on TW1 refused: the issue is closed"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "Seen at") || strings.Contains(log, "dQw4w9WgXcQ") || strings.Contains(log, xf.pw1) {
		t.Error("the log holds a note, a link or a password")
	}
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/TW1/claim/delete", map[string]string{}, nil)
	wantRefusal(t, "a deletion on a closed issue", code, m, 409, "closed", "")
	_, a, _ = rulesGet[RulesIssueAnswer](xf, p1, "/TW1", nil)
	if a.Issue.Open || a.Issue.Verdict == nil || a.Issue.Verdict.Note != "Towers reach 700." || a.Issue.Status != "disproven" ||
		a.Issue.OwnClaim == nil {
		t.Errorf("the closed issue: %+v", a.Issue)
	}
	if _, err := issues.Sync(xf.st, testEntries[:4], xf.clock()); err != nil { // TW2 no longer listed
		t.Fatal(err)
	}
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/TW2/claim", claim, nil)
	wantRefusal(t, "a withdrawn issue", code, m, 409, "closed", "")
	if _, a, _ = rulesGet[RulesIssueAnswer](xf, p1, "/TW2", nil); a.Issue.Open || a.Issue.Listed {
		t.Errorf("the withdrawn issue: %+v", a.Issue)
	}
	// a ban ends the session
	if err := xf.st.SetStatus(xf.p1.UserID, store.StatusBanned); err != nil {
		t.Fatal(err)
	}
	code, m, _ = xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim", claim, nil)
	wantRefusal(t, "banned", code, m, 401, "Not logged in.", "")
}

// rulesPost posts body (marshalled, or as it is when a string) as the site's page does and returns the raw answer.
func (xf *issuesFixture) rulesPost(c *http.Client, path string, body any) (int, string) {
	xf.t.Helper()
	var s string
	if b, ok := body.(string); ok {
		s = b
	} else {
		raw, _ := json.Marshal(body)
		s = string(raw)
	}
	req, _ := http.NewRequest("POST", xf.srv.URL+rulesPrefix+path, strings.NewReader(s))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", xf.srv.URL)
	res, err := c.Do(req)
	if err != nil {
		xf.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}

// The form rate: claims and deletions take a token of the address's bucket (429 with Retry-After); reading doesn't.
func TestRulesRate(t *testing.T) {
	xf := &issuesFixture{now: t0}
	xf.fixture = newFixture(t, accounts.Open, func(c *Config) {
		c.Issues, c.Now, c.FormRate = true, xf.clock, Rate{PerMinute: 10, Burst: 3}
	})
	if _, err := issues.Sync(xf.st, testEntries, t0); err != nil {
		t.Fatal(err)
	}
	var err error
	if xf.p1, xf.pw1, err = accounts.CreateAccount(xf.st, "player1", t0); err != nil {
		t.Fatal(err)
	}
	p1 := xf.jlogin("player1", xf.pw1) // one token
	for i := 0; i < 2; i++ {
		if code, raw := xf.rulesPost(p1, "/MN1/claim", map[string]string{"stance": "correct"}); code != 200 {
			t.Fatalf("claim %d: %d %s", i, code, raw)
		}
	}
	code, m, h := xf.jdo(p1, "POST", rulesPrefix+"/MN1/claim/delete", map[string]string{}, nil)
	wantRefusal(t, "the rate", code, m, 429, "Too many attempts", "")
	if h.Get("Retry-After") != "6" {
		t.Errorf("Retry-After %q", h.Get("Retry-After"))
	}
	for i := 0; i < 5; i++ {
		if code, _, _ := rulesGet[RulesList](xf, p1, "", nil); code != 200 {
			t.Errorf("reading under the rate: %d", code)
		}
	}
	xf.advance(6 * time.Second)
	if code, raw := xf.rulesPost(p1, "/MN1/claim/delete", ""); code != 200 {
		t.Errorf("after the wait: %d %s", code, raw)
	}
}

// With the pages off and a site folder: /issues and /issues/{id} go to the operator's /rules; the login form and the
// form posts are gone; the JSON stays. Without the folder the old pages stay.
func TestIssuesToRules(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rules.html"), []byte("<p>rules</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, accounts.Open, func(c *Config) { c.Issues, c.PagesOff, c.SiteDir = true, true, dir })
	if _, err := issues.Sync(f.st, testEntries, t0); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{"/issues": "/rules", "/issues/MN1": "/rules/?id=MN1",
		"/issues?filter=disputed": "/rules?filter=disputed", "/issues/MN1?filter=all": "/rules/?filter=all&id=MN1",
		"/issues?filter=bogus": "/rules", "/issues/a%26b": "/rules/?id=a%26b"} {
		code, _, h := f.get(f.c, from)
		if code != http.StatusSeeOther || h.Get("Location") != to {
			t.Errorf("GET %s: %d %q, want %q", from, code, h.Get("Location"), to)
		}
	}
	if code, _, h := f.get(f.c, "/issues/login?next=/issues/MN1"); code != http.StatusSeeOther || h.Get("Location") != "/rules" {
		t.Errorf("the old login form: %d %q", code, h.Get("Location"))
	}
	for _, p := range []string{"/issues/", "/issues/MN1/claim"} {
		if code, body, _ := f.get(f.c, p); code != 404 || !strings.Contains(body, "There is no page here.") {
			t.Errorf("GET %s: %d", p, code)
		}
	}
	for _, p := range []string{"/issues/login", "/issues/logout", "/issues/MN1/claim", "/issues/MN1/claim/delete"} {
		if code, _, _ := f.post(f.c, p, nil, nil); code != 404 {
			t.Errorf("POST %s: %d", p, code)
		}
	}
	if code, body, _ := f.get(f.c, "/rules"); code != 200 || body != "<p>rules</p>" {
		t.Errorf("the site's /rules: %d %q", code, body)
	}
	if code, m, _ := f.jdo(f.c, "GET", rulesPrefix, nil, nil); code != 200 || m["ok"] != true {
		t.Errorf("the JSON with the pages off: %d %v", code, m)
	}
	// the pages off without a folder: the old tracker pages stay
	g := newFixture(t, accounts.Open, func(c *Config) { c.Issues, c.PagesOff = true, true })
	if code, _, h := g.get(g.c, "/issues"); code != http.StatusSeeOther || !strings.HasPrefix(h.Get("Location"), "/issues/login") {
		t.Errorf("/issues without a folder: %d %q", code, h.Get("Location"))
	}
}
