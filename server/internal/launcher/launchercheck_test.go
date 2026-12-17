package launcher

import (
	"strings"
	"testing"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/moviepatch"
)

// --setup-only and --check open no launcher, but the copy they make and check is the launcher's (its login movie, the
// last game's login status in it counts as current); with the launcher off it is the server picker's.
func TestLauncherCheck(t *testing.T) {
	dir := release(t)
	with := func(mode, what string) (int, string) {
		return run(t, RunClient, dir, "--launcher", mode, "--non-interactive", what, "--tunnel-address", frontLocal,
			"--skin-download", "off", "--map-download", "off")
	}
	if code, out := with("on", "--setup-only"); code != 0 || !strings.Contains(out, "the login without a form") ||
		strings.Contains(out, "The launcher runs") {
		t.Fatalf("--setup-only: exit %d\n%s", code, out)
	}
	if code, out := with("on", "--check"); code != 0 || !strings.Contains(out, "The game copy is ready.") {
		t.Errorf("--check: exit %d\n%s", code, out)
	}
	copy := setup.Layout{Root: dir + "/" + DefaultFolder}.ClientCopy()
	if changed, err := moviepatch.WriteLoginStatus(copy, true, "Made-up Server", "kara"); !changed || err != nil {
		t.Fatalf("the status: %v %v", changed, err)
	}
	if code, out := with("on", "--check"); code != 0 || !strings.Contains(out, "with the last game's login status") {
		t.Errorf("--check after a game: exit %d\n%s", code, out)
	}
	if code, out := with("off", "--check"); code != 1 || !strings.Contains(out, "an older picker") {
		t.Errorf("--check with the launcher off: exit %d\n%s", code, out)
	}
}
