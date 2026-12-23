package moviepatch

import (
	"bytes"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
	"dawngate/server/internal/store"
)

func TestLoadoutsTags(t *testing.T) {
	// DefineSprite 2000, DoABC "loadoutshapers", SymbolClass 2000 -> LoadoutShapers, PlaceObject3 at depth 2000, no name
	sp := Loadouts
	tags, err := tagsOf(sp.Tags, 0, len(sp.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(sp.Tags) {
		t.Fatalf("loadouts_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := sp.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00loadoutshapers\x00")) {
		t.Errorf("DoABC %x…: not lazy and named loadoutshapers", d[:16])
	}
	ps, err := pairs(sp.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{sp.CharID, sp.Class}) {
		t.Errorf("SymbolClass %+v, %v: want %d -> %s", ps, err, sp.CharID, sp.Class)
	}
	d := sp.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(sp.Depth, sp.CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, sp.CharID, sp.Depth)
	}
	abc := sp.Tags[tags[1].start:tags[1].end]
	// what it uses of the screen (maxis.Perks) and its tab list, and what it shows
	for _, s := range []string{"mcLoadoutList", "LoadoutsData", "getRendererAt", "selectedIndex",
		"scaleform.clik.events.ButtonEvent", "buttonClick", "$Body", "All shapers", "Amarynth", "Zeri"} {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC lacks %q", s)
		}
	}
	// it needs no connection: the page ids say the shaper
	for _, s := range []string{"Socket", "ServerChannel", "dgchannel.json", "ChatManager", "URLLoader"} {
		if bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC holds %q", s)
		}
	}
	once, err := sp.PatchMovie(synth())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sp.PatchMovie(once); err == nil || !strings.Contains(err.Error(), "shaper dropdown already") {
		t.Errorf("twice: %v", err)
	}
}

func TestItemSetEditorTags(t *testing.T) {
	p := Loadouts.More[0]
	if len(Loadouts.More) != 1 || p.Class != "ItemSetEditor" || p.CharID != 2001 || p.Depth != 2001 ||
		!bytes.Equal(p.Tags, ItemSetEditorTags) {
		t.Fatalf("the second Part: %s %d/%d", p.Class, p.CharID, p.Depth)
	}
	abc := partABC(t, p, "itemseteditor")
	// where its sets and items come from, what it uses of the screen, the game's question
	for _, s := range []string{"ItemSets", "LoadoutShapers", "Collection/dgitems.json", "mcPerksGrid", "mcGemsToggle",
		"PerksListToggle", "ShowBinaryPopup", "Item Set Not Saved", "itemsets.save", "itemsets.setDefault"} {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC lacks %q", s)
		}
	}
	for _, s := range []string{"Socket", "ServerChannel", "dgchannel.json", "ChatManager"} { // ItemSets has the connection
		if bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class's ABC holds %q", s)
		}
	}
}

// itemSetNames is testdata/itemset_names.txt: the editor's shapers in its order with the names it gives their five unused
// sets. A test of the compiled class compares its names with the file.
func itemSetNames(t *testing.T) (shapers []string, names map[string][]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/itemset_names.txt")
	if err != nil {
		t.Fatal(err)
	}
	names = map[string][]string{}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		f := strings.Split(strings.TrimRight(l, "\r"), "\t")
		if len(f) != 6 {
			t.Fatalf("line %q", l)
		}
		shapers, names[f[0]] = append(shapers, f[0]), f[1:]
	}
	return shapers, names
}

// The server takes every name the editor gives an unused set, five different ones for each shaper.
func TestItemSetDefaultNames(t *testing.T) {
	shapers, names := itemSetNames(t)
	c := &content.Content{MatchItems: []content.MatchItem{{Name: "Basic_Life"}}, ItemShop: []string{"Basic_Life"}}
	for i, s := range shapers {
		c.Items = append(c.Items, content.Item{CatalogID: uint32(i + 1), ItemType: content.ItemShaper, Shaper: s, Asset: "x", Title: s})
	}
	checkDefaultNames(t, c, shapers, names, []string{"Basic_Life"})
}

func checkDefaultNames(t *testing.T, c *content.Content, shapers []string, names map[string][]string, items []string) {
	t.Helper()
	if len(shapers) != 35 {
		t.Errorf("%d shapers", len(shapers))
	}
	for _, s := range shapers {
		seen := map[string]bool{}
		for i, name := range names[s] {
			seen[name] = true
			got, why := blaze.CheckItemSet(c, store.ItemSet{Shaper: s, Slot: i + 1, Name: name,
				Groups: []store.ItemSetGroup{{Name: "New heading", Items: items}}})
			if why != "" || got.Name != name {
				t.Errorf("%s %q: refused (%s) or stored as %q", s, name, why, got.Name)
			}
		}
		if len(seen) != 5 {
			t.Errorf("%s: %q", s, names[s])
		}
	}
}

// With the game's own content: the editor's shapers are those a player can have sets for, their names pass, and every
// shaper's recommended set, headings and all, is stored as it comes (skipped without the game files).
func TestItemSetEditor854(t *testing.T) {
	testgame.Data(t, "Battlegrounds.snap")
	c, err := gamecontent.Build(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	shapers, names := itemSetNames(t)
	checkDefaultNames(t, c, shapers, names, []string{"Basic_Life"})
	for _, it := range c.Items {
		if it.ItemType == content.ItemShaper && blaze.ItemSetShaper(c, it.Shaper) && names[it.Shaper] == nil {
			t.Errorf("the editor doesn't know %s", it.Shaper)
		}
	}
	for _, s := range shapers {
		groups := blaze.RecommendedGroups(c, s)
		got, why := blaze.CheckItemSet(c, store.ItemSet{Shaper: s, Slot: 1, Name: names[s][0], Groups: groups})
		if why != "" || len(groups) == 0 || fmt.Sprint(got.Groups) != fmt.Sprint(groups) {
			t.Errorf("%s: the recommended set: refused (%s), %v", s, why, groups)
		}
	}
}

// The class's own table of the shapers' names is the game's (its shapers with a title), sorted by name as the dropdown
// lists them (skipped without the game files).
func TestLoadoutsShaperNames854(t *testing.T) {
	testgame.Data(t, "Battlegrounds.snap")
	c, err := gamecontent.Build(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../../../../client_ui/loadouts/LoadoutShapers.as")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	last := ""
	for _, m := range regexp.MustCompile(`\[(\d+), "([^"]+)"\]`).FindAllStringSubmatch(string(src), -1) {
		got[m[1]] = m[2]
		if m[2] <= last {
			t.Errorf("%q stands after %q", m[2], last)
		}
		last = m[2]
	}
	want := map[string]string{}
	for _, it := range c.Items {
		if it.ItemType == 1 && it.Title != "" {
			want[fmt.Sprint(it.CatalogID&0x7FFFFF)] = it.Title
		}
	}
	if len(want) == 0 || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("the class's names:\n%v\nthe game's:\n%v", got, want)
	}
}

// The player's own Battlegrounds.snap of build 854 (skipped without the game files).
func TestBuildLoadouts854(t *testing.T) {
	raw, err := os.ReadFile(testgame.Data(t, "Battlegrounds.snap"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Loadouts.Build(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 1 || a.Entries[0].Name != Loadouts.MoviePath {
		t.Fatalf("the archive: %v, %+v", err, a)
	}
	movie, err := a.Read(a.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	s, err := scan(inflate(t, movie[8:]))
	if err != nil || !s.names["LoadoutShapers"] || !s.names["maxis.Perks"] || !s.ids[2000] || !s.depths[2000] ||
		!s.names["ItemSetEditor"] || !s.ids[2001] || !s.depths[2001] {
		t.Errorf("the patched movie: %v; %v", err, s.names)
	}
	if p := os.Getenv("DAWNGATE_LOADOUTS_OUT"); p != "" { // for a byte-for-byte comparison with the Python twin
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
