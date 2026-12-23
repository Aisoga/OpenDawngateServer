package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// schema17 writes a database of version 17 (the last release's, before ITEMSETS3) with one account that has a perk
// page and a friend, and a match, and returns its path.
func schema17(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), FileName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied TEXT NOT NULL, note TEXT NOT NULL)`)
	for _, m := range migrations {
		if m.version <= 17 {
			exec(m.sql)
			exec(`INSERT INTO schema_version VALUES (?, '', ?)`, m.version, m.note)
		}
	}
	tx, _ := db.Begin()
	insertOldAccount(t, tx)
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE accounts SET password = 'made-up-hash', pc = 120 WHERE user_id = ?`, FirstUserID)
	exec(`INSERT INTO list_members (user_id, list, pos, persona_id, name, added) VALUES (?, 'friends', 0, 77, 'Pal', '2026-01-02T03:04:05Z')`, FirstUserID)
	exec(`INSERT INTO matches (id, game_id, kind, mode, started, ended, mod) VALUES (3, 9, 'pvp', 'pvp', '2026-01-02T03:04:05Z',
		'2026-01-02T03:34:05Z', '{"id":"m","title":"M","version":"v"}')`)
	return path
}

// testSet is a set of the store's tests.
func testSet(shaper string, slot int, name string, items ...string) ItemSet {
	return ItemSet{Shaper: shaper, Slot: slot, Name: name, Groups: []ItemSetGroup{{Name: "Start", Items: append([]string{}, items...)},
		{Name: "Later", Items: []string{}}}}
}

// ITEMSETS3: schema 18 is additive. A database of version 17 migrates to it with its account and match as they were,
// and keeps item sets, also over a restart.
func TestMigrateFromVersion17(t *testing.T) {
	path := schema17(t)
	s := openT(t, path)
	if want := fmt.Sprintf("1 accounts, schema 17 -> %d", SchemaVersion()); s.Info() != want || SchemaVersion() < 18 {
		t.Errorf("info %q, want %q", s.Info(), want)
	}
	a, ok := s.Account(FirstUserID)
	if !ok || a.PC != 120 || len(a.Lists.Friends) != 1 || a.Lists.Friends[0].Name != "Pal" {
		t.Fatalf("the old account: %+v %v", a, ok)
	}
	if c, _, _ := s.Credentials("old@example.com"); c.Hash != "made-up-hash" {
		t.Errorf("the old account's password: %q", c.Hash)
	}
	if m, ok, err := s.Match(3); err != nil || !ok || m.GameID != 9 || m.Mod != `{"id":"m","title":"M","version":"v"}` {
		t.Errorf("the old match: %+v %v %v", m, ok, err)
	}
	if sets, err := s.ItemSets(FirstUserID); err != nil || len(sets) != 0 {
		t.Fatalf("item sets after the step: %v %v", sets, err)
	}
	set := testSet("PC_Alpha", 2, "Mine", "Basic_Life", "Basic_Life")
	if ch, err := s.SaveItemSet(FirstUserID, set); err != nil || !ch {
		t.Fatalf("save: %v %v", ch, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openT(t, path)
	if sets, err := s.ItemSets(FirstUserID); err != nil || !reflect.DeepEqual(sets, []ItemSet{set}) {
		t.Errorf("after a restart: %+v %v", sets, err)
	}
}

// Saving, marking and clearing: the same again writes nothing, a save keeps the mark, one mark per shaper, the mark goes
// with its set, and each account and shaper has its own.
func TestItemSets(t *testing.T) {
	s := openT(t, filepath.Join(t.TempDir(), FileName))
	a, _ := login(t, s, "a@x", time.Unix(0, 0))
	b, _ := login(t, s, "b@x", time.Unix(0, 0))
	id := a.UserID
	writes := func() (n int) { // rows written on the store's connection so far
		t.Helper()
		if err := s.db.QueryRow(`SELECT total_changes()`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	do := func(what string, wantChanged bool, wantErr error) func(bool, error) {
		n := writes()
		return func(changed bool, err error) {
			t.Helper()
			if changed != wantChanged || !errors.Is(err, wantErr) {
				t.Errorf("%s: changed %v, %v", what, changed, err)
			}
			if wrote := writes() > n; wrote != wantChanged {
				t.Errorf("%s: wrote %v, want %v", what, wrote, wantChanged)
			}
		}
	}
	marks := func(want string) {
		t.Helper()
		sets, err := s.ItemSets(id)
		got := ""
		for _, set := range sets {
			got += fmt.Sprintf("%s %d", set.Shaper, set.Slot)
			if set.Marked {
				got += "*"
			}
			got += ", "
		}
		if err != nil || got != want {
			t.Errorf("sets %q, want %q (%v)", got, want, err)
		}
	}
	one, two := testSet("PC_Beta", 1, "One", "Basic_Life"), testSet("PC_Beta", 5, "Two", "Basic_Will")
	do("save", true, nil)(s.SaveItemSet(id, one))
	do("the same again", false, nil)(s.SaveItemSet(id, one))
	do("another slot", true, nil)(s.SaveItemSet(id, two))
	do("another shaper", true, nil)(s.SaveItemSet(id, testSet("PC_Alpha", 3, "Three", "Basic_Life")))
	do("another account", true, nil)(s.SaveItemSet(b.UserID, one))
	marks("PC_Alpha 3, PC_Beta 1, PC_Beta 5, ")

	do("no mark to take", false, nil)(s.MarkItemSet(id, "PC_Beta", 0))
	do("mark", true, nil)(s.MarkItemSet(id, "PC_Beta", 1))
	do("mark again", false, nil)(s.MarkItemSet(id, "PC_Beta", 1))
	do("mark in the other shaper", true, nil)(s.MarkItemSet(id, "PC_Alpha", 3))
	marks("PC_Alpha 3*, PC_Beta 1*, PC_Beta 5, ")
	do("move the mark", true, nil)(s.MarkItemSet(id, "PC_Beta", 5))
	do("mark an empty slot", false, ErrNoItemSet)(s.MarkItemSet(id, "PC_Beta", 2))
	do("mark another account's", false, ErrNoItemSet)(s.MarkItemSet(b.UserID, "PC_Beta", 5))
	marks("PC_Alpha 3*, PC_Beta 1, PC_Beta 5*, ")

	two.Name, two.Groups[0].Items = "Two again", []string{"Basic_Will", "Basic_Will"}
	do("change the marked set", true, nil)(s.SaveItemSet(id, two))
	two.Marked = true
	if sets, err := s.ItemSetsOf(id, "PC_Beta"); err != nil || !reflect.DeepEqual(sets, []ItemSet{one, two}) {
		t.Errorf("sets of the shaper: %+v %v", sets, err)
	}
	do("clear the marked set", true, nil)(s.ClearItemSet(id, "PC_Beta", 5))
	do("clear it again", false, nil)(s.ClearItemSet(id, "PC_Beta", 5))
	do("save it anew", true, nil)(s.SaveItemSet(id, two)) // Marked isn't read: the mark went with the set
	marks("PC_Alpha 3*, PC_Beta 1, PC_Beta 5, ")
	do("take the mark", true, nil)(s.MarkItemSet(id, "PC_Alpha", 0))
	marks("PC_Alpha 3, PC_Beta 1, PC_Beta 5, ")

	for _, slot := range []int{-1, 0, ItemSetSlots + 1} {
		if ch, err := s.SaveItemSet(id, testSet("PC_Beta", slot, "x")); err == nil || ch {
			t.Errorf("slot %d saved", slot)
		}
	}
	do("no such account", false, ErrNoAccount)(s.SaveItemSet(id+99, one))
	if _, err := s.db.Exec(`UPDATE item_sets SET marked = 1 WHERE user_id = ? AND shaper = 'PC_Beta'`, id); err == nil {
		t.Error("two marked sets of one shaper stored")
	}
	if got, ok, err := s.UserOfPersona(a.Personas[0].ID); got != id || !ok || err != nil {
		t.Errorf("the persona's account: %d %v %v", got, ok, err)
	}
	if _, ok, err := s.UserOfPersona(1); ok || err != nil {
		t.Errorf("an unknown persona: %v %v", ok, err)
	}

	// the account's own deletion takes its sets, not the other's, and none come back
	if err := s.DeleteAccount(id); err != nil {
		t.Fatal(err)
	}
	marks("")
	do("a deleted account", false, ErrNoAccount)(s.SaveItemSet(id, one))
	if sets, _ := s.ItemSets(b.UserID); len(sets) != 1 {
		t.Errorf("the other account's sets: %+v", sets)
	}
}
