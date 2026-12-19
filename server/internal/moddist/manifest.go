package moddist

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"dawngate/server/internal/setup/modc"
)

// Paths on the server's HTTP port (dgserver's web.ModPackagesPath and web.ModPackagePrefix; repeated here so that the
// client side needs no web import).
const (
	ManifestPath  = "dawngate/modpkgs.txt"
	PackagePrefix = "dawngate/modpkg/"
)

// Entry is a list's line: a mod the server hands out, its bundle's size and SHA-256, its version (the SHA-256 of its
// build, modc's, as the host copy's manifest game\DG_Mods.txt has it), and the players' texts before the download (the
// launcher's row): its title and its line, the mod's own description (MODTEXT).
type Entry struct {
	ID      string
	Size    int64
	SHA256  [32]byte
	Version string
	Title   string // mod.json's title: 1 to ListTitleMax characters, no control character, no space at its ends
	Line    string // mod.json's description: at most ListLineMax characters, no control character ("": none)
}

// The texts' limits in the list: the mod format's own (modc.MaxTitle; modc.LineMax, a description line's).
const (
	ListTitleMax = modc.MaxTitle
	ListLineMax  = modc.LineMax
)

// Short is the bundle hash's first 8 hex digits, for the log.
func (e Entry) Short() string { return hex.EncodeToString(e.SHA256[:4]) }

// FormatManifest is the list's text (web.ModPackagesPath): a line `<id> <size> <sha256 hex> <version> "<title>"
// "<line>"` per entry, in the given order (the server's: the mods folder's, by id). The two texts are Go-quoted
// (strconv.Quote), so a line stays one line whatever they hold.
func FormatManifest(entries []Entry) string {
	var b strings.Builder
	for _, e := range entries {
		fmt.Fprintf(&b, "%s %d %s %s %s %s\n", e.ID, e.Size, hex.EncodeToString(e.SHA256[:]), e.Version,
			strconv.Quote(e.Title), strconv.Quote(e.Line))
	}
	return b.String()
}

// ListText makes a text fit the list: a control character becomes a space, the ends are trimmed, and a text over max
// characters ends with "…" at max. ParseManifest accepts what it gives (a title needs one character more: the caller
// puts the mod's id in an empty one).
func ListText(s string, max int) string {
	s = strings.ToValidUTF8(s, "?")
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if isListControl(r) {
			return ' '
		}
		return r
	}, s))
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return s
}

// isListControl is modc's control character (C0, DEL, C1).
func isListControl(r rune) bool { return r < 0x20 || r == 0x7F || (r >= 0x80 && r < 0xA0) }

// listQuoted reads one quoted text of a list's line at the start of s: the text and the rest of s. Strict: the quoting
// must be strconv.Quote's own (the bytes FormatManifest writes for that text), valid UTF-8, no control character.
func listQuoted(s string) (text, rest string, ok bool) {
	q, err := strconv.QuotedPrefix(s)
	if err != nil || !strings.HasPrefix(q, `"`) {
		return "", "", false
	}
	text, err = strconv.Unquote(q)
	if err != nil || strconv.Quote(text) != q || !utf8.ValidString(text) || strings.ContainsFunc(text, isListControl) {
		return "", "", false
	}
	return text, s[len(q):], true
}

var (
	idRE      = regexp.MustCompile(`\A[a-z0-9_]{2,24}\z`)
	versionRE = regexp.MustCompile(`\A[0-9a-f]{64}\z`)
)

// ValidID says whether s is a mod id (modc's rule: a-z 0-9 _, 2-24 characters, no "_mod_", not starting "mod_").
func ValidID(s string) bool {
	return idRE.MatchString(s) && !strings.Contains(s, modc.VariantSep) && !strings.HasPrefix(s, "mod_")
}

// ValidVersion says whether s is a build's version: 64 lower-case hex digits.
func ValidVersion(s string) bool { return versionRE.MatchString(s) }

// ParseManifest reads a list, in its order. Every line must be well formed: a mod id (ValidID), a size of at most
// MaxBytes, 64 hex digits, a version (ValidVersion), each followed by one space, then the title and the line, each
// quoted as FormatManifest quotes it and apart by one space (the title 1 to ListTitleMax characters without a space at
// its ends, the line at most ListLineMax; no control character in either); at most MaxMods lines, no id twice; blank
// lines are skipped.
func ParseManifest(text string) ([]Entry, error) {
	var out []Entry
	seen := map[string]bool{}
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		f := strings.SplitN(line, " ", 5)
		if len(f) != 5 || !ValidID(f[0]) {
			return nil, fmt.Errorf("the server's mod list, line %d: not \"<id> <size> <sha256> <version> \\\"<title>\\\" "+
				"\\\"<line>\\\"\"", i+1)
		}
		title, rest, ok := listQuoted(f[4])
		var about string
		if ok {
			rest, ok = strings.CutPrefix(rest, " ")
		}
		if ok {
			about, rest, ok = listQuoted(rest)
		}
		if !ok || rest != "" {
			return nil, fmt.Errorf("the server's mod list, line %d: not a quoted title and line", i+1)
		}
		if n := utf8.RuneCountInString(title); n == 0 || n > ListTitleMax || strings.TrimSpace(title) != title {
			return nil, fmt.Errorf("the server's mod list, line %d: the title has %d characters or a space at its ends "+
				"(1 to %d)", i+1, n, ListTitleMax)
		}
		if n := utf8.RuneCountInString(about); n > ListLineMax {
			return nil, fmt.Errorf("the server's mod list, line %d: the line has %d characters (at most %d)", i+1, n,
				ListLineMax)
		}
		size, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || size < 0 || size > MaxBytes {
			return nil, fmt.Errorf("the server's mod list, line %d: size %q", i+1, f[1])
		}
		sum, err := hex.DecodeString(f[2])
		if err != nil || len(sum) != 32 || !ValidVersion(f[3]) {
			return nil, fmt.Errorf("the server's mod list, line %d: not a SHA-256", i+1)
		}
		if seen[f[0]] {
			return nil, fmt.Errorf("the server's mod list names %s twice", f[0])
		}
		if len(out) == MaxMods {
			return nil, fmt.Errorf("the server's mod list has more than %d mods", MaxMods)
		}
		seen[f[0]] = true
		e := Entry{ID: f[0], Size: size, Version: f[3], Title: title, Line: about}
		copy(e.SHA256[:], sum)
		out = append(out, e)
	}
	return out, nil
}
