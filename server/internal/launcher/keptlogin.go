package launcher

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/web"
)

// The kept login (M38, LAUNCH5): "Stay logged in" on the launcher's page. The server's check with stay answers a token
// (accounts.Policy.IssueToken); Start-Client keeps it for that server in servers\<address>\login.token, encrypted with
// Windows' DPAPI for the Windows user (dpapi_windows.go), never in a log or the page's JSON (LoginCheck holds it in an
// unexported field). At the next start the page needs no password: UseKeptLogin sets the run's login to the token, and
// the front's swap sends it as TOKN with PASS empty. The file is bound to the server's tunnel key as trusted when it was
// written: under another key (the address now answers with another server) it is deleted unread, so a token never
// reaches a server that didn't issue it. A file that doesn't decrypt or parse is deleted, and the player logs in by
// password: never an error loop. The page's Log out (LogOutKept) ends it on the server and deletes the file; the server
// ends it as well at a password change, an admin's action or its expiry, after which the next use is refused like a
// wrong password and the file goes (keptLoginDead).

// KeptLoginFile is the kept login's file in a server's folder (beside its trusted tunnel key).
const KeptLoginFile = "login.token"

// KeptLoginPath is where Start-Client keeps the login for a server (by its address, as TrustedGateway).
func KeptLoginPath(l setup.Layout, server string) string {
	return filepath.Join(serverDir(l, server), KeptLoginFile)
}

// keptLoginVersion is the file's format (inside the encryption).
const keptLoginVersion = 1

// keptLogin is the file's content before DPAPI.
type keptLogin struct {
	V     int       `json:"v"`
	Name  string    `json:"name"`  // the login name it was issued for
	Token string    `json:"token"` // accounts.TokenPrefix + 43 characters
	Pin   string    `json:"pin"`   // the server's tunnel key (tunnel.Pin.String) trusted when it was kept
	Days  int       `json:"days"`  // the server's lifetime from the last use, as it said
	Saved time.Time `json:"saved"`
}

// saveKeptLogin encrypts k for the Windows user and writes it (a temporary file renamed over the old one).
func saveKeptLogin(path string, k keptLogin) error {
	k.V = keptLoginVersion
	plain, err := json.Marshal(k)
	if err != nil {
		return err
	}
	sealed, err := protect(plain)
	clear(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".new"
	if err := os.WriteFile(tmp, sealed, 0o600); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// loadKeptLogin reads the kept login for a server whose trusted key is pin. ok is false without one; a file that
// doesn't decrypt (another Windows user, another PC, damaged), doesn't parse, holds no token or was kept under another
// key is deleted, and why says so (never the token).
func loadKeptLogin(path string, pin tunnel.Pin) (k keptLogin, ok bool, why string) {
	sealed, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return k, false, ""
	}
	drop := func(reason string) (keptLogin, bool, string) {
		if err := deleteKeptLogin(path); err != nil {
			reason += "; deleting it: " + err.Error()
		}
		return keptLogin{}, false, reason
	}
	if err != nil {
		return drop("unreadable: " + err.Error())
	}
	if len(sealed) > 64<<10 {
		return drop("too big")
	}
	plain, err := unprotect(sealed)
	if err != nil {
		return drop("it doesn't decrypt for this Windows user (" + err.Error() + ")")
	}
	defer clear(plain)
	d := json.NewDecoder(bytes.NewReader(plain))
	d.DisallowUnknownFields()
	if err := d.Decode(&k); err != nil || k.V != keptLoginVersion || k.Name == "" || !accounts.IsToken(k.Token) {
		return drop("not a kept login of this version")
	}
	kp, err := tunnel.ParsePin(k.Pin)
	if err != nil || pin.IsZero() || !tunnel.SamePin(kp, pin) {
		return drop("kept under another tunnel key than the one trusted now")
	}
	return k, true, ""
}

// deleteKeptLogin removes the file (none is no error).
func deleteKeptLogin(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// keptLoginDead reports whether a server's refusal of a kept login means the token is gone for good (refused like a
// wrong password: unknown, expired, ended; or the account's status, which ended it): the file is deleted. A busy
// server, the store's failure or the front's own refusals leave it. A ban with an end leaves it too (NP7): the server
// keeps the login, so checkKeptLogin asks this only when the ban has none.
func keptLoginDead(code uint16) bool {
	switch code {
	case accounts.CodeInvalidPassword, accounts.CodeInvalidUser, accounts.CodeUserInactive, accounts.CodeBanned,
		accounts.CodeDeactivated:
		return true
	}
	return false
}

// keptFor loads the kept login for b under the key trusted for it now (deleting a bad file; the front's log says why).
func (f *Front) keptFor(b Bookmark) (keptLogin, bool) {
	pin, _ := f.trustedPin(b)
	k, ok, why := loadKeptLogin(KeptLoginPath(f.Layout, b.Address), pin)
	if why != "" {
		f.logf("launcher: the kept login for %s was deleted: %s; the launcher asks for the password", b.Tag, why)
	}
	return k, ok
}

// KeptLogin reports whether Start-Client keeps a login for server b, and its login name (the page shows "Logged in as
// <name>" without a password). It doesn't ask the server; CheckKeptLogin does.
func (f *Front) KeptLogin(b Bookmark) (name string, ok bool) {
	k, ok := f.keptFor(b)
	return k.Name, ok
}

// UseKeptLogin sets the run's login (Front.Launcher) to the kept login for b, for Play: true when there is one; false,
// and the run's login unchanged, when there is none (the page asks for the password).
func (f *Front) UseKeptLogin(b Bookmark) bool {
	k, ok := f.keptFor(b)
	if !ok || f.Launcher == nil {
		return false
	}
	f.Launcher.SetToken(k.Name, k.Token)
	return true
}

// CheckLoginStay is CheckLogin with "Stay logged in": when the server passes the login and keeps it, the token is
// written to b's kept-login file under the key trusted now (LoginCheck.Kept, Days); an earlier one for b is replaced.
// label names this PC on the server (the admin's view; at most 64 bytes kept). When nothing could be kept (an older
// server, local trust, kept logins off there, no DPAPI) the check's answer stands and Kept is false.
func (f *Front) CheckLoginStay(b Bookmark, name, password, label string) LoginCheck {
	c := f.launcherCheck(b, web.LauncherLoginRequest{Name: name, Password: password, Stay: true, Label: label})
	tok := c.token
	c.token = ""
	if !c.OK || tok == "" {
		return c
	}
	pin, ok := f.trustedPin(b)
	if !ok {
		f.logf("launcher: no kept login for %s: no trusted tunnel key to bind it to", b.Tag)
		return c
	}
	if err := saveKeptLogin(KeptLoginPath(f.Layout, b.Address), keptLogin{Name: name, Token: tok, Pin: pin.String(),
		Days: c.Days, Saved: time.Now().UTC()}); err != nil {
		f.logf("launcher: the kept login for %s couldn't be kept: %v", b.Tag, err)
		return c
	}
	c.Kept = true
	f.logf("launcher: a kept login for %s (%q, %d days from its last use) is kept for this Windows user", b.Tag, name, c.Days)
	return c
}

// CheckKeptLogin asks server b whether its kept login is still live (the page at a start, before Play): OK with the
// persona, and Kept; a refusal that means the token is gone (keptLoginDead) deletes the file (Kept false, the page asks
// for the password); a busy or unreachable server keeps it (the page may still offer Play). Without a kept login:
// Code 0, OK false, Kept false.
//
// NP7: a ban with an end (LoginCheck.Ban) keeps the file too (Kept): the login works again after it.
func (f *Front) CheckKeptLogin(b Bookmark) LoginCheck { return f.checkKeptLogin(b, 0) }

// checkKeptLogin is CheckKeptLogin that also tells the server that the warning seen was read (0: none).
func (f *Front) checkKeptLogin(b Bookmark, seen int64) LoginCheck {
	k, ok := f.keptFor(b)
	if !ok {
		return LoginCheck{}
	}
	c := f.launcherCheck(b, web.LauncherLoginRequest{Name: k.Name, Token: k.Token, SeenWarning: seen})
	c.token = ""
	switch {
	case c.OK:
		c.Kept = true
	case c.Ban != nil && !c.Ban.Until.IsZero():
		c.Kept = true
		f.logf("launcher: %s refused the kept login (error %#04x): banned until %s, the login stays", b.Tag, c.Code,
			c.Ban.Until.UTC().Format(time.RFC3339))
	case keptLoginDead(c.Code): // the server's codes; the front's own (0x00E0-) never match
		if now, ok := f.keptFor(b); ok && now.Token != k.Token { // logged in anew while this check ran
			return c
		}
		if err := deleteKeptLogin(KeptLoginPath(f.Layout, b.Address)); err != nil {
			f.logf("launcher: the kept login for %s: %v", b.Tag, err)
		}
		f.logf("launcher: %s refused the kept login (error %#04x): deleted", b.Tag, c.Code)
	default:
		c.Kept = true // not refused by the server: kept for the next try
	}
	return c
}

// LogOutKept is the page's Log out for server b: the run's login is forgotten, the kept login (if any) is ended on the
// server and its file deleted, whatever the server answered (an unreachable server's token then lives until its expiry,
// unused: nobody else has it). It returns the server's answer to the Log out (Code 0, OK false without a kept login).
func (f *Front) LogOutKept(b Bookmark) LoginCheck {
	if f.Launcher != nil {
		f.Launcher.Forget()
	}
	k, ok := f.keptFor(b)
	if !ok {
		return LoginCheck{}
	}
	c := f.launcherCheck(b, web.LauncherLoginRequest{Name: k.Name, Token: k.Token, Logout: true})
	c.token = ""
	if err := deleteKeptLogin(KeptLoginPath(f.Layout, b.Address)); err != nil {
		f.logf("launcher: the kept login for %s: %v", b.Tag, err)
	}
	if c.OK {
		f.logf("launcher: logged out of %s: its kept login ended there and here", b.Tag)
	} else {
		f.logf("launcher: logged out of %s: the kept login deleted here (the server answered %s)", b.Tag, describeCheck(c))
	}
	return c
}

// describeCheck is a refusal for the log.
func describeCheck(c LoginCheck) string {
	if c.Skipped != "" {
		return "nothing: " + c.Skipped
	}
	return fmt.Sprintf("error %#04x", c.Code)
}
