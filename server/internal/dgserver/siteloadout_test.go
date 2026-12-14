package dgserver

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
)

// siteData answers the loadout editor with blaze's read and save and turns blaze's refusals into the site's; without a
// server (or content) both are 503.
func TestSiteLoadouts(t *testing.T) {
	c := &content.Content{Format: content.Format, Items: []content.Item{
		{CatalogID: 0x10000001, Name: "Block", Type: "perk", ItemType: content.ItemPerkShape, Status: content.StatusAlwaysOwned, MaxOwnable: 1},
		{CatalogID: 0x10000002, Name: "StandardPage", Type: "loadout", ItemType: content.ItemLoadoutPage, Status: content.StatusHide, MaxOwnable: 1},
	}, Perks: []content.Perk{{Name: "Block", Kind: content.KindShape, CatalogID: 0x10000001, MaxOwnable: 1,
		Outline: [][][2]float32{{{0, 0}, {1, 0}, {1, 1}, {0, 1}}}}}}
	path := filepath.Join(t.TempDir(), "content.json")
	if err := c.Write(path); err != nil {
		t.Fatal(err)
	}
	c, err := content.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New()
	bz := &blaze.Server{Content: c, Store: st, Log: logging.New(nil), Policy: blaze.DefaultPolicy(), Now: time.Now}
	bz.Policy.StartPages = 2
	d := &siteData{loadouts: bz}
	var _ site.LoadoutData = d
	a, _, err := st.Login("web@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, err := d.Loadouts(a.UserID)
	r, ok := got.(blaze.WebLoadouts)
	if err != nil || !ok || len(r.Pages) != 2 || !r.Editable || len(r.Stones) != 1 || r.Stones[0].Owned != 1 {
		t.Fatalf("read %+v %v", got, err)
	}
	saved, err := d.SaveLoadoutPage(a.UserID, store.PerkPage{ID: 2, Name: "One", Version: 1,
		Shapes: []store.PerkShape{{ID: 0x10000001, Cell: 5}}})
	if p, ok := saved.(blaze.WebPage); err != nil || !ok || p.Version != 2 || p.Name != "One" {
		t.Errorf("save %+v %v", saved, err)
	}
	_, err = d.SaveLoadoutPage(a.UserID, store.PerkPage{ID: 2, Name: "Two", Version: 2,
		Shapes: []store.PerkShape{{ID: 0x10000001, Cell: 5}, {ID: 0x10000001, Cell: 5}}})
	var ref *site.LoadoutRefusal
	if !errors.As(err, &ref) || ref.Status != 400 || ref.Field != "shapes" || len(ref.Problems) != 2 {
		t.Errorf("two blocks: %+v", err)
	}
	for _, empty := range []*siteData{{}, {loadouts: &blaze.Server{Store: st}}} {
		if _, err := empty.Loadouts(a.UserID); !errors.As(err, &ref) || ref.Status != 503 {
			t.Errorf("no editor: %v", err)
		}
		if _, err := empty.SaveLoadoutPage(a.UserID, store.PerkPage{ID: 1}); !errors.As(err, &ref) || ref.Status != 503 {
			t.Errorf("no editor save: %v", err)
		}
	}
}
