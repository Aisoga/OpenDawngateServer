package dgserver

// The history page's item tooltip. game.json carries, beside the seats, the tooltip of every item the match's
// inventories and purchases name ("itemInfo", by asset id): what the in-match shop's hover tooltip and the Collection's
// item card show, from the content's item details
// (format 3, gamecontent): the name, the kind and tier, the group, the cost, the stat lines, the passives and the
// active. Per match rather than one file of every item: a match names some 10-60 items at about 0.4 KB each (the
// seeded match 31 of --test-history-seed: 56 items, 23 KB), build 854's 106 items would be about 44 KB on every match
// opened, and Start-Client's front passes only the pages' three JSON files to a server (front_scrub.go), so a fourth
// file would need a new Start-Client too.

import (
	"regexp"
	"strconv"
	"strings"

	"dawngate/server/internal/content"
)

// historyItemInfo is one item's tooltip. Type is "item", "spell" (a battle spell) or "consumable"; Tier an item's
// Basic, Advanced or Legendary (the name's colour); Cost the shop's full price (0: the tooltip shows none).
type historyItemInfo struct {
	Name     string               `json:"name"`
	Type     string               `json:"type"`
	Tier     string               `json:"tier,omitempty"`
	Group    string               `json:"group,omitempty"`
	Cost     int                  `json:"cost"`
	Stats    [][]content.TextPart `json:"stats"`
	Passives []historyItemText    `json:"passives"`
	Active   *historyItemText     `json:"active,omitempty"`
}

// historyItemText is a passive or the active: Kind "unique", "stackable" (a passive) or "" (the page's label), Title
// its name, Parts its text as coloured runs ("\n" breaks lines), Cooldown the active's in seconds (0: none known).
type historyItemText struct {
	Kind     string             `json:"kind,omitempty"`
	Title    string             `json:"title,omitempty"`
	Parts    []content.TextPart `json:"parts"`
	Cooldown float64            `json:"cooldown,omitempty"`
}

// tipColor is a run's colour as the page may use it; anything else is plain.
var tipColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// itemTooltip is a match item's tooltip from its content entry (title: its name as the history shows it).
func itemTooltip(it content.MatchItem, title string) *historyItemInfo {
	t := &historyItemInfo{Name: title, Type: "item", Group: it.Group, Cost: it.Cost, Stats: [][]content.TextPart{},
		Passives: []historyItemText{}}
	switch {
	case strings.EqualFold(it.Category, "Ability"):
		t.Type = "spell"
	case it.Consumable || strings.EqualFold(it.Category, "Consumable"):
		t.Type = "consumable"
	default:
		t.Tier = it.Tier
	}
	if t.Cost < 0 {
		t.Cost = 0
	}
	for _, s := range it.Stats {
		parts := tipParts(s.Parts, "")
		if len(parts) == 0 { // no shop line in the content (a dump's): the value and the attribute's name
			parts = []content.TextPart{{Text: "+" + strconv.FormatFloat(float64(s.Value), 'f', -1, 32) + " " + s.ID}}
		}
		t.Stats = append(t.Stats, parts)
	}
	for _, p := range it.Passives {
		title := p.Title
		if title == "" && p.Text == "" && len(p.Parts) == 0 {
			continue // a dump's passive: only a script name, nothing a player could read
		}
		t.Passives = append(t.Passives, historyItemText{Kind: p.Kind, Title: title, Parts: tipParts(p.Parts, p.Text)})
	}
	if a := it.ActiveInfo; a != nil && (a.Text != "" || len(a.Parts) > 0 || a.Title != "") {
		t.Active = &historyItemText{Kind: a.Kind, Title: a.Title, Parts: tipParts(a.Parts, a.Text), Cooldown: a.Cooldown}
	}
	return t
}

// tipParts are a text's runs with only the colours the page may use (text: the plain text when there are no runs).
func tipParts(parts []content.TextPart, text string) []content.TextPart {
	out := []content.TextPart{}
	for _, p := range parts {
		if p.Text == "" {
			continue
		}
		c := p.Color
		if !tipColor.MatchString(c) {
			c = ""
		}
		out = append(out, content.TextPart{Text: p.Text, Color: c})
	}
	if len(out) == 0 && text != "" {
		out = append(out, content.TextPart{Text: text})
	}
	return out
}

// addItemInfo puts an item's tooltip into a match's map when the content knows the item.
func (h *history) addItemInfo(m map[string]*historyItemInfo, id int64) {
	if it, ok := h.items[id]; ok && it.info != nil {
		m[strconv.FormatInt(id, 10)] = it.info
	}
}
