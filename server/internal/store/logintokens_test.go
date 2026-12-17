package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// schema15 writes a database of version 15 (the live servers' schema before LAUNCH5) holding one account with a
// password, and returns its path.
func schema15(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied TEXT NOT NULL, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:15] {
		if m.version > 15 {
			t.Fatalf("migration %d among the first 15", m.version)
		}
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO schema_version VALUES (?, '', ?)`, m.version, m.note); err != nil {
			t.Fatal(err)
		}
	}
	tx, _ := db.Begin()
	insertOldAccount(t, tx)
	if _, err := tx.Exec(`UPDATE accounts SET password = 'made-up-hash', public_name = 0, pc = 120 WHERE user_id = ?`, FirstUserID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return path
}

// LAUNCH5: schema 16 is additive. A database of version 15 migrates to it with every account as it was (its password,
// its opt-out, its currency), holds no kept login, and keeps, lists, uses and ends them; a password change or a status
// away from active ends them all, and the account's deletion too.
func TestMigrateFromVersion15(t *testing.T) {
	path := schema15(t)
	s := openT(t, path)
	if want := fmt.Sprintf("1 accounts, schema 15 -> %d", SchemaVersion()); s.Info() != want || SchemaVersion() < 16 {
		t.Errorf("info %q, want %q", s.Info(), want)
	}
	cred, found, err := s.Credentials("old@example.com")
	if err != nil || !found || cred.Hash != "made-up-hash" || cred.Status != StatusActive {
		t.Fatalf("the old account's credentials: %+v %v %v", cred, found, err)
	}
	if a, ok := s.Account(FirstUserID); !ok || !a.HideName || a.PC != 120 {
		t.Fatalf("the old account: %+v %v", a, ok)
	}
	if list, err := s.LoginTokens(FirstUserID); err != nil || len(list) != 0 {
		t.Fatalf("kept logins after the step: %v %v", list, err)
	}

	t0 := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	h1, h2 := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	id1, err := s.AddLoginToken(FirstUserID, h1, "Desk PC", t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddLoginToken(FirstUserID, h2, string(bytes.Repeat([]byte("x"), 100)), t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddLoginToken(FirstUserID+99, h1, "", t0); err != ErrNoAccount {
		t.Errorf("a kept login of no account: %v", err)
	}
	list, err := s.LoginTokens(FirstUserID)
	if err != nil || len(list) != 2 || !bytes.Equal(list[0].Hash, h2) || len(list[0].Label) != MaxTokenLabel ||
		list[1].Label != "Desk PC" || !list[1].Created.Equal(t0) || !list[1].LastUsed.Equal(t0) {
		t.Fatalf("the kept logins: %+v %v", list, err)
	}
	if err := s.UseLoginToken(id1, t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.LoginTokens(FirstUserID); list[0].ID != id1 || !list[0].LastUsed.Equal(t0.Add(2*time.Hour)) ||
		!list[0].Created.Equal(t0) {
		t.Errorf("after a use: %+v", list)
	}
	if sum, _, _ := s.Summary(FirstUserID); sum.Kept != 2 {
		t.Errorf("the admin's count: %d", sum.Kept)
	}
	if err := s.DeleteLoginToken(id1); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountLoginTokens(FirstUserID); n != 1 {
		t.Errorf("after ending one: %d", n)
	}

	// a password change ends them, in one step with the new hash
	if n, err := s.ChangePassword(FirstUserID, "made-up-hash-2"); err != nil || n != 1 {
		t.Errorf("change: %d %v", n, err)
	}
	if c, _, _ := s.Credentials("old@example.com"); c.Hash != "made-up-hash-2" {
		t.Errorf("the new hash: %q", c.Hash)
	}
	if _, err := s.ChangePassword(FirstUserID+99, "x"); err != ErrNoAccount {
		t.Errorf("change of no account: %v", err)
	}
	// SetPassword (a re-hash of the same password, a first password) keeps them
	s.AddLoginToken(FirstUserID, h1, "", t0)
	if err := s.SetPassword(FirstUserID, "made-up-hash-3"); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountLoginTokens(FirstUserID); n != 1 {
		t.Errorf("a re-hash ended the kept logins: %d", n)
	}
	// a status away from active ends them; active again doesn't bring them back
	if err := s.SetStatus(FirstUserID, StatusActive); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountLoginTokens(FirstUserID); n != 1 {
		t.Errorf("active -> active ended them: %d", n)
	}
	if err := s.SetStatus(FirstUserID, StatusDisabled); err != nil {
		t.Fatal(err)
	}
	s.SetStatus(FirstUserID, StatusActive)
	if n, _ := s.CountLoginTokens(FirstUserID); n != 0 {
		t.Errorf("disabled and enabled again: %d kept", n)
	}
	if err := s.SetStatus(FirstUserID+99, StatusDisabled); err != ErrNoAccount {
		t.Errorf("status of no account: %v", err)
	}
	// the admin's End kept logins, then the account's deletion
	s.AddLoginToken(FirstUserID, h1, "", t0)
	s.AddLoginToken(FirstUserID, h2, "", t0)
	if n, err := s.DeleteLoginTokens(FirstUserID); err != nil || n != 2 {
		t.Errorf("end all: %d %v", n, err)
	}
	s.AddLoginToken(FirstUserID, h1, "", t0)
	if err := s.DeleteAccount(FirstUserID); err != nil {
		t.Fatal(err)
	}
	if n, _ := s.CountLoginTokens(FirstUserID); n != 0 {
		t.Errorf("after the deletion: %d kept", n)
	}
}

// An account keeps at most MaxLoginTokens: a new one ends the one used longest ago; a hash is stored once.
func TestLoginTokensCap(t *testing.T) {
	s := openT(t, filepath.Join(t.TempDir(), FileName))
	a, _ := login(t, s, "cap@x", time.Unix(0, 0))
	t0 := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	for i := 0; i < MaxLoginTokens+2; i++ {
		if _, err := s.AddLoginToken(a.UserID, bytes.Repeat([]byte{byte(i + 1)}, 32), fmt.Sprint(i), t0.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.LoginTokens(a.UserID)
	if len(list) != MaxLoginTokens || list[0].Label != fmt.Sprint(MaxLoginTokens+1) || list[len(list)-1].Label != "2" {
		t.Errorf("kept: %d, newest %q, oldest %q", len(list), list[0].Label, list[len(list)-1].Label)
	}
	if _, err := s.AddLoginToken(a.UserID, bytes.Repeat([]byte{5}, 32), "", t0); err == nil {
		t.Error("the same hash twice")
	}
}
