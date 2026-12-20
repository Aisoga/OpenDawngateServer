package dgserver

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/store"
	"dawngate/server/internal/web"
)

// A match of a mod with an items block: the host reports the game's items for the mod's variants (gms/core/mods/items.h),
// so the match page and the site's JSON show their names and icons without knowing the mod. An id of a variant itself
// (which a host that didn't do so would send) has no name here: the second seat shows what that would look like.
func TestHistoryModItems(t *testing.T) {
	f := newSiteFix(t, true)
	item, variant := content.AssetID(histItem+".Item"), content.AssetID(histItem+"_mod_tm_economy.Item")
	seat := func(n int, id uint32) store.MatchSeat {
		return store.MatchSeat{Seat: n, Team: 1 + n/5, Bot: true, Noun: content.AssetID("ember.Noun"),
			Sources:   json.RawMessage(`[{"kind":"item","id":` + itoa(id) + `,"damage":812,"heal":0}]`),
			Inventory: json.RawMessage(`[` + itoa(id) + `,0,0,0,0,0,0,0,0,0,0]`),
			Purchases: json.RawMessage(`[{"ms":4210,"kind":"buy","id":` + itoa(id) + `}]`)}
	}
	if _, err := f.st.InsertMatch(store.Match{GameID: 9, Kind: gmshost.ModeCustom, Mode: gmshost.ModeCustom, Level: "SM_Map_v5",
		Winner: 1, Started: historyNow.Add(-time.Hour), Ended: historyNow, DurationMs: 1000,
		Mod:   store.ModRecord{ID: "tm_economy", Title: "Test Economy", Version: "ab"}.Record(),
		Seats: []store.MatchSeat{seat(0, item), seat(5, variant)}}); err != nil {
		t.Fatal(err)
	}
	site, err := f.d.Game(4)
	code, page := ask(f.d.hist, web.HistoryGame, "id=4")
	if code != 200 {
		t.Fatalf("%d %s", code, page)
	}
	for who, body := range map[string]string{"the game's page": page, "the site": asJSON(t, site, err)} {
		if !strings.Contains(body, `"mod":{"id":"tm_economy","title":"Test Economy"}`) {
			t.Errorf("%s doesn't name the mod: %s", who, body)
		}
		if n := strings.Count(body, `"id":`+itoa(item)+`,"name":"Abolition","icon":"`+histItem+`"`); n != 2 {
			t.Errorf("%s: %d of the inventory and the purchase with the item's name and icon: %s", who, n, body)
		}
		if n := strings.Count(body, `"id":`+itoa(variant)+`,"name":"Item"`); n != 3 || strings.Contains(body, "_mod_") {
			t.Errorf("%s: a variant's own id %d times: %s", who, n, body)
		}
		if !strings.Contains(body, `"id":`+itoa(item)+`,"name":"Abolition","damage":812`) {
			t.Errorf("%s: the sources: %s", who, body)
		}
	}
}
