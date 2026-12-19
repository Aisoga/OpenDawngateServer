// Package mods is a server's mods as dgserver offers them (MOD4: mods in dgserver): the mods
// folder's packages (modc.ReadFolder, checked), which of them a custom game's creator may pick (--custom-mods), the
// maps each allows among the server's own with the rules a game there plays (modc.MergeFor), the players' text
// (modc.DescribeMod), the match host's block (modc.HostMod) and the host copy's build of each (ModVersions). The
// checks of a client against a mod are engine-free here (CheckClient); Blaze's guard (blaze/modguard.go) adds the
// rule for a client that names no mods: it holds none, unless it is a direct client --trust-maps names.
package mods

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// Level is one of the server's maps as the offer reads it: the Level's name, its tag, and for a map package its map
// (mapc's, with its own rules and tuning); nil for a built-in map (SM_Map_v5, MM_Map_v3), whose tuning is its own.
type Level struct {
	Name, Tag string
	Map       *mapc.Map
	// Display is the map's name for players ("" = the Level's name): the maps line of a mod's text names it (MODMAPS)
	Display string
	// KnownOnly: a map the server knows (its maps folder's) but doesn't offer for play: only a bundled map's name and
	// tag are checked against it
	KnownOnly bool
}

// OwnMap is a map a mod brings (its maps/ folder, MODMAPS) that the server offers with that mod only: the Level's name,
// its tag (the create dialog's pick), the name players read and the game browser's prefix (map.json's).
type OwnMap struct {
	Level, Tag, Display, Prefix string
}

// MapRules are the rules a game with the mod plays on one map (modc.MergeFor: the mod's win per member over the
// map's), in the numbers and words the services use (as dgserver.FolderLevel reads a map's): the host's victory and
// start level, whether balance values change, mapc.DescribeRules' texts and the lobby setup suggested.
type MapRules struct {
	Kills, Minutes, StartLevel, Bindings int
	Tuned                                bool
	Summary, Short                       string
	LobbyPreset                          string
}

// RulesOf is r in the services' numbers and words (zero for nil).
func RulesOf(r *mapc.Rules) MapRules {
	if r == nil {
		return MapRules{}
	}
	h := r.HostRules()
	summary, short := mapc.DescribeRules(r)
	return MapRules{Kills: h.Kills, Minutes: h.Minutes, StartLevel: h.StartLevel, Bindings: h.Bindings,
		Tuned: r.BalanceChanged(), Summary: summary, Short: short, LobbyPreset: r.LobbyPreset}
}

// AllowedMap is a map of the server's that the mod may be played on: its Level's name and the merged rules.
type AllowedMap struct {
	Level string
	Rules MapRules
}

// PlayableMod is a mod the server offers: a package of the mods folder that passed modc's checks.
type PlayableMod struct {
	ID    string
	Title string
	// Version is the host copy's build of it (ModVersions.HostMods: the SHA-256 of MOD2's build); "" = unknown (no
	// build in the host copy, or no host copy): no game plays it (MOD4FIX; blaze/modguard.go)
	Version       string
	NeedsRankGate bool     // a levelling block: client and host copies need the exe patch rankgate
	Lines         []string // modc.DescribeMod: what the players read (the title is the caller's heading)
	Maps          []AllowedMap
	// Variants are the host copy's variant Level per base Level (Installed.Levels; lower-case base name)
	Variants map[string]string
	Host     *modc.HostMod // the match host's block (modc's Version placeholder; GameMod sets the version)
	// Custom: a custom game's creator may pick it (--custom-mods); a mod that isn't is only for --test-mod
	Custom bool
	// OwnMaps are the bundled maps offered with the mod (MODMAPS: they are also in Maps, after the server's); a game on
	// one always has this mod
	OwnMaps []OwnMap
}

// OwnMap is the mod's bundled map of this Level name or tag (case-insensitive), or false.
func (p *PlayableMod) OwnMap(nameOrTag string) (OwnMap, bool) {
	for _, o := range p.OwnMaps {
		if strings.EqualFold(o.Level, nameOrTag) || strings.EqualFold(o.Tag, nameOrTag) {
			return o, true
		}
	}
	return OwnMap{}, false
}

// Allows reports whether the mod may be played on level (case-insensitive) and the rules a game there plays.
func (p *PlayableMod) Allows(level string) (MapRules, bool) {
	for _, m := range p.Maps {
		if strings.EqualFold(m.Level, level) {
			return m.Rules, true
		}
	}
	return MapRules{}, false
}

// VariantLevel is the host copy's variant of level for this mod ("" when its build has none).
func (p *PlayableMod) VariantLevel(level string) string { return p.Variants[strings.ToLower(level)] }

// MapNames are the Levels the mod allows, in the server's order.
func (p *PlayableMod) MapNames() []string {
	out := make([]string, len(p.Maps))
	for i, m := range p.Maps {
		out[i] = m.Level
	}
	return out
}

// idRE is mod.id's syntax (modc's rule).
var idRE = regexp.MustCompile(`\A[a-z0-9_]{2,24}\z`)

// Selection is --custom-mods: All, or the ids named (lower case). The zero value picks none (the default).
type Selection struct {
	All bool
	IDs []string
}

// ParseSelection reads --custom-mods: "" or "none" (none), "all", or comma-separated mod ids.
func ParseSelection(s string) (Selection, error) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "none":
		return Selection{}, nil
	case "all":
		return Selection{All: true}, nil
	}
	var sel Selection
	seen := map[string]bool{}
	for _, f := range strings.Split(s, ",") {
		id := strings.ToLower(strings.TrimSpace(f))
		if id == "" {
			continue
		}
		if !idRE.MatchString(id) {
			return Selection{}, fmt.Errorf("--custom-mods: %q is no mod id ([a-z0-9_], 2-24 characters)", f)
		}
		if !seen[id] {
			seen[id] = true
			sel.IDs = append(sel.IDs, id)
		}
	}
	return sel, nil
}

// String is the log's form: "none", "all" or the ids.
func (s Selection) String() string {
	switch {
	case s.All:
		return "all"
	case len(s.IDs) == 0:
		return "none"
	}
	return strings.Join(s.IDs, ", ")
}

func (s Selection) picks(id string) bool {
	if s.All {
		return true
	}
	for _, x := range s.IDs {
		if x == id {
			return true
		}
	}
	return false
}

// Offer reads the mods folder dir (modc.ReadFolder: a package with an error finding is left out, named in a note
// with its first finding) and makes each mod playable: the maps of levels (the server's offered maps, in its order;
// a KnownOnly level only for the name check) and of its own bundled maps (MODMAPS: each that reads and that the host
// copy's build made, after the server's) that its maps block allows and on which its rules merge without an error
// (modc.MergeFor; a map that fails is left out of the mod's maps, noted), its text (the maps line with the maps'
// display names), its host block, and the host copy's build of it (host, ModVersions.HostMods; a mod without one is
// noted: no game plays it until it is built there). A mod that allows none of the server's maps or its own is left
// out (noted), and so is a mod whose bundled map has the name or tag of a server's map or of an earlier mod's (id
// order; noted, naming the map). sel picks the mods a custom game's creator may pick; an id it names that isn't
// offered is noted. The result is sorted by id; notes are the start-up lines.
func Offer(dir string, levels []Level, host map[string]Installed, sel Selection) (out []*PlayableMod, notes []string) {
	pkgs, errs := modc.ReadFolder(dir)
	for _, err := range errs {
		notes = append(notes, fmt.Sprintf("WARNING: mods folder %s: %v (not offered)", dir, err))
	}
	display := map[string]string{} // a server map's name and tag (lower case) -> its display name
	for _, lv := range levels {
		d := lv.Display
		if d == "" {
			d = lv.Name
		}
		display[strings.ToLower(lv.Name)] = d
		if lv.Tag != "" {
			display[strings.ToLower(lv.Tag)] = d
		}
	}
	taken := map[string]string{} // a bundled map's name and tag (lower case) -> the mod that brings it
	for _, p := range pkgs {
		m := p.Mod
		in, built := host[m.ID]
		built = built && in.Version != ""
		own, clash := ownMaps(m, levels, taken, in.Bases, built)
		if clash != "" {
			notes = append(notes, fmt.Sprintf("WARNING: mod %s (%q): %s, so it isn't offered", m.ID, m.Title, clash))
			continue
		}
		names := map[string]string{}
		for k, v := range display {
			names[k] = v
		}
		for _, o := range own {
			names[strings.ToLower(o.lv.Name)], names[strings.ToLower(o.lv.Tag)] = o.lv.Display, o.lv.Display
		}
		pm := &PlayableMod{ID: m.ID, Title: m.Title, NeedsRankGate: m.NeedsRankGate(),
			Lines: modc.DescribeModNamed(m, func(e string) string { return names[strings.ToLower(e)] }),
			Host:  m.HostMod(), Custom: sel.picks(m.ID)}
		all := append([]Level(nil), levels...)
		for _, o := range own {
			all = append(all, o.lv)
		}
		for _, lv := range all {
			if lv.KnownOnly || !allowsLevel(m, lv) {
				continue
			}
			mp := lv.Map
			if mp == nil {
				mp = &mapc.Map{Name: lv.Name, Tuning: lv.Name}
			}
			merged, fs := modc.MergeFor(mp, m)
			if why := firstError(fs); why != "" {
				notes = append(notes, fmt.Sprintf("mod %s: not on %s: its rules with the map's fail a check (%s)", m.ID,
					lv.Name, why))
				continue
			}
			pm.Maps = append(pm.Maps, AllowedMap{Level: lv.Name, Rules: RulesOf(merged)})
			for _, o := range own {
				if o.lv.Name == lv.Name {
					pm.OwnMaps = append(pm.OwnMaps, OwnMap{Level: lv.Name, Tag: lv.Tag, Display: lv.Display, Prefix: o.prefix})
				}
			}
		}
		if len(pm.Maps) == 0 {
			notes = append(notes, fmt.Sprintf("WARNING: mod %s (%q): none of this server's maps (--map, --custom-maps) "+
				"is one it allows (its maps: %s), so it isn't offered", m.ID, m.Title, mapsWords(m)))
			continue
		}
		for _, o := range pm.OwnMaps {
			taken[strings.ToLower(o.Level)], taken[strings.ToLower(o.Tag)] = m.ID, m.ID
		}
		if built {
			pm.Version = in.Version
			pm.Variants = map[string]string{}
			for base, v := range in.Levels {
				pm.Variants[strings.ToLower(base)] = v
			}
		} else {
			notes = append(notes, fmt.Sprintf("mod %s: no host copy version (--gms-dir's copy has no build of it); "+
				"no game plays it until the host copy has it built", m.ID))
		}
		out = append(out, pm)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	for _, id := range sel.IDs {
		found := false
		for _, pm := range out {
			found = found || pm.ID == id
		}
		if !found {
			notes = append(notes, fmt.Sprintf("WARNING: --custom-mods names %s, which the mods folder %s doesn't offer", id, dir))
		}
	}
	return out, notes
}

// ownMap is a bundled map as Offer reads it: its level (with mapc's map, for its rules) and its prefix.
type ownMap struct {
	lv     Level
	prefix string
}

// ownMaps are m's bundled maps that read (mapc.ReadFolder of its maps/ folder; modc.Check passed them already) and,
// when the host copy has a build of m (built), that the build made (bases: the manifest's level lines; nil: unknown). clash says
// why m can't be offered: a bundled map with the name or tag of a server's map (levels) or of a map an earlier mod
// brings (taken).
func ownMaps(m *modc.Mod, levels []Level, taken map[string]string, bases map[string]bool, built bool) (own []ownMap,
	clash string) {
	if len(m.Bundled.Maps) == 0 {
		return nil, ""
	}
	ps, _ := mapc.ReadFolder(filepath.Join(m.Dir, modc.MapsDir))
	for _, p := range ps {
		l := p.Label
		for _, lv := range levels {
			if strings.EqualFold(lv.Name, l.Name) || (lv.Tag != "" && strings.EqualFold(lv.Tag, l.Tag)) ||
				strings.EqualFold(lv.Name, l.Tag) || strings.EqualFold(lv.Tag, l.Name) {
				return nil, fmt.Sprintf("its map %s has the name or tag of this server's map %s", l.Name, lv.Name)
			}
		}
		for _, k := range []string{l.Name, l.Tag} {
			if o, ok := taken[strings.ToLower(k)]; ok {
				return nil, fmt.Sprintf("its map %s has the name or tag of a map the mod %s brings", l.Name, o)
			}
		}
		if built && bases != nil && !bases[strings.ToLower(l.Name)] {
			continue // the host copy's build left it out (it didn't build there)
		}
		own = append(own, ownMap{lv: Level{Name: l.Name, Tag: l.Tag, Map: p.Map, Display: l.Display}, prefix: l.Prefix})
	}
	return own, ""
}

// allowsLevel: does m's maps block allow lv? "all" (or none given) every map, "own" the mod's bundled maps (by
// their Level names), a list its tags and Level names (case-insensitive).
func allowsLevel(m *modc.Mod, lv Level) bool {
	if m.Maps == nil || m.Maps.Mode == modc.MapsAll {
		return true
	}
	if m.Maps.Mode == modc.MapsOwn {
		for _, n := range m.Bundled.Maps {
			if strings.EqualFold(n, lv.Name) {
				return true
			}
		}
		return false
	}
	for _, n := range m.Maps.List {
		if strings.EqualFold(n, lv.Name) || (lv.Tag != "" && strings.EqualFold(n, lv.Tag)) {
			return true
		}
	}
	return false
}

func mapsWords(m *modc.Mod) string {
	switch {
	case m.Maps == nil || m.Maps.Mode == modc.MapsAll:
		return "all"
	case m.Maps.Mode == modc.MapsOwn:
		return "its own: " + strings.Join(m.Bundled.Maps, ", ")
	}
	return strings.Join(m.Maps.List, ", ")
}

func firstError(fs []mapc.Finding) string {
	for _, f := range fs {
		if f.Severity == mapc.Error {
			return f.Rule + ": " + f.Message
		}
	}
	return ""
}

// Describe is the start-up line of the offered mods: "tm_ranks "Test Ranks" (version 1a2b3c4d, maps SM_Map_v5,
// custom games), ..." or "none".
func Describe(ms []*PlayableMod) string {
	if len(ms) == 0 {
		return "none"
	}
	var parts []string
	for _, pm := range ms {
		v := "no host copy version"
		if pm.Version != "" {
			v = "version " + short(pm.Version)
		}
		use := "--test-mod only"
		if pm.Custom {
			use = "custom games"
		}
		gate := ""
		if pm.NeedsRankGate {
			gate = ", needs rankgate"
		}
		parts = append(parts, fmt.Sprintf("%s %q (%s, maps %s%s, %s)", pm.ID, pm.Title, v,
			strings.Join(pm.MapNames(), ", "), gate, use))
	}
	return strings.Join(parts, "; ")
}

func short(v string) string {
	if len(v) > 8 {
		return v[:8]
	}
	return v
}
