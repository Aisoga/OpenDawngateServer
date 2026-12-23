package launcher

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// toTray closes the window of a launcher whose X keeps the icon.
func (r *trayRig) toTray() {
	r.t.Helper()
	r.set(settingsChange{Close: ptr(closeToTray)})
	r.x()
	r.until("the window is gone", r.gone)
}

// Alone in the tray the launcher does Play's preparation once; a Play pressed meanwhile waits for it, and the player's
// Cancel on the page ends both.
func TestReadyAhead(t *testing.T) {
	r := newTrayRig(t)
	gate := make(chan struct{})
	var preps []string
	started := make(chan struct{}, 4)
	var fail error
	r.app.game.prepare = func(tag string, _ io.Writer) error {
		r.mu.Lock()
		preps = append(preps, tag)
		n, err := len(preps), fail
		r.mu.Unlock()
		started <- struct{}{}
		if n == 1 {
			<-gate
		}
		return err
	}
	count := func() int { r.mu.Lock(); defer r.mu.Unlock(); return len(preps) }
	every := readyDefault
	every.look = 5 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.app.keepReady(ctx, true, every); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(40 * time.Millisecond)
	if count() != 0 {
		t.Fatal("prepared while the player is at the launcher")
	}
	r.toTray()
	<-started
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	if st := r.app.State(); st.State != launcherPreparing || count() != 1 {
		t.Fatalf("Play didn't wait: %s, %d preparations", st.State, count())
	}
	close(gate)
	r.waitState(launcherInGame)
	r.game(0).end(0)
	r.waitState(launcherMain)
	if count() != 2 {
		t.Errorf("%d preparations, want the one ahead and Play's", count())
	}

	// cancelled on the page while Play waits: no second download starts
	r.mu.Lock()
	preps, fail, gate = nil, errPlayCancelled, make(chan struct{})
	hold := gate
	r.app.game.prepare = func(string, io.Writer) error { started <- struct{}{}; <-hold; return errPlayCancelled }
	r.mu.Unlock()
	for len(started) > 0 {
		<-started
	}
	go r.app.getReady()
	<-started
	if err := r.app.Play(); err != nil {
		t.Fatal(err)
	}
	close(hold)
	r.waitState(launcherMain)
	if len(started) != 0 {
		t.Error("the cancelled preparation started again")
	}

	// another server's is ended, not waited out: Play's own follows
	other := &readyRun{tag: "b", done: make(chan struct{}), err: errPlayCancelled}
	close(other.done)
	if err := r.app.waitReady(other, "a"); err != nil {
		t.Errorf("another server's cancelled preparation ended Play: %v", err)
	}
}

// What isn't asked for isn't got ready: This PC, no login, a game.
func TestReadyNotNow(t *testing.T) {
	r := newTrayRig(t)
	r.app.game.prepare = func(tag string, _ io.Writer) error { t.Errorf("prepared for %s", tag); return nil }
	r.app.Select(ThisPCTag)
	r.app.getReady()
	r.app.Select("a")
	r.app.Logout("a")
	r.app.getReady()
}

// A newer release is found and fetched in the tray, offered on the icon and the page, and installed only at the
// player's word; the launcher then ends and hands over the new program's start.
func TestUpdateInTheTray(t *testing.T) {
	fx := newUpdateFixture(t, "v0.5")
	sum := sha256.Sum256(fx.fake.ZipBytes)
	fx.fake.Digest = "sha256:" + hex.EncodeToString(sum[:])
	t.Setenv(UpdatedFromEnv, "v0.4") // this version came by an update itself: later releases are offered all the same
	r := newTrayRig(t)
	r.app.findUpdate = launcherUpdateFinder(IO{Out: io.Discard, ExeDir: fx.dir, Interactive: true},
		updateOptions{args: []string{"--tray", "--launcher", "on"}, root: filepath.Join(fx.dir, DefaultFolder), page: true})
	if r.icon.line(trayUpdate) != nil {
		t.Fatal("an update before one was looked for")
	}
	r.app.lookForUpdate()
	if l := r.icon.line(trayUpdate); l == nil || l.Text != "Update to v0.6" || r.app.State().Update != "v0.6" {
		t.Fatalf("the offer: %+v %q", l, r.app.State().Update)
	}
	if fx.file("Start-Client.exe") != "client v0.5" {
		t.Fatal("installed without the player")
	}
	asked := fx.fake.Count()

	g := r.play()
	if err := r.app.InstallUpdate(); err == nil {
		t.Error("an update during a game")
	}
	g.end(0)
	r.waitState(launcherMain)

	r.icon.o.Pick(trayUpdate)
	r.until("the launcher ends", r.quits)
	if fx.fake.Count() != asked {
		t.Error("the release was downloaded again")
	}
	r.app.mu.Lock()
	u := r.app.updated
	r.app.mu.Unlock()
	if u == nil || fx.file("Start-Client.exe") != "client v0.6" {
		t.Fatal("the new files aren't there")
	}
	if code := u.start(); code != 7 || !slices.Equal(fx.started[0][2:], []string{"--launcher", "on"}) {
		t.Errorf("the new program's start: %d %v", code, fx.started)
	}
}

// An update that doesn't install says why and the launcher goes on.
func TestUpdateInTheTrayFails(t *testing.T) {
	r := newTrayRig(t)
	r.app.findUpdate = func() *readyUpdate {
		return &readyUpdate{tag: "v9.9", fetch: func() error { return nil }, install: func() error { return errors.New("the disk is full") }}
	}
	r.app.lookForUpdate()
	r.toTray()
	if err := r.app.InstallUpdate(); err != nil {
		t.Fatal(err)
	}
	r.until("the page says why", func() bool { return strings.Contains(r.app.State().Error, "the disk is full") && !r.gone() })
	if r.app.State().State != launcherMain || r.quits() {
		t.Error("the launcher didn't go on")
	}
}

// A server that runs another release makes the launcher look for its own sooner than every updateEvery.
func TestUpdateWhenRefused(t *testing.T) {
	r := newTrayRig(t)
	looks := make(chan struct{}, 8)
	r.app.findUpdate = func() *readyUpdate { looks <- struct{}{}; return nil }
	r.app.calls = newCallListener(&fakeCalls{}, t.Logf)
	every := readyDefault
	every.look, every.refused = 5*time.Millisecond, 10*time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { r.app.keepReady(ctx, true, every); close(done) }()
	defer func() { cancel(); <-done }()
	time.Sleep(40 * time.Millisecond)
	if len(looks) != 0 {
		t.Fatal("looked for an update right after the start's look")
	}
	r.app.calls.mu.Lock()
	r.app.calls.lines["a.example"] = lineUpdate
	r.app.calls.mu.Unlock()
	select {
	case <-looks:
	case <-time.After(5 * time.Second):
		t.Error("no look although the server runs another release")
	}
}

func TestWithoutFlag(t *testing.T) {
	got := withoutFlag([]string{"--tray", "-tray=true", "--trayx", "tray", "--launcher", "on"}, "tray")
	if !slices.Equal(got, []string{"--trayx", "tray", "--launcher", "on"}) {
		t.Errorf("%q", got)
	}
}
