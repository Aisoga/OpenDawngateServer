package launcher

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// From a call for players into its lobby (M49, TRAY4): one click on the notification. The launcher asks the server
// whether the lobby is still open (the lobby then shows that this player is on the way), plays on that server as its
// Play does, with the lobby's map and mod among what it downloads, and once the game shows its menu the front redeems
// the call's code: the game shows its own invite and the player says YES there.

// gotCall is a call a server sent: shown unless something the player switched off speaks against it.
func (a *launcherApp) gotCall(srv listenServer, c playerCall) {
	a.callMu.Lock() // one at a time: two servers' calls are still two within callEvery
	defer a.callMu.Unlock()
	if why, ok := a.notes.may(c.Kind, srv.Address); !ok {
		a.logf("a call on %s not shown: %s", srv.Tag, why)
		return
	}
	if ce := a.game.content; ce != nil {
		if off, _ := ce.callContent(srv.Tag, c); off != "" {
			a.logf("a call on %s not shown: %s is switched off for this server", srv.Tag, off)
			return
		}
	}
	title, text := callText(srv, c)
	a.notes.show(c.Kind, srv.Address, title, text, func() { a.followCall(srv, c) })
}

// callFailed says on the page why a call can't be followed.
func (a *launcherApp) callFailed(format string, args ...any) {
	a.failed(fmt.Errorf(format, args...))
	a.showWindow()
}

// followCall is the click on a call.
func (a *launcherApp) followCall(srv listenServer, c playerCall) {
	ctx, cancel := context.WithTimeout(context.Background(), loginCheckTimeout)
	defer cancel()
	ans, err := a.calls.coming(ctx, srv.Address, c.ID)
	if err != nil {
		a.logf("a call on %s: %v", srv.Tag, err)
		if c.Kind == noteQueue {
			a.callFailed("%s doesn't answer just now. Try Play, and PLAY in the game.", srv.Name)
			return
		}
		a.callFailed("%s doesn't answer just now, so %s's game can't be joined. Try Play and BROWSE GAMES.", srv.Name, c.By)
		return
	}
	if c.Kind == noteQueue {
		a.followQueue(srv, c, ans.State)
		return
	}
	switch ans.State {
	case "open":
		c = ans.Call
	case "full":
		a.callFailed("%s's game is full by now.", c.By)
		return
	case "started":
		a.callFailed("%s's game has started by now.", c.By)
		return
	default:
		a.callFailed("%s's game isn't open any more.", c.By)
		return
	}
	a.mu.Lock()
	state, g, tag, on, in := a.state, a.g, a.gameTag, a.gameName, a.logins == nil || a.loginsPassed > 0
	a.mu.Unlock()
	switch {
	case state == launcherQuitting:
	case g == nil && state == launcherMain:
		a.playCall(srv, c)
	case g == nil:
		a.callFailed("The game starts already. You find %s's game under BROWSE GAMES.", c.By)
	case a.playing != nil && a.playing():
		a.callFailed("You are in a match. %s's game is under BROWSE GAMES when it is over.", c.By)
	case tag == srv.Tag && in:
		if ce := a.game.content; ce != nil {
			if _, ready := ce.callContent(srv.Tag, c); !ready {
				a.ask("Restart the game?", fmt.Sprintf("%s's game needs %s, which your game doesn't have yet. The launcher "+
					"closes the game, gets it and brings you into the lobby.", c.By, callNeeds(c)), "Restart", a.restartFor(srv, c))
				return
			}
		}
		a.joinCall(playerCallJoin{Tag: srv.Tag, Code: c.Code, By: c.By})
		if a.gameFocus != nil {
			a.gameFocus(g.ID())
		}
	default:
		a.ask("Restart the game?", fmt.Sprintf("Your game is on %s, and %s's game is on %s. The launcher closes the game and "+
			"brings you there.", on, c.By, srv.Name), "Restart", a.restartFor(srv, c))
	}
}

// followQueue is the click on the queue's call. The player queues in the game: the launcher only brings them there.
func (a *launcherApp) followQueue(srv listenServer, c playerCall, queue string) {
	switch queue {
	case "open":
	case "started":
		a.callFailed("The PvP match starts already, so it is too late for this one. Press PLAY in the game to wait for the next.")
		return
	default:
		a.callFailed("Nobody waits in the PvP queue on %s any more.", srv.Name)
		return
	}
	a.mu.Lock()
	state, g, tag, on := a.state, a.g, a.gameTag, a.gameName
	a.mu.Unlock()
	switch {
	case state == launcherQuitting:
	case g == nil && state == launcherMain:
		a.playCall(srv, c)
	case g == nil:
		a.callFailed("The game starts already. Press PLAY in it to join the PvP queue.")
	case a.playing != nil && a.playing():
		a.callFailed("You are in a match.")
	case tag == srv.Tag:
		if a.gameFocus != nil {
			a.gameFocus(g.ID())
		}
	default:
		a.ask("Restart the game?", fmt.Sprintf("Your game is on %s, and %s waits in the PvP queue on %s. The launcher closes the game and "+
			"opens it there.", on, c.By, srv.Name), "Restart", a.restartFor(srv, c))
	}
}

// callNeeds names what a call's game is played with.
func callNeeds(c playerCall) string {
	var parts []string
	for _, s := range []string{c.MapName, c.ModTitle} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) == 0 {
		return "a map"
	}
	return strings.Join(parts, " and ")
}

// restartFor closes the running game at the player's yes and follows the call from the start.
func (a *launcherApp) restartFor(srv listenServer, c playerCall) func(yes bool) {
	return func(yes bool) {
		if !yes {
			return
		}
		a.mu.Lock()
		done := a.gdone
		a.mu.Unlock()
		if done != nil {
			if a.playing != nil && a.playing() { // a match started while the question was open
				a.callFailed("You are in a match now.")
				return
			}
			a.CloseGame()
			select {
			case <-done:
			case <-time.After(20 * time.Second):
				a.callFailed("The game didn't close.")
				return
			}
		}
		a.playCall(srv, c)
	}
}

// playCall plays on the call's server and hands its code to the front, for the game's menu (the queue's call has none).
func (a *launcherApp) playCall(srv listenServer, c playerCall) {
	a.showWindow()
	a.freshList()
	err := a.Select(srv.Tag)
	if err == nil {
		if c.Code != "" {
			a.joinCall(playerCallJoin{Tag: srv.Tag, Code: c.Code, By: c.By})
		}
		err = a.Play()
	}
	if err != nil {
		if c.Code != "" {
			a.dropCall()
		}
		a.failed(err)
	}
}

// callContent says what of a call's game the player switched off for the server ("": nothing), and whether their game
// has its map and mod now. A map the server doesn't list is one of the game's own.
func (e *contentEngine) callContent(tag string, c playerCall) (off string, ready bool) {
	e.mu.Lock()
	sc := e.servers[tag]
	known := sc != nil && !sc.fetching && sc.err == "" && sc.page.State == contentReady
	e.mu.Unlock()
	if !known {
		e.fetch(tag)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if sc = e.servers[tag]; sc == nil || sc.page.State != contentReady {
		return "", false
	}
	ready = true
	look := func(items []pageItem, is func(pageItem) bool, name string) {
		for _, it := range items {
			if !is(it) {
				continue
			}
			if !it.On {
				off = firstNonEmpty(name, it.Name)
			}
			ready = ready && (it.State == itemInstalled || it.State == itemOwn)
			return
		}
	}
	if c.Map != "" {
		name := c.Map
		if m, ok := sc.maps[c.Map]; ok {
			name = m.Name
		}
		look(sc.page.Maps, func(it pageItem) bool { return strings.EqualFold(it.Name, name) }, c.MapName)
	}
	if c.Mod != "" {
		before := off
		look(sc.page.Mods, func(it pageItem) bool { return strings.EqualFold(it.Name, c.Mod) }, c.ModTitle)
		off = firstNonEmpty(before, off)
	}
	return off, ready
}
