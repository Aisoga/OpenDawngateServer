package blaze

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/fire"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
)

// lbMatch is a finished 1 v 1 match (two humans, eight bots) of the users a (team 1, the winner) and b, ending at end,
// with the given kind and rules.
func lbMatch(end string, kind, rules string, a, b store.Account) store.Match {
	at, err := time.Parse(time.RFC3339Nano, end)
	if err != nil {
		panic(err)
	}
	m := store.Match{GameID: 1, Kind: kind, Mode: kind, Level: HostedLevel, Winner: 1, Reason: "guardian",
		Started: at.Add(-20 * time.Minute), Ended: at, DurationMs: 1200000, Rules: rules}
	for i := 0; i < 10; i++ {
		st := store.MatchSeat{Seat: i, Team: 1 + i/5, Bot: true}
		if i == 0 || i == 5 {
			acc := a
			if i == 5 {
				acc = b
			}
			st.Bot, st.UserID, st.PersonaID = false, acc.UserID, acc.Personas[0].ID
		}
		m.Seats = append(m.Seats, st)
	}
	return m
}

// lbAccounts makes n accounts u1@example.com ... in s's store.
func lbAccounts(t *testing.T, s *Server, n int) []store.Account {
	t.Helper()
	out := make([]store.Account, n)
	for i := range out {
		a, _, err := s.Store.Login("u"+string(rune('1'+i))+"@example.com", time.Unix(testTime, 0))
		if err != nil {
			t.Fatal(err)
		}
		out[i] = a
	}
	return out
}

// The activity rule's accounts (LeaderboardActive): 3 rated games in the 28 UTC days up to today, by the day the match
// ended in UTC (the window's first day in, the day before out, today in, tomorrow out), games of every type counting
// together, games that weren't rated not at all; the ranking before a day asks the 28 days before it; 0 games is off.
func TestLeaderboardActive(t *testing.T) {
	s := NewServer(logging.New(&bytes.Buffer{}), "127.0.0.1", 17502)
	s.Now = func() time.Time { return time.Date(2026, 12, 14, 0, 30, 0, 0, time.UTC) } // just after midnight UTC
	u := lbAccounts(t, s, 8)
	const draft, other = `{"pick":"draft"}`, `{"pick":"random"}`
	for _, m := range []store.Match{
		// u1, u2: just inside (the window's first moment, 2026-11-17 00:00 UTC), one today: 3 each
		lbMatch("2026-11-17T00:00:00Z", "pvp", "", u[0], u[1]),
		lbMatch("2026-12-01T10:00:00Z", "pvp", "", u[0], u[1]),
		lbMatch("2026-12-14T00:10:00Z", "pvp", "", u[1], u[0]),
		// u3, u4: one just outside (23:59:59 UTC the day before, though 01:59 on 11-17 in UTC+2): 2 each
		lbMatch("2026-11-17T01:59:59+02:00", "pvp", "", u[2], u[3]),
		lbMatch("2026-12-01T10:00:00Z", "pvp", "", u[2], u[3]),
		lbMatch("2026-12-02T10:00:00Z", "pvp", "", u[3], u[2]),
		// u5, u6: a standard, a draft and a custom game: 3 of any type
		lbMatch("2026-12-03T10:00:00Z", "custom", "", u[4], u[5]),
		lbMatch("2026-12-04T10:00:00Z", "custom", draft, u[4], u[5]),
		lbMatch("2026-12-05T10:00:00Z", "custom", other, u[5], u[4]),
		// u7, u8: three games none of them rated (practice, a practice group's, unrated by the admin) and one tomorrow
		lbMatch("2026-12-06T10:00:00Z", "practice", "", u[6], u[7]),
		lbMatch("2026-12-07T10:00:00Z", "practiceGroup", "", u[6], u[7]),
		func() store.Match {
			m := lbMatch("2026-12-08T10:00:00Z", "custom", "", u[6], u[7])
			m.Unrated = true
			return m
		}(),
		lbMatch("2026-12-15T00:00:00Z", "pvp", "", u[6], u[7]),
		lbMatch("2026-12-10T10:00:00Z", "pvp", "", u[6], u[7]),
		lbMatch("2026-12-11T10:00:00Z", "pvp", "", u[6], u[7]),
	} {
		if _, err := s.Store.InsertMatch(m); err != nil {
			t.Fatal(err)
		}
	}
	set := func(users ...int) map[int64]bool {
		out := map[int64]bool{}
		for _, i := range users {
			out[u[i].UserID] = true
		}
		return out
	}
	check := func(what, excludeFrom string, want map[int64]bool) {
		t.Helper()
		got, err := s.LeaderboardActive(excludeFrom)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v %v, want %v", what, got, err, want)
		}
	}
	if only, err := s.LeaderboardActive(""); only != nil || err != nil {
		t.Errorf("NewServer: the rule isn't off: %v %v", only, err)
	}
	s.LeaderboardActiveGames, s.LeaderboardActiveDays = LeaderboardActiveGamesDefault, LeaderboardActiveDaysDefault
	check("now", "", set(0, 1, 4, 5))
	// the ranking before today (SkillDaily POFF 1): 2026-11-16 to 12-13: u1, u2 lose today's game, u3, u4 gain 11-16's
	check("before today", "2026-12-14", set(2, 3, 4, 5))
	s.LeaderboardActiveGames, s.LeaderboardActiveDays = 2, 1 // today only: u1 and u2 have one game
	check("2 games today", "", set())
	s.LeaderboardActiveGames = 1
	check("1 game today", "", set(0, 1))
	s.LeaderboardActiveGames, s.LeaderboardActiveDays = 4, 28
	check("4 games", "", set())
	s.LeaderboardActiveGames = 0
	check("off", "", nil)
	s.LeaderboardActiveGames = 3
	if _, err := s.LeaderboardActive("not a day"); err == nil {
		t.Error("a bad day: no error")
	}
}

// The Leaderboard with the rule (LBACTIVE): the rule off (NewServer's, and 0 games) answers exactly the bytes of the
// ranking without it; on, an account above the others but without 3 rated games in 28 days is left out of 'Skill' and
// 'SkillDaily' alike, in both the rating and the wins ranking, and the log says how many accounts are active.
func TestLeaderboardActiveSession(t *testing.T) {
	for _, byRating := range []bool{true, false} {
		var off, on [2][]byte // 'Skill' and 'SkillDaily' replies
		for _, games := range []int{0, 3} {
			ps := newPipeSessionWith(t, func(s *Server) {
				s.RatingLeaderboard, s.LeaderboardActiveGames, s.LeaderboardActiveDays = byRating, games, 28
				seedRating(t, s, "player@example.com", store.Rating{Value: 1611.6, RD: 90, Vol: 0.06, Games: 12, Wins: 7}, nil, 1002)
				seedRating(t, s, "second@example.com", store.Rating{Value: 1688.2, RD: 80, Vol: 0.06, Games: 13, Wins: 9},
					&store.HistoryDay{Rated: store.GamesWon{Games: 3, Wins: 3}, RatingBefore: 1590.4}, 1001)
				seedRating(t, s, "third@example.com", store.Rating{Value: 1900, RD: 200, Vol: 0.06, Games: 40, Wins: 30}, nil, 0)
				var accts []store.Account
				for _, e := range []string{"player@example.com", "second@example.com"} {
					a, _, err := s.Store.Login(e, time.Unix(testTime, 0)) // seedRating's account
					if err != nil {
						t.Fatal(err)
					}
					accts = append(accts, a)
				}
				end := time.Unix(testTime, 0).UTC().Add(-48 * time.Hour).Format(time.RFC3339)
				for range 3 { // player and second: 3 rated games two days ago; third none
					if _, err := s.Store.InsertMatch(lbMatch(end, "pvp", "", accts[0], accts[1])); err != nil {
						t.Fatal(err)
					}
				}
			})
			ps.loginAs("player@example.com", 1)
			got := &off
			if games > 0 {
				got = &on
			}
			ps.send(ComponentStats, CmdStatsGetLeaderboard, 10, ps.request("getleaderboard_request"))
			got[0] = ps.readReply(ComponentStats, CmdStatsGetLeaderboard, 10)
			ps.send(ComponentStats, CmdStatsGetLeaderboard, 11, ps.request("getleaderboard_daily_request"))
			got[1] = ps.readReply(ComponentStats, CmdStatsGetLeaderboard, 11)
			log := ps.close()
			if want := "active only: 2 account(s) with 3+ rated games in 28 days"; strings.Contains(log, want) != (games > 0) {
				t.Errorf("rating %v, games %d: the log's activity note:\n%s", byRating, games, log)
			}
		}
		third := []byte("third")
		for i := range 2 {
			if !bytes.Contains(off[i], third) || bytes.Contains(on[i], third) {
				t.Errorf("rating %v, reply %d: third off %v, on %v", byRating, i, bytes.Contains(off[i], third),
					bytes.Contains(on[i], third))
			}
		}
		if byRating { // on: TestRatingLeaderboardSession's two rows; off: the ranking as before LBACTIVE, third first
			rows := []store.LeaderRow{
				{PersonaID: store.FirstPersonaID + 2, Name: "third" + RatingMark(1900), Games: 40, Wins: 30, Skill: 1900},
				{PersonaID: store.FirstPersonaID + 1, Name: "second" + RatingMark(1688), Games: 13, Wins: 9, Shaper: 1001, Skill: 1688},
				{PersonaID: store.FirstPersonaID, Name: "player" + RatingMark(1612), Games: 12, Wins: 7, Shaper: 1002, Skill: 1612}}
			if !bytes.Equal(on[0], LeaderboardReply(rows[1:], 1)) {
				t.Errorf("on: the reply isn't the two active accounts'")
			}
			if !bytes.Equal(off[0], LeaderboardReply(rows, 1)) {
				t.Errorf("off: the reply isn't the three accounts'")
			}
		}
	}
}

// readReply reads the next frame, which must be the reply id to comp/cmd, and returns its payload.
func (ps *pipeSession) readReply(comp, cmd uint16, id uint32) []byte {
	ps.t.Helper()
	f := ps.next("a getLeaderboard reply")
	if f.Component != comp || f.Command != cmd || f.Type != fire.Reply || f.ID != id {
		ps.t.Fatalf("got %+v, want the reply %d to %d/%d", f, id, comp, cmd)
	}
	return f.Payload
}
