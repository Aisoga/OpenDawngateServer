package gamecontent

// The passives' texts of the Spiritstones and Sparks (the website's loadout editor): the line the game's Loadouts
// screen shows for a perk's passive modifier, under a page's statistics ("Loadout Statistics") and in a stone's or
// Spark's tooltip (in the list and on the board).
//
// The client builds every one of those lines the same way (FUN_0047B9E0, which fills a stats object's "stats" and
// "passives" for the summary, SetSummaryStats, and for the tooltips' data; FUN_004141C0 the same for a perk's one-line
// summary): for each modifier the static ability's localizedShortDescription (FUN_008FDE20: its localizedGroup and id),
// its tokens filled by the tooltip translator with no creature and no rank (vtable +0x40 called with 0, 0), then
// L"%ls %ls" of the label for the ability's activation type (Locale table 0x4B510965: 0x1041A3D2 "Unique Passive -",
// 0x1041A3D3 "Stackable Passive -", 0x0E091AB0 "Passive -"; the same switch as the shop's, passiveKind) and that text.
// So "<font color="#9999FF">Unique Passive</font> - <font color="#FFFF99">Hoplite</font>: You gain bonus Power equal
// to 10% of your Armor."

import (
	"html"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/luac"
)

// perkLabelTable is the Locale table of the passive labels (its name isn't known; the client names it by this id).
const perkLabelTable = 0x4B510965

// perkLabelIDs are the labels by passiveKind.
var perkLabelIDs = map[string]uint32{"unique": 0x1041A3D2, "stackable": 0x1041A3D3, "": 0x0E091AB0}

// perkPassive is the line the Loadouts screen shows for the passive modifier s; false when the game's files don't
// give all of it (no short description, no label, a token only a match can fill): the editor then names the stone.
func perkPassive(sc *scripts, s *luac.Script, loc *assetdata.Locale) (content.PerkPassive, bool) {
	g, ok := s.Field("localizedShortDescription").(luac.GUID)
	if !ok {
		return content.PerkPassive{}, false
	}
	short := strings.TrimSpace(guidText(s, g, loc))
	label, ok := loc.Text(perkLabelTable, perkLabelIDs[passiveKind(s)])
	label = strings.TrimSpace(label)
	if short == "" || !ok || label == "" {
		return content.PerkPassive{}, false
	}
	// the tokens as the tooltip translator fills them without a creature; the client passes no rank, a value per
	// rank is taken at its first (ranked) [inferred: every perk modifier of build 854 holds plain numbers]
	fill := func(raw string) (string, bool) {
		filled := fillTokens(sc, s, raw, "", func(x *luac.Script, token string, prec int) string {
			return scriptToken(sc, x, token, prec, 1)
		})
		return filled, !strings.Contains(filled, unknownMark) && !strings.Contains(filled, "~")
	}
	line, ok := fill(label + " " + short)
	if !ok {
		return content.PerkPassive{}, false
	}
	p := content.PerkPassive{Modifier: s.Name, Label: plainText(label)}
	p.Label = strings.TrimSpace(strings.TrimSuffix(p.Label, "-"))
	body := short
	if m := fontLead.FindStringSubmatchIndex(short); m != nil {
		p.Name = plainText(short[m[2]:m[3]])
		body = strings.TrimLeft(short[m[1]:], " ")
	}
	sentence, _ := fill(body)
	p.Sentence, _ = textRuns(sentence)
	p.Text, p.Parts = textRuns(line)
	return p, p.Text != ""
}

// plainText is markup as its plain text: tags dropped, entities decoded, blanks at the ends trimmed.
func plainText(s string) string { return strings.TrimSpace(html.UnescapeString(stripTags(s))) }

// resolvePerkPassives fills every perk's Passives from its modifiers' scripts (in Modifiers' order; a modifier
// whose line the files don't give is left out).
func resolvePerkPassives(c *content.Content, sc *scripts, loc *assetdata.Locale) {
	for i := range c.Perks {
		p := &c.Perks[i]
		p.Passives = nil
		for _, m := range p.Modifiers {
			if s := sc.get(m); s != nil {
				if pp, ok := perkPassive(sc, s, loc); ok {
					pp.Modifier = m // the name the perk gives (the script's own may differ in case)
					p.Passives = append(p.Passives, pp)
				}
			}
		}
	}
}
