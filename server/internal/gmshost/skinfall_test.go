package gmshost

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// SKINFALL3: the manager's part of the default skin. createGame's table and helloVerdict's skins go only to a host that
// names FeatureSkinFall; a host without it (an older dgsim.dll) gets SKINGUARD's everyone rule on every roster
// (rosterFor: a skin any entry's client lacks leaves every list), and so does a skin without pairs in the table the
// host gets.

// fallHost is skinHost with the features named in its hello.
func fallHost(got chan<- Message, features []string) func(env Env, p *FakeProcess) {
	return func(env Env, p *FakeProcess) {
		PlayHostWith(env, p, features, func(h *HostConn, cg CreateGame) error {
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

var (
	fallEmber = SkinFallback{Name: "fixture_ember", Pairs: [][2]uint32{{0x275567B6, 0x3BB11B9B}, {0x11111111, 0x22222222}}}
	fallAsh   = SkinFallback{Name: "fixture_ash", Pairs: [][2]uint32{{0x33333333, 0x3BB11B9B}, {0x44444444, 0x22222222}}}
)

// fallGame is skinGame with a second human, bravo, whose client lacks ash, and the table of both skins.
func fallGame() CreateGame {
	g := skinGame()
	g.Roster = append(g.Roster, RosterEntry{User: 2000000002, Name: "bravo", Index: 5, Team: 2,
		Skins:       map[string][]string{"Shadow_Default.Noun": {"fixture_ember.Noun", "Shadow_Other.Noun"}},
		SkinsLacked: []string{"fixture_ash"}})
	g.SkinFallback = []SkinFallback{fallAsh, fallEmber}
	return g
}

// The rule per host: with the feature the lists and the table go as the server built them; without it the table is
// left out (logged) and ash, which bravo's client lacks, leaves alpha's list and saved choice (logged once); with the
// feature but no pairs for ash in the table, ash leaves every list too; the server's lists stay as built.
func TestSkinFallRosterFor(t *testing.T) {
	alphaWithout := map[string][]string{"Shadow_Default.Noun": {"fixture_ember.Noun", "Shadow_Other.Noun"}}
	for _, c := range []struct {
		name      string
		features  []string
		table     []SkinFallback
		wantTable []SkinFallback
		alpha     map[string][]string
		saved     int
		line      string
	}{
		{"the feature", []string{FeatureSkinFall}, []SkinFallback{fallAsh, fallEmber}, []SkinFallback{fallAsh, fallEmber},
			skinGame().Roster[0].Skins, 1, ""},
		{"no feature", nil, []SkinFallback{fallAsh, fallEmber}, nil, alphaWithout, 0,
			`match 1 (game 9): the custom skin fixture_ash taken out of every list: a client of the game lacks it, and the ` +
				`host's hello lacks "skinfall" (an older match host, which can't show such a client the default skin)`},
		{"no pairs for ash", []string{FeatureSkinFall}, []SkinFallback{fallEmber}, []SkinFallback{fallEmber}, alphaWithout, 0,
			"match 1 (game 9): the custom skin fixture_ash taken out of every list: a client of the game lacks it, and the " +
				"game's fallback table has no pairs for it"},
	} {
		got := make(chan Message, 8)
		m, log := newMain(t, &FakeLauncher{Run: fallHost(got, c.features)}, 1, nil)
		game := fallGame()
		game.SkinFallback = c.table
		mt, err := m.Start(game, newRecorder().Events())
		if err != nil {
			t.Fatal(err)
		}
		cg := recvMsg(t, got).(CreateGame)
		if !reflect.DeepEqual(cg.SkinFallback, c.wantTable) {
			t.Errorf("%s: the table %+v, want %+v", c.name, cg.SkinFallback, c.wantTable)
		}
		if e := cg.Roster[0]; !reflect.DeepEqual(e.Skins, c.alpha) || len(e.SavedSkins) != c.saved {
			t.Errorf("%s: alpha's entry %+v", c.name, e)
		}
		if e := cg.Roster[1]; !reflect.DeepEqual(e.Skins, fallGame().Roster[1].Skins) {
			t.Errorf("%s: bravo's entry %+v", c.name, e)
		}
		mt.StartGame(fallGame().Roster) // startGame gets the same rule
		sg := recvMsg(t, got).(StartGame)
		if e := sg.Roster[0]; !reflect.DeepEqual(e.Skins, c.alpha) || len(e.SavedSkins) != c.saved {
			t.Errorf("%s: startGame's alpha %+v", c.name, e)
		}
		if !reflect.DeepEqual(mt.Game.Roster, fallGame().Roster) {
			t.Errorf("%s: the server's lists changed: %+v", c.name, mt.Game.Roster)
		}
		logged := log.String()
		if c.line == "" {
			if strings.Contains(logged, "taken out of every list") || strings.Contains(logged, "left out of createGame") {
				t.Errorf("%s: a line:\n%s", c.name, logged)
			}
			continue
		}
		if n := strings.Count(logged, c.line); n != 1 {
			t.Errorf("%s: %d lines %q:\n%s", c.name, n, c.line, logged)
		}
		if strings.Contains(logged, "fixture_ember taken out") {
			t.Errorf("%s: ember taken out:\n%s", c.name, logged)
		}
		left := strings.Contains(logged, `match 1: the skin fallback table (2 skin(s)) left out of createGame: the host's hello lacks "skinfall"`)
		if left != (c.features == nil) {
			t.Errorf("%s: the table's line %v:\n%s", c.name, left, logged)
		}
	}
}

// Nobody lacks a skin: a host without the feature gets the lists as built (only the table is left out).
func TestSkinFallRosterForNobodyLacks(t *testing.T) {
	got := make(chan Message, 8)
	m, _ := newMain(t, &FakeLauncher{Run: fallHost(got, nil)}, 1, nil)
	game := fallGame()
	game.Roster[1].SkinsLacked = nil
	if _, err := m.Start(game, newRecorder().Events()); err != nil {
		t.Fatal(err)
	}
	cg := recvMsg(t, got).(CreateGame)
	if cg.SkinFallback != nil || !reflect.DeepEqual(cg.Roster[0].Skins, skinGame().Roster[0].Skins) || len(cg.Roster[0].SavedSkins) != 1 {
		t.Errorf("createGame %+v", cg)
	}
}

// On a host machine: the table it gets lacks the skins its copy lacks (ash in another version), and they leave every
// list there whatever the clients hold (SKINHOSTM's line).
func TestSkinFallHostMachine(t *testing.T) {
	m, log := newMain(t, nil, 0, nil)
	got := make(chan Message, 8)
	m.AddTestMachine("na1", &FakeLauncher{Run: fallHost(got, []string{FeatureSkinFall})}, NewPool(21042, 21043), "192.168.1.30")
	m.SetMachineSkins("na1", []OfferedSkin{{Name: "fixture_ember", Version: verEmber}, {Name: "fixture_ash", Version: verOther}})
	game := fallGame()
	game.Roster[1].SkinsLacked = nil
	if _, err := m.Start(game, newRecorder().Events()); err != nil {
		t.Fatal(err)
	}
	cg := recvMsg(t, got).(CreateGame)
	if !reflect.DeepEqual(cg.SkinFallback, []SkinFallback{fallEmber}) {
		t.Errorf("the table %+v", cg.SkinFallback)
	}
	if e := cg.Roster[0]; !reflect.DeepEqual(e.Skins, map[string][]string{"Shadow_Default.Noun": {"fixture_ember.Noun", "Shadow_Other.Noun"}}) ||
		len(e.SavedSkins) != 0 {
		t.Errorf("alpha's entry %+v", e)
	}
	if !strings.Contains(log.String(), "the custom skin fixture_ash taken out of the lists its host on the host machine na1 gets") {
		t.Errorf("the log:\n%s", log.String())
	}
}

// The verdict's skins: only to a host with the feature, only for a hello VerifyHello let through, only the names of
// the table that host got (lower case, sorted, each once); none without HelloSkins.
func TestSkinFallVerdict(t *testing.T) {
	ask := func(t *testing.T, features []string, table []SkinFallback, ev Events) HelloVerdict {
		t.Helper()
		got := make(chan HelloVerdict, 1)
		f := newFixture(t, 1, func(env Env, p *FakeProcess) {
			PlayHostWith(env, p, features, func(h *HostConn, _ CreateGame) error {
				if err := h.Send(VerifyHello{Addr: "127.0.1.10:50123", User: 2000000001}); err != nil {
					return err
				}
				m, err := h.Recv(5 * time.Second)
				if err != nil {
					return err
				}
				got <- m.(HelloVerdict)
				return nil
			})
		})
		game := practice
		game.SkinFallback = table
		if _, err := f.m.Start(game, ev); err != nil {
			t.Fatal(err)
		}
		select {
		case v := <-got:
			return v
		case <-time.After(5 * time.Second):
			t.Fatal("no helloVerdict")
		}
		return HelloVerdict{}
	}
	var asked []VerifyHello
	held := Events{VerifyHello: func(*Match, VerifyHello) bool { return true },
		HelloSkins: func(_ *Match, v VerifyHello) []string {
			asked = append(asked, v)
			return []string{"FIXTURE_EMBER", "fixture_other", "fixture_ember", "fixture_ash"}
		}}
	both := []SkinFallback{fallAsh, fallEmber}
	if v := ask(t, []string{FeatureSkinFall}, both, held); !reflect.DeepEqual(v.Skins, []string{"fixture_ash", "fixture_ember"}) || !v.OK {
		t.Errorf("the feature: %+v", v)
	}
	if len(asked) != 1 || asked[0].User != 2000000001 {
		t.Errorf("asked %+v", asked)
	}
	if v := ask(t, []string{FeatureSkinFall}, []SkinFallback{fallEmber}, held); !reflect.DeepEqual(v.Skins, []string{"fixture_ember"}) {
		t.Errorf("a table of ember: %+v", v)
	}
	if v := ask(t, nil, both, held); v.Skins != nil || !v.OK {
		t.Errorf("no feature: %+v", v)
	}
	if v := ask(t, []string{FeatureSkinFall}, nil, held); v.Skins != nil {
		t.Errorf("no table: %+v", v)
	}
	refused := held
	refused.VerifyHello = func(*Match, VerifyHello) bool { return false }
	asked = nil
	if v := ask(t, []string{FeatureSkinFall}, both, refused); v.Skins != nil || v.OK || len(asked) != 0 {
		t.Errorf("refused: %+v (asked %d)", v, len(asked))
	}
	if v := ask(t, []string{FeatureSkinFall}, both, Events{VerifyHello: func(*Match, VerifyHello) bool { return true }}); v.Skins != nil {
		t.Errorf("without HelloSkins: %+v", v)
	}
}
