package launcher

import (
	"errors"
	"net"
	"testing"
	"time"
)

// The tests that listen on an address of their own (127.0.9.x, the game's fixed ports) can't run twice at a time on one
// PC: another checkout's "go test" listens on the same ones ("only one usage of each socket address"). So such a test
// calls lockAddresses first, and waits until no other run has the addresses. The lock is a port of its own: the system
// frees it when a run ends, however it ends.
const (
	addressLock = "127.0.9.254:42127"
	addressWait = 5 * time.Minute // go test's own limit is 10 for the whole package
)

var addressesHeld bool // the package's tests run one after the other

func lockAddresses(t *testing.T) {
	t.Helper()
	if addressesHeld {
		return // the test has it already
	}
	ln, err := waitForAddress(addressLock, addressWait, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	addressesHeld = true
	t.Cleanup(func() { // after the clean-ups of what the test starts from here on
		addressesHeld = false
		ln.Close()
	})
}

// waitForAddress listens on addr, as soon as no other run does.
func waitForAddress(addr string, limit time.Duration, say func(string, ...any)) (net.Listener, error) {
	for start, said := time.Now(), false; ; time.Sleep(50 * time.Millisecond) {
		ln, err := net.Listen("tcp4", addr)
		if err == nil {
			if said {
				say("waited %s for it", time.Since(start).Round(100*time.Millisecond))
			}
			return ln, nil
		}
		if !said {
			said = true
			say("waiting for another go test of this package on this PC: it holds the tests' addresses 127.0.9.x (%s)", addr)
		}
		if time.Since(start) > limit {
			return nil, errors.New("another go test of this package on this PC still holds the tests' addresses 127.0.9.x after " +
				limit.String() + ": end it, or run this one later (" + err.Error() + ")")
		}
	}
}

func TestLockAddresses(t *testing.T) {
	lockAddresses(t)
	lockAddresses(t)
	const addr = "127.0.9.253:42127"
	var said int
	say := func(string, ...any) { said++ }
	first, err := waitForAddress(addr, addressWait, say)
	if err != nil || said != 0 {
		t.Fatalf("a free lock: %v, %d lines", err, said)
	}
	if _, err := waitForAddress(addr, 200*time.Millisecond, say); err == nil || said != 1 {
		t.Fatalf("a held lock past the limit: %v, %d lines", err, said)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		first.Close()
	}()
	second, err := waitForAddress(addr, addressWait, say)
	if err != nil || said != 3 { // that it waits, then how long it did
		t.Fatalf("a lock given up meanwhile: %v, %d lines", err, said)
	}
	second.Close()
}
