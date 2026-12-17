package setup

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
)

// testFallbackOf is a made-up build's table of one skin of Kindra: its Noun, its ghost and one def.
func testFallbackOf(name string) skinset.FallbackSkin {
	return skinset.FallbackSkin{Name: name, Pairs: []skinset.FallbackPair{
		skinset.NewFallbackPair(name, name+".Noun", "shadow_assassin.Noun"),
		skinset.NewFallbackPair(name, name+"_DollGhost.Noun", "shadow_assassin_DollGhost.Noun"),
		skinset.NewFallbackPair(name, name+"_mantle_smoke_effect.ServerEventDef", "shadow_assassin_mantle_smoke_effect.ServerEventDef"),
	}}
}

// SKINFALL1, a match-host copy's fallback table (no game: the builds are given): none (an empty table and record),
// two skins (the table with the record's versions, before the record), the same again (current), a set change (the
// old table removed with the record by stepSkinsSet, the new one written), a check of a changed set (stale, nothing
// touched), a build without a table for one of its skins (FAILED, and the record stays away: the copy claims no
// skins), and a failed build (the table goes with the record).
func TestSkinsFallbackStep(t *testing.T) {
	copy := t.TempDir()
	v := func(c string) string { return strings.Repeat(c, 64) }
	one, two := testSkinList[0], testSkinList[1]
	type phase struct {
		name     string
		list     []content.CustomSkin
		set      skinset.Set
		fallback []skinset.FallbackSkin
		check    bool
	}
	run := func(p phase) *Setup {
		t.Helper()
		s := &Setup{Out: &bytes.Buffer{}, Check: p.check}
		if p.list != nil {
			s.Skins = "skins"
			s.skinBuilds = map[string]*skinBuild{copy: {built: newProducts(&skinc.Built{Skins: p.list, Fallback: p.fallback}), set: p.set}}
		}
		s.stepSkinsSet("host", copy)
		s.stepSkinsFallback("host", copy)
		s.stepSkinsRecord("host", copy)
		return s
	}
	statuses := func(s *Setup) string {
		var out []string
		for _, l := range s.lines {
			out = append(out, string(l.Status))
		}
		return strings.Join(out, " ")
	}
	table := func() (skinset.Fallback, bool) {
		t.Helper()
		f, ok, err := skinset.ReadCopyFallback(copy)
		if err != nil {
			t.Fatal(err)
		}
		return f, ok
	}
	sk := func(n, ver string) skinset.Skin { return skinset.Skin{Name: n, Version: ver} }
	both := []skinset.FallbackSkin{testFallbackOf(one.Name), testFallbackOf(two.Name)}
	phases := []phase{
		{name: "none"},
		{name: "none to two", list: []content.CustomSkin{one, two}, fallback: both,
			set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a")), sk(two.Name, v("b"))}}},
		{name: "the same", list: []content.CustomSkin{one, two}, fallback: both,
			set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a")), sk(two.Name, v("b"))}}},
		{name: "two to one in another version", list: []content.CustomSkin{two}, fallback: both[1:],
			set: skinset.Set{Skins: []skinset.Skin{sk(two.Name, v("c"))}}},
	}
	want := []string{"ok done done", "done done done", "ok ok ok", "done done done"}
	for i, p := range phases {
		s := run(p)
		if got := statuses(s); got != want[i] {
			t.Errorf("%s: %s, want %s\n%s", p.name, got, want[i], s.Out)
		}
		f, ok := table()
		if !ok || len(f.Skins) != len(p.set.Skins) {
			t.Fatalf("%s: the table %+v (%v)", p.name, f, ok)
		}
		for j, k := range p.set.Skins {
			if f.Skins[j].Name != k.Name || f.Skins[j].Version != k.Version || len(f.Skins[j].Pairs) != 3 {
				t.Errorf("%s: the table's skin %d %+v", p.name, j, f.Skins[j])
			}
		}
	}
	// a check of a changed set: stale, the table as it was
	before, _ := os.ReadFile(skinset.FallbackPath(copy))
	s := run(phase{name: "check", check: true, list: []content.CustomSkin{one}, fallback: both[:1],
		set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a"))}}})
	if got := statuses(s); got != "STALE STALE STALE" {
		t.Errorf("check: %s\n%s", got, s.Out)
	}
	if after, _ := os.ReadFile(skinset.FallbackPath(copy)); !bytes.Equal(before, after) {
		t.Error("check: the table changed")
	}
	// a build without a table for one of its skins: FAILED, no record and no table
	s = run(phase{name: "no table", list: []content.CustomSkin{one, two}, fallback: both[1:],
		set: skinset.Set{Skins: []skinset.Skin{sk(one.Name, v("a")), sk(two.Name, v("b"))}}})
	if got := statuses(s); got != "done FAILED MISSING" || !strings.Contains(fmt.Sprint(s.Out), "no fallback table for "+one.Name) {
		t.Errorf("no table: %s\n%s", got, s.Out)
	}
	if _, ok, _ := skinset.ReadCopy(copy); ok {
		t.Error("no table: the copy has a record")
	}
	if _, ok := table(); ok {
		t.Error("no table: the old table outlived the record")
	}
	// a failed build: the step fails, and neither file comes back
	s = &Setup{Out: &bytes.Buffer{}, Skins: "skins", skinBuilds: map[string]*skinBuild{copy: {err: fmt.Errorf("not the untouched file")}}}
	s.stepSkinsSet("host", copy)
	s.stepSkinsFallback("host", copy)
	s.stepSkinsRecord("host", copy)
	if got := statuses(s); got != "FAILED MISSING MISSING" {
		t.Errorf("a failed build: %s", got)
	}
	if _, ok := table(); ok {
		t.Error("a failed build: the copy has a table")
	}
}
