package site

// The players' account actions as JSON (SITEACCOUNT), for an operator's own pages on the website's origin, which call
// them with fetch() (credentials: 'same-origin'):
//
//	POST /api/site/account/signup     {name, display, password, password2?, code}       the sign-up form's rules
//	POST /api/site/account/login      {name, password}                                   starts the player's session
//	POST /api/site/account/logout     {}                                                 ends it
//	GET  /api/site/account/me         (or POST {})                                       the logged-in player's page
//	POST /api/site/account/password   {name?, password, new, new2?}                      ends every session
//	POST /api/site/account/data       {name?, password}                                  the account's export
//	POST /api/site/account/delete     {name?, password, confirm: true}                   deletes the account
//	POST /api/site/account/privacy    {publicName: bool}                                 the name on the public site
//	GET  /api/site/account/loadouts   (or POST {})                                       the loadout editor's data
//	POST /api/site/account/savepage   {id, version, name, shapes}                        stores one perk page
//
// (the last two: LOADWEB1, siteloadout.go)
//
// Every POST needs Content-Type: application/json (else 415) and passes the forms' origin check (originOK: a request a
// browser marks as cross-site, or with another site's Origin, is 403); a page of another site can't send JSON here
// without a CORS preflight, which the site never answers, so the content type stands in for the forms' token. Every
// POST but me takes a token of the forms' per-address rate (429 with Retry-After), and the ones that check a password
// ask the game login's limiter first and tell it the result (limitLogin's and loginDone's rules). The answers are
// {"ok": true, ...} or {"ok": false, "error": text, "fields": {field: text}} with the forms' texts and statuses
// (message, statusOf): a wrong login name and a wrong password get the same text. The session is the issue tracker's
// (issues_session.go: the cookie __Host-dg_player), so one login serves both; "name" may be left out of password, data
// and delete while logged in (the session's login name is used), the password is always asked. No answer is cached
// (the site's no-store).

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"strings"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// HiddenName is the name the public JSON shows for a player who hid theirs (store.Account.HideName): the row stays,
// the name doesn't, and the player is never found by it.
const HiddenName = "Hidden player"

// PlayerData is what /api/site/account/me reads from the running server besides the account: the player's own ratings
// and last games (dgserver's PublicData is one; without it me answers both empty).
type PlayerData interface {
	Player(a store.Account) (PlayerInfo, error)
}

// PlayerInfo is me's part from the running server: values encoding/json marshals.
type PlayerInfo struct {
	Ratings any `json:"ratings"`
	Games   any `json:"games"`
	// ModRatings are the player's ratings in the mods' boards (MODRATE), left out when the server has none
	ModRatings any `json:"modRatings,omitempty"`
}

const accountPrefix = sitePrefix + "account/"

// accountActions are the actions and their methods (the 404 and 405 answers name them).
var accountActions = map[string]string{
	"signup": "POST", "login": "POST", "logout": "POST", "me": "GET, HEAD, POST", "password": "POST", "data": "POST",
	"delete": "POST", "privacy": "POST", "loadouts": "GET, HEAD, POST", "savepage": "POST",
}

func (s *Site) siteAccountRoutes(m *http.ServeMux) {
	m.HandleFunc("POST "+accountPrefix+"signup", s.accountSignup)
	m.HandleFunc("POST "+accountPrefix+"login", s.accountLogin)
	m.HandleFunc("POST "+accountPrefix+"logout", s.accountLogout)
	m.HandleFunc("GET "+accountPrefix+"me", s.accountMe)
	m.HandleFunc("POST "+accountPrefix+"me", s.accountMe)
	m.HandleFunc("POST "+accountPrefix+"password", s.accountPassword)
	m.HandleFunc("POST "+accountPrefix+"data", s.accountData)
	m.HandleFunc("POST "+accountPrefix+"delete", s.accountDelete)
	m.HandleFunc("POST "+accountPrefix+"privacy", s.accountPrivacy)
	m.HandleFunc("GET "+accountPrefix+"loadouts", s.accountLoadouts)
	m.HandleFunc("POST "+accountPrefix+"loadouts", s.accountLoadouts)
	m.HandleFunc("POST "+accountPrefix+"savepage", s.accountSavePage)
	m.HandleFunc(accountPrefix, func(w http.ResponseWriter, r *http.Request) {
		if allow, known := accountActions[strings.TrimPrefix(r.URL.Path, accountPrefix)]; known {
			w.Header().Set("Allow", allow)
			accountFail(w, http.StatusMethodNotAllowed, "only "+allow, nil)
			return
		}
		accountFail(w, http.StatusNotFound, "no such action: POST /api/site/account/signup, login, logout, me, password, "+
			"data, delete, privacy, loadouts, savepage", nil)
	})
}

// accountRefusal is every refusal's body.
type accountRefusal struct {
	OK     bool              `json:"ok"`
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields"`
}

// accountFail answers a refusal (the text into the request's log line too).
func accountFail(w http.ResponseWriter, status int, text string, fields map[string]string) {
	noteFor(w, "refused: %s", text)
	if fields == nil {
		fields = map[string]string{}
	}
	writeJSON(w, status, accountRefusal{Error: text, Fields: fields})
}

// accountRefused answers an accounts refusal with the forms' text and the field it names.
func accountRefused(w http.ResponseWriter, status int, res accounts.Result) {
	field, text := message(res)
	noteFor(w, "refused %#04x: %s", res.Code, res.Note)
	fields := map[string]string{}
	if field != "" {
		fields[field] = text
	}
	writeJSON(w, status, accountRefusal{Error: text, Fields: fields})
}

// accountTooMany is 429 with Retry-After and the forms' text.
func accountTooMany(w http.ResponseWriter, wait time.Duration, why string) {
	secs := int(math.Ceil(wait.Seconds()))
	w.Header().Set("Retry-After", fmt.Sprint(secs))
	accountFail(w, http.StatusTooManyRequests,
		fmt.Sprintf("Too many attempts from your address. Please wait %s and try again.", wait.Round(time.Second)), nil)
	noteFor(w, "refused: %s (retry in %d s)", why, secs)
}

// isJSON is a request whose body is declared JSON.
func isJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

// accountGuard checks a POST before its body is read: JSON (415), this site's origin (403), and with rate the forms'
// per-address rate (429). false = it answered already.
func (s *Site) accountGuard(w http.ResponseWriter, r *http.Request, rate bool) bool {
	if !isJSON(r) {
		accountFail(w, http.StatusUnsupportedMediaType, "Send the request as JSON (Content-Type: application/json).", nil)
		return false
	}
	if ok, why := s.originOK(r); !ok {
		accountFail(w, http.StatusForbidden, "This request came from another site.", nil)
		noteFor(w, "refused: %s", why)
		return false
	}
	if rate {
		if wait := s.forms.take(clientAddr(r), s.cfg.Now()); wait > 0 {
			accountTooMany(w, wait, "the address's form rate")
			return false
		}
	}
	return true
}

// readJSON reads the body into v: one JSON object, no unknown member (an empty body is {} when empty is true). false =
// it answered already (400, or 413 for a body over the site's limit).
func readJSON(w http.ResponseWriter, r *http.Request, v any, empty bool) bool {
	body, err := io.ReadAll(r.Body)
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		accountFail(w, http.StatusRequestEntityTooLarge, "The request is too long.", nil)
		return false
	}
	if err == nil && empty && strings.TrimSpace(string(body)) == "" {
		return true
	}
	if err == nil {
		dec := json.NewDecoder(strings.NewReader(string(body)))
		dec.DisallowUnknownFields()
		if err = dec.Decode(v); err == nil && dec.More() {
			err = errors.New("more than one value")
		}
	}
	if err != nil {
		accountFail(w, http.StatusBadRequest, "The request could not be read.", nil)
		noteFor(w, "refused: the request could not be read: %v", clip(err.Error(), 120))
		return false
	}
	return true
}

// accountLimit asks the game login's limiter before a password check (account "" = a registration).
func (s *Site) accountLimit(w http.ResponseWriter, r *http.Request, account string) bool {
	if s.cfg.Limits == nil {
		return true
	}
	if wait, why := s.cfg.Limits.Login(clientAddr(r), account); wait > 0 {
		accountTooMany(w, wait, "limits: "+why)
		return false
	}
	return true
}

// accountName is the login name an action names: the body's, else the session's ("" for neither: a wrong pair).
func (s *Site) accountName(r *http.Request, given string) string {
	if n := strings.TrimSpace(given); n != "" {
		return n
	}
	if sess := s.playerSession(r); sess != nil {
		return sess.name
	}
	return ""
}

// endAccountSessions ends the account's game sessions (Config.EndSessions) and every player session of the site, and
// clears the request's cookie; it returns how many game sessions ended.
func (s *Site) endAccountSessions(w http.ResponseWriter, r *http.Request, userID int64, why string) int {
	s.players.mu.Lock()
	for k, v := range s.players.sessions {
		if v.userID == userID {
			delete(s.players.sessions, k)
		}
	}
	s.players.mu.Unlock()
	s.endPlayerSession(w, r)
	if s.cfg.EndSessions == nil || userID == 0 {
		return 0
	}
	return s.cfg.EndSessions(userID, why)
}

// ---- sign-up ----

type signupRequest struct {
	Name      string  `json:"name"`
	Display   string  `json:"display"`
	Password  string  `json:"password"`
	Password2 *string `json:"password2"`
	Code      string  `json:"code"`
}

type signupAnswer struct {
	OK          bool   `json:"ok"`
	LoginName   string `json:"loginName"`
	DisplayName string `json:"displayName"`
}

// accountSignup makes an account with the sign-up form's rules: the server's sign-up mode (closed: 403), an invite
// code under invite, the per-address cap (429), PH2's name and password rules. It doesn't log in.
func (s *Site) accountSignup(w http.ResponseWriter, r *http.Request) {
	var q signupRequest
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	if s.cfg.Policy.CurrentMode() == accounts.Closed {
		accountFail(w, http.StatusForbidden, "Only the server's operator makes accounts on this server.", nil)
		return
	}
	if q.Password2 != nil && *q.Password2 != q.Password {
		accountFail(w, http.StatusBadRequest, "The two passwords differ.",
			map[string]string{"password2": "The two passwords differ."})
		return
	}
	if !s.accountLimit(w, r, "") {
		return
	}
	res := s.cfg.Policy.Register(s.cfg.Store, strings.TrimSpace(q.Name), strings.TrimSpace(q.Display), q.Password, q.Code,
		sourceAddr(r), s.cfg.Now())
	if res.Code != 0 {
		status := http.StatusBadRequest
		if res.Code == accounts.CodeBusy {
			status = http.StatusTooManyRequests
		} else if res.Code == accounts.CodeSystem {
			status = http.StatusInternalServerError
		}
		accountRefused(w, status, res)
		return
	}
	noteFor(w, "%s", res.Note)
	out := signupAnswer{OK: true, LoginName: res.Account.Email}
	if len(res.Account.Personas) > 0 {
		out.DisplayName = res.Account.Personas[0].Name
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- the session ----

type loginRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

// accountLogin checks the game account's login name and password and starts the player's session (the issue tracker's
// too). A wrong name and a wrong password get one text.
func (s *Site) accountLogin(w http.ResponseWriter, r *http.Request) {
	var q loginRequest
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	key := accountKey(q.Name)
	if !s.accountLimit(w, r, key) {
		return
	}
	cred, res := accounts.Authenticate(s.cfg.Store, q.Name, q.Password)
	s.loginDone(r, key, res)
	if res.Code != 0 {
		accountRefused(w, statusOf(res), res)
		return
	}
	sess := s.newPlayerSession(w, cred)
	noteFor(w, "account %d logged in", cred.UserID)
	writeJSON(w, http.StatusOK, signupAnswer{OK: true, LoginName: sess.name, DisplayName: sess.persona})
}

type okAnswer struct {
	OK bool `json:"ok"`
}

// accountLogout ends the request's session (none: also ok).
func (s *Site) accountLogout(w http.ResponseWriter, r *http.Request) {
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &struct{}{}, true) {
		return
	}
	if sess := s.playerSession(r); sess != nil {
		noteFor(w, "account %d logged out", sess.userID)
	}
	s.endPlayerSession(w, r)
	writeJSON(w, http.StatusOK, okAnswer{OK: true})
}

type meAnswer struct {
	OK          bool   `json:"ok"`
	LoginName   string `json:"loginName"`
	DisplayName string `json:"displayName"`
	// PublicName: the display name shows on the public site (false: the player hid it)
	PublicName bool `json:"publicName"`
	PlayerInfo
}

// accountMe is the logged-in player's page: the login and display names, the opt-out, the ratings per game type and the
// last games (with the own name in them). Without a session 401 {"ok": false} (the page's way to know). GET passes the
// origin check only; POST also needs JSON. Neither takes a token of the form rate (a page asks at every load).
func (s *Site) accountMe(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !s.accountGuard(w, r, false) || !readJSON(w, r, &struct{}{}, true) {
			return
		}
	} else if ok, why := s.originOK(r); !ok {
		accountFail(w, http.StatusForbidden, "This request came from another site.", nil)
		noteFor(w, "refused: %s", why)
		return
	}
	sess := s.playerSession(r)
	if sess == nil {
		accountFail(w, http.StatusUnauthorized, "Not logged in.", nil)
		return
	}
	a, ok := s.cfg.Store.Account(sess.userID)
	if !ok {
		accountFail(w, http.StatusInternalServerError, "The server could not do this just now. Please try again later.", nil)
		return
	}
	out := meAnswer{OK: true, LoginName: sess.name, PublicName: !a.HideName,
		PlayerInfo: PlayerInfo{Ratings: []any{}, Games: []any{}}}
	if len(a.Personas) > 0 {
		out.DisplayName = a.Personas[0].Name
	}
	if p, ok := s.cfg.Public.(PlayerData); ok {
		info, err := p.Player(a)
		if err != nil {
			noteFor(w, "me: %v", err)
			writeJSON(w, http.StatusInternalServerError, accountRefusal{Error: siteInternalFailed, Fields: map[string]string{}})
			return
		}
		out.PlayerInfo = info
	}
	writeJSON(w, http.StatusOK, out)
}

// ---- the self-service ----

type passwordRequest struct {
	Name     string  `json:"name"`
	Password string  `json:"password"`
	New      string  `json:"new"`
	New2     *string `json:"new2"`
}

// accountPassword changes the password (the current one and the new one): the account's game sessions and every
// session of the site end (the asking browser's too: it logs in again with the new password).
func (s *Site) accountPassword(w http.ResponseWriter, r *http.Request) {
	var q passwordRequest
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	if q.New2 != nil && *q.New2 != q.New {
		accountFail(w, http.StatusBadRequest, "The two new passwords differ.",
			map[string]string{"new2": "The two new passwords differ."})
		return
	}
	name := s.accountName(r, q.Name)
	key := accountKey(name)
	if !s.accountLimit(w, r, key) {
		return
	}
	res := accounts.ChangePassword(s.cfg.Store, name, q.Password, q.New)
	s.loginDone(r, key, res)
	if res.Code != 0 {
		accountRefused(w, statusOf(res), res)
		return
	}
	note := res.Note
	if cred, found, err := s.cfg.Store.Credentials(name); err == nil && found {
		if n := s.endAccountSessions(w, r, cred.UserID, "its password changed"); n > 0 {
			note = fmt.Sprintf("%s; its %d game session(s) end now", note, n)
		}
	}
	noteFor(w, "%s", note)
	writeJSON(w, http.StatusOK, okAnswer{OK: true})
}

type dataRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

type dataAnswer struct {
	OK   bool            `json:"ok"`
	File string          `json:"file"` // the name the form's download has
	Data accounts.Export `json:"data"`
}

// accountData is the account's export (the form's download, in the answer: the page saves it as File).
func (s *Site) accountData(w http.ResponseWriter, r *http.Request) {
	var q dataRequest
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	name := s.accountName(r, q.Name)
	key := accountKey(name)
	if !s.accountLimit(w, r, key) {
		return
	}
	exp, res := accounts.ExportAccount(s.cfg.Store, name, q.Password, s.cfg.Now())
	s.loginDone(r, key, res)
	if res.Code != 0 {
		accountRefused(w, statusOf(res), res)
		return
	}
	exp.Server = "Dawngate restoration server " + s.cfg.Version
	noteFor(w, "%s", res.Note)
	writeJSON(w, http.StatusOK, dataAnswer{OK: true, File: fmt.Sprintf("dawngate-account-%d.json", exp.Account.UserID),
		Data: exp})
}

type deleteRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Confirm  bool   `json:"confirm"`
}

// accountDelete deletes the account (store.DeleteAccount, as the form): the password and "confirm": true; its game
// sessions and the site's sessions end.
func (s *Site) accountDelete(w http.ResponseWriter, r *http.Request) {
	var q deleteRequest
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	if !q.Confirm {
		accountFail(w, http.StatusBadRequest, "Tick the box to confirm.", map[string]string{"confirm": "Tick the box to confirm."})
		return
	}
	name := s.accountName(r, q.Name)
	key := accountKey(name)
	if !s.accountLimit(w, r, key) {
		return
	}
	res := accounts.DeleteAccount(s.cfg.Store, name, q.Password)
	s.loginDone(r, key, res)
	if res.Code != 0 {
		accountRefused(w, statusOf(res), res)
		return
	}
	note := res.Note
	if n := s.endAccountSessions(w, r, res.Account.UserID, "its player deleted it on the website"); n > 0 {
		note = fmt.Sprintf("%s; its %d game session(s) end now", note, n)
	}
	s.siteCache.drop() // its name leaves the public answers now
	noteFor(w, "%s", note)
	writeJSON(w, http.StatusOK, okAnswer{OK: true})
}

type privacyRequest struct {
	PublicName *bool `json:"publicName"`
}

type privacyAnswer struct {
	OK         bool `json:"ok"`
	PublicName bool `json:"publicName"`
}

// accountPrivacy turns the player's name on the public site on or off (needs the session).
func (s *Site) accountPrivacy(w http.ResponseWriter, r *http.Request) {
	var q privacyRequest
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	sess := s.playerSession(r)
	if sess == nil {
		accountFail(w, http.StatusUnauthorized, "Not logged in.", nil)
		return
	}
	if q.PublicName == nil {
		accountFail(w, http.StatusBadRequest, "Say whether your name shows (publicName: true or false).",
			map[string]string{"publicName": "true or false"})
		return
	}
	if err := s.setPublicName(sess.userID, *q.PublicName); err != nil {
		noteFor(w, "account %d: the public name: %v", sess.userID, err)
		writeJSON(w, http.StatusInternalServerError, accountRefusal{Error: siteInternalFailed, Fields: map[string]string{}})
		return
	}
	noteFor(w, "account %d: %s", sess.userID, publicNameNote(*q.PublicName))
	writeJSON(w, http.StatusOK, privacyAnswer{OK: true, PublicName: *q.PublicName})
}

// setPublicName stores the opt-out and drops the public JSON's cached answers, so the next ones show the name as it
// is now.
func (s *Site) setPublicName(userID int64, on bool) error {
	if err := s.cfg.Store.SetPublicName(userID, on); err != nil {
		return err
	}
	s.siteCache.drop()
	return nil
}

func publicNameNote(on bool) string {
	if on {
		return "its name shows on the public site"
	}
	return "its name hidden on the public site"
}

// ---- the same as a form (dgserver's own pages: /account/privacy) ----

func (s *Site) privacyForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "account_privacy", &view{Title: "Your name on this website", CSRF: s.csrfToken(w, r)})
}

// privacyChange is the opt-out as a form (login name and password, as the other self-service forms).
func (s *Site) privacyChange(w http.ResponseWriter, r *http.Request) {
	v := &view{Title: "Your name on this website"}
	if !s.guard(w, r, "account_privacy", v) {
		return
	}
	v.Name = strings.TrimSpace(r.PostFormValue("name"))
	show := r.PostFormValue("show")
	if show != "on" && show != "off" {
		noteFor(w, "refused: no choice")
		v.Error, v.Fields, v.CSRF = "Choose whether your name shows.", map[string]string{"show": "Choose one."}, s.csrfToken(w, r)
		s.render(w, r, http.StatusBadRequest, "account_privacy", v)
		return
	}
	key := accountKey(v.Name)
	if !s.limitLogin(w, r, "account_privacy", v, key) {
		return
	}
	cred, res := accounts.Authenticate(s.cfg.Store, v.Name, r.PostFormValue("password"))
	s.loginDone(r, key, res)
	if res.Code != 0 {
		s.refused(w, r, statusOf(res), "account_privacy", v, res)
		return
	}
	if err := s.setPublicName(cred.UserID, show == "on"); err != nil {
		s.refused(w, r, http.StatusInternalServerError, "account_privacy", v,
			accounts.Result{Code: accounts.CodeSystem, Note: err.Error()})
		return
	}
	noteFor(w, "account %d: %s", cred.UserID, publicNameNote(show == "on"))
	done := "Your display name shows on this website's public pages again."
	if show == "off" {
		done = "Your display name is hidden on this website's public pages now: they show \"" + HiddenName + "\" instead."
	}
	s.render(w, r, http.StatusOK, "message", &view{Title: "Your name on this website", Done: done})
}
