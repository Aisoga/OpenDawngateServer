package blaze

import (
	"strings"
	"testing"

	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
)

// SPECBACK: a team player who left a custom game's lobby before the start has no seat in the match. These tests play
// the case with a fake match host: A creates the game (team index 0, the admin), B joins a team and loses its
// connection in the lobby, C joins a team and stays, A starts, then B logs in again.

// specBackGame plays it up to the start and returns A, C and B's second client (logged in, not joined yet).
func specBackGame(t *testing.T, ts *tcpServer, host *customHost) (a, c, b2 *tcpClient) {
	t.Helper()
	g := golden.Load(t)
	a, b := specGame(t, ts, host, false)
	c = ts.client("charlie@example.com")
	wantReply(t, "C joins", c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	c.note(ComponentGameManager, NotifyGameSetupID)
	b.c.Close()
	if rp := hostNext[gmshost.RemovePlayer](t, host); rp.User != b.id || rp.Reason != "BLAZESERVER_CONN_LOST" {
		t.Fatalf("removePlayer %+v", rp)
	}
	wantReply(t, "start", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))))
	if got := describeRoster(hostNext[gmshost.StartGame](t, host).Roster); strings.Contains(got, "2000000002") {
		t.Fatalf("startGame lists B, who left the lobby: %s", got)
	}
	b2 = ts.client("bravo@example.com")
	if b2.id != b.id {
		t.Fatalf("B's second login is persona %d, the first was %d", b2.id, b.id)
	}
	return a, c, b2
}

// hostRosterWith returns the host's first updateRoster from now on that lists user (described), skipping the
// earlier ones (the roster after a leave).
func hostRosterWith(t *testing.T, host *customHost, user string) string {
	t.Helper()
	for range 4 {
		if got := describeRoster(hostNext[gmshost.UpdateRoster](t, host).Roster); strings.Contains(got, user+"@") {
			return got
		}
	}
	t.Fatalf("no updateRoster lists %s", user)
	return ""
}

// The reported case: B's SPECTATE GAME makes it a spectator (the host's roster has it at index 10, the others hear of
// it on the spectator team); JOIN GAME is refused as for any newcomer, and it doesn't take back its old team.
func TestSpecBackLobbyLeaverSpectates(t *testing.T) {
	ts, host := newCustomHostServer(t, nil)
	g := golden.Load(t)
	a, _, b2 := specBackGame(t, ts, host)

	wantError(t, "B joins a team of the started game",
		b2.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))), ErrGameInProgress)
	wantReply(t, "B spectates", b2.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))))
	b2.note(ComponentGameManager, NotifyGameSetupID)
	// A's NotifyPlayerJoining for B's return (B's and C's from the lobby came before it)
	a.wait("B's return in a NotifyPlayerJoining", func(f fire.Frame) bool {
		if f.Component != ComponentGameManager || f.Command != NotifyPlayerJoiningID || f.Type != fire.Notification {
			return false
		}
		pdat, _ := decode(t, f).Sub("PDAT")
		pid, _ := pdat.Int("PID")
		team, _ := pdat.Int("TIDX")
		return pid == b2.id && team == SpectatorTeam
	})
	if got := hostRosterWith(t, host, "2000000002"); !strings.Contains(got, "2000000002@10/spectator") {
		t.Errorf("updateRoster after B's spectate %s", got)
	}
	log := ts.log.String()
	for _, want := range []string{
		"joinGame: game 1: started: it left the lobby before the start, so only a spectator may join; error reply",
		"game 1: player 2000000002 is back as a spectator, without a seat in the match (the spectators, slot 1, 3 players now; started true)",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q", want)
		}
	}
	if strings.Contains(log, "player 2000000002 is back (team") {
		t.Error("B came back onto its old team")
	}
}

// A player who was in the match at the start still comes back onto its team (a reconnect), whatever it asks for;
// only the lobby leavers lose their team.
func TestSpecBackSeatedPlayerKeepsTeam(t *testing.T) {
	ts, host := newCustomHostServer(t, nil)
	g := golden.Load(t)
	_, c, _ := specBackGame(t, ts, host)

	c.c.Close()
	if rp := hostNext[gmshost.RemovePlayer](t, host); rp.User != c.id {
		t.Fatalf("removePlayer %+v", rp)
	}
	c2 := ts.client("charlie@example.com")
	wantReply(t, "C is back", c2.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))))
	c2.note(ComponentGameManager, NotifyGameSetupID)
	if got := hostRosterWith(t, host, "2000000003"); strings.Contains(got, "2000000003@10/spectator") {
		t.Errorf("updateRoster after C's return %s", got)
	}
	if log := ts.log.String(); !strings.Contains(log, "game 1: player 2000000003 is back (team 0, slot 2,") {
		t.Errorf("log lacks C's return onto team 0")
	}
}

// A spectator who joined after the start and left comes back among the spectators, as before.
func TestSpecBackLateSpectatorReturns(t *testing.T) {
	ts, host := newCustomHostServer(t, nil)
	g := golden.Load(t)
	specBackGame(t, ts, host)

	d := ts.client("delta@example.com")
	wantReply(t, "D spectates", d.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))))
	d.note(ComponentGameManager, NotifyGameSetupID)
	d.c.Close()
	if rp := hostNext[gmshost.RemovePlayer](t, host); rp.User != d.id {
		t.Fatalf("removePlayer %+v", rp)
	}
	d2 := ts.client("delta@example.com")
	wantReply(t, "D is back", d2.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))))
	d2.note(ComponentGameManager, NotifyGameSetupID)
	if log := ts.log.String(); !strings.Contains(log, "player 2000000004 is back (the spectators,") {
		t.Errorf("log lacks D's return among the spectators")
	}
}
