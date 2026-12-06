package skins

import (
	"fmt"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/snap"
)

// MaxShaperSkins is how many skins a shaper may have in all (its default, the shipped ones and the custom ones), the
// length of its Noun's `skin` list. The binding limit is shaper select's skin page: it lays out the first five skins
// of the list the match host sends and never shows the others (its page navigator redraws nothing), and a player may
// own every skin of a shaper. The Collection's details row (the Noun's list) pages, but past five every look at it
// logs the assert "More skins than the UI can currently display(max 5)!!" (CollectionUI.cpp 0xAE2).
const MaxShaperSkins = skinlimit.ShaperSkins

// PortraitName is the name a skin's baked Collection picture has in the client's portrait cache
// (<Documents>\Dawngate<X>\portraits.snap): "portraits/<the skin Noun's asset name>.tga" (COLLSKIN; the card asks
// "userdata/portraits/%s.tga" in 0x0087BD80, the bake writes one per collection item of type shaper skin and ward).
func PortraitName(s content.CustomSkin) string {
	return "portraits/" + strings.ToLower(s.Name) + ".tga"
}

// shaperSkinLists (COLLSKIN) are the shaper Nouns (the base skin Noun's parentNoun, PC_ShadowAssassin.Noun) with the
// custom skins appended to their `skin` list (Noun +0x304/+0x308), written over the shipped file's layout. The
// Collection's details view takes its row of skins from that list (0x0091DDB0, called by GetShaperOverviewData and
// ShaperDetails_Refresh), not from the collection items, so without it a custom skin is left out of the row. The
// shipped skins keep their places; the new ones follow in the set's order.
func (g *game) shaperSkinLists(skins []content.CustomSkin) ([]snap.File, error) {
	var order []string
	added := map[string][]string{} // shaper Noun -> the custom skin Nouns to add
	for _, s := range skins {
		_, base, _, err := g.parse("Noun", s.Base+".Noun")
		if err != nil {
			return nil, err
		}
		p, _ := base.Get("parentNoun")
		parent, _ := p.(string)
		if parent == "" {
			return nil, fmt.Errorf("skins: %s.Noun has no parentNoun (the shaper Noun)", s.Base)
		}
		key := strings.ToLower(parent)
		if _, ok := added[key]; !ok {
			order = append(order, parent)
		}
		added[key] = append(added[key], s.Noun())
	}
	var out []snap.File
	for _, parent := range order {
		t, v, like, err := g.parse("Noun", parent)
		if err != nil {
			return nil, err
		}
		raw, _ := v.Get("skin")
		list, _ := raw.([]any)
		have := map[string]bool{}
		for _, el := range list {
			have[strings.ToLower(fmt.Sprint(el))] = true
		}
		if len(list) == 0 {
			return nil, fmt.Errorf("skins: %s lists no skins", parent)
		}
		list = append([]any(nil), list...)
		for _, n := range added[strings.ToLower(parent)] {
			if have[strings.ToLower(n)] {
				return nil, fmt.Errorf("skins: %s lists %s already", parent, n)
			}
			list = append(list, n)
		}
		if len(list) > MaxShaperSkins {
			return nil, fmt.Errorf("skins: %s would list %d skins; shaper select's skin page shows at most %d",
				parent, len(list), MaxShaperSkins)
		}
		v.Set("skin", list)
		b, err := g.ts.Write(t, v, assetdata.WriteOptions{Like: like})
		if err != nil {
			return nil, fmt.Errorf("skins: %s: %w", parent, err)
		}
		out = append(out, snap.File{Name: binPath(parent), Data: b})
	}
	return out, nil
}
