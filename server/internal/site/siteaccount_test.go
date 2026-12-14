package site

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// jpost is a page's fetch() on the site's own origin: a JSON body, Content-Type application/json, the site's Origin
// and Sec-Fetch-Site same-origin (hdr adds or replaces headers; a "" value removes one). body is marshalled, or sent as
// it is when it is a string.
func (f *fixture) jpost(c *http.Client, action string, body any, hdr map[string]string) (int, map[string]any, http.Header) {
	f.t.Helper()
	return f.jdo(c, "POST", accountPrefix+action, body, hdr)
}

func (f *fixture) jdo(c *http.Client, method, path string, body any, hdr map[string]string) (int, map[string]any, http.Header) {
	f.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		rd = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			f.t.Fatal(err)
		}
		rd = strings.NewReader(string(raw))
	}
	req, _ := http.NewRequest(method, f.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Origin", f.srv.URL)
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
		f.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var m map[string]any
	if method != "HEAD" {
		if err := json.Unmarshal(raw, &m); err != nil {
			f.t.Fatalf("%s %s: not JSON (%d): %q", method, path, res.StatusCode, raw)
		}
	}
	return res.StatusCode, m, res.Header
}

// wantRefusal checks {"ok": false, "error": text, "fields": {...}} (want "" = any text; field "" = no field named).
func wantRefusal(t *testing.T, what string, code int, m map[string]any, wantCode int, want, field string) {
	t.Helper()
	if code != wantCode {
		t.Errorf("%s: status %d, want %d (%v)", what, code, wantCode, m)
	}
	if ok, isBool := m["ok"].(bool); !isBool || ok {
		t.Errorf("%s: ok %v", what, m["ok"])
	}
	text, _ := m["error"].(string)
	if text == "" || (want != "" && !strings.Contains(text, want)) {
		t.Errorf("%s: error %q, want %q", what, text, want)
	}
	fields, isMap := m["fields"].(map[string]any)
	if !isMap {
		t.Errorf("%s: no fields object: %v", what, m)
	}
	if field != "" && fields[field] == nil {
		t.Errorf("%s: fields %v, want %q", what, fields, field)
	}
	if field == "" && len(fields) != 0 {
		t.Errorf("%s: fields %v, want none", what, fields)
	}
}

func wantOK(t *testing.T, what string, code int, m map[string]any) {
	t.Helper()
	if code != 200 || m["ok"] != true {
		t.Fatalf("%s: %d %v", what, code, m)
	}
}

// signupJSON makes an account through the JSON sign-up.
func (f *fixture) signupJSON(name, display, pw string) {
	f.t.Helper()
	code, m, _ := f.jpost(f.newClient(), "signup", map[string]string{"name": name, "display": display, "password": pw}, nil)
	wantOK(f.t, "signup "+name, code, m)
}

// playerCookie is the session cookie a response set (nil: none).
func playerCookie(h http.Header) *http.Cookie {
	for _, line := range h.Values("Set-Cookie") {
		if c, err := http.ParseSetCookie(line); err == nil && c.Name == PlayerCookie {
			return c
		}
	}
	return nil
}

// Every action wants JSON (a form post is 415) from this site (a cross-site one is 403), refuses a body it can't read
// and answers unknown paths and methods with JSON; nothing is done by a refused request.
func TestAccountJSONOnly(t *testing.T) {
	f := newFixture(t, accounts.Open, nil)
	f.signupJSON("jsonly", "", "dawngate1")
	login := map[string]string{"name": "jsonly", "password": "dawngate1"}
	bodies := map[string]any{
		"signup": map[string]string{"name": "crosssite", "password": "dawngate1"}, "login": login, "logout": map[string]any{},
		"me": map[string]any{}, "password": map[string]string{"name": "jsonly", "password": "dawngate1", "new": "dawngate2"},
		"data": login, "delete": map[string]any{"name": "jsonly", "password": "dawngate1", "confirm": true},
		"privacy": map[string]any{"publicName": false}, "loadouts": map[string]any{},
		"savepage": map[string]any{"id": 1, "version": 1, "name": "x", "shapes": []any{}},
	}
	for action := range accountActions {
		// a form post: 415, with or without the forms' token
		code, body, h := f.post(f.c, accountPrefix+action, url.Values{"name": {"jsonly"}, "password": {"dawngate1"}}, nil)
		var m map[string]any
		json.Unmarshal([]byte(body), &m)
		wantRefusal(t, action+" as a form", code, m, 415, "JSON", "")
		if h.Get("Cache-Control") != "no-store" || !strings.HasPrefix(h.Get("Content-Type"), "application/json") {
			t.Errorf("%s: headers %v", action, h)
		}
		// JSON from another site: 403 by either header
		for _, hdr := range []map[string]string{{"Sec-Fetch-Site": "cross-site"}, {"Sec-Fetch-Site": "same-site"},
			{"Origin": "https://evil.example", "Sec-Fetch-Site": ""}} {
			code, m, _ := f.jpost(f.c, action, bodies[action], hdr)
			wantRefusal(t, fmt.Sprintf("%s %v", action, hdr), code, m, 403, "another site", "")
		}
		// a text/plain body (what a page of another site may send without a preflight): 415
		code, m, _ = f.jpost(f.c, action, bodies[action], map[string]string{"Content-Type": "text/plain"})
		wantRefusal(t, action+" text/plain", code, m, 415, "", "")
	}
	// nothing happened: the account exists with its password, the cross-site sign-up made none, no session
	if r := (accounts.Policy{}).Login(f.st, "jsonly", "dawngate1", sourceAddr(&http.Request{RemoteAddr: "127.0.0.1:1"}), t0); r.Code != 0 {
		t.Errorf("the account after the refusals: %+v", r)
	}
	if _, found, _ := f.st.Credentials("crosssite"); found {
		t.Error("a cross-site sign-up made an account")
	}
	if a, _, _ := f.st.PersonaByName("jsonly"); a.HideName {
		t.Error("a cross-site privacy change was stored")
	}
	// GET me from another site (a link that opens it): 403, not the player's data
	code, m, _ := f.jdo(f.c, "GET", accountPrefix+"me", nil, map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": ""})
	wantRefusal(t, "GET me cross-site", code, m, 403, "another site", "")
	// bodies that can't be read: 400
	for _, raw := range []string{"", "{", `{"name": "x", "password": "y", "extra": 1}`, `{"name": 5}`, `{} {}`, `[]`} {
		code, m, _ := f.jpost(f.c, "login", raw, nil)
		wantRefusal(t, fmt.Sprintf("login %q", raw), code, m, 400, "could not be read", "")
	}
	// a JSON content type with a charset is JSON
	code, m, _ = f.jpost(f.c, "login", login, map[string]string{"Content-Type": "application/json; charset=utf-8"})
	wantOK(t, "login with a charset", code, m)
	// unknown actions and methods
	code, m, _ = f.jdo(f.c, "POST", accountPrefix+"nothing", map[string]any{}, nil)
	wantRefusal(t, "unknown action", code, m, 404, "no such action", "")
	code, m, h := f.jdo(f.c, "GET", accountPrefix+"login", nil, nil)
	wantRefusal(t, "GET login", code, m, 405, "only POST", "")
	if h.Get("Allow") != "POST" {
		t.Errorf("GET login: Allow %q", h.Get("Allow"))
	}
	code, m, h = f.jdo(f.c, "PUT", accountPrefix+"me", map[string]any{}, nil)
	wantRefusal(t, "PUT me", code, m, 405, "", "")
	if h.Get("Allow") != "GET, HEAD, POST" {
		t.Errorf("PUT me: Allow %q", h.Get("Allow"))
	}
	// the public JSON's other paths are unchanged
	if code, _, _ := f.get(f.c, "/api/site/status"); code != 200 {
		t.Errorf("/api/site/status: %d", code)
	}
	if l := f.logText(); strings.Contains(l, "dawngate1") || strings.Contains(l, "dawngate2") {
		t.Errorf("a password in the log:\n%s", l)
	}
}

// Sign-up keeps the form's rules: the fields' refusals with their texts, the mode (closed, invite) and the per-address
// cap (behind the proxy, where the player's address is known).
func TestAccountSignup(t *testing.T) {
	f := newFixture(t, accounts.Open, nil)
	c := f.newClient()
	code, m, h := f.jpost(c, "signup", map[string]string{"name": "Signer", "display": "", "password": "dawngate1",
		"password2": "dawngate1"}, nil)
	wantOK(t, "signup", code, m)
	if m["loginName"] != "Signer" || m["displayName"] != "Signer" || playerCookie(h) != nil {
		t.Errorf("signup answer %v (a session cookie: %v)", m, playerCookie(h))
	}
	if !strings.Contains(f.logText(), "POST /api/site/account/signup -> 200: account") {
		t.Errorf("log:\n%s", f.logText())
	}
	for _, x := range []struct {
		what   string
		body   map[string]string
		code   int
		text   string
		field  string
		absent string
	}{
		{"passwords differ", map[string]string{"name": "other1", "password": "dawngate1", "password2": "dawngate2"}, 400,
			"two passwords differ", "password2", "other1"},
		{"short password", map[string]string{"name": "other2", "password": "short"}, 400, "A password has", "password", "other2"},
		{"taken name", map[string]string{"name": "SIGNER", "password": "dawngate1"}, 400, "login name is taken", "name", ""},
		{"bad name", map[string]string{"name": "a b", "password": "dawngate1"}, 400, "A login name has", "name", ""},
		{"bad display", map[string]string{"name": "other3", "display": "x y", "password": "dawngate1"}, 400,
			"A display name has", "display", "other3"},
		{"taken display", map[string]string{"name": "other4", "display": m["displayName"].(string), "password": "dawngate1"},
			400, "display name is taken", "display", "other4"},
	} {
		code, got, _ := f.jpost(c, "signup", x.body, nil)
		wantRefusal(t, x.what, code, got, x.code, x.text, x.field)
		if x.absent != "" {
			if _, found, _ := f.st.Credentials(x.absent); found {
				t.Errorf("%s: the account was made", x.what)
			}
		}
	}

	// closed: 403, no account
	g := newFixture(t, accounts.Closed, nil)
	code, m, _ = g.jpost(g.c, "signup", map[string]string{"name": "closed1", "password": "dawngate1"}, nil)
	wantRefusal(t, "closed", code, m, 403, "operator", "")
	// invite: no code, a wrong one, then a good one (one use)
	inv := newFixture(t, accounts.Invite, nil)
	codeText, _, err := accounts.NewInvite(inv.st, 1, time.Hour, "test", t0)
	if err != nil {
		t.Fatal(err)
	}
	code, m, _ = inv.jpost(inv.c, "signup", map[string]string{"name": "invited", "password": "dawngate1"}, nil)
	wantRefusal(t, "no code", code, m, 400, "invite code", "code")
	code, m, _ = inv.jpost(inv.c, "signup", map[string]string{"name": "invited", "password": "dawngate1", "code": "NOPE-NOPE"}, nil)
	wantRefusal(t, "wrong code", code, m, 400, "invite code", "code")
	code, m, _ = inv.jpost(inv.c, "signup", map[string]string{"name": "invited", "password": "dawngate1", "code": codeText}, nil)
	wantOK(t, "invited", code, m)
	code, m, _ = inv.jpost(inv.c, "signup", map[string]string{"name": "invited2", "password": "dawngate1", "code": codeText}, nil)
	wantRefusal(t, "used code", code, m, 400, "used up", "code")
}

// The per-address cap counts the player's address behind the proxy: the third account of a day is 429.
func TestAccountSignupCap(t *testing.T) {
	pf := newProxyFixture(t, func(c *Config) { c.Policy.SignupsPerAddress = 2 })
	post := func(name, from string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", pf.srv.URL+accountPrefix+"signup",
			strings.NewReader(fmt.Sprintf(`{"name": %q, "password": "dawngate1"}`, name)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "https://play.example.org")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		req.Header.Set("X-Forwarded-For", from)
		req.Header.Set("X-Forwarded-Proto", "https")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var m map[string]any
		json.NewDecoder(res.Body).Decode(&m)
		return res.StatusCode, m
	}
	for i, want := range []int{200, 200, 429} {
		code, m := post(fmt.Sprintf("capped%d", i), "203.0.113.9")
		if code != want || (want == 429 && !strings.Contains(fmt.Sprint(m["error"]), "made its accounts for today")) {
			t.Fatalf("signup %d: %d %v, want %d", i, code, m, want)
		}
	}
	if code, _ := post("capped9", "198.51.100.4"); code != 200 {
		t.Errorf("another address: %d", code)
	}
}

// The session: login (one text for a wrong name and a wrong password), the cookie, me, logout; a password change ends
// every session of the account (and its game sessions), the issue tracker shares the login.
func TestAccountSession(t *testing.T) {
	var ended []int64
	var mu sync.Mutex
	f := newFixture(t, accounts.Open, func(c *Config) {
		c.Issues = true
		c.EndSessions = func(id int64, why string) int {
			mu.Lock()
			ended = append(ended, id)
			mu.Unlock()
			return 1
		}
	})
	f.signupJSON("sessioned", "Sessioned", "dawngate1")
	f.signupJSON("bystander", "", "dawngate1")
	c := f.newClient()

	// no session: me is 401 {"ok": false} (GET and POST), never a redirect
	code, m, _ := f.jdo(c, "GET", accountPrefix+"me", nil, nil)
	wantRefusal(t, "me without a session", code, m, 401, "Not logged in", "")
	code, m, _ = f.jpost(c, "me", "", nil)
	wantRefusal(t, "POST me without a session", code, m, 401, "Not logged in", "")
	// the refusals of a login: one text for an unknown name and a wrong password
	code, wrongPW, _ := f.jpost(c, "login", map[string]string{"name": "sessioned", "password": "wrongpass"}, nil)
	wantRefusal(t, "wrong password", code, wrongPW, 401, "Wrong login name or password.", "password")
	code, unknown, _ := f.jpost(c, "login", map[string]string{"name": "nobody", "password": "dawngate1"}, nil)
	wantRefusal(t, "unknown name", code, unknown, 401, "Wrong login name or password.", "password")
	if fmt.Sprint(wrongPW) != fmt.Sprint(unknown) {
		t.Errorf("the two refusals differ: %v / %v", wrongPW, unknown)
	}

	// login: the cookie
	code, m, h := f.jpost(c, "login", map[string]string{"name": "SESSIONED", "password": "dawngate1"}, nil)
	wantOK(t, "login", code, m)
	if m["loginName"] != "sessioned" || m["displayName"] != "Sessioned" {
		t.Errorf("login answer %v", m)
	}
	ck := playerCookie(h)
	if ck == nil || !ck.Secure || !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Path != "/" || ck.Domain != "" ||
		ck.MaxAge != int(PlayerMax/time.Second) {
		t.Fatalf("the session cookie: %+v", ck)
	}
	// me: GET, POST {} and POST without a body
	for _, x := range []struct {
		method string
		body   any
	}{{"GET", nil}, {"POST", map[string]any{}}, {"POST", ""}} {
		code, m, h := f.jdo(c, x.method, accountPrefix+"me", x.body, nil)
		wantOK(t, x.method+" me", code, m)
		if m["loginName"] != "sessioned" || m["displayName"] != "Sessioned" || m["publicName"] != true ||
			fmt.Sprint(m["ratings"]) != "[]" || fmt.Sprint(m["games"]) != "[]" || h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s me: %v %v", x.method, m, h)
		}
	}
	// the issue tracker's pages take the same session
	if code, _, _ := f.get(c, "/issues"); code != 200 {
		t.Errorf("/issues with the site's session: %d", code)
	}
	// logout: me 401 again, the cookie cleared
	code, m, h = f.jpost(c, "logout", map[string]any{}, nil)
	wantOK(t, "logout", code, m)
	if ck := playerCookie(h); ck == nil || ck.MaxAge >= 0 {
		t.Errorf("logout's cookie: %+v", ck)
	}
	code, m, _ = f.jdo(c, "GET", accountPrefix+"me", nil, nil)
	wantRefusal(t, "me after the logout", code, m, 401, "", "")
	code, m, _ = f.jpost(c, "logout", map[string]any{}, nil)
	wantOK(t, "a second logout", code, m)

	// a password change ends every session of the account: this browser's, another one's, the game's; not another
	// account's
	f.jpost(c, "login", map[string]string{"name": "sessioned", "password": "dawngate1"}, nil)
	other := f.newClient()
	f.jpost(other, "login", map[string]string{"name": "sessioned", "password": "dawngate1"}, nil)
	by := f.newClient()
	f.jpost(by, "login", map[string]string{"name": "bystander", "password": "dawngate1"}, nil)
	code, m, _ = f.jpost(c, "password", map[string]string{"password": "dawngate1", "new": "dawngate2", "new2": "dawngate3"}, nil)
	wantRefusal(t, "new ones differ", code, m, 400, "differ", "new2")
	code, m, _ = f.jpost(c, "password", map[string]string{"password": "wrongpass", "new": "dawngate2"}, nil)
	wantRefusal(t, "wrong current", code, m, 401, "Wrong login name or password.", "password")
	code, m, _ = f.jpost(c, "password", map[string]string{"password": "dawngate1", "new": "short"}, nil)
	wantRefusal(t, "short new", code, m, 400, "A password has", "new")
	code, m, h = f.jpost(c, "password", map[string]string{"password": "dawngate1", "new": "dawngate2", "new2": "dawngate2"}, nil)
	wantOK(t, "change (the name from the session)", code, m)
	if ck := playerCookie(h); ck == nil || ck.MaxAge >= 0 {
		t.Errorf("the change's cookie: %+v", ck)
	}
	for name, b := range map[string]*http.Client{"this browser": c, "another browser": other} {
		code, m, _ := f.jdo(b, "GET", accountPrefix+"me", nil, nil)
		wantRefusal(t, "me after the change, "+name, code, m, 401, "", "")
	}
	if code, m, _ := f.jdo(by, "GET", accountPrefix+"me", nil, nil); code != 200 || m["loginName"] != "bystander" {
		t.Errorf("another account's session: %d %v", code, m)
	}
	cred, _, _ := f.st.Credentials("sessioned")
	mu.Lock()
	if len(ended) != 1 || ended[0] != cred.UserID {
		t.Errorf("game sessions ended: %v", ended)
	}
	mu.Unlock()
	code, m, _ = f.jpost(c, "login", map[string]string{"name": "sessioned", "password": "dawngate1"}, nil)
	wantRefusal(t, "the old password", code, m, 401, "", "password")
	code, m, _ = f.jpost(c, "login", map[string]string{"name": "sessioned", "password": "dawngate2"}, nil)
	wantOK(t, "the new password", code, m)
	if !strings.Contains(f.logText(), "changed its password; its 1 game session(s) end now") {
		t.Errorf("log:\n%s", f.logText())
	}

	// a ban ends the session at once; a disabled account can't log in (its text only after the right password)
	accounts.SetStatus(f.st, "sessioned", store.StatusBanned)
	code, m, _ = f.jdo(c, "GET", accountPrefix+"me", nil, nil)
	wantRefusal(t, "me after a ban", code, m, 401, "", "")
	code, m, _ = f.jpost(c, "login", map[string]string{"name": "sessioned", "password": "dawngate2"}, nil)
	wantRefusal(t, "banned login", code, m, 403, "banned", "")
	code, m, _ = f.jpost(c, "login", map[string]string{"name": "sessioned", "password": "wrongpass"}, nil)
	wantRefusal(t, "banned, wrong password", code, m, 401, "Wrong login name or password.", "password")
}

// data and delete: the password always, the name from the session or the body; the export in the answer; the deletion
// with its confirm ends the sessions.
func TestAccountDataAndDelete(t *testing.T) {
	var ended []int64
	f := newFixture(t, accounts.Open, func(c *Config) {
		c.EndSessions = func(id int64, why string) int { ended = append(ended, id); return 0 }
	})
	f.signupJSON("exporter", "Exporter", "dawngate1")
	cred, _, _ := f.st.Credentials("exporter")
	c := f.newClient()

	// without a session the name is needed (an empty one is a wrong pair)
	code, m, _ := f.jpost(c, "data", map[string]string{"password": "dawngate1"}, nil)
	wantRefusal(t, "data without a name", code, m, 401, "Wrong login name or password.", "password")
	code, m, _ = f.jpost(c, "data", map[string]string{"name": "exporter", "password": "wrongpass"}, nil)
	wantRefusal(t, "data, wrong password", code, m, 401, "Wrong login name or password.", "password")
	code, m, _ = f.jpost(c, "data", map[string]string{"name": "exporter", "password": "dawngate1"}, nil)
	wantOK(t, "data by name", code, m)
	data, _ := m["data"].(map[string]any)
	acct, _ := data["account"].(map[string]any)
	if m["file"] != fmt.Sprintf("dawngate-account-%d.json", cred.UserID) || data["status"] != "active" ||
		acct["email"] != "exporter" || data["server"] != "Dawngate restoration server test" {
		t.Errorf("data: %v", m)
	}
	raw, _ := json.Marshal(m)
	if strings.Contains(string(raw), "argon2") {
		t.Error("the export holds the password hash")
	}
	// logged in: the name comes from the session, the password is still asked
	f.jpost(c, "login", map[string]string{"name": "exporter", "password": "dawngate1"}, nil)
	code, m, _ = f.jpost(c, "data", map[string]string{"password": "dawngate1"}, nil)
	wantOK(t, "data by the session", code, m)
	code, m, _ = f.jpost(c, "data", map[string]string{}, nil)
	wantRefusal(t, "data by the session without the password", code, m, 401, "", "password")
	// the old form's download stays
	if code, _, h := f.submit(f.c, "/account/data", map[string]string{"name": "exporter", "password": "dawngate1"}); code != 200 ||
		!strings.Contains(h.Get("Content-Disposition"), "attachment") {
		t.Errorf("the form's download: %d %v", code, h)
	}

	// delete: the confirm, the password, then deleted: the sessions end
	code, m, _ = f.jpost(c, "delete", map[string]any{"password": "dawngate1"}, nil)
	wantRefusal(t, "delete unconfirmed", code, m, 400, "confirm", "confirm")
	code, m, _ = f.jpost(c, "delete", map[string]any{"password": "dawngate1", "confirm": false}, nil)
	wantRefusal(t, "delete confirm false", code, m, 400, "confirm", "confirm")
	code, m, _ = f.jpost(c, "delete", map[string]any{"password": "wrongpass", "confirm": true}, nil)
	wantRefusal(t, "delete, wrong password", code, m, 401, "Wrong login name or password.", "password")
	if _, found, _ := f.st.Credentials("exporter"); !found {
		t.Fatal("deleted by a refused request")
	}
	f.site.siteCache.put("/api/site/games?", []byte("{}"), t0, t0.Add(time.Hour))
	code, m, h := f.jpost(c, "delete", map[string]any{"password": "dawngate1", "confirm": true}, nil)
	wantOK(t, "delete", code, m)
	if ck := playerCookie(h); ck == nil || ck.MaxAge >= 0 {
		t.Errorf("the deletion's cookie: %+v", ck)
	}
	if _, found, _ := f.st.Credentials("exporter"); found {
		t.Error("the login name still exists")
	}
	if a, _ := f.st.Account(cred.UserID); a.Personas[0].Name != store.DeletedName {
		t.Errorf("after the deletion: %+v", a.Personas)
	}
	if len(ended) != 1 || ended[0] != cred.UserID || f.site.siteCache.size() != 0 {
		t.Errorf("game sessions ended %v, the cache %d", ended, f.site.siteCache.size())
	}
	code, m, _ = f.jdo(c, "GET", accountPrefix+"me", nil, nil)
	wantRefusal(t, "me after the deletion", code, m, 401, "", "")
}

// The opt-out: the session needed, the value stored and read back by me, the export and the admin's summary, the
// public cache dropped; the form does the same with the name and password.
func TestAccountPrivacy(t *testing.T) {
	f := newFixture(t, accounts.Open, nil)
	f.signupJSON("private1", "Private1", "dawngate1")
	cred, _, _ := f.st.Credentials("private1")
	c := f.newClient()
	code, m, _ := f.jpost(c, "privacy", map[string]any{"publicName": false}, nil)
	wantRefusal(t, "privacy without a session", code, m, 401, "Not logged in", "")
	f.jpost(c, "login", map[string]string{"name": "private1", "password": "dawngate1"}, nil)
	code, m, _ = f.jpost(c, "privacy", map[string]any{}, nil)
	wantRefusal(t, "privacy without a value", code, m, 400, "publicName", "publicName")
	code, m, _ = f.jpost(c, "privacy", `{"publicName": "no"}`, nil)
	wantRefusal(t, "privacy, a string", code, m, 400, "could not be read", "")

	f.site.siteCache.put("/api/site/leaderboard?", []byte("{}"), t0, t0.Add(time.Hour))
	code, m, _ = f.jpost(c, "privacy", map[string]any{"publicName": false}, nil)
	wantOK(t, "hide", code, m)
	if m["publicName"] != false || f.site.siteCache.size() != 0 {
		t.Errorf("hide: %v, cache %d", m, f.site.siteCache.size())
	}
	if a, _ := f.st.Account(cred.UserID); !a.HideName {
		t.Error("not stored")
	}
	if hid, _ := f.st.HiddenPersonas(); len(hid) != 1 {
		t.Errorf("hidden personas %v", hid)
	}
	if _, m, _ := f.jdo(c, "GET", accountPrefix+"me", nil, nil); m["publicName"] != false || m["displayName"] != "Private1" {
		t.Errorf("me after hiding: %v", m)
	}
	_, m, _ = f.jpost(c, "data", map[string]string{"password": "dawngate1"}, nil)
	if acct := m["data"].(map[string]any)["account"].(map[string]any); acct["hideName"] != true {
		t.Errorf("the export: %v", acct)
	}
	if !strings.Contains(f.logText(), fmt.Sprintf("account %d: its name hidden on the public site", cred.UserID)) {
		t.Errorf("log:\n%s", f.logText())
	}
	code, m, _ = f.jpost(c, "privacy", map[string]any{"publicName": true}, nil)
	wantOK(t, "show", code, m)
	if a, _ := f.st.Account(cred.UserID); a.HideName {
		t.Error("still hidden")
	}

	// the form: no choice, a wrong password, then hidden
	if code, body, _ := f.get(f.c, "/account/privacy"); code != 200 || !strings.Contains(body, `name="show" value="off"`) {
		t.Errorf("the form: %d", code)
	}
	if code, _, _ := f.submit(f.c, "/account/privacy", map[string]string{"name": "private1", "password": "dawngate1"}); code != 400 {
		t.Errorf("no choice: %d", code)
	}
	if code, body, _ := f.submit(f.c, "/account/privacy", map[string]string{"name": "private1", "password": "wrongpass",
		"show": "off"}); code != 401 || !strings.Contains(body, "Wrong login name or password") {
		t.Errorf("wrong password: %d", code)
	}
	if code, body, _ := f.submit(f.c, "/account/privacy", map[string]string{"name": "private1", "password": "dawngate1",
		"show": "off"}); code != 200 || !strings.Contains(body, HiddenName) {
		t.Errorf("hide by the form: %d\n%s", code, body)
	}
	if a, _ := f.st.Account(cred.UserID); !a.HideName {
		t.Error("the form didn't store it")
	}
	// the default privacy text names it
	if _, body, _ := f.get(f.c, "/privacy"); !strings.Contains(body, `href="/account/privacy"`) || !strings.Contains(body, HiddenName) {
		t.Errorf("the privacy text:\n%s", body)
	}
	// with dgserver's pages off the form is gone, the JSON stays
	g := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff = true })
	if code, _, _ := g.get(g.c, "/account/privacy"); code != 404 {
		t.Errorf("pages off: the form %d", code)
	}
	g.signupJSON("private2", "", "dawngate1")
	code, m, _ = g.jpost(g.c, "login", map[string]string{"name": "private2", "password": "dawngate1"}, nil)
	wantOK(t, "pages off: login", code, m)
	code, m, _ = g.jpost(g.c, "privacy", map[string]any{"publicName": false}, nil)
	wantOK(t, "pages off: privacy", code, m)
}

// The limits: the forms' rate on every POST but me (429 with Retry-After), the game login's limiter on the password
// checks (asked first, told the result).
func TestAccountLimits(t *testing.T) {
	lim := &fakeLimits{fails: map[string]int{}}
	f := newFixture(t, accounts.Open, func(c *Config) { c.Limits = lim })
	f.signupJSON("limitedj", "", "dawngate1")
	for i := 0; i < 2; i++ {
		code, m, _ := f.jpost(f.c, "login", map[string]string{"name": "LimitedJ", "password": "wrong-one"}, nil)
		wantRefusal(t, fmt.Sprintf("wrong %d", i), code, m, 401, "", "password")
	}
	code, m, h := f.jpost(f.c, "login", map[string]string{"name": "limitedj", "password": "dawngate1"}, nil)
	wantRefusal(t, "locked", code, m, 429, "Too many attempts", "")
	if h.Get("Retry-After") != "30" {
		t.Errorf("Retry-After %q", h.Get("Retry-After"))
	}
	want := []string{"login 127.0.0.1 ", "login 127.0.0.1 limitedj", "done 127.0.0.1 limitedj false",
		"login 127.0.0.1 limitedj", "done 127.0.0.1 limitedj false", "login 127.0.0.1 limitedj"}
	if got := strings.Join(lim.calls[:len(want)], "|"); got != strings.Join(want, "|") {
		t.Errorf("limiter calls:\n%s\nwant\n%s", strings.Join(lim.calls, "\n"), strings.Join(want, "\n"))
	}
	for _, x := range []struct {
		action string
		body   map[string]any
	}{
		{"password", map[string]any{"name": "limitedj", "password": "dawngate1", "new": "dawngate2"}},
		{"data", map[string]any{"name": "limitedj", "password": "dawngate1"}},
		{"delete", map[string]any{"name": "limitedj", "password": "dawngate1", "confirm": true}},
	} {
		code, m, _ := f.jpost(f.c, x.action, x.body, nil)
		wantRefusal(t, x.action+" locked", code, m, 429, "Too many attempts", "")
	}
	if _, found, _ := f.st.Credentials("limitedj"); !found {
		t.Error("deleted while locked")
	}

	// the site's own per-address rate, always on; me doesn't take from it
	g := newFixture(t, accounts.Open, func(c *Config) { c.FormRate = Rate{PerMinute: 1, Burst: 2} })
	for i := 0; i < 2; i++ {
		if code, _, _ := g.jpost(g.c, "logout", map[string]any{}, nil); code != 200 {
			t.Fatalf("logout %d: %d", i, code)
		}
	}
	code, m, h = g.jpost(g.c, "login", map[string]string{"name": "x", "password": "dawngate1"}, nil)
	wantRefusal(t, "the form rate", code, m, 429, "Too many attempts", "")
	if h.Get("Retry-After") != "60" || !strings.Contains(g.logText(), "refused: the address's form rate") {
		t.Errorf("Retry-After %q\n%s", h.Get("Retry-After"), g.logText())
	}
	for i := 0; i < 5; i++ {
		if code, _, _ := g.jdo(g.c, "GET", accountPrefix+"me", nil, nil); code != 401 {
			t.Errorf("me %d while the rate is spent: %d", i, code)
		}
	}
}

// The admin's account view shows the opt-out and sets it (audited); a deleted account can't be changed.
func TestAdminPublicName(t *testing.T) {
	af := newAdminFixture(t, nil)
	af.login(af.c)
	id := fmt.Sprint(af.player.UserID)
	_, body, _ := af.get(af.c, "/admin/accounts?q=player1")
	if !strings.Contains(body, "Hide the name") || strings.Contains(body, "hidden on the public site") {
		t.Errorf("before:\n%s", body)
	}
	code, body, _ := af.adminPost(af.c, "/admin/accounts/publicname", map[string]string{"id": id, "show": "off", "q": "player1"})
	if code != 200 || !strings.Contains(body, "hidden on the public site") || !strings.Contains(body, "Show the name") {
		t.Fatalf("hide: %d\n%s", code, body)
	}
	if a, _ := af.st.Account(af.player.UserID); !a.HideName {
		t.Error("not stored")
	}
	if e := af.lastAudit(); e.Action != "public name" || !strings.Contains(e.Detail, "hidden") {
		t.Errorf("audit %+v", e)
	}
	if code, _, _ := af.adminPost(af.c, "/admin/accounts/publicname", map[string]string{"id": id, "show": "on"}); code != 200 {
		t.Errorf("show: %d", code)
	}
	if a, _ := af.st.Account(af.player.UserID); a.HideName {
		t.Error("still hidden")
	}
	for _, fields := range []map[string]string{{"id": id, "show": "maybe"}, {"show": "off"}, {"id": "999999", "show": "off"}} {
		if code, _, _ := af.adminPost(af.c, "/admin/accounts/publicname", fields); code != 400 {
			t.Errorf("%v: %d", fields, code)
		}
	}
	// without an admin session: refused
	other := af.newClient()
	if code, _, _ := af.post(other, "/admin/accounts/publicname", url.Values{"id": {id}, "show": {"off"}}, nil); code != 403 {
		t.Errorf("no session: %d", code)
	}
}
