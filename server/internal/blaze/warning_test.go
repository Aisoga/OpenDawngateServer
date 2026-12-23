package blaze

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/store"
	"dawngate/server/internal/web"
)

func give(t *testing.T, st *store.Store, k store.Strike, ago time.Duration) int64 {
	t.Helper()
	got, _, _, err := st.GiveStrike(k, time.Now().Add(-ago), nil)
	if err != nil {
		t.Fatal(err)
	}
	return got.ID
}

// The launcher's login check of an account with strikes, as JSON: a wrong password answers today's bytes whether or
// not the account is banned; the ban with its end after the right password and by the kept login; one without an end;
// one by hand; the warning, and seenWarning with the right id, another account's and none.
func TestLauncherStrikes(t *testing.T) {
	const pw = "made-up-pass-7"
	from := netip.MustParseAddr("203.0.113.40")
	s := NewServer(logging.New(&bytes.Buffer{}), "127.0.0.1", 17502)
	ask := func(q web.LauncherLoginRequest) string {
		t.Helper()
		b, err := json.Marshal(s.LauncherCheck(q, from))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	check := func(what string, q web.LauncherLoginRequest, want string) {
		t.Helper()
		if got := ask(q); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	right := web.LauncherLoginRequest{Name: "mirefox", Password: pw}
	wrong := web.LauncherLoginRequest{Name: "mirefox", Password: "wrong-pass-7"}
	const wrongAnswer, okAnswer = `{"ok":false,"code":12}`, `{"ok":true,"persona":"mirefox"}`
	check("a new account", right, okAnswer)
	stay := s.LauncherCheck(web.LauncherLoginRequest{Name: "mirefox", Password: pw, Stay: true}, from)
	kept := web.LauncherLoginRequest{Name: "mirefox", Token: stay.Token}
	check("a wrong password, no strikes", wrong, wrongAnswer)
	cred, _, _ := s.Store.Credentials("mirefox")
	id := cred.UserID
	check("another account", web.LauncherLoginRequest{Name: "thornling", Password: pw}, `{"ok":true,"persona":"thornling"}`)
	cred, _, _ = s.Store.Credentials("thornling")
	others := give(t, s.Store, store.Strike{UserID: cred.UserID, Points: 1, Reason: "Spam"}, 0)

	// a warning
	w := give(t, s.Store, store.Strike{UserID: id, Points: 1, Reason: "Insults in the chat"}, time.Hour)
	warned := `{"ok":true,"persona":"mirefox","warning":{"id":2,"reason":"Insults in the chat","strikes":1}}`
	if w != 2 {
		t.Fatalf("the strike's id %d", w)
	}
	check("a wrong password, a warning", wrong, wrongAnswer)
	check("the warning", right, warned)
	check("the warning by the kept login", kept, warned)
	seen := func(q web.LauncherLoginRequest, id int64) web.LauncherLoginRequest { q.SeenWarning = id; return q }
	check("seen: another account's strike", seen(right, others), warned)
	check("seen: no such strike", seen(right, 99), warned)
	check("seen with a wrong password", seen(wrong, w), wrongAnswer)
	check("still there", right, warned)
	check("seen", seen(kept, w), okAnswer)
	check("after it", right, okAnswer)
	if got := s.LauncherCheck(web.LauncherLoginRequest{Name: "thornling", Password: pw}, from); got.Warning == nil || got.Warning.ID != others {
		t.Errorf("the other account's warning is gone: %+v", got)
	}

	// 3 days
	b := give(t, s.Store, store.Strike{UserID: id, Points: 1, Reason: "Again"}, time.Hour)
	d, _, _ := s.Store.Strikes(id)
	banned := `{"ok":false,"persona":"mirefox","code":43,"ban":{"until":"` + d.BanUntil.UTC().Format(time.RFC3339) + `","reason":"Again","strikes":2}}`
	if !strings.Contains(banned, `Z","reason"`) {
		t.Errorf("the end isn't UTC: %s", banned)
	}
	check("banned", right, banned)
	check("banned, by the kept login", kept, banned)
	check("banned, a wrong password", wrong, wrongAnswer)
	check("banned, a wrong kept login", web.LauncherLoginRequest{Name: "mirefox", Token: stay.Token[:len(stay.Token)-2] + "AA"}, wrongAnswer)
	// without an end
	give(t, s.Store, store.Strike{UserID: id, Points: 2, Reason: "Cheating"}, 0)
	check("banned for good", right, `{"ok":false,"persona":"mirefox","code":43,"ban":{"reason":"Cheating","strikes":3}}`)
	// over
	for _, k := range d.Strikes {
		s.Store.WithdrawStrike(id, k.ID, "x", time.Now(), nil)
	}
	s.Store.WithdrawStrike(id, b+1, "x", time.Now(), nil)
	give(t, s.Store, store.Strike{UserID: id, Points: 2, Reason: "Old"}, 72*time.Hour)
	check("72 hours later", right, okAnswer)
	check("72 hours later, by the kept login", kept, okAnswer)
	// a warning not read, then a second strike whose ban is over: the warning keeps its own number; so does a ban when
	// a record-only strike follows
	check("a third account", web.LauncherLoginRequest{Name: "duskwren", Password: pw}, `{"ok":true,"persona":"duskwren"}`)
	cred, _, _ = s.Store.Credentials("duskwren")
	first := give(t, s.Store, store.Strike{UserID: cred.UserID, Points: 1, Reason: "First"}, 100*time.Hour)
	give(t, s.Store, store.Strike{UserID: cred.UserID, Points: 1, Reason: "Second"}, 72*time.Hour)
	check("the first warning after the second strike's ban", web.LauncherLoginRequest{Name: "duskwren", Password: pw},
		fmt.Sprintf(`{"ok":true,"persona":"duskwren","warning":{"id":%d,"reason":"First","strikes":1}}`, first))
	check("a fourth account", web.LauncherLoginRequest{Name: "ashpetal", Password: pw}, `{"ok":true,"persona":"ashpetal"}`)
	cred, _, _ = s.Store.Credentials("ashpetal")
	give(t, s.Store, store.Strike{UserID: cred.UserID, Points: 2, Reason: "Two at once"}, 0)
	give(t, s.Store, store.Strike{UserID: cred.UserID, Points: 1, Reason: "On record", RecordOnly: true}, 0)
	if a := s.LauncherCheck(web.LauncherLoginRequest{Name: "ashpetal", Password: pw}, from); a.Ban == nil || a.Ban.Strikes != 2 ||
		a.Ban.Reason != "Two at once" {
		t.Errorf("the ban's number after a record-only strike: %+v", a.Ban)
	}
	// by hand
	s.Store.SetStatus(id, store.StatusBanned)
	check("by hand", right, `{"ok":false,"persona":"mirefox","code":43,"ban":{}}`)
	check("by hand, a wrong password", wrong, wrongAnswer)
	// invite: an unknown name and a wrong password at a banned account are the same bytes
	s.Accounts.Mode = accounts.Invite
	if a, b := ask(wrong), ask(web.LauncherLoginRequest{Name: "nobody", Password: pw}); a != b || a != `{"ok":false,"code":11}` {
		t.Errorf("under invite: %s and %s", a, b)
	}
}

func TestWarningText(t *testing.T) {
	for reason, want := range map[string]string{
		"Insults in the chat":  "You got a warning: Insults in the chat. This is strike 1 of 3.",
		"Insults in the chat.": "You got a warning: Insults in the chat. This is strike 1 of 3.",
		"Really...":            "You got a warning: Really. This is strike 1 of 3.",
		"Stop that!":           "You got a warning: Stop that! This is strike 1 of 3.",
	} {
		if got := WarningText(reason, 1); got != want {
			t.Errorf("%q: %q", reason, got)
		}
	}
}

// A warning goes to the account's own connection only, as a notice's record with an id of its own ring, and doesn't
// count as seen.
func TestSendWarning(t *testing.T) {
	ts := newTCPServer(t, nil)
	a, b := ts.client("alpha@example.com"), ts.client("bravo@example.com")
	acct, _, _ := ts.s.Store.PersonaByID(a.id)
	give(t, ts.s.Store, store.Strike{UserID: acct.UserID, Points: 1, Reason: "one"}, 0)
	for i, c := range []struct{ reason, id string }{{"one", "150"}, {"two", "151"}, {"three", "152"}, {"four", "153"}, {"five", "150"},
		{"two", "152"}} { // 151 still holds "two"
		if n := ts.s.SendWarning(acct.UserID, c.reason, 1); n != 1 {
			t.Fatalf("%d: sent to %d", i, n)
		}
		tag, attrs := a.systemNote()
		want := map[int64]string{BroadcastAttrID: c.id, BroadcastAttrFlags: "3", BroadcastAttrSeconds: "1800",
			BroadcastAttrText: "You got a warning: " + c.reason + ". This is strike 1 of 3."}
		if tag != SystemTagBroadcast || !reflect.DeepEqual(attrs, want) {
			t.Errorf("%d: tag %d %v, want %v", i, tag, attrs, want)
		}
	}
	b.none(ComponentMessaging, NotifyMessageID, 50*time.Millisecond)
	if n := ts.s.SendWarning(1, "nobody", 1); n != 0 {
		t.Errorf("an account that isn't online: %d", n)
	}
	if w, err := accounts.UnseenWarning(ts.s.Store, acct.UserID); err != nil || w == nil {
		t.Errorf("the warning counts as seen: %v %v", w, err)
	}
	if WarningNoteID < PauseNoteID+PauseNoteIDs || WarningNoteID+WarningNoteIDs > NoticeFirstID {
		t.Error("the warnings' ids meet another range")
	}
}

// WatchAccountStatus: a ban by a strike ends the session, one that is over doesn't.
func TestWatchStrikeBan(t *testing.T) {
	shortKick(t)
	ts := newTCPServer(t, nil)
	a, b := ts.client("alpha@example.com"), ts.client("bravo@example.com")
	acctA, _, _ := ts.s.Store.PersonaByID(a.id)
	acctB, _, _ := ts.s.Store.PersonaByID(b.id)
	give(t, ts.s.Store, store.Strike{UserID: acctB.UserID, Points: 2, Reason: "old"}, 72*time.Hour)
	give(t, ts.s.Store, store.Strike{UserID: acctA.UserID, Points: 2, Reason: "new"}, 0)
	stop := ts.s.WatchAccountStatus(20 * time.Millisecond)
	defer stop()
	a.note(ComponentUserSessions, NotifyUserSessionDisconnected)
	logHas(t, ts.log, "its account is banned (status check)")
	b.none(ComponentUserSessions, NotifyUserSessionDisconnected, 200*time.Millisecond)
}
