package skinc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/snap"
)

// The SKINSEC bounds and rules of the compiler, each at its bound and just past it. The others: the paint recipe's
// and parts.json's in skins' TestRecipeLimits and TestPartsManifestLimits, the package's files in TestFilesLimits, the
// .glb reader's in glb's TestRefused and skinc's TestGeoRules, the rule form's in TestFxLimitsGame, a shaper's skins in
// TestShaperLimitGame, the delivery's in skindist's TestUnpackRefuses, TestDeliverCaps and TestManifest.

// TestTextAllowList: the texts' characters (text.limits).
func TestTextAllowList(t *testing.T) {
	for _, v := range []string{"Sun Kindra", "Night Gown", "Kindra as a guard of the dawn: grey wool, brass; (yes!) - why?",
		"Zo\u00eb's \u201c\u00c9t\u00e9\u201d \u2013 1/2", "e\u0301\u0302", "\u6f22\u5b57", strings.Repeat("a", skinlimit.Title)} {
		if msg := checkText(v, skinlimit.About); msg != "" {
			t.Errorf("%q: %s", v, msg)
		}
	}
	for _, v := range []string{strings.Repeat("a", skinlimit.Title+1), "a\nb", "a\tb", "<font size='99'>x</font>", "100%s", "~name~",
		"a & b", "{0}", "[x]", `a\b`, "a|b", `"x"`, "a\u202eb", "a\u200bb", "a\u2028b", "a\u2029b", "a\ue000b", "a\u0378b",
		"e\u0301\u0302\u0303", "\u0301a", "a \u0301", "a\u00a0b", "   "} {
		if checkText(v, skinlimit.Title) == "" {
			t.Errorf("%q passed", v)
		}
	}
}

// TestJSONSyntax: every package JSON file's syntax rule, the nesting at its bound and past it, and a megabyte of
// brackets refused at once.
func TestJSONSyntax(t *testing.T) {
	nest := func(n int) []byte { return []byte(strings.Repeat("[", n) + strings.Repeat("]", n)) }
	if err := jsonSyntax(nest(skinlimit.JSONDepth)); err != nil {
		t.Errorf("depth %d: %v", skinlimit.JSONDepth, err)
	}
	if err := jsonSyntax(nest(skinlimit.JSONDepth + 1)); err == nil {
		t.Errorf("depth %d passed", skinlimit.JSONDepth+1)
	}
	start := time.Now()
	if err := jsonSyntax([]byte(strings.Repeat("[", skinlimit.JSONBytes))); err == nil {
		t.Error("a megabyte of [ passed")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("a megabyte of [ took %v", d)
	}
	for _, s := range []string{`{"a": 1, "a": 2}`, "\xef\xbb\xbf{}", `{"a": 1} {}`, "{\"a\": \"\xff\"}"} {
		if jsonSyntax([]byte(s)) == nil {
			t.Errorf("%q passed", s)
		}
	}
	if err := jsonSyntax([]byte(`{"Material": {"EmissiveLevel": [1]}}`)); err != nil {
		t.Errorf("capitals in a recipe's names: %v", err)
	}
	// Load applies it to every JSON file: a recipe with a member twice
	dir := filepath.Join(t.TempDir(), "kindra_twice")
	os.MkdirAll(filepath.Join(dir, "paint"), 0o755)
	os.WriteFile(filepath.Join(dir, "paint", "r.json"), []byte(`{"layers": [], "layers": [{"mask": ["all"]}]}`), 0o644)
	if _, fs := Load(dir); !hasRule(fs, RuleJSONStrict) {
		t.Errorf("a recipe with a member twice: %v", fs)
	}
}

func hasRule(fs []Finding, rule string) bool {
	for _, f := range fs {
		if f.Rule == rule && f.Severity == Error {
			return true
		}
	}
	return false
}

// TestNameRulesSKINSEC: the format's own names in lower case only, no device name and no trailing dot, also in a
// hand-made folder (made through \\?\ paths on Windows, here by CheckFile, Load's own rule).
func TestNameRulesSKINSEC(t *testing.T) {
	for _, n := range []string{"skin.json", "Shadow_Assassin_D.png", "Shadow_Assassin_D.delta.png", "paint/Mask_A.png", "parts/Box.glb"} {
		if _, _, err := CheckFile(n); err != nil {
			t.Errorf("%s: %v", n, err)
		}
	}
	for _, n := range []string{"Skin.json", "EFFECTS.JSON", "Card.png", "Diffuse.png", "knife.PNG", "knife.Delta.png", "Paint/a.png",
		"paint/a.JSON", "Parts/a.glb", "parts/a.GLB", "Effects/a.png", "con.png", "paint/nul.json", "com1.png", "lpt9.delta.png",
		"a.", "paint/a.png."} {
		if _, rule, err := CheckFile(n); err == nil || rule != RuleFilesName {
			t.Errorf("%s: %s %v", n, rule, err)
		}
	}
	// a folder: Skin.json is refused, not carried unread
	dir := filepath.Join(t.TempDir(), "kindra_case")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "Skin.json"), []byte(`{"title": "Hidden"}`), 0o644)
	if _, fs := Load(dir); !hasRule(fs, RuleFilesName) {
		t.Errorf("Skin.json: %v", fs)
	}
}

// TestReparsePoints: a junction (Windows) or a symbolic link in a package folder is refused, never followed.
func TestReparsePoints(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "elsewhere")
	os.MkdirAll(target, 0o755)
	os.WriteFile(filepath.Join(target, "r.json"), []byte(`{}`), 0o644)
	dir := filepath.Join(root, "kindra_link")
	os.MkdirAll(dir, 0o755)
	made := 0
	if runtime.GOOS == "windows" {
		if exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(dir, "paint"), target).Run() == nil {
			made++
		}
	} else if os.Symlink(target, filepath.Join(dir, "paint")) == nil {
		made++
	}
	if os.Symlink(filepath.Join(target, "r.json"), filepath.Join(dir, "skin.json")) == nil {
		made++
	}
	if made == 0 {
		t.Skip("no junction or symbolic link could be made here")
	}
	p, fs := Load(dir)
	if !hasRule(fs, RuleFilesUnknown) || len(p.Files) != 0 {
		t.Errorf("a link was followed: %v, %d files", fs, len(p.Files))
	}
}

// TestFormat1Bounds: effects.json format 1's SKINSEC bounds: the rate, the red flame lists' repeats, the effects in all.
func TestFormat1Bounds(t *testing.T) {
	fire := func(rate float64, red, only []string) *Effects {
		return &Effects{Events: []content.SkinEvent{{Event: "e", Def: "kindra_x_e", Look: content.LookFire, Dark: "steam",
			Effects: []content.EffectAlias{{From: "a", Name: "kindra_x_a", Rate: rate}}}},
			Fire: &content.SkinFire{Textures: []content.FxFile{{Archive: "textures.snap", Path: "fx/a.dds"}, {Archive: "textures.snap", Path: "fx/b.dds"}},
				RedFlameTextures: red, RedFlameOnly: only}}
	}
	rangeOf := func(e *Effects) []string {
		var out []string
		for _, f := range checkEffects("kindra_x", e) {
			// the made-up events' other gaps (no recolour given) aren't this test's
			if strings.Contains(f.Message, "fire.recolor") || strings.Contains(f.Message, "needs its recolor") {
				continue
			}
			out = append(out, f.Rule+": "+f.Message)
		}
		return out
	}
	if fs := rangeOf(fire(skinlimit.FireRate, []string{"fx/a.dds", "fx/b.dds"}, []string{"fx/a.dds"})); len(fs) > 0 {
		t.Errorf("at the bounds: %v", fs)
	}
	for what, e := range map[string]*Effects{
		"rate":       fire(skinlimit.FireRate+0.01, nil, nil),
		"red twice":  fire(0.5, []string{"fx/a.dds", "fx/A.dds"}, nil),
		"only twice": fire(0.5, []string{"fx/a.dds"}, []string{"fx/a.dds", "fx/a.dds"}),
	} {
		if fs := rangeOf(e); len(fs) != 1 {
			t.Errorf("%s: %v", what, fs)
		}
	}
	many := func(n int) *Effects {
		e := &Effects{}
		for i := 0; i < n; i += skinlimit.EventEffects {
			ev := content.SkinEvent{Event: fmt.Sprintf("e%d", i), Def: fmt.Sprintf("kindra_x_e%d", i), Look: content.LookOwn}
			for k := i; k < min(n, i+skinlimit.EventEffects); k++ {
				ev.Effects = append(ev.Effects, content.EffectAlias{From: fmt.Sprintf("f%d", k), Name: fmt.Sprintf("kindra_x_f%d", k)})
			}
			e.Events = append(e.Events, ev)
		}
		return e
	}
	if fs := rangeOf(many(skinlimit.FxEffects)); len(fs) > 0 {
		t.Errorf("%d effects: %v", skinlimit.FxEffects, fs)
	}
	if fs := rangeOf(many(skinlimit.FxEffects + 1)); len(fs) != 1 || !strings.Contains(fs[0], "effects in all") {
		t.Errorf("%d effects: %v", skinlimit.FxEffects+1, fs)
	}
}

// TestPaintEntries: skin.json's paint entries at the bound and past it.
func TestPaintEntries(t *testing.T) {
	for _, n := range []int{skinlimit.PaintEntries, skinlimit.PaintEntries + 1} {
		s := &Spec{}
		for i := 0; i < n; i++ {
			s.Paint = append(s.Paint, SpecPaint{Texture: fmt.Sprintf("t%d.dds", i), Recipe: "r.json"})
		}
		if got := hasRule(checkSpec("kindra_x", s), RulePaintRefs); got != (n > skinlimit.PaintEntries) {
			t.Errorf("%d entries: refused %v", n, got)
		}
	}
}

// TestBuiltNames: the names of the files a build writes.
func TestBuiltNames(t *testing.T) {
	ok := []snap.File{{Name: "Heroes/ShadowAssassin/ember/models/x.bmdl"}, {Name: "AssetData/Binary/x.Noun.bin"}}
	if err := checkBuiltNames(ok); err != nil {
		t.Error(err)
	}
	for _, bad := range [][]snap.File{
		{{Name: "Heroes/a/../../x.dds"}}, {{Name: "/abs.dds"}}, {{Name: `Heroes\x.dds`}}, {{Name: "a\x00.bmdl"}}, {{Name: "a//b"}},
		{{Name: strings.Repeat("a", 256)}}, {{Name: "Heroes/x/T_D.dds"}, {Name: "heroes/X/t_d.dds"}},
	} {
		if checkBuiltNames(bad) == nil {
			t.Errorf("%q passed", bad[0].Name)
		}
	}
}
