package setup

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/mapmm"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/snap"
)

// The mods (M39, MOD2): every package of Setup.Mods checked (modc.ReadFolder) and compiled against the copy's own
// files into variant records beside classic (modc.BuildSet: Levels, Nouns, PlayerClasses, ClassAttributes, ghosts,
// hidden items, bundled maps), after the copy's maps and custom skins (a variant of a folder map's Level or of a
// package skin's Noun needs their builds). The records go into the copy's shared archive with the bot profiles,
// the maps' entries and the skins (stepBotProfiles: no archive slot), the extra files (MOD3's script package) into
// game\Data, and the copy's manifest game\DG_Mods.txt (modc.ManifestText) is removed first when the set changes
// and written last (stepModsSet, stepModsRecord), as the skins' record is. A mod that fails a rule or its build is
// left out with a SKIPPED line; without Setup.Mods the steps take every mod out again.

// modsBuild is the mods' build for one copy.
type modsBuild struct {
	built  []*modc.Built
	left   []modc.Left
	err    error // the copy's game files, never a package's
	old    []modc.Installed
	hadOld bool
	begun  bool
	kept   bool // taken from the build record (modsKept)
	folder int  // left's first entries are the mods folder's own (ReadFolder's errors): read again at every setup
	mark   int  // the setup's line count when stepModsSet ran: a FAILED line after it keeps the manifest out
	// dropped says why every mod was left out after the build began (MODFIX2 R4: the set's build failed as a whole, or
	// the shared archive refused the mods' records): the copy then holds no mod, and the launcher says so
	dropped string
}

// failed is why the copy's mods could not be built as a whole ("" when they could: a mod of its own may still be left
// out).
func (b *modsBuild) failed() string {
	if b.err != nil {
		return b.err.Error()
	}
	return b.dropped
}

// leaveAllOut takes every built mod out (MODFIX2 R4): each is left out with why, and the copy holds none.
func (b *modsBuild) leaveAllOut(why string) {
	for _, m := range b.built {
		b.left = append(b.left, modc.Left{ID: m.ID, Why: why})
	}
	b.built, b.dropped = nil, why
}

// records are the manifest's records of the built mods.
func (b *modsBuild) records() []modc.Installed {
	var out []modc.Installed
	for _, m := range b.built {
		out = append(out, m.Record())
	}
	return out
}

// describe is a set of records in a line: "tm_ranks (1a2b3c4d5e6f7a8b)" each, or "none".
func describeMods(recs []modc.Installed) string {
	if len(recs) == 0 {
		return "none"
	}
	var parts []string
	for _, r := range recs {
		parts = append(parts, fmt.Sprintf("%s (%s)", r.ID, r.Version[:min(16, len(r.Version))]))
	}
	return strings.Join(parts, ", ")
}

// modBuildSet makes the builds (MODGLUE: the whole build of every mod, modc.BuildMod); the build record's tests count
// its calls.
var modBuildSet = modc.BuildModSet

// customMods builds the setup's mods for a copy, once per copy (without Mods: none).
func (s *Setup) customMods(copy string) *modsBuild {
	if b, ok := s.modBuilds[copy]; ok {
		return b
	}
	b := &modsBuild{}
	if s.modBuilds == nil {
		s.modBuilds = map[string]*modsBuild{}
	}
	s.modBuilds[copy] = b
	if s.Mods == "" {
		return b
	}
	pkgs, errs := modc.ReadFolder(s.Mods)
	for _, err := range errs {
		l := modc.Left{Why: "left out: " + err.Error()}
		var cf *modc.CheckFailed
		if errors.As(err, &cf) { // MODFIX: a package that fails its check is that mod's (the launcher's row)
			l.ID = cf.Folder
		}
		b.left = append(b.left, l)
	}
	b.folder = len(b.left)
	pkgs = s.selectMods(pkgs) // MOD6: a player copy's switched-on mods (mods_select.go)
	if len(pkgs) == 0 {
		return b
	}
	g, err := s.modGame(copy)
	if err != nil {
		b.err = err
		return b
	}
	defer g.Close()
	key, sums := s.modsKey(copy, pkgs, g)
	if key != "" && s.modsRecorded(copy, key, b) {
		return b
	}
	if !s.Check {
		s.say("building %d mod(s) ...", len(pkgs))
	}
	var gs *modc.GameScripts
	for _, p := range pkgs {
		if modc.NeedsScripts(p.Mod) {
			if gs, err = s.modScripts(copy); err != nil {
				b.err = err
				return b
			}
			break
		}
	}
	built, left, err := modBuildSet(pkgs, g, gs)
	if err != nil { // MODFIX2 R4: the set's build failed as a whole: every mod is left out, the copy holds none
		why := "the mods could not be built: " + err.Error()
		for _, p := range pkgs {
			b.left = append(b.left, modc.Left{ID: p.Mod.ID, Why: why})
		}
		b.dropped = why
		return b
	}
	for _, l := range left {
		b.left = append(b.left, modc.Left{ID: l.ID, Why: l.Why})
	}
	b.built = built
	if key != "" {
		s.recordMods(copy, key, sums, b)
	}
	return b
}

// modLobbyMaps are the locale lines of the bundled maps of the mods the setup builds (MODMAPS: Setup.Mods, narrowed by
// ModSet), so the patched client names a mod's map in the custom lobby and the game browser as a folder map's
// (exepatch's maptable): each map that reads (mapc.ReadFolder; modc.Check runs the rest) and whose name no earlier line
// (taken: the folder maps') or earlier mod has, in the mods' id order. Text only: a mod whose build then fails keeps
// its lines, as a folder map left out of the launcher's set does; a mod switched off or removed loses them.
func (s *Setup) modLobbyMaps(taken []localepatch.Map) []localepatch.Map {
	if s.Mods == "" {
		return nil
	}
	seen := map[string]bool{}
	for _, m := range taken {
		seen[strings.ToLower(m.Name)] = true
	}
	pkgs, _ := modc.ReadFolder(s.Mods)
	var out []localepatch.Map
	for _, p := range s.selectMods(pkgs) {
		if p.Mod == nil || len(p.Mod.Bundled.Maps) == 0 {
			continue
		}
		ps, _ := mapc.ReadFolder(filepath.Join(p.Mod.Dir, modc.MapsDir))
		for _, mp := range ps {
			if seen[strings.ToLower(mp.Map.Name)] {
				continue
			}
			seen[strings.ToLower(mp.Map.Name)] = true
			out = append(out, localepatch.Map{Name: mp.Map.Name, Display: mp.Map.Display})
		}
	}
	return out
}

// modGame is what the mods' build reads of a copy: AssetData.snap (the build's own), the build's archives, the
// MM_Map_v3 archive the setup installs (the copy's when it is the reference archive, else built), every folder
// map's archive (the copy's when the map's record says it is current, else built; a map whose build fails is not
// offered to the mods: its own step says why) and the custom skins' build.
func (s *Setup) modGame(copy string) (*modc.Game, error) {
	data := filepath.Join(copy, "game", "Data")
	adPath := filepath.Join(data, "AssetData.snap")
	ad, err := os.ReadFile(adPath)
	if err != nil {
		return nil, fmt.Errorf("%s (the copy is incomplete)", s.show(adPath))
	}
	if digest(ad) != s.untouched("game/Data/AssetData.snap") {
		return nil, fmt.Errorf("%s is not the untouched build-854 file (docs/file_manifest.csv); delete %s and start "+
			"again (it is extracted anew)", s.show(adPath), copy)
	}
	var names []string
	for _, n := range s.shippedArchives() {
		if _, err := os.Stat(filepath.Join(data, n)); err == nil {
			names = append(names, n)
		}
	}
	d, err := depot.OpenArchives(data, names...)
	if err != nil {
		return nil, err
	}
	g := &modc.Game{AssetData: ad, Shipped: d}
	if s.untouched(mapmm.Sources[0]) != "" {
		have, err := os.ReadFile(filepath.Join(copy, filepath.FromSlash(mapmm.Rel)))
		if err == nil && s.Manifest == nil && digest(have) == mapmm.Game854SHA256 {
			g.MM = have
		} else if g.MM, err = s.buildMapMM(copy); err != nil {
			return nil, err
		}
	}
	fm := s.mapsRead()
	for i, p := range fm.pkgs {
		added := filepath.Join(data, p.Label.Archive)
		var arch []byte
		if _, ok := s.mapRecorded(copy, added, s.mapKey(p)); ok {
			arch, _ = os.ReadFile(added)
		}
		if arch == nil {
			if arch, err = s.buildFolderMap(copy, i); err != nil {
				continue
			}
		}
		g.Maps = append(g.Maps, modc.FolderMap{Map: p.Map, Archive: arch})
	}
	if s.Skins != "" {
		sb := s.customSkins(copy)
		if sb.err != nil {
			return nil, sb.err
		}
		if len(sb.built.Names) > 0 {
			src := sb.built.Source
			g.Skins = &src
		}
	}
	g.BuildMap = func(m *mapc.Map, others []mapc.Other) ([]byte, error) { return bundledMapBuild(s, copy, m, others) }
	// MODFIX2 R1: the shared archive's other sources, which the mods' asset ids must not take
	shared, err := s.sharedSources(copy, ad)
	if err != nil {
		return nil, err
	}
	g.Others = append([]botprofiles.CatalogSource{botprofiles.ProfileEntries()}, shared.srcs...)
	// MODFIX2-GO round 2 (F3): the files of the copy's other added archives on disk (the release's own zz_*.snap)
	if g.AddedFiles, err = s.addedArchiveFiles(copy); err != nil {
		return nil, err
	}
	return g, nil
}

// addedArchives are the copy's game\Data\*.snap files the build doesn't ship, but the shared archive and the archives
// modGame holds itself (MM_Map_v3's, the folder maps'): the release's own zz_*.snap (UI movies, icons, the role vim,
// the decoration), sorted by name. A step later in the same setup may still add one: the mods' build record keys on
// them (modsKey), so the next setup builds and checks again.
func (s *Setup) addedArchives(copy string) []string {
	skip := map[string]bool{strings.ToLower(path.Base(botprofiles.Rel)): true, strings.ToLower(path.Base(mapmm.Rel)): true}
	for _, n := range s.shippedArchives() {
		skip[strings.ToLower(n)] = true
	}
	for _, p := range s.mapsRead().pkgs {
		skip[strings.ToLower(p.Label.Archive)] = true
	}
	ents, err := os.ReadDir(filepath.Join(copy, "game", "Data"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.Type().IsRegular() && strings.EqualFold(filepath.Ext(e.Name()), ".snap") && !skip[strings.ToLower(e.Name())] {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// addedArchiveFiles are the path keys (modc.PathKey) of every file of addedArchives, each with its path and archive.
func (s *Setup) addedArchiveFiles(copy string) (map[uint32]string, error) {
	out := map[uint32]string{}
	for _, n := range s.addedArchives(copy) {
		b, err := os.ReadFile(filepath.Join(copy, "game", "Data", n))
		if err != nil {
			return nil, err
		}
		a, err := snap.Parse(b)
		if err != nil {
			continue // not an archive the game mounts either
		}
		for _, e := range a.Entries {
			if _, ok := out[modc.PathKey(e.Name)]; !ok {
				out[modc.PathKey(e.Name)] = e.Name + " (" + n + ")"
			}
		}
	}
	return out, nil
}

// bundledMapBuild builds a mod's bundled map for copy: the folder maps' builder (mapc.Build over the copy's own map
// inputs). A variable: the made-up copy's tests, which has no map inputs, put a stand-in there (MODMAPS).
var bundledMapBuild = func(s *Setup, copy string, m *mapc.Map, others []mapc.Other) ([]byte, error) {
	in, err := s.mapInputs(copy, nil)
	if err != nil {
		return nil, err
	}
	b, _, err := mapBuild(m, in, mapc.SharedMesh{}, others)
	return b, err
}

// serverDataRel is the game's scripts' package, which the ability scripts' build reads (modc.OpenGameScripts).
const serverDataRel = "game/Data/ServerData.package"

// modScripts are a copy's game scripts for the mods with an abilities block (modc.OpenGameScripts over the copy's
// ServerData.package, which must be the build's, and its AssetData.snap, which modGame checked).
func (s *Setup) modScripts(copy string) (*modc.GameScripts, error) {
	p := filepath.Join(copy, filepath.FromSlash(serverDataRel))
	sum, err := fileSum(p)
	if err != nil {
		return nil, fmt.Errorf("%s (the copy is incomplete)", s.show(p))
	}
	if sum != s.untouched(serverDataRel) {
		return nil, fmt.Errorf("%s is not the untouched build-854 file (docs/file_manifest.csv); delete %s and start "+
			"again (it is extracted anew)", s.show(p), copy)
	}
	gs, err := modc.OpenGameScripts(copy)
	if err != nil {
		return nil, fmt.Errorf("the game's scripts: %v", err)
	}
	return gs, nil
}

// modSources are the built mods' catalog sources for the shared archive.
func (b *modsBuild) sources() []botprofiles.CatalogSource {
	var out []botprofiles.CatalogSource
	for _, m := range b.built {
		out = append(out, m.Source)
	}
	return out
}

// stepModsSet starts a copy's mods (before its shared archive, which carries them): the build (customMods), a SKIPPED
// line per mod left out, and, when the set differs from the copy's manifest, the manifest removed first, so a setup
// that stops before the last mod step leaves a copy that claims no mods (stepModsRecord writes it again at the end).
// A build that fails (the copy's game files) fails the step and removes the manifest too.
func (s *Setup) stepModsSet(where, copy string) bool {
	step := where + " mods"
	b := s.customMods(copy)
	if !b.begun {
		b.begun = true
		old, had, err := modc.ReadInstalled(copy)
		if err != nil { // a broken manifest is no manifest (written anew); its extra files are found by name
			had = false
			s.say("note: %v", err)
		}
		b.old, b.hadOld = old, had
	}
	b.mark = len(s.lines)
	if b.err != nil {
		if !s.Check {
			modc.RemoveManifest(copy)
		}
		return s.report(Failed, step, b.err.Error())
	}
	for i, l := range b.left {
		name := l.ID
		if name == "" || i < b.folder {
			name = "the mods folder"
		}
		s.report(Skipped, step, name+": "+l.Why)
	}
	for _, m := range b.built { // MODGLUE: the warnings of a mod that went in (variant compiler's and scripts')
		for _, f := range m.Findings {
			if f.Severity != modc.Error {
				s.say("%s: %s", m.ID, f)
			}
		}
	}
	recs := b.records()
	line := fmt.Sprintf("%d mod(s): %s%s", len(recs), describeMods(recs), s.describeSelection())
	if !b.hadOld || bytes.Equal(modc.ManifestText(b.old), modc.ManifestText(recs)) {
		return s.report(OK, step, line)
	}
	if s.Check {
		return s.report(Stale, step, fmt.Sprintf("%s; the copy holds %s", line, describeMods(b.old)))
	}
	if err := modc.RemoveManifest(copy); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)",
			s.show(modc.ManifestPath(copy)), err))
	}
	b.mark = len(s.lines)
	return s.report(Done, step, fmt.Sprintf("%s (was: %s; the copy's manifest removed until the new set is in)", line,
		describeMods(b.old)))
}

// stepModsFiles puts the mods' extra files into a copy (game\Data\DG_Mod_<id>[-<part>].package) and takes out those
// of the copy's manifest before this setup that no built mod carries any more (a mod that left the folder): only
// paths under a mod's own prefix are ever written or removed.
func (s *Setup) stepModsFiles(where, copy string) bool {
	step := where + " mods' files"
	b := s.customMods(copy)
	if b.err != nil {
		return s.needs(step, "the mods' build")
	}
	want := map[string][]byte{}
	for _, m := range b.built {
		for _, x := range m.Extra {
			want[strings.ToLower(x.Rel)] = x.Data
		}
	}
	var gone []string
	for _, m := range b.old {
		for _, f := range m.Files {
			if _, ok := want[strings.ToLower(f.Rel)]; !ok {
				gone = append(gone, f.Rel)
			}
		}
	}
	// MODFIX2 R6: and every game\Data\DG_Mod_*.package the set doesn't own, found by name (a manifest that is missing,
	// broken or older than the file names none of them): the game would load it beside the set's
	leftovers := leftoverModFiles(copy, want)
	for _, rel := range leftovers {
		if !containsFold(gone, rel) {
			gone = append(gone, rel)
		}
	}
	// MODFIX2-GO round 2 (F2): the manifest goes before the first file it may name changes, so a step that fails
	// after this leaves a copy that claims no mod (stepModsRecord writes it again when every step went through)
	unclaim := func() error {
		if _, err := os.Stat(modc.ManifestPath(copy)); err != nil {
			return nil
		}
		return modc.RemoveManifest(copy)
	}
	changed := 0
	for _, m := range b.built {
		for _, x := range m.Extra {
			p := modc.ExtraPath(copy, x.Rel)
			if p == "" {
				return s.report(Failed, step, fmt.Sprintf("%s: not a mod's own path", x.Rel))
			}
			if have, err := os.ReadFile(p); err == nil && bytes.Equal(have, x.Data) {
				continue
			}
			if s.Check {
				return s.report(Stale, step, s.show(p)+": not the mod's")
			}
			if err := unclaim(); err != nil {
				return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)",
					s.show(modc.ManifestPath(copy)), err))
			}
			tmp := p + ".partial"
			err := modFileWrite(tmp, x.Data)
			if err == nil {
				err = os.Rename(tmp, p)
			}
			if err != nil {
				os.Remove(tmp)
				return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(p), err))
			}
			changed++
		}
	}
	removed := 0
	for _, rel := range gone {
		p := modc.ExtraPath(copy, rel)
		if p == "" && containsFold(leftovers, rel) { // a leftover's name need not be one a mod writes today
			p = filepath.Join(copy, filepath.FromSlash(rel))
		}
		if p == "" {
			continue
		}
		if _, err := os.Stat(p); err != nil {
			continue
		}
		if s.Check {
			return s.report(Stale, step, s.show(p)+": a mod's file the set no longer has")
		}
		if err := unclaim(); err != nil {
			return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)",
				s.show(modc.ManifestPath(copy)), err))
		}
		if err := os.Remove(p); err != nil {
			return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(p), err))
		}
		removed++
	}
	line := fmt.Sprintf("%d extra file(s) of %d mod(s)", len(want), len(b.built))
	if changed+removed == 0 {
		return s.report(OK, step, line)
	}
	return s.report(Done, step, fmt.Sprintf("%s (%d written, %d removed)", line, changed, removed))
}

// modFileWrite writes a mod's file (a variable: the consistency test makes it fail).
var modFileWrite = func(name string, data []byte) error { return os.WriteFile(name, data, 0o644) }

// modsManifestWrite writes a copy's manifest (a variable: the consistency test makes it fail).
var modsManifestWrite = modc.WriteManifest

// leftoverModFiles are the copy's game\Data\DG_Mod_*.package files (any case; regular files only) that want (the set's
// extra files by lower-cased path) doesn't hold, as paths like the manifest's (game/Data/<name>), sorted.
func leftoverModFiles(copy string, want map[string][]byte) []string {
	ents, err := os.ReadDir(filepath.Join(copy, "game", "Data"))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		low := strings.ToLower(e.Name())
		if !e.Type().IsRegular() || !strings.HasPrefix(low, strings.ToLower(modc.ScriptPackagePrefix)) ||
			!strings.HasSuffix(low, modc.ScriptPackageSuffix) {
			continue
		}
		rel := "game/Data/" + e.Name()
		if _, ok := want[strings.ToLower(rel)]; !ok {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

// stepModsRecord ends a copy's mods: its manifest (modc.ManifestText: an empty set writes none, so a copy without
// mods has no manifest), written when every step since stepModsSet went through, so it names exactly what the copy
// holds.
func (s *Setup) stepModsRecord(where, copy string) bool {
	step := where + " mods manifest"
	b := s.customMods(copy)
	if b.err != nil {
		return s.needs(step, "the mods' build")
	}
	if b.begun {
		for _, l := range s.lines[b.mark:] {
			if l.Status == Failed {
				return s.needs(step, l.Step)
			}
		}
	}
	p := modc.ManifestPath(copy)
	recs := b.records()
	have, err := os.ReadFile(p)
	if len(recs) == 0 {
		if err != nil {
			return s.report(OK, step, s.show(p)+": not there (no mods)")
		}
		if s.Check {
			return s.report(Stale, step, s.show(p)+": there with no mods")
		}
		if err := modc.RemoveManifest(copy); err != nil {
			return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(p), err))
		}
		return s.report(Done, step, s.show(p)+": removed (no mods)")
	}
	want := modc.ManifestText(recs, modc.ManifestComment...)
	line := fmt.Sprintf("%s: %d mod(s)", s.show(p), len(recs))
	if err == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line)
	}
	if s.Check {
		if err != nil {
			return s.report(Missing, step, s.show(p))
		}
		return s.report(Stale, step, s.show(p)+": another set")
	}
	if err := modsManifestWrite(copy, recs); err != nil {
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(p), err))
	}
	return s.report(Done, step, line)
}

// InstalledMods are the mods this setup built into a copy (its manifest's records; none without mods or before the
// copy's steps ran).
func (s *Setup) InstalledMods(copy string) []modc.Installed {
	if b, ok := s.modBuilds[copy]; ok && b.err == nil {
		return b.records()
	}
	return nil
}

// ---------------------------------------------------------------- the build record

// modsKept is a kept build: the built mods and those left out.
type modsKept struct {
	Built []*modc.Built
	Left  []modc.Left
}

// modsKey is the key of a copy's mods' build in the record ("" without the record): the compiler (this program and
// modc.CompilerVersion); every package folder's content (sums: by folder, for recordMods); AssetData.snap, the
// shipped archives and ServerData.package by the manifest's SHA-256 (the build reads Level files from some archives
// and the scripts from ServerData.package: the kept build's Reads, checked again before it is used); the MM_Map_v3
// archive; every folder map's archive and the custom skins' build (the installed maps and skins).
func (s *Setup) modsKey(copy string, pkgs []modc.Package, g *modc.Game) (key string, sums map[string]string) {
	if !s.cacheOn() {
		return "", nil
	}
	k := newKey("mods", buildID(), modc.CompilerVersion)
	sums = map[string]string{}
	k.num(len(pkgs))
	for _, p := range pkgs {
		sum, err := hashDir(p.Dir)
		if err != nil {
			return "", nil
		}
		sums[p.Dir] = sum
		k.str(p.Dir, sum)
	}
	names := s.shippedArchives()
	k.num(len(names))
	for _, n := range names {
		k.str(n, s.untouched(path.Join("game/Data", n)))
	}
	k.str(s.untouched("game/Data/AssetData.snap"), s.untouched(serverDataRel), digest(g.MM))
	k.num(len(g.Maps))
	for _, m := range g.Maps {
		k.str(m.Map.Name, digest(m.Archive))
	}
	if g.Skins != nil {
		hashSource(k, *g.Skins)
	} else {
		k.str("no skins")
	}
	added := s.addedArchives(copy) // MODFIX2-GO round 2 (F3): the files a mod's paths are compared with
	k.num(len(added))
	for _, n := range added {
		sum, _ := fileSum(filepath.Join(copy, "game", "Data", n))
		k.str(n, sum)
	}
	return k.sum(), sums
}

// shippedArchives are the build's game\Data\*.snap file names as the manifest spells them, sorted.
func (s *Setup) shippedArchives() []string {
	var out []string
	for _, f := range s.manifest().Files() {
		rel := f.CopyPath()
		if path.Dir(rel) == "game/Data" && strings.EqualFold(path.Ext(rel), ".snap") {
			out = append(out, path.Base(rel))
		}
	}
	sort.Strings(out)
	return out
}

// modsFile is where the record keeps a build's result.
func (s *Setup) modsFile(copy, key string) string {
	name := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s.show(copy))
	return filepath.Join(s.Root, BuildCacheDir, "mods-"+name+"-"+key[:16]+".bin")
}

func encodeModsKept(k modsKept) ([]byte, error) {
	var buf bytes.Buffer
	z, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil, err
	}
	if err := gob.NewEncoder(z).Encode(k); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func decodeModsKept(raw []byte) (modsKept, error) {
	var k modsKept
	z, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return k, err
	}
	if err := gob.NewDecoder(z).Decode(&k); err != nil {
		return k, err
	}
	return k, z.Close()
}

// modsRecorded fills b from the kept result of a build with key: the record has the key, the archives that build
// read are still the build's own, and the kept file has the recorded SHA-256 and reads back.
func (s *Setup) modsRecorded(copy, key string, b *modsBuild) bool {
	e, ok := s.cacheGet(s.cacheName("mods", copy), key)
	if !ok || !isSum(e.Out) {
		return false
	}
	for _, rel := range append([]string{"game/Data/AssetData.snap"}, e.Reads...) {
		if !s.inputOK(copy, rel) {
			return false
		}
	}
	raw, err := os.ReadFile(s.modsFile(copy, key))
	if err != nil || digest(raw) != e.Out {
		return false
	}
	k, err := decodeModsKept(raw)
	if err != nil {
		return false
	}
	b.built, b.left, b.kept = k.Built, append(b.left, k.Left...), true
	return true
}

// recordMods keeps a build's result under key, unless a package folder changed during the build or the result
// doesn't read back as it was written.
func (s *Setup) recordMods(copy, key string, sums map[string]string, b *modsBuild) {
	for d, before := range sums {
		if now, err := hashDir(d); err != nil || now != before {
			return
		}
	}
	k := modsKept{Built: b.built}
	for _, l := range b.left[b.folder:] { // the folder's own errors are read again at every setup
		k.Left = append(k.Left, l)
	}
	raw, err := encodeModsKept(k)
	if err != nil {
		return
	}
	back, err := decodeModsKept(raw)
	if err != nil {
		return
	}
	if again, err := encodeModsKept(back); err != nil || !bytes.Equal(again, raw) {
		return
	}
	var reads []string
	for _, m := range b.built {
		for _, r := range m.Reads {
			rel := "game/Data/" + r
			if !strings.EqualFold(r, "AssetData.snap") && !containsFold(reads, rel) {
				reads = append(reads, rel)
			}
		}
	}
	sort.Strings(reads)
	p := s.modsFile(copy, key)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	tmp := p + ".partial"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return
	}
	name := s.cacheName("mods", copy)
	s.cachePut(name, cacheEntry{Key: key, Out: digest(raw), Reads: reads})
	named := map[string]bool{}
	for _, e := range s.cache.entries[name] {
		if isSum(e.Key) {
			named[strings.ToLower(s.modsFile(copy, e.Key))] = true
		}
	}
	all, _ := filepath.Glob(strings.TrimSuffix(s.modsFile(copy, strings.Repeat("0", 16)), strings.Repeat("0", 16)+".bin") + "*.bin")
	for _, f := range all {
		if !named[strings.ToLower(f)] {
			os.Remove(f)
		}
	}
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
