package skinc

import (
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/skins"
)

// SKINPKG3: an empty skin and a texture swap (diffuse.png: the body's diffuse map, stripes across its middle third)
// for every shaper skinc accepts, each built alone from build 854's files, and their structure: every member the
// base's but the skin's own ids and names; every skinned event list and per-skin noun list of the shaper carries the
// skin (and nothing else changed); the catalog takes the build; every path the built Nouns and model name resolves in
// the build or the hero archive. SKINFALL1: each build's fallback table is complete (fallbackComplete: every Noun and
// ServerEventDef it adds has exactly one pair, whose twin is a shipped asset) and holds what the shaper says
// (wantPairs: the Noun, the ghost, the per-skin nouns, no def). SKINPKG3_TABLE=<file> writes a line per shaper.
func TestEveryShaperGame(t *testing.T) {
	g := game(t)
	sh := newShipped(t, g)
	set, err := assetdata.FromSnap(sh.a)
	if err != nil {
		t.Fatal(err)
	}
	var events []event3
	for _, f := range set.Files("ServerEventDef") {
		o := sh.parse("ServerEventDef", sh.bin(f.Name+".ServerEventDef"))
		l, _ := mustGet(o, "SkinnedEvent").([]any)
		if len(l) == 0 {
			continue
		}
		e := event3{name: f.Name + ".ServerEventDef", skins: map[string]string{}}
		for _, x := range l { // the first entry of a skin is the client's (Savage_E_pre_firing_arrow_despair_effect lists savage_default twice)
			k := strings.ToLower(fmt.Sprint(mustGet(x.(*assetdata.Object), "skin")))
			if _, ok := e.skins[k]; !ok {
				e.skins[k] = fmt.Sprint(mustGet(x.(*assetdata.Object), "def"))
			}
			e.n++
		}
		events = append(events, e)
	}
	catalog := sh.bin(strings.TrimSuffix(strings.TrimPrefix(botprofiles.Catalog, "AssetData/Binary/"), ".bin"))
	var table []string
	accepted := 0
	for _, s := range g.Shapers {
		if s.Why != "" {
			table = append(table, fmt.Sprintf("%s\t%s\trefused: %s", s.Key, s.Title, s.Why))
			continue
		}
		accepted++
		if s.Room() == 0 {
			table = append(table, fmt.Sprintf("%s\t%s\tno room: %d shipped skins (the five-skin limit)", s.Key, s.Title, s.Shipped))
			continue
		}
		t.Run(s.Key, func(t *testing.T) {
			if g.DefaultAudio(s) { // the audio case: build 854's default skins keep their banks in shared
				t.Error("the default skin has banks in its own folder")
			}
			var evs []event3
			for _, e := range events {
				if _, ok := e.skins[strings.ToLower(s.BaseSkin)]; ok {
					evs = append(evs, e)
				}
			}
			nouns, err := skins.SkinNounsOf(g.AssetData, "x", s.Base, s.BaseSkin)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := g.Archive(s.Archive)
			if err != nil {
				t.Fatal(err)
			}
			names, _ := skins.ArchiveNames(raw)
			inHero := map[string]bool{}
			for _, n := range names {
				inHero[strings.ToLower(n)] = true
			}
			lists := map[string]bool{}
			for _, n := range nouns {
				lists[strings.ToLower(n.List)] = true
			}

			// the empty skin
			empty := resolveOne(t, g, emptyPackage(t, s.Key+"_sp3e"))
			if empty.Art != nil {
				t.Fatal("the empty skin has art")
			}
			b, err := BuildSet(g, []content.CustomSkin{empty})
			if err != nil {
				t.Fatal(err)
			}
			files := checkBuilt(t, sh, s, empty.Name, b, evs, nouns, catalog, inHero)
			for name := range files {
				if strings.HasPrefix(strings.ToLower(name), "heroes/") {
					t.Errorf("the empty skin writes %s", name)
				}
			}
			want := 3 + len(evs) + 1 + len(lists) + len(uniqueVariants(nouns))
			if len(files) != want {
				t.Errorf("empty: %d files, want %d", len(files), want)
			}
			// SKINFALL1: the fallback table is complete (its Noun, ghost and per-skin nouns, no def)
			emptyTable := fallbackComplete(t, sh, b)[empty.Name]
			wantPairs(t, sh, empty, emptyTable, nouns)
			nv := sh.parse("Noun", files["AssetData/Binary/"+empty.Name+".Noun.bin"])
			old := sh.parse("Noun", sh.bin(s.Base+".Noun"))
			for _, m := range sh.ts.Type("Noun").Members {
				switch m.Name {
				case "skinName", "collectionItem":
				default:
					if memberJSON(old, m.Name) != memberJSON(nv, m.Name) {
						t.Errorf("empty: Noun %s changed", m.Name)
					}
				}
			}

			// the texture swap
			body, err := g.Body(s)
			if err != nil {
				t.Fatal(err)
			}
			ts, err := g.Textures(s)
			if err != nil {
				t.Fatal(err)
			}
			var dt skins.BaseTexture
			for _, x := range ts {
				if strings.EqualFold(x.Name, body.Diffuse) {
					dt = x
				}
			}
			if dt.Name == "" {
				t.Fatalf("the body's diffuse %s isn't a base texture", body.Diffuse)
			}
			dir := emptyPackage(t, s.Key+"_sp3s")
			if err := os.WriteFile(filepath.Join(dir, "diffuse.png"), stripes(t, dt.W, dt.H), 0o644); err != nil {
				t.Fatal(err)
			}
			swap := resolveOne(t, g, dir)
			if swap.Art == nil || len(swap.Art.Drops) != 1 || !strings.EqualFold(swap.Art.Drops[0].Texture, body.Diffuse) {
				t.Fatalf("swap: %+v", swap.Art)
			}
			b, err = BuildSet(g, []content.CustomSkin{swap})
			if err != nil {
				t.Fatal(err)
			}
			files = checkBuilt(t, sh, s, swap.Name, b, evs, nouns, catalog, inHero)
			wantPairs(t, sh, swap, fallbackComplete(t, sh, b)[swap.Name], nouns) // SKINFALL1: art adds no asset to swap
			hd := strings.Join(strings.Split(skins.SlashPath(s.ModelPath), "/")[:2], "/")
			skinDir := hd + "/" + swap.Art.Folder + "/"
			art, changed := 0, 0
			for name, data := range files {
				if !strings.HasPrefix(strings.ToLower(name), "heroes/") {
					continue
				}
				if !strings.HasPrefix(name, skinDir) {
					t.Errorf("swap: %s outside %s", name, skinDir)
				}
				art++
				base := path.Base(name)
				src := ""
				for _, x := range ts {
					if strings.EqualFold(x.Name, base) {
						src = x.Path
					}
				}
				switch {
				case strings.HasSuffix(name, ".bmdl"):
					checkModelCopy(t, raw, s.ModelPath, data, hd, skinDir)
					continue
				case strings.EqualFold(base, path.Base(skins.SlashPath(s.Card))):
					src = s.Card
				}
				if src == "" {
					t.Errorf("swap: %s is no base texture or the card", name)
					continue
				}
				shipped, err := skins.ReadHeroFile(raw, src)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(data, shipped) {
					changed++
					if !strings.EqualFold(base, body.Diffuse) {
						t.Errorf("swap: %s isn't the shipped file", name)
					}
				}
			}
			if changed != 1 || art != 2+len(ts) {
				t.Errorf("swap: %d art files (want the model, %d textures, the card), %d changed", art, len(ts), changed)
			}
			nv = sh.parse("Noun", files["AssetData/Binary/"+swap.Name+".Noun.bin"])
			for _, m := range sh.ts.Type("Noun").Members {
				switch m.Name {
				case "skinName", "collectionItem", "modelPath", "modelKey", "iconData":
				default:
					if memberJSON(old, m.Name) != memberJSON(nv, m.Name) {
						t.Errorf("swap: Noun %s changed", m.Name)
					}
				}
			}
			var ln []string
			for _, n := range nouns {
				ln = append(ln, strings.TrimSuffix(n.List, ".Noun")+"/"+strings.TrimSuffix(n.Variant, ".Noun"))
			}
			table = append(table, fmt.Sprintf("%s\t%s\tok: %d events, nouns [%s], body mesh %d material %d %s, room %d, fallback %s",
				s.Key, s.Title, len(evs), strings.Join(ln, " "), body.Mesh, body.Material, body.Diffuse, s.Room(),
				emptyTable.Describe()))
		})
	}
	if accepted < 30 {
		t.Errorf("only %d shapers accepted", accepted)
	}
	if out := os.Getenv("SKINPKG3_TABLE"); out != "" {
		sort.Strings(table)
		if err := os.WriteFile(out, []byte(strings.Join(table, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// resolveOne loads and resolves one package with the game and wants no error (the five-skin limit is the set's, not
// checked here; the caller leaves out Freia, who has no room).
func resolveOne(t *testing.T, g *Game, dir string) content.CustomSkin {
	t.Helper()
	p, fs := Load(dir)
	if Errors(fs) > 0 {
		t.Fatalf("%s: %v", dir, fs)
	}
	cs, rfs := Resolve(p, g)
	if Errors(rfs) > 0 {
		t.Fatalf("%s: %v", p.Name, rfs)
	}
	return cs
}

func uniqueVariants(nouns []skins.SkinNoun) map[string]bool {
	out := map[string]bool{}
	for _, n := range nouns {
		out[strings.ToLower(n.Variant)] = true
	}
	return out
}

// checkBuilt checks a one-skin build of shaper s against the shipped data and returns its files by name.
func checkBuilt(t *testing.T, sh *shippedData, s Shaper, name string, b *Built, evs []event3, nouns []skins.SkinNoun,
	catalog []byte, inHero map[string]bool) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	for _, f := range b.Source.Files {
		if _, ok := files[f.Name]; ok {
			t.Errorf("%s written twice", f.Name)
		}
		files[f.Name] = f.Data
	}
	bin := func(asset string) []byte { return files["AssetData/Binary/"+asset+".bin"] }
	// the item: the layout's members but ours; the default's tag and archetype
	layout := sh.parse("CollectionItem", sh.bin(s.BaseItem+".CollectionItem"))
	iv := sh.parse("CollectionItem", bin(name+".CollectionItem"))
	def := sh.parse("CollectionItem", sh.bin(fmt.Sprint(mustGet(sh.parse("Noun", sh.bin(s.Base+".Noun")), "collectionItem"))))
	for _, m := range sh.ts.Type("CollectionItem").Members {
		switch m.Name {
		case "catalogID", "parentAsset", "longName", "shortName", "descriptionString", "thumbnailIcon":
		case "tag":
			dt, _ := mustGet(def, "tag").([]any)
			it, _ := mustGet(iv, "tag").([]any)
			if len(it) != 2 || it[0] != dt[0] {
				t.Errorf("%s: tags %v of %v", name, it, dt)
			}
		default:
			if memberJSON(layout, m.Name) != memberJSON(iv, m.Name) {
				t.Errorf("%s: item %s changed", name, m.Name)
			}
		}
	}
	if memberJSON(iv, "parentAsset") != `"`+name+`.Noun"` {
		t.Errorf("%s: parentAsset %s", name, memberJSON(iv, "parentAsset"))
	}
	if !bytes.Equal(bin(name+"_DollGhost.Noun"), sh.bin(s.Base+"_DollGhost.Noun")) {
		t.Errorf("%s: the Doll ghost isn't the default's", name)
	}
	// the events: each list of the base skin carries the skin with the base's def, nothing else changed
	for _, e := range evs {
		data := bin(e.name)
		if data == nil {
			t.Errorf("%s: no %s", name, e.name)
			continue
		}
		o := sh.parse("ServerEventDef", sh.bin(e.name))
		n := sh.parse("ServerEventDef", data)
		for _, m := range sh.ts.Type("ServerEventDef").Members {
			if m.Name != "SkinnedEvent" && memberJSON(o, m.Name) != memberJSON(n, m.Name) {
				t.Errorf("%s: %s: %s changed", name, e.name, m.Name)
			}
		}
		nl, _ := mustGet(n, "SkinnedEvent").([]any)
		last := nl[len(nl)-1].(*assetdata.Object)
		if len(nl) != e.n+1 || memberJSON(last, "skin") != `"`+name+`"` ||
			fmt.Sprint(mustGet(last, "def")) != e.skins[strings.ToLower(s.BaseSkin)] {
			t.Errorf("%s: %s's new entry %s -> %s", name, e.name, memberJSON(last, "skin"), memberJSON(last, "def"))
		}
	}
	events := 0
	for f := range files {
		if strings.HasSuffix(f, ".ServerEventDef.bin") {
			events++
		}
	}
	if events != len(evs) {
		t.Errorf("%s: %d events written, %d list the base skin", name, events, len(evs))
	}
	// the per-skin nouns: the copy is the variant but its skinName; every list holds it last
	for _, n := range nouns {
		cp := skins.SkinNounName(name, n.Variant)
		v := sh.parse("Noun", sh.bin(n.Variant))
		c := sh.parse("Noun", bin(cp))
		for _, m := range sh.ts.Type("Noun").Members {
			if m.Name != "skinName" && memberJSON(v, m.Name) != memberJSON(c, m.Name) {
				t.Errorf("%s: %s: %s changed", name, cp, m.Name)
			}
		}
		if memberJSON(c, "skinName") != `"`+name+`"` {
			t.Errorf("%s: %s's skinName %s", name, cp, memberJSON(c, "skinName"))
		}
		ol := memberJSON(sh.parse("Noun", sh.bin(n.List)), "skin")
		nl := memberJSON(sh.parse("Noun", bin(n.List)), "skin")
		if nl != strings.TrimSuffix(ol, "]")+`,"`+cp+`"]` {
			t.Errorf("%s: %s's list %s (shipped %s)", name, n.List, nl, ol)
		}
	}
	// the shaper Noun's skin list ends with it
	parent := fmt.Sprint(mustGet(sh.parse("Noun", sh.bin(s.Base+".Noun")), "parentNoun"))
	if l := memberJSON(sh.parse("Noun", bin(parent)), "skin"); !strings.HasSuffix(l, `,"`+name+`.Noun"]`) {
		t.Errorf("%s: %s's skins %s", name, parent, l)
	}
	// the catalog takes the build
	if _, err := botprofiles.MergeCatalog(catalog, []botprofiles.CatalogSource{b.Source}); err != nil {
		t.Errorf("%s: %v", name, err)
	}
	// every hero path a built Noun names resolves in the build or the hero archive
	resolves := func(p string) bool {
		p = skins.SlashPath(p)
		if _, ok := files[p]; ok {
			return true
		}
		for f := range files {
			if strings.EqualFold(f, p) {
				return true
			}
		}
		return inHero[strings.ToLower(p)]
	}
	for f, data := range files {
		if _, ok := sh.byName[strings.ToLower(f)]; ok || !strings.HasSuffix(f, ".Noun.bin") {
			continue // a shipped Noun rewritten (the shaper's, a list noun) keeps its paths (PC_warlockKnight.Noun names a model no archive has)
		}
		o := sh.parse("Noun", data)
		var ps []string
		walkStrings(mustGet(o, "modelPath"), &ps)
		walkStrings(mustGet(o, "iconData"), &ps)
		for _, p := range ps {
			low := strings.ToLower(skins.SlashPath(p))
			if strings.HasPrefix(low, "heroes/"+strings.ToLower(strings.Split(skins.SlashPath(s.ModelPath), "/")[1])+"/") && !resolves(p) {
				t.Errorf("%s: %s names %s, in neither the build nor the hero archive", name, f, p)
			}
		}
	}
	return files
}

// event3 is a skinned event: its name and its list (skin, lower case -> def).
type event3 struct {
	name  string
	skins map[string]string
	n     int // the list's length
}

func walkStrings(v any, out *[]string) {
	switch x := v.(type) {
	case string:
		if x != "" {
			*out = append(*out, x)
		}
	case *assetdata.Object:
		for _, k := range x.Keys() {
			y, _ := x.Get(k)
			walkStrings(y, out)
		}
	case []any:
		for _, y := range x {
			walkStrings(y, out)
		}
	}
}

// checkModelCopy: the model copy is the shipped model with every texture path under the hero's folder moved into
// the skin's (its hash with it) and everything else as shipped; the moved paths are in the build (checked by the
// caller through the art count).
func checkModelCopy(t *testing.T, hero []byte, modelPath string, data []byte, hd, skinDir string) {
	t.Helper()
	shipped, err := skins.ReadHeroFile(hero, modelPath)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := bmdl.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	model, _ := tree.Root.F["model"].(*bmdl.Node)
	mats, _ := model.F["materials"].([]*bmdl.Node)
	for _, m := range mats {
		texs, _ := m.F["textures"].([]*bmdl.Node)
		for _, tx := range texs {
			p, _ := tx.F["path"].(string)
			if !strings.HasPrefix(p, skinDir) {
				if strings.HasPrefix(strings.ToLower(skins.SlashPath(p)), strings.ToLower(hd)+"/") {
					t.Errorf("the model copy still names %s", p)
				}
				continue
			}
			tx.F["path"] = "" // compared blank: the shipped model's hero paths are blanked too
			tx.F["path_hash"] = uint32(0)
		}
	}
	// compare with the shipped model after blanking the same paths in it
	st, err := bmdl.Parse(shipped)
	if err != nil {
		t.Fatal(err)
	}
	sm, _ := st.Root.F["model"].(*bmdl.Node)
	for _, m := range sm.F["materials"].([]*bmdl.Node) {
		texs, _ := m.F["textures"].([]*bmdl.Node)
		for _, tx := range texs {
			p, _ := tx.F["path"].(string)
			if strings.HasPrefix(strings.ToLower(skins.SlashPath(p)), strings.ToLower(hd)+"/") {
				tx.F["path"] = ""
				tx.F["path_hash"] = uint32(0)
			}
		}
	}
	a, err := bmdl.Write(tree)
	if err != nil {
		t.Fatal(err)
	}
	b, err := bmdl.Write(st)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Error("the model copy differs from the shipped model beyond its texture paths")
	}
}

// stripes is a w x h PNG: opaque magenta stripes across the middle third, transparent elsewhere.
func stripes(t *testing.T, w, h int) []byte {
	px := make([]byte, 4*w*h)
	for y := h / 3; y < 2*h/3; y++ {
		if (y/8)%2 != 0 {
			continue
		}
		for x := 0; x < w; x++ {
			copy(px[4*(y*w+x):], []byte{255, 0, 255, 255})
		}
	}
	b, err := skins.EncodePNG(w, h, px)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A set folder of three empty skins of three shapers with per-skin nouns or a lifted refusal (Nissa, Flin, Zeri)
// and a refused one (Weaver): the three are OK, build together, the catalog takes them, and Nissa's pet copy (in two
// lists) is written once.
func TestSetOfShapersGame(t *testing.T) {
	g := game(t)
	root := t.TempDir()
	for _, n := range []string{"nissa_sp3", "hutank_sp3", "zeri_sp3", "weaver_sp3", ".hidden"} {
		if err := os.Mkdir(filepath.Join(root, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	dirs, err := packageDirs(opts{setDir: root})
	if err != nil {
		t.Fatal(err)
	}
	checked := Check(dirs, g)
	set := OKSkins(checked)
	var names []string
	for _, s := range set {
		names = append(names, s.Name)
	}
	refused := false
	for _, s := range checked {
		refused = refused || (s.Name == "weaver_sp3" && strings.Join(errorRules(s), ",") == RuleShaperRefused)
	}
	if strings.Join(names, ",") != "hutank_sp3,nissa_sp3,zeri_sp3" || !refused {
		t.Fatalf("%v", names)
	}
	b, err := BuildSet(g, set)
	if err != nil {
		t.Fatal(err)
	}
	sh := newShipped(t, g)
	catalog := sh.bin(strings.TrimSuffix(strings.TrimPrefix(botprofiles.Catalog, "AssetData/Binary/"), ".bin"))
	if _, err := botprofiles.MergeCatalog(catalog, []botprofiles.CatalogSource{b.Source}); err != nil {
		t.Fatal(err)
	}
	// Nissa's pet copy is in both of its lists, written once
	n := 0
	for _, f := range b.Source.Files {
		if f.Name == "AssetData/Binary/"+skins.SkinNounName("nissa_sp3", "highhuntresspet.Noun")+".bin" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Nissa's pet copy written %d times", n)
	}
	// SKINFALL1: the set's table, each skin's pairs its own (Nissa's pet copy one pair)
	table := fallbackComplete(t, sh, b)
	for _, cs := range set {
		nouns, err := skins.SkinNounsOf(g.AssetData, cs.Name, cs.Base, cs.BaseSkin)
		if err != nil {
			t.Fatal(err)
		}
		wantPairs(t, sh, cs, table[cs.Name], nouns)
	}
}

// The server (ServerSkins, without game files) and the compiler find the same shaper for every prefix a skin's name
// may start with: the key, the display name and the class without PC_ (Salous: salousthepenitent, salous, penitent).
func TestServerShaperMatchGame(t *testing.T) {
	g := game(t)
	n := 0
	for _, s := range g.Shapers {
		if s.Why != "" {
			continue
		}
		for _, pre := range []string{s.Key, s.Name, s.Alias} {
			if pre == "" {
				continue
			}
			n++
			name := pre + "_x"
			gs, ok := g.ShaperOfName(name)
			cs, ok2 := contentShaper(g.Content, &Package{Name: name})
			if !ok || !ok2 || gs.Class != s.Class || cs.Name != s.Class {
				t.Errorf("%s: the compiler %s %v, the server %s %v, want %s", name, gs.Class, ok, cs.Name, ok2, s.Class)
			}
		}
	}
	if s, _ := g.Shaper("penitent"); s.Key != "salousthepenitent" {
		t.Errorf("penitent: %+v", s)
	}
	if n < 70 {
		t.Errorf("%d prefixes", n)
	}
}
