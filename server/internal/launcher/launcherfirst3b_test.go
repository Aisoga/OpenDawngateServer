package launcher

import (
	"bytes"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/archive"
)

// The first start's leftovers (LAUNCH3b): a copy that misses files is repaired from the page, a wrong Dawngate.zip
// next to the program is replaced by a passing download (the page says so first), the window's own profile is named
// when the game goes to another folder. No window, no dialog; every source a local test server.

// wholeCopy makes the player copy under root from the synthetic game (every file of the build) and returns its folder.
func wholeCopy(t *testing.T, root string, body []byte) string {
	t.Helper()
	zip := filepath.Join(t.TempDir(), archive.GameZipName)
	if err := os.WriteFile(zip, body, 0o644); err != nil {
		t.Fatal(err)
	}
	s := &setup.Setup{Layout: setup.Layout{Root: root}, Out: io.Discard, Manifest: manifest, FindZip: func() (string, error) { return zip, nil }}
	if err := s.MakeClientCopy(); err != nil {
		t.Fatal(err)
	}
	if gaps, err := copyGaps(root); err != nil || len(gaps) != 0 {
		t.Fatalf("the copy isn't whole: %v %v", gaps, err)
	}
	return s.ClientCopy()
}

// copyHashes is every file of a folder with its SHA-256 (relative path → hash).
func copyHashes(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	m := map[string][32]byte{}
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		m[rel] = sha256.Sum256(b)
		return nil
	})
	return m
}

// breakCopy removes one file of the copy and cuts another short; it returns the two (relative to the copy).
func breakCopy(t *testing.T, copyDir string) (gone, short string) {
	t.Helper()
	var files []string
	filepath.WalkDir(copyDir, func(p string, d fs.DirEntry, err error) error {
		// not the files the patchers change (the exe, the Config packages): their sizes aren't checked
		if name := strings.ToLower(d.Name()); err == nil && !d.IsDir() && !strings.HasSuffix(name, ".exe") && !strings.HasPrefix(name, "config") {
			files = append(files, p)
		}
		return err
	})
	if len(files) < 2 {
		t.Fatalf("the synthetic copy has %d files", len(files))
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files[1], []byte("cut"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone, _ = filepath.Rel(copyDir, files[0])
	short, _ = filepath.Rel(copyDir, files[1])
	return gone, short
}

func sameHashes(a, b map[string][32]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A copy that exists but misses files: the page asks for the zip (no console question, no AskZip), says what is
// missing; a wrong download leaves the copy exactly as it was; the right one restores only the missing files.
func TestFirstStartRepair(t *testing.T) {
	exe, body := firstCase(t)
	root := filepath.Join(exe, DefaultFolder)
	copyDir := wholeCopy(t, root, body)
	os.WriteFile(filepath.Join(root, "keep.txt"), []byte("mine"), 0o644)
	gone, short := breakCopy(t, copyDir)
	bad, nb := zipServer(t, otherZip(t))
	good, ng := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{bad}, named: true}, test: true})
	st := r.wait(firstAsk)
	if !strings.Contains(st.First.Repair, "The game copy in "+root+" misses 2 file(s) of the game") ||
		!strings.Contains(st.First.Repair, "nothing in the copy changes before the zip has passed its check") ||
		st.First.Folder != root || st.First.Source != bad {
		t.Fatalf("the repair's screen: %+v", st.First)
	}
	if out := r.out.String(); !strings.Contains(out, "The game copy misses 2 file(s): its window asks where to get Dawngate.zip") ||
		strings.Contains(out, "The game isn't set up yet") {
		t.Errorf("the console's line:\n%s", out)
	}
	before := copyHashes(t, copyDir)
	r.call("POST", "/api/first", post(bad, "", root))
	st = r.waitError()
	if !strings.Contains(st.Error, "The download failed") || nb.Load() != 1 {
		t.Errorf("the wrong download: %q (%d requests)", st.Error, nb.Load())
	}
	if !sameHashes(before, copyHashes(t, copyDir)) {
		t.Error("the copy changed before a zip passed its check")
	}
	if exists(filepath.Join(exe, archive.GameZipName)) {
		t.Error("the wrong download was kept")
	}
	if !strings.Contains(strings.Join(st.Lines, "\n"), "misses 2 file(s)") {
		t.Errorf("the lines: %v", st.Lines)
	}
	// the right source: only the two files come back, the rest of the copy and the folder's own file stay
	r.call("POST", "/api/first", post(good, "", root))
	res := r.done()
	if res.done || res.root != "" || res.zip != filepath.Join(exe, archive.GameZipName) || ng.Load() != 1 {
		t.Fatalf("result %+v, %d requests\n%s", res, ng.Load(), r.out.String())
	}
	if gaps, err := copyGaps(root); err != nil || len(gaps) != 0 {
		t.Errorf("after the repair: %v %v", gaps, err)
	}
	after := copyHashes(t, copyDir)
	for k, v := range before {
		if k != short && after[k] != v {
			t.Errorf("%s changed in the repair", k)
		}
	}
	if _, ok := after[gone]; !ok {
		t.Errorf("%s not restored", gone)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "keep.txt")); string(b) != "mine" {
		t.Error("the folder's own file is gone")
	}
	if st := r.state(); st.First.Steps != [3]int{100, 100, 100} || !strings.Contains(strings.Join(st.Lines, "\n"), "restored from") {
		t.Errorf("after: %v %v", st.First.Steps, st.Lines)
	}
	if out := r.out.String(); strings.Contains(out, "[Y/n]") || strings.Contains(out, "Drag Dawngate.zip") {
		t.Errorf("the console asked:\n%s", out)
	}
}

// A repair with Dawngate.zip next to the program: no question (Check, then Set up); zip = keeps the console's way; a
// whole copy has no page.
func TestFirstStartRepairZipFound(t *testing.T) {
	exe, body := firstCase(t)
	root := filepath.Join(exe, DefaultFolder)
	copyDir := wholeCopy(t, root, body)
	c := firstConfig{o: IO{ExeDir: exe, Out: io.Discard}, root: root, addr: fsPage + ":0"}
	if res := launcherFirstStart(c); res.early != nil || res.done {
		t.Errorf("a page for a whole copy: %+v", res)
	}
	breakCopy(t, copyDir)
	c.zipConf = filepath.Join(exe, "named", archive.GameZipName)
	if res := launcherFirstStart(c); res.early != nil || res.done {
		t.Errorf("a page with zip =: %+v", res)
	}
	os.WriteFile(filepath.Join(exe, archive.GameZipName), body, 0o644)
	url, n := zipServer(t, body)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, root: root, sources: gameSources{list: []string{url}}, test: true})
	res := r.done()
	if res.done || res.zip != filepath.Join(exe, archive.GameZipName) || n.Load() != 0 {
		t.Fatalf("result %+v, %d requests\n%s", res, n.Load(), r.out.String())
	}
	if gaps, err := copyGaps(root); err != nil || len(gaps) != 0 {
		t.Errorf("after the repair: %v %v", gaps, err)
	}
	if st := r.state(); st.First.Steps != [3]int{stepSkipped, 100, 100} || st.First.Repair == "" {
		t.Errorf("the state: %+v", st.First)
	}
	if out := r.out.String(); strings.Contains(out, "state first") {
		t.Errorf("the question was shown:\n%s", out)
	}
}

// A wrong Dawngate.zip next to the program: the page opens in setup, the check fails, the question comes back with
// the file named and the note that a download replaces it; a failing download leaves it; a passing one replaces it.
func TestFirstStartWrongZipNextToProgram(t *testing.T) {
	exe, body := firstCase(t)
	wrong := filepath.Join(exe, archive.GameZipName)
	wrongBody := otherZip(t)
	os.WriteFile(wrong, wrongBody, 0o644)
	bad, _ := zipServer(t, otherZip(t))
	good, ng := zipServer(t, body)
	root := filepath.Join(exe, DefaultFolder)
	r := newFirstRig(t, firstConfig{o: IO{ExeDir: exe}, sources: gameSources{list: []string{bad}, named: true}, test: true})
	st := r.waitError()
	if !strings.Contains(st.Error, wrong+" isn't build 854's Dawngate.zip") || st.First.Replace != wrong || ng.Load() != 0 {
		t.Fatalf("the wrong zip found: %q, replace %q, %d requests", st.Error, st.First.Replace, ng.Load())
	}
	if b, _ := os.ReadFile(wrong); !bytes.Equal(b, wrongBody) {
		t.Fatal("the wrong zip changed at its check")
	}
	r.call("POST", "/api/first", post(bad, "", root))
	st = r.waitError()
	if b, _ := os.ReadFile(wrong); !bytes.Equal(b, wrongBody) || st.First.Replace != wrong {
		t.Errorf("a failing download touched the zip there (replace %q)", st.First.Replace)
	}
	r.call("POST", "/api/first", post(good, "", root))
	res := r.done()
	if res.zip != wrong || ng.Load() != 1 {
		t.Fatalf("result %+v, %d requests\n%s", res, ng.Load(), r.out.String())
	}
	if b, _ := os.ReadFile(wrong); !bytes.Equal(b, body) || !isDirPath(setup.Layout{Root: root}.ClientCopy()) {
		t.Error("the passing download didn't replace the wrong zip, or no copy")
	}
}

// The window's own Edge profile is made under the configured folder before the question: when the game goes to
// another folder the page's lines say where it stays (and the state carries it for the field's note).
func TestFirstStartProfileNamed(t *testing.T) {
	exe := t.TempDir()
	old := filepath.Join(exe, DefaultFolder)
	profile := filepath.Join(old, "launcher", "edge")
	f := &firstPhase{c: firstConfig{o: IO{ExeDir: exe, Out: io.Discard}, clientIni: filepath.Join(exe, ClientConfigName), root: old},
		folder: old, profile: profile}
	if _, err := f.useFolder(old); err != nil || len(f.lines) != 0 {
		t.Fatalf("the configured folder: %v %v", err, f.lines)
	}
	other := filepath.Join(t.TempDir(), "Games")
	if _, err := f.useFolder(other); err != nil {
		t.Fatal(err)
	}
	st := f.State()
	if st.First.Profile != profile || !strings.Contains(strings.Join(st.Lines, "\n"), "This window keeps its own settings in "+profile+"; they stay there.") {
		t.Errorf("the profile's line: %q %v", st.First.Profile, st.Lines)
	}
	// without a window (a test client drives the page) no profile is made, none is named
	f = &firstPhase{c: f.c, folder: old}
	f.useFolder(filepath.Join(t.TempDir(), "Elsewhere"))
	if st := f.State(); st.First.Profile != "" || strings.Contains(strings.Join(st.Lines, "\n"), "own settings") {
		t.Errorf("no window: %q %v", st.First.Profile, st.Lines)
	}
}

// Start-Client in launcher mode with a copy that misses files and no zip: the page asks (the repair's line), the
// confirm restores the copy, main follows on the same page; the console asks nothing (no [Y/n], no AskZip).
func TestRunClientRepair(t *testing.T) {
	if testing.Short() {
		t.Skip("sets up a synthetic copy and binds test addresses")
	}
	noDownloads(t)
	dir := release(t)
	body, err := os.ReadFile(filepath.Join(dir, archive.GameZipName))
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(dir, archive.GameZipName))
	root := filepath.Join(dir, DefaultFolder)
	breakCopy(t, wholeCopy(t, root, body))
	url, n := zipServer(t, body)
	urlFile := filepath.Join(t.TempDir(), "url.txt")
	out := &syncBuffer{}
	done := make(chan int, 1)
	args := []string{"--launcher", "on", "--non-interactive", "--test-lane", "Q", "--test-park", "--" + LauncherURLFlag, urlFile,
		"--launcher-addr", fsPage + ":0", "--tunnel-address", pgClient, "--skin-download", "off", "--map-download", "off",
		"--game-source", url}
	go func() { done <- RunClient(args, IO{In: strings.NewReader(""), Out: out, ExeDir: dir}) }()
	r := &firstRig{t: t, out: out, urlF: urlFile}
	deadline := time.Now().Add(60 * time.Second)
	for r.base == "" {
		if b, err := os.ReadFile(urlFile); err == nil && strings.Contains(string(b), "#t=") {
			r.base, r.token, _ = strings.Cut(strings.TrimSpace(string(b)), "/#t=")
		}
		select {
		case code := <-done:
			t.Fatalf("Start-Client ended: %d\n%s", code, out.String())
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("no page\n%s", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st := r.wait(firstAsk); !strings.Contains(st.First.Repair, "misses 2 file(s)") {
		t.Fatalf("the screen: %+v", st.First)
	}
	r.call("POST", "/api/first", post(url, "", root))
	deadline = time.Now().Add(60 * time.Second)
	for {
		code, a := r.call("GET", "/api/state", "")
		if code == 200 && a["state"] == launcherMain {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no main: %v\n%s", a, out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	r.call("POST", "/api/quit", "{}")
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit %d\n%s", code, out.String())
		}
	case <-time.After(20 * time.Second):
		t.Fatalf("Start-Client didn't end\n%s", out.String())
	}
	text := out.String()
	if strings.Contains(text, "[Y/n]") || strings.Contains(text, "Drag Dawngate.zip") || n.Load() != 1 ||
		!strings.Contains(text, "The game copy misses 2 file(s)") {
		t.Errorf("the console asked, or %d requests\n%s", n.Load(), text)
	}
	if gaps, err := copyGaps(root); err != nil || len(gaps) != 0 {
		t.Errorf("after the repair: %v %v", gaps, err)
	}
}
