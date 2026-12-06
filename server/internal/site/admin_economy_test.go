package site

import (
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
)

// ECON5: the skin economy on the admin page.

// econFixture is an admin site whose Economy is a real Blaze server's (as dgserver wires it): the fixture content
// (Frost Ember sold, ghost_mist withheld as testing-only, The Lantern and Herald default) plus two custom skins,
// fixture_ember (held) and fixture_ash (900 Waypoints in store.ini with the economy on).
type econFixture struct {
	*adminFixture
	bz                 *blaze.Server
	tb                 *economy.Table
	frost, lantern     content.Item
	ghost, herald      content.Item
	ember, ash         content.Item
	shaperKey, emberID string
}

const econStoreIni = "[custom]\nfixture_ash = 900\nfixture_gone = 100\n"

func newEconFixture(t *testing.T, on bool) *econFixture {
	t.Helper()
	c, err := content.Build(filepath.Join(golden.Dir(), "assetdata"))
	if err != nil {
		t.Fatal(err)
	}
	var shaper content.Item
	for _, it := range c.Items {
		if it.Name == "ember" {
			shaper = it
		}
	}
	customs := []content.CustomSkin{
		{Name: "fixture_ember", Shaper: shaper.Shaper, CatalogID: content.SkinCatalogID("fixture_ember"), Title: "Ember Fixture"},
		{Name: "fixture_ash", Shaper: shaper.Shaper, CatalogID: content.SkinCatalogID("fixture_ash"), Title: "Ash Fixture"},
	}
	if err := c.AddCustomSkins(customs); err != nil {
		t.Fatal(err)
	}
	sf, err := economy.ParseStoreFile(strings.NewReader(econStoreIni), "store.ini")
	if err != nil {
		t.Fatal(err)
	}
	tb, err := economy.Build(c, economy.Settings{On: on, File: sf})
	if err != nil {
		t.Fatal(err)
	}
	ef := &econFixture{tb: tb, shaperKey: fmt.Sprintf("SKIN_0x%X", shaper.CatalogID)}
	for _, it := range c.Items {
		switch it.Name {
		case "ember_frost":
			ef.frost = it
		case "lantern":
			ef.lantern = it
		case "ghost_mist":
			ef.ghost = it
		case "Herald":
			ef.herald = it
		case "fixture_ember":
			ef.ember = it
		case "fixture_ash":
			ef.ash = it
		}
	}
	ef.emberID = fmt.Sprint(ef.ember.CatalogID)
	ef.adminFixture = newAdminFixture(t, func(cfg *Config) {
		ef.bz = &blaze.Server{Content: c, Store: cfg.Store, Economy: tb, Log: logging.New(io.Discard)}
		cfg.Admin.Economy = &EconomyAdmin{Table: ef.bz.EconomyTable(), Content: c, Holder: ef.bz.AccountHolder,
			Unowned: ef.bz.UnownedChoices, Income: "Waypoints from games: test numbers"}
		cfg.Admin.Skins = []Skin{{Name: "fixture_ember", Title: "Ember Fixture", CatalogID: ef.ember.CatalogID}}
	})
	return ef
}

func (ef *econFixture) account(id int64) store.Account {
	ef.t.Helper()
	a, ok := ef.st.Account(id)
	if !ok {
		ef.t.Fatalf("no account %d", id)
	}
	return a
}

func (ef *econFixture) update(id int64, fn func(a *store.Account)) {
	ef.t.Helper()
	if _, err := ef.st.Update(id, fn); err != nil {
		ef.t.Fatal(err)
	}
}

func (ef *econFixture) ledger(id int64) []store.LedgerEntry {
	ef.t.Helper()
	rows, err := ef.st.Ledger(id, 0, 100)
	if err != nil {
		ef.t.Fatal(err)
	}
	return rows
}

// item posts an inventory action.
func (ef *econFixture) item(id int64, it content.Item, do string) (int, string) {
	ef.t.Helper()
	code, body, _ := ef.adminPost(ef.c, "/admin/accounts/item", map[string]string{"id": fmt.Sprint(id),
		"item": fmt.Sprint(it.CatalogID), "do": do})
	return code, body
}

// offers is the account's catalog by the server's rule (getCatalog's CatalogFor).
func (ef *econFixture) offers(id int64) map[uint32]bool {
	out := map[uint32]bool{}
	for _, o := range ef.tb.CatalogFor(ef.bz.AccountHolder(ef.account(id))) {
		out[o.CatalogID] = true
	}
	return out
}

// The inventory page and every action with the economy on: grant a held custom skin (then in that account's catalog
// only), revoke it (its saved choice ended), refund a purchase at the price paid, adjust Waypoints; the ledger rows and
// the audit lines; every refusal without an audit line.
func TestAdminEconomyActions(t *testing.T) {
	ef := newEconFixture(t, true)
	ef.login(ef.c)
	pid := ef.player.UserID
	id := fmt.Sprint(pid)
	other, _, err := accounts.CreateAccount(ef.st, "player2", t0)
	if err != nil {
		t.Fatal(err)
	}

	// the accounts page links the inventory; the nav links the store
	_, body, _ := ef.get(ef.c, "/admin/accounts?q=player1")
	if !strings.Contains(body, "/admin/accounts/inventory?id="+id) || !strings.Contains(body, `href="/admin/store"`) {
		t.Fatalf("links:\n%s", body)
	}
	code, body, _ := ef.get(ef.c, "/admin/accounts/inventory?id="+id)
	for _, want := range []string{"Waypoints: <b>0</b>", "Destiny: <b>", "Frost Ember", "sold", "750", "withheld",
		"announcer pack", "Ember Fixture", "held", "Ash Fixture", "900", "owned (default)", "not owned", "No ledger rows."} {
		if !strings.Contains(body, want) {
			t.Errorf("inventory page: no %q", want)
		}
	}
	if code != 200 || strings.Count(body, `value="grant"`) != 3 || strings.Contains(body, `value="revoke"`) {
		t.Fatalf("inventory page %d: grants for Frost Ember, Ember Fixture, Ash Fixture only\n%s", code, body)
	}

	// grant the held custom skin: the row, the ledger row, the audit line; its offer reaches this account only
	if ef.offers(pid)[ef.ember.CatalogID] || ef.offers(other.UserID)[ef.ember.CatalogID] {
		t.Fatal("a held skin's offer before the grant")
	}
	ef.update(pid, func(a *store.Account) { a.Settings[ef.shaperKey] = ef.emberID })
	if code, body := ef.item(pid, ef.ember, "grant"); code != 200 || !strings.Contains(body, "owns Ember Fixture now") {
		t.Fatalf("grant: %d\n%s", code, body)
	}
	if a := ef.account(pid); a.Items[ef.ember.CatalogID] != 1 {
		t.Errorf("grant: items %v", a.Items)
	}
	if e := ef.lastAudit(); e.Action != "item grant" || e.Target != `account 1000000002 "player1"` ||
		e.Detail != `fixture_ember "Ember Fixture" (held)` || !strings.HasPrefix(e.Actor, "admin boss") {
		t.Errorf("grant audit %+v", e)
	}
	if l := ef.ledger(pid); len(l) != 1 || l[0].Kind != store.LedgerAdmin || l[0].Currency != store.CurrencyItem ||
		l[0].Delta != 1 || l[0].Balance != 1 || l[0].CatalogID != ef.ember.CatalogID || l[0].Note != "grant on the admin page" {
		t.Errorf("grant ledger %+v", l)
	}
	if !ef.offers(pid)[ef.ember.CatalogID] || ef.offers(other.UserID)[ef.ember.CatalogID] {
		t.Error("the held skin's offer: for the holder only")
	}
	if got := ef.bz.OwnsItem(ef.account(pid), ef.ember); got != economy.ByRow {
		t.Errorf("OwnsItem after the grant: %v", got)
	}

	// the purchase of Frost Ember at an older price (600), with its saved choice; the account has 1000 Waypoints
	ef.update(pid, func(a *store.Account) {
		a.PC = 400
		a.Items[ef.frost.CatalogID] = 1
		a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerPurchase, Currency: store.CurrencyWaypoints,
			Delta: -600, CatalogID: ef.frost.CatalogID, Note: "offer 1"})
		a.Settings["WARD"] = fmt.Sprint(ef.lantern.CatalogID)
	})
	_, body, _ = ef.get(ef.c, "/admin/accounts/inventory?id="+id)
	if !strings.Contains(body, "Refund 600 Waypoints") || strings.Count(body, `value="revoke"`) != 2 ||
		strings.Count(body, `value="refund"`) != 1 {
		t.Errorf("the page with two held items, one bought:\n%s", body)
	}

	n := len(ef.audit())
	// refusals: no audit line, nothing changed
	for _, c := range []struct {
		f    map[string]string
		want string
	}{
		{map[string]string{"id": id, "item": fmt.Sprint(ef.lantern.CatalogID), "do": "grant"}, "is default"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.herald.CatalogID), "do": "grant"}, "is default"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.ghost.CatalogID), "do": "grant"}, "is withheld"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.ember.CatalogID), "do": "grant"}, "already holds"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.lantern.CatalogID), "do": "revoke"}, "by the server&#39;s rule"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.lantern.CatalogID), "do": "refund"}, "by the server&#39;s rule"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.ash.CatalogID), "do": "revoke"}, "doesn&#39;t own"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.ember.CatalogID), "do": "refund"}, "never bought"},
		{map[string]string{"id": id, "item": "12345", "do": "grant"}, "No such skin"},
		{map[string]string{"id": id, "item": "", "do": "grant"}, "No such skin"},
		{map[string]string{"id": id, "item": "ember", "do": "grant"}, "No such skin"},
		{map[string]string{"id": id, "item": fmt.Sprint(ef.ember.CatalogID), "do": "sell"}, "Choose Grant"},
		{map[string]string{"id": "x", "item": fmt.Sprint(ef.ember.CatalogID), "do": "grant"}, "Choose an account"},
		{map[string]string{"id": "1", "item": fmt.Sprint(ef.ember.CatalogID), "do": "grant"}, "no account 1"},
		{map[string]string{"id": id, "amount": "abc", "reason": "x"}, "whole number"},
		{map[string]string{"id": id, "amount": "0", "reason": "x"}, "whole number"},
		{map[string]string{"id": id, "amount": "+1000001", "reason": "x"}, "whole number"},
		{map[string]string{"id": id, "amount": "-401", "reason": "x"}, "below zero"},
		{map[string]string{"id": id, "amount": "5", "reason": "  "}, "give a reason"},
		{map[string]string{"id": "0", "amount": "5", "reason": "x"}, "Choose an account"},
		{map[string]string{"id": "1", "amount": "5", "reason": "x"}, "no account 1"},
	} {
		path := "/admin/accounts/item"
		if _, ok := c.f["amount"]; ok {
			path = "/admin/accounts/waypoints"
		}
		code, body, _ := ef.adminPost(ef.c, path, c.f)
		if code != 400 || !strings.Contains(body, c.want) {
			t.Errorf("%s %v: %d, want 400 with %q", path, c.f, code, c.want)
		}
	}
	if got := len(ef.audit()); got != n {
		t.Errorf("refusals wrote %d audit lines", got-n)
	}
	if a := ef.account(pid); a.PC != 400 || len(ef.ledger(pid)) != 2 {
		t.Errorf("refusals changed the account: %d Waypoints, %d ledger rows", a.PC, len(ef.ledger(pid)))
	}

	// revoke the custom skin: its saved choice ends with it
	if code, body := ef.item(pid, ef.ember, "revoke"); code != 200 || !strings.Contains(body, "no longer holds Ember Fixture") ||
		!strings.Contains(body, "1 saved choice(s) ended") {
		t.Fatalf("revoke: %d\n%s", code, body)
	}
	if a := ef.account(pid); a.Items[ef.ember.CatalogID] != 0 || a.Settings[ef.shaperKey] != "" ||
		a.Settings["WARD"] == "" {
		t.Errorf("revoke: items %v, settings %v", a.Items, a.Settings)
	}
	if e := ef.lastAudit(); e.Action != "item revoke" ||
		e.Detail != `fixture_ember "Ember Fixture" (held), 1 saved choice(s) ended: `+ef.shaperKey {
		t.Errorf("revoke audit %+v", e)
	}
	if l := ef.ledger(pid)[0]; l.Kind != store.LedgerAdmin || l.Delta != -1 || l.Balance != 0 || l.CatalogID != ef.ember.CatalogID {
		t.Errorf("revoke ledger %+v", l)
	}
	if ef.offers(pid)[ef.ember.CatalogID] {
		t.Error("the held skin's offer after the revoke")
	}

	// refund Frost Ember: the price paid (600), not today's (750); the unowned saved choice ends
	ef.update(pid, func(a *store.Account) { a.Settings[ef.shaperKey] = fmt.Sprint(ef.frost.CatalogID) })
	if code, body := ef.item(pid, ef.frost, "refund"); code != 200 || !strings.Contains(body, "got its 600 Waypoints back (now 1000)") {
		t.Fatalf("refund: %d\n%s", code, body)
	}
	a := ef.account(pid)
	if a.PC != 1000 || a.Items[ef.frost.CatalogID] != 0 || a.Settings[ef.shaperKey] != "" || a.Settings["WARD"] == "" {
		t.Errorf("refund: %d Waypoints, items %v, settings %v", a.PC, a.Items, a.Settings)
	}
	l := ef.ledger(pid)
	if len(l) < 2 || l[0].Kind != store.LedgerRefund || l[0].Currency != store.CurrencyWaypoints || l[0].Delta != 600 ||
		l[0].Balance != 1000 || !strings.HasPrefix(l[0].Ref, "purchase ") || l[1].Kind != store.LedgerRefund ||
		l[1].Currency != store.CurrencyItem || l[1].Delta != -1 {
		t.Errorf("refund ledger %+v", l)
	}
	if e := ef.lastAudit(); e.Action != "item refund" || !strings.HasPrefix(e.Detail,
		`ember_frost "Frost Ember" (sold, 750 Waypoints), 600 waypoints back (purchase of `) ||
		!strings.Contains(e.Detail, "balance 1000, 1 saved choice(s) ended: "+ef.shaperKey) {
		t.Errorf("refund audit %+v", e)
	}
	// a purchase is refunded once: granted again, the refund is refused
	if code, _ := ef.item(pid, ef.frost, "grant"); code != 200 {
		t.Fatalf("grant of a sold skin: %d", code)
	}
	n = len(ef.audit())
	if code, body := ef.item(pid, ef.frost, "refund"); code != 400 || !strings.Contains(body, "refunded already") {
		t.Errorf("a second refund: %d\n%s", code, body)
	}
	if len(ef.audit()) != n || ef.account(pid).PC != 1000 {
		t.Error("a refused refund changed something")
	}

	// adjust Waypoints: the ledger row with the reason, the audit line
	code, body, _ = ef.adminPost(ef.c, "/admin/accounts/waypoints", map[string]string{"id": id, "amount": "+50",
		"reason": "tournament prize"})
	if code != 200 || !strings.Contains(body, "has 1050 Waypoints now (&#43;50)") {
		t.Fatalf("adjust: %d\n%s", code, body)
	}
	if e := ef.lastAudit(); e.Action != "waypoints adjust" || e.Target != `account 1000000002 "player1"` ||
		e.Detail != "+50 (tournament prize), balance 1050" {
		t.Errorf("adjust audit %+v", e)
	}
	if l := ef.ledger(pid)[0]; l.Kind != store.LedgerAdmin || l.Currency != store.CurrencyWaypoints || l.Delta != 50 ||
		l.Balance != 1050 || l.Note != "tournament prize" {
		t.Errorf("adjust ledger %+v", l)
	}
	if code, _, _ := ef.adminPost(ef.c, "/admin/accounts/waypoints", map[string]string{"id": id, "amount": "-1050",
		"reason": "back to zero"}); code != 200 || ef.account(pid).PC != 0 {
		t.Errorf("adjust to zero: %d", code)
	}

	// the page shows the ledger and the balance
	_, body, _ = ef.get(ef.c, "/admin/accounts/inventory?id="+id)
	for _, want := range []string{"Waypoints: <b>0</b>", "tournament prize", "refund", "purchase", "Frost Ember", "-1050"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page after the actions: no %q", want)
		}
	}

	// the custom-skin column's grant and revoke write ledger rows too
	if code, _, _ := ef.adminPost(ef.c, "/admin/accounts/skin", map[string]string{"id": id, "skin": "fixture_ember",
		"do": "grant"}); code != 200 {
		t.Fatalf("column grant: %d", code)
	}
	if l := ef.ledger(pid)[0]; l.Kind != store.LedgerAdmin || l.Delta != 1 || l.CatalogID != ef.ember.CatalogID ||
		l.Note != "custom skin grant" {
		t.Errorf("column grant ledger %+v", l)
	}

	// without the CSRF token, without a session, with the role taken, for a deleted account
	if code, _, _ := ef.post(ef.c, "/admin/accounts/waypoints", url.Values{"id": {id}, "amount": {"5"}, "reason": {"x"}}, nil); code != 403 {
		t.Errorf("no token: %d", code)
	}
	stranger := ef.newClient()
	if code, _, _ := ef.adminPost(stranger, "/admin/accounts/item", map[string]string{"id": id,
		"item": fmt.Sprint(ef.ash.CatalogID), "do": "grant"}); code != 403 {
		t.Errorf("no session: %d", code)
	}
	if code, _, _ := ef.get(stranger, "/admin/accounts/inventory?id="+id); code != 303 {
		t.Errorf("the page without a session: %d", code)
	}
	if err := ef.st.SetRole(ef.bossID, store.RolePlayer); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := ef.adminPost(ef.c, "/admin/accounts/waypoints", map[string]string{"id": id, "amount": "5",
		"reason": "x"}); code != 403 || ef.account(pid).PC != 0 {
		t.Errorf("role taken: %d", code)
	}
	if err := ef.st.SetRole(ef.bossID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	ef.login(ef.c)
	if _, err := accounts.DeleteByID(ef.st, accounts.CommandLine, pid); err != nil {
		t.Fatal(err)
	}
	n = len(ef.audit())
	if code, body := ef.item(pid, ef.ash, "grant"); code != 400 || !strings.Contains(body, "deleted") {
		t.Errorf("deleted account grant: %d", code)
	}
	if code, _, _ := ef.adminPost(ef.c, "/admin/accounts/waypoints", map[string]string{"id": id, "amount": "5",
		"reason": "x"}); code != 400 {
		t.Errorf("deleted account adjust: %d", code)
	}
	if len(ef.audit()) != n {
		t.Error("refusals for a deleted account were audited")
	}
	if code, body, _ := ef.get(ef.c, "/admin/accounts/inventory?id="+id); code != 200 || strings.Contains(body, `value="grant"`) ||
		strings.Contains(body, "/admin/accounts/waypoints") {
		t.Errorf("a deleted account's page: %d, actions shown", code)
	}
	if code, _, _ := ef.get(ef.c, "/admin/accounts/inventory?id=1"); code != 404 {
		t.Errorf("an unknown account's page: %d", code)
	}
	if code, _, _ := ef.get(ef.c, "/admin/accounts/inventory?id=x"); code != 400 {
		t.Errorf("a bad id's page: %d", code)
	}
}

// The ledger on the inventory page: newest first, 50 rows a page, the next page by "before".
func TestAdminEconomyLedgerPages(t *testing.T) {
	ef := newEconFixture(t, true)
	ef.login(ef.c)
	pid := ef.player.UserID
	for i := 1; i <= 60; i++ {
		if _, _, _, err := accounts.AdjustWaypointsByID(ef.st, pid, 1, fmt.Sprintf("row-%02d.", i)); err != nil {
			t.Fatal(err)
		}
	}
	_, body, _ := ef.get(ef.c, fmt.Sprintf("/admin/accounts/inventory?id=%d", pid))
	rows := regexpAll(`row-(\d\d)\.`, body)
	if len(rows) != 50 || rows[0] != "60" || rows[49] != "11" {
		t.Fatalf("page 1: %v", rows)
	}
	m := regexpAll(`before=(\d+)`, body)
	if len(m) != 1 {
		t.Fatalf("no link to the older rows:\n%s", body)
	}
	_, body, _ = ef.get(ef.c, fmt.Sprintf("/admin/accounts/inventory?id=%d&before=%s", pid, m[0]))
	rows = regexpAll(`row-(\d\d)\.`, body)
	if !slices.Equal(rows, []string{"10", "09", "08", "07", "06", "05", "04", "03", "02", "01"}) ||
		strings.Contains(body, "Older rows") {
		t.Errorf("page 2: %v", rows)
	}
}

// The store page with the economy on and off; the inventory page with it off (every shipped cosmetic default, only
// the custom skins grantable).
func TestAdminStorePage(t *testing.T) {
	for _, on := range []bool{true, false} {
		ef := newEconFixture(t, on)
		ef.login(ef.c)
		code, body, _ := ef.get(ef.c, "/admin/store")
		if code != 200 {
			t.Fatalf("on %v: %d", on, code)
		}
		want := []string{"Frost Ember", "ember_frost", "Ember Fixture", "Ash Fixture", "Waypoints from games: test numbers",
			"code: testing-only", "withheld"}
		if on {
			want = append(want, "<b>on</b>", "store.ini line 2", "900", "code: always owned", "code: a custom skin is held",
				"fixture_gone", "catalog version "+ef.tb.Version())
		} else {
			want = append(want, "<b>off</b>", "economy off", "was checked, but the economy is off")
		}
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("on %v: the store page has no %q", on, w)
			}
		}
		if strings.Contains(body, `method="post" action="/admin/accounts`) {
			t.Errorf("on %v: the store page has actions", on)
		}
		_, body, _ = ef.get(ef.c, fmt.Sprintf("/admin/accounts/inventory?id=%d", ef.player.UserID))
		if got := strings.Count(body, `value="grant"`); (on && got != 3) || (!on && got != 2) {
			t.Errorf("on %v: %d grants", on, got)
		}
		if !on {
			if !strings.Contains(body, "The skin economy is off") {
				t.Error("off: the inventory page doesn't say so")
			}
			if code, body := ef.item(ef.player.UserID, ef.frost, "grant"); code != 400 || !strings.Contains(body, "is default (economy off)") {
				t.Errorf("off: a shipped skin's grant: %d", code)
			}
			if code, _ := ef.item(ef.player.UserID, ef.ash, "grant"); code != 200 {
				t.Errorf("off: a custom skin's grant: %d", code)
			}
		}
	}
}

// Without the economy's setup (no content) there is no store link and no inventory: the pages say so, the actions are
// refused.
func TestAdminEconomyNone(t *testing.T) {
	af := newAdminFixture(t, nil)
	af.login(af.c)
	_, body, _ := af.get(af.c, "/admin/accounts")
	if strings.Contains(body, "/admin/store") || strings.Contains(body, "/admin/accounts/inventory") {
		t.Error("links without the economy")
	}
	if code, _, _ := af.get(af.c, "/admin/store"); code != 404 {
		t.Errorf("store: %d", code)
	}
	if code, _, _ := af.get(af.c, fmt.Sprintf("/admin/accounts/inventory?id=%d", af.player.UserID)); code != 404 {
		t.Errorf("inventory: %d", code)
	}
	n := len(af.audit())
	if code, _, _ := af.adminPost(af.c, "/admin/accounts/waypoints", map[string]string{"id": fmt.Sprint(af.player.UserID),
		"amount": "5", "reason": "x"}); code != 404 || len(af.audit()) != n {
		t.Errorf("adjust: %d", code)
	}
}

// regexpAll is every first group of re in s, in order.
func regexpAll(re, s string) []string {
	var out []string
	for _, m := range regexp.MustCompile(re).FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	return out
}
