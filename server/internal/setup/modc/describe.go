package modc

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"dawngate/server/internal/setup/mapc"
)

// LineMax is the most characters a line of DescribeMod has: the match's System line's limit (MAPRULES9's
// MatchNoteMaxRunes).
const LineMax = 200

// DescribeMod is the one text players read about a mod (the lobby, the match's System line, the site): lines of at
// most LineMax characters, deterministic, in this order: the author's description, the Q/W/E ranks with the first
// level a player can take each (firstTake), the ultimate, the ability points, the health, the attribute edits (one line
// when they would need more than EditLinesMax), the abilities, the economy, the changed items, the rules
// (mapc.DescribeRules, with the players' word vim), the maps. Shapers, stats and items have the names the game shows. The
// title is the caller's heading. The client's lobby shows the first eight lines (client_ui/lobby/RulesPanel.as). Vectors:
// server/testdata/modrules/describe.json.
func DescribeMod(m *Mod) []string { return DescribeModNamed(m, nil) }

// DescribeModNamed is DescribeMod with the maps line's list entries (tags and Level names) named by name, the map's
// display name where the caller knows one (MODMAPS: dgserver names them at serve time); with nil or "" the game's own two
// maps have their names and any other keeps the entry.
func DescribeModNamed(m *Mod, name func(entry string) string) []string {
	var lines []string
	if m.Description != "" {
		lines = append(lines, m.Description)
	}
	if l := m.Levelling; l != nil {
		s := l.Schedule()
		lines = append(lines, abilityLine(s), ultimateLine(s), pointsLine(s))
	}
	if sh := m.Shapers; sh != nil {
		if h := sh.Health; h != nil && h.Level1 != nil {
			at := 20
			if h.SameAt != nil {
				at = *h.SameAt
			}
			lines = append(lines, fmt.Sprintf("Max health %s at level 1, the normal game's at level %d.", percent(*h.Level1), at))
		}
		lines = append(lines, editLines(sh.Edits)...)
	}
	if l := abilitiesLine(m); l != "" {
		lines = append(lines, l)
	}
	lines = append(lines, economyLines(m.Economy)...)
	lines = append(lines, itemLines(m.Items)...)
	if summary, _ := mapc.DescribeRules(m.Rules); summary != "" {
		summary = strings.ReplaceAll(summary, "gold", "vim") // the map editor's word for it
		lines = append(lines, wrap("Rules: ", strings.Split(strings.TrimSuffix(summary, "."), "; "), "; ", ".")...)
	}
	switch s := m.Maps; {
	case s == nil || s.Mode == MapsAll:
		lines = append(lines, "Played on every map.")
	case s.Mode == MapsOwn:
		lines = append(lines, wrap("Played only on its own maps: ", m.Bundled.Displays, ", ", ".")...)
	case s.Mode == MapsList:
		list := make([]string, len(s.List))
		for i, e := range s.List {
			if name != nil {
				list[i] = name(e)
			}
			if list[i] == "" {
				list[i] = gameMapName(e)
			}
		}
		lines = append(lines, wrap("Played only on: ", list, ", ", ".")...)
	}
	return lines
}

// gameMapName names the game's two maps by their tag or Level name; any other entry stays as it is.
func gameMapName(entry string) string {
	switch strings.ToLower(entry) {
	case "sm", "sm_map_v5":
		return "The Dawngate"
	case "mm", "mm_map_v3":
		return "Anshavar Pass"
	}
	return entry
}

// abilitiesLine says how many of the abilities' numbers the mod changes; "" when it changes none and the ranks are the
// normal game's.
func abilitiesLine(m *Mod) string {
	a := m.Abilities
	if a == nil {
		return ""
	}
	set, kept := len(a.Numbers), 0
	for _, e := range a.Exceptions {
		if e.Keep != nil && *e.Keep {
			kept++
		} else {
			set++
		}
	}
	var parts []string
	if set > 0 {
		parts = append(parts, fmt.Sprintf("%d changed", set))
	}
	if kept > 0 {
		parts = append(parts, fmt.Sprintf("%d left as in the normal game", kept))
	}
	switch fitted := !classicRanks(m.Levelling); {
	case len(parts) == 0 && !fitted:
		return ""
	case len(parts) == 0:
		return "Ability numbers fitted to the new ranks."
	case fitted:
		parts = append(parts, "the others fitted to the new ranks")
	}
	return "Ability numbers: " + strings.Join(parts, ", ") + "."
}

// classicRanks tells whether l (nil: no block) leaves the rank counts as classic's.
func classicRanks(l *Levelling) bool {
	return l == nil || intv(l.AbilityRanks, ClassicAbilityRanks) == ClassicAbilityRanks &&
		intv(l.UltimateRanks, ClassicUltimateRanks) == ClassicUltimateRanks
}

func abilityLine(s *Schedule) string {
	low := min(s.Start[0], s.Start[1], s.Start[2])
	var head string
	switch {
	case s.Start[0] == s.Start[1] && s.Start[1] == s.Start[2] && low > 0:
		head = fmt.Sprintf("Q/W/E start at rank %d and go to rank %d", low, s.AbilityRanks)
	case s.Start[0] == s.Start[1] && s.Start[1] == s.Start[2]:
		head = fmt.Sprintf("Q/W/E go to rank %d", s.AbilityRanks)
	default:
		head = fmt.Sprintf("Q starts at rank %d, W at rank %d, E at rank %d; Q/W/E go to rank %d", s.Start[0],
			s.Start[1], s.Start[2], s.AbilityRanks)
	}
	var opens []string
	for r := low + 1; r <= s.AbilityRanks; r++ {
		from := 0 // the highest start below r: the ability that needs the fewest points for it
		for _, st := range s.Start[:3] {
			if st < r {
				from = max(from, st)
			}
		}
		lv := firstTake(s, r, from, openLevel(r, s.K, s.Every))
		if lv == 0 {
			continue
		}
		if len(opens) == 0 {
			opens = append(opens, fmt.Sprintf("rank %d from level %d", r, lv))
		} else {
			opens = append(opens, fmt.Sprintf("%d from %d", r, lv))
		}
	}
	if len(opens) > 0 {
		head += " (" + strings.Join(opens, ", ") + ")"
	}
	return head + "."
}

func ultimateLine(s *Schedule) string {
	if s.UltimateAuto {
		if s.Start[3] > 0 {
			return fmt.Sprintf("The ultimate starts at rank %d and ranks by itself at levels %s.", s.Start[3],
				joinInts(s.UltimateLevels))
		}
		return fmt.Sprintf("The ultimate ranks by itself at levels %s.", joinInts(s.UltimateLevels))
	}
	head := fmt.Sprintf("The ultimate goes to rank %d", s.UltimateRanks)
	if s.Start[3] > 0 {
		head = fmt.Sprintf("The ultimate starts at rank %d and goes to rank %d", s.Start[3], s.UltimateRanks)
	}
	var opens []string
	for r := s.Start[3] + 1; r <= s.UltimateRanks; r++ {
		for open := 1; open <= Levels; open++ {
			if s.UltimateCaps[open-1] >= r {
				lv := firstTake(s, r, s.Start[3], open)
				if lv == 0 {
					break
				}
				if len(opens) == 0 {
					opens = append(opens, fmt.Sprintf("rank %d from level %d", r, lv))
				} else {
					opens = append(opens, fmt.Sprintf("%d from %d", r, lv))
				}
				break
			}
		}
	}
	if len(opens) > 0 {
		head += " (" + strings.Join(opens, ", ") + ")"
	}
	return head + "."
}

// firstTake is the first level at which a player can take rank r of an ability that starts at rank start: the later
// of open (the level the rank opens at) and the level by which the ability points, all spent on that ability, reach
// it. 0: the points never reach it (Check warns of that), and the rank is left out of the text.
func firstTake(s *Schedule, r, start, open int) int {
	need, have := r-start, 0
	for lv := 1; lv <= Levels; lv++ {
		have += s.Points[lv-1]
		if have >= need {
			return max(open, lv)
		}
	}
	return 0
}

func pointsLine(s *Schedule) string {
	var none []int
	var more []string
	for i, p := range s.Points {
		switch {
		case p == 0:
			none = append(none, i+1)
		case p > 1:
			more = append(more, fmt.Sprintf("%d at level %d", p, i+1))
		}
	}
	var parts []string
	switch len(none) {
	case 0:
	case 1:
		parts = append(parts, fmt.Sprintf("none at level %d", none[0]))
	default:
		parts = append(parts, "none at levels "+joinInts(none))
	}
	parts = append(parts, more...)
	if len(parts) == 0 {
		return fmt.Sprintf("Ability points: one a level (%d in all).", s.TotalPoints())
	}
	return fmt.Sprintf("Ability points: %s, one at every other level (%d in all).", strings.Join(parts, ", "),
		s.TotalPoints())
}

// EditLinesMax is the most lines the attribute edits take one by one. A mod whose edits need more gets one line instead:
// each stat and how many shapers it changes for (M42: a balance with 174 edits for 35 shapers would otherwise fill the
// lobby; the mod's own description points to where every number is).
const EditLinesMax = 2

func editLines(edits []Edit) []string {
	lines := wrap(editsHead, editTexts(edits), "; ", ".")
	if len(lines) <= EditLinesMax {
		return lines
	}
	type change struct {
		every   bool
		shapers map[string]bool
	}
	var stats []string // in the order of their first edit
	by := map[string]*change{}
	for _, e := range edits {
		s := wordsOf(e.Member).name
		c := by[s]
		if c == nil {
			c = &change{shapers: map[string]bool{}}
			by[s] = c
			stats = append(stats, s)
		}
		if e.everyShaper() {
			c.every = true
			continue
		}
		for _, n := range e.Shapers.Names {
			c.shapers[n] = true
		}
	}
	type group struct {
		who   string
		stats []string
	}
	var groups []*group // the stats of the same shapers stand together: not those of as many others
	of := map[string]*group{}
	for _, s := range stats {
		who, set := plural(len(by[s].shapers), "shaper"), strings.Join(slices.Sorted(maps.Keys(by[s].shapers)), "\n")
		if by[s].every || coversAll(by[s].shapers) {
			who, set = "every shaper", ""
		}
		if of[set] == nil {
			of[set] = &group{who: who}
			groups = append(groups, of[set])
		}
		of[set].stats = append(of[set].stats, s)
	}
	var parts []string
	for i, g := range groups {
		word := " for "
		if i == 0 {
			word = " changed for "
		}
		parts = append(parts, andList(g.stats)+word+g.who)
	}
	return wrap(editsHead, parts, ", ", ".")
}

const editsHead = "Shapers: "

// editTexts are the edits one by one. A stat scaled alike at level 1 and per level is one change of the stat.
func editTexts(edits []Edit) []string {
	var parts []string
	done := map[int]bool{}
	for i, e := range edits {
		if done[i] {
			continue
		}
		s, whole := wordsOf(e.Member), false
		if e.Scale != nil && e.Set == nil && s.pair != "" {
			for j := i + 1; j < len(edits); j++ {
				o := edits[j]
				if !done[j] && o.Member == s.pair && o.Set == nil && o.Scale != nil && *o.Scale == *e.Scale && sameShapers(e, o) {
					done[j], whole = true, true
					break
				}
			}
		}
		parts = append(parts, s.change(e, whole)+" for "+whoText(e))
	}
	return parts
}

func sameShapers(a, b Edit) bool {
	if a.everyShaper() || b.everyShaper() {
		return a.everyShaper() == b.everyShaper()
	}
	x, y := slices.Clone(a.Shapers.Names), slices.Clone(b.Shapers.Names)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// shaperNames are the shapers a player can pick by their names in mod.json, as the game shows them (build 854; the server
// that writes this text needn't have the game's files). modctool's TestCatalogGame compares them with a game copy.
var shaperNames = map[string]string{
	"alpha": "Fenmore", "artificer": "Petrus", "artist": "Zeri", "bloodmage": "Viyana", "creature": "Vex", "dancer": "Ashabel",
	"deepone": "Viridian", "desecrator": "Desecrator", "doll": "Mina", "dreamer": "Dibs", "druid": "Marah", "enforcer": "Basko",
	"golem": "Faris", "guardian": "Raina", "gunman": "Varion", "highhuntress": "Nissa", "hutank": "Flin & Sgt. Buttersworth",
	"kingofmasks": "King of Masks", "loremaster": "Zalgus", "merchantprincess": "Mikella", "otter": "Moya", "outlaw": "Ronan",
	"penitent": "Salous", "planeswalker": "Lillin", "raider": "Kahgen", "savage": "Kensu", "sculptor": "Renzo",
	"shadowassassin": "Kindra", "shepherd": "Kel", "skycaptain": "Tess", "snowqueen": "Sakari", "survivor": "Freia",
	"tidalqueen": "Amarynth", "warden": "Cerulean", "warlockknight": "Voluc",
}

// coversAll tells whether the names hold every shaper a player can pick.
func coversAll(names map[string]bool) bool {
	for id := range shaperNames {
		if !names[id] {
			return false
		}
	}
	return true
}

// whoText names an edit's shapers: "every shaper", "Fenmore and Moya", and "everyone except Kindra" for more than half of
// them.
func whoText(e Edit) string {
	if e.everyShaper() {
		return "every shaper"
	}
	in := map[string]bool{}
	var names []string
	known := 0
	for _, id := range e.Shapers.Names {
		if in[id] {
			continue
		}
		in[id] = true
		n, ok := shaperNames[id]
		if ok {
			known++
		} else {
			n = id // no shaper a player can pick
		}
		names = append(names, n)
	}
	switch {
	case known < len(names) || known*2 <= len(shaperNames):
		return andList(names)
	case known == len(shaperNames):
		return "every shaper"
	}
	var out []string
	for id, n := range shaperNames {
		if !in[id] {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return "everyone except " + andList(out)
}

// statWords is how players say a ClassAttributes member (ClassAttributesNumbers).
type statWords struct {
	name   string  // the stat, the same for its member at level 1 and the one per level
	pair   string  // the other one of the two
	when   string  // " at level 1", " per level" or ""
	unit   string  // after a value
	factor float64 // a value is shown times this (0: 1)
	whole  bool    // shown as a whole number
}

const at1, perLevel = " at level 1", " per level"

var statTable = map[string]statWords{
	"baseHealth":                      {name: "health", pair: "healthPerLevel", when: at1},
	"healthPerLevel":                  {name: "health", pair: "baseHealth", when: perLevel},
	"baseHealthRegen":                 {name: "health regen", pair: "healthRegenPerLevel", when: at1, unit: " per 5 seconds"},
	"healthRegenPerLevel":             {name: "health regen", pair: "baseHealthRegen", when: perLevel, unit: " per 5 seconds"},
	"baseResourcePoints":              {name: "resource", pair: "resourcePointsPerLevel", when: at1},
	"resourcePointsPerLevel":          {name: "resource", pair: "baseResourcePoints", when: perLevel},
	"baseResourcePointRegen":          {name: "resource regen", unit: " per 5 seconds"},
	"basePower":                       {name: "power", pair: "powerPerLevel", when: at1},
	"powerPerLevel":                   {name: "power", pair: "basePower", when: perLevel},
	"baseHaste":                       {name: "haste", pair: "hastePerLevel", when: at1},
	"hastePerLevel":                   {name: "haste", pair: "baseHaste", when: perLevel},
	"baseMovementSpeed":               {name: "movement speed", factor: 34, whole: true},
	"basePhysicalDamageReduction":     {name: "armor", pair: "physicalDamageReductionPerLevel", when: at1},
	"physicalDamageReductionPerLevel": {name: "armor", pair: "basePhysicalDamageReduction", when: perLevel},
	"baseMagicalDamageReduction":      {name: "magic resistance", pair: "magicalDamageReductionPerLevel", when: at1},
	"magicalDamageReductionPerLevel":  {name: "magic resistance", pair: "baseMagicalDamageReduction", when: perLevel},
	"attackSpeedPercentPerLevel":      {name: "attack speed", when: perLevel, unit: "%", factor: 100},
	"basicAttackDamagePerLevel":       {name: "basic attack damage", when: perLevel},
	"deathTimeBeforeFadeOut":          {name: "the time a body stays after death", unit: " s"},
	"healthBarOffset":                 {name: "the height of the health bar"},
}

// wordsOf is a member's words; one without a line in the table (the game has 0 there for every shaper, so no mod may change
// it) is its own name in words.
func wordsOf(member string) statWords {
	if s, ok := statTable[member]; ok {
		return s
	}
	var b strings.Builder
	for _, r := range member {
		if unicode.IsUpper(r) {
			b.WriteByte(' ')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return statWords{name: b.String()}
}

// change is an edit of the stat in words: "Power 5 at level 1", "Movement speed +5%", "Armor per level +10%"; whole: the
// same factor at level 1 and per level.
func (s statWords) change(e Edit, whole bool) string {
	name := strings.ToUpper(s.name[:1]) + s.name[1:]
	switch {
	case e.Set != nil:
		v := *e.Set
		if s.factor != 0 {
			v *= s.factor
		}
		if s.whole {
			v = math.Round(v)
		}
		return name + " " + num(v) + s.unit + s.when
	case e.Scale == nil:
		return name
	case whole:
		return name + " " + percent(*e.Scale)
	case s.when == perLevel:
		return name + s.when + " " + percent(*e.Scale)
	}
	return name + " " + percent(*e.Scale) + s.when
}

// andList joins "a", "a and b", "a, b and c".
func andList(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// wrap fills lines of at most LineMax characters with whole parts: the first and every further line start with
// prefix, the last ends with end. A part longer than a line is cut with "...".
func wrap(prefix string, parts []string, sep, end string) []string {
	if len(parts) == 0 {
		return nil
	}
	var lines []string
	cur := ""
	for _, p := range parts {
		if cur == "" {
			cur = prefix + p
		} else if utf8.RuneCountInString(cur+sep+p+end) <= LineMax {
			cur += sep + p
		} else {
			lines = append(lines, cur+end)
			cur = prefix + p
		}
	}
	lines = append(lines, cur+end)
	for i, l := range lines {
		if utf8.RuneCountInString(l) > LineMax {
			r := []rune(l)
			lines[i] = string(r[:LineMax-1]) + "\u2026"
		}
	}
	return lines
}

// percent is a factor as a change in percent, as exact as a factor of four decimals: "+5%", "-0.04%". A smaller change
// keeps its first digit, so that no change reads as 0.
func percent(f float64) string {
	p := (f - 1) * 100
	r := math.Round(p*100) / 100
	if r == 0 && p != 0 {
		r, _ = strconv.ParseFloat(strconv.FormatFloat(p, 'g', 1, 64), 64)
	}
	t := strconv.FormatFloat(r, 'f', -1, 64) + "%"
	if r < 0 {
		return t
	}
	return "+" + t
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// num writes a number with at most four decimals and no trailing zeros.
func num(v float64) string {
	return strconv.FormatFloat(math.Round(v*10000)/10000, 'f', -1, 64)
}
