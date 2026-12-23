package site

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// strikeFixture is the admin fixture on the real clock (the store decides by it whether a ban is over), with the
// calls of EndSessions and Warn.
type strikeFixture struct {
	*adminFixture
	id     int64 // player1
	callMu sync.Mutex
	calls  []string
	online int
}

func newStrikeFixture(t *testing.T) *strikeFixture {
	sf := &strikeFixture{}
	call := func(format string, a ...any) {
		sf.callMu.Lock()
		sf.calls = append(sf.calls, fmt.Sprintf(format, a...))
		sf.callMu.Unlock()
	}
	sf.adminFixture = newAdminFixture(t, func(c *Config) {
		c.EndSessions = func(id int64, why string) int { call("end %d: %s", id, why); return 1 }
		c.Admin.Warn = func(id int64, reason string, strikes int) int {
			call("warn %d: %s (%d)", id, reason, strikes)
			return sf.online
		}
	})
	sf.now = time.Now()
	sf.id = sf.player.UserID
	sf.login(sf.c)
	return sf
}

func (sf *strikeFixture) took() string {
	sf.callMu.Lock()
	defer sf.callMu.Unlock()
	s := strings.Join(sf.calls, "\n")
	sf.calls = nil
	return s
}

var confirmRE = regexp.MustCompile(`name="confirm" value="(\d+-[^"]+)"`)

// step1 posts the form's first step and returns the page and the confirmation's key.
func (sf *strikeFixture) step1(fields map[string]string) (body, key string) {
	sf.t.Helper()
	fields["id"] = itoa(sf.id)
	code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", fields)
	m := confirmRE.FindStringSubmatch(body)
	if code != 200 || m == nil {
		sf.t.Fatalf("the first step: %d\n%s", code, body)
	}
	return body, m[1]
}

func (sf *strikeFixture) standing() store.Standing {
	sf.t.Helper()
	d, _, err := sf.st.Strikes(sf.id)
	if err != nil {
		sf.t.Fatal(err)
	}
	return d
}

func wantAll(t *testing.T, what, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, body)
		}
	}
}

// The two steps from the warning to the permanent ban: the first shows and changes nothing, the second gives; the
// calls to the game, the audit entries, the history, a withdrawal.
func TestAdminStrikes(t *testing.T) {
	sf := newStrikeFixture(t)
	sf.online = 1
	_, list, _ := sf.get(sf.c, "/admin/accounts")
	wantAll(t, "the accounts page", list, `href="/admin/accounts/strikes?id=`+itoa(sf.id)+`"`)
	page := "/admin/accounts/strikes?id=" + itoa(sf.id)
	_, body, _ := sf.get(sf.c, page)
	wantAll(t, "the page", body, "player1", "<b>active</b>", "No strikes.", `name="reason"`, `name="match"`, `name="record"`)

	// strike 1
	f := map[string]string{"points": "1", "reason": " Insults in the chat ", "match": "4711"}
	body, key := sf.step1(f)
	wantAll(t, "the first step", body, "This is strike 1 of 3: a warning.", "Insults in the chat", "match 4711", "Give the strike")
	if d := sf.standing(); len(d.Strikes) != 0 || sf.took() != "" {
		t.Errorf("the first step gave it: %+v", d)
	}
	f["confirm"] = key
	code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	wantAll(t, "strike 1", body, "This is strike 1 of 3: a warning. The player is online and was told in the game.", "not seen yet", "4711")
	if got, want := sf.took(), fmt.Sprintf("warn %d: Insults in the chat (1)", sf.id); code != 200 || got != want {
		t.Errorf("strike 1: %d, calls %q, want %q", code, got, want)
	}
	if e := sf.lastAudit(); e.Action != "strike" || e.Actor != "admin boss (account 1000000001)" ||
		e.Target != fmt.Sprintf(`account %d "player1"`, sf.id) ||
		e.Detail != `1 point(s), match 4711, reason "Insults in the chat": This is strike 1 of 3: a warning.` {
		t.Errorf("audit %+v", e)
	}

	// strike 2: 3 days, the game ends
	f = map[string]string{"points": "1", "reason": "Again"}
	body, key = sf.step1(f)
	until := banDay(sf.clock().Add(72 * time.Hour))
	wantAll(t, "the first step of 2", body, "This is strike 2 of 3: a ban until "+until+".")
	f["confirm"] = key
	_, body, _ = sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	wantAll(t, "strike 2", body, "banned until "+until+" (by a strike)", "Its game session ends now")
	if got := sf.took(); got != fmt.Sprintf("end %d: admin boss (account 1000000001) gave it a strike that bans", sf.id) {
		t.Errorf("strike 2: calls %q", got)
	}
	if e := sf.lastAudit(); e.Detail != `1 point(s), reason "Again": This is strike 2 of 3: a ban until `+until+"." {
		t.Errorf("audit %+v", e)
	}

	// strike 3, then withdrawn
	f = map[string]string{"points": "1", "reason": "And again"}
	body, f["confirm"] = sf.step1(f)
	wantAll(t, "the first step of 3", body, "This is strike 3 of 3: a ban without an end.")
	_, body, _ = sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	wantAll(t, "strike 3", body, "banned without an end (by a strike)")
	third := itoa(sf.standing().BanStrike)
	w := map[string]string{"id": itoa(sf.id), "strike": third}
	if code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes/withdraw", w); code != 400 || !strings.Contains(body, "Tick the box beside Withdraw") {
		t.Errorf("a withdrawal without the box: %d", code)
	}
	w["confirm"] = "yes"
	_, body, _ = sf.adminPost(sf.c, "/admin/accounts/strikes/withdraw", w)
	wantAll(t, "the withdrawal", body, "the strikes left add up to 2, the account is banned until "+until+" (by a strike) (was banned without an end (by a strike))",
		"withdrawn ", " by admin boss (account 1000000001)")
	if e := sf.lastAudit(); e.Action != "withdraw strike" || !strings.HasPrefix(e.Detail, "strike "+third+`, 1 point(s), reason "And again": the strikes left add up to 2, `) {
		t.Errorf("audit %+v", e)
	}
	if code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes/withdraw", w); code != 400 || !strings.Contains(body, "withdrawn already") {
		t.Errorf("withdrawn twice: %d", code)
	}
}

// Record only: it counts, warns and bans nobody; then one more point bans for good.
func TestAdminStrikeRecordOnly(t *testing.T) {
	sf := newStrikeFixture(t)
	f := map[string]string{"points": "2", "reason": "Served already", "record": "yes"}
	body, key := sf.step1(f)
	wantAll(t, "the first step", body, "This is strike 2 of 3, for the record only: no warning and no ban.")
	f["confirm"] = key
	_, body, _ = sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	wantAll(t, "given", body, "<b>active</b>", "record only")
	if got := sf.took(); got != "" {
		t.Errorf("calls %q", got)
	}
	f = map[string]string{"points": "1", "reason": "Again"}
	body, _ = sf.step1(f)
	wantAll(t, "one more", body, "This is strike 3 of 3: a ban without an end.")
}

// The sum changes between the two steps: nothing is given, the new result is shown with a new confirmation, which
// then gives it. The same when the status was set by hand.
func TestAdminStrikeChangedInBetween(t *testing.T) {
	sf := newStrikeFixture(t)
	f := map[string]string{"points": "1", "reason": "Insults"}
	_, f["confirm"] = sf.step1(f)
	if _, _, _, err := sf.st.GiveStrike(store.Strike{UserID: sf.id, Points: 1, Reason: "by another admin"}, sf.clock(), nil); err != nil {
		t.Fatal(err)
	}
	audits := len(sf.audit())
	code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	wantAll(t, "the second step", body, "changed in between", "This is strike 2 of 3: a ban until ", "Give the strike")
	if d := sf.standing(); code != 409 || len(d.Strikes) != 1 || d.Status != store.StatusActive || sf.took() != "" || len(sf.audit()) != audits {
		t.Errorf("applied in spite of the change: %d %+v", code, d)
	}
	sf.st.SetStatus(sf.id, store.StatusDisabled)
	f["confirm"] = confirmRE.FindStringSubmatch(body)[1]
	code, body, _ = sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	wantAll(t, "disabled in between", body, "This is strike 2 of 3. The account stays disabled: a strike doesn&#39;t change what an admin set by hand.")
	if code != 409 {
		t.Errorf("disabled in between: %d", code)
	}
	f["confirm"] = confirmRE.FindStringSubmatch(body)[1]
	code, _, _ = sf.adminPost(sf.c, "/admin/accounts/strikes", f)
	if d := sf.standing(); code != 200 || d.Sum != 2 || d.Status != store.StatusDisabled || sf.took() != "" {
		t.Errorf("confirmed: %d %+v", code, d)
	}
}

// Who may: no session, a player's role, no CSRF token, the own account; and what the form refuses.
func TestAdminStrikeRefusals(t *testing.T) {
	sf := newStrikeFixture(t)
	k, _, _, err := sf.st.GiveStrike(store.Strike{UserID: sf.id, Points: 1, Reason: "x"}, sf.clock(), nil)
	if err != nil {
		t.Fatal(err)
	}
	id := itoa(sf.id)
	give := map[string]string{"id": id, "points": "1", "reason": "Insults", "confirm": "1-2-true-0"}
	withdraw := map[string]string{"id": id, "strike": itoa(k.ID), "confirm": "yes"}
	none := func(what string) {
		t.Helper()
		if d := sf.standing(); len(d.Strikes) != 1 || !d.Strikes[0].Withdrawn.IsZero() || d.Status != store.StatusActive {
			t.Errorf("%s changed it: %+v", what, d)
		}
	}
	for path, fields := range map[string]map[string]string{"/admin/accounts/strikes": give, "/admin/accounts/strikes/withdraw": withdraw} {
		// no session (another browser)
		if code, body, _ := sf.adminPost(sf.newClient(), path, fields); code != 403 || !strings.Contains(body, "Your admin session has ended") {
			t.Errorf("%s without a session: %d", path, code)
		}
		// no CSRF token
		v := url.Values{}
		for a, b := range fields {
			v.Set(a, b)
		}
		if code, _, _ := sf.post(sf.c, path, v, nil); code != 403 {
			t.Errorf("%s without the token: %d", path, code)
		}
	}
	none("a refused request")
	// the own account
	own, _, _, err := sf.st.GiveStrike(store.Strike{UserID: sf.bossID, Points: 1, Reason: "x"}, sf.clock(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for path, fields := range map[string]map[string]string{
		"/admin/accounts/strikes":          {"id": itoa(sf.bossID), "points": "1", "reason": "x"},
		"/admin/accounts/strikes/withdraw": {"id": itoa(sf.bossID), "strike": itoa(own.ID), "confirm": "yes"}} {
		if code, body, _ := sf.adminPost(sf.c, path, fields); code != 400 || !strings.Contains(body, "not on your own account") {
			t.Errorf("%s on the own account: %d\n%s", path, code, body)
		}
	}
	if _, body, _ := sf.get(sf.c, "/admin/accounts/strikes?id="+itoa(sf.bossID)); strings.Contains(body, `action="/admin/accounts/strikes`) {
		t.Error("the own account's page has a form")
	}
	// the form
	for _, c := range []struct{ field, value, text string }{
		{"reason", " ", "write a reason"}, {"reason", strings.Repeat("x", 201), "at most 200"}, {"reason", "<b>", "leave them out"},
		{"points", "0", "choose 1, 2 or 3 points"}, {"points", "4", "choose 1, 2 or 3 points"}, {"match", "abc", "the match number is a number"},
		{"match", "-1", "the match number is a number"}} {
		f := map[string]string{"id": id, "points": "1", "reason": "Insults"}
		f[c.field] = c.value
		if code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", f); code != 400 || !strings.Contains(body, c.text) {
			t.Errorf("%s %q: %d", c.field, c.value, code)
		}
	}
	if code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", map[string]string{"id": "77", "points": "1", "reason": "x"}); code != 404 ||
		!strings.Contains(body, "no account 77") {
		t.Errorf("no such account: %d", code)
	}
	// another account's strike
	if code, body, _ := sf.adminPost(sf.c, "/admin/accounts/strikes/withdraw", map[string]string{"id": id, "strike": itoa(own.ID), "confirm": "yes"}); code != 400 ||
		!strings.Contains(body, "no such strike") {
		t.Errorf("another account's strike: %d", code)
	}
	none("a refusal")
	// the role taken: the session is gone at the next request
	if _, err := accounts.SetAdmin(sf.st, "boss", false); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", give); code != 403 {
		t.Errorf("without the role: %d", code)
	}
	none("a player")
}

// A ban that is over: the accounts page and the account's own page say active, the API too, and the player's session
// on the site lasts; while it runs, all of them say banned.
func TestStrikeBanOverOnTheSite(t *testing.T) {
	for _, over := range []bool{false, true} {
		sf := newStrikeFixture(t)
		_, pw, _ := accounts.ResetPassword(sf.st, "player1")
		ago, want := 71*time.Hour, "banned"
		if over {
			ago, want = 72*time.Hour, "active"
		}
		if _, _, _, err := sf.st.GiveStrike(store.Strike{UserID: sf.id, Points: 2, Reason: "x"}, time.Now().Add(-ago), nil); err != nil {
			t.Fatal(err)
		}
		_, body, _ := sf.get(sf.c, "/admin/accounts?q=player1")
		wantAll(t, "the accounts page", body, "<td>"+want+"</td>")
		_, body, _ = sf.get(sf.c, "/admin/accounts/strikes?id="+itoa(sf.id))
		wantAll(t, "the strikes page", body, "<b>"+want)
		if _, r := accounts.Authenticate(sf.st, "player1", pw); (r.Code == 0) != over {
			t.Errorf("the site's login, over %v: %#x", over, r.Code)
		}
		tf := newTrackerFixture(t, nil)
		if _, _, _, err := tf.st.GiveStrike(store.Strike{UserID: tf.alice.UserID, Points: 2, Reason: "x"}, time.Now().Add(-ago), nil); err != nil {
			t.Fatal(err)
		}
		if _, body, _ := tf.api("GET", "/api/accounts/"+itoa(tf.alice.UserID), tf.token, "", ""); !strings.Contains(body, `"status":"`+want+`"`) {
			t.Errorf("the API, over %v: %s", over, body)
		}
	}
}

// On an account disabled or banned by hand the first step says for every strike that the status stays, and it does.
func TestAdminStrikeOnAStatusByHand(t *testing.T) {
	for _, st := range []store.Status{store.StatusDisabled, store.StatusBanned} {
		stays := ". The account stays " + st.String() + ": a strike doesn&#39;t change what an admin set by hand."
		for _, c := range []struct{ points, record, want string }{
			{"1", "", "This is strike 1 of 3: a warning" + stays},
			{"1", "yes", "This is strike 1 of 3, for the record only" + stays},
			{"2", "", "This is strike 2 of 3" + stays},
			{"2", "yes", "This is strike 2 of 3, for the record only" + stays},
			{"3", "", "This is strike 3 of 3" + stays},
		} {
			sf := newStrikeFixture(t)
			if err := sf.st.SetStatus(sf.id, st); err != nil {
				t.Fatal(err)
			}
			f := map[string]string{"points": c.points, "reason": "Insults", "record": c.record}
			body, key := sf.step1(f)
			wantAll(t, "the first step", body, c.want)
			f["confirm"] = key
			if code, _, _ := sf.adminPost(sf.c, "/admin/accounts/strikes", f); code != 200 {
				t.Errorf("%s %q on %s: %d", c.points, c.record, st, code)
			}
			if d := sf.standing(); d.Status != st || d.BanStrike != 0 || len(d.Strikes) != 1 || sf.took() != "" {
				t.Errorf("%s %q on %s: %+v", c.points, c.record, st, d)
			}
		}
	}
}
