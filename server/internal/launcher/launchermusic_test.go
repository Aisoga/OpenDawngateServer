package launcher

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/gamecontent"
)

// The music's switch: on without its file; off is kept in music.txt and read by the next launcher; on removes the
// file; a folder that can't be written keeps the switch for the run.
func TestLauncherMusicSwitch(t *testing.T) {
	file := filepath.Join(t.TempDir(), "launcher", launcherMusicFile)
	m := newLauncherMusic(file)
	if !m.on() {
		t.Fatal("off without a file")
	}
	if err := m.set(false); err != nil || m.on() {
		t.Fatalf("set off: %v", err)
	}
	if b, err := os.ReadFile(file); err != nil || strings.TrimSpace(string(b)) != "off" {
		t.Fatalf("the file: %q %v", b, err)
	}
	if newLauncherMusic(file).on() {
		t.Fatal("the next launcher plays")
	}
	if err := m.set(true); err != nil || !m.on() {
		t.Fatalf("set on: %v", err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("the file stays after on")
	}
	if err := m.set(true); err != nil { // on twice: nothing to remove
		t.Fatal(err)
	}
	os.WriteFile(file, []byte(" OFF\r\n"), 0o600) // as a person may write it
	if newLauncherMusic(file).on() {
		t.Fatal("OFF read as on")
	}
	os.WriteFile(file, []byte("whatever"), 0o600)
	if !newLauncherMusic(file).on() {
		t.Fatal("another word read as off")
	}
	blocked := filepath.Join(t.TempDir(), "a file")
	os.WriteFile(blocked, nil, 0o600)
	b := newLauncherMusic(filepath.Join(blocked, launcherMusicFile)) // its folder is a file
	if err := b.set(false); err == nil || b.on() {
		t.Fatalf("an unwritable folder: %v, on %v", err, b.on())
	}
	var none *launcherMusic
	if !none.on() || none.set(false) == nil {
		t.Fatal("no switch")
	}
}

// The music on the page: the state's music_on follows POST /api/music (which needs the token and its on, and is kept
// in the file); the copy's art lists the music once extracted, and /art/login_music.ogg is served as audio/ogg with
// byte ranges (the audio element asks for them); an app without the switch refuses the call and says off.
func TestLauncherMusicPage(t *testing.T) {
	lockAddresses(t)
	r, p, a, _ := artRig(t)
	file := filepath.Join(t.TempDir(), "launcher", launcherMusicFile)
	r.app.music = newLauncherMusic(file)
	music := []byte("OggS" + strings.Repeat("v", 5000))
	a.make = func(gameDir, dir string, stop <-chan struct{}) (*gamecontent.LauncherArtInfo, error) {
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, gamecontent.LauncherMusic), music, 0o644)
		return &gamecontent.LauncherArtInfo{Format: gamecontent.LauncherArtFormat, Music: true}, nil
	}
	if st := r.app.State(); !st.MusicOn || st.Art != nil {
		t.Fatalf("at first: on %v, art %+v", st.MusicOn, st.Art)
	}
	if w := artGet(p, "/art/login_music.ogg"); w.Code != 404 {
		t.Errorf("the music before the extraction: %d", w.Code)
	}
	a.start(func(string, ...any) {})
	a.wait()
	if st := r.app.State(); st.Art == nil || !st.Art.Music || st.Art.Backdrop {
		t.Fatalf("the state's art %+v", st.Art)
	}
	w := artGet(p, "/art/login_music.ogg")
	if w.Code != 200 || w.Header().Get("Content-Type") != "audio/ogg" || w.Body.Len() != len(music) ||
		w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("the music: %d %v", w.Code, w.Header())
	}
	req := launcherRequest("GET", p.host, "/art/login_music.ogg", "", "")
	req.Header.Set("Range", "bytes=4-9")
	w = httptest.NewRecorder()
	p.ServeHTTP(w, req)
	if w.Code != 206 || w.Body.String() != "vvvvvv" {
		t.Errorf("a range: %d %q", w.Code, w.Body.String())
	}

	call := func(token, body string) (int, map[string]any) {
		w := httptest.NewRecorder()
		p.ServeHTTP(w, launcherRequest("POST", p.host, "/api/music", token, body))
		var res map[string]any
		json.Unmarshal(w.Body.Bytes(), &res)
		return w.Code, res
	}
	if code, _ := call("", `{"on": false}`); code != 403 {
		t.Errorf("without the token: %d", code)
	}
	if code, res := call(p.token, `{}`); code != 400 || res["ok"] != false {
		t.Errorf("without on: %d %v", code, res)
	}
	if !r.app.State().MusicOn {
		t.Fatal("a refused call turned it off")
	}
	if code, res := call(p.token, `{"on": false}`); code != 200 || res["ok"] != true || r.app.State().MusicOn {
		t.Fatalf("off: %d %v", code, res)
	}
	if b, _ := os.ReadFile(file); strings.TrimSpace(string(b)) != "off" {
		t.Errorf("not kept: %q", b)
	}
	if code, _ := call(p.token, `{"on": true}`); code != 200 || !r.app.State().MusicOn {
		t.Fatalf("on: %d", code)
	}
	r.app.music = nil
	if code, res := call(p.token, `{"on": true}`); code != 409 || res["ok"] != false || r.app.State().MusicOn {
		t.Errorf("no switch: %d %v", code, res)
	}
}
