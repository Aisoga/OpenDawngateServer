package blaze

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
)

// UnratedProfileKey is the server setting that marks RecountUnrated as done (as rating.SeedKey marks the rating's
// seed): its value says what the recount found.
const UnratedProfileKey = "profile_unrated_recount"

// recountPage is how many stored matches the recount reads at a time.
const recountPage = store.MaxMatchPage

// RecountReport is what RecountUnrated did.
type RecountReport struct {
	Already  bool   // the mark was there: nothing done
	Mark     string // the mark's value (the earlier recount's, when Already)
	Matches  int    // Unrated matches found
	Seats    int    // players' games added to a profile
	Accounts int    // accounts changed
	Missing  int    // accounts the matches name that no longer exist (left out)
}

// String is the report for the server's log.
func (r RecountReport) String() string {
	if r.Already {
		return "recounted before (" + r.Mark + ")"
	}
	return r.Mark
}

// errRecountContent: without the content no noun has a shaper, and the mark would make that loss permanent.
var errRecountContent = errors.New("no content to tell the shapers by (done at the next start that has it)")

// RecountUnrated adds the custom games their admin made Unrated to the stored profiles (the Profile's All Modes and the
// main menu's wins) once (UNRATEDPROFILE). From PROFILE2 on applyGame and applyLeft left those games out, in every
// release that had the Unrated toggle (both came with v0.21), so each stored Unrated match is missing from its players'
// profiles exactly once. Each is added as it would have been then: ApplyPlayerStats, and ImportHistory on the day it
// ended. Ratings, the Leaderboard's counts, XP and rewards are untouched. Everything is written in one transaction with
// the mark UnratedProfileKey; with the mark already set it does nothing. It must run before the server takes players
// (a game that ends after it is already counted by applyGame).
func RecountUnrated(st *store.Store, c *content.Content, now time.Time) (RecountReport, error) {
	if v, _, found, err := st.Setting(UnratedProfileKey); err != nil {
		return RecountReport{}, err
	} else if found {
		return RecountReport{Already: true, Mark: v}, nil
	}
	type game struct {
		ended   time.Time
		seconds float64
		seat    store.MatchSeat
	}
	var rep RecountReport
	games := map[int64][]game{} // by account, oldest first
	for after := int64(0); ; {
		ms, err := st.MatchesAfter(after, recountPage)
		if err != nil {
			return RecountReport{}, err
		}
		for _, m := range ms {
			after = m.ID
			if !m.Unrated {
				continue
			}
			rep.Matches++
			for _, s := range m.Seats {
				if !s.Bot && s.UserID != 0 {
					games[s.UserID] = append(games[s.UserID], game{m.Ended, float64(m.DurationMs) / 1000, s})
				}
			}
		}
		if len(ms) < recountPage {
			break
		}
	}
	if len(games) > 0 && c == nil {
		return RecountReport{}, errRecountContent
	}
	var ids []int64
	for _, id := range slices.Sorted(maps.Keys(games)) {
		if _, ok := st.Account(id); ok {
			ids = append(ids, id)
			rep.Seats += len(games[id])
		} else {
			rep.Missing++
		}
	}
	rep.Accounts = len(ids)
	rep.Mark = fmt.Sprintf("%d Unrated matches, %d games added to %d profiles", rep.Matches, rep.Seats, rep.Accounts)
	if rep.Missing > 0 {
		rep.Mark += fmt.Sprintf(", %d accounts no longer exist", rep.Missing)
	}
	rep.Mark += ", at " + now.UTC().Format(time.RFC3339)
	err := st.UpdateMany(ids, func(a *store.Account) {
		for _, g := range games[a.UserID] {
			stats := seatGame(g.seat)
			shaper, _ := c.ShaperOf(g.seat.Noun)
			a.Stats[progress.PlayerStats] = progress.ApplyPlayerStats(a.Stats[progress.PlayerStats], g.seat.Won, stats)
			a.History = progress.ImportHistory(a.History, now, g.ended, shaper, int64(g.seat.Role), g.seat.Won, stats, g.seconds)
		}
	}, UnratedProfileKey, rep.Mark, now)
	if err != nil {
		return RecountReport{}, err
	}
	return rep, nil
}
