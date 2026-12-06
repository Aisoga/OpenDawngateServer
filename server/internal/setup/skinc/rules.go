package skinc

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/skins"
)

// The rules' ids. Each has a failing fixture in server/testdata/skins/bad/<id>/ (or a test that makes one when a
// fixture can't hold it: the limits, a collision). Game: the rule needs the game files (skinc check --copy).
const (
	RuleNameSyntax      = "name.syntax"      // <shaper>_<skin>: [a-z0-9_], a letter first, at most 48
	RuleNameReserved    = "name.reserved"    // ends _default or _dollghost
	RuleNameShaper      = "name.shaper"      // no shaper's key or display name before the first _, or skin.json's shaper disagrees (game)
	RuleNameShipped     = "name.shipped"     // a shipped Noun's, item's, event's or default skin's name (game)
	RuleNameTable       = "name.table"       // its string table id (FNV-1 of the name) is a shipped table's (game)
	RuleNameFolder      = "name.folder"      // its folder (the name after the shaper's prefix) is a shipped one of the hero (game)
	RuleFilesUnknown    = "files.unknown"    // a file or folder the format doesn't know
	RuleFilesName       = "files.name"       // a file name outside [A-Za-z0-9_.-], too long, or twice in another case
	RuleFilesLimits     = "files.limits"     // more than 64 files or 64 MB, a JSON over 1 MB
	RuleJSONStrict      = "json.strict"      // skin.json: not one JSON object, a name not lower case, an unknown member or one twice, a wrong type
	RuleFormatVersion   = "format.version"   // skin.json's format isn't 1
	RuleTextLimits      = "text.limits"      // a text too long, empty where given, or with a control character
	RuleTintRange       = "tint.range"       // a tint component outside 0..1
	RuleRecolorRange    = "recolor.range"    // a recolour without hue or to, or a value outside its range
	RulePNGDecode       = "png.decode"       // not a PNG
	RulePNGSize         = "png.size"         // a side over 4096
	RuleTextureName     = "textures.name"    // a drop names no base texture (game)
	RuleTextureSize     = "textures.size"    // a drop isn't its base texture's size (game)
	RuleTextureTwice    = "textures.twice"   // one texture dropped in twice, or dropped in and painted
	RuleTextureDelta    = "textures.delta"   // a packed texture with an alpha other than 0 or 255
	RuleCardSize        = "card.size"        // card.png isn't the base card's size (game)
	RulePaintRefs       = "paint.refs"       // a paint entry's recipe missing or not strict, its texture not a base texture (texture: game)
	RulePartsManifest   = "parts.manifest"   // parts/ without parts.json or a .glb, or parts.json or a piece file refused
	RuleEffectsNames    = "effects.names"    // effects.json: a name outside its syntax, a def not the skin's own, a def or event twice, one effect name made two ways
	RuleEffectsLook     = "effects.look"     // effects.json: a look, style or member that doesn't fit (own without recolor, fire events without fire, ...)
	RuleEffectsRange    = "effects.range"    // effects.json: a number outside its range
	RuleEffectsFiles    = "effects.files"    // effects.json: a fire texture's or model's archive or path refused, a red-flame texture not among the textures
	RuleEffectsShaper   = "effects.shaper"   // the rule form for a shaper whose effects can't be recoloured safely (game)
	RuleEffectsTarget   = "effects.target"   // an override names no ability or effect of the shaper (game)
	RuleEffectsTextures = "effects.textures" // effects/: a file outside the rule form, naming no drawn texture or two, unused (game)
	RuleEffectsLimits   = "effects.limits"   // too many effect, texture or model copies, too many bytes (game)
	RuleEffectsRefs     = "effects.refs"     // a texture or model an effect copy names resolves nowhere (game; the default's own: a warning)
	RuleEffectsAdvice   = "effects.advice"   // a warning: a colour the game draws badly (khaki smoke, a white fog)
	RuleShaperRefused   = "shaper.refused"   // the shaper can't take a skin (testing-only, no art in the build, ...; game)
	RulePartsShaper     = "parts.shaper"     // parts/ for a shaper whose body can't take pieces (skins.PartsForm; game)
	RuleBuild           = "build.fail"       // the build from the game files failed (game)
	RuleSetUnique       = "set.unique"       // two skins of a set share a name, catalog id or folder
	RuleShaperLimit     = "limit.shaper"     // more skins of a shaper than the Collection shows (skipped, not an error)
	// SKINGEO's geometry rules (skins/geo.go; a .glb is hostile input: the reader is an allow-list).
	RuleGLBFormat       = skins.RuleGLBFormat       // a .glb that isn't well-formed (header, chunks, JSON, bounds, accessors)
	RuleGLBContent      = skins.RuleGLBContent      // a .glb with a camera, animation, morph target, extension, external file, points or lines
	RulePartsBones      = skins.RulePartsBones      // a mesh not skinned, a bone the shaper hasn't, too many bones for a palette (game)
	RulePartsWeights    = skins.RulePartsWeights    // more than four influences, a negative weight, weights not summing to 1
	RulePartsLimits     = skins.RulePartsLimits     // more than 32 pieces, 32768 vertices or triangles, a .glb over 16 MB
	RulePartsDegenerate = skins.RulePartsDegenerate // a triangle with a vertex twice or no area
	RulePartsCoords     = skins.RulePartsCoords     // a coordinate that isn't a number or is over 100 from the origin
	RulePartsUV         = skins.RulePartsUV         // no UV map; UVs outside -1..1 (an atlas) or 0..1 (packed)
	RulePartsAtlas      = skins.RulePartsAtlas      // an atlas side not a power of two 4..2048, textures twice, a pack too big
	RulePartsBind       = skins.RulePartsBind       // the .glb's armature isn't at the shaper's bind pose (game)
	RulePartsBounds     = skins.RulePartsBounds     // the pieces reach further outside the body than its size (game)
	RulePartsBase       = skins.RulePartsBase       // the pieces are the base model's geometry, a picture a base texture (game)
	RulePartsSides      = skins.RulePartsSides      // a warning: a vertex weighted to a left and a right bone
	RulePartsClearance  = "parts.clearance"         // a warning (check --clearance): a piece inside the body in an animation (game)
)

// Rule is one rule's row of the reference table.
type Rule struct {
	ID, Text string
	Game     bool // needs the game files
}

// Rules is the rules' table, in the order skinc check runs them (skinc rules prints it).
var Rules = []Rule{
	{RuleNameSyntax, "the name is <shaper>_<skin>: a-z, 0-9 and _, a letter first, at most 48 characters, no __, no _ at the end", false},
	{RuleNameReserved, "the name doesn't end _default or _dollghost", false},
	{RuleFilesUnknown, "only skin.json, effects.json, card.png, <texture>.png, <texture>.delta.png, paint/*.json|png, parts/*.json|png|glb, effects/*.png", false},
	{RuleFilesName, "file names A-Z a-z 0-9 _ . -, a letter or digit first, at most 64, unique in any case", false},
	{RuleFilesLimits, "at most 64 files and 64 MB, a JSON file at most 1 MB", false},
	{RulePNGDecode, "every .png is a PNG", false},
	{RulePNGSize, "a picture is at most 4096 a side", false},
	{RuleJSONStrict, "skin.json and effects.json are one JSON object each, UTF-8 without BOM, member names in lower case, no unknown member, none twice, the right types and lengths", false},
	{RuleFormatVersion, "skin.json's format, when given, is 1; effects.json's 1 (events written out) or 2 (rules)", false},
	{RuleTextLimits, "title 1-40, short 1-24, about 1-400 characters when given, letters, digits, spaces and plain punctuation only (no markup, placeholders or control and format characters)", false},
	{RuleTintRange, "tint is three numbers 0..1", false},
	{RuleRecolorRange, "a recolour has hue and to; hue 0..360 rising, to -360..720, chroma 0..1 rising, feather 0..180, sat_scale 0..4, sat_add -1..1, lift 0.05..8", false},
	{RuleTextureTwice, "a texture is dropped in once (diffuse.png, its own name or .delta.png) and not also painted", false},
	{RuleTextureDelta, "a .delta.png's alpha is 0 or 255", false},
	{RulePaintRefs, "a paint entry's recipe is in paint/ and strict; its texture a base texture of the diffuse slot, its specular one of the specular slot", false},
	{RulePartsManifest, "parts/ holds parts.json and the pieces it names, or only .glb files; each strict and in bounds", false},
	{RuleGLBFormat, "a .glb is a well-formed glTF 2.0 binary: one JSON and one binary chunk, every index, accessor and view in bounds, no member unknown or twice", false},
	{RuleGLBContent, "a .glb holds only skinned triangle meshes, their armature and embedded PNG textures: no camera, light, animation, morph target, external file or extension (shading-only material extensions are ignored)", false},
	{RulePartsWeights, "every vertex has at most 4 bone weights, none negative, summing to 1 (within 0.01)", false},
	{RulePartsLimits, "at most 32 pieces (piece files and .glb primitives), 32768 vertices and 32768 triangles together, a .glb at most 16 MB", false},
	{RulePartsDegenerate, "no triangle uses a vertex twice or has no area", false},
	{RulePartsCoords, "every coordinate is a number within 100 of the model's origin", false},
	{RulePartsUV, "every piece has a UV map; UVs within -1..1 (an atlas of parts.json) or 0..1 (textures packed from the .glb files)", false},
	{RulePartsAtlas, "an atlas side is a power of two from 4 to 2048; the textures come from parts.json's atlas or from the .glb files, not both; the packed textures fit 2048 x 2048", false},
	{RulePartsSides, "a warning: a vertex weighted to a left and a right bone (a piece on a limb takes only its own side's weights)", false},
	{RuleEffectsNames, "effects.json: event, def and effect names A-Z a-z 0-9 _ (at most 96); each def and effect name starts with the skin's name and _; an event and a def once; an effect name shared by events made the same way", false},
	{RuleEffectsLook, "effects.json: 1 to 64 events of look own (with recolor), donor (each effect with its donor) or fire (dark charcoal, redflame or steam; rate) and 1 to 32 effects each; fire given exactly when a fire event is", false},
	{RuleEffectsRange, "effects.json: the recolours' and fire's numbers in their ranges (degrees, fractions 0..1, rates; the finding names the member and its range)", false},
	{RuleEffectsFiles, "effects.json: a fire texture an archive's .dds and a model a .bmdl by path (no . or .. part), each once; red_flame_textures among textures, red_flame_only among them", false},
	{RuleEffectsAdvice, "effects.json's rule form: a warning for a colour the game draws badly (a warm smoke of low saturation reads khaki over the grass, a smoke value above 0.25 a white fog, a strong lift)", false},
	{RuleEffectsShaper, "effects.json's rule form only for a shaper whose effects the copier handles (skinc effects says why not)", true},
	{RuleEffectsTarget, "an override names an ability with events or an effect of the shaper (skinc effects lists them)", true},
	{RuleEffectsTextures, "effects/<texture>.png (rule form only): a whole PNG of one texture the copied effects draw, its size", true},
	{RuleEffectsRefs, "every texture and model the skin's effect copies name is the skin's or in an archive (one the shipped effects name too: a warning, the default's own)", true},
	{RuleEffectsLimits, "the rule form's build: at most 256 effect, 128 texture and 64 model copies, 8 MB added to the effect package and 8 MB of effect art", true},
	{RuleNameShaper, "the name starts with a shaper's key or display name and _, or skin.json names the shaper (and the name no other)", true},
	{RuleShaperRefused, "the shaper can take a skin (not testing-only, its model in a hero archive, a shipped skin item, a display name)", true},
	{RulePartsShaper, "parts/ only for a shaper whose body can take pieces: its body mesh in one of the two hero vertex forms, its material with diffuse, specular and normal maps, its palettes consistent", true},
	{RulePartsBones, "every mesh is skinned; every bone a piece names is the shaper's; a palette shaper's pieces use at most 63 bones", true},
	{RulePartsBind, "a .glb's armature is the shaper's bind pose (each used joint within 0.002 of its bone; skinc export writes it)", true},
	{RulePartsBounds, "the pieces stay within the body's box grown by its largest side", true},
	{RulePartsClearance, "a warning with check --clearance: a piece with 5 % of its vertices inside the body (deeper than 0.01) in a frame of one of the shaper's animations", true},
	{RulePartsBase, "no piece is the base model's geometry (half its vertices on the model's) and no picture a base texture", true},
	{RuleNameShipped, "the name isn't a shipped Noun's, CollectionItem's, ServerEventDef's or default skin's", true},
	{RuleNameTable, "the name's string table id isn't a shipped table's", true},
	{RuleNameFolder, "the skin's folder (the name after the shaper's prefix) isn't default, shared or a folder of the hero's archive", true},
	{RuleTextureName, "a drop names a base texture (skinc textures <shaper>) or is diffuse.png / specular.png", true},
	{RuleTextureSize, "a drop is its base texture's size", true},
	{RuleCardSize, "card.png is the base card's size", true},
	{RuleBuild, "the skin builds from the player's own files", true},
	{RuleSetUnique, "within a set: names, catalog ids and the skins' folders (per shaper) are unique", false},
	{RuleShaperLimit, "a shaper shows at most 5 skins: the custom ones past 5 - shipped are left out (skipped), in the set's order (by name, or the server's custom_skins list)", true},
}

// The default recolour values (SpecRecolor).
var defaultChroma = [2]float64{0.04, 0.1}

// checkSpec is skin.json's value rules (format, texts, tint, recolours, paint entries' shape).
func checkSpec(name string, s *Spec) []Finding {
	var out []Finding
	add := func(rule, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: Error, Skin: name, File: "skin.json", Message: fmt.Sprintf(format, a...)})
	}
	if s.Format != nil && *s.Format != Format {
		add(RuleFormatVersion, "format %d; this compiler reads format %d", *s.Format, Format)
	}
	for _, t := range []struct {
		member, v string
		max       int
	}{{"title", s.Title, MaxTitle}, {"short", s.Short, MaxShort}, {"about", s.About, MaxAbout}} {
		if msg := checkText(t.v, t.max); msg != "" {
			add(RuleTextLimits, "%s: %s", t.member, msg)
		}
	}
	if s.Tint != nil {
		ok := len(s.Tint) == 3
		for _, v := range s.Tint {
			ok = ok && v >= 0 && v <= 1
		}
		if !ok {
			add(RuleTintRange, "tint %v: three numbers 0..1 (a tint multiplies: 1 1 1 leaves the colours)", s.Tint)
		}
	}
	if s.Recolor != nil {
		for _, r := range []struct {
			member string
			v      *SpecRecolor
		}{{"diffuse", s.Recolor.Diffuse}, {"specular", s.Recolor.Specular}, {"card", s.Recolor.Card}} {
			if r.v == nil {
				continue
			}
			if msg := checkRecolor(r.v); msg != "" {
				add(RuleRecolorRange, "recolor.%s: %s", r.member, msg)
			}
		}
	}
	if len(s.Paint) > skinlimit.PaintEntries {
		add(RulePaintRefs, "%d paint entries, at most %d", len(s.Paint), skinlimit.PaintEntries)
	}
	for i, p := range s.Paint {
		if p.Texture == "" || p.Recipe == "" {
			add(RulePaintRefs, "paint[%d]: texture and recipe are required", i)
		}
	}
	return out
}

// textPunct is the punctuation a text may hold besides letters, digits, combining marks and the plain space.
const textPunct = "'-.,!?():;/+*=@_\u2018\u2019\u201c\u201d\u2013\u2014\u2026\u00b7"

// maxMarks is the most combining marks after one letter (a letter with two accents; more pile up out of the line).
const maxMarks = 2

// checkText is a text's rule: "" (not given) passes; else 1..max characters, not only spaces, and an allow-list of
// characters (SKINSEC): letters, digits, combining marks after a letter or digit (at most two), the plain space and
// textPunct. Refused so: control characters (a line break in a log line, a dialog or the string table's line format),
// format characters (U+202E turns a line round, zero-width characters hide text), line and paragraph separators,
// private-use and unassigned code points, and the characters the game's own strings use as markup or placeholders:
// < > & (the Collection's details are Scaleform htmlText, which the shipped strings fill with <font> and <br>),
// % (the shipped strings' %s and %u) and ~ (their ~token~), with { } [ ] \ ^ | " # $ ` for good measure.
func checkText(v string, max int) string {
	if v == "" {
		return ""
	}
	if n := len([]rune(v)); n > max || strings.TrimSpace(v) == "" {
		return fmt.Sprintf("%d characters (1 to %d, not only spaces)", n, max)
	}
	marks := -1 // marks since the last letter or digit; -1: none may follow (the start, a space, punctuation)
	for _, r := range v {
		switch {
		case unicode.IsControl(r):
			return "a control character (a line break, a tab, ...)"
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			marks = 0
		case unicode.IsMark(r):
			if marks < 0 || marks >= maxMarks {
				return fmt.Sprintf("%U: a combining mark follows a letter or digit, at most %d", r, maxMarks)
			}
			marks++
		case r == ' ' || strings.ContainsRune(textPunct, r):
			marks = -1
		default:
			return fmt.Sprintf("%q (%U): letters, digits, spaces and %s only", r, r, textPunct)
		}
	}
	return ""
}

// checkRecolor is a recolour's ranges.
func checkRecolor(r *SpecRecolor) string {
	in := func(v, lo, hi float64) bool { return !math.IsNaN(v) && v >= lo && v <= hi }
	switch {
	case r.Hue == nil || r.To == nil:
		return "hue and to are required"
	case len(r.Hue) != 2 || len(r.To) != 2 || (r.Chroma != nil && len(r.Chroma) != 2):
		return "hue, to and chroma are two numbers each"
	case !in(r.Hue[0], 0, 360) || !in(r.Hue[1], 0, 360) || r.Hue[0] >= r.Hue[1]:
		return fmt.Sprintf("hue %v: two degrees 0..360, rising", r.Hue)
	case !in(r.To[0], -360, 720) || !in(r.To[1], -360, 720):
		return fmt.Sprintf("to %v: degrees -360..720", r.To)
	case r.Chroma != nil && (!in(r.Chroma[0], 0, 1) || !in(r.Chroma[1], 0, 1) || r.Chroma[0] >= r.Chroma[1]):
		return fmt.Sprintf("chroma %v: 0..1, rising", r.Chroma)
	case !in(r.Feather, 0, 180):
		return fmt.Sprintf("feather %v: 0..180 degrees", r.Feather)
	case r.SatScale != nil && !in(*r.SatScale, 0, 4):
		return fmt.Sprintf("sat_scale %v: 0..4", *r.SatScale)
	case !in(r.SatAdd, -1, 1):
		return fmt.Sprintf("sat_add %v: -1..1", r.SatAdd)
	case r.Lift != nil && !in(*r.Lift, 0.05, 8):
		return fmt.Sprintf("lift %v: 0.05..8", *r.Lift)
	}
	return ""
}
