package moddist

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/modc"
)

// fixtures is server/testdata/mods.
func fixtures() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "mods")
}

// copyTree copies src into dst.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// modsFolder is a mods folder with the named fixtures.
func modsFolder(t *testing.T, ids ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, id := range ids {
		copyTree(t, filepath.Join(fixtures(), id), filepath.Join(dir, id))
	}
	return dir
}

// cardPNG is a real w x h PNG.
func cardPNG(w, h int) []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

// fakeVersion stands for the build: the SHA-256 of "build " and mod.json's bytes, after modc's checks.
func fakeVersion(dir string) (Checked, error) {
	r, m := modc.Check(dir)
	if r.Errors() > 0 {
		return Checked{}, io.ErrUnexpectedEOF
	}
	b, _ := os.ReadFile(filepath.Join(dir, modc.FileName))
	h := sha256.Sum256(append([]byte("build "), b...))
	return Checked{Version: hex.EncodeToString(h[:]), Title: m.Title, Lines: modc.DescribeMod(m)}, nil
}

// versionOf is fakeVersion's version of a folder.
func versionOf(t *testing.T, dir string) string {
	t.Helper()
	c, err := fakeVersion(dir)
	if err != nil {
		t.Fatalf("%s: %v", dir, err)
	}
	return c.Version
}

// fakeBundle writes a bundle of the given files as the format says, without any check (the attacker's side).
func fakeBundle(magic string, version byte, files ...[2]string) []byte {
	b := []byte(magic)
	b = append(b, version)
	b = binary.BigEndian.AppendUint16(b, uint16(len(files)))
	for _, f := range files {
		b = binary.BigEndian.AppendUint16(b, uint16(len(f[0])))
		b = append(b, f[0]...)
		b = binary.BigEndian.AppendUint32(b, uint32(len(f[1])))
		b = append(b, f[1]...)
	}
	return b
}

// pngHeadOf is a PNG's first 24 bytes for a w x h picture (enough for Unpack's check) plus some bytes.
func pngHeadOf(w, h uint32) string {
	b := append([]byte(nil), pkgdist.PNGSignature...)
	b = append(b, 0, 0, 0, 13)
	b = append(b, "IHDR"...)
	b = binary.BigEndian.AppendUint32(b, w)
	b = binary.BigEndian.AppendUint32(b, h)
	return string(append(b, "rest of the picture"...))
}

// servedGetter answers a Delivery's requests from a Served as the HTTP port does (status, size, body); tamper may
// change a package's bytes on the way, list replaces the list's text.
type servedGetter struct {
	s        *Served
	tamper   func([]byte) []byte
	list     *string
	noList   bool
	packages int
}

func (g *servedGetter) get(p string) (io.ReadCloser, int64, int, error) {
	body := func(b []byte, status int) (io.ReadCloser, int64, int, error) {
		return io.NopCloser(bytes.NewReader(b)), int64(len(b)), status, nil
	}
	if p == ManifestPath {
		switch {
		case g.noList:
			return body([]byte("404"), 404)
		case g.list != nil:
			return body([]byte(*g.list), 200)
		}
		return body(g.s.Manifest(), 200)
	}
	id, ok := strings.CutPrefix(p, PackagePrefix)
	if !ok {
		return body(nil, 404)
	}
	g.packages++
	size, write, ok := g.s.Package(id)
	if !ok {
		return body(nil, 404)
	}
	var b bytes.Buffer
	if err := write(&b); err != nil {
		return nil, 0, 0, err
	}
	out := b.Bytes()
	if g.tamper != nil {
		out = g.tamper(out)
	}
	rc, _, st, err := body(out, 200)
	return rc, size, st, err
}

// onlyUnder fails when root holds a path outside the allowed folders (and their parents).
func onlyUnder(t *testing.T, root string, allowed ...string) {
	t.Helper()
	filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || p == root {
			return nil
		}
		for _, a := range allowed {
			if p == a || strings.HasPrefix(p, a+string(filepath.Separator)) || strings.HasPrefix(a, p+string(filepath.Separator)) {
				return nil
			}
		}
		t.Errorf("a file outside the allowed folders: %s", p)
		return nil
	})
}
