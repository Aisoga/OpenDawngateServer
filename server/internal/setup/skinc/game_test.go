package skinc

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/dds"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

func gameDirOrSkip(t *testing.T) string { return testgame.Dir(t) }

// shipped reads build 854's AssetData files.
type shippedData struct {
	t      *testing.T
	a      *snap.Archive
	byName map[string]snap.Entry
	ts     *assetdata.Types
}

func newShipped(t *testing.T, g *Game) *shippedData {
	a, err := snap.Parse(g.AssetData)
	if err != nil {
		t.Fatal(err)
	}
	s := &shippedData{t: t, a: a, byName: map[string]snap.Entry{}}
	for _, e := range a.Entries {
		s.byName[strings.ToLower(e.Name)] = e
	}
	s.ts, _ = assetdata.Embedded()
	return s
}

func (s *shippedData) bin(asset string) []byte {
	e, ok := s.byName[strings.ToLower("AssetData/Binary/"+asset+".bin")]
	if !ok {
		s.t.Fatalf("no %s", asset)
	}
	b, err := s.a.Read(e)
	if err != nil {
		s.t.Fatal(err)
	}
	return b
}

func (s *shippedData) parse(class string, b []byte) *assetdata.Object {
	o, err := s.ts.ParseExact(s.ts.Type(class), b)
	if err != nil {
		s.t.Fatal(err)
	}
	return o
}

func memberJSON(o *assetdata.Object, name string) string {
	v, _ := o.Get(name)
	return string(assetdata.AppendJSON(nil, v))
}

// checkOne checks one package with the game and wants it OK.
func checkOne(t *testing.T, g *Game, dir string) *Skin {
	s := Check([]string{dir}, g)[0]
	if !s.OK() || len(s.Findings) != 0 {
		t.Fatalf("%s: %v", s.Name, s.Findings)
	}
	return s
}

func buildFiles(t *testing.T, g *Game, s *Skin) (*Built, map[string][]byte) {
	b, err := BuildSet(g, []content.CustomSkin{s.Skin})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range b.Source.Files {
		files[f.Name] = f.Data
	}
	return b, files
}

// The empty folder: a copy of Kindra's default skin as a skin of its own. Its Noun is the default's with only its
// own skinName and collectionItem (the tint, model, icons, everything else the default's); its item is The Nine's
// layout with its own derived catalog id, parent and names, the default's thumbnail and the shaper's two tags; the
// Doll ghost is the default's bytes; Kindra's 38 skinned events list it with the default's def; the shaper Noun's
// skin list holds it. No art: no file under the hero's folders.
func TestEmptyGame(t *testing.T) {
	g := game(t)
	sh := newShipped(t, g)
	s := checkOne(t, g, emptyPackage(t, "kindra_plain"))
	cs := s.Skin
	if cs.Art != nil || cs.Shaper != "PC_ShadowAssassin" || cs.Base != "shadow_assassin" || cs.BaseSkin != "shadowassassin_default" ||
		cs.BaseItem != "shadowassassin_thenine" || cs.CatalogID != content.SkinCatalogID("kindra_plain") || cs.Title != "Kindra (kindra_plain)" ||
		cs.Short != "plain" {
		t.Errorf("%+v", cs)
	}
	b, files := buildFiles(t, g, s)
	if len(files) != 3+38+1 || len(b.Source.Entries) != 3 {
		t.Errorf("%d files, %d entries", len(files), len(b.Source.Entries))
	}
	for name := range files {
		if strings.HasPrefix(strings.ToLower(name), "heroes/") {
			t.Errorf("an art file %s", name)
		}
	}
	old := sh.parse("Noun", sh.bin("shadow_assassin.Noun"))
	nv := sh.parse("Noun", files["AssetData/Binary/kindra_plain.Noun.bin"])
	for _, m := range sh.ts.Type("Noun").Members {
		x, y := memberJSON(old, m.Name), memberJSON(nv, m.Name)
		switch m.Name {
		case "skinName":
			if y != `"kindra_plain"` {
				t.Errorf("skinName %s", y)
			}
		case "collectionItem":
			if y != `"kindra_plain.CollectionItem"` {
				t.Errorf("collectionItem %s", y)
			}
		default:
			if x != y {
				t.Errorf("Noun %s: %s, the default's %s", m.Name, y, x)
			}
		}
	}
	layout := sh.parse("CollectionItem", sh.bin("shadowassassin_thenine.CollectionItem"))
	def := sh.parse("CollectionItem", sh.bin("shadow_assassin.CollectionItem"))
	iv := sh.parse("CollectionItem", files["AssetData/Binary/kindra_plain.CollectionItem.bin"])
	want := map[string]string{
		"catalogID":         fmt.Sprint(content.SkinCatalogID("kindra_plain")),
		"parentAsset":       `"kindra_plain.Noun"`,
		"longName":          `"kindra_plain!0x0d0712d6"`,
		"shortName":         `"kindra_plain!0x0b6a9b6a"`,
		"descriptionString": `"kindra_plain!0x816f907b"`,
		"thumbnailIcon":     memberJSON(def, "thumbnailIcon"),
		"tag":               `["ShadowAssassin.CollectionTag","Assassin.CollectionTag"]`,
	}
	for _, m := range sh.ts.Type("CollectionItem").Members {
		w, ok := want[m.Name]
		if !ok {
			w = memberJSON(layout, m.Name)
		}
		if got := memberJSON(iv, m.Name); got != w {
			t.Errorf("CollectionItem %s: %s, want %s", m.Name, got, w)
		}
	}
	if !bytes.Equal(files["AssetData/Binary/kindra_plain_DollGhost.Noun.bin"], sh.bin("shadow_assassin_DollGhost.Noun")) {
		t.Error("the Doll ghost isn't the default's")
	}
	et := sh.ts.Type("ServerEventDef")
	events := 0
	for name, data := range files {
		if !strings.HasSuffix(name, ".ServerEventDef.bin") {
			continue
		}
		events++
		o := sh.parse("ServerEventDef", sh.bin(strings.TrimSuffix(strings.TrimPrefix(name, "AssetData/Binary/"), ".bin")))
		n := sh.parse("ServerEventDef", data)
		for _, m := range et.Members {
			if m.Name != "SkinnedEvent" && memberJSON(o, m.Name) != memberJSON(n, m.Name) {
				t.Errorf("%s: %s changed", name, m.Name)
			}
		}
		ol, _ := o.Get("SkinnedEvent")
		nl, _ := n.Get("SkinnedEvent")
		ov, nv := ol.([]any), nl.([]any)
		last := nv[len(nv)-1].(*assetdata.Object)
		var defDef string
		for _, e := range ov {
			if memberJSON(e.(*assetdata.Object), "skin") == `"shadowassassin_default"` {
				defDef = memberJSON(e.(*assetdata.Object), "def")
			}
		}
		if len(nv) != len(ov)+1 || memberJSON(last, "skin") != `"kindra_plain"` || memberJSON(last, "def") != defDef {
			t.Errorf("%s: the new entry %s -> %s (%d of %d)", name, memberJSON(last, "skin"), memberJSON(last, "def"), len(nv), len(ov))
		}
	}
	if events != 38 {
		t.Errorf("%d events", events)
	}
	pn := sh.parse("Noun", files["AssetData/Binary/PC_ShadowAssassin.Noun.bin"])
	if l := memberJSON(pn, "skin"); !strings.HasSuffix(l, `,"kindra_plain.Noun"]`) {
		t.Errorf("the shaper Noun's skins %s", l)
	}
	if !strings.Contains(string(b.Locale), "0x0d0712d6 Kindra (kindra_plain)\r\n") {
		t.Error("the string table")
	}
}

// The texture swap: the drop knife.png (stripes across the middle, transparent elsewhere) gives the skin its own
// folder with the model copy and every texture and the card; only knife.dds differs from the shipped bytes, where the
// stripes are, and the packed package (knife.delta.png) builds the same version.
func TestSwapGame(t *testing.T) {
	g := game(t)
	sh := newShipped(t, g)
	s := checkOne(t, g, filepath.Join(fixtureDir(t), "good", "kindra_swap"))
	a := s.Skin.Art
	if a == nil || !a.Plain || len(a.Drops) != 1 || a.Drops[0].Texture != "knife.dds" || a.Drops[0].Delta || a.Folder != "swap" {
		t.Fatalf("%+v", s.Skin.Art.Drops)
	}
	_, files := buildFiles(t, g, s)
	shaper, _ := g.Shaper("kindra")
	hero, err := g.Archive(shaper.Archive)
	if err != nil {
		t.Fatal(err)
	}
	ts, _ := g.Textures(shaper)
	art := 0
	for name, data := range files {
		if !strings.HasPrefix(name, "Heroes/ShadowAssassin/swap/") {
			continue
		}
		art++
		base := strings.ToLower(filepath.Base(name))
		var src string
		for _, tx := range ts {
			if strings.ToLower(tx.Name) == base {
				src = tx.Path
			}
		}
		switch {
		case strings.HasSuffix(name, ".bmdl"):
			continue
		case strings.HasSuffix(base, "_purchase.dds"):
			src = shaper.Card
		}
		shipped, err := skins.ReadHeroFile(hero, src)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if base != "knife.dds" {
			if !bytes.Equal(data, shipped) {
				t.Errorf("%s isn't the shipped file", name)
			}
			continue
		}
		// knife.dds: the stripes where the drop is opaque, the shipped texels elsewhere (both through DXT5)
		w, h, got, err := dds.Decode(data)
		if err != nil {
			t.Fatal(err)
		}
		_, _, bpx, _ := dds.Decode(shipped)
		want := append([]byte(nil), bpx...)
		if err := skins.DropPixels(want, knifeSwap.pixels(), false); err != nil {
			t.Fatal(err)
		}
		in, _ := dds.ReadInfo(data)
		if w != 256 || h != 256 || in.Format != "dxt5" || in.Mips != 6 {
			t.Errorf("knife.dds %d x %d %s %d mips", w, h, in.Format, in.Mips)
		}
		diff, changed := 0, 0
		for i := 0; i < len(got); i += 4 {
			for k := 0; k < 3; k++ {
				d := int(got[i+k]) - int(want[i+k])
				diff += max(d, -d)
			}
			if !bytes.Equal(got[i:i+3], bpx[i:i+3]) {
				changed++
			}
		}
		if mean := float64(diff) / float64(3*w*h); mean > 3 || changed < 64*256/2 {
			t.Errorf("knife.dds: mean error %.2f against the drop over the shipped texels, %d texels changed", mean, changed)
		}
	}
	if art != 7 { // the model, five textures, the card
		t.Errorf("%d art files", art)
	}
	old := sh.parse("Noun", sh.bin("shadow_assassin.Noun"))
	nv := sh.parse("Noun", files["AssetData/Binary/kindra_swap.Noun.bin"])
	for _, m := range sh.ts.Type("Noun").Members {
		switch m.Name {
		case "skinName", "collectionItem", "modelPath", "modelKey", "iconData":
		default:
			if memberJSON(old, m.Name) != memberJSON(nv, m.Name) {
				t.Errorf("Noun %s changed", m.Name)
			}
		}
	}
	if mp := memberJSON(nv, "modelPath"); mp != `"Heroes/ShadowAssassin/swap/models/kindra_swap.bmdl"` {
		t.Errorf("modelPath %s", mp)
	}

	// pack: the whole drop becomes its difference to the base, which builds the same version
	out := t.TempDir()
	packed, err := Pack(s, g, out)
	if err != nil {
		t.Fatal(err)
	}
	if len(packed) != 1 || packed[0] != "knife.png -> knife.delta.png" {
		t.Errorf("%v", packed)
	}
	p, _ := Load(filepath.Join(out, "kindra_swap"))
	if !p.Has("knife.delta.png") || p.Has("knife.png") {
		t.Errorf("packed files %v", p.Drops)
	}
	_, _, dpx, err := skins.DecodePNG(p.Files["knife.delta.png"])
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(dpx); i += 4 {
		y := i / 4 / 256
		if dpx[i+3] != 0 && (y < 96 || y >= 160) {
			t.Fatalf("texel %d (row %d) changed outside the stripes", i/4, y)
		}
	}
}

// The kit: skin.json's texts, tint, recolours and a painted blade, a piece of our own geometry and the card from
// card.png build; the Noun takes the tint, the string table the texts.
func TestKitGame(t *testing.T) {
	g := game(t)
	sh := newShipped(t, g)
	s := checkOne(t, g, filepath.Join(fixtureDir(t), "good", "kindra_kit"))
	a := s.Skin.Art
	if a == nil || a.Paint == nil || a.Parts != PartsDir || a.Card != CardFile || a.Diffuse == (content.Recolor{}) ||
		a.Specular == (content.Recolor{}) || a.Icons != nil || s.Skin.Tint != [3]float32{1, 0.9, 0.8} {
		t.Fatalf("%+v %+v", s.Skin, a)
	}
	b, files := buildFiles(t, g, s)
	for _, f := range []string{"knife.dds", "Shadow_Assassin_D.dds", "Shadow_Assassin_S.dds", "fixture_parts_D.dds",
		"fixture_parts_S.dds", "fixture_parts_N.dds"} {
		if files["Heroes/ShadowAssassin/kit/textures/"+f] == nil {
			t.Errorf("no %s", f)
		}
	}
	nv := sh.parse("Noun", files["AssetData/Binary/kindra_kit.Noun.bin"])
	if tint := memberJSON(nv, "tintColor"); tint != "[1.0,0.9,0.8]" {
		t.Errorf("tint %s", tint)
	}
	if !strings.Contains(string(b.Locale), "0x0d0712d6 Fixture Kindra\r\n") || !strings.Contains(string(b.Locale), "0x0b6a9b6a Fixture\r\n") {
		t.Error("the string table")
	}
	// the card: the pattern inside the shipped card's one-pixel frame
	var card []byte
	for name, data := range files {
		if strings.HasSuffix(strings.ToLower(name), "_purchase.dds") {
			card = data
		}
	}
	w, h, px, err := dds.Decode(card)
	if err != nil || w != 64 || h != 128 {
		t.Fatalf("card %d x %d %v", w, h, err)
	}
	if c := px[4*(64*64+32) : 4*(64*64+32)+3]; c[0] < 230 || c[2] < 220 {
		t.Errorf("the card's centre %v, the diamond's white", c)
	}
}

// Without the game the version can't be made; with it the version is stable and the empty and swap fixtures'
// differ.
func TestVersionGame(t *testing.T) {
	g := game(t)
	a := checkOne(t, g, emptyPackage(t, "kindra_plain"))
	b := checkOne(t, g, emptyPackage(t, "kindra_plain"))
	c := checkOne(t, g, emptyPackage(t, "kindra_plainer"))
	if a.Version != b.Version || a.Version == c.Version || len(a.Version) != 64 {
		t.Errorf("%s %s %s", a.Version, b.Version, c.Version)
	}
}

// name.table: a skin whose string table id is a shipped table's is refused (the game's tables are named after their
// skins and assets, so the test gives the game one more table: none of build 854's is free of an asset of its name).
func TestNameTableGame(t *testing.T) {
	g := game(t)
	name := "kindra_tabled"
	pkg, err := dbpf.Parse(dbpf.WritePackage([]dbpf.NewEntry{{Type: 0x02FAC0B6, Group: 0x02FABF01,
		Instance: uint64(content.AssetID(name)), Data: []byte("# a table\r\n0x00000001 x\r\n")}}))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := assetdata.LoadLocale(pkg)
	if err != nil {
		t.Fatal(err)
	}
	g2 := &Game{Data: g.Data, AssetData: g.AssetData, Content: g.Content, Shapers: g.Shapers, shipped: g.shipped, loc: loc, folders: map[string]map[string]bool{},
		archives: g.archives, heroes: map[string][]byte{}, bases: map[string][]skins.BaseTexture{}}
	s := Check([]string{emptyPackage(t, name)}, g2)[0]
	if got := errorRules(s); len(got) != 1 || got[0] != RuleNameTable {
		t.Errorf("%v", s.Findings)
	}
	if s := Check([]string{emptyPackage(t, name)}, g)[0]; !s.OK() {
		t.Errorf("with the game's own tables: %v", s.Findings)
	}
}

// The recolours' and tint's lengths are checked (skin.json takes them as lists).
func TestSpecLengths(t *testing.T) {
	for js, want := range map[string]string{
		`{"tint": [1, 1]}`: RuleTintRange, `{"tint": [1, 1, 1, 1]}`: RuleTintRange, `{"tint": [0, 0.5, 1]}`: "",
		`{"recolor": {"card": {"hue": [1], "to": [3, 4]}}}`:                        RuleRecolorRange,
		`{"recolor": {"card": {"hue": [1, 2], "to": [3, 4], "chroma": [0.1]}}}`:    RuleRecolorRange,
		`{"recolor": {"card": {"hue": [1, 2]}}}`:                                   RuleRecolorRange,
		`{"recolor": {"card": {"hue": [1, 2], "to": [3, 4], "lift": 0}}}`:          RuleRecolorRange,
		`{"recolor": {"specular": {"hue": [1, 2], "to": [3, 4], "sat_add": 0.5}}}`: "",
	} {
		var s Spec
		if err := StrictJSON([]byte(js), &s); err != nil {
			t.Fatal(js, err)
		}
		var got []string
		for _, f := range checkSpec("kindra_x", &s) {
			got = append(got, f.Rule)
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: %v, want %q", js, got, want)
		}
	}
}

// set.unique by folder: kindra_gold and shadowassassin_gold both name heroes/ShadowAssassin/gold; another
// shaper's ember is another folder.
func TestSetFolderGame(t *testing.T) {
	g := game(t)
	set := Check([]string{emptyPackage(t, "kindra_gold"), emptyPackage(t, "shadowassassin_gold"), emptyPackage(t, "alpha_gold")}, g)
	if !set[0].OK() || strings.Join(errorRules(set[1]), ",") != RuleSetUnique || !set[2].OK() {
		t.Errorf("%v / %v / %v", set[0].Findings, set[1].Findings, set[2].Findings)
	}
	if f := Folder("kindra_ember", set[0].shaper(t, g)); f != "ember" {
		t.Errorf("folder %s", f)
	}
}

func (s *Skin) shaper(t *testing.T, g *Game) Shaper {
	sh, ok := g.Shaper(s.Shaper)
	if !ok {
		t.Fatalf("%s: no shaper %q", s.Name, s.Shaper)
	}
	return sh
}
