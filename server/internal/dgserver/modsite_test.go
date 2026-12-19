package dgserver

import (
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
)

// MODRATE R6: the site's leaderboard lists the mods' boards (mods, beside the unchanged types) and ranks one by
// type=mod:<id> with the same rules and the same name opt-out; a board that isn't listed is a 400; me's player part
// has modRatings with the in-game rule for a shown rating; without mods' boards the existing answers are unchanged
// (no mods, no modRatings).
func TestSiteModBoards(t *testing.T) {
	f := newSiteFix(t, true)
	for i, r := range map[int]store.Rating{0: {Value: 1700.4, RD: 90, Vol: 0.06, Games: 10, Wins: 6},
		1: {Value: 1650, RD: 90, Vol: 0.06, Games: 12, Wins: 5}, 3: {Value: 1900, RD: 90, Vol: 0.06, Games: 2, Wins: 2}} {
		if _, err := f.st.Update(f.ids[i], func(a *store.Account) { a.History.SetRatingIn("mod:tm_ranks", r) }); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.st.SetPublicName(f.ids[1], false); err != nil { // Bravo hidden
		t.Fatal(err)
	}
	// no mods' boards: as before
	body := asJSONf(t)(f.d.Leaderboard(site.LeaderboardQuery{N: 50}))
	if !strings.Contains(body, `"type":"standard","types":["standard","draft","custom"],"minGames":3`) {
		t.Errorf("without mods: %s", body)
	}
	v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "mod:tm_ranks"})
	wantDataError(t, "an unlisted board", v, err, 400, "type must be standard, draft, custom or a board of mods")
	alpha, _ := f.st.Account(f.ids[0])
	if body := asJSONf(t)(f.d.Player(alpha)); strings.Contains(body, "modRatings") {
		t.Errorf("me without mods: %s", body)
	}

	f.d.mods = func() []blaze.LeaderboardMod {
		return []blaze.LeaderboardMod{{ID: "mod:tm_ranks", Title: "Test Ranks"}}
	}
	body = asJSONf(t)(f.d.Leaderboard(site.LeaderboardQuery{N: 50}))
	if !strings.Contains(body, `"type":"standard","types":["standard","draft","custom"],"mods":[{"id":"mod:tm_ranks","title":"Test Ranks"}]`) {
		t.Errorf("the list: %s", body)
	}
	v, err = f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "mod:tm_ranks"})
	if err != nil {
		t.Fatal(err)
	}
	lb := v.(siteLeaderboard)
	// Delta's 2 games are under the minimum of 3; Bravo hidden keeps the row
	if lb.Type != "mod:tm_ranks" || lb.Ranking != "rating" || len(lb.Rows) != 2 || lb.Rows[0].Name != "Alpha" ||
		*lb.Rows[0].Rating != 1700 || lb.Rows[1].Name != site.HiddenName || lb.Rows[1].Games != 12 || *lb.Rows[1].Rating != 1650 {
		t.Errorf("the board: %s", asJSON(t, lb, nil))
	}
	noPrivate(t, "the board", asJSON(t, lb, nil), f)
	if v, err := f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "mod:tm_ranks", Q: "brav"}); err != nil ||
		len(v.(siteLeaderboard).Rows) != 0 {
		t.Errorf("q finds the hidden player: %+v %v", v, err)
	}
	v, err = f.d.Leaderboard(site.LeaderboardQuery{N: 50, Type: "mod:other_mod"})
	wantDataError(t, "another mod's board", v, err, 400, "a board of mods")
	if body := asJSONf(t)(f.d.Player(alpha)); !strings.Contains(body, `"modRatings":[{"id":"mod:tm_ranks","title":"Test Ranks",`+
		`"type":"mod:tm_ranks","games":10,"wins":6,"rating":1700}]`) ||
		!strings.Contains(body, `"ratings":[{"type":"standard","games":12,"wins":7,"rating":1620},`) {
		t.Errorf("me: %s", body)
	}
	// the wins ranking: no mods' boards
	f.d.byRating = false
	if body := asJSONf(t)(f.d.Leaderboard(site.LeaderboardQuery{N: 50})); strings.Contains(body, `"mods"`) {
		t.Errorf("by wins: %s", body)
	}
}
