package blaze

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/matchmaker"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tunnel"
)

// The skin guard's tests: the fixture's two custom skins (newSkinOwnFixture: fixture_ember, fixture_ash) in the
// server's versions and others.
var (
	vEmber      = sha256.Sum256([]byte("the server's ember"))
	vAsh        = sha256.Sum256([]byte("the server's ash"))
	vEmberOther = sha256.Sum256([]byte("another ember"))
	gEmber      = tunnel.InstalledSkin{Name: "fixture_ember", Version: vEmber}
	gAsh        = tunnel.InstalledSkin{Name: "fixture_ash", Version: vAsh}
	gEmberOther = tunnel.InstalledSkin{Name: "fixture_ember", Version: vEmberOther}
)

func guardVersions() map[string][32]byte {
	return map[string][32]byte{"fixture_ember": vEmber, "fixture_ash": vAsh}
}

// guardConn is a client through the tunnel whose hello named skins (nil: none named, a Start-Client before the guard).
func guardConn(skins ...tunnel.InstalledSkin) *Conn {
	lo := net.ParseIP("127.0.0.1").To4()
	if skins == nil {
		return &Conn{tun: tunnel.FakeSessionAddr(lo, 10041, "rel-A", true)}
	}
	return &Conn{tun: tunnel.FakeSessionSkinsAddr(lo, 10041, "rel-A", true, skins)}
}

// directConn is a client without the tunnel from ip.
func directConn(ip string) *Conn {
	return &Conn{nc: addrConn{a: &net.TCPAddr{IP: net.ParseIP(ip), Port: 50000}}}
}

// customOffered are the fixture's custom skins (names) an entry's list offers under the shaper, and its saved one.
func (f *skinOwnFixture) customOffered(e gmshost.RosterEntry) (offered []string, saved string) {
	for _, n := range e.Skins[f.shaper.Asset] {
		switch n {
		case f.ember.Noun():
			offered = append(offered, "ember")
		case f.ash.Noun():
			offered = append(offered, "ash")
		}
	}
	switch e.SavedSkins[f.shaper.Asset] {
	case f.ember.Noun():
		saved = "ember"
	case f.ash.Noun():
		saved = "ash"
	}
	return offered, saved
}

func (f *skinOwnFixture) logged() string { return f.log.String() }

// TestParseClientSkins: --client-skins' addresses and skins (an address with none), --trust-skins' values; refusals.
func TestParseClientSkins(t *testing.T) {
	m, err := ParseClientSkins(" 127.0.0.4=fixture_ember:" + gEmber.Hex() + "+Fixture_Ash:" + strings.ToUpper(gAsh.Hex()) +
		", ::ffff:127.0.4.2= ,")
	if err != nil {
		t.Fatal(err)
	}
	if got := m[netip.MustParseAddr("127.0.0.4")]; len(got) != 2 || got[0] != gEmber || got[1] != gAsh {
		t.Errorf("127.0.0.4: %+v", got)
	}
	if got, ok := m[netip.MustParseAddr("127.0.4.2")]; !ok || got == nil || len(got) != 0 {
		t.Errorf("127.0.4.2 (none): %#v, %v", got, ok)
	}
	if m, err := ParseClientSkins(""); err != nil || len(m) != 0 {
		t.Errorf("empty: %v, %v", m, err)
	}
	for _, bad := range []string{"127.0.0.4", "x=fixture_ember:" + gEmber.Hex(), "127.0.0.4=fixture_ember",
		"127.0.0.4=fixture_ember:abc", "127.0.0.4=fixture ember:" + gEmber.Hex(), "127.0.0.4=:" + gEmber.Hex(),
		"127.0.0.4=a__b:" + gEmber.Hex()} {
		if _, err := ParseClientSkins(bad); err == nil || !strings.Contains(err.Error(), "--client-skins") {
			t.Errorf("ParseClientSkins(%q): %v", bad, err)
		}
	}
	if tr, err := ParseSkinTrust("127.0.0.3, 192.168.1.0/24"); err != nil || !tr.trusts(netip.MustParseAddr("192.168.1.9")) ||
		tr.trusts(netip.MustParseAddr("127.0.0.2")) {
		t.Errorf("ParseSkinTrust: %+v, %v", tr, err)
	}
	if _, err := ParseSkinTrust("nonsense"); err == nil || !strings.Contains(err.Error(), "--trust-skins") {
		t.Errorf("ParseSkinTrust(nonsense): %v", err)
	}
}

// holdsSkin: through the tunnel the hello's version decides (the same, another, missing, none named: a Start-Client
// before the guard); without it --client-skins decides over --trust-skins, an address it doesn't name holds the host
// copy's skins only when --trust-skins trusts it; a skin without a server version only for a trusted direct client.
func TestHoldsSkin(t *testing.T) {
	s := &Server{SkinVersions: guardVersions(), SkinTrust: MapTrust{Prefixes: []netip.Prefix{netip.MustParsePrefix(trustedIP + "/32")}},
		ClientSkins: map[netip.Addr][]tunnel.InstalledSkin{netip.MustParseAddr(thirdIP): {gEmberOther}}}
	for _, c := range []struct {
		what string
		conn *Conn
		ok   bool
		kind skinKind
		why  string
	}{
		{"the server's version", guardConn(gAsh, gEmber), true, skinHeld, "its copy's fixture_ember is the server's version " +
			gEmber.Short() + " (its Start-Client's tunnel hello)"},
		{"another version", guardConn(gEmberOther), false, skinOtherVersion, "its copy's fixture_ember is " + gEmberOther.Short() +
			", not the server's version " + gEmber.Short() + " (its Start-Client's tunnel hello)"},
		{"missing", guardConn(gAsh), false, skinAbsent, "its copy has no fixture_ember (its Start-Client's tunnel hello names " +
			"fixture_ash " + gAsh.Short() + ")"},
		{"an empty list", guardConn([]tunnel.InstalledSkin{}...), false, skinAbsent, "its copy has no fixture_ember (its " +
			"Start-Client's tunnel hello names none)"},
		{"none named (an older Start-Client)", guardConn(), false, skinOldHello, "its Start-Client names no skins (a release " +
			"before the skin guard), so it holds none"},
		{"direct, --client-skins", directConn(thirdIP), false, skinOtherVersion, "its copy's fixture_ember is " +
			gEmberOther.Short() + ", not the server's version " + gEmber.Short() + " (--client-skins for 127.0.0.3)"},
		{"direct, trusted", directConn(trustedIP), true, skinHeld, "a client without the tunnel from 127.0.0.1, trusted by " +
			"--trust-skins to hold the host copy's skins"},
		{"direct, not trusted", directConn(untrustedIP), false, skinNoTunnel, "a client without the tunnel from 127.0.0.2, which " +
			"--trust-skins (127.0.0.1) doesn't name, so it holds none"},
		{"no connection", nil, false, skinNoConn, "no connection to ask"},
	} {
		chk := s.holdsSkin(c.conn, "fixture_ember", "Ember Fixture")
		if chk.ok != c.ok || chk.why != c.why || chk.kind != c.kind {
			t.Errorf("%s: %+v\nwant ok %v kind %d why %q", c.what, chk, c.ok, c.kind, c.why)
		}
	}
	// --client-skins wins over --trust-skins all
	s.SkinTrust = MapTrust{All: true}
	if chk := s.holdsSkin(directConn(thirdIP), "fixture_ember", "Ember Fixture"); chk.ok {
		t.Errorf("--client-skins under --trust-skins all: %+v", chk)
	}
	if chk := s.holdsSkin(nil, "fixture_ember", "Ember Fixture"); !chk.ok || chk.kind != skinHeld {
		t.Errorf("no connection under --trust-skins all: %+v", chk)
	}
	// a skin without a server version: only a trusted direct client holds it
	delete(s.SkinVersions, "fixture_ember")
	if chk := s.holdsSkin(guardConn(gEmber), "fixture_ember", "Ember Fixture"); chk.ok || chk.kind != skinNoVersion ||
		!strings.Contains(chk.why, "knows no version") {
		t.Errorf("no version, the tunnel: %+v", chk)
	}
	if chk := s.holdsSkin(directConn(untrustedIP), "fixture_ember", "Ember Fixture"); !chk.ok || chk.kind != skinHeld {
		t.Errorf("no version, trusted: %+v", chk)
	}
}

// guardGame builds createGame's lists for the fixture's accounts a and b (b's client conn) with a game of its own.
func (f *skinOwnFixture) guardGame(gid int64, a, b store.Account, ca, cb *Conn) ([]gmshost.RosterEntry, *hostedGame) {
	f.t.Helper()
	hg := &hostedGame{game: Game{ID: gid}}
	players := []*hostedPlayer{{p: Player{ID: 2000000001, Name: "alpha"}, userID: a.UserID, conn: ca},
		{p: Player{ID: 2000000002, Name: "bravo", Team: 1}, userID: b.UserID, conn: cb}}
	spec := &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{User: 2000000001}, {User: 2000000002}}}
	f.s.shaperSelectSpec(hg, spec, players)
	return spec.Roster, hg
}

// The roster filter (createGame's lists): every client holds both skins: both offered, the saved choice holds; one
// lacks ash: ash offered to nobody, alpha's saved ash falls back to the default and stays in its account; one holds
// another version of ember; a Start-Client before the guard; a direct client with and without --trust-skins. The
// guard's line once per game and skin.
func TestSkinGuardRoster(t *testing.T) {
	f := newSkinOwnFixture(t)
	f.s.SkinTrust, f.s.SkinsFree, f.s.SkinVersions = MapTrust{}, SkinAccess{All: true}, guardVersions()
	a, b := f.newAccount("alpha@x.io", content.OwnStarter), f.newAccount("bravo@x.io", content.OwnStarter)
	f.saveChoice(a.UserID, f.ash)
	both := []tunnel.InstalledSkin{gEmber, gAsh}
	check := func(what string, gid int64, cb *Conn, wantOffered []string, wantSaved string) *hostedGame {
		t.Helper()
		roster, hg := f.guardGame(gid, a, b, guardConn(both...), cb)
		for i, e := range roster {
			offered, saved := f.customOffered(e)
			if !slices.Equal(offered, wantOffered) || (i == 0 && saved != wantSaved) {
				t.Errorf("%s: entry %d offered %v saved %q; want %v, %q", what, i, offered, saved, wantOffered, wantSaved)
			}
		}
		var inUse []string
		for _, n := range []string{"fixture_ember", "fixture_ash"} {
			if hg.skinsInUse[n] {
				inUse = append(inUse, strings.TrimPrefix(n, "fixture_"))
			}
		}
		if !hg.skinsFinal || !slices.Equal(inUse, wantOffered) {
			t.Errorf("%s: in use %v (final %v)", what, inUse, hg.skinsFinal)
		}
		return hg
	}
	check("both hold both", 1, guardConn(both...), []string{"ember", "ash"}, "ash")
	if strings.Contains(f.logged(), "skin guard") {
		t.Errorf("a line without a withheld skin:\n%s", f.logged())
	}
	hg := check("bravo lacks ash", 2, guardConn(gEmber), []string{"ember"}, "")
	if acct, _ := f.s.Store.Account(a.UserID); acct.Settings[fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID)] != fmt.Sprint(f.ash.CatalogID) {
		t.Errorf("alpha's saved choice was erased: %v", acct.Settings)
	}
	line := `skin guard: game 2: fixture_ash ("Ash Fixture") withheld from everyone in it: player 2000000002 "bravo" lacks it: ` +
		"its copy has no fixture_ash (its Start-Client's tunnel hello names fixture_ember " + gEmber.Short() + ")"
	if !strings.Contains(f.logged(), line) || !strings.Contains(f.logged(), "the skin guard so far: 1 game(s) with a skin withheld") {
		t.Errorf("the log lacks %q:\n%s", line, f.logged())
	}
	// the same game's lists again (a lobby's): no second line
	players := []*hostedPlayer{{p: Player{ID: 2000000001}, userID: a.UserID, conn: guardConn(both...)},
		{p: Player{ID: 2000000002, Name: "bravo"}, userID: b.UserID, conn: guardConn(gEmber)}}
	f.s.shaperSelectSpec(hg, &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{}, {}}}, players)
	if n := strings.Count(f.logged(), "skin guard: game 2: fixture_ash"); n != 1 {
		t.Errorf("%d lines for game 2's ash", n)
	}
	check("bravo has another ember", 3, guardConn(gEmberOther, gAsh), []string{"ash"}, "ash")
	if !strings.Contains(f.logged(), "fixture_ember (\"Ember Fixture\") withheld from everyone in it: player 2000000002 \"bravo\" lacks "+
		"it: its copy's fixture_ember is "+gEmberOther.Short()+", not the server's version "+gEmber.Short()) {
		t.Errorf("another version's line:\n%s", f.logged())
	}
	check("bravo's Start-Client is older", 4, guardConn(), nil, "")
	check("bravo direct, not trusted", 5, directConn(untrustedIP), nil, "")
	f.s.SkinTrust = MapTrust{All: true}
	check("bravo direct, trusted", 6, directConn(untrustedIP), []string{"ember", "ash"}, "ash")
	f.s.ClientSkins = map[netip.Addr][]tunnel.InstalledSkin{netip.MustParseAddr(untrustedIP): {gAsh}}
	check("bravo direct, --client-skins names ash", 7, directConn(untrustedIP), []string{"ash"}, "ash")
	// without shaper select no lists: nothing in use
	f.s.ShaperSelect.On = false
	if hg := check("no shaper select", 8, guardConn(both...), nil, ""); len(hg.skinsInUse) != 0 {
		t.Errorf("no shaper select: in use %v", hg.skinsInUse)
	}
}

// The lobby path (lobbyContent): a spectator without ember withholds it from the players; the start's lists (final)
// are the game's in use, a lobby's (not final) forget them.
func TestSkinGuardLobby(t *testing.T) {
	f := newSkinOwnFixture(t)
	f.s.SkinTrust, f.s.SkinsFree, f.s.SkinVersions = MapTrust{}, SkinAccess{All: true}, guardVersions()
	a, c := f.newAccount("alpha@x.io", content.OwnStarter), f.newAccount("charlie@x.io", content.OwnStarter)
	hg := &hostedGame{game: Game{ID: 9}, custom: &customLobby{}}
	players := []*hostedPlayer{{p: Player{ID: 2000000001, Name: "alpha"}, userID: a.UserID, conn: guardConn(gEmber, gAsh)},
		{p: Player{ID: 2000000003, Name: "charlie", Team: SpectatorTeam}, userID: c.UserID, conn: guardConn(gAsh)}}
	roster := []gmshost.RosterEntry{{User: 2000000001, Team: 1}, {User: 2000000003, Index: 10, Spectator: true}}
	f.s.lobbyContent(hg, roster, players, true)
	if offered, _ := f.customOffered(roster[0]); !slices.Equal(offered, []string{"ash"}) {
		t.Errorf("alpha offered %v", offered)
	}
	if !hg.skinsFinal || !hg.skinsInUse["fixture_ash"] || hg.skinsInUse["fixture_ember"] {
		t.Errorf("in use %v, final %v", hg.skinsInUse, hg.skinsFinal)
	}
	if !strings.Contains(f.logged(), `skin guard: game 9: fixture_ember ("Ember Fixture") withheld from everyone in it: spectator 2000000003 "charlie" lacks it`) {
		t.Errorf("the log:\n%s", f.logged())
	}
	// the spectator left: the lobby's next lists offer ember again, and they aren't the start's
	players[1].removed = true
	roster = roster[:1]
	roster[0] = gmshost.RosterEntry{User: 2000000001, Team: 1}
	f.s.lobbyContent(hg, roster, players, false)
	if offered, _ := f.customOffered(roster[0]); !slices.Equal(offered, []string{"ember", "ash"}) {
		t.Errorf("after the spectator left: alpha offered %v", offered)
	}
	if hg.skinsFinal || hg.skinsInUse != nil {
		t.Errorf("a lobby's lists recorded as in use: %v", hg.skinsInUse)
	}
}

// guardServer is a custom-game server (fake hosts) with the fixture content's two custom skins owned by everyone,
// shaper select on and the guard's versions; clients connect without the tunnel, their skins named by --client-skins.
func guardServer(t *testing.T, set func(s *Server)) (*tcpServer, *customHost, *skinOwnFixture) {
	f := newSkinOwnFixture(t)
	ts, host := newCustomHostServer(t, func(s *Server) {
		s.Content, s.ShaperSelect, s.SkinsFree, s.SkinVersions = f.s.Content, ShaperSelect{On: true}, SkinAccess{All: true}, guardVersions()
		s.ClientSkins = map[netip.Addr][]tunnel.InstalledSkin{
			netip.MustParseAddr(trustedIP):   {gEmber, gAsh},
			netip.MustParseAddr(untrustedIP): {gEmber},
			netip.MustParseAddr(thirdIP):     {gAsh},
			netip.MustParseAddr(guardIP):     {gEmber, gAsh},
		}
		if set != nil {
			set(s)
		}
	})
	return ts, host, f
}

// guardIP is a fourth client address of the guard's tests (holds both skins).
const guardIP = "127.0.9.61"

// A custom game: bravo (without ash) joins the lobby before the start (let in; the lists lose ash, alpha's saved ash
// falls back); after the start (ember in use) charlie (without ember) is refused as a spectator with the map guard's
// error and a System line, delta (both) spectates.
func TestSkinGuardLateJoin(t *testing.T) {
	ts, host, f := guardServer(t, nil)
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	acctA, _, _ := ts.s.Store.Login("alpha@example.com", time.Now())
	f.s = ts.s
	f.saveChoice(acctA.UserID, f.ash)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(t, decodeCase(t, g, "resetdedicatedserver_custom_request"))))
	cg := <-host.created
	if offered, saved := f.customOffered(cg.Roster[0]); !slices.Equal(offered, []string{"ember", "ash"}) || saved != "ash" {
		t.Errorf("createGame: alpha offered %v saved %q", offered, saved)
	}
	a.note(ComponentGameManager, NotifyGameSetupID)
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	wantReply(t, "B joins the lobby", b.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	ur := hostNext[gmshost.UpdateRoster](t, host)
	if offered, saved := f.customOffered(ur.Roster[0]); !slices.Equal(offered, []string{"ember"}) || saved != "" {
		t.Errorf("updateRoster: alpha offered %v saved %q", offered, saved)
	}
	wantReply(t, "A starts", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))))
	sg := hostNext[gmshost.StartGame](t, host)
	for i, e := range sg.Roster {
		if offered, saved := f.customOffered(e); !slices.Equal(offered, []string{"ember"}) || saved != "" {
			t.Errorf("startGame entry %d: offered %v saved %q", i, offered, saved)
		}
	}
	c := ts.clientFrom("charlie@example.com", thirdIP)
	wantError(t, "C spectates", c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))), ErrMapFilesMissing)
	if text, want := c.mapNote(), `You can't join "Custom 1": it uses the custom skin Ember Fixture, and your copy of Dawngate doesn't `+
		"have it in this server's version. Play through Start-Client.exe, which tells the server which skins your copy has."; text != want {
		t.Errorf("C's message\n got %s\nwant %s", text, want)
	}
	d := ts.clientFrom("delta@example.com", guardIP)
	wantReply(t, "D spectates", d.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))))
	log := ts.log.String()
	for _, want := range []string{
		`skin guard: game 1: fixture_ash ("Ash Fixture") withheld from everyone in it: player 2000000002 "bravo" lacks it: its copy ` +
			"has no fixture_ash (--client-skins for 127.0.0.2 names fixture_ember " + gEmber.Short() + ")",
		"joinGame: game 1: player 2000000003 refused: a custom skin is in use there, and fixture_ember: its copy has no " +
			"fixture_ember (--client-skins for 127.0.0.3 names fixture_ash " + gAsh.Short() + ") (skin guard); error reply 0x0131",
		"joinGame: game 1: player 2000000004 may join (skin guard: it holds the custom skins in use there: fixture_ember)",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	if acct, _ := ts.s.Store.Account(acctA.UserID); acct.Settings[fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID)] != fmt.Sprint(f.ash.CatalogID) {
		t.Errorf("alpha's saved choice was erased: %v", acct.Settings)
	}
}

// A started game without a custom skin in use lets in a spectator without any; the reconnect's joinGame of a
// matchmade or practice game (no lobby) is checked against its lists as well.
func TestSkinGuardNothingInUse(t *testing.T) {
	ts, host, _ := guardServer(t, func(s *Server) { s.SkinsFree = SkinAccess{} }) // nobody owns them: none offered
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(t, decodeCase(t, g, "resetdedicatedserver_custom_request"))))
	<-host.created
	a.note(ComponentGameManager, NotifyGameSetupID)
	wantReply(t, "A starts", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))))
	hostNext[gmshost.StartGame](t, host)
	c := ts.clientFrom("charlie@example.com", "127.0.9.62") // no --client-skins, not trusted: holds none
	wantReply(t, "C spectates", c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request"))))
	if strings.Contains(ts.log.String(), "skin guard") {
		t.Errorf("a guard line without a custom skin in use:\n%s", ts.log.String())
	}
}

// skins_required: a client without every offered skin is refused at the lobby's join (before any start) and at the
// queue, with the map guard's error and its System line; one with both joins and queues.
func TestSkinsRequired(t *testing.T) {
	ts, host, _ := guardServer(t, func(s *Server) {
		s.SkinsRequired = true
		s.MM = matchmaker.New(matchmaker.Config{TeamSize: 5, MinPlayers: 10, FillAfter: time.Hour})
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(t, decodeCase(t, g, "resetdedicatedserver_custom_request"))))
	<-host.created
	a.note(ComponentGameManager, NotifyGameSetupID)
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	wantError(t, "B joins", b.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))), ErrMapFilesMissing)
	if text, want := b.mapNote(), `You can't join "Custom 1": this server requires its custom skins, and your copy of Dawngate doesn't `+
		"have Ash Fixture in this server's version. Play through Start-Client.exe, which tells the server which skins your copy has."; text != want {
		t.Errorf("B's message\n got %s\nwant %s", text, want)
	}
	d := ts.clientFrom("delta@example.com", guardIP)
	wantReply(t, "D joins", d.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	// the queue
	c := ts.clientFrom("charlie@example.com", thirdIP)
	f := c.reply(ComponentGameManager, CmdGameManagerStartMatchmaking,
		c.send(ComponentGameManager, CmdGameManagerStartMatchmaking, startMatchmakingRequest(60000)))
	wantError(t, "C queues", f, ErrMapFilesMissing)
	if text := c.mapNote(); !strings.HasPrefix(text, "You can't queue: this server requires its custom skins, and your copy of "+
		"Dawngate doesn't have Ember Fixture in this server's version.") {
		t.Errorf("C's queue message %q", text)
	}
	e := ts.clientFrom("echo@example.com", guardIP)
	e.queue(60000)
	log := ts.log.String()
	for _, want := range []string{
		"joinGame: game 1: player 2000000002 refused: this server requires its custom skins (--skins-required), and fixture_ash: " +
			"its copy has no fixture_ash",
		"matchmaking for 2000000004 refused: this server requires its custom skins (--skins-required), and charlie lack(s) them",
		"the skin guard so far: 0 game(s) with a skin withheld, 1 join(s) and 1 queue(s) refused",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "player 2000000003 refused") || strings.Contains(log, "matchmaking for 2000000005 refused") {
		t.Errorf("a client with both refused:\n%s", log)
	}
}

// skins_required with delivery: the fix names Start-Client's download for a client through the tunnel.
func TestSkinFix(t *testing.T) {
	s := &Server{}
	tun := guardConn(gEmber)
	if got := s.skinFix(tun, []string{"fixture_ash"}); !strings.HasPrefix(got, "Copy this server's skin packages") {
		t.Errorf("not served: %q", got)
	}
	s.SkinServed = func(n string) bool { return n == "fixture_ash" }
	if got := s.skinFix(tun, []string{"fixture_ash"}); !strings.HasPrefix(got, "Start-Client downloads this server's skins") {
		t.Errorf("served: %q", got)
	}
	if got := s.skinFix(tun, []string{"fixture_ash", "fixture_ember"}); !strings.HasPrefix(got, "Copy") {
		t.Errorf("one not served: %q", got)
	}
}

// A game that may run on a host machine of H2's plain link (an agent that names no skins: it holds none): every custom
// skin withheld, whatever the clients hold, each with a line naming the machine (SKINHOSTM; skinhostm_test.go has the
// machines that name their skins).
func TestSkinGuardHostMachine(t *testing.T) {
	f := newSkinOwnFixture(t)
	as := newAgentSession(t, nil)
	as.s.Content, as.s.SkinVersions, as.s.SkinTrust = f.s.Content, guardVersions(), MapTrust{All: true}
	hg := &hostedGame{game: Game{ID: 4}}
	lacking := as.s.gameSkinGuard(hg, []*hostedPlayer{{p: Player{ID: 1}, conn: guardConn(gEmber, gAsh)}}, nil)
	if !lacking["fixture_ember"] || !lacking["fixture_ash"] {
		t.Errorf("with a host machine registered: lacking %v", lacking)
	}
	for _, skin := range []string{"fixture_ember", "fixture_ash"} {
		if !strings.Contains(as.log.String(), "withheld from everyone in it: it may run on the host machine hostA, and its copy has "+
			"no "+skin+" (its registration names none)") {
			t.Errorf("%s: the log:\n%s", skin, as.log.String())
		}
	}
}

// The start-up line names the versions, the direct clients' rule, the test aid and skins_required.
func TestDescribeSkinGuard(t *testing.T) {
	f := newSkinOwnFixture(t)
	s := &Server{Content: f.s.Content, SkinVersions: map[string][32]byte{"fixture_ember": vEmber}, SkinTrust: MapTrust{All: true},
		ClientSkins: map[netip.Addr][]tunnel.InstalledSkin{netip.MustParseAddr("127.0.4.2"): {}}, SkinsRequired: true}
	want := "skin guard: a custom skin is offered in a game only when every client of it holds the server's version; by version: " +
		"fixture_ember " + gEmber.Short() + " (the host copy's record); no version known of fixture_ash (no record in the host copy): " +
		"held only by clients --trust-skins trusts; clients without the tunnel: --trust-skins all; TEST: --client-skins (a test aid) " +
		"127.0.4.2: none; skins required: join and queue refused to a client without every one (--skins-required)"
	if got := s.DescribeSkinGuard(); got != want {
		t.Errorf("DescribeSkinGuard\n got %s\nwant %s", got, want)
	}
	if got := (&Server{}).DescribeSkinGuard(); got != "skin guard: no custom skins offered" {
		t.Errorf("none: %s", got)
	}
}

// The hostile-package review's points for the guard: the comparison is exact (a version
// that differs in its last byte, a name that only begins like the skin's, another case of a name the hello can't
// carry); a bot's roster entry gets no custom skin (nor any list), whatever the humans hold.
func TestSkinGuardExact(t *testing.T) {
	s := &Server{SkinVersions: guardVersions()}
	last := vEmber
	last[31] ^= 1
	for what, skins := range map[string][]tunnel.InstalledSkin{
		"the last byte differs": {{Name: "fixture_ember", Version: last}},
		"a longer name":         {{Name: "fixture_embers", Version: vEmber}},
		"a shorter name":        {{Name: "fixture_embe", Version: vEmber}},
	} {
		if chk := s.holdsSkin(guardConn(skins...), "fixture_ember", "Ember Fixture"); chk.ok {
			t.Errorf("%s: held (%s)", what, chk.why)
		}
	}
	if chk := s.holdsSkin(guardConn(gEmber), "fixture_ember", "Ember Fixture"); !chk.ok {
		t.Errorf("the exact version: %+v", chk)
	}

	f := newSkinOwnFixture(t)
	f.s.SkinsFree, f.s.SkinVersions = SkinAccess{All: true}, guardVersions()
	a := f.newAccount("alpha@x.io", content.OwnStarter)
	spec := &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{User: 2000000001}, {Bot: true, Index: 1, Team: 2}}}
	f.s.shaperSelectSpec(&hostedGame{game: Game{ID: 3}}, spec, []*hostedPlayer{{p: Player{ID: 2000000001}, userID: a.UserID,
		conn: guardConn(gEmber, gAsh)}})
	if offered, _ := f.customOffered(spec.Roster[0]); !slices.Equal(offered, []string{"ember", "ash"}) {
		t.Errorf("the human: %v", offered)
	}
	if b := spec.Roster[1]; len(b.Skins) != 0 || len(b.SavedSkins) != 0 || len(b.Shapers) != 0 {
		t.Errorf("the bot's entry got content: %+v", b)
	}
}
