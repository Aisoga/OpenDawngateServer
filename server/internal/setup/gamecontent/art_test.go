package gamecontent

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/testgame"
)

// square is a w x w RGBA picture of one colour.
func square(w int, r, g, b, a byte) []byte {
	px := make([]byte, 0, w*w*4)
	for i := 0; i < w*w; i++ {
		px = append(px, r, g, b, a)
	}
	return px
}

func imageOf(w int) *image.NRGBA {
	return &image.NRGBA{Pix: square(w, 1, 2, 3, 255), Stride: 4 * w, Rect: image.Rect(0, 0, w, w)}
}

func ddsOf(t *testing.T, w int, format string, px []byte) []byte {
	t.Helper()
	b, err := dds.Encode(w, w, px, format, 1)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// pngSize reads a PNG's size.
func pngSize(t *testing.T, file string) (int, int) {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height
}

// The art from a made-up copy: the icons (a 256-px uncompressed texture halved twice, a 32-px one kept, found by a
// path in other case and slashes), a DXT5 portrait in the shaper's own archive, a shaper without a portrait texture
// left out, the two fonts copied; a second run writes nothing; an older setup's 256-px icon and a changed font are
// written again; an item without its texture is an error.
func TestWriteArt(t *testing.T) {
	game := t.TempDir()
	data := filepath.Join(game, "game", "Data")
	fonts := filepath.Join(game, "launcher", "data", "fonts")
	os.MkdirAll(data, 0o755)
	os.MkdirAll(fonts, 0o755)
	os.WriteFile(filepath.Join(data, AssetDataSnap), testgame.Snap(nil), 0o644)
	os.WriteFile(filepath.Join(data, UIIconsSnap), testgame.Snap([]testgame.SnapFile{
		{Name: "ui/icons/shopicons/textures/basic_time.dds", Data: ddsOf(t, 256, "argb", square(256, 200, 100, 50, 255))},
		{Name: "UI/Icons/ShopIcons/textures/Consumable_DebugGold.dds", Data: ddsOf(t, 32, "dxt1", square(32, 0, 255, 0, 255))},
	}), 0o644)
	os.WriteFile(filepath.Join(data, "Hero_Alpha.snap"), testgame.Snap([]testgame.SnapFile{
		{Name: "heroes/Alpha/default/ui/textures/Alpha_Portrait.dds", Data: ddsOf(t, 256, "dxt5", square(256, 10, 20, 200, 128))},
	}), 0o644)
	os.WriteFile(filepath.Join(fonts, "FrizQuadrata.TTF"), []byte("friz"), 0o644)
	os.WriteFile(filepath.Join(fonts, "MasonSanAlt.ttf"), []byte("mason"), 0o644)
	c := &content.Content{
		MatchItems: []content.MatchItem{
			{Name: "Basic_Time", Icon: `UI\Icons\ShopIcons\textures\Basic_Time.dds`},
			{Name: "Consumable_DebugGold", Icon: "UI/Icons/ShopIcons/textures/Consumable_DebugGold.dds"},
			{Name: "NoIcon"},
		},
		Shapers: []content.Shaper{
			{Name: "PC_Alpha", Portrait: "Heroes/Alpha/default/ui/Textures/alpha_portrait.dds"},
			{Name: "PC_Sloth", Portrait: "Heroes/Sloth/default/ui/Textures/sloth_portrait.dds"},
			{Name: "PC_Weaver"},
		},
	}
	file := filepath.Join(t.TempDir(), "data", "content.json")
	a, err := ArtCheck(game, file, c)
	if err != nil || a.Icons != 2 || a.Portraits != 1 || a.Fonts != 2 || len(a.Stale) != 5 {
		t.Fatalf("ArtCheck before: %+v %v", a, err)
	}
	if !strings.HasPrefix(a.Why(), "5 of 5 art files missing or out of date (") || a.Summary() != "2 item icons, 1 portraits, 2 fonts, 0 loadout pictures" {
		t.Errorf("%q, %q", a.Why(), a.Summary())
	}
	a, err = WriteArt(game, file, c)
	if err != nil || a.Written != 5 {
		t.Fatalf("WriteArt: %+v %v", a, err)
	}
	// the same icons in memory (Start-Client's history page); one whose texture is missing or broken is left out
	mem, err := itemIcons(data, append(append([]content.MatchItem{}, c.MatchItems...), content.MatchItem{Name: "Gone", Icon: "UI/x.dds"}))
	if err != nil || len(mem) != 2 {
		t.Fatalf("itemIcons: %d %v", len(mem), err)
	}
	for name, b := range mem {
		if have, _ := os.ReadFile(filepath.Join(content.IconDir(file), name)); !bytes.Equal(have, b) {
			t.Errorf("%s in memory isn't WriteArt's", name)
		}
	}
	if _, err := itemIcons(data, c.MatchItems[2:]); err == nil {
		t.Error("no icon at all is no error")
	}
	icon := filepath.Join(content.IconDir(file), "Basic_Time.png")
	if w, h := pngSize(t, icon); w != 64 || h != 64 {
		t.Errorf("Basic_Time.png %d x %d", w, h)
	}
	if w, h := pngSize(t, filepath.Join(content.IconDir(file), "Consumable_DebugGold.png")); w != 32 || h != 32 {
		t.Errorf("Consumable_DebugGold.png %d x %d", w, h)
	}
	portrait := filepath.Join(content.PortraitDir(file), "PC_Alpha.png")
	if w, h := pngSize(t, portrait); w != 64 || h != 64 {
		t.Errorf("PC_Alpha.png %d x %d", w, h)
	}
	raw, _ := os.ReadFile(portrait)
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if p := color.NRGBAModel.Convert(img.At(10, 10)).(color.NRGBA); p.B < 190 || p.A < 120 || p.A > 136 || p.R > 30 || p.G > 40 {
		t.Errorf("portrait pixel %+v", p)
	}
	if _, err := os.Stat(filepath.Join(content.PortraitDir(file), "PC_Sloth.png")); err == nil {
		t.Error("a portrait without its texture was written")
	}
	if b, _ := os.ReadFile(filepath.Join(content.FontDir(file), "MasonSanAlt.ttf")); string(b) != "mason" {
		t.Errorf("font %q", b)
	}
	if a, err = WriteArt(game, file, c); err != nil || a.Written != 0 {
		t.Errorf("second WriteArt: %+v %v", a, err)
	}
	if a, err = ArtCheck(game, file, c); err != nil || a.Why() != "" {
		t.Errorf("ArtCheck after: %+v %v", a, err)
	}
	// an older setup's 256-px icon, a changed font
	var big bytes.Buffer
	png.Encode(&big, imageOf(256))
	os.WriteFile(icon, big.Bytes(), 0o644)
	os.WriteFile(filepath.Join(fonts, "FrizQuadrata.TTF"), []byte("friz 2"), 0o644)
	a, _ = ArtCheck(game, file, c)
	if len(a.Stale) != 2 || a.Stale[0] != filepath.Join("itemicons", "Basic_Time.png") || a.Stale[1] != filepath.Join("fonts", "FrizQuadrata.TTF") {
		t.Errorf("stale %v", a.Stale)
	}
	if a, err = WriteArt(game, file, c); err != nil || a.Written != 2 {
		t.Errorf("WriteArt again: %+v %v", a, err)
	}
	if w, _ := pngSize(t, icon); w != 64 {
		t.Errorf("the 256-px icon stayed %d", w)
	}
	c.MatchItems = append(c.MatchItems, content.MatchItem{Name: "Gone", Icon: "UI/Icons/ShopIcons/textures/Gone.dds"})
	if _, err := WriteArt(game, file, c); err == nil || !strings.Contains(err.Error(), "Gone") {
		t.Errorf("a missing icon: %v", err)
	}
}

// Build 854's art: 106 item icons (104 of 64 x 64, the two debug items' 32 x 32), a portrait for every released
// shaper (35, some DXT5), the two fonts; skipped without the game files.
func TestWriteArtGame(t *testing.T) {
	dir := testgame.Dir(t)
	c, err := Build(dir)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "content.json")
	t0 := time.Now()
	a, err := WriteArt(dir, file, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("WriteArt: %s, %d written in %v", a.Summary(), a.Written, time.Since(t0))
	if a.Icons != 106 || a.Fonts != 2 || a.Loadout != 142 || a.Written != a.Icons+a.Portraits+a.Fonts+a.Loadout {
		t.Errorf("%+v", a)
	}
	sizes := map[int]int{}
	for _, it := range c.MatchItems {
		w, h := pngSize(t, filepath.Join(content.IconDir(file), content.IconFile(it.Name)))
		if w != h {
			t.Errorf("%s: %d x %d", it.Name, w, h)
		}
		sizes[w]++
	}
	if sizes[64] != 104 || sizes[32] != 2 {
		t.Errorf("icon sizes %v", sizes)
	}
	t0 = time.Now()
	mem, err := ItemIcons(dir)
	t.Logf("ItemIcons: %d in %v", len(mem), time.Since(t0))
	if err != nil || len(mem) != a.Icons {
		t.Errorf("ItemIcons: %d, %v, want WriteArt's %d", len(mem), err, a.Icons)
	}
	for name, b := range mem {
		if have, _ := os.ReadFile(filepath.Join(content.IconDir(file), name)); !bytes.Equal(have, b) {
			t.Errorf("%s in memory isn't WriteArt's", name)
		}
	}
	released := 0
	for _, s := range c.Shapers {
		if s.Title == "" || s.TestingOnly {
			continue
		}
		released++
		if w, h := pngSize(t, filepath.Join(content.PortraitDir(file), content.PortraitFile(s.Name))); w != 64 || h != 64 {
			t.Errorf("%s portrait %d x %d", s.Name, w, h)
		}
	}
	t.Logf("%d released shapers, %d portraits", released, a.Portraits)
	if released != 35 || a.Portraits < released {
		t.Errorf("%d released shapers, %d portraits", released, a.Portraits)
	}
	checkLoadoutArtGame(t, dir, c, file)
	t0 = time.Now()
	if a, err := ArtCheck(dir, file, c); err != nil || a.Why() != "" {
		t.Errorf("ArtCheck: %+v %v", a, err)
	}
	t.Logf("ArtCheck: %v", time.Since(t0))
}

// checkLoadoutArtGame checks build 854's loadout pictures (LOADWEB4): 81 list pictures, 27 boards, 15 Spark icons
// and 15 glyphs, 4 sockets; each board at 64 px per cell of its stone's box (so the texture covers the box exactly),
// the rest 64 x 64; nothing of a withheld or unlisted perk in the folder; every board texture holds its box at 128 px
// per cell from its top-left corner and nothing outside it but a pixel's spill along the edge (the cut loses nothing).
func checkLoadoutArtGame(t *testing.T, game string, c *content.Content, file string) {
	t.Helper()
	dir := content.LoadoutArtDir(file)
	data, _ := DataDir(game)
	d, err := depot.OpenData(data)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, f := range c.LoadoutArt() {
		if f.Crop == ([2]int{}) {
			continue
		}
		raw, err := d.Read(f.Texture)
		if err != nil {
			t.Fatal(err)
		}
		w, h, rgba, err := dds.Decode(raw)
		if err != nil || w < f.Crop[0] || h < f.Crop[1] {
			t.Errorf("%s: %d x %d, box %v, %v", f.File, w, h, f.Crop, err)
			continue
		}
		outside := 0
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if (x >= f.Crop[0]+2 || y >= f.Crop[1]+2) && rgba[(y*w+x)*4+3] > 8 { // a 1-px spill along the box edge (four textures) is no loss
					outside++
				}
			}
		}
		if outside > 0 {
			t.Errorf("%s: %d visible pixels outside its box %v of %d x %d", f.File, outside, f.Crop, w, h)
		}
	}
	kinds := map[string]int{}
	listed := map[string]bool{}
	for _, f := range c.LoadoutArt() {
		listed[f.File] = true
		kinds[f.File[:strings.IndexByte(f.File, '_')]]++
	}
	if kinds["stone"] != 81 || kinds["board"] != 27 || kinds["spark"] != 15 || kinds["sparksymbol"] != 15 || kinds["socket"] != 4 {
		t.Errorf("loadout pictures %v", kinds)
	}
	for _, p := range c.Perks {
		if !c.PerkListed(p) {
			continue
		}
		if p.Kind == content.KindGem {
			for _, f := range []string{content.SparkIconFile(p.Name), content.SparkSymbolFile(p.Name)} {
				if w, h := pngSize(t, filepath.Join(dir, f)); w != 64 || h != 64 {
					t.Errorf("%s %d x %d", f, w, h)
				}
			}
			continue
		}
		if w, h := pngSize(t, filepath.Join(dir, content.StoneIconFile(p.Name))); w != 64 || h != 64 {
			t.Errorf("%s icon %d x %d", p.Name, w, h)
		}
		bw, bh := p.Box()
		if w, h := pngSize(t, filepath.Join(dir, content.BoardFile(p.Shape))); w != 64*bw || h != 64*bh {
			t.Errorf("%s board %s %d x %d, box %d x %d", p.Name, p.Shape, w, h, bw, bh)
		}
	}
	for _, colour := range []string{"red", "green", "blue", "any"} {
		if w, h := pngSize(t, filepath.Join(dir, content.SocketFile(colour))); w != 64 || h != 64 {
			t.Errorf("socket %s %d x %d", colour, w, h)
		}
	}
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		if !listed[f.Name()] {
			t.Errorf("%s isn't a listed picture", f.Name())
		}
	}
	if len(files) != len(listed) {
		t.Errorf("%d files, %d listed", len(files), len(listed))
	}
}

// The loadout pictures from a made-up copy: a listed stone's 64-px list picture kept, its 2 x 1 board (256 x 128) and
// a 128-px socket halved once, the colour along the board's cut-out edge weighted by alpha (no white fringe from the
// transparent part), a Spark whose glyph texture is missing gets its icon only (no error), a withheld stone's and an
// unlisted gem's pictures never written; a second run writes nothing, a board left at 128 per cell is written again.
func TestWriteLoadoutArt(t *testing.T) {
	game := t.TempDir()
	data := filepath.Join(game, "game", "Data")
	os.MkdirAll(data, 0o755)
	os.WriteFile(filepath.Join(data, AssetDataSnap), testgame.Snap(nil), 0o644)
	board := make([]byte, 0, 256*128*4) // the left half opaque blue, the right half transparent white
	for y := 0; y < 128; y++ {
		for x := 0; x < 256; x++ {
			if x < 129 {
				board = append(board, 20, 30, 200, 255)
			} else {
				board = append(board, 255, 255, 255, 0)
			}
		}
	}
	boardDDS, err := dds.Encode(256, 128, board, "argb", 1)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(data, UIIconsSnap), testgame.Snap([]testgame.SnapFile{
		{Name: "UI/Icons/ShapeIcons/textures/inventory_block.dds", Data: ddsOf(t, 64, "argb", square(64, 90, 80, 120, 255))},
		{Name: "UI/Icons/ShapeIcons/textures/ui_perks_shape_rect2.dds", Data: boardDDS},
		{Name: "UI/Icons/ShapeIcons/textures/inventory_vanguard.dds", Data: ddsOf(t, 64, "argb", square(64, 1, 1, 1, 255))},
		{Name: "UI/Icons/GemIcons/textures/perk_gem_green_power.dds", Data: ddsOf(t, 64, "dxt5", square(64, 0, 200, 0, 255))},
		{Name: "UI/Icons/GemIcons/textures/perk_gem_red_debug.dds", Data: ddsOf(t, 64, "dxt5", square(64, 200, 0, 0, 255))},
		{Name: "UI/Icons/GemIcons/textures/ui_perks_gemSlot_combo.dds", Data: ddsOf(t, 128, "dxt5", square(128, 50, 50, 200, 200))},
	}), 0o644)
	c := &content.Content{Format: content.Format, Items: []content.Item{
		{CatalogID: 0x10000001, Name: "Block", Type: "perk", ItemType: content.ItemPerkShape, Status: content.StatusNone, MaxOwnable: 1},
		{CatalogID: 0x10000003, Name: "vanguard", Type: "perk", ItemType: content.ItemPerkShape, Status: content.StatusNone, MaxOwnable: 1},
		{CatalogID: 0x10000004, Name: "FlatPower", Type: "gem", ItemType: content.ItemPerkGem, Status: content.StatusNone, MaxOwnable: 16},
	}, Perks: []content.Perk{
		{Name: "Block", Kind: content.KindShape, CatalogID: 0x10000001, MaxOwnable: 1,
			Outline: [][][2]float32{{{0, 0}, {2, 0}, {2, 1}, {0, 1}}}, Icon: `UI\Icons\ShapeIcons\textures\inventory_block.dds`,
			Shape: "rect2", BoardTexture: "UI/Icons/ShapeIcons/textures/ui_perks_shape_rect2.dds"},
		{Name: "DebugGem", Kind: content.KindGem, Category: "red", MaxOwnable: 1, // no CollectionItem: not listed
			Icon: "UI/Icons/GemIcons/textures/perk_gem_red_debug.dds"},
		{Name: "FlatPower", Kind: content.KindGem, CatalogID: 0x10000004, MaxOwnable: 16, Category: "green",
			Icon: "UI/Icons/GemIcons/textures/perk_gem_green_power.dds", Symbol: "UI/Icons/GemIcons/textures/grid_gone.dds"},
		{Name: "Vanguard", Kind: content.KindShape, CatalogID: 0x10000003, MaxOwnable: 1,
			Outline: [][][2]float32{{{0, 0}, {1, 0}, {1, 1}, {0, 1}}}, Icon: "UI/Icons/ShapeIcons/textures/inventory_vanguard.dds"},
	}, SocketTextures: map[string]string{"any": "UI/Icons/GemIcons/textures/ui_perks_gemSlot_combo.dds", "red": "UI/gone.dds"}}
	file := filepath.Join(t.TempDir(), "data", "content.json")
	if err := c.Write(file); err != nil {
		t.Fatal(err)
	}
	if c, err = content.Load(file); err != nil {
		t.Fatal(err)
	}
	a, err := WriteArt(game, file, c)
	if err != nil || a.Loadout != 4 || a.Written != 4 {
		t.Fatalf("WriteArt: %+v %v", a, err)
	}
	dir := content.LoadoutArtDir(file)
	for f, size := range map[string][2]int{"stone_Block.png": {64, 64}, "board_rect2.png": {128, 64},
		"spark_FlatPower.png": {64, 64}, "socket_any.png": {64, 64}} {
		if w, h := pngSize(t, filepath.Join(dir, f)); w != size[0] || h != size[1] {
			t.Errorf("%s %d x %d, want %v", f, w, h, size)
		}
	}
	files, _ := os.ReadDir(dir)
	if len(files) != 4 {
		t.Errorf("%d files", len(files))
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "board_rect2.png"))
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	// pixel 64 of the halved board mixes source columns 128 (opaque blue) and 129 (transparent white)
	if p := color.NRGBAModel.Convert(img.At(64, 10)).(color.NRGBA); p.R != 20 || p.G != 30 || p.B != 200 || p.A != 128 {
		t.Errorf("edge pixel %+v: the transparent part's colour bled in", p)
	}
	if p := color.NRGBAModel.Convert(img.At(100, 10)).(color.NRGBA); p != (color.NRGBA{}) {
		t.Errorf("transparent pixel %+v", p)
	}
	if a, err = WriteArt(game, file, c); err != nil || a.Written != 0 {
		t.Errorf("second WriteArt: %+v %v", a, err)
	}
	var big bytes.Buffer
	png.Encode(&big, imageOf(256))
	os.WriteFile(filepath.Join(dir, "board_rect2.png"), big.Bytes(), 0o644)
	if a, _ = ArtCheck(game, file, c); len(a.Stale) != 1 || a.Stale[0] != filepath.Join("loadoutart", "board_rect2.png") {
		t.Errorf("stale %v", a.Stale)
	}
}
