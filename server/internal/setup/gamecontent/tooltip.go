package gamecontent

// An ability's tooltip with changed numbers and with the source of each number (the mod compiler's `modc tooltip` and
// the labels of its catalog). The changed numbers come from running changed scripts (Overlay), never from replacing
// text. A number's source is found by running the script again with one of its fields changed at a time: a number that
// follows exactly one field comes from it; one that follows two (a total: damage times duration) is calculated and has
// no source.

import (
	"fmt"
	"html"
	"math"
	"strconv"
	"strings"

	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/luac"
)

// TooltipPart is a run of a tooltip's text: its colour ("" the default) and, for a number that comes from one field of
// one script, that script and field.
type TooltipPart struct {
	Text   string `json:"t"`
	Color  string `json:"c,omitempty"`
	Script string `json:"script,omitempty"`
	Field  string `json:"field,omitempty"`
}

// Tooltip is a script's description as ScriptText has it, its parts with their sources.
type Tooltip struct {
	Ranks int           `json:"ranks"`
	Raw   string        `json:"raw"`
	Text  string        `json:"text"`
	Parts []TooltipPart `json:"parts"`
}

// NumberSource is the one field a token's number comes from. Factor is what the text multiplies it by (100 for a
// share shown as a percentage), 0 when that isn't one number for all ranks.
type NumberSource struct {
	Script, Field string
	Factor        float64
}

// RankLabel is a rank-up token of a description: the Locale's label, whether the label's kind is a percentage or the
// text writes a % behind the number, the token's script and name, and the field the number comes from (nil: calculated,
// or it needs a match).
type RankLabel struct {
	Label         string
	Order         int
	Percent       bool
	Script, Token string
	Source        *NumberSource
}

// Overlay is t with some scripts' chunks replaced (by name; each must register that name): their texts, and the texts
// of the scripts that read their fields, come from running the new chunks. t is unchanged.
func (t *ScriptTexts) Overlay(chunks map[string][]byte) (*ScriptTexts, error) {
	if t.misnamed == nil {
		t.misnamed = map[uint32]dbpf.Entry{}
		for _, e := range t.sc.byKey {
			if s := t.sc.load(e); s != nil {
				if k := fnv(s.Name); k != uint32(e.Instance) {
					if _, taken := t.sc.byKey[k]; !taken {
						if old, dup := t.misnamed[k]; !dup || e.Instance < old.Instance {
							t.misnamed[k] = e
						}
					}
				}
			}
		}
	}
	sc := &scripts{pkg: t.sc.pkg, byKey: make(map[uint32]dbpf.Entry, len(t.sc.byKey)), byName: map[string]*luac.Script{},
		scanned: true}
	for k, e := range t.misnamed {
		sc.byKey[k] = e
	}
	for k, e := range t.sc.byKey {
		sc.byKey[k] = e
	}
	for name, chunk := range chunks {
		s, err := luac.Load(chunk)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if !strings.EqualFold(s.Name, name) {
			return nil, fmt.Errorf("%s: the chunk registers %q", name, s.Name)
		}
		if s.Env != nil {
			s.Env.Lookup = sc.table
		}
		delete(sc.byKey, fnv(name))
		sc.byName[strings.ToLower(name)] = s
	}
	return &ScriptTexts{sc: sc, loc: t.loc, misnamed: t.misnamed}, nil
}

// The marks around a number with a source in a filled text: open, the source's index as a rune, the number, close.
// Private-use runes, which no text of the game holds.
const (
	markOpen  = '\uE000'
	markClose = '\uE001'
	markFirst = '\uE010'
	markMost  = 0xE00
)

// Tooltip is the named script's description, its numbers at ranks 1 … ranks (at least 1) and their sources.
func (t *ScriptTexts) Tooltip(name string, ranks int) (Tooltip, error) {
	s := t.sc.get(name)
	if s == nil {
		return Tooltip{}, fmt.Errorf("%s: %w", name, errNoText)
	}
	st := ScriptText{Ranks: max(ranks, 1), Raw: rankedDescription(s, 1, t.loc)}
	var sources []NumberSource
	t.fill(&st, s, withoutLead(st.Raw), func(sc *luac.Script, token, value string) string {
		src := t.source(sc, token, st.Ranks)
		if src == nil || len(sources) == markMost {
			return value
		}
		sources = append(sources, *src)
		// "65% of Power": the mark holds the number, not the attribute's words (textRuns matches those)
		number, words := value, ""
		if i := strings.LastIndex(value, " of "); i >= 0 {
			number, words = value[:i], value[i:]
		}
		return string(markOpen) + string(markFirst+rune(len(sources)-1)) + number + string(markClose) + words
	})
	out := Tooltip{Ranks: st.Ranks, Raw: st.Raw, Parts: []TooltipPart{}}
	var text strings.Builder
	var in *NumberSource
	for _, p := range st.Parts {
		rest := p.Text
		for rest != "" {
			i := strings.IndexAny(rest, string(markOpen)+string(markClose))
			piece := rest
			if i >= 0 {
				piece = rest[:i]
			}
			if piece != "" {
				tp := TooltipPart{Text: piece, Color: p.Color}
				if in != nil {
					tp.Script, tp.Field = in.Script, in.Field
				}
				out.Parts = append(out.Parts, tp)
				text.WriteString(piece)
			}
			if i < 0 {
				break
			}
			r := []rune(rest[i:])
			if r[0] == markOpen {
				in, r = &sources[r[1]-markFirst], r[2:]
			} else {
				in, r = nil, r[1:]
			}
			rest = string(r)
		}
	}
	out.Text = strings.TrimSpace(text.String())
	return out, nil
}

// LocaleText is an English text of the Locale by its table and id, plain ("" when it has none).
func (t *ScriptTexts) LocaleText(table, id uint32) string {
	s, _ := t.loc.Text(table, id)
	return strings.TrimSpace(html.UnescapeString(stripTags(s)))
}

// RankLabels are the rank-up tokens of the named script's description, in the text's order.
func (t *ScriptTexts) RankLabels(name string, ranks int) ([]RankLabel, error) {
	s := t.sc.get(name)
	if s == nil {
		return nil, fmt.Errorf("%s: %w", name, errNoText)
	}
	raw := rankedDescription(s, 1, t.loc)
	var out []RankLabel
	for _, at := range tokenRe.FindAllStringSubmatchIndex(raw, -1) {
		path, token := raw[at[4]:at[5]], raw[at[6]:at[7]]
		rm := rankUpRe.FindStringSubmatch(path)
		if rm == nil {
			continue
		}
		id, _ := strconv.ParseUint(rm[2], 16, 32)
		label, _ := t.loc.TextAny(uint32(id))
		l := RankLabel{Token: token, Percent: rm[1] != "" || strings.HasPrefix(raw[at[1]:], "%")}
		if om := orderRe.FindStringSubmatch(label); om != nil {
			l.Order, _ = strconv.Atoi(om[1])
			label = label[len(om[0]):]
		}
		l.Label = strings.TrimSpace(html.UnescapeString(stripTags(label)))
		target := t.tokenTarget(s, path)
		l.Script, l.Source = target.Name, t.source(target, token, max(ranks, 1))
		out = append(out, l)
	}
	return out, nil
}

// TokenFields gives, for each of the tokens of the named script's description, every field its number follows: one for
// a number that comes from a field (Tooltip's source), several for one the text calculates.
func (t *ScriptTexts) TokenFields(name string, ranks int) ([][]NumberSource, error) {
	s := t.sc.get(name)
	if s == nil {
		return nil, fmt.Errorf("%s: %w", name, errNoText)
	}
	var out [][]NumberSource
	seen := map[string]bool{}
	for _, m := range tokenRe.FindAllStringSubmatch(rankedDescription(s, 1, t.loc), -1) {
		target := t.tokenTarget(s, m[2])
		if target == nil || seen[target.Name+"."+m[3]] {
			continue
		}
		seen[target.Name+"."+m[3]] = true
		if fs := t.sources(target, m[3], max(ranks, 1), 0); len(fs) > 0 {
			out = append(out, fs)
		}
	}
	return out, nil
}

// sourcePrecision is the decimals source compares and measures values with.
const sourcePrecision = 9

// source finds the one field a token's number comes from. nil: it follows none or more than one.
func (t *ScriptTexts) source(sc *luac.Script, token string, ranks int) *NumberSource {
	if fs := t.sources(sc, token, ranks, 2); len(fs) == 1 {
		return &fs[0]
	}
	return nil
}

// sources finds the fields a token's number follows, at most most of them (0: all): every number and number table of
// the token's script, and of the scripts its handler reads, is changed in turn and the token run again.
func (t *ScriptTexts) sources(sc *luac.Script, token string, ranks, most int) []NumberSource {
	if sc == nil {
		return nil
	}
	type owner struct {
		name  string
		table *luac.Table
	}
	owners := []owner{{sc.Name, sc.Table}}
	if sc.Env != nil && sc.Env.Lookup != nil {
		lookup, seen := sc.Env.Lookup, map[string]bool{strings.ToLower(sc.Name): true}
		sc.Env.Lookup = func(name string) luac.Value {
			v := lookup(name)
			if tb, ok := v.(*luac.Table); ok && !seen[strings.ToLower(name)] {
				seen[strings.ToLower(name)] = true
				if s := t.sc.cache[name]; s != nil {
					name = s.Name
				}
				owners = append(owners, owner{name, tb})
			}
			return v
		}
		defer func() { sc.Env.Lookup = lookup }()
	}
	at := []int{1}
	if ranks > 1 {
		at = append(at, ranks)
	}
	run := func(rank int) string { return scriptTokenWith(t.sc, sc, token, sourcePrecision, rank, atLevel) }
	base := make([]string, len(at))
	for i, r := range at {
		base[i] = run(r)
	}
	var out []NumberSource
	for i := 0; i < len(owners); i++ {
		o := owners[i]
		for _, k := range o.table.Keys {
			field, ok := k.(string)
			if !ok {
				continue
			}
			was := o.table.Get(k)
			other := changed(was)
			if other == nil {
				continue
			}
			follows := func() (yes bool) {
				defer o.table.Set(k, was) // a panic must not leave the changed number in the script
				o.table.Set(k, other)
				for j, r := range at {
					yes = yes || run(r) != base[j]
				}
				return yes
			}()
			if !follows {
				continue
			}
			found := NumberSource{Script: o.name, Field: field}
			for j, r := range at {
				own, _ := ranked(was, r).(float64)
				shown, err := strconv.ParseFloat(base[j], 64)
				f := 0.0
				if err == nil && own != 0 {
					f = math.Round(shown/own*1e4) / 1e4
				}
				if j > 0 && f != found.Factor {
					f = 0
				}
				found.Factor = f
				if f == 0 {
					break
				}
			}
			if out = append(out, found); len(out) == most {
				return out
			}
		}
	}
	return out
}

// changed is a number or a table of numbers with every number another one; nil for any other value.
func changed(v luac.Value) luac.Value {
	other := func(x float64) float64 { return x*1.37 + 0.731 }
	switch x := v.(type) {
	case float64:
		return other(x)
	case *luac.Table:
		vals := numbers(x)
		if len(vals) == 0 {
			return nil
		}
		out := luac.NewTable()
		for i, n := range vals {
			out.Set(float64(i+1), other(n))
		}
		return out
	}
	return nil
}
