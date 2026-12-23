package gmshost

import (
	"reflect"
	"testing"
)

// mtRoster is the test's roster with these perk pages.
func mtRoster(alpha, bravo []PerkPage) []RosterEntry {
	return []RosterEntry{{User: 2000000001, Name: "alpha", Team: 1, PerkPages: alpha},
		{User: 2000000002, Name: "bravo", Index: 5, Team: 2, PerkPages: bravo}}
}

// M45: a host that names shaperpages gets each shaper's own perk pages beside the shared ones, an older one the shared
// ones only, in createGame, startGame and updateRoster; the server's own roster stays as it was.
func TestShaperPagesRosterFor(t *testing.T) {
	pages := []PerkPage{{ID: 0x501, Version: 3, Shaper: "Shadow_Default.Noun"}, {ID: 1, Version: 1}, {ID: 2, Version: 4}}
	roster := func() []RosterEntry {
		return []RosterEntry{{User: 2000000001, Name: "alpha", Team: 1, PerkPages: append([]PerkPage(nil), pages...)},
			{User: 2000000002, Name: "bravo", Index: 5, Team: 2, PerkPages: append([]PerkPage(nil), pages[1:]...)}}
	}
	for _, c := range []struct {
		name     string
		features []string
		want     []PerkPage
	}{
		{"the feature", []string{FeatureLongLines, FeatureShaperPages}, pages},
		{"an older host", []string{FeatureLongLines}, pages[1:]},
		{"no features", nil, pages[1:]},
	} {
		got := make(chan Message, 8)
		m, _ := newMain(t, &FakeLauncher{Run: fallHost(got, c.features)}, 1, nil)
		game := skinGame()
		game.Skins, game.Roster = nil, roster()
		mt, err := m.Start(game, newRecorder().Events())
		if err != nil {
			t.Fatal(err)
		}
		check := func(what string, r []RosterEntry) {
			t.Helper()
			if len(r) != 2 || !reflect.DeepEqual(r[0].PerkPages, c.want) || !reflect.DeepEqual(r[1].PerkPages, pages[1:]) {
				t.Errorf("%s: %s: %+v", c.name, what, r)
			}
		}
		check("createGame", recvMsg(t, got).(CreateGame).Roster)
		mt.UpdateRoster(roster())
		check("updateRoster", recvMsg(t, got).(UpdateRoster).Roster)
		mt.StartGame(roster())
		check("startGame", recvMsg(t, got).(StartGame).Roster)
		// the size before the start is the line's this host gets, not the server's whole roster's
		sent, err := Encode(StartGame{Roster: mtRoster(c.want, pages[1:])})
		if err != nil {
			t.Fatal(err)
		}
		if size, ok := mt.Fits(StartGame{Roster: roster()}); !ok || size != len(sent)-1 {
			t.Errorf("%s: Fits %d %v, the host's line has %d bytes", c.name, size, ok, len(sent)-1)
		}
		if !reflect.DeepEqual(mt.Game.Roster, roster()) {
			t.Errorf("%s: the server's roster changed: %+v", c.name, mt.Game.Roster)
		}
	}
}
