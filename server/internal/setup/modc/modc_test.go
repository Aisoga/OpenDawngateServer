package modc

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/mapc"
)

var update = flag.Bool("update", false, "rewrite server/testdata/modrules' vectors from the code")

var (
	modsDir  = filepath.Join("..", "..", "..", "testdata", "mods")
	rulesDir = filepath.Join("..", "..", "..", "testdata", "modrules")
	goodMods = []string{"tm_maps", "tm_ranks", "tm_rules"}
	// the good fixtures in a folder of their own (as bad/'s), which the tests that offer testdata/mods don't see: the
	// mods that need interface 2 or 3
	interface2Mods = []string{"interface2/tm_economy", "permanent/tm_permanent", "interface3/tm_xpkinds",
		"interface4/tm_numbers"}
	vectorMods = append(append([]string(nil), goodMods...), interface2Mods...)
)

func checkGood(t *testing.T, name string) *Mod {
	t.Helper()
	r, m := Check(filepath.Join(modsDir, name))
	for _, f := range r.Findings {
		t.Errorf("%s: %s", name, f)
	}
	if !r.OK || m == nil {
		t.Fatalf("%s: not ok", name)
	}
	return m
}

func TestGoodFixtures(t *testing.T) {
	for _, n := range vectorMods {
		m := checkGood(t, n)
		if m.ID != filepath.Base(n) {
			t.Errorf("%s: id %q", n, m.ID)
		}
	}
}

// TestBadFixtures is A4: every rule id of the docs' list (Rules, then the rules block's RulesIDs) has a bad fixture
// bad/<id>/tm_bad/ whose check fails with errors of exactly that id, and every bad fixture is such an id's.
func TestBadFixtures(t *testing.T) {
	ids := map[string]bool{}
	for _, r := range Rules {
		ids[r.ID] = true
	}
	for _, id := range RulesIDs {
		ids[id] = true
	}
	ents, err := os.ReadDir(filepath.Join(modsDir, "bad"))
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, e := range ents {
		have[e.Name()] = true
		if !ids[e.Name()] {
			t.Errorf("bad/%s: no rule has this id", e.Name())
		}
	}
	var sorted []string
	for id := range ids {
		sorted = append(sorted, id)
	}
	sort.Strings(sorted)
	for _, id := range sorted {
		t.Run(id, func(t *testing.T) {
			if !have[id] {
				t.Fatalf("rule %s has no bad fixture", id)
			}
			r, _ := Check(filepath.Join(modsDir, "bad", id, "tm_bad"))
			if r.OK || r.Errors() == 0 {
				t.Fatalf("passes: %v", r.Findings)
			}
			for _, f := range r.Findings {
				if f.Severity == Error && f.Rule != id {
					t.Errorf("an error of another rule: %s", f)
				}
			}
		})
	}
}

func TestReadFolder(t *testing.T) {
	pkgs, errs := ReadFolder(modsDir)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	var got []string
	for _, p := range pkgs {
		got = append(got, p.Mod.ID)
	}
	if strings.Join(got, ",") != strings.Join(goodMods, ",") {
		t.Errorf("ReadFolder: %v, want %v", got, goodMods)
	}
	if pkgs, errs := ReadFolder(filepath.Join(modsDir, "bad", "mod.format")); len(pkgs) != 0 || len(errs) != 1 ||
		!strings.Contains(errs[0].Error(), "mod.format") {
		t.Errorf("a bad mod: %v %v", pkgs, errs)
	}
	if pkgs, errs := ReadFolder(filepath.Join(modsDir, "none")); pkgs != nil || errs != nil {
		t.Errorf("a missing folder: %v %v", pkgs, errs)
	}

}

// TestReadFolderSkipsDotFolders: the delivery's own folders in a mods folder (MOD6: .incoming, .delivered; any name
// starting with a dot) are never read as packages, even one holding a mod.json, and give no finding.
func TestReadFolderSkipsDotFolders(t *testing.T) {
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join(modsDir, "tm_rules", FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, sub := range []string{"tm_rules", ".incoming", ".delivered", ".tm_rules"} {
		os.MkdirAll(filepath.Join(dir, sub), 0o755)
		os.WriteFile(filepath.Join(dir, sub, FileName), b, 0o644)
	}
	os.WriteFile(filepath.Join(dir, ".delivered", "tm_rules.txt"), []byte("marker"), 0o644)
	pkgs, errs := ReadFolder(dir)
	if len(errs) != 0 || len(pkgs) != 1 || pkgs[0].Mod.ID != "tm_rules" {
		t.Errorf("ReadFolder = %v, %v; want tm_rules alone", pkgs, errs)
	}
}

// TestFirstModLike is A5: the fixture that mirrors the first mod's levelling (tm_ranks) gives the host the words
// rankgate reads and the tables the spike (MOD0) proved.
func TestFirstModLike(t *testing.T) {
	m := checkGood(t, "tm_ranks")
	h := m.HostMod()
	l := h.Levelling
	if !h.NeedsRankGate || l == nil {
		t.Fatalf("host block %+v", h)
	}
	if l.MaxAbilityRank != 6 || l.MaxUltimateRank != 4 || l.AbilityRankFrequency != 0x00020002 ||
		l.UltimateRankFrequency != 0x00010005 {
		t.Errorf("tuning %d %d 0x%08X 0x%08X", l.MaxAbilityRank, l.MaxUltimateRank, l.AbilityRankFrequency,
			l.UltimateRankFrequency)
	}
	want := func(name string, got []int, w []int) {
		if fmt.Sprint(got) != fmt.Sprint(w) {
			t.Errorf("%s %v, want %v", name, got, w)
		}
	}
	want("Q/W/E caps", l.AbilityCaps, []int{2, 2, 3, 3, 4, 4, 5, 5, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6})
	want("R caps", l.UltimateCaps, []int{0, 0, 0, 0, 1, 1, 1, 1, 1, 2, 2, 2, 2, 2, 3, 3, 3, 3, 3, 4})
	want("points", l.Points, []int{0, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0, 1, 1, 1, 1, 0})
	want("R levels", l.UltimateLevels, []int{5, 10, 15, 20})
	if l.StartRanks != (HostRanks{Q: 1, W: 1, E: 1}) {
		t.Errorf("start ranks %+v", l.StartRanks)
	}
}

// TestClassicAsMod: classic's numbers written as a levelling block pass without a finding and give classic's caps
// and words (rankgate's carriers 0).
func TestClassicAsMod(t *testing.T) {
	l := &Levelling{Points: []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0}}
	dir := writeMod(t, "tm_classic", map[string]any{"levelling": l})
	r, m := Check(dir)
	if len(r.Findings) != 0 {
		t.Fatal(r.Findings)
	}
	h := m.HostMod().Levelling
	if h.AbilityRankFrequency != 2 || h.UltimateRankFrequency != 5 || h.MaxAbilityRank != 5 || h.MaxUltimateRank != 3 {
		t.Errorf("classic's words: %+v", h)
	}
	if fmt.Sprint(h.AbilityCaps) != "[1 1 2 2 3 3 4 4 5 5 5 5 5 5 5 5 5 5 5 5]" ||
		fmt.Sprint(h.UltimateCaps) != "[0 0 0 0 0 1 1 1 1 1 2 2 2 2 2 3 3 3 3 3]" {
		t.Errorf("classic's caps: %v %v", h.AbilityCaps, h.UltimateCaps)
	}
}

func TestUltimateGate(t *testing.T) {
	for _, c := range []struct {
		ranks, start int
		levels       []int
		every, kR    int
		ok           bool
	}{
		{4, 0, []int{5, 10, 15, 20}, 5, 1, true},
		{3, 0, []int{6, 11, 16}, 5, 0, true}, // classic's own path (kR 0)
		{4, 0, []int{4, 8, 12, 16}, 4, 1, true},
		{2, 1, []int{10}, 9, 9, true},
		{4, 0, []int{5, 9, 15, 20}, 0, 0, false},
		{3, 0, []int{2, 3, 20}, 0, 0, false},
	} {
		e, k, ok := UltimateGate(c.ranks, c.start, c.levels)
		if ok != c.ok || (ok && (e != c.every || k != c.kR)) {
			t.Errorf("%v from %d to %d: every %d kR %d %v, want %d %d %v", c.levels, c.start, c.ranks, e, k, ok,
				c.every, c.kR, c.ok)
		}
		if ok && !ultimateMatches(c.ranks, c.start, c.levels, e, k) {
			t.Errorf("%v: numbers that don't match", c.levels)
		}
	}
}

func TestPointsChecks(t *testing.T) {
	ranks := 6
	for _, c := range []struct {
		name   string
		l      Levelling
		sev    string // "" no finding of levelling.points
		substr string
	}{
		{"default points fit", Levelling{AbilityRanks: &ranks, StartRanks: &StartRanks{Q: ip(1), W: ip(1), E: ip(1)},
			UltimateRanks: ip(4), UltimateLevels: []int{5, 10, 15, 20}, Gate: &Gate{K: ip(3)}}, "", ""},
		{"too many", Levelling{Points: []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1}}, Error,
			"never be spent"},
		{"too few", Levelling{Points: []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 1, 1, 1, 1, 1, 1, 0, 0, 0, 0}}, Warning,
			"out of reach"},
		{"unspendable", Levelling{AbilityRanks: &ranks, Gate: &Gate{K: ip(1), Every: ip(3)},
			Points: []int{1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0}}, Error, "can't be spent"},
		{"length", Levelling{Points: []int{1, 1}}, Error, "one for each level"},
	} {
		dir := writeMod(t, "tm_points", map[string]any{"levelling": c.l})
		r, _ := Check(dir)
		var got []Finding
		for _, f := range r.Findings {
			if f.Rule == RuleLevellingPoints {
				got = append(got, f)
			}
		}
		switch {
		case c.sev == "" && len(got) > 0:
			t.Errorf("%s: %v", c.name, got)
		case c.sev != "" && (len(got) == 0 || got[0].Severity != c.sev || !strings.Contains(got[0].Message, c.substr)):
			t.Errorf("%s: %v, want a %s with %q", c.name, got, c.sev, c.substr)
		}
	}
}

func TestHealthOf(t *testing.T) {
	f := 1.3
	h := &Health{Level1: &f}
	b, g := h.HealthOf(450, 67) // Fenmore: 1,723 at level 20 either way
	if b != 585 || fmt.Sprintf("%.4f", g) != "59.8947" || fmt.Sprintf("%.6f", b+19*g) != "1723.000000" {
		t.Errorf("Fenmore: %v %v", b, g)
	}
	n := 10
	h.SameAt = &n
	b, g = h.HealthOf(500, 70)
	if fmt.Sprintf("%.6f", b+9*g) != fmt.Sprintf("%.6f", 500+9*70.0) {
		t.Errorf("same at 10: %v %v", b, g)
	}
}

func TestCard(t *testing.T) {
	for _, c := range []struct {
		side int
		ok   bool
	}{{128, true}, {32, false}, {1025, false}} {
		dir := writeMod(t, "tm_card", nil)
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, c.side, c.side))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, CardName), buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		r, _ := Check(dir)
		if r.OK != c.ok || (!c.ok && r.Findings[0].Rule != RuleCard) {
			t.Errorf("a card of %d: %v", c.side, r.Findings)
		}
	}
}

func TestStrictAndNoCode(t *testing.T) {
	for _, s := range []string{`{"format":1,"id":"x","title":"t","script":"a.lua"}`, `{"format":1} {}`,
		`{"format":"1"}`, `{"maps":"all","levelling":{"gate":{"k":3,"every":2,"offset":1}}}`,
		`{"shapers":{"edits":[{"member":"basePower","set":1,"lua":"x"}]}}`} {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("%s: read", s)
		}
	}
	m, err := Parse([]byte(`{"maps":["sm","CM_Water"],"shapers":{"edits":[{"shapers":"all","member":"basePower","scale":2}]}}`))
	if err != nil || m.Maps.Mode != MapsList || len(m.Maps.List) != 2 || !m.Shapers.Edits[0].everyShaper() {
		t.Errorf("unions: %v %+v", err, m)
	}
	b, _ := json.Marshal(m.Maps)
	if string(b) != `["sm","CM_Water"]` {
		t.Errorf("maps written as %s", b)
	}
}

func TestMergeRules(t *testing.T) {
	mapR := &mapc.Rules{Victory: &mapc.VictoryRules{Minutes: ip(20)}, Respawn: &mapc.RespawnRules{Base: fp(10),
		PerLevel: fp(1)}, StartLevel: ip(3), LobbyPreset: "draft"}
	modR := &mapc.Rules{Victory: &mapc.VictoryRules{Kills: ip(30)}, Respawn: &mapc.RespawnRules{Base: fp(5)},
		XP: &mapc.XPRules{Speed: fp(2)}}
	got := MergeRules(mapR, modR)
	b, _ := json.Marshal(got)
	want := `{"victory":{"kills":30,"minutes":20},"startLevel":3,"respawn":{"base":5,"perLevel":1},"xp":{"speed":2},` +
		`"lobbyPreset":"draft"}`
	if string(b) != want {
		t.Errorf("merged %s\nwant   %s", b, want)
	}
	*got.Respawn.Base = 99 // the result shares nothing with its inputs
	if *modR.Respawn.Base != 5 || *mapR.Respawn.Base != 10 {
		t.Error("the inputs changed")
	}
	if MergeRules(nil, nil) != nil {
		t.Error("nil and nil")
	}
	if b, _ := json.Marshal(MergeRules(nil, &mapc.Rules{})); string(b) != `{}` {
		t.Errorf("empty: %s", b)
	}
	// a mod without a victory keeps the map's
	if g := MergeRules(mapR, &mapc.Rules{XP: &mapc.XPRules{Speed: fp(2)}}); g.Victory == nil ||
		*g.Victory.Minutes != 20 || g.Victory.Kills != nil {
		t.Errorf("the map's victory: %+v", g.Victory)
	}
	// checked against the map: a Binding race beyond the map's Bindings is refused
	m, err := mapc.Load(filepath.Join("..", "..", "..", "testdata", "maps", "CM_Water"))
	if err != nil {
		t.Fatal(err)
	}
	have := m.BindingsPerTeam()
	mod := &Mod{Rules: &mapc.Rules{Victory: &mapc.VictoryRules{Bindings: ip(have + 1)}}}
	_, fs := MergeFor(m, mod)
	if len(fs) == 0 || fs[0].Rule != "rules.victory" || fs[0].Severity != mapc.Error {
		t.Errorf("a Binding race to %d on a map with %d: %v", have+1, have, fs)
	}
	if m.Rules != nil {
		t.Error("the map changed")
	}
	if _, fs := MergeFor(m, &Mod{}); len(fs) != 0 {
		t.Errorf("no rules: %v", fs)
	}
}

func TestIDs(t *testing.T) {
	// the range is disjoint from build 854's catalog ids and the package skins'
	lo, hi := uint32(VariantCatalogBase), uint32(VariantCatalogBase|VariantCatalogMask)
	if lo <= ShippedCatalogMax || content.SkinCatalogBase|content.SkinCatalogMask >= lo {
		t.Errorf("range 0x%08X-0x%08X overlaps", lo, hi)
	}
	if id := VariantCatalogID(VariantName("alpha", "tm_ranks")); id < lo || id > hi {
		t.Errorf("id 0x%08X out of the range", id)
	}
	if id := uint32(0x7F0D0001); id >= lo && id <= hi { // MOD0's hand-picked id
		t.Error("MOD0's id in the range")
	}
	// a variant's name names one base and one mod: the last _mod_ is the separator
	for _, c := range [][2]string{{"alpha", "tm_ranks"}, {"SM_Map_v5", "x_mod"}, {"a_mod", "b"}, {"ability_A_Q", "mod"}} {
		v := VariantName(c[0], c[1])
		i := strings.LastIndex(v, VariantSep)
		if v[:i] != c[0] || v[i+len(VariantSep):] != c[1] {
			t.Errorf("%s doesn't split back to %v", v, c)
		}
	}
	// a collision is found (24 bits: search one), distinct ids are not
	seen := map[uint32]string{}
	var a, b string
	for i := 0; a == ""; i++ {
		n := VariantName(fmt.Sprintf("shaper%d", i), "tm_ids")
		id := VariantCatalogID(n)
		if prev, ok := seen[id]; ok {
			a, b = prev, n
		}
		seen[id] = n
	}
	got := CatalogCollisions([]string{"alpha_mod_tm_ranks", b, "beta_mod_tm_ranks", a})
	if len(got) != 1 || got[0].ID != VariantCatalogID(a) {
		t.Errorf("collision of %s and %s: %v", a, b, got)
	}
	if got := CatalogCollisions([]string{"alpha_mod_tm_ranks", "beta_mod_tm_ranks"}); len(got) != 0 {
		t.Errorf("no collision expected: %v", got)
	}
	if got := CatalogCollisions([]string{"alpha_mod_tm_ranks", "alpha_mod_tm_ranks"}); len(got) != 1 {
		t.Errorf("a name twice: %v", got)
	}
	// the id rule keeps _mod_ out of ids
	for _, id := range []string{"a_mod_b", "mod_x"} {
		r, _ := Check(writeMod(t, id, nil))
		if r.OK || r.Findings[0].Rule != RuleID {
			t.Errorf("id %s: %v", id, r.Findings)
		}
	}
}

type vectors struct {
	About string       `json:"about"`
	Cases []vectorCase `json:"cases"`
}

type vectorCase struct {
	Mod   string   `json:"mod"`
	Host  *HostMod `json:"host,omitempty"`
	Lines []string `json:"lines,omitempty"`
}

// golden compares the vectors with the file (or writes it with -update).
func golden(t *testing.T, file, about string, cases []vectorCase) {
	t.Helper()
	b, err := json.MarshalIndent(vectors{About: about, Cases: cases}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	b = append(b, '\n')
	path := filepath.Join(rulesDir, file)
	if *update {
		if err := os.MkdirAll(rulesDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (go test -run %s -update writes it)", err, t.Name())
	}
	if !bytes.Equal(bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n")), b) {
		t.Errorf("%s differs from the code's (go test -run %s -update, then review the diff):\n%s", file, t.Name(), b)
	}
}

func TestHostModVectors(t *testing.T) {
	var cases []vectorCase
	for _, n := range vectorMods {
		cases = append(cases, vectorCase{Mod: n, Host: checkGood(t, n).HostMod()})
	}
	golden(t, "hostmod.json", "HostMod's vectors (server/internal/setup/modc/host.go): the block the match host gets "+
		"in createGame.mod for each good fixture of server/testdata/mods; levels 1-20 at index 0-19. The Go tests "+
		"check against them, a later C++ test of the host reads them.", cases)
}

func TestDescribeVectors(t *testing.T) {
	var cases []vectorCase
	for _, n := range vectorMods {
		lines := DescribeMod(checkGood(t, n))
		for _, l := range lines {
			if utf8.RuneCountInString(l) > LineMax {
				t.Errorf("%s: a line of %d characters: %s", n, utf8.RuneCountInString(l), l)
			}
		}
		cases = append(cases, vectorCase{Mod: n, Lines: lines})
	}
	golden(t, "describe.json", "DescribeMod's vectors (server/internal/setup/modc/describe.go): the lines players "+
		"read about each good fixture of server/testdata/mods, at most 200 characters each.", cases)
}

func TestDescribeLong(t *testing.T) {
	var edits []Edit
	for i := 0; i < 30; i++ {
		edits = append(edits, Edit{Member: "basePower", Scale: fp(1.5), Shapers: &Selector{Names: []string{
			fmt.Sprintf("shaper_with_a_long_name_%d", i)}}})
	}
	m := &Mod{Shapers: &Shapers{Edits: edits}, Rules: &mapc.Rules{Victory: &mapc.VictoryRules{Kills: ip(20),
		Minutes: ip(15)}, StartLevel: ip(6), Respawn: &mapc.RespawnRules{Base: fp(8), PerLevel: fp(0.5),
		PerMinute: fp(0.5)}, Minions: &mapc.MinionRules{FirstWave: fp(30), Every: fp(25)}, Gold: &mapc.GoldRules{
		Start: fp(1500), PerMinute: fp(200), From: fp(30), Kills: fp(1.5)}, XP: &mapc.XPRules{Speed: fp(1.5)},
		Bindings: &mapc.BindingRules{Respawn: fp(300)}, Wells: &mapc.WellRules{OpensAt: fp(300), Relock: fp(120),
			Gold: fp(1.5)}, Surrender: &mapc.SurrenderRules{After: fp(10)}}}
	lines := DescribeMod(m)
	if len(lines) < 4 {
		t.Errorf("%d lines", len(lines))
	}
	for _, l := range lines {
		if utf8.RuneCountInString(l) > LineMax {
			t.Errorf("a line of %d: %s", utf8.RuneCountInString(l), l)
		}
	}
	if fmt.Sprint(DescribeMod(m)) != fmt.Sprint(lines) {
		t.Error("not deterministic")
	}
}

// TestDescribeManyEdits: edits that need more than EditLinesMax lines one by one become one line, the stats in plain
// words in the order of their first edit, each with the count of its shapers (M42, MODED5); a stat edited for all of them
// says every shaper; a few edits keep their own text.
func TestDescribeManyEdits(t *testing.T) {
	shaper := func(n string) *Selector { return &Selector{Names: []string{n}} }
	var edits []Edit
	for _, n := range []string{"tidalqueen", "dancer", "enforcer", "warden", "desecrator", "dreamer"} {
		edits = append(edits,
			Edit{Shapers: shaper(n), Member: "basePhysicalDamageReduction", Set: fp(21.2)},
			Edit{Shapers: shaper(n), Member: "physicalDamageReductionPerLevel", Set: fp(2.7736842105263158)},
			Edit{Shapers: shaper(n), Member: "baseHealthRegen", Set: fp(5.9)},
			Edit{Shapers: shaper(n), Member: "baseMagicalDamageReduction", Set: fp(35)},
			Edit{Shapers: shaper(n), Member: "deathTimeBeforeFadeOut", Set: fp(1)})
	}
	got := DescribeMod(&Mod{Shapers: &Shapers{Edits: edits}})
	want := []string{"Shapers: armor, health regen, magic resistance and the time a body stays after death changed for 6 " +
		"shapers.", "Played on every map."}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("many edits:\n%q\nwant\n%q", got, want)
	}
	got = DescribeMod(&Mod{Shapers: &Shapers{Edits: append(edits, Edit{Member: "basePower", Set: fp(10)})}})
	if !strings.HasSuffix(got[0], " changed for 6 shapers, power for every shaper.") || len(got) != 2 {
		t.Errorf("with an edit for every shaper: %q", got)
	}
	got = DescribeMod(&Mod{Shapers: &Shapers{Edits: edits[:2]}})
	if got[0] != "Shapers: Armor 21.2 at level 1 for Amarynth; Armor 2.7737 per level for Amarynth." {
		t.Errorf("two edits: %q", got)
	}
}

// TestDescribeGroups: stats stand together only when their shapers are the same ones, not as many.
func TestDescribeGroups(t *testing.T) {
	var edits []Edit
	ids := slices.Sorted(maps.Keys(shaperNames))
	set := func(member string, names []string) {
		for _, n := range names {
			edits = append(edits, Edit{Shapers: &Selector{Names: []string{n}}, Member: member, Set: fp(7)})
		}
	}
	set("basePower", ids[:7])
	set("basePhysicalDamageReduction", ids[7:14])
	set("baseHealthRegen", ids[:7])
	got := DescribeMod(&Mod{Shapers: &Shapers{Edits: edits}})
	if want := "Shapers: power and health regen changed for 7 shapers, armor for 7 shapers."; got[0] != want {
		t.Errorf("%q, want %q", got[0], want)
	}
}

// TestPercent: as exact as a factor of four decimals, without "-0", and a change never reads as 0.
func TestPercent(t *testing.T) {
	for f, want := range map[float64]string{1.0004: "+0.04%", 0.9996: "-0.04%", 1.0525: "+5.25%", 1.05: "+5%", 0.3: "-70%",
		2: "+100%", 1.1: "+10%", 0.9: "-10%", 1: "+0%", 1.00004: "+0.004%", 0.99998: "-0.002%", 1.000001: "+0.0001%",
		0.88888: "-11.11%", 0: "-100%", 12.345: "+1134.5%"} {
		if got := percent(f); got != want {
			t.Errorf("%v: %s, want %s", f, got, want)
		}
	}
	got := DescribeMod(&Mod{Shapers: &Shapers{Health: &Health{Level1: fp(1.0525)}, Edits: []Edit{{Member: "basePower", Scale: fp(0.9996)}}}})
	if !strings.HasPrefix(got[0], "Max health +5.25% at level 1,") || got[1] != "Shapers: Power -0.04% at level 1 for every shaper." {
		t.Errorf("%q", got)
	}
}

// TestDescribeEdits (MODED5 R8): an edit in the game's words: the shaper's name, the stat's, its value as the game shows it.
func TestDescribeEdits(t *testing.T) {
	names := func(n ...string) *Selector { return &Selector{Names: n} }
	allBut := func(out ...string) *Selector {
		var in []string
		for id := range shaperNames {
			if !slices.Contains(out, id) {
				in = append(in, id)
			}
		}
		slices.Sort(in)
		return &Selector{Names: in}
	}
	for _, c := range []struct {
		edits []Edit
		want  string
	}{
		{[]Edit{{Member: "baseMovementSpeed", Scale: fp(1.05)}, {Shapers: names("alpha", "otter"), Member: "basePower", Set: fp(5)}},
			"Movement speed +5% for every shaper; Power 5 at level 1 for Fenmore and Moya."},
		{[]Edit{{Shapers: names("alpha"), Member: "baseMovementSpeed", Set: fp(11.77)}}, "Movement speed 400 for Fenmore."},
		{[]Edit{{Shapers: allBut("shadowassassin"), Member: "baseHealth", Scale: fp(1.1)}, {Shapers: allBut("shadowassassin"), Member: "healthPerLevel", Scale: fp(1.1)}},
			"Health +10% for everyone except Kindra."},
		{[]Edit{{Member: "baseHealth", Scale: fp(1.1)}, {Member: "healthPerLevel", Scale: fp(1.2)}},
			"Health +10% at level 1 for every shaper; Health per level +20% for every shaper."},
		{[]Edit{{Shapers: allBut(), Member: "attackSpeedPercentPerLevel", Set: fp(0.02)}}, "Attack speed 2% per level for every shaper."},
		{[]Edit{{Shapers: names("alpha", "weaver"), Member: "baseHealthRegen", Set: fp(6)}}, "Health regen 6 per 5 seconds at level 1 for Fenmore and weaver."},
	} {
		if got := DescribeMod(&Mod{Shapers: &Shapers{Edits: c.edits}}); got[0] != "Shapers: "+c.want {
			t.Errorf("got  %s\nwant Shapers: %s", got[0], c.want)
		}
	}
}

// TestDescribeWords: the players' words for the maps, the rules' vim and the members no mod can change yet.
func TestDescribeWords(t *testing.T) {
	r, m := checkJSON(t, `"maps": ["SM", "MM_Map_v3", "vale"], "rules": {"gold": {"start": 1500, "kills": 2}, "wells": {"gold": 2}}`)
	got := DescribeMod(m)
	want := []string{"Rules: 1,500 starting vim, kill vim x2; well vim x2.", "Played only on: The Dawngate, Anshavar Pass, vale."}
	if !r.OK || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%v\n%q\nwant\n%q", r.Findings, got, want)
	}
	for _, n := range ClassAttributesNumbers {
		if w := wordsOf(n).name; w == n || w == "" {
			t.Errorf("%s has no words", n)
		}
	}
}

// TestDescribeFirstTake: a rank's level in the text is the first a player can take it, the later of the rank's
// opening level and the level by which the points reach it (MOD5c: tm_ranks' "rank 2 from level 1" with no point at
// level 1).
func TestDescribeFirstTake(t *testing.T) {
	var s Schedule
	s.AbilityRanks, s.K, s.Every = 4, 3, 2 // ranks 2-4 open at levels 1, 3, 5
	s.Points = [Levels]int{0, 1, 1, 1, 1}  // a point at levels 2-5
	s.Start = [4]int{1, 1, 1, 0}
	if got, want := abilityLine(&s), "Q/W/E start at rank 1 and go to rank 4 (rank 2 from level 2, 3 from 3, 4 from 5)."; got != want {
		t.Errorf("one start:\n got %s\nwant %s", got, want)
	}
	// different starts: rank 3 from the ability at rank 2 (one point), rank 4 too (two points: level 3, opens at 5)
	s.Start = [4]int{2, 0, 1, 0}
	if got, want := abilityLine(&s), "Q starts at rank 2, W at rank 0, E at rank 1; Q/W/E go to rank 4 (rank 1 from level 2, 2 from 2, 3 from 3, 4 from 5)."; got != want {
		t.Errorf("starts 2/0/1:\n got %s\nwant %s", got, want)
	}
	// two points at level 1: the opening level decides
	s.Start = [4]int{1, 1, 1, 0}
	s.Points = [Levels]int{2, 1}
	if got, want := abilityLine(&s), "Q/W/E start at rank 1 and go to rank 4 (rank 2 from level 1, 3 from 3, 4 from 5)."; got != want {
		t.Errorf("two points at level 1:\n got %s\nwant %s", got, want)
	}
	// points that never reach rank 4 on one ability: the rank is left out
	s.Points = [Levels]int{1, 1}
	if got, want := abilityLine(&s), "Q/W/E start at rank 1 and go to rank 4 (rank 2 from level 1, 3 from 3)."; got != want {
		t.Errorf("too few points:\n got %s\nwant %s", got, want)
	}
	// the ultimate by points: rank 1 opens at 6; a point held from level 1 buys it there, a first point at 7 only then
	s.UltimateRanks = 1
	s.UltimateCaps = [Levels]int{0, 0, 0, 0, 0, 1, 1, 1}
	s.Points = [Levels]int{1, 1, 1, 1, 1, 0, 1}
	if got, want := ultimateLine(&s), "The ultimate goes to rank 1 (rank 1 from level 6)."; got != want {
		t.Errorf("ultimate, a point held:\n got %s\nwant %s", got, want)
	}
	s.Points = [Levels]int{0, 0, 0, 0, 0, 0, 1}
	if got, want := ultimateLine(&s), "The ultimate goes to rank 1 (rank 1 from level 7)."; got != want {
		t.Errorf("ultimate, the first point at 7:\n got %s\nwant %s", got, want)
	}
}

func TestRun(t *testing.T) {
	var out, errb bytes.Buffer
	if c := Run([]string{"check", filepath.Join(modsDir, "tm_ranks")}, &out, &errb); c != 0 {
		t.Errorf("check: %d %s %s", c, out.String(), errb.String())
	}
	out.Reset()
	if c := Run([]string{"check", "--json", filepath.Join(modsDir, "bad", "mod.format", "tm_bad")}, &out, &errb); c != 1 ||
		!strings.Contains(out.String(), `"rule": "mod.format"`) {
		t.Errorf("check a bad mod: %d %s", c, out.String())
	}
	out.Reset()
	if c := Run([]string{"describe", filepath.Join(modsDir, "tm_ranks")}, &out, &errb); c != 0 ||
		!strings.Contains(out.String(), "levels 5, 10, 15, 20") || !strings.Contains(out.String(), "+20%") {
		t.Errorf("describe: %d %s", c, out.String())
	}
	out.Reset()
	if c := Run([]string{"describe", "--json", filepath.Join(modsDir, "tm_ranks")}, &out, &errb); c != 0 ||
		!strings.Contains(out.String(), `"abilityRankFrequency": 131074`) {
		t.Errorf("describe --json: %d %s", c, out.String())
	}
	if c := Run([]string{"frobnicate"}, &out, &errb); c != 2 {
		t.Errorf("an unknown command: %d", c)
	}
}

// writeMod writes a mod folder <tmp>/<id>/mod.json with the given blocks.
func writeMod(t *testing.T, id string, blocks map[string]any) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	m := map[string]any{"format": 1, "id": id, "title": "Test"}
	for k, v := range blocks {
		m[k] = v
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), b, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func ip(v int) *int         { return &v }
func fp(v float64) *float64 { return &v }
