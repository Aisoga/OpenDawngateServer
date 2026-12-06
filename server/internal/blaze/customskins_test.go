package blaze

import (
	"fmt"
	"slices"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/store"
)

// SKIN1: with the custom skins added (dgserver --skins), shaper select offers a custom skin under its shaper's
// default skin to an account whose access covers it (here every skin, as This PC's; who owns one: SKINOWN,
// skinaccess_test.go), and a saved choice of it holds; refused: a taken catalogID or name,
// a shaper without a shaper item, no content. Without them the content is as before.
func TestShaperContentCustomSkins(t *testing.T) {
	c := loadFixtureContent(t)
	titleStone(c)
	var first content.Item
	for _, it := range c.Items {
		if it.ItemType == content.ItemShaper && !it.TestingOnly && it.Asset != "" {
			first = it
			break
		}
	}
	if first.Asset == "" {
		t.Fatal("the fixture has no shaper")
	}
	sk := content.CustomSkin{Name: "fixture_ember", Shaper: first.Shaper, CatalogID: 0x14E0FFF1, Title: "Ember Fixture"}
	a := store.Account{Items: map[uint32]uint32{}, Settings: map[string]string{
		fmt.Sprintf("SKIN_0x%X", first.CatalogID): fmt.Sprint(sk.CatalogID)}}

	var before gmshost.RosterEntry
	ShaperContent(c, nil, Owner{Account: a, Access: SkinAccess{All: true}}, nil, &before)
	if slices.Contains(before.Skins[first.Asset], sk.Noun()) || before.SavedSkins[first.Asset] != "" {
		t.Fatalf("offered before it is added: %v, saved %v", before.Skins[first.Asset], before.SavedSkins)
	}

	n := len(c.Items)
	if err := c.AddCustomSkins([]content.CustomSkin{sk}); err != nil {
		t.Fatal(err)
	}
	if len(c.Items) != n+1 {
		t.Fatalf("%d items, want %d", len(c.Items), n+1)
	}
	it, ok := c.Item(sk.CatalogID)
	if !ok || it.ItemType != content.ItemShaperSkin || it.Asset != "fixture_ember.Noun" || !it.Custom || it.Title != "Ember Fixture" {
		t.Fatalf("the item: %+v %v", it, ok)
	}
	var e gmshost.RosterEntry
	ShaperContent(c, nil, Owner{Account: a, Access: SkinAccess{All: true}}, nil, &e)
	if !slices.Contains(e.Skins[first.Asset], sk.Noun()) {
		t.Errorf("the custom skin isn't offered under %s: %v", first.Asset, e.Skins[first.Asset])
	}
	if e.SavedSkins[first.Asset] != sk.Noun() {
		t.Errorf("the saved custom skin: %v", e.SavedSkins)
	}

	// refusals leave the content as it was
	n = len(c.Items)
	for name, bad := range map[string]content.CustomSkin{
		"taken catalogID": {Name: "other_ember", Shaper: first.Shaper, CatalogID: first.CatalogID},
		"taken name":      {Name: "fixture_ember", Shaper: first.Shaper, CatalogID: 0x14E0FFF2},
		"no shaper":       {Name: "nobody_ember", Shaper: "PC_Nobody", CatalogID: 0x14E0FFF3},
	} {
		if err := c.AddCustomSkins([]content.CustomSkin{bad}); err == nil {
			t.Errorf("%s: taken", name)
		}
		if len(c.Items) != n {
			t.Errorf("%s: the items changed", name)
		}
	}
	var empty *content.Content
	if err := empty.AddCustomSkins([]content.CustomSkin{sk}); err == nil {
		t.Error("no content: taken")
	}
}

// A custom skin's names and catalog id: the catalog id derived from the name, above build 854's range
// (0x105169CD-0x126517A9); the table the FNV-1 of its name.
func TestCustomSkinNames(t *testing.T) {
	for _, name := range []string{"shadowassassin_fixture", "kindra_x", "alpha_gold"} {
		s := content.CustomSkin{Name: name, CatalogID: content.SkinCatalogID(name)}
		if s.CatalogID <= 0x126517A9 || s.CatalogID&^content.SkinCatalogMask != content.SkinCatalogBase {
			t.Errorf("%s: catalogID %#x", s.Name, s.CatalogID)
		}
		if s.Table() != content.AssetID(s.Name) || s.Noun() != s.Name+".Noun" || s.Ghost() != s.Name+"_DollGhost.Noun" {
			t.Errorf("%s: names", s.Name)
		}
	}
}
