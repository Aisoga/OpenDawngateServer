package moviepatch

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// a made-up LoginScreen.snap (the synth movie) through the loginauto spec with the tags "OURTAGS", the status file off,
// and the same archive with the status written on (made-up names): test_picker.py pins the same hashes
const (
	loginAutoSynthSHA   = "4e8f14b806403515ccf8af6e2679741b70c304647904984403a1014f75809047"
	loginAutoStatusSHA  = "691fa13915168a1c7bc57b01cf2415d65a345f6ddd9b4ea689268f888f2dbe4c"
	loginAutoStatusName = "Kara"
)

// The cover's tags: DefineSprite 2000, DoABC "loginauto", SymbolClass 2000 -> LoginAuto, PlaceObject3 at depth 2000
// without a name (the picker's place: it replaces it); its ABC calls the root's two public functions, reads its status
// file and nothing else of the movie: no name of the form's members, no other function of the root, no socket.
func TestLoginAutoTags(t *testing.T) {
	sp := LoginAuto
	tags, err := tagsOf(sp.Tags, 0, len(sp.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(sp.Tags) {
		t.Fatalf("loginauto_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := sp.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00loginauto\x00")) {
		t.Errorf("DoABC %x…: not lazy and named loginauto", d[:16])
	}
	ps, err := pairs(sp.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{CharID, "LoginAuto"}) {
		t.Errorf("SymbolClass %+v, %v", ps, err)
	}
	if d := sp.Tags[tags[3].start:tags[3].end]; !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(Depth, CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, CharID, Depth)
	}
	if sp.Rel != Picker.Rel || sp.MoviePath != Picker.MoviePath || sp.CharID != Picker.CharID || sp.Depth != Picker.Depth {
		t.Error("the cover isn't in the picker's archive and place")
	}
	abc := sp.Tags[tags[1].start:tags[1].end]
	for _, s := range []string{"GetCurrentState", "OnLoginClicked", "LoginScreen/dglogin.json", "dawngate-login", "$Body",
		"stopImmediatePropagation"} {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC lacks %q", s)
		}
	}
	// the members of the form and every other function the exe or the movie has: never named, so never touched
	for _, s := range []string{"mcMaster", "loginPanelMC", "accountInput", "passwordInput", "btnLogin", "btnQuit",
		"EnableLogin", "SetReadyForLogin", "ResetLoginUI", "DisplayError", "FillSavedLoginCredentials", "ShowToSDialog",
		"LoginProccessing", "SetCurrentState", "mCurrentState", "Socket", "ServerChannel", "ExternalInterface", "PASS",
		"password"} {
		if bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC holds %q", s)
		}
	}
	m := synth()
	withOurs := sp
	withOurs.Tags = []byte("OURTAGS")
	a, err1 := withOurs.PatchMovie(m)
	b, err2 := PatchMovie(m, []byte("OURTAGS"))
	if err1 != nil || err2 != nil || !bytes.Equal(a, b) {
		t.Errorf("the spec's patch differs from the picker's: %v, %v", err1, err2)
	}
	once, err := sp.PatchMovie(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.PatchMovie(once); err == nil || !strings.Contains(err.Error(), "without a form already") {
		t.Errorf("twice: %v", err)
	}
}

// The status file: off by default (the class idle), on with the names cleaned and capped; always LoginStatusSize.
func TestLoginStatus(t *testing.T) {
	pad := func(s string) string { return s + strings.Repeat("\n", LoginStatusSize-len(s)) }
	if got := string(LoginStatus(false, "x", "y")); got != pad("dawngate-login\t1\nend\n") {
		t.Errorf("off: %q", got[:40])
	}
	if got := string(LoginStatus(true, "Kara's\tServer\n", " kara\x00 ")); got != pad("dawngate-login\t1\non\t1\nserver\tKara's Server\nname\tkara\nend\n") {
		t.Errorf("on: %q", got[:80])
	}
	// the notes line only from LoginStatusNotes (a test hook), never from what a name or server could carry
	for _, s := range []string{"x\nnotes\t1", "notes\t1", "\nnotes\t1\n"} {
		if got := string(LoginStatus(true, s, s)); strings.Contains(got, "\nnotes\t") {
			t.Errorf("LoginStatus with %q holds the notes line: %q", s, got[:90])
		}
	}
	if got := string(LoginStatusNotes(true, true, "a", "b")); got != pad("dawngate-login\t1\non\t1\nserver\ta\nname\tb\nnotes\t1\nend\n") {
		t.Errorf("notes: %q", got[:80])
	}
	if got := string(LoginStatusNotes(false, true, "a", "b")); got != pad("dawngate-login\t1\nend\n") {
		t.Errorf("notes without on: %q", got[:40])
	}
	long := strings.Repeat("ä", 200)
	if got := string(LoginStatusNotes(true, true, long, long)); len(got) != LoginStatusSize {
		t.Errorf("long names with notes: %d bytes", len(got))
	}
	if got := string(LoginStatus(true, long, long)); len(got) != LoginStatusSize || strings.Count(got, "ä") != 2*loginStatusMax {
		t.Errorf("long names: %d bytes, %d", len(got), strings.Count(got, "ä"))
	}
	if got := statusText("a\xffb"); got != "a b" {
		t.Errorf("invalid UTF-8: %q", got)
	}
}

// The made-up archive's bytes (pinned with test_picker.py), and the status written in place by Start-Client: the layout
// kept, only the entry's bytes changed; a picker's archive (no status file) refused unchanged.
func TestLoginAutoArchive(t *testing.T) {
	src := snap.Pack([]snap.File{{Name: MoviePath, Data: synth()}})
	sp := LoginAuto
	sp.Tags = []byte("OURTAGS")
	off, err := sp.Build(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := sum(off); got != loginAutoSynthSHA {
		t.Errorf("the made-up archive: sha256 %s, want %s", got, loginAutoSynthSHA)
	}
	a, err := snap.Parse(off)
	if err != nil || len(a.Entries) != 2 || a.Entries[0].Name != MoviePath || a.Entries[1].Name != LoginStatusPath {
		t.Fatalf("the archive: %v %+v", err, a)
	}
	copy := t.TempDir()
	os.MkdirAll(filepath.Join(copy, "game", "Data"), 0o755)
	path := LoginStatusArchive(copy)
	os.WriteFile(path, off, 0o644)
	if changed, err := WriteLoginStatus(copy, true, "Kara's Server", loginAutoStatusName); !changed || err != nil {
		t.Fatalf("WriteLoginStatus: %v %v", changed, err)
	}
	on, _ := os.ReadFile(path)
	if len(on) != len(off) || sum(on) != loginAutoStatusSHA {
		t.Errorf("written on: %d bytes, sha256 %s, want %s", len(on), sum(on), loginAutoStatusSHA)
	}
	b, _ := snap.Parse(on)
	if text, err := b.Read(b.Entries[1]); err != nil || !bytes.Equal(text, LoginStatus(true, "Kara's Server", loginAutoStatusName)) {
		t.Errorf("the status read back: %v", err)
	}
	if changed, err := WriteLoginStatus(copy, true, "Kara's Server", loginAutoStatusName); changed || err != nil {
		t.Errorf("the same again: %v %v", changed, err)
	}
	if changed, err := WriteLoginStatus(copy, false, "", ""); !changed || err != nil {
		t.Errorf("off again: %v %v", changed, err)
	}
	if back, _ := os.ReadFile(path); !bytes.Equal(back, off) {
		t.Error("off again isn't the setup's archive")
	}
	picker, _ := Picker.Build(src)
	os.WriteFile(path, picker, 0o644)
	if _, err := WriteLoginStatus(copy, true, "x", "y"); err == nil || !strings.Contains(err.Error(), "fixed layout") {
		t.Errorf("the picker's archive: %v", err)
	}
	if back, _ := os.ReadFile(path); !bytes.Equal(back, picker) {
		t.Error("the picker's archive changed")
	}
}

// The player's own LoginScreen.snap of build 854 (skipped without the game files).
func TestBuildLoginAuto854(t *testing.T) {
	raw, err := os.ReadFile(testgame.Data(t, "LoginScreen.snap"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := LoginAuto.Build(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 2 || a.Entries[0].Name != MoviePath {
		t.Fatalf("the archive: %v, %+v", err, a)
	}
	movie, err := a.Read(a.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	s, err := scan(inflate(t, movie[8:]))
	if err != nil || !s.names["LoginAuto"] || s.names[ClassName] || !s.names["maxis.LoginScreen"] || !s.depths[Depth] {
		t.Errorf("the patched movie: %v; %v", err, s.names)
	}
	if p := os.Getenv("DAWNGATE_LOGINAUTO_OUT"); p != "" { // for a byte-for-byte comparison with the Python twin
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
