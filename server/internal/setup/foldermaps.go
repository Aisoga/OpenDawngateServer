package setup

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/moviepatch"
)

// folderMaps is what the setup read from its maps folder (Setup.Maps), once: the packages that pass every rule check,
// the problems of those left out, and the archives built so far (a second copy reuses the first one's bytes; the
// inputs are the build's either way).
type folderMaps struct {
	pkgs   []mapc.Package
	errs   []error
	any    bool // the folder holds a package (a sub-folder with map.json), whether it passes or not
	built  map[string][]byte
	loaded bool
	// left are the packages left out by a rule check, by map name (lower case): why (MapLine)
	left map[string]string

	// Setup.MapSet (mapset.go): off are the packages that pass but the set leaves out, absent the set's names the
	// folder has no package for, read every package that read (an archive of any of them is the setup's own)
	off, read []mapc.Package
	absent    []string

	// the build record (buildcache.go): each package folder's content as it was before it was read (by folder), and
	// the copy's archives a map's build read besides mapc.Sources (by map name)
	sums  map[string]string
	reads map[string][]string
}

// The compiler's two slow calls; the build record's tests count them.
var (
	mapCheck = mapc.Check
	mapBuild = mapc.Build
)

// mapsRead reads Setup.Maps: the packages (mapc.ReadFolder), each checked with every rule (mapc.Check) against the
// others, so a package that can't be built is left out of the archives, the catalog, the dialog and the lobby line.
func (s *Setup) mapsRead() *folderMaps {
	if s.maps.loaded {
		return &s.maps
	}
	s.maps.loaded = true
	s.maps.built = map[string][]byte{}
	s.maps.left = map[string]string{}
	s.maps.reads = map[string][]string{}
	s.maps.sums = s.mapFolderSums() // before the packages are read: what the record's keys stand for
	pkgs, errs := mapc.ReadFolder(s.Maps)
	s.maps.read = pkgs
	s.maps.any = len(pkgs)+len(errs) > 0
	s.maps.errs = errs
	for i, p := range pkgs {
		if ok, first := s.checkFolderMap(pkgs, i); !ok {
			s.maps.errs = append(s.maps.errs, fmt.Errorf("map %s (%s) fails a rule check: %s (mapc check)", p.Map.Name,
				p.Dir, first))
			continue
		}
		s.maps.pkgs = append(s.maps.pkgs, p)
	}
	s.maps.pkgs = s.mapIDCheck(s.maps.pkgs)
	for _, err := range s.maps.errs { // each names its package first: "map <name>: ..." or "map <name> (<dir>)..."
		if name, ok := strings.CutPrefix(err.Error(), "map "); ok {
			if i := strings.IndexAny(name, " :"); i > 0 {
				s.maps.left[strings.ToLower(name[:i])] = "left out: " + err.Error()
			}
		}
	}
	if s.MapSet == nil && s.KeepContent {
		s.MapSet = s.keptMapSet(pkgs)
	}
	s.maps.applySet(s.MapSet) // the launcher's set: only its maps are installed (nil: every package)
	return &s.maps
}

// mapIDCheck keeps the packages whose catalog entries have asset ids of their own (MODFIX2-GO round 2, F1): the
// client finds a record by FNV-1 of its name (content.AssetID), so an entry with the id of a record of the game
// (botprofiles.ShippedIDs), of the release's own entries (botprofiles.FixedSources) or of an earlier map's entry
// would make the shared archive's catalog refuse the copy's set (MergeCatalog) or, merged, stand for another record.
// A map that clashes is left out like one that fails its check, with the reason (in the packages' order: the later
// map loses).
func (s *Setup) mapIDCheck(pkgs []mapc.Package) []mapc.Package {
	before, err := botprofiles.FixedSources()
	if err != nil {
		return pkgs // this code's fault: MergeCatalog's own check stays
	}
	var out []mapc.Package
	for _, p := range pkgs {
		src := mapc.Catalog(p.Map)
		if cs := botprofiles.ClashesOf(botprofiles.ShippedIDs(), before, src); len(cs) > 0 {
			s.maps.errs = append(s.maps.errs, fmt.Errorf("map %s (%s): %s (rename the map)", p.Map.Name, p.Dir, cs[0]))
			continue
		}
		before = append(before, src)
		out = append(out, p)
	}
	return out
}

// mapFolderSums are the maps folder's package folders with their content (hashDir), read before the packages are:
// a build's record is written only when the folder is still the same after the build. None without the record.
func (s *Setup) mapFolderSums() map[string]string {
	out := map[string]string{}
	if !s.cacheOn() || s.Maps == "" {
		return out
	}
	ents, err := os.ReadDir(s.Maps)
	if err != nil {
		return out
	}
	for _, e := range ents {
		sub := filepath.Join(s.Maps, e.Name())
		if !e.IsDir() || !isFile(filepath.Join(sub, mapc.FileName)) {
			continue
		}
		if sum, err := hashDir(sub); err == nil {
			out[sub] = sum
		}
	}
	return out
}

// checkFolderMap is package i's rule check against the others (mapc.Check): whether it passes, else its first error.
// The record keeps the verdict for the package's content and the others' names and tags (the uniqueness rules), so an
// unchanged folder isn't checked again at every setup.
func (s *Setup) checkFolderMap(pkgs []mapc.Package, i int) (ok bool, first string) {
	p := pkgs[i]
	others := mapc.Others(pkgs, i)
	name, key := s.cacheName("map check", p.Dir), ""
	if sum := s.maps.sums[p.Dir]; sum != "" {
		k := newKey("map check", buildID(), sum)
		k.num(len(others))
		for _, o := range others {
			k.str(o.Name, o.Tag)
		}
		key = k.sum()
		if e, hit := s.cacheGet(name, key); hit {
			return e.Note == "", e.Note
		}
	}
	r, _ := mapCheck(p.Map, others)
	if !r.OK {
		first = "a rule fails"
		for _, f := range r.Findings {
			if f.Severity == mapc.Error {
				first = f.Rule + ": " + f.Message
				break
			}
		}
	}
	if key != "" && s.folderUnchanged(p.Dir) {
		s.cachePut(name, cacheEntry{Key: key, Out: "checked", Note: first})
	}
	return r.OK, first
}

// folderUnchanged says whether a package folder still has the content it had before the packages were read.
func (s *Setup) folderUnchanged(dir string) bool {
	before := s.maps.sums[dir]
	if before == "" {
		return false
	}
	now, err := hashDir(dir)
	return err == nil && now == before
}

// FolderMaps are the maps folder's packages the setup installs (Setup.Maps; none without one).
func (s *Setup) FolderMaps() []mapc.Package { return s.mapsRead().pkgs }

// mapCatalogs are the catalog entries the maps folder's maps add to the copy's one catalog (zz_BotProfiles.snap).
func (s *Setup) mapCatalogs() []botprofiles.CatalogSource {
	var out []botprofiles.CatalogSource
	for _, p := range s.mapsRead().pkgs {
		out = append(out, mapc.Catalog(p.Map))
	}
	return out
}

// DialogMaps are the create dialog's entries for the maps folder's maps (listed when their archive is in the copy,
// moviepatch.CopyMaps).
func DialogMaps(pkgs []mapc.Package) []moviepatch.Map {
	var out []moviepatch.Map
	for _, p := range pkgs {
		out = append(out, moviepatch.Map{Tag: p.Label.Tag, Archive: p.Label.Archive, Label: p.Label.Display})
	}
	return out
}

// lobbyMap is the custom lobby's map line for a copy set up with the maps folder: with a package in it the copy has
// more maps than MM_Map_v3, and the line names none (localepatch.LobbyMapAny); the developers' Python setup decides
// the same way (a sub-folder with map.json, valid or not).
func (s *Setup) lobbyMap() string {
	if s.mapsRead().any {
		return localepatch.LobbyMapAny
	}
	return ""
}

// lobbyMaps are the maps folder's installed maps for the copy's locale package: each gets its line in
// FE_CustomGameLobby, by which the patched client names it in the custom lobby and the game browser (exepatch's
// maptable). The developers' Python setup takes every package whose map.json reads (patch_locale.py's folder_maps), so
// only a package that fails a rule differs (a line nobody asks for). A map the launcher's set leaves out (MapSet) keeps
// its line: the game browser still names the map of a game the player can't join (text only, no files). The maps of
// the mods the setup builds follow (MODMAPS, modLobbyMaps).
func (s *Setup) lobbyMaps() []localepatch.Map {
	var out []localepatch.Map
	fm := s.mapsRead()
	for _, p := range fm.passing() {
		out = append(out, localepatch.Map{Name: p.Map.Name, Display: p.Map.Display})
	}
	return append(out, s.modLobbyMaps(out)...) // MODMAPS: the mods' own maps after them (mods.go)
}

// stepFolderMaps installs the archive game\Data\zz_<name>.snap of every map in the maps folder (Setup.Maps): the map's
// level files and assets compiled from the package and the copy's own game files (mapc.Build), which must be the
// build's. Every player copy and the match-host copy get them, as MM_Map_v3's: a server whose --maps names the same
// folder may host them. Current means byte for byte what mapc builds now (a build takes about a second). A package
// left out (it doesn't read or fails a rule) gets a SKIPPED line saying why.
func (s *Setup) stepFolderMaps(where, copy string) {
	fm := s.mapsRead()
	for _, err := range fm.errs {
		s.report(Skipped, where+" maps", "left out: "+err.Error())
	}
	if s.MapSet != nil { // the launcher's set: its maps built, the others' archives removed, a record (mapset.go)
		s.stepMapSet(where, copy)
		return
	}
	for i, p := range fm.pkgs {
		s.stepFolderMap(fmt.Sprintf("%s %s", where, p.Map.Name), copy, i)
	}
}

func (s *Setup) stepFolderMap(step, copy string, i int) bool {
	p := s.maps.pkgs[i]
	added := filepath.Join(copy, "game", "Data", p.Label.Archive)
	for _, rel := range mapc.Sources {
		if s.untouched(rel) == "" {
			return s.report(Skipped, step, "this build has no "+rel)
		}
	}
	lineOf := func(sum string) string {
		return fmt.Sprintf("%s: the map %s, %q (~#%s) from %s (%s)", s.show(added), p.Map.Name, p.Label.Display,
			p.Label.Tag, s.show(p.Dir), sum[:16])
	}
	key := s.mapKey(p)
	if sum, ok := s.mapRecorded(copy, added, key); ok { // built from the same inputs before, and still in the copy
		return s.report(OK, step, lineOf(sum))
	}
	if _, built := s.maps.built[p.Map.Name]; !built && !s.Check { // seconds: say what the wait is for
		s.say("building the map %s ...", p.Map.Name)
	}
	want, err := s.buildFolderMap(copy, i)
	if err != nil {
		if s.Check {
			return s.report(Missing, step, err.Error())
		}
		if s.SkipFailedMaps { // the map editor: the copy goes on without it (an archive built before stays)
			return s.report(Skipped, step, "left out: its build fails: "+err.Error())
		}
		return s.report(Failed, step, err.Error())
	}
	line := lineOf(digest(want))
	have, haveErr := os.ReadFile(added)
	if haveErr == nil && bytes.Equal(have, want) {
		s.recordMap(added, key, p, want)
		return s.report(OK, step, line)
	}
	if s.Check {
		return s.mapMMStale(step, added, haveErr)
	}
	tmp := added + ".partial"
	err = os.WriteFile(tmp, want, 0o644)
	if err == nil {
		err = os.Rename(tmp, added)
	}
	if err != nil {
		os.Remove(tmp)
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(added), err))
	}
	why := "an older one"
	if haveErr != nil {
		why = "not there"
	}
	s.recordMap(added, key, p, want)
	return s.report(Done, step, fmt.Sprintf("%s (was: %s)", line, why))
}

// mapKey is the key of a map's build in the record: the compiler, the package's content and the game files every
// build reads (mapc.Sources, by the manifest's SHA-256: a build takes no others). "" without the record. The other
// maps aren't in it: a build takes only their names and tags, for the uniqueness rules every package in the folder
// has passed already (ReadFolder, checkFolderMap).
func (s *Setup) mapKey(p mapc.Package) string {
	sum := s.maps.sums[p.Dir]
	if sum == "" || !s.cacheOn() {
		return ""
	}
	k := newKey("map", buildID(), sum)
	for _, rel := range mapc.Sources {
		k.str(rel, s.untouched(rel))
	}
	return k.sum()
}

// mapRecorded says whether the archive at added is the one a build with key gave: the record has the key, the copy's
// files that build read are still the build's own, and the archive has the recorded SHA-256 (which it returns).
func (s *Setup) mapRecorded(copy, added, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	e, ok := s.cacheGet(s.cacheName("map", added), key)
	if !ok || !isSum(e.Out) {
		return "", false
	}
	for _, rel := range append(append([]string{}, mapc.Sources...), e.Reads...) {
		if !s.inputOK(copy, rel) {
			return "", false
		}
	}
	if sum, err := fileSum(added); err != nil || sum != e.Out {
		return "", false
	}
	return e.Out, true
}

// recordMap records a map's build once its archive is in the copy, unless the package's folder changed meanwhile.
func (s *Setup) recordMap(added, key string, p mapc.Package, built []byte) {
	if key == "" || !s.folderUnchanged(p.Dir) {
		return
	}
	s.cachePut(s.cacheName("map", added), cacheEntry{Key: key, Out: digest(built), Reads: s.maps.reads[p.Map.Name]})
}

// MapLine is the line this setup reported for the maps folder's map name in one copy (where: "client" or "host", as
// stepFolderMaps names its steps): its archive's step, or the SKIPPED line of a package a rule check left out; false
// when the setup said nothing about it (no such package, or the copy's steps didn't run).
func (s *Setup) MapLine(where, name string) (Line, bool) {
	step := where + " " + name
	for i := len(s.lines) - 1; i >= 0; i-- {
		if strings.EqualFold(s.lines[i].Step, step) {
			return s.lines[i], true
		}
	}
	if why, ok := s.maps.left[strings.ToLower(name)]; ok {
		for _, l := range s.lines {
			if l.Step == where+" maps" && l.Detail == why {
				return Line{Skipped, step, why}, true
			}
		}
	}
	return Line{}, false
}

// buildFolderMap reads the copy's inputs (each checked against the manifest) and builds package i's archive.
func (s *Setup) buildFolderMap(copy string, i int) ([]byte, error) {
	p := s.maps.pkgs[i]
	if b, ok := s.maps.built[p.Map.Name]; ok {
		return b, nil
	}
	in, err := s.mapInputs(copy, func(rel string) {
		if !slices.Contains(s.maps.reads[p.Map.Name], rel) { // the record's check reads it again
			s.maps.reads[p.Map.Name] = append(s.maps.reads[p.Map.Name], rel)
		}
	})
	if err != nil {
		return nil, err
	}
	b, _, err := mapBuild(p.Map, in, mapc.SharedMesh{}, mapc.Others(s.maps.pkgs, i))
	if err != nil {
		return nil, err
	}
	s.maps.built[p.Map.Name] = b
	return b, nil
}

// mapInputs are a map build's inputs from the copy (mapc.Sources, each the build's own file), with an Archive reader
// for the shipped textures a baked ground names, checked like the inputs; read (optional) is told each archive it
// reads that way.
func (s *Setup) mapInputs(copy string, read func(rel string)) (mapc.Inputs, error) {
	var bs [][]byte
	for _, rel := range mapc.Sources {
		path := filepath.Join(copy, filepath.FromSlash(rel))
		b, err := os.ReadFile(path)
		if err != nil {
			return mapc.Inputs{}, fmt.Errorf("%s (the copy is incomplete)", s.show(path))
		}
		if digest(b) != s.untouched(rel) {
			return mapc.Inputs{}, fmt.Errorf("%s is not the untouched file of the build (docs/file_manifest.csv); delete %s "+
				"and start again (it is extracted anew)", s.show(path), copy)
		}
		bs = append(bs, b)
	}
	in := mapc.Inputs{SMMap: bs[0], Anshavar3: bs[1], Anshavar4: bs[2], AssetData: bs[3]}
	// a baked ground may name a shipped texture of another archive: read it, checked like the inputs
	in.Archive = func(name string) ([]byte, error) {
		rel := "game/Data/" + name
		if s.untouched(rel) == "" {
			return nil, fmt.Errorf("this build has no %s", rel)
		}
		path := filepath.Join(copy, filepath.FromSlash(rel))
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%s (the copy is incomplete)", s.show(path))
		}
		if digest(b) != s.untouched(rel) {
			return nil, fmt.Errorf("%s is not the untouched file of the build (docs/file_manifest.csv)", s.show(path))
		}
		if read != nil {
			read(rel)
		}
		return b, nil
	}
	return in, nil
}

// MapSteps runs the steps of the maps on one copy (the developers' setups call it through server/tools/mapsetup): the
// MM_Map_v3 archive, the maps folder's archives, the bot profiles with the maps' catalog entries and, for a player
// copy (client), the create dialog's map list; with Skins and Mods also the skins' and the mods' steps (without them
// those steps take the skins and mods out again). nil when everything is current or was written, ErrIncomplete
// otherwise (Bad says why).
func (s *Setup) MapSteps(copy string, client bool) error {
	where := "host"
	if client {
		where = "client"
	}
	s.stepMapMM(where+" MM_Map_v3", copy)
	s.stepFolderMaps(where, copy)
	s.stepSkinsSet(where, copy) // SKINDIST2: the set, the record removed first when it changes
	s.stepModsSet(where, copy)  // MOD2: the mods after the maps and skins, the manifest removed first when it changes
	s.stepBotProfiles(where+" bots", copy)
	if client {
		s.stepMatchOptions("bot check box", copy)
		s.stepPlayerSkins(where, copy) // the names, effects, portrait cache, record
	} else {
		s.stepSkinsFallback(where, copy) // SKINFALL1: a host copy's fallback table, before the record
		s.stepSkinsRecord(where, copy)
	}
	s.stepModsFiles(where, copy)
	s.stepModsRecord(where, copy) // the manifest, last
	return s.result()
}
