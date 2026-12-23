package blaze

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/limits"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
	"dawngate/server/internal/web"
)

// The launcher's login check answers what the game's Authentication::login would: each refusal's code by the sign-up
// mode, the account's status and local trust, the persona name on success; it starts no session; the password is in no
// log line.
func TestLauncherLoginCodes(t *testing.T) {
	const pw = "made-up-pass-7"
	from := netip.MustParseAddr("203.0.113.20")
	var logBuf bytes.Buffer
	s := NewServer(logging.New(&logBuf), "127.0.0.1", 17502)
	check := func(what, name, password string, want web.LauncherLoginAnswer) {
		t.Helper()
		g, _ := json.Marshal(s.LauncherLogin(name, password, from))
		if w, _ := json.Marshal(want); string(g) != string(w) {
			t.Errorf("%s: %s, want %s", what, g, w)
		}
	}
	// open sign-up: a new name makes its account (as the game's login does), then the same password passes
	check("a new name, open sign-up", "Kara", pw, web.LauncherLoginAnswer{OK: true, Persona: "Kara"})
	check("the same again", "kara", pw, web.LauncherLoginAnswer{OK: true, Persona: "Kara"})
	check("a wrong password, open", "kara", "wrong-pass-7", web.LauncherLoginAnswer{Code: accounts.CodeInvalidPassword})
	check("an empty password", "kara", "", web.LauncherLoginAnswer{Code: accounts.CodeInvalidPassword})
	check("a name too long", strings.Repeat("k", accounts.MaxInput+1), pw, web.LauncherLoginAnswer{Code: accounts.CodeTooLong})
	// invite: an unknown name and a wrong password are the same code
	s.Accounts.Mode = accounts.Invite
	check("an unknown name, invite", "nobody", pw, web.LauncherLoginAnswer{Code: accounts.CodeInvalidUser})
	check("a wrong password, invite", "kara", "wrong-pass-7", web.LauncherLoginAnswer{Code: accounts.CodeInvalidUser})
	cred, found, err := s.Store.Credentials("kara")
	if err != nil || !found {
		t.Fatal(found, err)
	}
	for _, st := range []struct {
		status store.Status
		code   uint16
		ban    *web.LauncherBan
		// the player's name goes with the ban only
		persona string
	}{{store.StatusDisabled, accounts.CodeUserInactive, nil, ""}, {store.StatusBanned, accounts.CodeBanned, &web.LauncherBan{}, "Kara"}} {
		if err := s.Store.SetStatus(cred.UserID, st.status); err != nil {
			t.Fatal(err)
		}
		check(fmt.Sprintf("status %d", st.status), "kara", pw, web.LauncherLoginAnswer{Code: st.code, Ban: st.ban, Persona: st.persona})
	}
	s.Store.SetStatus(cred.UserID, store.StatusActive)
	// This PC without passwords: any password
	s.Accounts = accounts.Policy{LocalTrust: true}
	check("local trust", "kara", "", web.LauncherLoginAnswer{OK: true, Persona: "Kara"})
	if strings.Contains(logBuf.String(), pw) || strings.Contains(logBuf.String(), "wrong-pass-7") {
		t.Errorf("the log shows a password:\n%s", logBuf.String())
	}
	if !strings.Contains(logBuf.String(), "launcher login check from 203.0.113.20: ") ||
		!strings.Contains(logBuf.String(), "launcher login check from 203.0.113.20 refused (error 0x000b)") {
		t.Errorf("log:\n%s", logBuf.String())
	}
}

// The check sits behind the game's login limits, keyed by the tunnel's peer and the name: the address's rate and the
// account's backoff count the check's attempts and the game's logins together.
func TestLauncherLoginLimits(t *testing.T) {
	const pw = "made-up-pass-7"
	from := netip.MustParseAddr("203.0.113.21")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	cfg := testLimits()
	cfg.AccountFail = limits.Backoff{Free: 2, Base: time.Hour, Max: time.Hour}
	var logBuf bytes.Buffer
	s := NewServer(logging.New(&logBuf), "127.0.0.1", 17502)
	s.Limits = limits.New(cfg, func() time.Time { return now })
	busy := web.LauncherLoginAnswer{Code: errLimitServerBusy}
	if a := s.LauncherLogin("victim", pw, from); !a.OK {
		t.Fatalf("the first check: %+v", a)
	}
	for i := 0; i < 3; i++ {
		if a := s.LauncherLogin("Victim", "wrong-pass-7", from); a.Code != accounts.CodeInvalidPassword {
			t.Fatalf("wrong password %d: %+v", i, a)
		}
	}
	if a := s.LauncherLogin(" victim ", pw, from); a != busy {
		t.Fatalf("after three failures, the right password: %+v, want ERR_SERVER_BUSY", a)
	}
	// the game's login from the same peer meets the same backoff (one limiter for both doors)
	if wait, _ := s.Limits.Login(from.String(), limits.AccountKey("victim")); wait == 0 {
		t.Error("the game's login isn't held back by the check's failures")
	}
	now = now.Add(time.Hour)
	if a := s.LauncherLogin("victim", pw, from); !a.OK {
		t.Fatalf("an hour later: %+v", a)
	}
	// the address's rate
	cfg = testLimits()
	cfg.Logins = limits.Rate{PerSec: 1.0 / 60, Burst: 2}
	s.Limits = limits.New(cfg, nil)
	for i := 0; i < 2; i++ {
		if a := s.LauncherLogin("victim", pw, from); !a.OK {
			t.Fatalf("check %d within the rate: %+v", i, a)
		}
	}
	if a := s.LauncherLogin("victim", pw, from); a != busy {
		t.Fatalf("over the address's rate: %+v", a)
	}
	if a := s.LauncherLogin("victim", pw, netip.MustParseAddr("203.0.113.22")); !a.OK {
		t.Fatalf("another address: %+v", a)
	}
	if !strings.Contains(logBuf.String(), "launcher login check from 203.0.113.21 refused (") || strings.Contains(logBuf.String(), pw) {
		t.Errorf("log:\n%s", logBuf.String())
	}
}
