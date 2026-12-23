package launcher

import (
	"sync"
	"time"
)

// fakeProcess is a started game for the tests: it exits when closed (unless it ignores WM_CLOSE, as the game
// in a match does) or killed.
type fakeProcess struct {
	pid        int
	ignore     bool // Close does nothing (only Kill ends it)
	mu         sync.Mutex
	closes     int
	kills      int
	exit       chan uint32
	once       sync.Once
	parked     bool
	released   bool
	parkStoped chan struct{}
}

func newFakeProcess(pid int) *fakeProcess {
	return &fakeProcess{pid: pid, exit: make(chan uint32, 1), parkStoped: make(chan struct{})}
}

func (g *fakeProcess) end(code uint32) { g.once.Do(func() { g.exit <- code; close(g.exit) }) }
func (g *fakeProcess) ID() int         { return g.pid }
func (g *fakeProcess) Wait() (uint32, error) {
	return <-g.exit, nil
}
func (g *fakeProcess) Exited(d time.Duration) bool {
	time.Sleep(10 * time.Millisecond)
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.ignore
}
func (g *fakeProcess) Close() {
	g.mu.Lock()
	g.closes++
	ignore := g.ignore
	g.mu.Unlock()
	if !ignore {
		g.end(0)
	}
}
func (g *fakeProcess) Kill() error {
	g.mu.Lock()
	g.kills++
	g.mu.Unlock()
	g.end(1)
	return nil
}
func (g *fakeProcess) Release() {
	g.mu.Lock()
	g.released = true
	g.mu.Unlock()
}
func (g *fakeProcess) Park(stop <-chan struct{}, prev uintptr, ev ParkEvents) {
	g.mu.Lock()
	g.parked = true
	g.mu.Unlock()
	<-stop
	close(g.parkStoped)
}
func (g *fakeProcess) counts() (int, int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.closes, g.kills
}
