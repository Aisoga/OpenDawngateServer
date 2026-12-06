package accounts

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"dawngate/server/internal/store"
)

// The skin economy's admin actions by account id (M36, ECON5): grant, revoke and refund a cosmetic, adjust an account's
// Waypoints. Each is one store transaction that changes the account and writes its ledger rows (store.Account.NewLedger:
// kind admin, or refund). Which items may be granted or revoked (a default or withheld item can't be granted, an item
// owned only by rule can't be revoked) is the admin page's check, which knows the server's economy; here only the
// account's own rows count.

// The refusals of the economy's admin actions (wrapped with the account and the item).
var (
	ErrItemHeld     = errors.New("it already holds the item")
	ErrItemNotHeld  = errors.New("it doesn't hold the item")
	ErrNoPurchase   = errors.New("it never bought the item: nothing to refund")
	ErrRefunded     = errors.New("its last purchase of the item was refunded already")
	ErrBelowZero    = errors.New("the balance can't go below zero")
	ErrBalanceLimit = errors.New("the balance would pass the limit")
)

// MaxAdjust is the largest Waypoints adjustment at once (either way).
const MaxAdjust = 1_000_000

// MaxBalance is the largest Waypoints balance an adjustment may leave (the client's TDF field is an int32).
const MaxBalance = math.MaxInt32

// ItemChange is a grant, revoke or refund of one item.
type ItemChange struct {
	CatalogID uint32
	Note      string // the ledger rows' note (who and why)
	// Choices are the saved choices (user settings) to end after a revoke or refund: called inside the store
	// transaction with the account as the change leaves it; nil = none.
	Choices func(a store.Account) []string
}

// ItemResult is what a revoke or refund changed.
type ItemResult struct {
	Removed  uint32   // the count removed from the inventory
	Ended    []string // the saved choices ended
	Paid     int64    // a refund: what was paid back
	Currency store.Currency
	Purchase store.LedgerEntry // a refund: the purchase row paid back
	Balance  int64             // a refund: the balance of Currency afterwards
}

// activeByID is the account for an economy action: it must exist and not be deleted.
func activeByID(st *store.Store, id int64) (store.Credentials, error) {
	c, err := byID(st, id)
	if err == nil && c.Status == store.StatusDeleted {
		err = ErrDeleted
	}
	return c, err
}

// GrantItemByID puts the item into the account's inventory (count 1) with a ledger row admin (currency item, +1).
// Refused: the account holds it already (ErrItemHeld), an unknown or deleted account.
func GrantItemByID(st *store.Store, id int64, ch ItemChange) (store.Credentials, error) {
	c, err := activeByID(st, id)
	if err != nil {
		return c, err
	}
	var refused error
	_, err = st.Update(id, func(a *store.Account) {
		if a.Items[ch.CatalogID] > 0 {
			refused = ErrItemHeld
			return
		}
		a.Items[ch.CatalogID] = 1
		a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerAdmin, Currency: store.CurrencyItem, Delta: 1,
			CatalogID: ch.CatalogID, Note: ch.Note})
	})
	if err == nil {
		err = refused
	}
	return c, err
}

// RevokeItemByID takes the item out of the account's inventory with a ledger row admin (currency item, minus the count)
// and ends the saved choices ch.Choices names. Refused: the account doesn't hold it (ErrItemNotHeld), an unknown or
// deleted account.
func RevokeItemByID(st *store.Store, id int64, ch ItemChange) (store.Credentials, ItemResult, error) {
	return takeItem(st, id, ch, nil)
}

// RefundItemByID is a revoke that also pays back what the account paid for the item: the price of its newest purchase
// row (store.LastPurchase), in that row's currency, as two ledger rows refund (the item, minus the count; the currency,
// plus the price, ref store.RefundRef: once per purchase), all in one transaction. Refused: no purchase row
// (ErrNoPurchase), that purchase refunded before (ErrRefunded), the account doesn't hold the item (ErrItemNotHeld).
func RefundItemByID(st *store.Store, id int64, ch ItemChange) (store.Credentials, ItemResult, error) {
	c, err := activeByID(st, id)
	if err != nil {
		return c, ItemResult{}, err
	}
	p, found, err := st.LastPurchase(id, ch.CatalogID)
	if err != nil {
		return c, ItemResult{}, err
	}
	if !found || p.Delta >= 0 || (p.Currency != store.CurrencyWaypoints && p.Currency != store.CurrencyDestiny) {
		return c, ItemResult{}, ErrNoPurchase
	}
	if done, err := st.LedgerHas(id, store.LedgerRefund, store.RefundRef(p.ID)); err != nil {
		return c, ItemResult{}, err
	} else if done {
		return c, ItemResult{}, ErrRefunded
	}
	return takeItem(st, id, ch, &p)
}

func takeItem(st *store.Store, id int64, ch ItemChange, p *store.LedgerEntry) (store.Credentials, ItemResult, error) {
	c, err := activeByID(st, id)
	if err != nil {
		return c, ItemResult{}, err
	}
	var res ItemResult
	var refused error
	got, err := st.Update(id, func(a *store.Account) {
		res = ItemResult{}
		n := a.Items[ch.CatalogID]
		if n == 0 {
			refused = ErrItemNotHeld
			return
		}
		kind := store.LedgerAdmin
		if p != nil {
			kind = store.LedgerRefund
		}
		delete(a.Items, ch.CatalogID)
		res.Removed = n
		a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: kind, Currency: store.CurrencyItem, Delta: -int64(n),
			CatalogID: ch.CatalogID, Note: ch.Note})
		if p != nil {
			res.Paid, res.Currency, res.Purchase = -p.Delta, p.Currency, *p
			bal := &a.PC
			if p.Currency == store.CurrencyDestiny {
				bal = &a.EC
			}
			if int64(*bal)+res.Paid > math.MaxUint32 {
				refused = ErrBalanceLimit
				a.Items[ch.CatalogID] = n
				a.NewLedger = a.NewLedger[:len(a.NewLedger)-1]
				return
			}
			*bal += uint32(res.Paid)
			a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerRefund, Currency: p.Currency, Delta: res.Paid,
				CatalogID: ch.CatalogID, Ref: store.RefundRef(p.ID), Note: ch.Note})
		}
		if ch.Choices != nil {
			for _, k := range ch.Choices(*a) {
				if _, ok := a.Settings[k]; ok {
					delete(a.Settings, k)
					res.Ended = append(res.Ended, k)
				}
			}
		}
	})
	if errors.Is(err, store.ErrLedgerDone) {
		return c, ItemResult{}, ErrRefunded
	}
	if err == nil {
		err = refused
	}
	if err == nil && p != nil {
		res.Balance = int64(got.PC)
		if p.Currency == store.CurrencyDestiny {
			res.Balance = int64(got.EC)
		}
	}
	return c, res, err
}

// ParseAdjust reads a Waypoints adjustment: a whole number with an optional sign, not zero, at most MaxAdjust either
// way.
func ParseAdjust(s string) (int64, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n == 0 || n > MaxAdjust || n < -MaxAdjust {
		return 0, fmt.Errorf("an amount is a whole number from -%d to +%d, not 0", MaxAdjust, MaxAdjust)
	}
	return n, nil
}

// AdjustWaypointsByID adds delta (negative: takes) to the account's Waypoints with a ledger row admin whose note is
// the reason, in the same transaction. Refused: the balance would go below zero (ErrBelowZero) or past MaxBalance
// (ErrBalanceLimit), an empty reason, an unknown or deleted account. It returns the balances before and after.
func AdjustWaypointsByID(st *store.Store, id int64, delta int64, reason string) (c store.Credentials, before, after int64, err error) {
	if reason == "" {
		return c, 0, 0, errors.New("a reason is required")
	}
	if c, err = activeByID(st, id); err != nil {
		return c, 0, 0, err
	}
	var refused error
	got, err := st.Update(id, func(a *store.Account) {
		before = int64(a.PC)
		switch next := before + delta; {
		case next < 0:
			refused = fmt.Errorf("%w (it has %d Waypoints)", ErrBelowZero, before)
		case next > MaxBalance:
			refused = fmt.Errorf("%w %d", ErrBalanceLimit, MaxBalance)
		default:
			a.PC = uint32(next)
			a.NewLedger = append(a.NewLedger, store.LedgerEntry{Kind: store.LedgerAdmin, Currency: store.CurrencyWaypoints,
				Delta: delta, Note: reason})
		}
	})
	if err == nil {
		err = refused
	}
	return c, before, int64(got.PC), err
}
