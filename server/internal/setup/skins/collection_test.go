package skins

import (
	"fmt"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

func newGame(t *testing.T, assetData []byte) *game {
	t.Helper()
	a, err := snap.Parse(assetData)
	if err != nil {
		t.Fatal(err)
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		t.Fatal(err)
	}
	g := &game{a: a, byName: map[string]snap.Entry{}, ts: ts}
	for _, e := range a.Entries {
		g.byName[strings.ToLower(e.Name)] = e
	}
	return g
}

// listSkins are two made-up custom skins of Kindra (the list needs only their names and base).
var listSkins = []content.CustomSkin{
	{Name: "shadowassassin_listone", Base: "shadow_assassin", Shaper: "PC_ShadowAssassin"},
	{Name: "shadowassassin_listtwo", Base: "shadow_assassin", Shaper: "PC_ShadowAssassin"},
}

// COLLSKIN: PC_ShadowAssassin.Noun's skin list gets every custom skin after the shipped three, in the set's
// order, and nothing else of the Noun changes; a skin listed already, or more than five, is refused.
func TestShaperSkinListsGame(t *testing.T) {
	g := newGame(t, testgame.Read(t, "AssetData.snap"))
	files, err := g.shaperSkinLists(listSkins)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Name != binPath("PC_ShadowAssassin.Noun") {
		t.Fatalf("files %v, want only PC_ShadowAssassin.Noun", names(files))
	}
	nt := g.ts.Type("Noun")
	_, old, _, err := g.parse("Noun", "PC_ShadowAssassin.Noun")
	if err != nil {
		t.Fatal(err)
	}
	nv, err := g.ts.ParseExact(nt, files[0].Data)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range nt.Members {
		if m.Name != "skin" && member(old, m.Name) != member(nv, m.Name) {
			t.Errorf("%s changed: %s -> %s", m.Name, member(old, m.Name), member(nv, m.Name))
		}
	}
	raw, _ := nv.Get("skin")
	list, _ := raw.([]any)
	want := []string{"shadow_assassin.Noun", "shadowassassin_thenine.Noun", "shadowassassin_alchemist.Noun"}
	for _, s := range listSkins {
		want = append(want, s.Noun())
	}
	if len(list) != len(want) {
		t.Fatalf("skin list %v, want %v", list, want)
	}
	for i, w := range want {
		if !strings.EqualFold(list[i].(string), w) {
			t.Errorf("skin %d: %v, want %s", i, list[i], w)
		}
	}
	if len(want) > MaxShaperSkins {
		t.Errorf("%d skins, more than the details view shows", len(want))
	}

	// refusals: a skin twice (the same Noun listed again), more than five
	twice := append(append([]content.CustomSkin(nil), listSkins...), listSkins[0])
	if _, err := g.shaperSkinLists(twice); err == nil {
		t.Error("a skin twice: taken")
	}
	var many []content.CustomSkin // the shipped three and three of ours
	for i := 0; i < MaxShaperSkins-3+1; i++ {
		c := listSkins[0]
		c.Name = c.Name + "_x" + string(rune('a'+i))
		many = append(many, c)
	}
	if _, err := g.shaperSkinLists(many[:len(many)-1]); err != nil {
		t.Errorf("five skins: %v", err)
	}
	if _, err := g.shaperSkinLists(many); err == nil || !strings.Contains(err.Error(), "at most 5") {
		t.Errorf("six skins: %v", err)
	}
}

// PortraitName is the bake's name: the skin Noun's asset name, lower-case, as the shipped cache holds
// "portraits/shadowassassin_thenine.tga".
func TestPortraitName(t *testing.T) {
	for _, s := range listSkins {
		if got, want := PortraitName(s), "portraits/"+strings.ToLower(strings.TrimSuffix(s.Noun(), ".Noun"))+".tga"; got != want {
			t.Errorf("%s: %s, want %s", s.Name, got, want)
		}
	}
}

func names(fs []snap.File) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return out
}

// The Collection's details row (exepatch's skinrow shows the list's first entry too): each of build 854's shapers,
// the collection items of type shaper, has its default skin, the item's own Noun, first in its Noun's skin list,
// fits the row with its shipped skins, and every skin of the list has the row's picture (purchaseIcon). Logs the
// skins per shaper.
func TestSkinRowEveryShaperGame(t *testing.T) {
	g := newGame(t, testgame.Read(t, "AssetData.snap"))
	const pre, post = "assetdata/binary/", ".collectionitem.bin"
	lists := map[string][]string{}
	for name := range g.byName {
		if !strings.HasPrefix(name, pre) || !strings.HasSuffix(name, post) {
			continue
		}
		_, item, _, err := g.parse("CollectionItem", strings.TrimSuffix(strings.TrimPrefix(name, pre), ".bin"))
		if err != nil {
			t.Fatal(err)
		}
		if member(item, "type") != `"shaper"` {
			continue
		}
		p, _ := item.Get("parentAsset")
		def, _ := p.(string)
		_, noun, _, err := g.parse("Noun", def)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		p, _ = noun.Get("parentNoun")
		parent, _ := p.(string)
		_, shaper, _, err := g.parse("Noun", parent)
		if err != nil {
			t.Errorf("%s (%s): %v", name, def, err)
			continue
		}
		raw, _ := shaper.Get("skin")
		list, _ := raw.([]any)
		var row []string
		for _, el := range list {
			row = append(row, fmt.Sprint(el))
			_, n, _, err := g.parse("Noun", fmt.Sprint(el))
			if err != nil {
				t.Errorf("%s: %v", parent, err)
				continue
			}
			raw, _ := n.Get("iconData")
			icons, _ := raw.(*assetdata.Object)
			if icons == nil {
				t.Errorf("%s: %s has no iconData", parent, el)
				continue
			}
			if icon := member(icons, "purchaseIcon"); !strings.Contains(icon, ".") {
				t.Errorf("%s: %s has no row picture: %s", parent, el, icon)
			}
		}
		if len(row) == 0 || !strings.EqualFold(row[0], def) {
			t.Errorf("%s: skin list %v, want %s first", parent, row, def)
		}
		if len(row) > MaxShaperSkins {
			t.Errorf("%s: %d skins", parent, len(row))
		}
		lists[parent] = row
	}
	if len(lists) != 42 {
		t.Errorf("%d shapers, want 42", len(lists))
	}
	for p, r := range lists {
		t.Logf("%d %s %v", len(r), p, r)
	}
}
