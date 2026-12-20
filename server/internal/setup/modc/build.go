package modc

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/snap"
)

// CompilerVersion is the variant compiler's version: the setup's build record keys a kept build by it, so a modc
// that builds other bytes must raise it (modglue-1: the whole build, BuildMod, with the ability scripts; rounding-2:
// the resampling rule's decimals where whole numbers would repeat a rank, Resample; rounding-3: MODFIX2's refusals, the
// same bytes for every mod they let in, so a kept build of the older compiler is checked again; items-1: the items
// block's variants, the same bytes for every mod without one; permanent-2: the permanent stats' entries and scripts, the
// same bytes for every mod without them).
const CompilerVersion = "permanent-4"

// The build's rule ids (Build's findings, beside Check's).
const (
	RuleShapersUnknown = "shapers.unknown"         // an edit names a shaper the copy doesn't have
	RuleSkinsUnbuilt   = "mod.skins-unbuilt"       // a warning: this version doesn't build a mod's bundled skins
	RuleBuildShipped   = "build.shipped"           // an output path or record name a shipped archive holds
	RuleBuildSuffix    = "build.suffix"            // a shipped name ends in the mod's variant suffix
	RuleBuildBundled   = "build.bundled"           // a bundled map's name is a folder map's or a shipped level's
	RuleBuildLimit     = "build.limit"             // a count or size above the limits
	RuleBuildExtra     = "build.extra"             // an extra file's name or size
	RuleBuildMaps      = "build.maps"              // the mod may be played on no map of the copy
	RuleBuildCollision = "build.catalog-collision" // two installed mods' (or a mod's and a skin's) catalog ids
)

// The limits of one mod's build and of a copy's mods (R7): each is checked by Build or BuildSet.
const (
	MaxLevels        = 64       // variant Levels and bundled maps of one mod
	MaxNouns         = 4096     // variant Nouns of one mod
	MaxBuildBytes    = 64 << 20 // the files one mod's build adds to the shared archive
	MaxExtraFiles    = 32       // extra files of one mod (MOD3's script package)
	MaxExtraBytes    = 32 << 20 // one extra file
	MaxInstalledMods = 16       // mods one copy holds
)

// Options are a build's inputs besides the mod and the copy.
type Options struct {
	// Scripts is the ability script hook (MOD3 plugs its result in): the variant script's name for a base script's
	// (ok false or nil: the base's key stays). A variant PlayerClass names the variant of every ability member the
	// hook gives one for.
	Scripts func(base string) (variant string, ok bool)
	// Extra are files the mod's build carries besides the records (MOD3's Lua package), installed into the copy by
	// their path and counted in the version. A path is game/Data/DG_Mod_<id>.package or
	// game/Data/DG_Mod_<id>-<part>.package (part: a-z, 0-9, _; at most 24): the mod's own prefix, so a mod is removed
	// by its record alone.
	Extra []ExtraFile
}

// ExtraFile is one extra file: its path in the copy (forward slashes) and its bytes.
type ExtraFile struct {
	Rel  string
	Data []byte
}

// ScopeMod is a manifest line's scope for a record in the mod's own version; any other scope is the record's own
// SHA-256 (a folder map's variant Level, a package skin's variant Noun), so two copies with other maps or skins agree
// on the mod's version.
const ScopeMod = "mod"

// LevelVariant is one offered base Level and its variant ("" when the mod changes none of its tunings: the game plays
// the base Level).
type LevelVariant struct {
	Base    string `json:"base"`
	Kind    string `json:"kind"` // LevelShipped, LevelFolder, LevelBundled
	Variant string `json:"variant,omitempty"`
	LevelID uint32 `json:"levelId,omitempty"` // the variant's
	Scope   string `json:"scope,omitempty"`   // ScopeMod or the variant's own SHA-256; "" without a variant
}

// NounVariant is one base Noun and its variant.
type NounVariant struct {
	Base    string `json:"base"`    // "alpha" (without ".Noun")
	Variant string `json:"variant"` // "alpha_mod_<id>"
	Scope   string `json:"scope"`
}

// Counts are what a build made.
type Counts struct {
	Levels          int `json:"levels"` // variant Levels
	Tunings         int `json:"tunings"`
	LevelFiles      int `json:"levelFiles"`
	BundledMaps     int `json:"bundledMaps"`
	Nouns           int `json:"nouns"`
	Ghosts          int `json:"ghosts"`
	PlayerClasses   int `json:"playerClasses"`
	ClassAttributes int `json:"classAttributes"`
	Items           int `json:"items"` // hidden collection items
	ScriptKeys      int `json:"scriptKeys"`
	// the items block's variants: the stat items, the shop's sets, the recommended builds and the shaper Nouns (PC_*)
	StatItems   int `json:"statItems,omitempty"`
	ItemSets    int `json:"itemSets,omitempty"`
	ItemBuilds  int `json:"itemBuilds,omitempty"`
	ShaperNouns int `json:"shaperNouns,omitempty"`
	// economy.permanentStats' shop entries
	PermanentItems int `json:"permanentItems,omitempty"`
	Files          int `json:"files"`
	Bytes          int `json:"bytes"`
}

// Built is one mod's build on one copy.
type Built struct {
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	NeedsRankGate bool           `json:"needsRankGate"`
	Version       string         `json:"version"` // the SHA-256 of the mod's own part (Version's rule)
	Levels        []LevelVariant `json:"levels"`
	Nouns         []NounVariant  `json:"nouns"`
	Extra         []ExtraFile    `json:"-"`
	Counts        Counts         `json:"counts"`
	Findings      []Finding      `json:"findings"`
	// Reads are the shipped archives (game\Data's file names) the build read a Level's files from, besides
	// AssetData.snap, and ServerData.package when BuildMod built the mod's scripts: the setup's build record checks
	// them again before it uses a kept build.
	Reads []string `json:"-"`
	// Source is the build's catalog source for the copy's shared archive (zz_BotProfiles.snap): every record and
	// file, the mod's own part first, then each folder map's and package skin's.
	Source botprofiles.CatalogSource `json:"-"`
}

// SourceName is a mod's catalog source name ("mod <id>": no map's or skin set's name has a space).
func SourceName(id string) string { return "mod " + id }

// part is a group of records and files with one scope.
type part struct {
	files   []snap.File
	entries []botprofiles.CatalogEntry
}

func (p *part) add(asset string, data []byte, source string, tags []string) {
	p.files = append(p.files, snap.File{Name: mapc.AssetEntry(asset), Data: data})
	p.entries = append(p.entries, botprofiles.CatalogEntry{Name: asset, Source: source, Tags: tags})
}

// digest is a part's SHA-256 over its files (path, length, bytes; sorted by path) and its catalog entries (JSON,
// sorted by name), with the given prefix fields first.
func (p *part) digest(prefix ...[]byte) string {
	h := sha256.New()
	for _, b := range prefix {
		h.Write(b)
	}
	files := append([]snap.File(nil), p.files...)
	sort.Slice(files, func(i, j int) bool { return depot.Key(files[i].Name) < depot.Key(files[j].Name) })
	var n [8]byte
	for _, f := range files {
		h.Write([]byte("file\x00" + depot.Key(f.Name) + "\x00"))
		binary.LittleEndian.PutUint64(n[:], uint64(len(f.Data)))
		h.Write(n[:])
		h.Write(f.Data)
	}
	entries := append([]botprofiles.CatalogEntry(nil), p.entries...)
	sort.Slice(entries, func(i, j int) bool { return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name) })
	for _, e := range entries {
		j, _ := json.Marshal(e)
		h.Write([]byte("entry\x00"))
		h.Write(j)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type builder struct {
	g      *Game
	m      *Mod
	opt    Options
	counts Counts
	fs     []Finding
	reads  map[string]bool
	core   *part               // the mod's own part
	items  map[string]shopItem // the stat items by lower-case name, for a mod with an items block (nil: none)
	made   map[string]string   // the items block's variants made once (items_build.go once), by the base's lower-case name

	permanent []string // the permanent stats' items (permanent.go), for a mod with them
}

func (b *builder) errorf(rule, path, format string, a ...any) {
	b.fs = append(b.fs, Finding{Rule: rule, Severity: Error, Path: path, Message: fmt.Sprintf(format, a...)})
}

// Build compiles one mod (it passed Check) against a copy: the variant Levels of every map it may be played on, the
// variant PlayerClasses, ClassAttributes and Nouns (with their ghosts and hidden items) of every shaper it changes, the
// items block's records, the permanent stats' entries and scripts, the bundled maps, the extra files; then its version and the safety checks. A build with an error finding is no
// build (Built holds the findings only). err is a fault of the copy's files or of this code; what the mod's content
// causes is a finding (MODFIX2: a content fault ends the build with the finding of its rule, build.failed by default).
func Build(m *Mod, g *Game, opt Options) (*Built, error) {
	if err := g.load(); err != nil {
		return nil, err
	}
	b := &builder{g: g, m: m, opt: opt, reads: map[string]bool{}, core: &part{}, made: map[string]string{}}
	out, err := b.build()
	if f, ok := asFault(err); ok {
		return failedBuild(m, b.fs, b.counts, f), nil
	}
	return out, err
}

func (b *builder) build() (*Built, error) {
	m, g, opt := b.m, b.g, b.opt
	out := &Built{ID: m.ID, Title: m.Title, NeedsRankGate: m.NeedsRankGate()}
	// MODFIX2 R5: the counts before any work (Check's limits, again for a Mod that didn't come through Check)
	if n := len(m.Bundled.Maps); n > MaxBundledMaps {
		b.errorf(RuleBuildLimit, MapsDir, "%d bundled maps, more than %d", n, MaxBundledMaps)
		out.Counts, out.Findings = b.counts, b.fs
		return out, nil
	}
	core := b.core
	var items []*part // in the build's order: each folder map's, each package skin's
	if len(m.Bundled.Skins) > 0 {
		b.fs = append(b.fs, Finding{Rule: RuleSkinsUnbuilt, Severity: Warning, Path: SkinsDir,
			Message: fmt.Sprintf("this version does not build a mod's bundled skins yet (%s left out)",
				strings.Join(m.Bundled.Skins, ", "))})
	}
	if err := b.itemFindings(); err != nil {
		return nil, err
	}
	if err := b.permanentItems(); err != nil {
		return nil, err
	}
	if x, ok, err := permanentPackage(m); err != nil {
		return nil, err
	} else if ok {
		opt.Extra = append(append([]ExtraFile(nil), opt.Extra...), x)
	}

	// the Levels
	levels := []*baseLevel{{Name: "SM_Map_v5", Tag: "sm", Kind: LevelShipped, Tuning: "SM_Map_v5"}}
	if g.MM != nil {
		levels = append(levels, &baseLevel{Name: "MM_Map_v3", Tag: "mm", Kind: LevelShipped, Tuning: "MM_Map_v3",
			files: g.mmFiles})
	}
	folder := map[string]bool{}
	for _, fm := range g.Maps {
		l, err := folderLevel(fm.Map, fm.Archive, LevelFolder)
		if err != nil {
			return nil, err
		}
		folder[strings.ToLower(fm.Map.Name)] = true
		levels = append(levels, l)
	}
	// MODFIX2 R5: MaxLevels from the counts before a bundled map is built: every offered Level may get a variant when
	// the mod changes tunings (rules, levelling) or the shop (items, permanent stats), and every bundled map is a Level of its own and may
	// get one too
	may := 0
	if m.Rules != nil || m.Levelling != nil || b.items != nil || len(b.permanent) > 0 {
		may = 1
	}
	upper := len(m.Bundled.Maps) * (1 + may)
	for _, l := range levels {
		if offered(m, l) {
			upper += may
		}
	}
	if upper > MaxLevels {
		b.errorf(RuleBuildLimit, "", "up to %d variant and bundled Levels on this copy, more than %d", upper, MaxLevels)
		out.Counts, out.Findings = b.counts, b.fs
		return out, nil
	}
	if len(m.Bundled.Maps) > 0 {
		pkgs, errs := mapc.ReadFolder(filepath.Join(m.Dir, MapsDir))
		if len(errs) > 0 {
			return nil, fault(RuleBuildFailed, fmt.Errorf("modc: %s's bundled maps: %v", m.ID, errs[0]))
		}
		if len(pkgs) > MaxBundledMaps {
			b.errorf(RuleBuildLimit, MapsDir, "%d bundled maps, more than %d", len(pkgs), MaxBundledMaps)
			out.Counts, out.Findings = b.counts, b.fs
			return out, nil
		}
		var others []mapc.Other
		for _, fm := range g.Maps {
			others = append(others, mapc.Other{Name: fm.Map.Name, Tag: fm.Map.Tag})
		}
		for i, p := range pkgs {
			if folder[strings.ToLower(p.Map.Name)] || ShippedTags[p.Map.Name] != "" {
				b.errorf(RuleBuildBundled, MapsDir+"/"+p.Map.Name, "the bundled map %s has the name of a map the copy "+
					"holds already", p.Map.Name)
				continue
			}
			if g.BuildMap == nil {
				return nil, fmt.Errorf("modc: %s bundles maps, and this copy gives no way to build them", m.ID)
			}
			arch, err := g.BuildMap(p.Map, append(append([]mapc.Other(nil), others...), mapc.Others(pkgs, i)...))
			if err != nil {
				return nil, fault(RuleBuildFailed, fmt.Errorf("modc: %s's bundled map %s: %w", m.ID, p.Map.Name, err))
			}
			l, err := folderLevel(p.Map, arch, LevelBundled)
			if err != nil {
				return nil, fault(RuleBuildFailed, err)
			}
			// the bundled map itself goes into the shared archive (no archive slot), in the mod's own part
			a, err := snap.Parse(arch)
			if err != nil {
				return nil, fault(RuleBuildFailed, err)
			}
			for _, e := range a.Entries {
				d, err := a.Read(e)
				if err != nil {
					return nil, fault(RuleBuildFailed, err)
				}
				core.files = append(core.files, snap.File{Name: e.Name, Data: d})
			}
			core.entries = append(core.entries, mapc.Catalog(p.Map).Entries...)
			b.counts.BundledMaps++
			levels = append(levels, l)
		}
	}
	sortLevels(levels)
	any := false
	for _, l := range levels {
		if !offered(m, l) {
			continue
		}
		any = true
		p := core
		if l.Kind == LevelFolder {
			p = &part{}
		}
		v, err := b.levelVariant(l, p)
		if err != nil {
			if l.Kind == LevelBundled { // the mod's own map's records and files
				err = fault(RuleBuildFailed, err)
			}
			return nil, err
		}
		lv := LevelVariant{Base: l.Name, Kind: l.Kind, Variant: v}
		if v != "" {
			lv.LevelID = LevelID(v)
			lv.Scope = ScopeMod
			if l.Kind == LevelFolder {
				lv.Scope = p.digest([]byte("level\x00" + v + "\x00"))
				items = append(items, p)
			}
		}
		out.Levels = append(out.Levels, lv)
	}
	if !any {
		b.errorf(RuleBuildMaps, "maps", "the mod may be played on no map of this copy")
	}

	// the shapers
	known := map[string]bool{}
	for _, s := range g.shapers {
		known[s.Name] = true
	}
	if sh := m.Shapers; sh != nil {
		for i, e := range sh.Edits {
			if e.Shapers == nil || e.Shapers.All {
				continue
			}
			for _, n := range e.Shapers.Names {
				if !known[n] {
					b.errorf(RuleShapersUnknown, fmt.Sprintf("shapers.edits[%d].shapers", i), "the copy has no shaper "+
						"%q (a shaper's name is its PlayerClass without PC_, lower case: alpha is Fenmore)", n)
				}
			}
		}
	}
	skinsBy, skinSrcs, err := g.skinNouns()
	if err != nil {
		return nil, err
	}
	for _, s := range g.shapers {
		sv, made, err := b.shaperRecords(s, core)
		if err != nil {
			return nil, err
		}
		if !made {
			continue
		}
		for _, n := range s.Nouns {
			ns, err := g.shippedNoun(n)
			if err != nil {
				return nil, err
			}
			v, err := b.nounVariant(s, sv, n, ns, core)
			if err != nil {
				return nil, err
			}
			out.Nouns = append(out.Nouns, NounVariant{Base: stem(n), Variant: v, Scope: ScopeMod})
		}
		skinNames := append([]string(nil), skinsBy[strings.ToLower(s.Class+".PlayerClass")]...)
		sort.Strings(skinNames)
		for _, n := range skinNames {
			p := &part{}
			v, err := b.nounVariant(s, sv, n, skinSrcs[strings.ToLower(n)], p)
			if err != nil {
				return nil, err
			}
			out.Nouns = append(out.Nouns, NounVariant{Base: stem(n), Variant: v,
				Scope: p.digest([]byte("noun\x00" + v + "\x00"))})
			items = append(items, p)
		}
	}

	// the extra files
	extraRE := regexp.MustCompile(`\Agame/Data/DG_Mod_` + regexp.QuoteMeta(m.ID) + `(-[a-z0-9_]{1,24})?\.package\z`)
	seen := map[string]bool{}
	for _, x := range opt.Extra {
		switch {
		case !extraRE.MatchString(x.Rel):
			b.errorf(RuleBuildExtra, x.Rel, "an extra file's path is game/Data/DG_Mod_%s.package or "+
				"game/Data/DG_Mod_%s-<part>.package (part: a-z, 0-9, _; at most 24)", m.ID, m.ID)
		case seen[strings.ToLower(x.Rel)]:
			b.errorf(RuleBuildExtra, x.Rel, "the extra file is given twice")
		case len(x.Data) > MaxExtraBytes:
			b.errorf(RuleBuildLimit, x.Rel, "the extra file has %d bytes, more than %d", len(x.Data), MaxExtraBytes)
		}
		seen[strings.ToLower(x.Rel)] = true
	}
	if len(opt.Extra) > MaxExtraFiles {
		b.errorf(RuleBuildLimit, "", "%d extra files, more than %d", len(opt.Extra), MaxExtraFiles)
	}

	// the whole: the source, the checks, the version
	all := &part{files: append([]snap.File(nil), core.files...), entries: append([]botprofiles.CatalogEntry(nil), core.entries...)}
	for _, p := range items {
		all.files = append(all.files, p.files...)
		all.entries = append(all.entries, p.entries...)
	}
	b.counts.Files = len(all.files)
	for _, f := range all.files {
		b.counts.Bytes += len(f.Data)
	}
	b.checks(all)
	out.Counts, out.Findings = b.counts, b.fs
	if Errors(b.fs) > 0 {
		return out, nil
	}
	modJSON, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	prefix := [][]byte{[]byte("modc variants 1\x00mod\x00"), modJSON, []byte("\x00")}
	extras := append([]ExtraFile(nil), opt.Extra...)
	sort.Slice(extras, func(i, j int) bool { return extras[i].Rel < extras[j].Rel })
	for _, x := range extras {
		sum := sha256.Sum256(x.Data)
		prefix = append(prefix, []byte("extra\x00"+x.Rel+"\x00"+hex.EncodeToString(sum[:])+"\x00"))
	}
	out.Version = core.digest(prefix...)
	out.Extra = extras
	for r := range b.reads {
		out.Reads = append(out.Reads, r)
	}
	sort.Strings(out.Reads)
	out.Source = botprofiles.CatalogSource{Name: SourceName(m.ID), Entries: all.entries, Files: all.files}
	return out, nil
}

// Errors counts the error findings.
func Errors(fs []Finding) int {
	n := 0
	for _, f := range fs {
		if f.Severity == Error {
			n++
		}
	}
	return n
}

// checks are the safety checks over everything the build writes (R7): no output path or record name a shipped archive
// holds, every name the mod's own (<base>_mod_<id>, the ghost's <base>_mod_<id>_DollGhost, a bundled map's), no
// shipped name ending in the mod's suffix, each path once, and the limits.
func (b *builder) checks(all *part) {
	suffix := strings.ToLower(VariantSep + b.m.ID)
	bundled := map[string]bool{}
	for _, n := range b.m.Bundled.Maps {
		bundled[strings.ToLower(n)] = true
	}
	seen := map[string]bool{}
	keys := map[uint32]string{} // MODFIX2-GO round 2 (F3): the depot finds a file by its path's key, not its name
	shippedKeys := b.g.shippedPathKeys()
	for _, f := range all.files {
		k := depot.Key(f.Name)
		if seen[k] {
			b.errorf(RuleBuildShipped, f.Name, "the build writes %s twice", f.Name)
		}
		seen[k] = true
		if b.g.Shipped != nil && b.g.Shipped.Has(f.Name) {
			b.errorf(RuleBuildShipped, f.Name, "a shipped archive holds %s: a mod never replaces a shipped file", f.Name)
			continue
		}
		pk := PathKey(f.Name)
		if o, ok := shippedKeys[pk]; ok {
			b.errorf(RuleBuildPath, f.Name, "%s has the path key %08X of the shipped %s (the game would read one for the "+
				"other): rename the mod or the map", f.Name, pk, o)
		} else if o, ok := keys[pk]; ok && depot.Key(o) != k {
			b.errorf(RuleBuildPath, f.Name, "%s and %s have one path key %08X: rename the mod or the map", f.Name, o, pk)
		}
		keys[pk] = f.Name
	}
	for _, e := range all.entries {
		if _, ok := b.g.listing[strings.ToLower(e.Name)]; ok {
			b.errorf(RuleBuildShipped, e.Name, "the shipped catalog lists %s: a mod never replaces a shipped record", e.Name)
			continue
		}
		stem := strings.ToLower(strings.TrimSuffix(e.Name, "."+classOf(e.Name)))
		own := strings.HasSuffix(stem, suffix) || strings.HasSuffix(stem, suffix+strings.ToLower(GhostSuffix))
		for n := range bundled {
			own = own || stem == n || strings.HasPrefix(stem, n+"_")
		}
		if !own {
			b.errorf(RuleBuildShipped, e.Name, "%s doesn't carry the mod's name (%s)", e.Name, VariantSep+b.m.ID)
		}
	}
	// MODFIX2 R1: the client finds an asset by its id, FNV-1 of the name: no entry with a shipped entry's id or another
	// of the build's own (the set's build compares with the copy's other sources and the other mods)
	for _, c := range idClashes(b.g.listedNames(), nil, botprofiles.CatalogSource{Name: SourceName(b.m.ID), Entries: all.entries}) {
		if _, shipped := b.g.listing[strings.ToLower(c.Name)]; shipped {
			continue // build.shipped's already
		}
		b.errorf(RuleBuildIDCollision, c.Name, "%s: rename the mod or the map", c)
	}
	if b.g.Shipped != nil {
		for _, p := range b.g.Shipped.Paths("") {
			stem := p[strings.LastIndex(p, "/")+1:]
			if i := strings.Index(stem, "."); i >= 0 {
				stem = stem[:i]
			}
			if strings.HasSuffix(stem, suffix) || strings.HasSuffix(stem, suffix+strings.ToLower(GhostSuffix)) {
				b.errorf(RuleBuildSuffix, p, "the shipped file %s ends in the mod's suffix %s: rename the mod", p,
					VariantSep+b.m.ID)
			}
		}
	}
	if n := b.counts.Levels + b.counts.BundledMaps; n > MaxLevels {
		b.errorf(RuleBuildLimit, "", "%d variant and bundled Levels, more than %d", n, MaxLevels)
	}
	if b.counts.Nouns > MaxNouns {
		b.errorf(RuleBuildLimit, "", "%d variant Nouns, more than %d", b.counts.Nouns, MaxNouns)
	}
	if b.counts.Bytes > MaxBuildBytes {
		b.errorf(RuleBuildLimit, "", "the build's files have %d bytes, more than %d", b.counts.Bytes, MaxBuildBytes)
	}
}
