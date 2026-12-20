package blaze

import (
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/discordhook"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/mods"
)

// A finished game of a mod with an items block: the host reports the game's items for the mod's variants
// (gms/core/mods/items.h), so the Discord post's rows have their names and icon files, and the post names the mod. A
// variant's own id, which a host that didn't do so would send, has neither (Kim's second item).
func TestResultRowModItems(t *testing.T) {
	c := loadFixtureContent(t)
	hg := fiveVFive()
	hg.mod = &mods.PlayableMod{ID: "tm_economy", Title: "Test Economy", Version: "ab"}
	ss := hg.seatStats[5]
	ss.Inventory = []int64{item("Legendary_Storm"), item("Legendary_Storm_mod_tm_economy"), 0, 0, 0, 0, 0, 0, 0, 0, 0}
	hg.seatStats[5] = ss
	r := rowsResult(t, hg, gmshost.FinishGame{WinnerTeam: 1, DurationMs: 1865400, Reason: "guardian"}, true, c, itemTitleMap(c))
	if len(r.Rows) != 10 || r.Rows[5].Name != "Kim" || !r.Rows[5].HasItems {
		t.Fatalf("rows %+v", r.Rows)
	}
	title := ""
	for _, it := range c.MatchItems {
		if content.AssetID(it.Name+".Item") == uint32(item("Legendary_Storm")) {
			title = it.Title
		}
	}
	if got := r.Rows[5].Items[0]; title == "" || got.Name != title || got.File != "Legendary_Storm" {
		t.Errorf("the mod's item as the host reports it: %+v, want %q", got, title)
	}
	if got := r.Rows[5].Items[1]; got.Name == title || got.File != "" {
		t.Errorf("a variant's own id: %+v", got)
	}
	b, err := discordhook.Encode(resultMessage(r, true, c))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Test Economy") || !strings.Contains(string(b), title) || strings.Contains(string(b), "_mod_") {
		t.Errorf("the post: %s", b)
	}
}
