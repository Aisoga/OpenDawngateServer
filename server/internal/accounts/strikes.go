package accounts

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"dawngate/server/internal/store"
)

// Strikes (M47, NP6): what an admin does with them (the rule and the rows are store/strikes.go's), and what a login
// check tells the player about a ban or a warning.

// MaxReason is the longest reason of a strike, in characters.
const MaxReason = 200

// reasonRefused are the characters a reason may not hold: a warning goes into the game's chat, which reads < > & as
// markup, and ~ starts the menus' text tokens (as blaze.NoticeText refuses them for an admin's notice).
const reasonRefused = "<>&~"

// CheckReason checks a strike's reason as the admin typed it and returns it as it is kept: line breaks and other
// spaces become single blanks, the ends are trimmed. The error is the admin's message.
func CheckReason(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("the reason isn't valid text")
	}
	text := strings.Join(strings.Fields(raw), " ")
	for _, r := range text {
		if strings.ContainsRune(reasonRefused, r) {
			return "", errors.New("the game's chat can't show the characters < > & ~ in the reason; leave them out")
		}
		if !unicode.IsPrint(r) {
			return "", fmt.Errorf("the reason holds an unprintable character (%U)", r)
		}
	}
	switch n := utf8.RuneCountInString(text); {
	case n == 0:
		return "", errors.New("write a reason")
	case n > MaxReason:
		return "", fmt.Errorf("the reason has %d characters; at most %d are allowed", n, MaxReason)
	}
	return text, nil
}

// mayStrike refuses a strike's action on a deleted account and on the admin's own.
func mayStrike(who Actor, d store.Standing) error {
	switch {
	case d.Status == store.StatusDeleted:
		return ErrDeleted
	case d.UserID == who.UserID:
		return ErrStrikeSelf
	}
	return nil
}

// ErrStrikeSelf refuses an admin's strike action on its own account.
var ErrStrikeSelf = errors.New("not on your own account (ask another admin)")

// StrikePreview is what a strike would do, as the admin was shown it before confirming (PreviewStrike).
type StrikePreview struct {
	Before store.Standing
	Strike store.Counted
	// Applies: the strike's ban takes effect (false with a ban: the account was disabled or banned by hand).
	Applies bool
}

// Key names what the admin saw: the sum before, the strike's effect, whether its ban takes effect. GiveStrike compares
// it, so a strike is never given with another result than the one shown (the ban's minute aside, which moves with the
// clock).
func (p StrikePreview) Key() string {
	return fmt.Sprintf("%d-%d-%t-%d", p.Before.Sum, p.Strike.Effect, p.Applies, p.Before.Status)
}

func preview(d store.Standing, k store.Strike, now time.Time) StrikePreview {
	c, applies := d.Next(k.Points, k.RecordOnly, now)
	c.Reason, c.Match, c.By = k.Reason, k.Match, k.By
	return StrikePreview{Before: d, Strike: c, Applies: applies}
}

// PreviewStrike works out what the strike k would do to its account at now, and refuses it as GiveStrike would.
func PreviewStrike(st *store.Store, who Actor, k store.Strike, now time.Time) (StrikePreview, error) {
	d, found, err := st.Strikes(k.UserID)
	if err != nil {
		return StrikePreview{}, err
	}
	if !found {
		return StrikePreview{}, fmt.Errorf("no account %d", k.UserID)
	}
	return preview(d, k, now), mayStrike(who, d)
}

// GiveStrike gives the strike k at now if it still does what the admin was shown (key: StrikePreview.Key); otherwise
// it changes nothing and returns store.ErrStrikesChanged with the new preview.
func GiveStrike(st *store.Store, who Actor, k store.Strike, key string, now time.Time) (StrikePreview, store.Standing, error) {
	k.By = who.String()
	var p StrikePreview
	given, _, after, err := st.GiveStrike(k, now, func(d store.Standing) error {
		p = preview(d, k, now)
		if err := mayStrike(who, d); err != nil {
			return err
		}
		if p.Key() != key {
			return store.ErrStrikesChanged
		}
		return nil
	})
	if err == nil {
		p.Strike = given
	}
	return p, after, err
}

// WithdrawStrike withdraws the strike id of the account at now and returns the account before and after it.
func WithdrawStrike(st *store.Store, who Actor, userID, id int64, now time.Time) (before, after store.Standing, err error) {
	return st.WithdrawStrike(userID, id, who.String(), now, func(d store.Standing) error { return mayStrike(who, d) })
}

// StrikeNumber is the sum a strike brought (store.Counted.Sum) as its player reads it, in "strike 1 of 3": never above
// the last. It stays the strike's own when another one follows.
func StrikeNumber(sum int) int { return min(sum, store.MaxPoints) }

// Ban is what a login check tells a banned player after the right password: when the ban ends (zero = never), and the
// reason and the number (StrikeNumber) of the strike it came from ("" and 0 for one set by hand); Name is the account's
// display name ("" when it can't be read).
type Ban struct {
	Name    string
	Until   time.Time
	Reason  string
	Strikes int
}

// refuseBanned is the refusal of a login of a banned account. told says that the password (or the kept login) was
// right: only then does the result carry the ban.
func refuseBanned(st *store.Store, userID int64, told bool) Result {
	r := refuse(CodeBanned, "account %d is banned", userID)
	if !told {
		return r
	}
	r.Ban = &Ban{}
	if a, ok := st.Account(userID); ok && len(a.Personas) > 0 {
		r.Ban.Name = a.Personas[0].Name
	}
	d, found, err := st.Strikes(userID)
	if err != nil || !found {
		return r // refused all the same, without the details
	}
	r.Ban.Until = d.BanUntil
	if k := d.Ban(); k != nil {
		r.Ban.Reason, r.Ban.Strikes = k.Reason, StrikeNumber(k.Sum)
	}
	return r
}

// Warning is a warning its player hasn't seen yet, as a login check tells it.
type Warning struct {
	ID      int64
	Reason  string
	Strikes int
}

// UnseenWarning is the account's newest warning not yet seen (nil = none).
func UnseenWarning(st *store.Store, userID int64) (*Warning, error) {
	d, found, err := st.Strikes(userID)
	if err != nil || !found {
		return nil, err
	}
	k := d.Warning()
	if k == nil {
		return nil, nil
	}
	return &Warning{ID: k.ID, Reason: k.Reason, Strikes: StrikeNumber(k.Sum)}, nil
}

// ExportedStrike is a strike in the player's own data: not which admin gave it.
type ExportedStrike struct {
	Given      time.Time  `json:"given"`
	Points     int        `json:"points"`
	Reason     string     `json:"reason"`
	Match      int64      `json:"match,omitempty"`
	RecordOnly bool       `json:"recordOnly,omitempty"`
	Withdrawn  *time.Time `json:"withdrawn,omitempty"`
}

func exportStrikes(d store.Standing) []ExportedStrike {
	var out []ExportedStrike
	for _, k := range d.Strikes {
		e := ExportedStrike{Given: k.Given, Points: k.Points, Reason: k.Reason, Match: k.Match, RecordOnly: k.RecordOnly}
		if !k.Withdrawn.IsZero() {
			t := k.Withdrawn
			e.Withdrawn = &t
		}
		out = append(out, e)
	}
	return out
}
