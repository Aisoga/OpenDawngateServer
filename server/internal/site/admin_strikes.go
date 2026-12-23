package site

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/store"
)

// The admin page's strikes of one account (M47, NP6; the rule: store/strikes.go):
//
//   - GET /admin/accounts/strikes?id=N: the sum and the ban now, the form, the history;
//   - POST /admin/accounts/strikes (id, points, reason, match, record = yes): shows what the strike would do and changes
//     nothing; with confirm = the key of what was shown (accounts.StrikePreview.Key) it is worked out again and given,
//     or shown again when the result isn't the same any more;
//   - POST /admin/accounts/strikes/withdraw (id, strike, confirm = yes).
//
// A strike that bans ends the account's game sessions at once (Config.EndSessions), as the status action does; one that
// warns is told to a player who is online (AdminConfig.Warn).

// strikesView is the strikes page's data.
type strikesView struct {
	UserID  int64
	Name    string
	Status  string // the status now, a ban with its end and where it comes from
	Sum     int
	Self    bool // the admin's own account: no actions
	Deleted bool
	Rows    []strikeRow // newest first
	// the form, filled again after a refusal or "Change it"
	Points        int
	Reason, Match string
	RecordOnly    bool
	MaxReason     int
	// Preview is what the strike in the form would do (the second step: the form is replaced by it); Key goes back
	// with the confirmation.
	Preview, Key string
}

type strikeRow struct {
	ID        int64
	Given     string
	Points    int
	Reason    string
	Match     int64
	By        string
	Effect    string
	Withdrawn string // when and by whom ("" = it counts)
	Seen      string // only for a warning
}

// banDay is a time as the texts write it: "25 December 2026, 19:40 UTC".
func banDay(t time.Time) string { return t.UTC().Format("2 January 2006, 15:04 UTC") }

// strikeText is what a strike does: "This is strike 2 of 3: a ban until 25 December 2026, 19:40 UTC.". d is the
// account before it: one an admin disabled or banned by hand keeps its status whatever the strike is.
func strikeText(d store.Standing, k store.Counted) string {
	n := fmt.Sprintf("This is strike %d of 3", accounts.StrikeNumber(k.Sum))
	if d.ByHand() {
		switch {
		case k.RecordOnly:
			n += ", for the record only"
		case k.Effect == store.EffectWarning:
			n += ": a warning"
		}
		return fmt.Sprintf("%s. The account stays %s: a strike doesn't change what an admin set by hand.", n, d.Status)
	}
	switch {
	case k.RecordOnly:
		return n + ", for the record only: no warning and no ban."
	case k.Effect == store.EffectWarning:
		return n + ": a warning."
	case k.Effect == store.EffectBan:
		return fmt.Sprintf("%s: a ban until %s.", n, banDay(k.Until))
	}
	return n + ": a ban without an end."
}

func statusText(d store.Standing) string {
	switch {
	case d.Status != store.StatusBanned:
		return d.Status.String()
	case d.BanStrike == 0:
		return "banned without an end (set by hand)"
	case d.BanUntil.IsZero():
		return "banned without an end (by a strike)"
	}
	return "banned until " + banDay(d.BanUntil) + " (by a strike)"
}

func strikeEffect(k store.Counted) string {
	switch {
	case !k.Withdrawn.IsZero():
		return "none"
	case k.RecordOnly:
		return "record only"
	case k.Effect == store.EffectBan:
		return "ban until " + banDay(k.Until)
	case k.Effect == store.EffectPermanent:
		return "ban without an end"
	}
	return "warning"
}

func (s *Site) adminStrikes(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil || id <= 0 {
		v.Error = "Choose an account."
		s.showAccounts(w, r, sess, v, http.StatusBadRequest, "")
		return
	}
	s.showStrikes(w, r, sess, v, http.StatusOK, strikesView{UserID: id})
}

// showStrikes writes the page of the account t.UserID; t holds what the form shows.
func (s *Site) showStrikes(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view, status int, t strikesView) {
	d, found, err := s.cfg.Store.Strikes(t.UserID)
	if err != nil || !found {
		v.Error, status = fmt.Sprintf("There is no account %d.", t.UserID), http.StatusNotFound
		if err != nil {
			v.Error, status = "The account store failed: "+err.Error(), http.StatusInternalServerError
		}
		s.showAccounts(w, r, sess, v, status, "")
		return
	}
	v.Title = "Strikes"
	t.Name, t.Status, t.Sum, t.MaxReason = d.Name, statusText(d), d.Sum, accounts.MaxReason
	t.Self, t.Deleted = d.UserID == sess.userID, d.Status == store.StatusDeleted
	if t.Points == 0 {
		t.Points = 1
	}
	for i := len(d.Strikes) - 1; i >= 0; i-- {
		k := d.Strikes[i]
		row := strikeRow{ID: k.ID, Given: day(k.Given), Points: k.Points, Reason: k.Reason, Match: k.Match, By: k.By,
			Effect: strikeEffect(k)}
		if !k.Withdrawn.IsZero() {
			row.Withdrawn = day(k.Withdrawn) + " by " + k.WithdrawnBy
		}
		if k.Effect == store.EffectWarning {
			row.Seen = "not seen yet"
			if !k.Seen.IsZero() {
				row.Seen = "seen " + day(k.Seen)
			}
		}
		t.Rows = append(t.Rows, row)
	}
	v.Admin.Strikes = &t
	s.adminRender(w, r, status, "admin_strikes", v)
}

// strikeRefusal is an action's error as the page says it, with its HTTP status.
func strikeRefusal(err error) (int, string) {
	switch {
	case errors.Is(err, store.ErrNoAccount):
		return http.StatusBadRequest, "there is no such account"
	case errors.Is(err, store.ErrNoStrike):
		return http.StatusBadRequest, "the account has no such strike"
	case errors.Is(err, store.ErrWithdrawn):
		return http.StatusBadRequest, "the strike is withdrawn already"
	}
	return http.StatusBadRequest, err.Error()
}

func (s *Site) adminGiveStrike(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	id, ok := formID(r, "id")
	if !ok {
		s.refuseAction(w, r, sess, v, func(st int) { s.showAccounts(w, r, sess, v, st, "") }, http.StatusBadRequest, "Choose an account.")
		return
	}
	t := strikesView{UserID: id, Reason: r.PostFormValue("reason"), Match: strings.TrimSpace(r.PostFormValue("match")),
		RecordOnly: r.PostFormValue("record") == "yes"}
	show := func(status int) { s.showStrikes(w, r, sess, v, status, t) }
	refuse := func(status int, text string) {
		s.refuseAction(w, r, sess, v, show, status, "Not given: "+text+".")
	}
	k := store.Strike{UserID: id, RecordOnly: t.RecordOnly}
	points, err := strconv.Atoi(r.PostFormValue("points"))
	if err != nil || points < 1 || points > store.MaxPoints {
		refuse(http.StatusBadRequest, "choose 1, 2 or 3 points")
		return
	}
	k.Points, t.Points = points, points
	if k.Reason, err = accounts.CheckReason(t.Reason); err != nil {
		refuse(http.StatusBadRequest, err.Error())
		return
	}
	t.Reason = k.Reason
	if t.Match != "" {
		if k.Match, err = strconv.ParseInt(t.Match, 10, 64); err != nil || k.Match <= 0 {
			refuse(http.StatusBadRequest, "the match number is a number, or empty")
			return
		}
	}
	who, now := actor(sess, r), s.cfg.Now()
	key := r.PostFormValue("confirm")
	if key == "" { // the first step
		p, err := accounts.PreviewStrike(s.cfg.Store, who, k, now)
		if err != nil {
			refuse(strikeRefusal(err))
			return
		}
		t.Preview, t.Key = strikeText(p.Before, p.Strike), p.Key()
		show(http.StatusOK)
		return
	}
	p, after, err := accounts.GiveStrike(s.cfg.Store, who, k, key, now)
	switch {
	case errors.Is(err, store.ErrStrikesChanged):
		t.Preview, t.Key = strikeText(p.Before, p.Strike), p.Key()
		s.refuseAction(w, r, sess, v, show, http.StatusConflict,
			"Not given: the account's strikes or its status changed in between. This is what the strike would do now.")
		return
	case err != nil:
		refuse(strikeRefusal(err))
		return
	}
	did := strikeText(p.Before, p.Strike)
	about := ""
	if k.Match != 0 {
		about = fmt.Sprintf(", match %d", k.Match)
	}
	target := accounts.AccountTarget(id, after.Name)
	s.audit(w, r, who, "strike", target, fmt.Sprintf("%d point(s)%s, reason %q: %s", k.Points, about, k.Reason, did))
	v.Done = fmt.Sprintf("Strike given to account %d %s. %s", id, after.Name, did)
	switch {
	case p.Applies:
		v.Done += s.endSessions(id, fmt.Sprintf("%s gave it a strike that bans", who))
	case p.Strike.Effect == store.EffectWarning && s.admin.cfg.Warn != nil && after.Status == store.StatusActive:
		if s.admin.cfg.Warn(id, k.Reason, accounts.StrikeNumber(p.Strike.Sum)) > 0 {
			v.Done += " The player is online and was told in the game."
		} else {
			v.Done += " The player isn't online; the launcher shows it at the next login."
		}
	}
	t = strikesView{UserID: id}
	show(http.StatusOK)
}

func (s *Site) adminWithdrawStrike(w http.ResponseWriter, r *http.Request, sess *adminSession, v *view) {
	id, ok := formID(r, "id")
	if !ok {
		s.refuseAction(w, r, sess, v, func(st int) { s.showAccounts(w, r, sess, v, st, "") }, http.StatusBadRequest, "Choose an account.")
		return
	}
	show := func(status int) { s.showStrikes(w, r, sess, v, status, strikesView{UserID: id}) }
	strike, ok := formID(r, "strike")
	if !ok {
		s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, "Choose a strike.")
		return
	}
	if r.PostFormValue("confirm") != "yes" {
		s.refuseAction(w, r, sess, v, show, http.StatusBadRequest, "Tick the box beside Withdraw to confirm.")
		return
	}
	who := actor(sess, r)
	before, after, err := accounts.WithdrawStrike(s.cfg.Store, who, id, strike, s.cfg.Now())
	if err != nil {
		status, text := strikeRefusal(err)
		s.refuseAction(w, r, sess, v, show, status, "Not withdrawn: "+text+".")
		return
	}
	var k store.Counted
	for _, x := range after.Strikes {
		if x.ID == strike {
			k = x
		}
	}
	did := fmt.Sprintf("the strikes left add up to %d, the account is %s", after.Sum, statusText(after))
	if b := statusText(before); b != statusText(after) {
		did += " (was " + b + ")"
	}
	s.audit(w, r, who, "withdraw strike", accounts.AccountTarget(id, after.Name),
		fmt.Sprintf("strike %d, %d point(s), reason %q: %s", strike, k.Points, k.Reason, did))
	v.Done = fmt.Sprintf("Strike withdrawn from account %d %s: %s.", id, after.Name, did)
	show(http.StatusOK)
}
