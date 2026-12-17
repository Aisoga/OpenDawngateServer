package setup

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// countBuilds counts the compiler's slow calls for a test: the rule checks, the map builds, the bot profiles' builds.
type buildCounts struct{ checks, maps, bots int }

func countBuilds(t *testing.T) *buildCounts {
	t.Helper()
	c := &buildCounts{}
	check, build, bots := mapCheck, mapBuild, botProfilesBuild
	mapCheck = func(m *mapc.Map, o []mapc.Other) (*mapc.Report, *mapc.Compiled) { c.checks++; return check(m, o) }
	mapBuild = func(m *mapc.Map, in mapc.Inputs, mesh mapc.MeshSource, o []mapc.Other) ([]byte, *mapc.Report, error) {
		c.maps++
		return build(m, in, mesh, o)
	}
	botProfilesBuild = func(data []byte, srcs ...botprofiles.CatalogSource) ([]byte, error) {
		c.bots++
		return bots(data, srcs...)
	}
	t.Cleanup(func() { mapCheck, mapBuild, botProfilesBuild = check, build, bots })
	return c
}

func (c *buildCounts) take() buildCounts { n := *c; *c = buildCounts{}; return n }

// useBuildID gives the tests' compiler an identity (the record needs one; the program's own file otherwise).
func useBuildID(t *testing.T, id string) {
	t.Helper()
	old := testBuildID
	testBuildID = id
	t.Cleanup(func() { testBuildID = old })
}

func statusOf(s *Setup, step string) Status {
	for i := len(s.lines) - 1; i >= 0; i-- {
		if s.lines[i].Step == step {
			return s.lines[i].Status
		}
	}
	return ""
}

func mustRead(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestBuildRecordMaps: a map's archive and the bot profiles' archive are built once; a second setup of the same
// folder with nothing changed builds and checks nothing and reports the same lines; and each thing a build depends
// on makes it build again when it changes: the package's content, the compiler, the installed archive, the record
// itself (damaged or gone), the game's files. Whatever the path, the copy's files are byte for byte what a setup
// without the record writes. A check never uses the record.
func TestBuildRecordMaps(t *testing.T) {
	useBuildID(t, "compiler one")
	counts := countBuilds(t)
	copyDir, maps, m := mapSetFixture(t, true, []string{"CM_Ring", "CM_Grove"}, nil)
	root := t.TempDir()
	run := func(check bool) *Setup {
		s := &Setup{Layout: Layout{Root: root}, Out: &bytes.Buffer{}, Manifest: m, Check: check, Maps: maps}
		s.stepBotProfiles("client bots", copyDir)
		s.stepFolderMaps("client", copyDir)
		return s
	}
	data := filepath.Join(copyDir, "game", "Data")
	grove, bots := filepath.Join(data, "zz_CM_Grove.snap"), filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel))
	record := filepath.Join(root, BuildCacheDir, buildCacheFile)

	// the truth: a setup without the record, on a copy of its own
	plainCopy, _, _ := mapSetFixture(t, true, []string{"CM_Ring", "CM_Grove"}, nil)
	plain := &Setup{Out: &bytes.Buffer{}, Manifest: m, Maps: maps}
	plain.stepBotProfiles("client bots", plainCopy)
	plain.stepFolderMaps("client", plainCopy)
	if plain.Failed() {
		t.Fatalf("the plain setup: %v", plain.Lines())
	}
	truth := map[string][]byte{}
	for _, n := range []string{"zz_CM_Ring.snap", "zz_CM_Grove.snap", botprofiles.File} {
		truth[n] = mustRead(t, filepath.Join(plainCopy, "game", "Data", n))
	}
	counts.take()
	same := func(when string) {
		t.Helper()
		for n, want := range truth {
			if got, err := os.ReadFile(filepath.Join(data, n)); err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s: %s is not what a setup without the record writes (%v)", when, n, err)
			}
		}
	}
	lines := func(s *Setup) string {
		var out []string
		for _, l := range s.Lines() {
			out = append(out, l.Step+": "+l.Detail)
		}
		return strings.Join(out, "\n")
	}

	// 1. the first setup builds everything and writes the record
	s := run(false)
	if c := counts.take(); s.Failed() || c != (buildCounts{2, 2, 1}) || !isFile(record) {
		t.Fatalf("the first setup: %+v, record %v\n%v", c, isFile(record), s.Lines())
	}
	same("the first setup")

	// 2. nothing changed: nothing is checked or built, every line reads as a full setup's current line
	full := &Setup{Out: &bytes.Buffer{}, Manifest: m, Maps: maps}
	full.stepBotProfiles("client bots", copyDir)
	full.stepFolderMaps("client", copyDir)
	counts.take()
	s = run(false)
	if c := counts.take(); c != (buildCounts{}) || statusOf(s, "client CM_Ring") != OK || statusOf(s, "client bots") != OK {
		t.Fatalf("the second setup: %+v\n%v", c, s.Lines())
	}
	if lines(s) != lines(full) {
		t.Errorf("the second setup's lines:\n%s\nwant a full setup's:\n%s", lines(s), lines(full))
	}
	same("the second setup")

	// 3. a check builds everything whatever the record says, and sees an archive that changed
	if s = run(true); s.Failed() || len(s.Bad()) != 0 {
		t.Errorf("a check of the current copy: %v", s.Bad())
	}
	if c := counts.take(); c != (buildCounts{2, 2, 1}) {
		t.Errorf("a check used the record: %+v", c)
	}
	junk := []byte("not the archive")
	if err := os.WriteFile(grove, junk, 0o644); err != nil {
		t.Fatal(err)
	}
	if s = run(true); statusOf(s, "client CM_Grove") != Stale || statusOf(s, "client CM_Ring") != OK {
		t.Errorf("a check of a changed archive: %v", s.Lines())
	}
	counts.take()

	// 4. the installed archive changed: that one is built again and put back, the others aren't
	s = run(false)
	if c := counts.take(); c != (buildCounts{0, 1, 0}) || statusOf(s, "client CM_Grove") != Done {
		t.Errorf("after an archive changed: %+v\n%v", c, s.Lines())
	}
	same("after an archive changed")
	if err := os.Remove(bots); err != nil {
		t.Fatal(err)
	}
	s = run(false)
	if c := counts.take(); c != (buildCounts{0, 0, 1}) || statusOf(s, "client bots") != Done {
		t.Errorf("after the bot profiles went: %+v\n%v", c, s.Lines())
	}
	same("after the bot profiles went")

	// 5. the package changed (a file more in its folder): its check and its build run again
	extra := filepath.Join(maps, "CM_Ring", "notes.txt")
	if err := os.WriteFile(extra, []byte("a note"), 0o644); err != nil {
		t.Fatal(err)
	}
	s = run(false)
	if c := counts.take(); c != (buildCounts{1, 1, 0}) || statusOf(s, "client CM_Ring") != OK {
		t.Errorf("after the package changed: %+v\n%v", c, s.Lines())
	}
	same("after the package changed")
	if c := func() buildCounts { run(false); return counts.take() }(); c != (buildCounts{}) {
		t.Errorf("the setup after that: %+v", c)
	}

	// 6. another compiler (a new release): everything again
	testBuildID = "compiler two"
	s = run(false)
	if c := counts.take(); c != (buildCounts{2, 2, 1}) || s.Failed() {
		t.Errorf("another compiler: %+v\n%v", c, s.Lines())
	}
	same("another compiler")
	// both compilers' results are kept: the first one's setup still builds nothing
	testBuildID = "compiler one"
	if c := func() buildCounts { run(false); return counts.take() }(); c != (buildCounts{}) {
		t.Errorf("the first compiler again: %+v", c)
	}

	// 7. a record that doesn't read, or is gone: a full build, and the record is written anew
	for _, damage := range []func() error{
		func() error { return os.WriteFile(record, []byte("{\"format\": 1, \"entries\": {\"map"), 0o644) },
		func() error { return os.WriteFile(record, []byte("{\"format\": 9, \"entries\": {}}"), 0o644) },
		func() error { return os.Remove(record) },
		func() error { return os.RemoveAll(filepath.Join(root, BuildCacheDir)) },
	} {
		if err := damage(); err != nil {
			t.Fatal(err)
		}
		s = run(false)
		if c := counts.take(); c != (buildCounts{2, 2, 1}) || s.Failed() {
			t.Errorf("a damaged record: %+v\n%v", c, s.Lines())
		}
		same("a damaged record")
		if c := func() buildCounts { run(false); return counts.take() }(); c != (buildCounts{}) {
			t.Errorf("the setup after a damaged record: %+v", c)
		}
	}

	// 8. a record whose entries name another result: the installed archive doesn't have that SHA-256, so it is built
	var f cacheFile
	if err := json.Unmarshal(mustRead(t, record), &f); err != nil {
		t.Fatal(err)
	}
	for name, list := range f.Entries {
		for i := range list {
			if strings.HasPrefix(name, "map ") {
				list[i].Out = strings.Repeat("0", 64)
			}
		}
	}
	raw, _ := json.Marshal(f)
	if err := os.WriteFile(record, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	s = run(false)
	if c := counts.take(); c.maps != 2 || s.Failed() {
		t.Errorf("a record naming another result: %+v\n%v", c, s.Lines())
	}
	same("a record naming another result")

	// 9. NoCache builds everything too
	s = &Setup{Layout: Layout{Root: root}, Out: &bytes.Buffer{}, Manifest: m, Maps: maps, NoCache: true}
	s.stepBotProfiles("client bots", copyDir)
	s.stepFolderMaps("client", copyDir)
	if c := counts.take(); c != (buildCounts{2, 2, 1}) {
		t.Errorf("NoCache: %+v", c)
	}

	// 10. a game file the builds read is no longer the build's own: the record isn't trusted, and the build says so
	src := filepath.Join(copyDir, filepath.FromSlash(mapc.Sources[1]))
	orig := mustRead(t, src)
	if err := os.WriteFile(src, append(append([]byte{}, orig...), 'x'), 0o644); err != nil {
		t.Fatal(err)
	}
	s = run(false)
	if statusOf(s, "client CM_Ring") != Failed || statusOf(s, "client CM_Grove") != Failed {
		t.Errorf("a changed game file: %v", s.Lines())
	}
	if err := os.WriteFile(src, orig, 0o644); err != nil {
		t.Fatal(err)
	}
	counts.take()
	s = run(false)
	if c := counts.take(); c != (buildCounts{}) || s.Failed() { // the archives in the copy are still the recorded ones
		t.Errorf("the game file back: %+v\n%v", c, s.Lines())
	}
	same("the end")
}

// TestBuildRecordSet: the bot profiles' archive follows the maps' set (their catalog entries), a map's archive
// doesn't: switching a map off and on again builds that map anew (its archive was removed) and nothing else, and the
// bot profiles of a set that was installed before come back without a build only when their archive is still there.
func TestBuildRecordSet(t *testing.T) {
	useBuildID(t, "compiler one")
	counts := countBuilds(t)
	copyDir, maps, m := mapSetFixture(t, true, []string{"CM_Ring", "CM_Grove"}, nil)
	root := t.TempDir()
	run := func(names ...string) *Setup {
		s := &Setup{Layout: Layout{Root: root}, Out: &bytes.Buffer{}, Manifest: m, Maps: maps,
			MapSet: &MapSelection{Names: names, Server: "x.example"}}
		s.stepBotProfiles("client bots", copyDir)
		s.stepFolderMaps("client", copyDir)
		if s.Failed() {
			t.Fatalf("%v: %v", names, s.Lines())
		}
		return s
	}
	run("CM_Ring", "CM_Grove")
	if c := counts.take(); c != (buildCounts{2, 2, 1}) {
		t.Fatalf("both: %+v", c)
	}
	run("CM_Ring")
	if c := counts.take(); c != (buildCounts{0, 0, 1}) { // the ring stays, the bot profiles lose the grove's entries
		t.Errorf("the ring alone: %+v", c)
	}
	run("CM_Ring")
	if c := counts.take(); c != (buildCounts{}) {
		t.Errorf("the ring alone again: %+v", c)
	}
	run("CM_Ring", "CM_Grove")
	if c := counts.take(); c != (buildCounts{0, 1, 1}) { // the grove's archive was removed; the bot profiles' was replaced
		t.Errorf("both again: %+v", c)
	}
	plainCopy, _, _ := mapSetFixture(t, true, []string{"CM_Ring", "CM_Grove"}, nil)
	plain := &Setup{Out: &bytes.Buffer{}, Manifest: m, Maps: maps, MapSet: &MapSelection{Names: []string{"CM_Ring", "CM_Grove"}, Server: "x.example"}}
	plain.stepBotProfiles("client bots", plainCopy)
	plain.stepFolderMaps("client", plainCopy)
	for _, n := range []string{"zz_CM_Ring.snap", "zz_CM_Grove.snap", botprofiles.File, "../DG_CustomMaps.txt"} {
		a, b := mustRead(t, filepath.Join(copyDir, "game", "Data", n)), mustRead(t, filepath.Join(plainCopy, "game", "Data", n))
		if !bytes.Equal(a, b) {
			t.Errorf("%s differs from a setup without the record", n)
		}
	}
}

// TestKeepContent: Start-Client's launcher at its start keeps the maps the copy holds: the set of the copy's record
// (the last Play's), without a record the maps whose archive is there, in a new copy none. So a start after a Play
// changes nothing, where a setup without a set installs every package of the folder.
func TestKeepContent(t *testing.T) {
	useBuildID(t, "compiler one")
	counts := countBuilds(t)
	copyRoot, maps, m := mapSetFixture(t, true, []string{"CM_Ring", "CM_Grove"}, nil)
	// the player copy of a setup folder: <root>\client\Dawngate
	root := t.TempDir()
	l := Layout{Root: root}
	if err := os.MkdirAll(filepath.Dir(l.ClientCopy()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(copyRoot, l.ClientCopy()); err != nil {
		t.Skipf("the fixture copy can't be moved: %v", err)
	}
	copyDir := l.ClientCopy()
	data := filepath.Join(copyDir, "game", "Data")
	ring, grove := filepath.Join(data, "zz_CM_Ring.snap"), filepath.Join(data, "zz_CM_Grove.snap")
	run := func(check bool, set *MapSelection) *Setup {
		s := &Setup{Layout: l, Out: &bytes.Buffer{}, Manifest: m, Check: check, Maps: maps, MapSet: set, KeepContent: set == nil}
		s.stepBotProfiles("client bots", copyDir)
		s.stepFolderMaps("client", copyDir)
		if !check && s.Failed() {
			t.Fatalf("%v", s.Lines())
		}
		return s
	}
	changed := func(s *Setup) []string {
		var out []string
		for _, l := range s.Lines() {
			if l.Status != OK && l.Status != Skipped {
				out = append(out, l.String())
			}
		}
		return out
	}
	// a new copy: the start installs no map
	s := run(false, nil)
	if isFile(ring) || isFile(grove) || counts.take().maps != 0 {
		t.Fatalf("a new copy: ring %v grove %v\n%v", isFile(ring), isFile(grove), s.Lines())
	}
	// Play for a server with the ring
	play := &MapSelection{Names: []string{"CM_Ring"}, Server: "x.example"}
	run(false, play)
	botsAfterPlay := mustRead(t, filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel)))
	counts.take()
	// the next start, and a check: nothing to do, nothing built, the same files
	s = run(false, nil)
	if c := counts.take(); len(changed(s)) != 0 || c != (buildCounts{}) || isFile(grove) || !isFile(ring) {
		t.Errorf("the start after Play: %+v %v", c, changed(s))
	}
	if !bytes.Equal(mustRead(t, filepath.Join(copyDir, filepath.FromSlash(botprofiles.Rel))), botsAfterPlay) {
		t.Error("the start after Play rewrote the bot profiles")
	}
	if s = run(true, nil); len(s.Bad()) != 0 {
		t.Errorf("a check after Play: %v", s.Bad())
	}
	if r, ok, _ := ReadMapsRecord(copyDir); !ok || r.Server != "x.example" || len(r.Maps) != 1 {
		t.Errorf("the record after the start: %+v %v", r, ok)
	}
	// Play again: nothing to do either
	counts.take()
	s = run(false, play)
	if c := counts.take(); len(changed(s)) != 0 || c != (buildCounts{}) {
		t.Errorf("Play after the start: %+v %v", c, changed(s))
	}
	// without the launcher (no set, nothing kept) every package is installed, as before
	plain := &Setup{Layout: l, Out: &bytes.Buffer{}, Manifest: m, Maps: maps}
	plain.stepFolderMaps("client", copyDir)
	if !isFile(grove) || !isFile(ring) {
		t.Error("a setup without a set left a package out")
	}
	// the record gone (a setup that stopped half-way): the start keeps the archives that are there
	if err := removeMapsRecord(copyDir); err != nil {
		t.Fatal(err)
	}
	s = run(false, nil)
	if r, ok, _ := ReadMapsRecord(copyDir); !ok || len(r.Maps) != 2 || !isFile(grove) || !isFile(ring) {
		t.Errorf("without a record: %+v %v\n%v", r, ok, s.Lines())
	}
}

// TestBuildRecordSkins (build 854, skipped without the game files): the custom skins' build is kept with the record
// and a second setup's steps get the same result without a build; a changed package, another order, another compiler,
// a damaged kept file and a damaged record build again. The copy is only read.
func TestBuildRecordSkins(t *testing.T) {
	game := testgame.Dir(t)
	useBuildID(t, "compiler one")
	fixtures := filepath.Join("..", "..", "testdata", "skins")
	dir := t.TempDir()
	for _, n := range []string{"kindra_fx", "kindra_kit"} {
		copyTree(t, filepath.Join(fixtures, "good", n), filepath.Join(dir, n))
	}
	root := t.TempDir()
	build := func(sel *skinset.Selection, noCache bool) *skinBuild {
		s := &Setup{Layout: Layout{Root: root}, Out: &bytes.Buffer{}, Skins: dir, SkinSet: sel, NoCache: noCache}
		b := s.customSkins(game)
		if b.err != nil {
			t.Fatal(b.err)
		}
		return b
	}
	same := func(when string, a, b *skinBuild) {
		t.Helper()
		if !reflect.DeepEqual(a.built, b.built) || !reflect.DeepEqual(a.set, b.set) || !reflect.DeepEqual(a.left, b.left) ||
			!reflect.DeepEqual(a.skipped, b.skipped) {
			t.Errorf("%s: the kept result differs from the build's", when)
		}
	}
	truth := build(nil, true)
	if truth.kept || len(truth.built.Names) != 2 || truth.built.Effects == nil || len(truth.built.Source.Files) == 0 {
		t.Fatalf("the build: kept %v, %v", truth.kept, truth.built.Names)
	}
	first := build(nil, false)
	if first.kept {
		t.Fatal("the first setup found a record")
	}
	same("the first setup", truth, first)
	second := build(nil, false)
	if !second.kept {
		t.Fatal("the second setup built again")
	}
	same("the second setup", truth, second)

	// another order is another set
	rev := &skinset.Selection{Dir: dir, Dirs: []string{filepath.Join(dir, "kindra_kit"), filepath.Join(dir, "kindra_fx")}}
	if b := build(rev, false); b.kept || strings.Join(b.set.Names(), ",") != "kindra_kit,kindra_fx" {
		t.Errorf("another order: kept %v, %v", b.kept, b.set.Names())
	}
	if b := build(rev, false); !b.kept {
		t.Error("another order, again: built")
	}
	if b := build(nil, false); !b.kept { // both sets' results are kept
		t.Error("the first order after the other: built")
	}
	// a version asked for is part of the set
	want := &skinset.Selection{Dir: dir, Dirs: []string{filepath.Join(dir, "kindra_fx"), filepath.Join(dir, "kindra_kit")},
		Want: map[string]string{"kindra_kit": strings.Repeat("0", 64)}, Server: "Test"}
	if b := build(want, false); b.kept || strings.Join(b.set.Names(), ",") != "kindra_fx" || b.set.Server != "Test" {
		t.Errorf("a version asked for: kept %v, %v", b.kept, b.set.Names())
	}

	// another compiler
	testBuildID = "compiler two"
	if b := build(nil, false); b.kept {
		t.Error("another compiler took the first one's result")
	}
	testBuildID = "compiler one"

	// the kept file damaged, then the record
	files, _ := filepath.Glob(filepath.Join(root, BuildCacheDir, "skins-*.bin"))
	if len(files) == 0 {
		t.Fatal("no kept result")
	}
	for _, f := range files {
		b := mustRead(t, f)
		b[len(b)/2] ^= 0xff
		if err := os.WriteFile(f, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b := build(nil, false)
	if b.kept {
		t.Error("a damaged kept result was used")
	}
	same("after a damaged kept result", truth, b)
	if b := build(nil, false); !b.kept {
		t.Error("the setup after a damaged kept result built again")
	}
	if err := os.WriteFile(filepath.Join(root, BuildCacheDir, buildCacheFile), []byte("nonsense"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b := build(nil, false); b.kept {
		t.Error("a damaged record was used")
	}

	// a package changed: built again, and the result is the new package's
	spec := filepath.Join(dir, "kindra_kit", "skin.json")
	raw := mustRead(t, spec)
	edited := strings.Replace(string(raw), "\"title\"", "\"title\" ", 1)
	if edited == string(raw) {
		t.Skip("the fixture's skin.json has no title to touch")
	}
	if err := os.WriteFile(spec, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	stray := (&Setup{Layout: Layout{Root: root}}).skinsFile(game, strings.Repeat("f", 64)) // a kept file no record names
	if err := os.WriteFile(stray, []byte("left over"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b := build(nil, false); b.kept {
		t.Error("a changed package wasn't built again")
	}
	if isFile(stray) {
		t.Error("a kept file the record doesn't name stayed")
	}
	if files, _ := filepath.Glob(filepath.Join(root, BuildCacheDir, "skins-*.bin")); len(files) == 0 || len(files) > buildCacheKeep {
		t.Errorf("%d kept files", len(files))
	}
	// a check never takes the kept result
	s := &Setup{Layout: Layout{Root: root}, Out: &bytes.Buffer{}, Skins: dir, Check: true}
	if b := s.customSkins(game); b.err != nil || b.kept {
		t.Errorf("a check: %v, kept %v", b.err, b.kept)
	}
}

// TestSkinsKeptRoundTrip: the kept form reads back as it was written, and what it can't tell apart (an empty list
// and none) is the same for the steps: normalize makes both nil before a build's result is used or kept.
func TestSkinsKeptRoundTrip(t *testing.T) {
	k := skinsKept{
		Products: skinProducts{Names: []string{"a_one", "a_two"}, EffectCount: 3,
			Source: botprofiles.CatalogSource{Name: "custom skins",
				Entries: []botprofiles.CatalogEntry{{Name: "a.Noun", Base: "b.Noun", Source: "x", Tags: []string{"t"}}, {Name: "c.Noun", Tags: []string{}}},
				Files:   []snap.File{{Name: "f.bin", Data: []byte{1, 2, 3}, Literals: true}, {Name: "empty.bin", Data: []byte{}}}},
			Locale: []byte("locale"), Effects: []byte{},
			Fallback: []skinset.FallbackSkin{{Name: "a_one", Pairs: []skinset.FallbackPair{{Kind: "noun", Asset: "a", AssetID: 1, Twin: "b", TwinID: 2}}}, {Name: "a_two", Pairs: []skinset.FallbackPair{}}}},
		Set:     skinset.Set{Server: "s", Skins: []skinset.Skin{{Name: "a_one", Version: strings.Repeat("a", 64)}}},
		Left:    []skinset.Left{{Name: "x", Why: "y"}},
		Skipped: []string{},
	}
	k.normalize()
	if k.Products.Effects != nil || k.Skipped != nil || k.Products.Source.Entries[1].Tags != nil ||
		k.Products.Source.Files[1].Data != nil || k.Products.Fallback[1].Pairs != nil {
		t.Fatalf("normalize left an empty list: %+v", k)
	}
	root := t.TempDir()
	useBuildID(t, "compiler one")
	s := &Setup{Layout: Layout{Root: root}}
	key := newKey("a key").sum()
	s.recordSkins("copy", key, nil, []string{"game/Data/x.snap"}, k)
	e, ok := s.cacheGet(s.cacheName("skins", "copy"), key)
	if !ok || len(e.Reads) != 1 {
		t.Fatalf("not recorded: %+v", e)
	}
	raw := mustRead(t, s.skinsFile("copy", key))
	if digest(raw) != e.Out {
		t.Error("the record's SHA-256 isn't the kept file's")
	}
	// every field of the kept types is a plain exported one (the encoding would drop any other)
	for _, typ := range []reflect.Type{reflect.TypeOf(skinsKept{}), reflect.TypeOf(skinProducts{}), reflect.TypeOf(botprofiles.CatalogSource{}),
		reflect.TypeOf(botprofiles.CatalogEntry{}), reflect.TypeOf(snap.File{}), reflect.TypeOf(skinset.FallbackSkin{}),
		reflect.TypeOf(skinset.FallbackPair{}), reflect.TypeOf(skinset.Set{}), reflect.TypeOf(skinset.Skin{}), reflect.TypeOf(skinset.Left{})} {
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			if !f.IsExported() {
				t.Errorf("%s.%s is unexported: the record would lose it", typ, f.Name)
			}
			switch f.Type.Kind() {
			case reflect.Interface, reflect.Func, reflect.Chan, reflect.Pointer, reflect.Map:
				t.Errorf("%s.%s is a %s: the record can't keep it faithfully", typ, f.Name, f.Type.Kind())
			}
		}
	}
	// hashSources names every field of the sources (a new field must go into the key)
	if n := reflect.TypeOf(botprofiles.CatalogSource{}).NumField(); n != 3 {
		t.Errorf("CatalogSource has %d fields: hashSources knows 3", n)
	}
	if n := reflect.TypeOf(botprofiles.CatalogEntry{}).NumField(); n != 4 {
		t.Errorf("CatalogEntry has %d fields: hashSources knows 4", n)
	}
	if n := reflect.TypeOf(snap.File{}).NumField(); n != 3 {
		t.Errorf("snap.File has %d fields: hashSources knows 3", n)
	}
	if n := reflect.TypeOf(skinc.Built{}).NumField(); n != 5 {
		t.Errorf("skinc.Built has %d fields: productsOf knows 5", n)
	}
	a := []botprofiles.CatalogSource{{Name: "a", Entries: []botprofiles.CatalogEntry{{Name: "n", Tags: []string{"x", "y"}}}}}
	b := []botprofiles.CatalogSource{{Name: "a", Entries: []botprofiles.CatalogEntry{{Name: "n", Tags: []string{"xy"}}}}}
	if hashSources(a) == hashSources(b) {
		t.Error("hashSources doesn't tell two tag lists apart")
	}
}
