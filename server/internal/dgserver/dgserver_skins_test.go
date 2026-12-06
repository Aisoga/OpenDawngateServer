package dgserver

import (
	"path/filepath"
	"testing"
)

// --custom-skins: the checkout's skins folder for server\bin\dgserver.exe and a lane's server\bin\lane_g\dgserver.exe.
func TestCheckoutSkins(t *testing.T) {
	root := filepath.Join("C:"+string(filepath.Separator), "co")
	want := filepath.Join(root, "skins")
	for _, dir := range []string{filepath.Join(root, "server", "bin"), filepath.Join(root, "server", "bin", "lane_g")} {
		if got := checkoutSkins(dir); got != want {
			t.Errorf("%s: %s, want %s", dir, got, want)
		}
	}
	if got := checkoutSkins(filepath.Join(root, "release", "bin")); got != filepath.Join(root, "release", "bin", "..", "..", "skins") {
		t.Errorf("no server folder: %s", got)
	}
}
