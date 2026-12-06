package skinc

import (
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/bmdl"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/snap"
)

// The game files an effect inventory reads besides AssetData.snap and the archives.
const ServerDataFile = "ServerData.package"

// TexturePaths are every archive's .dds paths by key (FNV-1 of the lower-cased path), each with the first archive
// (by file name) that holds it. Only the archives' name tables are read (snap.Names); a texture a build uses is read
// through Archive (and checked by Verify).
// ArchiveHolds says whether an archive of the game's Data folder (its file name, any case) holds a file (its path, any
// case), from the archive's name table only (snap.Names: its header and the table at its end, not the whole file).
func (g *Game) ArchiveHolds(archive, name string) (bool, error) {
	g.mu.Lock()
	f, ok := g.archives[strings.ToLower(archive)]
	g.mu.Unlock()
	if !ok {
		return false, fmt.Errorf("no archive of that name")
	}
	names, err := snap.Names(filepath.Join(g.Data, f))
	if err != nil {
		return false, err
	}
	for _, n := range names {
		if strings.EqualFold(n, name) {
			return true, nil
		}
	}
	return false, nil
}

func (g *Game) TexturePaths() map[uint64]content.FxFile {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.texPaths != nil {
		return g.texPaths
	}
	var files []string
	for _, f := range g.archives {
		files = append(files, f)
	}
	sort.Strings(files)
	out := map[uint64]content.FxFile{}
	all := map[string]bool{}
	for _, f := range files {
		names, err := snap.Names(filepath.Join(g.Data, f))
		if err != nil {
			continue // not a readable archive: none of its textures can be copied
		}
		for _, n := range names {
			all[strings.ToLower(n)] = true
			if !strings.EqualFold(path.Ext(n), ".dds") {
				continue
			}
			k := uint64(bmdl.FNV1(n))
			if _, ok := out[k]; !ok {
				out[k] = content.FxFile{Archive: f, Path: n}
			}
		}
	}
	g.texPaths, g.allNames = out, all
	return out
}

// shippedName says whether any archive of the game holds a file of that path (any case).
func (g *Game) shippedName(p string) bool {
	g.TexturePaths()
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.allNames[strings.ToLower(p)]
}

// refsCheck is effects.refs on a built skin: every texture and model its effect copies name resolves in the skin's
// own files or the game's archives. A key no archive holds that the shipped directories name too is the default's
// own (a texture the build never shipped: the default raises the same TextureDepot assert when it draws it): a
// warning; any other is an error (the build made up a reference).
func refsCheck(g *Game, name string, b *Built) []Finding {
	if b.Effects == nil {
		return nil
	}
	eff, err := g.Archive(path.Base(skins.EffectsSource))
	if err != nil {
		return []Finding{{Rule: RuleBuild, Severity: Error, Skin: name, File: EffectsFile, Message: err.Error()}}
	}
	refs, err := skins.CopiedRefs(eff, b.Effects)
	if err != nil {
		return []Finding{{Rule: RuleBuild, Severity: Error, Skin: name, File: EffectsFile, Message: err.Error()}}
	}
	own, ownKeys := map[string]bool{}, map[uint64]bool{}
	for _, f := range b.Source.Files {
		own[strings.ToLower(f.Name)] = true
		// the key the client gives the entry when it mounts the archive: Package_HashPath (0x00B663A0) hashes the
		// lower-cased path with \ read as /; before SKINSEC the four backslash shapers' copies were named
		// with \ and keyed without that reading, so this check passed while the client could find none of them
		ownKeys[uint64(bmdl.FNV1(skins.SlashPath(f.Name)))] = true
	}
	paths := g.TexturePaths()
	var out []Finding
	var keys []uint64
	for k := range refs.Textures {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, k := range keys {
		if _, ok := paths[k]; ok || ownKeys[k] {
			continue
		}
		where := refs.Textures[k]
		if refs.Inherited[k] {
			out = append(out, Finding{Rule: RuleEffectsRefs, Severity: Warning, Skin: name, File: EffectsFile, Message: fmt.Sprintf(
				"texture %#x (%s, %d places) is in no archive; the shipped effects name it too (the default's own missing texture: the client asserts TextureDepot.cpp 737 when it draws it, as for the default)", k, where[0], len(where))})
			continue
		}
		out = append(out, Finding{Rule: RuleEffectsRefs, Severity: Error, Skin: name, File: EffectsFile, Message: fmt.Sprintf(
			"texture %#x (%s) is neither the skin's nor in an archive", k, where[0])})
	}
	var models []string
	for m := range refs.Models {
		models = append(models, m)
	}
	sort.Strings(models)
	for _, m := range models {
		if !own[strings.ToLower(m)] && !g.shippedName(m) {
			out = append(out, Finding{Rule: RuleEffectsRefs, Severity: Error, Skin: name, File: EffectsFile, Message: fmt.Sprintf(
				"model %s (%s) is neither the skin's nor in an archive", m, refs.Models[m][0])})
		}
	}
	return out
}

// Inventory is a shaper's effect inventory (SKINFX), derived from the game files; details decodes the textures too
// (skinc effects). The plain one is kept per shaper.
func (g *Game) Inventory(sh Shaper, details bool) (*skins.FxInventory, error) {
	if !details {
		g.mu.Lock()
		inv, ok := g.invs[sh.Key]
		g.mu.Unlock()
		if ok {
			return inv, nil
		}
	}
	eff, err := g.Archive(path.Base(skins.EffectsSource))
	if err != nil {
		return nil, err
	}
	sd, err := g.Archive(ServerDataFile)
	if err != nil {
		return nil, err
	}
	src := skins.FxSource{AssetData: g.AssetData, Effects: eff, ServerData: sd, Class: sh.Class, BaseSkin: sh.BaseSkin,
		Hero: heroOf(sh.ModelPath), HeroArchive: sh.Archive, Textures: g.TexturePaths(), Archive: g.Archive, Details: details}
	inv, err := skins.Inventory(src)
	if err != nil {
		return nil, err
	}
	if !details {
		g.mu.Lock()
		g.invs[sh.Key] = inv
		g.mu.Unlock()
	}
	return inv, nil
}
