package launcher

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/sitelinks"
)

// The launcher page's login: Log in on the page checks the login with the selected
// server before any game starts (Front.CheckLogin), the run keeps the name and password in memory per server, Play
// hands them to the front's launcher mode (LauncherLogin) and turns the login screen's cover on
// (moviepatch.WriteLoginStatus), and the front's reports (the game's login passed or was refused, the player logged
// out, the connection ended) come back here: a refusal or a logout closes the game and the page says why. The password
// is never logged, written to a file or put into the page's state.

// launcherLogins is what the page's login needs of the front (Front; the tests' fakes). A launcherServers that
// isn't one (LAUNCH1's tests) has no login: Play starts the game with the game's own login screen.
type launcherLogins interface {
	// launcherLoginOn: the front runs in launcher mode (Front.Launcher set).
	launcherLoginOn() bool
	// launcherCheckLogin asks the server whether name and password log in (Front.CheckLogin).
	launcherCheckLogin(tag, name, password string) LoginCheck
	// launcherSetLogin is the login the front puts into the game's next login (a Play).
	launcherSetLogin(name, password string)
	// launcherForgetLogin drops it (the page's Log out).
	launcherForgetLogin()
	// launcherLinkURL is the address of a server's page (sitelinks.Signup, sitelinks.Password) through the front.
	launcherLinkURL(tag, page string) (string, error)
}

// launcherKeptLogins is "Stay logged in" (keptlogin.go), for a launcherLogins that has it (Front): a login the server
// keeps as a token, which Start-Client stores for the Windows user, so later starts need no password.
type launcherKeptLogins interface {
	// launcherKept is the login name kept for a server (ok false: none). It asks no server.
	launcherKept(tag string) (name string, ok bool)
	// launcherCheckStay is launcherCheckLogin that also keeps the login when the server allows it.
	launcherCheckStay(tag, name, password string) LoginCheck
	// launcherCheckKept asks the server whether the kept login still lives (Front.CheckKeptLogin).
	launcherCheckKept(tag string) LoginCheck
	// launcherUseKept makes the kept login the game's next login (false: none kept).
	launcherUseKept(tag string) bool
	// launcherLogOutKept ends the kept login on the server and deletes it here.
	launcherLogOutKept(tag string)
}

func (f *Front) launcherKept(tag string) (string, bool) {
	b, ok := f.launcherFind(tag)
	if !ok || b.Tag == ThisPCTag {
		return "", false
	}
	return f.KeptLogin(b)
}

func (f *Front) launcherCheckStay(tag, name, password string) LoginCheck {
	b, ok := f.launcherFind(tag)
	if !ok {
		return LoginCheck{Code: FrontErrUnknownServer}
	}
	label, _ := os.Hostname()
	return f.CheckLoginStay(b, name, password, label)
}

func (f *Front) launcherCheckKept(tag string) LoginCheck {
	b, ok := f.launcherFind(tag)
	if !ok {
		return LoginCheck{Code: FrontErrUnknownServer}
	}
	return f.CheckKeptLogin(b)
}

func (f *Front) launcherUseKept(tag string) bool {
	b, ok := f.launcherFind(tag)
	return ok && f.UseKeptLogin(b)
}

func (f *Front) launcherLogOutKept(tag string) {
	if b, ok := f.launcherFind(tag); ok {
		f.LogOutKept(b)
	}
}

func (f *Front) launcherLoginOn() bool { return f != nil && f.Launcher != nil }

func (f *Front) launcherCheckLogin(tag, name, password string) LoginCheck {
	b, ok := f.launcherFind(tag)
	if !ok {
		return LoginCheck{Code: FrontErrUnknownServer}
	}
	return f.CheckLogin(b, name, password)
}

func (f *Front) launcherSetLogin(name, password string) { f.Launcher.SetCredentials(name, password) }

func (f *Front) launcherForgetLogin() { f.Launcher.Forget() }

// launcherLinkURL is a server's page through the front's HTTP port (front_pages.go's pick pages: the server's own page
// through the tunnel, a new key shown for confirmation there, This PC's note without passwords).
func (f *Front) launcherLinkURL(tag, page string) (string, error) {
	slot := f.slotOf(tag)
	if slot < 0 {
		return "", callErr(http.StatusConflict, "That server's page can't be opened now.")
	}
	return "http://" + f.pageHost() + pickPath(slot, page), nil
}

// pageAccount is the selected server's account on the page (GET /api/state's account; null: not logged in).
type pageAccount struct {
	Tag     string `json:"tag"`
	Name    string `json:"name"`    // the login name
	Persona string `json:"persona"` // the account's persona name (the login name when the server didn't say)
	Local   bool   `json:"local"`   // This PC without passwords: any name
	Kept    bool   `json:"kept"`    // "Stay logged in": the login is kept on this PC (no password at the next start)
}

// runLogin is a server's login for this run (memory only).
type runLogin struct {
	name, persona, password string
	local                   bool
	kept                    bool // the password isn't held: the game logs in with the kept login's token
}

// The login's texts on the page: the plain words first, a code only where nothing plainer fits.
const (
	textLoggedOut = "You logged out in the game: log in again to play."
	textRelogins  = "The game lost its connection to %s three times within five minutes, so it was closed: log in " +
		"again to play."
)

// loginCodeText is the page's text for a refused login: the server's Authentication code (what the game's login
// would get: the same code as the game's own login panel) or the front's own (front.go, launcherlogin.go).
func loginCodeText(code uint16, server string) string {
	switch code {
	case accounts.CodeInvalidUser, accounts.CodeInvalidPassword:
		return "The login name or password is wrong."
	case accounts.CodeInvalidName:
		return "The login name holds characters this server doesn't allow."
	case accounts.CodeTooLong:
		return "The login name or password is too long."
	case accounts.CodeTooShort:
		return "The login name or password is too short."
	case accounts.CodeUserInactive:
		return "This account has been disabled by the server's operator."
	case accounts.CodeDeactivated:
		return "This account has been deleted."
	case accounts.CodeBanned, 0x0020: // 0x0020: AUTH_ERR_PERSONA_BANNED
		return "This account has been banned."
	case accounts.CodeBusy:
		return "Too many logins from this PC: wait a minute, then try again."
	case accounts.CodeSystem:
		return server + " couldn't check the login (a fault on its side): try again later."
	case FrontErrUnknownServer:
		return server + " isn't in your list any more."
	case FrontErrUnreachable:
		return server + " doesn't answer."
	case FrontErrKeyChanged:
		return server + " shows another key than the one you trusted: it can't be played on."
	case FrontErrNoGateway:
		return "No Dawngate server answers at " + server + "'s address."
	case FrontErrServer:
		return server + "'s login service didn't answer: try again later."
	case FrontErrNewKey:
		return server + " shows a key you haven't trusted yet: review it first."
	case FrontErrThisPCStarting:
		return "The server on this PC is still starting: try again in a moment."
	case FrontErrThisPCFailed:
		return "The server on this PC couldn't start (Start-Client's console says why)."
	case FrontErrVersion:
		return server + " runs another version."
	case FrontErrLoggedOut:
		return textLoggedOut
	case FrontErrRelogins:
		return fmt.Sprintf(textRelogins, server)
	}
	return fmt.Sprintf("%s refused the login (code 0x%04X).", server, code)
}

// accountCode: a refusal that says the login itself is no good now (the page forgets it: the player logs in again,
// and the page's check then says why).
func accountCode(code uint16) bool {
	switch code {
	case accounts.CodeInvalidUser, accounts.CodeInvalidPassword, accounts.CodeUserInactive, accounts.CodeDeactivated,
		accounts.CodeBanned, 0x0020:
		return true
	}
	return false
}

// account is the selected server's account for the page (under a.mu).
func (a *launcherApp) account() *pageAccount {
	l, ok := a.accounts[a.selected]
	if !ok {
		if l = a.restored(a.selected); l == nil {
			return nil
		}
	}
	return &pageAccount{Tag: a.selected, Name: l.name, Persona: l.persona, Local: l.local, Kept: l.kept}
}

// restored is a server's login from an earlier start (under a.mu; nil: none): the login kept with "Stay logged in",
// or the name last played with on This PC without passwords. Once found it is the run's login for the server; a
// Log out (or a refusal) in this run ends it.
func (a *launcherApp) restored(tag string) *runLogin {
	if a.logins == nil || a.forgot[tag] {
		return nil
	}
	s, ok := a.server(tag)
	if !ok {
		return nil
	}
	var l *runLogin
	if s.Fixed {
		if s.Signup == signupLocal && a.game.localName != nil { // no password there: a name is all it takes
			if n := capText(cleanLine(strings.TrimSpace(a.game.localName())), 64); n != "" {
				l = &runLogin{name: n, persona: n, local: true}
			}
		}
	} else if k, ok := a.logins.(launcherKeptLogins); ok && s.Key != "new" && s.Key != "changed" {
		if n, ok := k.launcherKept(tag); ok {
			l = &runLogin{name: n, persona: n, kept: true}
		}
	}
	if l == nil {
		return nil
	}
	if a.accounts == nil {
		a.accounts = map[string]*runLogin{}
	}
	a.accounts[tag] = l
	return l
}

// forget ends a server's login for this run (under a.mu): the page shows its Log in form.
func (a *launcherApp) forget(tag string) {
	delete(a.accounts, tag)
	if a.forgot == nil {
		a.forgot = map[string]bool{}
	}
	a.forgot[tag] = true
}

// checkKept asks the server, before Play's steps, whether a kept login still lives: a dead one (the password changed,
// an admin ended it, it ran out) goes back to the Log in form with the reason instead of a game that can't log in.
func (a *launcherApp) checkKept(s pageServer) error {
	k, ok := a.logins.(launcherKeptLogins)
	a.mu.Lock()
	l := a.accounts[s.Tag]
	a.mu.Unlock()
	if !ok || l == nil || !l.kept {
		return nil
	}
	lineSink{a}.Step("Checking your login on " + s.Name)
	c := k.launcherCheckKept(s.Tag)
	a.mu.Lock()
	a.noteChecked(s.Tag)
	err := a.savedAnswer(s, l, c)
	a.mu.Unlock()
	switch {
	case err != nil:
		return err
	case c.OK:
		if !k.launcherUseKept(s.Tag) {
			a.mu.Lock()
			a.forget(s.Tag)
			a.mu.Unlock()
			return callErr(http.StatusConflict, "Your login on %s isn't kept any more: log in again.", s.Name)
		}
		return nil
	}
	return callErr(http.StatusConflict, "%s", loginCodeText(c.Code, s.Name))
}

// Login checks a login with a server (POST /api/login): its account is kept for this run (the password in memory
// only), or the page gets the refusal's text. No game starts here.
func (a *launcherApp) Login(tag, name, password string, stay bool) error {
	if a.logins == nil {
		return callErr(http.StatusNotImplemented, "Not in this version of the launcher.")
	}
	tag = strings.ToLower(strings.TrimSpace(tag))
	name = strings.TrimSpace(name)
	if err := a.begin("Logging in"); err != nil {
		return err
	}
	defer a.end()
	a.mu.Lock()
	s, ok := a.server(tag)
	a.mu.Unlock()
	switch {
	case !ok:
		return a.failed(callErr(http.StatusNotFound, "No server %q in the list.", capText(tag, 20)))
	case name == "":
		return a.failed(callErr(http.StatusBadRequest, "Type your login name."))
	case strings.ContainsAny(name, "\r\n\t\x00"):
		return a.failed(callErr(http.StatusBadRequest, "The login name can't hold line breaks or tabs."))
	case s.Key == "new" && !s.Fixed:
		return a.failed(callErr(http.StatusConflict, "%s shows a key you haven't trusted yet: review it first.", s.Name))
	case password == "" && s.Signup != signupLocal:
		return a.failed(callErr(http.StatusBadRequest, "Type your password."))
	}
	var c LoginCheck
	if k, ok := a.logins.(launcherKeptLogins); ok && stay && !s.Fixed {
		c = k.launcherCheckStay(tag, name, password)
	} else {
		c = a.logins.launcherCheckLogin(tag, name, password)
	}
	if !c.OK {
		a.logf("the login check for %s was refused (code %#04x)", tag, c.Code)
		if c.Ban != nil { // the page opens the ban's dialog
			if c.Persona != "" {
				name = c.Persona
			}
			return a.failed(banErr(newBan(c.Ban, capText(cleanLine(name), 64), s.Name)))
		}
		return a.failed(callErr(http.StatusForbidden, "%s", loginCodeText(c.Code, s.Name)))
	}
	l := &runLogin{name: capText(cleanLine(name), 64), persona: c.Persona, password: password, local: c.Skipped == SkippedLocal}
	if l.persona == "" {
		l.persona = l.name
	}
	if l.local {
		l.password = ""
		if a.game.setLocalName != nil && s.Fixed {
			a.game.setLocalName(l.name)
		}
	}
	l.kept = c.Kept
	a.mu.Lock()
	if a.accounts == nil {
		a.accounts = map[string]*runLogin{}
	}
	a.accounts[tag] = l
	delete(a.forgot, tag)
	delete(a.bans, tag)
	a.setWarning(tag, s.Name, c.Warning)
	a.noteChecked(tag)
	a.mu.Unlock()
	if a.game.warm != nil {
		a.game.warm(tag)
	}
	how := "checked"
	if c.Skipped != "" {
		how = "not checked: " + c.Skipped
	}
	a.logf("logged in on the page for %s as %s (persona %s; %s)", tag, l.name, l.persona, how)
	a.settingsStale() // a kept login: its server's calls are listened for
	a.calls.look()
	return nil
}

// Logout forgets a server's login of this run (POST /api/logout).
func (a *launcherApp) Logout(tag string) error {
	if a.logins == nil {
		return callErr(http.StatusNotImplemented, "Not in this version of the launcher.")
	}
	tag = strings.ToLower(strings.TrimSpace(tag))
	a.mu.Lock()
	if err := a.mainOnly("Logging out"); err != nil {
		a.mu.Unlock()
		return err
	}
	l, had := a.accounts[tag]
	if !had {
		l = a.restored(tag)
		had = l != nil
	}
	a.forget(tag)
	delete(a.bans, tag)
	delete(a.warnings, tag)
	a.errText = ""
	s, _ := a.server(tag)
	a.mu.Unlock()
	a.logins.launcherForgetLogin()
	if had && l.local && s.Fixed && a.game.setLocalName != nil {
		a.game.setLocalName("")
	}
	if k, ok := a.logins.(launcherKeptLogins); ok && had && l.kept {
		go func() {
			k.launcherLogOutKept(tag) // the server is told and the file deleted; the page shows the form at once
			a.calls.look()
		}()
	}
	if had {
		a.logf("logged out on the page for %s", tag)
	}
	return nil
}

// Link opens a server's Create an account or Forgot password page in the player's browser (POST /api/link), as far as
// the server's sign-up mode has one. It returns the address it opened.
func (a *launcherApp) Link(tag, page string) (string, error) {
	if a.logins == nil {
		return "", callErr(http.StatusNotImplemented, "Not in this version of the launcher.")
	}
	tag = strings.ToLower(strings.TrimSpace(tag))
	a.mu.Lock()
	s, ok := a.server(tag)
	a.mu.Unlock()
	if !ok {
		return "", callErr(http.StatusNotFound, "No server %q in the list.", capText(tag, 20))
	}
	switch {
	case page != sitelinks.Signup && page != sitelinks.Password:
		return "", callErr(http.StatusBadRequest, "No such page.")
	case s.Fixed || s.Signup == signupLocal:
		return "", callErr(http.StatusConflict, "The server on this PC needs no account.")
	case page == sitelinks.Signup && s.Signup == signupClosed:
		return "", callErr(http.StatusConflict, "%s takes no new accounts.", s.Name)
	}
	u, err := a.logins.launcherLinkURL(tag, page)
	if err != nil {
		return "", err
	}
	a.logf("opening %s's %s page: %s", tag, page, u)
	if a.game.openURL != nil {
		if err := a.game.openURL(u); err != nil {
			return u, callErr(http.StatusInternalServerError, "The browser didn't open: open %s yourself.", u)
		}
	}
	return u, nil
}

// playLogin is Play's login for the selected server (under a.mu): refused without one; else handed to the front.
func (a *launcherApp) playLogin(s pageServer) error {
	if a.logins == nil {
		return nil
	}
	l, ok := a.accounts[s.Tag]
	if !ok {
		if l = a.restored(s.Tag); l == nil {
			return callErr(http.StatusConflict, "Log in to %s first.", s.Name)
		}
	}
	if b := a.bans[s.Tag]; l.kept && b.blocks(a.now()) {
		return banErr(b.page)
	}
	if !l.kept { // a kept login is handed over after its check (checkKept, in Play's steps)
		a.logins.launcherSetLogin(l.name, l.password)
	}
	a.gameLogin = l.name
	return nil
}

// The page's lines after the game's connection to the server ended (LauncherEnded) and, endedWait later, while no
// login has passed since. What the player sees meanwhile is the game's own: after a server that went away
// (a restarted Start-Server) the client's "Network connection was lost ... Error Code: 800d0000"
// dialog with Retry and Quit, above the cover; after a kick no dialog, the cover's next press and the refusal.
func textEnded(server string) string {
	return "The connection to " + server + " was lost. In the game, Retry logs in again and Quit closes it; Close the game here works too."
}

func textEndedWait(server string) string {
	return "Not logged in to " + server + " again yet: press Retry in the game, or Close the game here."
}

// endedWait is how long after a lost connection the page's line turns to textEndedWait when no login passed since.
var endedWait = 45 * time.Second

// The game's logout (LauncherLogout) alone doesn't say what the player did. The game sends Authentication::logout
// when it quits (its menu's Quit, the window's close: the process is gone a second or two later and opens no new
// connection) and when the player logs out in it (its menu's Log out, and the AFK kick's own logout: the process
// stays, connects again within a second and the cover presses LOGIN, which the front refuses with
// FrontErrLoggedOut). So the logout only arms what follows:
//
//	the refused login      the player logged out in the game: the login ends here (a kept one on the server too,
//	                       and its file), the game is closed and the page shows its Log in form
//	the game's end         the player quit the game: the login stays, in this run and (kept) for the next start
//	neither in relogoutGrace  the game hangs after its logout: it is closed; it never came back to its login, so the
//	                       login stays as after a quit
//
// A launcher that is closed in between changes nothing either way: nothing was ended yet.

// relogoutGrace is how long after the game's logout Start-Client waits for the game to end or to come back to its
// login (the front's refusal) before it closes the game itself.
var relogoutGrace = 20 * time.Second

// loginEvent is the front's report about the game's login (LauncherLogin.Report): it must not block.
func (a *launcherApp) loginEvent(ev LauncherEvent) {
	a.mu.Lock()
	g, server, tag := a.g, a.gameName, a.gameTag
	if g == nil {
		a.mu.Unlock()
		a.logf("the front reports %s (code %#04x) with no game running", ev.Kind, ev.Code)
		return
	}
	var closeNow, closeLater bool
	switch ev.Kind {
	case LauncherLoggedIn:
		a.loginsPassed++
		a.message = "Playing on " + server
		a.mu.Unlock()
		a.logf("the game's login on %s passed (login %d of this game)", tag, a.loginsPassedNow())
		a.hideForGame()
		return
	case LauncherEnded:
		a.message = textEnded(server)
		a.endedSeq++
		seq, passed := a.endedSeq, a.loginsPassed
		a.mu.Unlock()
		a.logf("the game's connection to %s ended: its next login is a re-login", tag)
		time.AfterFunc(endedWait, func() {
			a.mu.Lock()
			if a.g == g && a.endedSeq == seq && a.loginsPassed == passed && a.message == textEnded(server) {
				a.message = textEndedWait(server)
				a.mu.Unlock()
				a.logf("no login on %s %s after the lost connection", tag, endedWait)
				return
			}
			a.mu.Unlock()
		})
		return
	case LauncherLogout:
		a.loggedOutInGame = true // a quit or a log out: what follows says which
		closeLater = true
	case LauncherRefused:
		text := loginCodeText(ev.Code, server)
		switch {
		case ev.Front && ev.Code == FrontErrLoggedOut && a.loggedOutInGame:
			// the cover's press after the logout: the game came back to its login, so the player logged out in it
			// (or the AFK kick did). The login ends, "Stay logged in" too; the page shows Log in
			a.exitWhy = textLoggedOut
			if l := a.accounts[tag]; l != nil && l.kept {
				if k, ok := a.logins.(launcherKeptLogins); ok {
					go k.launcherLogOutKept(tag)
				}
			}
		default:
			a.errText = text
			a.exitWhy = "The game was closed: its login was refused."
		}
		l := a.accounts[tag]
		switch {
		case !ev.Front && ev.Code == accounts.CodeBanned && l != nil:
			// a player banned while in the game: the page says why and until when. A kept login stays until that answer
			a.askBan(pageServer{Tag: tag, Name: server}, l)
			if !l.kept {
				a.forget(tag)
			}
		case !ev.Front && accountCode(ev.Code), ev.Front && (ev.Code == FrontErrLoggedOut || ev.Code == FrontErrRelogins):
			a.forget(tag)
		}
		a.closeAsked = true
		closeNow = true
	}
	a.mu.Unlock()
	switch {
	case closeNow:
		a.logf("the game's login on %s was refused (code %#04x%s): closing the game (pid %d)", tag, ev.Code,
			map[bool]string{true: ", the front's", false: ""}[ev.Front], g.ID())
		go a.game.closeGame(g, false)
	case closeLater:
		a.logf("the game logged out of %s: a quit keeps the login, a login after it (refused) ends it", tag)
		time.AfterFunc(relogoutGrace, func() {
			a.mu.Lock()
			same := a.g == g && !a.closeAsked
			if same {
				a.closeAsked = true
			}
			a.mu.Unlock()
			if same {
				a.logf("the game still runs %s after its logout and never came back to its login: closing it (pid %d); the login stays",
					relogoutGrace, g.ID())
				a.game.closeGame(g, false)
			}
		})
	}
}

func (a *launcherApp) loginsPassedNow() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.loginsPassed
}
