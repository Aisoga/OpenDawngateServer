package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// SITEACCOUNT: a database of version 14 migrates to version 15: its account shows its name (public_name 1), the opt-out
// works at once, reads back with the account and in the admin's summary, and an Update never writes it back.
func TestMigrateFromVersion14(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied TEXT NOT NULL, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:14] {
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO schema_version VALUES (?, '', ?)`, m.version, m.note); err != nil {
			t.Fatal(err)
		}
	}
	tx, _ := db.Begin()
	insertOldAccount(t, tx)
	if _, err := tx.Exec(`UPDATE accounts SET econ_epoch = 2, pc = 300 WHERE user_id = ` + fmt.Sprint(FirstUserID)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s := openT(t, path)
	if want := fmt.Sprintf("1 accounts, schema 14 -> %d", SchemaVersion()); s.Info() != want || SchemaVersion() < 15 {
		t.Errorf("info %q, want %q", s.Info(), want)
	}
	a, ok := s.Account(FirstUserID)
	if !ok || a.HideName || a.EconEpoch != 2 || a.PC != 300 {
		t.Fatalf("the old account: %+v %v", a, ok)
	}
	if hid, err := s.HiddenPersonas(); err != nil || len(hid) != 0 {
		t.Errorf("hidden before: %v %v", hid, err)
	}

	if err := s.SetPublicName(FirstUserID, false); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Account(FirstUserID); !a.HideName {
		t.Error("the opt-out didn't read back")
	}
	hid, err := s.HiddenPersonas()
	if err != nil || len(hid) != 1 || !hid[FirstPersonaID] {
		t.Errorf("hidden: %v %v", hid, err)
	}
	if sum, found, err := s.Summary(FirstUserID); err != nil || !found || !sum.HideName {
		t.Errorf("summary: %+v %v %v", sum, found, err)
	}
	// a game's update that loaded the account before the change doesn't undo it
	if _, err := s.Update(FirstUserID, func(a *Account) { a.HideName = false; a.PC++ }); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Account(FirstUserID); !a.HideName || a.PC != 301 {
		t.Errorf("after an update: %+v", a)
	}
	if err := s.SetPublicName(FirstUserID, true); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Account(FirstUserID); a.HideName {
		t.Error("shown again: still hidden")
	}
	if err := s.SetPublicName(FirstUserID+999, false); err != ErrNoAccount {
		t.Errorf("an unknown account: %v", err)
	}
	// a new account shows its name
	n, _ := login(t, s, "new@x", time.Unix(0, 0))
	if n.HideName {
		t.Error("a new account is hidden")
	}
	// a deleted account that hid its name is a deleted one ("Deleted player"), not a hidden one
	if err := s.SetPublicName(FirstUserID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAccount(FirstUserID); err != nil {
		t.Fatal(err)
	}
	if hid, err := s.HiddenPersonas(); err != nil || len(hid) != 0 {
		t.Errorf("hidden after the deletion: %v %v", hid, err)
	}
}
