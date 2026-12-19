package blaze

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// lbModsStateLine is leaderboard.state's line with the rating Leaderboard on and these mods' boards (id, title pairs).
func lbModsStateLine(board string, mods ...string) string {
	line := strings.TrimSuffix(lbStateLine(board), "}}")
	if len(mods) == 0 {
		return line + "}}"
	}
	var parts []string
	for i := 0; i+1 < len(mods); i += 2 {
		parts = append(parts, `{"id":"`+mods[i]+`","title":"`+mods[i+1]+`"}`)
	}
	return line + `,"mods":[` + strings.Join(parts, ",") + "]}}"
}

// MODRATE R3: the mods' boards a player can open are the offered mods (a host copy version, a custom game's pick or
// --test-mod's) whose boards have a rated account, in the offer's order; leaderboard.select takes such a board and the
// player's Leaderboard requests rank by it (its rows, its rated games, the marks); a well-formed mod's board that isn't
// listed (no rated account, or no longer offered) is no error: the player's board goes back to standard; a malformed
// one is refused; a chosen board whose mod stops being offered falls back to standard in the state and the requests.
func TestLeaderboardModBoards(t *testing.T) {
	r := func(v float64, games uint32) store.Rating {
		return store.Rating{Value: v, RD: 90, Vol: 0.06, Games: games, Wins: games / 2}
	}
	ts, _, addr := modServer(t, modFeatures, func(s *Server, _ fakeModVersions) {
		seedModeRatings(t, s, "alpha@example.com", map[string]store.Rating{store.ModeStandard: r(1611.6, 12),
			"mod:tm_ranks": r(1700, 10)})
		seedModeRatings(t, s, "bravo@example.com", map[string]store.Rating{store.ModeStandard: r(1388.2, 10),
			"mod:tm_ranks": r(1650.4, 12), "mod:tm_gone": r(1600, 10)})
		seedModeRatings(t, s, "charlie@example.com", map[string]store.Rating{"mod:tm_ranks": r(1900, 9)})
	})
	g := golden.Load(t)
	a, b := ts.client("alpha@example.com"), ts.client("bravo@example.com")
	ua, ub := uiConnect(t, addr, a), uiConnect(t, addr, b)
	ranks := []string{"mod:tm_ranks", "Test Ranks"}
	if ua.lbGreeting != lbModsStateLine("standard", ranks...) {
		t.Errorf("greeting %s", ua.lbGreeting)
	}
	mark := func(name string, v int64) string { return name + RatingMark(v) }

	// alpha opens Test Ranks: alpha 1700 (10 games), bravo 1650 (12); charlie's 9 games are under the minimum
	ua.call(CallLeaderboardSelect, `{"board":"mod:tm_ranks"}`)
	ua.want(lbModsStateLine("mod:tm_ranks", ranks...))
	ub.quiet()
	if got := leaderboardNames(t, a, g); got != mark(a.name, 1700)+" "+mark(b.name, 1650) {
		t.Errorf("Test Ranks' board: %q", got)
	}
	if got := leaderboardNames(t, b, g); got != mark(a.name, 1612)+" "+mark(b.name, 1388) {
		t.Errorf("bravo's board stays standard: %q", got)
	}
	log := ts.log.String()
	for _, want := range []string{"leaderboard: persona " + itoa(a.id) + "'s board mod:tm_ranks (was standard)",
		`leaderboard "Skill": 2 row(s) from rank 1 (by mod:tm_ranks rating), 2 with the rating shown`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}

	// boards that aren't listed: tm_rules (offered, no rated account), tm_gone (rated, not offered): back to standard,
	// no error; a malformed one: refused with the state, the board kept
	ub.call(CallLeaderboardSelect, `{"board":"mod:tm_gone"}`)
	ub.want(lbModsStateLine("standard", ranks...))
	if !strings.Contains(ts.log.String(), "leaderboard: persona "+itoa(b.id)+"'s board standard (was standard; the mod's board asked for isn't listed)") {
		t.Errorf("log:\n%s", ts.log.String())
	}
	if strings.Contains(ts.log.String(), "refused") && strings.Contains(ts.log.String(), "tm_gone") {
		t.Errorf("the value reached the log:\n%s", ts.log.String())
	}
	ts.s.lbGap = 0
	ua.call(CallLeaderboardSelect, `{"board":"mod:tm_rules"}`)
	ua.want(lbModsStateLine("standard", ranks...))
	ua.call(CallLeaderboardSelect, `{"board":"mod:tm_ranks"}`)
	ua.want(lbModsStateLine("mod:tm_ranks", ranks...))
	for _, bad := range []string{`{"board":"mod:TM_RANKS"}`, `{"board":"mod:"}`, `{"board":"mod:tm ranks"}`} {
		ua.call(CallLeaderboardSelect, bad)
		ua.want(lbModsStateLine("mod:tm_ranks", ranks...))
	}

	// the offer changes (a restart without the mod, an unbuilt one, one no custom game may pick): Test Ranks isn't
	// listed; alpha's choice falls back to standard in the state and the requests
	offered := ts.s.Mods
	for name, mod := range map[string]func(pm mods.PlayableMod) *mods.PlayableMod{
		"no longer offered": func(mods.PlayableMod) *mods.PlayableMod { return nil },
		"no host version":   func(pm mods.PlayableMod) *mods.PlayableMod { pm.Version = ""; return &pm },
		"not a custom pick": func(pm mods.PlayableMod) *mods.PlayableMod { pm.Custom = false; return &pm },
	} {
		var now []*mods.PlayableMod
		for _, pm := range offered {
			if pm.ID != "tm_ranks" {
				now = append(now, pm)
			} else if m := mod(*pm); m != nil {
				now = append(now, m)
			}
		}
		ts.s.Mods = now
		if st := ts.s.leaderboardStateOf(a.id); st.Board != store.ModeStandard || st.Mods != nil {
			t.Errorf("%s: state %+v", name, st)
		}
		if got := leaderboardNames(t, a, g); got != mark(a.name, 1612)+" "+mark(b.name, 1388) {
			t.Errorf("%s: alpha's board %q", name, got)
		}
	}
	// --test-mod's mod is offered for play too
	for _, pm := range offered {
		if pm.ID == "tm_ranks" {
			c := *pm
			c.Custom = false
			ts.s.Mods, ts.s.TestMod = []*mods.PlayableMod{&c}, &c
		}
	}
	if st := ts.s.leaderboardStateOf(a.id); st.Board != "mod:tm_ranks" || len(st.Mods) != 1 {
		t.Errorf("--test-mod's: %+v", st)
	}
	ts.s.Mods, ts.s.TestMod = offered, nil

	// without the rating Leaderboard: no mods, no boards
	ts.s.RatingLeaderboard = false
	if st := ts.s.leaderboardStateOf(a.id); st.Board != store.ModeStandard || st.Mods != nil || st.Boards != nil {
		t.Errorf("wins ranking: %+v", st)
	}
}

// leaderboardNames are the names (with their rating marks) of tc's 'Skill' ranking.
func leaderboardNames(t *testing.T, tc *tcpClient, g *golden.Data) string {
	t.Helper()
	skill, _ := tc.getLeaderboard(g)
	l, ok := decode(t, skill).Get("LDLS")
	if !ok {
		t.Fatal("no LDLS")
	}
	var out []string
	for _, row := range l.Value.(*tdf.List).Items {
		name, _ := row.(*tdf.Struct).Str("ENAM")
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

// MODRATE R1, R3, R7: a custom game with tm_ranks: lobby.state's rules name the board (ratedBoard "Test Ranks") and
// the tiles show the mod's board's ratings; the match's System line names the board; at the end only the board's
// ratings change (the log line names it), Standard, Draft and Custom and the wins' Leaderboard stay; Unrated by the
// admin: no ratedBoard, the line " (Unrated)", nothing rated.
func TestModBoardCustomGame(t *testing.T) {
	r := func(v float64, games uint32) store.Rating {
		return store.Rating{Value: v, RD: 90, Vol: 0.06, Games: games, Wins: games / 2}
	}
	ts, host, addr := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.MapTrust = MapTrust{All: true}
		fv.clients[netip.MustParseAddr(trustedIP)] = holds(true, "tm_ranks", ranksVersion)
		fv.clients[netip.MustParseAddr("127.0.0.3")] = holds(true, "tm_ranks", ranksVersion)
		seedModeRatings(t, s, "alpha@example.com", map[string]store.Rating{store.ModeStandard: r(1611.6, 12),
			store.ModeDraft: r(1800, 10), store.ModeCustom: r(1450, 11), "mod:tm_ranks": r(1700, 10)})
		seedModeRatings(t, s, "charlie@example.com", map[string]store.Rating{store.ModeStandard: r(1388.2, 10)})
	})
	g := golden.Load(t)
	a, c := ts.clientFrom("alpha@example.com", trustedIP), ts.clientFrom("charlie@example.com", "127.0.0.3")
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_ranks"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_ranks"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod == nil || cg.Mod.ID != "tm_ranks" {
		t.Fatalf("createGame mod %+v", cg.Mod)
	}
	a.note(ComponentGameManager, NotifyGameSetupID)
	wantReply(t, "C joins", c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	c.settle()
	ua.call(CallLobbyEnter, "")
	state := func() LobbyState {
		t.Helper()
		var ls struct {
			Data LobbyState `json:"data"`
		}
		st := ua.event(EventLobbyState)
		if err := json.Unmarshal([]byte(st), &ls); err != nil || ls.Data.Rules == nil {
			t.Fatalf("lobby.state %s (%v)", st, err)
		}
		return ls.Data
	}
	ls := state()
	if ls.Rules.RatedBoard != "Test Ranks" || !ls.Rules.Rated || len(ls.Players) != 2 || ls.Players[0].Rating != 1700 ||
		ls.Players[1].Rating != 0 {
		t.Errorf("lobby.state: rules %+v players %+v", ls.Rules, ls.Players)
	}

	hg := ts.s.hosted.get(1)
	hg.mu.Lock()
	hg.noteSent = false
	for _, hp := range hg.players { // the host's addPlayer for both (MODFIX: the System line judges the started seats)
		hp.joined = true
	}
	hg.mu.Unlock()
	hg.announceRules()
	if log := ts.log.String(); !strings.Contains(log, `game 1: the match's mod: "Mod: Test Ranks" to 2 player(s) as a System chat line (line 1 of 1)`) {
		t.Errorf("the System line:\n%s", log)
	}

	// the end: team 1 (alpha) wins 1 v 1
	before := map[int64]store.History{}
	for _, tc := range []*tcpClient{a, c} {
		acct, _ := ts.s.Store.Account(userOf(t, ts, tc))
		before[acct.UserID] = acct.History
	}
	hg.mu.Lock()
	m, _ := hg.matchLocked(gmshost.FinishGame{WinnerTeam: 1, DurationMs: 60000, Reason: "guardian"}, time.Now())
	ranked := hg.ranked()
	hg.mu.Unlock()
	// the humans at the start (the started lobby's seats; matchLocked's are the started game's): alpha v charlie
	seats := func() []store.MatchSeat {
		return []store.MatchSeat{{Seat: 0, Team: 1, UserID: userOf(t, ts, a), PersonaID: a.id},
			{Seat: 5, Team: 2, UserID: userOf(t, ts, c), PersonaID: c.id}}
	}
	m.Seats = seats()
	if r, err := store.ParseModRecord(m.Mod); err != nil || r.ID != "tm_ranks" || ranked {
		t.Fatalf("the record's mod %q (%v), ranked %v", m.Mod, err, ranked)
	}
	hg.rate(historyRecord{Match: m})
	for id, h := range before {
		acct, _ := ts.s.Store.Account(id)
		after := acct.History
		if after.Rating != h.Rating || after.RatingIn(store.ModeDraft) != h.RatingIn(store.ModeDraft) ||
			after.RatingIn(store.ModeCustom) != h.RatingIn(store.ModeCustom) || after.Ranked != h.Ranked {
			t.Errorf("account %d: a type changed: %+v -> %+v", id, h, after)
		}
		if got, was := after.RatingIn("mod:tm_ranks"), h.RatingIn("mod:tm_ranks"); got.Games != was.Games+1 ||
			got.Value == was.OrStart().Value {
			t.Errorf("account %d: the board %+v -> %+v", id, was, got)
		}
	}
	if log := ts.log.String(); !strings.Contains(log, "game 1 mod:tm_ranks rating (Test Ranks): 1700 -> ") {
		t.Errorf("the rating's line:\n%s", log)
	}

	// Unrated by the admin: no board named, the line says Unrated, nothing rated
	ts.s.rulesGap = 0
	ua.call(CallLobbySetRules, `{"rated":false}`)
	if ls := state(); ls.Rules.RatedBoard != "" || ls.Rules.Rated {
		t.Errorf("unrated: %+v", ls.Rules)
	}
	hg.mu.Lock()
	hg.noteSent = false
	lines := modNoteLinesOf(hg.mod, true, Ranked(hg.mode, hg.game.descriptors()), hg.modBoardRatesLocked(true))
	m, _ = hg.matchLocked(gmshost.FinishGame{WinnerTeam: 2, DurationMs: 60000, Reason: "guardian"}, time.Now())
	hg.mu.Unlock()
	m.Seats = seats()
	if len(lines) != 1 || lines[0] != "Mod: Test Ranks (Unrated)" {
		t.Errorf("unrated lines %q", lines)
	}
	acct, _ := ts.s.Store.Account(userOf(t, ts, a))
	board := acct.History.RatingIn("mod:tm_ranks")
	hg.rate(historyRecord{Match: m})
	if acct, _ := ts.s.Store.Account(userOf(t, ts, a)); acct.History.RatingIn("mod:tm_ranks") != board {
		t.Errorf("an unrated game rated: %+v", acct.History.RatingIn("mod:tm_ranks"))
	}
	if !strings.Contains(ts.log.String(), "rating: not rated (unrated by the admin)") {
		t.Errorf("log:\n%s", ts.log.String())
	}
}

// userOf is tc's account's user id.
func userOf(t *testing.T, ts *tcpServer, tc *tcpClient) int64 {
	t.Helper()
	a, _, ok := ts.s.Store.PersonaByID(tc.id)
	if !ok {
		t.Fatalf("no account for persona %d", tc.id)
	}
	return a.UserID
}

// MODRATE (the orchestrator's Q1, the live check's finding): with the activity rule on, rated games with a mod count as
// any rated game. An account active by mod games alone (3 stored rated games with tm_ranks in the window, no other
// game) is listed on the mod's board, and on the Standard board too where it has a standard rating; an account
// with a board's rating but no recent game isn't; unrated mod games (2 v 3) don't count.
func TestLeaderboardModBoardActivity(t *testing.T) {
	r := func(v float64, games uint32) store.Rating {
		return store.Rating{Value: v, RD: 90, Vol: 0.06, Games: games, Wins: games / 2}
	}
	now := time.Date(2026, 12, 18, 20, 0, 0, 0, time.UTC)
	ts, _, addr := modServer(t, modFeatures, func(s *Server, _ fakeModVersions) {
		s.Now = func() time.Time { return now }
		s.LeaderboardActiveGames, s.LeaderboardActiveDays = 3, 28
		seedModeRatings(t, s, "alpha@example.com", map[string]store.Rating{store.ModeStandard: r(1611.6, 12),
			"mod:tm_ranks": r(1700, 10)})
		seedModeRatings(t, s, "bravo@example.com", map[string]store.Rating{"mod:tm_ranks": r(1650.4, 12)})
		seedModeRatings(t, s, "charlie@example.com", map[string]store.Rating{store.ModeStandard: r(1800, 20),
			"mod:tm_ranks": r(1900, 15)})
		alpha, _, _ := s.Store.Login("alpha@example.com", now)
		bravo, _, _ := s.Store.Login("bravo@example.com", now)
		charlie, _, _ := s.Store.Login("charlie@example.com", now)
		mod := store.ModRecord{ID: "tm_ranks", Title: "Test Ranks", Version: ranksVersion}.Record()
		for i := 0; i < 3; i++ {
			m := lbMatch(now.Add(-time.Duration(i+1)*time.Hour).Format(time.RFC3339Nano), "custom", "", alpha, bravo)
			m.Mod = mod
			if _, err := s.Store.InsertMatch(m); err != nil {
				t.Fatal(err)
			}
		}
		// charlie: three unbalanced mod games (2 v 3 humans): not rated, so not active
		for i := 0; i < 3; i++ {
			m := lbMatch(now.Add(-time.Duration(i+1)*time.Hour).Format(time.RFC3339Nano), "custom", "", charlie, alpha)
			m.Mod = mod
			m.Seats[6].Bot, m.Seats[6].UserID, m.Seats[6].PersonaID = false, bravo.UserID, bravo.Personas[0].ID
			if _, err := s.Store.InsertMatch(m); err != nil {
				t.Fatal(err)
			}
		}
	})
	only, err := ts.s.LeaderboardActive("")
	if err != nil {
		t.Fatal(err)
	}
	if len(only) != 2 {
		t.Errorf("active accounts %v, want alpha and bravo", only)
	}
	g := golden.Load(t)
	a := ts.client("alpha@example.com")
	ua := uiConnect(t, addr, a)
	mark := func(name string, v int64) string { return name + RatingMark(v) }
	// standard: alpha only (charlie has no recent rated game; bravo has no standard rating)
	if got := leaderboardNames(t, a, g); got != mark(a.name, 1612) {
		t.Errorf("standard: %q", got)
	}
	ua.call(CallLeaderboardSelect, `{"board":"mod:tm_ranks"}`)
	ua.event(EventLeaderboardState)
	if got := leaderboardNames(t, a, g); got != mark(a.name, 1700)+" "+mark("bravo", 1650) {
		t.Errorf("Test Ranks: %q", got)
	}
	if log := ts.log.String(); !strings.Contains(log, "(by mod:tm_ranks rating)") || !strings.Contains(log, "active only: 2 account(s)") {
		t.Errorf("log:\n%s", log)
	}
}
