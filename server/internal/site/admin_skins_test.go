package site

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// SKINOWN: the accounts page lists the server's custom skins per account with Grant or Revoke; a grant puts the skin
// into the inventory, a revoke takes it out with the saved choice; both are audited; refused: an unknown skin, an
// unknown or deleted account, a bad action, no session (a player that isn't an admin can't get one), the role taken
// during the session, no CSRF token. Without custom skins the column is missing.
func TestAdminSkins(t *testing.T) {
	const ember, ash = uint32(0x14E0FFF1), uint32(0x14E0FFF2)
	af := newAdminFixture(t, func(c *Config) {
		c.Admin.Skins = []Skin{{Name: "kindra_gold", Title: "Gold Kindra", CatalogID: ember},
			{Name: "kindra_ash", CatalogID: ash, Free: true}}
	})
	af.login(af.c)
	id := fmt.Sprint(af.player.UserID)
	_, body, _ := af.get(af.c, "/admin/accounts?q=player1")
	if !strings.Contains(body, "<th>Custom skins</th>") || strings.Count(body, `value="grant"`) != 2 ||
		!strings.Contains(body, "Gold Kindra") || !strings.Contains(body, "(free for everyone)") {
		t.Fatalf("the column:\n%s", body)
	}
	// a saved choice of the skin, as the client writes it at EnterGame
	if _, err := af.st.Update(af.player.UserID, func(a *store.Account) {
		a.Settings["SKIN_0x1050ACD9"] = fmt.Sprint(ember)
		a.Settings["WARD"] = "7"
	}); err != nil {
		t.Fatal(err)
	}
	code, body, _ := af.adminPost(af.c, "/admin/accounts/skin", map[string]string{"id": id, "skin": "KINDRA_GOLD", "do": "grant", "q": "player1"})
	if code != 200 || !strings.Contains(body, "owns Gold Kindra now") || !strings.Contains(body, `value="revoke"`) {
		t.Fatalf("grant: %d\n%s", code, body)
	}
	if a, _ := af.st.Account(af.player.UserID); a.Items[ember] != 1 {
		t.Errorf("grant: items %v", a.Items)
	}
	if e := af.lastAudit(); e.Action != "skin grant" || e.Target != `account 1000000002 "player1"` ||
		e.Detail != `kindra_gold "Gold Kindra"` || !strings.HasPrefix(e.Actor, "admin boss") {
		t.Errorf("grant audit %+v", e)
	}
	code, body, _ = af.adminPost(af.c, "/admin/accounts/skin", map[string]string{"id": id, "skin": "kindra_gold", "do": "revoke"})
	if code != 200 || !strings.Contains(body, "no longer owns Gold Kindra") {
		t.Fatalf("revoke: %d\n%s", code, body)
	}
	a, _ := af.st.Account(af.player.UserID)
	if a.Items[ember] != 0 || a.Settings["SKIN_0x1050ACD9"] != "" || a.Settings["WARD"] != "7" {
		t.Errorf("revoke: items %v, settings %v", a.Items, a.Settings)
	}
	if e := af.lastAudit(); e.Action != "skin revoke" || e.Detail != `kindra_gold "Gold Kindra", 1 saved choice(s) ended` {
		t.Errorf("revoke audit %+v", e)
	}
	// a revoke of a free skin says it stays the player's
	if _, body, _ := af.adminPost(af.c, "/admin/accounts/skin", map[string]string{"id": id, "skin": "kindra_ash", "do": "revoke"}); !strings.Contains(body, "own kindra_ash.") ||
		!strings.Contains(body, "free for everyone.") {
		t.Errorf("free revoke:\n%s", body)
	}
	if e := af.lastAudit(); e.Detail != "kindra_ash (no change: not granted)" {
		t.Errorf("no-change audit %+v", e)
	}

	// refusals
	n := len(af.audit())
	for _, f := range []map[string]string{
		{"id": id, "skin": "kindra_nobody", "do": "grant"},
		{"id": id, "skin": "", "do": "grant"},
		{"id": id, "skin": "shadowassassin_thenine", "do": "grant"},
		{"id": "1", "skin": "kindra_gold", "do": "grant"},
		{"id": "x", "skin": "kindra_gold", "do": "grant"},
		{"id": id, "skin": "kindra_gold", "do": "sell"},
	} {
		if code, _, _ := af.adminPost(af.c, "/admin/accounts/skin", f); code != 400 {
			t.Errorf("%v: %d", f, code)
		}
	}
	if got := len(af.audit()); got != n {
		t.Errorf("refusals wrote %d audit lines", got-n)
	}
	// without the CSRF token
	if code, _, _ := af.post(af.c, "/admin/accounts/skin", url.Values{"id": {id}, "skin": {"kindra_gold"}, "do": {"grant"}}, nil); code != 403 {
		t.Errorf("no token: %d", code)
	}
	// a player that isn't an admin: its admin login is refused, so its browser has no session
	other := af.newClient()
	pw := ""
	if c, p, err := accounts.ResetPasswordByID(af.st, af.player.UserID); err != nil || c.UserID != af.player.UserID {
		t.Fatal(err)
	} else {
		pw = p
	}
	if code, _, _ := af.adminPost(other, "/admin/login", map[string]string{"name": "player1", "password": pw}); code != 401 {
		t.Errorf("a player's admin login: %d", code)
	}
	if code, body, _ := af.adminPost(other, "/admin/accounts/skin", map[string]string{"id": id, "skin": "kindra_gold", "do": "grant"}); code != 403 ||
		!strings.Contains(body, "session has ended") {
		t.Errorf("no session: %d\n%s", code, body)
	}
	// the role taken during the session
	if err := af.st.SetRole(af.bossID, store.RolePlayer); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := af.adminPost(af.c, "/admin/accounts/skin", map[string]string{"id": id, "skin": "kindra_gold", "do": "grant"}); code != 403 {
		t.Errorf("role taken: %d", code)
	}
	if a, _ := af.st.Account(af.player.UserID); a.Items[ember] != 0 {
		t.Error("granted by a refused request")
	}
	// a deleted account
	if err := af.st.SetRole(af.bossID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	af.login(af.c) // the session ended with the role
	if _, err := accounts.DeleteByID(af.st, accounts.CommandLine, af.player.UserID); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := af.adminPost(af.c, "/admin/accounts/skin", map[string]string{"id": id, "skin": "kindra_gold", "do": "grant"}); code != 400 {
		t.Errorf("deleted account: %d", code)
	}
}

// Without custom skins the accounts page has no skin column.
func TestAdminSkinsNone(t *testing.T) {
	af := newAdminFixture(t, nil)
	af.login(af.c)
	if _, body, _ := af.get(af.c, "/admin/accounts"); strings.Contains(body, "Custom skins") {
		t.Errorf("a skin column without skins:\n%s", body)
	}
	if code, _, _ := af.adminPost(af.c, "/admin/accounts/skin", map[string]string{"id": fmt.Sprint(af.player.UserID),
		"skin": "kindra_gold", "do": "grant"}); code != 400 {
		t.Errorf("a grant without skins: %d", code)
	}
}
