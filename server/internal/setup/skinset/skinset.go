// Package skinset is the on-disk contract of the custom skins between the setup, the server, the delivery and the
// skin guard: which skin packages a game copy is built from, and what a copy holds.
//
// Three files, one line format (a "# " line is a comment; "format 1" first; then key lines):
//
//	<copy>\game\DG_CustomSkins.txt     the record of a game copy (player copy or match-host copy): every custom skin the
//	                                   setup built into it, in the set's order, with its version (skinc's per-skin
//	                                   SHA-256); "server <name>" in a player copy whose set holds a server's delivered
//	                                   skins. Written last by the setup, removed first when the set changes, so a copy
//	                                   whose build stopped half-way has none (ReadCopy: not ok).
//	skins\last_server.txt              beside Start-Client (the skins folder): the skins of the server last logged in to
//	                                   that offers skins, with the server's versions. Written by the delivery (SKINDIST1:
//	                                   WriteSet after the login's switch, only for a server that offers skins), read by
//	                                   Start-Client's setup (ForPlayer).
//	skins\<name>\delivered.txt         a package the delivery put there (Marker: the server, the bundle's SHA-256, the
//	                                   version); without it a folder is the player's own. The compiler ignores the file.
//
// The package has no dependency besides the standard library, so the tunnel, dgserver and the launchers read the
// records without the compiler.
package skinset

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// FolderName is the skins folder beside the programs (Start-Server's packages, Start-Client's own and delivered ones).
const FolderName = "skins"

// MarkerFile marks a package the delivery put into the skins folder (Marker); skinc ignores it.
const MarkerFile = "delivered.txt"

// ServerFile is the skins folder's record of the server last logged in to that offers skins (a Set with Server).
const ServerFile = "last_server.txt"

// RecordRel is a game copy's record of its installed skins, relative to the copy (the folder with game\).
const RecordRel = "game/DG_CustomSkins.txt"

// RecordName is the record's file name in the copy's game folder (the folder of Dawngate.exe).
const RecordName = "DG_CustomSkins.txt"

// Format is the files' format number.
const Format = 1

// maxFile bounds what is read of a record or marker.
const maxFile = 64 << 10

var (
	nameRE    = regexp.MustCompile(`\A[a-z][a-z0-9_]{0,47}\z`)
	versionRE = regexp.MustCompile(`\A[0-9a-f]{64}\z`)
)

// ValidName says whether s can be a skin's name (skinc's syntax: lower case a-z, 0-9 and _, a letter first, at most
// 48 characters, no __, no _ at the end).
func ValidName(s string) bool {
	return nameRE.MatchString(s) && !strings.Contains(s, "__") && !strings.HasSuffix(s, "_")
}

// ValidVersion says whether s is a version: a SHA-256 in lower-case hex.
func ValidVersion(s string) bool { return versionRE.MatchString(s) }

// Skin is one skin of a set: its name and version.
type Skin struct {
	Name    string
	Version string
}

// Short is the version's first 16 digits (the setup's and the server's lines).
func (s Skin) Short() string {
	if len(s.Version) < 16 {
		return s.Version
	}
	return s.Version[:16]
}

// Set is a list of skins with their versions, in order (the five-skin cap's order), and the server it came from ("":
// none, or not known).
type Set struct {
	Server string
	Skins  []Skin
}

// Names are the set's names in order.
func (s Set) Names() []string {
	out := make([]string, len(s.Skins))
	for i, k := range s.Skins {
		out[i] = k.Name
	}
	return out
}

// Version is a skin's version in the set ("" when the set lacks it).
func (s Set) Version(name string) string {
	for _, k := range s.Skins {
		if k.Name == name {
			return k.Version
		}
	}
	return ""
}

// Equal says whether two sets hold the same skins in the same order with the same versions (the server line aside).
func (s Set) Equal(o Set) bool {
	if len(s.Skins) != len(o.Skins) {
		return false
	}
	for i := range s.Skins {
		if s.Skins[i] != o.Skins[i] {
			return false
		}
	}
	return true
}

// Describe is the set for a line: "a (1234abcd…), b (…)" or "none".
func (s Set) Describe() string {
	if len(s.Skins) == 0 {
		return "none"
	}
	parts := make([]string, len(s.Skins))
	for i, k := range s.Skins {
		parts[i] = k.Name + " " + k.Short()
	}
	return strings.Join(parts, ", ")
}

// Text is the set as a file: the comment lines (each prefixed with "# "), "format 1", "server <name>" when it has
// one, a "skin <name> <version>" line per skin.
func (s Set) Text(comment ...string) []byte {
	var b bytes.Buffer
	for _, c := range comment {
		b.WriteString("# " + c + "\n")
	}
	fmt.Fprintf(&b, "format %d\n", Format)
	if s.Server != "" {
		b.WriteString("server " + s.Server + "\n")
	}
	for _, k := range s.Skins {
		b.WriteString("skin " + k.Name + " " + k.Version + "\n")
	}
	return b.Bytes()
}

// ParseSet reads a set's file: "format 1" first (after comments and empty lines), at most one "server" line (any
// printable text), "skin <name> <version>" lines (each name once, valid names and versions); anything else is an
// error.
func ParseSet(b []byte) (Set, error) {
	var s Set
	seen := map[string]bool{}
	err := lines(b, func(key, val string) error {
		switch key {
		case "server":
			if s.Server != "" {
				return errors.New("server twice")
			}
			s.Server = val
		case "skin":
			name, ver, ok := strings.Cut(val, " ")
			if !ok || !ValidName(name) || !ValidVersion(ver) {
				return fmt.Errorf("not a skin line (skin <name> <version>): %q", val)
			}
			if seen[name] {
				return fmt.Errorf("skin %s twice", name)
			}
			seen[name] = true
			s.Skins = append(s.Skins, Skin{name, ver})
		default:
			return fmt.Errorf("unknown line %q", key)
		}
		return nil
	})
	return s, err
}

// lines parses the common format: comments, "format 1" first, then key lines handed to each.
func lines(b []byte, each func(key, val string) error) error { return linesMax(b, maxFile, each) }

// linesMax is lines for a file of at most max bytes.
func linesMax(b []byte, max int, each func(key, val string) error) error {
	if len(b) > max {
		return fmt.Errorf("larger than %d KB", max>>10)
	}
	if !utf8Printable(b) {
		return errors.New("not printable UTF-8 text")
	}
	sc := bufio.NewScanner(bytes.NewReader(b))
	format := false
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		if !format {
			if key != "format" || val != fmt.Sprint(Format) {
				return fmt.Errorf("line %d: format %d expected first, not %q", n, Format, line)
			}
			format = true
			continue
		}
		if val == "" {
			return fmt.Errorf("line %d: %q without a value", n, key)
		}
		if err := each(key, val); err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
	}
	if !format {
		return errors.New("no format line")
	}
	return sc.Err()
}

func utf8Printable(b []byte) bool {
	for _, r := range string(b) {
		if r == '�' || (r < 0x20 && r != '\n' && r != '\r' && r != '\t') || r == 0x7F {
			return false
		}
	}
	return true
}

// readSet reads a set's file: ok false when there is none.
func readSet(path string) (Set, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Set{}, false, nil
	}
	if err != nil {
		return Set{}, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return Set{}, false, err
	}
	s, err := ParseSet(b)
	if err != nil {
		return Set{}, false, fmt.Errorf("%s: %w", path, err)
	}
	return s, true, nil
}

// writeFile writes b to path through path.partial and a rename (never half-written).
func writeFile(path string, b []byte) error {
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// --- a game copy's record

// RecordComment are the record's comment lines.
var RecordComment = []string{
	"The custom skins built into this game copy by its setup: name and version (the SHA-256 of the skin's build alone).",
	"Written by the setup after every skin of the set is in; removed first when the set changes.",
}

// RecordPath is a copy's record (copy: the folder with game\, such as Dawngate-Data\client\Dawngate).
func RecordPath(copy string) string { return filepath.Join(copy, filepath.FromSlash(RecordRel)) }

// ReadCopy reads a copy's record (copy: the folder with game\). ok false: no record, so the copy holds no skin that a
// setup of this release recorded (a copy set up before the record existed, or one whose skins' build stopped
// half-way); the caller treats it as holding none. An unreadable or broken record is the error.
func ReadCopy(copy string) (Set, bool, error) { return readSet(RecordPath(copy)) }

// ReadGame reads the record of the copy whose game folder (the folder of Dawngate.exe) is game: dgserver's way from
// --gms-dir's resolved exe.
func ReadGame(game string) (Set, bool, error) { return readSet(filepath.Join(game, RecordName)) }

// WriteCopy writes a copy's record (the setup's last step of a set).
func WriteCopy(copy string, s Set) error {
	return writeFile(RecordPath(copy), s.Text(RecordComment...))
}

// RemoveCopy removes a copy's record (the setup's first step of a changed set) and its fallback table with it
// (SKINFALL: the table is bound to the record's versions); none there is fine.
func RemoveCopy(copy string) error {
	err := os.Remove(RecordPath(copy))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if ferr := RemoveFallback(copy); err == nil {
		err = ferr
	}
	return err
}

// --- the skins folder's record of the last server

// ServerComment are the last server record's comment lines.
var ServerComment = []string{
	"The custom skins of the server Start-Client last logged in to that offers skins, with that server's versions.",
	"Written by Start-Client's skin delivery; the next start builds these skins (and your own folders) into the game.",
}

// ReadServer reads the skins folder's record of the server last logged in to that offers skins (dir: the skins
// folder). ok false: none (no such server yet, or the delivery is off).
func ReadServer(dir string) (Set, bool, error) { return readSet(filepath.Join(dir, ServerFile)) }

// WriteServer writes the record of the server last logged in to that offers skins (the delivery's call, SKINDIST1,
// after the login's switch to a server whose manifest names at least one skin; a server offering none leaves the
// record as it is). s.Server names the server (the delivery's name for it, as in the markers).
func WriteServer(dir string, s Set) error {
	if s.Server == "" || strings.ContainsAny(s.Server, "\r\n") {
		return errors.New("skinset: the last server record needs the server's name on one line")
	}
	if len(s.Skins) == 0 {
		return errors.New("skinset: a server that offers no skins leaves the record as it is")
	}
	for _, k := range s.Skins {
		if !ValidName(k.Name) || !ValidVersion(k.Version) {
			return fmt.Errorf("skinset: %q %q is no skin and version", k.Name, k.Version)
		}
	}
	return writeFile(filepath.Join(dir, ServerFile), s.Text(ServerComment...))
}

// --- a delivered package's marker

// Marker is a delivered package's delivered.txt: the server it came from, the skin, the bundle's SHA-256 and the
// version the server gave (and the delivery's build reproduced).
type Marker struct {
	Server, Skin, Package, Version string
}

// MarkerText is a marker's file (the delivery writes it into the package folder before the folder is moved in).
func MarkerText(m Marker, now time.Time) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# This skin package was downloaded by Start-Client from the server %s on %s.\n", m.Server,
		now.UTC().Format("2006-01-02 15:04 MST"))
	b.WriteString("# Start-Client replaces it when a server you log in to offers another version of it; delete this file to " +
		"keep it as your own.\n")
	fmt.Fprintf(&b, "format %d\nserver %s\nskin %s\npackage %s\nversion %s\n", Format, m.Server, m.Skin, m.Package, m.Version)
	return b.Bytes()
}

// ParseMarker reads a marker: server (text), skin (a name), package and version (SHA-256 in hex), each once.
func ParseMarker(b []byte) (Marker, error) {
	var m Marker
	seen := map[string]bool{}
	err := lines(b, func(key, val string) error {
		if seen[key] {
			return fmt.Errorf("%s twice", key)
		}
		seen[key] = true
		switch key {
		case "server":
			m.Server = val
		case "skin":
			if !ValidName(val) {
				return fmt.Errorf("not a skin name: %q", val)
			}
			m.Skin = val
		case "package", "version":
			if !ValidVersion(val) {
				return fmt.Errorf("%s: not a SHA-256: %q", key, val)
			}
			if key == "package" {
				m.Package = val
			} else {
				m.Version = val
			}
		default:
			return fmt.Errorf("unknown line %q", key)
		}
		return nil
	})
	if err == nil && (m.Server == "" || m.Skin == "" || m.Version == "") {
		err = errors.New("a marker names the server, the skin and the version")
	}
	return m, err
}

// Delivered says whether the package folder dir came by delivery (it has a MarkerFile) and, when the marker reads,
// what it says (a marker that doesn't read still marks the folder delivered: m is zero, err says why).
func Delivered(dir string) (m Marker, delivered bool, err error) {
	path := filepath.Join(dir, MarkerFile)
	st, err := os.Lstat(path)
	if err != nil {
		return Marker{}, false, nil
	}
	if !st.Mode().IsRegular() || st.Size() > maxFile {
		return Marker{}, true, fmt.Errorf("%s: not a marker file", path)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Marker{}, true, err
	}
	m, err = ParseMarker(b)
	if err != nil {
		return Marker{}, true, fmt.Errorf("%s: %w", path, err)
	}
	return m, true, nil
}
