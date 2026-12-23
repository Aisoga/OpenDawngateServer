package setup

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/bufficons"
	"dawngate/server/internal/setup/halloween"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/mapmm"
)

// The launcher's map set (M38): a copy holds only the maps a server offers that the player switched on, so the setup
// builds the set's packages of the maps folder (Setup.MapSet) and removes the archive of every map outside it that the
// setup itself put there. Without a set (nil) every package is built and nothing is removed, as before.
//
// What the setup removes is only ever its own: an archive zz_<name>.snap in game\Data that the copy's record of its
// maps (MapsRecordRel, written last, removed first, as the skins' record) names or that a package of the maps folder
// builds, and that is neither a file of the game's build (the manifest) nor one of the release's own archives
// (releaseArchives). A package folder in the maps folder is never touched.
//
// The game mounts every game\Data\*.snap at its start into a pool of 128 slots (ArchiveSlots), and an archive past the
// last slot is dropped without a word (Package_MountSnap 0x00AE2A00 returns 0); two more archives are mounted later
// from the user data folder (portraits.snap after a portrait bake, the lore's dl.1.snap after the login). So a set
// that would leave fewer than FreeArchiveSlots free is refused before anything is built or removed.

// MapSelection is the maps of the maps folder a copy holds: the launcher's choice for one server.
type MapSelection struct {
	Names  []string // the maps (map.json's name, in any case) to install; empty: none of the folder's maps
	Server string   // whose set it is, for the lines ("": not named)
}

const (
	// MapsRecordRel is a copy's record of the folder maps its setup installed with a set (relative to the copy).
	MapsRecordRel = "game/DG_CustomMaps.txt"
	// ArchiveSlots is the game's pool of mounted archives (PackageDepot's slot pool, size 0x0145779C = 128).
	ArchiveSlots = 128
	// FreeArchiveSlots stay free for the archives the game mounts later from the user data folder.
	FreeArchiveSlots = 2
)

// releaseArchives are the archives this release's setup and Start-Client add to a player copy's game\Data (each one
// slot, counted even before the step that writes it has run, so a new copy counts as a set-up one; zz_ServerList and
// zz_ServerPicker only in picker mode, counted always). A record never makes the setup remove one of them.
var releaseArchives = []string{
	"zz_AfterActionReview.snap", "zz_Chat.snap", "zz_CollectionItems.snap", "zz_ItemShop.snap", "zz_Loadouts.snap",
	"zz_MatchOptions.snap", "zz_MatchType.snap", "zz_Options.snap", "zz_PVPLobby.snap", "zz_PauseLine.snap",
	"zz_RoleVim.snap", "zz_ServerList.snap", "zz_ServerPicker.snap", botprofiles.File, bufficons.SnapFile, halloween.File, mapmm.File,
}

// ownArchiveRE is the form of an archive mapc builds (mapc.File: zz_<name>.snap, a name of A-Z, a-z, 0-9 and _).
var ownArchiveRE = regexp.MustCompile(`\A[zZ][zZ]_[A-Za-z0-9_]+\.snap\z`)

// RecordedMap is one map of a copy's maps record: its name and archive.
type RecordedMap struct {
	Name, Archive string
}

// MapsRecord is a copy's record of the folder maps its setup installed with a set, and whose set it was.
type MapsRecord struct {
	Server string
	Maps   []RecordedMap
}

// mapsRecordComment are the record's comment lines.
var mapsRecordComment = []string{
	"The maps of the maps folder that the setup installed into this game copy for the launcher's choice.",
	"Written by the setup after every map of the set is in; removed first when the set changes.",
}

// Text is the record as a file.
func (r MapsRecord) Text() []byte {
	var b bytes.Buffer
	for _, c := range mapsRecordComment {
		b.WriteString("# " + c + "\n")
	}
	b.WriteString("format 1\n")
	if r.Server != "" {
		b.WriteString("server " + r.Server + "\n")
	}
	for _, m := range r.Maps {
		b.WriteString("map " + m.Name + " " + m.Archive + "\n")
	}
	return b.Bytes()
}

// ParseMapsRecord reads a record: "format 1" first (after comments and empty lines), at most one "server" line, then
// "map <name> <archive>" lines (a map name of mapc's syntax, an archive of mapc's form, each once). Anything else is
// an error: a record that doesn't read is no record.
func ParseMapsRecord(b []byte) (MapsRecord, error) {
	var r MapsRecord
	if len(b) > 64<<10 {
		return r, errors.New("larger than 64 KB")
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	format, seen := false, map[string]bool{}
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch {
		case !format:
			if line != "format 1" {
				return r, fmt.Errorf("line %d: format 1 expected first, not %q", n, line)
			}
			format = true
		case key == "server" && r.Server == "" && val != "":
			r.Server = val
		case key == "map":
			name, arch, ok := strings.Cut(val, " ")
			if !ok || !mapNameRE.MatchString(name) || !ownArchiveRE.MatchString(arch) || seen[strings.ToLower(arch)] {
				return r, fmt.Errorf("line %d: not a map line (map <name> <zz_name.snap>, each once): %q", n, val)
			}
			seen[strings.ToLower(arch)] = true
			r.Maps = append(r.Maps, RecordedMap{Name: name, Archive: arch})
		default:
			return r, fmt.Errorf("line %d: unknown line %q", n, line)
		}
	}
	if !format {
		return r, errors.New("no format line")
	}
	return r, sc.Err()
}

var mapNameRE = regexp.MustCompile(`\A[A-Za-z0-9_]{1,64}\z`)

// MapsRecordPath is a copy's maps record (copy: the folder with game\).
func MapsRecordPath(copy string) string {
	return filepath.Join(copy, filepath.FromSlash(MapsRecordRel))
}

// ReadMapsRecord reads a copy's maps record: ok false when there is none (a copy never set up with a set, or one
// whose set's setup stopped half-way); a record that doesn't read is the error.
func ReadMapsRecord(copy string) (MapsRecord, bool, error) {
	f, err := os.Open(MapsRecordPath(copy))
	if errors.Is(err, os.ErrNotExist) {
		return MapsRecord{}, false, nil
	}
	if err != nil {
		return MapsRecord{}, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10+1))
	if err != nil {
		return MapsRecord{}, false, err
	}
	r, err := ParseMapsRecord(b)
	if err != nil {
		return MapsRecord{}, false, fmt.Errorf("%s: %w", MapsRecordPath(copy), err)
	}
	return r, true, nil
}

// removeMapsRecord removes a copy's maps record (none there is fine).
func removeMapsRecord(copy string) error {
	err := os.Remove(MapsRecordPath(copy))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// applySet splits the packages that pass by the set (nil: all stay): pkgs keeps the set's, off gets the others,
// absent the set's names the folder has no package of (a package a rule check left out has its SKIPPED line already).
func (fm *folderMaps) applySet(set *MapSelection) {
	if set == nil {
		return
	}
	want := map[string]bool{}
	for _, n := range set.Names {
		want[strings.ToLower(n)] = true
	}
	have := map[string]bool{}
	for _, p := range fm.read {
		have[strings.ToLower(p.Map.Name)] = true
	}
	for n := range fm.left {
		have[n] = true
	}
	var in, off []mapc.Package
	for _, p := range fm.pkgs {
		if want[strings.ToLower(p.Map.Name)] {
			in = append(in, p)
		} else {
			off = append(off, p)
		}
	}
	fm.pkgs, fm.off = in, off
	for _, n := range set.Names {
		if l := strings.ToLower(n); !have[l] {
			have[l] = true // once
			fm.absent = append(fm.absent, n)
		}
	}
}

// keptMapSet is Setup.KeepContent's set: the maps of the player copy's maps record, under its server; without a
// record (a copy no Play has set up yet, or one whose last setup stopped half-way) the folder's maps (read) whose
// archive is in the copy. So the setup repairs what the copy holds and neither adds nor removes a map.
func (s *Setup) keptMapSet(read []mapc.Package) *MapSelection {
	copy := s.ClientCopy()
	set := &MapSelection{Names: []string{}}
	if rec, ok, err := ReadMapsRecord(copy); err == nil && ok {
		set.Server = rec.Server
		for _, m := range rec.Maps {
			set.Names = append(set.Names, m.Name)
		}
		return set
	}
	for _, p := range read {
		if isFile(filepath.Join(copy, "game", "Data", p.Label.Archive)) {
			set.Names = append(set.Names, p.Map.Name)
		}
	}
	return set
}

// passing are the packages that pass the rule checks, set or not, in the folder's order.
func (fm *folderMaps) passing() []mapc.Package {
	ok := map[string]bool{}
	for _, p := range append(append([]mapc.Package(nil), fm.pkgs...), fm.off...) {
		ok[p.Map.Name] = true
	}
	var out []mapc.Package
	for _, p := range fm.read {
		if ok[p.Map.Name] {
			out = append(out, p)
		}
	}
	return out
}

// ownMap is an archive the setup may remove: its file name and its map's name.
type ownMap struct{ archive, name string }

// ownMapArchives are the archives of game\Data the setup put there for maps, by lower-case file name: those the copy's
// record names (rec) and those a package of the maps folder builds; never a file of the build's manifest or one of
// releaseArchives, and only names of mapc's form.
func (s *Setup) ownMapArchives(rec MapsRecord) map[string]ownMap {
	shipped := s.shippedData()
	reserved := map[string]bool{}
	for _, a := range releaseArchives {
		reserved[strings.ToLower(a)] = true
	}
	out := map[string]ownMap{}
	add := func(name, arch string) {
		l := strings.ToLower(arch)
		if !ownArchiveRE.MatchString(arch) || shipped[l] || reserved[l] {
			return
		}
		out[l] = ownMap{arch, name}
	}
	for _, m := range rec.Maps {
		add(m.Name, m.Archive)
	}
	for _, p := range s.mapsRead().read {
		add(p.Map.Name, p.Label.Archive)
	}
	return out
}

// shippedData are the build's archives in game\Data (the manifest's game/Data/*.snap), by lower-case file name.
func (s *Setup) shippedData() map[string]bool {
	out := map[string]bool{}
	for _, f := range s.manifest().Files() {
		rel := f.CopyPath()
		if path.Dir(rel) == "game/Data" && strings.EqualFold(path.Ext(rel), ".snap") {
			out[strings.ToLower(path.Base(rel))] = true
		}
	}
	return out
}

// mapSlotBase is the count of game\Data's archive slots a copy needs without any folder map: every *.snap there, the
// build's archives and the release's own (those not written yet too), less the setup's map archives (ours).
func (s *Setup) mapSlotBase(copy string, ours map[string]ownMap) int {
	used := s.shippedData()
	for _, a := range releaseArchives {
		used[strings.ToLower(a)] = true
	}
	ents, _ := os.ReadDir(filepath.Join(copy, "game", "Data"))
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".snap") {
			used[strings.ToLower(e.Name())] = true
		}
	}
	for k := range ours {
		delete(used, k)
	}
	return len(used)
}

// MapRoom is how many folder maps the player copy copy (the folder with game\) can hold: ArchiveSlots less
// FreeArchiveSlots less base, the slots its own archives need (the game's, the release's and any other *.snap in
// game\Data that isn't the setup's map archive). The launcher's slot meter shows it; a set of more maps is refused.
func (s *Setup) MapRoom(copy string) (base, room int) {
	rec, _, _ := ReadMapsRecord(copy)
	base = s.mapSlotBase(copy, s.ownMapArchives(rec))
	return base, ArchiveSlots - FreeArchiveSlots - base
}

// stepMapSet installs the set's maps into a copy (stepFolderMaps with Setup.MapSet): a SKIPPED line per name the
// folder lacks, the slot check (a set that doesn't fit is FAILED and nothing is built or removed), the copy's record
// removed first when its maps change, each set map's archive (stepFolderMap), every own archive outside the set
// removed, and the record written last when nothing failed.
func (s *Setup) stepMapSet(where, copy string) {
	fm := s.mapsRead()
	of := ""
	if s.MapSet.Server != "" {
		of = " for " + s.MapSet.Server
	}
	for _, n := range fm.absent {
		s.report(Skipped, where+" "+n, "switched on"+of+", but the maps folder has no package of that name (the "+
			"download brings it)")
	}
	old, hadOld, err := ReadMapsRecord(copy)
	if err != nil { // a broken record is no record (the setup writes it anew)
		hadOld = false
		s.say("note: %v", err)
	}
	ours := s.ownMapArchives(old)
	if !s.stepMapSlots(where, copy, ours) {
		return
	}
	want := map[string]bool{}
	for _, p := range fm.pkgs {
		want[strings.ToLower(p.Label.Archive)] = true
	}
	data := filepath.Join(copy, "game", "Data")
	var gone []string // own archives outside the set
	for k := range ours {
		if !want[k] {
			gone = append(gone, k)
		}
	}
	sort.Strings(gone)
	changed := !hadOld || len(old.Maps) != len(fm.pkgs)
	for _, m := range old.Maps {
		changed = changed || !want[strings.ToLower(m.Archive)]
	}
	for _, k := range gone {
		changed = changed || isFile(filepath.Join(data, ours[k].archive))
	}
	if changed && !s.Check {
		if err := removeMapsRecord(copy); err != nil {
			s.report(Failed, where+" maps record", fmt.Sprintf("%s: %v (is the game running from this copy?)",
				s.show(MapsRecordPath(copy)), err))
			return
		}
	}
	mark := len(s.lines)
	for i, p := range fm.pkgs {
		s.stepFolderMap(fmt.Sprintf("%s %s", where, p.Map.Name), copy, i)
	}
	for _, k := range gone {
		o := ours[k]
		p := filepath.Join(data, o.archive)
		step := where + " " + o.name
		switch {
		case !isFile(p):
			s.report(OK, step, "switched off"+of+" (not in the copy)")
		case s.Check:
			s.report(Stale, step, s.show(p)+": in the copy, but switched off"+of)
		default:
			if err := os.Remove(p); err != nil {
				s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(p), err))
				continue
			}
			s.report(Done, step, s.show(p)+": removed (switched off"+of+")")
		}
	}
	s.stepMapsRecord(where, copy, mark)
}

// stepMapSlots checks that the set fits the copy's archive slots (mapSlotBase): FAILED with the numbers when it
// doesn't, an OK line with them when it does.
func (s *Setup) stepMapSlots(where, copy string, ours map[string]ownMap) bool {
	base := s.mapSlotBase(copy, ours)
	room := ArchiveSlots - FreeArchiveSlots - base
	n := len(s.mapsRead().pkgs)
	of := ""
	if s.MapSet.Server != "" {
		of = " for " + s.MapSet.Server
	}
	step := where + " map slots"
	if n > room {
		return s.report(Failed, step, fmt.Sprintf("%d maps are switched on%s, but your game has room for %d: switch %d off "+
			"(the game holds %d archives at most; %d are its own and this release's, %d stay free for the game's "+
			"downloads)", n, of, max(room, 0), n-max(room, 0), ArchiveSlots, base, FreeArchiveSlots))
	}
	return s.report(OK, step, fmt.Sprintf("%d map(s) switched on%s, room for %d (%d of %d archives in use, %d kept free)",
		n, of, room, base+n, ArchiveSlots, FreeArchiveSlots))
}

// stepMapsRecord writes the copy's maps record last: the set's maps whose archive is in the copy, when no step since
// mark FAILED (a record then stays removed, and the next setup finds the archives by the maps folder).
func (s *Setup) stepMapsRecord(where, copy string, mark int) bool {
	step := where + " maps record"
	for _, l := range s.lines[mark:] {
		if l.Status == Failed {
			return s.needs(step, l.Step)
		}
	}
	rec := MapsRecord{Server: s.MapSet.Server}
	for _, p := range s.mapsRead().pkgs {
		if isFile(filepath.Join(copy, "game", "Data", p.Label.Archive)) {
			rec.Maps = append(rec.Maps, RecordedMap{Name: p.Map.Name, Archive: p.Label.Archive})
		}
	}
	p := MapsRecordPath(copy)
	want := rec.Text()
	line := fmt.Sprintf("%s: %d map(s)", s.show(p), len(rec.Maps))
	have, err := os.ReadFile(p)
	if err == nil && bytes.Equal(have, want) {
		return s.report(OK, step, line)
	}
	if s.Check {
		if err != nil {
			return s.report(Missing, step, s.show(p))
		}
		return s.report(Stale, step, s.show(p)+": another set")
	}
	tmp := p + ".partial"
	err = os.WriteFile(tmp, want, 0o644)
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp)
		return s.report(Failed, step, fmt.Sprintf("%s: %v (is the game running from this copy?)", s.show(p), err))
	}
	return s.report(Done, step, line)
}
