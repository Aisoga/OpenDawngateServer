// Package pkgdist is what map delivery (mapdist) and skin delivery (skindist) share: the bundle a package travels
// as, its reader and writer, the name rules every kind of package keeps, the bounds, and the delivery loop's pieces
// (the list's request, the download into a fresh folder, the room a server's packages may take, the install that
// replaces a delivered version, the leftovers of an interrupted run).
//
// A bundle: the kind's magic (4 bytes), a version byte, a file count (u16, big-endian), then per file a name length
// (u16), the name (a relative path with "/") and a size (u32) followed by the bytes. The sender writes it in a fixed
// order, so its SHA-256 says whether two packages are the same. The receiver treats every byte as untrusted: Unpack
// bounds the file count, each name, each file, the whole and the pictures' sides before it writes the bytes they
// govern, writes only new files (O_EXCL) in a new folder, and refuses anything after the last file.
package pkgdist

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Limits bound a bundle. The receiver's are what protects it; the sender checks the same before serving.
type Limits struct {
	Files int   // files in a package
	JSON  int64 // one JSON file's bytes (the kind's Format.IsJSON)
	File  int64 // one PNG's bytes
	Total int64 // the whole bundle's bytes
	Side  int   // a PNG's largest width or height
	// What the delivery may keep in its folder, from one server and from all (0: no limit). Without them a server could
	// hand out a new package at every login, each within Total, until the player's disk is full; a player's own
	// packages don't count.
	ServerPackages, FolderPackages int
	ServerBytes, FolderBytes       int64
}

// Format is a kind of package: its bundle's head, its name rule and the messages' noun.
type Format struct {
	Magic   string // 4 bytes
	Version byte
	Noun    string // "map", "skin": "not a map package", "the maps folder"
	// MaxName is a file name's longest length in bytes (the name length field's bound, before CheckName).
	MaxName int
	// CheckName says whether name may be a file of a package of this kind (a clean relative path inside its folder).
	CheckName func(name string) error
	// First is a file that must come first and once ("": none). MinFiles is the fewest files a bundle may have.
	First    string
	MinFiles int
	// IsJSON says whether a file is a JSON file (bound Limits.JSON); every other file is a PNG (bound Limits.File, its
	// signature, first chunk and sides checked from its first bytes before it is written).
	IsJSON func(name string) bool
	// Binary says whether a file is of a binary kind of its own rather than a PNG (nil: none): its bytes' bound (at
	// most Limits.File) and the bytes it must start with, checked before it is written (SKINGEO: a skin's .glb,
	// 16 MB, the glTF binary header's magic and version 2).
	Binary func(name string) (max int64, head []byte, ok bool)
	// Bound tightens one file's bounds (nil, or ok false: Limits' own): its bytes (at most what Limits gives its kind)
	// and, for a PNG, its largest side (at most Limits.Side; 0 keeps Limits.Side). Checked before the file is written
	// (MOD6: a mod's card, its mod.json and its bundled maps' and skins' files each keep their own compiler's bound).
	Bound func(name string) (max int64, side int, ok bool)
	// Err marks a bundle refused for its content (a bound, a name, the format), as against a failed read.
	Err error
	// Canonical (MOD6FIX: a mod's bundle) refuses any bundle its sender's bundler would not have written: the names
	// after First in strictly increasing byte order (the order the folder is bundled in again), and no two paths alike
	// ignoring case at any level, a folder's as a file's ("maps/Foo/x" and "maps/foo/y"). Such a bundle would be
	// stored as another folder than the one sent, so its SHA-256 would not say what the folder holds. Off for maps and
	// skins (their bundles unchanged).
	Canonical bool
}

// Refused is an error of f's Err with the message.
func (f Format) Refused(format string, a ...any) error {
	return fmt.Errorf("%w: %s", f.Err, fmt.Sprintf(format, a...))
}

// windowsDevices are the names Windows maps to devices whatever their extension.
var windowsDevices = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true, "conin$": true, "conout$": true,
	"clock$": true}

// DeviceName says whether a path part names a Windows device (CON, NUL, COM1, LPT9, … with any extension).
func DeviceName(part string) bool {
	base := strings.ToLower(part)
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	return windowsDevices[base] || (len(base) == 4 && (strings.HasPrefix(base, "com") || strings.HasPrefix(base, "lpt")) &&
		base[3] >= '0' && base[3] <= '9')
}

// Source is one file a sender bundles: its name, its size when it was read and how to read it again.
type Source struct {
	Name string
	Size int64
	Open func() (io.ReadCloser, error)
}

// BundleSize is a bundle's size for its files.
func BundleSize(magic string, files []Source) int64 {
	n := int64(len(magic) + 1 + 2)
	for _, f := range files {
		n += 2 + int64(len(f.Name)) + 4 + f.Size
	}
	return n
}

// WriteBundle writes a bundle of files, in their order, to w; a file whose size changed since it was listed is an
// error (the bundle would not be the one announced).
func WriteBundle(w io.Writer, magic string, version byte, files []Source) (int64, error) {
	bw := bufio.NewWriterSize(w, 256<<10)
	var n int64
	put := func(b []byte) error {
		k, err := bw.Write(b)
		n += int64(k)
		return err
	}
	head := []byte(magic)
	head = append(head, version)
	head = binary.BigEndian.AppendUint16(head, uint16(len(files)))
	if err := put(head); err != nil {
		return n, err
	}
	for _, f := range files {
		h := binary.BigEndian.AppendUint16(nil, uint16(len(f.Name)))
		h = append(h, f.Name...)
		h = binary.BigEndian.AppendUint32(h, uint32(f.Size))
		if err := put(h); err != nil {
			return n, err
		}
		fh, err := f.Open()
		if err != nil {
			return n, err
		}
		k, err := io.Copy(bw, io.LimitReader(fh, f.Size+1))
		fh.Close()
		n += k
		if err != nil {
			return n, err
		}
		if k != f.Size {
			return n, fmt.Errorf("%s changed while it was sent (%d bytes, was %d)", f.Name, k, f.Size)
		}
	}
	return n, bw.Flush()
}

// FileSource is a file on disk as a Source (dir/name, name with "/").
func FileSource(dir, name string, size int64) Source {
	return Source{Name: name, Size: size, Open: func() (io.ReadCloser, error) {
		return os.Open(filepath.Join(dir, filepath.FromSlash(name)))
	}}
}

// BytesSource is bytes in memory as a Source.
func BytesSource(name string, b []byte) Source {
	return Source{Name: name, Size: int64(len(b)), Open: func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(b)), nil
	}}
}

// HashBundle is a bundle's SHA-256 and size.
func HashBundle(magic string, version byte, files []Source) ([32]byte, int64, error) {
	h := sha256.New()
	n, err := WriteBundle(h, magic, version, files)
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, n, err
}

// PNGSignature and the IHDR's place: the first chunk of a PNG must be IHDR, width and height at bytes 16 and 20.
var PNGSignature = []byte("\x89PNG\r\n\x1a\n")

const pngHead = 24

// Unpacked is what Unpack read: the files' names (as sent), the bundle's SHA-256 and its size.
type Unpacked struct {
	Files  []string
	SHA256 [32]byte
	Size   int64
}

// Unpack reads a bundle of kind f from r into dir, a new folder (it must not exist), checking every bound of lim
// before the bytes it governs are written: the head, the file count, each name (f.CheckName, f.First exactly once and
// first, no two names equal ignoring case; with f.Canonical the bundler's order and no two folders alike), each size (a JSON file lim.JSON, a PNG lim.File, the whole lim.Total), a
// PNG's signature, first chunk and sides (lim.Side) from its first bytes, and nothing after the last file. On an
// error dir may hold part of the package: the caller removes it.
func Unpack(f Format, r io.Reader, dir string, lim Limits) (*Unpacked, error) {
	h := sha256.New()
	cr := &countReader{r: io.TeeReader(r, h)}
	br := bufio.NewReaderSize(cr, 64<<10)
	head := make([]byte, len(f.Magic)+3)
	if _, err := io.ReadFull(br, head); err != nil {
		return nil, shortRead("the head", err)
	}
	if string(head[:len(f.Magic)]) != f.Magic {
		return nil, f.Refused("not a %s package (no %s head)", f.Noun, f.Magic)
	}
	if head[len(f.Magic)] != f.Version {
		return nil, f.Refused("a %s package of format %d; this Start-Client reads format %d", f.Noun, head[len(f.Magic)], f.Version)
	}
	count := int(binary.BigEndian.Uint16(head[len(f.Magic)+1:]))
	if count < f.MinFiles || count > lim.Files {
		return nil, f.Refused("%d files, at most %d", count, lim.Files)
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		return nil, err
	}
	out := &Unpacked{}
	seen := map[string]bool{}
	paths := map[string]foldPath{} // Canonical: every path and folder by its lower case
	prev := ""
	var total int64 = int64(len(head))
	for i := 0; i < count; i++ {
		var nl [2]byte
		if _, err := io.ReadFull(br, nl[:]); err != nil {
			return nil, shortRead("a file's name", err)
		}
		n := int(binary.BigEndian.Uint16(nl[:]))
		if n == 0 || n > f.MaxName {
			return nil, f.Refused("a file name of %d characters, at most %d", n, f.MaxName)
		}
		nb := make([]byte, n+4)
		if _, err := io.ReadFull(br, nb); err != nil {
			return nil, shortRead("a file's name", err)
		}
		name := string(nb[:n])
		size := int64(binary.BigEndian.Uint32(nb[n:]))
		if err := f.CheckName(name); err != nil {
			return nil, f.Refused("%v", err)
		}
		if f.First != "" && (i == 0) != (name == f.First) {
			return nil, f.Refused("%s must come first, once (file %d is %q)", f.First, i+1, name)
		}
		if low := strings.ToLower(name); seen[low] {
			return nil, f.Refused("%q twice", name)
		} else {
			seen[low] = true
		}
		if f.Canonical {
			if prev != "" && prev != f.First && name <= prev {
				return nil, f.Refused("%q comes after %q: not in the order the %s's files are bundled in", name, prev, f.Noun)
			}
			prev = name
			if err := foldCheck(paths, name); err != nil {
				return nil, f.Refused("%v", err)
			}
		}
		max := lim.File
		if f.IsJSON(name) {
			max = lim.JSON
		} else if f.Binary != nil {
			if bm, _, ok := f.Binary(name); ok {
				max = min(bm, lim.File)
			}
		}
		side := lim.Side
		if f.Bound != nil {
			if bm, bs, ok := f.Bound(name); ok {
				max = min(max, bm)
				if bs > 0 {
					side = min(side, bs)
				}
			}
		}
		if size > max {
			return nil, f.Refused("%s: %d bytes, at most %d", name, size, max)
		}
		total += 2 + int64(n) + 4 + size
		if total > lim.Total {
			return nil, f.Refused("more than %d bytes", lim.Total)
		}
		flim := lim
		flim.Side = side
		if err := unpackFile(f, br, dir, name, size, flim); err != nil {
			return nil, err
		}
		out.Files = append(out.Files, name)
	}
	if _, err := br.ReadByte(); err != io.EOF {
		if err == nil {
			return nil, f.Refused("bytes after the last file")
		}
		return nil, err
	}
	copy(out.SHA256[:], h.Sum(nil))
	out.Size = cr.n
	return out, nil
}

// foldPath is a path of a bundle seen so far (Format.Canonical): as written, and whether it is a folder.
type foldPath struct {
	name string
	dir  bool
}

// foldCheck adds name and each of its folders to paths (by lower case); a path alike ignoring case to another one as
// written, or a file's path that is also a folder's, is an error: the disk (on Windows) would hold them as one.
func foldCheck(paths map[string]foldPath, name string) error {
	add := func(p string, dir bool) error {
		low := strings.ToLower(p)
		if s, ok := paths[low]; ok {
			if s.name != p || !dir || !s.dir {
				return fmt.Errorf("%q and %q are alike ignoring case (or a file and a folder of one name)", s.name, p)
			}
			return nil
		}
		paths[low] = foldPath{name: p, dir: dir}
		return nil
	}
	for i := 0; i < len(name); i++ {
		if name[i] == '/' {
			if err := add(name[:i], true); err != nil {
				return err
			}
		}
	}
	return add(name, false)
}

// unpackFile writes one file of size bytes from br to dir/name, a new file; a PNG's head is checked first.
func unpackFile(f Format, br *bufio.Reader, dir, name string, size int64, lim Limits) error {
	var first []byte
	own := false // a binary kind of its own (Format.Binary), its head checked here
	if f.Binary != nil && !f.IsJSON(name) {
		if _, head, ok := f.Binary(name); ok {
			own = true
			if size < int64(len(head)) {
				return f.Refused("%s: %d bytes, too short", name, size)
			}
			first = make([]byte, len(head))
			if _, err := io.ReadFull(br, first); err != nil {
				return shortRead(name, err)
			}
			if !bytes.Equal(first, head) {
				return f.Refused("%s: not the file kind its name says", name)
			}
		}
	}
	if !f.IsJSON(name) && !own {
		if size < pngHead {
			return f.Refused("%s: %d bytes, not a PNG", name, size)
		}
		first = make([]byte, pngHead)
		if _, err := io.ReadFull(br, first); err != nil {
			return shortRead(name, err)
		}
		if !bytes.Equal(first[:8], PNGSignature) || string(first[12:16]) != "IHDR" {
			return f.Refused("%s: not a PNG", name)
		}
		w, hgt := binary.BigEndian.Uint32(first[16:20]), binary.BigEndian.Uint32(first[20:24])
		if w == 0 || hgt == 0 || w > uint32(lim.Side) || hgt > uint32(lim.Side) {
			return f.Refused("%s: %d x %d pixels, each side 1 to %d", name, w, hgt, lim.Side)
		}
	}
	full := filepath.Join(dir, filepath.FromSlash(name))
	if rel, err := filepath.Rel(dir, full); err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return f.Refused("%q leaves the package's folder", name) // CheckName already refuses it
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	fh, err := os.OpenFile(full, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = fh.Write(first); err == nil {
		var k int64
		k, err = io.CopyN(fh, br, size-int64(len(first)))
		if err != nil && k < size-int64(len(first)) {
			err = shortRead(name, err)
		}
	}
	if cerr := fh.Close(); err == nil {
		err = cerr
	}
	return err
}

func shortRead(what string, err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return fmt.Errorf("the package ends early (in %s)", what)
	}
	return err
}

type countReader struct {
	r io.Reader
	n int64
}

func (c *countReader) Read(b []byte) (int, error) {
	k, err := c.r.Read(b)
	c.n += int64(k)
	return k, err
}
