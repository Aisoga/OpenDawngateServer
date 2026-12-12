package launcher

import (
	"fmt"
	"strings"

	"dawngate/server/internal/tunnel"
)

// The release's default server: a player who downloads a release and starts Start-Client.exe finds the project's
// public server in the server list, selected on the login screen, without typing an address. It is put into a new
// list once (a list with no server of the player's yet; This PC doesn't count) and remembered in the list's file
// (default_server), so a player who removes it doesn't get it back. A Start-Client.ini whose server names an address
// (an operator's client package, an address the player set) keeps it and gets no default, nor does a list that has a
// server of the player's already, a start without the server picker (picker = off, tunnel = off) or a test run
// (--test-lane, --test-park).

// ReleaseDefaultServer is the project's public server, the address a release offers (Start-Client.ini's comment
// names it too).
const ReleaseDefaultServer = "opendawngate.com"

// DefaultServer is the default server's address (its tunnel at DefaultServerPort, TCP and UDP). Empty: none (the
// tests set it so).
var DefaultServer = ReleaseDefaultServer

// DefaultServerPort is the default server's tunnel port.
const DefaultServerPort = tunnel.DefaultPort

// defaultServerFor is the default server for this start: DefaultServer when Start-Client.ini names no server (no
// file, no server key, or server = empty) and this isn't a test run; "" otherwise.
func defaultServerFor(ccfg Config, testRun bool) string {
	if testRun || DefaultServer == "" || strings.TrimSpace(ccfg["server"]) != "" {
		return ""
	}
	return DefaultServer
}

// defaultServerLine is the one line Start-Client prints while the default server is the one the login screen selects:
// which server that is and how to play on another (also when it doesn't answer).
func defaultServerLine(address string) string {
	return fmt.Sprintf("  server   %s (the project's public server) is selected on the login screen. For another server, "+
		"or when it shows offline: click SERVER above the login, then This PC or ADD SERVER.", address)
}

// isDefaultServer says whether a list entry's address is the default server's.
func isDefaultServer(address string) bool {
	return DefaultServer != "" && strings.EqualFold(address, DefaultServer)
}
