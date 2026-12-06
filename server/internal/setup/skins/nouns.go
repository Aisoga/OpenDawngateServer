package skins

// SKINPKG3: the per-skin nouns. Some abilities spawn a noun of the caster's skin through
// nGameObject.GetSkinnedNoun(<list noun>, GetSkinName(caster)) (0x009257A0, proposed nGameObject_GetSkinnedNoun): it
// walks the list noun's `skin` list (+0x304/+0x308, the field the shaper Nouns use for their skins) for a noun whose
// skinName hash (+0x310) is the FNV-1 of the name (lower case), and when none has it asserts "Failed to locate skin (%s)
// on asset (%s)." (SporeLabsLua.cpp 0x1F90) and gives the script nil. Build 854's lists (the server Lua's
// callers): Mina's Ability_Doll_Emote_Body and Ability_Doll_W_Body (the dance, the jump's split), Marah's
// PC_Druid_Totem (the tree), Faris' Ability_Golem_E/W_GolemMemory (the holograms), Flin's Ability_HuTank_Hutan and
// Ability_HuTank_Swarm (the rider, the beetles), King of Masks' Ability_KingOfMasks_Q_Tentacle, Kensu's
// Ability_Savage_W_Ghosts, Kel's PC_Shepherd_Pet_Model (the sheep), Sakari's snowQueen_crystala..e and Nissa's
// PC_HighHuntress_Pet (and Spell_Wisp, which no script asks by skin).
//
// A custom skin of such a shaper gets, for each list noun that lists a noun of its base skin (the variant: skinName
// the base skin's, e.g. doll_split.Noun of Doll), a copy of that variant with its own skinName (<skin>_<variant>.Noun,
// every other member the variant's: the default's model and look) appended to the list noun's `skin` list. The copy is
// listed anew in the catalog with the variant's tags.

import (
	"bytes"
	"fmt"
	"path"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/snap"
)

// SkinNoun is one per-skin noun a custom skin needs: the list noun, the base skin's variant in it and the skin's copy.
type SkinNoun struct {
	List    string `json:"list"`    // the list noun ("Ability_Doll_W_Body.Noun")
	Variant string `json:"variant"` // the base skin's noun in its list ("doll_split.Noun")
	Name    string `json:"name"`    // the skin's copy ("doll_mine_doll_split.Noun")
}

// SkinNounName is the name of a skin's copy of a variant: "<skin>_<variant>.Noun".
func SkinNounName(skin, variant string) string {
	return skin + "_" + strings.TrimSuffix(strings.TrimSuffix(variant, ".Noun"), ".noun") + ".Noun"
}

// nounNames are the AssetData's Noun asset names ("doll_split.Noun"), sorted.
func (g *game) nounNames() []string {
	var out []string
	for _, e := range g.a.Entries {
		low := strings.ToLower(e.Name)
		if strings.HasPrefix(low, "assetdata/binary/") && strings.HasSuffix(low, ".noun.bin") {
			out = append(out, strings.TrimSuffix(e.Name[len("AssetData/Binary/"):], ".bin"))
		}
	}
	sort.Strings(out)
	return out
}

// contains says whether a Noun's bytes hold text (any case).
func (g *game) contains(asset, text string) bool {
	low, ok := g.low[asset]
	if !ok {
		b, err := g.read(asset)
		if err != nil {
			return false
		}
		low = bytes.ToLower(b)
		if g.low == nil {
			g.low = map[string][]byte{}
		}
		g.low[asset] = low
	}
	return bytes.Contains(low, []byte(strings.ToLower(text)))
}

// SkinNouns are the per-skin nouns a skin of the base skin Noun base needs (none for most shapers).
func (g *game) skinNouns(skin, base, baseSkin string) ([]SkinNoun, error) {
	names := g.nounNames()
	var variants []string // nouns other than the base whose skinName is the base skin's
	for _, n := range names {
		if strings.EqualFold(n, base+".Noun") || !g.contains(n, baseSkin) {
			continue
		}
		_, v, _, err := g.parse("Noun", n)
		if err != nil {
			return nil, err
		}
		if sk, _ := v.Get("skinName"); strings.EqualFold(fmt.Sprint(sk), baseSkin) {
			variants = append(variants, n)
		}
	}
	var out []SkinNoun
	for _, variant := range variants {
		for _, n := range names {
			if !g.contains(n, variant) {
				continue
			}
			_, v, _, err := g.parse("Noun", n)
			if err != nil {
				return nil, err
			}
			raw, _ := v.Get("skin")
			list, _ := raw.([]any)
			for _, el := range list {
				if strings.EqualFold(fmt.Sprint(el), variant) {
					out = append(out, SkinNoun{List: n, Variant: variant, Name: SkinNounName(skin, variant)})
					break
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].List < out[j].List })
	return out, nil
}

// SkinNounsOf are the per-skin nouns a custom skin of base (the default skin Noun without .Noun) with base skinName
// baseSkin needs, read from a copy's AssetData.snap.
func SkinNounsOf(assetData []byte, skin, base, baseSkin string) ([]SkinNoun, error) {
	g, err := openGame(assetData)
	if err != nil {
		return nil, err
	}
	return g.skinNouns(skin, base, baseSkin)
}

// perSkinNouns are the per-skin nouns of every skin: each copy (file and catalog entry) and each list noun once, with
// every skin's copies appended to its `skin` list, written over the shipped file's layout.
func (g *game) perSkinNouns(skins []content.CustomSkin, catalog map[string]botprofiles.Listing) ([]snap.File, []botprofiles.CatalogEntry, error) {
	var files []snap.File
	var entries []botprofiles.CatalogEntry
	var order []string
	added := map[string][]string{} // list noun (lower case) -> the copies to append
	lists := map[string]string{}
	for _, s := range skins {
		sn, err := g.skinNouns(s.Name, s.Base, s.BaseSkin)
		if err != nil {
			return nil, nil, err
		}
		made := map[string]bool{} // a variant in two lists (highhuntresspet: PC_HighHuntress_Pet, Spell_Wisp) is copied once
		for _, n := range sn {
			key := strings.ToLower(n.List)
			if _, ok := added[key]; !ok {
				order = append(order, key)
				lists[key] = n.List
			}
			added[key] = append(added[key], n.Name)
			if made[strings.ToLower(n.Name)] {
				continue
			}
			made[strings.ToLower(n.Name)] = true
			t, v, like, err := g.parse("Noun", n.Variant)
			if err != nil {
				return nil, nil, err
			}
			v.Set("skinName", s.Name)
			b, err := g.ts.Write(t, v, assetdata.WriteOptions{Like: like})
			if err != nil {
				return nil, nil, fmt.Errorf("skins: %s: %w", n.Name, err)
			}
			files = append(files, snap.File{Name: binPath(n.Name), Data: b})
			l, ok := catalog[strings.ToLower(n.Variant)]
			if !ok {
				return nil, nil, fmt.Errorf("skins: the catalog doesn't list %s", n.Variant)
			}
			src := n.Name
			if l.Source != "" {
				src = path.Dir(SlashPath(l.Source)) + "/" + n.Name // a source of its own: the loader keeps one record per source
			}
			entries = append(entries, botprofiles.CatalogEntry{Name: n.Name, Source: src, Tags: l.Tags})
		}
	}
	for _, key := range order {
		t, v, like, err := g.parse("Noun", lists[key])
		if err != nil {
			return nil, nil, err
		}
		raw, _ := v.Get("skin")
		list := append([]any(nil), raw.([]any)...)
		for _, n := range added[key] {
			for _, el := range list {
				if strings.EqualFold(fmt.Sprint(el), n) {
					return nil, nil, fmt.Errorf("skins: %s lists %s already", lists[key], n)
				}
			}
			list = append(list, n)
		}
		v.Set("skin", list)
		b, err := g.ts.Write(t, v, assetdata.WriteOptions{Like: like})
		if err != nil {
			return nil, nil, fmt.Errorf("skins: %s: %w", lists[key], err)
		}
		files = append(files, snap.File{Name: binPath(lists[key]), Data: b})
	}
	return files, entries, nil
}
