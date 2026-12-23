package blaze

import (
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/golden"
	"dawngate/server/internal/tdf"
)

// lobbyEvents are the names of the lobby.left and lobby.state events u hears until it has been quiet for a while.
func (u *uiClient) lobbyEvents() string {
	u.t.Helper()
	var got []string
	for {
		u.nc.SetReadDeadline(time.Now().Add(250 * time.Millisecond))
		line, err := u.read()
		if err != nil {
			return strings.Join(got, " ")
		}
		switch {
		case line == `{"event":"lobby.left","data":{}}`:
			got = append(got, "left")
		case strings.HasPrefix(line, `{"event":"lobby.left"`):
			u.t.Errorf("lobby.left as %s", line)
		case strings.HasPrefix(line, `{"event":"lobby.state"`):
			got = append(got, "state")
		}
	}
}

// wantLeft checks who heard lobby.left, once and as the lobby's last event; the others (of l.us) never.
func (l *newLobby) wantLeft(what string, names ...string) {
	l.t.Helper()
	for name, u := range l.us {
		got := u.lobbyEvents()
		left := false
		for _, n := range names {
			left = left || n == name
		}
		if n := strings.Count(got, "left"); left && (n != 1 || !strings.HasSuffix(got, "left")) || !left && n != 0 {
			l.t.Errorf("%s: %s heard %q", what, name, got)
		}
	}
}

func (l *newLobby) remove(by, name string, reason int64) {
	l.t.Helper()
	wantReply(l.t, by+" removes "+name, l.cs[by].gm(CmdGameManagerRemovePlayer,
		tdf.NewWriter().Int("CNTX", 0).Int("GID", 1).Int("PID", l.cs[name].id).Int("REAS", reason).Bytes()))
}

// A player's place in the lobby ends: lobby.left goes to that player alone, after the lobby's last state for it. Coming
// back and entering again (another menu page) send none.
func TestLobbyLeft(t *testing.T) {
	l := makeNewLobby(t, "ash", "birch", "cedar", "fern+")
	l.wantLeft("the lobby stands")
	l.remove("birch", "birch", 6)
	l.wantLeft("birch leaves", "birch")
	wantReply(t, "birch is back", l.cs["birch"].gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, l.g, "joingame_browser_request"))))
	l.call("birch", CallLobbyEnter, `{"newPlayers":1}`)
	l.wantLeft("birch is back")
	l.call("birch", CallLobbyEnter, `{"newPlayers":1}`)
	l.wantLeft("birch was on another page")
	l.remove("ash", "cedar", RemovedPlayerKicked)
	l.wantLeft("cedar is kicked", "cedar")
	l.remove("ash", "ash", 6)
	l.wantLeft("the host leaves: the lobby ends", "ash", "birch", "fern")
	if n := strings.Count(l.ts.log.String(), "place in the lobby ended: lobby.left"); n != 5 {
		t.Errorf("%d log lines, want 5", n)
	}
}

// A start isn't the end of a place, nor is leaving the match after it.
func TestLobbyLeftStart(t *testing.T) {
	l := makeNewLobby(t, "ash", "fern+")
	l.call("ash", CallLobbyAgreeNew, `{}`)
	l.call("fern", CallLobbySetReady, `{"ready":true}`)
	l.starts("ash")
	l.wantLeft("the start")
	l.remove("fern", "fern", 6)
	l.remove("ash", "ash", 6)
	l.wantLeft("they leave the match")
}

// A lobby with a match host ends with it; a player in another lobby by then hears that lobby's state after the event.
func TestLobbyLeftHostEnds(t *testing.T) {
	d := makeNewDraft(t, "fern", "ash", "olive", "fern")
	l := &newLobby{t: t, ts: d.ts, g: d.g, cs: d.cs, us: d.us}
	l.wantLeft("the lobby stands")
	d.hg.tellLobbyLeft(l.cs["olive"].id) // as an old connection's late end: olive is in this lobby
	if got := l.us["olive"].lobbyEvents(); got != "left state" {
		t.Errorf("olive heard %q", got)
	}
	l.remove("ash", "ash", 6)
	time.Sleep(300 * time.Millisecond)
	l.wantLeft("the host leaves", "ash", "olive", "fern")
}

// With the feature off nobody hears lobby.left.
func TestLobbyLeftOff(t *testing.T) {
	ts, _, cs, us, _, _ := draftLobbyN(t, nil, []string{"ash", "olive", "fern"})
	l := &newLobby{t: t, ts: ts, cs: map[string]*tcpClient{}, us: map[string]*uiClient{}}
	for i, n := range []string{"ash", "olive", "fern"} {
		l.cs[n], l.us[n] = cs[i], us[i]
	}
	l.remove("olive", "olive", 6)
	l.remove("ash", "fern", RemovedPlayerKicked)
	l.remove("ash", "ash", 6)
	time.Sleep(300 * time.Millisecond)
	l.wantLeft("off")
	if strings.Contains(ts.log.String(), EventLobbyLeft) {
		t.Error("the log speaks of it")
	}
}

// With the feature off a player who left before the draft began comes back to the old team while it runs, as before M47
// (TestNewPlayersBackDuringDraft: with it on, only as a spectator).
func TestNewPlayersOffBackDuringDraft(t *testing.T) {
	ts, _, cs, us, start, addr := draftLobbyN(t, nil, []string{"ash", "olive", "fern"})
	l := &newDraft{t: t, ts: ts, g: golden.Load(t), hg: ts.s.hosted.get(1), cs: map[string]*tcpClient{}, us: map[string]*uiClient{},
		admin: cs[0], start: start, addr: addr}
	for i, n := range []string{"ash", "olive", "fern"} {
		l.cs[n], l.us[n] = cs[i], us[i]
	}
	team := l.team("olive")
	l.leave("olive")
	l.us["fern"].call(CallLobbySetReady, `{"ready":true}`)
	time.Sleep(30 * time.Millisecond)
	l.begin()
	l.join("olive", "joingame_browser_request")
	if got := l.team("olive"); got != team || !l.drafting() {
		t.Errorf("back on team %d, was on %d; drafting %v", got, team, l.drafting())
	}
}
