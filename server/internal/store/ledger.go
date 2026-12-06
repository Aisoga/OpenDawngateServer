package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// This file holds the skin economy's ledger (M36, ECON3; schema 14): one row per change of an account's Waypoints,
// Destiny or a cosmetic it holds, written in the same transaction as the change and read newest first by the admin
// page (ECON5). The client never sees it.
//
// Writing: a fn of Update (UpdateGroup, UpdatePair, UpdateMany) changes the account and appends the rows that record
// the change to a.NewLedger; save writes them after the account's own row, in the same transaction. The store fills in
// UserID, Time (when zero) and Balance; the caller sets Kind, Currency, Delta, CatalogID, Ref and Note.
//
// Once only: a row with a Ref (a game's grant: ref = the game; a reset: ref = its epoch) is unique per account and
// kind (the index ledger_once). A second one makes the whole update fail with ErrLedgerDone: nothing of it is stored
// (also not the other accounts of an UpdateGroup), and the caller treats the change as done before. So everything a
// path must do once (the balance, the items, the history of a game) goes into the one update with the keyed row; work
// that may be repeated (a log line) is the caller's after the update. A row without a Ref (a purchase, an admin's
// change, a reset's removed item) is never refused for being a duplicate.

// LedgerKind is what caused a ledger row.
type LedgerKind string

// The ledger's kinds (R4.D7).
const (
	LedgerStart    LedgerKind = "start"    // the new account's start balance (ECON4)
	LedgerReward   LedgerKind = "reward"   // a game's income (ECON4; Ref = the game)
	LedgerPurchase LedgerKind = "purchase" // a cosmetic bought (ECON2): the debit, and the item
	LedgerAdmin    LedgerKind = "admin"    // an admin's grant, revoke or adjustment (ECON5; Note = the reason)
	LedgerReset    LedgerKind = "reset"    // the economy reset (ECON7): a removed item, the gift (Ref = the epoch)
	LedgerRefund   LedgerKind = "refund"   // a purchase paid back (ECON5)
)

// Currency is what a ledger row's Delta and Balance count.
type Currency string

// The ledger's currencies: an account's Waypoints (Account.PC), its Destiny (Account.EC), or the count of one item it
// holds (Account.Items[CatalogID]; a cosmetic granted, bought, removed or refunded).
const (
	CurrencyWaypoints Currency = "waypoints"
	CurrencyDestiny   Currency = "destiny"
	CurrencyItem      Currency = "item"
)

// LedgerEntry is one row of the ledger.
type LedgerEntry struct {
	ID        int64 // the store's, ascending in the order the rows were written
	Time      time.Time
	UserID    int64 // the account (set by the store from the account the row is written with)
	Kind      LedgerKind
	Currency  Currency
	Delta     int64  // the change (negative: a debit, an item removed)
	Balance   int64  // the account's balance of Currency after this row (set by the store)
	CatalogID uint32 // the item bought, granted, removed or refunded (0 = none; required for CurrencyItem)
	Ref       string // the key of a change that must happen once per account and kind ("" = none)
	Note      string // free text: an admin's reason, the offer id
}

// ErrLedgerDone is the error (wrapped) of an update whose ledger rows carry a Ref the account's ledger already has for
// that kind: the change was made before, and nothing of this update is stored.
var ErrLedgerDone = errors.New("store: already done (the ledger has this change)")

func validKind(k LedgerKind) bool {
	switch k {
	case LedgerStart, LedgerReward, LedgerPurchase, LedgerAdmin, LedgerReset, LedgerRefund:
		return true
	}
	return false
}

// balanceOf is the account's balance of a row's currency as it stands.
func balanceOf(a *Account, e *LedgerEntry) (int64, error) {
	switch e.Currency {
	case CurrencyWaypoints:
		return int64(a.PC), nil
	case CurrencyDestiny:
		return int64(a.EC), nil
	case CurrencyItem:
		if e.CatalogID == 0 {
			return 0, errors.New("an item row without a catalogID")
		}
		return int64(a.Items[e.CatalogID]), nil
	}
	return 0, fmt.Errorf("unknown currency %q", e.Currency)
}

// writeLedger writes a.NewLedger (save; in its transaction). A row's Balance is the account's balance after the row:
// the balance after the change, less the deltas of the later rows of the same currency (and item) in this change.
func writeLedger(q querier, a *Account) error {
	if len(a.NewLedger) == 0 {
		return nil
	}
	type key struct {
		c  Currency
		id uint32
	}
	later := map[key]int64{} // the deltas of the rows after the current one
	balances := make([]int64, len(a.NewLedger))
	for i := len(a.NewLedger) - 1; i >= 0; i-- {
		e := &a.NewLedger[i]
		if !validKind(e.Kind) {
			return fmt.Errorf("ledger: unknown kind %q", e.Kind)
		}
		b, err := balanceOf(a, e)
		if err != nil {
			return fmt.Errorf("ledger: %v", err)
		}
		k := key{e.Currency, e.CatalogID}
		if e.Currency != CurrencyItem {
			k.id = 0
		}
		balances[i] = b - later[k]
		later[k] += e.Delta
	}
	now := time.Now()
	for i := range a.NewLedger {
		e := &a.NewLedger[i]
		e.UserID, e.Balance = a.UserID, balances[i]
		if e.Time.IsZero() {
			e.Time = now
		}
		var ref any
		if e.Ref != "" {
			ref = e.Ref
		}
		res, err := q.Exec(`INSERT INTO ledger (time, user_id, kind, currency, delta, balance, catalog_id, ref, note)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, e.Time.UTC().Format(timeFormat), e.UserID, string(e.Kind),
			string(e.Currency), e.Delta, e.Balance, int64(e.CatalogID), ref, e.Note)
		if err != nil {
			if e.Ref != "" && strings.Contains(err.Error(), "UNIQUE") {
				return fmt.Errorf("%w: account %d, %s %q", ErrLedgerDone, e.UserID, e.Kind, e.Ref)
			}
			return fmt.Errorf("ledger: %v", err)
		}
		if e.ID, err = res.LastInsertId(); err != nil {
			return err
		}
	}
	return nil
}

// Ledger returns an account's ledger rows newest first: at most limit (1..MaxMatchPage; 0 or less = 20), older than the
// row before (0 = from the newest). A page shorter than limit is the last. An unknown account has none.
func (s *Store) Ledger(userID int64, before int64, limit int) ([]LedgerEntry, error) {
	before, limit = page(before, limit)
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []LedgerEntry
	err := each(s.db, func(r *sql.Rows) error {
		var e LedgerEntry
		var at string
		var catalog int64
		var ref sql.NullString
		if err := r.Scan(&e.ID, &at, &e.UserID, &e.Kind, &e.Currency, &e.Delta, &e.Balance, &catalog, &ref,
			&e.Note); err != nil {
			return err
		}
		t, err := parseTime(at)
		if err != nil {
			return fmt.Errorf("ledger row %d: %v", e.ID, err)
		}
		e.Time, e.CatalogID, e.Ref = t, uint32(catalog), ref.String
		out = append(out, e)
		return nil
	}, `SELECT id, time, user_id, kind, currency, delta, balance, catalog_id, ref, note FROM ledger
		WHERE user_id = ? AND id < ? ORDER BY id DESC LIMIT ?`, userID, before, limit)
	return out, err
}

// LedgerDaySum is the sum of an account's ledger deltas of one kind and currency on one UTC day (day "2006-01-02"):
// the Waypoints income's daily cap (ECON4) reads the day's reward rows. The rows' times are stored in UTC.
func (s *Store) LedgerDaySum(userID int64, kind LedgerKind, c Currency, day string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sum int64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(delta), 0) FROM ledger WHERE user_id = ? AND kind = ? AND currency = ?
		AND substr(time, 1, 10) = ?`, userID, string(kind), string(c), day).Scan(&sum)
	return sum, err
}

// LedgerHas reports whether the account's ledger has a row of this kind with this ref (a game's grant, a reset): a
// path can skip work it would otherwise do before the update that ErrLedgerDone would refuse anyway.
func (s *Store) LedgerHas(userID int64, kind LedgerKind, ref string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var one int
	err := s.db.QueryRow(`SELECT 1 FROM ledger WHERE user_id = ? AND kind = ? AND ref = ?`, userID, string(kind),
		ref).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
