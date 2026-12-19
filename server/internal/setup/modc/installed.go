package modc

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The manifest: game\DG_Mods.txt in a copy, the mods the copy holds (the setup writes it last and removes it first,
// as the skins' record; MOD4 and MOD5 read it), in this grammar:
//
//	# comment lines (only before "format")
//	format 1
//	mod <id> <version> <rankgate> <title>
//	level <base> <variant> <levelId> <scope>
//	noun <base> <variant> <scope>
//	file <path> <sha256>
//	end
//
// one mod block per installed mod (mod, its level lines, noun lines, file lines, end), in id order; fields are
// separated by one space; <rankgate> is 0 or 1; a level line without a variant has "-" for variant, levelId and scope;
// <scope> is "mod" or a SHA-256 (64 lower-case hex digits); <levelId> is decimal; the title is the rest of the line.
// Every line ends with LF (no CR), the file with the last "end"'s LF.

// ManifestRel is the manifest's place in a copy.
const ManifestRel = "game/DG_Mods.txt"

// ManifestFormat is the manifest's format line's number.
const ManifestFormat = 1

// ManifestComment is the comment the setup writes first.
var ManifestComment = []string{"The mods this copy holds, written by the setup (server/internal/setup/modc). Do not edit:",
	"the match host reads it (format 1)."}

// Installed is one mod of a copy's manifest.
type Installed struct {
	ID            string
	Version       string
	NeedsRankGate bool
	Title         string
	Levels        []LevelVariant // Kind is not recorded
	Nouns         []NounVariant
	Files         []InstalledFile
}

// InstalledFile is an extra file the mod put into the copy.
type InstalledFile struct {
	Rel    string
	SHA256 string
}

// Record is a build's manifest entry.
func (b *Built) Record() Installed {
	in := Installed{ID: b.ID, Version: b.Version, NeedsRankGate: b.NeedsRankGate, Title: b.Title,
		Levels: append([]LevelVariant(nil), b.Levels...), Nouns: append([]NounVariant(nil), b.Nouns...)}
	for i := range in.Levels {
		in.Levels[i].Kind = ""
	}
	for _, x := range b.Extra {
		h := sha256.Sum256(x.Data)
		in.Files = append(in.Files, InstalledFile{Rel: x.Rel, SHA256: hex.EncodeToString(h[:])})
	}
	return in
}

// ManifestPath is the manifest of a copy (the folder holding game\).
func ManifestPath(copy string) string { return filepath.Join(copy, filepath.FromSlash(ManifestRel)) }

// ManifestText is the manifest of the mods (in their order), with comment lines first.
func ManifestText(mods []Installed, comment ...string) []byte {
	var b bytes.Buffer
	for _, c := range comment {
		b.WriteString("# " + c + "\n")
	}
	fmt.Fprintf(&b, "format %d\n", ManifestFormat)
	for _, m := range mods {
		rg := 0
		if m.NeedsRankGate {
			rg = 1
		}
		fmt.Fprintf(&b, "mod %s %s %d %s\n", m.ID, m.Version, rg, m.Title)
		for _, l := range m.Levels {
			if l.Variant == "" {
				fmt.Fprintf(&b, "level %s - - -\n", l.Base)
				continue
			}
			fmt.Fprintf(&b, "level %s %s %d %s\n", l.Base, l.Variant, l.LevelID, l.Scope)
		}
		for _, n := range m.Nouns {
			fmt.Fprintf(&b, "noun %s %s %s\n", n.Base, n.Variant, n.Scope)
		}
		for _, f := range m.Files {
			fmt.Fprintf(&b, "file %s %s\n", f.Rel, f.SHA256)
		}
		b.WriteString("end\n")
	}
	return b.Bytes()
}

var (
	sumRE      = regexp.MustCompile(`\A[0-9a-f]{64}\z`)
	recordRE   = regexp.MustCompile(`\A[A-Za-z0-9_]{1,120}\z`)
	decimalRE  = regexp.MustCompile(`\A(0|[1-9][0-9]{0,9})\z`)
	extraRelRE = regexp.MustCompile(`\Agame/Data/DG_Mod_([a-z0-9_]{2,24})(-[a-z0-9_]{1,24})?\.package\z`)
)

// ParseManifest reads a manifest strictly: every rule of the grammar, a variant that is its base's with the mod's
// suffix (a ghost is never listed), a LevelId that is the variant's, an extra file under the mod's own prefix, each
// mod once and in id order.
func ParseManifest(data []byte) ([]Installed, error) {
	if len(data) == 0 || data[len(data)-1] != '\n' {
		return nil, errors.New("modc: the manifest doesn't end with a line end")
	}
	if !utf8.Valid(data) {
		return nil, errors.New("modc: the manifest isn't UTF-8")
	}
	lines := strings.Split(string(data[:len(data)-1]), "\n")
	var out []Installed
	var cur *Installed
	seenFormat := false
	bad := func(n int, format string, a ...any) error {
		return fmt.Errorf("modc: the manifest's line %d: %s", n+1, fmt.Sprintf(format, a...))
	}
	for i, ln := range lines {
		if strings.ContainsAny(ln, "\r\t") || strings.ContainsFunc(ln, func(r rune) bool { return r < 0x20 || r == 0x7F }) {
			return nil, bad(i, "a control character")
		}
		if !seenFormat {
			if strings.HasPrefix(ln, "#") {
				continue
			}
			if ln != fmt.Sprintf("format %d", ManifestFormat) {
				return nil, bad(i, "%q isn't \"format %d\"", ln, ManifestFormat)
			}
			seenFormat = true
			continue
		}
		f := strings.Split(ln, " ")
		switch {
		case f[0] == "mod":
			if cur != nil {
				return nil, bad(i, "a mod line before the last mod's end")
			}
			if len(f) < 5 || !idRE.MatchString(f[1]) || !sumRE.MatchString(f[2]) || (f[3] != "0" && f[3] != "1") {
				return nil, bad(i, "not \"mod <id> <version> <0|1> <title>\"")
			}
			title := strings.Join(f[4:], " ")
			if title == "" || strings.TrimSpace(title) != title || utf8.RuneCountInString(title) > MaxTitle {
				return nil, bad(i, "the title %q", title)
			}
			if n := len(out); n > 0 && out[n-1].ID >= f[1] {
				return nil, bad(i, "the mod %s isn't after %s (id order, each once)", f[1], out[n-1].ID)
			}
			cur = &Installed{ID: f[1], Version: f[2], NeedsRankGate: f[3] == "1", Title: title}
		case cur == nil:
			return nil, bad(i, "%q outside a mod block", ln)
		case f[0] == "level":
			if len(f) != 5 || !recordRE.MatchString(f[1]) {
				return nil, bad(i, "not \"level <base> <variant> <levelId> <scope>\"")
			}
			l := LevelVariant{Base: f[1]}
			if f[2] == "-" {
				if f[3] != "-" || f[4] != "-" {
					return nil, bad(i, "a level without a variant has \"- - -\"")
				}
			} else {
				if f[2] != VariantName(f[1], cur.ID) {
					return nil, bad(i, "the variant %s isn't %s", f[2], VariantName(f[1], cur.ID))
				}
				id, err := strconv.ParseUint(f[3], 10, 32)
				if err != nil || !decimalRE.MatchString(f[3]) || uint32(id) != LevelID(f[2]) {
					return nil, bad(i, "the LevelId %s isn't %s's (%d)", f[3], f[2], LevelID(f[2]))
				}
				if f[4] != ScopeMod && !sumRE.MatchString(f[4]) {
					return nil, bad(i, "the scope %q", f[4])
				}
				l.Variant, l.LevelID, l.Scope = f[2], uint32(id), f[4]
			}
			cur.Levels = append(cur.Levels, l)
		case f[0] == "noun":
			if len(f) != 4 || !recordRE.MatchString(f[1]) || f[2] != VariantName(f[1], cur.ID) ||
				(f[3] != ScopeMod && !sumRE.MatchString(f[3])) {
				return nil, bad(i, "not \"noun <base> <base>_mod_%s <scope>\"", cur.ID)
			}
			cur.Nouns = append(cur.Nouns, NounVariant{Base: f[1], Variant: f[2], Scope: f[3]})
		case f[0] == "file":
			m := extraRelRE.FindStringSubmatch(safeField(f, 1))
			if len(f) != 3 || m == nil || m[1] != cur.ID || !sumRE.MatchString(f[2]) {
				return nil, bad(i, "not \"file game/Data/DG_Mod_%s[-<part>].package <sha256>\"", cur.ID)
			}
			cur.Files = append(cur.Files, InstalledFile{Rel: f[1], SHA256: f[2]})
		case ln == "end":
			out = append(out, *cur)
			cur = nil
		default:
			return nil, bad(i, "%q", ln)
		}
	}
	if !seenFormat {
		return nil, errors.New("modc: the manifest has no format line")
	}
	if cur != nil {
		return nil, fmt.Errorf("modc: the manifest's mod %s has no end", cur.ID)
	}
	return out, nil
}

func safeField(f []string, i int) string {
	if i < len(f) {
		return f[i]
	}
	return ""
}

// ReadInstalled is a copy's manifest: the mods it holds (ok false: no manifest, so no mod).
func ReadInstalled(copy string) ([]Installed, bool, error) {
	b, err := os.ReadFile(ManifestPath(copy))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	m, err := ParseManifest(b)
	if err != nil {
		return nil, false, err
	}
	return m, true, nil
}

// WriteManifest writes a copy's manifest (through a temporary file).
func WriteManifest(copy string, mods []Installed) error {
	p := ManifestPath(copy)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".partial"
	if err := os.WriteFile(tmp, ManifestText(mods, ManifestComment...), 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// RemoveManifest removes a copy's manifest (none is no error).
func RemoveManifest(copy string) error {
	err := os.Remove(ManifestPath(copy))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// ExtraPath is an extra file's place in a copy; "" when the path isn't under a mod's own prefix (it is never
// written or removed).
func ExtraPath(copy, rel string) string {
	if !extraRelRE.MatchString(rel) {
		return ""
	}
	return filepath.Join(copy, filepath.FromSlash(rel))
}
