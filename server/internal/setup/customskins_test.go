package setup

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/testgame"
)

// testSkinList are two made-up custom skins of Kindra (their names and texts).
var testSkinList = []content.CustomSkin{
	{Name: "shadowassassin_listone", Title: "One Kindra", Short: "One", About: "The first test skin."},
	{Name: "shadowassassin_listtwo", Title: "Two Kindra", Short: "Two", About: "The second test skin."},
}

// withSkins gives a setup a skins folder and the copy's build (the steps' tests: no game, no compiler).
func withSkins(s *Setup, copy string, b *skinc.Built) {
	s.Skins = "skins"
	s.skinBuilds = map[string]*skinBuild{copy: {built: newProducts(b)}}
}

// With skins the step writes the string table package (missing, then current); a check without skins calls it stale,
// a run without skins removes it, and then all is current; an empty set is no skins; a set that fails fails the step.
func TestStepSkinsLocale(t *testing.T) {
	copy := t.TempDir()
	path := filepath.Join(copy, filepath.FromSlash(skins.LocaleRel))
	want := skins.LocalePackage(testSkinList)
	run := func(b *skinc.Built, check bool) Status {
		s := &Setup{Out: &bytes.Buffer{}, Check: check}
		if b != nil {
			withSkins(s, copy, b)
		}
		s.stepSkinsLocale("names", copy)
		return s.lines[len(s.lines)-1].Status
	}
	two := &skinc.Built{Skins: testSkinList, Locale: want}
	if st := run(two, true); st != Missing {
		t.Errorf("check before: %v", st)
	}
	if st := run(two, false); st != Done {
		t.Errorf("write: %v", st)
	}
	b, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(b, want) {
		t.Fatalf("the package: %v", err)
	}
	if st := run(two, true); st != OK {
		t.Errorf("check after: %v", st)
	}
	if st := run(nil, true); st != Stale {
		t.Errorf("check without skins: %v", st)
	}
	if st := run(&skinc.Built{}, false); st != Done {
		t.Errorf("remove (an empty set): %v", st)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
	if st := run(nil, true); st != OK {
		t.Errorf("check after removal: %v", st)
	}
	s := &Setup{Out: &bytes.Buffer{}, Skins: "skins", skinBuilds: map[string]*skinBuild{copy: {err: errors.New("refused")}}}
	if s.stepSkinsLocale("names", copy); s.lines[0].Status != Failed {
		t.Errorf("a failed set: %v", s.lines[0].Status)
	}
}

// The effect package: written from the set's build when it has effects, removed without skins or effects (a check
// calls it stale first); a set that fails fails the step and writes nothing.
func TestStepSkinsEffects(t *testing.T) {
	copy := t.TempDir()
	path := filepath.Join(copy, filepath.FromSlash(skins.EffectsRel))
	run := func(b *skinc.Built, check bool) Status {
		s := &Setup{Out: &bytes.Buffer{}, Check: check}
		if b != nil {
			withSkins(s, copy, b)
		}
		s.stepSkinsEffects("effects", copy)
		return s.lines[len(s.lines)-1].Status
	}
	if st := run(nil, true); st != OK {
		t.Errorf("check, nothing there: %v", st)
	}
	s := &Setup{Out: &bytes.Buffer{}, Skins: "skins", skinBuilds: map[string]*skinBuild{copy: {err: errors.New("no Effects.package")}}}
	if s.stepSkinsEffects("effects", copy); s.lines[0].Status != Failed {
		t.Errorf("a failed set: %v", s.lines[0].Status)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("written without its source: %v", err)
	}
	fx := &skinc.Built{Skins: testSkinList, Effects: []byte("effects")}
	if st := run(fx, false); st != Done {
		t.Errorf("write: %v", st)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "effects" {
		t.Errorf("the package: %q %v", b, err)
	}
	if st := run(fx, true); st != OK {
		t.Errorf("check after: %v", st)
	}
	if st := run(nil, true); st != Stale {
		t.Errorf("check without skins: %v", st)
	}
	if st := run(&skinc.Built{Skins: testSkinList}, false); st != Done {
		t.Errorf("remove (skins without effects): %v", st)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("still there: %v", err)
	}
}

// Build 854 (skipped without the game files): the setup's build of a skins folder reads the copy's own files (here
// the untouched game, as a copy holds them; the build only reads it): the good fixtures build as one set, once per
// copy, with their versions in the set's order, the third of Kindra's left out by the five-skin limit (by name without
// a selection); a selection's order decides the cap instead (SKINDIST2: custom_skins); a package that fails a rule is
// left out with its rule while the others build; a delivered skin whose build doesn't give the server's version is
// left out; an empty folder is no skins (and needs no game).
func TestCustomSkinsGame(t *testing.T) {
	game := testgame.Dir(t)
	fixtures := filepath.Join("..", "..", "testdata", "skins")
	// the three format-1 fixtures of Kindra (the rule-form fixtures, SKINFX, are checked at the end)
	good := t.TempDir()
	for _, n := range []string{"kindra_fx", "kindra_kit", "kindra_swap"} {
		copyTree(t, filepath.Join(fixtures, "good", n), filepath.Join(good, n))
	}
	s := &Setup{Out: &bytes.Buffer{}, Skins: good}
	b := s.customSkins(game)
	if b.err != nil {
		t.Fatal(b.err)
	}
	// three packages of Kindra, who has room for two: the third by name is left out
	if len(b.built.Names) != 2 || b.built.Names[0] != "kindra_fx" || b.built.Names[1] != "kindra_kit" ||
		b.built.Locale == nil || b.built.Effects == nil || len(b.skipped) != 1 || b.skipped[0] != "kindra_swap" {
		t.Fatalf("the set: %d skins, skipped %v", len(b.built.Names), b.skipped)
	}
	if names := b.set.Names(); len(names) != 2 || names[0] != "kindra_fx" || names[1] != "kindra_kit" ||
		!skinset.ValidVersion(b.set.Skins[0].Version) || len(b.left) != 1 || b.left[0].Name != "kindra_swap" ||
		!strings.Contains(b.left[0].Why, "five-skin limit") {
		t.Errorf("the record's set %+v, left %+v", b.set, b.left)
	}
	if s.customSkins(game) != b {
		t.Error("built twice for one copy")
	}
	fxVersion, kitVersion := b.set.Skins[0].Version, b.set.Skins[1].Version
	if len(b.built.Fallback) != 2 || b.built.Fallback[0].Name != "kindra_fx" || b.built.Fallback[1].Name != "kindra_kit" {
		t.Errorf("the fallback table: %+v", b.built.Fallback) // SKINFALL1: one per built skin, in the set's order
	}

	// the cap in the selection's order (Start-Server.ini custom_skins = kindra_swap, kindra_kit, kindra_fx)
	dir := func(n string) string { return filepath.Join(good, n) }
	sel := &skinset.Selection{Dir: good, Dirs: []string{dir("kindra_swap"), dir("kindra_kit"), dir("kindra_fx")}}
	s = &Setup{Out: &bytes.Buffer{}, Skins: good, SkinSet: sel}
	if b := s.customSkins(game); b.err != nil || strings.Join(b.set.Names(), ",") != "kindra_swap,kindra_kit" ||
		len(b.skipped) != 1 || b.skipped[0] != "kindra_fx" || b.set.Version("kindra_kit") != kitVersion {
		t.Errorf("the custom_skins order: %v %+v, skipped %v", b.err, b.set, b.skipped)
	}

	// a failing package beside a good one: the good one builds, the bad one is a SKIPPED line with its rule
	mixed := t.TempDir()
	copyTree(t, dir("kindra_kit"), filepath.Join(mixed, "kindra_kit"))
	copyTree(t, filepath.Join(fixtures, "bad", "textures.size", "kindra_small"), filepath.Join(mixed, "kindra_small"))
	s = &Setup{Out: &bytes.Buffer{}, Skins: mixed}
	if b := s.customSkins(game); b.err != nil || strings.Join(b.set.Names(), ",") != "kindra_kit" || len(b.left) != 1 ||
		b.left[0].Name != "kindra_small" || !strings.Contains(b.left[0].Why, "textures.size") {
		t.Errorf("a failing package: %v %+v, left %+v", b.err, b.set, b.left)
	}

	// a delivered skin must build to the server's version: one does, one doesn't (left out)
	sel = &skinset.Selection{Dir: good, Dirs: []string{dir("kindra_kit"), dir("kindra_fx")}, Server: "Test",
		Want: map[string]string{"kindra_kit": kitVersion, "kindra_fx": strings.Repeat("0", 64)}}
	s = &Setup{Out: &bytes.Buffer{}, Skins: good, SkinSet: sel}
	if b := s.customSkins(game); b.err != nil || strings.Join(b.set.Names(), ",") != "kindra_kit" || b.set.Server != "Test" ||
		len(b.left) != 1 || b.left[0].Name != "kindra_fx" || !strings.Contains(b.left[0].Why, fxVersion[:16]) {
		t.Errorf("the server's versions: %v %+v, left %+v", b.err, b.set, b.left)
	}

	s = &Setup{Out: &bytes.Buffer{}, Skins: t.TempDir()}
	if b := s.customSkins(t.TempDir()); b.err != nil || len(b.built.Names) != 0 {
		t.Errorf("an empty folder: %v", b.err)
	}
	// SKINFX: the whole good folder: Kindra's two format-1 skins by name past her room, her rule form, Basko's
	s = &Setup{Out: &bytes.Buffer{}, Skins: filepath.Join(fixtures, "good")}
	all := s.customSkins(game)
	if all.err != nil || strings.Join(all.set.Names(), ",") != "basko_fxrules,kindra_fx,kindra_fxrules" || all.built.Effects == nil {
		t.Errorf("the good folder: %v %v", all.err, all.set.Names())
	}
}

// copyTree copies a fixture package (files and one level of folders) for a test's own skins folder.
func copyTree(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// SKINDIST2, the set's changes on a player copy (no game: the builds are given): none, then two skins, the same again,
// two to one, another server's set (another skin and version), a step that fails (the record stays away, so the copy
// claims no skins), a check of a changed set (stale, nothing removed) and none again. After each the copy's record
// names exactly the set, and the string table package follows it.
func TestSkinSetChanges(t *testing.T) {
	copy := t.TempDir()
	locale := filepath.Join(copy, filepath.FromSlash(skins.LocaleRel))
	v := func(c string) string { return strings.Repeat(c, 64) }
	sk := func(n, ver string) skinset.Skin { return skinset.Skin{Name: n, Version: ver} }
	type phase struct {
		name  string
		list  []content.CustomSkin
		set   skinset.Set
		check bool
	}
	one, two := testSkinList[0], testSkinList[1]
	three := content.CustomSkin{Name: "shadowassassin_listthree", Title: "Three Kindra"}
	run := func(p phase) *Setup {
		t.Helper()
		s := &Setup{Out: &bytes.Buffer{}, Check: p.check}
		if p.list != nil {
			s.Skins = "skins"
			s.skinBuilds = map[string]*skinBuild{copy: {built: newProducts(&skinc.Built{Skins: p.list, Locale: skins.LocalePackage(p.list)}), set: p.set}}
		}
		s.stepSkinsSet("client", copy)
		s.stepSkinsLocale("client skins' names", copy)
		s.stepSkinsEffects("client skins' effects", copy)
		s.stepSkinsRecord("client", copy)
		return s
	}
	record := func() (skinset.Set, bool) {
		t.Helper()
		got, ok, err := skinset.ReadCopy(copy)
		if err != nil {
			t.Fatal(err)
		}
		return got, ok
	}
	statuses := func(s *Setup) string {
		var out []string
		for _, l := range s.lines {
			out = append(out, string(l.Status))
		}
		return strings.Join(out, " ")
	}
	sets := []phase{
		{name: "none"},
		{name: "none to two", list: []content.CustomSkin{one, two}, set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a")), sk(two.Name, v("b"))}}},
		{name: "the same", list: []content.CustomSkin{one, two}, set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a")), sk(two.Name, v("b"))}}},
		{name: "two to one", list: []content.CustomSkin{one}, set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a"))}}},
		{name: "another server's set", list: []content.CustomSkin{three, one}, set: skinset.Set{Server: "B (127.0.0.9)",
			Skins: []skinset.Skin{sk(three.Name, v("c")), sk(one.Name, v("d"))}}},
	}
	want := []string{"ok ok ok done", "done done ok done", "ok ok ok ok", "done done ok done", "done done ok done"}
	for i, p := range sets {
		s := run(p)
		if got := statuses(s); got != want[i] {
			t.Errorf("%s: %s, want %s\n%s", p.name, got, want[i], s.Out)
		}
		got, ok := record()
		if !ok || !got.Equal(p.set) || got.Server != p.set.Server {
			t.Errorf("%s: the record %+v (%v)", p.name, got, ok)
		}
		b, err := os.ReadFile(locale)
		if len(p.list) == 0 && err == nil || len(p.list) > 0 && !bytes.Equal(b, skins.LocalePackage(p.list)) {
			t.Errorf("%s: the string tables %d bytes, %v", p.name, len(b), err)
		}
	}
	// a check of a changed set: stale, the record and the package as they were
	before, _ := os.ReadFile(locale)
	s := run(phase{name: "check", check: true, list: []content.CustomSkin{two}, set: skinset.Set{Skins: []skinset.Skin{sk(two.Name, v("b"))}}})
	if got := statuses(s); got != "STALE STALE ok STALE" {
		t.Errorf("check: %s\n%s", got, s.Out)
	}
	if got, ok := record(); !ok || got.Server != "B (127.0.0.9)" {
		t.Errorf("check: the record changed: %+v", got)
	}
	if after, _ := os.ReadFile(locale); !bytes.Equal(before, after) {
		t.Error("check: the string tables changed")
	}
	// a step that fails after the record's removal: the record stays away (the copy claims no skins)
	if err := os.Remove(locale); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(locale, 0o755); err != nil { // the package's path taken by a folder: its write fails
		t.Fatal(err)
	}
	s = run(phase{name: "a failed step", list: []content.CustomSkin{two}, set: skinset.Set{Skins: []skinset.Skin{sk(two.Name, v("b"))}}})
	if got := statuses(s); got != "done FAILED ok MISSING" {
		t.Errorf("a failed step: %s\n%s", got, s.Out)
	}
	if _, ok := record(); ok {
		t.Error("a failed step: the copy still has a record")
	}
	if err := os.Remove(locale); err != nil {
		t.Fatal(err)
	}
	// none again: no record before (the failed run), the package removed, an empty record
	s = run(phase{name: "none again"})
	if got, ok := record(); !ok || len(got.Skins) != 0 {
		t.Errorf("none again: %+v %v\n%s", got, ok, s.Out)
	}
	// a build that fails (the copy's game files): the step fails, and the record goes
	s = &Setup{Out: &bytes.Buffer{}, Skins: "skins", skinBuilds: map[string]*skinBuild{copy: {err: errors.New("not the untouched file")}}}
	s.stepSkinsSet("client", copy)
	s.stepSkinsRecord("client", copy)
	if got := statuses(s); got != "FAILED MISSING" {
		t.Errorf("a failed build: %s", got)
	}
	if _, ok := record(); ok {
		t.Error("a failed build: the copy still has a record")
	}
}
