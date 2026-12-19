package blaze

import (
	"encoding/hex"
	"net"
	"strings"
	"testing"

	"dawngate/server/internal/golden"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/tunnel"
)

// MOD6 (R5): the session hello's mod list in MOD4's guard. These tests run the guard with the server's real reading
// of a hello (mods.FromHello, what dgserver's modSources.ClientMods is) on fake tunnel sessions whose Start-Client
// named its copy's mods (tunnel.FakeSessionModsAddr: a version 7 hello) or named none (an older hello).

// helloVersions is the server's ModVersions with the test mods' host builds and each client's hello as dgserver reads
// it (mods.FromHello).
type helloVersions struct{ fakeModVersions }

func (h helloVersions) ClientMods(c mods.ClientRef) mods.ClientMods { return mods.FromHello(c.Tunnel) }

// helloMods is a version 7 hello's list: id, version (hex) pairs.
func helloMods(t *testing.T, kv ...string) []tunnel.InstalledMod {
	t.Helper()
	out := []tunnel.InstalledMod{}
	for i := 0; i+1 < len(kv); i += 2 {
		b, err := hex.DecodeString(kv[i+1])
		if err != nil || len(b) != 32 {
			t.Fatalf("version %q", kv[i+1])
		}
		m := tunnel.InstalledMod{ID: kv[i]}
		copy(m.Version[:], b)
		out = append(out, m)
	}
	return out
}

// helloServer is a custom-host server whose custom games all play tm_rules (--test-mod), reading the clients' hellos.
func helloServer(t *testing.T) (*tcpServer, *customHost) { return helloServerWith(t, "tm_rules") }

// helloServerWith is helloServer with the test mod id.
func helloServerWith(t *testing.T, id string) (*tcpServer, *customHost) {
	t.Helper()
	ts, host, _ := modServer(t, modFeatures, func(s *Server, fv fakeModVersions) {
		s.ModVersions = helloVersions{fv}
		s.TestMod = s.offeredMod(id)
	})
	return ts, host
}

// withHello puts c's Blaze connection behind a fake tunnel session of this server's release whose hello named mods
// (nil: an older hello that names none) and no rankgate.
func withHello(ts *tcpServer, c *tcpClient, ms []tunnel.InstalledMod) {
	withHelloGate(ts, c, ms, false)
}

// withHelloGate is withHello with the hello's rankgate flag (the copy's exe has the patch).
func withHelloGate(ts *tcpServer, c *tcpClient, ms []tunnel.InstalledMod, gate bool) {
	lo := net.ParseIP("127.0.0.1").To4()
	if ms == nil {
		ts.s.connsOf(c.id)[0].tun = tunnel.FakeSessionAddr(lo, 10041, "rel-A", true)
		return
	}
	ts.s.connsOf(c.id)[0].tun = tunnel.FakeSessionModsAddr(lo, 10041, "rel-A", true, ms, gate)
}

// TestHelloModsPass: a tunnel client whose hello names tm_rules at the host copy's version creates a game with it
// (createGame carries the mod), and a second such client joins it.
func TestHelloModsPass(t *testing.T) {
	ts, host := helloServer(t)
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", untrustedIP)
	withHello(ts, a, helloMods(t, "tm_rules", rulesVersion))
	wantReply(t, "A creates", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod == nil || cg.Mod.ID != "tm_rules" || cg.Mod.Version != rulesVersion {
		t.Fatalf("createGame mod %+v", cg.Mod)
	}
	j := ts.clientFrom("juliet@example.com", untrustedIP)
	withHello(ts, j, helloMods(t, "tm_ranks", ranksVersion, "tm_rules", rulesVersion))
	wantReply(t, "J joins", j.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))))
	if log := ts.log.String(); strings.Contains(log, "refused") {
		t.Errorf("a refusal in the log:\n%s", log)
	}
}

// helloRefused runs a game with tm_rules created by a client whose hello names it, then a joiner with hello ms: the
// join is refused with the text tell, and the joiner's own create gives a game without the mod and the line.
func helloRefused(t *testing.T, ms []tunnel.InstalledMod, tell, logWhy string) {
	t.Helper()
	ts, host := helloServer(t)
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", untrustedIP)
	withHello(ts, a, helloMods(t, "tm_rules", rulesVersion))
	wantReply(t, "A creates", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod == nil {
		t.Fatal("the creator's game has no mod")
	}
	j := ts.clientFrom("juliet@example.com", untrustedIP)
	withHello(ts, j, ms)
	wantError(t, "J joins", j.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))), ErrMapFilesMissing)
	if text := j.mapNote(); !strings.Contains(text, "it plays with the mod Test Rules, and "+tell+".") {
		t.Errorf("the join's text %q", text)
	}
	wantReply(t, "J creates", j.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Saturday")))
	if cg := <-host.created; cg.Mod != nil {
		t.Errorf("a refused creator's createGame mod %+v", cg.Mod)
	}
	if text := j.mapNote(); !strings.Contains(text, "Your game is created without the mod Test Rules: "+tell+".") {
		t.Errorf("the create's line %q", text)
	}
	if log := ts.log.String(); !strings.Contains(log, "joinGame: game 1: player 2000000002 refused: the game plays with the "+
		"mod tm_rules and "+logWhy) {
		t.Errorf("the log lacks the refusal (%s):\n%s", logWhy, log)
	}
}

// TestHelloModsOtherVersion: a hello naming tm_rules at another version is refused at the join and at its create.
func TestHelloModsOtherVersion(t *testing.T) {
	helloRefused(t, helloMods(t, "tm_rules", strings.Repeat("0f", 32)), "your game doesn't have it at this server's version",
		"its copy's tm_rules is 0f0f0f0f, not the server's a1a1a1a1")
}

// TestHelloModsSwitchedOff: the player switched tm_rules off in the launcher, so the copy's manifest, and the hello,
// names it no more (another mod, or none): refused with its text.
func TestHelloModsSwitchedOff(t *testing.T) {
	helloRefused(t, helloMods(t, "tm_ranks", ranksVersion), "your game doesn't have it at this server's version",
		"its copy has no tm_rules")
	helloRefused(t, helloMods(t), "your game doesn't have it at this server's version", "its copy has no tm_rules")
}

// TestHelloModsOldHello: a Start-Client of an earlier release names no list (a hello before version 7): refused, the
// text says its game didn't report its mods for this session (MOD4FIX's rule). MOD6FIX: the text is true for a front
// that had no game copy at hand as well (the server can't tell the two apart), so it never tells the player to update.
func TestHelloModsOldHello(t *testing.T) {
	helloRefused(t, nil, modNoListTell, "its Start-Client's hello names no mods")
	if modNoListTell != "your game didn't report its mods for this session" ||
		modNoListFix != "Start the game again with this server's Start-Client.exe." {
		t.Errorf("the text: %q. %q", modNoListTell, modNoListFix)
	}
	if text := strings.ToLower(modNoListTell + " " + modNoListFix); strings.Contains(text, "update") {
		t.Errorf("the text tells the player to update: %q", text)
	}
}

// TestHelloModsRankGate: a client whose hello says its exe lacks the rankgate patch (setup.CopyHasRankGate false) is
// refused for tm_ranks, which needs it, with the "update" text, at the join and at its own create, while a client with
// the patch joins; the same client without the patch plays tm_rules (no levelling block: TestHelloModsPass).
func TestHelloModsRankGate(t *testing.T) {
	ts, host := helloServerWith(t, "tm_ranks")
	g := golden.Load(t)
	both := helloMods(t, "tm_ranks", ranksVersion, "tm_rules", rulesVersion)
	a := ts.clientFrom("alpha@example.com", untrustedIP)
	withHelloGate(ts, a, both, true)
	wantReply(t, "A creates", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	if cg := <-host.created; cg.Mod == nil || cg.Mod.ID != "tm_ranks" {
		t.Fatalf("createGame mod %+v", cg.Mod)
	}
	j := ts.clientFrom("juliet@example.com", untrustedIP)
	withHelloGate(ts, j, both, false)
	wantError(t, "J joins", j.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))), ErrMapFilesMissing)
	if text := j.mapNote(); !strings.Contains(text, "it plays with the mod Test Ranks, and your game lacks an update it needs.") {
		t.Errorf("the join's text %q", text)
	}
	wantReply(t, "J creates", j.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Saturday")))
	if cg := <-host.created; cg.Mod != nil {
		t.Errorf("a creator without rankgate: createGame mod %+v", cg.Mod)
	}
	if text := j.mapNote(); !strings.Contains(text, "Your game is created without the mod Test Ranks: your game lacks an update it needs.") {
		t.Errorf("the create's line %q", text)
	}

	ts2, host2 := helloServerWith(t, "tm_rules")
	r := ts2.clientFrom("romeo@example.com", untrustedIP)
	withHelloGate(ts2, r, both, false)
	wantReply(t, "R creates", r.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Sunday")))
	if cg := <-host2.created; cg.Mod == nil || cg.Mod.ID != "tm_rules" {
		t.Errorf("tm_rules without rankgate: createGame mod %+v", cg.Mod)
	}
}
