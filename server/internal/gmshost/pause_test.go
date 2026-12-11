package gmshost

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

// PAUSE1: createGame's pause and the host's pauseEvent as the C++ codec writes them (the shared examples): "on" omitted
// when false, the numbers always, the field omitted when nil; every pauseEvent field always.
func TestPauseEncode(t *testing.T) {
	roster := []RosterEntry{{User: 2000000001, Name: "alpha", Index: 0, Team: 1}}
	for _, c := range []struct {
		msg  Message
		want string
	}{
		{CreateGame{GameID: 1, Level: "SM_Map_v5", Mode: ModeCustom, Seed: 7919, Roster: roster, Descriptors: 2,
			Pause: &PauseRules{On: true, PerTeam: 3, OtherAfterS: 60, MaxS: 300, CountdownS: 3}},
			`{"t":"createGame","gameId":1,"level":"SM_Map_v5","mode":"custom","seed":7919,"roster":[{"user":2000000001,` +
				`"name":"alpha","index":0,"team":1,"noun":"","bot":false}],"descriptors":2,"pause":{"on":true,"perTeam":3,` +
				`"otherAfterS":60,"maxS":300,"countdownS":3}}`},
		{CreateGame{GameID: 1, Level: "SM_Map_v5", Mode: ModePvP, Seed: 7919, Roster: roster, Descriptors: 1,
			Pause: &PauseRules{PerTeam: 0, OtherAfterS: 30}},
			`{"t":"createGame","gameId":1,"level":"SM_Map_v5","mode":"pvp","seed":7919,"roster":[{"user":2000000001,` +
				`"name":"alpha","index":0,"team":1,"noun":"","bot":false}],"descriptors":1,"pause":{"perTeam":0,` +
				`"otherAfterS":30,"maxS":0,"countdownS":0}}`},
		{PauseEvent{Kind: PausePaused, User: 2000000001, Index: 0, Team: 1, Left: 2, Seconds: 60, Limit: 300},
			`{"t":"pauseEvent","kind":"paused","user":2000000001,"index":0,"team":1,"left":2,"seconds":60,"limit":300,` +
				`"reason":"","atEnd":false}`},
		{PauseEvent{Kind: PauseRefused, User: 2000000002, Index: 5, Team: 2, Left: 3, Seconds: 18, Reason: PauseRefusedTooEarly},
			`{"t":"pauseEvent","kind":"refused","user":2000000002,"index":5,"team":2,"left":3,"seconds":18,"limit":0,` +
				`"reason":"tooEarly","atEnd":false}`},
	} {
		got, err := Encode(c.msg)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != c.want+"\n" {
			t.Errorf("\n got %s\nwant %s", got, c.want)
		}
		back, err := Decode(got)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back, c.msg) {
			t.Errorf("decoded %+v, want %+v", back, c.msg)
		}
	}
	all := strings.Join(examples(t), "\n")
	for _, want := range []string{`"pause":{"on":true,"perTeam":3,"otherAfterS":60,"maxS":300,"countdownS":3}}`,
		`"features":["rules","rules2","maprules","maprules2","longlines","startack","skinfall","pause"]}`,
		`{"t":"pauseEvent","kind":"paused","user":2000000001,"index":0,"team":1,"left":2,"seconds":60,"limit":300,"reason":"","atEnd":false}`} {
		if !strings.Contains(all, want) {
			t.Errorf("the examples lack %s", want)
		}
	}
}

// PAUSE1: the manager gives createGame's pause only to a host that names "pause" (an older host: left out, logged) and
// hands the host's pauseEvent to Events.Pause.
func TestPauseStripAndEvents(t *testing.T) {
	rules := &PauseRules{On: true, PerTeam: 3, OtherAfterS: 60, MaxS: 300, CountdownS: 3}
	for _, c := range []struct {
		name     string
		features []string
		want     *PauseRules
		logged   bool
	}{
		{"with the feature", []string{FeatureRules, FeaturePause}, rules, false},
		{"an older host", []string{FeatureRules, FeatureSkinFall}, nil, true},
		{"no features at all", nil, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := make(chan CreateGame, 1)
			f := newFixture(t, 1, func(env Env, p *FakeProcess) {
				PlayHostWith(env, p, c.features, func(h *HostConn, cg CreateGame) error {
					got <- cg
					for _, m := range []Message{
						PauseEvent{Kind: PausePaused, User: 2000000001, Index: 0, Team: 1, Left: 2, Seconds: 60, Limit: 300},
						PauseEvent{Kind: PauseRefused, User: 2000000001, Index: 0, Team: 1, Reason: PauseRefusedResuming},
						FinishGame{WinnerTeam: 1, DurationMs: 60000, Reason: "guardian"},
					} {
						if err := h.Send(m); err != nil {
							return err
						}
					}
					return nil
				})
			})
			g := practice
			g.Pause = rules
			rec := newRecorder()
			if _, err := f.m.Start(g, rec.Events()); err != nil {
				t.Fatal(err)
			}
			rec.wait(t)
			cg := <-got
			if !reflect.DeepEqual(cg.Pause, c.want) {
				t.Errorf("host got pause %+v, want %+v", cg.Pause, c.want)
			}
			ev := rec.list()
			if !slices.Contains(ev, "pause paused 2000000001 ") || !slices.Contains(ev, "pause refused 2000000001 resuming") {
				t.Errorf("events %v", ev)
			}
			log := f.log.String()
			if strings.Contains(log, `the pause's settings left out of createGame: the host's hello lacks "pause"`) != c.logged {
				t.Errorf("log (want the strip line %v):\n%s", c.logged, log)
			}
			if !strings.Contains(log, "pause: paused (user 2000000001, index 0, team 1, left 2, seconds 60, limit 300)") ||
				!strings.Contains(log, "pause: refused (user 2000000001, index 0, team 1, left 0, seconds 0, limit 0, reason resuming)") {
				t.Errorf("log:\n%s", log)
			}
		})
	}
}
