package site

import (
	"fmt"
	"slices"
	"testing"

	"dawngate/server/internal/store"
)

// NP5: the player is told about Waypoints an admin gave and about a refund in Waypoints, once each and only after the
// change is stored; not about Waypoints taken, a refund in Destiny, a grant, a revoke or a refused action.
func TestAdminWaypointsTold(t *testing.T) {
	ef := newEconFixture(t, true)
	ef.login(ef.c)
	pid := ef.player.UserID
	id := fmt.Sprint(pid)
	var told []string
	tell := func(what string) func(user, n int64) bool {
		return func(user, n int64) bool {
			told = append(told, fmt.Sprintf("%s %d %d, stored %d", what, user, n, ef.account(user).PC))
			return true
		}
	}
	ec := ef.site.econ()
	ec.Given, ec.Refunded = tell("given"), tell("refunded")
	want := func(what string, lines ...string) {
		t.Helper()
		if !slices.Equal(told, lines) {
			t.Errorf("%s: told %q, want %q", what, told, lines)
		}
		told = nil
	}
	adjust := func(amount string, code int) {
		t.Helper()
		if got, _, _ := ef.adminPost(ef.c, "/admin/accounts/waypoints", map[string]string{"id": id, "amount": amount,
			"reason": "event prize"}); got != code {
			t.Errorf("adjust %s: %d, want %d", amount, got, code)
		}
	}
	buy := func(c store.Currency) {
		ef.update(pid, func(a *store.Account) {
			a.Items[ef.frost.CatalogID] = 1
			a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerPurchase, Currency: c, Delta: -600,
				CatalogID: ef.frost.CatalogID, Note: "offer 1"})
		})
	}
	adjust("+500", 200)
	want("a gift", fmt.Sprintf("given %d 500, stored 500", pid))
	adjust("-100", 200)
	want("Waypoints taken")
	adjust("-401", 400)
	want("a refusal")

	ef.item(pid, ef.ember, "grant")
	ef.item(pid, ef.ember, "revoke")
	want("a grant and a revoke")
	buy(store.CurrencyWaypoints)
	if code, body := ef.item(pid, ef.frost, "refund"); code != 200 {
		t.Fatalf("refund: %d\n%s", code, body)
	}
	want("a refund", fmt.Sprintf("refunded %d 600, stored 1000", pid))
	if code, _ := ef.item(pid, ef.frost, "refund"); code != 400 {
		t.Errorf("a second refund: %d", code)
	}
	want("a refused refund")
	buy(store.CurrencyDestiny)
	if code, body := ef.item(pid, ef.frost, "refund"); code != 200 {
		t.Fatalf("refund in Destiny: %d\n%s", code, body)
	}
	want("a refund in Destiny")

	ec.Given, ec.Refunded = nil, nil // a server without them
	adjust("5", 200)
}
