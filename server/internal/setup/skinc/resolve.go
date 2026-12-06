package skinc

import (
	"bytes"
	"fmt"
	"image/png"
	"path"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/skins"
)

// The package's folders the art reads from.
const (
	PaintDir = "paint"
	PartsDir = "parts"
	CardFile = "card.png"
)

// checkFiles is the rules on the package's data that need no game: the paint recipes skin.json names, the parts
// folder, the packed textures' alpha.
func checkFiles(p *Package) []Finding {
	var out []Finding
	add := func(rule, file, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: Error, Skin: p.Name, File: file, Message: fmt.Sprintf(format, a...)})
	}
	fsys := p.FS()
	recipe := func(what, name string) {
		if name == "" {
			return
		}
		if path.Base(name) != name || !p.Has(PaintDir+"/"+name) {
			add(RulePaintRefs, "skin.json", "%s: the recipe %s isn't a file in paint/", what, name)
			return
		}
		if err := skins.CheckRecipe(fsys, PaintDir, name); err != nil {
			add(RulePaintRefs, PaintDir+"/"+name, "%v", err)
		}
	}
	seen := map[string]bool{}
	for i, pt := range p.Spec.Paint {
		recipe(fmt.Sprintf("paint[%d]", i), pt.Recipe)
		for _, t := range []string{pt.Texture, pt.Specular} {
			if t == "" {
				continue
			}
			if seen[strings.ToLower(t)] {
				add(RuleTextureTwice, "skin.json", "paint[%d]: %s is painted twice", i, t)
			}
			seen[strings.ToLower(t)] = true
		}
	}
	recipe("card_recipe", p.Spec.CardRecipe)
	if p.Spec.CardRecipe != "" && p.Has(CardFile) {
		add(RuleTextureTwice, CardFile, "the card is both a picture (card.png) and painted (card_recipe)")
	}
	hasParts := false
	for f := range p.Files {
		hasParts = hasParts || strings.HasPrefix(f, PartsDir+"/")
	}
	if hasParts {
		warn, err := skins.CheckParts(fsys, PartsDir)
		out = append(out, partsFindings(p.Name, warn, err)...)
	}
	return out
}

// checkDelta is a packed texture's alpha rule (textures.delta): 0 (the base) or 255 (changed). It decodes the whole
// picture, so with the game it runs only after textures.name and textures.size passed (SKINSEC: 63 packed pictures of
// 4096 x 4096 were decoded in 25 s before the game refused their names); Check runs it on every packed texture only
// without the game (an operator's or maker's own check).
func checkDelta(p *Package, f string) []Finding {
	_, _, px, err := skins.DecodePNG(p.Files[f])
	if err != nil {
		return []Finding{{Rule: RulePNGDecode, Severity: Error, Skin: p.Name, File: f, Message: err.Error()}}
	}
	for i := 3; i < len(px); i += 4 {
		if px[i] != 0 && px[i] != 255 {
			return []Finding{{Rule: RuleTextureDelta, Severity: Error, Skin: p.Name, File: f, Message: fmt.Sprintf(
				"texel %d has alpha %d: a packed texture's alpha is 0 (the base) or 255 (changed)", i/4, px[i])}}
		}
	}
	return nil
}

func isDelta(f string) bool { return strings.HasSuffix(strings.ToLower(f), ".delta.png") }

// dropStem is a drop's texture name without .png or .delta.png ("diffuse", "knife").
func dropStem(f string) string {
	low := strings.ToLower(f)
	if isDelta(low) {
		return strings.TrimSuffix(low, ".delta.png")
	}
	return strings.TrimSuffix(low, ".png")
}

// Resolve turns a loaded package into a custom skin of the game's shaper, with the package's files as its art's
// file system, and checks the rules that need the game. The skin is usable when no finding is an error.
func Resolve(p *Package, g *Game) (content.CustomSkin, []Finding) {
	var out []Finding
	add := func(rule, file, format string, a ...any) {
		out = append(out, Finding{Rule: rule, Severity: Error, Skin: p.Name, File: file, Message: fmt.Sprintf(format, a...)})
	}
	byName, okName := g.ShaperOfName(p.Name)
	sh := byName
	switch {
	case p.Spec.Shaper != "":
		s, ok := g.Shaper(p.Spec.Shaper)
		if !ok {
			add(RuleNameShaper, "skin.json", "shaper %q is no shaper's key or display name (skinc shapers lists them)", p.Spec.Shaper)
			return content.CustomSkin{}, out
		}
		if okName && byName.Key != s.Key {
			add(RuleNameShaper, "", "the name starts with %s's prefix, skin.json names %s", byName.Title, s.Title)
			return content.CustomSkin{}, out
		}
		sh = s
	case !okName:
		add(RuleNameShaper, "", "the name doesn't start with a shaper's key or display name and _ (skinc shapers lists them)")
		return content.CustomSkin{}, out
	}
	if sh.Why != "" {
		add(RuleShaperRefused, "", "%s (%s): %s", sh.Title, sh.Key, sh.Why)
		return content.CustomSkin{}, out
	}
	if g.Shipped(p.Name) || g.Shipped(p.Name+"_dollghost") {
		add(RuleNameShipped, "", "the game has an asset or a skin of this name")
	}
	if g.Table(content.AssetID(p.Name)) {
		add(RuleNameTable, "", "its string table id %#08x is a shipped table's", content.AssetID(p.Name))
	}

	s := content.CustomSkin{Name: p.Name, Shaper: sh.Class, Base: sh.Base, BaseSkin: sh.BaseSkin, BaseItem: sh.BaseItem,
		CatalogID: content.SkinCatalogID(p.Name), Tint: sh.Tint, Title: p.Spec.Title, Short: p.Spec.Short, About: p.Spec.About}
	if p.Spec.Tint != nil {
		s.Tint = [3]float32{float32(p.Spec.Tint[0]), float32(p.Spec.Tint[1]), float32(p.Spec.Tint[2])}
	}
	short := Folder(p.Name, sh)
	if short == "default" || short == "shared" || g.HeroFolder(sh, short) {
		add(RuleNameFolder, "", "its folder %s (the name after the shaper's prefix) is the game's: a shipped skin's, default or shared", short)
	}
	if s.Title == "" {
		s.Title = sh.Title + " (" + p.Name + ")"
	}
	if s.Short == "" {
		s.Short = short
	}
	if s.About == "" {
		s.About = "A custom skin of " + sh.Title + "."
	}

	art := &content.SkinArt{Folder: short, Archive: sh.Archive, Model: p.Name + ".bmdl", FS: p.FS(), Plain: true}
	need := false
	if r := p.Spec.Recolor; r != nil {
		art.Diffuse, art.Specular = recolor(r.Diffuse), recolor(r.Specular)
		if r.Card != nil {
			c := recolor(r.Card)
			art.Icons = &c
		}
		need = r.Diffuse != nil || r.Specular != nil || r.Card != nil
	}
	ts, err := g.Textures(sh)
	if err != nil {
		add(RuleBuild, "", "the base textures: %v", err)
		return s, out
	}
	bodyD, bodyS, err := g.BodyPair(sh)
	if err != nil {
		add(RuleBuild, "", "the base model: %v", err)
		return s, out
	}
	texByName := map[string]skins.BaseTexture{}
	for _, t := range ts {
		texByName[strings.ToLower(t.Name)] = t
	}
	used := map[string]string{} // a base texture (lower case) -> the file that changes it
	for _, f := range p.Drops {
		stem := dropStem(f)
		var t skins.BaseTexture
		ok := false
		switch stem {
		case "diffuse":
			t, ok = texByName[strings.ToLower(bodyD)]
		case "specular":
			t, ok = texByName[strings.ToLower(bodyS)]
		default:
			t, ok = textureByStem(ts, stem)
		}
		if !ok {
			add(RuleTextureName, f, "names no base texture of %s (skinc textures %s lists them)", sh.Title, sh.Key)
			continue
		}
		if o, ok := used[strings.ToLower(t.Name)]; ok {
			add(RuleTextureTwice, f, "%s is dropped in by %s already", t.Name, o)
			continue
		}
		used[strings.ToLower(t.Name)] = f
		cfg, err := png.DecodeConfig(bytes.NewReader(p.Files[f]))
		if err != nil || cfg.Width != t.W || cfg.Height != t.H {
			add(RuleTextureSize, f, "%d x %d; %s is %d x %d", cfg.Width, cfg.Height, t.Name, t.W, t.H)
			continue
		}
		if isDelta(f) {
			if fs := checkDelta(p, f); len(fs) > 0 {
				out = append(out, fs...)
				continue
			}
		}
		art.Drops = append(art.Drops, content.TextureDrop{Texture: t.Name, File: f, Delta: isDelta(f)})
	}
	if len(p.Spec.Paint) > 0 {
		sp := &content.SkinPaint{Dir: PaintDir, FS: art.FS}
		for i, pt := range p.Spec.Paint {
			t, ok := texByName[strings.ToLower(pt.Texture)]
			if !ok || t.Slot != "diffuseMap" {
				add(RulePaintRefs, "skin.json", "paint[%d]: %s is no base texture of the diffuse slot", i, pt.Texture)
				continue
			}
			if o, ok := used[strings.ToLower(t.Name)]; ok {
				add(RuleTextureTwice, "skin.json", "paint[%d]: %s is dropped in by %s", i, t.Name, o)
			}
			e := content.PaintTexture{Texture: t.Name, Recipe: pt.Recipe}
			if pt.Specular != "" {
				st, ok := texByName[strings.ToLower(pt.Specular)]
				if !ok || st.Slot != "specularMap" || st.Material != t.Material {
					add(RulePaintRefs, "skin.json", "paint[%d]: %s is no specular map of %s's material", i, pt.Specular, t.Name)
					continue
				}
				if o, ok := used[strings.ToLower(st.Name)]; ok {
					add(RuleTextureTwice, "skin.json", "paint[%d]: %s is dropped in by %s", i, st.Name, o)
				}
				e.Specular = st.Name
			}
			sp.Textures = append(sp.Textures, e)
		}
		art.Paint = sp
	}
	if p.Spec.CardRecipe != "" {
		art.IconPaint = &content.SkinPaint{Dir: PaintDir, FS: art.FS,
			Textures: []content.PaintTexture{{Texture: path.Base(sh.Card), Recipe: p.Spec.CardRecipe}}}
	}
	if p.Has(CardFile) {
		info, err := g.CardInfo(sh)
		cfg, cerr := png.DecodeConfig(bytes.NewReader(p.Files[CardFile]))
		switch {
		case err != nil:
			add(RuleBuild, CardFile, "the base card: %v", err)
		case cerr != nil || cfg.Width != info.W || cfg.Height != info.H:
			add(RuleCardSize, CardFile, "%d x %d; the card is %d x %d", cfg.Width, cfg.Height, info.W, info.H)
		default:
			art.Card = CardFile
		}
	}
	if hasPartsDir(p) {
		art.Parts = PartsDir
		if _, err := g.PartsForm(sh); err != nil {
			add(RulePartsShaper, PartsDir, "%s's skins can't hold pieces of geometry: %v", sh.Title, err)
		} else if Errors(out) == 0 { // SKINGEO: the rules that need the shaper's model (its bones, bind pose, the base)
			raw, err := g.Archive(sh.Archive)
			if err != nil {
				add(RuleBuild, "", "the hero archive: %v", err)
				return s, out
			}
			warn, err := skins.CheckPartsGame(raw, sh.ModelPath, art.FS, PartsDir)
			out = append(out, partsFindings(p.Name, warn, err)...)
		}
	}
	if e := p.Effects; e != nil { // SKINPKG2: the skin's own ability effects
		if e.Fire != nil { // SKINSEC: each archive named holds its texture (the build reads it whole)
			for i, t := range e.Fire.Textures {
				if ok, err := g.ArchiveHolds(t.Archive, t.Path); !ok {
					add(RuleEffectsFiles, EffectsFile, "fire.textures[%d]: %s doesn't hold %s (%v)", i, t.Archive, t.Path, err)
				}
			}
			if Errors(out) > 0 {
				return s, out
			}
		}
		s.Events = e.Events
		if e.Fire != nil { // the fire copies go to the skin's folder: it needs art of its own
			f := *e.Fire
			f.Hero = heroOf(sh.ModelPath)
			s.Fire = &f
			need = true
		}
	}
	if p.Rules != nil { // SKINFX: the rule form, compiled against the shaper's effect inventory
		out = append(out, resolveRules(p, g, sh, &s, ts)...)
		need = need || s.Fire != nil
	}
	need = need || len(art.Drops) > 0 || art.Paint != nil || art.IconPaint != nil || art.Card != "" || art.Parts != ""
	if need && g.DefaultAudio(sh) { // SKINPKG3: the audio case (none in build 854)
		add(RuleBuild, "", "%s's default skin keeps sound banks in its own folder: a skin with art of its own would lose them", sh.Title)
	}
	if need {
		s.Art = art
	}
	return s, out
}

// hasPartsDir says whether the package has a parts folder (parts.json, piece files or .glb files).
func hasPartsDir(p *Package) bool {
	for f := range p.Files {
		if strings.HasPrefix(f, PartsDir+"/") {
			return true
		}
	}
	return false
}

// partsFindings are a parts check's findings: its warnings, and its error under the rule it names (a
// skins.PartsIssue; any other error is parts.manifest's, or the build's when the game files fail).
func partsFindings(name string, warn []*skins.PartsIssue, err error) []Finding {
	var out []Finding
	for _, w := range warn {
		out = append(out, Finding{Rule: w.Rule, Severity: Warning, Skin: name, File: partsFile(w.File), Message: w.Msg})
	}
	if err == nil {
		return out
	}
	if pi := skins.IssueOf(err); pi != nil {
		return append(out, Finding{Rule: pi.Rule, Severity: Error, Skin: name, File: partsFile(pi.File), Message: pi.Msg})
	}
	return append(out, Finding{Rule: RulePartsManifest, Severity: Error, Skin: name, File: PartsDir, Message: err.Error()})
}

func partsFile(f string) string {
	if f == "" {
		return PartsDir
	}
	return PartsDir + "/" + f
}

// Folder is a skin's folder under its hero's (heroes/<hero>/<folder>, its art's files): the name after the shaper's
// key or display name and _ ("gold" of shadowassassin_gold or kindra_gold), the whole name when skin.json names
// the shaper and the name starts with neither.
func Folder(name string, sh Shaper) string {
	for _, pre := range []string{sh.Key, sh.Name, sh.Alias} {
		if pre != "" && strings.HasPrefix(name, pre+"_") {
			return strings.TrimPrefix(name, pre+"_")
		}
	}
	return name
}

// heroOf is a model path's hero folder as the fire copies name it ("Heroes/ShadowAssassin" of
// "Heroes/ShadowAssassin/default/models/Shadow_Assassin.bmdl").
func heroOf(modelPath string) string {
	// four shapers name their model with backslashes (Heroes\WarlockKnight\...): before SKINSEC's check of the built
	// files' names their effect copies went to "Heroes\WarlockKnight\default\models\warlockKnight.bmdl/fxall/..."
	parts := strings.Split(strings.ReplaceAll(modelPath, "\\", "/"), "/")
	if len(parts) < 2 {
		return modelPath
	}
	return parts[0] + "/" + parts[1]
}

// recolor is a recolour of skin.json as content.Recolor (the zero Recolor, Plain's "none", when not given).
func recolor(r *SpecRecolor) content.Recolor {
	if r == nil || len(r.Hue) != 2 || len(r.To) != 2 {
		return content.Recolor{}
	}
	out := content.Recolor{Hue: [2]float64{r.Hue[0], r.Hue[1]}, To: [2]float64{r.To[0], r.To[1]}, Chroma: defaultChroma,
		Feather: r.Feather, SatScale: 1, SatAdd: r.SatAdd, Lift: 1}
	if len(r.Chroma) == 2 {
		out.Chroma = [2]float64{r.Chroma[0], r.Chroma[1]}
	}
	if r.SatScale != nil {
		out.SatScale = *r.SatScale
	}
	if r.Lift != nil {
		out.Lift = *r.Lift
	}
	return out
}
