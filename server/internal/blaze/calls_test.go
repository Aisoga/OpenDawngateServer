package blaze

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/web"
)

// callsTitle is the called lobby's title: made up so that a test finds it wherever it shouldn't be.
const callsTitle = "Title-nobody-may-read"

// callsBench is a server with "Call players" on, a fake match host and the queue's room, and its clock.
type callsBench struct {
	*tcpServer
	t     *testing.T
	host  *customHost
	ui    string
	room  int64
	ahead atomic.Int64 // what the server's clock is ahead by
}

func newCallsBench(t *testing.T, wait time.Duration, setup ...func(s *Server)) *callsBench {
	t.Helper()
	b := &callsBench{t: t}
	b.tcpServer, b.host = newCustomHostServer(t, func(s *Server) {
		s.Now = func() time.Time { return time.Now().Add(time.Duration(b.ahead.Load())) }
		rooms, err := ParseChatRooms(DefaultChatRooms)
		if err != nil {
			t.Fatal(err)
		}
		s.SetChatRooms(rooms)
		b.room = rooms[2].ID
		for _, f := range setup {
			f(s)
		}
	})
	b.ui = attachUI(t, b.tcpServer)
	b.s.enableCallPlayers(wait, 0) // 0: who can be reached is looked up at every question
	return b
}

// later moves the server's clock on.
func (b *callsBench) later(d time.Duration) { b.ahead.Add(int64(d)) }

// lobby makes a custom game with teams of teamCap, its creator and the creator's UI channel.
func (b *callsBench) lobby(email string, teamCap int64, private bool) (*tcpClient, *uiClient, int64) {
	b.t.Helper()
	tc := b.client(email)
	p := "0"
	if private {
		p = "1"
	}
	wantReply(b.t, "create", tc.gm(CmdGameManagerResetDedicatedServer, tdf.NewWriter().String("GNAM", callsTitle).Int("TCAP", teamCap).
		List("TIDS", tdf.TypeInt, []int64{1, 2, 3}).
		Map("ATTR", tdf.TypeString, tdf.TypeString, tdf.KV("GameFlags", "2"), tdf.KV(AttrPrivateMatch, p)).Bytes()))
	cg := <-b.host.created
	tc.note(ComponentGameManager, NotifyGameSetupID)
	u := uiConnect(b.t, b.ui, tc)
	u.call(CallLobbyEnter, "")
	u.event(EventLobbyState)
	return tc, u, cg.GameID
}

func (b *callsBench) join(tc *tcpClient, gid, team int64) {
	b.t.Helper()
	wantReply(b.t, tc.name+" joins", tc.gm(CmdGameManagerJoinGame, tdf.NewWriter().Int("GID", gid).Int("TIDX", team).Bytes()))
	tc.settle()
}

// listener logs an account in by the launcher's check and starts listening with its kept login.
func (b *callsBench) listener(name string) (ticket, token string, next int64) {
	b.t.Helper()
	from := netip.MustParseAddr("203.0.113.40")
	stay := b.s.LauncherCheck(web.LauncherLoginRequest{Name: name, Password: testPassword, Stay: true}, from)
	if !stay.OK {
		b.t.Fatalf("%s: %+v", name, stay)
	}
	a := b.s.LauncherListen(web.LauncherListenRequest{Name: name, Token: stay.Token, Kinds: []string{"custom"}}, from, nil)
	if !a.OK || a.Ticket == "" || a.Next == nil {
		b.t.Fatalf("%s: %+v", name, a)
	}
	return a.Ticket, stay.Token, *a.Next
}

// poll asks with a ticket for what is after a number.
func (b *callsBench) poll(ticket string, after int64) web.LauncherListenAnswer {
	return b.s.LauncherListen(web.LauncherListenRequest{Ticket: ticket, After: &after}, netip.Addr{}, nil)
}

type lobbyStateCall struct {
	Data struct {
		Call   *LobbyCall `json:"call"`
		Coming []string   `json:"coming"`
	} `json:"data"`
}

// press presses the button and returns the lobby.state that answers it.
func press(t *testing.T, u *uiClient, args string) lobbyStateCall {
	t.Helper()
	u.drain()
	u.call(CallLobbyCall, args)
	return stateCall(t, u.event(EventLobbyState))
}

func stateCall(t *testing.T, line string) lobbyStateCall {
	t.Helper()
	var s lobbyStateCall
	if err := json.Unmarshal([]byte(line), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (b *callsBench) made() int64 {
	b.s.calls.mu.Lock()
	defer b.s.calls.mu.Unlock()
	return b.s.calls.last
}

// Who may call: the creator of a lobby others can join, once every 10 minutes for an account and for an address; a
// guest, and a private, full, started or drafting lobby change nothing. Whatever is in the arguments is never read.
func TestCallPlayersWhoMayCall(t *testing.T) {
	for _, tc := range []struct {
		what    string
		private bool
		teamCap int64
		guest   bool // the guest presses the button
		with    int  // guests that join a team
		change  func(b *callsBench, creator *tcpClient, hg *hostedGame)
		can     bool // what the creator is told
		called  bool
	}{
		{what: "the creator", teamCap: 5, can: true, called: true},
		{what: "the creator with a guest", teamCap: 5, with: 1, can: true, called: true},
		{what: "a guest", teamCap: 5, with: 1, guest: true, can: true},
		{what: "a private lobby", teamCap: 5, private: true},
		{what: "a full lobby", teamCap: 1, with: 1},
		{what: "a started game", teamCap: 5, change: func(_ *callsBench, _ *tcpClient, hg *hostedGame) {
			hg.mu.Lock()
			hg.custom.started = true
			hg.mu.Unlock()
		}},
		{what: "a running draft", teamCap: 5, change: func(_ *callsBench, _ *tcpClient, hg *hostedGame) {
			hg.mu.Lock()
			hg.custom.draft = &draftRun{}
			hg.mu.Unlock()
		}},
		{what: "within ten minutes", teamCap: 5, can: true, change: func(b *callsBench, creator *tcpClient, _ *hostedGame) {
			b.s.calls.byUser[creator.id] = b.s.Now().Add(-9 * time.Minute)
		}},
		{what: "after ten minutes", teamCap: 5, can: true, called: true, change: func(b *callsBench, creator *tcpClient, _ *hostedGame) {
			b.s.calls.byUser[creator.id] = b.s.Now().Add(-callEvery)
			b.s.calls.byAddr["127.0.0.1"] = b.s.Now().Add(-callEvery)
		}},
		{what: "another account at the address", teamCap: 5, can: true, change: func(b *callsBench, _ *tcpClient, _ *hostedGame) {
			b.s.calls.byAddr["127.0.0.1"] = b.s.Now().Add(-time.Minute)
		}},
	} {
		t.Run(tc.what, func(t *testing.T) {
			b := newCallsBench(t, time.Second)
			creator, u, gid := b.lobby("kara@example.com", tc.teamCap, tc.private)
			presser := u
			for i := 0; i < tc.with; i++ {
				g := b.client(fmt.Sprintf("guest%d@example.com", i))
				b.join(g, gid, 1)
				gu := uiConnect(t, b.ui, g)
				gu.call(CallLobbyEnter, "")
				gu.event(EventLobbyState)
				if tc.guest {
					presser = gu
				}
			}
			hg := b.s.hosted.get(gid)
			if tc.change != nil {
				tc.change(b, creator, hg)
			}
			if tc.what == "a started game" || tc.what == "a running draft" { // their lobby.state is another feature's
				b.s.lobbyCall(creator.id)
			} else {
				st := press(t, presser, `{"game":1,"text":"[url]x","by":{"a":[1,2]}}`)
				if tc.guest {
					if st.Data.Call != nil {
						t.Errorf("a guest is told of the button: %+v", st.Data.Call)
					}
				} else if st.Data.Call == nil || st.Data.Call.Can != tc.can {
					t.Errorf("the creator is told %+v, want can %v", st.Data.Call, tc.can)
				} else if tc.called && (st.Data.Call.WaitS < 590 || st.Data.Call.WaitS > 600) {
					t.Errorf("the wait after a call is %d s", st.Data.Call.WaitS)
				}
			}
			if lc, _ := b.s.lobbyCallState(hg); lc == nil || lc.Can != tc.can {
				t.Errorf("the button's state %+v, want can %v", lc, tc.can)
			}
			if got := b.made() == 1; got != tc.called {
				t.Errorf("a call was made: %v, want %v", got, tc.called)
			}
			if tc.called { // the second within the ten minutes is none
				if press(t, u, "").Data.Call.WaitS == 0 || b.made() != 1 {
					t.Errorf("a second call at once: %d calls", b.made())
				}
			}
		})
	}
}

// A practice group's lobby has no button, and neither has a lobby on a server that has it off.
func TestCallPlayersOffAndPractice(t *testing.T) {
	b := newCallsBench(t, time.Second)
	_, u, gid := b.lobby("kara@example.com", 5, false)
	hg := b.s.hosted.get(gid)
	hg.mu.Lock()
	hg.custom.browsable = false
	hg.mu.Unlock()
	if lc, _ := b.s.lobbyCallState(hg); lc != nil {
		t.Errorf("a practice group: %+v", lc)
	}
	hg.mu.Lock()
	hg.custom.browsable = true
	hg.mu.Unlock()
	b.s.calls.mu.Lock()
	b.s.calls.on = false
	b.s.calls.mu.Unlock()
	u.drain()
	u.call(CallLobbyEnter, "")
	if line := u.event(EventLobbyState); strings.Contains(line, `"call"`) || strings.Contains(line, `"coming"`) {
		t.Errorf("off: %s", line)
	}
}

// Who is reached, and how many the button says: the listeners and the queue's room, each account once, without the
// creator, who is in this lobby, in a match, removed from it, or blocked the creator; below three no number.
func TestCallPlayersReach(t *testing.T) {
	b := newCallsBench(t, 50*time.Millisecond)
	creator, u, gid := b.lobby("kara@example.com", 5, false)
	hg := b.s.hosted.get(gid)
	reach := func(what string, want int) {
		t.Helper()
		lb, ok := b.s.callLobbyOf(gid)
		if got := b.s.callReach(lb); !ok || got != want {
			t.Errorf("%s: reaches %d, want %d", what, got, want)
		}
		if want < callReachMin {
			want = 0
		}
		if lc, _ := b.s.lobbyCallState(hg); lc == nil || lc.Reach != want {
			t.Errorf("%s: the button says %+v, want %d", what, lc, want)
		}
	}
	reach("nobody", 0)
	b.listener("kara@example.com") // the creator's own launcher
	reach("the creator listens", 0)
	b.listener("one@example.com")
	two, _, _ := b.listener("two@example.com")
	reach("two", 2)
	b.listener("two@example.com") // the laptop too
	reach("two, one of them twice", 2)
	inRoom := b.client("one@example.com") // listens, and is in the room
	wantReply(t, "room", inRoom.joinRoom(b.room))
	reach("one of them in the room too", 2)
	room := b.client("room@example.com")
	wantReply(t, "room", room.joinRoom(b.room))
	reach("a member of the room who doesn't listen", 3)
	other := b.client("other@example.com")
	wantReply(t, "another room", other.joinRoom(b.room-1))
	reach("somebody in another room", 3)
	if line := press(t, u, ""); line.Data.Call == nil || line.Data.Call.Reach != 3 {
		t.Errorf("the creator is told %+v", line.Data.Call)
	}

	// the call goes to exactly those, and the line in the room to its members
	got := func(name, ticket string) int {
		a := b.poll(ticket, 0)
		if !a.OK || a.Calls == nil {
			t.Fatalf("%s: %+v", name, a)
		}
		return len(*a.Calls)
	}
	if n := got("two", two); n != 1 {
		t.Errorf("a listener got %d calls", n)
	}
	want := "kara is looking for players: custom game on " + LevelDisplay(b.s.gameLevel(hg.game)) + ", 1 of 10. Join it from the game browser."
	for _, tc := range []*tcpClient{inRoom, room} {
		note := payloadOf(t, "Blaze::Messaging::ServerMessage", tc.note(ComponentMessaging, NotifyMessageID))
		pyld, _ := note.Sub("PYLD")
		if s := attrOf(t, pyld, MsgAttrTextUnfiltered); s != want {
			t.Errorf("%s's line: %s", tc.name, s)
		}
	}
	other.none(ComponentMessaging, NotifyMessageID, 50*time.Millisecond)

	// blocks: the listener's, changed while it listens
	twoClient := b.client("two@example.com")
	block := func(cmd uint16) {
		t.Helper()
		wantReply(t, "block", twoClient.reply(ComponentAssociationLists, cmd,
			twoClient.send(ComponentAssociationLists, cmd, updateListRequest(ListTypeBlock, 0, memberRef{ID: creator.id}))))
	}
	block(CmdALAddUsersToList)
	reach("one blocked the creator", 2)
	if n := got("two, who blocked the creator", two); n != 0 {
		t.Errorf("who blocked the creator got %d calls", n)
	}
	block(CmdALRemoveUsersFromList)
	reach("the block is gone", 3)

	// in this lobby, then removed from it
	b.join(twoClient, gid, 1)
	reach("a listener is in the lobby", 2)
	if n := got("two, in the lobby", two); n != 0 {
		t.Errorf("who is in the lobby got %d calls", n)
	}
	wantReply(t, "the kick", creator.gm(CmdGameManagerRemovePlayer, tdf.NewWriter().Int("GID", gid).Int("PID", twoClient.id).
		Int("REAS", RemovedPlayerKicked).Bytes()))
	reach("a listener was removed from the lobby", 2)
	if n := got("two, removed", two); n != 0 {
		t.Errorf("who was removed from the lobby got %d calls", n)
	}

	// in a match: another lobby whose game started
	match, _, mgid := b.lobby("room@example.com", 5, false)
	reach("a member of the room is in another lobby", 2)
	mhg := b.s.hosted.get(mgid)
	mhg.mu.Lock()
	mhg.custom.started = true
	mhg.mu.Unlock()
	_ = match
	reach("a member of the room is in a match", 1)
}

// The line in the room names the lobby's mod.
func TestCallPlayersTextWithMod(t *testing.T) {
	b := newCallsBench(t, time.Second)
	_, _, gid := b.lobby("kara@example.com", 5, false)
	hg := b.s.hosted.get(gid)
	hg.mu.Lock()
	hg.mod = &mods.PlayableMod{ID: "testmod", Title: "A Test Mod"}
	hg.mu.Unlock()
	lb, _ := b.s.callLobbyOf(gid)
	want := "kara is looking for players: custom game on " + LevelDisplay(lb.level) + " with A Test Mod, 1 of 10. Join it from the game browser."
	if got := callText(lb); got != want {
		t.Errorf("%s", got)
	}
	if a := b.s.callOf(&playerCall{id: "x", n: 1, at: b.s.Now()}, lb); a.Mod != "testmod" || a.ModTitle != "A Test Mod" {
		t.Errorf("%+v", a)
	}
}

// Tickets: a start is the login check (its code for a wrong token), four tickets an account, ten minutes, the stop,
// the end with the account; none of it needs a login check while it waits.
func TestListenTickets(t *testing.T) {
	b := newCallsBench(t, 20*time.Millisecond)
	from := netip.MustParseAddr("203.0.113.41")
	ticket, token, next := b.listener("kara")
	if next != 0 {
		t.Errorf("next %d", next)
	}
	if a := b.s.LauncherListen(web.LauncherListenRequest{Name: "kara", Token: token + "x", Kinds: []string{"custom"}}, from, nil); a.OK || a.Code == 0 || a.Ticket != "" {
		t.Errorf("a wrong token: %+v", a)
	}
	if a := b.poll(ticket, 99); !a.OK || a.Next == nil || *a.Next != 0 || a.Calls == nil || len(*a.Calls) != 0 {
		t.Errorf("an empty wait: %+v", a)
	}
	if a := b.poll("another", 0); a.OK || !a.Again {
		t.Errorf("an unknown ticket: %+v", a)
	}
	// four at a time; one that stopped asking makes room
	for i := 0; i < 3; i++ {
		b.listener("kara")
	}
	more := web.LauncherListenRequest{Name: "kara", Token: token, Kinds: []string{"custom"}}
	if a := b.s.LauncherListen(more, from, nil); a.OK || a.Code != errLimitServerBusy {
		t.Errorf("a fifth launcher: %+v", a)
	}
	b.later(callListenerFor)
	b.poll(ticket, 0)
	if a := b.s.LauncherListen(more, from, nil); !a.OK {
		t.Errorf("a fifth after the others went: %+v", a)
	}
	if a := b.poll(ticket, 0); !a.OK {
		t.Errorf("the one that still asks lost its ticket: %+v", a)
	}
	// it runs out after ten minutes, whatever it does
	b.later(callTicketLife)
	if a := b.poll(ticket, 0); a.OK || !a.Again {
		t.Errorf("after ten minutes: %+v", a)
	}
	// the stop, twice
	ticket, _, _ = b.listener("kara")
	for i := 0; i < 2; i++ {
		if a := b.s.LauncherListen(web.LauncherListenRequest{Ticket: ticket, Stop: true}, from, nil); !a.OK || a.Again {
			t.Errorf("stop: %+v", a)
		}
	}
	if a := b.poll(ticket, 0); !a.Again {
		t.Errorf("after the stop: %+v", a)
	}
	// the account's end: the ticket is gone at once, and a new one is refused
	b.s.calls.wait = 30 * time.Second
	ticket, _, _ = b.listener("kara")
	ended := make(chan web.LauncherListenAnswer, 1)
	go func() { ended <- b.poll(ticket, 0) }()
	b.waits(1)
	cred, _, _ := b.s.Store.Credentials("kara")
	if ids := b.s.listeningAccounts(); !slices.Contains(ids, cred.UserID) {
		t.Errorf("the status check doesn't look at it: %v", ids)
	}
	b.s.Store.SetStatus(cred.UserID, store.StatusBanned)
	b.s.EndAccountSessions(cred.UserID, "banned")
	select {
	case a := <-ended:
		if !a.Again {
			t.Errorf("banned while it waits: %+v", a)
		}
	case <-time.After(5 * time.Second):
		t.Error("a banned account still waits")
	}
	if a := b.s.LauncherListen(more, from, nil); a.OK || a.Code == 0 {
		t.Errorf("a banned account listens: %+v", a)
	}
}

// A strike's ban with an end: the launcher is refused with the end, so that it keeps its login; once it is over, it
// listens again (the store's clock can't be moved: that ban is given 73 hours ago).
func TestListenBanned(t *testing.T) {
	b := newCallsBench(t, 20*time.Millisecond)
	from := netip.MustParseAddr("203.0.113.41")
	banned := func(name string, ago time.Duration) web.LauncherListenRequest {
		_, token, _ := b.listener(name)
		cred, _, _ := b.s.Store.Credentials(name)
		for i := 0; i < 2; i++ { // the second bans for three days
			if _, _, _, err := b.s.Store.GiveStrike(store.Strike{UserID: cred.UserID, Points: 1, Reason: "made up"},
				time.Now().Add(-ago), nil); err != nil {
				t.Fatal(err)
			}
		}
		b.s.EndAccountSessions(cred.UserID, "banned")
		return web.LauncherListenRequest{Name: name, Token: token, Kinds: []string{"custom"}}
	}
	ask := banned("kara", 0)
	a := b.s.LauncherListen(ask, from, nil)
	if a.OK || a.Code != accounts.CodeBanned || a.Ban == nil || a.Ban.Until == "" {
		t.Errorf("during the ban: %+v", a)
	}
	ask.Token += "x"
	if a := b.s.LauncherListen(ask, from, nil); a.OK || a.Ban != nil || a.Code == accounts.CodeBanned {
		t.Errorf("a wrong token hears of the ban: %+v", a)
	}
	if a := b.s.LauncherListen(banned("mila", 73*time.Hour), from, nil); !a.OK {
		t.Errorf("after the ban: %+v", a)
	}
}

// waits waits until n polls wait.
func (b *callsBench) waits(n int) {
	b.t.Helper()
	got := 0
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		got = 0
		b.s.calls.mu.Lock()
		for _, l := range b.s.calls.tickets {
			if l.poll != nil {
				got++
			}
		}
		b.s.calls.mu.Unlock()
		if got == n {
			return
		}
	}
	b.t.Fatalf("%d polls wait, want %d", got, n)
}

// The server keeps a bounded number of tickets.
func TestListenTicketsBounded(t *testing.T) {
	b := newCallsBench(t, time.Second)
	_, token, _ := b.listener("kara")
	b.s.calls.mu.Lock()
	for i := len(b.s.calls.tickets); i < maxCallTickets; i++ {
		k := fmt.Sprint("t", i)
		b.s.calls.tickets[k] = &callListener{ticket: k, account: int64(i), until: b.s.Now().Add(time.Minute), ended: make(chan struct{})}
	}
	b.s.calls.mu.Unlock()
	q := web.LauncherListenRequest{Name: "kara", Token: token, Kinds: []string{"custom"}}
	if a := b.s.LauncherListen(q, netip.Addr{}, nil); a.OK || a.Code != errLimitServerBusy {
		t.Errorf("a full server: %+v", a)
	}
	b.later(2 * time.Minute)
	if a := b.s.LauncherListen(q, netip.Addr{}, nil); !a.OK {
		t.Errorf("after they ran out: %+v", a)
	}
}

// Following a call: the lobby's state now, and who is on the way for three minutes or until it is there; one entry an
// account.
func TestLauncherComing(t *testing.T) {
	b := newCallsBench(t, 50*time.Millisecond)
	_, u, gid := b.lobby("kara@example.com", 1, false)
	ticket, _, _ := b.listener("bravo@example.com")
	press(t, u, "")
	a := b.poll(ticket, 0)
	if a.Calls == nil || len(*a.Calls) != 1 {
		t.Fatalf("%+v", a)
	}
	call := (*a.Calls)[0]
	coming := func(ticket, id string) web.LauncherComingAnswer {
		return b.s.LauncherComing(web.LauncherComingRequest{Ticket: ticket, Call: id})
	}
	if c := coming("another", call.ID); c.OK || !c.Again {
		t.Errorf("an unknown ticket: %+v", c)
	}
	if c := coming(ticket, "another"); !c.OK || c.State != web.CallGone || c.Call != nil {
		t.Errorf("an unknown call: %+v", c)
	}
	u.drain()
	if c := coming(ticket, call.ID); !c.OK || c.State != web.CallOpen || c.Call == nil || c.Call.Code == "" || c.Call.By != "kara" {
		t.Errorf("open: %+v", c)
	}
	if st := stateCall(t, u.event(EventLobbyState)); !slices.Equal(st.Data.Coming, []string{"bravo"}) {
		t.Errorf("on the way: %v", st.Data.Coming)
	}
	b.later(callComingFor - time.Second)
	coming(ticket, call.ID)
	u.quiet() // said again: the lobby hears it once, and it lasts no longer for it
	b.later(time.Second)
	b.s.callsLook()
	if st := stateCall(t, u.event(EventLobbyState)); st.Data.Coming != nil {
		t.Errorf("after three minutes: %v", st.Data.Coming)
	}
	// the call itself is old by now: a listener that starts anew gets none, but a click still works
	if a := b.poll(ticket, 0); len(*a.Calls) != 0 {
		t.Errorf("a call of three minutes ago: %+v", *a.Calls)
	}
	if c := coming(ticket, call.ID); c.State != web.CallOpen || c.Call.AgeS < 180 {
		t.Errorf("a late click: %+v", c)
	}
	if st := b.s.comingInto(gid, nil); st != nil {
		t.Errorf("said again after three minutes: %v", st)
	}
	b.later(callComingEvery)
	ticket, _, _ = b.listener("bravo@example.com") // the first one ran out
	if coming(ticket, call.ID); !slices.Equal(b.s.comingInto(gid, nil), []string{"bravo"}) {
		t.Errorf("said again after ten minutes: %v", b.s.comingInto(gid, nil))
	}
	u.drain()
	bravo := b.client("bravo@example.com")
	b.join(bravo, gid, 1)
	if st := stateCall(t, u.event(EventLobbyState)); st.Data.Coming != nil {
		t.Errorf("who is there is on the way: %v", st.Data.Coming)
	}
	charlie, _, _ := b.listener("charlie@example.com")
	if c := coming(charlie, call.ID); c.State != web.CallFull || c.Call != nil {
		t.Errorf("full: %+v", c)
	}
	set := func(f func(hg *hostedGame)) {
		hg := b.s.hosted.get(gid)
		hg.mu.Lock()
		f(hg)
		hg.mu.Unlock()
	}
	wantReply(t, "leaves", bravo.gm(CmdGameManagerRemovePlayer, tdf.NewWriter().Int("GID", gid).Int("PID", bravo.id).Int("REAS", 0).Bytes()))
	if st := b.s.comingInto(gid, nil); st != nil {
		t.Errorf("who was there and left is on the way: %v", st)
	}
	set(func(hg *hostedGame) { hg.custom.draft = &draftRun{} })
	if c := coming(charlie, call.ID); c.State != web.CallStarted {
		t.Errorf("a draft: %+v", c)
	}
	set(func(hg *hostedGame) {
		hg.custom.draft = nil
		hg.game.Attrs = append(hg.game.Attrs[:0:0], tdf.KV(AttrPrivateMatch, "1"))
	})
	if c := coming(charlie, call.ID); c.State != web.CallPrivate {
		t.Errorf("private: %+v", c)
	}
	set(func(hg *hostedGame) { hg.game.Attrs = nil; hg.custom.started = true })
	if c := coming(charlie, call.ID); c.State != web.CallStarted {
		t.Errorf("started: %+v", c)
	}
	// its creator removed charlie: not even how the lobby is
	_, persona, _ := b.s.Store.PersonaByName("charlie")
	set(func(hg *hostedGame) { hg.custom.kicked = map[int64]bool{persona.ID: true} })
	if c := coming(charlie, call.ID); c.State != web.CallGone {
		t.Errorf("started, for who was removed: %+v", c)
	}
	set(func(hg *hostedGame) { hg.custom.started, hg.custom.kicked = false, nil })
	if c := coming(charlie, call.ID); c.State != web.CallOpen {
		t.Errorf("open again: %+v", c)
	}
	// the creator left, and the match host needs a moment to end: closing, not open
	set(func(hg *hostedGame) {
		for _, hp := range hg.players {
			hp.removed = true
		}
	})
	if c := coming(charlie, call.ID); c.State != web.CallGone || c.Call != nil {
		t.Errorf("closing: %+v", c)
	}
	set(func(hg *hostedGame) { hg.ended = true })
	if c := coming(charlie, call.ID); c.State != web.CallGone {
		t.Errorf("over: %+v", c)
	}
}

// callsTunnel is the bench's web server behind a real tunnel gateway; each launcher is a tunnel client.
type callsTunnel struct {
	*callsBench
	g   *tunnel.Gateway
	h   *web.HTTP
	web net.Listener // the same web server without the tunnel
}

const callsWebPort = 23011

func newCallsTunnel(b *callsBench, bind string) *callsTunnel {
	b.t.Helper()
	id, _, err := tunnel.LoadOrCreateIdentity(b.t.TempDir())
	if err != nil {
		b.t.Fatal(err)
	}
	c := &callsTunnel{callsBench: b, h: &web.HTTP{Log: b.s.Log, LauncherLogin: b.s.LauncherCheck, LauncherListen: b.s.LauncherListen,
		LauncherComing: b.s.LauncherComing}}
	c.g = &tunnel.Gateway{Log: b.s.Log, Identity: id, AllowAnyClient: true}
	serve := func(ln net.Listener) {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go c.h.ServeConn(nc)
		}
	}
	go serve(c.g.Listener(callsWebPort))
	if err := c.g.Start(net.JoinHostPort(bind, "0")); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(c.g.Close)
	if c.web, err = net.Listen("tcp4", bind+":0"); err != nil {
		b.t.Fatal(err)
	}
	go serve(c.web)
	b.t.Cleanup(func() { c.web.Close() })
	return c
}

// launcherPC is one launcher's connection to the server.
type launcherPC struct {
	t *testing.T
	c *tunnel.Client
}

func (c *callsTunnel) launcher(ip string) *launcherPC {
	c.t.Helper()
	tc := &tunnel.Client{Gateway: c.g.Addr(), Pin: c.g.Identity.Pin, TunnelIP: net.ParseIP(ip)}
	if err := tc.Start(); err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(tc.Close)
	return &launcherPC{c.t, tc}
}

// send opens a stream and sends body to path.
func (l *launcherPC) send(path string, body any) net.Conn {
	l.t.Helper()
	nc, err := l.c.OpenStream(callsWebPort, &net.TCPAddr{IP: l.c.TunnelIP, Port: 40000})
	if err != nil {
		l.t.Fatal(err)
	}
	sendPost(nc, path, body)
	return nc
}

func sendPost(nc net.Conn, path string, body any) {
	raw, _ := json.Marshal(body)
	fmt.Fprintf(nc, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", path, len(raw), raw)
}

// readAnswer reads the answer from nc into v and returns its status and its body.
func readAnswer(t *testing.T, nc net.Conn, v any) (int, string) {
	t.Helper()
	defer nc.Close()
	nc.SetReadDeadline(time.Now().Add(20 * time.Second))
	r, err := http.ReadResponse(bufio.NewReader(nc), nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	if v != nil {
		if err := json.Unmarshal(raw, v); err != nil {
			t.Fatalf("%q: %v", raw, err)
		}
	}
	return r.StatusCode, string(raw)
}

type body map[string]any

// The whole flow through a real tunnel: the login, the start, a call that reaches the waiting poll within a second, the
// way into the lobby, the empty wait, the cut connection that stops counting, the stop and the server's end. No token,
// ticket or join code is in the server's log, and no answer holds the lobby's title.
func TestCallPlayersThroughTunnel(t *testing.T) {
	b := newCallsBench(t, 10*time.Second)
	ct := newCallsTunnel(b, "127.0.9.50")
	_, u, gid := b.lobby("kara@example.com", 5, false)
	pc := ct.launcher("127.0.9.51")

	var login web.LauncherLoginAnswer
	readAnswer(t, pc.send(web.LauncherLoginPath, body{"name": "bravo", "password": testPassword, "stay": true}), &login)
	if !login.OK || login.Token == "" {
		t.Fatalf("login %+v", login)
	}
	start := body{"name": "bravo", "token": login.Token, "kinds": []string{"custom"}}
	// not through the tunnel
	plain, err := net.Dial("tcp4", ct.web.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	sendPost(plain, web.LauncherListenPath, start)
	if status, text := readAnswer(t, plain, nil); status != 403 {
		t.Errorf("not through the tunnel: %d %q", status, text)
	}
	var st web.LauncherListenAnswer
	if status, text := readAnswer(t, pc.send(web.LauncherListenPath, start), &st); status != 200 || !st.OK || st.Ticket == "" || !strings.Contains(text, `"next":0`) {
		t.Fatalf("start %d %q", status, text)
	}
	poll := func() net.Conn {
		nc := pc.send(web.LauncherListenPath, body{"ticket": st.Ticket, "after": *st.Next})
		b.waits(1)
		return nc
	}

	// a call reaches the waiting poll at once
	nc := poll()
	u.drain()
	at := time.Now()
	u.call(CallLobbyCall, "")
	var got web.LauncherListenAnswer
	_, text := readAnswer(t, nc, &got)
	if took := time.Since(at); took > time.Second {
		t.Errorf("the call took %v (a loaded PC can make this slow)", took)
	} else {
		t.Logf("the call reached the waiting launcher after %v", took)
	}
	if !got.OK || got.Calls == nil || len(*got.Calls) != 1 || *got.Next != 1 {
		t.Fatalf("%s", text)
	}
	call := (*got.Calls)[0]
	level := b.s.gameLevel(b.s.hosted.get(gid).game)
	if call.N != 1 || call.Kind != "custom" || call.By != "kara" || call.MapName != LevelDisplay(level) || call.Players != 1 ||
		call.Seats != 10 || call.Code == "" || call.ID == "" || call.AgeS != 0 {
		t.Errorf("the call %+v", call)
	}
	if strings.Contains(text, callsTitle) {
		t.Errorf("the lobby's title: %s", text)
	}
	st.Next = got.Next

	// on the way, with the code the game's own join takes
	var way web.LauncherComingAnswer
	_, text = readAnswer(t, pc.send(web.LauncherComingPath, body{"ticket": st.Ticket, "call": call.ID}), &way)
	if !way.OK || way.State != web.CallOpen || way.Call == nil || way.Call.Code != call.Code || strings.Contains(text, callsTitle) {
		t.Errorf("coming %s", text)
	}

	// the wait without a call, shortened
	b.s.calls.mu.Lock()
	b.s.calls.wait = 200 * time.Millisecond
	b.s.calls.mu.Unlock()
	at = time.Now()
	if _, text = readAnswer(t, pc.send(web.LauncherListenPath, body{"ticket": st.Ticket, "after": 1}), nil); text != `{"ok":true,"next":1,"calls":[]}` {
		t.Errorf("an empty wait: %s", text)
	}
	if took := time.Since(at); took < 200*time.Millisecond {
		t.Errorf("the empty wait took %v", took)
	}
	b.s.calls.mu.Lock()
	b.s.calls.wait = 10 * time.Second
	b.s.calls.mu.Unlock()

	// a cut connection stops counting
	listening := func() int { return len(b.s.callHearers()) }
	nc = poll()
	if n := listening(); n != 1 {
		t.Errorf("%d listen while one waits", n)
	}
	nc.Close()
	b.waits(0)
	if n := listening(); n != 0 {
		t.Errorf("%d listen after the connection went", n)
	}

	// the stop ends a waiting poll
	nc = poll()
	if _, text = readAnswer(t, pc.send(web.LauncherListenPath, body{"ticket": st.Ticket, "stop": true}), nil); text != `{"ok":true}` {
		t.Errorf("stop: %s", text)
	}
	if _, text = readAnswer(t, nc, nil); text != `{"ok":false,"again":true}` {
		t.Errorf("the poll at the stop: %s", text)
	}
	// so does the server's end
	readAnswer(t, pc.send(web.LauncherListenPath, start), &st)
	nc = poll()
	close(b.s.calls.quit)
	if _, text = readAnswer(t, nc, nil); text != `{"ok":true,"next":1,"calls":[]}` {
		t.Errorf("the poll at the server's end: %s", text)
	}

	log := b.log.String()
	for what, secret := range map[string]string{"token": login.Token, "ticket": st.Ticket, "join code": call.Code, "call's id": call.ID, "password": testPassword} {
		if strings.Contains(log, secret) {
			t.Errorf("the log holds the %s", what)
		}
	}
	for _, want := range []string{"call 1 for players by ", "is on the way (call 1)", "launcher listening for calls from "} {
		if !strings.Contains(log, want) {
			t.Errorf("the log has no %q", want)
		}
	}
}

// TestCallPlayersCost measures 200 waiting launchers and 20 open lobbies (go test -v shows the numbers); it fails only
// for costs that no load explains.
func TestCallPlayersCost(t *testing.T) {
	const listeners, lobbies = 200, 20
	created := make(chan gmshost.CreateGame, lobbies)
	b := newCallsBench(t, time.Minute, func(s *Server) { // room for that many lobbies' hosts
		hosts := gmshost.NewManager(gmshost.Config{Log: s.Log, Pool: gmshost.NewPool(GMSPort+20, GMSPort+20+lobbies), ExitTimeout: time.Second,
			Launcher: &gmshost.FakeLauncher{Run: func(env gmshost.Env, p *gmshost.FakeProcess) {
				gmshost.PlayHostWith(env, p, nil, func(c *gmshost.HostConn, cg gmshost.CreateGame) error {
					created <- cg
					for {
						if m, err := c.Recv(0); err != nil {
							return err
						} else if _, ok := m.(gmshost.AbortGame); ok {
							return nil
						}
					}
				})
			}}})
		if err := hosts.Listen("127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(hosts.Close)
		s.Hosts = hosts
	})
	b.host.created = created
	b.s.calls.refresh = callRefresh
	b.s.Log = logging.New(io.Discard)
	var uis []*uiClient
	for i := 0; i < lobbies; i++ {
		_, u, _ := b.lobby(fmt.Sprintf("creator%d@example.com", i), 5, false)
		uis = append(uis, u)
	}
	mem := func() uint64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapInuse + m.StackInuse
	}
	before, routines := mem(), runtime.NumGoroutine()
	now := b.s.Now()
	done := make(chan int, listeners)
	for i := 0; i < listeners; i++ {
		tk := fmt.Sprintf("ticket%d", i)
		l := &callListener{ticket: tk, account: int64(9000 + i), user: int64(9000 + i), name: "x", custom: true, until: now.Add(callTicketLife),
			asked: now, ended: make(chan struct{})}
		b.s.calls.mu.Lock()
		b.s.calls.tickets[tk] = l
		b.s.calls.mu.Unlock()
		go func() {
			a := b.poll(tk, 0)
			done <- len(*a.Calls)
		}()
	}
	b.waits(listeners)
	t.Logf("%d waiting polls: %d KB more memory, %d more goroutines (without their connections)", listeners,
		(int64(mem())-int64(before))/1024, runtime.NumGoroutine()-routines)

	forget := func() { // as a refresh finds it
		b.s.calls.mu.Lock()
		b.s.calls.hearersAt = time.Time{}
		b.s.calls.mu.Unlock()
	}
	forget()
	at := time.Now()
	b.s.callsLook()
	t.Logf("the first look at %d lobbies, every block list read from the store: %v", lobbies, time.Since(at))
	const rounds = 200
	at = time.Now()
	for i := 0; i < rounds; i++ {
		forget()
		b.s.callsLook()
	}
	look := time.Since(at) / rounds
	t.Logf("a look: %v, every %v", look, callRefresh)
	if look > callRefresh/50 {
		t.Errorf("a look at the lobbies takes %v", look)
	}
	at = time.Now()
	uis[0].call(CallLobbyCall, "")
	for i := 0; i < listeners; i++ {
		if n := <-done; n != 1 {
			t.Fatalf("a listener got %d calls", n)
		}
	}
	t.Logf("a call: %d launchers have it after %v", listeners, time.Since(at))
}
