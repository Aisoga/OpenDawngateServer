package launcher

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dawngate/server/internal/setup"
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

// ReleaseDefaultServerPin is the tunnel key of the project's public server (its gateway's pin, 64 hex digits: what
// its Start-Server names for --gateway-pin and a client package carries as gateway_pin). The release trusts it for
// ReleaseDefaultServer from the first start, so a new player's first login doesn't stop at "New server key" with a
// fingerprint they have nothing to compare with, and a server that answers for that address with another key is
// refused as KEY CHANGED instead of offered for trust. It is taken only while no key is trusted for the address: a
// key the player trusted before (by a login, --gateway-pin, Start-Client.ini's gateway_pin) stays. The price: when
// the public server's key is ever made anew, a release with the old one refuses the server until an update.
const ReleaseDefaultServerPin = "4ad1c75d5eaafd4bb3fd0dd7c9173b0744270c768cec81f70d7214c48fcc8e6c"

// DefaultServerPin is the key trusted for DefaultServer (ReleaseDefaultServerPin's rule). Empty: none (the tests set
// it so, with their own default server).
var DefaultServerPin = ReleaseDefaultServerPin

// releasePinSource names the release's key in messages.
const releasePinSource = "this release's key for the project's public server"

// releasePin is the key this release carries for a server address: DefaultServerPin for the default server.
func releasePin(address string) (tunnel.Pin, bool) {
	if !isDefaultServer(address) || DefaultServerPin == "" {
		return tunnel.Pin{}, false
	}
	p, err := tunnel.ParsePin(DefaultServerPin)
	return p, err == nil
}

// trustReleasePin stores the release's key as the trusted one of a server address when the release carries one for
// it (releasePin) and none is stored yet (stored true). A stored key stays, the same or another one: the server's
// key then meets it as for any server (the KEY CHANGED path).
func trustReleasePin(l setup.Layout, address string) (pin tunnel.Pin, stored bool, err error) {
	pin, ok := releasePin(address)
	if !ok {
		return pin, false, nil
	}
	store := TrustedGateway(l, address)
	if _, err := os.Stat(store); err == nil {
		return pin, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(store), 0o755); err != nil {
		return pin, false, err
	}
	if err := os.WriteFile(store, []byte(pin.String()+"\n"), 0o644); err != nil {
		return pin, false, err
	}
	return pin, true, nil
}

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
