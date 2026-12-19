// Package moddist is mod delivery (MOD6: delivery, the launcher and the hello): a server hands
// the mods it offers for play (built in its host copy) to its players' Start-Clients, and a Start-Client checks a
// received mod with the mod compiler, builds it from the player's own game files (modc.BuildMod, the one build every
// machine runs) and keeps it only when the build gives the server's version.
//
// A mod travels as a bundle of pkgdist's shape (format "DGMD" 1): "DGMD", a version byte, a file count (u16,
// big-endian), then per file a name length (u16), the name (a relative path with "/") and a size (u32) with the
// bytes; mod.json first, then the other files in byte order of their names. What travels is the mod's folder as the
// format allows it: mod.json, card.png, maps/<Name>/ (a bundled map package's files: map.json and its PNGs, mapdist's
// names) and skins/<name>/ (a bundled skin package's files, skindist's names: no whole texture, so no picture of the
// game's). Nothing that runs: no format of a mod names code, and the bundle carries no other file.
//
// The receiver treats every byte as untrusted (R7): pkgdist.Unpack bounds the file count, each name (CheckName), each
// file by its kind (Bound: mod.json 1 MB, the card 512 KB and 1024 pixels a side, a map's and a skin's files their
// compilers' bounds), the whole and the PNG heads before it writes the bytes they govern, into a new folder under the
// mods folder's .incoming; the compiler's checks (modc.Check, with mapc's and skinc's for the bundled packages) and the
// build come after, before the folder is moved in.
package moddist

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/mapdist"
	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/skindist"
)

// Magic and Version open a mod bundle.
const (
	Magic   = "DGMD"
	Version = 1
)

// The bounds of a mod bundle (R7) [our choice: a mod is its mod.json and a handful of bundled packages].
const (
	// MaxFiles is the most files a bundle holds (mod.json, the card, every bundled map's and skin's files).
	MaxFiles = 1024
	// MaxBytes is a bundle's largest size: 1 GB (a bundled map is up to 512 MB, mapdist's bound).
	MaxBytes = 1 << 30
	// MaxNameLen is a file name's longest length in bytes, "maps/" or "skins/", a package's name and its own file's
	// name (mapdist.MaxNameLen 160, skindist.MaxNameLen 129).
	MaxNameLen = 240
	// MaxNameParts is a file name's most parts: maps/<Name>/ and a map file's at most mapdist.MaxNameParts (4).
	MaxNameParts = 2 + mapdist.MaxNameParts
	// MaxMapName is a bundled map folder's longest name (mapc's names: A-Z a-z 0-9 _).
	MaxMapName = 64
	// MaxMapJSON is a bundled map.json's bound (mapdist.DefaultLimits' JSON).
	MaxMapJSON = 4 << 20
	// MaxMods is the most mods a server's list may name, and the most a player's mods folder keeps from one server
	// (modc.MaxInstalledMods: a copy holds at most that many).
	MaxMods = modc.MaxInstalledMods
)

// DefaultLimits are Start-Client's and dgserver's bounds of a mod bundle: MaxFiles, a JSON file 4 MB at most (each
// kind's own bound below that: Bound), a picture at most a map tile's bytes and 4096 a side, MaxBytes; from one server
// at most MaxMods kept mods and 2 GB, in all 32 and 4 GB (a player's own mods don't count).
func DefaultLimits() pkgdist.Limits {
	return pkgdist.Limits{Files: MaxFiles, JSON: MaxMapJSON, File: max(mapc.MaxPictureTileBytes, skinlimit.Bytes),
		Total: MaxBytes, Side: max(mapc.MaxPicture, skinlimit.Side), ServerPackages: MaxMods, ServerBytes: 2 << 30,
		FolderPackages: 32, FolderBytes: 4 << 30}
}

var mapNameRE = regexp.MustCompile(`\A[A-Za-z0-9_]{1,64}\z`)

// split cuts a bundled package's file name into its folder ("maps" or "skins"), the package's name and its own file
// name; ok false for a name of the mod's own (mod.json, card.png) or one of no package.
func split(name string) (dir, pkg, rest string, ok bool) {
	parts := strings.SplitN(name, "/", 3)
	if len(parts) != 3 || (parts[0] != modc.MapsDir && parts[0] != modc.SkinsDir) {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// CheckName says whether name may be a file of a mod bundle: mod.json, card.png, maps/<Name>/<file> with <Name> a
// map's name (A-Z a-z 0-9 _, at most MaxMapName) and <file> a map package's file (mapdist.CheckName), or
// skins/<name>/<file> with <name> a skin's name (skinset.ValidName) and <file> a skin package's file
// (skindist.CheckName: skinc's allow-list, never its delivery marker). On top, the disk's rules: at most MaxNameLen
// bytes and MaxNameParts parts, a clean relative path with "/", no part ending with a dot and no Windows device name.
func CheckName(name string) error {
	if len(name) > MaxNameLen {
		return fmt.Errorf("file name %.40q…: longer than %d characters", name, MaxNameLen)
	}
	parts := strings.Split(name, "/")
	if len(parts) > MaxNameParts {
		return fmt.Errorf("file name %q: more than %d folder levels", name, MaxNameParts)
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." || strings.HasSuffix(p, ".") || strings.ContainsAny(p, `\:`) {
			return fmt.Errorf("file name %q: not a clean path inside the mod's folder", name)
		}
		if pkgdist.DeviceName(p) {
			return fmt.Errorf("file name %q: a Windows device name", name)
		}
	}
	if name == modc.FileName || name == modc.CardName {
		return nil
	}
	dir, pkg, rest, ok := split(name)
	if !ok {
		return fmt.Errorf("file name %q: a mod holds only mod.json, card.png, maps/<map>/ and skins/<skin>/ (no other "+
			"file travels)", name)
	}
	if dir == modc.MapsDir {
		if !mapNameRE.MatchString(pkg) {
			return fmt.Errorf("file name %q: %q is no map's name (A-Z a-z 0-9 _, at most %d)", name, pkg, MaxMapName)
		}
		if err := mapdist.CheckName(rest); err != nil {
			return fmt.Errorf("a bundled map's %v", err)
		}
		return nil
	}
	if !skinset.ValidName(pkg) {
		return fmt.Errorf("file name %q: %q is no skin's name", name, pkg)
	}
	if err := skindist.CheckName(rest); err != nil {
		return fmt.Errorf("a bundled skin's %v", err)
	}
	return nil
}

// isJSON says whether a file (a name CheckName passed) is JSON: mod.json, a map's map.json, a skin's JSON files.
func isJSON(name string) bool {
	if name == modc.FileName {
		return true
	}
	dir, _, rest, ok := split(name)
	switch {
	case !ok:
		return false
	case dir == modc.MapsDir:
		return rest == mapc.FileName
	}
	json, _, _ := skinc.CheckFile(rest)
	return json
}

// glbHead is a glTF binary file's first 8 bytes: the magic "glTF" and container version 2 (little-endian).
var glbHead = []byte{'g', 'l', 'T', 'F', 2, 0, 0, 0}

// binaryKind is a bundled skin's parts/*.glb (skindist's rule): at most skinlimit.GLBBytes, starting with glbHead.
func binaryKind(name string) (int64, []byte, bool) {
	if dir, _, _, ok := split(name); ok && dir == modc.SkinsDir && strings.HasSuffix(strings.ToLower(name), ".glb") {
		return skinlimit.GLBBytes, glbHead, true
	}
	return 0, nil, false
}

// bound is each kind's own bound (pkgdist.Format.Bound): mod.json modc.MaxJSONBytes; the card modc.MaxCardBytes and
// modc.MaxCardSide a side; a map's map.json MaxMapJSON, its PNGs mapc.MaxPictureTileBytes and mapc.MaxPicture a
// side; a skin's JSON files skinlimit.JSONBytes, its PNGs skinlimit.Bytes and skinlimit.Side a side.
func bound(name string) (int64, int, bool) {
	switch name {
	case modc.FileName:
		return modc.MaxJSONBytes, 0, true
	case modc.CardName:
		return modc.MaxCardBytes, modc.MaxCardSide, true
	}
	dir, _, rest, ok := split(name)
	switch {
	case !ok:
		return 0, 0, false
	case dir == modc.MapsDir && rest == mapc.FileName:
		return MaxMapJSON, 0, true
	case dir == modc.MapsDir:
		return mapc.MaxPictureTileBytes, mapc.MaxPicture, true
	case isJSON(name):
		return skinlimit.JSONBytes, 0, true
	}
	return skinlimit.Bytes, skinlimit.Side, true
}

// ErrBundle marks a mod bundle refused for its content (a bound, a name, the format, the compiler's rules, the
// version), as against a failed transfer.
var ErrBundle = errors.New("the mod is refused")

// Format is the mod bundle for pkgdist: mod.json first and once, the others in byte order, no two paths alike ignoring
// case (Canonical, MOD6FIX: the folder a bundle unpacks to bundles again to the same bytes, so the marker's SHA-256
// says what it holds).
var Format = pkgdist.Format{Magic: Magic, Version: Version, Noun: "mod", MaxName: MaxNameLen, CheckName: CheckName,
	First: modc.FileName, MinFiles: 1, IsJSON: isJSON, Binary: binaryKind, Bound: bound, Err: ErrBundle, Canonical: true}

// Package is a mod's files ready to be bundled: its id and the files in the bundle's order (mod.json first).
type Package struct {
	ID    string
	Files []pkgdist.Source
}

// Names are the package's file names in the bundle's order.
func (p *Package) Names() []string {
	out := make([]string, len(p.Files))
	for i, f := range p.Files {
		out[i] = f.Name
	}
	return out
}

// order sorts names into the bundle's order: mod.json first, then byte order.
func order(names []string) {
	sort.Slice(names, func(i, j int) bool {
		if (names[i] == modc.FileName) != (names[j] == modc.FileName) {
			return names[i] == modc.FileName
		}
		return names[i] < names[j]
	})
}

// FolderPackage is a mod folder's files as a bundle carries them (dir: mods\<id>). Every file must be one a bundle may
// carry (CheckName) and a plain file (a link or anything else is refused, never followed); a folder of none of them
// is refused.
func FolderPackage(dir, id string) (*Package, error) {
	var names []string
	sizes := map[string]int64{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("%s is a link (a mod's folder holds only plain files)", rel)
		case d.IsDir():
			if len(strings.Split(rel, "/")) >= MaxNameParts {
				return fmt.Errorf("%s: more than %d folder levels", rel, MaxNameParts)
			}
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is not a plain file", rel)
		}
		if err := CheckName(rel); err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		names = append(names, rel)
		sizes[rel] = st.Size()
		if len(names) > MaxFiles {
			return fmt.Errorf("more than %d files", MaxFiles)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errors.New("no files")
	}
	order(names)
	if names[0] != modc.FileName {
		return nil, fmt.Errorf("no %s", modc.FileName)
	}
	p := &Package{ID: id}
	for _, n := range names {
		p.Files = append(p.Files, pkgdist.FileSource(dir, n, sizes[n]))
	}
	return p, nil
}

// Check says whether the package fits a bundle within lim: the count, every name (CheckName), each file's bound by its
// kind and the whole.
func (p *Package) Check(lim pkgdist.Limits) error {
	if len(p.Files) > lim.Files {
		return fmt.Errorf("%d files, at most %d", len(p.Files), lim.Files)
	}
	for _, f := range p.Files {
		if err := CheckName(f.Name); err != nil {
			return err
		}
		max := lim.File
		if isJSON(f.Name) {
			max = lim.JSON
		} else if gm, _, ok := binaryKind(f.Name); ok {
			max = min(gm, lim.File)
		}
		if bm, _, ok := bound(f.Name); ok {
			max = min(max, bm)
		}
		if f.Size > max {
			return fmt.Errorf("%s: %d bytes, at most %d", f.Name, f.Size, max)
		}
	}
	if n := p.Size(); n > lim.Total {
		return fmt.Errorf("%d bytes as a bundle, at most %d", n, lim.Total)
	}
	return nil
}

// Size is the package's bundle size.
func (p *Package) Size() int64 { return pkgdist.BundleSize(Magic, p.Files) }

// WriteTo writes the package's bundle to w (a file whose size changed since FolderPackage is an error).
func (p *Package) WriteTo(w io.Writer) (int64, error) {
	return pkgdist.WriteBundle(w, Magic, Version, p.Files)
}

// Hash is the package's bundle SHA-256 and size.
func (p *Package) Hash() ([32]byte, int64, error) {
	return pkgdist.HashBundle(Magic, Version, p.Files)
}

// Unpack reads a mod bundle from r into dir, a new folder (pkgdist.Unpack with Format: every bound before the bytes
// it governs). On an error dir may hold part of the package: the caller removes it.
func Unpack(r io.Reader, dir string, lim pkgdist.Limits) (*pkgdist.Unpacked, error) {
	return pkgdist.Unpack(Format, r, dir, lim)
}
