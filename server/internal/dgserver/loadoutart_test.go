package dgserver

import (
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/site"
	"dawngate/server/internal/store"
)

// The loadout pictures beside the content file: listed are the files there that the content names for a listed
// stone or Spark or a socket (not the withheld stone's file, not a file that's missing); the read names them by the
// website's address, and the website serves what the read names; the start-up line for each case.
func TestLoadoutArtSite(t *testing.T) {
	c := &content.Content{Format: content.Format, Items: []content.Item{
		{CatalogID: 0x10000001, Name: "Block", Type: "perk", ItemType: content.ItemPerkShape, Status: content.StatusAlwaysOwned, MaxOwnable: 1},
		{CatalogID: 0x10000003, Name: "vanguard", Type: "perk", ItemType: content.ItemPerkShape, Status: content.StatusNone, MaxOwnable: 1},
		{CatalogID: 0x10000004, Name: "FlatPower", Type: "gem", ItemType: content.ItemPerkGem, Status: content.StatusNone, MaxOwnable: 16},
	}, Perks: []content.Perk{
		{Name: "Block", Kind: content.KindShape, CatalogID: 0x10000001, MaxOwnable: 1, Sockets: []string{"any"},
			Outline: [][][2]float32{{{0, 0}, {1, 0}, {1, 1}, {0, 1}}}, SocketAt: [][2]float32{{0.5, 0.5}},
			Icon: "UI/block.dds", Shape: "square2", BoardTexture: "UI/board_square2.dds"},
		{Name: "Vanguard", Kind: content.KindShape, CatalogID: 0x10000003, MaxOwnable: 1,
			Outline: [][][2]float32{{{0, 0}, {1, 0}, {1, 1}, {0, 1}}}, Icon: "UI/vanguard.dds", Shape: "vanguard",
			BoardTexture: "UI/board_vanguard.dds"},
		{Name: "FlatPower", Kind: content.KindGem, CatalogID: 0x10000004, MaxOwnable: 16, Category: "green",
			Icon: "UI/power.dds", Symbol: "UI/grid_power.dds"},
	}, SocketTextures: map[string]string{"any": "UI/combo.dds", "green": "UI/offense.dds"}}
	path := filepath.Join(t.TempDir(), "content.json")
	if err := c.Write(path); err != nil {
		t.Fatal(err)
	}
	c, err := content.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if note := loadoutArtNote(loadoutArtSite(c, path), c); !strings.Contains(note, "none in") {
		t.Errorf("no folder: %s", note)
	}
	dir := content.LoadoutArtDir(path)
	os.MkdirAll(dir, 0o755)
	for _, f := range []string{"stone_Block.png", "board_square2.png", "spark_FlatPower.png", "socket_any.png",
		"stone_Vanguard.png", "board_vanguard.png"} { // sparksymbol_FlatPower.png and socket_green.png missing
		os.WriteFile(filepath.Join(dir, f), []byte("png "+f), 0o644)
	}
	art := loadoutArtSite(c, path)
	if len(art.Names) != 4 || !art.Names["stone_Block.png"] || art.Names["stone_Vanguard.png"] || art.Names["board_vanguard.png"] {
		t.Errorf("names %v", art.Names)
	}
	if note := loadoutArtNote(art, c); note != "loadout pictures: 4 of 6 from "+dir+", served under /api/site/loadoutart/" {
		t.Errorf("note %q", note)
	}
	if note := loadoutArtNote(nil, nil); !strings.Contains(note, "no content file") {
		t.Errorf("note %q", note)
	}
	if loadoutArtSite(nil, path) != nil || loadoutArtSite(c, "") != nil {
		t.Error("pictures without content or a content file")
	}
	old := &content.Content{Format: content.Format, Items: c.Items}
	if note := loadoutArtNote(loadoutArtSite(old, path), old); !strings.Contains(note, "names none") {
		t.Errorf("an older content file: %q", note)
	}

	st := store.New()
	bz := &blaze.Server{Content: c, Store: st, Log: logging.New(nil), Policy: blaze.DefaultPolicy(), Now: time.Now,
		LoadoutArt: art.URL}
	a, _, err := st.Login("art@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	r, ref := bz.WebLoadouts(a.UserID)
	if ref != nil || len(r.Stones) != 1 || len(r.Sparks) != 1 || r.Art == nil || len(r.Art.Sockets) != 1 {
		t.Fatalf("read %+v %v", r, ref)
	}
	if r.Stones[0].Icon != "/api/site/loadoutart/stone_Block.png" || r.Stones[0].Board != "/api/site/loadoutart/board_square2.png" ||
		r.Sparks[0].Icon != "/api/site/loadoutart/spark_FlatPower.png" || r.Sparks[0].Symbol != "" ||
		r.Art.Sockets["any"] != "/api/site/loadoutart/socket_any.png" {
		t.Errorf("fields %+v %+v %+v", r.Stones[0], r.Sparks[0], r.Art)
	}
	s, err := site.New(site.Config{Store: st, LoadoutArt: art})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	defer srv.Close()
	for _, u := range []string{r.Stones[0].Icon, r.Stones[0].Board, r.Sparks[0].Icon, r.Art.Sockets["any"]} {
		res, err := srv.Client().Get(srv.URL + u)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 200 || !strings.HasPrefix(string(b), "png ") || res.Header.Get("Content-Type") != "image/png" {
			t.Errorf("%s: %d %q", u, res.StatusCode, b)
		}
	}
}
