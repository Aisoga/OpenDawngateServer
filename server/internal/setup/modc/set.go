package modc

import (
	"fmt"
	"sort"
	"strings"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/depot"
)

// Left is a mod the set leaves out and why.
type Left struct {
	ID, Why string
}

// BuildSet builds a copy's mods (ReadFolder's packages, in id order) for its shared archive: each with Build, a mod
// with an error finding left out, then the set's rules in the same order. At most MaxInstalledMods are built (counted
// before they are built, MODFIX2); a mod is left out when one of its catalog entries has the asset id of the copy's
// catalog, of the copy's other sources (Game.Others) or of a mod before it (botprofiles.IDClashes, MODFIX2 R1); when
// one of its script package keys or script ids is a mod's before it or a leftover package's (MODFIX2 R2, R6); when two
// variant Nouns of the set share a catalog id (CatalogCollisions) or a variant's id is an installed package skin's; and
// (MODMAPS) when a bundled map is named like an earlier mod's. A reason against another mod names it by its title
// (TogetherWith): a hostile mod can pick an id that sorts first, so the player must be able to tell which two clash.
// opts gives a mod's build options (nil: none). err is a fault of the copy's files or of this code.
func BuildSet(pkgs []Package, g *Game, opts func(id string) Options) ([]*Built, []Left, error) {
	return buildSet(pkgs, g, nil, func(m *Mod) (*Built, error) {
		var o Options
		if opts != nil {
			o = opts(m.ID)
		}
		return Build(m, g, o)
	})
}

// setState is what the mods built so far hold, for the next one's checks.
type setState struct {
	title   map[string]string // mod id → title
	sources []botprofiles.CatalogSource
	keys    map[[3]uint64]string // script package key → mod id
	spids   map[uint32]string    // script id (an instance's low 32 bits) → mod id
	nouns   map[string]string    // variant Noun → mod id
	maps    map[string]string    // bundled map (lower-cased name) → mod id
	paths   map[uint32]string    // a file's path key (PathKey) → mod id (F3)
	other   map[uint32]string    // the copy's other files' path keys → what holds them (Game.otherPathKeys)
}

// against is the reason against the mod id, or "" when id is no mod of the set (then detail alone).
func (s *setState) against(id, detail string) string {
	if t, ok := s.title[id]; ok {
		return together(t, id, detail)
	}
	return detail
}

// buildSet is BuildSet with each mod built by build (Build with its options, or BuildMod), and the script keys of the
// copy's leftover mod packages (disk: key → file; LeftoverKeys).
func buildSet(pkgs []Package, g *Game, disk map[[3]uint64]string, build func(m *Mod) (*Built, error)) ([]*Built, []Left, error) {
	if err := g.load(); err != nil {
		return nil, nil, err
	}
	skinIDs, err := g.skinCatalogIDs()
	if err != nil {
		return nil, nil, err
	}
	st := &setState{title: map[string]string{}, keys: map[[3]uint64]string{}, spids: map[uint32]string{},
		nouns: map[string]string{}, maps: map[string]string{}, paths: map[uint32]string{}}
	if st.other, err = g.otherPathKeys(); err != nil {
		return nil, nil, err
	}
	var built []*Built
	var left []Left
	tried := 0
	for _, p := range pkgs {
		if tried >= MaxInstalledMods { // counted before they are built (MODFIX2 R5): a failing mod counts too
			left = append(left, Left{p.Mod.ID, fmt.Sprintf("a copy holds at most %d mods", MaxInstalledMods)})
			continue
		}
		tried++
		b, err := build(p.Mod)
		if err != nil {
			return nil, nil, err
		}
		if Errors(b.Findings) > 0 {
			why := ""
			for _, f := range b.Findings {
				if f.Severity == Error {
					why = f.String()
					break
				}
			}
			left = append(left, Left{p.Mod.ID, fmt.Sprintf("its build fails %d rule(s), first: %s", Errors(b.Findings), why)})
			continue
		}
		f, err := st.clash(g, b, p.Mod, skinIDs, disk)
		if err != nil {
			return nil, nil, err
		}
		if f != nil {
			b.Findings = append(b.Findings, *f)
			left = append(left, Left{p.Mod.ID, f.Message})
			continue
		}
		st.add(b, p.Mod)
		built = append(built, b)
	}
	return built, left, nil
}

// clash is the first rule the built mod b fails beside the copy and the mods before it (nil when none).
func (s *setState) clash(g *Game, b *Built, m *Mod, skinIDs map[uint32]string, disk map[[3]uint64]string) (*Finding, error) {
	// the asset ids (R1): the copy's catalog, its other sources, the mods before
	before := append(append([]botprofiles.CatalogSource(nil), g.Others...), s.sources...)
	if cs := idClashes(g.listedNames(), before, b.Source); len(cs) > 0 {
		c := cs[0]
		why := s.against(strings.TrimPrefix(c.OtherSource, "mod "), c.String()+" (rename the mod)")
		return &Finding{Rule: RuleBuildIDCollision, Severity: Error, Message: why}, nil
	}
	// the file paths by the depot's key (MODFIX2-GO round 2, F3): the copy's other archives and sources, the mods before
	for _, f := range b.Source.Files {
		k := PathKey(f.Name)
		if o, ok := s.other[k]; ok {
			why := fmt.Sprintf("%s has the path key %08X of %s, which the copy holds already (rename the mod or the map)",
				f.Name, k, o)
			return &Finding{Rule: RuleBuildPath, Severity: Error, Message: why}, nil
		}
		if o, ok := s.paths[k]; ok {
			why := s.against(o, fmt.Sprintf("%s has the path key %08X of a file of the mod %s", f.Name, k, o))
			return &Finding{Rule: RuleBuildPath, Severity: Error, Message: why}, nil
		}
	}
	// the script keys and ids (R2, R6)
	keys, err := scriptKeys(b)
	if err != nil {
		return nil, err
	}
	for _, k := range sortedKeys(keys) {
		key := fmt.Sprintf("%08X-%08X-%016X", k[0], k[1], k[2])
		if o, ok := s.keys[k]; ok {
			why := s.against(o, fmt.Sprintf("%s and the mod %s's package hold the key %s", keys[k], o, key))
			return &Finding{Rule: RuleBuildScriptKey, Severity: Error, Message: why}, nil
		}
		if o, ok := s.spids[uint32(k[2])]; ok && k[0] == uint64(ScriptType) {
			why := s.against(o, fmt.Sprintf("a script of %s has the script id %08X of the mod %s's", keys[k],
				uint32(k[2]), o))
			return &Finding{Rule: RuleBuildScriptKey, Severity: Error, Message: why}, nil
		}
		if f, ok := disk[k]; ok {
			why := fmt.Sprintf("%s holds the key %s of the copy's leftover %s (rename the mod)", keys[k], key, f)
			return &Finding{Rule: RuleBuildScriptKey, Severity: Error, Message: why}, nil
		}
	}
	// the variant Nouns' 24-bit catalog ids (MOD0), with the mods before and the package skins
	var mine, earlier []string
	for _, n := range b.Nouns {
		mine = append(mine, n.Variant)
	}
	for n := range s.nouns {
		earlier = append(earlier, n)
	}
	for _, c := range CatalogCollisions(append(earlier, mine...)) {
		o, ok := s.nouns[c.A]
		if !ok {
			o = s.nouns[c.B]
		}
		why := s.against(o, "its variants' catalog ids collide: "+c.String()+" (rename the mod)")
		return &Finding{Rule: RuleBuildCollision, Severity: Error, Message: why}, nil
	}
	for _, n := range mine {
		if sk, ok := skinIDs[VariantCatalogID(n)]; ok {
			why := "its variants' catalog ids collide: " +
				fmt.Sprintf("%s's catalog id 0x%08X is the custom skin %s's", n, VariantCatalogID(n), sk)
			return &Finding{Rule: RuleBuildCollision, Severity: Error, Message: why}, nil
		}
	}
	// a bundled map named like one of a mod before (MODMAPS)
	for _, n := range m.Bundled.Maps {
		if o, ok := s.maps[strings.ToLower(n)]; ok {
			why := s.against(o, fmt.Sprintf("its bundled map %s has the name of a map the mod %s brings (rename the map)",
				n, o))
			return &Finding{Rule: RuleBuildBundled, Severity: Error, Message: why}, nil
		}
	}
	return nil, nil
}

// add takes a mod that went in into the state.
func (s *setState) add(b *Built, m *Mod) {
	s.title[m.ID] = m.Title
	s.sources = append(s.sources, b.Source)
	keys, _ := scriptKeys(b) // read once by clash already
	for k := range keys {
		s.keys[k] = m.ID
		if k[0] == uint64(ScriptType) {
			s.spids[uint32(k[2])] = m.ID
		}
	}
	for _, n := range b.Nouns {
		s.nouns[n.Variant] = m.ID
	}
	for _, f := range b.Source.Files {
		s.paths[PathKey(f.Name)] = m.ID
	}
	for _, n := range m.Bundled.Maps {
		s.maps[strings.ToLower(n)] = m.ID
	}
}

// sortedKeys are a key set's keys in order (the first clash is the same on every machine).
func sortedKeys(keys map[[3]uint64]string) [][3]uint64 {
	out := make([][3]uint64, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		for k := range out[i] {
			if out[i][k] != out[j][k] {
				return out[i][k] < out[j][k]
			}
		}
		return false
	})
	return out
}

// skinCatalogIDs are the package skins' collection items' catalog ids (by id: the item's name).
func (g *Game) skinCatalogIDs() (map[uint32]string, error) {
	out := map[uint32]string{}
	if g.Skins == nil {
		return out, nil
	}
	for _, f := range g.Skins.Files {
		k := depot.Key(f.Name)
		if !strings.HasPrefix(k, "assetdata/binary/") || !strings.HasSuffix(k, ".collectionitem.bin") {
			continue
		}
		asset := strings.TrimSuffix(f.Name[len("AssetData/Binary/"):], ".bin")
		o, err := g.parse(asset, f.Data)
		if err != nil {
			return nil, err
		}
		if id, ok := mustGet(o, "catalogID").(uint64); ok {
			out[uint32(id)] = asset
		}
	}
	return out, nil
}
