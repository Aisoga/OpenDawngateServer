package modctool

// The number tables' labels, in this order: the game's own rank-up label (the description's token names the script's field
// or its number follows exactly one), the table in labels.json, the field's name turned into words. An "own" entry of
// the table comes before the game's label. A single number's label is the one in "tables", then the one in "numbers",
// then its name in words.
//
// labels.json (edit it by hand; a line per entry) has five sections: "tables" by "<script>.<field>", a table's or a
// single number's, "fields" by a table's name alone, for every script without an entry of its own, "numbers" by a single
// number's name alone, "stats" for the shapers' attributes and "parts" by script: what its technical numbers belong to
// ("Shield"), where the script's name doesn't say it well (partOf). Within one ability no two numbers may have the same
// label and part (TestCatalogGame). A label says what the number does (AbilityNumber.Does), which isn't always what its
// field is called. An entry:
//
//	label      what a player reads
//	unit       what follows the number: "%", "s", "°" ("" none)
//	factor     what the number is multiplied by before it is shown (100 for a share shown as %, -100 for a reduction
//	           the game writes as a negative share, 8 for a tick's damage shown as the whole, 34 for a distance or a
//	           speed: what is 1 metre in the scripts is 34 in the game's texts)
//	of         the attribute a single number is a share of ("Power")
//	group      damage, healing, cooldown, cost, range, duration, ratio or other (left out: worked out from the words)
//	technical  true: not one of the ability's main numbers
//	main       true: a single number that is a main one though no text prints it
//	own        true: it wins over the game's label, which two numbers of the ability share

import (
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"unicode"

	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/modc"
)

//go:embed labels.json
var labelsJSON []byte

// The groups an entry can be in.
const (
	GroupDamage   = "damage"
	GroupHealing  = "healing"
	GroupCooldown = "cooldown"
	GroupCost     = "cost"
	GroupRange    = "range"
	GroupDuration = "duration"
	GroupRatio    = "ratio"
	GroupOther    = "other"
)

// Where a label comes from.
const (
	FromGame  = "game"  // the game's rank-up label
	FromTable = "table" // labels.json
	FromName  = "name"  // nothing but the field's name tells what the number is
)

type label struct {
	Label     string  `json:"label"`
	Unit      string  `json:"unit"`
	Factor    float64 `json:"factor"`
	Of        string  `json:"of"`
	Group     string  `json:"group"`
	Technical bool    `json:"technical"`
	Main      bool    `json:"main"`
	Own       bool    `json:"own"`

	from   string
	common bool // from "fields" or "numbers"
}

type labelFile struct {
	Fields  map[string]label  `json:"fields"`
	Numbers map[string]label  `json:"numbers"`
	Stats   map[string]label  `json:"stats"`
	Tables  map[string]label  `json:"tables"`
	Parts   map[string]string `json:"parts"`
}

// ownLabels is labels.json.
var ownLabels = func() (f labelFile) {
	if err := json.Unmarshal(labelsJSON, &f); err != nil {
		panic("modctool: labels.json: " + err.Error())
	}
	return f
}()

// gameLabels are the rank-up labels by "<script>.<field>", lower case.
type gameLabels map[string]gamecontent.RankLabel

// add takes a description's rank-up tokens. A number the text calculates from others has no label here, nor has one
// that isn't the field times one number (the text of a value of Power, "100% + 10%"). A field with two labels keeps
// the one that shows it as it is, then the game's first.
func (g gameLabels) add(labels []gamecontent.RankLabel) {
	for _, l := range labels {
		if l.Source == nil || l.Source.Factor == 0 || l.Label == "" {
			continue
		}
		k := strings.ToLower(l.Source.Script + "." + l.Source.Field)
		old, ok := g[k]
		plain := func(x gamecontent.RankLabel) bool {
			return math.Abs(x.Source.Factor) == 1 || math.Abs(x.Source.Factor) == 100
		}
		if !ok || plain(l) && !plain(old) || plain(l) == plain(old) && l.Order < old.Order {
			g[k] = l
		}
	}
}

// of is a number table's label.
func (g gameLabels) of(script, field string) label {
	own, inTables := ownLabels.Tables[script+"."+field]
	common, inFields := ownLabels.Fields[field]
	var l label
	if gl, ok := g[strings.ToLower(script+"."+field)]; ok && !own.Own {
		l = label{Label: gl.Label, Factor: gl.Source.Factor, Group: own.Group, from: FromGame}
		switch {
		case gl.Percent:
			l.Unit = "%"
		case inTables:
			l.Unit = own.Unit
		case inFields:
			l.Unit = common.Unit
		}
		if !gl.Percent && l.Unit == "%" { // our own unit is of another reading of the number
			l.Unit = ""
		}
	} else if inTables {
		l, l.from = own, FromTable
	} else if inFields {
		l, l.from, l.common = common, FromTable, true
	} else {
		l = label{Label: words(field), Technical: true, from: FromName}
	}
	if l.Factor == 0 {
		l.Factor = 1
	}
	if l.Group == "" && inFields && common.Group != "" {
		l.Group = common.Group
	}
	if l.Group == "" {
		l.Group = groupOf(field, l.Label, l.Unit)
	}
	return l
}

// ofNumber is a single number's label. One that no use was found for has only its name to go by.
func ofNumber(n modc.AbilityNumber) label {
	l, own := ownLabels.Tables[n.Script+"."+n.Name]
	l.from = FromTable
	if !own {
		var ok bool
		if l, ok = ownLabels.Numbers[n.Name]; ok {
			l.from, l.common = FromTable, true
		} else {
			l = label{Label: words(n.Name), Technical: true, from: FromName}
		}
	}
	if n.Refused == modc.RefusedUnread {
		l.from = FromName
	}
	if l.Factor == 0 {
		l.Factor = 1
	}
	if l.Group == "" {
		l.Group = groupOf(n.Name, l.Label, l.Unit)
	}
	return l
}

// locked says to a player why a single number can't be changed, by AbilityNumber.Refused.
var locked = map[string]string{
	modc.RefusedUnread:    "Nothing in the game was found to use this number, so changing it would most likely do nothing.",
	modc.RefusedCount:     "This counts something, such as shots, ticks or stacks. A mod can only change amounts, not counts.",
	modc.RefusedSwitch:    "The game chooses by exactly this number and uses it for no amount, so another one could break the ability.",
	modc.RefusedZero:      "This is 0 in the normal game, and a mod can only set a quarter to four times the normal number.",
	modc.RefusedTooltip:   "This number is only written in the tooltip: changing it would change the text, but not the ability.",
	modc.RefusedUndecided: "It isn't certain what the game does with this number, so a mod can't change it.",
	modc.RefusedRewritten: "The game sets this number anew during a match, so a mod's number wouldn't stay.",
}

var scriptStart = regexp.MustCompile(`^(ability|modifier)_[^_]+_?((Q|W|E|R|P|Basic|Passive)(_|$))?`)

// partOf says what a script's technical numbers belong to: the "parts" table's words, else the script's name after the
// shaper and the slot ("modifier_Enforcer_W_Shield" is "Shield"; "" when nothing is left).
func partOf(script string) string {
	if p, ok := ownLabels.Parts[script]; ok {
		return p
	}
	return words(strings.ReplaceAll(scriptStart.ReplaceAllString(script, ""), "_", ""))
}

// groupOf works a number's group out from its field's name, its label and its unit.
func groupOf(field, label, unit string) string {
	f, l := strings.ToLower(field), strings.ToLower(label)
	has := func(ws ...string) bool {
		for _, w := range ws {
			if strings.Contains(f, w) || strings.Contains(l, w) {
				return true
			}
		}
		return false
	}
	switch {
	case strings.Contains(f, "coefficient") || strings.Contains(f, "ratio") && !strings.Contains(f, "duration"):
		return GroupRatio
	case has("cooldown", "recharge"):
		return GroupCooldown
	case has("cost"):
		return GroupCost
	case has("reduc", "resist", "armor"):
		return GroupOther
	case has("damage"):
		return GroupDamage
	case has("heal", "shield", "lifedrain", "lifesteal") && !has("health"):
		return GroupHealing
	case has("range", "radius", "width", "distance"):
		return GroupRange
	case has("duration") || unit == "s":
		return GroupDuration
	}
	return GroupOther
}

// words is a field's name in words: "moveSpeedIncrease" is "Move speed increase".
func words(field string) string {
	var b strings.Builder
	rs := []rune(field)
	for i, r := range rs {
		if i > 0 && unicode.IsUpper(r) && (!unicode.IsUpper(rs[i-1]) || i+1 < len(rs) && unicode.IsLower(rs[i+1])) {
			b.WriteByte(' ')
		}
		if r == '_' {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	s := []rune(strings.TrimSpace(b.String()))
	if len(s) > 0 {
		s[0] = unicode.ToUpper(s[0])
	}
	return string(s)
}
