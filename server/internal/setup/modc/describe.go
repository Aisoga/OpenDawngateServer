package modc

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"dawngate/server/internal/setup/mapc"
)

// LineMax is the most characters a line of DescribeMod has: the match's System line's limit (MAPRULES9's
// MatchNoteMaxRunes).
const LineMax = 200

// DescribeMod is the one text players read about a mod (the lobby, the match's System line, the site): lines of at
// most LineMax characters, deterministic, in this order: the author's description, the Q/W/E ranks with the first
// level a player can take each (firstTake), the ultimate, the ability points, the health, the attribute edits, the abilities, the
// economy, the changed items, the rules
// (mapc.DescribeRules), the maps. The title is the caller's heading. Vectors: server/testdata/modrules/describe.json.
func DescribeMod(m *Mod) []string { return DescribeModNamed(m, nil) }

// DescribeModNamed is DescribeMod with the maps line's list entries (tags and Level names) named by name, the map's
// display name where the caller knows one (MODMAPS: dgserver names them at serve time); nil or "" keeps the entry.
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
			lines = append(lines, fmt.Sprintf("Max health %s at level 1, classic's at level %d.", percent(*h.Level1), at))
		}
		var parts []string
		for _, e := range sh.Edits {
			parts = append(parts, editText(e))
		}
		lines = append(lines, wrap("Shaper attributes: ", parts, "; ", ".")...)
	}
	if a := m.Abilities; a != nil {
		t := "Ability numbers resampled to the new ranks"
		set, kept := 0, 0
		for _, e := range a.Exceptions {
			if e.Keep != nil && *e.Keep {
				kept++
			} else {
				set++
			}
		}
		var ex []string
		if set > 0 {
			ex = append(ex, plural(set, "table")+" set by the mod")
		}
		if kept > 0 {
			ex = append(ex, plural(kept, "table")+" kept as classic's")
		}
		if len(ex) > 0 {
			t += " (" + strings.Join(ex, ", ") + ")"
		}
		lines = append(lines, t+".")
	}
	lines = append(lines, economyLines(m.Economy)...)
	lines = append(lines, itemLines(m.Items)...)
	if summary, _ := mapc.DescribeRules(m.Rules); summary != "" {
		lines = append(lines, wrap("Rules: ", strings.Split(strings.TrimSuffix(summary, "."), "; "), "; ", ".")...)
	}
	switch s := m.Maps; {
	case s == nil || s.Mode == MapsAll:
		lines = append(lines, "Played on every map.")
	case s.Mode == MapsOwn:
		lines = append(lines, wrap("Played only on its own maps: ", m.Bundled.Displays, ", ", ".")...)
	case s.Mode == MapsList:
		list := s.List
		if name != nil {
			list = make([]string, len(s.List))
			for i, e := range s.List {
				if list[i] = name(e); list[i] == "" {
					list[i] = e
				}
			}
		}
		lines = append(lines, wrap("Played only on: ", list, ", ", ".")...)
	}
	return lines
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

func editText(e Edit) string {
	var v string
	switch {
	case e.Set != nil:
		v = e.Member + " set to " + num(*e.Set)
	case e.Scale != nil:
		v = e.Member + " x" + num(*e.Scale)
	default:
		v = e.Member
	}
	if e.everyShaper() {
		return v + " for every shaper"
	}
	return v + " for " + strings.Join(e.Shapers.Names, ", ")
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

func percent(f float64) string {
	p := math.Round((f-1)*1000) / 10
	if p >= 0 {
		return "+" + num(p) + "%"
	}
	return num(p) + "%"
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
