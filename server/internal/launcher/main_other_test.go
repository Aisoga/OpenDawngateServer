//go:build !windows

package launcher

import (
	"os"
	"testing"
)

// The launcher's tests check the Windows behaviour on every OS; the Linux server's path (hosts under Wine, wine.go)
// has its own tests, which turn it on (wine_test.go).
func TestMain(m *testing.M) {
	discordRegistry = &memRegistry{} // no test writes the real registry
	DefaultServer = ""               // no test reaches the release's default server (defserver_test.go sets its own)
	hostsUnderWine = false
	os.Exit(runTests(m))
}
