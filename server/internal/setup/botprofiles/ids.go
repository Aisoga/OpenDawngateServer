package botprofiles

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"dawngate/server/internal/content"
)

// The catalog's ids (MODFIX2). The client finds an asset by a 32-bit id, FNV-1 of the lower-cased "name.class"
// (content.AssetID; AssetCatalog_FindByName 0x008CF0F0), not by its name: two entries with one id would make the
// client resolve one of them in place of the other (which one is never probed), so an added entry whose id is a
// listed entry's or an earlier added entry's is refused like a name listed twice. IDClashes is the one check over the
// merged entries: MergeCatalog runs it over every source (whatever kind of record), and the mods' compiler
// (setup/modc) runs the same function to leave out the mod whose entry comes later.

// IDClash is an added entry whose id another entry already has.
type IDClash struct {
	Name, Source       string // the added entry and its source
	Other, OtherSource string // the entry with the id first; OtherSource "" is the copy's own catalog
	ID                 uint32
}

func (c IDClash) String() string {
	other := "the game's own " + c.Other
	if c.Other == "" {
		other = "a record of the game"
	}
	if c.OtherSource != "" {
		other = c.Other + " (" + c.OtherSource + ")"
	}
	if strings.EqualFold(c.Name, c.Other) {
		return fmt.Sprintf("%s (%s) has the name of %s", c.Name, c.Source, other)
	}
	return fmt.Sprintf("%s (%s) has the asset id %08X of %s", c.Name, c.Source, c.ID, other)
}

// IDClashes are the clashes of the entries the sources add (in order) with the listed names (the copy's catalog, any
// order) and with each other: each clash names the later entry. Two listed names with one id are the game's own and
// not reported.
func IDClashes(listed []string, sources []CatalogSource) []IDClash {
	known := make(map[uint32]string, len(listed))
	for _, n := range listed {
		if _, ok := known[content.AssetID(n)]; !ok {
			known[content.AssetID(n)] = n
		}
	}
	return IDClashesIn(known, sources)
}

// IDClashesIn is IDClashes with the copy's catalog given by id (a name "": a record of the game known by its id only,
// ShippedIDs).
func IDClashesIn(known map[uint32]string, sources []CatalogSource) []IDClash {
	type owner struct{ name, source string }
	by := make(map[uint32]owner, len(known))
	for id, n := range known {
		by[id] = owner{name: n}
	}
	var out []IDClash
	for _, s := range sources {
		for _, e := range s.Entries {
			id := content.AssetID(e.Name)
			if o, ok := by[id]; ok {
				out = append(out, IDClash{Name: e.Name, Source: s.Name, Other: o.name, OtherSource: o.source, ID: id})
				continue
			}
			by[id] = owner{name: e.Name, source: s.Name}
		}
	}
	return out
}

// ListedNames are the names of a catalog's entries (its listing's).
func ListedNames(listing map[string]Listing) []string {
	out := make([]string, 0, len(listing))
	for _, l := range listing {
		out = append(out, l.Name)
	}
	return out
}

// ShippedIDs are build 854's catalog asset ids (shippedids.go, generated from the untouched AssetData.snap and held
// against it by TestShippedIDsGame), each with "" for its name: the copy-independent reference of the checks that run
// before a copy is read (MODFIX2-GO round 2: a folder map's entries, mapsRead). The setup accepts only the untouched
// build's AssetData.snap, so a copy's catalog lists exactly these.
func ShippedIDs() map[uint32]string {
	shippedOnce.Do(func() {
		shipped = make(map[uint32]string, len(shippedIDsHex)/8)
		for i := 0; i+8 <= len(shippedIDsHex); i += 8 {
			v, err := strconv.ParseUint(shippedIDsHex[i:i+8], 16, 32)
			if err == nil {
				shipped[uint32(v)] = ""
			}
		}
	})
	return shipped
}

var (
	shippedOnce sync.Once
	shipped     map[uint32]string
)

// ClashesOf are the clashes of src's entries with the known ids and the sources before it (each naming one of src's
// entries): the check a compiler runs on one source before it goes into the set.
func ClashesOf(known map[uint32]string, before []CatalogSource, src CatalogSource) []IDClash {
	var out []IDClash
	for _, c := range IDClashesIn(known, append(append([]CatalogSource(nil), before...), src)) {
		if c.Source == src.Name {
			out = append(out, c)
		}
	}
	return out
}

// FixedSources are the shared archive's sources whose names no content can change (the bot profiles, the match
// rules' texts; the Locus zap adds no entry): every map, skin and mod is checked against them.
func FixedSources() ([]CatalogSource, error) {
	rules, err := RulesFeedback()
	if err != nil {
		return nil, err
	}
	return []CatalogSource{ProfileEntries(), rules}, nil
}
