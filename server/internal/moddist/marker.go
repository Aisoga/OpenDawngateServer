package moddist

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// The delivery's records live outside the mods' own folders, since modc.Check refuses any file a mod doesn't know:
// mods\.delivered\<id>.txt is a delivered mod's marker (the server it came from, its bundle's SHA-256 and the version
// the server gave and the build reproduced), and mods\.delivered\last_server.txt the last server's list (the setup
// without the launcher builds that server's mods). modc.ReadFolder skips folders whose names start with a dot.
const (
	// IncomingDir is where a mod is unpacked and checked before it is moved in (pkgdist.IncomingDir).
	IncomingDir = ".incoming"
	// MarkerDir holds the markers and the last server's list.
	MarkerDir = ".delivered"
	// ServerFile is the last server's list in MarkerDir.
	ServerFile = "last_server.txt"
)

// maxRecord bounds a marker's or the last server list's bytes when read.
const maxRecord = 16 << 10

// Marker is a delivered mod's marker.
type Marker struct {
	Server  string // the server's name for the lines (one line, no control character)
	ID      string
	Package [32]byte // the bundle's SHA-256
	Version string
	// Installing marks the install's first step (MOD6FIX): written before the folder is moved in, rewritten without it
	// after. A folder that still has it at the next start was left by a crash and is removed (Leftovers); until then it
	// counts as delivered while its files are the package's, as any delivered mod does.
	Installing bool
}

// MarkerPath is mod id's marker in the mods folder modsDir.
func MarkerPath(modsDir, id string) string { return filepath.Join(modsDir, MarkerDir, id+".txt") }

// MarkerText is a marker's file.
func MarkerText(m Marker, now time.Time) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "# The mod %s was downloaded by Start-Client from the server %s on %s.\n", m.ID, m.Server,
		now.UTC().Format("2006-01-02 15:04 MST"))
	b.WriteString("# Start-Client replaces it when a server offers another version; a mod folder you change becomes your own.\n")
	if m.Installing {
		b.WriteString("# Being installed: if this line stays, Start-Client's next start removes the half-installed mod.\n")
	}
	fmt.Fprintf(&b, "format 1\nserver %s\nmod %s\npackage %s\nversion %s\n", m.Server, m.ID,
		hex.EncodeToString(m.Package[:]), m.Version)
	if m.Installing {
		b.WriteString("state installing\n")
	}
	return b.Bytes()
}

// ParseMarker reads a marker strictly: format 1, server (text), mod (an id), package and version (SHA-256 in hex),
// each once, and at most one "state installing" (Marker.Installing); comment lines start with "#".
func ParseMarker(b []byte) (Marker, error) {
	var m Marker
	if len(b) > maxRecord {
		return m, errors.New("too large")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		if seen[key] {
			return Marker{}, fmt.Errorf("%s twice", key)
		}
		seen[key] = true
		switch key {
		case "format":
			if val != "1" {
				return Marker{}, fmt.Errorf("format %q", val)
			}
		case "server":
			if val == "" || strings.ContainsFunc(val, isControl) {
				return Marker{}, errors.New("server: not one line of text")
			}
			m.Server = val
		case "mod":
			if !ValidID(val) {
				return Marker{}, fmt.Errorf("not a mod id: %q", val)
			}
			m.ID = val
		case "package":
			raw, err := hex.DecodeString(val)
			if err != nil || len(raw) != 32 || !ValidVersion(val) {
				return Marker{}, fmt.Errorf("package: not a SHA-256: %q", val)
			}
			copy(m.Package[:], raw)
		case "version":
			if !ValidVersion(val) {
				return Marker{}, fmt.Errorf("version: not a SHA-256: %q", val)
			}
			m.Version = val
		case "state":
			if val != "installing" {
				return Marker{}, fmt.Errorf("state %q", val)
			}
			m.Installing = true
		default:
			return Marker{}, fmt.Errorf("unknown line %q", key)
		}
	}
	if m.Server == "" || m.ID == "" || m.Version == "" || !seen["package"] {
		return Marker{}, errors.New("a marker names the server, the mod, the package and the version")
	}
	return m, nil
}

func isControl(r rune) bool { return r < 0x20 || r == 0x7F }

// writeFile writes path whole through path.tmp renamed over it.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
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

// WriteMarker writes mod m.ID's marker into the mods folder.
func WriteMarker(modsDir string, m Marker, now time.Time) error {
	return writeFile(MarkerPath(modsDir, m.ID), MarkerText(m, now))
}

// ReadMarker reads mod id's marker (false: none, or one that doesn't read: the folder is then the player's own).
func ReadMarker(modsDir, id string) (Marker, bool) {
	p := MarkerPath(modsDir, id)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxRecord {
		return Marker{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return Marker{}, false
	}
	m, err := ParseMarker(b)
	if err != nil || m.ID != id {
		return Marker{}, false
	}
	return m, true
}

// hashes caches a folder's bundle hash by its files' names, sizes and times (Delivered is asked at every column the
// launcher draws; a bundled map can be hundreds of MB).
var hashes struct {
	sync.Mutex
	m map[string]hashed
}

type hashed struct {
	stamp string
	sum   [32]byte
	ok    bool
}

// FolderHash is the bundle SHA-256 of the mod folder dir (named as mod id); ok false when it can't be bundled.
func FolderHash(dir, id string) ([32]byte, bool) {
	stamp := folderStamp(dir)
	key := filepath.Clean(dir) + "|" + id
	hashes.Lock()
	if h, ok := hashes.m[key]; ok && h.stamp == stamp && stamp != "" {
		hashes.Unlock()
		return h.sum, h.ok
	}
	hashes.Unlock()
	h := hashed{stamp: stamp}
	h.sum, h.ok = folderSum(dir, id)
	hashes.Lock()
	if hashes.m == nil {
		hashes.m = map[string]hashed{}
	}
	hashes.m[key] = h
	hashes.Unlock()
	return h.sum, h.ok
}

// folderSum is FolderHash without the cache (a folder under .incoming: hashed once).
func folderSum(dir, id string) ([32]byte, bool) {
	p, err := FolderPackage(dir, id)
	if err != nil {
		return [32]byte{}, false
	}
	sum, _, err := p.Hash()
	return sum, err == nil
}

// folderStamp is a folder's files' names, sizes and modification times ("" when it can't be read).
func folderStamp(dir string) string {
	var parts []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		parts = append(parts, fmt.Sprintf("%s|%d|%d|%d", p, st.Size(), st.ModTime().UnixNano(), st.Mode()))
		return nil
	})
	if err != nil {
		return ""
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

// Delivered says whether the mods folder's mod id came by delivery: its marker reads and the folder's files are still
// the bundle the marker names (an "installing" marker's too: Leftovers removes such a folder at the next start). A
// folder without a marker, or one the player changed since, is the player's own: Start-Client never replaces it.
func Delivered(modsDir, id string) (Marker, bool) {
	m, ok := ReadMarker(modsDir, id)
	if !ok {
		return Marker{}, false
	}
	sum, ok := FolderHash(filepath.Join(modsDir, id), id)
	if !ok || sum != m.Package {
		return Marker{}, false
	}
	return m, true
}

// LastServer is the last server that offered mods: its name and its list's ids with their versions.
type LastServer struct {
	Server string
	Mods   []Entry // ID and Version only
}

// WriteServer records the server's list as the mods folder's last server.
func WriteServer(modsDir string, s LastServer) error {
	if s.Server == "" || strings.ContainsFunc(s.Server, isControl) {
		return errors.New("moddist: the last server record needs the server's name on one line")
	}
	var b bytes.Buffer
	b.WriteString("# The mods the last server offered (Start-Client's mod delivery); its next start builds them.\n")
	fmt.Fprintf(&b, "format 1\nserver %s\n", s.Server)
	for _, e := range s.Mods {
		if !ValidID(e.ID) || !ValidVersion(e.Version) {
			return fmt.Errorf("moddist: %q %q is no mod and version", e.ID, e.Version)
		}
		fmt.Fprintf(&b, "mod %s %s\n", e.ID, e.Version)
	}
	return writeFile(filepath.Join(modsDir, MarkerDir, ServerFile), b.Bytes())
}

// ReadServer reads the last server's list (false: none, or one that doesn't read).
func ReadServer(modsDir string) (LastServer, bool) {
	p := filepath.Join(modsDir, MarkerDir, ServerFile)
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxRecord {
		return LastServer{}, false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return LastServer{}, false
	}
	var s LastServer
	format := false
	for _, line := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "format":
			format = val == "1"
		case "server":
			s.Server = val
		case "mod":
			id, ver, _ := strings.Cut(val, " ")
			if !ValidID(id) || !ValidVersion(ver) || len(s.Mods) == MaxMods {
				return LastServer{}, false
			}
			s.Mods = append(s.Mods, Entry{ID: id, Version: ver})
		default:
			return LastServer{}, false
		}
	}
	if !format || s.Server == "" || strings.ContainsFunc(s.Server, isControl) {
		return LastServer{}, false
	}
	return s, true
}
