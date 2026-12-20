package store

import (
	"errors"
	"fmt"
	"time"
)

// The stored matches of modded games whose shapers are a mod's own records (blaze.RepairModShapers; SHAPERFIX).

// ModdedMatches returns the matches played with a mod (Match.Mod set) after the match after (0 = from the first),
// oldest first, at most limit, paged and filled as MatchesAfter's. A match without a mod is never returned.
func (s *Store) ModdedMatches(after int64, limit int) ([]Match, error) {
	_, limit = page(0, limit)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.matches(`SELECT `+matchColumns+` FROM matches WHERE id > ? AND mod <> '' ORDER BY id LIMIT ?`,
		max(after, 0), limit)
}

// SeatNoun is a stored seat's noun to replace: Old by New in match_seats.noun, and StatsNew (0 = leave it) for the
// "noun" of the seat's stats.
type SeatNoun struct {
	MatchID  int64
	Seat     int
	Old, New uint32
	StatsNew uint32
}

// ErrSeatChanged is returned by RepairSeatNouns for a seat that isn't stored with its Old noun.
var ErrSeatChanged = errors.New("store: no such seat with that noun")

// RepairSeatNouns replaces the seats' nouns, changes the accounts in userIDs through fn (as UpdateMany) and sets the
// server setting key to value, all in one transaction: either all of it is stored or nothing is. With key already set
// it does nothing and returns false.
func (s *Store) RepairSeatNouns(seats []SeatNoun, userIDs []int64, fn func(a *Account), key, value string,
	now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var marked int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM server_settings WHERE key = ?`, key).Scan(&marked); err != nil {
		return false, err
	}
	if marked > 0 {
		return false, nil
	}
	for _, x := range seats {
		res, err := tx.Exec(`UPDATE match_seats SET noun = ?1,
			stats = CASE WHEN ?2 = 0 THEN stats ELSE json_replace(stats, '$.noun', ?2) END
			WHERE match_id = ?3 AND seat = ?4 AND noun = ?5`, int64(x.New), int64(x.StatsNew), x.MatchID, x.Seat, int64(x.Old))
		if err != nil {
			return false, fmt.Errorf("match %d seat %d: %w", x.MatchID, x.Seat, err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return false, err
		} else if n != 1 {
			return false, fmt.Errorf("match %d seat %d: %w", x.MatchID, x.Seat, ErrSeatChanged)
		}
	}
	if err := updateMany(tx, userIDs, fn, key, value, now); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
