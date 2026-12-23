package store

import (
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Strikes and bans with an end (M47, NP6; schema 20's strikes, accounts.ban_until and accounts.ban_strike). An admin
// gives an account strikes of 1 to 3 points; CountStrikes, a pure function, says what each of them does: the sum 1 is
// a warning, 2 a ban for BanTime, 3 or more a ban without an end. The admin page and the texts are internal/site's,
// the checks of who may do it internal/accounts'.
//
// The ban itself stays accounts.status (StatusBanned), with ban_until as its end ("" = none) and ban_strike as the
// strike it came from (0 = set by hand). A ban whose end has passed is no ban: every reader of the status takes it
// from statusSQL, so nothing has to run when a ban ends.

// MaxPoints is the most points one strike has, and the sum that bans without an end.
const MaxPoints = 3

// BanTime is how long the strike that brings the sum to 2 bans, from the moment it was given.
const BanTime = 72 * time.Hour

// Strike is one strike of an account.
type Strike struct {
	ID          int64
	UserID      int64
	Points      int
	Reason      string
	Match       int64 // the match it is about (0 = none given)
	Given       time.Time
	By          string    // the admin ("admin boss (account 1000000001)")
	RecordOnly  bool      // it counts, but warns and bans nobody by itself
	Withdrawn   time.Time // zero = it counts
	WithdrawnBy string
	Seen        time.Time // when its player closed the launcher's warning (zero = not yet)
}

// Effect is what a strike does by the rule.
type Effect int

// The effects of a strike.
const (
	EffectNone      Effect = iota // withdrawn, or record only
	EffectWarning                 // the sum is 1
	EffectBan                     // the sum is 2: a ban until BanTime after the strike
	EffectPermanent               // the sum is 3 or more: a ban without an end
)

// Counted is a strike as the rule counts it.
type Counted struct {
	Strike
	Sum    int // the sum up to and with this strike (a withdrawn one adds nothing)
	Effect Effect
	Until  time.Time // the end of an EffectBan
}

// CountStrikes is the rule: list is an account's strikes in the order they were given. The points of those not
// withdrawn add up, and a strike's effect follows from the sum it brings. A record-only strike counts in the sum and
// has no effect of its own. It returns the strikes with their sums and effects, and the last sum.
func CountStrikes(list []Strike) (counted []Counted, sum int) {
	for _, k := range list {
		c := Counted{Strike: k}
		if k.Withdrawn.IsZero() {
			sum += k.Points
			switch {
			case k.RecordOnly:
			case sum >= MaxPoints:
				c.Effect = EffectPermanent
			case sum == 2:
				c.Effect, c.Until = EffectBan, k.Given.Add(BanTime)
			default:
				c.Effect = EffectWarning
			}
		}
		c.Sum = sum
		counted = append(counted, c)
	}
	return counted, sum
}

// lastBan is the ban the strikes give: the last strike that bans (the sum only grows, so it is also the hardest);
// nil = none of them bans.
func lastBan(counted []Counted) *Counted {
	for i := len(counted) - 1; i >= 0; i-- {
		if counted[i].Effect >= EffectBan {
			return &counted[i]
		}
	}
	return nil
}

// Standing is an account's strikes and its status now.
type Standing struct {
	UserID   int64
	Name     string // the login name
	Status   Status
	BanUntil time.Time // a ban's end (zero = none; only with StatusBanned)
	// BanStrike is the strike the present ban came from (0 = no ban, or one set by hand).
	BanStrike int64
	Strikes   []Counted // in the order they were given
	Sum       int
}

// Next is what a new strike would do to the account at now: the strike as the rule counts it, and whether its ban
// takes effect. It doesn't on an account an admin disabled or banned by hand: that stays as it was set.
func (d Standing) Next(points int, recordOnly bool, now time.Time) (c Counted, applies bool) {
	list := make([]Strike, 0, len(d.Strikes)+1)
	for _, k := range d.Strikes {
		list = append(list, k.Strike)
	}
	counted, _ := CountStrikes(append(list, Strike{UserID: d.UserID, Points: points, RecordOnly: recordOnly, Given: givenAt(now)}))
	c = counted[len(counted)-1]
	return c, c.Effect >= EffectBan && !d.ByHand()
}

// ByHand reports whether an admin set the account's status by hand (disabled, banned) or it is deleted.
func (d Standing) ByHand() bool {
	return d.Status != StatusActive && !(d.Status == StatusBanned && d.BanStrike != 0)
}

// Ban is the strike behind the present ban (nil: no ban, or one set by hand).
func (d Standing) Ban() *Counted {
	if d.Status != StatusBanned || d.BanStrike == 0 {
		return nil
	}
	for i := range d.Strikes {
		if d.Strikes[i].ID == d.BanStrike {
			return &d.Strikes[i]
		}
	}
	return nil
}

// Warning is the newest warning its player hasn't seen yet (nil = none).
func (d Standing) Warning() *Counted {
	for i := len(d.Strikes) - 1; i >= 0; i-- {
		if k := &d.Strikes[i]; k.Effect == EffectWarning && k.Seen.IsZero() {
			return k
		}
	}
	return nil
}

// Errors of the strikes.
var (
	ErrNoStrike        = errors.New("store: the account has no such strike")
	ErrWithdrawn       = errors.New("store: the strike is withdrawn already")
	ErrStrikesChanged  = errors.New("store: the account's strikes or its status changed in between")
	errStrikeMalformed = errors.New("store: a strike needs 1 to 3 points and a reason")
)

// banTimeFormat is how ban_until is stored: UTC in whole seconds, so the texts compare as the times do.
const banTimeFormat = "2006-01-02T15:04:05Z"

func banTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(banTimeFormat)
}

// givenAt is the moment a strike counts from: whole seconds, as its ban's end is stored.
func givenAt(now time.Time) time.Time { return now.UTC().Truncate(time.Second) }

// statusSQL is the one rule for an account's status now, as SQL: a ban (2) whose end has come is no ban (0). prefix
// is the accounts table's alias with its dot (or ""), now the placeholder that gets banTime(the time now). Every
// reader of accounts.status selects this, never the column.
func statusSQL(prefix, now string) string {
	return `(CASE WHEN ` + prefix + `status = 2 AND ` + prefix + `ban_until <> '' AND ` + prefix + `ban_until <= ` + now +
		` THEN 0 ELSE ` + prefix + `status END)`
}

// Strikes returns the account's strikes with its status now. found is false when there is no such account.
func (s *Store) Strikes(userID int64) (d Standing, found bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err = standing(s.db, userID, time.Now())
	if errors.Is(err, ErrNoAccount) {
		return Standing{}, false, nil
	}
	return d, err == nil, err
}

func standing(q querier, userID int64, now time.Time) (Standing, error) {
	d := Standing{UserID: userID}
	var until string
	err := q.QueryRow(`SELECT email, `+statusSQL("", "?")+`, ban_until, ban_strike FROM accounts WHERE user_id = ?`,
		banTime(now), userID).Scan(&d.Name, &d.Status, &until, &d.BanStrike)
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNoAccount
	}
	if err != nil {
		return d, err
	}
	if d.Status != StatusBanned {
		d.BanStrike = 0 // the ban it came from is over
	} else if until != "" {
		if d.BanUntil, err = parseTime(until); err != nil {
			return d, err
		}
	}
	var list []Strike
	err = each(q, func(r *sql.Rows) error {
		k := Strike{UserID: userID}
		var given, withdrawn, seen string
		if err := r.Scan(&k.ID, &k.Points, &k.Reason, &k.Match, &given, &k.By, &k.RecordOnly, &withdrawn, &k.WithdrawnBy,
			&seen); err != nil {
			return err
		}
		for _, t := range []struct {
			text string
			to   *time.Time
		}{{given, &k.Given}, {withdrawn, &k.Withdrawn}, {seen, &k.Seen}} {
			if t.text == "" {
				continue
			}
			v, err := parseTime(t.text)
			if err != nil {
				return err
			}
			*t.to = v
		}
		list = append(list, k)
		return nil
	}, `SELECT id, points, reason, match_id, given, given_by, record_only, withdrawn, withdrawn_by, seen FROM strikes
		WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return d, err
	}
	d.Strikes, d.Sum = CountStrikes(list)
	return d, nil
}

// changeStrikes runs fn on the account's standing at now in one transaction and returns the standing after it.
func (s *Store) changeStrikes(userID int64, now time.Time, fn func(tx *sql.Tx, before Standing) error) (before, after Standing, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return before, after, err
	}
	defer tx.Rollback()
	if before, err = standing(tx, userID, now); err != nil {
		return before, after, err
	}
	if err = fn(tx, before); err != nil {
		return before, after, err
	}
	if after, err = standing(tx, userID, now); err != nil {
		return before, after, err
	}
	return before, after, tx.Commit()
}

// setBan makes the account banned by the strike k (nil: active again).
func setBan(tx *sql.Tx, userID int64, k *Counted) error {
	st, until, id := StatusActive, "", int64(0)
	if k != nil {
		st, until, id = StatusBanned, banTime(k.Until), k.ID
	}
	_, err := tx.Exec(`UPDATE accounts SET status = ?, ban_until = ?, ban_strike = ? WHERE user_id = ?`, int(st), until, id, userID)
	return err
}

// GiveStrike gives k.UserID the strike k (Points, Reason, Match, By, RecordOnly) at now and, by the rule, its ban
// (Standing.Next). check, if not nil, sees the standing before it in the same transaction and refuses with an error.
// A ban by a strike keeps the account's kept logins (SetStatus ends them), so for the server
// one with an end is over without a new password. The launchers up to v1.3 delete their saved login at the banned code
// all the same, so their players type it again. It returns the strike and the account before and after it.
func (s *Store) GiveStrike(k Strike, now time.Time, check func(before Standing) error) (given Counted, before, after Standing, err error) {
	if k.Points < 1 || k.Points > MaxPoints || k.Reason == "" {
		return given, before, after, errStrikeMalformed
	}
	before, after, err = s.changeStrikes(k.UserID, now, func(tx *sql.Tx, d Standing) error {
		if check != nil {
			if err := check(d); err != nil {
				return err
			}
		}
		next, applies := d.Next(k.Points, k.RecordOnly, now)
		res, err := tx.Exec(`INSERT INTO strikes (user_id, points, reason, match_id, given, given_by, record_only)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, k.UserID, k.Points, k.Reason, k.Match, next.Given.Format(timeFormat), k.By, k.RecordOnly)
		if err != nil {
			return err
		}
		if next.ID, err = res.LastInsertId(); err != nil {
			return err
		}
		if !applies {
			return nil
		}
		return setBan(tx, k.UserID, &next)
	})
	if err != nil {
		return given, before, after, err
	}
	return after.Strikes[len(after.Strikes)-1], before, after, nil
}

// WithdrawStrike withdraws the account's strike id at now (by names the admin). A present ban that came from a strike
// is worked out again from the strikes left; one set by hand is not touched. check is GiveStrike's.
func (s *Store) WithdrawStrike(userID, id int64, by string, now time.Time, check func(before Standing) error) (before, after Standing, err error) {
	return s.changeStrikes(userID, now, func(tx *sql.Tx, d Standing) error {
		if check != nil {
			if err := check(d); err != nil {
				return err
			}
		}
		list := make([]Strike, 0, len(d.Strikes))
		found := false
		for _, k := range d.Strikes {
			if k.ID == id {
				if !k.Withdrawn.IsZero() {
					return ErrWithdrawn
				}
				found, k.Withdrawn = true, now
			}
			list = append(list, k.Strike)
		}
		if !found {
			return ErrNoStrike
		}
		if _, err := tx.Exec(`UPDATE strikes SET withdrawn = ?, withdrawn_by = ? WHERE id = ?`, now.UTC().Format(timeFormat), by,
			id); err != nil {
			return err
		}
		if d.BanStrike == 0 {
			return nil
		}
		left, _ := CountStrikes(list)
		ban := lastBan(left)
		if ban != nil && ban.Effect == EffectBan && banTime(ban.Until) <= banTime(now) {
			ban = nil // it would be over by now
		}
		return setBan(tx, userID, ban)
	})
}

// SeeStrike notes that the account's player has seen its strike id at now. ErrNoStrike when the account has no such
// strike (another account's is none of it). A strike seen before keeps its time.
func (s *Store) SeeStrike(userID, id int64, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.Exec(`UPDATE strikes SET seen = CASE seen WHEN '' THEN ? ELSE seen END WHERE id = ? AND user_id = ?`,
		now.UTC().Format(timeFormat), id, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return fmt.Errorf("%w (%d)", ErrNoStrike, id)
	}
	return nil
}
