package blaze

import (
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
)

// SKINFALL3's tests: the server's per-player lists (a custom skin enters a player's list when its own client holds it
// and the match host can show the others the default), createGame's table, the verdict's skins, the later joiner and
// the saved choice. The rule above every case: a client is never sent a skin whose files it lacks, so every doubtful
// case falls back to SKINGUARD's everyone rule or withholds the skin.

// fallTable is a host copy's fallback table of the fixture's two skins (made-up ids; the first pair fixture_ember.Noun's FNV-1).
func fallTable() map[string][]skinset.FallbackPair {
	return map[string][]skinset.FallbackPair{
		"fixture_ember": {{Kind: "noun", Asset: "fixture_ember.Noun", AssetID: 0x275567B6, Twin: "base.Noun", TwinID: 0x3BB11B9B},
			{Kind: "ghost", Asset: "fixture_ember_DollGhost.Noun", AssetID: 0x11111111, Twin: "base_DollGhost.Noun", TwinID: 0x22222222}},
		"fixture_ash": {{Kind: "noun", Asset: "fixture_ash.Noun", AssetID: 0x33333333, Twin: "base.Noun", TwinID: 0x3BB11B9B},
			{Kind: "ghost", Asset: "fixture_ash_DollGhost.Noun", AssetID: 0x44444444, Twin: "base_DollGhost.Noun", TwinID: 0x22222222}},
	}
}

// wantFallTable is fallTable as createGame carries it.
var wantFallTable = []gmshost.SkinFallback{
	{Name: "fixture_ash", Pairs: [][2]uint32{{0x33333333, 0x3BB11B9B}, {0x44444444, 0x22222222}}},
	{Name: "fixture_ember", Pairs: [][2]uint32{{0x275567B6, 0x3BB11B9B}, {0x11111111, 0x22222222}}},
}

// fallGame builds createGame for alpha (client ca) and bravo (client cb) in a game of its own.
func (f *skinOwnFixture) fallGame(gid int64, ca, cb *Conn) (*gmshost.CreateGame, *hostedGame) {
	f.t.Helper()
	hg := &hostedGame{game: Game{ID: gid}}
	players := []*hostedPlayer{{p: Player{ID: 2000000001, Name: "alpha"}, userID: f.alpha, conn: ca},
		{p: Player{ID: 2000000002, Name: "bravo", Team: 1}, userID: f.bravo, conn: cb}}
	spec := &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{User: 2000000001}, {User: 2000000002}}}
	f.s.shaperSelectSpec(hg, spec, players)
	return spec, hg
}

// neverLacking fails when an entry names a custom skin its client lacks, in a list or as its saved choice.
func (f *skinOwnFixture) neverLacking(what string, roster []gmshost.RosterEntry, conns []*Conn) {
	f.t.Helper()
	for i, e := range roster {
		for _, sk := range []content.CustomSkin{f.ember, f.ash} {
			if f.s.holdsSkin(conns[i], sk.Name, sk.Title).ok {
				continue
			}
			for _, list := range e.Skins {
				if slices.Contains(list, sk.Noun()) {
					f.t.Errorf("%s: entry %d's client lacks %s, and its list offers it", what, i, sk.Name)
				}
			}
			for _, n := range e.SavedSkins {
				if n == sk.Noun() {
					f.t.Errorf("%s: entry %d's client lacks %s, and it is its saved choice", what, i, sk.Name)
				}
			}
			if !slices.Contains(e.SkinsLacked, sk.Name) {
				f.t.Errorf("%s: entry %d's SkinsLacked %v lacks %s", what, i, e.SkinsLacked, sk.Name)
			}
		}
	}
}

func newFallFixture(t *testing.T) *skinOwnFixture {
	f := newSkinOwnFixture(t)
	f.s.SkinTrust, f.s.SkinsFree, f.s.SkinVersions, f.s.SkinFallback = MapTrust{}, SkinAccess{All: true}, guardVersions(), fallTable()
	f.alpha = f.newAccount("alpha@x.io", content.OwnStarter).UserID
	f.bravo = f.newAccount("bravo@x.io", content.OwnStarter).UserID
	f.saveChoice(f.alpha, f.ash)
	f.saveChoice(f.bravo, f.ash)
	return f
}

// createGame's lists with the table: alpha (both skins) is offered both and keeps its saved ash; bravo, whose client
// lacks ash, is offered ember only, its saved ash isn't honoured and stays in its account; createGame carries both
// skins' pairs; one line per game and skin with who is shown the default, and the counter.
func TestSkinFallRoster(t *testing.T) {
	f := newFallFixture(t)
	both := []tunnel.InstalledSkin{gEmber, gAsh}
	ca, cb := guardConn(both...), guardConn(gEmber)
	spec, hg := f.fallGame(1, ca, cb)
	if !reflect.DeepEqual(spec.SkinFallback, wantFallTable) {
		t.Errorf("createGame's table %+v", spec.SkinFallback)
	}
	if offered, saved := f.customOffered(spec.Roster[0]); !slices.Equal(offered, []string{"ember", "ash"}) || saved != "ash" {
		t.Errorf("alpha offered %v saved %q", offered, saved)
	}
	if offered, saved := f.customOffered(spec.Roster[1]); !slices.Equal(offered, []string{"ember"}) || saved != "" {
		t.Errorf("bravo offered %v saved %q", offered, saved)
	}
	if spec.Roster[0].SkinsLacked != nil || !slices.Equal(spec.Roster[1].SkinsLacked, []string{"fixture_ash"}) {
		t.Errorf("SkinsLacked %v, %v", spec.Roster[0].SkinsLacked, spec.Roster[1].SkinsLacked)
	}
	f.neverLacking("bravo lacks ash", spec.Roster, []*Conn{ca, cb})
	if acct, _ := f.s.Store.Account(f.bravo); acct.Settings[fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID)] != fmt.Sprint(f.ash.CatalogID) {
		t.Errorf("bravo's saved choice was erased: %v", acct.Settings)
	}
	if !hg.skinsInUse["fixture_ash"] || !hg.skinsInUse["fixture_ember"] || !hg.skinTable["fixture_ash"] {
		t.Errorf("in use %v, table %v", hg.skinsInUse, hg.skinTable)
	}
	log := f.logged()
	for _, want := range []string{
		`skin fallback: game 1: fixture_ash ("Ash Fixture") offered to 2000000001 "alpha"; shown as the default to player ` +
			`2000000002 "bravo" (lack it: "bravo": its copy has no fixture_ash (its Start-Client's tunnel hello names fixture_ember ` +
			gEmber.Short() + "))",
		"the skin fallback so far: 1 game(s) with a client shown a default, 0 game(s) with a skin withheld from everyone (0 for " +
			"a host machine), 0 join(s) refused",
	} {
		if strings.Count(log, want) != 1 {
			t.Errorf("the log lacks %q once:\n%s", want, log)
		}
	}
	if strings.Contains(log, "withheld from everyone in it") || strings.Contains(log, "fixture_ember (") {
		t.Errorf("a skin withheld or ember named:\n%s", log)
	}
	// the same game's lists again: no second line
	f.s.shaperSelectSpec(hg, &gmshost.CreateGame{Roster: []gmshost.RosterEntry{{}, {}}}, []*hostedPlayer{
		{p: Player{ID: 2000000001, Name: "alpha"}, userID: f.alpha, conn: ca}, {p: Player{ID: 2000000002, Name: "bravo"}, userID: f.bravo, conn: cb}})
	if n := strings.Count(f.logged(), "skin fallback: game 1:"); n != 1 {
		t.Errorf("%d lines for game 1:\n%s", n, f.logged())
	}
}

// Every client that can't be vouched for holds none, and the owner still gets its own: an older Start-Client, no
// connection, a direct client without --client-skins or --trust-skins, --client-skins, another version. Every case:
// nothing a client lacks in its entry.
func TestSkinFallEveryClient(t *testing.T) {
	f := newFallFixture(t)
	both := []tunnel.InstalledSkin{gEmber, gAsh}
	f.s.ClientSkins = map[netip.Addr][]tunnel.InstalledSkin{netip.MustParseAddr(thirdIP): {gAsh}}
	for i, c := range []struct {
		what  string
		cb    *Conn
		bravo []string
	}{
		{"an older Start-Client", guardConn(), nil},
		{"no connection", nil, nil},
		{"direct, not trusted", directConn(untrustedIP), nil},
		{"direct, --client-skins names ash", directConn(thirdIP), []string{"ash"}},
		{"another ember", guardConn(gEmberOther, gAsh), []string{"ash"}},
		{"an empty list", guardConn([]tunnel.InstalledSkin{}...), nil},
	} {
		ca := guardConn(both...)
		spec, _ := f.fallGame(int64(10+i), ca, c.cb)
		if offered, saved := f.customOffered(spec.Roster[0]); !slices.Equal(offered, []string{"ember", "ash"}) || saved != "ash" {
			t.Errorf("%s: alpha offered %v saved %q", c.what, offered, saved)
		}
		if offered, _ := f.customOffered(spec.Roster[1]); !slices.Equal(offered, c.bravo) {
			t.Errorf("%s: bravo offered %v, want %v", c.what, offered, c.bravo)
		}
		f.neverLacking(c.what, spec.Roster, []*Conn{ca, c.cb})
	}
}

// Fail closed: a skin without pairs in the table (none for ash; a pair with an id 0; no table at all) falls back to the
// everyone rule (ash withheld from alpha too, with the line that says why); a host machine that lacks a skin withholds
// it from everyone whatever the clients hold.
func TestSkinFallFailsClosed(t *testing.T) {
	for i, c := range []struct {
		what  string
		table func() map[string][]skinset.FallbackPair
		sent  []string
	}{
		{"no pairs for ash", func() map[string][]skinset.FallbackPair {
			m := fallTable()
			delete(m, "fixture_ash")
			return m
		}, []string{"fixture_ember"}},
		{"a pair with an id 0", func() map[string][]skinset.FallbackPair {
			m := fallTable()
			m["fixture_ash"][1].TwinID = 0
			return m
		}, []string{"fixture_ember"}},
		{"a pair whose twin is itself", func() map[string][]skinset.FallbackPair {
			m := fallTable()
			m["fixture_ash"][0].TwinID = m["fixture_ash"][0].AssetID
			return m
		}, []string{"fixture_ember"}},
		{"no table", func() map[string][]skinset.FallbackPair { return nil }, nil},
	} {
		f := newFallFixture(t)
		f.s.SkinFallback = c.table()
		ca, cb := guardConn(gEmber, gAsh), guardConn(gEmber)
		spec, _ := f.fallGame(int64(20+i), ca, cb)
		var sent []string
		for _, e := range spec.SkinFallback {
			sent = append(sent, e.Name)
		}
		if !slices.Equal(sent, c.sent) {
			t.Errorf("%s: the table names %v", c.what, sent)
		}
		for j, e := range spec.Roster {
			if offered, _ := f.customOffered(e); !slices.Equal(offered, []string{"ember"}) {
				t.Errorf("%s: entry %d offered %v", c.what, j, offered)
			}
		}
		f.neverLacking(c.what, spec.Roster, []*Conn{ca, cb})
		want := fmt.Sprintf(`skin fallback: game %d: fixture_ash ("Ash Fixture") withheld from everyone in it: player 2000000002 "bravo" `+
			`lacks it: its copy has no fixture_ash (its Start-Client's tunnel hello names fixture_ember %s)%s`, 20+i, gEmber.Short(), noTable)
		if !strings.Contains(f.logged(), want) {
			t.Errorf("%s: the log lacks %q:\n%s", c.what, want, f.logged())
		}
	}

	// a host machine that names no skins: both withheld from everyone, though the table has them and the client holds them
	f := newSkinOwnFixture(t)
	as := newAgentSession(t, nil)
	as.s.Content, as.s.SkinVersions, as.s.SkinTrust, as.s.SkinFallback = f.s.Content, guardVersions(), MapTrust{All: true}, fallTable()
	hg := &hostedGame{game: Game{ID: 4}}
	hg.setSkinTable(as.s.fallbackTable())
	rule := as.s.gameSkinGuard(hg, []*hostedPlayer{{p: Player{ID: 1}, conn: guardConn(gEmber, gAsh)},
		{p: Player{ID: 2}, conn: guardConn()}}, nil)
	if !rule.all["fixture_ember"] || !rule.all["fixture_ash"] || len(rule.own) != 0 {
		t.Errorf("a host machine without the skins: %+v", rule)
	}
	if !strings.Contains(as.log.String(), "the skin fallback so far: 0 game(s) with a client shown a default, 1 game(s) with a "+
		"skin withheld from everyone (1 for a host machine), 0 join(s) refused") {
		t.Errorf("no counter:\n%s", as.log.String())
	}
}

// The lobby (lobbyContent): before the host is placed (createGame's lists) and with a host that names the feature a
// spectator without ember takes it from nobody; a host whose hello lacks the feature (or that hasn't said hello)
// gets the everyone rule. The spectator's entry carries what it lacks (the host manager's safety net).
func TestSkinFallLobby(t *testing.T) {
	f := newFallFixture(t)
	c := f.newAccount("charlie@x.io", content.OwnStarter)
	players := []*hostedPlayer{{p: Player{ID: 2000000001, Name: "alpha"}, userID: f.alpha, conn: guardConn(gEmber, gAsh)},
		{p: Player{ID: 2000000003, Name: "charlie", Team: SpectatorTeam}, userID: c.UserID, conn: guardConn(gAsh)}}
	build := func(gid int64, mt *gmshost.Match) []gmshost.RosterEntry {
		hg := &hostedGame{game: Game{ID: gid}, custom: &customLobby{}, match: mt}
		hg.setSkinTable(f.s.fallbackTable())
		roster := []gmshost.RosterEntry{{User: 2000000001, Team: 1}, {User: 2000000003, Index: 10, Spectator: true}}
		f.s.lobbyContent(hg, roster, players, true)
		return roster
	}
	roster := build(9, nil)
	if offered, _ := f.customOffered(roster[0]); !slices.Equal(offered, []string{"ember", "ash"}) {
		t.Errorf("not placed: alpha offered %v", offered)
	}
	if !slices.Equal(roster[1].SkinsLacked, []string{"fixture_ember"}) || len(roster[1].Skins) != 0 {
		t.Errorf("the spectator's entry %+v", roster[1])
	}
	if !strings.Contains(f.logged(), `skin fallback: game 9: fixture_ember ("Ember Fixture") offered to 2000000001 "alpha"; shown as `+
		`the default to spectator 2000000003 "charlie"`) {
		t.Errorf("the log:\n%s", f.logged())
	}
	roster = build(10, &gmshost.Match{ID: 3}) // a host that hasn't named the feature
	if offered, _ := f.customOffered(roster[0]); !slices.Equal(offered, []string{"ash"}) {
		t.Errorf("a host without the feature: alpha offered %v", offered)
	}
	if !strings.Contains(f.logged(), `skin fallback: game 10: fixture_ember ("Ember Fixture") withheld from everyone in it: spectator `+
		`2000000003 "charlie" lacks it: its copy has no fixture_ember (its Start-Client's tunnel hello names fixture_ash `+gAsh.Short()+
		`); and its match host doesn't name the skinfall feature (an older match host), so it can't show the default instead`) {
		t.Errorf("the log:\n%s", f.logged())
	}
}

// fallServer is guardServer with the table and fake hosts that name features.
func fallServer(t *testing.T, features []string) (*tcpServer, *customHost, *skinOwnFixture) {
	f := newSkinOwnFixture(t)
	ts, host := newCustomHostServerWith(t, features, func(s *Server) {
		s.Content, s.ShaperSelect, s.SkinsFree, s.SkinVersions = f.s.Content, ShaperSelect{On: true}, SkinAccess{All: true}, guardVersions()
		s.SkinFallback = fallTable()
		s.ClientSkins = map[netip.Addr][]tunnel.InstalledSkin{
			netip.MustParseAddr(trustedIP):   {gEmber, gAsh},
			netip.MustParseAddr(untrustedIP): {gEmber},
			netip.MustParseAddr(thirdIP):     {gAsh},
			netip.MustParseAddr(guardIP):     {gEmber, gAsh},
		}
	})
	f.s = ts.s
	return ts, host, f
}

// A custom game on a host with the feature: createGame carries the table; bravo (without ash) joins the lobby and
// alpha keeps ash and its saved choice; after the start charlie (without ember) spectates and is let in (its host shows
// it the default), and its verdict names what it holds. The same game on a host without the feature: no table, the
// lobby's lists lose ash, charlie is refused.
func TestSkinFallCustomGame(t *testing.T) {
	for _, feature := range []bool{true, false} {
		var features []string
		if feature {
			features = []string{gmshost.FeatureSkinFall}
		}
		ts, host, f := fallServer(t, features)
		g := golden.Load(t)
		a := ts.clientFrom("alpha@example.com", trustedIP)
		acctA, _, _ := ts.s.Store.Login("alpha@example.com", time.Now())
		f.saveChoice(acctA.UserID, f.ash)
		wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(t, decodeCase(t, g, "resetdedicatedserver_custom_request"))))
		cg := <-host.created
		var wantTable []gmshost.SkinFallback
		if feature {
			wantTable = wantFallTable
		}
		if !reflect.DeepEqual(cg.SkinFallback, wantTable) {
			t.Errorf("feature %v: createGame's table %+v", feature, cg.SkinFallback)
		}
		a.note(ComponentGameManager, NotifyGameSetupID)
		b := ts.clientFrom("bravo@example.com", untrustedIP)
		wantReply(t, "B joins the lobby", b.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
		ur := hostNext[gmshost.UpdateRoster](t, host)
		wantA, wantSaved := []string{"ember", "ash"}, "ash"
		if !feature {
			wantA, wantSaved = []string{"ember"}, ""
		}
		if offered, saved := f.customOffered(ur.Roster[0]); !slices.Equal(offered, wantA) || saved != wantSaved {
			t.Errorf("feature %v: updateRoster: alpha offered %v saved %q", feature, offered, saved)
		}
		if offered, saved := f.customOffered(ur.Roster[1]); !slices.Equal(offered, []string{"ember"}) || saved != "" {
			t.Errorf("feature %v: updateRoster: bravo offered %v saved %q", feature, offered, saved)
		}
		wantReply(t, "A starts", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))))
		sg := hostNext[gmshost.StartGame](t, host)
		if offered, _ := f.customOffered(sg.Roster[0]); !slices.Equal(offered, wantA) {
			t.Errorf("feature %v: startGame: alpha offered %v", feature, offered)
		}
		c := ts.clientFrom("charlie@example.com", thirdIP)
		f2 := c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_spectate_request")))
		log := ts.log.String()
		if feature {
			wantReply(t, "C spectates", f2)
			if !strings.Contains(log, "joinGame: game 1: player 2000000003 may join: its match host shows it the default for "+
				"fixture_ember: its copy has no fixture_ember (--client-skins for 127.0.0.3 names fixture_ash "+gAsh.Short()+") (skin fallback)") {
				t.Errorf("the join's line:\n%s", log)
			}
			hg := ts.s.hosted.get(1)
			hg.mu.Lock()
			mt := hg.match
			hg.mu.Unlock()
			if got := ts.s.helloSkins(mt, gmshost.VerifyHello{Addr: thirdIP + ":50000", User: c.id}); !slices.Equal(got, []string{"fixture_ash"}) {
				t.Errorf("charlie's verdict %v", got)
			}
			if strings.Contains(log, "withheld from everyone in it") {
				t.Errorf("a skin withheld:\n%s", log)
			}
		} else {
			wantError(t, "C spectates", f2, ErrMapFilesMissing)
			if !strings.Contains(log, "doesn't name the skinfall feature") || !strings.Contains(log, "player 2000000003 refused") {
				t.Errorf("no feature: the log:\n%s", log)
			}
		}
	}
}

// The verdict's skins (helloSkins): the persona's login behind the GMS address, direct (every loopback address as one)
// or through the tunnel (the flow's session); several logins of one account: what each holds; nobody's login, a bad
// address, a flow of another session: none; only skins with pairs in the table; an away session: the persona's logins.
func TestSkinFallHelloSkins(t *testing.T) {
	f := newSkinOwnFixture(t)
	ts := newTCPServer(t, func(s *Server) {
		s.Content, s.SkinVersions, s.SkinFallback = f.s.Content, guardVersions(), fallTable()
		s.ClientSkins = map[netip.Addr][]tunnel.InstalledSkin{
			netip.MustParseAddr(trustedIP):   {gEmber, gAsh},
			netip.MustParseAddr(untrustedIP): {gEmber},
			netip.MustParseAddr(thirdIP):     {gAsh},
			netip.MustParseAddr(guardIP):     {gEmber, gAsh},
		}
	})
	a := ts.clientFrom("alpha@example.com", trustedIP)
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	mt := &gmshost.Match{ID: 7}
	check := func(what, addr string, user int64, want []string) {
		t.Helper()
		if got := ts.s.helloSkins(mt, gmshost.VerifyHello{Addr: addr, User: user}); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	check("alpha", trustedIP+":50000", a.id, []string{"fixture_ash", "fixture_ember"})
	check("bravo from another loopback address", "127.0.0.8:50000", b.id, []string{"fixture_ember"})
	check("bravo from elsewhere", "203.0.113.9:50000", b.id, nil)
	check("nobody's login", trustedIP+":50000", 2000000099, nil)
	check("a bad address", "nonsense", a.id, nil)
	if !strings.Contains(ts.log.String(), "match 7: verifyHello: 127.0.0.8:50000 (player "+fmt.Sprint(b.id)+", its direct login): holds "+
		"fixture_ember; lacks fixture_ash: its copy has no fixture_ash (--client-skins for 127.0.0.2 names fixture_ember "+gEmber.Short()+") (skin fallback)") {
		t.Errorf("the log:\n%s", ts.log.String())
	}

	// alpha logs in a second time from a client that holds ash only: the verdict names what both hold
	a2 := ts.clientFrom("alpha@example.com", thirdIP)
	check("two clients of alpha", trustedIP+":50000", a2.id, []string{"fixture_ash"})

	// the tunnel: bravo's login comes through session 5, which holds ash only
	bc := ts.s.connsOf(b.id)[0]
	bc.tun = tunnel.FakeSessionSkinsAddr(net.IPv4(127, 0, 0, 1), 10041, "v", true, []tunnel.InstalledSkin{gAsh})
	bc.tun.Session = 5
	ts.s.TunnelFlow = func(ap netip.AddrPort) (uint64, bool) {
		if ap.Port() == 60005 {
			return 5, true
		}
		return 6, ap.Port() == 60006
	}
	check("bravo's tunnel session", "198.51.100.7:60005", b.id, []string{"fixture_ash"})
	check("another tunnel session", "198.51.100.7:60006", b.id, nil)
	check("bravo direct now", "127.0.0.2:50000", b.id, nil) // its only login is the tunnel's

	// an away session (a host machine's match gateway): the persona's logins at home, wherever the GMS address is
	conns, how := ts.s.helloConnsAt(gmshost.VerifyHello{Addr: "203.0.113.9:50000", User: b.id}, true)
	if len(conns) != 1 || conns[0] != bc || how != "its logins at home (a host machine's match gateway)" {
		t.Errorf("away: %v %q", conns, how)
	}

	// only skins with pairs; none without a table (delta holds both)
	d := ts.clientFrom("delta@example.com", guardIP)
	check("delta", guardIP+":50000", d.id, []string{"fixture_ash", "fixture_ember"})
	ts.s.SkinFallback = map[string][]skinset.FallbackPair{"fixture_ember": fallTable()["fixture_ember"]}
	check("a table of ember", guardIP+":50000", d.id, []string{"fixture_ember"})
	ts.s.SkinFallback = nil
	check("no table", guardIP+":50000", d.id, nil)
}

// saveUserSettings from a client that lacks the account's saved custom skin leaves that key (its game was told no
// choice and saves the default); the other keys are saved; a client that holds the skin saves over it.
func TestSkinFallSavedChoice(t *testing.T) {
	ts, _, f := fallServer(t, nil)
	b := ts.clientFrom("bravo@example.com", untrustedIP) // holds ember only
	user := ts.s.connsOf(b.id)[0].Session.Account.UserID
	f.saveChoice(user, f.ash)
	key := fmt.Sprintf("SKIN_0x%X", f.shaper.CatalogID)
	save := func(c *tcpClient, kv ...tdf.Pair) fire.Frame {
		req := tdf.NewWriter().Map("USET", tdf.TypeString, tdf.TypeString, kv...).Bytes()
		return c.reply(ComponentBattlegroundsAccounts, CmdBGASaveUserSettings, c.send(ComponentBattlegroundsAccounts, CmdBGASaveUserSettings, req))
	}
	wantReply(t, "bravo saves", save(b, tdf.KV(key, fmt.Sprint(f.shaper.CatalogID)), tdf.KV("LOADOUT_0x1", "1,2,3")))
	a, _ := ts.s.Store.Account(user)
	if a.Settings[key] != fmt.Sprint(f.ash.CatalogID) || a.Settings["LOADOUT_0x1"] != "1,2,3" {
		t.Errorf("after bravo's save: %v", a.Settings)
	}
	if !strings.Contains(ts.log.String(), "saveUserSettings of account "+fmt.Sprint(user)+": kept the saved choice "+key+
		" (fixture_ash, which this client lacks; it sent \""+fmt.Sprint(f.shaper.CatalogID)+"\") (skin fallback)") {
		t.Errorf("the log:\n%s", ts.log.String())
	}
	// a saved ember (which bravo's client holds) is saved over as before
	f.saveChoice(user, f.ember)
	wantReply(t, "bravo saves over ember", save(b, tdf.KV(key, fmt.Sprint(f.shaper.CatalogID))))
	if a, _ := ts.s.Store.Account(user); a.Settings[key] != fmt.Sprint(f.shaper.CatalogID) {
		t.Errorf("over ember: %v", a.Settings)
	}
	// alpha, whose client holds both, saves over its ash
	al := ts.clientFrom("alpha@example.com", trustedIP)
	ua := ts.s.connsOf(al.id)[0].Session.Account.UserID
	f.saveChoice(ua, f.ash)
	wantReply(t, "alpha saves", save(al, tdf.KV(key, fmt.Sprint(f.shaper.CatalogID))))
	if a, _ := ts.s.Store.Account(ua); a.Settings[key] != fmt.Sprint(f.shaper.CatalogID) {
		t.Errorf("alpha's save: %v", a.Settings)
	}
}
