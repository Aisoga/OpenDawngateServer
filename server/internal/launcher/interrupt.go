package launcher

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// Ctrl+C and the console's close reach Start-Client as Go's signals (os.Interrupt, SIGTERM) as long as Windows made
// its console before the program ran. Start-Client is built as a windowed program (no console on a double-click:
// PrepareConsole makes or joins one afterwards), and a console that comes later takes Go's own handler away. So the
// places that wait for those signals register here: with Go's signals, and with the console handler PrepareConsole
// installs (console_windows.go), which calls deliverInterrupt.

var interrupts struct {
	mu     sync.Mutex
	chans  map[chan<- os.Signal]struct{}
	ignore bool
}

// notifyInterrupt is signal.Notify(ch, os.Interrupt, syscall.SIGTERM), also for a console made after the start.
func notifyInterrupt(ch chan<- os.Signal) {
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	interrupts.mu.Lock()
	if interrupts.chans == nil {
		interrupts.chans = map[chan<- os.Signal]struct{}{}
	}
	interrupts.chans[ch] = struct{}{}
	interrupts.mu.Unlock()
}

// stopInterrupt is signal.Stop(ch).
func stopInterrupt(ch chan<- os.Signal) {
	signal.Stop(ch)
	interrupts.mu.Lock()
	delete(interrupts.chans, ch)
	interrupts.mu.Unlock()
}

// ignoreInterrupt is signal.Ignore(os.Interrupt, syscall.SIGTERM): the updated Start-Client that runs in this
// console handles them, this one only waits for it.
func ignoreInterrupt() {
	signal.Ignore(os.Interrupt, syscall.SIGTERM)
	interrupts.mu.Lock()
	interrupts.ignore = true
	interrupts.mu.Unlock()
}

// deliverInterrupt hands s to every registered channel, as Go's signals do (never waiting for a full one). It
// reports whether the signal is taken care of: somebody waits for it, or it is ignored. Not taken: Windows ends the
// program, as it does one that never asked for the signal.
func deliverInterrupt(s os.Signal) bool {
	interrupts.mu.Lock()
	defer interrupts.mu.Unlock()
	for ch := range interrupts.chans {
		select {
		case ch <- s:
		default:
		}
	}
	return interrupts.ignore || len(interrupts.chans) > 0
}
