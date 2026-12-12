package dgserver

import (
	"crypto/tls"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/site"
	"dawngate/server/internal/sitelinks"
)

// dgserver with its own pages off and a site folder: the folder answers the login screen's links, the endpoints
// stay, and the HTTP port's /dawngate/<page> redirects still point at the same addresses.
func TestWebsiteSiteDir(t *testing.T) {
	folder := t.TempDir()
	files := map[string]string{"index.html": "own home", "signup.html": "own signup", "password.html": "own password",
		"terms.html": "own terms", "privacy.html": "own privacy", "download.html": "own download", "404.html": "own 404"}
	for n, b := range files {
		if err := os.WriteFile(filepath.Join(folder, n), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config{bind: "127.0.0.1", certs: testCerts(t), logDir: t.TempDir(), dataDir: t.TempDir(),
		web: websiteConfig{siteDir: folder, pagesOff: true}}
	in := startWeb(t, &cfg)
	defer in.stop()
	base := "https://127.0.0.1:" + strconv.Itoa(cfg.web.port) + "/"
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(u string) (int, string, http.Header) {
		t.Helper()
		res, err := c.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header
	}
	for _, p := range append(append([]string(nil), sitelinks.Pages...), site.PageDownload) {
		name := p
		if name == "" {
			name = "index"
		}
		code, body, h := get(base + p)
		if code != 200 || body != files[name+".html"] || h.Get("Content-Security-Policy") != site.SiteCSP {
			t.Errorf("/%s: %d %q", p, code, body)
		}
	}
	if code, body, _ := get(base + "account/password"); code != 404 || body != "own 404" {
		t.Errorf("/account/password: %d %q", code, body)
	}
	if code, body, _ := get(base + "status.json"); code != 200 || !strings.Contains(body, `"playersOnline":0`) {
		t.Errorf("/status.json: %d %q", code, body)
	}
	// the HTTP port's redirects stay and reach the folder's pages
	hp := in.ports[3]
	for _, p := range sitelinks.Pages {
		res, err := c.Get("http://127.0.0.1:" + strconv.Itoa(hp) + "/" + sitelinks.FallbackPrefix + p)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 302 || res.Header.Get("Location") != base+p {
			t.Errorf("/dawngate/%s: %d %s", p, res.StatusCode, res.Header.Get("Location"))
		}
	}
	in.stop()
	in = &instance{log: in.log}
	b, _ := os.ReadFile(in.log.Path)
	for _, want := range []string{"the operator's site from " + folder + " (read per request)",
		"dgserver's own pages off (--web-pages off", "/issues goes to the site's /rules)", "[web] 127.0.0.1 GET /signup -> 200"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("log lacks %q", want)
		}
	}
}

func TestWebsiteSiteDirFlags(t *testing.T) {
	folder := t.TempDir()
	missing := filepath.Join(folder, "missing")
	file := filepath.Join(folder, "index.html")
	os.WriteFile(file, []byte("x"), 0o644)
	for _, args := range [][]string{
		{"--web-port", "8443", "--web-site-dir", missing}, // no such folder
		{"--web-port", "8443", "--web-site-dir", file},    // a file, not a folder
		{"--web-port", "8443", "--web-pages", "maybe"},    // on or off
	} {
		if code := Main(append(args, "--print-ports")); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	for _, args := range [][]string{
		{"--web-port", "8443", "--web-site-dir", folder, "--web-pages", "off"},
		{"--web-port", "8443", "--web-pages", "off"}, // the endpoints alone
		{"--web-port", "8443", "--web-pages", "on"},
		{"--web-port", "0", "--web-site-dir", missing}, // no website: nothing to check
	} {
		if code := Main(append(args, "--print-ports")); code != 0 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	// the defaults: no folder, the pages on; a relative folder is made absolute
	wc := websiteConfig{port: 8443}
	if err := checkWebSite(&wc); err != nil || wc.siteDir != "" || wc.pagesOff || wc.siteNote() != "" {
		t.Errorf("defaults: %+v %v", wc, err)
	}
	wd, _ := os.Getwd()
	rel, err := filepath.Rel(wd, folder)
	if err != nil {
		t.Skip(err)
	}
	wc = websiteConfig{port: 8443, siteDir: rel}
	if err := checkWebSite(&wc); err != nil || wc.siteDir != folder {
		t.Errorf("relative: %q %v", wc.siteDir, err)
	}
}
