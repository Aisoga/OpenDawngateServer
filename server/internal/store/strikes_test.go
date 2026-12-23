package store

import (
	"errors"
	"testing"
	"time"
)

var strikeT0 = time.Date(2026, 12, 22, 19, 40, 0, 0, time.UTC)

// The rule alone: the sum, each strike's effect and the ban's end.
func TestCountStrikes(t *testing.T) {
	at := func(points int, h int) Strike {
		return Strike{Points: points, Given: strikeT0.Add(time.Duration(h) * time.Hour)}
	}
	record := func(k Strike) Strike { k.RecordOnly = true; return k }
	withdrawn := func(k Strike) Strike { k.Withdrawn = strikeT0.Add(1000 * time.Hour); return k }
	for _, c := range []struct {
		what    string
		list    []Strike
		sum     int
		effects []Effect
	}{
		{"none", nil, 0, nil},
		{"1", []Strike{at(1, 0)}, 1, []Effect{EffectWarning}},
		{"1+1", []Strike{at(1, 0), at(1, 5)}, 2, []Effect{EffectWarning, EffectBan}},
		{"1+1+1", []Strike{at(1, 0), at(1, 5), at(1, 9)}, 3, []Effect{EffectWarning, EffectBan, EffectPermanent}},
		{"2 at once", []Strike{at(2, 0)}, 2, []Effect{EffectBan}},
		{"3 at once", []Strike{at(3, 0)}, 3, []Effect{EffectPermanent}},
		{"1+2", []Strike{at(1, 0), at(2, 5)}, 3, []Effect{EffectWarning, EffectPermanent}},
		{"beyond 3", []Strike{at(3, 0), at(1, 5)}, 4, []Effect{EffectPermanent, EffectPermanent}},
		{"record only 1", []Strike{record(at(1, 0))}, 1, []Effect{EffectNone}},
		{"record only 1, then 1", []Strike{record(at(1, 0)), at(1, 5)}, 2, []Effect{EffectNone, EffectBan}},
		{"record only 2, then 1", []Strike{record(at(2, 0)), at(1, 5)}, 3, []Effect{EffectNone, EffectPermanent}},
		{"record only 3", []Strike{record(at(3, 0))}, 3, []Effect{EffectNone}},
		{"withdrawn 1, then 1", []Strike{withdrawn(at(1, 0)), at(1, 5)}, 1, []Effect{EffectNone, EffectWarning}},
		{"1, withdrawn 1, 1", []Strike{at(1, 0), withdrawn(at(1, 5)), at(1, 9)}, 2, []Effect{EffectWarning, EffectNone, EffectBan}},
		// strikes don't expire
		{"1, and 1 after five years", []Strike{at(1, 0), at(1, 5*365*24)}, 2, []Effect{EffectWarning, EffectBan}},
	} {
		got, sum := CountStrikes(c.list)
		if sum != c.sum || len(got) != len(c.effects) {
			t.Errorf("%s: sum %d, want %d (%+v)", c.what, sum, c.sum, got)
			continue
		}
		for i, k := range got {
			if k.Effect != c.effects[i] {
				t.Errorf("%s: strike %d effect %d, want %d", c.what, i, k.Effect, c.effects[i])
			}
			until := time.Time{}
			if k.Effect == EffectBan {
				until = k.Given.Add(72 * time.Hour)
			}
			if !k.Until.Equal(until) {
				t.Errorf("%s: strike %d until %s, want %s", c.what, i, k.Until, until)
			}
		}
	}
}

// strikes is a store with one account and the time its strikes are given at. Now is the real clock's: the readers'
// clock decides whether a ban is over.
type strikes struct {
	t  *testing.T
	s  *Store
	id int64
}

func newStrikes(t *testing.T) *strikes {
	s := New()
	t.Cleanup(func() { s.Close() })
	a, err := s.Create(NewAccount{Name: "mirefox", Hash: "made-up-hash"}, strikeT0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddLoginToken(a.UserID, make([]byte, 32), "", time.Now()); err != nil {
		t.Fatal(err)
	}
	return &strikes{t: t, s: s, id: a.UserID}
}

// give gives a strike ago before now and returns its id.
func (x *strikes) give(points int, record bool, ago time.Duration) int64 {
	x.t.Helper()
	k, _, _, err := x.s.GiveStrike(Strike{UserID: x.id, Points: points, Reason: "made up", By: "admin boss", RecordOnly: record},
		time.Now().Add(-ago), nil)
	if err != nil {
		x.t.Fatal(err)
	}
	return k.ID
}

func (x *strikes) withdraw(id int64) {
	x.t.Helper()
	if _, _, err := x.s.WithdrawStrike(x.id, id, "admin boss", time.Now(), nil); err != nil {
		x.t.Fatal(err)
	}
}

// want checks the account now: the sum, the status, the strike behind a ban and whether it has an end 72 h after it.
func (x *strikes) want(what string, sum int, st Status, by int64, end bool) {
	x.t.Helper()
	d, found, err := x.s.Strikes(x.id)
	if err != nil || !found {
		x.t.Fatal(found, err)
	}
	until := time.Time{}
	if end {
		for _, k := range d.Strikes {
			if k.ID == by {
				until = k.Given.Add(BanTime)
			}
		}
	}
	if d.Sum != sum || d.Status != st || d.BanStrike != by || !d.BanUntil.Equal(until) || end && until.IsZero() {
		x.t.Errorf("%s: sum %d, %s, strike %d, until %s; want sum %d, %s, strike %d, until %s", what, d.Sum, d.Status, d.BanStrike,
			d.BanUntil, sum, st, by, until)
	}
	if c, _, err := x.s.CredentialsByID(x.id); err != nil || c.Status != st {
		x.t.Errorf("%s: the credentials' status %s (%v)", what, c.Status, err)
	}
}

// Giving: the status and its end after each combination; the kept login stays through every ban.
func TestGiveStrike(t *testing.T) {
	x := newStrikes(t)
	x.give(1, false, 0)
	x.want("1", 1, StatusActive, 0, false)
	b := x.give(1, false, 0)
	x.want("1+1", 2, StatusBanned, b, true)
	r := x.give(1, true, 0)
	x.want("1+1, record only 1: the present ban stays", 3, StatusBanned, b, true)
	x.withdraw(r)
	c := x.give(1, false, 0)
	x.want("1+1+1", 3, StatusBanned, c, false)
	if n, err := x.s.CountLoginTokens(x.id); err != nil || n != 1 {
		t.Errorf("kept logins after the bans: %d %v", n, err)
	}

	for _, k := range []struct {
		what   string
		points []int
		record bool // the first one
		sum    int
		st     Status
		end    bool
	}{
		{"2 at once", []int{2}, false, 2, StatusBanned, true},
		{"3 at once", []int{3}, false, 3, StatusBanned, false},
		{"1+2", []int{1, 2}, false, 3, StatusBanned, false},
		{"record only 2", []int{2}, true, 2, StatusActive, false},
		{"record only 2, then 1", []int{2, 1}, true, 3, StatusBanned, false},
	} {
		x := newStrikes(t)
		var last int64
		for i, p := range k.points {
			last = x.give(p, k.record && i == 0, 0)
		}
		if k.st == StatusActive {
			last = 0
		}
		x.want(k.what, k.sum, k.st, last, k.end)
	}

	for _, bad := range []Strike{{Points: 0, Reason: "x"}, {Points: 4, Reason: "x"}, {Points: 1}} {
		bad.UserID = x.id
		if _, _, _, err := x.s.GiveStrike(bad, time.Now(), nil); err == nil {
			t.Errorf("%+v taken", bad)
		}
	}
	if _, _, _, err := x.s.GiveStrike(Strike{UserID: 7, Points: 1, Reason: "x"}, time.Now(), nil); !errors.Is(err, ErrNoAccount) {
		t.Errorf("a strike of no account: %v", err)
	}
	// a refusing check changes nothing
	stop := errors.New("stop")
	if _, _, _, err := x.s.GiveStrike(Strike{UserID: x.id, Points: 1, Reason: "x"}, time.Now(), func(Standing) error { return stop }); err != stop {
		t.Errorf("a refusing check: %v", err)
	}
	x.want("after the refusals", 3, StatusBanned, c, false)
}

// A withdrawal in each state works the ban out again from the strikes left.
func TestWithdrawStrike(t *testing.T) {
	x := newStrikes(t)
	a := x.give(1, false, 5*time.Hour)
	x.withdraw(a)
	x.want("the only warning", 0, StatusActive, 0, false)

	x = newStrikes(t)
	a, b := x.give(1, false, 5*time.Hour), x.give(1, false, 4*time.Hour)
	x.withdraw(b)
	x.want("the strike behind a running ban", 1, StatusActive, 0, false)

	x = newStrikes(t)
	a, b = x.give(1, false, 5*time.Hour), x.give(1, false, 4*time.Hour)
	x.withdraw(a)
	x.want("the warning before a running ban", 1, StatusActive, 0, false)
	if d, _, _ := x.s.Strikes(x.id); d.Strikes[1].Effect != EffectWarning || d.Warning() == nil || d.Warning().ID != b {
		t.Errorf("the strike left isn't a warning: %+v", d.Strikes)
	}

	x = newStrikes(t)
	a, b = x.give(1, false, 5*time.Hour), x.give(1, false, 4*time.Hour)
	c := x.give(1, false, 3*time.Hour)
	x.withdraw(c)
	x.want("the strike behind a permanent ban, the one before still runs", 2, StatusBanned, b, true)

	x = newStrikes(t)
	a, b = x.give(1, false, 5*time.Hour), x.give(1, false, 4*time.Hour)
	c = x.give(1, false, 3*time.Hour)
	x.withdraw(a)
	x.want("the warning before a permanent ban: 3 days from the last strike", 2, StatusBanned, c, true)
	x.withdraw(b)
	x.want("and one more", 1, StatusActive, 0, false)

	x = newStrikes(t)
	x.give(1, false, 100*time.Hour)
	x.give(1, false, 90*time.Hour)
	c = x.give(1, false, 80*time.Hour)
	x.want("permanent for 80 h", 3, StatusBanned, c, false)
	x.withdraw(c)
	x.want("the ban left is over by now", 2, StatusActive, 0, false)

	x = newStrikes(t)
	a = x.give(2, true, 5*time.Hour)
	b = x.give(1, false, 4*time.Hour)
	x.withdraw(a)
	x.want("a record-only strike before a permanent ban", 1, StatusActive, 0, false)

	if _, _, err := x.s.WithdrawStrike(x.id, a, "admin boss", time.Now(), nil); !errors.Is(err, ErrWithdrawn) {
		t.Errorf("withdrawn twice: %v", err)
	}
	if _, _, err := x.s.WithdrawStrike(x.id, 999, "admin boss", time.Now(), nil); !errors.Is(err, ErrNoStrike) {
		t.Errorf("no such strike: %v", err)
	}
	other, err := x.s.Create(NewAccount{Name: "thornling"}, strikeT0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := x.s.WithdrawStrike(other.UserID, b, "admin boss", time.Now(), nil); !errors.Is(err, ErrNoStrike) {
		t.Errorf("another account's strike: %v", err)
	}
	x.want("after the refusals", 1, StatusActive, 0, false)
}

// A status set by hand stays through strikes and withdrawals, and setting it clears a strike's ban and its end.
func TestStrikesLeaveAStatusByHand(t *testing.T) {
	for _, st := range []Status{StatusBanned, StatusDisabled} {
		x := newStrikes(t)
		a := x.give(1, false, 5*time.Hour)
		if err := x.s.SetStatus(x.id, st); err != nil {
			t.Fatal(err)
		}
		b := x.give(1, false, 4*time.Hour)
		x.want("a strike's 3 days on a status by hand", 2, st, 0, false)
		c := x.give(1, false, 3*time.Hour)
		x.want("a strike's permanent ban on a status by hand", 3, st, 0, false)
		for _, id := range []int64{c, b, a} {
			x.withdraw(id)
		}
		x.want("every strike withdrawn", 0, st, 0, false)
	}

	x := newStrikes(t)
	a := x.give(2, false, time.Hour)
	x.want("3 days", 2, StatusBanned, a, true)
	x.s.SetStatus(x.id, StatusBanned)
	x.want("banned by hand over it", 2, StatusBanned, 0, false)
	x.withdraw(a)
	x.want("the strike withdrawn", 0, StatusBanned, 0, false)

	x = newStrikes(t)
	x.give(2, false, time.Hour)
	x.s.SetStatus(x.id, StatusActive)
	x.want("made active by hand", 2, StatusActive, 0, false)
	var until string
	var by int64
	if err := x.s.db.QueryRow(`SELECT ban_until, ban_strike FROM accounts WHERE user_id = ?`, x.id).Scan(&until, &by); err != nil ||
		until != "" || by != 0 {
		t.Errorf("ban_until %q, ban_strike %d (%v)", until, by, err)
	}
}

// Every reader of the status: banned until 72 hours are over, then active.
func TestBanEnds(t *testing.T) {
	for _, c := range []struct {
		ago  time.Duration
		want Status
	}{{72*time.Hour - time.Minute, StatusBanned}, {72 * time.Hour, StatusActive}, {500 * time.Hour, StatusActive}} {
		x := newStrikes(t)
		if err := x.s.SetRole(x.id, RoleAdmin); err != nil {
			t.Fatal(err)
		}
		id := x.give(2, false, c.ago)
		if c.want == StatusActive {
			id = 0
		}
		x.want(c.ago.String(), 2, c.want, id, id != 0)
		cred, _, err := x.s.Credentials("mirefox")
		if err != nil || cred.Status != c.want {
			t.Errorf("%s: Credentials %s (%v)", c.ago, cred.Status, err)
		}
		if m, err := x.s.Statuses([]int64{x.id}); err != nil || m[x.id] != c.want {
			t.Errorf("%s: Statuses %v (%v)", c.ago, m, err)
		}
		if l, err := x.s.Admins(); err != nil || len(l) != 1 || l[0].Status != c.want {
			t.Errorf("%s: Admins %+v (%v)", c.ago, l, err)
		}
		if sum, _, err := x.s.Summary(x.id); err != nil || sum.Status != c.want {
			t.Errorf("%s: Summary %s (%v)", c.ago, sum.Status, err)
		}
		if l, err := x.s.FindAccounts("mire", 5); err != nil || len(l) != 1 || l[0].Status != c.want {
			t.Errorf("%s: FindAccounts %+v (%v)", c.ago, l, err)
		}
	}
	// a new strike after a ban that is over
	x := newStrikes(t)
	x.give(2, false, 100*time.Hour)
	id := x.give(1, false, 0)
	x.want("one more after the ban", 3, StatusBanned, id, false)
}

// Seen: only the account's own strike, and the first time stays.
func TestSeeStrike(t *testing.T) {
	x := newStrikes(t)
	id := x.give(1, false, 0)
	other, err := x.s.Create(NewAccount{Name: "thornling"}, strikeT0)
	if err != nil {
		t.Fatal(err)
	}
	if err := x.s.SeeStrike(other.UserID, id, strikeT0); !errors.Is(err, ErrNoStrike) {
		t.Errorf("another account's strike: %v", err)
	}
	if d, _, _ := x.s.Strikes(x.id); d.Warning() == nil {
		t.Error("seen by another account")
	}
	for _, at := range []time.Time{strikeT0, strikeT0.Add(time.Hour)} {
		if err := x.s.SeeStrike(x.id, id, at); err != nil {
			t.Fatal(err)
		}
	}
	if d, _, _ := x.s.Strikes(x.id); d.Warning() != nil || !d.Strikes[0].Seen.Equal(strikeT0) {
		t.Errorf("after the player saw it: %+v", d.Strikes)
	}
}

// Every ranking (wins, the standard rating, another game type, a mod's board) lists a player whose 3-day ban is over
// and leaves out one who is still banned.
func TestLeaderboardsAfterABan(t *testing.T) {
	s := New()
	defer s.Close()
	board := ModBoard("tm_ranks")
	for name, ago := range map[string]time.Duration{"never": -1, "over": 72 * time.Hour, "running": 71 * time.Hour} {
		a, err := s.Create(NewAccount{Name: name}, strikeT0)
		if err != nil {
			t.Fatal(err)
		}
		r := Rating{Value: 1600, RD: 100, Vol: 0.06, Games: 5, Wins: 3}
		if _, err := s.Update(a.UserID, func(a *Account) {
			a.History.Ranked = GamesWon{5, 3}
			a.History.Rating = r
			a.History.ModeRatings = map[string]Rating{ModeDraft: r, board: r}
		}); err != nil {
			t.Fatal(err)
		}
		if ago >= 0 {
			if _, _, _, err := s.GiveStrike(Strike{UserID: a.UserID, Points: 2, Reason: "x"}, time.Now().Add(-ago), nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func(what string, rows []LeaderRow, err error) {
		t.Helper()
		got := map[string]bool{}
		for _, r := range rows {
			got[r.Name] = true
		}
		if err != nil || len(rows) != 2 || !got["never"] || !got["over"] {
			t.Errorf("%s: %+v %v, want never and over", what, rows, err)
		}
	}
	rows, err := s.Leaderboard("", 1, 10, nil)
	check("wins", rows, err)
	for _, mode := range []string{ModeStandard, ModeDraft, board} {
		rows, err := s.RatingLeaderboard(mode, "", 1, 10, nil)
		check(mode, rows, err)
	}
}

// A deletion takes the account's strikes and its ban's columns with it, and leaves another account's alone.
func TestDeleteAccountRemovesStrikes(t *testing.T) {
	x := newStrikes(t)
	x.give(1, false, time.Hour)
	x.give(1, false, 0)
	other, err := x.s.Create(NewAccount{Name: "thornling"}, strikeT0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := x.s.GiveStrike(Strike{UserID: other.UserID, Points: 1, Reason: "x"}, time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if err := x.s.DeleteAccount(x.id); err != nil {
		t.Fatal(err)
	}
	x.want("deleted", 0, StatusDeleted, 0, false)
	var until string
	var by int64
	if err := x.s.db.QueryRow(`SELECT ban_until, ban_strike FROM accounts WHERE user_id = ?`, x.id).Scan(&until, &by); err != nil ||
		until != "" || by != 0 {
		t.Errorf("ban_until %q, ban_strike %d (%v)", until, by, err)
	}
	if d, _, err := x.s.Strikes(other.UserID); err != nil || len(d.Strikes) != 1 {
		t.Errorf("the other account's strikes: %+v %v", d.Strikes, err)
	}
}
