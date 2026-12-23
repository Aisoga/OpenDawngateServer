package accounts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/store"
)

const strikePW = "made-up-pass-7"

// struck is a store with the account "mirefox" (its password strikePW) that has a kept login (its token returned) and
// one strike of 2 points given ago before now.
func struck(t *testing.T, ago time.Duration) (st *store.Store, id int64, token string) {
	t.Helper()
	st = store.New()
	t.Cleanup(func() { st.Close() })
	now := time.Now()
	r := Policy{Mode: Open}.Login(st, "mirefox", strikePW, loopback, now)
	if r.Code != 0 {
		t.Fatal(r.Note)
	}
	id = r.Account.UserID
	tok, err := Policy{}.IssueToken(st, id, "Desk PC", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.GiveStrike(store.Strike{UserID: id, Points: 2, Reason: "Left three games on purpose"}, now.Add(-ago), nil); err != nil {
		t.Fatal(err)
	}
	return st, id, tok
}

// A 3-day ban at each kind of login: refused while it runs, with the reason and the end after the right password or
// kept login only; over after 72 hours, with the same password and the same kept login.
func TestBanOverAtEachLogin(t *testing.T) {
	for _, over := range []bool{false, true} {
		ago := 71 * time.Hour
		if over {
			ago = 72 * time.Hour
		}
		st, id, tok := struck(t, ago)
		now := time.Now()
		p, local := Policy{Mode: Open}, Policy{LocalTrust: true}
		for _, c := range []struct {
			what string
			r    Result
		}{
			{"the password", p.Login(st, "mirefox", strikePW, loopback, now)},
			{"the kept login", p.LoginToken(st, "mirefox", tok, loopback, now)},
			{"local trust", local.Login(st, "mirefox", "", loopback, now)},
		} {
			if over {
				if c.r.Code != 0 || c.r.Ban != nil || c.r.Account.UserID != id {
					t.Errorf("%s after 72 h: %#x %s", c.what, c.r.Code, c.r.Note)
				}
				continue
			}
			if c.r.Code != CodeBanned || c.r.Ban == nil || c.r.Ban.Reason != "Left three games on purpose" || c.r.Ban.Strikes != 2 ||
				c.r.Ban.Until.Sub(now).Round(time.Minute) != time.Hour {
				t.Errorf("%s while banned: %#x %+v", c.what, c.r.Code, c.r.Ban)
			}
		}
		want := CodeBanned
		if over {
			want = 0
		}
		if _, r := Authenticate(st, "mirefox", strikePW); r.Code != want {
			t.Errorf("the site's login, over %v: %#x", over, r.Code)
		}
		// a wrong password and a wrong token never tell of the ban
		for _, r := range []Result{p.Login(st, "mirefox", "wrong-pass-7", loopback, now),
			p.LoginToken(st, "mirefox", tok[:len(tok)-2]+"AA", loopback, now)} {
			if r.Code != CodeInvalidPassword || r.Ban != nil {
				t.Errorf("wrong, over %v: %#x %+v", over, r.Code, r.Ban)
			}
		}
	}
}

// A ban by hand tells no reason and no strikes; an account without a password tells no more than the code, since
// nothing was checked.
func TestBanByHandTold(t *testing.T) {
	st, id, _ := struck(t, time.Hour)
	st.SetStatus(id, store.StatusBanned)
	p := Policy{Mode: Open}
	if r := p.Login(st, "mirefox", strikePW, loopback, time.Now()); r.Code != CodeBanned || r.Ban == nil || *r.Ban != (Ban{Name: r.Ban.Name}) || r.Ban.Name == "" {
		t.Errorf("by hand: %#x %+v", r.Code, r.Ban)
	}
	st.SetPassword(id, "")
	if r := p.Login(st, "mirefox", "anything-7", loopback, time.Now()); r.Code != CodeBanned || r.Ban != nil {
		t.Errorf("without a password: %#x %+v", r.Code, r.Ban)
	}
}

func TestCheckReason(t *testing.T) {
	for raw, want := range map[string]string{
		"  Insults\r\nin the chat. ":     "Insults in the chat.",
		strings.Repeat("ä", MaxReason):   strings.Repeat("ä", MaxReason),
		"":                               "",
		" \t\n":                          "",
		strings.Repeat("x", MaxReason+1): "",
		"a <b>":                          "",
		"this & that":                    "",
		"~name~":                         "",
		"a\x00b":                         "",
		"\xff":                           "",
	} {
		got, err := CheckReason(raw)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v, want %q", raw, got, err, want)
		}
	}
}

// Giving needs the key of what was shown; the admin's own account and a deleted one are refused at both steps.
func TestGiveStrikeAsShown(t *testing.T) {
	st, id, _ := struck(t, time.Hour)
	st.SetStatus(id, store.StatusActive)
	who := Actor{Name: "boss", UserID: 1, Source: "web 127.0.0.1"}
	now := time.Now()
	k := store.Strike{UserID: id, Points: 1, Reason: "again"}
	p, err := PreviewStrike(st, who, k, now)
	if err != nil || p.Strike.Sum != 3 || p.Strike.Effect != store.EffectPermanent || !p.Applies {
		t.Fatalf("preview %+v %v", p, err)
	}
	// the status changes in between: the same sum, another result
	st.SetStatus(id, store.StatusDisabled)
	if p2, _, err := GiveStrike(st, who, k, p.Key(), now); !errors.Is(err, store.ErrStrikesChanged) || p2.Applies || p2.Key() == p.Key() {
		t.Errorf("changed in between: %+v %v", p2, err)
	}
	st.SetStatus(id, store.StatusActive)
	_, after, err := GiveStrike(st, who, k, p.Key(), now)
	if err != nil || after.Sum != 3 || after.Status != store.StatusBanned || after.Strikes[1].By != "admin boss (account 1)" {
		t.Errorf("given: %+v %v", after, err)
	}
	if _, _, err := GiveStrike(st, who, k, p.Key(), now); !errors.Is(err, store.ErrStrikesChanged) {
		t.Errorf("the same confirmation twice: %v", err)
	}
	self := Actor{Name: "mirefox", UserID: id}
	if _, err := PreviewStrike(st, self, k, now); !errors.Is(err, ErrStrikeSelf) {
		t.Errorf("preview on the own account: %v", err)
	}
	if _, _, err := GiveStrike(st, self, k, "", now); !errors.Is(err, ErrStrikeSelf) {
		t.Errorf("on the own account: %v", err)
	}
	if _, _, err := WithdrawStrike(st, self, id, after.Strikes[0].ID, now); !errors.Is(err, ErrStrikeSelf) {
		t.Errorf("withdrawing on the own account: %v", err)
	}
	st.SetStatus(id, store.StatusDeleted)
	if _, _, err := GiveStrike(st, who, k, "", now); !errors.Is(err, ErrDeleted) {
		t.Errorf("a deleted account: %v", err)
	}
}

// The player's own data holds the strikes with date, points and reason, and not the admin who gave them.
func TestExportStrikes(t *testing.T) {
	st, id, _ := struck(t, 100*time.Hour)
	boss := Actor{Name: "boss", UserID: 1}
	if _, _, err := WithdrawStrike(st, boss, id, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	exp, r := ExportAccount(st, "mirefox", strikePW, time.Now())
	if r.Code != 0 || len(exp.Strikes) != 1 {
		t.Fatalf("%s %+v", r.Note, exp.Strikes)
	}
	b, _ := json.Marshal(exp)
	for _, want := range []string{`"strikes":[{"given":"`, `"points":2`, `"reason":"Left three games on purpose"`, `"withdrawn":"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("the export lacks %s:\n%s", want, b)
		}
	}
	if strings.Contains(string(b), "boss") {
		t.Errorf("the export names the admin:\n%s", b)
	}
}
