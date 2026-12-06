// Package skindist is skin delivery: a server hands the custom skins it offers to its players' Start-Clients, and a
// Start-Client checks a received package with the skin compiler, builds it from the player's own game files, keeps it
// only when the build is the server's version, and leaves the install to its next start (the setup, SKINDIST2).
//
// A package travels as a bundle of pkgdist's shape (format "DGSK" 1, shared with map delivery): "DGSK", a version
// byte, a file count (u16, big-endian), then per file a name length (u16), the name and a size (u32) with the bytes,
// in byte order of the names. What travels is the packed package (skinc pack): a dropped-in texture as its
// difference to the player's base texture, so no picture of the game's is in it; nothing that runs. The names are the
// compiler's own allow-list (CheckName: skinc.CheckFile), so a bundle can't name a file the compiler wouldn't read, a
// folder outside the package's or delivered.txt.
package skindist

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinlimit"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
)

// Magic and Version open a skin bundle.
const (
	Magic   = "DGSK"
	Version = 1
)

// MaxNameLen is a file name's longest length in a bundle (checked before the name is read): a folder, "/" and a file
// name, each at most skinc.MaxFileName (skinc.CheckFile checks the parts).
const MaxNameLen = 2*skinc.MaxFileName + 1

// DefaultLimits are Start-Client's and dgserver's bounds of a skin package: the compiler's (64 files, a JSON file
// 1 MB, the files together 64 MB, a PNG 4096 a side) with room for the bundle's heads; from one server at most 32
// kept packages and 1 GB, in all 96 and 3 GB (a player's own packages don't count).
func DefaultLimits() pkgdist.Limits {
	return pkgdist.Limits{Files: skinlimit.Files, JSON: skinlimit.JSONBytes, File: skinlimit.Bytes,
		Total: skinlimit.Bytes + skinlimit.BundleHead, Side: skinlimit.Side,
		ServerPackages: MaxSkins, ServerBytes: skinlimit.ServerKeptBytes, FolderPackages: skinlimit.FolderPackages,
		FolderBytes: skinlimit.FolderBytes}
}

// MaxSkins is the most skins a server's list may name (and keep in a player's skins folder).
const MaxSkins = skinlimit.ServerSkins

// CheckName says whether name may be a file of a skin bundle. The allowed set is the compiler's own: skinc.CheckFile,
// the rule skinc.Load applies to every file of a package folder (the names, the format's folders, the kinds it reads),
// so a bundle carries exactly what format 1 reads and a later format (SKINGEO's parts/*.glb) opens it here with no
// second list. On top, the disk's own rules, which only narrow it: no part ending with a dot (Windows drops it), no
// Windows device name (CON, NUL, COM1, LPT9, any extension), and never delivered.txt (the delivery's marker, which
// skinc skips rather than refuses).
func CheckName(name string) error {
	if len(name) > MaxNameLen {
		return fmt.Errorf("file name %.40q…: longer than %d characters", name, MaxNameLen)
	}
	if name == skinset.MarkerFile {
		return fmt.Errorf("file name %q: the delivery's own marker", name)
	}
	for _, p := range strings.Split(name, "/") {
		if strings.HasSuffix(p, ".") {
			return fmt.Errorf("file name %q: a part ending with a dot", name)
		}
		if pkgdist.DeviceName(p) {
			return fmt.Errorf("file name %q: a Windows device name", name)
		}
	}
	if _, rule, err := skinc.CheckFile(name); err != nil {
		return fmt.Errorf("file name %v (%s): no other file travels", err, rule)
	}
	return nil
}

// isJSON is the compiler's kind of a file (a name CheckName passed): JSON (bound Limits.JSON), a .glb (glbKind) or PNG.
func isJSON(name string) bool { json, _, _ := skinc.CheckFile(name); return json }

// glbHead is a glTF binary file's first 8 bytes: the magic "glTF" and container version 2 (little-endian).
var glbHead = []byte{'g', 'l', 'T', 'F', 2, 0, 0, 0}

// glbKind is SKINGEO's parts/*.glb in a bundle: at most skins.MaxGLBBytes (16 MB), starting with glbHead. Its
// content is the compiler's to judge (the strict reader, setup/glb, with its own caps) when the delivery verifies
// the build; the bundle only bounds its size and checks its head before writing it.
func glbKind(name string) (int64, []byte, bool) {
	if strings.HasSuffix(strings.ToLower(name), ".glb") {
		return skins.MaxGLBBytes, glbHead, true
	}
	return 0, nil, false
}

// ErrBundle marks a skin bundle refused for its content (a bound, a name, the format, the compiler's rules, the
// version), as against a failed transfer.
var ErrBundle = errors.New("the skin package is refused")

// Format is the skin package's bundle for pkgdist: no file first, an empty package allowed (a skin of its own with
// the base's look).
var Format = pkgdist.Format{Magic: Magic, Version: Version, Noun: "skin", MaxName: MaxNameLen, CheckName: CheckName,
	MinFiles: 0, IsJSON: isJSON, Binary: glbKind, Err: ErrBundle}

// Package is a skin package's files ready to be bundled: its name and the files by name (with "/"), in memory.
type Package struct {
	Name  string
	Files map[string][]byte
}

// Names are the package's file names in the bundle's order (byte order).
func (p *Package) Names() []string {
	out := make([]string, 0, len(p.Files))
	for n := range p.Files {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (p *Package) sources() []pkgdist.Source {
	var out []pkgdist.Source
	for _, n := range p.Names() {
		out = append(out, pkgdist.BytesSource(n, p.Files[n]))
	}
	return out
}

// Check says whether the package fits a bundle within lim: every name (CheckName), the count, each size and the whole.
func (p *Package) Check(lim pkgdist.Limits) error {
	if len(p.Files) > lim.Files {
		return fmt.Errorf("%d files, at most %d", len(p.Files), lim.Files)
	}
	for _, n := range p.Names() {
		if err := CheckName(n); err != nil {
			return err
		}
		max := lim.File
		if Format.IsJSON(n) {
			max = lim.JSON
		} else if gm, _, ok := glbKind(n); ok {
			max = min(gm, lim.File)
		}
		if int64(len(p.Files[n])) > max {
			return fmt.Errorf("%s: %d bytes, at most %d", n, len(p.Files[n]), max)
		}
	}
	if n := p.Size(); n > lim.Total {
		return fmt.Errorf("%d bytes as a bundle, at most %d", n, lim.Total)
	}
	return nil
}

// Size is the package's bundle size.
func (p *Package) Size() int64 { return pkgdist.BundleSize(Magic, p.sources()) }

// WriteTo writes the package's bundle to w.
func (p *Package) WriteTo(w io.Writer) (int64, error) {
	return pkgdist.WriteBundle(w, Magic, Version, p.sources())
}

// Hash is the package's bundle SHA-256 and size.
func (p *Package) Hash() ([32]byte, int64, error) {
	return pkgdist.HashBundle(Magic, Version, p.sources())
}

// Unpack reads a skin bundle from r into dir, a new folder (pkgdist.Unpack with Format: every bound before the bytes
// it governs, CheckName, no two names alike ignoring case, PNG heads, nothing after the last file). On an error dir
// may hold part of the package: the caller removes it.
func Unpack(r io.Reader, dir string, lim pkgdist.Limits) (*pkgdist.Unpacked, error) {
	return pkgdist.Unpack(Format, r, dir, lim)
}
