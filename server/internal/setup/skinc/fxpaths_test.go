package skinc

import (
	"path"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/skins"
)

// TestFxBackslashShapersGame (SKINSEC): the four shapers whose model path has backslashes (Heroes\Gunman\...): a
// recolour-all rule-form skin's effect copies sit in the skin's own folder, heroes/<hero>/<folder>/, and nowhere
// else, and the copied effects point at them. Before heroOf took either separator, the copies' folder was the model
// file's whole path ("Heroes\WarlockKnight\default\models\warlockKnight.bmdl/fxall/textures/..."), and the copied
// models kept the shipped textures (moveTo found none below that "hero folder"). Checked from the built package:
// every file the build writes is AssetData's or the skin folder's; every texture key and model path the copied
// effects name is a shipped file or one of those; every texture and model copy is named by a copied effect or a
// copied model (no copy that nothing draws); a copied model's textures below the hero's folder are the skin's copies or
// shipped files.
// Amarynth (tidalqueen) has no skinned event lists: refused by effects.shaper, as SKINFX found.
func TestFxBackslashShapersGame(t *testing.T) {
	g := game(t)
	rules := `{"format": 2, "recolor": [{"hue": [0, 360], "to": [120, 180]}], "smoke": {"hue": 150, "sat": 0.1, "value": [0.08, 0.15]}}`
	eff, err := g.Archive(path.Base(skins.EffectsSource))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"gunman", "highhuntress", "warlockknight", "tidalqueen"} {
		sh, ok := g.Shaper(key)
		if !ok || !strings.Contains(sh.ModelPath, `\`) {
			t.Fatalf("%s: %v, model path %q", key, ok, sh.ModelPath)
		}
		s := Check([]string{writePackage(t, key+"_fxall", map[string]string{EffectsFile: rules})}, g)[0]
		if key == "tidalqueen" {
			if rs := errorRules(s); len(rs) != 1 || rs[0] != RuleEffectsShaper {
				t.Errorf("%s: %v", key, s.Findings)
			}
			continue
		}
		if !s.OK() {
			t.Fatalf("%s: %v", key, s.Findings)
		}
		parts := strings.Split(skins.SlashPath(sh.ModelPath), "/")
		hero := strings.ToLower(parts[0] + "/" + parts[1] + "/")
		dir := hero + "fxall/"
		if got := strings.ToLower(s.Skin.Fire.Hero); got+"/fxall/" != dir {
			t.Errorf("%s: the fire copies' hero folder %q", key, s.Skin.Fire.Hero)
		}
		b, err := BuildSet(g, []content.CustomSkin{s.Skin})
		if err != nil {
			t.Fatal(err)
		}
		built := map[uint64]string{}
		byName := map[string][]byte{}
		for _, f := range b.Source.Files {
			low := strings.ToLower(f.Name)
			if !strings.HasPrefix(low, "assetdata/") && !strings.HasPrefix(low, dir) {
				t.Errorf("%s: a file outside the skin's folder: %s", key, f.Name)
			}
			built[uint64(bmdl.FNV1(skins.SlashPath(f.Name)))] = f.Name // the client's key for the entry
			byName[low] = f.Data
		}
		refs, err := skins.CopiedRefs(eff, b.Effects)
		if err != nil {
			t.Fatal(err)
		}
		paths := g.TexturePaths()
		named := map[string]bool{}
		texCopies := 0
		for k, where := range refs.Textures {
			if name, ok := built[k]; ok {
				named[strings.ToLower(name)] = true
				texCopies++
			} else if _, ok := paths[k]; !ok && !refs.Inherited[k] {
				t.Errorf("%s: texture %#x (%s) resolves to nothing", key, k, where[0])
			}
		}
		modelCopies := 0
		for m := range refs.Models {
			low := strings.ToLower(skins.SlashPath(m))
			if raw, ok := byName[low]; ok {
				named[low] = true
				modelCopies++
				texs, err := skins.ModelTextures(raw)
				if err != nil {
					t.Fatal(err)
				}
				for _, p := range texs {
					lp := strings.ToLower(skins.SlashPath(p))
					if _, ok := byName[lp]; ok {
						named[lp] = true
					} else if strings.HasPrefix(lp, hero) && !g.shippedName(p) {
						// a texture below the hero's folder is the skin's copy (moveTo) or, when the mapping doesn't
						// change it (a normal map), the shipped file; one outside it stays the shipped model's
						// reference as it was (textures/mayashaders/..., which no archive of 854 holds either)
						t.Errorf("%s: model copy %s draws %s, which is nowhere", key, m, p)
					}
				}
			} else if !g.shippedName(m) {
				t.Errorf("%s: model %s resolves to nothing", key, m)
			}
		}
		orphans := 0
		for _, f := range b.Source.Files {
			low := strings.ToLower(f.Name)
			if base := path.Base(low); strings.HasPrefix(low, dir) && len(base) > 2 && strings.HasPrefix(base, "fx") &&
				base[2] >= '0' && base[2] <= '9' && !named[low] { // an effect copy (fx<k>_...), not the skin's own art
				t.Errorf("%s: %s is copied but no copied effect or model draws it", key, f.Name)
				orphans++
			}
		}
		t.Logf("%-14s the copies in %s: %d textures and %d models the copied effects name, %d unnamed", key, dir, texCopies,
			modelCopies, orphans)
		if texCopies == 0 {
			t.Errorf("%s: the copied effects name no texture copy", key)
		}
	}
}
