package setup

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/snap"
)

// The setup's build record: what the slow builds of a setup folder were made from, so a setup whose inputs didn't
// change doesn't build them again. Three things are slow: a map's archive (mapc.Build: up to several seconds a map),
// the custom skins' build (skinc: seconds a skin) and, less so, the bot profiles' archive and a map package's rule
// check. Each gets a key over everything its result depends on:
//
//	the compiler      this program's own file (its SHA-256): another build of the program, so every release, builds anew
//	the package       every file of the map's or skin's folder, by name and content (read before and after a build: a
//	                  folder that changed meanwhile is not recorded)
//	the game's files  the copy's files the build reads, which must still be the build's own (the manifest's SHA-256,
//	                  read and checked again at every setup); for the skins also the name tables of every archive in
//	                  game\Data, which their build looks names up in
//	the selection     the skins' set in its order with the versions asked for; a map's build doesn't depend on the
//	                  other maps
//
// and the record holds the SHA-256 of what the build gave. A step skips its build only when the record has its key
// and the installed file still has that SHA-256 (it is read whole and hashed every time); anything else (no record, a
// record that doesn't read, another key, another file in the copy) is a full build, after which the record is
// written. So a skipped build leaves exactly the file a full build would write. The custom skins' build feeds several
// steps, so its result itself is kept (a file beside the record, named in it by its SHA-256) and the steps compare the
// copy's files with it byte for byte as before.
//
// The record is <setup folder>\cache\setup.json, written whole through a temporary file. It is only ever a shortcut:
// deleting the cache folder costs one slow setup. A check (Setup.Check) never uses it, so --check still builds
// everything and compares; a setup without a setup folder (the developers' tools) has none.

const (
	// BuildCacheDir is the record's folder under the setup folder.
	BuildCacheDir = "cache"
	// buildCacheFile is the record in it.
	buildCacheFile   = "setup.json"
	buildCacheFormat = 1
	// buildCacheKeep is how many results a step's record keeps (the newest first): Start-Server and Start-Client are
	// two programs, and a player's copy changes between two servers' sets.
	buildCacheKeep = 6
)

// cacheEntry is one build's record.
type cacheEntry struct {
	Key   string   `json:"key"`
	Out   string   `json:"out"`             // the SHA-256 of what the build gave
	Reads []string `json:"reads,omitempty"` // the copy's files it read besides the fixed ones (game/Data/<name>)
	Note  string   `json:"note,omitempty"`  // a rule check's first error ("" = it passed)
}

type cacheFile struct {
	Format  int                     `json:"format"`
	Entries map[string][]cacheEntry `json:"entries"`
}

// buildCache is a setup's view of the record.
type buildCache struct {
	loaded  bool
	entries map[string][]cacheEntry
	inputs  map[string]bool // the copy's files checked against the manifest in this setup, by path
}

// testBuildID replaces the compiler's identity in tests ("": the program's own file).
var testBuildID string

var ownBuild struct {
	once sync.Once
	id   string
}

// buildID is the compiler's identity: the SHA-256 of this program's file ("" when it can't be read: no record then).
func buildID() string {
	if testBuildID != "" {
		return testBuildID
	}
	ownBuild.once.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		if sum, err := fileSum(exe); err == nil {
			ownBuild.id = sum
		}
	})
	return ownBuild.id
}

// fileSum is a file's SHA-256.
func fileSum(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// keyWriter builds a key: every part with its length, so two lists of parts never give the same bytes.
type keyWriter struct{ h hash.Hash }

func newKey(parts ...string) *keyWriter {
	k := &keyWriter{sha256.New()}
	k.str(parts...)
	return k
}

func (k *keyWriter) num(n int) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], uint64(n))
	k.h.Write(b[:])
}

func (k *keyWriter) str(parts ...string) {
	for _, p := range parts {
		k.num(len(p))
		io.WriteString(k.h, p)
	}
}

func (k *keyWriter) bytes(b []byte) {
	k.num(len(b))
	k.h.Write(b)
}

func (k *keyWriter) sum() string { return hex.EncodeToString(k.h.Sum(nil)) }

// hashDir is a folder's content: every file under it by its path and bytes, in path order ("" with the error when
// the folder can't be read whole).
func hashDir(dir string) (string, error) {
	k := newKey("dir")
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			k.str("d", filepath.ToSlash(rel))
			return nil
		}
		if !d.Type().IsRegular() {
			k.str("o", filepath.ToSlash(rel), d.Type().String())
			return nil
		}
		sum, err := fileSum(p)
		if err != nil {
			return err
		}
		k.str("f", filepath.ToSlash(rel), sum)
		return nil
	})
	if err != nil {
		return "", err
	}
	return k.sum(), nil
}

// hashSources is the bot profiles' archive's input besides AssetData.snap: every source's name, entries and files.
// Its test counts the fields of the three types, so a new field can't be left out here unnoticed.
func hashSources(srcs []botprofiles.CatalogSource) string {
	k := newKey("sources")
	k.num(len(srcs))
	for _, s := range srcs {
		hashSource(k, s)
	}
	return k.sum()
}

func hashSource(k *keyWriter, s botprofiles.CatalogSource) {
	k.str(s.Name)
	k.num(len(s.Entries))
	for _, e := range s.Entries {
		k.str(e.Name, e.Base, e.Source)
		k.num(len(e.Tags))
		k.str(e.Tags...)
	}
	k.num(len(s.Files))
	for _, f := range s.Files {
		hashFile(k, f)
	}
}

func hashFile(k *keyWriter, f snap.File) {
	k.str(f.Name)
	k.bytes(f.Data)
	if f.Literals {
		k.str("literals")
	} else {
		k.str("packed")
	}
}

// cacheOn says whether this setup uses the record: never for a check, without a setup folder or when the program
// can't read its own file.
func (s *Setup) cacheOn() bool {
	return !s.Check && !s.NoCache && s.Root != "" && buildID() != ""
}

func (s *Setup) cachePath() string { return filepath.Join(s.Root, BuildCacheDir, buildCacheFile) }

// cacheLoad reads the record once: a file that is missing, doesn't read or has another format is an empty record.
func (s *Setup) cacheLoad() {
	c := &s.cache
	if c.loaded {
		return
	}
	c.loaded = true
	c.entries = map[string][]cacheEntry{}
	raw, err := os.ReadFile(s.cachePath())
	if err != nil {
		return
	}
	var f cacheFile
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil || f.Format != buildCacheFormat || dec.More() {
		return
	}
	for name, list := range f.Entries {
		var ok []cacheEntry
		for _, e := range list {
			if isSum(e.Key) && e.Out != "" {
				ok = append(ok, e)
			}
		}
		if len(ok) > 0 {
			c.entries[name] = ok
		}
	}
}

func isSum(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// cacheGet is the record of name's build with key (false: none, or the record is off).
func (s *Setup) cacheGet(name, key string) (cacheEntry, bool) {
	if !s.cacheOn() {
		return cacheEntry{}, false
	}
	s.cacheLoad()
	for _, e := range s.cache.entries[name] {
		if e.Key == key {
			return e, true
		}
	}
	return cacheEntry{}, false
}

// cachePut records name's build (the newest first, one per key, buildCacheKeep at most) and writes the record. A
// record that can't be written is no record: the next setup builds again.
func (s *Setup) cachePut(name string, e cacheEntry) {
	if !s.cacheOn() {
		return
	}
	s.cacheLoad()
	list := []cacheEntry{e}
	for _, o := range s.cache.entries[name] {
		if o.Key != e.Key && len(list) < buildCacheKeep {
			list = append(list, o)
		}
	}
	s.cache.entries[name] = list
	s.cacheSave()
}

func (s *Setup) cacheSave() {
	path := s.cachePath()
	raw, err := json.MarshalIndent(cacheFile{Format: buildCacheFormat, Entries: s.cache.entries}, "", " ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp := path + ".partial"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		os.Remove(tmp)
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
	}
}

// inputOK says whether a copy's file (rel: its path in the copy, game/Data/<name>) is the build's own: read whole
// and compared with the manifest's SHA-256, once a setup.
func (s *Setup) inputOK(copy, rel string) bool {
	want := s.untouched(rel)
	if want == "" {
		return false
	}
	path := filepath.Join(copy, filepath.FromSlash(rel))
	if ok, seen := s.cache.inputs[path]; seen {
		return ok
	}
	sum, err := fileSum(path)
	ok := err == nil && sum == want
	if s.cache.inputs == nil {
		s.cache.inputs = map[string]bool{}
	}
	s.cache.inputs[path] = ok
	return ok
}

// cacheName is a step's name in the record: what it builds and the file's path in the setup folder.
func (s *Setup) cacheName(what, path string) string {
	return what + " " + filepath.ToSlash(s.show(path))
}

// archiveNames is what the skins' build can see of game\Data besides the files it reads whole: every archive's file
// name with its name table (snap.Names, as skinc.TexturePaths reads it), in name order.
func archiveNames(data string) string {
	k := newKey("archives")
	ents, err := os.ReadDir(data)
	if err != nil {
		k.str("unreadable")
		return k.sum()
	}
	var files []string
	for _, e := range ents {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ".snap") {
			files = append(files, e.Name())
		}
	}
	sort.Strings(files)
	for _, f := range files {
		names, err := snap.Names(filepath.Join(data, f))
		if err != nil {
			k.str(f, "unreadable")
			continue
		}
		k.str(f)
		k.num(len(names))
		k.str(names...)
	}
	return k.sum()
}
