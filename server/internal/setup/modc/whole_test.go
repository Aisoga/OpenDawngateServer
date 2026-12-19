package modc

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/testgame"
)

// madeUpWhole is the made-up copy as BuildMod reads it: the Game and its scripts.
func madeUpWhole(t *testing.T) (*Game, *GameScripts) {
	t.Helper()
	dir := madeUpCopy(t)
	g, err := OpenCopy(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { g.Close() })
	gs, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	return g, gs
}

// abilityKeys are a PlayerClass record's ability members' raw key instances (the hash part a Key holds beside its
// text), by member.
func abilityKeys(t *testing.T, g *Game, data []byte) map[string]uint32 {
	t.Helper()
	out := map[string]uint32{}
	for _, mb := range g.ts.Type("PlayerClass").Members {
		if !containsString(AbilityMembers, mb.Name) {
			continue
		}
		h := mb.Offset + 4
		if mb.Delta < 0 {
			h = mb.Offset + mb.Delta
		}
		out[mb.Name] = binary.LittleEndian.Uint32(data[h:])
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// fileOf is a built file's bytes.
func fileOf(b *Built, name string) []byte {
	for _, f := range b.Source.Files {
		if strings.EqualFold(f.Name, name) {
			return f.Data
		}
	}
	return nil
}

// checkVariantKeys is R3's key rule for every variant PlayerClass of a build: each ability member holds the FNV-1 of
// the lower-cased variant name where its script has a variant, else the base's key. It returns the lines of the
// shaper named (PC_Alpha: "specialAbility1 ability_Alpha_Q -> ... 0x...").
func checkVariantKeys(t *testing.T, g *Game, b *Built, sb *ScriptBuild, show string) (n int, lines []string) {
	t.Helper()
	for _, s := range g.shapers {
		base, baseBytes, err := g.shipped(s.Class + ".PlayerClass")
		if err != nil {
			t.Fatal(err)
		}
		name := VariantName(s.Class, b.ID) + ".PlayerClass"
		data := fileOf(b, mapc.AssetEntry(name))
		if data == nil {
			t.Errorf("no %s", name)
			continue
		}
		n++
		baseKeys, keys := abilityKeys(t, g, baseBytes), abilityKeys(t, g, data)
		for _, m := range AbilityMembers {
			script := text(base, m)
			want := baseKeys[m]
			v, ok := sb.ScriptVariant(script)
			if script != "" && ok {
				want = ScriptKey(v)
			}
			if keys[m] != want {
				t.Errorf("%s.%s (%s): key 0x%08X, want 0x%08X", name, m, script, keys[m], want)
			}
			if s.Class == show && strings.HasPrefix(m, "specialAbility") {
				to := script
				if ok {
					to = v
				}
				lines = append(lines, fmt.Sprintf("%s %s -> %s 0x%08X", m, script, to, keys[m]))
			}
		}
	}
	return n, lines
}

// TestBuildModWithoutAbilities is R1's last part: a mod without an abilities block builds through BuildMod byte for
// byte as Build with no options (MOD2's output), with or without the game scripts, and no script build.
func TestBuildModWithoutAbilities(t *testing.T) {
	g, gs := madeUpWhole(t)
	ranks := checkGood(t, "tm_ranks")
	ranks.Abilities = nil
	for _, m := range []*Mod{checkGood(t, "tm_rules"), ranks} {
		want, err := Build(m, g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, scripts := range []*GameScripts{nil, gs} {
			got, sb, err := BuildMod(m, g, scripts)
			if err != nil {
				t.Fatal(err)
			}
			if sb != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s (scripts %v): BuildMod differs from Build with no options", m.ID, scripts != nil)
			}
		}
	}
}

// TestBuildModScripts is R1 and R2 on the made-up copy: tm_ranks' whole build names the variant scripts in its
// variant PlayerClasses (the base's key elsewhere), carries the Lua package as its extra file under one version
// (the manifest's file line), reads ServerData.package, and holds the scripts' findings beside its own; without the
// game scripts it is refused.
func TestBuildModScripts(t *testing.T) {
	g, gs := madeUpWhole(t)
	m := checkGood(t, "tm_ranks")
	b, sb, err := BuildMod(m, g, gs)
	if err != nil {
		t.Fatal(err)
	}
	if Errors(b.Findings) > 0 || b.Version == "" {
		t.Fatalf("findings %v", b.Findings)
	}
	if sb == nil || len(sb.Package) == 0 || sb.Totals.Variants != 5 {
		t.Fatalf("the scripts: %+v", sb)
	}
	n, lines := checkVariantKeys(t, g, b, sb, "PC_Alpha")
	if n != 2 || b.Counts.PlayerClasses != 2 || b.Counts.ScriptKeys != 4 {
		t.Errorf("%d variant PlayerClasses, counts %+v", n, b.Counts)
	}
	for _, l := range lines {
		t.Log(l)
	}
	rel := "game/Data/" + ScriptPackageName("tm_ranks")
	if len(b.Extra) != 1 || b.Extra[0].Rel != rel || !bytes.Equal(b.Extra[0].Data, sb.Package) {
		t.Errorf("extra files %v", b.Extra)
	}
	text := string(ManifestText([]Installed{b.Record()}))
	if !strings.Contains(text, "\nfile "+rel+" ") {
		t.Errorf("the manifest has no file line:\n%s", text)
	}
	if !containsString(b.Reads, "ServerData.package") {
		t.Errorf("reads %v", b.Reads)
	}
	// the version covers the package: the same records without it, or with another package, give other versions
	noPkg, err := Build(m, g, Options{Scripts: sb.ScriptVariant})
	if err != nil {
		t.Fatal(err)
	}
	other := append([]byte(nil), sb.Package...)
	other[len(other)-1] ^= 1
	otherPkg, err := Build(m, g, Options{Scripts: sb.ScriptVariant, Extra: []ExtraFile{{rel, other}}})
	if err != nil {
		t.Fatal(err)
	}
	if noPkg.Version == b.Version || otherPkg.Version == b.Version {
		t.Errorf("the version doesn't cover the package")
	}
	again, _, err := BuildMod(m, g, gs)
	if err != nil || again.Version != b.Version {
		t.Errorf("a second build: %v %s, first %s", err, again.Version, b.Version)
	}
	// the findings: the scripts' after the compiler's (tm_ranks' two exceptions name no script of the made-up game;
	// condition_Alpha_QReady names Fenmore's Q from outside)
	var rules []string
	for _, f := range b.Findings {
		rules = append(rules, f.Rule)
	}
	want := []string{RuleExceptionUnknown, RuleExceptionUnknown, RuleOutsideReference}
	if !reflect.DeepEqual(rules, want) {
		t.Errorf("findings %v, want %v", b.Findings, want)
	}
	if _, _, err := BuildMod(m, g, nil); err == nil {
		t.Errorf("an abilities block without the game scripts builds")
	}
}

// TestBuildModFindings is R2: every finding id a mod's build gives beside Check's is in the build's findings (an
// unused and an unknown exception, a reference from outside, a shaper the copy hasn't, the bundled skins' warning
// on a copy without them is MOD2's own test) and in modc rules' table.
func TestBuildModFindings(t *testing.T) {
	g, gs := madeUpWhole(t)
	m := tempMod(t, "tm_glue", `{"format": 1, "id": "tm_glue", "title": "Glue",
		"levelling": {"abilityRanks": 6, "ultimateRanks": 4, "gate": {"k": 3, "every": 2}, "ultimateLevels": [5, 10, 15, 20],
			"startRanks": {"q": 1, "w": 1, "e": 1}},
		"shapers": {"edits": [{"shapers": ["nobody"], "member": "basePower", "set": 1}]},
		"abilities": {"resample": "linear", "exceptions": [
			{"script": "ability_Alpha_W", "table": "radius", "keep": true},
			{"script": "ability_Nope", "table": "damage", "keep": true}]}}`)
	b, _, err := BuildMod(m, g, gs)
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]string{}
	for _, f := range b.Findings {
		have[f.Rule] = f.Severity
	}
	want := map[string]string{RuleShapersUnknown: Error, RuleExceptionUnused: Warning, RuleExceptionUnknown: Warning,
		RuleOutsideReference: Warning}
	if !reflect.DeepEqual(have, want) {
		t.Errorf("findings %v", b.Findings)
	}
	ids := map[string]bool{}
	for _, r := range BuildRules {
		ids[r.ID] = true
	}
	for _, id := range []string{RuleShapersUnknown, RuleSkinsUnbuilt, RuleExceptionUnused, RuleExceptionUnknown,
		RuleOutsideReference} {
		if !ids[id] {
			t.Errorf("%s is not in BuildRules", id)
		}
	}
	var out, errb bytes.Buffer
	if c := Run([]string{"rules"}, &out, &errb); c != 0 {
		t.Fatalf("modc rules: %d", c)
	}
	for id := range ids {
		if !strings.Contains(out.String(), "\n"+id+" ") {
			t.Errorf("modc rules doesn't list %s", id)
		}
	}
}

// TestRealWholeBuild is R3 (A3): tm_ranks built through BuildMod on the untouched build: every variant PlayerClass's
// ability keys (the scripts' variants' FNV-1 where they have one, the base's elsewhere), the package among the
// files with its manifest line, the same version twice, and the counts line. Skips without the game.
func TestRealWholeBuild(t *testing.T) {
	g := realGame(t)
	dir := testgame.Dir(t)
	gs, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := checkGood(t, "tm_ranks")
	b, sb, err := BuildMod(m, g, gs)
	if err != nil {
		t.Fatal(err)
	}
	if Errors(b.Findings) > 0 {
		t.Fatalf("findings %v", b.Findings)
	}
	n, lines := checkVariantKeys(t, g, b, sb, "PC_Alpha")
	if n != len(g.shapers) || n != b.Counts.PlayerClasses {
		t.Errorf("%d variant PlayerClasses checked, %d shapers, counts %+v", n, len(g.shapers), b.Counts)
	}
	for _, l := range lines {
		t.Logf("Fenmore: %s", l)
	}
	rel := "game/Data/" + ScriptPackageName("tm_ranks")
	if len(b.Extra) != 1 || b.Extra[0].Rel != rel || !bytes.Equal(b.Extra[0].Data, sb.Package) {
		t.Fatalf("extra files: %d", len(b.Extra))
	}
	var fileLine string
	for _, l := range strings.Split(string(ManifestText([]Installed{b.Record()})), "\n") {
		if strings.HasPrefix(l, "file ") {
			fileLine = l
		}
	}
	if !strings.HasPrefix(fileLine, "file "+rel+" ") {
		t.Errorf("the manifest's file line %q", fileLine)
	}
	t.Logf("manifest: %s", fileLine)
	rules := map[string]int{}
	for _, f := range b.Findings {
		rules[f.Rule]++
	}
	t.Logf("findings: %v", rules)

	gs2, err := OpenGameScripts(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := BuildMod(m, realGame(t), gs2)
	if err != nil {
		t.Fatal(err)
	}
	if again.Version != b.Version || !bytes.Equal(again.Extra[0].Data, b.Extra[0].Data) {
		t.Errorf("a second build gives version %s, the first %s", again.Version, b.Version)
	}
	c := b.Counts
	t.Logf("tm_ranks whole build: Levels %d, Nouns %d, PlayerClasses %d (script keys %d), ClassAttributes %d, "+
		"items %d, scripts with variants %d, files %d (%d bytes) + %s (%d bytes), version %s", c.Levels, c.Nouns,
		c.PlayerClasses, c.ScriptKeys, c.ClassAttributes, c.Items, sb.Totals.Variants, c.Files, c.Bytes,
		ScriptPackageName("tm_ranks"), len(sb.Package), b.Version)
}
