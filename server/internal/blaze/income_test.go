package blaze

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// incomeSession is a logged-in pipe session with content, the income on or off, and a clock the test moves (Unix
// seconds in now).
func incomeSession(t *testing.T, on bool, now *atomic.Int64, setup func(s *Server)) *pipeSession {
	ps := newPipeSessionWith(t, func(s *Server) {
		s.Content = loadFixtureContent(t)
		s.Rand = fixedRand(0.5)
		s.Income.Enabled = on
		s.Now = func() time.Time { return time.Unix(now.Load(), 0) }
		if setup != nil {
			setup(s)
		}
	})
	ps.login(0, "extendeddataupdate_notification")
	return ps
}

// ledgerOf is the account's whole ledger, newest first.
func ledgerOf(t *testing.T, s *Server, userID int64) []store.LedgerEntry {
	t.Helper()
	rows, err := s.Store.Ledger(userID, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// With the income off a game pays no Waypoints and writes no ledger row; the start balance has no row either.
func TestIncomeOff(t *testing.T) {
	var now atomic.Int64
	now.Store(testTime)
	ps := incomeSession(t, false, &now, nil)
	defer ps.close()
	g := progress.Game{Won: true, Seconds: 1500, PaidMinutes: 25, FullRate: true, Ref: "game r/1"}
	acct, res, err := ps.srv.applyGame(store.FirstUserID, g, nil, nil, false, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if acct.PC != DefaultStartPC || res.Rewards.Waypoints != 0 || res.Income != "" {
		t.Errorf("income off: PC %d, Waypoints %d, income %q", acct.PC, res.Rewards.Waypoints, res.Income)
	}
	if rows := ledgerOf(t, ps.srv, store.FirstUserID); len(rows) != 0 {
		t.Errorf("income off: ledger rows %+v", rows)
	}
}

// With the income on: a new account's start balance has its ledger row; a finished game pays by the formula with a
// keyed reward row; the same game finishing again stores nothing (ErrLedgerDone: not the Waypoints, not the XP); the
// first win of the day pays once; a player who left and a game under 10 minutes pay nothing.
func TestIncomeGames(t *testing.T) {
	var now atomic.Int64
	now.Store(testTime)
	ps := incomeSession(t, true, &now, func(s *Server) { s.Policy.StartPC = IncomeStartPC })
	defer ps.close()
	s := ps.srv
	acct, _ := s.Store.Account(store.FirstUserID)
	rows := ledgerOf(t, s, store.FirstUserID)
	if acct.PC != IncomeStartPC || len(rows) != 1 || rows[0].Kind != store.LedgerStart || rows[0].Delta != IncomeStartPC ||
		rows[0].Balance != IncomeStartPC || rows[0].Ref != StartRef || rows[0].Currency != store.CurrencyWaypoints {
		t.Fatalf("start: PC %d, ledger %+v", acct.PC, rows)
	}
	play := func(g progress.Game) (store.Account, GameResult, error) {
		t.Helper()
		return s.applyGame(store.FirstUserID, g, nil, nil, false, true, false, nil)
	}
	first := progress.Game{Won: true, Seconds: 1500, PaidMinutes: 25, FullRate: true, Ref: s.gameRef(1)}
	acct, res, err := play(first)
	if err != nil {
		t.Fatal(err)
	}
	if res.Rewards.Waypoints != 147 || acct.PC != IncomeStartPC+147 ||
		res.Income != "147 (25.0 minutes paid, won, the first win of the day, k 1; match 87, first win 60)" {
		t.Errorf("first win: %d Waypoints, PC %d, %q", res.Rewards.Waypoints, acct.PC, res.Income)
	}
	xp := acct.XP
	rows = ledgerOf(t, s, store.FirstUserID)
	if len(rows) != 2 || rows[0].Kind != store.LedgerReward || rows[0].Delta != 147 || rows[0].Balance != IncomeStartPC+147 ||
		rows[0].Ref != s.gameRef(1) || !strings.HasPrefix(rows[0].Ref, "game ") || rows[0].Note != res.Income {
		t.Errorf("reward row %+v", rows)
	}
	// the same game's finish again: nothing of it is stored
	if _, _, err := play(first); !errors.Is(err, store.ErrLedgerDone) {
		t.Errorf("a second finish: %v, want ErrLedgerDone", err)
	}
	if acct, _ = s.Store.Account(store.FirstUserID); acct.PC != IncomeStartPC+147 || acct.XP != xp {
		t.Errorf("after a second finish: PC %d, XP %d (was %d)", acct.PC, acct.XP, xp)
	}
	// another win the same day: no first-win bonus; a loss
	for _, c := range []struct {
		g    progress.Game
		want uint32
	}{
		{progress.Game{Won: true, PaidMinutes: 25, FullRate: true, Ref: s.gameRef(2)}, 87},
		{progress.Game{PaidMinutes: 25, FullRate: true, Ref: s.gameRef(3)}, 62},
		{progress.Game{PaidMinutes: 25, Ref: s.gameRef(4)}, 31},                                            // practice, bots, unrated: k 0.5
		{progress.Game{Won: true, PaidMinutes: 30, FullRate: true, LeftEarly: true, Ref: s.gameRef(5)}, 0}, // left
		{progress.Game{Won: true, PaidMinutes: 9.5, FullRate: true, Ref: s.gameRef(6)}, 0},                 // too short
	} {
		before, _ := s.Store.Account(store.FirstUserID)
		acct, res, err := play(c.g)
		if err != nil {
			t.Fatal(err)
		}
		if res.Rewards.Waypoints != c.want || acct.PC != before.PC+c.want {
			t.Errorf("%+v: %d Waypoints, PC %d -> %d; want %d", c.g, res.Rewards.Waypoints, before.PC, acct.PC, c.want)
		}
	}
	if rows = ledgerOf(t, s, store.FirstUserID); len(rows) != 5 { // start + 4 paying games; none for 0
		t.Errorf("ledger %d rows, want 5: %+v", len(rows), rows)
	}
}

// The daily cap counts the account's game income per UTC day: the day's last game is cut, the next pays nothing, and
// after midnight UTC the account earns again.
func TestIncomeDailyCap(t *testing.T) {
	day1 := time.Date(2026, 12, 6, 23, 40, 0, 0, time.UTC)
	var now atomic.Int64
	now.Store(day1.Unix())
	ps := incomeSession(t, true, &now, func(s *Server) { s.Income.DailyCap = 200 })
	defer ps.close()
	s := ps.srv
	n := int64(0)
	play := func(won bool) GameResult {
		t.Helper()
		n++
		_, res, err := s.applyGame(store.FirstUserID, progress.Game{Won: won, PaidMinutes: 25, FullRate: true,
			Ref: s.gameRef(n)}, nil, nil, false, true, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	for i, want := range []uint32{147, 53, 0} { // 147 (first win), then 87 cut to 53, then the cap is reached
		if res := play(true); res.Rewards.Waypoints != want {
			t.Errorf("day 1 game %d: %d Waypoints, want %d (%s)", i+1, res.Rewards.Waypoints, want, res.Income)
		}
	}
	if res := play(false); res.Income != "0 (25.0 minutes paid, lost, k 1; match 0; 200 of the daily cap 200 before, 62 cut)" {
		t.Errorf("at the cap: %q", res.Income)
	}
	now.Store(day1.Add(30 * time.Minute).Unix()) // 00:10 UTC the next day
	if res := play(true); res.Rewards.Waypoints != 147 {
		t.Errorf("after midnight: %d Waypoints, want 147 (a new day's first win) (%s)", res.Rewards.Waypoints, res.Income)
	}
	if got, err := s.Store.LedgerDaySum(store.FirstUserID, store.LedgerReward, store.CurrencyWaypoints, "2026-12-06"); err != nil || got != 200 {
		t.Errorf("day 1's sum %d, %v", got, err)
	}
}

// incomeGame is a hosted game of one player (the session's account) for persist, without a match host.
func incomeGame(s *Server, id int64, mode string, flags string, inGameAt time.Time) *hostedGame {
	g := Game{ID: id}
	if flags != "" {
		g.Attrs = []tdf.Pair{tdf.KV("GameFlags", flags)}
	}
	hp := &hostedPlayer{p: Player{ID: store.FirstPersonaID, Team: 0}, userID: store.FirstUserID, joined: true,
		indexed: true}
	return &hostedGame{s: s, game: g, mode: mode, players: []*hostedPlayer{hp}, inGameAt: inGameAt,
		finishes: map[int64]gmshost.PlayerFinish{}}
}

// A game of a region's host machine is paid from the server's numbers: the host's own rewards carry no Waypoints and
// its length counts only as far as the server's clock saw the game (60 minutes claimed, 20 seen: 20 paid). The
// finish path running twice pays once. The seat's earnings go into the match history and read back.
func TestIncomeHostedFinish(t *testing.T) {
	var now atomic.Int64
	now.Store(testTime)
	ps := incomeSession(t, true, &now, nil)
	defer ps.close()
	s := ps.srv
	start := time.Unix(testTime, 0)
	hg := incomeGame(s, 1, gmshost.ModePractice, "", start)
	hg.finishes[store.FirstPersonaID] = gmshost.PlayerFinish{User: store.FirstPersonaID,
		Rewards: &gmshost.Rewards{Destiny: 12, LootBag: 1, Items: []gmshost.RewardItem{}}}
	now.Store(start.Add(20 * time.Minute).Unix())
	f := gmshost.FinishGame{WinnerTeam: 1, DurationMs: 60 * 60000, Reason: "guardian"}
	hg.persist(nil, f)
	acct, _ := s.Store.Account(store.FirstUserID)
	// practice (k 0.5), 20 minutes, a won first game of the day: 0.5 x (50 + 25 + 60) = 67
	if acct.PC != DefaultStartPC+67 || acct.EC != DefaultStartEC+12 {
		t.Errorf("after the game: PC %d, EC %d", acct.PC, acct.EC)
	}
	id := hg.storeMatch(hg.historyMatch(f))
	m, ok, err := s.Store.Match(id)
	if err != nil || !ok || len(m.Seats) != 1 || m.Seats[0].Earned == nil ||
		*m.Seats[0].Earned != (store.SeatEarned{Destiny: 12, Waypoints: 67}) {
		t.Fatalf("match %d (%v, %v): seats %+v", id, ok, err, m.Seats)
	}
	hg.persist(nil, f) // a second finishGame of the same game
	if again, _ := s.Store.Account(store.FirstUserID); again.PC != acct.PC || again.EC != acct.EC || again.XP != acct.XP {
		t.Errorf("a second finish changed the account: PC %d, EC %d, XP %d", again.PC, again.EC, again.XP)
	}
	log := ps.log.String()
	for _, want := range []string{
		"account 1000000001: game 1 Waypoints: 67 (20.0 minutes paid, won, the first win of the day, k 0.5; match 37, first win 30)\n",
		"account 1000000001: game 1 already stored and paid (",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

// A matchmade game holds its rewards for the karma vote (D8c): its Waypoints come with them, from the minutes taken at
// finishGame, and the seat's earnings are recorded once they are granted (SetSeatEarned). A second grant pays nothing.
func TestIncomeHeldRewards(t *testing.T) {
	var now atomic.Int64
	now.Store(testTime)
	ps := incomeSession(t, true, &now, nil)
	defer ps.close()
	s := ps.srv
	start := time.Unix(testTime, 0)
	hg := incomeGame(s, 3, gmshost.ModePvP, "1", start)
	now.Store(start.Add(30 * time.Minute).Unix())
	f := gmshost.FinishGame{WinnerTeam: 2, DurationMs: 30 * 60000, Reason: "guardian"}
	hg.persist(nil, f)
	if acct, _ := s.Store.Account(store.FirstUserID); acct.PC != DefaultStartPC {
		t.Errorf("held: PC %d already", acct.PC)
	}
	hg.historyID = hg.storeMatch(hg.historyMatch(f))
	if m, _, _ := s.Store.Match(hg.historyID); len(m.Seats) != 1 || m.Seats[0].Earned != nil {
		t.Fatalf("held seat %+v", m.Seats)
	}
	h := hg.held[store.FirstPersonaID]
	if h == nil {
		t.Fatal("no held rewards")
	}
	now.Store(start.Add(31 * time.Minute).Unix()) // the vote's end: the minutes stay finishGame's
	hg.grantHeld(nil, h, "the karma vote")
	acct, _ := s.Store.Account(store.FirstUserID)
	// one human against no human team (bots): k 0.5; lost, 30 minutes: 0.5 x 75 = 37
	if acct.PC != DefaultStartPC+37 {
		t.Errorf("after the vote: PC %d", acct.PC)
	}
	m, _, _ := s.Store.Match(hg.historyID)
	if len(m.Seats) != 1 || m.Seats[0].Earned == nil || m.Seats[0].Earned.Waypoints != 37 ||
		m.Seats[0].Earned.Destiny != acct.EC-DefaultStartEC {
		t.Errorf("seat after the vote %+v (EC %d)", m.Seats, acct.EC)
	}
	hg.grantHeld(nil, h, "the host's end") // twice: nothing more
	if again, _ := s.Store.Account(store.FirstUserID); again.PC != acct.PC || again.EC != acct.EC {
		t.Errorf("a second grant: PC %d, EC %d", again.PC, again.EC)
	}
}

// The income's game-wide inputs: k 1 only for a game that counts with humans on both teams; the minutes are the
// smaller clock; a game the server never saw in progress has none.
func TestIncomeInputs(t *testing.T) {
	var now atomic.Int64
	now.Store(testTime)
	ps := incomeSession(t, true, &now, nil)
	defer ps.close()
	s := ps.srv
	start := time.Unix(testTime, 0)
	hg := incomeGame(s, 9, gmshost.ModePvP, "", start)
	now.Store(start.Add(26 * time.Minute).Unix())
	f := gmshost.FinishGame{DurationMs: 25 * 60000}
	if in := hg.incomeLocked(f, true); in.full || in.minutes != 25 || in.ref != s.gameRef(9) {
		t.Errorf("one team of humans: %+v", in)
	}
	hg.players = append(hg.players, &hostedPlayer{p: Player{ID: store.FirstPersonaID + 1, Team: 1}, joined: true})
	if in := hg.incomeLocked(f, true); !in.full {
		t.Errorf("humans on both teams: %+v", in)
	}
	if in := hg.incomeLocked(f, false); in.full {
		t.Errorf("a game that doesn't count: %+v", in)
	}
	hg.players[1].joined = false // never in the match
	if in := hg.incomeLocked(f, true); in.full {
		t.Errorf("the other team's human never joined: %+v", in)
	}
	hg.inGameAt = time.Time{}
	if in := hg.incomeLocked(f, true); in.minutes != 0 {
		t.Errorf("never in progress: %+v", in)
	}
	// a run's key: its start and a random part, so two runs started in the same second differ
	if a, b := newRunKey(start), newRunKey(start); a == b || !strings.HasPrefix(a, "20261007T203059Z-") {
		t.Errorf("run keys %q, %q", a, b)
	}
}
