package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

var ledgerT0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// M36 (ECON3): a database of version 13 with accounts, items and matches migrates to version 14: its data stays, the
// account has no reset yet (epoch 0) and an empty ledger, the old seats have no earnings recorded; the new columns and
// the ledger work at once.
func TestMigrateFromVersion13(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_version (version INTEGER PRIMARY KEY, applied TEXT NOT NULL, note TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:13] {
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO schema_version VALUES (?, '', ?)`, m.version, m.note); err != nil {
			t.Fatal(err)
		}
	}
	tx, _ := db.Begin()
	insertOldAccount(t, tx)
	for _, q := range []string{
		`UPDATE accounts SET pc = 500, ec = 1200, granted = 1 WHERE user_id = ` + fmt.Sprint(FirstUserID),
		`INSERT INTO items (user_id, catalog_id, count) VALUES (` + fmt.Sprint(FirstUserID) + `, 4242, 1), (` +
			fmt.Sprint(FirstUserID) + `, 77, 3)`,
		`INSERT INTO matches (id, game_id, kind, mode, level, winner, reason, started, ended, duration_ms) VALUES
			(1, 7, 'pvp', 'pvp', 'MM_Map_v3', 1, 'guardian', '2026-11-16T10:00:00Z', '2026-11-16T10:20:00Z', 1200000),
			(2, 8, 'pvp', 'pvp', 'MM_Map_v3', 2, 'guardian', '2026-11-16T11:00:00Z', '2026-11-16T11:20:00Z', 1200000)`,
		`INSERT INTO match_seats (match_id, seat, team, persona_id, user_id, won) VALUES (1, 0, 1, ` +
			fmt.Sprint(FirstPersonaID) + `, ` + fmt.Sprint(FirstUserID) + `, 1)`,
		`INSERT INTO match_seats (match_id, seat, team, bot) VALUES (1, 5, 2, 1)`,
		`INSERT INTO match_seats (match_id, seat, team, persona_id, user_id, left_match) VALUES (2, 0, 1, ` +
			fmt.Sprint(FirstPersonaID) + `, ` + fmt.Sprint(FirstUserID) + `, 1)`,
	} {
		if _, err := tx.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s := openT(t, path)
	if want := fmt.Sprintf("1 accounts, schema 13 -> %d", SchemaVersion()); s.Info() != want || SchemaVersion() < 14 {
		t.Errorf("info %q, want %q", s.Info(), want)
	}
	a, ok := s.Account(FirstUserID)
	if !ok || a.PC != 500 || a.EC != 1200 || !a.Granted || a.Items[4242] != 1 || a.Items[77] != 3 || a.EconEpoch != 0 ||
		a.NewLedger != nil {
		t.Fatalf("the old account: %+v %v", a, ok)
	}
	if rows, err := s.Ledger(FirstUserID, 0, 0); err != nil || len(rows) != 0 {
		t.Errorf("the old account's ledger: %+v %v", rows, err)
	}
	m, found, err := s.Match(1)
	if err != nil || !found || len(m.Seats) != 2 || m.Seats[0].Earned != nil || m.Seats[1].Earned != nil {
		t.Fatalf("the old match: %+v %v %v", m, found, err)
	}
	if n, err := s.FinishedGames(FirstUserID); err != nil || n != 1 { // match 2 was left
		t.Errorf("FinishedGames %d %v, want 1", n, err)
	}

	// the new parts at once: a reset with its keyed gift row, the epoch, a seat's earnings
	a, err = s.Update(FirstUserID, func(a *Account) {
		delete(a.Items, 4242)
		a.PC += 1530
		a.EconEpoch = 1
		a.NewLedger = append(a.NewLedger,
			LedgerEntry{Kind: LedgerReset, Currency: CurrencyItem, Delta: -1, CatalogID: 4242, Time: ledgerT0},
			LedgerEntry{Kind: LedgerReset, Currency: CurrencyWaypoints, Delta: 1530, Ref: "epoch:1", Note: "gift",
				Time: ledgerT0})
	})
	if err != nil || a.EconEpoch != 1 || a.NewLedger[0].ID == 0 || a.NewLedger[1].Balance != 2030 {
		t.Fatalf("the reset: %+v %v", a, err)
	}
	if again, _ := s.Account(FirstUserID); again.EconEpoch != 1 || again.PC != 2030 || again.Items[4242] != 0 {
		t.Errorf("read back: %+v", again)
	}
	if err := s.SetSeatEarned(1, FirstUserID, SeatEarned{Destiny: 90, Waypoints: 62}); err != nil {
		t.Fatal(err)
	}
	if m, _, _ := s.Match(1); m.Seats[0].Earned == nil || *m.Seats[0].Earned != (SeatEarned{90, 62}) {
		t.Errorf("the old seat's earnings: %+v", m.Seats[0])
	}
}

// a ledgered update: the rows are written with the change, each with the balance after it (two rows of one currency
// in one change: the first row's balance is before the second's delta), and come back in the returned copy
func TestLedgerWrittenWithTheUpdate(t *testing.T) {
	s := New()
	a, _ := login(t, s, "buyer@example.com", ledgerT0)
	got, err := s.Update(a.UserID, func(a *Account) {
		a.PC += 100
		a.PC -= 40
		a.Items[9001] = 1
		a.NewLedger = append(a.NewLedger,
			LedgerEntry{Kind: LedgerStart, Currency: CurrencyWaypoints, Delta: 100},
			LedgerEntry{Kind: LedgerPurchase, Currency: CurrencyWaypoints, Delta: -40, CatalogID: 9001, Note: "offer 12"},
			LedgerEntry{Kind: LedgerPurchase, Currency: CurrencyItem, Delta: 1, CatalogID: 9001})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.PC != 60 || len(got.NewLedger) != 3 {
		t.Fatalf("returned %+v", got)
	}
	for i, want := range []int64{100, 60, 1} {
		e := got.NewLedger[i]
		if e.Balance != want || e.ID == 0 || e.UserID != a.UserID || e.Time.IsZero() {
			t.Errorf("row %d: %+v, want balance %d", i, e, want)
		}
	}
	rows, err := s.Ledger(a.UserID, 0, 10)
	if err != nil || len(rows) != 3 {
		t.Fatalf("Ledger %+v %v", rows, err)
	}
	if rows[0].Currency != CurrencyItem || rows[1].Note != "offer 12" || rows[1].CatalogID != 9001 ||
		rows[2].Kind != LedgerStart || rows[2].Ref != "" || !rows[2].Time.Equal(got.NewLedger[0].Time) {
		t.Errorf("newest first: %+v", rows)
	}
	if again, _ := s.Account(a.UserID); again.NewLedger != nil {
		t.Errorf("a loaded account carries rows: %+v", again.NewLedger)
	}
	// an update without rows writes none
	if _, err := s.Update(a.UserID, func(a *Account) { a.XP++ }); err != nil {
		t.Fatal(err)
	}
	if rows, _ := s.Ledger(a.UserID, 0, 10); len(rows) != 3 {
		t.Errorf("rows after a plain update: %d", len(rows))
	}
}

// the unique index: a keyed row (a game's grant, a reset) is written once per account and kind; a second one refuses
// its whole update (ErrLedgerDone, nothing stored), rows without a key are never refused, and LedgerHas sees the key
func TestLedgerOnce(t *testing.T) {
	s := New()
	a, _ := login(t, s, "one@example.com", ledgerT0)
	b, _ := login(t, s, "two@example.com", ledgerT0)
	grant := func(id int64, kind LedgerKind, ref string) (Account, error) {
		return s.Update(id, func(a *Account) {
			a.PC += 50
			a.XP += 10
			a.NewLedger = append(a.NewLedger, LedgerEntry{Kind: kind, Currency: CurrencyWaypoints, Delta: 50, Ref: ref})
		})
	}
	if _, err := grant(a.UserID, LedgerReward, "match:7"); err != nil {
		t.Fatal(err)
	}
	if has, err := s.LedgerHas(a.UserID, LedgerReward, "match:7"); err != nil || !has {
		t.Errorf("LedgerHas %v %v", has, err)
	}
	if has, _ := s.LedgerHas(a.UserID, LedgerReward, "match:8"); has {
		t.Error("LedgerHas of another game")
	}
	_, err := grant(a.UserID, LedgerReward, "match:7")
	if !errors.Is(err, ErrLedgerDone) {
		t.Fatalf("the second grant: %v", err)
	}
	if got, _ := s.Account(a.UserID); got.PC != 50 || got.XP != 10 {
		t.Errorf("the refused update was stored: PC %d XP %d", got.PC, got.XP)
	}
	// the same ref for another account, another kind, and rows without a ref twice: all written
	for _, c := range []struct {
		id   int64
		kind LedgerKind
		ref  string
	}{{b.UserID, LedgerReward, "match:7"}, {a.UserID, LedgerAdmin, "match:7"}, {a.UserID, LedgerAdmin, ""},
		{a.UserID, LedgerAdmin, ""}} {
		if _, err := grant(c.id, c.kind, c.ref); err != nil {
			t.Errorf("%+v: %v", c, err)
		}
	}
	if rows, _ := s.Ledger(a.UserID, 0, 0); len(rows) != 4 {
		t.Errorf("account a's rows: %+v", rows)
	}
	// two rows with one key in one update: refused as well
	_, err = s.Update(b.UserID, func(a *Account) {
		a.PC += 2
		a.NewLedger = append(a.NewLedger, LedgerEntry{Kind: LedgerReset, Currency: CurrencyWaypoints, Delta: 1, Ref: "epoch:1"},
			LedgerEntry{Kind: LedgerReset, Currency: CurrencyWaypoints, Delta: 1, Ref: "epoch:1"})
	})
	if !errors.Is(err, ErrLedgerDone) {
		t.Errorf("one key twice in one update: %v", err)
	}
	// the index itself, under the store: a raw duplicate insert fails
	if _, err := s.db.Exec(`INSERT INTO ledger (time, user_id, kind, currency, delta, balance, ref) VALUES ('', ?, 'reward',
		'waypoints', 1, 1, 'match:7')`, a.UserID); err == nil {
		t.Error("the unique index let a duplicate in")
	}
	if _, err := s.db.Exec(`INSERT INTO ledger (time, user_id, kind, currency, delta, balance) VALUES ('', ?, 'reward',
		'waypoints', 1, 1), ('', ?, 'reward', 'waypoints', 1, 1)`, a.UserID, a.UserID); err != nil {
		t.Errorf("rows without a ref: %v", err)
	}
}

// a ledger row rolls back with its account's change: a failing row (unknown kind, currency, an item row without an
// item) stores neither the change nor the rows before it; a refused row in a group stores nothing of the group
func TestLedgerRollsBackWithTheAccount(t *testing.T) {
	s := New()
	a, _ := login(t, s, "one@example.com", ledgerT0)
	b, _ := login(t, s, "two@example.com", ledgerT0)
	for _, bad := range []LedgerEntry{
		{Kind: "gift", Currency: CurrencyWaypoints, Delta: 5},
		{Kind: LedgerAdmin, Currency: "gold", Delta: 5},
		{Kind: LedgerAdmin, Currency: CurrencyItem, Delta: 1},
	} {
		_, err := s.Update(a.UserID, func(a *Account) {
			a.PC += 5
			a.Items[31] = 1
			a.NewLedger = append(a.NewLedger, LedgerEntry{Kind: LedgerAdmin, Currency: CurrencyWaypoints, Delta: 5}, bad)
		})
		if err == nil || errors.Is(err, ErrLedgerDone) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if got, _ := s.Account(a.UserID); got.PC != 0 || got.Items[31] != 0 {
		t.Errorf("a failed update was stored: %+v", got)
	}
	if rows, _ := s.Ledger(a.UserID, 0, 0); len(rows) != 0 {
		t.Errorf("rows of failed updates: %+v", rows)
	}

	// a game's grant for two accounts in one group, run twice: the second run stores nothing for either
	reward := func(as []*Account) {
		for _, a := range as {
			a.PC += 60
			a.EC += 90
			a.NewLedger = append(a.NewLedger, LedgerEntry{Kind: LedgerReward, Currency: CurrencyWaypoints, Delta: 60,
				Ref: "match:1"})
		}
	}
	if _, err := s.UpdateGroup([]int64{a.UserID, b.UserID}, reward); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateGroup([]int64{b.UserID, a.UserID}, reward); !errors.Is(err, ErrLedgerDone) {
		t.Fatalf("the second grant: %v", err)
	}
	for _, id := range []int64{a.UserID, b.UserID} {
		got, _ := s.Account(id)
		rows, _ := s.Ledger(id, 0, 0)
		if got.PC != 60 || got.EC != 90 || len(rows) != 1 || rows[0].Balance != 60 {
			t.Errorf("account %d after the double grant: PC %d EC %d rows %+v", id, got.PC, got.EC, rows)
		}
	}
	// UpdatePair: one change refused, the other account's change not stored either
	_, _, err := s.UpdatePair(a.UserID, b.UserID, func(x, y *Account) {
		x.PC += 1
		y.PC += 1
		y.NewLedger = append(y.NewLedger, LedgerEntry{Kind: LedgerReward, Currency: CurrencyWaypoints, Delta: 1, Ref: "match:1"})
	})
	if !errors.Is(err, ErrLedgerDone) {
		t.Errorf("UpdatePair: %v", err)
	}
	if got, _ := s.Account(a.UserID); got.PC != 60 {
		t.Errorf("UpdatePair stored account a: %d", got.PC)
	}
}

// the rows go with the account: DeleteAccount removes them (as the inventory), and the foreign key removes them with
// the account's row
func TestLedgerGoesWithTheAccount(t *testing.T) {
	s := New()
	a, _ := login(t, s, "gone@example.com", ledgerT0)
	b, _ := login(t, s, "purged@example.com", ledgerT0)
	c, _ := login(t, s, "stays@example.com", ledgerT0)
	for _, id := range []int64{a.UserID, b.UserID, c.UserID} {
		if _, err := s.Update(id, func(a *Account) {
			a.PC = 100
			a.NewLedger = append(a.NewLedger, LedgerEntry{Kind: LedgerStart, Currency: CurrencyWaypoints, Delta: 100,
				Ref: "start"})
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DeleteAccount(a.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM accounts WHERE user_id = ?`, b.UserID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM ledger`).Scan(&n); err != nil || n != 1 {
		t.Errorf("ledger rows left: %d %v, want only account c's", n, err)
	}
	if rows, _ := s.Ledger(c.UserID, 0, 0); len(rows) != 1 {
		t.Errorf("account c's rows: %+v", rows)
	}
}

// the keyset page: newest first, limit rows older than before, the last page short, only the account's own rows
func TestLedgerPage(t *testing.T) {
	s := New()
	a, _ := login(t, s, "many@example.com", ledgerT0)
	b, _ := login(t, s, "other@example.com", ledgerT0)
	for i := 1; i <= 25; i++ {
		for _, id := range []int64{a.UserID, b.UserID} {
			if _, err := s.Update(id, func(a *Account) {
				a.PC += uint32(i)
				a.NewLedger = append(a.NewLedger, LedgerEntry{Kind: LedgerReward, Currency: CurrencyWaypoints,
					Delta: int64(i), Ref: fmt.Sprintf("match:%d", i), Time: ledgerT0.Add(time.Duration(i) * time.Minute)})
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	var all []LedgerEntry
	before := int64(0)
	for pages := 0; ; pages++ {
		rows, err := s.Ledger(a.UserID, before, 10)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, rows...)
		if len(rows) < 10 {
			if pages != 2 || len(rows) != 5 {
				t.Errorf("last page %d with %d rows", pages, len(rows))
			}
			break
		}
		before = rows[len(rows)-1].ID
	}
	if len(all) != 25 {
		t.Fatalf("%d rows", len(all))
	}
	for i, e := range all {
		want := int64(25 - i)
		if e.UserID != a.UserID || e.Delta != want || e.Ref != fmt.Sprintf("match:%d", want) ||
			!e.Time.Equal(ledgerT0.Add(time.Duration(want)*time.Minute)) || e.Balance != want*(want+1)/2 {
			t.Errorf("row %d: %+v", i, e)
		}
		if i > 0 && e.ID >= all[i-1].ID {
			t.Errorf("row %d not older: %d after %d", i, e.ID, all[i-1].ID)
		}
	}
	if rows, _ := s.Ledger(a.UserID, 0, 1000); len(rows) != 25 { // clamped to MaxMatchPage
		t.Errorf("a big page: %d", len(rows))
	}
	if rows, err := s.Ledger(999999, 0, 10); err != nil || len(rows) != 0 {
		t.Errorf("an unknown account: %+v %v", rows, err)
	}
}

// a seat's earnings: written with the match (a bot's stay NULL), read by Match and by the lists, set later for a
// game whose rewards came after it was stored; the epoch round trip; FinishedGames counts the played-out seats
func TestSeatEarnedAndFinishedGames(t *testing.T) {
	s := New()
	a, _ := login(t, s, "seat@example.com", ledgerT0)
	b, _ := login(t, s, "late@example.com", ledgerT0)
	human := func(acct Account, seat int, left bool, e *SeatEarned) MatchSeat {
		return MatchSeat{Seat: seat, PersonaID: acct.Personas[0].ID, UserID: acct.UserID, Team: 1 + seat/5, Left: left,
			Earned: e}
	}
	id, err := s.InsertMatch(Match{GameID: 1, Kind: "pvp", Mode: "pvp", Level: "MM_Map_v3", Winner: 1,
		Started: ledgerT0, Ended: ledgerT0.Add(25 * time.Minute), Seats: []MatchSeat{
			human(a, 0, false, &SeatEarned{Destiny: 120, Waypoints: 87}),
			human(b, 5, false, nil),
			{Seat: 6, Team: 2, Bot: true},
		}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string, want ...*SeatEarned) {
		t.Helper()
		m, _, err := s.Match(id)
		lists, err2 := s.RecentMatches(0, 10)
		if err != nil || err2 != nil || len(lists) != 1 {
			t.Fatalf("%s: %v %v", when, err, err2)
		}
		for _, got := range [][]MatchSeat{m.Seats, lists[0].Seats} {
			for i, w := range want {
				if (w == nil) != (got[i].Earned == nil) || (w != nil && *w != *got[i].Earned) {
					t.Errorf("%s: seat %d earned %+v, want %+v", when, got[i].Seat, got[i].Earned, w)
				}
			}
		}
	}
	check("inserted", &SeatEarned{120, 87}, nil, nil)
	if err := s.SetSeatEarned(id, b.UserID, SeatEarned{Destiny: 40, Waypoints: 0}); err != nil {
		t.Fatal(err)
	}
	check("set later", &SeatEarned{120, 87}, &SeatEarned{40, 0}, nil)
	if err := s.SetSeatEarned(id, 0, SeatEarned{1, 1}); !errors.Is(err, ErrNoSeat) {
		t.Errorf("a bot's seat: %v", err)
	}
	if err := s.SetSeatEarned(id+1, a.UserID, SeatEarned{1, 1}); !errors.Is(err, ErrNoSeat) {
		t.Errorf("an unknown match: %v", err)
	}

	if _, err := s.InsertMatch(Match{GameID: 2, Kind: "practice", Mode: "practice", Started: ledgerT0, Ended: ledgerT0,
		Seats: []MatchSeat{human(a, 0, false, nil)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.InsertMatch(Match{GameID: 3, Kind: "pvp", Mode: "pvp", Started: ledgerT0, Ended: ledgerT0,
		Seats: []MatchSeat{human(a, 0, true, nil), human(b, 5, false, nil)}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   int64
		want int
	}{{a.UserID, 2}, {b.UserID, 2}, {999999, 0}} {
		if n, err := s.FinishedGames(c.id); err != nil || n != c.want {
			t.Errorf("FinishedGames(%d) = %d %v, want %d", c.id, n, err, c.want)
		}
	}

	if _, err := s.Update(a.UserID, func(a *Account) { a.EconEpoch = 3 }); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Account(a.UserID); got.EconEpoch != 3 {
		t.Errorf("epoch read back %d", got.EconEpoch)
	}
}
