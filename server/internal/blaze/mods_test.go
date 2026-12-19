package blaze

import (
	"encoding/json"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
	"dawngate/server/internal/tunnel"
)

// The fixtures' versions of the test mods (as MOD2's build would give them).
var (
	rulesVersion = strings.Repeat("a1", 32)
	ranksVersion = strings.Repeat("b2", 32)
)

// fakeModVersions is a ModVersions fake: the host copy's builds, and each direct client's hello by address.
type fakeModVersions struct {
	host    map[string]mods.Installed
	clients map[netip.Addr]mods.ClientMods
}

func (f fakeModVersions) HostMods() map[string]mods.Installed { return f.host }
func (f fakeModVersions) ClientMods(c mods.ClientRef) mods.ClientMods {
	return f.clients[c.Addr.Unmap()]
}

// testMods are the fixtures' good mods offered on SM_Map_v5 and MM_Map_v3, every one to custom games, with the
// host copy's builds of tm_rules and tm_ranks.
func testMods(t *testing.T) (fakeModVersions, []*mods.PlayableMod) {
	t.Helper()
	fv := fakeModVersions{host: map[string]mods.Installed{
		"tm_rules": {Version: rulesVersion, Levels: map[string]string{"SM_Map_v5": "SM_Map_v5_mod_tm_rules"}},
		"tm_ranks": {Version: ranksVersion, Levels: map[string]string{"SM_Map_v5": "SM_Map_v5_mod_tm_ranks"}},
	}, clients: map[netip.Addr]mods.ClientMods{}}
	all, _ := mods.Offer(filepath.Join("..", "..", "testdata", "mods"),
		[]mods.Level{{Name: HostedLevel, Tag: "sm"}, {Name: "MM_Map_v3", Tag: "mm"}}, fv.host, mods.Selection{All: true})
	var offered []*mods.PlayableMod
	for _, pm := range all { // tm_maps (its own map) has its own tests: modmaps_test.go
		if pm.ID != "tm_maps" {
			offered = append(offered, pm)
		}
	}
	if len(offered) != 2 {
		t.Fatalf("offered %s", mods.Describe(offered))
	}
	return fv, offered
}

// ipConn is a direct client's connection from an address (holdsMod reads only its RemoteAddr).
type ipConn struct {
	net.Conn
	a net.Addr
}

func (c ipConn) RemoteAddr() net.Addr { return c.a }

// holds is a client hello that names these mods (and rankgate).
func holds(gate bool, kv ...string) mods.ClientMods {
	cm := mods.ClientMods{Named: true, Mods: map[string]string{}, RankGate: gate}
	for i := 0; i+1 < len(kv); i += 2 {
		cm.Mods[kv[i]] = kv[i+1]
	}
	return cm
}

var modFeatures = []string{gmshost.FeatureRules, gmshost.FeatureMapRules, gmshost.FeatureMods, gmshost.FeatureRankGate}

// modServer is a custom-host server with the test mods, the fake versions and the UI channel.
func modServer(t *testing.T, features []string, setup func(s *Server, fv fakeModVersions)) (*tcpServer, *customHost, string) {
	t.Helper()
	fv, offered := testMods(t)
	ts, host, addr := rulesHostServer(t, features, func(s *Server) {
		s.Mods, s.ModVersions = offered, fv
		if setup != nil {
			setup(s, fv)
		}
	})
	return ts, host, addr
}

// R2/R4: what a client holds. A client that named its mods: the version and rankgate decide. One that named none:
// through the tunnel it holds no mod, whatever its release (MOD4FIX F1); without the tunnel only an address
// --trust-maps names passes. A mod without a host version is held by nobody (MOD4FIX F2).
func TestModHoldsRule(t *testing.T) {
	fv, offered := testMods(t)
	ranks := offered[0]
	a := netip.MustParseAddr("127.0.0.1")
	b := netip.MustParseAddr("127.0.0.2")
	s := &Server{Mods: offered, ModVersions: fv, MapTrust: trustFirst()}
	direct := func(ip string) *Conn { return &Conn{nc: ipConn{a: &net.TCPAddr{IP: net.ParseIP(ip), Port: 1}}} }
	fv.clients[a] = holds(true, "tm_ranks", ranksVersion)
	if mc := s.holdsMod(direct("127.0.0.1"), ranks); !mc.ok || mc.trusted {
		t.Errorf("the version: %+v", mc)
	}
	fv.clients[a] = holds(false, "tm_ranks", ranksVersion)
	if mc := s.holdsMod(direct("127.0.0.1"), ranks); mc.ok || mc.reason != mods.ReasonRankGate ||
		mc.tell != "your game lacks an update it needs" {
		t.Errorf("no rankgate: %+v", mc)
	}
	fv.clients[a] = holds(true, "tm_ranks", "00")
	if mc := s.holdsMod(direct("127.0.0.1"), ranks); mc.ok || mc.reason != mods.ReasonVersion ||
		mc.tell != "your game doesn't have it at this server's version" {
		t.Errorf("another version: %+v", mc)
	}
	delete(fv.clients, a) // names nothing: --trust-maps decides
	if mc := s.holdsMod(direct("127.0.0.1"), ranks); !mc.ok || !mc.trusted || !strings.Contains(mc.why, "trusted by --trust-maps") {
		t.Errorf("trusted direct: %+v", mc)
	}
	if mc := s.holdsMod(direct(b.String()), ranks); mc.ok || mc.reason != mods.ReasonUnchecked ||
		mc.tell != "you are connected without the tunnel, so the server can't check your game" {
		t.Errorf("untrusted direct: %+v", mc)
	}
	lo := net.ParseIP("127.0.0.1").To4()
	for _, rel := range []struct {
		name string
		same bool
	}{{"rel-A", true}, {"rel-B", false}, {"", false}} {
		if mc := s.holdsMod(&Conn{tun: tunnel.FakeSessionAddr(lo, 10041, rel.name, rel.same)}, ranks); mc.ok ||
			mc.reason != mods.ReasonUnchecked || mc.tell != modNoListTell {
			t.Errorf("a tunnel client of release %q without a list: %+v", rel.name, mc)
		}
	}
	// a mod without a host copy version: nobody holds it, a client that named it neither
	unknown := *ranks
	unknown.Version = ""
	fv.clients[a] = holds(true, "tm_ranks", "")
	for _, c := range []*Conn{direct("127.0.0.1"), direct(b.String()), {tun: tunnel.FakeSessionAddr(lo, 10041, "rel-A", true)}} {
		if mc := s.holdsMod(c, &unknown); mc.ok || mc.reason != mods.ReasonUnbuilt {
			t.Errorf("no host version: %+v", mc)
		}
	}
}

// tunnelled puts c's Blaze connection behind a fake tunnel session of a Start-Client of release (same: this server's).
func tunnelled(ts *tcpServer, c *tcpClient, release string, same bool) {
	ts.s.connsOf(c.id)[0].tun = tunnel.FakeSessionAddr(net.ParseIP("127.0.0.1").To4(), 10041, release, same)
}

// MOD4FIX F1 (the review's check): tm_ranks offered with a known host version, a host with mods and rankgate. A
// trusted direct client (--trust-maps) that names no mods creates a game with it (the trust line); a tunnel client of
// this server's release that names no mods is refused at the join and creates its own game without the mod (the line).
func TestModTunnelWithoutList(t *testing.T) {
	ts, host, _ := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.MapTrust = trustFirst()
		s.TestMod = s.offeredMod("tm_ranks")
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	wantReply(t, "A creates", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod == nil || cg.Mod.ID != "tm_ranks" {
		t.Fatalf("a trusted creator's createGame mod %+v", cg.Mod)
	}
	j := ts.clientFrom("juliet@example.com", untrustedIP)
	tunnelled(ts, j, "rel-A", true)
	wantError(t, "J joins", j.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))), ErrMapFilesMissing)
	if text := j.mapNote(); !strings.Contains(text, "it plays with the mod Test Ranks, and "+modNoListTell+". "+modNoListFix) {
		t.Errorf("the refusal's text %q", text)
	}
	wantReply(t, "J creates", j.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Saturday")))
	if cg := <-host.created; cg.Mod != nil {
		t.Errorf("a tunnel creator without a list: createGame mod %+v", cg.Mod)
	}
	const line = "Your game is created without the mod Test Ranks: " + modNoListTell + ". " + modNoListFix
	if text := j.mapNote(); !strings.HasPrefix(text, line) { // numbered: J saw a line before
		t.Errorf("the line %q", text)
	}
	log := ts.log.String()
	for _, want := range []string{
		"game 1: mod tm_ranks: 2000000001 at 127.0.0.1 is trusted to hold it (--trust-maps)",
		"joinGame: game 1: player 2000000002 refused: the game plays with the mod tm_ranks and its Start-Client's hello names no mods",
		"game 2: created without the mod tm_ranks (--test-mod): its creator's client can't play it: its Start-Client's hello names no mods",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	if n := strings.Count(log, "is trusted to hold it"); n != 1 {
		t.Errorf("the trust line %d times", n)
	}
}

// MOD4FIX F2: a mod the host copy has no build of: custom.mods doesn't list it, a create that picks it gives a game
// without it and the line, and createGame carries no mod.
func TestModUnbuilt(t *testing.T) {
	ts, host, addr := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.MapTrust = MapTrust{All: true}
		unbuilt := *s.offeredMod("tm_rules")
		unbuilt.Version, unbuilt.Variants = "", nil
		s.Mods = []*mods.PlayableMod{s.offeredMod("tm_ranks"), &unbuilt}
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomMods, "")
	if got := ua.event(EventCustomMods); strings.Contains(got, "tm_rules") {
		t.Errorf("custom.mods lists the unbuilt mod: %s", got)
	}
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_rules"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_rules"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod != nil {
		t.Errorf("createGame has the mod %+v", cg.Mod)
	}
	if text := a.mapNote(); text != "Your game is created without the mod Test Rules: this server hasn't built it." {
		t.Errorf("the line %q", text)
	}
	if log := ts.log.String(); !strings.Contains(log, "game 1: created without the mod tm_rules (the creator's pick): "+
		"the host copy (--gms-dir) has no build of it (mod check)") {
		t.Errorf("log:\n%s", log)
	}
	if gameModFor(&mods.PlayableMod{ID: "x", Host: &modc.HostMod{ID: "x"}}, HostedLevel) != nil {
		t.Error("gameModFor gives a mod without a version")
	}
}

// R4: the texts: a refused joiner's (the mod and what to do; the launcher's short variant), a create without the mod
// per reason (not offered, the map, the version, an update).
func TestModTexts(t *testing.T) {
	pm := &mods.PlayableMod{ID: "tm_rules", Title: "Test Rules"}
	ver := modCheck{reason: mods.ReasonVersion, tell: "your game doesn't have it at this server's version"}
	if got := modRefusedText(pm, `"Friday"`, ver); got != `You can't join "Friday": it plays with the mod Test Rules, and your `+
		`game doesn't have it at this server's version. Switch the mod on in the launcher and restart the game.` {
		t.Errorf("refused: %s", got)
	}
	ver.chosen = true
	if got := modRefusedText(pm, `"Friday"`, ver); got != `You can't join "Friday": your game lacks its mod Test Rules. `+
		`Close the game, switch the mod on in the launcher and press Play.` {
		t.Errorf("refused, launcher: %s", got)
	}
	s := &Server{}
	for _, c := range []struct {
		reason string
		mc     modCheck
		want   string
	}{
		{mods.ReasonNotOffered, modCheck{}, "Your game is created without the mod tm_x: this server doesn't offer it."},
		{mods.ReasonMap, modCheck{}, "Your game is created without the mod Test Rules: it isn't playable on Anshavar Pass."},
		{mods.ReasonVersion, modCheck{reason: mods.ReasonVersion, tell: ver.tell}, "Your game is created without the mod " +
			"Test Rules: your game doesn't have it at this server's version. Switch the mod on in the launcher and restart the game."},
		{mods.ReasonRankGate, modCheck{reason: mods.ReasonRankGate, tell: "your game lacks an update it needs"}, "Your game " +
			"is created without the mod Test Rules: your game lacks an update it needs. Start the game again with this " +
			"server's Start-Client.exe, which adds it."},
	} {
		title := "Test Rules"
		if c.reason == mods.ReasonNotOffered {
			title = "tm_x"
		}
		if got := s.modFallbackText(title, c.reason, "MM_Map_v3", c.mc); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.reason, got, c.want)
		}
	}
}

// R3a, R4, R5, R6 (A5): the creator picks tm_rules over the channel (custom.mods lists what its client may play; a pick
// of an id the server doesn't offer is refused): createGame carries the mod with the host copy's version and variant
// Level, the browser's name the mod's prefix after the map's, lobby.state the mod; a joiner without the mod is refused
// with the text, one with it joins; the match's System lines say the mod; the history row keeps it and it rates in
// nothing.
func TestModCustomGame(t *testing.T) {
	ts, host, addr := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.MapTrust = MapTrust{All: true}
		fv.clients[netip.MustParseAddr(trustedIP)] = holds(false, "tm_rules", rulesVersion)
		fv.clients[netip.MustParseAddr(untrustedIP)] = holds(false)
		fv.clients[netip.MustParseAddr("127.0.0.3")] = holds(false, "tm_rules", rulesVersion)
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomMods, "")
	if got := ua.event(EventCustomMods); !strings.Contains(got, `"mods":[{"id":"tm_rules","title":"Test Rules","lines":[`) ||
		strings.Contains(got, "tm_ranks") {
		t.Errorf("custom.mods: %s (tm_ranks needs rankgate, which alpha's game lacks)", got)
	} else if !strings.Contains(got, `"maps":["sm"]`) {
		// MOD7: the maps a custom game here may be played on that the mod allows (tm_rules: every map; this
		// server offers The Dawngate only)
		t.Errorf("custom.mods: %s (want the maps [\"sm\"])", got)
	}
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_nope"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":""}}`)
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_rules"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_rules"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	cg := <-host.created
	if cg.Mod == nil || cg.Mod.ID != "tm_rules" || cg.Mod.Version != rulesVersion || cg.Mod.Level != "SM_Map_v5_mod_tm_rules" ||
		cg.Level != HostedLevel || cg.MapRules == nil || cg.MapRules.Kills != 20 {
		t.Fatalf("createGame level %s mod %+v mapRules %+v", cg.Level, cg.Mod, cg.MapRules)
	}
	game, _ := decode(t, a.note(ComponentGameManager, NotifyGameSetupID)).Sub("GAME")
	if name, _ := game.Str("GNAM"); name != "[Race 20] [Test Rules] Friday" {
		t.Errorf("GNAM %q", name)
	}
	ua.call(CallLobbyEnter, "")
	st := ua.event(EventLobbyState)
	var ls struct {
		Data LobbyState `json:"data"`
	}
	if err := json.Unmarshal([]byte(st), &ls); err != nil || ls.Data.Mod == nil || ls.Data.Mod.ID != "tm_rules" ||
		ls.Data.Mod.Title != "Test Rules" || len(ls.Data.Mod.Lines) == 0 || ls.Data.ModNote != "" {
		t.Errorf("lobby.state: %s (%v)", st, err)
	}
	if ls.Data.Rules == nil || len(ls.Data.Rules.Findings) != 0 {
		t.Errorf("findings with a host that plays the mod: %s", st)
	}
	// a joiner whose game lacks the mod
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	wantError(t, "B joins", b.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))), ErrMapFilesMissing)
	if text := b.mapNote(); text != `You can't join "[Race 20] [Test Rules] Friday": it plays with the mod Test Rules, and your `+
		`game doesn't have it at this server's version. Switch the mod on in the launcher and restart the game.` {
		t.Errorf("the refusal's text %q", text)
	}
	c := ts.clientFrom("charlie@example.com", "127.0.0.3")
	wantReply(t, "C joins", c.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	// the match's lines: the rules', then the mod's
	hg := ts.s.hosted.get(1)
	hg.mu.Lock()
	hg.noteSent = false
	hg.mu.Unlock()
	hg.announceRules()
	log := ts.log.String()
	for _, want := range []string{
		"game 1: the mod tm_rules (\"Test Rules\", the creator's pick) on SM_Map_v5: its creator 2000000001 may play it",
		"joinGame: game 1: player 2000000002 refused: the game plays with the mod tm_rules and its copy has no tm_rules (mod check); error reply 0x0131",
		"joinGame: game 1 plays with the mod tm_rules: player 2000000003 may join",
		`game 1: the mod tm_rules ("Test Rules"): the match host plays it`,
		`game 1: the match's mod: "Mod: Test Rules (Unrated)" to 2 player(s) as a System chat line (line 1 of 1)`,
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	// the history's row and the rating
	hg.mu.Lock()
	m, _ := hg.matchLocked(gmshost.FinishGame{WinnerTeam: 1, DurationMs: 60000, Reason: "guardian"}, time.Now())
	ranked := hg.ranked()
	hg.mu.Unlock()
	if r, err := store.ParseModRecord(m.Mod); err != nil || r != (store.ModRecord{ID: "tm_rules", Title: "Test Rules", Version: rulesVersion}) || ranked {
		t.Errorf("the record's mod %q (%v), ranked %v", m.Mod, err, ranked)
	}
}

// R4 (A5): a pick of a mod the game's map doesn't allow: the game is created without it, the creator's System line and
// lobby.state's modNote say why; the pick is used once.
func TestModCreateWithoutMod(t *testing.T) {
	ts, host, addr := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.MapTrust = MapTrust{All: true}
		s.Mods = append(s.Mods, &mods.PlayableMod{ID: "tm_mm", Title: "Pass Only", Custom: true, Version: rulesVersion,
			Maps: []mods.AllowedMap{{Level: "MM_Map_v3"}}, Host: &modc.HostMod{ID: "tm_mm", Title: "Pass Only"}})
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_mm"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_mm"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod != nil {
		t.Errorf("createGame has the mod %+v", cg.Mod)
	}
	const want = "Your game is created without the mod Pass Only: it isn't playable on The Dawngate."
	if text := a.mapNote(); text != want {
		t.Errorf("the line %q", text)
	}
	a.note(ComponentGameManager, NotifyGameSetupID) // the lobby is announced
	ua.call(CallLobbyEnter, "")
	if st := ua.event(EventLobbyState); !strings.Contains(st, `"modNote":"`+want+`"`) || strings.Contains(st, `"mod":{`) {
		t.Errorf("lobby.state %s", st)
	}
	if log := ts.log.String(); !strings.Contains(log, "game 1: created without the mod tm_mm (the creator's pick): it isn't "+
		"playable on SM_Map_v5 (its maps here: MM_Map_v3) (mod check)") {
		t.Errorf("log:\n%s", log)
	}
	if id, _ := ts.s.takeCreatePick(a.id); id != "" {
		t.Errorf("the pick is still kept: %q", id)
	}
}

// R5 (A3): with a match host whose hello lacks "mods", createGame goes without the mod (the manager's log line), the
// lobby has the finding, and START is refused; a mod that needs rankgate on a host without it is refused the same way.
func TestModOldHostRefusesStart(t *testing.T) {
	for _, c := range []struct {
		name, mod string
		features  []string
		strip     bool
		finding   string
	}{
		{"no mods", "tm_rules", []string{gmshost.FeatureRules, gmshost.FeatureMapRules}, true,
			"This game's match host is an older build that can't play the mod Test Rules."},
		{"no rankgate", "tm_ranks", []string{gmshost.FeatureRules, gmshost.FeatureMapRules, gmshost.FeatureMods}, false,
			"This game's match host lacks the update the mod Test Ranks needs."},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, host, addr := modServer(t, c.features, func(s *Server, fv fakeModVersions) {
				s.TestMod = s.offeredMod(c.mod)
				fv.clients[netip.MustParseAddr(trustedIP)] = holds(true, "tm_rules", rulesVersion, "tm_ranks", ranksVersion)
			})
			g := golden.Load(t)
			a := ts.clientFrom("alpha@example.com", trustedIP)
			wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
			if cg := <-host.created; (cg.Mod == nil) != c.strip {
				t.Errorf("createGame's mod %+v", cg.Mod)
			}
			a.note(ComponentGameManager, NotifyGameSetupID)
			ua := uiConnect(t, addr, a)
			ua.call(CallLobbyEnter, "")
			if st := ua.event(EventLobbyState); !strings.Contains(st, `{"category":"host","message":"`+c.finding+`"}`) {
				t.Errorf("lobby.state lacks the finding: %s", st)
			}
			wantError(t, "A starts", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))),
				ErrInvalidGameStateAction)
			log := ts.log.String()
			strip := `: the mod tm_rules ("Test Rules") left out of createGame: the host's hello lacks "mods"; the game ` +
				`plays without it`
			if strings.Contains(log, strip) != c.strip {
				t.Errorf("log (want the strip line %v):\n%s", c.strip, log)
			}
		})
	}
}

// R3b: --test-mod puts the mod on a practice game too (createGame's mod for a host with the feature).
func TestModPracticeTestMod(t *testing.T) {
	ts, host, _ := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.TestMod = s.offeredMod("tm_rules")
		fv.clients[netip.MustParseAddr(trustedIP)] = holds(false, "tm_rules", rulesVersion)
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "1292", "")))
	cg := <-host.created
	if cg.Mode != gmshost.ModePractice || cg.Mod == nil || cg.Mod.ID != "tm_rules" {
		t.Errorf("createGame mode %s mod %+v", cg.Mode, cg.Mod)
	}
	if log := ts.log.String(); !strings.Contains(log, `game 1: the mod tm_rules ("Test Rules", --test-mod) on SM_Map_v5`) {
		t.Errorf("log:\n%s", log)
	}
}

// MOD4FIX F3a (the review's check): a practice group (not browsable: the rules' findings don't apply) with --test-mod's
// mod on a host without "mods", or without "rankgate" for a mod that needs it: START is refused as in a browsable game.
func TestModPracticeGroupOldHost(t *testing.T) {
	for _, c := range []struct {
		name, mod string
		features  []string
		finding   string
	}{
		{"no mods", "tm_rules", []string{gmshost.FeatureRules, gmshost.FeatureMapRules},
			"This game's match host is an older build that can't play the mod Test Rules."},
		{"no rankgate", "tm_ranks", []string{gmshost.FeatureRules, gmshost.FeatureMapRules, gmshost.FeatureMods},
			"This game's match host lacks the update the mod Test Ranks needs."},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, host, _ := modServer(t, c.features, func(s *Server, fv fakeModVersions) {
				s.TestMod = s.offeredMod(c.mod)
				fv.clients[netip.MustParseAddr(trustedIP)] = holds(true, "tm_rules", rulesVersion, "tm_ranks", ranksVersion)
			})
			g := golden.Load(t)
			a := ts.clientFrom("alpha@example.com", trustedIP)
			wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, practiceGroupRequest(t, g)))
			if cg := <-host.created; cg.Descriptors != 0x412 {
				t.Fatalf("createGame %+v", cg)
			}
			a.note(ComponentGameManager, NotifyGameSetupID)
			wantError(t, "A starts", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))),
				ErrInvalidGameStateAction)
			if log := ts.log.String(); !strings.Contains(log, "advanceGameState IN_GAME refused: the rules' findings (") ||
				!strings.Contains(log, c.finding) {
				t.Errorf("log lacks the refusal with %q:\n%s", c.finding, log)
			}
		})
	}
}

// MOD4FIX F3b (the review's check): the rejoin of a game that isn't a custom one (a --test-mod practice game) checks
// the mod too: a client that can't play it gets ErrMapFilesMissing and the line.
func TestModRejoinChecksMod(t *testing.T) {
	ts, host, _ := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.TestMod = s.offeredMod("tm_rules")
		fv.clients[netip.MustParseAddr(trustedIP)] = holds(false, "tm_rules", rulesVersion)
		fv.clients[netip.MustParseAddr(untrustedIP)] = holds(false)
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "1292", "")))
	if cg := <-host.created; cg.Mod == nil {
		t.Fatalf("createGame mod %+v", cg.Mod)
	}
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	wantError(t, "B rejoins", b.gm(CmdGameManagerJoinGame, tdf.NewWriter().Int("GID", 1).Int("TIDX", 0).Bytes()), ErrMapFilesMissing)
	if text := b.mapNote(); !strings.Contains(text, "it plays with the mod Test Rules") {
		t.Errorf("the refusal's text %q", text)
	}
	if log := ts.log.String(); !strings.Contains(log, "joinGame: game 1: player 2000000002 refused: the game plays with "+
		"the mod tm_rules and its copy has no tm_rules (mod check)") {
		t.Errorf("log:\n%s", log)
	}
}

// R6: the mod's System lines (one record each from ModNoteID, numbered when repeated), the Discord title, the lobby's
// rules from the mod over the map's.
func TestModWords(t *testing.T) {
	_, offered := testMods(t)
	rl := offered[1]
	// MODTEXT: one line, the title (with " (Unrated)" for a ranked game that doesn't rate), none of the mod's
	// description or DescribeMod's lines (the lobby keeps those)
	if len(rl.Lines) < 2 {
		t.Fatalf("the fixture's lobby lines %q", rl.Lines)
	}
	if lines := modNoteLinesOf(rl, true, true, false); len(lines) != 1 || lines[0] != "Mod: Test Rules (Unrated)" {
		t.Errorf("an unrated game: %q", lines)
	}
	if lines := modNoteLinesOf(rl, true, true, true); len(lines) != 1 || lines[0] != "Mod: Test Rules" {
		t.Errorf("a rated game: %q", lines)
	}
	if lines := modNoteLinesOf(rl, true, false, false); len(lines) != 1 || lines[0] != "Mod: Test Rules" {
		t.Errorf("a game that never rates: %q", lines)
	}
	if got := modNoteLinesOf(rl, false, true, false); len(got) != 1 || !strings.Contains(got[0], "isn't played") {
		t.Errorf("an old host: %q", got)
	}
	if modNoteLinesOf(nil, true, true, true) != nil || ModNoteID+ModNoteMaxLines > NoticeFirstID || ModNoteID <= PauseNoteID+PauseNoteIDs-1 {
		t.Error("the ids")
	}
	w := tdf.NewWriter()
	writeClientMessage(w, ModNoteMessage(2, "x"))
	if !strings.Contains(string(w.Bytes()), "122") {
		t.Errorf("record id: %q", w.Bytes())
	}
	notes, msgs := numberNotes(nil, []string{"a", "b"}, ModNoteMessage, nil)
	notes, msgs = numberNotes(notes, []string{"a", "c"}, ModNoteMessage, msgs)
	if len(msgs) != 4 || notes[0].repeats != 1 || notes[1].text != "c" {
		t.Errorf("numbering %+v", notes)
	}
	r := matchResult{Kind: kindCustom, WinnerTeam: 1, Reason: "guardian", Duration: time.Minute, Mod: "Test *Rules*"}
	if m := resultMessage(r, true, nil); m.Embeds[0].Title != `Custom game with Test \*Rules\*: Team 1 wins` {
		t.Errorf("title %q", m.Embeds[0].Title)
	}
	mr, _ := playedRules(HostedLevel, rl)
	if mr.Kills != 20 || !mr.Tuned || mr.Prefix() != "[Race 20] " {
		t.Errorf("the rules %+v", mr)
	}
	if mr, _ := playedRules(HostedLevel, nil); !mr.IsZero() {
		t.Errorf("no mod: %+v", mr)
	}
	if modPrefix(rl) != "[Test Rules] " || lobbyMod(nil) != nil {
		t.Error("prefix")
	}
}

// The host copy's manifest as the first wiring point reads it (mods.HostModsOf over a made-up copy whose
// game\DG_Mods.txt modc's own writer wrote): a custom game with tm_rules sends createGame.mod with the manifest's
// version and the variant Level of its map.
func TestModHostManifest(t *testing.T) {
	v := strings.Repeat("d4", 32)
	copy := t.TempDir()
	if err := modc.WriteManifest(copy, []modc.Installed{{ID: "tm_rules", Version: v, Title: "Test Rules",
		Levels: []modc.LevelVariant{{Base: HostedLevel, Variant: "SM_Map_v5_mod_tm_rules",
			LevelID: LevelAssetID("SM_Map_v5_mod_tm_rules"), Scope: modc.ScopeMod}}}}); err != nil {
		t.Fatal(err)
	}
	host, ok, err := mods.HostModsOf(copy)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	offered, _ := mods.Offer(filepath.Join("..", "..", "testdata", "mods"), []mods.Level{{Name: HostedLevel, Tag: "sm"}},
		host, mods.Selection{All: true})
	ts, h, _ := rulesHostServer(t, modFeatures, func(s *Server) {
		s.Mods, s.ModVersions, s.MapTrust = offered, fakeModVersions{host: host}, MapTrust{All: true}
		s.TestMod = s.offeredMod("tm_rules")
	})
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	cg := <-h.created
	if cg.Mod == nil || cg.Mod.Version != v || cg.Mod.Level != "SM_Map_v5_mod_tm_rules" || cg.Level != HostedLevel {
		t.Errorf("createGame level %s mod %+v", cg.Level, cg.Mod)
	}
}

// MOD7: custom.mods' maps are the offered maps (customLevelOffered) the mod allows, by tag, in PlayableLevels' order;
// [] when none, never null (the dialog greys every row then).
func TestCustomModMaps(t *testing.T) {
	s := &Server{CustomLevels: []string{"MM_Map_v3"}}
	both := &mods.PlayableMod{ID: "a", Maps: []mods.AllowedMap{{Level: "MM_Map_v3"}, {Level: HostedLevel}}}
	mmOnly := &mods.PlayableMod{ID: "b", Maps: []mods.AllowedMap{{Level: "mm_map_v3"}}}
	none := &mods.PlayableMod{ID: "c", Maps: []mods.AllowedMap{{Level: "CM_Elsewhere"}}}
	for _, c := range []struct {
		pm   *mods.PlayableMod
		want string
	}{{both, `["sm","mm"]`}, {mmOnly, `["mm"]`}, {none, `[]`}} {
		b, _ := json.Marshal(s.customModMaps(c.pm))
		if string(b) != c.want {
			t.Errorf("%s: maps %s, want %s", c.pm.ID, b, c.want)
		}
	}
	// a server that doesn't offer MM: only The Dawngate is left
	s2 := &Server{}
	if b, _ := json.Marshal(s2.customModMaps(both)); string(b) != `["sm"]` {
		t.Errorf("without --custom-maps: %s", b)
	}
	b, _ := json.Marshal(CustomModsState{Mods: []CustomMod{{LobbyMod: LobbyMod{ID: "a", Title: "A", Lines: []string{}}, Maps: []string{"sm"}}}})
	if string(b) != `{"mods":[{"id":"a","title":"A","lines":[],"maps":["sm"]}]}` {
		t.Errorf("custom.mods' data: %s", b)
	}
}
