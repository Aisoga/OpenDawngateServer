package skindist

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"dawngate/server/internal/setup/skinset"
)

// Paths on the server's HTTP port (dgserver's web.SkinPackagesPath and web.SkinPackagePrefix; repeated here so that
// the client side needs no web import).
const (
	ManifestPath  = "dawngate/skinpkgs.txt"
	PackagePrefix = "dawngate/skinpkg/"
)

// Entry is a list's line: a skin the server hands out, its bundle's size and SHA-256, and its version (the SHA-256 of
// its build, skinc's, as the host copy's record has it).
type Entry struct {
	Name    string
	Size    int64
	SHA256  [32]byte
	Version string
}

// Short is the bundle hash's first 8 hex digits, for the log.
func (e Entry) Short() string { return hex.EncodeToString(e.SHA256[:4]) }

// FormatManifest is the list's text (web.SkinPackagesPath): a line "<name> <size> <sha256 hex> <version>" per entry,
// in the given order (the server's: its record's, the five-skin cap's).
func FormatManifest(entries []Entry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "%s %d %s %s\n", e.Name, e.Size, hex.EncodeToString(e.SHA256[:]), e.Version)
	}
	return b.String()
}

// ParseManifest reads a list, in its order. Every line must be well formed (a skin name, skinset.ValidName; a size of
// at most 4 GB; 64 hex digits; a version, skinset.ValidVersion), at most MaxSkins of them, no name twice; blank lines
// are skipped.
func ParseManifest(text string) ([]Entry, error) {
	var out []Entry
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 4 || !skinset.ValidName(f[0]) {
			return nil, fmt.Errorf("the server's skin list, line %d: not \"<name> <size> <sha256> <version>\"", i+1)
		}
		size, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || size < 0 || size > 1<<32 {
			return nil, fmt.Errorf("the server's skin list, line %d: size %q", i+1, f[1])
		}
		sum, err := hex.DecodeString(f[2])
		if err != nil || len(sum) != 32 || !skinset.ValidVersion(f[3]) {
			return nil, fmt.Errorf("the server's skin list, line %d: not a SHA-256", i+1)
		}
		if seen[f[0]] {
			return nil, fmt.Errorf("the server's skin list names %s twice", f[0])
		}
		if len(out) == MaxSkins {
			return nil, fmt.Errorf("the server's skin list has more than %d skins", MaxSkins)
		}
		seen[f[0]] = true
		e := Entry{Name: f[0], Size: size, Version: f[3]}
		copy(e.SHA256[:], sum)
		out = append(out, e)
	}
	return out, nil
}
