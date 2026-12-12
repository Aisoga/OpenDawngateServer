package blaze

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/store"
)

// The home page's results: the shapers by their titles, per team in roster order ("" without the host's result), the
// bots; no name kept, not even in memory.
func TestRecentResultOf(t *testing.T) {
	c := loadFixtureContent(t)
	hg := resultGame(gmshost.ModeCustom, "2", 5, true, []resultSeat{
		{name: "NameSecretA", team: 0, stats: kda("ember.Noun", 1, 2, 3)},
		{name: "NameSecretB", team: 1},                                       // no result from the host
		{name: "NameSecretC", team: 1, away: true, stats: kda("x", 0, 0, 0)}, // never joined: not a player
		{name: "NameSecretD", team: 2},                                       // a spectator
		{name: "NameSecretE", team: 0, stats: kda("unknown.Noun", 0, 0, 0)},
	})
	// SITEDATA2: the bots' shapers from the record's bot seats by seat (one unknown), padded to the bots counted
	seats := []store.MatchSeat{{Seat: 7, Team: 2, Bot: true, Noun: content.AssetID("ember.Noun")},
		{Seat: 6, Team: 2, Bot: true, Noun: content.AssetID("unknown.Noun")}, {Seat: 0, Team: 1, PersonaID: 5, Noun: 1}}
	x := recentResultOf(hg.resultLocked(gmshost.FinishGame{WinnerTeam: 2, DurationMs: 61500, Reason: "surrender"}, resultAt), seats, c)
	got := fmt.Sprintf("%+v", x)
	want := "{GameID:7 MatchID:0 Mode:custom Kind:Custom game Level:SM_Map_v5 WinnerTeam:2 Reason:surrender Duration:1m1.5s " +
		"At:" + resultAt.String() + " Teams:[{Shapers:[Ember ] Bots:3 BotShapers:[  ]} {Shapers:[] Bots:4 BotShapers:[ Ember  ]}] " +
		"Kills:<nil> Bindings:<nil>}"
	if got != want || fmt.Sprintf("%q %q", x.Teams[0].Shapers, x.Teams[1].Shapers) != `["Ember" ""] [""]` ||
		fmt.Sprintf("%q %q", x.Teams[0].BotShapers, x.Teams[1].BotShapers) != `["" "" ""] ["" "Ember" "" ""]` {
		t.Errorf("RecentResult\n got %s\nwant %s", got, want)
	}
	if strings.Contains(got, "Secret") {
		t.Errorf("a name kept: %s", got)
	}
}

// The ring keeps the last RecentResultsKept, newest first; a caller's copy doesn't change it; safe for concurrent use.
func TestRecentResultsRing(t *testing.T) {
	s := &Server{}
	if got := s.RecentResults(); len(got) != 0 {
		t.Fatalf("empty: %+v", got)
	}
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() { defer wg.Done(); s.recent.add(RecentResult{GameID: int64(100 + i)}); s.RecentResults() }()
	}
	wg.Wait()
	for i := 1; i <= RecentResultsKept+2; i++ {
		s.recent.add(RecentResult{GameID: int64(i), At: time.Unix(int64(i), 0),
			Teams: [2]RecentTeam{{Shapers: []string{"Ember"}}, {Shapers: []string{}}}})
	}
	got := s.RecentResults()
	if len(got) != RecentResultsKept || got[0].GameID != RecentResultsKept+2 || got[len(got)-1].GameID != 3 {
		t.Fatalf("ring: %d results, first %d, last %d", len(got), got[0].GameID, got[len(got)-1].GameID)
	}
	got[0].Teams[0].Shapers[0] = "changed"
	if s.RecentResults()[0].Teams[0].Shapers[0] != "Ember" {
		t.Error("a caller's copy changed the ring")
	}
}

// SITEDATA2: a stored match as the home page's results show it: the humans' shapers by seat, the bot seats counted
// with their shapers, the kind's name, the end time and length; a map's own victory with the seats' kills and the
// Binding race's score.
func TestRecentResultOfMatch(t *testing.T) {
	c := loadFixtureContent(t)
	ember, end := content.AssetID("ember.Noun"), time.Date(2026, 12, 11, 20, 0, 0, 0, time.UTC)
	m := store.Match{ID: 42, GameID: 9, Kind: "practiceGroup", Mode: "custom", Level: "SM_Map_v5", Winner: 1,
		Reason: ReasonBindings, Ended: end, DurationMs: 61500, MapRules: `{"bindings":3,"destroyed":[3,1]}`,
		Seats: []store.MatchSeat{
			{Seat: 6, Team: 2, Bot: true, Noun: ember, Kills: 2},
			{Seat: 1, Team: 1, PersonaID: 8, Kills: 1}, // a shaper the store doesn't know
			{Seat: 0, Team: 1, PersonaID: 7, Name: "NameSecretA", Noun: ember, Kills: 4},
			{Seat: 5, Team: 2, Bot: true, Kills: 0},
			{Seat: 2, Team: 1, Bot: true, Noun: ember, Kills: 3}}}
	x := RecentResultOfMatch(m, c)
	if x.Kills == nil || x.Bindings == nil {
		t.Fatalf("no score: %+v", x)
	}
	got := fmt.Sprintf("%+v %v %v", x, *x.Kills, *x.Bindings)
	want := "{GameID:9 MatchID:42 Mode:custom Kind:Practice group Level:SM_Map_v5 WinnerTeam:1 Reason:bindings " +
		"Duration:1m1.5s At:" + end.String() + " Teams:[{Shapers:[Ember ] Bots:1 BotShapers:[Ember]} " +
		"{Shapers:[] Bots:2 BotShapers:[ Ember]}] Kills:" + fmt.Sprintf("%p", x.Kills) + " Bindings:" +
		fmt.Sprintf("%p", x.Bindings) + "} [8 2] [3 1]"
	if got != want || strings.Contains(got, "Secret") {
		t.Errorf("stored match\n got %s\nwant %s", got, want)
	}
	// no map victory: no score; the other kinds
	for kind, name := range map[string]string{"pvp": kindPvP, "custom": kindCustom, "practice": kindPractice, "": kindPractice} {
		x := RecentResultOfMatch(store.Match{Kind: kind, Reason: "guardian", MapRules: `{"destroyed":[1,0]}`}, c)
		if x.Kind != name || x.Kills != nil || x.Bindings != nil || len(x.Teams[0].Shapers) != 0 || x.Teams[1].BotShapers == nil {
			t.Errorf("kind %q: %+v", kind, x)
		}
	}
}

// SITEDATA2: a start fills the ring from the store: the newest RecentResultsKept that ended with a result (no game
// its players left), newest first, behind a result the ring already holds and none twice; no store, none.
func TestLoadRecentResults(t *testing.T) {
	if n, err := (&Server{}).LoadRecentResults(); n != 0 || err != nil {
		t.Fatalf("no store: %d %v", n, err)
	}
	st := store.New()
	base := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	var ids []int64
	for i := 1; i <= RecentResultsKept+3; i++ {
		reason := "guardian"
		if i == RecentResultsKept+2 {
			reason = LeftGameReason
		}
		id, err := st.InsertMatch(store.Match{GameID: int64(i), Kind: "pvp", Mode: "pvp", Reason: reason,
			Ended: base.Add(time.Duration(i) * time.Minute), Seats: []store.MatchSeat{{Seat: 5, Team: 2, Bot: true}}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	s := &Server{Store: st, Content: loadFixtureContent(t)}
	s.recent.add(RecentResult{GameID: 99, MatchID: ids[len(ids)-1]}) // ended since the start, already stored
	n, err := s.LoadRecentResults()
	if err != nil {
		t.Fatal(err)
	}
	got := s.RecentResults()
	var games []int64
	for _, x := range got {
		games = append(games, x.GameID)
	}
	if n != RecentResultsKept-1 || fmt.Sprint(games) != "[99 11 10 9 8 7 6 5 4 3]" {
		t.Fatalf("loaded %d: %v", n, games)
	}
	if x := got[1]; x.MatchID != ids[10] || !x.At.Equal(base.Add(11*time.Minute)) || x.Kind != kindPvP ||
		x.Teams[1].Bots != 1 || fmt.Sprintf("%q", x.Teams[1].BotShapers) != `[""]` {
		t.Errorf("a stored result: %+v", x)
	}
	if n, _ := s.LoadRecentResults(); n != 0 || len(s.RecentResults()) != RecentResultsKept {
		t.Errorf("a second load added %d", n)
	}
}
