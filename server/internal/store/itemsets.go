package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// The players' own item sets for the in-match shop (M46, ITEMSETS3; schema 18's item_sets): up to ItemSetSlots per
// shaper, at most one of them marked as the one the shop opens with. What a set may hold is internal/blaze's
// (CheckItemSet); this file only keeps the rows. They are no part of Account, which every login and save reads whole.

// ItemSetSlots is how many item sets an account can keep for one shaper (slots 1 to ItemSetSlots).
const ItemSetSlots = 5

// ErrNoItemSet is MarkItemSet's for a slot without a set.
var ErrNoItemSet = errors.New("store: no item set in this slot")

// ItemSet is one saved item set. Shaper and the items are the content's names ("PC_ShadowAssassin", "Basic_Life").
// The JSON is the account's data download's.
type ItemSet struct {
	Shaper string         `json:"shaper"`
	Slot   int            `json:"slot"`
	Name   string         `json:"name"`
	Marked bool           `json:"marked"` // the set the shop opens with
	Groups []ItemSetGroup `json:"groups"`
}

// ItemSetGroup is one heading of an item set with its items in order. In the row a set's groups are a JSON list of these.
type ItemSetGroup struct {
	Name  string   `json:"name"`
	Items []string `json:"items"`
}

// UserOfPersona returns the account a persona belongs to, without reading the account.
func (s *Store) UserOfPersona(personaID int64) (userID int64, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	err = s.db.QueryRow(`SELECT user_id FROM personas WHERE persona_id = ?`, personaID).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return userID, err == nil, err
}

// ItemSets returns the account's item sets, by shaper (the name's bytes) and slot.
func (s *Store) ItemSets(userID int64) ([]ItemSet, error) {
	return s.itemSets(`SELECT shaper, slot, name, marked, "groups" FROM item_sets WHERE user_id = ? ORDER BY shaper, slot`, userID)
}

// ItemSetsOf returns the account's item sets for one shaper, by slot.
func (s *Store) ItemSetsOf(userID int64, shaper string) ([]ItemSet, error) {
	return s.itemSets(`SELECT shaper, slot, name, marked, "groups" FROM item_sets WHERE user_id = ? AND shaper = ? ORDER BY slot`,
		userID, shaper)
}

func (s *Store) itemSets(query string, args ...any) ([]ItemSet, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []ItemSet
	err := each(s.db, func(r *sql.Rows) error {
		var set ItemSet
		var groups string
		if err := r.Scan(&set.Shaper, &set.Slot, &set.Name, &set.Marked, &groups); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(groups), &set.Groups); err != nil {
			return fmt.Errorf("item set %s %d: %v", set.Shaper, set.Slot, err)
		}
		out = append(out, set)
		return nil
	}, query, args...)
	return out, err
}

// SaveItemSet stores the set in its shaper's slot (set.Marked is not read: a new set is unmarked, a stored one keeps
// its mark) and tells whether that changed anything: the same set again writes nothing. ErrNoAccount if there is no
// such account, or a deleted one.
func (s *Store) SaveItemSet(userID int64, set ItemSet) (changed bool, err error) {
	if set.Shaper == "" || set.Slot < 1 || set.Slot > ItemSetSlots {
		return false, fmt.Errorf("store: no item set slot %d", set.Slot)
	}
	groups := make([]ItemSetGroup, len(set.Groups)) // empty lists, never null
	for i, g := range set.Groups {
		groups[i] = ItemSetGroup{Name: g.Name, Items: append([]string{}, g.Items...)}
	}
	text, err := json.Marshal(groups)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM accounts WHERE user_id = ? AND status != ?`, userID,
		int(StatusDeleted)).Scan(&n); err != nil {
		return false, err
	} else if n != 1 {
		return false, ErrNoAccount
	}
	res, err := tx.Exec(`INSERT INTO item_sets (user_id, shaper, slot, name, "groups") VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (user_id, shaper, slot) DO UPDATE SET name = excluded.name, "groups" = excluded."groups"
		WHERE name != excluded.name OR "groups" != excluded."groups"`, userID, set.Shaper, set.Slot, set.Name, string(text))
	return commitChanged(tx, res, err)
}

// ClearItemSet deletes the set in the shaper's slot, its mark with it, and tells whether there was one.
func (s *Store) ClearItemSet(userID int64, shaper string, slot int) (changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM item_sets WHERE user_id = ? AND shaper = ? AND slot = ?`, userID, shaper, slot)
	return commitChanged(tx, res, err)
}

// MarkItemSet marks the set in the shaper's slot as the one the shop opens with, in place of the one marked before
// (slot 0: none), and tells whether that changed anything. ErrNoItemSet, and nothing changed, for an empty slot.
func (s *Store) MarkItemSet(userID int64, shaper string, slot int) (changed bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if slot != 0 {
		var marked bool
		err := tx.QueryRow(`SELECT marked FROM item_sets WHERE user_id = ? AND shaper = ? AND slot = ?`, userID, shaper,
			slot).Scan(&marked)
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrNoItemSet
		}
		if err != nil || marked {
			return false, err
		}
	}
	// the old mark first: item_sets_marked allows one
	res, err := tx.Exec(`UPDATE item_sets SET marked = 0 WHERE user_id = ? AND shaper = ? AND marked = 1`, userID, shaper)
	if err == nil && slot != 0 {
		res, err = tx.Exec(`UPDATE item_sets SET marked = 1 WHERE user_id = ? AND shaper = ? AND slot = ?`, userID, shaper, slot)
	}
	return commitChanged(tx, res, err)
}

// commitChanged commits a statement's transaction when it changed a row, and tells whether it did.
func commitChanged(tx *sql.Tx, res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
