package launcher

import (
	"os"
	"syscall"
	"testing"
)

// The windowed build's Ctrl+C and console close (interrupt.go): a registered channel gets the signal without the
// sender ever waiting, a signal nobody waits for is not taken (Windows then ends the program), and the old
// Start-Client that only waits for the updated one takes it and does nothing.
func TestInterruptDelivery(t *testing.T) {
	reset := func() {
		interrupts.mu.Lock()
		interrupts.chans, interrupts.ignore = nil, false
		interrupts.mu.Unlock()
	}
	reset()
	t.Cleanup(reset)
	if deliverInterrupt(os.Interrupt) {
		t.Error("a signal nobody waits for was taken")
	}
	ch := make(chan os.Signal, 1)
	notifyInterrupt(ch)
	if !deliverInterrupt(os.Interrupt) || !deliverInterrupt(syscall.SIGTERM) { // the second finds the channel full
		t.Error("a signal somebody waits for wasn't taken")
	}
	if s := <-ch; s != os.Interrupt {
		t.Errorf("the channel got %v", s)
	}
	select {
	case s := <-ch:
		t.Errorf("a second signal %v was kept for a full channel", s)
	default:
	}
	stopInterrupt(ch)
	if deliverInterrupt(os.Interrupt) {
		t.Error("a signal was taken after the stop")
	}
	select {
	case s := <-ch:
		t.Errorf("the stopped channel got %v", s)
	default:
	}
	ignoreInterrupt()
	if !deliverInterrupt(os.Interrupt) {
		t.Error("an ignored signal wasn't taken")
	}
}
