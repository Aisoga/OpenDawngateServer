package modc

import (
	"fmt"
	"sort"

	"dawngate/server/internal/content"
)

// The ids of a mod's variant records.
//
// A variant is a copy of a shipped record under a new name, compiled per machine from its own game files (MOD2,
// MOD3): its name is the base's with VariantSep and the mod's id appended (alpha.Noun -> alpha_mod_<id>.Noun,
// SM_Map_v5.Level -> SM_Map_v5_mod_<id>.Level, ability_Alpha_Q_SoulTear -> ability_Alpha_Q_SoulTear_mod_<id>). A mod
// id holds no "_mod_" and doesn't start "mod_" (mod.id), so the last "_mod_" of a variant's name is the separator and
// a name names exactly one base and one mod: two mods' variants never share a name. (That no shipped name ends
// _mod_<id> is MOD2's check, with the game's files.)
//
// A variant Noun needs a hidden CollectionItem (MOD0, CollectionData.cpp 1113) with a catalog id of its own:
// VariantCatalogBase | (FNV-1 of the lower-cased variant name) & VariantCatalogMask. The range lies above build 854's
// catalog ids (ShippedCatalogMin to ShippedCatalogMax) and the package skins' (content.SkinCatalogBase, 0x14xxxxxx);
// MOD0's hand-picked 0x7F0D0001 is not in it. Two variants of the installed mods whose ids collide (24 bits) are
// found by CatalogCollisions, which the setup runs over every installed mod's variant Nouns.

// VariantSep joins a base name and a mod id.
const VariantSep = "_mod_"

// The catalog ranges.
const (
	VariantCatalogBase = 0x15000000
	VariantCatalogMask = 0x00FFFFFF
	ShippedCatalogMin  = 0x105169CD // build 854's lowest catalogID (content.SkinCatalogBase's note)
	ShippedCatalogMax  = 0x126517A9 // and its highest
)

// VariantName is a base record's variant name for the mod id (without the class: "alpha" -> "alpha_mod_<id>").
func VariantName(base, modID string) string { return base + VariantSep + modID }

// VariantCatalogID is the hidden catalog item's id of a variant Noun (its name without ".Noun").
func VariantCatalogID(variant string) uint32 {
	return VariantCatalogBase | content.AssetID(variant)&VariantCatalogMask
}

// Collision is two variant Nouns with one catalog id.
type Collision struct {
	A, B string
	ID   uint32
}

func (c Collision) String() string {
	return fmt.Sprintf("%s and %s share catalog id 0x%08X", c.A, c.B, c.ID)
}

// CatalogCollisions finds the variant Nouns (names without ".Noun", of every installed mod) whose catalog ids
// collide, and names that occur twice; sorted. The setup refuses the later mod of such a pair (rename it).
func CatalogCollisions(variants []string) []Collision {
	names := append([]string{}, variants...)
	sort.Strings(names)
	by := map[uint32]string{}
	var out []Collision
	for _, n := range names {
		id := VariantCatalogID(n)
		if prev, ok := by[id]; ok {
			out = append(out, Collision{A: prev, B: n, ID: id})
			continue
		}
		by[id] = n
	}
	return out
}
