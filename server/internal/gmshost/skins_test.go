package gmshost

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/skinset"
)

// SKINHOSTM: a host machine's custom skins (skins.go). The fixtures' skins are the content fixture's (nothing private).

var (
	verEmber = strings.Repeat("1e", 32)
	verAsh   = strings.Repeat("2a", 32)
	verOther = strings.Repeat("3c", 32)
)

func serverSkins() []OfferedSkin {
	return []OfferedSkin{{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_ash", Version: verAsh}}
}

// OfferSkins: the record's skins in its order, lower case; a bad one, a name twice and one past the bound left out.
func TestOfferSkins(t *testing.T) {
	set := skinset.Set{Skins: []skinset.Skin{{Name: "fixture_ember", Version: verEmber}, {Name: "Fixture_Ash", Version: strings.ToUpper(verAsh)},
		{Name: "fixture_ember", Version: verOther}, {Name: "bad name", Version: verOther}, {Name: "fixture_x", Version: "12"}}}
	got, notes := OfferSkins(set)
	want := []OfferedSkin{{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_ash", Version: verAsh}}
	if !reflect.DeepEqual(got, want) || len(notes) != 3 {
		t.Errorf("OfferSkins = %v, notes %q", got, notes)
	}
	var many skinset.Set
	for i := 0; i < MaxOfferedSkins+2; i++ {
		many.Skins = append(many.Skins, skinset.Skin{Name: fmt.Sprintf("skin_%03d", i), Version: verEmber})
	}
	got, notes = OfferSkins(many)
	if len(got) != MaxOfferedSkins || len(notes) != 2 || !strings.Contains(notes[0], "over the 128 skins") {
		t.Errorf("too many: %d named, notes %q", len(got), notes)
	}
	if got, notes := OfferSkins(skinset.Set{}); got != nil || notes != nil {
		t.Errorf("an empty record: %v %v", got, notes)
	}
}

// The registration's rule: present and absent pass; too many, a bad name, upper case, a bad version, a name twice refuse.
func TestCheckOfferedSkins(t *testing.T) {
	if err := checkOfferedSkins(serverSkins()); err != nil {
		t.Errorf("good: %v", err)
	}
	if err := checkOfferedSkins(nil); err != nil {
		t.Errorf("absent: %v", err)
	}
	long := "a" + strings.Repeat("b", skinlimit.NameLen-1) // SKINSEC's name bound
	if err := checkOfferedSkins([]OfferedSkin{{Name: long, Version: verEmber}}); err != nil {
		t.Errorf("a name of %d characters: %v", len(long), err)
	}
	if MaxOfferedSkins < skinlimit.ServerSkins {
		t.Errorf("MaxOfferedSkins %d below a server's list %d", MaxOfferedSkins, skinlimit.ServerSkins)
	}
	var many []OfferedSkin
	for i := 0; i <= MaxOfferedSkins; i++ {
		many = append(many, OfferedSkin{Name: fmt.Sprintf("skin_%03d", i), Version: verEmber})
	}
	for what, bad := range map[string][]OfferedSkin{
		"too many":    many,
		"bad name":    {{Name: "../x", Version: verEmber}},
		"long name":   {{Name: "a" + strings.Repeat("b", skinlimit.NameLen), Version: verEmber}},
		"upper case":  {{Name: "Fixture_Ember", Version: verEmber}},
		"bad version": {{Name: "fixture_ember", Version: "abc"}},
		"twice":       {{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_ember", Version: verAsh}},
	} {
		if err := checkOfferedSkins(bad); err == nil {
			t.Errorf("%s: no error", what)
		}
		if err := checkLinkOffer(AgentAuth{Skins: bad}, ""); err == nil {
			t.Errorf("%s: the offer passes", what)
		}
	}
}

// MachineLacks: held, missing, another version, no server version.
func TestMachineLacks(t *testing.T) {
	held := map[string]string{"fixture_ember": verEmber, "fixture_ash": verOther}
	for _, c := range []struct{ skin, version, want string }{
		{"fixture_ember", verEmber, ""},
		{"fixture_ash", verAsh, "its copy's fixture_ash is 3c3c3c3c3c3c3c3c, not this server's version 2a2a2a2a2a2a2a2a"},
		{"fixture_x", verAsh, "its copy has no fixture_x (its registration names fixture_ash 3c3c3c3c3c3c3c3c, fixture_ember 1e1e1e1e1e1e1e1e)"},
		{"fixture_ember", "", "this server knows no version of fixture_ember (no record in its own host copy), so no host machine's copy is vouched for"},
	} {
		if got := MachineLacks(held, c.skin, c.version); got != c.want {
			t.Errorf("MachineLacks(%s)\n got %q\nwant %q", c.skin, got, c.want)
		}
	}
	if got := MachineLacks(nil, "fixture_ember", verEmber); got != "its copy has no fixture_ember (its registration names none)" {
		t.Errorf("none: %q", got)
	}
}

// The registration over the TLS link: the agent names its copy's skins, the main server keeps them per machine and
// logs them against its own (held, another version with both versions), the agent logs the same from its side; a
// new registration with another set replaces them; an agent that names none holds none.
func TestLinkSkins(t *testing.T) {
	lm := newLinkMain(t, nil, nil)
	lm.m.SetServerSkins(serverSkins())
	var mu sync.Mutex
	report := []OfferedSkin{{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_ash", Version: verOther}}
	skins := func(a *Agent) {
		a.Link.Skins = func() []OfferedSkin {
			mu.Lock()
			defer mu.Unlock()
			return append([]OfferedSkin(nil), report...)
		}
	}
	ta := linkAgent(t, lm, "na1", keyNA, linkVersion, &FakeLauncher{Run: fullMatch}, skins)
	waitSite(t, lm.m, "na1", true)
	if got := lm.m.MachineSkins("na1"); !reflect.DeepEqual(got, map[string]string{"fixture_ember": verEmber, "fixture_ash": verOther}) {
		t.Errorf("MachineSkins = %v", got)
	}
	waitLog(t, ta.log, "this host copy's custom skins")
	hasAll(t, "server", lm.log.String(), "1 maps, 2 custom skins",
		`host machine "na1": its host copy's custom skins: holds fixture_ember in this server's version; lacks none; `+
			`another version: fixture_ash (the machine's 3c3c3c3c3c3c3c3c, this server's 2a2a2a2a2a2a2a2a) (the same skin in another `+
			`version: other game files or another build: copy the main server's skins folder again and set up again); a game `+
			`that may run there offers only the skins it holds in this server's version`)
	hasAll(t, "agent", ta.log.String(),
		`this host copy's custom skins: fixture_ash 3c3c3c3c3c3c3c3c, fixture_ember 1e1e1e1e1e1e1e1e; against the main `+
			`server's: holds fixture_ember in the main server's version; lacks none; another version: fixture_ash (this copy's `+
			`3c3c3c3c3c3c3c3c, the main server's 2a2a2a2a2a2a2a2a)`)

	// a restart with another set: the next registration replaces the record
	ta.stop()
	waitSite(t, lm.m, "na1", false)
	mu.Lock()
	report = []OfferedSkin{{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_extra", Version: verOther}}
	mu.Unlock()
	linkAgent(t, lm, "na1", keyNA, linkVersion, &FakeLauncher{Run: fullMatch}, skins)
	waitSite(t, lm.m, "na1", true)
	if got := lm.m.MachineSkins("na1"); !reflect.DeepEqual(got, map[string]string{"fixture_ember": verEmber, "fixture_extra": verOther}) {
		t.Errorf("after the second registration: %v", got)
	}
	waitLog(t, lm.log, "lacks fixture_ash; another version: none; besides: fixture_extra")

	// an agent that names none (nil: an agent before SKINHOSTM, a copy without a record) holds none
	na2 := linkAgent(t, lm, "na2", keyNA2, linkVersion, &FakeLauncher{Run: fullMatch}, nil)
	waitSite(t, lm.m, "na2", true)
	if got := lm.m.MachineSkins("na2"); len(got) != 0 {
		t.Errorf("na2 holds %v", got)
	}
	waitLog(t, lm.log, `host machine "na2": its host copy's custom skins: holds none in this server's version; lacks `+
		`fixture_ember, fixture_ash; another version: none`)
	if !strings.Contains(na2.log.String(), "this host copy's custom skins") {
		// the agent still logs the main server's set against its own empty one
		t.Errorf("na2's log:\n%s", na2.log.String())
	}
}

// DescribeOwnSkins without a main server's list (a main server before SKINHOSTM, or one that offers none).
func TestDescribeOwnSkins(t *testing.T) {
	got := DescribeOwnSkins([]OfferedSkin{{Name: "fixture_ember", Version: verEmber}}, nil)
	if got != "this host copy's custom skins: fixture_ember 1e1e1e1e1e1e1e1e; the main server offers none (or names none)" {
		t.Errorf("got %q", got)
	}
}

// skinHost is a fake host that hands each createGame and startGame it gets to got.
func skinHost(got chan<- Message) func(env Env, p *FakeProcess) {
	return func(env Env, p *FakeProcess) {
		PlayHost(env, p, func(h *HostConn, cg CreateGame) error {
			got <- cg
			for {
				msg, err := h.Recv(10 * time.Second)
				if err != nil {
					return nil
				}
				switch msg.(type) {
				case StartGame, UpdateRoster:
					got <- msg
				case AbortGame:
					return nil
				}
			}
		})
	}
}

func skinGame() CreateGame {
	return CreateGame{GameID: 9, Level: "SM_Map_v5", Mode: ModePractice, ShaperSelect: true,
		Roster: []RosterEntry{{User: 2000000001, Name: "alpha", Index: 0, Team: 1,
			Skins:      map[string][]string{"Shadow_Default.Noun": {"fixture_ember.Noun", "Fixture_Ash.Noun", "Shadow_Other.Noun"}},
			SavedSkins: map[string]string{"Shadow_Default.Noun": "fixture_ash.Noun"}}},
		Skins: []GameSkin{{Name: "fixture_ember", Version: verEmber, Asset: "fixture_ember.Noun"},
			{Name: "fixture_ash", Version: verAsh, Asset: "fixture_ash.Noun"}}}
}

func recvMsg(t *testing.T, got <-chan Message) Message {
	t.Helper()
	select {
	case m := <-got:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("the host got nothing")
	}
	return nil
}

// The safety net: a host on a host machine gets no skin that machine lacks in the server's version, in createGame and
// in startGame (logged once per match and skin); the server's lists (mt.Game) stay as they were.
func TestRosterForHostMachine(t *testing.T) {
	m, log := newMain(t, nil, 0, nil)
	got := make(chan Message, 8)
	m.AddTestMachine("na1", &FakeLauncher{Run: skinHost(got)}, NewPool(21042, 21043), "192.168.1.30")
	m.SetMachineSkins("na1", []OfferedSkin{{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_ash", Version: verOther}})
	game := skinGame()
	mt, err := m.Start(game, newRecorder().Events())
	if err != nil {
		t.Fatal(err)
	}
	cg := recvMsg(t, got).(CreateGame)
	wantSkins := map[string][]string{"Shadow_Default.Noun": {"fixture_ember.Noun", "Shadow_Other.Noun"}}
	if e := cg.Roster[0]; !reflect.DeepEqual(e.Skins, wantSkins) || len(e.SavedSkins) != 0 {
		t.Errorf("createGame's entry %+v", e)
	}
	if !reflect.DeepEqual(mt.Game.Roster, skinGame().Roster) || !reflect.DeepEqual(game.Roster, skinGame().Roster) {
		t.Errorf("the server's lists changed: %+v", mt.Game.Roster)
	}
	mt.StartGame(skinGame().Roster)
	sg := recvMsg(t, got).(StartGame)
	if e := sg.Roster[0]; !reflect.DeepEqual(e.Skins, wantSkins) || len(e.SavedSkins) != 0 {
		t.Errorf("startGame's entry %+v", e)
	}
	line := "match 1 (game 9): the custom skin fixture_ash taken out of the lists its host on the host machine na1 gets: its " +
		"copy's fixture_ash is 3c3c3c3c3c3c3c3c, not this server's version 2a2a2a2a2a2a2a2a"
	if n := strings.Count(log.String(), line); n != 1 {
		t.Errorf("%d lines %q:\n%s", n, line, log.String())
	}
	if strings.Contains(log.String(), "the custom skin fixture_ember taken out") {
		t.Errorf("ember taken out:\n%s", log.String())
	}
}

// A machine that holds none: every custom skin taken out; one that holds all in the server's version: nothing.
func TestRosterForHoldsNoneOrAll(t *testing.T) {
	for _, c := range []struct {
		name  string
		held  []OfferedSkin
		skins map[string][]string
		saved int
	}{
		{"none", nil, map[string][]string{"Shadow_Default.Noun": {"Shadow_Other.Noun"}}, 0},
		{"all", serverSkins(), skinGame().Roster[0].Skins, 1},
	} {
		m, _ := newMain(t, nil, 0, nil)
		got := make(chan Message, 8)
		m.AddTestMachine("na1", &FakeLauncher{Run: skinHost(got)}, NewPool(21042, 21043), "192.168.1.30")
		m.SetMachineSkins("na1", c.held)
		if _, err := m.Start(skinGame(), newRecorder().Events()); err != nil {
			t.Fatal(err)
		}
		cg := recvMsg(t, got).(CreateGame)
		if e := cg.Roster[0]; !reflect.DeepEqual(e.Skins, c.skins) || len(e.SavedSkins) != c.saved {
			t.Errorf("%s: entry %+v", c.name, e)
		}
	}
}

// This machine's own hosts get the lists as the server built them, and a game without Skins is never changed.
func TestRosterForLocal(t *testing.T) {
	got := make(chan Message, 8)
	m, log := newMain(t, &FakeLauncher{Run: skinHost(got)}, 1, nil)
	if _, err := m.Start(skinGame(), newRecorder().Events()); err != nil {
		t.Fatal(err)
	}
	if cg := recvMsg(t, got).(CreateGame); !reflect.DeepEqual(cg.Roster, skinGame().Roster) {
		t.Errorf("local: %+v", cg.Roster)
	}
	m2, _ := newMain(t, nil, 0, nil)
	got2 := make(chan Message, 8)
	m2.AddTestMachine("na1", &FakeLauncher{Run: skinHost(got2)}, NewPool(21042, 21043), "192.168.1.30")
	g := skinGame()
	g.Skins = nil
	if _, err := m2.Start(g, newRecorder().Events()); err != nil {
		t.Fatal(err)
	}
	if cg := recvMsg(t, got2).(CreateGame); !reflect.DeepEqual(cg.Roster, skinGame().Roster) {
		t.Errorf("no Skins: %+v", cg.Roster)
	}
	if strings.Contains(log.String(), "taken out of the lists") {
		t.Errorf("local log:\n%s", log.String())
	}
}
