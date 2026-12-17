package accounts

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/store"
)

// tokenCheck is LoginToken with the code checked, and that the note never holds the token.
func tokenCheck(t *testing.T, p Policy, st *store.Store, name, tok string, now time.Time, want uint16) Result {
	t.Helper()
	r := p.LoginToken(st, name, tok, public1, now)
	if r.Code != want {
		t.Errorf("token login %q at %s: code %#04x (%s), want %#04x", name, now.Format(time.DateOnly), r.Code, r.Note, want)
	}
	if tok != "" && strings.Contains(r.Note, tok) {
		t.Errorf("the note holds the token: %s", r.Note)
	}
	return r
}

// issue makes a kept login for the account of name (its password checked first, as the launcher's check does).
func issue(t *testing.T, p Policy, st *store.Store, name, pw string, now time.Time) string {
	t.Helper()
	r := p.Login(st, name, pw, public1, now)
	if r.Code != 0 {
		t.Fatalf("login %q: %#04x %s", name, r.Code, r.Note)
	}
	tok, err := p.IssueToken(st, r.Account.UserID, "Desk PC\x07", now)
	if err != nil || tok == "" {
		t.Fatalf("issue: %q %v", tok, err)
	}
	return tok
}

// LAUNCH5: a kept login is a random token of the documented shape, stored only as its hash; it logs its own account in
// (and counts as used then), lives the policy's lifetime from its last use, and is refused like a wrong password when
// it is unknown, malformed, another account's or another server's, expired or ended.
func TestKeptLoginIssueAndUse(t *testing.T) {
	st := store.New()
	p := Policy{Mode: Open}
	issueAt := t0
	tok := issue(t, p, st, "kara", "dawngate1", issueAt)
	if !regexp.MustCompile(`^dgt1\.[A-Za-z0-9_-]{43}$`).MatchString(tok) || !IsToken(tok) {
		t.Fatalf("token shape: %q", tok)
	}
	if tok2 := issue(t, p, st, "kara", "dawngate1", issueAt); tok2 == tok {
		t.Error("the same token twice")
	}
	c, _, _ := st.Credentials("kara")
	list, _ := st.LoginTokens(c.UserID)
	if len(list) != 2 || list[0].Label != "Desk PC" {
		t.Fatalf("kept: %+v", list)
	}
	for _, k := range list {
		if strings.Contains(string(k.Hash), tok) || len(k.Hash) != 32 {
			t.Errorf("stored: %x", k.Hash)
		}
	}

	// use: a day later it logs in, as kara, and its life counts from then
	day := 24 * time.Hour
	r := tokenCheck(t, p, st, " KARA ", tok, issueAt.Add(day), 0)
	if r.Account.UserID != c.UserID || r.First || !strings.Contains(r.Note, "kept login") {
		t.Errorf("use: %+v", r)
	}
	tokenCheck(t, p, st, "kara", tok, issueAt.Add(day+DefaultTokenDays*day-time.Minute), 0) // the lifetime after the use, not the issue
	tokenCheck(t, p, st, "kara", tok, issueAt.Add(day+2*DefaultTokenDays*day-time.Hour), 0)

	// refused like a wrong password (open sign-up: CodeInvalidPassword)
	bad := CodeInvalidPassword
	last := "A" // the last character holds 4 bits of the token: one in 16 tokens ends in "A" already
	if strings.HasSuffix(tok, last) {
		last = "E"
	}
	tokenCheck(t, p, st, "kara", tok[:len(tok)-1]+last, t0, bad)            // another token of the right shape
	tokenCheck(t, p, st, "kara", tok[:20], t0, bad)                         // malformed
	tokenCheck(t, p, st, "kara", tok+"=", t0, bad)                          // padded
	tokenCheck(t, p, st, "kara", strings.ToUpper(tok[:5])+tok[5:], t0, bad) // another prefix
	tokenCheck(t, p, st, "kara", "", t0, bad)
	issue(t, p, st, "mira", "dawngate2", t0)
	tokenCheck(t, p, st, "mira", tok, t0, bad) // kara's token for mira's name
	tokenCheck(t, p, st, "nobody", tok, t0, bad)
	other := store.New() // another server: its own store
	p.Login(other, "kara", "dawngate1", public1, t0)
	tokenCheck(t, p, other, "kara", tok, t0, bad)
	if n, _ := other.Count(); n != 1 {
		t.Errorf("a token login made an account: %d", n)
	}
	// under invite or closed sign-up the code is the one of a wrong name or password there
	tokenCheck(t, Policy{Mode: Closed}, st, "kara", "dgt1.x", t0, CodeInvalidUser)
	// too long a name, as for a password
	tokenCheck(t, p, st, strings.Repeat("n", MaxInput+1), tok, t0, CodeTooLong)
}

// Expiry: the lifetime is one setting (Policy.TokenLife, 0 = DefaultTokenDays); an expired kept login is refused like a
// wrong password and deleted; with kept logins off none is issued or taken.
func TestKeptLoginExpiry(t *testing.T) {
	st := store.New()
	p := Policy{Mode: Invite}
	if p.TokenDays() != DefaultTokenDays || (Policy{TokenLife: TokenLifeOff}).TokenDays() != 0 ||
		(Policy{TokenLife: 7 * 24 * time.Hour}).TokenDays() != 7 {
		t.Error("TokenDays")
	}
	if _, _, err := CreateAccount(st, "kara", t0); err != nil {
		t.Fatal(err)
	}
	_, pw, _ := ResetPassword(st, "kara")
	tok := issue(t, p, st, "kara", pw, t0)
	life := DefaultTokenDays * 24 * time.Hour
	tokenCheck(t, p, st, "kara", tok, t0.Add(life+time.Second), CodeInvalidUser)
	c, _, _ := st.Credentials("kara")
	if n, _ := st.CountLoginTokens(c.UserID); n != 0 {
		t.Errorf("the expired one is still kept: %d", n)
	}
	// a shorter life
	short := Policy{Mode: Invite, TokenLife: time.Hour}
	tok = issue(t, short, st, "kara", pw, t0)
	tokenCheck(t, short, st, "kara", tok, t0.Add(59*time.Minute), 0)
	tokenCheck(t, short, st, "kara", tok, t0.Add(110*time.Minute), 0) // used at 0:59: alive until 1:59
	tokenCheck(t, short, st, "kara", tok, t0.Add(4*time.Hour), CodeInvalidUser)
	// off: nothing issued, a kept one refused (and left: turning them on again would revive it within its life)
	tok = issue(t, p, st, "kara", pw, t0)
	off := Policy{Mode: Invite, TokenLife: TokenLifeOff}
	if got, err := off.IssueToken(st, c.UserID, "", t0); got != "" || err != nil {
		t.Errorf("issued while off: %q %v", got, err)
	}
	r := tokenCheck(t, off, st, "kara", tok, t0, CodeInvalidUser)
	if !strings.Contains(r.Note, "off") {
		t.Errorf("note: %s", r.Note)
	}
}

// Every way a kept login ends: the launcher's Log out (that one only), the player's password change on the website,
// the operator's --reset-password, the admin page's new password, its End kept logins, a status away from active (the
// admin page and --account-status), the account's deletion. A re-hash of the same password keeps them.
func TestKeptLoginEnds(t *testing.T) {
	st := store.New()
	p := Policy{Mode: Open}
	tok := issue(t, p, st, "kara", "dawngate1", t0)
	keep := issue(t, p, st, "kara", "dawngate1", t0)
	c, _, _ := st.Credentials("kara")
	bad := CodeInvalidPassword

	// Log out: needs the token itself; ends only it
	if r := p.EndToken(st, "kara", keep[:len(keep)-2]+"AA"); r.Code != bad {
		t.Errorf("log out with another token: %+v", r)
	}
	if r := p.EndToken(st, "mira", tok); r.Code != bad {
		t.Errorf("log out under another name: %+v", r)
	}
	if r := p.EndToken(st, "kara", tok); r.Code != 0 || strings.Contains(r.Note, tok) {
		t.Errorf("log out: %+v", r)
	}
	tokenCheck(t, p, st, "kara", tok, t0, bad)
	tokenCheck(t, p, st, "kara", keep, t0, 0)
	if r := p.EndToken(st, "kara", tok); r.Code != bad {
		t.Errorf("a second log out: %+v", r)
	}

	ends := []struct {
		what string
		do   func() string // returns the password after it
	}{
		{"the website's password change", func() string {
			if r := ChangePassword(st, "kara", "dawngate1", "dawngate9"); r.Code != 0 || !strings.Contains(r.Note, "2 kept login(s) ended") {
				t.Errorf("change: %+v", r)
			}
			return "dawngate9"
		}},
		{"--reset-password", func() string { _, pw, _ := ResetPassword(st, "kara"); return pw }},
		{"the admin page's new password", func() string { _, pw, _ := ResetPasswordByID(st, c.UserID); return pw }},
		{"the admin page's End kept logins", func() string {
			if _, n, err := EndTokensByID(st, c.UserID); n != 1 || err != nil {
				t.Errorf("end: %d %v", n, err)
			}
			return ""
		}},
		{"the admin page's status", func() string {
			SetStatusByID(st, Actor{UserID: 99}, c.UserID, store.StatusBanned)
			SetStatusByID(st, Actor{UserID: 99}, c.UserID, store.StatusActive)
			return ""
		}},
		{"--account-status", func() string {
			SetStatus(st, "kara", store.StatusDisabled)
			SetStatus(st, "kara", store.StatusActive)
			return ""
		}},
	}
	pw := "dawngate1"
	for _, e := range ends {
		tok := issue(t, p, st, "kara", pw, t0)
		if got := e.do(); got != "" {
			pw = got
		}
		if r := p.LoginToken(st, "kara", tok, public1, t0); r.Code != bad {
			t.Errorf("%s: the kept login still works: %+v", e.what, r)
		}
	}
	// a disabled account: the status change ended its kept login, so the token is refused as an unknown one
	tok = issue(t, p, st, "kara", pw, t0)
	st.SetStatus(c.UserID, store.StatusDisabled)
	tokenCheck(t, p, st, "kara", tok, t0, bad)
	// a re-hash on the login (old parameters) keeps them
	old, _ := hashWith(pw, Params{Memory: 64, Time: 1, Threads: 1})
	st.SetStatus(c.UserID, store.StatusActive)
	st.SetPassword(c.UserID, old)
	tok = issue(t, p, st, "kara", pw, t0) // this login re-hashes
	if c2, _, _ := st.Credentials("kara"); NeedsRehash(c2.Hash) {
		t.Fatal("no re-hash")
	}
	tokenCheck(t, p, st, "kara", tok, t0, 0)
	// the account's deletion
	if r := DeleteAccount(st, "kara", pw); r.Code != 0 {
		t.Fatalf("delete: %+v", r)
	}
	if n, _ := st.CountLoginTokens(c.UserID); n != 0 {
		t.Errorf("kept after the deletion: %d", n)
	}
}

// With local trust (This PC) no password is checked, so a token isn't either; nothing is issued for it by the
// launcher's check (blaze), and a login by token behaves as a login by any password.
func TestKeptLoginLocalTrust(t *testing.T) {
	st := store.New()
	p := Policy{LocalTrust: true}
	r := p.LoginToken(st, "local", "dgt1.anything", loopback, t0)
	if r.Code != 0 || !r.First {
		t.Errorf("local: %+v", r)
	}
}
