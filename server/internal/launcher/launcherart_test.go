package launcher

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dawngate/server/cmd/assets"
	"dawngate/server/internal/setup/gamecontent"
)

// pngOf is a w x h PNG of one colour.
func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 0x80
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// artRig is a launcher whose art comes from a made-up extraction: a backdrop, no Starting picture, Kindra's portrait;
// a skins folder with a skin whose card.png is a server's (with bytes after the picture), one whose card is too big
// for a card (its skin.json names Kindra), one with neither.
func artRig(t *testing.T) (*launcherRig, *launcherPage, *launcherArt, string) {
	t.Helper()
	r := newLauncherRig(t)
	root := t.TempDir()
	copy := filepath.Join(root, "client", "Dawngate")
	os.MkdirAll(filepath.Join(copy, "game", "Data"), 0o755)
	os.WriteFile(filepath.Join(copy, "game", "Data", gamecontent.AssetDataSnap), []byte("x"), 0o644)
	skins := filepath.Join(root, "skins")
	for _, s := range []string{"gold_kindra", "big_card", "bare"} {
		os.MkdirAll(filepath.Join(skins, s), 0o755)
	}
	os.WriteFile(filepath.Join(skins, "gold_kindra", "card.png"), append(pngOf(t, 64, 128), "trailing bytes"...), 0o644)
	os.WriteFile(filepath.Join(skins, "big_card", "card.png"), pngOf(t, 300, 300), 0o644)
	os.WriteFile(filepath.Join(skins, "big_card", "skin.json"), []byte(`{"shaper": "Kindra"}`), 0o644)
	a := newLauncherArt(filepath.Join(root, "launcher", "art"), copy, skins)
	a.make = func(gameDir, dir string, stop <-chan struct{}) (*gamecontent.LauncherArtInfo, error) {
		os.MkdirAll(filepath.Join(dir, "portraits"), 0o755)
		os.WriteFile(filepath.Join(dir, "backdrop.jpg"), []byte("jpeg bytes"), 0o644)
		os.WriteFile(filepath.Join(dir, "portraits", "PC_ShadowAssassin.png"), pngOf(t, 128, 128), 0o644)
		os.WriteFile(filepath.Join(dir, "portraits", "PC_Unlisted.png"), pngOf(t, 128, 128), 0o644)
		return &gamecontent.LauncherArtInfo{Format: 1, Backdrop: true, Portraits: []gamecontent.LauncherPortrait{
			{Class: "PC_ShadowAssassin", Title: "Kindra", Keys: []string{"shadowassassin", "kindra"}}}}, nil
	}
	r.app.art = a
	p := newLauncherPage("127.0.0.1:17880", newLauncherToken(), r.app, nil)
	return r, p, a, skins
}

func artGet(p *launcherPage, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	p.ServeHTTP(w, launcherRequest("GET", p.host, path, "", ""))
	return w
}

// The copy's art on the page: nothing before the extraction (the state's art null, every /art/ path 404), then the
// state lists the backdrop and the portrait by its keys; the files are served with their types under the page's
// headers, an unlisted or traversing path is 404; a skin's card is the front's own encoding of the server's picture,
// a card too big for one falls back to the portrait its skin.json names, a skin with neither (or a bad name) is 404;
// the guard holds for /art/ as for every path.
func TestLauncherArtServed(t *testing.T) {
	lockAddresses(t)
	r, p, a, _ := artRig(t)
	if st := r.app.State(); st.Art != nil {
		t.Fatalf("art before the extraction: %+v", st.Art)
	}
	if w := artGet(p, "/art/backdrop.jpg"); w.Code != 404 {
		t.Errorf("backdrop before: %d", w.Code)
	}
	var lines []string
	a.start(func(f string, args ...any) { lines = append(lines, f) })
	a.wait()
	if len(lines) != 1 || !strings.HasPrefix(lines[0], "art from the game copy: %s in") {
		t.Errorf("log %q", lines)
	}
	st := r.app.State()
	if st.Art == nil || !st.Art.Backdrop || st.Art.Starting || st.Art.Portraits["kindra"] != "art/portraits/PC_ShadowAssassin.png" ||
		st.Art.Portraits["shadowassassin"] != "art/portraits/PC_ShadowAssassin.png" || len(st.Art.Portraits) != 2 {
		t.Fatalf("state's art %+v", st.Art)
	}
	w := artGet(p, "/art/backdrop.jpg")
	if w.Code != 200 || w.Body.String() != "jpeg bytes" || w.Header().Get("Content-Type") != "image/jpeg" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" ||
		w.Header().Get("Content-Security-Policy") != launcherCSP {
		t.Errorf("backdrop: %d %q %v", w.Code, w.Body.String(), w.Header())
	}
	if w := artGet(p, "/art/portraits/PC_ShadowAssassin.png"); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("portrait: %d", w.Code)
	}
	for _, path := range []string{"/art/starting.jpg", "/art/portraits/PC_Unlisted.png", "/art/art.json", "/art/../launcher.js",
		"/art/portraits/..%5Cbackdrop.jpg", "/art/skins/bare.png", "/art/skins/no_such.png", "/art/skins/..%5Cbig_card.png",
		"/art/skins/a.b.png", "/art/", "/art/portraits/PC_ShadowAssassin.jpg"} {
		if w := artGet(p, path); w.Code != 404 {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	w = artGet(p, "/art/skins/gold_kindra.png")
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || bytes.Contains(w.Body.Bytes(), []byte("trailing")) {
		t.Fatalf("a skin's card: %d", w.Code)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes())); err != nil || cfg.Width != 64 || cfg.Height != 128 {
		t.Errorf("the card: %+v %v", cfg, err)
	}
	if w2 := artGet(p, "/art/skins/gold_kindra.png"); !bytes.Equal(w2.Body.Bytes(), w.Body.Bytes()) {
		t.Error("the kept card differs")
	}
	portrait, _ := os.ReadFile(filepath.Join(a.dir, "portraits", "PC_ShadowAssassin.png"))
	if w := artGet(p, "/art/skins/big_card.png"); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), portrait) {
		t.Errorf("a too big card: %d, want the portrait", w.Code)
	}
	req := launcherRequest("GET", p.host, "/art/backdrop.jpg", "", "")
	req.Host = "evil.example:17880"
	w = httptest.NewRecorder()
	p.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Errorf("another Host: %d", w.Code)
	}
	req = launcherRequest("GET", p.host, "/art/skins/gold_kindra.png", "", "")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	w = httptest.NewRecorder()
	p.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Errorf("another site: %d", w.Code)
	}
}

// A failed extraction leaves the plain look (no art in the state, a log line); a copy that isn't there makes nothing
// and logs nothing; end stops a running extraction and waits for it; wait without a start returns at once.
func TestLauncherArtFails(t *testing.T) {
	lockAddresses(t)
	r, _, a, _ := artRig(t)
	a.make = func(string, string, <-chan struct{}) (*gamecontent.LauncherArtInfo, error) {
		return nil, errors.New("the copy can't be read")
	}
	var lines []string
	a.start(func(f string, args ...any) { lines = append(lines, f) })
	a.wait()
	if r.app.State().Art != nil || len(lines) != 1 || !strings.Contains(lines[0], "plain look") {
		t.Errorf("art %+v, log %q", r.app.State().Art, lines)
	}
	none := newLauncherArt(t.TempDir(), filepath.Join(t.TempDir(), "nothing"), "")
	none.make = func(string, string, <-chan struct{}) (*gamecontent.LauncherArtInfo, error) {
		t.Error("made art without a copy")
		return nil, nil
	}
	none.start(func(f string, args ...any) { t.Errorf("logged %s", f) })
	none.wait()
	if none.state() != nil {
		t.Error("art without a copy")
	}
	_, _, slow, _ := artRig(t)
	started := make(chan struct{})
	slow.make = func(_, _ string, stop <-chan struct{}) (*gamecontent.LauncherArtInfo, error) {
		close(started)
		<-stop
		return nil, errors.New("stopped")
	}
	slow.start(func(string, ...any) {})
	<-started
	t0 := time.Now()
	slow.end()
	if time.Since(t0) > 5*time.Second {
		t.Error("end didn't stop the extraction")
	}
	idle := newLauncherArt("", "", "")
	t0 = time.Now()
	idle.wait()
	idle.end()
	if time.Since(t0) > time.Second || idle.state() != nil {
		t.Error("an art never started")
	}
	var nilArt *launcherArt
	nilArt.start(nil)
	nilArt.wait()
	nilArt.end()
	if nilArt.state() != nil {
		t.Error("nil art's state")
	}
}

// The emblem: GET /emblem is the repository's own mark when server/cmd/assets holds one, else 404 (the page shows the
// wordmark alone); never needs the token, and the first start's page serves it too.
func TestLauncherEmblem(t *testing.T) {
	_, p, _, _ := artRig(t)
	b, typ := emblem()
	w := artGet(p, "/emblem")
	switch {
	case b == nil && w.Code != 404:
		t.Errorf("no emblem: %d", w.Code)
	case b != nil && (w.Code != 200 || w.Header().Get("Content-Type") != typ || !bytes.Equal(w.Body.Bytes(), b)):
		t.Errorf("the emblem: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	// with one: the SVG first, else the PNG
	defer func(old fs.FS) { emblemFS = old }(emblemFS)
	emblemFS = fstest.MapFS{"emblem.png": {Data: []byte("png")}, "emblem.svg": {Data: []byte("<svg/>")}}
	if w := artGet(p, "/emblem"); w.Code != 200 || w.Body.String() != "<svg/>" || w.Header().Get("Content-Type") != "image/svg+xml" {
		t.Errorf("the SVG emblem: %d %q", w.Code, w.Body.String())
	}
	emblemFS = fstest.MapFS{"emblem.png": {Data: []byte("png")}}
	if w := artGet(p, "/emblem"); w.Code != 200 || w.Body.String() != "png" || w.Header().Get("Content-Type") != "image/png" {
		t.Errorf("the PNG emblem: %d %q", w.Code, w.Body.String())
	}
	emblemFS = assets.FS
	first := newLauncherPage("127.0.0.1:17880", newLauncherToken(), nil, nil)
	first.first = &firstPhase{}
	w = httptest.NewRecorder()
	first.ServeHTTP(w, launcherRequest("GET", first.host, "/emblem", "", ""))
	if (b == nil && w.Code != 404) || (b != nil && w.Code != 200) {
		t.Errorf("the first start's page: %d", w.Code)
	}
}

// Nothing of the game's in the program: the page's embedded files and the marks of server/cmd/assets hold no picture
// but the project's own icon and emblem (the release holds only the programs and its texts, make_release.ps1's list,
// so a picture could reach it only embedded). The page's backdrops and portraits are made on the player's PC.
func TestLauncherShipsNoArt(t *testing.T) {
	pictures := map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".dds": true, ".gif": true, ".webp": true,
		".bmp": true, ".tga": true, ".svg": true, ".ico": true, ".psd": true, ".eps": true, ".swf": true, ".gfx": true}
	walk := func(name string, fsys fs.FS, allowed map[string]bool) {
		fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			if !d.IsDir() && pictures[strings.ToLower(filepath.Ext(path))] && !allowed[path] {
				t.Errorf("%s: a picture %s", name, path)
			}
			return nil
		})
	}
	walk("launcherweb", launcherWeb, nil)
	walk("server/cmd/assets", assets.FS, map[string]bool{"dawngate.ico": true, "emblem.svg": true, "emblem.png": true,
		"splash.png": true}) // the loading logo: the emblem over the wordmark
	if _, err := fs.Stat(assets.FS, "dawngate.ico"); err != nil {
		t.Error("the icon isn't embedded")
	}
	// the page names the art only by the copy's folder (art/) and the emblem's path
	css, _ := launcherWeb.ReadFile("launcherweb/launcher.css")
	for _, u := range strings.Split(string(css), "url(")[1:] {
		u = strings.Trim(strings.SplitN(u, ")", 2)[0], `"'`)
		if !strings.HasPrefix(u, "fonts/") && !strings.HasPrefix(u, "art/") {
			t.Errorf("launcher.css loads %s", u)
		}
	}
}
