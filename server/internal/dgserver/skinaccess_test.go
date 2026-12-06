package dgserver

import (
	"path/filepath"
	"testing"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/golden"
)

// SKINOWN: --local-trust (This PC) makes every custom skin the player's, whatever --skins-free says; otherwise
// --skins-free decides (none by default, an unknown name stops the start); the admin page gets the custom skins with
// the free ones marked.
func TestSkinAccess(t *testing.T) {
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
	skins := []content.CustomSkin{{Name: "fixture_ember", Shaper: shaper, CatalogID: 0x14E0FFF1, Title: "Ember Fixture"},
		{Name: "fixture_ash", Shaper: shaper, CatalogID: 0x14E0FFF2}}
	if err := c.AddCustomSkins(skins); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		localTrust bool
		free       string
		all        bool
		freeNames  []string
		bad        bool
	}{
		{name: "default"},
		{name: "local trust", localTrust: true, all: true},
		{name: "local trust, a typo", localTrust: true, free: "nobody", all: true},
		{name: "one", free: "fixture_ash", freeNames: []string{"fixture_ash"}},
		{name: "all", free: "all", all: true},
		{name: "unknown", free: "fixture_ash,nobody", bad: true},
	} {
		cfg := config{skinsFree: tc.free, accounts: accounts.Policy{LocalTrust: tc.localTrust}}
		k, err := skinAccess(cfg, c)
		if tc.bad {
			if err == nil {
				t.Errorf("%s: taken", tc.name)
			}
			continue
		}
		if err != nil || k.All != tc.all || len(k.Free) != len(tc.freeNames) {
			t.Errorf("%s: %+v %v", tc.name, k, err)
			continue
		}
		bz := &blaze.Server{Content: c, SkinsFree: k}
		adm := websiteAdmin(bz)
		if len(adm.Skins) != 2 || adm.SkinsAllFree != tc.all || adm.Skins[0].Name != "fixture_ember" ||
			adm.Skins[0].Title != "Ember Fixture" || adm.Skins[0].CatalogID != 0x14E0FFF1 {
			t.Errorf("%s: the admin page's skins %+v, all free %v", tc.name, adm.Skins, adm.SkinsAllFree)
			continue
		}
		if adm.Skins[1].Free != (tc.all || len(tc.freeNames) > 0) || adm.Skins[0].Free != tc.all {
			t.Errorf("%s: free marks %+v", tc.name, adm.Skins)
		}
	}
	if adm := websiteAdmin(&blaze.Server{}); len(adm.Skins) != 0 {
		t.Errorf("no content: %+v", adm.Skins)
	}
}
