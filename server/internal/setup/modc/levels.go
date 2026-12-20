package modc

import (
	"bytes"
	"fmt"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/assetdata"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/snap"
)

// The Level kinds a mod can be played on.
const (
	LevelShipped = "shipped" // SM_Map_v5, MM_Map_v3: the build's own
	LevelFolder  = "folder"  // a map of the copy's maps folder: versioned on its own (its manifest line)
	LevelBundled = "bundled" // a map of the mod's own maps/ folder: part of the mod's version
)

// ShippedTags are the shipped levels' map tags (the custom game's ~#<tag>, mapc.ReservedTags).
var ShippedTags = map[string]string{"SM_Map_v5": "sm", "MM_Map_v3": "mm"}

// LevelFileNames are the files the engine finds by a Level's own name, not through its record (TagMap_Load
// 0x0089B060: the tag image and the tags; the renderer's optional .bpvs): a variant carries copies of its base's.
var LevelFileNames = []string{"images/32bit/%s_Tags.tga", "levels/%[1]s/%[1]s.tags", "levels/%[1]s/%[1]s.bpvs"}

// baseLevel is one Level a mod may be played on.
type baseLevel struct {
	Name, Tag, Kind string
	Tuning          string      // the tuning level (SM_Map_v5 or MM_Map_v3) whose tuning assets are compiled
	Rules           *mapc.Rules // the map's own rules (nil for a shipped level)
	files           map[string][]byte
	entries         map[string]string // a folder or bundled map's catalog sources by lower-cased asset name
}

// file is a file of the level as the game finds it: its own archive first (a map's, MM_Map_v3's), then the shipped
// archives.
func (g *Game) levelFile(l *baseLevel, path string) ([]byte, bool, error) {
	if b, ok := l.files[depot.Key(path)]; ok {
		return b, true, nil
	}
	if g.Shipped != nil && g.Shipped.Has(path) {
		b, err := g.Shipped.Read(path)
		return b, err == nil, err
	}
	return nil, false, nil
}

// levelAsset is an asset as the level's game finds it: the level's own archive, else AssetData.snap.
func (g *Game) levelAsset(l *baseLevel, asset string) (*assetdata.Object, []byte, error) {
	if b, ok := l.files[depot.Key(mapc.AssetEntry(asset))]; ok {
		o, err := g.parse(asset, b)
		return o, b, err
	}
	return g.shipped(asset)
}

// source is the catalog source file of a base asset (the shipped catalog's, a map's own entry's) or "".
func (g *Game) source(l *baseLevel, asset string) (string, []string) {
	if l != nil && l.entries != nil {
		if s, ok := l.entries[strings.ToLower(asset)]; ok {
			return s, nil
		}
	}
	if li, ok := g.listing[strings.ToLower(asset)]; ok {
		return li.Source, li.Tags
	}
	return "", nil
}

// sharedLevel is a tuning level's own spelling.
func sharedLevel(name string) string {
	for _, l := range mapc.SharedLevels {
		if strings.EqualFold(l, name) {
			return l
		}
	}
	return ""
}

// folderLevel is a map's archive as a base Level.
func folderLevel(m *mapc.Map, archive []byte, kind string) (*baseLevel, error) {
	a, err := snap.Parse(archive)
	if err != nil {
		return nil, fmt.Errorf("modc: the map %s's archive: %w", m.Name, err)
	}
	files, err := archiveFiles(a)
	if err != nil {
		return nil, err
	}
	l := &baseLevel{Name: m.Name, Tag: m.Tag, Kind: kind, Tuning: sharedLevel(m.Tuning), Rules: m.Rules, files: files,
		entries: map[string]string{}}
	if l.Tuning == "" {
		return nil, fmt.Errorf("modc: the map %s's tuning %q is no shipped level", m.Name, m.Tuning)
	}
	for _, e := range mapc.Catalog(m).Entries {
		l.entries[strings.ToLower(e.Name)] = e.Source
	}
	return l, nil
}

// offered says whether the mod may be played on the level: its maps block (all, own, a list of tags and names).
func offered(m *Mod, l *baseLevel) bool {
	if m.Maps == nil || m.Maps.Mode == MapsAll {
		return true
	}
	if m.Maps.Mode == MapsOwn {
		return l.Kind == LevelBundled
	}
	for _, n := range m.Maps.List {
		if strings.EqualFold(n, l.Name) || (l.Tag != "" && n == l.Tag) {
			return true
		}
	}
	return false
}

// levelVariant compiles the mod's variant of one Level into part: the tuning assets the mod changes (the map's rules
// and the mod's merged, compiled from the tuning level's shipped assets with mapc's code; the levelling block on the
// LevelUpTuning) and, when any differs from what the base Level names, the Level's record under the variant's name
// with those tunings and copies of the files the engine finds by the Level's name; for a mod with an items block or
// permanent stats also the variant of its ItemSet. No variant (""), when every tuning equals the base's and the mod has
// neither: the game then plays the base Level.
func (b *builder) levelVariant(l *baseLevel, part *part) (string, error) {
	g := b.g
	variant := VariantName(l.Name, b.m.ID)
	lv, lvBytes, err := g.levelAsset(l, l.Name+".Level")
	if err != nil {
		return "", err
	}
	tl, _, err := g.shipped(l.Tuning + ".Level")
	if err != nil {
		return "", err
	}
	rules := MergeRules(l.Rules, b.m.Rules)
	type tuned struct {
		member, name string
		data         []byte
	}
	var changed []tuned
	for _, k := range mapc.TuningKinds {
		from := text(tl, k.LevelMember) // the tuning level's shipped asset, which a map's own tuning is compiled from
		if from == "" || !strings.EqualFold(classOf(from), k.Class) {
			return "", fmt.Errorf("modc: %s names no %s", l.Tuning, k.Class)
		}
		shippedObj, shippedBytes, err := g.shipped(from)
		if err != nil {
			return "", err
		}
		t := g.ts.Type(k.Class)
		c := assetdata.CloneObject(shippedObj)
		if err := applyRulesTo(t, c, rules); err != nil { // MODFIX2: the mod's rules (merged with the map's)
			return "", fault(RuleBuildFailed, fmt.Errorf("modc: %s: %v", from, err))
		}
		if k.Class == "LevelUpTuning" && b.m.Levelling != nil {
			if err := applyLevelling(t, c, b.m.Levelling.Schedule()); err != nil {
				return "", fault(RuleBuildFailed, fmt.Errorf("modc: %s: %v", from, err))
			}
		}
		// the base Level's own (a map's compiled tuning, or the shipped one): equal values, no variant asset
		baseName := text(lv, k.LevelMember)
		if baseName != "" {
			bo, _, err := g.levelAsset(l, baseName)
			if err != nil {
				return "", err
			}
			if bytes.Equal(assetdata.AppendJSON(nil, bo), assetdata.AppendJSON(nil, c)) {
				continue
			}
		}
		name := variant + "." + k.Class
		data, err := g.write(name, c, shippedBytes)
		if err != nil {
			return "", err
		}
		changed = append(changed, tuned{k.LevelMember, name, data})
	}
	// the shop: a mod with an items block or permanent stats has a variant of every Level that has a shop, with its own set
	set := text(lv, "activeItems")
	if b.items == nil && len(b.permanent) == 0 {
		set = ""
	}
	if len(changed) == 0 && set == "" {
		return "", nil
	}
	v := assetdata.CloneObject(lv)
	if set != "" {
		name, err := b.itemSet(set)
		if err != nil {
			return "", err
		}
		v.Set("activeItems", name)
	}
	for _, c := range changed {
		v.Set(c.member, c.name)
		src, tags := g.source(l, text(lv, c.member))
		part.add(c.name, c.data, ownSource(src, c.name), tags)
		b.counts.Tunings++
	}
	data, err := g.write(variant+".Level", v, lvBytes)
	if err != nil {
		return "", err
	}
	src, tags := g.source(l, l.Name+".Level")
	part.add(variant+".Level", data, ownSource(src, variant+".Level"), tags)
	b.counts.Levels++
	for _, pat := range LevelFileNames {
		from, to := fmt.Sprintf(pat, l.Name), fmt.Sprintf(pat, variant)
		d, ok, err := g.levelFile(l, from)
		if err != nil {
			return "", err
		}
		if _, own := l.files[depot.Key(from)]; ok && !own {
			if a, ok := g.Shipped.(interface{ Archive(string) string }); ok {
				b.reads[a.Archive(from)] = true
			}
		}
		if ok {
			part.files = append(part.files, snap.File{Name: to, Data: d})
			b.counts.LevelFiles++
		}
	}
	return variant, nil
}

// applyLevelling writes a schedule into a LevelUpTuning: the two rank maxima, rankgate's two words and every level's
// ability points (Level[1..20]; Level[0] and the spell points stay).
func applyLevelling(t *assetdata.Type, o *assetdata.Object, s *Schedule) error {
	for _, kv := range []struct {
		k string
		v float64
	}{{"maxAbilityRank", float64(s.AbilityRanks)}, {"maxUltimateRank", float64(s.UltimateRanks)},
		{"abilityRankFrequency", float64(s.AbilityWord)}, {"ultimateRankFrequency", float64(s.UltimateWord)}} {
		if err := assetdata.SetNum(t, o, kv.k, kv.v); err != nil {
			return err
		}
	}
	list, _ := mustGet(o, "Level").([]any)
	if len(list) != levelCount {
		return fmt.Errorf("Level has %d entries, not %d", len(list), levelCount)
	}
	out := make([]any, len(list))
	for i, e := range list {
		lv, ok := e.(*assetdata.Object)
		if !ok {
			return fmt.Errorf("Level[%d] isn't a struct", i)
		}
		lv = assetdata.CloneObject(lv)
		if i >= 1 {
			lv.Set("abilityPointsGranted", uint64(s.Points[i-1]))
		}
		out[i] = lv
	}
	o.Set("Level", out)
	return nil
}

// ownSource is a variant's catalog source file: its base's folder with the variant's own name (the loader keeps one
// record per source file), or the asset's own name when the base has none.
func ownSource(baseSource, asset string) string {
	s := strings.ReplaceAll(baseSource, `\`, "/")
	if i := strings.LastIndex(s, "/"); i >= 0 {
		return s[:i+1] + asset
	}
	return asset
}

// LevelID is a Level's LevelId (Blaze's attribute, the client's map table key): FNV-1 of "<name>.Level".
func LevelID(level string) uint32 { return content.AssetID(level + ".Level") }

// sortLevels puts levels in the build's fixed order: shipped (SM_Map_v5, MM_Map_v3), then folder and bundled maps by
// name.
func sortLevels(ls []*baseLevel) {
	rank := map[string]int{LevelShipped: 0, LevelFolder: 1, LevelBundled: 2}
	sort.SliceStable(ls, func(i, j int) bool {
		if ri, rj := rank[ls[i].Kind], rank[ls[j].Kind]; ri != rj {
			return ri < rj
		}
		if ls[i].Kind == LevelShipped {
			return false // their given order
		}
		return strings.ToLower(ls[i].Name) < strings.ToLower(ls[j].Name)
	})
}

// applyRulesTo is mapc.ApplyRules (a variable: MODFIX2's test makes it fail for one mod, a case no checked mod reaches
// on a build's copy).
var applyRulesTo = mapc.ApplyRules
