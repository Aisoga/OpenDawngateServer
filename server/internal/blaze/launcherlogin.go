package blaze

import (
	"net/netip"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/limits"
	"dawngate/server/internal/store"
	"dawngate/server/internal/web"
)

// LauncherLogin is the launcher's login check by password (LauncherCheck without stay).
func (s *Server) LauncherLogin(name, password string, from netip.Addr) web.LauncherLoginAnswer {
	return s.LauncherCheck(web.LauncherLoginRequest{Name: name, Password: password}, from)
}

// LauncherCheck is the launcher's login check (web.LauncherLoginPath, through the tunnel only; dgserver wires it): the
// same check as the game's Authentication::login, so a page that asks it learns nothing a login wouldn't tell. It runs
// accounts.Policy.Login (Server.authenticate: the hash, the account's status, the sign-up mode, open sign-up making the
// account, local trust, the per-address cap) behind limitLogin's buckets, keyed by from (the tunnel's peer, as
// Conn.remoteIP keys a tunnelled game's login) and the name: a refusal by the limits is ERR_SERVER_BUSY, and the result
// feeds the backoff as a game's login does. It starts no session and changes nothing on any connection; the game's own
// login afterwards is a login of its own (granting the new-account content, FRST only when that login made the
// account). --test-login-errors applies to the game's logins only. The password is never logged (Result.Note never
// holds it).
//
// LAUNCH5, kept logins: with q.Stay a check that passed issues a token (accounts.Policy.IssueToken; none under local
// trust, where no password is checked, or with kept logins off) and answers it with its lifetime in days; with q.Token
// the check is by that kept login (accounts.Policy.LoginToken: refused like a wrong password unless it is the
// account's live one; a pass counts as its use); with q.Logout as well, it ends that kept login (accounts.Policy.EndToken).
// Every ask takes from the same limiter as a password: a token guess costs what a password guess costs. Neither the
// token nor the password is ever logged.
//
// NP6: a banned account's refusal carries the ban (accounts.Result.Ban, so after the right password or kept login only);
// a check that passes notes q.SeenWarning as seen and carries the newest warning not yet seen.
func (s *Server) LauncherCheck(q web.LauncherLoginRequest, from netip.Addr) web.LauncherLoginAnswer {
	a, _ := s.launcherCheck(q, from, "")
	return a
}

// launcherCheck is LauncherCheck, with the account of a check that passed. use names what the check is for in the log,
// when it isn't the launcher's login itself (calls.go: the start of listening, by a kept login).
func (s *Server) launcherCheck(q web.LauncherLoginRequest, from netip.Addr, use string) (web.LauncherLoginAnswer, store.Account) {
	none := store.Account{}
	addr, account := "", limits.AccountKey(q.Name)
	if from.IsValid() {
		addr = from.String()
	}
	what := "launcher login check"
	switch {
	case use != "":
		what = use
	case q.Logout:
		what = "launcher log out"
	case q.Token != "":
		what = "launcher kept-login check"
	}
	lim := s.Limits
	if lim != nil {
		if wait, why := lim.Login(addr, account); wait > 0 {
			if lim.ShouldLog("login", addr) {
				s.Log.Logf("blaze", "%s from %s refused (%s; try again in %s): ERR_SERVER_BUSY", what, addr, why,
					wait.Round(time.Second))
			}
			return web.LauncherLoginAnswer{Code: errLimitServerBusy}, none
		}
	}
	now := s.Now()
	var res accounts.Result
	switch {
	case q.Logout:
		res = s.Accounts.EndToken(s.Store, q.Name, q.Token)
	case q.Token != "":
		res = s.Accounts.LoginToken(s.Store, q.Name, q.Token, from, now)
	default:
		res = s.authenticate(q.Name, q.Password, from, now)
	}
	if lim != nil {
		lim.LoginDone(addr, account, res.Code == 0)
	}
	if res.Code != 0 {
		s.Log.Logf("blaze", "%s from %s refused (error %#04x): %s", what, addr, res.Code, res.Note)
		a := web.LauncherLoginAnswer{Code: res.Code}
		if b := res.Ban; b != nil {
			a.Ban = &web.LauncherBan{Reason: b.Reason, Strikes: b.Strikes}
			if !b.Until.IsZero() {
				a.Ban.Until = b.Until.UTC().Format(time.RFC3339)
			}
			a.Persona = b.Name // the launcher's text names the player as the others see them, not by the login name
		}
		return a, none
	}
	if q.Logout {
		s.Log.Logf("blaze", "%s from %s: %s", what, addr, res.Note)
		return web.LauncherLoginAnswer{OK: true}, none
	}
	a := web.LauncherLoginAnswer{OK: true}
	if len(res.Account.Personas) > 0 {
		a.Persona = res.Account.Personas[0].Name
	}
	kept := ""
	if q.Stay && !s.Accounts.LocalTrust {
		tok, err := s.Accounts.IssueToken(s.Store, res.Account.UserID, q.Label, now)
		switch {
		case err != nil:
			kept = "; no kept login: " + err.Error() // the store's error; never the token
		case tok != "":
			a.Token, a.Days = tok, s.Accounts.TokenDays()
			kept = "; a kept login issued"
		default:
			kept = "; kept logins are off here"
		}
	}
	then := " (no session: the game's login follows)"
	if use != "" {
		then = ""
	}
	s.Log.Logf("blaze", "%s from %s: %s%s%s", what, addr, res.Note, kept, then)
	if q.SeenWarning != 0 {
		if err := s.Store.SeeStrike(res.Account.UserID, q.SeenWarning, now); err != nil {
			s.Log.Logf("blaze", "%s from %s: account %d: warning %d not noted as seen: %v", what, addr, res.Account.UserID,
				q.SeenWarning, err)
		}
	}
	w, err := accounts.UnseenWarning(s.Store, res.Account.UserID)
	if err != nil {
		s.Log.Logf("blaze", "%s from %s: account %d: its warnings: %v", what, addr, res.Account.UserID, err)
	} else if w != nil {
		a.Warning = &web.LauncherWarning{ID: w.ID, Reason: w.Reason, Strikes: w.Strikes}
	}
	return a, res.Account
}
