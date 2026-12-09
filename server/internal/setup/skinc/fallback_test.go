package skinc

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
)

// fallbackComplete (SKINFALL1) holds a build's fallback table against what the build writes, read on its own from
// the files (not from the build's own check): every Noun and ServerEventDef the build adds (an AssetData file the
// shipped archive lacks) has exactly one pair in the table, every pair's asset is such a file, every twin a shipped
// asset of the same class, every id the FNV-1 of the name (content.AssetID), and every new asset of another class a
// CollectionItem (no message names one). It returns each skin's pairs by name.
func fallbackComplete(t *testing.T, sh *shippedData, b *Built) map[string]skinset.FallbackSkin {
	t.Helper()
	bySkin := map[string]skinset.FallbackSkin{}
	pairs := map[string][]skinset.FallbackPair{}
	if len(b.Fallback) != len(b.Skins) {
		t.Errorf("the table has %d skins, the build %d", len(b.Fallback), len(b.Skins))
	}
	for i, s := range b.Fallback {
		if i < len(b.Skins) && s.Name != b.Skins[i].Name {
			t.Errorf("the table's skin %d is %s, the build's %s", i, s.Name, b.Skins[i].Name)
		}
		bySkin[s.Name] = s
		for _, p := range s.Pairs {
			pairs[strings.ToLower(p.Asset)] = append(pairs[strings.ToLower(p.Asset)], p)
			if p.AssetID != content.AssetID(p.Asset) || p.TwinID != content.AssetID(p.Twin) {
				t.Errorf("%s: %s -> %s: ids %08x %08x", s.Name, p.Asset, p.Twin, p.AssetID, p.TwinID)
			}
			if _, ok := sh.byName[strings.ToLower("AssetData/Binary/"+p.Twin+".bin")]; !ok {
				t.Errorf("%s: %s's twin %s isn't shipped", s.Name, p.Asset, p.Twin)
			}
			cls := func(n string) string { return strings.ToLower(n[strings.LastIndex(n, ".")+1:]) }
			if cls(p.Asset) != cls(p.Twin) {
				t.Errorf("%s: %s's twin %s is of another class", s.Name, p.Asset, p.Twin)
			}
		}
	}
	added := map[string]bool{}
	for _, f := range b.Source.Files {
		low := strings.ToLower(f.Name)
		if !strings.HasPrefix(low, "assetdata/binary/") {
			if !strings.HasPrefix(low, "heroes/") {
				t.Errorf("the build writes %s, outside AssetData and the hero folders", f.Name)
			}
			continue
		}
		if _, ok := sh.byName[low]; ok {
			continue // a shipped asset rewritten
		}
		asset := strings.TrimSuffix(f.Name[len("AssetData/Binary/"):], ".bin")
		added[strings.ToLower(asset)] = true
		switch {
		case strings.HasSuffix(low, ".noun.bin"), strings.HasSuffix(low, ".servereventdef.bin"):
			if n := len(pairs[strings.ToLower(asset)]); n != 1 {
				t.Errorf("the build adds %s with %d pairs", asset, n)
			}
		case strings.HasSuffix(low, ".collectionitem.bin"):
		default:
			t.Errorf("the build adds %s, of a class the table has no rule for", asset)
		}
	}
	for a := range pairs {
		if !added[a] {
			t.Errorf("a pair names %s, which the build doesn't add", a)
		}
	}
	return bySkin
}

// wantPairs checks one skin's pairs by kind against what its shaper and its events say: the Noun -> the default
// skin Noun, the ghost -> the default's ghost, one pair per per-skin noun copy -> its variant, one per own event def
// -> the default skin's def of the event (from the shipped event's list).
func wantPairs(t *testing.T, sh *shippedData, cs content.CustomSkin, fb skinset.FallbackSkin, nouns []skins.SkinNoun) {
	t.Helper()
	n, g, v, d := fb.Counts()
	if n != 1 || g != 1 || v != len(uniqueVariants(nouns)) || d != len(cs.Events) || len(fb.Pairs) != n+g+v+d {
		t.Errorf("%s: %s, want %d per-skin nouns and %d defs", cs.Name, fb.Describe(), len(uniqueVariants(nouns)), len(cs.Events))
	}
	twin := map[string]string{} // asset (lower case) -> want twin (lower case)
	twin[strings.ToLower(cs.Noun())] = strings.ToLower(cs.Base + ".Noun")
	twin[strings.ToLower(cs.Ghost())] = strings.ToLower(cs.Base + "_DollGhost.Noun")
	for _, x := range nouns {
		twin[strings.ToLower(skins.SkinNounName(cs.Name, x.Variant))] = strings.ToLower(x.Variant)
	}
	for _, ev := range cs.Events {
		o := sh.parse("ServerEventDef", sh.bin(ev.Event+".ServerEventDef"))
		l, _ := mustGet(o, "SkinnedEvent").([]any)
		def := ""
		for _, x := range l {
			if strings.EqualFold(fmt.Sprint(mustGet(x.(*assetdata.Object), "skin")), cs.BaseSkin) && def == "" {
				def = fmt.Sprint(mustGet(x.(*assetdata.Object), "def"))
			}
		}
		twin[strings.ToLower(ev.Def+".ServerEventDef")] = strings.ToLower(def)
	}
	for _, p := range fb.Pairs {
		if w, ok := twin[strings.ToLower(p.Asset)]; !ok || w != strings.ToLower(p.Twin) {
			t.Errorf("%s: %s (%s) -> %s, want %q", cs.Name, p.Asset, p.Kind, p.Twin, w)
		}
	}
}

// Build 854: the fixtures with events of their own (SKINFX's rule forms of Kindra and Basko, the format-1 kindra_fx)
// built as one set: the table is complete, each def pair names the default skin's def of its event, and the table
// writes and reads back (skinset's rule).
func TestFallbackFixturesGame(t *testing.T) {
	g := game(t)
	sh := newShipped(t, g)
	good := filepath.Join(fixtureDir(t), "good")
	var list []content.CustomSkin
	for _, n := range []string{"basko_fxrules", "kindra_fx", "kindra_fxrules"} {
		list = append(list, resolveOne(t, g, filepath.Join(good, n)))
	}
	b, err := BuildSet(g, list)
	if err != nil {
		t.Fatal(err)
	}
	table := fallbackComplete(t, sh, b)
	defs := 0
	var f skinset.Fallback
	for _, cs := range list {
		nouns, err := skins.SkinNounsOf(g.AssetData, cs.Name, cs.Base, cs.BaseSkin)
		if err != nil {
			t.Fatal(err)
		}
		fb := table[cs.Name]
		wantPairs(t, sh, cs, fb, nouns)
		_, _, _, d := fb.Counts()
		defs += d
		fb.Version = strings.Repeat("a", 64)
		f.Skins = append(f.Skins, fb)
		t.Logf("%s: %s", cs.Name, fb.Describe())
	}
	if defs == 0 {
		t.Error("no def pairs: the fixtures have events of their own")
	}
	back, err := skinset.ParseFallback(f.Text(skinset.FallbackComment...))
	if err != nil || len(back.Skins) != len(f.Skins) {
		t.Fatalf("the table back: %v", err)
	}
	for i := range back.Skins {
		if fmt.Sprint(back.Skins[i]) != fmt.Sprint(f.Skins[i]) {
			t.Errorf("read back %+v, wrote %+v", back.Skins[i], f.Skins[i])
		}
	}
}
