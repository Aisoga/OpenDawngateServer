package economy

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/content"
)

// Catalog ids of the synthetic content below.
const (
	idShaper     = 1
	idTestShaper = 2
	idFrost      = 10 // shaper skin, status none
	idAsh        = 11 // shaper skin, status none
	idTestSkin   = 12 // a testing-only shaper's skin
	idPromo      = 13 // shaper skin, status hide
	idLantern    = 20 // ward, alwaysOwned
	idEast       = 21 // ward, none
	idWaystone   = 22 // ward, hideIfUnowned
	idCurator    = 30 // announcer, alwaysOwned
	idBold       = 31 // announcer, none
	idPerk       = 40
	idGem        = 41
	idAvatar     = 50
	idPage       = 60
	idWithheld   = 70 // in Withheld (survivor_ice, one of content.withheldItems)
	idEmber      = 80 // custom skin
	idCoal       = 81 // custom skin
)

func item(id uint32, name, title string, typ int, status string) content.Item {
	return content.Item{CatalogID: id, Name: name, Title: title, ItemType: typ, Status: status, MaxOwnable: 1,
		Type: map[int]string{content.ItemShaper: "shaper", content.ItemShaperSkin: "shaper skin",
			content.ItemWardSkin: "ward", content.ItemAnnouncerPack: "announcer pack", content.ItemPerkShape: "perk",
			content.ItemPerkGem: "gem", content.ItemPlayerAvatar: "avatar", content.ItemLoadoutPage: "loadout"}[typ]}
}

// shippedContent is made-up content with one item of every kind the table tells apart, no custom skin.
func shippedContent() *content.Content {
	testShaper := item(idTestShaper, "ghost", "", content.ItemShaper, content.StatusNone)
	testShaper.TestingOnly = true
	testSkin := item(idTestSkin, "ghost_mist", "", content.ItemShaperSkin, content.StatusNone)
	testSkin.TestingOnly = true
	return &content.Content{
		Items: []content.Item{
			item(idShaper, "ember", "Ember", content.ItemShaper, content.StatusNone),
			testShaper,
			item(idFrost, "ember_frost", "Frost Ember", content.ItemShaperSkin, content.StatusNone),
			item(idAsh, "ember_ash", "Ash Ember", content.ItemShaperSkin, content.StatusNone),
			testSkin,
			item(idPromo, "ember_promo", "Promo Ember", content.ItemShaperSkin, content.StatusHide),
			item(idLantern, "wardskin_lantern", "The Lantern", content.ItemWardSkin, content.StatusAlwaysOwned),
			item(idEast, "wardskin_east", "Eastern Harmony", content.ItemWardSkin, content.StatusNone),
			item(idWaystone, "wardskin_waystone", "The Waystone", content.ItemWardSkin, content.StatusHideIfUnowned),
			item(idCurator, "Default_Announcer", "Curator Announcer", content.ItemAnnouncerPack, content.StatusAlwaysOwned),
			item(idBold, "Bold_Announcer", "Bold Announcer", content.ItemAnnouncerPack, content.StatusNone),
			item(idPerk, "Spark", "Spark", content.ItemPerkShape, content.StatusNone),
			item(idGem, "RedGem", "", content.ItemPerkGem, content.StatusNone),
			item(idAvatar, "Founder", "", content.ItemPlayerAvatar, content.StatusHide),
			item(idPage, "Page", "", content.ItemLoadoutPage, content.StatusHide),
		},
		Withheld: []content.Item{item(idWithheld, "survivor_ice", "Ice Survivor", content.ItemShaperSkin, content.StatusNone)},
	}
}

// withCustom is shippedContent plus two custom skins (as AddCustomSkins appends them).
func withCustom() *content.Content {
	c := shippedContent()
	for _, s := range []content.CustomSkin{{Name: "ember_glow", Title: "Glow Ember", CatalogID: idEmber},
		{Name: "ember_coal", Title: "Coal Ember", CatalogID: idCoal}} {
		c.Items = append(c.Items, content.CustomSkinItem(s))
	}
	return c
}

func parse(t *testing.T, text string) *StoreFile {
	t.Helper()
	f, err := ParseStoreFile(strings.NewReader(text), "store.ini")
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func build(t *testing.T, c *content.Content, s Settings) *Table {
	t.Helper()
	tb, err := Build(c, s)
	if err != nil {
		t.Fatal(err)
	}
	return tb
}

type want struct {
	state State
	price uint32
}

func checkStates(t *testing.T, tb *Table, wants map[uint32]want) {
	t.Helper()
	for id, w := range wants {
		if got := tb.State(id); got != w.state {
			t.Errorf("%d: state %s, want %s", id, got, w.state)
		}
		p, sold := tb.Price(id)
		if p != w.price || sold != (w.state == Sold) {
			t.Errorf("%d: price %d (sold %v), want %d", id, p, sold, w.price)
		}
		if tb.IsDefault(id) != (w.state == Default) {
			t.Errorf("%d: IsDefault %v", id, tb.IsDefault(id))
		}
	}
}

func offerMap(tb *Table) map[uint32]Offer {
	m := map[uint32]Offer{}
	for _, o := range tb.Offers() {
		m[o.CatalogID] = o
	}
	return m
}

// The fixed offers (economy off, and the non-cosmetics with it on).
var fixedOffers = map[uint32]Offer{
	idShaper: {idShaper, 4800, 975}, idFrost: {idFrost, 0, 750}, idAsh: {idAsh, 0, 750}, idEast: {idEast, 0, 400},
	idBold: {idBold, 0, 500}, idPerk: {idPerk, 500, 0}, idGem: {idGem, 150, 0}, idPage: {idPage, 2000, 300},
}

// Off: today's catalog (the fixed table, version "1", every custom skin priceless) and every shipped cosmetic
// default; custom skins held unless skins_free.
func TestOff(t *testing.T) {
	tb := Off(withCustom())
	if tb.On() || tb.Version() != VersionOff || VersionOff != "1" {
		t.Fatalf("on %v version %q", tb.On(), tb.Version())
	}
	wantOffers := map[uint32]Offer{idEmber: {CatalogID: idEmber}, idCoal: {CatalogID: idCoal}}
	for id, o := range fixedOffers {
		wantOffers[id] = o
	}
	if got := offerMap(tb); !reflect.DeepEqual(got, wantOffers) {
		t.Errorf("offers %v\nwant %v", got, wantOffers)
	}
	checkStates(t, tb, map[uint32]want{
		idShaper: {state: NotCosmetic}, idPerk: {state: NotCosmetic}, idPage: {state: NotCosmetic},
		idAvatar: {state: NotCosmetic}, idTestShaper: {state: NotCosmetic},
		idFrost: {state: Default}, idPromo: {state: Default}, idLantern: {state: Default}, idEast: {state: Default},
		idWaystone: {state: Default}, idCurator: {state: Default}, idBold: {state: Default},
		idTestSkin: {state: Withheld}, idWithheld: {state: Withheld}, 999: {state: Withheld},
		idEmber: {state: Held}, idCoal: {state: Held},
	})
	free := build(t, withCustom(), Settings{Free: map[string]bool{"ember_glow": true}})
	checkStates(t, free, map[uint32]want{idEmber: {state: Default}, idCoal: {state: Held}})
	if free.Version() != VersionOff || !reflect.DeepEqual(free.Offers(), tb.Offers()) {
		t.Error("skins_free changed the catalog with the economy off")
	}
	if !strings.HasPrefix(tb.Describe(), "off:") {
		t.Errorf("describe %q", tb.Describe())
	}
}

// On without a store file: the code's default table (R4.D1 with the plan's changes).
func TestOnDefaults(t *testing.T) {
	tb := build(t, withCustom(), Settings{On: true})
	checkStates(t, tb, map[uint32]want{
		idShaper: {state: NotCosmetic}, idGem: {state: NotCosmetic},
		idFrost: {Sold, SkinPrice}, idAsh: {Sold, SkinPrice}, idEast: {Sold, WardPrice},
		idPromo: {state: Held}, idWaystone: {state: Held},
		idLantern: {state: Default}, idCurator: {state: Default}, idBold: {state: Default},
		idTestSkin: {state: Withheld}, idWithheld: {state: Withheld},
		idEmber: {state: Held}, idCoal: {state: Held},
	})
	want := map[uint32]Offer{
		idShaper: {idShaper, 4800, 975}, idPerk: {idPerk, 500, 0}, idGem: {idGem, 150, 0}, idPage: {idPage, 2000, 300},
		idFrost: {idFrost, 0, 750}, idAsh: {idAsh, 0, 750}, idEast: {idEast, 0, 400},
		// default: an offer without a price (the card needs one)
		idBold: {CatalogID: idBold}, idLantern: {CatalogID: idLantern}, idCurator: {CatalogID: idCurator},
		// held custom skins keep SKINOWN's offer for everyone until OffersFor decides per account
		idEmber: {CatalogID: idEmber}, idCoal: {CatalogID: idCoal},
	}
	if got := offerMap(tb); !reflect.DeepEqual(got, want) {
		t.Errorf("offers %v\nwant %v", got, want)
	}
	// one account's catalog: the held items' offers only for the held items it owns (promo and Coal here)
	owner := tb.OffersFor(func(id uint32) bool { return id == idPromo || id == idCoal })
	got := map[uint32]Offer{}
	for _, o := range owner {
		got[o.CatalogID] = o
	}
	delete(want, idEmber)
	want[idPromo] = Offer{CatalogID: idPromo}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("OffersFor %v\nwant %v", got, want)
	}
	if Version(owner) != tb.Version() || Version(tb.OffersFor(nil)) != tb.Version() {
		t.Error("an account's catalog has another version")
	}
	for _, o := range tb.Offers() { // Waypoints only for a cosmetic
		if e, ok := tb.Entry(o.CatalogID); ok && o.EC != 0 {
			t.Errorf("%s has a Destiny price", e.Item.Name)
		}
	}
	if v := tb.Version(); len(v) != 8 || v == VersionOff || v != Version(tb.Offers()) {
		t.Errorf("version %q", v)
	}
	if o, ok := tb.Offer(idFrost); !ok || o.PC != SkinPrice {
		t.Errorf("Offer(frost) %v %v", o, ok)
	}
	if o, ok := tb.Offer(idWaystone); !ok || o.Priced() || offerMap(tb)[idWaystone] != (Offer{}) {
		t.Error("a held ward: no priceless offer, or one for everyone")
	}
	if n := len(tb.Entries()); n != 11 { // 4 shipped skins, 3 wards, 2 announcers, 2 custom
		t.Errorf("%d entries", n)
	}
	if !strings.HasPrefix(tb.Describe(), "on: 3 cosmetics sold") {
		t.Errorf("describe %q", tb.Describe())
	}
}

// Version is a hash of the offer table: the same table gives the same version, any price change another.
func TestVersion(t *testing.T) {
	a := build(t, shippedContent(), Settings{On: true})
	b := build(t, shippedContent(), Settings{On: true})
	if a.Version() != b.Version() {
		t.Error("the same table, two versions")
	}
	c := build(t, shippedContent(), Settings{On: true, File: parse(t, "Frost Ember = 751\n")})
	if c.Version() == a.Version() {
		t.Error("a price change kept the version")
	}
	// offers without a price don't count: held → default changes no account's version
	d := build(t, shippedContent(), Settings{On: true, File: parse(t, "The Waystone = default\n")})
	if d.Version() != a.Version() || len(d.Offers()) != len(a.Offers())+1 {
		t.Errorf("held to default: version %s vs %s", d.Version(), a.Version())
	}
	if got := Version([]Offer{{1, 2, 3}}); len(got) != 8 || got == Version([]Offer{{1, 2, 4}}) { // the golden pins the bytes
		t.Errorf("Version %q", got)
	}
}

const sampleStore = `# the operator's prices
; a comment too
price.shaper_skin = 600
price.ward = 300
custom = 900
Frost Ember = 1500
ember_promo = 1000
The Waystone = held
eastern harmony = default

[custom]
ember_coal = held
Missing Skin = 400
`

// store.ini's lines: type prices, single items by name or title (any case), custom skins' default and own lines.
func TestStoreFile(t *testing.T) {
	tb := build(t, withCustom(), Settings{On: true, File: parse(t, sampleStore)})
	checkStates(t, tb, map[uint32]want{
		idFrost: {Sold, 1500}, idAsh: {Sold, 600}, idPromo: {Sold, 1000}, idEast: {state: Default},
		idWaystone: {state: Held}, idLantern: {state: Default}, idBold: {state: Default},
		idEmber: {Sold, 900}, idCoal: {state: Held}, idTestSkin: {state: Withheld},
	})
	offers := offerMap(tb)
	for id, o := range map[uint32]Offer{idPromo: {idPromo, 0, 1000}, idEast: {CatalogID: idEast},
		idEmber: {idEmber, 0, 900}, idCoal: {CatalogID: idCoal}} {
		if offers[id] != o {
			t.Errorf("offer %d: %v, want %v", id, offers[id], o)
		}
	}
	if e, _ := tb.Entry(idFrost); e.Source != "store.ini line 6" {
		t.Errorf("source %q", e.Source)
	}
	if e, _ := tb.Entry(idAsh); e.Source != "store.ini line 3 (price.shaper_skin)" {
		t.Errorf("source %q", e.Source)
	}
	notes := strings.Join(tb.Notes(), "\n")
	if !strings.Contains(notes, `no custom skin "Missing Skin"`) {
		t.Errorf("notes:\n%s", notes)
	}
	// skins_free makes a custom skin default over store.ini, with a note when a line said otherwise
	f := parse(t, "custom = 900\n[custom]\nember_glow = 500\n")
	free := build(t, withCustom(), Settings{On: true, File: f, Free: map[string]bool{"ember_glow": true}})
	checkStates(t, free, map[uint32]want{idEmber: {state: Default}, idCoal: {Sold, 900}})
	if !strings.Contains(strings.Join(free.Notes(), "\n"), "skins_free makes it default") {
		t.Errorf("notes %v", free.Notes())
	}
	all := build(t, withCustom(), Settings{On: true, File: f, FreeAll: true})
	checkStates(t, all, map[uint32]want{idEmber: {state: Default}, idCoal: {state: Default}})
	// a byte order mark (Notepad) and CRLF line ends are fine
	bom := build(t, shippedContent(), Settings{On: true, File: parse(t, string(rune(0xFEFF))+"Frost Ember = 1500\r\n")})
	checkStates(t, bom, map[uint32]want{idFrost: {Sold, 1500}})
}

// With the economy off the file is still checked (a typo stops the start either way) but doesn't apply.
func TestStoreFileEconomyOff(t *testing.T) {
	tb := build(t, withCustom(), Settings{File: parse(t, sampleStore)})
	if tb.Version() != VersionOff || !reflect.DeepEqual(tb.Offers(), Off(withCustom()).Offers()) {
		t.Error("store.ini changed the catalog with the economy off")
	}
	checkStates(t, tb, map[uint32]want{idFrost: {state: Default}, idEmber: {state: Held}})
	if !strings.Contains(strings.Join(tb.Notes(), "\n"), "the economy is off") {
		t.Errorf("notes %v", tb.Notes())
	}
	if _, err := Build(withCustom(), Settings{File: parse(t, "Nothing = 5\n")}); err == nil {
		t.Error("an unknown name passed with the economy off")
	}
}

// Every syntax error stops the start, with its line.
func TestStoreFileSyntax(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"[shop]\n", "line 1: unknown section"},
		{"[custom]\n[custom]\n", "line 2: [custom] comes twice"},
		{"Frost Ember\n", "no `name = value` line"},
		{" = 5\n", "a line without a name"},
		{"Frost Ember = 0\n", "not default, held or a price"},
		{"Frost Ember = -5\n", "not default, held or a price"},
		{"Frost Ember = cheap\n", "not default, held or a price"},
		{"Frost Ember = 1000001\n", "not default, held or a price"},
		{"Frost Ember = 750 # cheap\n", "not default, held or a price"},
		{"Frost Ember = 5\nfrost ember = 6\n", "line 2: \"frost ember\" was already set on line 1"},
		{"price.ward = 5\nprice.ward = 6\n", "already set"},
		{"price.ward = held\n", "is no price"},
		{"price.announcer = 500\n", "announcer packs are not sold"},
		{"price.shaper = 500\n", "unknown key"},
		{"custom = 5\ncustom = 6\n", "already set"},
	} {
		_, err := ParseStoreFile(strings.NewReader(tc.text), "store.ini")
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.text, err, tc.want)
		}
	}
	// the same name in both sections is two keys
	if _, err := ParseStoreFile(strings.NewReader("x = 5\n[custom]\nx = 6\n"), "store.ini"); err != nil {
		t.Error(err)
	}
}

// What a line may not set stops the start; what concerns a custom skin that isn't loaded is only a note.
func TestStoreFileNames(t *testing.T) {
	for _, tc := range []struct{ text, want string }{
		{"Nothing = 5\n", `no shipped item "Nothing"`},
		{"survivor_ice = 5\n", "survivor_ice is withheld"},
		{"Ice Survivor = default\n", "survivor_ice is withheld"},
		{"Ember = held\n", "ember is a shaper: only shaper skins and ward skins"},
		{"Spark = 5\n", "Spark is a perk"},
		{"Page = 5\n", "Page is a loadout"},
		{"Bold Announcer = 5\n", "announcer packs are not sold"},
		{"ghost_mist = 5\n", "testing-only"},
		{"The Lantern = held\n", "always owned"},
		{"ember_glow = 5\n", `no shipped item "ember_glow"`}, // a loaded custom skin above [custom]
		{"ember_nothere = 5\n", `no shipped item "ember_nothere"`},
		{"Frost Ember = 5\nember_frost = 6\n", "ember_frost is already set on line 1"},
		{"[custom]\nFrost Ember = 5\n", "ember_frost is a shipped item, not a custom skin"},
		{"[custom]\nember_glow = 5\nGlow Ember = 6\n", "ember_glow is already set on line 2"},
	} {
		_, err := Build(withCustom(), Settings{On: true, File: parse(t, tc.text)})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v, want %q", tc.text, err, tc.want)
		}
	}
	// a line about a custom skin is the same error whether its package loaded or not (no start depends on one)
	for _, c := range []*content.Content{withCustom(), shippedContent()} {
		if _, err := Build(c, Settings{On: true, File: parse(t, "ember_glow = 5\n")}); err == nil {
			t.Error("a custom skin's name above [custom] passed")
		}
	}
}

// R4.D8: custom skins never restrict the core. A server without any custom skin and one whose package failed (the
// skin is named in store.ini but not loaded) have the same shipped states, prices and offers, and both start.
func TestCustomSkinsNeverRestrict(t *testing.T) {
	file := "Frost Ember = 1500\ncustom = 900\n[custom]\nember_glow = 400\nember_broken = default\n"
	none := build(t, shippedContent(), Settings{On: true})
	failed := build(t, shippedContent(), Settings{On: true, File: parse(t, "Frost Ember = 1500\n")})
	failedCustom := build(t, shippedContent(), Settings{On: true, File: parse(t, file),
		Free: map[string]bool{"ember_broken": true}})
	loaded := build(t, withCustom(), Settings{On: true, File: parse(t, file)})
	shipped := func(tb *Table) (map[uint32]Entry, []Offer) {
		es := map[uint32]Entry{}
		for _, e := range tb.Entries() {
			if !e.Item.Custom {
				e.Source = ""
				es[e.Item.CatalogID] = e
			}
		}
		var offers []Offer
		for _, o := range tb.Offers() {
			if e, ok := tb.Entry(o.CatalogID); !ok || !e.Item.Custom {
				offers = append(offers, o)
			}
		}
		return es, offers
	}
	e0, o0 := shipped(failed)
	for name, tb := range map[string]*Table{"custom lines, no skins": failedCustom, "skins loaded": loaded} {
		e, o := shipped(tb)
		if !reflect.DeepEqual(e, e0) || !reflect.DeepEqual(o, o0) {
			t.Errorf("%s: the shipped items differ", name)
		}
	}
	if failedCustom.Version() != failed.Version() {
		t.Error("custom lines without skins changed the catalog version")
	}
	notes := strings.Join(failedCustom.Notes(), "\n")
	for _, w := range []string{`no custom skin "ember_glow"`, `no custom skin "ember_broken"`, "this server has no custom skins"} {
		if !strings.Contains(notes, w) {
			t.Errorf("no note %q in\n%s", w, notes)
		}
	}
	// no custom skins at all: the same states as R4.D1 says
	en, _ := shipped(none)
	if len(en) != len(e0) || none.State(idAsh) != Sold || none.State(idEast) != Sold {
		t.Error("the table without custom skins")
	}
	// no content: no catalog, the file only a note
	empty := build(t, nil, Settings{On: true, File: parse(t, file)})
	if len(empty.Offers()) != 0 || len(empty.Notes()) != 1 {
		t.Errorf("empty content: %v %v", empty.Offers(), empty.Notes())
	}
}

// The real content (DG_CONTENT_FILE, the setup's server/data/content.json): R4.1's counts under the default table.
func TestRealContent(t *testing.T) {
	path := os.Getenv("DG_CONTENT_FILE")
	if path == "" {
		t.Skip("DG_CONTENT_FILE not set")
	}
	c, err := content.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	tb := build(t, c, Settings{On: true})
	count := map[int]map[State]int{}
	for _, e := range tb.Entries() {
		if count[e.Item.ItemType] == nil {
			count[e.Item.ItemType] = map[State]int{}
		}
		count[e.Item.ItemType][e.State]++
	}
	want := map[int]map[State]int{
		content.ItemShaperSkin:    {Sold: 54},
		content.ItemWardSkin:      {Sold: 21, Held: 4, Default: 1},
		content.ItemAnnouncerPack: {Default: 22},
	}
	if !reflect.DeepEqual(count, want) {
		t.Errorf("states %v\nwant %v", count, want)
	}
}
