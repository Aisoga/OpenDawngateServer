package accounts

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"dawngate/server/internal/store"
)

// Kept logins (M38, LAUNCH5): the launcher's "Stay logged in". A login check with stay (web.LauncherLoginPath) that
// passed issues a token: 32 random bytes, written TokenPrefix + base64url without padding. The store keeps only its
// SHA-256 with the account (schema 16), its creation, last use and a label; the token itself is shown once, to the
// Start-Client that asked, which keeps it DPAPI-encrypted for its server. The game's login then carries it in
// LoginRequest TOKN with PASS empty (the front's swap in launcher mode), and Policy.LoginToken takes it in place of the
// password.
//
// A token is a password equivalent, so: only its hash is stored; it is never logged, put in a Result's Note or an
// error; it is compared in constant time with every live token of the named account (bound to that account: a token of
// another account, or of another server, which has its own store, matches nothing); a token that is unknown, expired
// or ended is refused with exactly the code of a wrong password (badCredentials) and counts in the same limiter as a
// password login (blaze's limitLogin keys on the address and the account, whatever the credential). It lives
// Policy.TokenLife from its last use, and ends at the launcher's Log out (EndToken), a password change by the player or
// the operator (ChangePassword, ResetPassword, ResetPasswordByID: store.ChangePassword), an admin's EndTokensByID, a
// status change away from active (store.SetStatus: the admin page, --account-status) and the account's deletion. A ban by
// a strike keeps them (store.GiveStrike), so the server takes them again when it ends; the launchers up to v1.3 delete theirs
// at the banned code (launcher's keptLoginDead), so their players type the password again all the same.

// TokenPrefix starts every kept-login token. The game itself always sends TOKN empty (its login state
// builds the LoginRequest with TOKN ""), so a TOKN with this prefix comes only from the launcher's front.
const TokenPrefix = "dgt1."

// tokenBytes is a token's random length; its text is TokenPrefix + base64url (no padding) of them.
const tokenBytes = 32

// tokenLen is the length of a token's text.
var tokenLen = len(TokenPrefix) + base64.RawURLEncoding.EncodedLen(tokenBytes)

// DefaultTokenDays is how many days a kept login lives after its last use unless the operator says otherwise
// (Policy.TokenLife; dgserver --login-token-days). The user's decision of 2026-12-16 ("increased from 7 days to 30 days";
// 7 was their first answer, 2026-12-15, to LAUNCH5's proposal of 90).
const DefaultTokenDays = 30

// TokenLifeOff is Policy.TokenLife for a server without kept logins (--login-token-days 0): none is issued, every
// token is refused like a wrong password.
const TokenLifeOff time.Duration = -1

// tokenLife is the lifetime in force: Policy.TokenLife, 0 = DefaultTokenDays, TokenLifeOff (any negative) = none.
func (p Policy) tokenLife() time.Duration {
	switch {
	case p.TokenLife == 0:
		return DefaultTokenDays * 24 * time.Hour
	case p.TokenLife < 0:
		return 0
	}
	return p.TokenLife
}

// TokenDays is the lifetime in force in whole days (0: kept logins are off), for the check's answer.
func (p Policy) TokenDays() int {
	return int(p.tokenLife() / (24 * time.Hour))
}

// IsToken reports whether s looks like a kept-login token (the prefix; its length and alphabet are checked by
// tokenHash). An empty TOKN, the game's own, is none.
func IsToken(s string) bool { return strings.HasPrefix(s, TokenPrefix) }

// tokenHash is the stored form of a token: the SHA-256 of its text. ok is false for a text that isn't a token's shape
// (the caller still refuses it as it would refuse a wrong one).
func tokenHash(tok string) (h []byte, ok bool) {
	if len(tok) != tokenLen || !IsToken(tok) {
		return nil, false
	}
	if raw, err := base64.RawURLEncoding.Strict().DecodeString(tok[len(TokenPrefix):]); err != nil || len(raw) != tokenBytes {
		return nil, false
	}
	sum := sha256.Sum256([]byte(tok))
	return sum[:], true
}

// newToken is a fresh token and its stored hash.
func newToken() (string, []byte, error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	tok := TokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(tok))
	return tok, sum[:], nil
}

// IssueToken keeps a login of the account (a check with stay that passed) at now, labelled label (cleaned and cut to
// store.MaxTokenLabel), and returns the token, which the caller hands to the player once and never logs. "" and no
// error when kept logins are off.
func (p Policy) IssueToken(st *store.Store, userID int64, label string, now time.Time) (string, error) {
	if p.tokenLife() <= 0 {
		return "", nil
	}
	tok, h, err := newToken()
	if err != nil {
		return "", err
	}
	if _, err := st.AddLoginToken(userID, h, cleanLabel(label), now); err != nil {
		return "", err
	}
	return tok, nil
}

// cleanLabel drops control characters and cuts the label to store.MaxTokenLabel bytes on a rune boundary.
func cleanLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r < 0x20 || r == 0x7F || (r >= 0x80 && r < 0xA0) {
			continue
		}
		if b.Len()+len(string(r)) > store.MaxTokenLabel {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

// matchToken finds the account's kept login that tok is, in constant time over all of them (no early exit). live is
// false for a match that expired at now (the caller refuses it as unknown). Expired rows it meets are deleted.
func (p Policy) matchToken(st *store.Store, userID int64, h []byte, now time.Time) (match store.LoginToken, found, live bool, err error) {
	list, err := st.LoginTokens(userID)
	if err != nil {
		return match, false, false, err
	}
	life := p.tokenLife()
	for _, t := range list {
		eq := subtle.ConstantTimeCompare(t.Hash, h) == 1
		expired := life <= 0 || now.Sub(t.LastUsed) > life
		if eq {
			match, found, live = t, true, !expired
		}
		if expired && life > 0 {
			st.DeleteLoginToken(t.ID) // housekeeping; a failure here changes no answer
		}
	}
	return match, found, live, nil
}

// LoginToken checks a login by a kept-login token (LoginRequest TOKN with PASS empty, or the launcher's check with a
// token) of the login name from the address from at now. A token that isn't the account's live one (unknown, of
// another account or server, expired, ended, malformed, or kept logins off) is refused with the code of a wrong
// password (badCredentials), after the same lookups, so its answer tells nothing more than a wrong password's. A live
// one counts as used now; then the account's status decides as for a password. With LocalTrust nothing is checked
// (loginLocal), as for a password.
func (p Policy) LoginToken(st *store.Store, name, token string, from netip.Addr, now time.Time) Result {
	name = NormalizeName(name)
	if len(name) > MaxInput {
		return refuse(CodeTooLong, "login name of %d bytes", len(name))
	}
	if p.LocalTrust {
		return p.loginLocal(st, name, now)
	}
	cred, found, err := st.Credentials(name)
	if err != nil {
		return refuse(CodeSystem, "account store: %v", err)
	}
	h, shaped := tokenHash(token)
	if !shaped {
		h = make([]byte, sha256.Size) // matches no stored hash: the same lookups run
	}
	var id int64 // 0 = no account: the lookup finds nothing, in the same time
	if found {
		id = cred.UserID
	}
	t, matched, live, err := p.matchToken(st, id, h, now)
	if err != nil {
		return refuse(CodeSystem, "account store: %v", err)
	}
	switch {
	case !found:
		return refuse(p.badCredentials(), "no account %q (kept login refused)", name)
	case !shaped || !matched:
		return refuse(p.badCredentials(), "account %d: no kept login matches", cred.UserID)
	case !live && p.tokenLife() <= 0:
		return refuse(p.badCredentials(), "account %d: kept logins are off on this server", cred.UserID)
	case !live:
		return refuse(p.badCredentials(), "account %d: kept login %d expired (last used %s)", cred.UserID, t.ID,
			t.LastUsed.UTC().Format(time.DateOnly))
	}
	switch cred.Status {
	case store.StatusActive:
	case store.StatusDisabled:
		return refuse(CodeUserInactive, "account %d is disabled", cred.UserID)
	case store.StatusBanned:
		return refuseBanned(st, cred.UserID, true)
	default:
		return refuse(CodeDeactivated, "account %d is deleted (%s)", cred.UserID, cred.Status)
	}
	if err := st.UseLoginToken(t.ID, now); err != nil {
		return refuse(CodeSystem, "account %d: kept login %d: %v", cred.UserID, t.ID, err)
	}
	acct, err := st.LoginUser(cred.UserID, now)
	if err != nil {
		return refuse(CodeSystem, "account %d: %v", cred.UserID, err)
	}
	return Result{Account: acct, Note: fmt.Sprintf("account %d logged in by its kept login %d", cred.UserID, t.ID)}
}

// EndToken ends the kept login token of the login name (the launcher's Log out: whoever holds the token may end it).
// A token that matches none of the account's (also an expired one) is refused as LoginToken refuses it.
func (p Policy) EndToken(st *store.Store, name, token string) Result {
	name = NormalizeName(name)
	if len(name) > MaxInput {
		return refuse(CodeTooLong, "login name of %d bytes", len(name))
	}
	cred, found, err := st.Credentials(name)
	if err != nil {
		return refuse(CodeSystem, "account store: %v", err)
	}
	h, shaped := tokenHash(token)
	if !shaped {
		h = make([]byte, sha256.Size)
	}
	var id int64
	if found {
		id = cred.UserID
	}
	list, err := st.LoginTokens(id)
	if err != nil {
		return refuse(CodeSystem, "account store: %v", err)
	}
	var match int64
	for _, t := range list {
		if subtle.ConstantTimeCompare(t.Hash, h) == 1 {
			match = t.ID
		}
	}
	if !found || !shaped || match == 0 {
		return refuse(p.badCredentials(), "log out of a kept login of %q: none matches", name)
	}
	if err := st.DeleteLoginToken(match); err != nil {
		return refuse(CodeSystem, "account %d: ending kept login %d: %v", cred.UserID, match, err)
	}
	return Result{Note: fmt.Sprintf("account %d ended its kept login %d (logged out in the launcher)", cred.UserID, match)}
}

// EndTokensByID ends every kept login of the account (the admin page's End kept logins) and returns how many ended.
func EndTokensByID(st *store.Store, id int64) (store.Credentials, int, error) {
	c, err := byID(st, id)
	if err != nil {
		return c, 0, err
	}
	n, err := st.DeleteLoginTokens(id)
	return c, n, err
}
