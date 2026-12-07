package blaze

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"dawngate/server/internal/economy"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tunnel"
)

// LOGINNOTE: the notification box's model reproduces what the live box showed (a picture of the client) of the first
// try's 154-character text, at 39 characters a line: four lines, the rest lost. (The two titles are replaced by
// words of the same lengths; the wrap depends on nothing else.)
func TestNoticeBoxCalibration(t *testing.T) {
	first := "Your game lacks the custom skins Alpha Kindra and Bold Examples Kindra. Start-Client is downloading them " +
		"from this server: close the game and start Start-Client.exe again to use them."
	got := noticeBoxWrap(first, 39)
	want := []string{"Your game lacks the custom skins Alpha", "Kindra and Bold Examples Kindra. Start-",
		"Client is downloading them from this", "server: close the game and start Start-"}
	if len(got) < 5 || !slices.Equal(got[:4], want) {
		t.Errorf("the first try's text at 39 a line:\n%s", strings.Join(got, "\n"))
	}
	if fitsNoticeBox(first) {
		t.Error("the first try's text fits the box")
	}
	// a word longer than a line is cut; a hyphen at a word's end stays with it
	if got := noticeBoxWrap(strings.Repeat("x", 70)+" a-b- c", 34); !slices.Equal(got, []string{strings.Repeat("x", 34),
		strings.Repeat("x", 34), "xx a-b- c"}) {
		t.Errorf("long word: %q", got)
	}
}

// LOGINNOTE: the login notice's texts: handed out and not, names and their fallbacks; every one a valid notice that
// shows whole in the notification's box (four lines of noticeBoxWidth).
func TestContentNoticeText(t *testing.T) {
	for _, c := range []struct {
		what        string
		skins, maps []string
		served      bool
		want        string
		counted     int // LOGINNOTE2: skins counted, not named
	}{
		// LOGINNOTE2: skins the account may neither use nor buy are counted
		{"two counted skins, handed out", nil, nil, true, "Your game lacks 2 of this server's custom skins. Close the game " +
			"and restart Start-Client.exe to install them.", 2},
		{"one counted skin, handed out", nil, nil, true, "Your game lacks one of this server's custom skins. Close the game " +
			"and restart Start-Client.exe to install it.", 1},
		{"two counted skins, not handed out", nil, nil, false, "Your game lacks 2 of this server's custom skins. Copy them " +
			"into the skins folder beside Start-Client.exe and restart it.", 2},
		{"a named skin and two counted, handed out", []string{"Kindra Example"}, nil, true, "Your game lacks the custom skin " +
			"Kindra Example and 2 other custom skins. Close the game and restart Start-Client.exe to install them.", 2},
		{"a named skin and one counted, handed out", []string{"Ash"}, nil, true, "Your game lacks the custom skin Ash and " +
			"one other custom skin. Close the game and restart Start-Client.exe to install them.", 1},
		{"a named skin and one counted, not handed out: counts", []string{"Ash"}, nil, false, "Your game lacks 2 custom " +
			"skins. Copy them into the skins folder beside Start-Client.exe and restart it.", 1},
		{"two counted skins and a map, handed out", nil, []string{"Test Ring"}, true, "Your game lacks 2 of this server's " +
			"custom skins and the map Test Ring. Close the game and restart Start-Client.exe to install them.", 2},
		{"two counted skins and a map, not handed out: counts", nil, []string{"Test Ring"}, false, "Your game lacks 2 custom " +
			"skins and 1 map. Copy them into the skins and maps folders beside Start-Client.exe and restart it.", 2},
		// every skin named (LOGINNOTE, unchanged)
		{"one skin, handed out", []string{"Kindra Example"}, nil, true, "Your game lacks the custom skin Kindra Example. " +
			"Close the game and restart Start-Client.exe to install it.", 0},
		{"a skin and a map, handed out", []string{"Ember"}, []string{"Test Ring"}, true, "Your game lacks the custom skin " +
			"Ember and the map Test Ring. Close the game and restart Start-Client.exe to install them.", 0},
		{"two maps, handed out", nil, []string{"Ring", "Vale"}, true, "Your game lacks the maps Ring and Vale. Close the " +
			"game and restart Start-Client.exe to install them.", 0},
		{"two titles of 12 and 20 characters, handed out: five lines, so counts", []string{"Kindra Alpha",
			"Kindra Bravo Example"}, nil, true, "Your game lacks 2 custom skins. Close the game and restart " +
			"Start-Client.exe to install them.", 0},
		{"one skin, not handed out", []string{"Ash"}, nil, false, "Your game lacks the custom skin Ash. Copy it into the " +
			"skins folder beside Start-Client.exe and restart it.", 0},
		{"one map, not handed out", nil, []string{"Test Ring"}, false, "Your game lacks the map Test Ring. Copy it into " +
			"the maps folder beside Start-Client.exe and restart it.", 0},
		{"two skins and a map, not handed out: counts", []string{"Ash", "Ember"}, []string{"Ring"}, false, "Your game " +
			"lacks 2 custom skins and 1 map. Copy them into the skins and maps folders beside Start-Client.exe and restart it.", 0},
		{"a title the chat reads as markup: counts", []string{"Salt & Ash"}, nil, true, "Your game lacks 1 custom skin. " +
			"Close the game and restart Start-Client.exe to install it.", 0},
	} {
		got := contentNoticeText(c.skins, c.counted, c.maps, c.served)
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.what, got, c.want)
		}
		if !fitsNoticeBox(got) {
			t.Errorf("%s: doesn't fit the box:\n%s", c.what, strings.Join(noticeBoxWrap(got, noticeBoxWidth), "\n"))
		}
	}
	// whatever the names and counts: a valid notice that fits the box (the bare kinds at worst)
	many := make([]string, 1200)
	for i := range many {
		many[i] = strings.Repeat("x", i%40+1)
	}
	for _, skins := range [][]string{nil, many[:1], many[:3], many[:150], many} {
		for _, counted := range []int{0, 1, 3, 1200} {
			for _, maps := range [][]string{nil, many[:1], many[:2], many[:1100]} {
				if len(skins)+counted+len(maps) == 0 {
					continue
				}
				for _, served := range []bool{true, false} {
					got := contentNoticeText(skins, counted, maps, served)
					if checked, err := NoticeText(got); err != nil || checked != got ||
						utf8.RuneCountInString(got) > NoticeMaxRunes || !fitsNoticeBox(got) {
						t.Errorf("%d skins (%d counted), %d maps, served %v: %q: %v\n%s", len(skins), counted, len(maps),
							served, got, err, strings.Join(noticeBoxWrap(got, noticeBoxWidth), "\n"))
					}
				}
			}
		}
	}
	// the last fallback fits for every mix and both texts
	for _, n := range [][2]int{{2, 0}, {0, 2}, {2, 2}} {
		for _, served := range []bool{true, false} {
			got := noticeWith(contentKinds(n[0], n[1]), n[0], n[1], served)
			if _, err := NoticeText(got); err != nil || !fitsNoticeBox(got) {
				t.Errorf("the bare kinds %v, served %v: %q: %v", n, served, got, err)
			}
		}
	}
}

// lockedIP is a client address of the login notice's tests that neither --client-skins nor --trust-skins names.
const lockedIP = "127.0.9.62"

// loginNoteServer is guardServer with the map CM_Ring offered (--custom-maps) in the server's version, and both
// skins and the map handed out unless served is false; set changes more (the test adds ringLevel). Its clients: trustedIP and guardIP hold
// everything, untrustedIP lacks ash and has another ring, thirdIP lacks ember, lockedIP isn't named.
func loginNoteServer(t *testing.T, served bool, set func(s *Server)) *tcpServer {
	t.Helper()
	ts, _, _ := guardServer(t, func(s *Server) {
		s.CustomLevels, s.MapVersions, s.Release = []string{"CM_Ring"}, ringVersions(), "rel-A"
		s.ClientMaps = map[netip.Addr][]tunnel.InstalledMap{netip.MustParseAddr(trustedIP): {ringServer},
			netip.MustParseAddr(untrustedIP): {ringOther}, netip.MustParseAddr(thirdIP): {ringServer},
			netip.MustParseAddr(guardIP): {ringServer}}
		if served {
			s.SkinServed = func(string) bool { return true }
			s.MapServed = func(string) bool { return true }
		}
		if set != nil {
			set(s)
		}
	})
	return ts
}

// noMoreNotes checks that a client got no further system message once the login's work has run.
func (tc *tcpClient) noMoreNotes() {
	tc.t.Helper()
	tc.settle()
	tc.none(ComponentMessaging, NotifyMessageID, 50*time.Millisecond)
}

// LOGINNOTE: the login's notice: a copy without a skin gets one System line and notification (MapNoteID, flags 3,
// 600 s) after the login's other system messages; one without a skin and the map one record naming both; one that
// holds everything, one without the tunnel and This PC none (logged only); not handed out, the copy-it-yourself text.
func TestLoginContentNotice(t *testing.T) {
	withLevels(t, ringLevel)
	ts := loginNoteServer(t, true, func(s *Server) {
		s.KillSwitches = []int64{2}
		s.SetBroadcasts([]Broadcast{{Flags: BroadcastMarquee, Text: "Welcome"}})
	})
	// lacks a skin: the notice comes after the kill switches, "hide all" and the broadcast
	c := ts.clientFrom("charlie@example.com", thirdIP)
	for i, want := range []struct {
		tag int64
		id  string
	}{{SystemTagKillSwitches, ""}, {SystemTagHideBroadcasts, ""}, {SystemTagBroadcast, "1"}, {SystemTagBroadcast, "101"}} {
		tag, attrs := c.systemNote()
		if tag != want.tag || attrs[BroadcastAttrID] != want.id {
			t.Fatalf("system message %d: tag %d %v, want tag %d id %q", i, tag, attrs, want.tag, want.id)
		}
		if want.id == "101" {
			if attrs[BroadcastAttrFlags] != "3" || attrs[BroadcastAttrSeconds] != "600" {
				t.Errorf("the notice's record %v", attrs)
			}
			if text, w := attrs[BroadcastAttrText], "Your game lacks the custom skin Ember Fixture. Close the game and "+
				"restart Start-Client.exe to install it."; text != w {
				t.Errorf("C's notice\n got %s\nwant %s", text, w)
			}
		}
	}
	c.noMoreNotes()
	// lacks a skin and the map: one record naming both
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	if text, w := b.loginNote(), "Your game lacks the custom skin Ash Fixture and the map Test Ring. Close the game and "+
		"restart Start-Client.exe to install them."; text != w {
		t.Errorf("B's notice\n got %s\nwant %s", text, w)
	}
	b.noMoreNotes()
	// holds everything: nothing after the login's messages, no line
	a := ts.clientFrom("alpha@example.com", trustedIP)
	for range 3 {
		a.systemNote()
	}
	a.noMoreNotes()
	// without the tunnel and not named: can't be checked, logged only
	l := ts.clientFrom("lima@example.com", lockedIP)
	for range 3 {
		l.systemNote()
	}
	l.noMoreNotes()
	log := ts.log.String()
	for _, want := range []string{
		`login notice for 2000000001 "charlie": lacks fixture_ember: its copy has no fixture_ember (--client-skins for ` +
			"127.0.0.3 names fixture_ash " + gAsh.Short() + ") (handed out: yes); told \"Your game lacks the custom skin Ember Fixture.",
		`login notice for 2000000002 "bravo": lacks fixture_ash: its copy has no fixture_ash (--client-skins for 127.0.0.2 ` +
			"names fixture_ember " + gEmber.Short() + "); CM_Ring: its copy's zz_CM_Ring.snap is " + ringOther.Short() +
			", not the server's version " + ringServer.Short() + " (--client-maps for 127.0.0.2) (handed out: yes); told " +
			"\"Your game lacks the custom skin Ash Fixture and the map Test Ring.",
		`login notice for 2000000004 "lima": can't tell for fixture_ash: a client without the tunnel from 127.0.9.62, ` +
			"which --trust-skins (none) doesn't name, so it holds none; fixture_ember: a client without the tunnel",
		"; not told: nothing a restart is known to fix",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, `login notice for 2000000003 "alpha"`) {
		t.Errorf("a line for alpha, who holds everything:\n%s", log)
	}
	if n := strings.Count(log, "login notice for "); n != 3 {
		t.Errorf("%d login notice lines, want 3:\n%s", n, log)
	}

	// This PC: never told
	pc := loginNoteServer(t, true, func(s *Server) { s.Accounts.LocalTrust = true })
	c = pc.clientFrom("charlie@example.com", thirdIP)
	c.noMoreNotes()
	if log := pc.log.String(); !strings.Contains(log, `login notice for 2000000001 "charlie": lacks fixture_ember`) ||
		!strings.Contains(log, "; not told: This PC (--local-trust)") {
		t.Errorf("This PC's log:\n%s", log)
	}

	// not handed out: copy the packages (the names don't fit the box with this text: counts)
	own := loginNoteServer(t, false, nil)
	b = own.clientFrom("bravo@example.com", untrustedIP)
	if text, w := b.loginNote(), "Your game lacks 1 custom skin and 1 map. Copy them into the skins and maps folders "+
		"beside Start-Client.exe and restart it."; text != w {
		t.Errorf("not handed out\n got %s\nwant %s", text, w)
	}
	if log := own.log.String(); !strings.Contains(log, "(handed out: no); told") {
		t.Errorf("not handed out, the log:\n%s", log)
	}
}

// loginNoteEconServer is loginNoteServer without --skins-free: with the economy on (store econ1Store: fixture_ember
// sold for 900, fixture_ash held) or off (nil).
func loginNoteEconServer(t *testing.T, on bool) *tcpServer {
	t.Helper()
	return loginNoteServer(t, true, func(s *Server) {
		s.SkinsFree = SkinAccess{}
		if !on {
			return
		}
		sf, err := economy.ParseStoreFile(strings.NewReader(econ1Store), "store.ini")
		if err != nil {
			t.Fatal(err)
		}
		if s.Economy, err = economy.Build(s.Content, economy.Settings{On: true, File: sf}); err != nil {
			t.Fatal(err)
		}
	})
}

// customSkinID is the catalogID of the server's custom skin name.
func customSkinID(t *testing.T, s *Server, name string) uint32 {
	t.Helper()
	for _, it := range s.Content.CustomSkinItems() {
		if strings.EqualFold(it.Name, name) {
			return it.CatalogID
		}
	}
	t.Fatalf("no custom skin %s", name)
	return 0
}

// LOGINNOTE2 (the user's rule): the notice names a missing custom skin only when the account owns it or may buy it;
// a held skin it doesn't own is counted and its title never sent. An admin and a granted account get it named, a
// priced skin is named; with the economy off only an owned skin is named. The log keeps the package names.
func TestLoginContentNoticeOwnership(t *testing.T) {
	withLevels(t, ringLevel)
	ts := loginNoteEconServer(t, true)
	// a player lacking the held ash (and with another ring): ash counted, its title absent
	p := ts.clientFrom("papa@example.com", untrustedIP)
	if text := p.loginNote(); strings.Contains(text, "Ash") || !strings.HasPrefix(text, "Your game lacks 1 custom skin and 1 map.") {
		t.Errorf("a held skin the player doesn't own: %q", text)
	}
	// lacking the sold ember: named
	if text := ts.clientFrom("charlie@example.com", thirdIP).loginNote(); text != "Your game lacks the custom skin Ember "+
		"Fixture. Close the game and restart Start-Client.exe to install it." {
		t.Errorf("a priced skin: %q", text)
	}
	if log := ts.log.String(); !strings.Contains(log, "counted, not named (the account neither owns nor can buy it): "+
		"fixture_ash (handed out: yes); told \"Your game lacks 1 custom skin and 1 map.") {
		t.Errorf("the log:\n%s", log)
	}
	// the same account as an admin, and a granted one: ash named
	acct, _, err := ts.s.Store.Login("papa@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := ts.s.Store.SetRole(acct.UserID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if text := ts.clientFrom("papa@example.com", untrustedIP).loginNote(); !strings.HasPrefix(text,
		"Your game lacks the custom skin Ash Fixture and the map Test Ring.") {
		t.Errorf("an admin: %q", text)
	}
	if text := ts.clientFrom("golf@example.com", untrustedIP).loginNote(); strings.Contains(text, "Ash") {
		t.Errorf("golf before the grant: %q", text)
	}
	acct, _, err = ts.s.Store.Login("golf@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ash := customSkinID(t, ts.s, "fixture_ash")
	if _, err := ts.s.Store.Update(acct.UserID, func(a *store.Account) { a.Items[ash] = 1 }); err != nil {
		t.Fatal(err)
	}
	if text := ts.clientFrom("golf@example.com", untrustedIP).loginNote(); !strings.HasPrefix(text,
		"Your game lacks the custom skin Ash Fixture and the map Test Ring.") {
		t.Errorf("a granted account: %q", text)
	}

	// the economy off: no skin is for sale, so an unowned one is counted
	off := loginNoteEconServer(t, false)
	if text := off.clientFrom("charlie@example.com", thirdIP).loginNote(); text != "Your game lacks one of this server's "+
		"custom skins. Close the game and restart Start-Client.exe to install it." {
		t.Errorf("the economy off: %q", text)
	}
}
