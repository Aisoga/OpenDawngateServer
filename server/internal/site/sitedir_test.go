package site

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
)

// writeSite writes files (name -> content, "/" separated) under dir.
func writeSite(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The old pages for players are gone with PagesOff; the endpoints, the admin page, the issue tracker and the client
// package's file answer as before.
func TestPagesOff(t *testing.T) {
	tf := newTrackerFixture(t, func(c *Config) {
		c.PagesOff = true
		c.Download = &Download{Path: "/dawngate/download/OpenDawngate-test.zip", File: "OpenDawngate-test.zip",
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "zip") }),
			State:   func() (string, string) { return "ab:cd", "" }}
	})
	for _, p := range []string{"/", "/signup", "/password", "/account/password", "/account/delete", "/account/data",
		"/status", "/privacy", "/terms", "/download", "/site.css"} {
		if code, body, _ := tf.get(tf.c, p); code != 404 || !strings.Contains(body, "There is no page here.") {
			t.Errorf("GET %s with the pages off: %d", p, code)
		}
	}
	for _, p := range []string{"/signup", "/account/password", "/account/delete", "/account/data"} {
		if code, _, _ := tf.post(tf.c, p, nil, nil); code != 404 {
			t.Errorf("POST %s with the pages off: %d", p, code)
		}
	}
	for p, want := range map[string]string{"/status.json": `"playersOnline":2`, "/dawngate/download/OpenDawngate-test.zip": "zip",
		"/admin": "<form", "/issues/login": "<form", StylePath: "body"} {
		if code, body, _ := tf.get(tf.c, p); code != 200 || !strings.Contains(body, want) {
			t.Errorf("GET %s with the pages off: %d %q", p, code, body)
		}
	}
	if code, body, _ := tf.api("GET", "/api/issues", tf.token, "", ""); code != 200 || !strings.Contains(body, `"id"`) {
		t.Errorf("the API with the pages off: %d %s", code, body)
	}
	if code, _, _ := tf.api("GET", "/api/issues", "", "", ""); code != 401 {
		t.Errorf("the API without a token: %d", code)
	}
	// the admin and issues pages link the stylesheet that stays
	if _, body, _ := tf.get(tf.c, "/admin"); !strings.Contains(body, `href="`+StylePath+`"`) {
		t.Error("the admin page doesn't link " + StylePath)
	}
}

// The site folder: clean addresses, the index, the 404 page, HEAD, 405, the headers, no dotfile and no path outside
// the folder, dgserver's own addresses never from the folder, a changed file served new.
func TestSiteFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "site")
	writeSite(t, root, map[string]string{"outside.txt": "SECRET-OUTSIDE"})
	writeSite(t, dir, map[string]string{
		"index.html": "<p>home</p>", "about.html": "<p>about</p>", "docs/index.html": "<p>docs</p>",
		"assets/app-1234.js": "console.log(1)", "assets/style.css": "body{}", "favicon.ico": "ico",
		"404.html": "<p>lost</p>", ".env": "SECRET-DOT", ".git/config": "SECRET-GIT", "sub/.hidden.html": "SECRET-HIDDEN",
		"api.html": "SECRET-API", "admin.html": "SECRET-ADMIN", "admin/index.html": "SECRET-ADMIN", "issues.html": "SECRET-ISSUES",
		"status.json": "SECRET-STATUS", "dawngate/x.html": "SECRET-DG", "data.json": `{"a":1}`,
	})
	f := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff, c.SiteDir, c.HSTS = true, dir, true })
	for p, want := range map[string]string{"/": "<p>home</p>", "/about": "<p>about</p>", "/about.html": "<p>about</p>",
		"/about/": "<p>about</p>", "/docs": "<p>docs</p>", "/docs/": "<p>docs</p>", "/index": "<p>home</p>",
		"/assets/app-1234.js": "console.log(1)", "/favicon.ico": "ico"} {
		code, body, h := f.get(f.c, p)
		if code != 200 || body != want {
			t.Errorf("GET %s: %d %q", p, code, body)
		}
		if h.Get("Content-Security-Policy") != SiteCSP || h.Get("X-Content-Type-Options") != "nosniff" ||
			h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" ||
			h.Get("Strict-Transport-Security") == "" || h.Get("Last-Modified") == "" {
			t.Errorf("GET %s: headers %v", p, h)
		}
		cache := "no-cache"
		if strings.HasPrefix(p, "/assets/") {
			cache = "public, max-age=31536000, immutable"
		}
		if h.Get("Cache-Control") != cache {
			t.Errorf("GET %s: Cache-Control %q", p, h.Get("Cache-Control"))
		}
	}
	for p, ct := range map[string]string{"/": "text/html; charset=utf-8", "/assets/app-1234.js": "text/javascript; charset=utf-8",
		"/assets/style.css": "text/css; charset=utf-8", "/data.json": "application/json"} {
		if _, _, h := f.get(f.c, p); h.Get("Content-Type") != ct {
			t.Errorf("GET %s: Content-Type %q", p, h.Get("Content-Type"))
		}
	}
	// misses and refused names: the folder's 404 page with status 404
	for _, p := range []string{"/nothing", "/docs/nothing", "/.env", "/.git/config", "/sub/.hidden", "/sub/.hidden.html",
		"/%2eenv", "/404x"} {
		code, body, h := f.get(f.c, p)
		if code != 404 || body != "<p>lost</p>" || h.Get("Content-Security-Policy") != SiteCSP ||
			h.Get("Cache-Control") != "no-cache" {
			t.Errorf("GET %s: %d %q %v", p, code, body, h)
		}
	}
	// dgserver's own addresses never come from the folder, also with the feature behind them off
	for _, p := range []string{"/api", "/api/x", "/admin", "/admin/", "/issues", "/status.json", "/dawngate/x"} {
		code, body, h := f.get(f.c, p)
		if p == "/status.json" {
			if code != 200 || !strings.Contains(body, "playersOnline") {
				t.Errorf("GET %s: %d %q", p, code, body)
			}
			continue
		}
		if code != 404 || strings.Contains(body, "SECRET") || h.Get("Content-Security-Policy") == SiteCSP {
			t.Errorf("GET %s: %d %q", p, code, body)
		}
	}
	// HEAD: the headers, no body
	req, _ := http.NewRequest("HEAD", f.srv.URL+"/about", nil)
	res, err := f.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || len(b) != 0 || res.ContentLength != int64(len("<p>about</p>")) {
		t.Errorf("HEAD /about: %d %d %q", res.StatusCode, res.ContentLength, b)
	}
	// other methods: 405 with Allow
	for _, m := range []string{"POST", "PUT", "DELETE", "OPTIONS"} {
		req, _ := http.NewRequest(m, f.srv.URL+"/about", strings.NewReader("x=1"))
		res, err := f.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 405 || res.Header.Get("Allow") != "GET, HEAD" {
			t.Errorf("%s /about: %d %q", m, res.StatusCode, res.Header.Get("Allow"))
		}
	}
	// Last-Modified: a conditional request gets 304
	_, _, h := f.get(f.c, "/about")
	req, _ = http.NewRequest("GET", f.srv.URL+"/about", nil)
	req.Header.Set("If-Modified-Since", h.Get("Last-Modified"))
	if res, err := f.c.Do(req); err != nil || res.StatusCode != 304 {
		t.Errorf("If-Modified-Since: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	// a file changed on disk is served new, without a restart
	writeSite(t, dir, map[string]string{"about.html": "<p>about, new</p>"})
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(dir, "about.html"), later, later)
	if code, body, _ := f.get(f.c, "/about"); code != 200 || body != "<p>about, new</p>" {
		t.Errorf("changed /about: %d %q", code, body)
	}
	// no 404.html: a line of text
	os.Remove(filepath.Join(dir, "404.html"))
	if code, body, _ := f.get(f.c, "/nothing"); code != 404 || !strings.Contains(body, "Not found.") {
		t.Errorf("no 404.html: %d %q", code, body)
	}
	if strings.Contains(f.logText(), "SECRET") {
		t.Error("a secret in the log")
	}
}

// Paths outside the folder: dot-dot, encoded, with backslashes, absolute and Windows names, on the wire (the mux
// cleans or redirects some first) and straight into the handler.
func TestSiteFolderTraversal(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "site")
	writeSite(t, root, map[string]string{"outside.txt": "SECRET-OUTSIDE", "outside.html": "SECRET-OUTSIDE"})
	writeSite(t, dir, map[string]string{"index.html": "home", "sub/a.html": "a", "404.html": "lost"})
	f := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff, c.SiteDir = true, dir })
	raw := []string{"/../outside.txt", "/..%2foutside.txt", "/%2e%2e/outside.txt", "/%2e%2e%2foutside.txt",
		"/sub/../../outside.txt", "/sub/%2e%2e/%2e%2e/outside", "/..%5coutside.txt", "/sub/..%5c..%5coutside.txt",
		"/%5c..%5coutside.txt", "/..\\outside.txt", "/sub\\..\\..\\outside.txt", "/" + filepath.ToSlash(root) + "/outside.txt",
		"/C:/Windows/win.ini", "/C:%5cWindows%5cwin.ini", "/index.html::$DATA", "/NUL", "/con.html", "/sub/a.html%00",
		"//outside.txt", "/./outside.txt"}
	addr := strings.TrimPrefix(f.srv.URL, "https://")
	for _, p := range raw {
		code, body := rawGet(t, addr, p)
		if code == 200 && body != "home" || strings.Contains(body, "SECRET") {
			t.Errorf("GET %s on the wire: %d %q", p, code, body)
		}
	}
	for _, p := range []string{"/../outside.txt", "/..\\outside.txt", "/sub/../../outside", "/sub\\..\\..\\outside.txt",
		"/" + filepath.ToSlash(root) + "/outside.txt", "/" + root + "\\outside.txt", "/C:\\outside.txt", "/c:outside.txt",
		"/index.html:$DATA", "/NUL", "/com1.html", "/a\x00b"} {
		r := httptest.NewRequest("GET", "/", nil)
		r.URL.Path = p
		w := httptest.NewRecorder()
		f.site.siteFolder(w, r)
		if w.Code != 404 || strings.Contains(w.Body.String(), "SECRET") {
			t.Errorf("siteFolder %q: %d %q", p, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"/", "/sub/a", "/sub/a.html"} {
		if code, _, _ := f.get(f.c, p); code != 200 {
			t.Errorf("GET %s: %d", p, code)
		}
	}
}

// rawGet sends path as it is (no cleaning by the client) over TLS and returns the status and the body.
func rawGet(t *testing.T, addr, path string) (int, string) {
	t.Helper()
	conn, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", path, addr)
	res, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b)
}

// dirLink makes link point at the folder target: a symbolic link, or on Windows without the right to make one a
// directory junction (mklink /J needs no privilege).
func dirLink(target, link string) error {
	err := os.Symlink(target, link)
	if err != nil && runtime.GOOS == "windows" {
		if out, jerr := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); jerr != nil {
			return fmt.Errorf("%v; mklink /J: %v %s", err, jerr, out)
		}
		return nil
	}
	return err
}

// A release is switched by pointing a link at another folder: the next request serves the new one.
func TestSiteFolderLink(t *testing.T) {
	root := t.TempDir()
	writeSite(t, root, map[string]string{"r1/index.html": "release 1", "r2/index.html": "release 2"})
	link := filepath.Join(root, "current")
	if err := dirLink(filepath.Join(root, "r1"), link); err != nil {
		t.Skipf("no link to a folder here: %v", err)
	}
	f := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff, c.SiteDir = true, link })
	if _, body, _ := f.get(f.c, "/"); body != "release 1" {
		t.Errorf("before: %q", body)
	}
	next := filepath.Join(root, "next")
	if err := dirLink(filepath.Join(root, "r2"), next); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, link); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := f.get(f.c, "/"); body != "release 2" {
		t.Errorf("after: %q", body)
	}
}

// With the pages on, the folder fills every address dgserver's pages leave free.
func TestSiteFolderBesidePages(t *testing.T) {
	dir := t.TempDir()
	writeSite(t, dir, map[string]string{"index.html": "folder home", "signup.html": "folder signup", "wiki.html": "wiki"})
	f := newFixture(t, accounts.Open, func(c *Config) { c.SiteDir = dir })
	if code, body, h := f.get(f.c, "/"); code != 200 || !strings.Contains(body, "<html") || h.Get("Cache-Control") != "no-store" {
		t.Errorf("/: %d %v", code, h)
	}
	if _, body, _ := f.get(f.c, "/signup"); !strings.Contains(body, "csrf") {
		t.Errorf("/signup isn't dgserver's form: %q", body)
	}
	if code, body, h := f.get(f.c, "/wiki"); code != 200 || body != "wiki" || h.Get("Content-Security-Policy") != SiteCSP {
		t.Errorf("/wiki: %d %q", code, body)
	}
	for _, p := range []string{"/site.css", StylePath} {
		if code, _, _ := f.get(f.c, p); code != 200 {
			t.Errorf("%s: %d", p, code)
		}
	}
}

func TestSiteName(t *testing.T) {
	for p, want := range map[string]string{"/": "", "/a": "a", "/a/b.html": "a/b.html", "/a/": "a"} {
		if got, ok := siteName(p); !ok || got != want {
			t.Errorf("siteName(%q) = %q %v", p, got, ok)
		}
	}
	for _, p := range []string{"/..", "/a/../b", "/a\\b", "/.x", "/a/.x/b", "/a//b", "/c:x", "/a\x00", "/./a"} {
		if _, ok := siteName(p); ok {
			t.Errorf("siteName(%q) allowed", p)
		}
	}
}
