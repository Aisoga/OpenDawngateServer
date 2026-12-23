package launcher

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"dawngate/server/internal/update"
)

// Kept ready in the tray (M49, TRAY5): while nobody is at the launcher and no game runs, it does what the next Play
// would do for the last server (its maps, skins and mods fetched, the copy set up), so that a click on a call for
// players is mostly the game's own start; and it looks for a newer release and fetches it, because a server lets in
// only its own release and an icon that sits there for days would miss every call after the server's update. Installing
// is the player's: the icon's menu and the page offer it.

// readyTimes are its times (the tests have shorter ones).
type readyTimes struct {
	look    time.Duration // how often it is looked whether something is due, and how long the icon is alone before
	ready   time.Duration // the next Play got ready again
	again   time.Duration // the same, when the launcher was used in between
	update  time.Duration // a newer release looked for
	refused time.Duration // the same, while a server runs another release
}

var readyDefault = readyTimes{look: time.Minute, ready: 6 * time.Hour, again: 30 * time.Minute, update: 6 * time.Hour, refused: time.Hour}

// readyUpdate is a newer release: fetched ahead, then installed at the player's word, then started by the ending
// Start-Client.
type readyUpdate struct {
	tag     string
	fetch   func() error
	install func() error
	start   func() int
}

// launcherReady is the launcher's part for it (launcherTray embeds it).
type launcherReady struct {
	findUpdate func() *readyUpdate // nil: update_check = off
	updated    *readyUpdate        // installed: it starts when this one has ended

	update     string // the version that is ready to be installed
	installNow func() error
	readying   *readyRun // the preparation for the next Play that runs (nil: none)
}

// readyRun is a preparation ahead.
type readyRun struct {
	tag  string
	done chan struct{}
	err  error // when done is closed
}

// keepReady runs until ctx ends. looked: the start has asked for a newer release already.
func (a *launcherApp) keepReady(ctx context.Context, looked bool, every readyTimes) {
	var lastUpdate, lastReady, alone time.Time
	if looked {
		lastUpdate = time.Now()
	}
	t := time.NewTicker(every.look)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		now := time.Now()
		if a.findUpdate != nil && a.updateReady() == "" {
			since := now.Sub(lastUpdate)
			if since >= every.update || since >= every.refused && a.calls.refusedVersion() {
				lastUpdate = now
				a.lookForUpdate()
			}
		}
		switch {
		case !a.unattended():
			alone = time.Time{}
		case alone.IsZero():
			alone = now
		case now.Sub(lastReady) >= every.ready || alone.After(lastReady) && now.Sub(lastReady) >= every.again:
			lastReady = now
			a.getReady()
		}
	}
}

// unattended says whether the launcher sits in the tray with nothing going on.
func (a *launcherApp) unattended() bool {
	a.mu.Lock()
	quiet := a.state == launcherMain && a.g == nil && !a.busy
	a.mu.Unlock()
	return quiet && !a.watched() && len(a.openEditors()) == 0
}

// getReady does Play's preparation for the selected server ahead. A Play pressed meanwhile waits for it (waitReady).
func (a *launcherApp) getReady() {
	a.mu.Lock()
	if a.state != launcherMain || a.busy || a.readying != nil || a.selected == ThisPCTag || a.selected == "" ||
		a.logins != nil && a.account() == nil {
		a.mu.Unlock()
		return
	}
	tag, run := a.selected, &readyRun{tag: a.selected, done: make(chan struct{})}
	a.readying = run
	a.mu.Unlock()
	t0 := time.Now()
	err := a.game.prepare(tag, io.Discard)
	a.mu.Lock()
	a.readying, run.err = nil, err
	a.mu.Unlock()
	close(run.done)
	if err != nil {
		a.logf("getting the game ready for %s ahead: %v", tag, err)
		return
	}
	a.logf("the game is ready for %s (%s, in the tray)", tag, time.Since(t0).Round(time.Millisecond))
}

// waitReady waits for a preparation ahead that ran when Play for tag was pressed; another server's is ended first (its
// downloads stay). An error: the player cancelled it on the page.
func (a *launcherApp) waitReady(run *readyRun, tag string) error {
	if run == nil {
		return nil
	}
	other := run.tag != tag
	if other && a.game.content != nil {
		a.game.content.Cancel()
	}
	<-run.done
	if !other && errors.Is(run.err, errPlayCancelled) {
		return errPlayCancelled
	}
	return nil // whatever else went wrong, Play finds out itself
}

func (a *launcherApp) updateReady() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.update
}

// lookForUpdate asks for a newer release, fetches it and offers it.
func (a *launcherApp) lookForUpdate() {
	u := a.findUpdate()
	if u == nil {
		return
	}
	if err := u.fetch(); err != nil {
		a.logf("version %s couldn't be fetched ahead: %v", u.tag, err)
		return
	}
	a.logf("version %s is ready to be installed", u.tag)
	a.mu.Lock()
	a.update, a.installNow = u.tag, func() error { return a.installUpdate(u) }
	a.mu.Unlock()
	a.tip()
}

// InstallUpdate installs the update that is ready (the icon's menu, the page's button).
func (a *launcherApp) InstallUpdate() error {
	a.mu.Lock()
	f := a.installNow
	a.mu.Unlock()
	if f == nil {
		return callErr(http.StatusConflict, "No update is ready.")
	}
	return f()
}

// installUpdate replaces the program's files and ends the launcher, which then starts the new one.
func (a *launcherApp) installUpdate(u *readyUpdate) error {
	if open := a.openEditors(); len(open) > 0 {
		return callErr(http.StatusConflict, "Close %s first.", open[0].k.name())
	}
	a.mu.Lock()
	if err := a.mainOnly("An update"); err != nil || a.busy {
		a.mu.Unlock()
		if err == nil {
			err = callErr(http.StatusConflict, "Wait until the last change is done.")
		}
		return err
	}
	a.state, a.message, a.step, a.stepItems, a.errText = launcherPreparing, "Updating to "+u.tag, "Installing version "+u.tag, 0, ""
	ready := a.readying
	a.mu.Unlock()
	go func() {
		a.waitReady(ready, "")
		if err := u.install(); err != nil {
			a.mu.Lock()
			a.state, a.message, a.step = launcherMain, "", ""
			a.mu.Unlock()
			a.failed(fmt.Errorf("The update didn't install: %v", err))
			a.showWindow()
			return
		}
		a.mu.Lock()
		a.updated = u
		a.mu.Unlock()
		a.Quit("version " + u.tag + " is installed and starts now")
	}()
	return nil
}

// refusedVersion says whether a server that is listened to runs another release than this one.
func (l *callListener) refusedVersion() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, line := range l.lines {
		if line == lineUpdate {
			return true
		}
	}
	return false
}

// launcherUpdateFinder is findUpdate for a launcher that runs on (update.go): the same question with the same rules,
// asked again also after an update brought this version.
func launcherUpdateFinder(o IO, u updateOptions) func() *readyUpdate {
	return func() *readyUpdate {
		later := u
		later.later = true
		quiet := o
		var said bytes.Buffer
		quiet.Out, quiet.Live = &said, false
		src, r, own, ok := findUpdate(quiet, later)
		if !ok {
			return nil
		}
		// the new program starts with a window: the player asked for it
		later.args = withoutFlag(u.args, TrayFlag)
		up := updaterFor(quiet, later, src)
		return &readyUpdate{tag: capText(cleanLine(r.Tag), 40),
			fetch: func() error {
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
				defer cancel()
				return up.Fetch(ctx, r)
			},
			install: func() error {
				said.Reset()
				if installUpdate(quiet, later, src, r, own) {
					fmt.Fprint(o.Out, said.String())
					return nil
				}
				return errors.New(pageFailText(said.String()))
			},
			start: func() int { return startNewClient(o, later, r, own) }}
	}
}

// updaterFor installs a release into this program's folder.
func updaterFor(o IO, u updateOptions, src update.Source) update.Updater {
	running, _ := updateRunning()
	return update.Updater{Source: src, Dir: o.ExeDir, Work: filepath.Join(u.root, UpdateDir), Running: running,
		Out: o.Out, Live: o.Live, Version: updateExeVersion}
}

// withoutFlag is args without a switch.
func withoutFlag(args []string, name string) []string {
	var out []string
	for _, a := range args {
		if n := strings.TrimLeft(a, "-"); a != n && (n == name || strings.HasPrefix(n, name+"=")) {
			continue
		}
		out = append(out, a)
	}
	return out
}
