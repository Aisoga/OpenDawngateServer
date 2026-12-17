package blaze

import (
	"bytes"
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/limits"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/web"
)

// LAUNCH5: the launcher's check with stay issues a kept login; the game's Authentication::login with PASS empty and
// that token in TOKN logs the account in; the check by token and the Log out work through the same function; the token
// is in no log line (TOKN is masked like PASS). Without a kept-login token in TOKN the login is the password login as
// before: an empty PASS is refused, a TOKN of another shape is ignored, a PASS with a token checks the password.
func TestKeptLoginGameLogin(t *testing.T) {
	const pw = "made-up-pass-7"
	from := netip.MustParseAddr("203.0.113.30")
	ts := newTCPServer(t, nil)
	stay := ts.s.LauncherCheck(web.LauncherLoginRequest{Name: "Kara", Password: pw, Stay: true, Label: "Desk PC"}, from)
	if !stay.OK || stay.Persona != "Kara" || !accounts.IsToken(stay.Token) || stay.Days != accounts.DefaultTokenDays {
		t.Fatalf("stay: %+v", stay)
	}
	tok := stay.Token
	if a := ts.s.LauncherLogin("kara", pw, from); a.Token != "" || !a.OK {
		t.Errorf("a check without stay: %+v", a)
	}
	if a := ts.s.LauncherCheck(web.LauncherLoginRequest{Name: "kara", Token: tok}, from); !a.OK || a.Persona != "Kara" || a.Token != "" {
		t.Errorf("the check by token: %+v", a)
	}

	try := func(tc *tcpClient, name, pass, tokn string) fire.Frame {
		t.Helper()
		id := tc.send(1, 0x28, tdf.NewWriter().String("MAIL", name).String("PASS", pass).String("TOKN", tokn).Int("TYPE", 0).Bytes())
		return tc.reply(1, 0x28, id)
	}
	refused := func(what string, f fire.Frame, code uint16) {
		t.Helper()
		if f.Type != fire.ErrorReply || f.Error != code {
			t.Errorf("%s: %s error %#x, want the error reply %#x", what, f.Type, f.Error, code)
		}
	}
	a := ts.dial("kara")
	if f := try(a, "kara", "", tok); f.Type != fire.Reply {
		t.Fatalf("the game's login by token: %s %#x", f.Type, f.Error)
	}
	b := ts.dial("kara")
	bad := accounts.CodeInvalidPassword
	refused("another token", try(b, "kara", "", tok[:len(tok)-2]+"AA"), bad)
	refused("another account's name", try(b, "mira", "", tok), bad)
	refused("an empty PASS, TOKN empty (as before)", try(b, "kara", "", ""), bad)
	refused("an empty PASS, TOKN of another shape (as before)", try(b, "kara", "", "made-up-other-token"), bad)
	refused("a wrong PASS with the token (the password decides)", try(b, "kara", "wrong-pass-7", tok), bad)
	if f := try(b, "kara", pw, tok); f.Type != fire.Reply {
		t.Fatalf("the right PASS with a token: %s %#x", f.Type, f.Error)
	}
	// the Log out ends it: the next login by it is refused
	if a := ts.s.LauncherCheck(web.LauncherLoginRequest{Name: "kara", Token: tok, Logout: true}, from); !a.OK || a.Persona != "" {
		t.Errorf("log out: %+v", a)
	}
	c := ts.dial("kara")
	refused("after the Log out", try(c, "kara", "", tok), bad)

	log := ts.log.String()
	if strings.Contains(log, tok) || strings.Contains(log, tok[len(accounts.TokenPrefix):]) || strings.Contains(log, pw) {
		t.Errorf("the log holds the token or the password:\n%s", log)
	}
	for _, want := range []string{"TOKN: '***'", "TOKN: ''", "logged in by its kept login 1", "no kept login matches",
		"a kept login issued", "ended its kept login 1"} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q", want)
		}
	}
}

// A kept login's failures count where a password's do: wrong tokens put the account in its backoff for the password
// too, and the other way round (one limiter for every credential and both doors); no token is issued under local trust
// or with kept logins off.
func TestKeptLoginLimitsAndOff(t *testing.T) {
	const pw = "made-up-pass-7"
	from := netip.MustParseAddr("203.0.113.31")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cfg := testLimits()
	cfg.AccountFail = limits.Backoff{Free: 2, Base: time.Hour, Max: time.Hour}
	var logBuf bytes.Buffer
	s := NewServer(logging.New(&logBuf), "127.0.0.1", 17502)
	s.Now = func() time.Time { return now }
	s.Limits = limits.New(cfg, func() time.Time { return now })
	stay := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Password: pw, Stay: true}, from)
	if !stay.OK || stay.Token == "" {
		t.Fatalf("stay: %+v", stay)
	}
	guess := stay.Token[:len(stay.Token)-3] + "abc"
	for i := 0; i < 3; i++ {
		if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Token: guess}, from); a.Code != accounts.CodeInvalidPassword {
			t.Fatalf("guess %d: %+v", i, a)
		}
	}
	busy := web.LauncherLoginAnswer{Code: errLimitServerBusy}
	if a := s.LauncherLogin("victim", pw, from); a != busy {
		t.Errorf("the password after three wrong tokens: %+v", a)
	}
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Token: stay.Token}, from); a != busy {
		t.Errorf("the right token after three wrong ones: %+v", a)
	}
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Token: stay.Token, Logout: true}, from); a != busy {
		t.Errorf("a Log out in the backoff: %+v", a)
	}
	now = now.Add(time.Hour)
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Token: stay.Token}, from); !a.OK {
		t.Errorf("an hour later: %+v", a)
	}

	// kept logins off: ok without a token
	s.Accounts.TokenLife = accounts.TokenLifeOff
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Password: pw, Stay: true}, from); !a.OK || a.Token != "" || a.Days != 0 {
		t.Errorf("off: %+v", a)
	}
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Token: stay.Token}, from); a.Code != accounts.CodeInvalidPassword {
		t.Errorf("a token while off: %+v", a)
	}
	// local trust: nothing to keep
	s.Accounts = accounts.Policy{LocalTrust: true}
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "victim", Password: "", Stay: true}, from); !a.OK || a.Token != "" {
		t.Errorf("local trust: %+v", a)
	}
	if strings.Contains(logBuf.String(), stay.Token) || strings.Contains(logBuf.String(), guess) {
		t.Errorf("the log holds a token:\n%s", logBuf.String())
	}
}
