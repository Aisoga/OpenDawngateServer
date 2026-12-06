package blaze

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
)

// The Waypoints income from games (M36, ECON4): a finished game pays Waypoints (the paid currency, the account's PC)
// next to Destiny, by progress.WaypointRules, decided by the server alone. The original never paid Waypoints for
// playing; the rule is ours.
//
//   - The inputs come from the server's own view of the game (persist, incomeLocked): the minutes are the smaller of
//     finishGame's durationMs and the server's clock since the game went IN_GAME; k is 1 for a game that counts for the
//     Leaderboard (hostedGame.ranked: not practice, not a practice group's or a bots game, not unrated, no rules, no
//     map's or lobby's victory) with humans on both teams; a player not in the game at its end gets nothing. A host's
//     own rewards (playerFinish.rewards) never carry Waypoints: a region's host machine is paid from the same numbers.
//   - The grant is part of grantRewards's store update, next to Destiny: a.PC grows and a ledger row "reward" (currency
//     waypoints) with Ref = the game's key (gameRef: this server run and the Blaze game id) records it. The key is known
//     at applyGame, before the match history's id exists (storeMatch runs after persist). A second finish of the same
//     game makes the whole update fail with store.ErrLedgerDone: nothing of it is stored again. A game that pays nothing
//     writes no row.
//   - A matchmade game's rewards wait for the karma vote (D8c); its Waypoints come with them (applyRewards), from the
//     inputs taken at finishGame.
//   - The seat's earnings (Destiny and Waypoints) go into the match history (store.MatchSeat.Earned; a held reward's by
//     SetSeatEarned once granted) for the later "+N Waypoints" line.
//   - A new account starts with IncomeStartPC Waypoints and a ledger row "start" (grant, account.go) when the income
//     is on (dgserver: unless --start-pc is given).
//
// With the income off (the default) nothing of this runs: no Waypoints, no ledger rows, no seat earnings.

// Income is the Waypoints income's settings: Enabled (on only with the economy) and the numbers (dgserver
// --waypoints-per-minute, --waypoints-minutes-cap, --waypoints-win, --waypoints-first-win,
// --waypoints-practice-factor, --waypoints-min-minutes, --waypoints-daily-cap).
type Income struct {
	Enabled bool
	progress.WaypointRules
}

// DefaultIncome is the income off, with the default numbers.
func DefaultIncome() Income { return Income{WaypointRules: progress.DefaultWaypointRules()} }

// IncomeStartPC is a new account's Waypoints with the income on (dgserver's --start-pc given by hand wins): not 0,
// since the client's own "Waypoints balance has increased" notification fires only when the balance grows from a
// non-zero value (LobbyState_HandleMessage 0x00546A40 shows it only for oldPC != 0).
const IncomeStartPC = 100

// StartRef is the start balance's ledger ref: once per account.
const StartRef = "start"

// newRunKey is a server run's key: its start time and a random number (the Blaze game ids restart at 1 in every run).
func newRunKey(now time.Time) string {
	return fmt.Sprintf("%s-%08x", now.UTC().Format("20060102T150405Z"), rand.Uint32())
}

// gameRef is the key of a game's Waypoints grant (the ledger row's ref): "game <run>/<Blaze game id>".
func (s *Server) gameRef(gameID int64) string { return fmt.Sprintf("game %s/%d", s.run, gameID) }

// gameIncome is a finished game's inputs to the income that are the same for every player (persist).
type gameIncome struct {
	minutes float64 // progress.PaidMinutes
	full    bool    // k = 1
	ref     string  // gameRef
}

// incomeLocked is the finished game's income inputs (hg.mu held): ranked is hostedGame.ranked.
func (hg *hostedGame) incomeLocked(f gmshost.FinishGame, ranked bool) gameIncome {
	var server time.Duration
	if !hg.inGameAt.IsZero() {
		server = hg.s.Now().Sub(hg.inGameAt)
	}
	var humans [2]bool
	for _, hp := range hg.players {
		if hp.joined && (hp.p.Team == 0 || hp.p.Team == 1) {
			humans[hp.p.Team] = true
		}
	}
	return gameIncome{minutes: progress.PaidMinutes(f.DurationMs, server), full: ranked && humans[0] && humans[1],
		ref: hg.s.gameRef(hg.game.ID)}
}

// incomeToday is what the account got from games this UTC day (its ledger's reward rows), for the daily cap; 0 without
// a cap or with the income off. A store error counts as the cap reached (nothing more is paid).
func (s *Server) incomeToday(userID int64, today string) uint32 {
	if !s.Income.Enabled || s.Income.DailyCap == 0 {
		return 0
	}
	n, err := s.Store.LedgerDaySum(userID, store.LedgerReward, store.CurrencyWaypoints, today)
	if err != nil {
		s.Log.Logf("blaze", "   (account %d: today's Waypoints unknown, counted as the daily cap: %v)", userID, err)
		return s.Income.DailyCap
	}
	return uint32(min(max(n, 0), math.MaxUint32))
}

// grantIncome adds the game's Waypoints to the account and r, with the ledger row (grantRewards, inside the store
// update; g.FirstWin already decided), and returns the log text; "" with the income off.
func (s *Server) grantIncome(a *store.Account, g progress.Game, r *progress.Rewards, earnedToday uint32) string {
	in := s.Income
	if !in.Enabled {
		return ""
	}
	full := in.For(g)
	w := min(in.Capped(full, earnedToday), math.MaxUint32-a.PC)
	text := in.describe(g, full, w, earnedToday)
	r.Waypoints = w
	if w == 0 {
		return text
	}
	a.PC += w
	a.NewLedger = append(a.NewLedger, store.LedgerEntry{Time: s.Now(), Kind: store.LedgerReward,
		Currency: store.CurrencyWaypoints, Delta: int64(w), Ref: g.Ref, Note: text})
	return text
}

// describe is the log text (and the ledger note) of a game's Waypoints: w paid of full (before the daily cap).
func (in Income) describe(g progress.Game, full, w, earnedToday uint32) string {
	switch {
	case g.LeftEarly:
		return "none (not in the game at its end)"
	case g.PaidMinutes <= 0:
		return "none (no match length the server saw)"
	case g.PaidMinutes < in.MinMinutes:
		return fmt.Sprintf("none (%.1f minutes, under %g)", g.PaidMinutes, in.MinMinutes)
	}
	outcome := "lost"
	if g.Won {
		outcome = "won"
		if g.FirstWin {
			outcome = "won, the first win of the day"
		}
	}
	text := fmt.Sprintf("%d (%.1f minutes paid, %s, k %g", w, min(g.PaidMinutes, in.MinutesCap), outcome, in.K(g))
	if in.DailyCap > 0 {
		text += fmt.Sprintf("; %d of the daily cap %d before", earnedToday, in.DailyCap)
		if w < full {
			text += fmt.Sprintf(", %d cut", full-w)
		}
	}
	return text + ")"
}

// recordEarned stores what a held reward (D8c, grantHeld) paid on the player's seat in the match history, with the
// income on and the match stored.
func (hg *hostedGame) recordEarned(userID int64, r progress.Rewards) {
	s := hg.s
	if !s.Income.Enabled {
		return
	}
	hg.mu.Lock()
	id := hg.historyID
	hg.mu.Unlock()
	if id == 0 {
		return
	}
	if err := s.Store.SetSeatEarned(id, userID, store.SeatEarned{Destiny: r.Destiny, Waypoints: r.Waypoints}); err != nil {
		s.Log.Logf("blaze", "   (account %d: game %d earnings not recorded in match %d: %v)", userID, hg.game.ID, id, err)
	}
}
