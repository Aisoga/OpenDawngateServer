package site

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/accounts"
)

// The loadout pictures: a listed file as image/png with a day's public cache and an ETag (304 on it, HEAD without a
// body); a file that is there but not listed, a missing listed file, bad names and other methods refused; no
// pictures at all without Config.LoadoutArt; and they take nothing of the address's request rate, which the JSON
// does.
func TestLoadoutArtServed(t *testing.T) {
	dir := t.TempDir()
	png := []byte("\x89PNG\r\n\x1a\nnot really a picture")
	os.WriteFile(filepath.Join(dir, "stone_Adventurer.png"), png, 0o644)
	os.WriteFile(filepath.Join(dir, "stone_Vanguard.png"), png, 0o644) // a withheld stone's: on disk, not listed
	art := &LoadoutArt{Dir: dir, Names: map[string]bool{"stone_Adventurer.png": true, "board_gone.png": true}}
	if art.URL("stone_Adventurer.png") != "/api/site/loadoutart/stone_Adventurer.png" || art.URL("stone_Vanguard.png") != "" ||
		(*LoadoutArt)(nil).URL("stone_Adventurer.png") != "" {
		t.Errorf("URL")
	}
	f := newFixture(t, accounts.Open, func(c *Config) {
		c.LoadoutArt = art
		c.Limits, c.RequestRate = &fakeLimits{}, Rate{PerMinute: 1, Burst: 3}
	})
	for i := 0; i < 6; i++ { // more than the request rate's burst
		code, body, h := f.get(f.c, "/api/site/loadoutart/stone_Adventurer.png")
		if code != 200 || body != string(png) || h.Get("Content-Type") != "image/png" ||
			h.Get("Cache-Control") != "public, max-age=86400" || len(h.Get("ETag")) != 18 ||
			h.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("picture %d: %d %q %v", i, code, body, h)
		}
	}
	_, _, h := f.get(f.c, "/api/site/loadoutart/stone_Adventurer.png")
	req, _ := http.NewRequest("GET", f.srv.URL+"/api/site/loadoutart/stone_Adventurer.png", nil)
	req.Header.Set("If-None-Match", h.Get("ETag"))
	if res, err := f.c.Do(req); err != nil || res.StatusCode != 304 || res.Header.Get("ETag") != h.Get("ETag") {
		t.Errorf("If-None-Match: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	req, _ = http.NewRequest("HEAD", f.srv.URL+"/api/site/loadoutart/stone_Adventurer.png", nil)
	if res, err := f.c.Do(req); err != nil || res.StatusCode != 200 || res.ContentLength != int64(len(png)) {
		t.Errorf("HEAD: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	for _, p := range []string{"stone_Vanguard.png", "board_gone.png", "..%2Fcontent.json", "x%2Fstone_Adventurer.png",
		"stone_Adventurer.PNG", "stone_Adventurer.png.tmp", "", "a/stone_Adventurer.png"} {
		code, body, h := f.get(f.c, "/api/site/loadoutart/"+p)
		if code != 404 || h.Get("Cache-Control") != "no-store" || strings.Contains(body, "PNG") {
			t.Errorf("%q: %d %q %v", p, code, body, h)
		}
	}
	req, _ = http.NewRequest("POST", f.srv.URL+"/api/site/loadoutart/stone_Adventurer.png", nil)
	if res, err := f.c.Do(req); err != nil || res.StatusCode != 405 || res.Header.Get("Allow") != "GET, HEAD" {
		t.Errorf("POST: %v %v", res, err)
	} else {
		res.Body.Close()
	}
	// the JSON takes the rate: after its burst of 3 it is 429 while the pictures still answer
	codes := []int{}
	for i := 0; i < 4; i++ {
		code, _, _ := f.get(f.c, "/api/site/status")
		codes = append(codes, code)
	}
	if codes[3] != 429 {
		t.Errorf("the JSON's codes %v: the request rate isn't on in this test", codes)
	}
	if code, _, _ := f.get(f.c, "/api/site/loadoutart/stone_Adventurer.png"); code != 200 {
		t.Errorf("a picture after the rate ran out: %d", code)
	}

	none := newFixture(t, accounts.Open, nil)
	if code, _, _ := none.get(none.c, "/api/site/loadoutart/stone_Adventurer.png"); code != 404 {
		t.Errorf("without pictures: %d", code)
	}
}
