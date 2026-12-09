package blaze

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
)

// SKINHOSTM: a host machine's skins in the guard (skinguard.go hostLacks). The fixtures' skins are the content
// fixture's (nothing private).

func hexOf(v [32]byte) string { return hex.EncodeToString(v[:]) }

// hostMachineServer is a server with host machines (no local hosts) and the guard's versions; regions eu (home) with
// the machines' regions (nil: regions off).
func hostMachineServer(t *testing.T, regions map[string]string, machines ...string) (*Server, *lockedBuf) {
	t.Helper()
	f := newSkinOwnFixture(t)
	buf := &lockedBuf{}
	s := &Server{Content: f.s.Content, SkinVersions: guardVersions(), SkinTrust: MapTrust{All: true}, Log: logging.New(buf)}
	m := gmshost.NewManager(gmshost.Config{Log: s.Log})
	if err := m.Listen("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	for i, name := range machines {
		host := func(env gmshost.Env, p *gmshost.FakeProcess) {
			gmshost.PlayHost(env, p, func(h *gmshost.HostConn, cg gmshost.CreateGame) error {
				_, err := h.Recv(10 * time.Second)
				return err
			})
		}
		m.AddTestMachine(name, &gmshost.FakeLauncher{Run: host}, gmshost.NewPool(21042+10*i, 21043+10*i), "192.168.1.30")
	}
	if regions != nil {
		m.SetRegions("eu", regions)
	}
	s.Hosts = m
	return s, buf
}

func bothSkins() []*hostedPlayer {
	return []*hostedPlayer{{p: Player{ID: 2000000001, Name: "alpha"}, conn: guardConn(gEmber, gAsh)}}
}

func held(skins ...[2]string) []gmshost.OfferedSkin {
	var out []gmshost.OfferedSkin
	for _, k := range skins {
		out = append(out, gmshost.OfferedSkin{Name: k[0], Version: k[1]})
	}
	return out
}

// Before the placement (createGame's lists): a game wanted in na may run on na1, so a skin enters the lists only when
// na1 holds it in the server's version: all, some, none, another version; a game wanted at home doesn't count na1; a
// changed set at a new registration counts from the next game.
func TestSkinHostMachineLists(t *testing.T) {
	ember, ash := [2]string{"fixture_ember", hexOf(vEmber)}, [2]string{"fixture_ash", hexOf(vAsh)}
	emberOther := [2]string{"fixture_ember", hexOf(vEmberOther)}
	for i, c := range []struct {
		name, want string
		held       []gmshost.OfferedSkin
		lacking    []string
		line       string
	}{
		{"all", "na", held(ember, ash), nil, ""},
		{"some", "na", held(ember), []string{"fixture_ash"}, `withheld from everyone in it: it may run on the host machine na1, ` +
			`and its copy has no fixture_ash (its registration names fixture_ember ` + gEmber.Short() + `)`},
		{"none", "na", nil, []string{"fixture_ash", "fixture_ember"}, `fixture_ember ("Ember Fixture") withheld from everyone in it: ` +
			`it may run on the host machine na1, and its copy has no fixture_ember (its registration names none)`},
		{"another version", "na", held(emberOther, ash), []string{"fixture_ember"}, `it may run on the host machine na1, and its copy's ` +
			`fixture_ember is ` + gEmberOther.Short() + `, not this server's version ` + gEmber.Short() + ``},
		{"wanted at home", "eu", nil, nil, ""},
		{"wanted nowhere (home)", "", nil, nil, ""},
	} {
		s, buf := hostMachineServer(t, map[string]string{"na1": "na"}, "na1")
		s.Hosts.SetMachineSkins("na1", c.held)
		hg := &hostedGame{game: Game{ID: int64(10 + i)}, want: c.want}
		lacking := s.gameSkinGuard(hg, bothSkins(), nil).all
		if len(lacking) != len(c.lacking) {
			t.Errorf("%s: lacking %v, want %v", c.name, lacking, c.lacking)
		}
		for _, n := range c.lacking {
			if !lacking[n] {
				t.Errorf("%s: %s not withheld (%v)", c.name, n, lacking)
			}
		}
		if c.line != "" && !strings.Contains(buf.String(), c.line) {
			t.Errorf("%s: no line %q:\n%s", c.name, c.line, buf.String())
		}
		if c.line == "" && strings.Contains(buf.String(), "on the host machine") {
			t.Errorf("%s: a line:\n%s", c.name, buf.String())
		}
		// once per game: the lists built again log nothing new
		before := buf.String()
		s.gameSkinGuard(hg, bothSkins(), nil)
		if buf.String() != before {
			t.Errorf("%s: logged twice:\n%s", c.name, buf.String())
		}
	}

	// a new registration with another set counts from the next game
	s, _ := hostMachineServer(t, map[string]string{"na1": "na"}, "na1")
	s.Hosts.SetMachineSkins("na1", held(ember))
	if l := s.gameSkinGuard(&hostedGame{game: Game{ID: 20}, want: "na"}, bothSkins(), nil).all; !l["fixture_ash"] {
		t.Errorf("first set: %v", l)
	}
	s.Hosts.SetMachineSkins("na1", held(ember, ash))
	if l := s.gameSkinGuard(&hostedGame{game: Game{ID: 21}, want: "na"}, bothSkins(), nil).all; len(l) != 0 {
		t.Errorf("second set: %v", l)
	}

	// the clients' rule still holds beside the machine's: na1 holds both, the client lacks ash
	s.Hosts.SetMachineSkins("na1", held(ember, ash))
	l := s.gameSkinGuard(&hostedGame{game: Game{ID: 22}, want: "na"},
		[]*hostedPlayer{{p: Player{ID: 2000000002, Name: "bravo"}, conn: guardConn(gEmber)}}, nil).all
	if len(l) != 1 || !l["fixture_ash"] {
		t.Errorf("a client without ash: %v", l)
	}
}

// The fallback: before the placement a game may still land on any machine StartIn could pick (and a fallback lands at
// home), so with regions off (every machine a candidate) a skin must be held by every machine; the reasons of each
// machine that lacks it are named.
func TestSkinHostMachineEveryCandidate(t *testing.T) {
	s, buf := hostMachineServer(t, nil, "hostA", "hostB")
	s.Hosts.SetMachineSkins("hostA", held([2]string{"fixture_ember", hexOf(vEmber)}, [2]string{"fixture_ash", hexOf(vAsh)}))
	s.Hosts.SetMachineSkins("hostB", held([2]string{"fixture_ember", hexOf(vEmber)}))
	l := s.gameSkinGuard(&hostedGame{game: Game{ID: 30}}, bothSkins(), nil).all
	if len(l) != 1 || !l["fixture_ash"] {
		t.Errorf("lacking %v", l)
	}
	if !strings.Contains(buf.String(), "fixture_ash (\"") || !strings.Contains(buf.String(), "the host machine hostB, and its copy has no fixture_ash") ||
		strings.Contains(buf.String(), "the host machine hostA") {
		t.Errorf("the log:\n%s", buf.String())
	}
	// regions on: a game wanted in na may land on na1 (tried first) or at home (the fallback: eu's machines, here hostA)
	s2, buf2 := hostMachineServer(t, map[string]string{"na1": "na", "hostA": "eu"}, "na1", "hostA")
	s2.Hosts.SetMachineSkins("na1", held([2]string{"fixture_ember", hexOf(vEmber)}, [2]string{"fixture_ash", hexOf(vAsh)}))
	s2.Hosts.SetMachineSkins("hostA", held([2]string{"fixture_ash", hexOf(vAsh)}))
	l = s2.gameSkinGuard(&hostedGame{game: Game{ID: 31}, want: "na"}, bothSkins(), nil).all
	if len(l) != 1 || !l["fixture_ember"] || !strings.Contains(buf2.String(), "the host machine hostA, and its copy has no fixture_ember") {
		t.Errorf("na with a home machine: %v\n%s", l, buf2.String())
	}
}

// After the placement (a custom game's lobby and start): only the machine its host runs on counts.
func TestSkinHostMachinePlaced(t *testing.T) {
	s, buf := hostMachineServer(t, map[string]string{"na1": "na"}, "na1")
	s.Hosts.SetMachineSkins("na1", held([2]string{"fixture_ember", hexOf(vEmber)}))
	mt, err := s.Hosts.StartIn(gmshost.CreateGame{GameID: 40, Level: "SM_Map_v5", Mode: gmshost.ModeCustom}, gmshost.Events{},
		gmshost.Want{Region: "na"})
	if err != nil {
		t.Fatal(err)
	}
	if site, _, _, _ := mt.Placement(); site != "na1" {
		t.Fatalf("placed on %s", site)
	}
	l := s.gameSkinGuard(&hostedGame{game: Game{ID: 40}, want: "na"}, bothSkins(), mt).all
	if len(l) != 1 || !l["fixture_ash"] || !strings.Contains(buf.String(),
		"withheld from everyone in it: its match host runs on the host machine na1, and its copy has no fixture_ash") {
		t.Errorf("lacking %v\n%s", l, buf.String())
	}
}

// The main server's own hosts are unchanged: a game that can only run here offers what its clients hold, and the
// createGame's Skins name every custom skin with the server's version (gameSkins) for the host manager's safety net.
func TestSkinHostMachineLocalUnchanged(t *testing.T) {
	ts, _, _ := guardServer(t, nil)
	if l := ts.s.hostLacks(nil, "", ts.s.customSkins()); len(l) != 0 {
		t.Errorf("only local hosts: %v", l)
	}
	if l := (&Server{}).hostLacks(nil, "", ts.s.customSkins()); len(l) != 0 {
		t.Errorf("no hosts: %v", l)
	}
	ks := ts.s.gameSkins()
	if len(ks) != 2 {
		t.Fatalf("gameSkins %v", ks)
	}
	for _, k := range ks {
		v := guardVersions()[k.Name]
		if k.Version != hexOf(v) || !strings.EqualFold(k.Asset, k.Name+".Noun") {
			t.Errorf("gameSkins: %+v", k)
		}
	}
	none := &Server{Content: ts.s.Content}
	for _, k := range none.gameSkins() {
		if k.Version != "" {
			t.Errorf("no record: %+v", k)
		}
	}
}
