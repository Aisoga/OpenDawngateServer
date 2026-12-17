package blaze

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
)

// RecountUnrated adds each stored Unrated match to its players' profiles once, as it would have counted when it ended:
// a profile kept without them becomes the one all its matches make, recent days included; an Unrated game older than
// the kept days counts all time only. The Leaderboard's counts, rating, XP and the other accounts stay; a bot's seat
// and an account that no longer exists are left out; the second call finds the mark and changes nothing.
func TestRecountUnrated(t *testing.T) {
	c := loadFixtureContent(t)
	st := store.New()
	now := time.Unix(b7dNow, 0)
	me, _, err := st.Login("me@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := st.Login("other@example.com", now)
	if err != nil {
		t.Fatal(err)
	}
	persona := me.Personas[0].ID
	insertProfileGames(t, st, persona, me.UserID, 2000000009) // one of them Unrated, won with stone, 9 kills
	old := now.AddDate(0, 0, -30)
	if _, err := st.InsertMatch(store.Match{GameID: 99, Kind: matchKindCustom, Mode: "custom", Level: "SM_Map_v5", Winner: 2,
		Reason: "guardian", Started: old.Add(-10 * time.Minute), Ended: old, DurationMs: 600000, Unrated: true,
		Seats: []store.MatchSeat{
			{Seat: 0, PersonaID: persona, UserID: me.UserID, Team: 1, Noun: content.AssetID("ember.Noun"), Role: 2, Kills: 2},
			{Seat: 1, PersonaID: 2000099999, UserID: 1000099999, Team: 2, Noun: content.AssetID("stone.Noun"), Role: 2, Won: true},
			{Seat: 2, Team: 2, Bot: true, Noun: content.AssetID("stone.Noun"), Role: 2, Won: true},
		}}); err != nil {
		t.Fatal(err)
	}
	// the profile as the games left it up to now: without the Unrated ones
	rated, err := st.PlayedMatches(persona, func(m store.Match) bool { return !m.Unrated })
	if err != nil {
		t.Fatal(err)
	}
	ps, h := ProfileOf(c, rated)
	h.Ranked, h.Rating = store.GamesWon{Games: 3, Wins: 2}, store.Rating{Value: 1600, RD: 100, Vol: 0.06, Games: 3, Wins: 2}
	before, err := st.Update(me.UserID, func(a *store.Account) {
		a.Stats[progress.PlayerStats], a.History, a.XP = ps, h, 700
	})
	if err != nil {
		t.Fatal(err)
	}

	otherBefore, _ := st.Account(other.UserID)

	// without the content nothing is done and nothing marked
	if _, err := RecountUnrated(st, nil, now); err == nil {
		t.Error("recounted without the content")
	}
	if _, _, found, _ := st.Setting(UnratedProfileKey); found {
		t.Error("marked without the content")
	}

	rep, err := RecountUnrated(st, c, now)
	if err != nil || rep.Already || rep.Matches != 2 || rep.Seats != 2 || rep.Accounts != 1 || rep.Missing != 1 {
		t.Fatalf("recount: %+v %v", rep, err)
	}
	after, _ := st.Account(me.UserID)
	all, _ := st.PlayedMatches(persona, nil)
	wantPS, wantH := ProfileOf(c, all)
	if !reflect.DeepEqual(after.Stats[progress.PlayerStats], wantPS) || !reflect.DeepEqual(after.History.Shapers, wantH.Shapers) {
		t.Errorf("profile\n got %v %v\nwant %v %v", after.Stats[progress.PlayerStats], after.History.Shapers, wantPS, wantH.Shapers)
	}
	if len(after.History.Days) != len(before.History.Days) {
		t.Errorf("days %+v, before %+v", after.History.Days, before.History.Days)
	}
	today := now.UTC().Format("2006-01-02")
	for _, d := range after.History.Days {
		if d.Day == today && (d.Shapers[0x10000002].Games != 4 || d.Shapers[0x10000002].Wins != 3) {
			t.Errorf("today's stone games: %+v", d.Shapers[0x10000002])
		}
	}
	if after.History.Ranked != before.History.Ranked || after.History.Rating != before.History.Rating || after.XP != before.XP {
		t.Errorf("more than the profile changed: %+v", after.History)
	}
	if o, _ := st.Account(other.UserID); !reflect.DeepEqual(o, otherBefore) {
		t.Errorf("an account without Unrated games changed: %+v", o)
	}

	again, err := RecountUnrated(st, c, now.Add(time.Hour))
	if err != nil || !again.Already || again.Mark != rep.Mark || !strings.HasPrefix(again.String(), "recounted before (2 Unrated matches") {
		t.Errorf("second recount: %+v %v", again, err)
	}
	if a, _ := st.Account(me.UserID); !reflect.DeepEqual(a, after) {
		t.Error("the second recount changed the account")
	}
}
