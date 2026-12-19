package modc

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/dbpf"
	"dawngate/server/internal/setup/depot"
	"dawngate/server/internal/setup/snap"
)

// The compiler against a hostile package (MODFIX2): a player's launcher builds mods from servers the
// player doesn't control, so whatever a mod's content causes is a finding against that mod (it is left out; the other
// mods, classic and the shared archive are built), and only a fault of the copy's files or of this code is an error.

// The build's rules MODFIX2 adds.
const (
	RuleBuildIDCollision = "build.id-collision"   // an asset id (FNV-1 of name.class) the game, another source or another mod has
	RuleBuildScriptKey   = "build.script-key"     // a script package key or script id the game, a leftover or another mod has
	RuleBuildPath        = "build.path-collision" // a file path whose depot key (PathKey) another archive's or mod's file has
	RuleBuildFailed      = "build.failed"         // the mod's content can't be compiled (a bundled map's build, the rules on a tuning, a chunk)
)

// modFault is an error a mod's content causes: Build and BuildMod turn it into an error finding of its rule.
type modFault struct {
	rule string
	err  error
}

func (f *modFault) Error() string { return f.err.Error() }
func (f *modFault) Unwrap() error { return f.err }

// fault marks err (nil: nil) as caused by the mod's content, with the finding's rule.
func fault(rule string, err error) error {
	if err == nil {
		return nil
	}
	var f *modFault
	if errors.As(err, &f) {
		return err
	}
	return &modFault{rule: rule, err: err}
}

// asFault is err's content fault, if it is one.
func asFault(err error) (*modFault, bool) {
	var f *modFault
	ok := errors.As(err, &f)
	return f, ok
}

// failedBuild is a mod's build that a content fault stopped: no build, its findings so far and the fault's.
func failedBuild(m *Mod, fs []Finding, counts Counts, f *modFault) *Built {
	return &Built{ID: m.ID, Title: m.Title, NeedsRankGate: m.NeedsRankGate(), Counts: counts,
		Findings: append(append([]Finding(nil), fs...), Finding{Rule: f.rule, Severity: Error, Message: f.Error()})}
}

// ---------------------------------------------------------------- the set's checks

// togetherPrefix starts a set's reason for a mod left out because of another mod (BuildSet): the player switches one
// of the two off. TogetherWith reads the other mod's title back (the launcher's sentence).
const togetherPrefix = "can't be used together with "

// together is the reason for a mod left out beside the mod other (title, id): its title first, then the detail.
func together(title, id, detail string) string {
	return fmt.Sprintf("%s%s (mod %s): switch one of them off (%s)", togetherPrefix, strconv.Quote(title), id, detail)
}

// TogetherWith is the other mod's title in a reason BuildSet gives for a mod left out beside another (ok false: a
// reason of another kind).
func TogetherWith(why string) (title string, ok bool) {
	rest, ok := strings.CutPrefix(why, togetherPrefix)
	if !ok {
		return "", false
	}
	q, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return "", false
	}
	title, err = strconv.Unquote(q)
	return title, err == nil
}

// scriptKeys are the keys of a built mod's script packages (its extra files), each with its file.
func scriptKeys(b *Built) (map[[3]uint64]string, error) {
	out := map[[3]uint64]string{}
	for _, x := range b.Extra {
		p, err := dbpf.Parse(x.Data)
		if err != nil {
			return nil, fmt.Errorf("modc: %s's %s: %v", b.ID, x.Rel, err)
		}
		for _, e := range p.Entries {
			out[[3]uint64{uint64(e.Type), uint64(e.Group), e.Instance}] = x.Rel
		}
	}
	return out, nil
}

// LeftoverKeys are the script keys of the copy's game\Data\DG_Mod_*.package files that belong to no mod in ids (a mod
// that left the set, a file a broken manifest didn't name): until the setup removes them (stepModsFiles) the game can
// load them, so a mod's keys are compared with theirs too (MODFIX2 R6). The files' owners are their names'
// DG_Mod_<owner>[-<part>].package.
func (g *GameScripts) LeftoverKeys(ids []string) map[[3]uint64]string {
	in := map[string]bool{}
	for _, id := range ids {
		in[strings.ToLower(id)] = true
	}
	out := map[[3]uint64]string{}
	for k, file := range g.modKeys {
		if !in[packageOwner(file)] {
			out[k] = file
		}
	}
	return out
}

// packageOwner is the mod id a DG_Mod_<id>[-<part>].package file's name names (lower case; "" for another name).
func packageOwner(file string) string {
	low := strings.ToLower(file)
	rest, ok := strings.CutPrefix(low, strings.ToLower(ScriptPackagePrefix))
	if !ok || !strings.HasSuffix(rest, ScriptPackageSuffix) {
		return ""
	}
	rest = strings.TrimSuffix(rest, ScriptPackageSuffix)
	id, _, _ := strings.Cut(rest, "-")
	return id
}

// idClashes are the clashes of the entries of src with the copy's catalog and the sources before it (the copy's other
// sources, the mods already in), each naming one of src's entries.
func idClashes(listed []string, before []botprofiles.CatalogSource, src botprofiles.CatalogSource) []botprofiles.IDClash {
	var out []botprofiles.IDClash
	for _, c := range botprofiles.IDClashes(listed, append(append([]botprofiles.CatalogSource(nil), before...), src)) {
		if c.Source == src.Name {
			out = append(out, c)
		}
	}
	return out
}

// ---------------------------------------------------------------- the archive file paths (MODFIX2-GO round 2, F3)

// PathKey is the key the game's file depot finds a file by: Package_HashPath (0x00B663A0), FNV-1 of the lower-cased
// path with `\` read as `/` (depot.Key's text, hashed). Every archive's entries go into one map by this key, the
// alphabetically last archive's entry overwriting (docs/development/mod-packages.md *The rules*): two paths with one
// key are one file to the game, so a mod's files are compared by it, not by name.
func PathKey(path string) uint32 { return content.AssetID(depot.Key(path)) }

// pathKeys are the path keys of an archive's entries (by key: the path), added to into.
func pathKeys(into map[uint32]string, arch []byte, what string) error {
	if len(arch) == 0 {
		return nil
	}
	a, err := snap.Parse(arch)
	if err != nil {
		return fmt.Errorf("modc: %s: %w", what, err)
	}
	for _, e := range a.Entries {
		if _, ok := into[PathKey(e.Name)]; !ok {
			into[PathKey(e.Name)] = e.Name
		}
	}
	return nil
}

// shippedPathKeys are the shipped archives' path keys (once a Game).
func (g *Game) shippedPathKeys() map[uint32]string {
	if g.shippedPaths == nil {
		g.shippedPaths = map[uint32]string{}
		if g.Shipped != nil {
			for _, p := range g.Shipped.Paths("") {
				if _, ok := g.shippedPaths[PathKey(p)]; !ok {
					g.shippedPaths[PathKey(p)] = p
				}
			}
		}
	}
	return g.shippedPaths
}

// otherPathKeys are the path keys of every file the copy holds besides the shipped archives and the mods: the
// MM_Map_v3 archive, the folder maps' archives, the other sources of the shared archive (Others: the profiles, the
// rules texts, the Locus zap, the skins) and the copy's other added archives (AddedFiles), each with what holds it.
func (g *Game) otherPathKeys() (map[uint32]string, error) {
	out := map[uint32]string{}
	for k, p := range g.AddedFiles {
		out[k] = p
	}
	if err := pathKeys(out, g.MM, "zz_MM_Map_v3.snap"); err != nil {
		return nil, err
	}
	for _, m := range g.Maps {
		if err := pathKeys(out, m.Archive, "the map "+m.Map.Name+"'s archive"); err != nil {
			return nil, err
		}
	}
	for _, s := range g.Others {
		for _, f := range s.Files {
			if _, ok := out[PathKey(f.Name)]; !ok {
				out[PathKey(f.Name)] = f.Name + " (" + s.Name + ")"
			}
		}
	}
	return out, nil
}
