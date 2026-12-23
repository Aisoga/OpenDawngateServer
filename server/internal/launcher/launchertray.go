package launcher

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"dawngate/server/internal/appwin"
	"dawngate/server/internal/tray"
)

// The launcher with its tray icon (M49). Start-Client must run as long as the game does, since the game's
// connection goes through it; its window needn't. With the icon there
//
//   - the window goes once the game is logged in and comes back at the game's end (after an editor's Test the editor does);
//   - the window's X leaves the icon or quits, as the player chose at the first X; during a game it closes the window only;
//   - a click on it turns all notifications off or on, and it shows a mute mark while none is shown; a double click opens
//     the launcher;
//   - the menu opens the launcher, plays on the last server, closes the game, pauses the notifications and quits;
//   - the notifications are shown (notify.go) and calls for players are listened for (listen.go).
//
// Without an icon (another system, no WebView2, a script's start) nothing of this is there and the launcher behaves as
// before it.

// trayIcon is the icon (tray.Tray; the tests' and the test hook's stand-ins).
type trayIcon interface {
	Notify(tray.Note) error
	SetTip(string)
	SetMuted(bool)
	Close()
}

// startTray shows an icon (the tests replace it).
var startTray = func(o tray.Options) (trayIcon, error) { return tray.Start(o) }

// The menu's lines.
const (
	trayOpen = iota + 1
	trayPlay
	trayCloseGame
	trayPauseHour
	trayPauseTomorrow
	trayResume
	traySettings
	trayQuit
	trayUpdate
	trayNotes
)

// trayIdleAfter is how long the launcher sits in the tray before what only a player at it needs is put to rest.
const trayIdleAfter = 10 * time.Minute

const trayName = "OpenDawngate"

// launcherTray is the launcher's part for it (launcherApp embeds it). Its zero value is a launcher without an icon.
type launcherTray struct {
	settings *launcherSettings
	icon     trayIcon
	notes    *launcherNotes
	calls    *callListener
	windows  *launcherWindows

	playing   func() bool          // the player is in shaper select or a match (nil: not known)
	rest      func()               // what rests in the tray (the front's session, This PC's server; nil: nothing)
	gameFocus func(pid int)        // brings the game's window forward
	gameFront func(pid int) bool   // the game's window is in front
	joinCall  func(playerCallJoin) // hands a call's code to the front, for the game's next menu
	dropCall  func()               // takes it back

	pageMu  sync.Mutex // the settings as the page last got them: its poll looks many times a second
	pageAt  time.Time
	pageSet *pageSettings

	showing  string        // what the page opens once ("settings")
	question *pageQuestion // what the page asks
	answered func(yes bool)
	asked    int
	probedAt time.Time   // the list's last probe
	pauseEnd *time.Timer // the pause's end: the icon's mark goes
	tipMu    sync.Mutex  // one tip at a time, so an older one never comes last
	callMu   sync.Mutex
	gameTest bool // the running game is an editor's Test

	launcherReady // the next Play and an update got ready ahead (launcherready.go)
}

// playerCallJoin is a call's code on its way into the game.
type playerCallJoin struct{ Tag, Code, By string }

// pageQuestion is a question the page asks the player, answered with POST /api/answer.
type pageQuestion struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	Yes   string `json:"yes"`
}

// trayWanted says whether this start gets an icon: a launcher with a window of its own, which can be closed and opened
// again. A script's start, a browser's window, Wine and a test lane without the test hook get none.
func (r launcherRun) trayWanted() bool {
	switch {
	case r.settings == nil:
		return false
	case r.trayTest != "":
		return true
	}
	return r.window && !r.game.park && trayPossible()
}

// trayPossible (the tests replace it) says whether this PC can close and open the launcher's window.
var trayPossible = func() bool {
	_, ok := appwin.Available()
	return ok && os.Getenv(envWindowBrowser) == "" && !underWine()
}

// withTray shows the icon and starts what comes with it, before the launcher's window opens; open opens one. It returns
// what ends it all.
func (a *launcherApp) withTray(r launcherRun, open func() *appWindow) (end func()) {
	if !r.trayWanted() {
		return func() {}
	}
	a.settings, a.rest, a.findUpdate = r.settings, r.rest, r.findUpdate
	a.gameFocus, a.gameFront = func(pid int) { focusGame(pid) }, gameInFront
	if r.tracker != nil {
		a.playing = r.tracker.inMatch
	}
	a.notes = &launcherNotes{settings: a.settings, playing: a.playing, front: a.gameInFront, logf: a.logf}
	if r.front != nil {
		a.calls = newCallListener(r.front, a.logf)
		a.calls.kinds, a.calls.got = a.wantedCalls, func(srv listenServer, c playerCall) { go a.gotCall(srv, c) }
		a.calls.muted = func(address string) bool { return a.settings.get().muted(address) }
		a.joinCall = func(c playerCallJoin) { r.front.FollowCall(c.Tag, c.Code, c.By) }
		a.dropCall = r.front.DropCall
	}
	o := tray.Options{Tip: trayName, Menu: a.menu, Pick: a.pick, Click: func() { go a.clickIcon() }, Open: func() { go a.showWindow() },
		NoteClick: a.notes.clicked, Logf: func(format string, args ...any) { a.logf("tray icon: "+format, args...) }}
	var icon trayIcon
	if r.trayTest != "" {
		icon = &hookTray{file: r.trayTest, o: o}
	} else {
		var err error
		if icon, err = startTray(o); err != nil {
			a.logf("no tray icon: %v (the window stays while the game runs, as before)", err)
			return func() {}
		}
	}
	a.notes.out = icon.Notify
	if r.window {
		a.windows.open = open
	}
	a.icon = icon
	a.settings.onChange(func() {
		a.settingsStale()
		a.calls.look()
		a.tip()
	})
	a.tip()
	if r.tracker != nil {
		r.tracker.onMoved(a.gameMoved)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func(calls *callListener) {
		defer close(done)
		if calls != nil {
			calls.run(ctx)
		}
	}(a.calls)
	go a.keepReady(ctx, !r.hidden, readyDefault)
	a.logf("tray icon: there; the window goes while the game runs, its X %s", map[string]string{"": "asks what it does",
		closeToTray: "keeps the icon", closeQuits: "quits"}[a.settings.onClose()])
	return func() {
		icon.Close()
		cancel()
		a.mu.Lock()
		if a.pauseEnd != nil {
			a.pauseEnd.Stop()
		}
		a.mu.Unlock()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
}

// hasTray says whether the launcher has its icon.
func (a *launcherApp) hasTray() bool { return a.icon != nil }

// showWindow brings the launcher's window forward, or with the tray icon opens it again.
func (a *launcherApp) showWindow() {
	if a.hasTray() {
		a.mu.Lock()
		quitting := a.state == launcherQuitting
		a.quitAfter = false // it is used again: what was closed before counts no more
		a.mu.Unlock()
		if quitting {
			return
		}
		defer a.wakeProbe()
	}
	if a.game.focus != nil {
		a.game.focus()
	}
}

// watched says whether somebody can see the launcher's page: its list is probed only then. A launcher without an icon
// always counts as watched.
func (a *launcherApp) watched() bool {
	return !a.hasTray() || a.windows.open == nil || a.windows.get() != nil
}

// hideForGame closes the window: the game shows its menu now. A Test's launcher window is minimised already and stays, and
// so does a launcher without an icon.
func (a *launcherApp) hideForGame() {
	if !a.hasTray() || a.windows == nil {
		return
	}
	a.mu.Lock()
	test := a.test != nil && a.gameTest
	a.mu.Unlock()
	if test {
		return
	}
	go func() {
		if a.windows.hide() {
			a.logf("the window is closed while the game runs; the tray icon stays")
		}
	}()
}

// closedToTray handles the window's close by the player when only the window goes (true): during a game always, else
// when the X leaves the icon.
func (a *launcherApp) closedToTray(running bool) bool {
	if !a.hasTray() {
		return false
	}
	if running {
		a.logf("the window was closed during a game: the launcher stays in the tray")
		return true
	}
	if a.settings.onClose() != closeToTray {
		return false
	}
	a.logf("the window was closed: the launcher stays in the tray")
	a.idle()
	return true
}

// idle puts to rest what only a player at the launcher needs, when it still sits in the tray after a while.
func (a *launcherApp) idle() {
	if a.rest == nil {
		return
	}
	time.AfterFunc(trayIdleAfter, func() {
		a.mu.Lock()
		quiet := a.state == launcherMain && a.g == nil && !a.busy
		a.mu.Unlock()
		if quiet && !a.watched() && len(a.openEditors()) == 0 {
			a.logf("in the tray for %s: This PC's server and the last game's connection rest", trayIdleAfter)
			a.rest()
		}
	})
}

// restInTray ends the last game's session and This PC's own server; the next Play starts both again.
func restInTray(f *Front, pc *thisPC) {
	if f != nil {
		f.RestSession()
	}
	if pc != nil {
		pc.stopServer("the launcher in the tray") // Start-Client's own; a Start-Server of this folder isn't ended
	}
}

// menu is the icon's menu as things stand now.
func (a *launcherApp) menu() []tray.Item {
	p := a.settings.get()
	now := a.settings.clock()
	a.mu.Lock()
	s, ok := a.server(a.selected)
	game, playable := a.g != nil, a.state == launcherMain && !a.busy
	in := a.logins == nil || a.account() != nil
	upd := a.update
	a.mu.Unlock()
	quit := "Quit"
	if game {
		quit = "Quit and close the game"
	}
	items := []tray.Item{{ID: trayOpen, Text: "Open " + trayName, Default: true}}
	switch {
	case game:
		items = append(items, tray.Item{ID: trayCloseGame, Text: "Close the game"})
	case ok:
		items = append(items, tray.Item{ID: trayPlay, Text: "Play on " + s.Name, Disabled: !playable || !in})
	}
	if upd != "" {
		items = append(items, tray.Item{ID: trayUpdate, Text: "Update to " + upd, Disabled: game || !playable})
	}
	items = append(items, tray.Item{Separator: true}, tray.Item{ID: trayNotes, Text: "Notifications", Checked: !p.silent(now)})
	if until, paused := p.pausedUntil(now); paused {
		items = append(items, tray.Item{ID: trayResume, Text: "Notifications are paused " + pausedText(until, now), Checked: true})
	} else {
		items = append(items, tray.Item{Text: "Pause notifications", Disabled: !p.notesOn(), Sub: []tray.Item{
			{ID: trayPauseHour, Text: "For an hour"}, {ID: trayPauseTomorrow, Text: "Until tomorrow"}}})
	}
	return append(items, tray.Item{ID: traySettings, Text: "Settings"}, tray.Item{Separator: true},
		tray.Item{ID: trayQuit, Text: quit})
}

// pick is a picked line of the menu (on the icon's thread: it doesn't wait).
func (a *launcherApp) pick(id int) {
	pause := func(what string) {
		if err := a.SetSettings(settingsChange{Pause: &what}); err != nil {
			a.logf("%v", err)
		}
	}
	switch id {
	case trayOpen:
		go a.showWindow()
	case trayPlay:
		go a.playFromTray()
	case trayCloseGame:
		if err := a.CloseGame(); err != nil {
			a.logf("%v", err)
		}
	case trayNotes:
		go a.clickIcon()
	case trayPauseHour:
		go pause("hour")
	case trayPauseTomorrow:
		go pause("tomorrow")
	case trayResume:
		go pause("off")
	case traySettings:
		go a.showSettings()
	case trayUpdate:
		go func() {
			a.showWindow()
			if err := a.failed(a.InstallUpdate()); err != nil {
				a.logf("%v", err)
			}
		}()
	case trayQuit:
		a.Quit("the tray icon's Quit")
	}
}

// showSettings opens the window with the settings.
func (a *launcherApp) showSettings() {
	a.mu.Lock()
	a.showing = "settings"
	a.mu.Unlock()
	a.showWindow()
}

// clickIcon is a click on the icon (and the menu's Notifications): all notifications off, or on again, whether they were
// off or paused. With every kind switched off there is nothing to turn on: the settings open.
func (a *launcherApp) clickIcon() {
	p := a.settings.get()
	on, off := p.silent(a.settings.clock()), "off"
	if err := a.SetSettings(settingsChange{Notes: &on, Pause: &off}); err != nil {
		a.logf("%v", err)
		return
	}
	a.logf("notifications: %s (the tray icon)", onOffWord(on))
	if on && !p.anyKind() {
		a.showSettings()
	}
}

// playFromTray is the menu's Play: the window shows how far it is and goes again at the game's login.
func (a *launcherApp) playFromTray() {
	a.showWindow()
	a.freshList()
	if err := a.Play(); err != nil {
		a.failed(err)
	}
}

// freshList probes the servers before a Play from the tray, where the list may be hours old.
func (a *launcherApp) freshList() {
	a.mu.Lock()
	old := a.probedAt.IsZero() || time.Since(a.probedAt) > 15*time.Second
	a.mu.Unlock()
	if old {
		a.Probe()
	}
}

// tip keeps the icon as things are: its tooltip says what runs and whether notifications are shown, and it has the mute
// mark while none is.
func (a *launcherApp) tip() {
	if !a.hasTray() {
		return
	}
	a.tipMu.Lock()
	defer a.tipMu.Unlock()
	a.mu.Lock()
	text := trayName
	if a.g != nil {
		text += ": playing on " + a.gameName
	}
	if a.update != "" && a.g == nil {
		text += ": version " + a.update + " is ready"
	}
	p, now := a.settings.get(), a.settings.clock()
	until, paused := p.pausedUntil(now)
	if a.pauseEnd != nil {
		a.pauseEnd.Stop()
		a.pauseEnd = nil
	}
	if paused {
		a.pauseEnd = time.AfterFunc(until.Sub(now)+time.Second, a.tip)
	}
	a.mu.Unlock()
	switch {
	case !p.notesOn() || !p.anyKind():
		text += "\nNotifications are off. Click to turn them on."
	case paused:
		text += "\nNotifications are paused " + pausedText(until, now) + ". Click to turn them on."
	}
	a.icon.SetTip(text)
	a.icon.SetMuted(p.silent(now))
}

// gameMoved is the tracker's report that the player went from one part of the game to another.
func (a *launcherApp) gameMoved(from, to presenceState) {
	a.calls.look() // nothing is listened for during a match
	if !matchStarting(from, to) {
		return
	}
	a.mu.Lock()
	pid := 0
	if a.g != nil {
		pid = a.g.ID()
	}
	a.mu.Unlock()
	if pid == 0 {
		return
	}
	a.notes.show(noteMatch, "", "Your match is starting", "Click to go to the game.", func() {
		if a.gameFocus != nil {
			a.gameFocus(pid)
		}
	})
}

// gameInFront says whether the player has the game in front of them.
func (a *launcherApp) gameInFront() bool {
	a.mu.Lock()
	g := a.g
	a.mu.Unlock()
	return g != nil && a.gameFront != nil && a.gameFront(g.ID())
}

// ask puts a question on the page and opens the window for it; answered runs with the player's answer. A new question
// takes the place of one that wasn't answered.
func (a *launcherApp) ask(title, text, yes string, answered func(yes bool)) {
	a.mu.Lock()
	a.asked++
	a.question = &pageQuestion{ID: strconv.Itoa(a.asked), Title: title, Text: text, Yes: yes}
	a.answered = answered
	a.mu.Unlock()
	a.showWindow()
}

// Answer is the player's answer (POST /api/answer).
func (a *launcherApp) Answer(id string, yes bool) error {
	a.mu.Lock()
	if a.question == nil || a.question.ID != id {
		a.mu.Unlock()
		return callErr(http.StatusConflict, "That question isn't open any more.")
	}
	f := a.answered
	a.question, a.answered = nil, nil
	a.mu.Unlock()
	if f != nil {
		go f(yes)
	}
	return nil
}

// Shown is the page's word that it opened what the tray's menu asked for (POST /api/shown).
func (a *launcherApp) Shown() {
	a.mu.Lock()
	a.showing = ""
	a.mu.Unlock()
}

// noteServers are the servers whose calls can be listened for, for the settings: those with a kept login.
func (a *launcherApp) noteServers() []pageNoteServer {
	if a.calls == nil {
		return nil
	}
	var out []pageNoteServer
	for _, s := range a.calls.front.listenServers() {
		out = append(out, pageNoteServer{Tag: s.Tag, Name: capText(cleanLine(s.Name), 64), Line: a.calls.line(s.Address)})
	}
	return out
}

// pageSettings is the settings for the page (nil: a launcher without an icon). They are looked up anew once a second
// and after a change (settingsStale): the kept logins are files and the start with Windows is in the registry.
func (a *launcherApp) pageSettings() *pageSettings {
	if !a.hasTray() {
		return nil
	}
	a.pageMu.Lock()
	defer a.pageMu.Unlock()
	if a.pageSet == nil || time.Since(a.pageAt) > time.Second {
		a.pageSet = a.settings.page(a.noteServers(), func(tag string) string {
			b, _ := a.servers.launcherFind(tag)
			return b.Address
		})
		a.pageAt = time.Now()
	}
	return a.pageSet
}

func (a *launcherApp) settingsStale() {
	a.pageMu.Lock()
	a.pageSet = nil
	a.pageMu.Unlock()
}

// wantedCalls are the kinds of calls to listen for now (none: a switch, a pause, a match).
func (a *launcherApp) wantedCalls() []string {
	p := a.settings.get()
	if _, paused := p.pausedUntil(a.settings.clock()); paused || !p.notesOn() || a.playing != nil && a.playing() {
		return nil
	}
	a.mu.Lock()
	quitting := a.state == launcherQuitting
	a.mu.Unlock()
	if quitting {
		return nil
	}
	var kinds []string
	for _, k := range noteKinds {
		if k.Calls && p.kindOn(k) {
			kinds = append(kinds, k.ID)
		}
	}
	return kinds
}

// callText is a call's notification.
func callText(srv listenServer, c playerCall) (title, text string) {
	if c.Kind == noteQueue {
		text = fmt.Sprintf("%d of %d players", c.Players, c.Seats)
		if c.StartsS > 0 {
			text += fmt.Sprintf(", the match starts in %d:%02d", c.StartsS/60, c.StartsS%60)
		}
		return c.By + " waits in the PvP queue", text + ".\nClick to open the game on " + srv.Name + ", then press PLAY there."
	}
	text = "Custom game"
	if c.MapName != "" {
		text += " on " + c.MapName
	}
	if c.ModTitle != "" {
		text += " with " + c.ModTitle
	}
	return c.By + " is looking for players", fmt.Sprintf("%s, %d of %d players.\nClick to join on %s.", text, c.Players, c.Seats, srv.Name)
}
