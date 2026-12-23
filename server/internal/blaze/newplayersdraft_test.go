package blaze

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/golden"
	"dawngate/server/internal/rules"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// newDraft is a draft lobby on a server that asks about new players: the first of names is the admin, isNew is the new
// player, and everyone's class has the prompt.
type newDraft struct {
	t      *testing.T
	ts     *tcpServer
	g      *golden.Data
	hg     *hostedGame
	cs     map[string]*tcpClient
	us     map[string]*uiClient
	admin  *tcpClient
	start  []byte
	addr   string
	logged int // the log's length when the lobby stood
}

func makeNewDraft(t *testing.T, isNew string, names ...string) *newDraft {
	t.Helper()
	return makeNewDraftOf(t, nil, isNew, names...)
}

// makeNewDraftOf is makeNewDraft with other rules than the draft's (nil: the draft's).
func makeNewDraftOf(t *testing.T, r *rules.Combination, isNew string, names ...string) *newDraft {
	t.Helper()
	ts, _, cs, us, start, addr := draftLobbyN(t, func(s *Server) {
		s.NewPlayers = NewPlayers{Games: 1, Bonus: 1}
		s.VoteTime, s.VoteShowTime = 10*time.Second, 10*time.Second
		if r != nil {
			s.TestRules = r
		}
	}, names)
	l := &newDraft{t: t, ts: ts, g: golden.Load(t), hg: ts.s.hosted.get(1), cs: map[string]*tcpClient{}, us: map[string]*uiClient{},
		admin: cs[0], start: start, addr: addr}
	for i, n := range names {
		l.cs[n], l.us[n] = cs[i], us[i]
	}
	l.hg.mu.Lock()
	for _, hp := range l.hg.players { // every account is fresh
		hp.isNew = hp.p.ID == l.cs[isNew].id
	}
	l.hg.mu.Unlock()
	for _, u := range us {
		u.call(CallLobbyEnter, `{"newPlayers":1}`)
	}
	time.Sleep(50 * time.Millisecond)
	l.hg.mu.Lock()
	l.hg.custom.newPlayers.told = nil // draftLobbyN's own lobby.enter named no prompt
	l.hg.mu.Unlock()
	l.logged = len(ts.log.String())
	return l
}

func (l *newDraft) drafting() bool {
	l.hg.mu.Lock()
	defer l.hg.mu.Unlock()
	return l.hg.custom.draft != nil
}

// team is where the game has name now, -1 when it isn't in the game.
func (l *newDraft) team(name string) int64 {
	l.hg.mu.Lock()
	defer l.hg.mu.Unlock()
	if hp := l.hg.playerLocked(l.cs[name].id); hp != nil && !hp.removed {
		return hp.p.Team
	}
	return -1
}

func (l *newDraft) agree(name string) {
	l.us[name].call(CallLobbyAgreeNew, `{}`)
	l.us[name].call(CallLobbySetReady, `{"ready":true}`)
	time.Sleep(30 * time.Millisecond)
}

// leave is name's removePlayer; drop closes its connection, and name logs in again without joining.
func (l *newDraft) leave(name string) {
	l.t.Helper()
	leave := tdf.NewWriter().Int("CNTX", 0).Int("GID", 1).Int("PID", l.cs[name].id).Int("REAS", 6).Bytes()
	wantReply(l.t, name+" leaves", l.cs[name].gm(CmdGameManagerRemovePlayer, leave))
	time.Sleep(50 * time.Millisecond)
	if l.team(name) != -1 {
		l.t.Fatalf("%s is still in the game", name)
	}
}

func (l *newDraft) drop(name string) {
	l.t.Helper()
	l.cs[name].c.Close()
	for i := 0; l.team(name) != -1; i++ {
		if i == 100 {
			l.t.Fatalf("%s is still in the game", name)
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	l.cs[name] = l.ts.client(name + "@example.com")
}

func (l *newDraft) join(name, request string) {
	l.t.Helper()
	wantReply(l.t, name+": "+request, l.cs[name].gm(CmdGameManagerJoinGame, golden.Bytes(l.t, decodeCase(l.t, l.g, request))))
}

// begin is the admin's START: the draft begins.
func (l *newDraft) begin() {
	l.t.Helper()
	wantError(l.t, "START begins the draft", l.admin.gm(CmdGameManagerAdvanceGameState, l.start), ErrInvalidGameStateAction)
	if !l.drafting() {
		l.t.Fatalf("no draft runs:\n%s", l.ts.log.String())
	}
}

// end plays the draft to its end by its timers and returns the start's record.
func (l *newDraft) end() store.NewPlayers {
	l.t.Helper()
	for l.drafting() {
		endStep(l.t, l.ts)
	}
	l.hg.mu.Lock()
	defer l.hg.mu.Unlock()
	if !l.hg.custom.started {
		l.t.Fatal("the draft's end didn't start the match")
	}
	return l.hg.newAtStart
}

func (l *newDraft) wantRecord(got, want store.NewPlayers) {
	l.t.Helper()
	if got.Record() != want.Record() {
		l.t.Errorf("the record %s, want %s", got.Record(), want.Record())
	}
	if strings.Contains(l.ts.log.String()[l.logged:], "can't be asked") {
		l.t.Error("the log says that somebody can't be asked")
	}
}

// Someone who left the lobby before the draft began can't come back to a team while it runs, only as a spectator: the
// draft's end starts the match without another check. The new player herself, and one who left without agreeing.
func TestNewPlayersBackDuringDraft(t *testing.T) {
	for _, c := range []struct{ name, isNew, leaver string }{
		{"the new player left before anyone agreed", "fern", "fern"},
		{"an asked player left without agreeing", "fern", "olive"},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := makeNewDraft(t, c.isNew, "ash", "olive", "fern")
			l.leave(c.leaver)
			want := store.NewPlayers{}
			if c.leaver == "fern" { // nobody is new any more, so nobody is asked
				l.agree("olive")
			} else {
				l.agree("ash")
				want = store.NewPlayers{New: []int64{l.cs["fern"].id}, Agreed: []int64{l.cs["ash"].id}}
				l.us["fern"].call(CallLobbySetReady, `{"ready":true}`)
				time.Sleep(30 * time.Millisecond)
			}
			l.begin()
			wantError(t, "back to a team", l.cs[c.leaver].gm(CmdGameManagerJoinGame,
				golden.Bytes(t, decodeCase(t, l.g, "joingame_browser_request"))), ErrGameInProgress)
			if l.team(c.leaver) != -1 || !strings.Contains(l.ts.log.String(), "joinGame: game 1: a draft runs: only a spectator may join") {
				t.Errorf("on team %d after the refusal", l.team(c.leaver))
			}
			l.join(c.leaver, "joingame_spectate_request")
			if got := l.team(c.leaver); got != SpectatorTeam {
				t.Fatalf("back on team %d, want the spectators", got)
			}
			if !l.drafting() {
				t.Fatal("the return ended the draft")
			}
			move := tdf.NewWriter().Int("GID", 1).List("LGAM", tdf.TypeStruct, []*tdf.Writer{
				tdf.NewWriter().Int("PID", l.cs[c.leaver].id).Int("TIDX", 0)}).Bytes()
			wantError(t, "the admin moves the spectator to a team", l.admin.gm(CmdGameManagerSwapPlayersTeam, move), ErrInvalidGameStateAction)
			l.wantRecord(l.end(), want)
		})
	}
}

// A player of the draft who leaves or drops cancels it (draftLeft), so the way back is the lobby's: onto the old team,
// and the next START asks everyone again who hasn't agreed.
func TestNewPlayersDrafterBack(t *testing.T) {
	for _, how := range []string{"leaves", "drops"} {
		t.Run(how, func(t *testing.T) {
			l := makeNewDraft(t, "fern", "ash", "olive", "fern")
			l.agree("ash")
			l.agree("olive")
			l.us["fern"].call(CallLobbySetReady, `{"ready":true}`)
			time.Sleep(30 * time.Millisecond)
			l.begin()
			team := l.team("fern")
			if how == "drops" {
				l.drop("fern")
			} else {
				l.leave("fern")
			}
			if l.drafting() || !strings.Contains(l.ts.log.String(), "the draft is cancelled: fern left the game.") {
				t.Fatal("the draft wasn't cancelled")
			}
			l.join("fern", "joingame_browser_request")
			if got := l.team("fern"); got != team {
				t.Fatalf("back on team %d, was on %d", got, team)
			}
			l.us["olive"].call(CallLobbySetReady, `{"ready":true}`) // the cancel reset the ready marks
			time.Sleep(30 * time.Millisecond)
			l.begin()
			l.join("fern", "joingame_browser_request") // again while in the draft: her own seat
			if got := l.team("fern"); got != team || !l.drafting() {
				t.Errorf("team %d, was %d; drafting %v", got, team, l.drafting())
			}
			l.wantRecord(l.end(), store.NewPlayers{New: []int64{l.cs["fern"].id}, Agreed: []int64{l.cs["ash"].id, l.cs["olive"].id}})
		})
	}
}

// Who was asked and lost the channel before the start holds up nothing and is "unanswered"; olive, whose class has no
// prompt, never was asked.
func TestNewPlayersUnanswered(t *testing.T) {
	l := makeNewLobby(t, "ash", "cedar", "olive/-", "fern+")
	l.call("ash", CallLobbyAgreeNew, `{}`)
	l.want("asked", "cedar", "fern", "fern", "false")
	for _, n := range []string{"olive", "fern"} {
		l.call(n, CallLobbySetReady, `{"ready":true}`)
	}
	l.refused("START while cedar is asked", "ash", fmt.Sprintf("not agreed to the new-player rule yet %v", l.ids("cedar")))
	l.us["cedar"].nc.Close()
	time.Sleep(100 * time.Millisecond)
	l.wantRecord(l.starts("ash"), store.NewPlayers{New: l.ids("fern"), Agreed: l.ids("ash"), Unanswered: l.ids("cedar"),
		Unasked: l.ids("olive")})
	log := l.ts.log.String()
	for _, want := range []string{fmt.Sprintf("%v asked to agree to the new-player rule, no answer before the start", l.ids("cedar")),
		fmt.Sprintf("%v never asked", l.ids("olive")), fmt.Sprintf("%v agreed", l.ids("ash")), fmt.Sprintf("%v new, shown", l.ids("fern"))} {
		if !strings.Contains(log, "new players at the start: "+want) {
			t.Errorf("the log lacks %q", want)
		}
	}
}

// Birch joins and START comes before her class enters: the draft or vote begins, she is on a team in it, and her class
// enters while it runs. Nobody is asked then, so the match starts with her "unasked"; after a cancelled draft she is
// asked and START waits for her.
func TestNewPlayersEntersDuringDraft(t *testing.T) {
	for _, c := range []struct {
		pick   string
		cancel bool
	}{{"draft", false}, {rules.PickArmy, false}, {rules.PickClone, false}, {"draft", true}} {
		t.Run(fmt.Sprintf("%s, cancelled %v", c.pick, c.cancel), func(t *testing.T) {
			r, err := rules.Parse("pick=" + c.pick)
			if err != nil {
				t.Fatal(err)
			}
			l := makeNewDraftOf(t, &r, "fern", "ash", "olive", "fern")
			l.agree("ash")
			l.agree("olive")
			l.us["fern"].call(CallLobbySetReady, `{"ready":true}`)
			birch := l.ts.client("birch@example.com")
			playedFull(t, l.ts, 1, birch)
			l.cs["birch"] = birch
			l.join("birch", "joingame_browser_request")
			birch.settle()
			l.begin()

			u := uiConnect(t, l.addr, birch)
			l.us["birch"] = u
			u.call(CallLobbyEnter, `{"newPlayers":1}`)
			var st LobbyState
			if err := json.Unmarshal([]byte(eventData(t, u.event(EventLobbyState))), &st); err != nil {
				t.Fatal(err)
			}
			if st.NewPlayers != nil {
				t.Errorf("asked while the draft runs: %+v", st.NewPlayers)
			}
			u.call(CallLobbyAgreeNew, `{}`)
			time.Sleep(30 * time.Millisecond)
			l.hg.mu.Lock()
			agreed := l.hg.custom.newPlayers.agreed[birch.id]
			l.hg.mu.Unlock()
			if agreed {
				t.Error("agreed while the draft runs")
			}
			if !c.cancel {
				got := l.end()
				want := store.NewPlayers{New: []int64{l.cs["fern"].id}, Agreed: []int64{l.cs["ash"].id, l.cs["olive"].id}, Unasked: []int64{birch.id}}
				l.wantRecord(got, want)
				return
			}

			u.drain()
			l.leave("olive")
			if l.drafting() {
				t.Fatal("the draft wasn't cancelled")
			}
			if err := json.Unmarshal([]byte(eventData(t, u.event(EventLobbyState))), &st); err != nil {
				t.Fatal(err)
			}
			if st.NewPlayers == nil || len(st.NewPlayers.Ask) != 1 || st.NewPlayers.Ask[0] != "fern" {
				t.Errorf("after the cancel: %+v, want fern asked about", st.NewPlayers)
			}
			wantError(t, "START waits for birch", l.admin.gm(CmdGameManagerAdvanceGameState, l.start), ErrInvalidGameStateAction)
			if l.drafting() || !strings.Contains(l.ts.log.String(), fmt.Sprintf("refused: not agreed to the new-player rule yet [%d]", birch.id)) {
				t.Error("START didn't wait for birch")
			}
			l.agree("birch")
			l.us["fern"].call(CallLobbySetReady, `{"ready":true}`)
			time.Sleep(30 * time.Millisecond)
			l.begin()
			l.wantRecord(l.end(), store.NewPlayers{New: []int64{l.cs["fern"].id}, Agreed: []int64{l.cs["ash"].id, birch.id}})
		})
	}
}

// eventData is an event line's data.
func eventData(t *testing.T, line string) string {
	t.Helper()
	var ev struct{ Data json.RawMessage }
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		t.Fatal(err)
	}
	return string(ev.Data)
}
