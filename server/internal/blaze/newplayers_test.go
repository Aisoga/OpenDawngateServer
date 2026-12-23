package blaze

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/matchmaker"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// playedFull stores n full matches for each of the clients' accounts.
func playedFull(t *testing.T, ts *tcpServer, n int, cs ...*tcpClient) {
	t.Helper()
	for _, c := range cs {
		_, p, ok := ts.s.Store.PersonaByName(c.name)
		if !ok {
			t.Fatalf("no persona %s", c.name)
		}
		m := store.Match{Kind: "custom", Mode: "custom"}
		for i := range 10 {
			m.Seats = append(m.Seats, store.MatchSeat{Seat: i, Team: 1 + i%2, PersonaID: 2100000000 + int64(i)})
		}
		m.Seats[0].PersonaID = p.ID
		for range n {
			if _, err := ts.s.Store.InsertMatch(m); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// newLobby is a custom game's lobby on a server with NewPlayers.Games 2, made by the first of names; each name's last
// letters choose its class and account: "+" = new (no full match), "/s" = a spectator, "/-" = a class without the
// prompt, "/0" = no class at all.
type newLobby struct {
	t     *testing.T
	ts    *tcpServer
	addr  string
	g     *golden.Data
	cs    map[string]*tcpClient
	us    map[string]*uiClient
	start []byte
}

func makeNewLobby(t *testing.T, names ...string) *newLobby {
	t.Helper()
	l := &newLobby{t: t, cs: map[string]*tcpClient{}, us: map[string]*uiClient{}, g: golden.Load(t)}
	l.ts = newTCPServer(t, func(s *Server) { s.NewPlayers = NewPlayers{Games: 2, Bonus: 1} })
	l.addr = attachUI(t, l.ts)
	l.start = golden.Bytes(t, decodeCase(t, l.g, "advancegamestate_request"))
	for _, n := range names {
		l.join(n)
	}
	return l
}

// join brings a player into the lobby (newLobby's notation); the first one makes it.
func (l *newLobby) join(spec string) {
	l.t.Helper()
	name, class, _ := strings.Cut(spec, "/")
	name, isNew := strings.CutSuffix(name, "+")
	c := l.ts.client(name + "@example.com")
	if !isNew {
		playedFull(l.t, l.ts, 2, c)
	}
	switch {
	case len(l.cs) == 0:
		wantReply(l.t, "create", c.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(l.t, decodeCase(l.t, l.g, "resetdedicatedserver_custom_request"))))
		c.note(ComponentGameManager, NotifyGameSetupID)
	case class == "s":
		wantReply(l.t, name+" spectates", c.gm(CmdGameManagerJoinGame, golden.Bytes(l.t, decodeCase(l.t, l.g, "joingame_spectate_request"))))
	default:
		wantReply(l.t, name+" joins", c.gm(CmdGameManagerJoinGame, golden.Bytes(l.t, decodeCase(l.t, l.g, "joingame_browser_request"))))
	}
	c.settle()
	l.cs[name] = c
	if class == "0" {
		return
	}
	u := uiConnect(l.t, l.addr, c)
	l.us[name] = u
	args := `{"newPlayers":1}`
	if class == "-" {
		args = `{}`
	}
	u.call(CallLobbyEnter, args)
	l.state(name) // it entered
}

// call sends name's call and waits until the server has read it.
func (l *newLobby) call(name, call, args string) {
	l.t.Helper()
	l.us[name].call(call, args)
	time.Sleep(20 * time.Millisecond)
}

// state is the lobby as name's client last heard it.
func (l *newLobby) state(name string) LobbyState {
	l.t.Helper()
	u, last := l.us[name], ""
	for {
		u.nc.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
		line, err := u.read()
		if err != nil {
			break
		}
		if strings.HasPrefix(line, `{"event":"lobby.state"`) {
			last = line
		}
	}
	if last == "" { // nothing new: ask again
		hg := l.ts.s.hosted.get(1)
		hg.sendLobbyState(l.cs[name].id)
		last = u.event(EventLobbyState)
	}
	var ev struct{ Data LobbyState }
	if err := json.Unmarshal([]byte(last), &ev); err != nil {
		l.t.Fatal(err)
	}
	return ev.Data
}

// want checks what name's client shows: who has the sprout, whom it must agree about ("": nothing), its own ready
// state ("-": none).
func (l *newLobby) want(what, name, sprouts, ask, ready string) {
	l.t.Helper()
	st := l.state(name)
	var shown []string
	got := "-"
	for _, p := range st.Players {
		if p.New {
			shown = append(shown, p.Name)
		}
		if p.Name == name && p.Ready != nil {
			got = fmt.Sprint(*p.Ready)
		}
	}
	asked := ""
	if st.NewPlayers != nil {
		asked = strings.Join(st.NewPlayers.Ask, " ")
	}
	if strings.Join(shown, " ") != sprouts || asked != ask || got != ready {
		l.t.Errorf("%s: %s sees sprouts %q, is asked about %q, ready %s; want %q, %q, %s", what, name,
			strings.Join(shown, " "), asked, got, sprouts, ask, ready)
	}
}

// move puts name on team (2: the spectators), by the admin.
func (l *newLobby) move(admin, name string, team int64) {
	l.t.Helper()
	swap := tdf.NewWriter().Int("GID", 1).List("LGAM", tdf.TypeStruct, []*tdf.Writer{
		tdf.NewWriter().Int("PID", l.cs[name].id).Int("TIDX", team)}).Bytes()
	wantReply(l.t, "move "+name, l.cs[admin].gm(CmdGameManagerSwapPlayersTeam, swap))
	l.cs[admin].settle()
}

func (l *newLobby) refused(what, admin, why string) {
	l.t.Helper()
	wantError(l.t, what, l.cs[admin].gm(CmdGameManagerAdvanceGameState, l.start), ErrInvalidGameStateAction)
	f := l.cs[admin].note(ComponentGameManager, NotifyGameAttribChangeID)
	if !strings.Contains(string(f.Payload), AttrRosterLocked) {
		l.t.Errorf("%s: the roster isn't unlocked", what)
	}
	if log := l.ts.log.String(); !strings.Contains(log, "advanceGameState IN_GAME refused: "+why) {
		l.t.Errorf("%s: no log line %q in\n%s", what, why, log)
	}
}

func (l *newLobby) starts(admin string) store.NewPlayers {
	l.t.Helper()
	wantReply(l.t, "the start", l.cs[admin].gm(CmdGameManagerAdvanceGameState, l.start))
	hg := l.ts.s.hosted.get(1)
	hg.mu.Lock()
	defer hg.mu.Unlock()
	return hg.newAtStart
}

func (l *newLobby) ids(names ...string) []int64 {
	var out []int64
	for _, n := range names {
		out = append(out, l.cs[n].id)
	}
	return out
}

func (l *newLobby) wantRecord(got, want store.NewPlayers) {
	l.t.Helper()
	if !reflect.DeepEqual(got, want) {
		l.t.Errorf("the start's record %s, want %s", got.Record(), want.Record())
	}
}

// The new players' parts of lobby.state as the class reads them, byte for byte.
func TestNewPlayersStateLine(t *testing.T) {
	l := makeNewLobby(t, "ash", "fern+")
	for _, u := range l.us {
		u.drain()
	}
	hg := l.ts.s.hosted.get(1)
	hg.sendLobbyState(0)
	players := `{"event":"lobby.state","data":{"players":[{"name":"ash"},{"name":"fern","ready":false,"new":true}],"region":` +
		localRegionJSON + `,"newPlayers":`
	l.us["ash"].want(players + `{"ask":["fern"]}}}`)
	l.us["fern"].want(players + `{"own":{"visible":true}}}}`)
	l.call("fern", CallLobbySetNewVisible, `{"visible":false}`)
	players = strings.Replace(players, `,"new":true`, "", 1)
	l.us["ash"].want(strings.TrimSuffix(players, `,"newPlayers":`) + "}}")
	l.us["fern"].want(players + `{"own":{"visible":false}}}}`)
}

// The feature off (R1): a lobby of accounts without any match, whose classes have the prompt, gets today's lobby.state
// bytes; nobody's matches are read, the new calls change nothing, and the start keeps no record.
func TestNewPlayersOff(t *testing.T) {
	ts := newTCPServer(t, nil)
	addr := attachUI(t, ts)
	g := golden.Load(t)
	a, b := ts.client("ash@example.com"), ts.client("fern@example.com")
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(t, decodeCase(t, g, "resetdedicatedserver_custom_request"))))
	a.note(ComponentGameManager, NotifyGameSetupID)
	wantReply(t, "B joins", b.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	b.settle()
	ua, ub := uiConnect(t, addr, a), uiConnect(t, addr, b)
	ua.call(CallLobbyEnter, `{"newPlayers":1}`)
	ua.want(lobbyStateLine(a.name, b.name))
	ub.call(CallLobbyEnter, `{}`)
	ua.want(lobbyStateLine(a.name, b.name+" 0"))
	ub.want(lobbyStateLine(a.name, b.name+" 0"))
	ub.call(CallLobbySetNewVisible, `{"visible":false}`)
	ua.call(CallLobbyAgreeNew, "")
	ua.quiet()
	ub.quiet()
	ub.call(CallLobbySetReady, `{"ready":true}`)
	ua.want(lobbyStateLine(a.name, b.name+" 1"))
	wantReply(t, "the start", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))))
	hg := ts.s.hosted.get(1)
	hg.mu.Lock()
	for _, hp := range hg.players {
		if hp.newRead || hp.isNew {
			t.Errorf("%s was read", hp.p.Name)
		}
	}
	if m, _ := hg.matchLocked(gmshost.FinishGame{WinnerTeam: 1}, ts.s.Now()); m.NewPlayers != "" || hg.newPlayerBonusLocked() {
		t.Errorf("a record %q, or a bonus", m.NewPlayers)
	}
	hg.mu.Unlock()
	if log := ts.log.String(); strings.Contains(log, "new players") || strings.Contains(log, "can't be asked") {
		t.Errorf("the log speaks of new players:\n%s", log)
	}
}

// Ask, agree, ready, start, with two guests and an admin (R3 to R6): everyone else is asked about the new player,
// READY is refused until they agreed, the admin's start until the guests are ready and the admin agreed too.
func TestNewPlayersAskAgreeStart(t *testing.T) {
	l := makeNewLobby(t, "ash", "birch", "cedar", "fern+")
	for _, n := range []string{"birch", "cedar"} {
		l.want("the lobby", n, "fern", "fern", "false")
	}
	l.want("the lobby", "ash", "fern", "fern", "-")
	l.want("the lobby", "fern", "fern", "", "false")
	l.call("birch", CallLobbySetReady, `{"ready":true}`)
	l.want("READY before agreeing", "birch", "fern", "fern", "false")
	l.call("fern", CallLobbySetReady, `{"ready":true}`)
	l.want("the new player is ready", "fern", "fern", "", "true")
	l.refused("the start before anyone agreed", "ash", fmt.Sprintf("not agreed to the new-player rule yet %v, not ready %v",
		l.ids("ash", "birch", "cedar"), l.ids("birch", "cedar")))
	for _, n := range []string{"birch", "cedar"} {
		l.call(n, CallLobbyAgreeNew, `{}`)
		l.want("agreed", n, "fern", "", "false")
		l.call(n, CallLobbySetReady, `{"ready":true}`)
		l.want("READY after agreeing", n, "fern", "", "true")
	}
	l.refused("the start before the admin agreed", "ash", fmt.Sprintf("not agreed to the new-player rule yet %v;", l.ids("ash")))
	l.want("still asked", "ash", "fern", "fern", "-")
	l.want("a refused start changes no ready state", "birch", "fern", "", "true")
	l.call("ash", CallLobbyAgreeNew, `{}`)
	l.want("the admin agreed", "ash", "fern", "", "-")
	l.wantRecord(l.starts("ash"), store.NewPlayers{New: l.ids("fern"), Agreed: l.ids("ash", "birch", "cedar")})
	// after the start: neither call changes anything
	l.call("fern", CallLobbySetNewVisible, `{"visible":false}`)
	hg := l.ts.s.hosted.get(1)
	hg.mu.Lock()
	defer hg.mu.Unlock()
	if hg.custom.newPlayers.hidden[l.cs["fern"].id] {
		t.Error("hidden after the start")
	}
}

// A new player who joins after everyone is ready (R5): who agreed before in this lobby stays ready, who didn't goes
// back to not ready and is asked.
func TestNewPlayersJoinsAfterReady(t *testing.T) {
	l := makeNewLobby(t, "ash", "birch", "fern+")
	l.call("birch", CallLobbyAgreeNew, `{}`)
	l.call("birch", CallLobbySetReady, `{"ready":true}`)
	wantReply(t, "fern leaves", l.cs["fern"].gm(CmdGameManagerRemovePlayer, tdf.NewWriter().Int("GID", 1).
		Int("PID", l.cs["fern"].id).Int("REAS", 6).Bytes()))
	l.want("no new player any more", "ash", "", "", "-")
	l.join("cedar")
	l.call("cedar", CallLobbySetReady, `{"ready":true}`)
	l.want("everyone is ready", "cedar", "", "", "true")
	l.join("sorrel+")
	l.want("a new player joined", "cedar", "sorrel", "sorrel", "false")
	l.want("a new player joined", "birch", "sorrel", "", "true")
	l.want("a new player joined", "ash", "sorrel", "sorrel", "-")
	l.call("cedar", CallLobbyAgreeNew, `{}`)
	l.call("cedar", CallLobbySetReady, `{"ready":true}`)
	l.call("sorrel", CallLobbySetReady, `{"ready":true}`)
	l.refused("the admin hasn't agreed", "ash", fmt.Sprintf("not agreed to the new-player rule yet %v;", l.ids("ash")))
}

// A new player hides the sprout and shows it again (R3, R5): hidden, nobody is asked and the start goes; shown again,
// everyone who hasn't agreed is asked and not ready. A hidden new player is recorded as such.
func TestNewPlayersHideShow(t *testing.T) {
	l := makeNewLobby(t, "ash", "birch", "cedar", "fern+")
	l.call("birch", CallLobbyAgreeNew, `{}`)
	l.call("fern", CallLobbySetNewVisible, `{"visible":false}`)
	for _, n := range []string{"ash", "birch", "cedar"} {
		if st := l.state(n); st.NewPlayers != nil || slices.ContainsFunc(st.Players, func(p LobbyStatePlayer) bool { return p.New }) {
			t.Errorf("hidden: %s hears %+v", n, st)
		}
	}
	if st := l.state("fern"); st.NewPlayers == nil || st.NewPlayers.Own == nil || st.NewPlayers.Own.Visible || st.NewPlayers.Ask != nil {
		t.Errorf("the new player's own part: %+v", st.NewPlayers)
	}
	for _, n := range []string{"birch", "cedar", "fern"} {
		l.call(n, CallLobbySetReady, `{"ready":true}`)
	}
	l.want("hidden", "cedar", "", "", "true")
	l.call("fern", CallLobbySetNewVisible, `{"visible":true}`)
	l.want("shown again", "cedar", "fern", "fern", "false")
	l.want("shown again, agreed before", "birch", "fern", "", "true")
	l.want("shown again, the new player", "fern", "fern", "", "true")
	l.refused("shown again", "ash", fmt.Sprintf("not agreed to the new-player rule yet %v", l.ids("ash", "cedar")))
	// only the new player's own; a call without the field changes nothing
	l.call("cedar", CallLobbySetNewVisible, `{"visible":false}`)
	l.call("fern", CallLobbySetNewVisible, `{}`)
	l.want("somebody else's call", "cedar", "fern", "fern", "false")
	l.call("fern", CallLobbySetNewVisible, `{"visible":false}`)
	l.call("cedar", CallLobbySetReady, `{"ready":true}`)
	l.wantRecord(l.starts("ash"), store.NewPlayers{Hidden: l.ids("fern"), Agreed: l.ids("birch")})
}

// A new player, also with the own sprout hidden, and a spectator are never asked (R4); a new spectator has no sprout
// until the admin moves them to a team, which asks the others again.
func TestNewPlayersNeverAsked(t *testing.T) {
	l := makeNewLobby(t, "ash", "birch", "fern+", "sorrel+", "olive/s", "hazel+/s")
	l.call("sorrel", CallLobbySetNewVisible, `{"visible":false}`)
	for _, n := range []string{"fern", "sorrel", "olive", "hazel"} {
		if st := l.state(n); st.NewPlayers != nil && st.NewPlayers.Ask != nil {
			t.Errorf("%s is asked: %+v", n, st.NewPlayers)
		}
		l.call(n, CallLobbyAgreeNew, `{}`) // refused
	}
	l.want("the lobby", "olive", "fern", "", "-")
	l.call("ash", CallLobbyAgreeNew, `{}`)
	l.call("fern", CallLobbySetNewVisible, `{"visible":false}`)
	l.call("birch", CallLobbySetReady, `{"ready":true}`)
	l.want("nobody visible on a team", "birch", "", "", "true")
	l.move("ash", "hazel", 1)
	l.want("hazel came from the spectators", "birch", "hazel", "hazel", "false")
	hg := l.ts.s.hosted.get(1)
	hg.mu.Lock()
	defer hg.mu.Unlock()
	if got := hg.custom.newPlayers.agreed; len(got) != 1 || !got[l.cs["ash"].id] {
		t.Errorf("agreed: %v, want the admin alone", got)
	}
}

// Two new players (R3): both named, one agreement for both; with one hidden the other is still asked about.
func TestNewPlayersTwo(t *testing.T) {
	l := makeNewLobby(t, "ash", "birch", "fern+", "sorrel+")
	l.want("two", "birch", "fern sorrel", "fern sorrel", "false")
	l.call("fern", CallLobbySetNewVisible, `{"visible":false}`)
	l.want("one hidden", "birch", "sorrel", "sorrel", "false")
	l.call("birch", CallLobbyAgreeNew, `{}`)
	l.call("fern", CallLobbySetNewVisible, `{"visible":true}`)
	l.want("agreed once", "birch", "fern sorrel", "", "false")
	l.call("ash", CallLobbyAgreeNew, `{}`)
	for _, n := range []string{"birch", "fern", "sorrel"} {
		l.call(n, CallLobbySetReady, `{"ready":true}`)
	}
	l.wantRecord(l.starts("ash"), store.NewPlayers{New: l.ids("fern", "sorrel"), Agreed: l.ids("ash", "birch")})
}

// A class without newPlayers in lobby.enter, and a client without the class (R3): sees the sprouts, is never asked and
// never held up; the log says once per player that they can't be asked (cedar never enters, so
// only the start's line has her), and the start's record has them.
func TestNewPlayersClassWithoutPrompt(t *testing.T) {
	l := makeNewLobby(t, "ash/-", "birch/-", "cedar/0", "fern+")
	l.want("the lobby", "birch", "fern", "", "false")
	l.want("the lobby", "ash", "fern", "", "-")
	l.call("birch", CallLobbyEnter, `{}`)
	l.call("birch", CallLobbySetReady, `{"ready":true}`)
	l.want("READY", "birch", "fern", "", "true")
	l.call("fern", CallLobbySetReady, `{"ready":true}`)
	l.wantRecord(l.starts("ash"), store.NewPlayers{New: l.ids("fern"), Unasked: l.ids("ash", "birch", "cedar")})
	if want := fmt.Sprintf("new players at the start: %v never asked", l.ids("ash", "birch", "cedar")); !strings.Contains(l.ts.log.String(), want) {
		t.Errorf("the log lacks %q", want)
	}
	for _, n := range []string{"ash", "birch"} {
		if got := strings.Count(l.ts.log.String(), fmt.Sprintf("player %d can't be asked", l.cs[n].id)); got != 1 {
			t.Errorf("%s: %d log lines, want 1", n, got)
		}
	}
}

// The draft's START waits for the agreement (R5): refused, no draft begins; after it the draft begins, and during it
// the new player can't hide the sprout.
func TestNewPlayersDraftStart(t *testing.T) {
	ts, _, cs, us, start, _ := draftLobbyN(t, func(s *Server) { s.NewPlayers = NewPlayers{Games: 1, Bonus: 1} },
		[]string{"ash", "fern"})
	ash, fern := cs[0], cs[1]
	hg := ts.s.hosted.get(1)
	hg.mu.Lock()
	for _, hp := range hg.players { // ash isn't new
		if !hp.newRead || !hp.isNew {
			t.Errorf("%s: a fresh account isn't new", hp.p.Name)
		}
		hp.isNew = hp.p.ID == fern.id
	}
	hg.mu.Unlock()
	us[0].call(CallLobbyEnter, `{"newPlayers":1}`)
	time.Sleep(30 * time.Millisecond)
	drafting := func() bool {
		hg.mu.Lock()
		defer hg.mu.Unlock()
		return hg.custom.draft != nil
	}
	wantError(t, "START before the admin agreed", ash.gm(CmdGameManagerAdvanceGameState, start), ErrInvalidGameStateAction)
	if drafting() || !strings.Contains(ts.log.String(), fmt.Sprintf("refused: not agreed to the new-player rule yet [%d];", ash.id)) {
		t.Fatalf("a draft runs, or no reason in the log")
	}
	us[0].call(CallLobbyAgreeNew, `{}`)
	time.Sleep(30 * time.Millisecond)
	wantError(t, "START begins the draft", ash.gm(CmdGameManagerAdvanceGameState, start), ErrInvalidGameStateAction)
	if !drafting() {
		t.Fatal("no draft after the agreement")
	}
	us[1].call(CallLobbySetNewVisible, `{"visible":false}`)
	time.Sleep(30 * time.Millisecond)
	hg.mu.Lock()
	defer hg.mu.Unlock()
	if hg.custom.newPlayers.hidden[fern.id] {
		t.Error("hidden during a draft")
	}
}

// newFinished is a finished custom game of ten humans on s, five a side, whose player 0 was new and visible at the
// start; change alters it.
func newFinished(s *Server, change func(hg *hostedGame)) *hostedGame {
	hg := incomeGame(s, 7, gmshost.ModeCustom, "2", s.Now())
	hg.custom = &customLobby{started: true, browsable: true}
	hg.players = nil
	for i := range 10 {
		hg.players = append(hg.players, &hostedPlayer{p: Player{ID: store.FirstPersonaID + int64(i), Name: fmt.Sprintf("p%d", i),
			Team: int64(i % 2)}, userID: store.FirstUserID + int64(i), joined: true, atStart: true, index: i, indexed: true})
	}
	hg.newAtStart = store.NewPlayers{New: []int64{store.FirstPersonaID}, Agreed: []int64{store.FirstPersonaID + 1}}
	if change != nil {
		change(hg)
	}
	return hg
}

// The finished match's record is written with it and read back (R6), and shows on none of the lists the pages use.
func TestNewPlayersRecordStored(t *testing.T) {
	ts := newTCPServer(t, func(s *Server) { s.NewPlayers = NewPlayers{Games: 5, Bonus: 1} })
	hg := newFinished(ts.s, nil)
	id := hg.storeMatch(hg.historyMatch(gmshost.FinishGame{WinnerTeam: 1, DurationMs: 1500000, Reason: "guardian"}))
	m, found, err := ts.s.Store.Match(id)
	want := fmt.Sprintf(`{"new":[%d],"agreed":[%d]}`, store.FirstPersonaID, store.FirstPersonaID+1)
	if err != nil || !found || m.NewPlayers != want {
		t.Errorf("stored %q (%v), want %q", m.NewPlayers, err, want)
	}
	if ms, err := ts.s.Store.RecentMatches(0, 10); err != nil || len(ms) != 1 || ms[0].NewPlayers != "" {
		t.Errorf("the list: %+v %v", ms, err)
	}
	// the match counts as a full one for everyone in it: the seats the bonus is decided on are the stored ones
	if !ts.s.NewPlayers.fullRule().Full(m.Seats) {
		t.Errorf("not a full match: %+v", m.Seats)
	}
}

// newPlayerBonusLocked (R7): true for a full 5v5 with a visible new player who stayed; false without each part; the
// test aid takes a small match with bots.
func TestNewPlayerBonus(t *testing.T) {
	ts := newTCPServer(t, func(s *Server) { s.NewPlayers = NewPlayers{Games: 5, Bonus: 1} })
	bot := func(hg *hostedGame) {
		hg.players = hg.players[:9]
		hg.seatStats = map[int]gmshost.SeatStats{9: {Index: 9, Bot: true, Team: 2}}
	}
	for _, c := range []struct {
		what   string
		games  int
		test   int
		change func(hg *hostedGame)
		want   bool
	}{
		{"a full match", 5, 0, nil, true},
		{"somebody else left", 5, 0, func(hg *hostedGame) { hg.players[4].removed = true }, true},
		{"a second new player stayed", 5, 0, func(hg *hostedGame) {
			hg.newAtStart.New = append(hg.newAtStart.New, store.FirstPersonaID+2)
			hg.players[0].removed = true
		}, true},
		{"a queued match", 5, 0, func(hg *hostedGame) { hg.custom, hg.mode = nil, gmshost.ModePvP }, true},
		{"the feature off", 0, 0, nil, false},
		{"no new player", 5, 0, func(hg *hostedGame) { hg.newAtStart.New = nil }, false},
		{"the new player hidden", 5, 0, func(hg *hostedGame) {
			hg.newAtStart = store.NewPlayers{Hidden: hg.newAtStart.New}
		}, false},
		{"the new player left", 5, 0, func(hg *hostedGame) { hg.players[0].removed = true }, false},
		{"the new player never reached the match", 5, 0, func(hg *hostedGame) { hg.players[0].joined = false }, false},
		{"nine humans", 5, 0, func(hg *hostedGame) { hg.players = hg.players[:9] }, false},
		{"nine humans and a bot", 5, 0, bot, false},
		{"six against four", 5, 0, func(hg *hostedGame) { hg.players[1].p.Team = 0 }, false},
		{"--test-full-match 9 with a bot", 5, 9, bot, true},
		{"--test-full-match 10 with nine humans", 5, 10, bot, false},
	} {
		ts.s.NewPlayers = NewPlayers{Games: c.games, Bonus: 1, TestFullMatch: c.test}
		hg := newFinished(ts.s, c.change)
		hg.mu.Lock()
		if got := hg.newPlayerBonusLocked(); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
		hg.mu.Unlock()
	}
}

// The queued game's line (R8) with one, two and three new players.
func TestNewPlayersNoteText(t *testing.T) {
	const rest = " new. Targeting a new player on purpose counts as ruining the game and gives a strike."
	for want, names := range map[string][]string{
		"Fern is" + rest:                  {"Fern"},
		"Fern and Sorrel are" + rest:      {"Fern", "Sorrel"},
		"Ash, Fern and Sorrel are" + rest: {"Ash", "Fern", "Sorrel"},
	} {
		if got := newPlayersNoteText(names); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// A queued game's start (R6, R8): no lobby, so every new player counts as visible; one System line with record 118
// after RulesNoteDelay, once, whatever the host sends twice; the stored match has the record. The same line in the
// next game is numbered (the client shows a text once per record). A custom game sends none.
func TestNewPlayersQueuedGame(t *testing.T) {
	var hosts *gmshost.Manager
	ts := newTCPServer(t, func(s *Server) {
		s.NewPlayers = NewPlayers{Games: 1, Bonus: 1}
		s.RulesNoteDelay = 20 * time.Millisecond
		s.MM = matchmaker.New(matchmaker.Config{TeamSize: 1, MinPlayers: 2})
		s.Content = loadFixtureContent(t)
		l := &gmshost.FakeLauncher{Run: func(env gmshost.Env, p *gmshost.FakeProcess) {
			gmshost.PlayHost(env, p, func(h *gmshost.HostConn, cg gmshost.CreateGame) error {
				for _, r := range cg.Roster {
					h.Send(gmshost.AddPlayer{User: r.User, Index: r.Index})
				}
				h.Send(gmshost.GMSUpdate{Phase: gmshost.PhaseInGame})
				h.Send(gmshost.GMSUpdate{Phase: gmshost.PhaseInGame})
				time.Sleep(150 * time.Millisecond)
				return h.Send(gmshost.FinishGame{WinnerTeam: 1, DurationMs: 600000, Reason: "guardian"})
			})
		}}
		hosts = gmshost.NewManager(gmshost.Config{Log: s.Log, Launcher: l, Pool: gmshost.NewPool(GMSPort+7, GMSPort+8),
			ExitTimeout: time.Second})
		if err := hosts.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		s.Hosts = hosts
	})
	t.Cleanup(hosts.Close)
	a, b := ts.client("ash@example.com"), ts.client("fern@example.com")
	playedFull(t, ts, 1, a)
	const line = "fern is new. Targeting a new player on purpose counts as ruining the game and gives a strike."
	for i, want := range []string{line, line + " (2)"} {
		a.queue(10800000)
		b.queue(10800000)
		for _, c := range []*tcpClient{a, b} {
			tag, attrs := c.systemNote()
			if tag != SystemTagBroadcast || attrs[BroadcastAttrID] != "118" || attrs[BroadcastAttrText] != want ||
				attrs[BroadcastAttrFlags] != fmt.Sprint(BroadcastChatLine) {
				t.Errorf("game %d: %s got tag %d %v, want %q", i+1, c.name, tag, attrs, want)
			}
			c.none(ComponentMessaging, NotifyMessageID, 60*time.Millisecond)
			c.note(ComponentGameManager, NotifyPlayerRemovedID)
		}
	}
	ms, err := ts.s.Store.RecentMatches(0, 1)
	if err != nil || len(ms) != 1 {
		t.Fatal(err, ms)
	}
	if m, _, _ := ts.s.Store.Match(ms[0].ID); m.NewPlayers != fmt.Sprintf(`{"new":[%d]}`, b.id) {
		t.Errorf("stored %q", m.NewPlayers)
	}
	custom := newFinished(ts.s, nil)
	custom.queuedNewPlayers()
	if custom.newKept {
		t.Error("a custom game took the queued game's way")
	}
}

// A store that can't answer (R2): the player isn't new, and the log says why.
func TestNewPlayersStoreError(t *testing.T) {
	ts := newTCPServer(t, func(s *Server) { s.NewPlayers = NewPlayers{Games: 5, Bonus: 1} })
	ts.s.Store.Close()
	if ts.s.isNewPlayer(store.FirstUserID) {
		t.Error("new by an error")
	}
	if log := ts.log.String(); !strings.Contains(log, "its full matches can't be read, so it isn't a new player") {
		t.Errorf("log:\n%s", log)
	}
}
