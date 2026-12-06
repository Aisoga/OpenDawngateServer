package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// The admin page's refund (M36, ECON5): a refund pays back what the account paid for an item, which is the price of its
// purchase row in the ledger, not today's price. The refund's own row carries the ref RefundRef(purchase row), so a
// purchase is paid back at most once (the index ledger_once; a second refund fails with ErrLedgerDone).

// RefundRef is the ref of the refund row that pays back the purchase row with this id.
func RefundRef(purchaseID int64) string { return fmt.Sprintf("purchase %d", purchaseID) }

// LastPurchase is the account's newest purchase row of this item (found false: the account never bought it). Its
// Delta is minus what was paid, in its Currency.
func (s *Store) LastPurchase(userID int64, catalogID uint32) (LedgerEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var e LedgerEntry
	var at string
	var catalog int64
	var ref sql.NullString
	err := s.db.QueryRow(`SELECT id, time, user_id, kind, currency, delta, balance, catalog_id, ref, note FROM ledger
		WHERE user_id = ? AND kind = ? AND catalog_id = ? ORDER BY id DESC LIMIT 1`, userID, string(LedgerPurchase),
		int64(catalogID)).Scan(&e.ID, &at, &e.UserID, &e.Kind, &e.Currency, &e.Delta, &e.Balance, &catalog, &ref, &e.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return LedgerEntry{}, false, nil
	}
	if err != nil {
		return LedgerEntry{}, false, err
	}
	t, err := parseTime(at)
	if err != nil {
		return LedgerEntry{}, false, fmt.Errorf("ledger row %d: %v", e.ID, err)
	}
	e.Time, e.CatalogID, e.Ref = t, uint32(catalog), ref.String
	return e, true, nil
}
