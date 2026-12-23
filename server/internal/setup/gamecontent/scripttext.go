package gamecontent

// The texts of an ability or modifier script outside a match, for every rank at once: its name, its short and full
// descriptions as the Locale holds them, the full one with its tokens filled the way the client's tooltip code fills
// them (passivetext.go) but with a value per rank ("65/115/165/215/265" where the ranks differ), the rank-up lines
// the tooltip labels ("~rankUpText0x0f7cd85d.damage~": Locale label "Damage", a value per rank), and the plain
// numbers a page about the ability shows (cooldown, cost, range, icon).

import (
	"errors"
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
)

// ScriptText is one script's texts and numbers (see the file comment). A value per rank is a list with one entry
// per rank (1 … Ranks); a number the script holds once is a list of one.
type ScriptText struct {
	Script      string             `json:"script"`
	Name        string             `json:"name,omitempty"`        // localizedName, tags dropped
	Short       string             `json:"short,omitempty"`       // localizedShortDescription, plain
	Raw         string             `json:"raw,omitempty"`         // the description as the Locale holds it
	Ranks       int                `json:"ranks"`                 // the ranks the tokens were filled for
	Text        string             `json:"text,omitempty"`        // the description filled, plain
	Parts       []content.TextPart `json:"parts,omitempty"`       // the same as coloured runs
	Dropped     []string           `json:"dropped,omitempty"`     // its lines that need a match (plain, "?" for the value)
	RankStats   []RankStat         `json:"rankStats,omitempty"`   // the rank-up lines
	Cooldown    []float64          `json:"cooldown,omitempty"`    // seconds
	Cost        []float64          `json:"cost,omitempty"`        // resourcePointCost
	Range       []float64          `json:"range,omitempty"`       // metres
	Icon        string             `json:"icon,omitempty"`        // the texture path the script names
	Unavailable string             `json:"unavailable,omitempty"` // why a script has no texts (not in the game)
}

// RankStat is a rank-up line: the Locale label of a "~rankUpText<id>.[<script>.]<token>~" token (its "~N~" prefix,
// the order, dropped) and the token's value at each rank.
type RankStat struct {
	Label   string   `json:"label"`
	Order   int      `json:"order"`
	Percent bool     `json:"percent,omitempty"` // "rankUpTextPercent…": the value is a percentage
	Values  []string `json:"values"`
}

// ScriptTexts reads the scripts and the Locale of a game folder (any form DataDir takes).
type ScriptTexts struct {
	sc  *scripts
	loc *assetdata.Locale

	misnamed map[uint32]dbpf.Entry // the scripts whose key isn't their name's, by their name's (Overlay)
}

// OpenScriptTexts opens ServerData.package and the English Locale of a game folder.
func OpenScriptTexts(gameDir string) (*ScriptTexts, error) {
	data, err := DataDir(gameDir)
	if err != nil {
		return nil, err
	}
	sc, err := openScripts(data)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	pkg, err := dbpf.Open(filepath.Join(data, LocalePackage))
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	loc, err := assetdata.LoadLocale(pkg)
	if err != nil {
		return nil, fmt.Errorf("gamecontent: %w", err)
	}
	return &ScriptTexts{sc: sc, loc: loc}, nil
}

var (
	rankUpRe  = regexp.MustCompile(`^rankUpText(Percent)?0x([0-9A-Fa-f]{8})\.`)
	orderRe   = regexp.MustCompile(`^~(\d+)~`)
	errNoText = errors.New("no such script in ServerData.package")
)

// Text is the named script's texts, its tokens filled for ranks 1 … ranks (at least 1).
func (t *ScriptTexts) Text(name string, ranks int) (ScriptText, error) {
	ranks = max(ranks, 1)
	out := ScriptText{Script: name, Ranks: ranks}
	s := t.sc.get(name)
	if s == nil {
		return out, fmt.Errorf("%s: %w", name, errNoText)
	}
	out.Script = s.Name
	if g, ok := s.Field("localizedName").(luac.GUID); ok {
		out.Name = strings.TrimSpace(html.UnescapeString(stripTags(guidText(s, g, t.loc))))
	}
	if g, ok := s.Field("localizedShortDescription").(luac.GUID); ok {
		out.Short = strings.TrimSpace(html.UnescapeString(stripTags(brRe.ReplaceAllString(guidText(s, g, t.loc), "\n"))))
	}
	out.Raw = rankedDescription(s, 1, t.loc)
	t.fill(&out, s, withoutLead(out.Raw), nil)
	out.Cooldown = numbers(s.Field("cooldown"))
	out.Cost = numbers(s.Field("resourcePointCost"))
	out.Range = numbers(s.Field("range"))
	if icon, ok := s.Field("icon").(string); ok {
		out.Icon = icon
	}
	return out, nil
}

// withoutLead is a description without the name it starts with.
func withoutLead(raw string) string {
	if m := fontLead.FindStringIndex(raw); m != nil {
		return strings.TrimLeft(raw[m[1]:], " ")
	}
	return raw
}

// Numbers is a script's field as numbers: a number as one value, a per-rank table as its values in rank order; nil
// for a field that is neither (missing, a string, an asset). An error names a script the game lacks.
func (t *ScriptTexts) Numbers(script, field string) ([]float64, error) {
	s := t.sc.get(script)
	if s == nil {
		return nil, fmt.Errorf("%s: %w", script, errNoText)
	}
	return numbers(s.Field(field)), nil
}

// Fill fills a text's tokens as Text does, for ranks 1 … ranks: a token without a script names own ("" or a script
// the game lacks: such a token's line needs a match). The result's Raw is raw; the script's own fields stay empty.
func (t *ScriptTexts) Fill(raw, own string, ranks int) ScriptText {
	out := ScriptText{Script: own, Raw: raw, Ranks: max(ranks, 1)}
	var s *luac.Script
	if own != "" {
		s = t.sc.get(own)
	}
	t.fill(&out, s, raw, nil)
	return out
}

// atLevel sets the shaper's level in a handler's context (p.myObjectLevel, which the client's tooltip context
// carries: Fenmore's passive): a value by level, written "26.4 (+6.4 per level)" [inferred: the field's name; the
// item browser leaves such lines out].
func atLevel(p *luac.Table) { p.Set("myObjectLevel", luac.Scaled{Attr: luac.LevelAttr, Factor: 1}) }

// fill sets out's Text, Parts, Dropped and RankStats from raw, its tokens filled for ranks 1 … out.Ranks with s as
// the text's own script (nil: none). mark, when not nil, may wrap a token's value in marks of its own (tooltip.go).
func (t *ScriptTexts) fill(out *ScriptText, s *luac.Script, raw string, mark func(sc *luac.Script, token, value string) string) {
	ranks := out.Ranks
	// every rank's value of a token; "a/b/c" where they differ
	perRank := func(sc *luac.Script, token string, prec int) []string {
		vals := make([]string, ranks)
		for r := 1; r <= ranks; r++ {
			vals[r-1] = scriptTokenWith(t.sc, sc, token, prec, r, atLevel)
		}
		return vals
	}
	joined := func(vals []string) string {
		for _, v := range vals {
			if v == unknownMark {
				return unknownMark
			}
		}
		for _, v := range vals[1:] {
			if v != vals[0] {
				return strings.Join(vals, "/")
			}
		}
		return vals[0]
	}
	filled := fillTokens(t.sc, s, raw, "", func(sc *luac.Script, token string, prec int) string {
		v := joined(perRank(sc, token, prec))
		if mark != nil && v != unknownMark {
			v = mark(sc, token, v)
		}
		return v
	})
	out.Text, out.Parts = textRuns(filled)
	for _, line := range brRe.Split(filled, -1) {
		if strings.Contains(line, unknownMark) {
			plain := strings.ReplaceAll(line, unknownMark, "?")
			out.Dropped = append(out.Dropped, strings.TrimSpace(html.UnescapeString(markRe.ReplaceAllString(plain, ""))))
		}
	}
	// the rank-up lines, in the order their labels give
	seen := map[string]bool{}
	for _, m := range tokenRe.FindAllStringSubmatch(raw, -1) {
		rm := rankUpRe.FindStringSubmatch(m[2])
		if rm == nil || seen[m[0]] {
			continue
		}
		seen[m[0]] = true
		id, _ := strconv.ParseUint(rm[2], 16, 32)
		label, _ := t.loc.TextAny(uint32(id))
		st := RankStat{Percent: rm[1] != ""}
		if om := orderRe.FindStringSubmatch(label); om != nil {
			st.Order, _ = strconv.Atoi(om[1])
			label = label[len(om[0]):]
		}
		st.Label = strings.TrimSpace(html.UnescapeString(stripTags(label)))
		target := t.tokenTarget(s, m[2])
		prec, _ := strconv.Atoi(m[1])
		st.Values = perRank(target, m[3], prec)
		for i, v := range st.Values {
			if v == unknownMark {
				st.Values[i] = "?"
			}
		}
		out.RankStats = append(out.RankStats, st)
	}
	sort.SliceStable(out.RankStats, func(i, j int) bool { return out.RankStats[i].Order < out.RankStats[j].Order })
}

// tokenTarget is the script a rank-up token's path names, else the text's own (own).
func (t *ScriptTexts) tokenTarget(own *luac.Script, path string) *luac.Script {
	if name := tokenScript(path); name != "" && !rankUpRe.MatchString(name+".") {
		if x := t.sc.get(name); x != nil {
			return x
		}
	}
	return own
}

// numbers is a number or a per-rank table of numbers as a list (nil for anything else).
func numbers(v luac.Value) []float64 {
	switch x := v.(type) {
	case float64:
		return []float64{x}
	case *luac.Table:
		var out []float64
		for i := 1; ; i++ {
			f, ok := x.Get(float64(i)).(float64)
			if !ok {
				break
			}
			out = append(out, f)
		}
		return out
	}
	return nil
}
