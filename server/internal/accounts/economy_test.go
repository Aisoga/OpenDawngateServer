package accounts

import (
	"errors"
	"testing"
	"time"

	"dawngate/server/internal/store"
)

// ECON5: the economy's admin actions by account id, each one store transaction with its ledger rows.
func TestEconomyActionsByID(t *testing.T) {
	st := store.New()
	defer st.Close()
	a, _, err := CreateAccount(st, "player1", time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	id := a.UserID
	const skin, ward = uint32(0x10000004), uint32(0x10000F01)
	rows := func() []store.LedgerEntry {
		l, err := st.Ledger(id, 0, 100)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	if _, err := GrantItemByID(st, id, ItemChange{CatalogID: skin, Note: "gift"}); err != nil {
		t.Fatal(err)
	}
	if _, err := GrantItemByID(st, id, ItemChange{CatalogID: skin}); !errors.Is(err, ErrItemHeld) {
		t.Errorf("a second grant: %v", err)
	}
	if l := rows(); len(l) != 1 || l[0].Note != "gift" || l[0].Delta != 1 {
		t.Errorf("grant rows %+v", l)
	}
	// a revoke ends the choices the callback names, not others
	if _, err := st.Update(id, func(a *store.Account) { a.Settings["WARD"], a.Settings["X"] = "1", "2" }); err != nil {
		t.Fatal(err)
	}
	_, res, err := RevokeItemByID(st, id, ItemChange{CatalogID: skin, Choices: func(a store.Account) []string {
		if a.Items[skin] != 0 {
			t.Error("the callback saw the item still held")
		}
		return []string{"WARD", "MISSING"}
	}})
	if err != nil || res.Removed != 1 || len(res.Ended) != 1 || res.Ended[0] != "WARD" {
		t.Errorf("revoke: %+v %v", res, err)
	}
	if _, _, err := RevokeItemByID(st, id, ItemChange{CatalogID: skin}); !errors.Is(err, ErrItemNotHeld) {
		t.Errorf("a second revoke: %v", err)
	}

	// a refund needs a purchase row, pays its price back once
	if _, _, err := RefundItemByID(st, id, ItemChange{CatalogID: ward}); !errors.Is(err, ErrNoPurchase) {
		t.Errorf("no purchase: %v", err)
	}
	if _, err := st.Update(id, func(a *store.Account) {
		a.Items[ward] = 1
		a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerPurchase, Currency: store.CurrencyWaypoints,
			Delta: -400, CatalogID: ward})
	}); err != nil {
		t.Fatal(err)
	}
	_, res, err = RefundItemByID(st, id, ItemChange{CatalogID: ward})
	if err != nil || res.Paid != 400 || res.Balance != int64(a.PC)+400 || res.Currency != store.CurrencyWaypoints {
		t.Errorf("refund: %+v %v", res, err)
	}
	if _, err := GrantItemByID(st, id, ItemChange{CatalogID: ward}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := RefundItemByID(st, id, ItemChange{CatalogID: ward}); !errors.Is(err, ErrRefunded) {
		t.Errorf("a second refund: %v", err)
	}

	// adjustments: never below zero, never past the limit, a reason required
	_, before, after, err := AdjustWaypointsByID(st, id, -int64(a.PC)-400, "to zero")
	if err != nil || after != 0 || before != int64(a.PC)+400 {
		t.Errorf("to zero: %d -> %d, %v", before, after, err)
	}
	if _, _, _, err := AdjustWaypointsByID(st, id, -1, "below"); !errors.Is(err, ErrBelowZero) {
		t.Errorf("below zero: %v", err)
	}
	if _, err := st.Update(id, func(a *store.Account) { a.PC = MaxBalance }); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := AdjustWaypointsByID(st, id, 1, "over"); !errors.Is(err, ErrBalanceLimit) {
		t.Errorf("over the limit: %v", err)
	}
	if _, _, _, err := AdjustWaypointsByID(st, id, 1, ""); err == nil {
		t.Error("no reason taken")
	}
	for _, s := range []string{"0", "x", "1000001", "-1000001", "1.5", ""} {
		if _, err := ParseAdjust(s); err == nil {
			t.Errorf("ParseAdjust(%q) taken", s)
		}
	}
	for s, want := range map[string]int64{"+5": 5, "-7": -7, "1000000": 1000000} {
		if n, err := ParseAdjust(s); err != nil || n != want {
			t.Errorf("ParseAdjust(%q) = %d, %v", s, n, err)
		}
	}

	// an unknown or deleted account
	if _, err := GrantItemByID(st, 1, ItemChange{CatalogID: skin}); err == nil {
		t.Error("an unknown account")
	}
	if _, err := DeleteByID(st, CommandLine, id); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := AdjustWaypointsByID(st, id, 1, "x"); !errors.Is(err, ErrDeleted) {
		t.Errorf("a deleted account: %v", err)
	}
}
