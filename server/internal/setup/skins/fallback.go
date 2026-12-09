package skins

// SKINFALL: the fallback table. A client that lacks a custom skin is shown the shaper's default skin: the match host
// swaps every id of the skin's assets it would send that client for the shipped twin (docs: the skin packages' notes,
// SKINFALL). The pairs come from the build itself: the skin Noun and its Doll ghost (skinAssets), the per-skin nouns
// (skinNouns: each copy's twin is the variant it copies) and the skin's own event defs (skinEventDef: the default
// skin's def of the event, whose effect names alone it renames). checkFallback holds the table against every file the
// build writes, so a build that would add a Noun or ServerEventDef without a pair (or an asset of another class the
// host could name) fails instead of reaching a match.

import (
	"fmt"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/skinset"
)

// fallbackNouns are a skin's Noun pairs: the skin Noun -> the default skin Noun, the ghost -> the default's ghost,
// each per-skin noun -> its variant (each copy once, by name).
func (g *game) fallbackNouns(s content.CustomSkin) (skinset.FallbackSkin, error) {
	fb := skinset.FallbackSkin{Name: s.Name, Pairs: []skinset.FallbackPair{
		skinset.NewFallbackPair(s.Name, s.Noun(), s.Base+".Noun"),
		skinset.NewFallbackPair(s.Name, s.Ghost(), s.Base+"_DollGhost.Noun"),
	}}
	sn, err := g.skinNouns(s.Name, s.Base, s.BaseSkin)
	if err != nil {
		return fb, err
	}
	variants := map[string]string{} // the copy (lower case) -> its variant
	var names []string
	for _, n := range sn {
		key := strings.ToLower(n.Name)
		if v, ok := variants[key]; ok {
			if !strings.EqualFold(v, n.Variant) {
				return fb, fmt.Errorf("skins: %s copies both %s and %s", n.Name, v, n.Variant)
			}
			continue
		}
		variants[key] = n.Variant
		names = append(names, n.Name)
	}
	sort.Strings(names)
	for _, n := range names {
		fb.Pairs = append(fb.Pairs, skinset.NewFallbackPair(s.Name, n, variants[strings.ToLower(n)]))
	}
	return fb, nil
}

// fallbackNeedless are the classes of new assets no message of a match names by id (the CollectionItem is reached
// only through the Noun's collectionItem; the client's lists and texts come from its own copy of the Noun).
var fallbackNeedless = map[string]bool{"collectionitem": true}

// checkFallback holds a build's table against its files: every new asset (an AssetData file the shipped archive
// lacks) of class Noun or ServerEventDef has exactly one pair, every other new asset is of a class no match names
// (fallbackNeedless), every pair's asset is a new asset of the build and its twin a shipped asset of the same class;
// no new asset's id is a shipped asset's; and the table keeps skinset's rule (Check).
func (g *game) checkFallback(src botprofiles.CatalogSource, table []skinset.FallbackSkin) error {
	pairs := map[string]int{} // asset (lower case) -> its pairs in the table
	for _, s := range table {
		for _, p := range s.Pairs {
			pairs[strings.ToLower(p.Asset)]++
			if _, ok := g.byName[strings.ToLower(binPath(p.Twin))]; !ok {
				return fmt.Errorf("skins: the fallback of %s's %s is %s, which the game doesn't ship", s.Name, p.Asset, p.Twin)
			}
		}
	}
	shippedIDs := map[uint32]string{}
	for _, e := range g.a.Entries {
		low := strings.ToLower(e.Name)
		if strings.HasPrefix(low, "assetdata/binary/") && strings.HasSuffix(low, ".bin") {
			name := e.Name[len("AssetData/Binary/") : len(e.Name)-len(".bin")]
			shippedIDs[skinset.AssetID(name)] = name
		}
	}
	added := map[string]bool{}
	for _, f := range src.Files {
		low := strings.ToLower(f.Name)
		if !strings.HasPrefix(low, "assetdata/binary/") || !strings.HasSuffix(low, ".bin") {
			continue // art: files the client loads by path through the Noun (model, textures, card)
		}
		if _, ok := g.byName[low]; ok {
			continue // a shipped asset rewritten (an event's list, a list noun, the shaper Noun): every client has it
		}
		asset := f.Name[len("AssetData/Binary/") : len(f.Name)-len(".bin")]
		added[strings.ToLower(asset)] = true
		if other, ok := shippedIDs[skinset.AssetID(asset)]; ok {
			return fmt.Errorf("skins: %s has the id %08x of the shipped %s", asset, skinset.AssetID(asset), other)
		}
		class := strings.ToLower(asset[strings.LastIndex(asset, ".")+1:])
		switch {
		case class == "noun" || class == "servereventdef":
			if n := pairs[strings.ToLower(asset)]; n != 1 {
				return fmt.Errorf("skins: the build writes %s with %d fallback pairs, want one", asset, n)
			}
		case fallbackNeedless[class]:
		default:
			return fmt.Errorf("skins: the build writes %s, a new asset of a class the fallback table has no rule for", asset)
		}
	}
	for _, s := range table {
		for _, p := range s.Pairs {
			if !added[strings.ToLower(p.Asset)] {
				return fmt.Errorf("skins: %s's fallback pair names %s, which the build doesn't add", s.Name, p.Asset)
			}
		}
	}
	check := skinset.Fallback{}
	for _, s := range table {
		s.Version = strings.Repeat("0", 64) // the rule without the versions (the setup's)
		check.Skins = append(check.Skins, s)
	}
	if err := check.Check(); err != nil {
		return fmt.Errorf("skins: the fallback table: %w", err)
	}
	return nil
}
