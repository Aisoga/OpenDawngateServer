package launcher

import (
	"errors"
	"net/http"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/web"
)

// Bans and warnings on the launcher's page (NP7). The server's login check says why and until when an account is banned
// (web.LauncherBan), and which warning its player hasn't read yet (web.LauncherWarning). The page shows each in a dialog.
//
// A saved login ("Stay logged in") outlives a ban with an end: while the ban runs the page shows it and offers no Play,
// and after its end the saved login works again without typing. So the saved login of the selected server is checked once
// a start, and once more when a ban's end has come; every other check is one the player asked for (Log in, Play, the
// warning's OK), because each one takes from the server's login limiter.

// pageBan is a banned account on the page: the dialog "Account banned".
type pageBan struct {
	N       int    `json:"n"`      // counts the answers with a ban: the page opens the dialog once for each
	Name    string `json:"name"`   // the player's name, as far as the launcher knows it, else the login name
	Server  string `json:"server"` // the server's name
	Until   string `json:"until"`  // the end in this PC's local time ("": no end)
	Reason  string `json:"reason"`
	Strikes int    `json:"strikes"` // 1 to 3 (0: set by hand)
	Text    string `json:"text"`    // the dialog's sentence, for the dock
	// Blocks: the ban runs and the saved login waits for its end: no Play
	Blocks bool `json:"blocks"`
}

// pageWarning is a warning its player hasn't confirmed: the dialog "Warning".
type pageWarning struct {
	ID      int64  `json:"id"`
	Server  string `json:"server"`
	Reason  string `json:"reason"`
	Strikes int    `json:"strikes"`
}

// serverBan is what the launcher keeps of a ban for a server of the list.
type serverBan struct {
	page    pageBan
	until   time.Time // zero: no end
	got     time.Time // when the server said it
	kept    bool      // the saved login stays and waits for the end
	checked bool      // the check at the ban's end ran
	asking  bool      // a check of the saved login is on its way
}

// banReasonMax caps a server's reason (accounts' limit is 200 characters).
const banReasonMax = 200

// strikeNumber is a server's strike number, 0 for one that can't be.
func strikeNumber(n int) int {
	if n < 1 || n > 3 {
		return 0
	}
	return n
}

// readBan checks a ban a server sent (nil: none); a time it can't read is an error, since it decides whether the saved
// login stays.
func readBan(b *web.LauncherBan) (*LoginBan, error) {
	if b == nil {
		return nil, nil
	}
	out := &LoginBan{Reason: capText(cleanLine(b.Reason), banReasonMax), Strikes: strikeNumber(b.Strikes)}
	if b.Until != "" {
		t, err := time.Parse(time.RFC3339, b.Until)
		if err != nil {
			return nil, errors.New("the ban's end isn't a time")
		}
		out.Until = t
	}
	return out, nil
}

// readWarning is a warning a server sent (nil: none).
func readWarning(w *web.LauncherWarning) *LoginWarning {
	if w == nil || w.ID <= 0 {
		return nil
	}
	return &LoginWarning{ID: w.ID, Reason: capText(cleanLine(w.Reason), banReasonMax), Strikes: strikeNumber(w.Strikes)}
}

// newBan is the ban b for the page.
func newBan(b *LoginBan, name, server string) pageBan {
	p := pageBan{Name: name, Server: server, Reason: b.Reason, Strikes: b.Strikes}
	if b.Until.IsZero() {
		p.Text = name + " is permanently banned from " + server + "."
	} else {
		p.Until = b.Until.Local().Format("2 January 2006, 15:04")
		p.Text = name + " can't play on " + server + " until " + p.Until + "."
	}
	return p
}

// now is the app's clock.
func (a *launcherApp) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
}

// setBan notes a ban for the server tag (under a.mu).
func (a *launcherApp) setBan(tag string, b *LoginBan, name, server string, kept bool) *serverBan {
	a.banCount++
	sb := &serverBan{page: newBan(b, name, server), until: b.Until, got: a.now(), kept: kept}
	sb.page.N = a.banCount
	if old := a.bans[tag]; old != nil && old.until.Equal(sb.until) {
		sb.checked = old.checked
	}
	if a.bans == nil {
		a.bans = map[string]*serverBan{}
	}
	a.bans[tag] = sb
	return sb
}

// blocks says whether the ban runs at now and the saved login waits for its end.
func (b *serverBan) blocks(now time.Time) bool { return b != nil && b.kept && now.Before(b.until) }

// pageBan is the selected server's ban for the page (under a.mu; nil: none, or its end has come).
func (a *launcherApp) pageBan() *pageBan {
	b := a.bans[a.selected]
	if b == nil || !b.until.IsZero() && b.got.Before(b.until) && !a.now().Before(b.until) {
		return nil
	}
	p := b.page
	p.Blocks = b.blocks(a.now())
	return &p
}

// setWarning notes what an answer that passed said about warnings (under a.mu): the newest one its player hasn't
// confirmed in this run, or none.
func (a *launcherApp) setWarning(tag, server string, w *LoginWarning) {
	delete(a.warnings, tag)
	if w == nil || a.seen[tag][w.ID] {
		return
	}
	if a.warnings == nil {
		a.warnings = map[string]*pageWarning{}
	}
	a.warnings[tag] = &pageWarning{ID: w.ID, Server: server, Reason: w.Reason, Strikes: w.Strikes}
}

// checkSaved asks the selected server whether its saved login still lives (under a.mu): once a start, and once when a
// ban's end has come.
func (a *launcherApp) checkSaved(s pageServer) {
	k, ok := a.logins.(launcherKeptLogins)
	if !ok || a.busy {
		return
	}
	l := a.accounts[s.Tag]
	if l == nil {
		l = a.restored(s.Tag)
	}
	if l == nil || !l.kept {
		return
	}
	b := a.bans[s.Tag]
	ended := b != nil && b.kept && !b.checked && !a.now().Before(b.until)
	if a.savedChecked[s.Tag] && !ended {
		return
	}
	a.noteChecked(s.Tag)
	if b != nil {
		b.checked = true
	}
	a.askSaved(k, s, l, b)
}

// recheckBan asks the server again about a saved login that a ban keeps from playing (the page's Refresh): the ban may
// have been lifted before its end, or this PC's clock runs behind.
func (a *launcherApp) recheckBan(s pageServer) {
	a.mu.Lock()
	defer a.mu.Unlock()
	k, ok := a.logins.(launcherKeptLogins)
	l, b := a.accounts[s.Tag], a.bans[s.Tag]
	if !ok || a.busy || a.state != launcherMain || l == nil || !l.kept || !b.blocks(a.now()) || b.asking {
		return
	}
	a.askSaved(k, s, l, b)
}

// askSaved checks the saved login l in the background (under a.mu); b is the ban that runs, or nil.
func (a *launcherApp) askSaved(k launcherKeptLogins, s pageServer, l *runLogin, b *serverBan) {
	if b != nil {
		b.asking = true
	}
	go func() {
		c := k.launcherCheckKept(s.Tag)
		a.mu.Lock()
		defer a.mu.Unlock()
		if b != nil {
			b.asking = false
		}
		if a.accounts[s.Tag] != l { // logged out or in again meanwhile
			return
		}
		if err := a.savedAnswer(s, l, c); err != nil && a.selected == s.Tag && c.Ban == nil {
			a.errText = err.Error()
		}
	}()
}

// askBan asks the server why it refused the game's login l as banned (under a.mu), so that the page shows the ban's
// dialog right after the game and not first at the next Play. A server that says nothing more ends a saved login: the
// bare line stays, the account goes.
func (a *launcherApp) askBan(s pageServer, l *runLogin) {
	if l.kept {
		if k, ok := a.logins.(launcherKeptLogins); ok {
			a.askSaved(k, s, l, nil)
		}
		return
	}
	go func() {
		c := a.logins.launcherCheckLogin(s.Tag, l.name, l.password)
		a.mu.Lock()
		defer a.mu.Unlock()
		if c.Ban == nil || a.accounts[s.Tag] != nil { // lifted, or logged in again meanwhile
			return
		}
		name := l.persona
		if c.Persona != "" {
			name = c.Persona
		}
		a.setBan(s.Tag, c.Ban, name, s.Name, false)
		a.dropBanLine(s.Name)
	}()
}

// dropBanLine takes the bare line of a banned login off the page (under a.mu): the ban's dialog says more, or the ban
// is over.
func (a *launcherApp) dropBanLine(server string) {
	if a.errText == loginCodeText(accounts.CodeBanned, server) {
		a.errText = ""
	}
}

// noteChecked: the saved login of the server tag was checked in this run (under a.mu).
func (a *launcherApp) noteChecked(tag string) {
	if a.savedChecked == nil {
		a.savedChecked = map[string]bool{}
	}
	a.savedChecked[tag] = true
}

// savedAnswer takes the server's answer to a check of the saved login l (under a.mu): the account's name and a warning,
// a ban, or the login's end. The error is the page's text when the saved login can't be used: a ban (its
// launcherCallError has it), or the login's end. A server that was busy or didn't answer changes nothing (nil).
func (a *launcherApp) savedAnswer(s pageServer, l *runLogin, c LoginCheck) error {
	switch {
	case c.OK:
		if c.Persona != "" {
			l.persona = c.Persona
		}
		delete(a.bans, s.Tag)
		a.dropBanLine(s.Name)
		a.setWarning(s.Tag, s.Name, c.Warning)
		return nil
	case c.Ban != nil:
		delete(a.warnings, s.Tag)
		if c.Persona != "" {
			l.persona = c.Persona
		}
		b := a.setBan(s.Tag, c.Ban, l.persona, s.Name, c.Kept)
		a.dropBanLine(s.Name)
		if !c.Kept {
			a.forget(s.Tag)
		}
		return banErr(b.page)
	case !c.Kept:
		a.forget(s.Tag)
		if c.Code == accounts.CodeBanned { // the bare code of a server that says nothing more
			return callErr(http.StatusForbidden, "%s", loginCodeText(c.Code, s.Name))
		}
		return callErr(http.StatusForbidden, "Your login on %s has ended (a changed password, or it wasn't used for a while): log in again.", s.Name)
	}
	return nil
}

// banErr is a refusal that the page shows as the ban's dialog.
func banErr(b pageBan) error {
	return &launcherCallError{code: http.StatusForbidden, msg: b.Text, ban: &b}
}

// asBan is the ban of a refusal (nil: another error).
func asBan(err error) *pageBan {
	var ce *launcherCallError
	if errors.As(err, &ce) {
		return ce.ban
	}
	return nil
}

// launcherSeen is a server list that can tell a server that a warning was read (Front; the tests' fakes).
type launcherSeen interface {
	// launcherSeenWarning is the login check with the warning's id: by the saved login with kept, else by name and
	// password.
	launcherSeenWarning(tag, name, password string, kept bool, id int64) LoginCheck
}

func (f *Front) launcherSeenWarning(tag, name, password string, kept bool, id int64) LoginCheck {
	b, ok := f.launcherFind(tag)
	if !ok {
		return LoginCheck{Code: FrontErrUnknownServer}
	}
	if kept {
		return f.checkKeptLogin(b, id)
	}
	c := f.launcherCheck(b, web.LauncherLoginRequest{Name: name, Password: password, SeenWarning: id})
	c.token = ""
	return c
}

// SeenWarning is the warning dialog's OK (POST /api/warning/seen): the warning is gone from the page at once, and the
// server hears of it with a check of the login right away. Only a warning the server itself sent gets here, so no older
// server ever sees the id. When the server can't be told, the warning shows again at the next start.
func (a *launcherApp) SeenWarning(tag string, id int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	w := a.warnings[tag]
	if w == nil || w.ID != id {
		return callErr(http.StatusNotFound, "No such warning.")
	}
	delete(a.warnings, tag)
	if a.seen == nil {
		a.seen = map[string]map[int64]bool{}
	}
	if a.seen[tag] == nil {
		a.seen[tag] = map[int64]bool{}
	}
	a.seen[tag][id] = true
	l, s := a.accounts[tag], pageServer{Tag: tag, Name: w.Server}
	sw, ok := a.logins.(launcherSeen)
	if !ok || l == nil {
		return nil
	}
	name, password, kept := l.name, l.password, l.kept
	go func() {
		c := sw.launcherSeenWarning(tag, name, password, kept, id)
		a.logf("warning %d on %s read: told the server: %v", id, tag, c.OK)
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.accounts[tag] == l && (kept || c.OK) {
			a.savedAnswer(s, l, c)
		}
	}()
	return nil
}
