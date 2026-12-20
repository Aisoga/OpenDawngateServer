package launcher

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/exepatch"
)

// What tells this project's client from every other Dawngate client on the same PC (another project's, one built from
// this source). Two of them run side by side because nothing here is shared with the shipped game's own names:
//
//   - the address on this PC the game talks to (OwnTunnelAddresses): the game's ports are compiled into it, so two
//     clients can't use one address. 127.0.0.1 stays free for clients that know no other, whichever starts first;
//   - the game's per-user folders (OwnDataSuffix): two games that share them overwrite each other's options and log;
//   - the one-client locks (OwnGameMutex, OwnRunMutex): the shipped game's own lock (Global\Dawngate) refuses every
//     second client, so the game starts with -multipleInstances and neither takes nor checks it; these two keep this
//     project's client from running twice;
//   - the launcher's answer to a second start (launcherMarker).
//
// A client built from this source that should run beside this one needs values of its own here.
const (
	// OwnDataSuffix ends the names of the per-user folders: %APPDATA%\DawngateData1 and Documents\Dawngate1 (one letter
	// or digit, exepatch.CheckDataSuffix; the test lanes use letters).
	OwnDataSuffix = "1"
	// OwnGameMutex exists while a game Start-Client started runs: the game's process holds it (holdMutex), so it
	// outlasts a Start-Client that was killed.
	OwnGameMutex = `Global\OpenDawngate game`
	// OwnRunMutex exists while Start-Client runs.
	OwnRunMutex = `Global\OpenDawngate Start-Client`
	// launcherMarker is the launcher page's answer to POST /focus: a second Start-Client knows the first one by it. The
	// page's port may be another project's launcher's, so it is asked only while OwnRunMutex is held.
	launcherMarker = "OpenDawngate Start-Client launcher"
	// gameArgs is the game's command line.
	gameArgs = "-multipleInstances"
)

// OwnTunnelAddresses are the addresses on this PC Start-Client listens on for the game: the first whose ports are free.
var OwnTunnelAddresses = []string{"127.0.0.21", "127.0.0.22", "127.0.0.23", "127.0.0.24", "127.0.0.25", "127.0.0.26",
	"127.0.0.27", "127.0.0.28", "127.0.0.29"}

// tunnelAddresses are OwnTunnelAddresses; under Wine only 127.0.0.1, the one loopback address it binds exactly (a
// socket on another one listens on every address).
func tunnelAddresses() []string {
	if underWine() {
		return []string{DefaultTunnelAddress}
	}
	return OwnTunnelAddresses
}

// chooseTunnelAddress picks the address for this start: the one the player copy is patched for when its ports are free
// (the copy then stays as it is), else the first of addrs whose ports are. With keep (--check, --setup-only: nothing
// listens, and a running Start-Client may hold the ports) it is the copy's address, or the first, without a look at the
// ports. The error names the port in the way on the address tried first.
func chooseTunnelAddress(clientCopy string, addrs []string, keep bool, free func(ip string) error) (string, error) {
	order := slices.Clone(addrs)
	if have := copyTunnelAddress(clientCopy); slices.Contains(addrs, have) {
		order = append([]string{have}, slices.DeleteFunc(order, func(a string) bool { return a == have })...)
	}
	if keep {
		return order[0], nil
	}
	var first error
	for _, a := range order {
		err := free(a)
		if err == nil {
			return a, nil
		}
		if first == nil {
			first = err
		}
	}
	return "", first
}

// copyTunnelAddress is the address the player copy's game connects to ("": no copy, or one that doesn't read).
func copyTunnelAddress(clientCopy string) string {
	b, err := os.ReadFile(filepath.Join(clientCopy, "game", "Dawngate.exe"))
	if err != nil {
		return ""
	}
	d, err := exepatch.Describe(b)
	if err != nil {
		return ""
	}
	return d["redirector"]
}

// frontPortsFree says whether the ports the front needs (the game's: DefaultFrontPorts) can be bound on ip.
func frontPortsFree(ip string) error {
	for _, p := range DefaultFrontPorts.TCP() {
		ln, err := net.Listen("tcp4", net.JoinHostPort(ip, strconv.Itoa(p)))
		if err != nil {
			return fmt.Errorf("TCP port %d on %s: %w", p, ip, err)
		}
		ln.Close()
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(ip), Port: DefaultFrontPorts.QoS})
	if err != nil {
		return fmt.Errorf("UDP port %d on %s: %w", DefaultFrontPorts.QoS, ip, err)
	}
	c.Close()
	return nil
}

// errNoTunnelAddress is the start's failure when no address is free.
func errNoTunnelAddress(addrs []string, err error) error {
	where := addrs[0]
	if len(addrs) > 1 {
		where = fmt.Sprintf("any address from %s to %s", addrs[0], addrs[len(addrs)-1])
	}
	return fmt.Errorf("The game's ports can't be used on %s of this PC (%v): another program holds them, or Windows keeps them "+
		"for itself. Close the other program, or restart the PC, then start Start-Client.exe again.", where, err)
}

// serverFolder names a server's folder under servers\ by its address. This PC's server runs on an address made from the
// front's (ThisPCAddress), which changes with it; its folder (the switches, the kept login, its key) and its
// certificates (newThisPC) keep one name, that of a front on 127.0.0.1.
func serverFolder(server string) string {
	for _, a := range OwnTunnelAddresses {
		if server == ThisPCAddress(a) {
			return ThisPCAddress(DefaultTunnelAddress)
		}
	}
	return server
}

// serverDir is a server's folder (serverFolder) in Dawngate-Data.
func serverDir(l setup.Layout, server string) string {
	return filepath.Join(l.Root, "servers", serverFolder(server))
}

// runLockWait is how long a start waits for an earlier Start-Client that is just starting (its launcher's page isn't up
// yet) or ending (the server on this PC closes).
var runLockWait = 8 * time.Second

// claimRun takes OwnRunMutex for this process; the tests replace it (a Start-Client may run on the PC).
var claimRun = func() (release func(), err error) { return claimMutex(OwnRunMutex) }

// startClientRunning is whether another Start-Client runs (it holds OwnRunMutex); the tests replace it.
var startClientRunning = func() bool { return mutexExists(OwnRunMutex) }

// errMutexHeld: another process holds the mutex.
var errMutexHeld = errors.New("held by another process")

// takeRun takes the run lock, waiting up to runLockWait for a Start-Client that holds it; focus (nil: none) is asked
// meanwhile whether that one's launcher took over (its window came forward: focused). The Start-Client an update started
// shares the lock with the one it replaced, which waits for it (startUpdated).
func takeRun(focus func() bool) (release func(), focused bool, err error) {
	deadline := time.Now().Add(runLockWait)
	for {
		release, err = claimRun()
		if !errors.Is(err, errMutexHeld) { // taken; or no lock to be had at all: the start goes on without one
			return release, false, nil
		}
		if os.Getenv(UpdatedFromEnv) != "" {
			return release, false, nil
		}
		release()
		if focus != nil && focus() {
			return nil, true, nil
		}
		if !time.Now().Before(deadline) {
			return nil, false, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}
