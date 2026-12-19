package store

import (
	"database/sql"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The game types a rating is kept for (M30, MMR1; internal/rating's ModeOf decides a match's type): the standard game
// (PvP matchmaking, a custom game with the default rules), the draft (exactly the rules preset "draft") and any other
// custom game. Each type has its own Glicko-2 rating per account and its own Leaderboard ranking (RatingLeaderboard).
const (
	ModeStandard = "standard"
	ModeDraft    = "draft"
	ModeCustom   = "custom"
)

// RatingModes are the game types in the Leaderboard's order.
var RatingModes = []string{ModeStandard, ModeDraft, ModeCustom}

// IsRatingMode reports whether mode is one of RatingModes.
func IsRatingMode(mode string) bool { return slices.Contains(RatingModes, mode) }

// A mod's board (MODRATE): a custom game played with a mod rates only in its mod's own board, "mod:<id>", a rating type
// beside the three (the same tables: mode_ratings, mode_rating_days, History.ModeRatings, HistoryDay.ModeRated; no
// schema change). The board is the mod's id, not its version: a rating is about a mode, so a new version of a mod keeps
// its ratings (dgserver's --reset-mod-rating clears a board by hand).
const ModBoardPrefix = "mod:"

// modIDRE is a mod's id (modc's and mods' rule).
var modIDRE = regexp.MustCompile(`\A[a-z0-9_]{2,24}\z`)

// ModBoard is the board of the mod id ("mod:<id>").
func ModBoard(id string) string { return ModBoardPrefix + id }

// ModBoardID is the mod's id of a mod's board; ok is false for anything else (a type, a malformed id).
func ModBoardID(board string) (id string, ok bool) {
	id, ok = strings.CutPrefix(board, ModBoardPrefix)
	return id, ok && modIDRE.MatchString(id)
}

// IsModBoard reports whether board is a mod's board with a well-formed id.
func IsModBoard(board string) bool {
	_, ok := ModBoardID(board)
	return ok
}

// IsRatingBoard reports whether board is a rating type (RatingModes) or a mod's board.
func IsRatingBoard(board string) bool { return IsRatingMode(board) || IsModBoard(board) }

// RatedModBoards are the mods' ids whose boards have at least one rated account (a mode_ratings row), sorted.
func (s *Store) RatedModBoards() ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	err := each(s.db, func(r *sql.Rows) error {
		var board string
		if err := r.Scan(&board); err != nil {
			return err
		}
		if id, ok := ModBoardID(board); ok {
			out = append(out, id)
		}
		return nil
	}, `SELECT DISTINCT mode FROM mode_ratings WHERE substr(mode, 1, 4) = ? ORDER BY mode`, ModBoardPrefix)
	return out, err
}

// ResetModBoard deletes every rating and history day of the mod id's board (dgserver's --reset-mod-rating) and sets the
// server setting key to value(the number of accounts that had a rating in it) (key "" = none), in one transaction. It
// returns that number.
func (s *Store) ResetModBoard(id, key string, value func(accounts int) string, now time.Time) (int, error) {
	if !modIDRE.MatchString(id) {
		return 0, fmt.Errorf("store: no mod id %q", id)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`DELETE FROM mode_ratings WHERE mode = ?`, ModBoard(id))
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM mode_rating_days WHERE mode = ?`, ModBoard(id)); err != nil {
		return 0, err
	}
	if key != "" {
		if _, err := tx.Exec(`INSERT INTO server_settings (key, value, changed) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value, changed = excluded.changed`, key, value(int(n)),
			now.UTC().Format(timeFormat)); err != nil {
			return 0, err
		}
	}
	return int(n), tx.Commit()
}

// ModeDay is one history day's rated games of one game type other than the standard (HistoryDay.ModeRated): the
// day's rated games and wins and the type's rating before its first rated game that day.
type ModeDay struct {
	Rated        GamesWon `json:"rated"`
	RatingBefore float64  `json:"ratingBefore"`
}

// RatingIn is the account's rating in game type mode (History.Rating for the standard game; the zero Rating for a type
// without a rated game: use OrStart).
func (h History) RatingIn(mode string) Rating {
	if mode == ModeStandard || mode == "" {
		return h.Rating
	}
	return h.ModeRatings[mode]
}

// SetRatingIn sets the account's rating in game type mode (mode one of RatingModes); the zero Rating removes another
// type's entry (no rated game of it).
func (h *History) SetRatingIn(mode string, r Rating) {
	if mode == ModeStandard || mode == "" {
		h.Rating = r
		return
	}
	if r == (Rating{}) {
		delete(h.ModeRatings, mode)
		if len(h.ModeRatings) == 0 {
			h.ModeRatings = nil
		}
		return
	}
	if h.ModeRatings == nil {
		h.ModeRatings = map[string]Rating{}
	}
	h.ModeRatings[mode] = r
}

// RatedIn is the day's rated games and wins in game type mode and the rating before its first one (valid when
// games > 0).
func (d HistoryDay) RatedIn(mode string) ModeDay {
	if mode == ModeStandard || mode == "" {
		return ModeDay{Rated: d.Rated, RatingBefore: d.RatingBefore}
	}
	return d.ModeRated[mode]
}

// SetRatedIn sets the day's rated part in game type mode; an empty one (no games) removes the type's entry.
func (d *HistoryDay) SetRatedIn(mode string, md ModeDay) {
	if mode == ModeStandard || mode == "" {
		d.Rated, d.RatingBefore = md.Rated, md.RatingBefore
		return
	}
	if md.Rated.Games == 0 {
		delete(d.ModeRated, mode)
		if len(d.ModeRated) == 0 {
			d.ModeRated = nil
		}
		return
	}
	if d.ModeRated == nil {
		d.ModeRated = map[string]ModeDay{}
	}
	d.ModeRated[mode] = md
}

// loadModeRatings reads the account's draft and custom ratings and its history days' rated parts of them (after
// loadHistory). A day row whose day the history no longer keeps is left out.
func loadModeRatings(q querier, a *Account) error {
	err := each(q, func(r *sql.Rows) error {
		var mode string
		var rt Rating
		if err := r.Scan(&mode, &rt.Value, &rt.RD, &rt.Vol, &rt.Games, &rt.Wins); err != nil {
			return err
		}
		a.History.SetRatingIn(mode, rt)
		return nil
	}, `SELECT mode, rating, rd, vol, games, wins FROM mode_ratings WHERE user_id = ? AND mode <> ?`, a.UserID,
		ModeStandard)
	if err != nil || len(a.History.Days) == 0 {
		return err
	}
	byDay := map[string]int{}
	for i, d := range a.History.Days {
		byDay[d.Day] = i
	}
	return each(q, func(r *sql.Rows) error {
		var day, mode string
		var md ModeDay
		if err := r.Scan(&day, &mode, &md.Rated.Games, &md.Rated.Wins, &md.RatingBefore); err != nil {
			return err
		}
		if i, ok := byDay[day]; ok && mode != ModeStandard {
			a.History.Days[i].SetRatedIn(mode, md)
		}
		return nil
	}, `SELECT day, mode, rated_games, rated_wins, rating_before FROM mode_rating_days WHERE user_id = ?`, a.UserID)
}

// saveModeRatings writes the account's draft and custom ratings and its days' rated parts of them when they changed
// (save's history block).
func saveModeRatings(w *writer, before, a *Account) {
	if !maps.Equal(before.History.ModeRatings, a.History.ModeRatings) {
		modes := slices.Sorted(maps.Keys(a.History.ModeRatings))
		w.replace("mode_ratings", `INSERT INTO mode_ratings (user_id, mode, rating, rd, vol, games, wins)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, len(modes), func(i int) []any {
			rt := a.History.ModeRatings[modes[i]].OrStart()
			return []any{a.UserID, modes[i], rt.Value, rt.RD, rt.Vol, rt.Games, rt.Wins}
		})
	}
	if !reflect.DeepEqual(modeDays(before.History), modeDays(a.History)) {
		rows := modeDays(a.History)
		w.replace("mode_rating_days", `INSERT INTO mode_rating_days (user_id, day, mode, rated_games, rated_wins,
			rating_before) VALUES (?, ?, ?, ?, ?, ?)`, len(rows), func(i int) []any {
			return append([]any{a.UserID}, rows[i]...)
		})
	}
}

// modeDays are h's days' rated parts of the other types as rows (day, mode, games, wins, rating before), in order.
func modeDays(h History) [][]any {
	var rows [][]any
	for _, d := range h.Days {
		for _, mode := range slices.Sorted(maps.Keys(d.ModeRated)) {
			md := d.ModeRated[mode]
			if md.Rated.Games == 0 {
				continue
			}
			rows = append(rows, []any{d.Day, mode, md.Rated.Games, md.Rated.Wins, md.RatingBefore})
		}
	}
	return rows
}

// checkMode refuses a board that isn't one of RatingModes or a mod's board (MODRATE).
func checkMode(mode string) error {
	if !IsRatingBoard(mode) {
		return fmt.Errorf("store: no rating type %q", mode)
	}
	return nil
}
