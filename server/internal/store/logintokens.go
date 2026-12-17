package store

import (
	"database/sql"
	"time"
)

// The launcher's kept logins (M38, LAUNCH5; schema 16's login_tokens). "Stay logged in" on the launcher's page gives
// the player a token (accounts.IssueToken); the store keeps only its SHA-256, so a copy of the database logs nobody in.
// The rules (lifetime, binding to the account, the comparison) are internal/accounts'; this file only keeps the rows.

// MaxLoginTokens is how many kept logins one account holds at most: a new one beyond it ends the one used longest ago
// (a player with a few PCs keeps them all; a script that issues tokens in a loop can't grow the table).
const MaxLoginTokens = 10

// MaxTokenLabel bounds a kept login's label (Start-Client's name for the PC, shown to nobody but the admin's count).
const MaxTokenLabel = 64

// LoginToken is one kept login of an account.
type LoginToken struct {
	ID       int64
	UserID   int64
	Hash     []byte // SHA-256 of the token
	Created  time.Time
	LastUsed time.Time
	Label    string
}

// AddLoginToken keeps a new login of the account (hash = the token's SHA-256) made at now, and ends the ones beyond
// MaxLoginTokens, used longest ago first. ErrNoAccount if there is no such account.
func (s *Store) AddLoginToken(userID int64, hash []byte, label string, now time.Time) (int64, error) {
	if len(label) > MaxTokenLabel {
		label = label[:MaxTokenLabel]
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM accounts WHERE user_id = ?`, userID).Scan(&n); err != nil {
		return 0, err
	} else if n != 1 {
		return 0, ErrNoAccount
	}
	at := now.UTC().Format(timeFormat)
	res, err := tx.Exec(`INSERT INTO login_tokens (user_id, hash, created, last_used, label) VALUES (?, ?, ?, ?, ?)`,
		userID, hash, at, at, label)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM login_tokens WHERE user_id = ? AND id NOT IN
		(SELECT id FROM login_tokens WHERE user_id = ? ORDER BY last_used DESC, id DESC LIMIT ?)`,
		userID, userID, MaxLoginTokens); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

// LoginTokens returns the account's kept logins, used most recently first.
func (s *Store) LoginTokens(userID int64) ([]LoginToken, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []LoginToken
	err := each(s.db, func(r *sql.Rows) error {
		var t LoginToken
		var created, used string
		if err := r.Scan(&t.ID, &t.UserID, &t.Hash, &created, &used, &t.Label); err != nil {
			return err
		}
		t.Created, _ = parseTime(created)
		t.LastUsed, _ = parseTime(used)
		out = append(out, t)
		return nil
	}, `SELECT id, user_id, hash, created, last_used, label FROM login_tokens WHERE user_id = ? ORDER BY last_used DESC, id DESC`,
		userID)
	return out, err
}

// UseLoginToken notes a login by the kept login id at now (its lifetime counts from there).
func (s *Store) UseLoginToken(id int64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`UPDATE login_tokens SET last_used = ? WHERE id = ?`, now.UTC().Format(timeFormat), id)
	return err
}

// DeleteLoginToken ends one kept login (the launcher's Log out, an expired one). Ending one that is gone is no error.
func (s *Store) DeleteLoginToken(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.Exec(`DELETE FROM login_tokens WHERE id = ?`, id)
	return err
}

// DeleteLoginTokens ends every kept login of the account (the admin page's action, a password change, a status
// change away from active) and returns how many there were.
func (s *Store) DeleteLoginTokens(userID int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return deleteLoginTokens(s.db, userID)
}

func deleteLoginTokens(q querier, userID int64) (int, error) {
	res, err := q.Exec(`DELETE FROM login_tokens WHERE user_id = ?`, userID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// CountLoginTokens is how many kept logins the account holds (the admin page).
func (s *Store) CountLoginTokens(userID int64) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM login_tokens WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

// ChangePassword stores a new password hash chosen by the player or set by the operator (not a re-hash of the same
// password) and ends every kept login of the account in the same transaction: whoever kept a login under the old
// password must type the new one. It returns how many kept logins ended. ErrNoAccount if there is no such account.
func (s *Store) ChangePassword(userID int64, hash string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE accounts SET password = ? WHERE user_id = ?`, hash, userID)
	if err != nil {
		return 0, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return 0, err
	} else if n != 1 {
		return 0, ErrNoAccount
	}
	n, err := deleteLoginTokens(tx, userID)
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}
