package pkgdist

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// IncomingDir is a delivery folder's sub-folder where a package is unpacked and checked before it is installed (the
// folders' readers skip sub-folders whose names start with a dot).
const IncomingDir = ".incoming"

// MaxList bounds what is read of a server's list of packages.
const MaxList = 64 << 10

// Getter asks the server for a path on its HTTP port: the body, its Content-Length (-1: not given) and the status
// code. The caller closes the body.
type Getter func(path string) (body io.ReadCloser, size int64, status int, err error)

// ErrNotServed is a list the server answers 404 for: it hands out no package of the kind (turned off there, or a
// release before the kind's delivery).
var ErrNotServed = errors.New("not served")

// GetList fetches a list (at most MaxList bytes). what names it in the errors ("the server's map list"); a 404 is
// ErrNotServed.
func GetList(get Getter, path, what string) (string, error) {
	body, _, status, err := get(path)
	if err != nil {
		return "", fmt.Errorf("%s: %v", what, err)
	}
	defer body.Close()
	switch status {
	case 200:
	case 404:
		return "", ErrNotServed
	default:
		return "", fmt.Errorf("%s: HTTP status %d", what, status)
	}
	b, err := io.ReadAll(io.LimitReader(body, MaxList))
	if err != nil {
		return "", fmt.Errorf("%s: %v", what, err)
	}
	return string(b), nil
}

// Download is one package's transfer: the path, what the list announced, and where it goes.
type Download struct {
	Format Format
	Limits Limits
	Get    Getter
	Path   string // the package's path on the server's HTTP port
	Name   string // for the progress lines
	Label  string // the package as the "no longer hands out" line names it ("~#ring", "kindra_kit")
	Plural string // "maps": "the server is busy handing out maps"
	Size   int64
	SHA256 [32]byte
	// Logf gets the progress lines (a download's start, every Every while it runs; nil: none).
	Logf  func(format string, a ...any)
	Every time.Duration // 0: 10 s
}

// Into fetches the bundle into dir (new), checking its size and SHA-256 against the list's. A refusal of its content
// wraps Format.Err; any other error is the transfer's (tried again at the next login).
func (d Download) Into(dir string) (*Unpacked, error) {
	body, size, status, err := d.Get(d.Path)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	switch {
	case status == 503:
		return nil, fmt.Errorf("the server is busy handing out %s (it is tried again at your next login)", d.Plural)
	case status == 404:
		return nil, fmt.Errorf("%w: the server no longer hands out %s", d.Format.Err, d.Label)
	case status != 200:
		return nil, fmt.Errorf("HTTP status %d", status)
	case size >= 0 && size != d.Size:
		return nil, fmt.Errorf("%w: %d bytes sent, the server's list says %d", d.Format.Err, size, d.Size)
	}
	if d.Logf != nil {
		d.Logf("downloading %s (%s) …", d.Name, Bytes(d.Size))
	}
	pr := &progressReader{r: io.LimitReader(body, d.Size+1), d: d, last: time.Now()}
	got, err := Unpack(d.Format, pr, dir, d.Limits)
	if err != nil {
		return nil, err
	}
	if got.Size != d.Size || got.SHA256 != d.SHA256 {
		return nil, fmt.Errorf("%w: it isn't the package the server announced (%d bytes, SHA-256 %s; announced %d bytes, %s)",
			d.Format.Err, got.Size, hex.EncodeToString(got.SHA256[:4]), d.Size, hex.EncodeToString(d.SHA256[:4]))
	}
	return got, nil
}

type progressReader struct {
	r    io.Reader
	d    Download
	n    int64
	last time.Time
}

func (p *progressReader) Read(b []byte) (int, error) {
	k, err := p.r.Read(b)
	p.n += int64(k)
	every := p.d.Every
	if every == 0 {
		every = 10 * time.Second
	}
	if p.d.Logf != nil && time.Since(p.last) >= every && p.d.Size > 0 {
		p.last = time.Now()
		p.d.Logf("downloading %s: %s of %s (%d %%)", p.d.Name, Bytes(p.n), Bytes(p.d.Size), p.n*100/p.d.Size)
	}
	return k, err
}

// Kept is a delivered package in the folder: its folder and the server it came from ("" when its marker doesn't say).
type Kept struct {
	Dir, From string
}

// Room checks a new package of size bytes from server against what the delivery may keep in its folder (lim's
// ServerPackages, ServerBytes, FolderPackages, FolderBytes). kept are the folder's delivered packages, the ones the
// new package replaces left out. noun names the kind ("map": "the maps folder already has …").
func Room(kept []Kept, server string, size int64, lim Limits, noun string) error {
	var fromServer, all int
	var serverBytes, allBytes int64
	for _, k := range kept {
		n := FolderSize(k.Dir)
		all++
		allBytes += n
		if strings.EqualFold(k.From, server) {
			fromServer++
			serverBytes += n
		}
	}
	switch {
	case lim.ServerPackages > 0 && fromServer >= lim.ServerPackages, lim.ServerBytes > 0 && serverBytes+size > lim.ServerBytes:
		return fmt.Errorf("the %ss folder already has %d %ss (%s) from %s, as many as one server may leave there", noun,
			fromServer, noun, Bytes(serverBytes), server)
	case lim.FolderPackages > 0 && all >= lim.FolderPackages, lim.FolderBytes > 0 && allBytes+size > lim.FolderBytes:
		return fmt.Errorf("the %ss folder already has %d downloaded %ss (%s), as many as it may keep: remove some to get more",
			noun, all, noun, Bytes(allBytes))
	}
	return nil
}

// FolderSize is the bytes of the files under dir.
func FolderSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, de fs.DirEntry, err error) error {
		if err == nil && de.Type().IsRegular() {
			if st, err := de.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}

// Install moves a checked package (tmp, under in) to target: the delivered versions it replaces aside into in, the
// new one in, the old ones removed; if a move fails, the old ones go back.
func Install(in, tmp, target string, replace []string) error {
	var moved [][2]string
	for _, dir := range replace {
		old := filepath.Join(in, filepath.Base(dir)+"-old-"+RandomHex())
		if err := os.Rename(dir, old); err != nil {
			undo(moved)
			return fmt.Errorf("the old version in %s can't be moved: %v (is the editor using it?)", dir, err)
		}
		moved = append(moved, [2]string{old, dir})
	}
	if err := os.Rename(tmp, target); err != nil {
		undo(moved)
		return err
	}
	for _, mv := range moved {
		os.RemoveAll(mv[0])
	}
	return nil
}

func undo(moved [][2]string) {
	for _, mv := range moved {
		os.Rename(mv[0], mv[1])
	}
}

// Leftovers removes what an interrupted delivery left in a folder's IncomingDir (a Start-Client closed during a
// download); nothing else.
func Leftovers(dir string) error {
	in := filepath.Join(dir, IncomingDir)
	if _, err := os.Stat(in); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return os.RemoveAll(in)
}

// SameSet says whether two lists hold the same strings (any order).
func SameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := append([]string(nil), a...), append([]string(nil), b...)
	sort.Strings(x)
	sort.Strings(y)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

// ContainsFold says whether list holds the path s (cleaned, any case).
func ContainsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(filepath.Clean(v), filepath.Clean(s)) {
			return true
		}
	}
	return false
}

// RandomHex is 12 random hex digits (a fresh folder's suffix).
func RandomHex() string {
	var b [6]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Bytes is a size for a player: "3.1 MB", "512 KB".
func Bytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", (n+512)>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
