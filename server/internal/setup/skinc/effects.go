package skinc

import (
	"fmt"
	"math"
	"reflect"
	"regexp"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/skinlimit"
)

// EffectsFile is the package's ability effects: the skin's own defs of its shaper's skinned events and how their
// effects draw, in today's terms (content.SkinEvent, content.SkinFire). A direct form of the data, not rules: SKINFX
// derives such lists from the game files later; until then a maker writes every event and effect name.
const EffectsFile = "effects.json"

// Effects is effects.json: format (1, optional), events (content.SkinEvent each, its members in lower case: event,
// def, look, dark, recolor, effects with from, name, donor, rate) and fire (content.SkinFire: recolor, textures,
// models, red_flame_textures, red_flame_only, model_dark; the hero folder is the shaper's).
type Effects struct {
	Format *int                `json:"format,omitempty"`
	Events []content.SkinEvent `json:"events"`
	Fire   *content.SkinFire   `json:"fire,omitempty"`
}

// The bounds of effects.json.
const (
	MaxEvents        = skinlimit.Events        // events
	MaxEventEffects  = skinlimit.EventEffects  // effects of one event
	MaxFireFiles     = skinlimit.FireFiles     // fire textures, and fire models
	MaxEffectNameLen = skinlimit.EffectNameLen // an event's, def's or effect's name
	MaxFirePathLen   = skinlimit.FirePathLen   // a fire texture's or model's path
	MaxFireStops     = skinlimit.FireStops
)

var (
	effectNameRE = regexp.MustCompile(`\A[A-Za-z0-9_]+\z`)
	archiveRE    = regexp.MustCompile(`\A[A-Za-z0-9_.-]+\.snap\z`)
	gamePathRE   = regexp.MustCompile(`\A[A-Za-z0-9_][A-Za-z0-9_./-]*\z`)
)

// checkEffects is effects.json's rules that need no game: the names (effects.names), the looks and styles
// (effects.look), the numbers (effects.range) and the game files named (effects.files). Whether the events, effects
// and files exist in the game is the build's (build.fail).
func checkEffects(name string, e *Effects) []Finding {
	var out []Finding
	add := func(rule, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: Error, Skin: name, File: EffectsFile, Message: fmt.Sprintf(format, a...)})
	}
	if e.Format != nil && *e.Format != Format {
		add(RuleFormatVersion, "format %d; this compiler reads format %d", *e.Format, Format)
	}
	if len(e.Events) == 0 {
		add(RuleEffectsLook, "events: at least one (without effects of its own a skin has no effects.json)")
	}
	if len(e.Events) > MaxEvents {
		add(RuleEffectsLook, "%d events; at most %d", len(e.Events), MaxEvents)
	}
	if n := effectCount(e); n > skinlimit.FxEffects { // SKINSEC: the rule form's bound on effect copies, for format 1 too
		add(RuleEffectsLook, "%d effects in all; at most %d", n, skinlimit.FxEffects)
	}
	own := func(what, v string) {
		switch {
		case len(v) > MaxEffectNameLen || !effectNameRE.MatchString(v):
			add(RuleEffectsNames, "%s %q: A-Z, a-z, 0-9 and _, at most %d characters", what, v, MaxEffectNameLen)
		case !strings.HasPrefix(v, name+"_"):
			add(RuleEffectsNames, "%s %q: a name of the skin's own starts with %s_", what, v, name)
		}
	}
	game := func(what, v string) {
		if len(v) > MaxEffectNameLen || !effectNameRE.MatchString(v) {
			add(RuleEffectsNames, "%s %q: A-Z, a-z, 0-9 and _, at most %d characters", what, v, MaxEffectNameLen)
		}
	}
	events, defs, effects := map[string]bool{}, map[string]bool{}, map[string]string{}
	fire := false
	for i, ev := range e.Events {
		at := fmt.Sprintf("events[%d]", i)
		game(at+".event", ev.Event)
		own(at+".def", ev.Def)
		if events[strings.ToLower(ev.Event)] {
			add(RuleEffectsNames, "%s: the event %s twice", at, ev.Event)
		}
		events[strings.ToLower(ev.Event)] = true
		if defs[strings.ToLower(ev.Def)] {
			add(RuleEffectsNames, "%s: the def %s twice", at, ev.Def)
		}
		defs[strings.ToLower(ev.Def)] = true
		switch ev.Look {
		case content.LookOwn, content.LookDonor, content.LookFire:
		default:
			add(RuleEffectsLook, "%s: look %q; one of own, donor, fire", at, ev.Look)
		}
		fire = fire || ev.Look == content.LookFire
		switch {
		case ev.Look != content.LookFire && ev.Dark != "":
			add(RuleEffectsLook, "%s: dark is a fire event's", at)
		case !darkStyle(ev.Dark):
			add(RuleEffectsLook, "%s: dark %q; one of charcoal, redflame, steam (or none: charcoal)", at, ev.Dark)
		}
		switch {
		case ev.Look == content.LookOwn && ev.Recolor == nil:
			add(RuleEffectsLook, "%s: an own event needs its recolor", at)
		case ev.Look != content.LookOwn && ev.Recolor != nil:
			add(RuleEffectsLook, "%s: recolor is an own event's (a fire event's colours are fire.recolor)", at)
		case ev.Recolor != nil:
			if msg := checkEffectRecolor(ev.Recolor); msg != "" {
				add(RuleEffectsRange, "%s.recolor: %s", at, msg)
			}
		}
		if len(ev.Effects) == 0 || len(ev.Effects) > MaxEventEffects {
			add(RuleEffectsLook, "%s: %d effects; 1 to %d", at, len(ev.Effects), MaxEventEffects)
		}
		for k, a := range ev.Effects {
			ea := fmt.Sprintf("%s.effects[%d]", at, k)
			game(ea+".from", a.From)
			own(ea+".name", a.Name)
			// one copy per name: events that share an effect name the same copy (Kindra's basic hit effect is
			// three events'), so it is made of the same effect, in the same look and style
			sig := fmt.Sprintf("%s|%s|%s|%v|%s|%s", strings.ToLower(a.From), strings.ToLower(a.Donor), ev.Look, a.Rate, ev.Dark, recolorKey(ev.Recolor))
			if o, ok := effects[strings.ToLower(a.Name)]; ok && o != sig {
				add(RuleEffectsNames, "%s: %s is another event's effect made otherwise (from, donor, rate, look, dark or recolor)", ea, a.Name)
			}
			effects[strings.ToLower(a.Name)] = sig
			switch {
			case ev.Look == content.LookDonor && a.Donor == "":
				add(RuleEffectsLook, "%s: a donor event's effect names its donor", ea)
			case ev.Look == content.LookOwn && a.Donor != "":
				add(RuleEffectsLook, "%s: donor is a fire or donor event's", ea)
			case a.Donor != "":
				game(ea+".donor", a.Donor)
			}
			switch {
			case a.Rate != 0 && ev.Look != content.LookFire:
				add(RuleEffectsLook, "%s: rate is a fire event's", ea)
			case a.Rate != 0 && !(a.Rate >= content.RateOff && a.Rate <= skinlimit.FireRate):
				add(RuleEffectsRange, "%s: rate %v; %g (nothing emitted) to %v, or none (as shipped)", ea, a.Rate, content.RateOff,
					skinlimit.FireRate)
			}
		}
	}
	switch {
	case fire && e.Fire == nil:
		add(RuleEffectsLook, "fire events without fire (their colours, textures and models)")
	case !fire && e.Fire != nil:
		add(RuleEffectsLook, "fire without a fire event")
	case e.Fire != nil:
		f := e.Fire
		if msg := checkFireRecolor(&f.Recolor); msg != "" {
			add(RuleEffectsRange, "fire.recolor: %s", msg)
		}
		if !darkStyle(f.ModelDark) {
			add(RuleEffectsLook, "fire.model_dark %q; one of charcoal, redflame, steam (or none: charcoal)", f.ModelDark)
		}
		if len(f.Textures) > MaxFireFiles || len(f.Models) > MaxFireFiles {
			add(RuleEffectsFiles, "%d textures and %d models; at most %d each", len(f.Textures), len(f.Models), MaxFireFiles)
		}
		paths, archives := map[string]bool{}, map[string]bool{}
		for i, t := range f.Textures {
			if archives[strings.ToLower(t.Archive)] = true; len(archives) == skinlimit.FireArchives+1 {
				add(RuleEffectsFiles, "fire.textures[%d]: a %dth archive; at most %d (each is read whole)", i, len(archives), skinlimit.FireArchives)
			}
			if !archiveRE.MatchString(t.Archive) || len(t.Archive) > MaxFileName {
				add(RuleEffectsFiles, "fire.textures[%d]: archive %q is an archive's file name (textures.snap)", i, t.Archive)
			}
			if msg := gamePath(t.Path, ".dds"); msg != "" {
				add(RuleEffectsFiles, "fire.textures[%d]: %s", i, msg)
			}
			if paths[strings.ToLower(t.Path)] {
				add(RuleEffectsFiles, "fire.textures[%d]: %s twice", i, t.Path)
			}
			paths[strings.ToLower(t.Path)] = true
		}
		models := map[string]bool{}
		for i, m := range f.Models {
			if msg := gamePath(m, ".bmdl"); msg != "" {
				add(RuleEffectsFiles, "fire.models[%d]: %s", i, msg)
			}
			if models[strings.ToLower(m)] {
				add(RuleEffectsFiles, "fire.models[%d]: %s twice", i, m)
			}
			models[strings.ToLower(m)] = true
		}
		// each entry once (SKINSEC): the build makes one texture copy per red_flame_textures entry and loops
		// red_flame_only per texture, so 24,000 repeats of one name in 1 MB were 2.4 GB and minutes of work
		red, only := map[string]bool{}, map[string]bool{}
		for i, p := range f.RedFlameTextures {
			if !paths[strings.ToLower(p)] {
				add(RuleEffectsFiles, "fire.red_flame_textures[%d]: %s is none of fire.textures", i, p)
			}
			if red[strings.ToLower(p)] {
				add(RuleEffectsFiles, "fire.red_flame_textures[%d]: %s twice", i, p)
			}
			red[strings.ToLower(p)] = true
		}
		for i, p := range f.RedFlameOnly {
			if !red[strings.ToLower(p)] {
				add(RuleEffectsFiles, "fire.red_flame_only[%d]: %s is none of fire.red_flame_textures", i, p)
			}
			if only[strings.ToLower(p)] {
				add(RuleEffectsFiles, "fire.red_flame_only[%d]: %s twice", i, p)
			}
			only[strings.ToLower(p)] = true
		}
	}
	return out
}

// effectCount is format 1's effect entries over all its events.
func effectCount(e *Effects) int {
	n := 0
	for _, ev := range e.Events {
		n += len(ev.Effects)
	}
	return n
}

func recolorKey(r *content.EffectRecolor) string {
	if r == nil {
		return ""
	}
	return fmt.Sprintf("%v", *r)
}

func darkStyle(s string) bool {
	switch s {
	case "", content.DarkCharcoal, content.DarkRedFlame, content.DarkSteam:
		return true
	}
	return false
}

// gamePath is a game file's path rule: forward slashes, no . or .. part, the extension ext.
func gamePath(p, ext string) string {
	ok := len(p) <= MaxFirePathLen && gamePathRE.MatchString(p) && strings.HasSuffix(strings.ToLower(p), ext)
	for _, part := range strings.Split(p, "/") {
		ok = ok && part != "" && part != "." && part != ".."
	}
	if !ok {
		return fmt.Sprintf("%q: a game file's path (A-Z, a-z, 0-9, _, ., - and /, no . or .. part, at most %d, ending %s)", p, MaxFirePathLen, ext)
	}
	return ""
}

func in(v, lo, hi float64) bool { return !math.IsNaN(v) && v >= lo && v <= hi }

// checkEffectRecolor is an own event's recolour (content.EffectRecolor).
func checkEffectRecolor(r *content.EffectRecolor) string {
	switch {
	case !in(r.Hue[0], 0, 360) || !in(r.Hue[1], 0, 360) || r.Hue[0] >= r.Hue[1]:
		return fmt.Sprintf("hue %v: two degrees 0..360, rising", r.Hue)
	case !in(r.To[0], -360, 720) || !in(r.To[1], -360, 720):
		return fmt.Sprintf("to %v: degrees -360..720", r.To)
	case !in(r.SatMin, 0, 1):
		return fmt.Sprintf("sat_min %v: 0..1", r.SatMin)
	case !in(r.Value, 0.05, 8):
		return fmt.Sprintf("value %v: 0.05..8", r.Value)
	case !in(r.Black, 0, 1):
		return fmt.Sprintf("black %v: 0..1", r.Black)
	case !in(r.Dark[0], 0, 360) || !in(r.Dark[1], 0, 1) || !in(r.Dark[2], 0, 1):
		return fmt.Sprintf("dark %v: hue 0..360, saturation and value 0..1", r.Dark)
	}
	return ""
}

// checkFireRecolor is fire.recolor (content.FireRecolor).
func checkFireRecolor(r *content.FireRecolor) string {
	switch {
	case !in(r.Hue[0], 0, 360) || !in(r.Hue[1], 0, 720) || r.Hue[0] >= r.Hue[1] || r.Hue[1]-r.Hue[0] > 360:
		return fmt.Sprintf("hue %v: degrees, rising, the first 0..360, at most 360 apart (past 360 wraps)", r.Hue)
	case !in(r.Feather, 0, 180):
		return fmt.Sprintf("feather %v: 0..180 degrees", r.Feather)
	case !in(r.Chroma[0], 0, 1) || !in(r.Chroma[1], 0, 1) || r.Chroma[0] >= r.Chroma[1]:
		return fmt.Sprintf("chroma %v: 0..1, rising", r.Chroma)
	case len(r.Stops) == 0 || len(r.Stops) > MaxFireStops:
		return fmt.Sprintf("stops: 1 to %d", MaxFireStops)
	case r.Dark != [2]float64{} && (!in(r.Dark[0], 0, 1) || !in(r.Dark[1], 0, 1) || r.Dark[0] >= r.Dark[1]):
		return fmt.Sprintf("dark %v: 0..1, rising (or none)", r.Dark)
	case !in(r.DarkSat, 0, 1) || !in(r.MinSat, 0, 1) || !in(r.PaleSat, 0, 1):
		return fmt.Sprintf("dark_sat %v, min_sat %v, pale_sat %v: 0..1", r.DarkSat, r.MinSat, r.PaleSat)
	case !in(r.RedFlame.Hue[0], -360, 720) || !in(r.RedFlame.Hue[1], -360, 720) || !in(r.RedFlame.Sat, 0, 1) ||
		!in(r.RedFlame.Value[0], 0, 1) || !in(r.RedFlame.Value[1], 0, 1):
		return fmt.Sprintf("red_flame %+v: hue degrees -360..720, sat and value 0..1", r.RedFlame)
	case !in(r.Steam.Hue, 0, 360) || !in(r.Steam.Sat, 0, 1) || !in(r.Steam.Value[0], 0, 1) || !in(r.Steam.Value[1], 0, 1):
		return fmt.Sprintf("steam %+v: hue 0..360, sat and value 0..1", r.Steam)
	}
	for i, s := range r.Stops {
		if !in(s.V, 0, 1) || !in(s.Hue, -360, 720) || (i > 0 && s.V <= r.Stops[i-1].V) {
			return fmt.Sprintf("stops[%d] %+v: v 0..1 rising, hue -360..720", i, s)
		}
	}
	return ""
}

// checkArrays refuses a JSON array of the wrong length for a Go array (encoding/json fills or drops silently): raw is
// the value decoded into any, t the Go type it was decoded into.
func checkArrays(raw any, t reflect.Type, at string) error {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Array:
		l, ok := raw.([]any)
		if !ok || len(l) != t.Len() {
			return fmt.Errorf("%s: %d numbers", at, t.Len())
		}
		for i, x := range l {
			if err := checkArrays(x, t.Elem(), fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case reflect.Slice:
		l, _ := raw.([]any)
		for i, x := range l {
			if err := checkArrays(x, t.Elem(), fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		m, _ := raw.(map[string]any)
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if name == "" || name == "-" {
				continue
			}
			if x, ok := m[name]; ok {
				p := name
				if at != "" {
					p = at + "." + name
				}
				if err := checkArrays(x, f.Type, p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
