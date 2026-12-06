// Package mapdist is map delivery: a server hands the map packages it offers to the players who need them, and a
// player's Start-Client checks a received package, puts it into its maps folder and leaves the compile to its setup.
//
// A package travels as a bundle (format "DGMP" 1): "DGMP", a version byte, a file count (u16, big-endian), then per
// file a name length (u16), the name (a relative path with "/") and a size (u32) followed by the bytes; map.json first,
// then the PNGs its map names (mapc.PackageFiles) in name order. The bundle is deterministic, so its SHA-256 says
// whether two packages are the same. Nothing else travels: no game bytes (a package names shipped assets by name and
// the client compiles them from its own copy) and nothing that runs.
//
// The receiver treats every byte as untrusted: Unpack bounds the file count, each file, the whole, the pictures' sides
// and the names (no path leaves the folder, no Windows device name, no two names alike) before it writes anything.
// The bundle's reader and writer, the bounds and the delivery loop's pieces are pkgdist's, shared with skin delivery
// (skindist).
package mapdist

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/mapc"
)

// Magic and Version open a bundle.
const (
	Magic   = "DGMP"
	Version = 1
)

// Limits bound a bundle (pkgdist.Limits; JSON is map.json's bound). The receiver's are what protects it; the sender
// checks the same before serving.
type Limits = pkgdist.Limits

// DefaultLimits are Start-Client's and dgserver's defaults: 64 files, map.json up to 4 MB, a PNG up to
// mapc.MaxPictureTileBytes and mapc.MaxPicture pixels a side, 512 MB a package (a 2 x 2 x 4096 painted ground is
// about 70 MB); 16 packages and 2 GB from one server, 64 and 8 GB in all.
func DefaultLimits() Limits {
	return Limits{Files: 64, JSON: 4 << 20, File: mapc.MaxPictureTileBytes, Total: 512 << 20, Side: mapc.MaxPicture,
		ServerPackages: 16, ServerBytes: 2 << 30, FolderPackages: 64, FolderBytes: 8 << 30}
}

// MaxNameLen and MaxNameParts bound a file's name in a bundle.
const (
	MaxNameLen   = 160
	MaxNameParts = 4
)

var namePart = regexp.MustCompile(`^[A-Za-z0-9_\-][A-Za-z0-9_.\-]*$`)

// CheckName says whether name may be a file of a bundle: mapc.FileName, or a clean relative .png path inside the
// package (mapc.PackagePath) of at most MaxNameParts parts and MaxNameLen characters, each part of A-Z a-z 0-9 _ - .
// not starting with a dot or ending with one, and no Windows device name.
func CheckName(name string) error {
	if name == mapc.FileName {
		return nil
	}
	if len(name) > MaxNameLen {
		return fmt.Errorf("file name %.40q…: longer than %d characters", name, MaxNameLen)
	}
	if err := mapc.PackagePath(name, ".png"); err != nil {
		return fmt.Errorf("file name %q: %v", name, err)
	}
	parts := strings.Split(name, "/")
	if len(parts) > MaxNameParts {
		return fmt.Errorf("file name %q: more than %d folder levels", name, MaxNameParts)
	}
	for _, p := range parts {
		if !namePart.MatchString(p) || strings.HasSuffix(p, ".") {
			return fmt.Errorf("file name %q: each part only A-Z a-z 0-9 _ - . and not starting or ending with a dot", name)
		}
		if pkgdist.DeviceName(p) {
			return fmt.Errorf("file name %q: a Windows device name", name)
		}
	}
	return nil
}

// Package is a map package on disk, ready to be bundled: its folder, its map and its files (map.json first) with their
// sizes when it was read.
type Package struct {
	Dir   string
	Map   *mapc.Map
	Files []string
	Sizes []int64
}

// ReadPackage reads the package in dir for a bundle: map.json and the PNGs its map names, each there, each name a
// bundle's (CheckName) and every size within lim.
func ReadPackage(dir string, lim Limits) (*Package, error) {
	m, err := mapc.Load(dir)
	if err != nil {
		return nil, err
	}
	p := &Package{Dir: dir, Map: m, Files: append([]string{mapc.FileName}, mapc.PackageFiles(m)...)}
	if len(p.Files) > lim.Files {
		return nil, fmt.Errorf("%d files, at most %d", len(p.Files), lim.Files)
	}
	for _, f := range p.Files {
		if err := CheckName(f); err != nil {
			return nil, err
		}
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f)))
		if err != nil {
			return nil, fmt.Errorf("%s: %v", f, err)
		}
		if !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: not a file", f)
		}
		max := lim.File
		if f == mapc.FileName {
			max = lim.JSON
		}
		if st.Size() > max {
			return nil, fmt.Errorf("%s: %d bytes, at most %d", f, st.Size(), max)
		}
		p.Sizes = append(p.Sizes, st.Size())
	}
	if n := p.Size(); n > lim.Total {
		return nil, fmt.Errorf("%d bytes as a bundle, at most %d", n, lim.Total)
	}
	return p, nil
}

func (p *Package) sources() []pkgdist.Source {
	out := make([]pkgdist.Source, len(p.Files))
	for i, f := range p.Files {
		out[i] = pkgdist.FileSource(p.Dir, f, p.Sizes[i])
	}
	return out
}

// Size is the package's bundle size.
func (p *Package) Size() int64 { return pkgdist.BundleSize(Magic, p.sources()) }

// WriteTo writes the package's bundle to w, the files read again; a file whose size changed since ReadPackage is an
// error (the bundle would not be the one announced).
func (p *Package) WriteTo(w io.Writer) (int64, error) {
	return pkgdist.WriteBundle(w, Magic, Version, p.sources())
}

// Hash is the package's bundle SHA-256 and size.
func (p *Package) Hash() ([32]byte, int64, error) {
	return pkgdist.HashBundle(Magic, Version, p.sources())
}

// ErrBundle marks a bundle refused for its content (a bound, a name, the format), as against a failed read.
var ErrBundle = errors.New("the map package is refused")

// Format is the map package's bundle for pkgdist: map.json first, then PNGs.
var Format = pkgdist.Format{Magic: Magic, Version: Version, Noun: "map", MaxName: MaxNameLen, CheckName: CheckName,
	First: mapc.FileName, MinFiles: 1, IsJSON: func(name string) bool { return path.Ext(name) == ".json" }, Err: ErrBundle}

// pngSignature is a PNG's first eight bytes.
var pngSignature = pkgdist.PNGSignature

// Unpacked is what Unpack read: the files' names (map.json first, as sent), the bundle's SHA-256 and its size.
type Unpacked = pkgdist.Unpacked

// Unpack reads a bundle from r into dir, a new folder (it must not exist), checking every bound of lim before the
// bytes it governs are written: the head, the file count, each name (CheckName, map.json exactly once and first, no
// two names equal ignoring case), each size (map.json lim.JSON, a PNG lim.File, the whole lim.Total), a PNG's
// signature, first chunk and sides (lim.Side) from its first bytes, and nothing after the last file. On an error dir
// may hold part of the package: the caller removes it.
func Unpack(r io.Reader, dir string, lim Limits) (*Unpacked, error) {
	return pkgdist.Unpack(Format, r, dir, lim)
}
