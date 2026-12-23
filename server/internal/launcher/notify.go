package launcher

import (
	"fmt"
	"sync"
	"time"

	"dawngate/server/internal/tray"
)

// The launcher's notifications (M49). They all go through launcherNotes.show, which asks may: the one
// place that decides whether one may show. A notification is of a kind (noteKinds), and each kind has its switch.

// callEvery is the least time between two calls for players shown by this launcher, whichever servers they come from.
const callEvery = 5 * time.Minute

// launcherNotes shows them.
type launcherNotes struct {
	settings *launcherSettings
	out      func(tray.Note) error // the tray icon's
	playing  func() bool           // the player is in shaper select or a match, on whichever server
	front    func() bool           // the game's window is the one in front
	logf     func(format string, a ...any)

	mu       sync.Mutex
	seq      int
	shown    string // the last one's id
	click    func() // what a click on it does
	lastCall time.Time
}

// may says whether a notification of the kind may show now, and why not. address is the server it is about.
func (n *launcherNotes) may(kind, address string) (string, bool) {
	k, ok := noteKindOf(kind)
	if !ok {
		return "there is no such kind", false
	}
	p, now := n.settings.get(), n.settings.clock()
	switch _, paused := p.pausedUntil(now); {
	case !p.notesOn():
		return "notifications are off", false
	case !p.kindOn(k):
		return "this kind is off", false
	case paused:
		return "notifications are paused", false
	case n.front != nil && n.front():
		return "the game is in front", false
	}
	if !k.Calls {
		return "", true
	}
	n.mu.Lock()
	since := now.Sub(n.lastCall)
	n.mu.Unlock()
	switch {
	case p.muted(address):
		return "this server's calls are off", false
	case n.playing != nil && n.playing():
		return "a match runs", false
	case since >= 0 && since < callEvery:
		return fmt.Sprintf("the last call was %s ago", since.Round(time.Second)), false
	}
	return "", true
}

// show shows a notification when it may; click runs in a goroutine of its own when the player clicks it.
func (n *launcherNotes) show(kind, address, title, text string, click func()) bool {
	if n == nil || n.out == nil {
		return false
	}
	if why, ok := n.may(kind, address); !ok {
		n.logf("notification %s not shown: %s", kind, why)
		return false
	}
	n.mu.Lock()
	n.seq++
	id := fmt.Sprintf("%s-%d", kind, n.seq)
	n.mu.Unlock()
	if err := n.out(tray.Note{ID: id, Title: title, Text: text, Silent: !n.settings.get().soundOn()}); err != nil {
		n.logf("notification %s not shown: %v", kind, err)
		return false
	}
	n.mu.Lock()
	n.shown, n.click = id, click
	if k, _ := noteKindOf(kind); k.Calls {
		n.lastCall = n.settings.clock()
	}
	n.mu.Unlock()
	n.logf("notification %s shown", kind)
	return true
}

// clicked is a click on the notification id (tray.Options.NoteClick): each does its work once.
func (n *launcherNotes) clicked(id string) {
	n.mu.Lock()
	var f func()
	if id == n.shown {
		f, n.click = n.click, nil
	}
	n.mu.Unlock()
	n.logf("notification %s clicked", id)
	if f != nil {
		go f()
	}
}

// matchStarting is the tracker's report that the player's match starts: from the queue or a lobby into shaper select or
// straight into the match.
func matchStarting(from, to presenceState) bool {
	return (from == psQueue || from == psLobby) && (to == psSetup || to == psMatch)
}
