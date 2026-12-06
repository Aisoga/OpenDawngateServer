package skinc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"dawngate/server/internal/content"
)

// gameOnce opens build 854's files once (skipping without them).
var (
	gameOnce sync.Once
	theGame  *Game
	gameErr  error
)

func game(t *testing.T) *Game {
	t.Helper()
	dir := gameDirOrSkip(t)
	gameOnce.Do(func() { theGame, gameErr = OpenGame(dir) })
	if gameErr != nil {
		t.Fatal(gameErr)
	}
	return theGame
}

// badFixtures are the failing fixtures: rule -> the package's folder (bad/<rule>/<name>).
func badFixtures(t *testing.T) map[string]string {
	root := filepath.Join(fixtureDir(t), "bad")
	ents, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range ents {
		pk, err := os.ReadDir(filepath.Join(root, e.Name()))
		if err != nil || len(pk) != 1 || !pk[0].IsDir() {
			t.Fatalf("bad/%s holds one package folder", e.Name())
		}
		out[e.Name()] = filepath.Join(root, e.Name(), pk[0].Name())
	}
	return out
}

// generatedRules are the rules whose failing package a test makes (a fixture can't hold it well).
var generatedRules = map[string]string{
	RuleFilesLimits: "TestFilesLimits", RuleNameTable: "TestNameTableGame", RuleSetUnique: "TestSetUnique, TestSetUniqueIDGame", RuleShaperLimit: "TestShaperLimitGame",
	RulePartsShaper: "TestPartsShaperGame", RuleGLBFormat: "TestGeoRules", RuleGLBContent: "TestGeoRules",
	RulePartsWeights: "TestGeoRules", RulePartsLimits: "TestGeoRules", RulePartsDegenerate: "TestGeoRules",
	RulePartsCoords: "TestGeoRules", RulePartsUV: "TestGeoRules", RulePartsAtlas: "TestGeoRules",
	RulePartsSides: "TestGeoRules", RulePartsBones: "TestGeoRulesGame", RulePartsBind: "TestGeoRulesGame",
	RulePartsBounds: "TestGeoRulesGame", RulePartsBase: "TestGeoRulesGame", RulePartsClearance: "TestClearanceGame",
	RuleEffectsLimits: "TestFxLimitsGame", RuleEffectsAdvice: "TestFxAdvice", RuleEffectsRefs: "TestFxRefsGame",
}

// Every rule is in the table once and has a failing fixture or a test that makes one; every fixture is a rule's.
func TestRulesTable(t *testing.T) {
	bad := badFixtures(t)
	seen := map[string]bool{}
	for _, r := range Rules {
		if seen[r.ID] {
			t.Errorf("%s twice", r.ID)
		}
		seen[r.ID] = true
		_, fx := bad[r.ID]
		_, gen := generatedRules[r.ID]
		if fx == gen {
			t.Errorf("%s: a fixture %v, made by a test %v (one of them)", r.ID, fx, gen)
		}
	}
	for id := range bad {
		if !seen[id] {
			t.Errorf("bad/%s is no rule", id)
		}
	}
}

func ruleOf(id string) Rule {
	for _, r := range Rules {
		if r.ID == id {
			return r
		}
	}
	return Rule{}
}

// errorRules are the distinct rules of a skin's error findings.
func errorRules(s *Skin) []string {
	m := map[string]bool{}
	for _, f := range s.Findings {
		if f.Severity == Error {
			m[f.Rule] = true
		}
	}
	var out []string
	for r := range m {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// Each failing fixture fails with its rule and no other (the rules that need the game: TestBadFixturesGame).
func TestBadFixtures(t *testing.T) {
	for rule, dir := range badFixtures(t) {
		if ruleOf(rule).Game {
			continue
		}
		s := Check([]string{dir}, nil)[0]
		if got := errorRules(s); len(got) != 1 || got[0] != rule {
			t.Errorf("%s: %s fails with %v: %v", rule, s.Name, got, s.Findings)
		}
	}
}

// With build 854's files every failing fixture fails with its rule and no other (skipped without the game).
func TestBadFixturesGame(t *testing.T) {
	g := game(t)
	for rule, dir := range badFixtures(t) {
		s := Check([]string{dir}, g)[0]
		if got := errorRules(s); len(got) != 1 || got[0] != rule {
			t.Errorf("%s: %s fails with %v: %v", rule, s.Name, got, s.Findings)
		}
		if s.OK() {
			t.Errorf("%s: OK", rule)
		}
	}
}

// The good fixtures pass every rule that needs no game; an empty folder too.
func TestGoodFixtures(t *testing.T) {
	dirs := []string{filepath.Join(fixtureDir(t), "good", "kindra_kit"), filepath.Join(fixtureDir(t), "good", "kindra_swap"),
		filepath.Join(fixtureDir(t), "good", "kindra_fx"), filepath.Join(fixtureDir(t), "good", "kindra_fxrules"),
		filepath.Join(fixtureDir(t), "good", "basko_fxrules"), filepath.Join(fixtureDir(t), "good", "kindra_geo"),
		emptyPackage(t, "kindra_plain")}
	for _, s := range Check(dirs, nil) {
		if len(s.Findings) != 0 || s.OK() { // OK needs the game's build
			t.Errorf("%s: %v (OK %v)", s.Name, s.Findings, s.OK())
		}
	}
}

// emptyPackage is an empty package folder (git keeps no empty folder, so the tests make it).
func emptyPackage(t *testing.T, name string) string {
	d := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	return d
}

// files.limits: 65 files are refused at the 65th.
func TestFilesLimits(t *testing.T) {
	d := emptyPackage(t, "kindra_many")
	if err := os.Mkdir(filepath.Join(d, "paint"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= MaxFiles; i++ {
		if err := os.WriteFile(filepath.Join(d, "paint", fmt.Sprintf("r%02d.json", i)), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := Check([]string{d}, nil)[0]
	if got := errorRules(s); len(got) != 1 || got[0] != RuleFilesLimits {
		t.Errorf("%v", s.Findings)
	}
}

// set.unique: two packages of one name in a set (from two folders).
func TestSetUnique(t *testing.T) {
	a, b := emptyPackage(t, "kindra_twin"), emptyPackage(t, "kindra_twin")
	set := Check([]string{a, b}, nil)
	if len(errorRules(set[0])) != 0 || strings.Join(errorRules(set[1]), ",") != RuleSetUnique {
		t.Errorf("%v / %v", set[0].Findings, set[1].Findings)
	}
}

// set.unique: two names whose catalog ids collide (found by search); the first by order keeps its place.
func TestSetUniqueIDGame(t *testing.T) {
	g := game(t)
	seen := map[uint32]string{}
	var x, y string
	for i := 0; x == ""; i++ {
		n := fmt.Sprintf("kindra_c%d", i)
		id := content.SkinCatalogID(n)
		if o, ok := seen[id]; ok {
			x, y = o, n
		}
		seen[id] = n
	}
	set := Check([]string{emptyPackage(t, x), emptyPackage(t, y)}, g)
	if !set[0].OK() || strings.Join(errorRules(set[1]), ",") != RuleSetUnique {
		t.Errorf("%s %#x: %v / %s: %v", x, content.SkinCatalogID(x), set[0].Findings, y, set[1].Findings)
	}
}

// limit.shaper: Kindra ships three skins, so two custom ones fit; the third in the set's order (the folders as given:
// SetDirs' by name, a server's custom_skins list, SKINDIST2) is skipped, not an error.
func TestShaperLimitGame(t *testing.T) {
	g := game(t)
	set := Check([]string{emptyPackage(t, "kindra_c"), emptyPackage(t, "kindra_a"), emptyPackage(t, "kindra_b")}, g)
	var ok, skipped []string
	for _, s := range set {
		if Errors(s.Findings) != 0 {
			t.Fatalf("%s: %v", s.Name, s.Findings)
		}
		if s.OK() {
			ok = append(ok, s.Name)
		}
		if s.Skipped && len(s.Findings) == 1 && s.Findings[0].Rule == RuleShaperLimit && s.Findings[0].Severity == Skipped {
			skipped = append(skipped, s.Name)
		}
	}
	if strings.Join(ok, ",") != "kindra_c,kindra_a" || strings.Join(skipped, ",") != "kindra_b" {
		t.Errorf("ok %v, skipped %v", ok, skipped)
	}
	if n := len(OKSkins(set)); n != 2 {
		t.Errorf("%d in the build", n)
	}
}

// StrictJSON refuses what encoding/json takes silently.
func TestStrictJSON(t *testing.T) {
	var s Spec
	for _, bad := range []string{`{"title": "a", "title": "b"}`, `{"Title": "a"}`, `{"title": "a", "TITLE": "b"}`, `{} {}`, "\xef\xbb\xbf{}", `{"tint": {"r": 1}}`,
		`{"paint": [{"texture": "a", "recipe": "b", "x": 1}]}`, `[]`, `{"title": 3}`, "{\"title\": \"\xff\"}"} {
		if err := StrictJSON([]byte(bad), &s); err == nil {
			t.Errorf("%q taken", bad)
		}
	}
	if err := StrictJSON([]byte(` {"title": "a", "recolor": {"card": {"hue": [1, 2], "to": [3, 4]}}} `+"\n"), &s); err != nil {
		t.Error(err)
	}
}

// The catalog ids lie above build 854's range, derived from the name.
func TestCatalogID(t *testing.T) {
	for _, n := range []string{"kindra_a", "shadowassassin_gold", "survivor_zz"} {
		id := content.SkinCatalogID(n)
		if id < 0x14000000 || id > 0x14FFFFFF || id <= 0x126517A9 || id != content.SkinCatalogID(strings.ToUpper(n)) {
			t.Errorf("%s: %#x", n, id)
		}
	}
}

// The name rules without the game.
func TestCheckName(t *testing.T) {
	for name, want := range map[string]string{
		"kindra_ember": "", "a_b": "", "kindra": RuleNameSyntax, "Kindra_x": RuleNameSyntax, "kindra__x": RuleNameSyntax,
		"kindra_x_": RuleNameSyntax, "1kindra_x": RuleNameSyntax, "kindra-x": RuleNameSyntax,
		strings.Repeat("k", 40) + "_xxxxxxxx": RuleNameSyntax, "kindra_default": RuleNameReserved, "kindra_x_dollghost": RuleNameReserved,
	} {
		var got []string
		for _, f := range CheckName(name) {
			got = append(got, f.Rule)
		}
		if strings.Join(got, ",") != want {
			t.Errorf("%s: %v, want %q", name, got, want)
		}
	}
}

// The command line: version, rules, a failing and a passing check (exit codes 0, 1, 2).
func TestRun(t *testing.T) {
	var out, errw bytes.Buffer
	if c := Run([]string{"version", "--json"}, &out, &errw); c != 0 {
		t.Fatal(c, errw.String())
	}
	var v struct{ Format, API int }
	if err := json.Unmarshal(out.Bytes(), &v); err != nil || v.Format != Format || v.API != API {
		t.Errorf("%s %v", out.String(), err)
	}
	out.Reset()
	if c := Run([]string{"check", "--json", badFixtures(t)[RuleTintRange]}, &out, &errw); c != 1 ||
		!strings.Contains(out.String(), `"rule": "tint.range"`) {
		t.Errorf("%d %s", c, out.String())
	}
	out.Reset()
	if c := Run([]string{"check", "--set", filepath.Join(fixtureDir(t), "good")}, &out, &errw); c != 0 ||
		!strings.Contains(out.String(), "kindra_kit: ok without the game's rules") {
		t.Errorf("%d %s", c, out.String())
	}
	for _, argv := range [][]string{{}, {"nope"}, {"check", "--bogus", "x"}, {"build", "x"}, {"shapers"}} {
		if c := Run(argv, &out, &errw); c != 2 {
			t.Errorf("%v: %d", argv, c)
		}
	}
	out.Reset()
	if c := Run([]string{"rules"}, &out, &errw); c != 0 || strings.Count(out.String(), "\n") != len(Rules) {
		t.Errorf("%d %s", c, out.String())
	}
}
