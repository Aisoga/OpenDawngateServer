package dgserver

import (
	"path/filepath"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/economy"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/store"
)

// ECON5: the admin page's economy is the Blaze server's: its table (off without --economy), its content, the
// ownership rule's view of an account (the role from the store, --skins-free / --local-trust) and the income's
// settings; none without content.
func TestWebsiteEconomy(t *testing.T) {
	if adm := websiteAdmin(&blaze.Server{}); adm.Economy != nil {
		t.Errorf("no content: %+v", adm.Economy)
	}
	c, err := content.Build(filepath.Join(golden.Dir(), "assetdata"))
	if err != nil {
		t.Fatal(err)
	}
	var shaper string
	for _, it := range c.Items {
		if it.ItemType == content.ItemShaper && !it.TestingOnly && it.Asset != "" {
			shaper = it.Shaper
			break
		}
	}
	if err := c.AddCustomSkins([]content.CustomSkin{{Name: "fixture_ember", Shaper: shaper, CatalogID: 0x14E0FFF1}}); err != nil {
		t.Fatal(err)
	}
	ember, _ := c.Item(0x14E0FFF1)
	st := store.New()
	defer st.Close()
	a, _, err := st.Login("player1", time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	bz := &blaze.Server{Content: c, Store: st, Income: blaze.DefaultIncome()}
	ec := websiteAdmin(bz).Economy
	if ec == nil || ec.Table.On() || ec.Content != c || ec.Income != "Waypoints from games: off" {
		t.Fatalf("economy off: %+v", ec)
	}
	if ec.Given == nil || ec.Refunded == nil {
		t.Error("a gift and a refund tell nobody")
	}
	if w := ec.Table.Ownership(ec.Holder(a), ember); w != economy.NotOwned {
		t.Errorf("a player's custom skin: %v", w)
	}
	bz.SkinsFree = blaze.SkinAccess{All: true}
	if w := websiteAdmin(bz).Economy.Table.Ownership(websiteAdmin(bz).Economy.Holder(a), ember); w != economy.ByAccess {
		t.Errorf("skins free: %v", w)
	}
	bz.SkinsFree = blaze.SkinAccess{}
	if err := st.SetRole(a.UserID, store.RoleAdmin); err != nil {
		t.Fatal(err)
	}
	if w := ec.Table.Ownership(ec.Holder(a), ember); w != economy.ByAdmin {
		t.Errorf("an admin: %v", w)
	}
	tb, err := economy.Build(c, economy.Settings{On: true})
	if err != nil {
		t.Fatal(err)
	}
	bz.Economy = tb
	if ec := websiteAdmin(bz).Economy; ec.Table != tb || !ec.Table.On() {
		t.Error("the economy on: not the server's table")
	}
}
