package modc

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/mapmm"
	"dawngate/server/internal/setup/snap"
)

// Files are archives' paths as the game finds them (depot.Depot's: a path in any case and slash direction, the last
// archive's bytes).
type Files interface {
	Has(path string) bool
	Read(path string) ([]byte, error)
	Paths(prefix string) []string
}

// FolderMap is a map package the copy holds besides the shipped levels: the package and its archive
// (zz_<name>.snap) as the setup builds it.
type FolderMap struct {
	Map     *mapc.Map
	Archive []byte
}

// Game is what Build reads of one copy: nothing of it is written. Every machine builds a mod from its own copy, so
// two copies with the same files give the same build (the version).
type Game struct {
	// AssetData is game\Data\AssetData.snap, the build's own (the shipped records the variants copy).
	AssetData []byte
	// Shipped are the build's own archives (game\Data's *.snap that the build ships, none of ours): the files a
	// shipped Level needs by its name, and the names no output may take (the R7 checks).
	Shipped Files
	// MM is the copy's zz_MM_Map_v3.snap (setup/mapmm), nil when the copy holds no MM_Map_v3: its edited Level and
	// its tag files are there.
	MM []byte
	// Maps are the folder maps the copy holds (the setup's maps folder), in the setup's order.
	Maps []FolderMap
	// Skins is the package skins' catalog source as the setup builds it (skinc: their Nouns, ghosts and items);
	// nil without package skins.
	Skins *botprofiles.CatalogSource
	// BuildMap builds a bundled map's archive from the copy's files (mapc.Build with the copy's inputs); nil: a mod
	// with bundled maps can't be built on this copy.
	BuildMap func(m *mapc.Map, others []mapc.Other) ([]byte, error)
	// Others are the copy's shared archive's other catalog sources, everything the setup merges into
	// zz_BotProfiles.snap besides the mods (the bot profiles, the folder maps' entries, the match rules' texts, the
	// Locus zap, the package skins): the set's build compares the mods' asset ids with theirs (MODFIX2 R1). nil: the
	// mods are compared with the shipped catalog and each other only (the tools, the tests).
	Others []botprofiles.CatalogSource
	// AddedFiles are the path keys (PathKey) of the files of the copy's other added archives (the release's own
	// zz_*.snap besides zz_BotProfiles.snap, the MM_Map_v3 and folder map archives, which Game holds), each with its
	// path: a mod's file may not take one (MODFIX2-GO round 2, F3). nil: none.
	AddedFiles map[uint32]string

	ts           *assetdata.Types
	snapIdx      map[string]snap.Entry
	arch         *snap.Archive
	listing      map[string]botprofiles.Listing
	listed       []string          // the listing's names (listedNames)
	shippedPaths map[uint32]string // shippedPathKeys
	shapers      []shaper
	mmFiles      map[string][]byte
}

// OpenCopy reads a copy from disk for the tools and the tests (the setup fills Game itself, from the files it checks
// and the builds it holds): AssetData.snap, the shipped archives (game\Data's *.snap whose names shipped says are the
// build's; nil: every archive not starting zz_ or aa_, the setup's own prefixes) and zz_MM_Map_v3.snap when the copy
// has it. Folder maps, package skins and bundled maps are not read.
func OpenCopy(copyDir string, shipped func(name string) bool) (*Game, error) {
	data := filepath.Join(copyDir, "game", "Data")
	ad, err := os.ReadFile(filepath.Join(data, "AssetData.snap"))
	if err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(data)
	if err != nil {
		return nil, err
	}
	if shipped == nil {
		shipped = func(n string) bool {
			l := strings.ToLower(n)
			return !strings.HasPrefix(l, "zz_") && !strings.HasPrefix(l, "aa_")
		}
	}
	var names []string
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".snap") && shipped(e.Name()) {
			names = append(names, e.Name())
		}
	}
	d, err := depot.OpenArchives(data, names...)
	if err != nil {
		return nil, err
	}
	g := &Game{AssetData: ad, Shipped: d}
	if mm, err := os.ReadFile(filepath.Join(copyDir, filepath.FromSlash(mapmm.Rel))); err == nil {
		g.MM = mm
	}
	return g, nil
}

// Close closes the shipped archives (OpenCopy's depot keeps the files it read from open).
func (g *Game) Close() error {
	if c, ok := g.Shipped.(interface{ Close() error }); ok {
		return c.Close()
	}
	return nil
}

// load parses what every build needs once: the type tables, AssetData.snap's index, the shipped catalog's listing,
// the shapers.
func (g *Game) load() error {
	if g.ts != nil {
		return nil
	}
	ts, err := assetdata.Embedded()
	if err != nil {
		return err
	}
	a, err := snap.Parse(g.AssetData)
	if err != nil {
		return fmt.Errorf("modc: AssetData.snap: %w", err)
	}
	g.arch, g.snapIdx = a, map[string]snap.Entry{}
	for _, e := range a.Entries {
		g.snapIdx[strings.ToLower(e.Name)] = e
	}
	cat, err := g.assetFile(botprofiles.Catalog)
	if err != nil {
		return err
	}
	if g.listing, err = botprofiles.CatalogListing(cat); err != nil {
		return err
	}
	g.ts = ts
	if g.MM != nil {
		ma, err := snap.Parse(g.MM)
		if err != nil {
			return fmt.Errorf("modc: zz_MM_Map_v3.snap: %w", err)
		}
		if g.mmFiles, err = archiveFiles(ma); err != nil {
			return err
		}
	}
	if g.shapers, err = g.readShapers(); err != nil {
		g.ts = nil
		return err
	}
	return nil
}

// archiveFiles are an archive's files by lower-cased path.
func archiveFiles(a *snap.Archive) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, e := range a.Entries {
		b, err := a.Read(e)
		if err != nil {
			return nil, err
		}
		out[depot.Key(e.Name)] = b
	}
	return out, nil
}

// assetFile is a file of AssetData.snap.
func (g *Game) assetFile(path string) ([]byte, error) {
	e, ok := g.snapIdx[strings.ToLower(path)]
	if !ok {
		return nil, fmt.Errorf("modc: AssetData.snap has no %s", path)
	}
	return g.arch.Read(e)
}

// hasAsset tells whether AssetData.snap holds an asset ("alpha.Noun").
func (g *Game) hasAsset(asset string) bool {
	_, ok := g.snapIdx[strings.ToLower(mapc.AssetEntry(asset))]
	return ok
}

// classOf is an asset's class: what follows its first dot.
func classOf(asset string) string { return asset[strings.LastIndex(asset, ".")+1:] }

// stem is an asset's name without its class ("dancer_warlord" of a list's "dancer_warlord.noun").
func stem(asset string) string {
	if i := strings.LastIndex(asset, "."); i >= 0 {
		return asset[:i]
	}
	return asset
}

// parse reads an asset from bytes with its class's table.
func (g *Game) parse(asset string, b []byte) (*assetdata.Object, error) {
	t := g.ts.Type(classOf(asset))
	if t == nil {
		return nil, fmt.Errorf("modc: %s: no type table", asset)
	}
	o, err := g.ts.ParseExact(t, b)
	if err != nil {
		return nil, fmt.Errorf("modc: %s: %v", asset, err)
	}
	return o, nil
}

// shipped is a shipped asset (AssetData.snap's) parsed, and its bytes.
func (g *Game) shipped(asset string) (*assetdata.Object, []byte, error) {
	b, err := g.assetFile(mapc.AssetEntry(asset))
	if err != nil {
		return nil, nil, err
	}
	o, err := g.parse(asset, b)
	return o, b, err
}

// write writes an asset of its class (like: the base's bytes, so the layout of what isn't changed stays).
func (g *Game) write(asset string, o *assetdata.Object, like []byte) ([]byte, error) {
	b, err := g.ts.Write(g.ts.Type(classOf(asset)), o, assetdata.WriteOptions{Like: like})
	if err != nil {
		return nil, fmt.Errorf("modc: %s: %v", asset, err)
	}
	return b, nil
}

// shaper is one shaper a player picks: its PlayerClass, its name for the mod's selectors (the class without "PC_",
// lower case: alpha is Fenmore), its ClassAttributes, its Nouns (the shaper Noun's skin list: the default skin first
// as listed) and the shipped "shaper skin" item a hidden variant item copies.
type shaper struct {
	Class, Name, Attributes string
	Nouns                   []string // "alpha.Noun", ...
	BaseItem                string   // "alpha_seawolf.CollectionItem"
}

// readShapers finds the shapers in AssetData.snap: every "shaper" CollectionItem's Noun (a default skin) whose
// PlayerClass isn't testing-only, with its shaper Noun's skin list; sorted by class. A shaper without a shipped skin
// item of its own (one with only its default skin) takes the build's newest skin item's layout for its hidden items.
func (g *Game) readShapers() ([]shaper, error) {
	items := g.assetsOf("CollectionItem")
	type itemInfo struct {
		name, parent string
		id           uint64
	}
	var shaperItems, skinItems []itemInfo
	for _, name := range items {
		o, _, err := g.shipped(name)
		if err != nil {
			continue // a file that doesn't parse (build 854 has one): no shaper of ours
		}
		typ, _ := o.Get("type")
		parent, _ := o.Get("parentAsset")
		p, _ := parent.(string)
		id, _ := o.Get("catalogID")
		info := itemInfo{name, p, uint64(assetdata.Num(id))}
		switch typ {
		case "shaper":
			shaperItems = append(shaperItems, info)
		case "shaper skin":
			skinItems = append(skinItems, info)
		}
	}
	byClass := map[string]*shaper{}
	var out []shaper
	for _, it := range shaperItems {
		if it.parent == "" || !g.hasAsset(it.parent) {
			continue
		}
		def, _, err := g.shipped(it.parent)
		if err != nil {
			return nil, err
		}
		pc := text(def, "playerClassData")
		ca := text(def, "classAttributeData")
		if pc == "" || ca == "" || byClass[strings.ToLower(pc)] != nil {
			continue
		}
		pco, _, err := g.shipped(pc)
		if err != nil {
			return nil, err
		}
		if t, _ := pco.Get("testingOnly"); t == true {
			continue
		}
		class := strings.TrimSuffix(pc, ".PlayerClass")
		s := &shaper{Class: class, Name: strings.ToLower(strings.TrimPrefix(class, "PC_")), Attributes: ca}
		nouns := []string{g.assetName(it.parent)}
		if parent := text(def, "parentNoun"); parent != "" && g.hasAsset(parent) {
			po, _, err := g.shipped(parent)
			if err != nil {
				return nil, err
			}
			if list, ok := mustGet(po, "skin").([]any); ok {
				nouns = nil
				for _, e := range list {
					if n, ok := e.(string); ok && n != "" && g.hasAsset(n) {
						nouns = append(nouns, g.assetName(n))
					}
				}
			}
		}
		// only the Nouns of this PlayerClass (a list names its own shaper's skins)
		var own []string
		for _, n := range nouns {
			o, _, err := g.shipped(n)
			if err != nil {
				return nil, err
			}
			if strings.EqualFold(text(o, "playerClassData"), pc) {
				own = append(own, n)
			}
		}
		s.Nouns = own
		byClass[strings.ToLower(pc)] = s
	}
	// the base item: the shaper's shipped skin item with the highest catalogID (skinc's rule for a new skin item)
	nounClass := map[string]string{}
	for _, s := range byClass {
		for _, n := range s.Nouns {
			nounClass[strings.ToLower(n)] = strings.ToLower(s.Class + ".PlayerClass")
		}
	}
	// a shaper without a skin of its own takes the highest of all (the item is hidden: only its layout is copied)
	best := map[string]itemInfo{}
	var top itemInfo
	for _, it := range skinItems {
		if it.id > top.id {
			top = it
		}
		pc, ok := nounClass[strings.ToLower(it.parent)]
		if !ok {
			continue
		}
		if b, ok := best[pc]; !ok || it.id > b.id {
			best[pc] = it
		}
	}
	for pc, s := range byClass {
		b, ok := best[pc]
		if !ok {
			b = top
		}
		if b.name == "" || len(s.Nouns) == 0 {
			continue
		}
		s.BaseItem = b.name
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Class < out[j].Class })
	return out, nil
}

// assetName is an asset's name as AssetData.snap spells it (a list may name "dancer_warlord.noun"), or the name
// itself when the archive has none.
func (g *Game) assetName(asset string) string {
	e, ok := g.snapIdx[strings.ToLower(mapc.AssetEntry(asset))]
	if !ok {
		return asset
	}
	return strings.TrimSuffix(e.Name[len("AssetData/Binary/"):], ".bin")
}

// assetsOf are AssetData.snap's assets of a class ("alpha.Noun"), sorted.
func (g *Game) assetsOf(class string) []string {
	suffix := "." + strings.ToLower(class) + ".bin"
	var out []string
	for _, e := range g.arch.Entries {
		l := strings.ToLower(e.Name)
		if strings.HasPrefix(l, "assetdata/binary/") && strings.HasSuffix(l, suffix) {
			out = append(out, strings.TrimSuffix(e.Name[len("AssetData/Binary/"):], ".bin"))
		}
	}
	sort.Strings(out)
	return out
}

func text(o *assetdata.Object, k string) string {
	v, _ := o.Get(k)
	s, _ := v.(string)
	return s
}

func mustGet(o *assetdata.Object, k string) any {
	v, _ := o.Get(k)
	return v
}

// listedNames are the shipped catalog's names (for botprofiles.IDClashes), once.
func (g *Game) listedNames() []string {
	if g.listed == nil {
		g.listed = botprofiles.ListedNames(g.listing)
	}
	return g.listed
}
