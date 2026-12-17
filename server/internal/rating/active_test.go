package rating

import (
	"reflect"
	"testing"

	"dawngate/server/internal/store"
)

// RatedGamesBy counts a rated game once per human (each account once, a leaver too) of every type, and nothing for a
// game Judge doesn't rate (practice, unrated by the admin, uneven teams, no winner) or for a bot.
func TestRatedGamesBy(t *testing.T) {
	leaver := match("pvp", 2, 1, 1)
	leaver.Seats[0].Left = true
	twice := match("pvp", 1, 1, 1)
	twice.Seats = append(twice.Seats, store.MatchSeat{Seat: 10, Team: 1, UserID: 1, PersonaID: 2001}) // a second seat
	unrated := withRules(match("custom", 1, 1, 1), `{"pick":"draft"}`)
	unrated.Unrated = true
	got := RatedGamesBy([]store.Match{
		match("pvp", 1, 1, 1), // standard: 1 and 101
		withRules(match("custom", 2, 2, 2), `{"pick":"draft"}`),  // draft: 1, 2, 101, 102
		withRules(match("custom", 1, 1, 1), `{"pick":"random"}`), // custom: 1 and 101
		leaver, // the leaver (1) keeps the game
		twice,  // one game for 1, whatever its seats
		match("practice", 1, 1, 1), match("practiceGroup", 1, 1, 1), match("pvp", 1, 2, 1), match("pvp", 0, 1, 1), unrated,
	})
	want := map[int64]int{1: 5, 101: 5, 2: 1, 102: 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := RatedGamesBy(nil); len(got) != 0 {
		t.Errorf("no matches: %v", got)
	}
}
