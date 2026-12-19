package blaze

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/rating"
	"dawngate/server/internal/store"
)

// modWordsCase is one game of TestModRatingWordsAgree: what each judge said.
type modWordsCase struct {
	lobby    string         // lobby.state's rules.ratedBoard (the toggle's "Rated: <title>")
	line     string         // the match's first mod System line
	verdict  rating.Verdict // rating.Judge on the record the history keeps, team 1 the winner
	standard rating.Verdict // the same record without its mod: the Standard board's rule
	bots     bool           // lobby.state's rules.bots (the creator's checkbox, or lobby.setRules)
	kind     string         // the record's kind
	flags    uint32         // the game's GameFlags
}

// modWordsGame creates a custom game with the mod id (alpha v charlie, both clients holding it), lets set change the
// lobby (the admin's lobby.setRules arguments, "" none) and the game (under hg.mu, after the host's addPlayer for both),
// and judges it for the words and for the rating.
func modWordsGame(t *testing.T, id, version string, gate bool, setRules string, change func(hg *hostedGame)) modWordsCase {
	t.Helper()
	ts, host, addr := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.MapTrust = MapTrust{All: true}
		fv.clients[netip.MustParseAddr(trustedIP)] = holds(gate, id, version)
		fv.clients[netip.MustParseAddr("127.0.0.3")] = holds(gate, id, version)
	})
	g := golden.Load(t)
	a, c := ts.clientFrom("alpha@example.com", trustedIP), ts.clientFrom("charlie@example.com", "127.0.0.3")
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomSetCreateOptions, `{"mod":"`+id+`"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"` + id + `"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod == nil || cg.Mod.ID != id {
		t.Fatalf("createGame mod %+v", cg.Mod)
	}
	a.note(ComponentGameManager, NotifyGameSetupID)
	wantReply(t, "C joins", c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	c.settle()
	ua.call(CallLobbyEnter, "")
	state := func() LobbyRules {
		t.Helper()
		var ls struct {
			Data LobbyState `json:"data"`
		}
		st := ua.event(EventLobbyState)
		if err := json.Unmarshal([]byte(st), &ls); err != nil || ls.Data.Rules == nil {
			t.Fatalf("lobby.state %s (%v)", st, err)
		}
		return *ls.Data.Rules
	}
	lr := state()
	if setRules != "" {
		ts.s.rulesGap = 0
		ua.call(CallLobbySetRules, setRules)
		lr = state()
	}
	hg := ts.s.hosted.get(1)
	hg.mu.Lock()
	for _, hp := range hg.players {
		hp.joined = true // the host's addPlayer
	}
	if change != nil {
		change(hg)
	}
	hg.noteSent = false
	hg.mu.Unlock()
	hg.announceRules()
	var out modWordsCase
	out.lobby, out.bots = lr.RatedBoard, lr.Bots
	for _, l := range strings.Split(ts.log.String(), "\n") {
		if i := strings.Index(l, `the match's mod: "`); i >= 0 && strings.Contains(l, "(line 1 of 1)") {
			out.line = l[i+len(`the match's mod: "`):]
			out.line = out.line[:strings.Index(out.line, `"`)]
		}
	}
	hg.mu.Lock()
	hg.keepSeatStatsLocked(gmshost.SeatStats{Index: 9, Team: 2, Bot: true}) // a bot's seat, as the host reports it
	m, _ := hg.matchLocked(gmshost.FinishGame{WinnerTeam: 1, DurationMs: 60000, Reason: "guardian"}, time.Now())
	out.flags = hg.game.descriptors()
	hg.mu.Unlock()
	out.kind = m.Kind
	out.verdict = rating.Judge(m)
	m.Mod = ""
	out.standard = rating.Judge(m)
	return out
}

// keepSeatStatsLocked is keepSeatStats with hg.mu held (the test's).
func (hg *hostedGame) keepSeatStatsLocked(ss gmshost.SeatStats) {
	if hg.seatStats == nil {
		hg.seatStats = map[int]gmshost.SeatStats{}
	}
	hg.seatStats[ss.Index] = ss
}

// TestModRatingWordsAgree (MODFIX R4): a modded custom game's words and its rating come from one rule (rating.Judge
// and its first half rating.Eligible on the record the history keeps), the Standard board's: the same record without
// its mod rates exactly when the mod's game does. Each case: the match's one System line is the plain "Mod: <title>"
// (MODTEXT) exactly when rating.Judge rates the game in the mod's board, else "(Unrated)"; the lobby's "Rated: <title>" (before the
// teams are final) exactly when the game rates once its teams are even.
//   - humans even, no bots: rated, all three words say so;
//   - humans even, bots fill the open seats (the creator's checkbox: lobby.setRules bots, a bot's seat in the record):
//     rated as the Standard board rates it (bots aren't humans), all words say so;
//   - humans uneven (charlie moved to alpha's team: 2 v 0): not rated; the System line says "(Unrated)"; the lobby's
//     toggle still names the board, as the Standard board's Rated says nothing of the teams;
//   - a mod with a victory of its own (tm_rules' Race 20): not rated, no word says rated, the line says "(Unrated)".
func TestModRatingWordsAgree(t *testing.T) {
	type want struct {
		rated bool
		line  string
		lobby string
	}
	moveCharlie := func(hg *hostedGame) {
		for _, hp := range hg.players {
			if hp.p.Team == 1 {
				hp.p.Team = 0
			}
		}
	}
	for _, tc := range []struct {
		name     string
		id, ver  string
		gate     bool
		setRules string
		change   func(hg *hostedGame)
		want     want
	}{
		{"even, no bots", "tm_ranks", ranksVersion, true, "", nil,
			want{true, "Mod: Test Ranks", "Test Ranks"}},
		{"even, bots fill", "tm_ranks", ranksVersion, true, `{"bots":true}`, nil,
			want{true, "Mod: Test Ranks", "Test Ranks"}},
		{"uneven", "tm_ranks", ranksVersion, true, "", moveCharlie,
			want{false, "Mod: Test Ranks (Unrated)", "Test Ranks"}},
		{"the mod's own victory", "tm_rules", rulesVersion, false, "", nil,
			want{false, "Mod: Test Rules (Unrated)", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := modWordsGame(t, tc.id, tc.ver, tc.gate, tc.setRules, tc.change)
			v := got.verdict
			t.Logf("rating: %v (%s, %s); Standard without the mod: %v (%s); line %q; lobby %q", v.Rated, v.Mode, v.Why,
				got.standard.Rated, got.standard.Why, got.line, got.lobby)
			if got.bots != (tc.setRules != "") || got.kind != matchKindCustom || got.flags&GameFlagBotsFillTeams != 0 {
				t.Errorf("bots %v, kind %s, GameFlags %#x (the checkbox's bots set no BotsFillTeams bit)", got.bots, got.kind,
					got.flags)
			}
			if v.Rated != tc.want.rated || v.Reason != rating.ReasonMod || v.Mode != store.ModBoard(tc.id) {
				t.Errorf("the rating: %+v", v)
			}
			if got.standard.Rated != v.Rated || got.standard.Why != v.Why {
				t.Errorf("the Standard board's rule says %+v, the mod's board %+v", got.standard, v)
			}
			if got.line != tc.want.line || strings.HasSuffix(got.line, " (Unrated)") == v.Rated {
				t.Errorf("the System line %q, want %q (rated %v)", got.line, tc.want.line, v.Rated)
			}
			if got.lobby != tc.want.lobby {
				t.Errorf("the lobby's ratedBoard %q, want %q", got.lobby, tc.want.lobby)
			}
			// the lobby's word is the rule without the teams: it says rated exactly when even teams would rate
			if (got.lobby != "") != (v.Rated || v.Why == "2 v 0 humans") {
				t.Errorf("the lobby's word %q against the rating %+v", got.lobby, v)
			}
		})
	}
}
