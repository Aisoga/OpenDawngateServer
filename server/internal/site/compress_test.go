package site

import (
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
)

// rawClient is the fixture's client without Go's transparent gzip (it would ask for gzip and unpack it unseen).
func rawClient(f *fixture) *http.Client {
	c := f.srv.Client()
	tr := c.Transport.(*http.Transport).Clone()
	tr.DisableCompression = true
	return &http.Client{Transport: tr}
}

func rawDo(t *testing.T, c *http.Client, method, url string, hdr map[string]string) (int, []byte, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header
}

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// SITEREH: the site folder's text goes out gzipped to a browser that accepts it (compressed once, kept by the file's
// version), with Vary, its own ETag and length; ranges, pictures, small files and clients without gzip get the file as
// it is; 304 works for both variants.
func TestSiteFolderGzip(t *testing.T) {
	dir := t.TempDir()
	js := strings.Repeat("function dawngate(){return 'the shapers';}\n", 200)
	html := "<!doctype html>" + strings.Repeat("<p>Dawngate wiki page text.</p>\n", 100)
	pic := make([]byte, 4000)
	rand.New(rand.NewSource(1)).Read(pic)
	writeSite(t, dir, map[string]string{"index.html": html, "assets/app-1.js": js, "assets/pic-1.png": string(pic),
		"small.css": "body{}", "data.json": `{"a":"` + strings.Repeat("x", 3000) + `"}`})
	f := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff, c.SiteDir = true, dir })
	c := rawClient(f)
	gz := map[string]string{"Accept-Encoding": "gzip, deflate, br, zstd"}

	code, b, h := rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", gz)
	if code != 200 || h.Get("Content-Encoding") != "gzip" || gunzip(t, b) != js || h.Get("Content-Length") != strconv.Itoa(len(b)) ||
		!strings.Contains(h.Get("Vary"), "Accept-Encoding") || !strings.HasSuffix(h.Get("Etag"), `-gz"`) ||
		h.Get("Cache-Control") != "public, max-age=31536000, immutable" || h.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Fatalf("gzip js: %d %v (%d bytes)", code, h, len(b))
	}
	if len(b) >= len(js)/4 {
		t.Errorf("gzip js: %d of %d bytes", len(b), len(js))
	}
	gzTag := h.Get("Etag")
	code, b, h = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", nil)
	if code != 200 || h.Get("Content-Encoding") != "" || string(b) != js || !strings.Contains(h.Get("Vary"), "Accept-Encoding") ||
		strings.HasSuffix(h.Get("Etag"), `-gz"`) || h.Get("Etag") == "" {
		t.Fatalf("identity js: %d %v", code, h)
	}
	plainTag := h.Get("Etag")
	if code, _, _ = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", map[string]string{"Accept-Encoding": "gzip;q=0, br"}); code != 200 {
		t.Fatal(code)
	}
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", map[string]string{"Accept-Encoding": "gzip;q=0"}); h.Get("Content-Encoding") != "" || string(b) != js {
		t.Errorf("q=0: %v", h)
	}
	// a range: the file's own bytes
	code, b, h = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-7"})
	if code != 206 || string(b) != js[:8] || h.Get("Content-Encoding") != "" {
		t.Errorf("range: %d %q %v", code, b, h)
	}
	// 304 for each variant with its own tag; the other variant's tag gets the whole file
	if code, _, h = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": gzTag}); code != 304 || h.Get("Content-Encoding") != "" {
		t.Errorf("304 gz: %d %v", code, h)
	}
	if code, _, _ = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", map[string]string{"If-None-Match": plainTag}); code != 304 {
		t.Errorf("304 plain: %d", code)
	}
	if code, b, _ = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", map[string]string{"Accept-Encoding": "gzip", "If-None-Match": plainTag}); code != 200 || gunzip(t, b) != js {
		t.Errorf("other tag: %d", code)
	}
	// HEAD: the compressed length, no body
	code, b, h = rawDo(t, c, "HEAD", f.srv.URL+"/", gz)
	if code != 200 || len(b) != 0 || h.Get("Content-Encoding") != "gzip" || h.Get("Content-Length") == "" || h.Get("Content-Length") == strconv.Itoa(len(html)) {
		t.Errorf("HEAD: %d %v", code, h)
	}
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/", gz); gunzip(t, b) != html || h.Get("Cache-Control") != "no-cache" || h.Get("Content-Security-Policy") != SiteCSP {
		t.Errorf("html: %v", h)
	}
	// a picture and a small file as they are
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/assets/pic-1.png", gz); h.Get("Content-Encoding") != "" || !bytes.Equal(b, pic) || h.Get("Vary") != "" {
		t.Errorf("png: %v", h)
	}
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/small.css", gz); h.Get("Content-Encoding") != "" || string(b) != "body{}" {
		t.Errorf("small css: %v", h)
	}
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/data.json", gz); h.Get("Content-Encoding") != "gzip" || !strings.HasPrefix(gunzip(t, b), `{"a":"xxx`) {
		t.Errorf("json: %v", h)
	}
	// the file rewritten: compressed anew
	js2 := strings.Repeat("function shaper(){return 'a new build';}\n", 300)
	p := filepath.Join(dir, "assets", "app-1.js")
	if err := os.WriteFile(p, []byte(js2), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(p, time.Now().Add(time.Minute), time.Now().Add(time.Minute))
	if _, b, _ = rawDo(t, c, "GET", f.srv.URL+"/assets/app-1.js", gz); gunzip(t, b) != js2 {
		t.Error("the rewritten file's old compressed copy")
	}
}

// SITEREH: a release switched back to an older build (older modification times) is sent anew: the ETag is checked
// before If-Modified-Since, which alone would have answered 304 and kept the newer build's page in the browser.
func TestSiteFolderRollbackETag(t *testing.T) {
	dir := t.TempDir()
	writeSite(t, dir, map[string]string{"index.html": "<p>new build, its own asset names</p>"})
	p := filepath.Join(dir, "index.html")
	newer := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	os.Chtimes(p, newer, newer)
	f := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff, c.SiteDir = true, dir })
	c := rawClient(f)
	_, _, h := rawDo(t, c, "GET", f.srv.URL+"/", nil)
	tag, lm := h.Get("Etag"), h.Get("Last-Modified")
	if tag == "" || lm == "" {
		t.Fatalf("no validators: %v", h)
	}
	if code, _, _ := rawDo(t, c, "GET", f.srv.URL+"/", map[string]string{"If-None-Match": tag, "If-Modified-Since": lm}); code != 304 {
		t.Fatalf("unchanged: %d", code)
	}
	if err := os.WriteFile(p, []byte("<p>old build, other asset names!</p>"), 0o644); err != nil {
		t.Fatal(err)
	}
	older := newer.Add(-24 * time.Hour)
	os.Chtimes(p, older, older)
	code, b, _ := rawDo(t, c, "GET", f.srv.URL+"/", map[string]string{"If-None-Match": tag, "If-Modified-Since": lm})
	if code != 200 || !strings.Contains(string(b), "old build") {
		t.Errorf("after the rollback: %d %q", code, b)
	}
}

// The compressed copies stay under the cache's bound; a dropped one is made again.
func TestGzipCacheBounded(t *testing.T) {
	dir := t.TempDir()
	c := newGzipCache(6000)
	text := func(i int) string { // about 1.6 KB gzipped each
		rnd := make([]byte, 1500)
		rand.New(rand.NewSource(int64(i))).Read(rnd)
		return strings.Repeat("line "+strconv.Itoa(i)+" of a page\n", 400) + hex.EncodeToString(rnd)
	}
	for i := 0; i < 20; i++ {
		p := filepath.Join(dir, strconv.Itoa(i)+".txt")
		os.WriteFile(p, []byte(text(i)), 0o644)
		fh, _ := os.Open(p)
		fi, _ := fh.Stat()
		gz := c.get(p, fh, fi)
		fh.Close()
		if gz == nil || gunzip(t, gz) != text(i) {
			t.Fatalf("file %d", i)
		}
		if c.bytes > c.max {
			t.Fatalf("file %d: %d bytes kept, bound %d", i, c.bytes, c.max)
		}
	}
	if len(c.m) >= 20 || len(c.order) > 4*len(c.m)+64 {
		t.Errorf("%d entries, %d places", len(c.m), len(c.order))
	}
	p := filepath.Join(dir, "0.txt")
	fh, _ := os.Open(p)
	defer fh.Close()
	fi, _ := fh.Stat()
	if gz := c.get(p, fh, fi); gz == nil || gunzip(t, gz) != text(0) {
		t.Error("an evicted file not made again")
	}
	big := filepath.Join(dir, "big.txt")
	os.WriteFile(big, bytes.Repeat([]byte("a"), gzipMaxFile+1), 0o644)
	bh, _ := os.Open(big)
	defer bh.Close()
	bfi, _ := bh.Stat()
	if c.get(big, bh, bfi) != nil {
		t.Error("a file over gzipMaxFile compressed")
	}
}

// The JSON answers: gzipped from gzipMin on when accepted (with Vary and the length), as they are otherwise; the
// public JSON's cached answer keeps its compressed copy.
func TestJSONGzip(t *testing.T) {
	big := map[string]string{"rows": strings.Repeat("a player's row, ", 200)}
	for _, tc := range []struct {
		accept bool
		v      any
		gz     bool
	}{{true, big, true}, {false, big, false}, {true, APIError{Error: "short"}, false}} {
		w := httptest.NewRecorder()
		writeJSON(&recorder{ResponseWriter: w, gzip: tc.accept}, 200, tc.v)
		h := w.Result().Header
		if (h.Get("Content-Encoding") == "gzip") != tc.gz || h.Get("Content-Length") != strconv.Itoa(w.Body.Len()) ||
			h.Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("%+v: %v", tc, h)
		}
		if tc.gz && !strings.Contains(gunzip(t, w.Body.Bytes()), "a player's row") {
			t.Error("the gzipped JSON")
		}
	}
	sc := &siteCache{m: map[string]siteCached{}}
	body := []byte(`{"x":"` + strings.Repeat("y", 4000) + `"}`)
	if gz := sc.put("k", body, t0, t0.Add(time.Minute)); gz == nil {
		t.Error("no compressed copy kept")
	}
	if _, gz, ok := sc.get("k", t0); !ok || gunzip(t, gz) != string(body) {
		t.Error("the cached copy")
	}
	r := httptest.NewRequest("GET", "/", nil)
	for in, want := range map[string]bool{"gzip": true, "deflate, gzip;q=0.5": true, "GZIP": true, "gzip;q=0": false,
		"gzip; q=0.0": false, "br": false, "": false, "x-gzip": false} {
		r.Header.Set("Accept-Encoding", in)
		if acceptsGzip(r) != want {
			t.Errorf("Accept-Encoding %q: %v", in, !want)
		}
	}
}

// SITEREH: the site's pages may play their own audio and video (media-src 'self', nothing else loosened); an Opus
// file is audio/ogg, sent by byte ranges as it is (never gzipped), a model's buffer application/octet-stream.
func TestSiteFolderMedia(t *testing.T) {
	want := "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
		"media-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
	if SiteCSP != want {
		t.Fatalf("SiteCSP %q", SiteCSP)
	}
	dir := t.TempDir()
	opus := make([]byte, 300000)
	rand.New(rand.NewSource(2)).Read(opus)
	copy(opus, "OggS")
	buf := bytes.Repeat([]byte{0, 0, 128, 63, 0, 0, 0, 0}, 4000) // float vertex data: compresses
	writeSite(t, dir, map[string]string{"assets/lore-1.opus": string(opus), "assets/lore-1.m4a": string(opus[:5000]),
		"assets/model-1.bin": string(buf)})
	f := newFixture(t, accounts.Open, func(c *Config) { c.PagesOff, c.SiteDir = true, dir })
	c := rawClient(f)
	gz := map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=1000-1999"}
	code, b, h := rawDo(t, c, "GET", f.srv.URL+"/assets/lore-1.opus", gz)
	if code != 206 || !bytes.Equal(b, opus[1000:2000]) || h.Get("Content-Range") != "bytes 1000-1999/300000" ||
		h.Get("Content-Type") != "audio/ogg" || h.Get("Content-Encoding") != "" || h.Get("Accept-Ranges") != "bytes" ||
		h.Get("Content-Security-Policy") != SiteCSP {
		t.Errorf("opus range: %d %v", code, h)
	}
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/assets/lore-1.opus", map[string]string{"Accept-Encoding": "gzip"}); h.Get("Content-Encoding") != "" || len(b) != len(opus) {
		t.Errorf("opus whole: %v", h)
	}
	if _, _, h = rawDo(t, c, "GET", f.srv.URL+"/assets/lore-1.m4a", nil); h.Get("Content-Type") != "audio/mp4" {
		t.Errorf("m4a: %v", h)
	}
	if _, b, h = rawDo(t, c, "GET", f.srv.URL+"/assets/model-1.bin", map[string]string{"Accept-Encoding": "gzip"}); h.Get("Content-Type") != "application/octet-stream" ||
		h.Get("Content-Encoding") != "gzip" || gunzip(t, b) != string(buf) {
		t.Errorf("bin: %v", h)
	}
}
