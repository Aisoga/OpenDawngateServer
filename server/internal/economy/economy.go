// Package economy is the skin economy's store side (M36, ECON1): the state of every cosmetic (default, sold, held,
// withheld), the operator's optional store.ini, the effective offers and prices of the catalog, and the catalog's
// version. It needs no game and no account: blaze's getCatalog and purchases read a Table built once at the start.
//
// The cosmetics are the shaper skins and ward skins; announcer packs count as cosmetics that are always default
// (every account owns them). Shapers, perk shapes, gems, the loadout page and avatars are not cosmetics: their
// offers stay the fixed ones (typePrices) and the --owned policy decides who has them.
//
// With the economy off (dgserver's default) the table is today's catalog byte for byte (VersionOff, the fixed
// prices) and every shipped cosmetic is default. With it on:
//   - a shaper skin of specialStatus none is sold for 750 Waypoints, a ward of status none for 400 (store.ini's
//     price.shaper_skin and price.ward change that); a ward or skin the game hides (hide, hideIfUnowned: The
//     Waystone, Blazing Waystone, the Gamescom 2014 wards) is held; an alwaysOwned one (The Lantern) and every
//     announcer pack are default; a testing-only skin is withheld; store.ini's lines set single items;
//   - a custom skin is held unless store.ini prices it or makes it default, or skins_free names it (default);
//   - only Waypoints buy a cosmetic (its offer's ERNC.AVIL is 0); a default cosmetic has an offer without a price,
//     a held one an offer without a price for its owners only (OffersFor);
//   - the catalog's VERS is a short hash of the priced offers, so a purchase made against another start's catalog
//     is refused (BGECOMMERCE_ERR_BAD_VERSION) instead of being priced silently.
//
// Custom skins never restrict the core: a store.ini line naming a custom skin the server hasn't loaded is a note,
// never an error, and nothing about custom skins changes a shipped item's state or price.
package economy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"dawngate/server/internal/content"
)

// State is a cosmetic's state.
type State int

const (
	// NotCosmetic: a shaper, perk shape, gem, loadout page or avatar; the --owned policy decides who has it.
	NotCosmetic State = iota
	// Default: every account owns it, without an inventory row; its offer (if any) has no price.
	Default
	// Sold: bought with Waypoints; owned by the accounts that hold it (and, ECON2, the admins).
	Sold
	// Held: not for sale; owned by the accounts an admin granted it to and by the admins (the admin-only test
	// skins); its offer (if any) has no price.
	Held
	// Withheld: nobody owns it and it has no offer (testing-only, content.withheldItems, or no such item).
	Withheld
)

func (s State) String() string {
	switch s {
	case NotCosmetic:
		return "not a cosmetic"
	case Default:
		return "default"
	case Sold:
		return "sold"
	case Held:
		return "held"
	case Withheld:
		return "withheld"
	}
	return fmt.Sprintf("State(%d)", int(s))
}

// The first price table, in Waypoints (the plan's, 2026-12-06).
const (
	SkinPrice = 750 // a shaper skin
	WardPrice = 400 // a ward skin
)

// VersionOff is the catalog's VERS with the economy off: the fixed "1" of every build before it.
const VersionOff = "1"

// Offer is one offer of the catalog (a Blaze::BGEcommerce::PurchasableUnitTdf): one item for earned (EC, Destiny)
// and/or paid (PC, Waypoints) currency; a price of 0 means not for that currency.
type Offer struct {
	CatalogID uint32
	EC, PC    uint32
}

// typePrices are the fixed store prices by BGEcommerce item type (made up for the emulator: the original prices
// came from EA's commerce backend and aren't in the client's data). With the economy off they price every offer;
// with it on only the items that aren't cosmetics.
var typePrices = map[int]struct{ EC, PC uint32 }{
	content.ItemShaper:        {4800, 975},
	content.ItemShaperSkin:    {0, SkinPrice},
	content.ItemPerkShape:     {500, 0},
	content.ItemPerkGem:       {150, 0},
	content.ItemWardSkin:      {0, WardPrice},
	content.ItemAnnouncerPack: {0, 500},
	content.ItemLoadoutPage:   {2000, 300},
}

// Cosmetic reports whether the item is a cosmetic: a shaper skin (shipped or custom), a ward skin or an announcer
// pack.
func Cosmetic(it content.Item) bool { return it.Cosmetic() }

// fixedOffer is an item's offer from the fixed table: one per item whose specialStatus is none (always-owned and
// hidden items aren't sold) and that has a price for its type, testing-only shapers and skins left out. The loadout
// page is sold although its specialStatus is hide (R11): buying a perk page needs an offer for it (PerksUI
// OnSelectLoadout 0x00484440 asserts "pBestOffer" for the LoadoutPage item's catalogID).
func fixedOffer(it content.Item) (Offer, bool) {
	p, ok := typePrices[it.ItemType]
	sold := it.Status == content.StatusNone || it.ItemType == content.ItemLoadoutPage
	if !ok || !sold || it.TestingOnly || it.Custom {
		return Offer{}, false
	}
	return Offer{CatalogID: it.CatalogID, EC: p.EC, PC: p.PC}, true
}

// Settings are what a server's table is built from.
type Settings struct {
	On   bool       // dgserver --economy
	File *StoreFile // store.ini (--store-file); nil = none
	// FreeAll and Free are skins_free (--skins-free all, or names lower-cased; --local-trust makes it all): those
	// custom skins are default.
	FreeAll bool
	Free    map[string]bool
}

// Entry is one cosmetic's effective state.
type Entry struct {
	Item   content.Item
	State  State
	Price  uint32 // Waypoints; only with State Sold
	Source string // where the state comes from: "code: …", "store.ini line N", "skins_free", "economy off"
}

// Table is a server's effective economy: the state of every cosmetic, the offers and the catalog version. It is
// built once at the start (Build, Off) and read-only afterwards, so it can be shared.
type Table struct {
	on      bool
	file    string
	entries []Entry        // the cosmetics in content order
	at      map[uint32]int // catalogID -> entries index
	other   map[uint32]bool
	offers  []offerRow     // every offer, held ones included, in content order
	offerAt map[uint32]int // catalogID -> offers index
	version string
	notes   []string
}

// Off is the table of a server without the economy: today's catalog. It can't fail (no store.ini).
func Off(c *content.Content) *Table {
	t, _ := Build(c, Settings{})
	return t
}

// Build makes a server's table from its content (custom skins already added) and settings. An error is the
// operator's store.ini naming something it can't set (an unknown or misplaced shipped name, an item that is not a
// shaper or ward skin, a withheld, testing-only or always-owned one, an item named twice): it stops the start, as
// a typo would sell or lock the wrong thing. A line about a custom skin the server hasn't loaded is a note
// (Table.Notes), never an error.
func Build(c *content.Content, s Settings) (*Table, error) {
	t := &Table{on: s.On, at: map[uint32]int{}, other: map[uint32]bool{}, offerAt: map[uint32]int{},
		version: VersionOff}
	if s.File != nil {
		t.file = s.File.Path
	}
	if c.Empty() {
		if s.File != nil {
			t.notes = append(t.notes, fmt.Sprintf("%s not read: the server has no content (no catalog)", s.File.Path))
		}
		return t, nil
	}
	shipped, custom, err := resolve(c, s.File, &t.notes)
	if err != nil {
		return nil, err
	}
	if s.File != nil && !s.On {
		t.notes = append(t.notes, fmt.Sprintf("%s was checked, but the economy is off: its states and prices don't apply",
			s.File.Path))
	}
	if s.On && s.File != nil && s.File.Custom != nil && len(c.CustomSkinItems()) == 0 {
		t.notes = append(t.notes, fmt.Sprintf("%s line %d: custom = %s, but this server has no custom skins",
			s.File.Path, s.File.Custom.N, s.File.Custom.Value))
	}
	for _, it := range c.Items {
		if !Cosmetic(it) {
			t.other[it.CatalogID] = true
			continue
		}
		var e Entry
		if it.Custom {
			e = customEntry(it, s, custom[it.CatalogID], &t.notes)
		} else {
			e = shippedEntry(it, s, shipped[it.CatalogID])
		}
		t.at[it.CatalogID] = len(t.entries)
		t.entries = append(t.entries, e)
	}
	for _, it := range c.Items {
		o, held, ok := t.offerOf(it)
		if ok {
			t.offerAt[o.CatalogID] = len(t.offers)
			t.offers = append(t.offers, offerRow{Offer: o, held: held, custom: it.Custom})
		}
	}
	if s.On {
		t.version = Version(t.Offers())
	}
	return t, nil
}

// offerRow is an offer of the table: held = a held item's, which only its owners get (OffersFor).
type offerRow struct {
	Offer
	held, custom bool
}

// shippedEntry is a shipped cosmetic's state: the code's default table, then its store.ini line.
func shippedEntry(it content.Item, s Settings, line *Line) Entry {
	e := Entry{Item: it}
	switch {
	case it.TestingOnly:
		e.State, e.Source = Withheld, "code: testing-only"
	case !s.On:
		e.State, e.Source = Default, "economy off"
	case it.ItemType == content.ItemAnnouncerPack:
		e.State, e.Source = Default, "code: announcer packs are everyone's"
	case it.Status == content.StatusAlwaysOwned:
		e.State, e.Source = Default, "code: always owned"
	case it.Status == content.StatusNone:
		e.State, e.Price, e.Source = Sold, typePrices[it.ItemType].PC, "code"
		if s.File != nil {
			if tp, ok := s.File.TypePrice[it.ItemType]; ok {
				e.Price, e.Source = tp.Value.Price, fmt.Sprintf("store.ini line %d (%s)", tp.N, tp.Name)
			}
		}
	default: // hide, hideIfUnowned: promotional or hidden unless owned in the original [inferred from the status]
		e.State, e.Source = Held, "code: "+it.Status
	}
	if line != nil && s.On {
		e.State, e.Price, e.Source = line.Value.State, line.Value.Price, fmt.Sprintf("store.ini line %d", line.N)
	}
	return e
}

// customEntry is a custom skin's state: held, then store.ini's custom key and its own [custom] line, then
// skins_free (default) over both. With the economy off store.ini doesn't apply and nothing custom is sold.
func customEntry(it content.Item, s Settings, line *Line, notes *[]string) Entry {
	e := Entry{Item: it, State: Held, Source: "code: a custom skin is held"}
	if s.On && s.File != nil && s.File.Custom != nil {
		v := s.File.Custom.Value
		e.State, e.Price, e.Source = v.State, v.Price, fmt.Sprintf("store.ini line %d (custom)", s.File.Custom.N)
	}
	if s.On && line != nil {
		e.State, e.Price, e.Source = line.Value.State, line.Value.Price, fmt.Sprintf("store.ini line %d", line.N)
	}
	if s.FreeAll || s.Free[strings.ToLower(it.Name)] {
		if line != nil && s.On && line.Value.State != Default {
			*notes = append(*notes, fmt.Sprintf("store.ini line %d: %s = %s, but skins_free makes it default",
				line.N, it.Name, line.Value))
		}
		e.State, e.Price, e.Source = Default, 0, "skins_free"
	}
	return e
}

// offerOf is the item's offer in the effective table, and whether it is a held item's (held: given per account,
// OffersFor). Off: the fixed table, and every custom skin without a price (SKINOWN). On (the plan's rules after
// ECON-R2): a sold cosmetic has its price in Waypoints only; a default one an offer without a price (the
// Collection's skin row and shaper select's skin page and ward carousel draw no card without an offer, owned or
// not: ShaperSelect_RefreshSkins 0x0051E070, CollectionUI_GetShaperOverviewData 0x0041E5C0); a held one an offer
// without a price ("Reward Only", the Buy button off) for the accounts that own it only, as an item without any
// offer is hidden; a withheld one none.
func (t *Table) offerOf(it content.Item) (o Offer, held, ok bool) {
	if !Cosmetic(it) {
		o, ok = fixedOffer(it)
		return o, false, ok
	}
	e := t.entries[t.at[it.CatalogID]]
	if e.State == Withheld {
		return Offer{}, false, false
	}
	if !t.on {
		if it.Custom {
			return Offer{CatalogID: it.CatalogID}, false, true
		}
		o, ok = fixedOffer(it)
		return o, false, ok
	}
	o = Offer{CatalogID: it.CatalogID}
	if e.State == Sold {
		o.PC = e.Price
	}
	return o, e.State == Held, true
}

// Priced reports whether the offer has a price in either currency (a sold offer, the same for every account).
func (o Offer) Priced() bool { return o.EC > 0 || o.PC > 0 }

// Version is the catalog version of an offer table: the first 8 hex digits of the SHA-256 of one line
// "<catalogID>:<EC>:<PC>\n" per priced offer (decimal, in catalog order). Offers without a price (default and held
// items, which differ per account) don't count, so every account's catalog has the same version.
// re/scripts/tdf_golden.py computes it the same way.
func Version(offers []Offer) string {
	h := sha256.New()
	for _, o := range offers {
		if o.Priced() {
			fmt.Fprintf(h, "%d:%d:%d\n", o.CatalogID, o.EC, o.PC)
		}
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}

// resolve matches store.ini's names against the content: the shipped lines to shipped items (an error for
// anything that can't be set), the [custom] lines to the loaded custom skins (a note for a name no loaded skin
// has).
func resolve(c *content.Content, f *StoreFile, notes *[]string) (shipped, custom map[uint32]*Line, err error) {
	shipped, custom = map[uint32]*Line{}, map[uint32]*Line{}
	if f == nil {
		return shipped, custom, nil
	}
	where := func(l Line) string { return fmt.Sprintf("%s line %d", f.Path, l.N) }
	for i := range f.Items {
		l := &f.Items[i]
		it, err := shippedItem(c, *l)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %v", where(*l), err)
		}
		if prev, dup := shipped[it.CatalogID]; dup {
			return nil, nil, fmt.Errorf("%s: %s is already set on line %d", where(*l), it.Name, prev.N)
		}
		shipped[it.CatalogID] = l
	}
	for i := range f.Customs {
		l := &f.Customs[i]
		// a shipped name is checked first, so whether a custom package loaded never decides between a start and
		// an error
		for _, it := range append(append([]content.Item(nil), c.Items...), c.Withheld...) {
			if !it.Custom && named(it, l.Name) {
				return nil, nil, fmt.Errorf("%s: %s is a shipped item, not a custom skin (its line goes above [custom])",
					where(*l), it.Name)
			}
		}
		var hit []content.Item
		for _, it := range c.Items {
			if it.Custom && named(it, l.Name) {
				hit = append(hit, it)
			}
		}
		if len(hit) == 0 {
			*notes = append(*notes, fmt.Sprintf("%s: no custom skin %q on this server (its package isn't loaded); the line waits for it",
				where(*l), l.Name))
			continue
		}
		if len(hit) > 1 {
			return nil, nil, fmt.Errorf("%s: %q names %d custom skins (%s); use the skin's name", where(*l), l.Name,
				len(hit), itemNames(hit))
		}
		if prev, dup := custom[hit[0].CatalogID]; dup {
			return nil, nil, fmt.Errorf("%s: %s is already set on line %d", where(*l), hit[0].Name, prev.N)
		}
		custom[hit[0].CatalogID] = l
	}
	return shipped, custom, nil
}

// shippedItem is the shipped item a store.ini line above [custom] names, by name or English title (any case), if
// the line may set it: a shaper skin or ward skin that is neither testing-only, withheld nor always owned.
func shippedItem(c *content.Content, l Line) (content.Item, error) {
	var hit []content.Item
	for _, it := range c.Items {
		if !it.Custom && named(it, l.Name) { // custom skins never count here: a line is an error whether one loaded or not
			hit = append(hit, it)
		}
	}
	for _, it := range c.Withheld {
		if named(it, l.Name) {
			return it, fmt.Errorf("%s is withheld (%s) and can't be offered", it.Name, content.WithheldReason(it.Name))
		}
	}
	switch {
	case len(hit) == 0:
		return content.Item{}, fmt.Errorf("no shipped item %q (a name or English title of a shaper or ward skin; a custom skin's line goes under [custom])", l.Name)
	case len(hit) > 1:
		return content.Item{}, fmt.Errorf("%q names %d items (%s); use the item's name", l.Name, len(hit), itemNames(hit))
	}
	it := hit[0]
	switch {
	case it.ItemType == content.ItemAnnouncerPack:
		return it, fmt.Errorf("%s is an announcer pack: announcer packs are not sold, every account owns them", it.Name)
	case !Cosmetic(it):
		return it, fmt.Errorf("%s is a %s: only shaper skins and ward skins are priced here (shapers stay free)", it.Name, it.Type)
	case it.TestingOnly:
		return it, fmt.Errorf("%s belongs to a testing-only shaper and can't be offered", it.Name)
	case it.Status == content.StatusAlwaysOwned:
		return it, fmt.Errorf("%s is always owned (the game's own default) and stays default", it.Name)
	}
	return it, nil
}

// named reports whether the item has this name or English title (any case).
func named(it content.Item, name string) bool {
	return strings.EqualFold(it.Name, name) || (it.Title != "" && strings.EqualFold(it.Title, name))
}

func itemNames(items []content.Item) string {
	names := make([]string, len(items))
	for i, it := range items {
		names[i] = it.Name
	}
	return strings.Join(names, ", ")
}

// On reports whether the economy is on.
func (t *Table) On() bool { return t.on }

// State is the state of the item with this catalogID: NotCosmetic for a shaper, perk shape, gem, loadout page or
// avatar of the content, Withheld for an id the content doesn't hold (withheld, unknown, a custom skin whose
// package isn't loaded).
func (t *Table) State(id uint32) State {
	if i, ok := t.at[id]; ok {
		return t.entries[i].State
	}
	if t.other[id] {
		return NotCosmetic
	}
	return Withheld
}

// Entry is the cosmetic with this catalogID and its state; false for anything else.
func (t *Table) Entry(id uint32) (Entry, bool) {
	if i, ok := t.at[id]; ok {
		return t.entries[i], true
	}
	return Entry{}, false
}

// Price is a sold cosmetic's price in Waypoints; false when the item isn't sold.
func (t *Table) Price(id uint32) (uint32, bool) {
	if e, ok := t.Entry(id); ok && e.State == Sold {
		return e.Price, true
	}
	return 0, false
}

// IsDefault reports whether every account owns the item by rule (state default).
func (t *Table) IsDefault(id uint32) bool { return t.State(id) == Default }

// Entries are the cosmetics with their states, in content order (shipped, then custom skins); a copy.
func (t *Table) Entries() []Entry { return append([]Entry(nil), t.entries...) }

// Offers is the catalog every account gets until ownership decides per account (ECON2 calls OffersFor): every
// offer but the held shipped items'; a held custom skin keeps its offer without a price for everyone, as SKINOWN
// built it (an admin's or holder's card needs it). In content order.
func (t *Table) Offers() []Offer {
	var out []Offer
	for _, r := range t.offers {
		if !r.held || r.custom {
			out = append(out, r.Offer)
		}
	}
	return out
}

// OffersFor is one account's catalog: every offer but the held items', plus a held item's offer (without a price)
// when owns says the account owns it (its inventory row, or the admin role). So a held item is hidden from everyone
// else (an item without any offer is hidden everywhere; ECON-R2 §3) and shows "Reward Only" to its owners. Its
// sold offers are everyone's, so Version holds for every account's catalog. In content order.
func (t *Table) OffersFor(owns func(id uint32) bool) []Offer {
	var out []Offer
	for _, r := range t.offers {
		if !r.held || owns != nil && owns(r.CatalogID) {
			out = append(out, r.Offer)
		}
	}
	return out
}

// Offer is the offer of the item with this catalogID (a held item's too); false when there is none.
func (t *Table) Offer(id uint32) (Offer, bool) {
	if i, ok := t.offerAt[id]; ok {
		return t.offers[i].Offer, true
	}
	return Offer{}, false
}

// Version is the catalog's VERS: VersionOff with the economy off, else the offers' hash (Version).
func (t *Table) Version() string { return t.version }

// Notes are the start-up notes (store.ini lines about custom skins that aren't loaded, a file that doesn't
// apply, skins_free over a price).
func (t *Table) Notes() []string { return append([]string(nil), t.notes...) }

// Describe is the start-up line.
func (t *Table) Describe() string {
	if !t.on {
		return fmt.Sprintf("off: every shipped skin, ward and announcer is everyone's, the store's fixed prices; catalog version %s", t.version)
	}
	n := map[State]int{}
	custom := 0
	for _, e := range t.entries {
		n[e.State]++
		if e.Item.Custom {
			custom++
		}
	}
	s := fmt.Sprintf("on: %d cosmetics sold for Waypoints, %d held, %d default, %d withheld (%d of them custom skins); catalog version %s",
		n[Sold], n[Held], n[Default], n[Withheld], custom, t.version)
	if t.file != "" {
		s += "; prices from " + t.file
	} else {
		s += "; no store file (the first prices: shaper skin 750, ward 400)"
	}
	return s
}
