package launcher

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// This test program stands in for msedge.exe when the variable names how long (ms) it runs.
const envFakeEdge = "DAWNGATE_TEST_FAKE_EDGE_MS"

func init() {
	if ms, err := strconv.Atoi(os.Getenv(envFakeEdge)); err == nil {
		time.Sleep(time.Duration(ms) * time.Millisecond)
		os.Exit(0)
	}
}

// Edge's app window: it says once that it shows, and its close is seen even when it comes soon; a hand-over to an
// Edge that ran already shows no window of ours and is not seen.
func TestEdgeWindowRevealed(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe")
	os.MkdirAll(filepath.Dir(exe), 0o755)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(self)
	if err == nil {
		err = os.WriteFile(exe, b, 0o755)
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		t.Setenv(env, root)
	}
	t.Setenv(envWindowBrowser, "1")
	t.Setenv(envFakeEdge, "700")
	orig := edgeWindowShown
	t.Cleanup(func() { edgeWindowShown = orig })
	for _, shows := range []bool{true, false} {
		var looks, revealed atomic.Int32
		edgeWindowShown = func(pid int) bool { return looks.Add(1) > 2 && shows }
		w := openWindow(io.Discard, "http://127.0.0.1:1/", windowSpec{name: "the test's window", profile: filepath.Join(root, "profile"),
			revealed: func() { revealed.Add(1) }})
		select {
		case <-w.Closed():
			if !shows {
				t.Error("a hand-over counts as a close")
			}
			if revealed.Load() != 1 {
				t.Errorf("revealed %d times", revealed.Load())
			}
		case <-w.Unseen():
			if shows {
				t.Error("the close of a window that showed isn't seen")
			}
			if revealed.Load() != 0 {
				t.Errorf("a hand-over: revealed %d times", revealed.Load())
			}
		case <-time.After(20 * time.Second):
			t.Fatal("neither closed nor unseen")
		}
	}
}
