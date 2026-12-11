package blaze

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/fire"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/tdf"
)

// Who hears of a user's online status and presence, and in which order.

// presenceRequest is updateExtendedDataAttribute for the presence attribute, as the client's presence manager
// (0x00AA9DC0) sends it.
func presenceRequest(v int64) []byte {
	return tdf.NewWriter().Int("ATID", PresenceAttribute).Int("OPER", 0).Int("VALU", v).Bytes()
}

func (tc *tcpClient) setPresence(v int64) {
	tc.t.Helper()
	id := tc.send(ComponentUserSessions, CmdUserSessionsUpdateExtendedDataAttribute, presenceRequest(v))
	if f := tc.reply(ComponentUserSessions, CmdUserSessionsUpdateExtendedDataAttribute, id); f.Type != fire.Reply {
		tc.t.Fatalf("%s: presence %#x: %s", tc.name, v, f.Type)
	}
}

// aboutUser takes every queued UserSessions notification about user id out of tc's queue, in arrival order, after
// a ping round trip and a short wait (another connection's After work), as "added" (UserAdded), "online"/"offline"
// (UserUpdated) and "data <presence>" (UserSessionExtendedDataUpdate).
func (tc *tcpClient) aboutUser(id int64) []string {
	tc.t.Helper()
	tc.settle()
	time.Sleep(30 * time.Millisecond)
	tc.mu.Lock()
	defer tc.mu.Unlock()
	var out []string
	keep := tc.frames[:0]
	for _, f := range tc.frames {
		desc := ""
		if f.Component == ComponentUserSessions && f.Type == fire.Notification {
			desc = describeUserNote(tc.t, f, id)
		}
		if desc == "" {
			keep = append(keep, f)
			continue
		}
		out = append(out, desc)
	}
	tc.frames = keep
	return out
}

// describeUserNote names a UserSessions notification about user id ("" for another user or another notification).
func describeUserNote(t *testing.T, f fire.Frame, id int64) string {
	t.Helper()
	st, err := tdf.Decode(f.Payload)
	if err != nil {
		t.Fatal(err)
	}
	presence := func(data *tdf.Struct) string {
		if data == nil {
			return "?"
		}
		if m, ok := data.Get("CMAP"); ok {
			for _, e := range m.Value.(*tdf.Map).Entries {
				if e.Key == int64(PresenceAttribute) {
					return fmt.Sprintf("%#x", e.Value)
				}
			}
		}
		return "none"
	}
	switch f.Command {
	case NotifyUserAdded:
		if user, _ := st.Sub("USER"); user != nil {
			if uid, _ := user.Int("ID"); uid == id {
				return "added"
			}
		}
	case NotifyUserUpdated:
		if uid, _ := st.Int("ID"); uid == id {
			if flags, _ := st.Int("FLGS"); flags&UserStatusOnline != 0 {
				return "online"
			}
			return "offline"
		}
	case NotifyUserSessionExtendedDataUpdate:
		if uid, _ := st.Int("USID"); uid == id {
			data, _ := st.Sub("DATA")
			return "data " + presence(data)
		}
	}
	return ""
}

func wantNotes(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

// presenceOf keeps returning exactly what the client set while its user is online, whatever the value (a lobby,
// the queue and a game included), and 0 once the user is offline: the server never rewrites the reported status.
func TestPresenceOfIsWhatTheClientSet(t *testing.T) {
	ts := newTCPServer(t, nil)
	a := ts.client("alpha@example.com")
	for _, v := range []int64{0x1, 0x10001, 0x20001, 0x30001, 0x50001, 0x1, 0x40001, 0} {
		a.setPresence(v)
		if got := ts.s.presenceOf(a.id); got != v {
			t.Errorf("set %#x: presenceOf %#x", v, got)
		}
	}
	a.setPresence(0x50001)
	a.c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for ts.s.personaOnline(a.id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := ts.s.presenceOf(a.id); got != 0 {
		t.Errorf("offline: presenceOf %#x", got)
	}
}

// The client's presence listener (PresenceManager_OnUserUpdated 0x00AA9C40) runs on UserAdded and
// UserSessionExtendedDataUpdate only (listener slot 1; UserUpdated's slot 3 is a no-op, 0x00425A50) and reads the
// presence only while the user's status isn't offline (0x00AA9A90). So a known user's state goes out as the status
// first and then the data when it is online, and as the data (presence 0) first and then the status when it is
// offline.
func TestUserStateNotesOrder(t *testing.T) {
	ts := newTCPServer(t, nil)
	b := ts.client("bravo@example.com")
	b.setPresence(0x50001)
	got := ts.s.userStateNotes(b.id)
	if len(got) != 2 || got[0].id != NotifyUserUpdated || got[1].id != NotifyUserSessionExtendedDataUpdate {
		t.Fatalf("online: %+v", got)
	}
	for i, want := range []string{"online", "data 0x50001"} {
		if d := describeUserNote(t, fire.Frame{Command: got[i].id, Payload: got[i].payload}, b.id); d != want {
			t.Errorf("online note %d: %q, want %q", i, d, want)
		}
	}
	b.c.Close()
	deadline := time.Now().Add(2 * time.Second)
	for ts.s.personaOnline(b.id) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	got = ts.s.userStateNotes(b.id)
	for i, want := range []string{"data 0x0", "offline"} {
		if i >= len(got) {
			t.Fatalf("offline: %d notes", len(got))
		}
		if d := describeUserNote(t, fire.Frame{Command: got[i].id, Payload: got[i].payload}, b.id); d != want {
			t.Errorf("offline note %d: %q, want %q", i, d, want)
		}
	}
}

// (4) Members of a chat room hear each other's presence changes, a member who left no longer does, and a join tells
// both sides the other's current state when their clients already know each other.
func TestRoomMembersHearPresence(t *testing.T) {
	ts := newTCPServer(t, func(s *Server) { s.SetChatRooms([]ChatRoom{{ID: 1, Name: "Matchmaking", Capacity: 50}}) })
	a, b, c := ts.client("alpha@example.com"), ts.client("bravo@example.com"), ts.client("charlie@example.com")
	a.setPresence(0x1)
	b.setPresence(0x1)
	wantOK(t, "a joins", a.joinRoom(1))
	wantOK(t, "b joins", b.joinRoom(1))
	wantNotes(t, "b's join: a learns b", a.aboutUser(b.id), "added", "online")
	wantNotes(t, "b's join: b learns a", b.aboutUser(a.id), "added", "online")

	b.setPresence(0x50001) // b queues
	wantNotes(t, "a hears b queue", a.aboutUser(b.id), "data 0x50001")
	wantNotes(t, "c shares no room with b", c.aboutUser(b.id))
	b.setPresence(0x1)
	wantNotes(t, "a hears b cancel", a.aboutUser(b.id), "data 0x1")

	wantOK(t, "b leaves", b.roomsCall(CmdRoomsLeaveRoom, tdf.NewWriter().Int("RMID", 1).Bytes()))
	b.setPresence(0x20001)
	wantNotes(t, "a after b left", a.aboutUser(b.id))
	a.setPresence(0x10001)
	wantNotes(t, "b after it left", b.aboutUser(a.id))

	// b comes back: both clients know the other already, so each gets the other's current state
	wantOK(t, "b joins again", b.joinRoom(1))
	wantNotes(t, "b's second join: a's view of b", a.aboutUser(b.id), "online", "data 0x20001")
	wantNotes(t, "b's second join: b's view of a", b.aboutUser(a.id), "online", "data 0x10001")
	if log := ts.log.String(); !strings.Contains(log, `presence of `+fmt.Sprint(b.id)+` "bravo": 0x50001`) {
		t.Errorf("log lacks b's presence line:\n%s", log)
	}
}

// (1) A friend the client already knows (here from a chat room it left) is sent its current state at the add, on
// both sides: the accepting player before the reply (its friends list reads the user then), the other side before
// NotifyUpdateListMembership. Without it the friends list shows the state the client met the user with (a friend
// who queued after the request was listed "Available").
func TestFriendAddKnownUserGetsState(t *testing.T) {
	g := golden.Load(t)
	ts := newTCPServer(t, func(s *Server) {
		s.Now = func() time.Time { return time.Unix(testTime, 0) }
		s.SetChatRooms([]ChatRoom{{ID: 1, Name: "Matchmaking", Capacity: 50}})
	})
	player := ts.client("player@example.com")
	second := ts.client("second@example.com")
	player.setPresence(0x1)
	second.setPresence(0x1)
	wantOK(t, "player joins", player.joinRoom(1))
	wantOK(t, "second joins", second.joinRoom(1))
	player.aboutUser(second.id)
	second.aboutUser(player.id)
	// both leave the room; then their presences change without the other hearing of it
	for _, c := range []*tcpClient{player, second} {
		wantOK(t, c.name+" leaves", c.roomsCall(CmdRoomsLeaveRoom, tdf.NewWriter().Int("RMID", 1).Bytes()))
	}
	second.setPresence(0x50001)
	player.setPresence(0x10001)
	wantNotes(t, "player before the add", player.aboutUser(second.id))

	id := second.send(ComponentMessaging, CmdMsgSendMessage, goldenRequest(t, g, "sendmessage_friendrequest_request"))
	second.reply(ComponentMessaging, CmdMsgSendMessage, id)
	player.note(ComponentMessaging, NotifyMessageID)
	id = player.send(ComponentAssociationLists, CmdALAddUsersToList, goldenRequest(t, g, "adduserstolist_friend_request"))
	reply := player.reply(ComponentAssociationLists, CmdALAddUsersToList, id)
	if reply.Type != fire.Reply {
		t.Fatalf("add: %s", reply.Type)
	}
	wantNotes(t, "player's view of its new friend (before the reply)", player.aboutUser(second.id), "online", "data 0x50001")
	second.settle()
	time.Sleep(30 * time.Millisecond)
	wantNotes(t, "second's view of its new friend, then the list change", second.inOrder(player.id),
		"online", "data 0x10001", "list change")
}

// inOrder is aboutUser plus "list change" for NotifyUpdateListMembership, in arrival order (what's queued now).
func (tc *tcpClient) inOrder(id int64) []string {
	tc.t.Helper()
	tc.mu.Lock()
	defer tc.mu.Unlock()
	var out []string
	for _, f := range tc.frames {
		if f.Type != fire.Notification {
			continue
		}
		if f.Component == ComponentAssociationLists && f.Command == NotifyUpdateListMembership {
			out = append(out, "list change")
		} else if f.Component == ComponentUserSessions {
			if d := describeUserNote(tc.t, f, id); d != "" {
				out = append(out, d)
			}
		}
	}
	return out
}

// The accepting player's client reads its new friend's user when the reply arrives (AssociationList_WaitForMemberUsers
// 0x00C994C0), so the known friend's state is queued before the reply (NotifyFirst).
func TestFriendAddStateBeforeReply(t *testing.T) {
	g := golden.Load(t)
	ts := newTCPServer(t, func(s *Server) {
		s.Now = func() time.Time { return time.Unix(testTime, 0) }
		s.SetChatRooms([]ChatRoom{{ID: 1, Name: "Matchmaking", Capacity: 50}})
	})
	player := ts.client("player@example.com")
	second := ts.client("second@example.com")
	wantOK(t, "player joins", player.joinRoom(1))
	wantOK(t, "second joins", second.joinRoom(1))
	player.aboutUser(second.id)
	id := second.send(ComponentMessaging, CmdMsgSendMessage, goldenRequest(t, g, "sendmessage_friendrequest_request"))
	second.reply(ComponentMessaging, CmdMsgSendMessage, id)
	player.note(ComponentMessaging, NotifyMessageID)
	player.settle()
	player.mu.Lock()
	player.frames = nil
	player.mu.Unlock()
	id = player.send(ComponentAssociationLists, CmdALAddUsersToList, goldenRequest(t, g, "adduserstolist_friend_request"))
	var got []string
	for _, f := range player.framesBeforeReply(ComponentAssociationLists, CmdALAddUsersToList, id) {
		if f.Type == fire.Notification {
			if d := describeUserNote(t, f, second.id); d != "" {
				got = append(got, d)
			}
		}
	}
	wantNotes(t, "before the reply", got, "online", "data 0x0")
}

// framesBeforeReply waits for the reply to request id (up to 5 s) and returns the frames that arrived before it.
func (tc *tcpClient) framesBeforeReply(comp, cmd uint16, id uint32) []fire.Frame {
	tc.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tc.mu.Lock()
		for i, f := range tc.frames {
			if f.Component == comp && f.Command == cmd && f.ID == id && f.Type != fire.Notification {
				before := slices.Clone(tc.frames[:i])
				tc.mu.Unlock()
				return before
			}
		}
		tc.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	tc.t.Fatalf("%s: no reply %#x/%#x id %d", tc.name, comp, cmd, id)
	return nil
}

// A rejoin's refresh of a member the joiner's client knows comes before the join's reply: the room window lists the
// members at once, each from the client's cached user (ChatUI_BuildChatMember 0x0049FD70 reads the presence through
// PresenceManager_GetUserPresence 0x00AA9BB0), and a second UserAdded for a known user copies no data (0x00C8CF90).
// The member's client gets the joiner's state as well.
func TestRoomRejoinStateBeforeReply(t *testing.T) {
	ts := newTCPServer(t, func(s *Server) { s.SetChatRooms([]ChatRoom{{ID: 1, Name: "Matchmaking", Capacity: 50}}) })
	a, b := ts.client("alpha@example.com"), ts.client("bravo@example.com")
	wantOK(t, "a joins", a.joinRoom(1))
	wantOK(t, "b joins", b.joinRoom(1))
	a.aboutUser(b.id)
	b.aboutUser(a.id)
	wantOK(t, "a leaves", a.roomsCall(CmdRoomsLeaveRoom, tdf.NewWriter().Int("RMID", 1).Bytes()))
	b.setPresence(0x50001) // a isn't told: no friend, no shared room
	wantNotes(t, "a while out of the room", a.aboutUser(b.id))
	a.mu.Lock()
	a.frames = nil
	a.mu.Unlock()
	id := a.send(ComponentRooms, CmdRoomsJoinRoom, tdf.NewWriter().Int("CTID", RoomCategoryID).Int("INID", 0).
		Int("INVT", 0).String("PASS", "").String("PVAL", "").Int("RMID", 1).Bytes())
	var got []string
	for _, f := range a.framesBeforeReply(ComponentRooms, CmdRoomsJoinRoom, id) {
		if f.Type == fire.Notification {
			if d := describeUserNote(t, f, b.id); d != "" {
				got = append(got, d)
			}
		}
	}
	wantNotes(t, "a's rejoin, before the reply", got, "online", "data 0x50001")
	wantNotes(t, "b hears a's rejoin", b.aboutUser(a.id), "online", "data 0x0")
}
