package site

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
)

// Compression: the site sends its text gzipped to a browser that accepts it, itself, since a reverse proxy in front
// may compress little or nothing (nginx's default gzip_types is text/html alone; a page's scripts, styles, JSON and
// fonts would go out as they are). A site folder's file is compressed once, at its first request, and kept in memory
// (gzipCache: by its path, size, modification time and identity, so a rewritten file or a switched release link is
// compressed anew); the public JSON once per cached answer (siteCache); the other JSON answers per request (they are
// small). Never compressed: a request with a Range (the file is sent as it is, so ranges stay byte ranges of the
// file), a type that is compressed already (pictures, audio, video, WOFF2), a file over gzipMaxFile, a body under
// gzipMin. Each variant has its own ETag (etagFor), and Vary: Accept-Encoding tells caches there are two.

const (
	gzipMin        = 1024     // a smaller body is sent as it is
	gzipMaxFile    = 8 << 20  // a bigger site file is sent as it is (never compressed per request)
	gzipCacheBytes = 64 << 20 // the compressed copies kept, all files together (the oldest go first)
)

// compressibleExt are the site files worth compressing (text, uncompressed fonts, models and their buffers,
// WebAssembly). A file that gzip shrinks by less than a tenth (a .glb full of JPEGs) is sent as it is all the same.
var compressibleExt = map[string]bool{
	".html": true, ".htm": true, ".css": true, ".js": true, ".mjs": true, ".json": true, ".map": true,
	".webmanifest": true, ".txt": true, ".xml": true, ".svg": true, ".csv": true, ".ttf": true, ".otf": true,
	".ico": true, ".wasm": true, ".gltf": true, ".glb": true, ".bin": true,
}

// compressible tells whether the site file name is sent gzipped: a compressible type the site names itself (a type
// sniffed from the content would be the gzip's).
func compressible(name string) bool {
	ext := strings.ToLower(path.Ext(name))
	_, typed := siteTypes[ext]
	return compressibleExt[ext] && typed
}

// acceptsGzip tells whether the request's Accept-Encoding takes gzip (not with q=0).
func acceptsGzip(r *http.Request) bool {
	for _, line := range r.Header.Values("Accept-Encoding") {
		for _, part := range strings.Split(line, ",") {
			coding, params, _ := strings.Cut(part, ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			for _, p := range strings.Split(params, ";") {
				if k, v, ok := strings.Cut(strings.TrimSpace(p), "="); ok && strings.EqualFold(k, "q") {
					if q, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil && q <= 0 {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

// gzipBytes is b gzipped, or nil when that saves less than a tenth.
func gzipBytes(b []byte) []byte {
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	zw.Write(b)
	zw.Close()
	if buf.Len() > len(b)-len(b)/10 {
		return nil
	}
	return buf.Bytes()
}

// writeBody writes a finished body with its status (the headers but the length set): gzipped (gz, or made now when
// nil) when the request accepts it and the body is at least gzipMin.
func writeBody(w http.ResponseWriter, status int, body, gz []byte) {
	h := w.Header()
	if len(body) >= gzipMin {
		h.Add("Vary", "Accept-Encoding")
		if rec, ok := w.(*recorder); ok && rec.gzip {
			if gz == nil {
				gz = gzipBytes(body)
			}
			if gz != nil {
				h.Set("Content-Encoding", "gzip")
				body = gz
			}
		}
	}
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body)
}

// etagFor is a site file's ETag: its modification time and size (and -gz for the compressed variant). A browser's
// copy is checked with it before Last-Modified, so a release switched back to an older one (older modification
// times) is still sent anew instead of 304.
func etagFor(fi fs.FileInfo, gz bool) string {
	t := `"` + strconv.FormatInt(fi.ModTime().UnixNano(), 16) + "-" + strconv.FormatInt(fi.Size(), 16)
	if gz {
		return t + `-gz"`
	}
	return t + `"`
}

// gzipCache keeps the site folder's files gzipped.
type gzipCache struct {
	mu    sync.Mutex
	m     map[string]*gzipEntry
	order []*gzipEntry // oldest first (entries replaced or evicted stay until they come up: counted false)
	bytes int64
	max   int64
}

type gzipEntry struct {
	key     string
	fi      fs.FileInfo
	once    sync.Once
	gz      []byte // nil: not worth it, or unreadable
	counted bool   // its bytes are in gzipCache.bytes
}

func newGzipCache(max int64) *gzipCache { return &gzipCache{m: map[string]*gzipEntry{}, max: max} }

// sameFile tells whether two stats are the same version of the same file.
func sameFile(a, b fs.FileInfo) bool {
	return a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

// get is the file's gzipped bytes (nil: send it as it is); f is the open file (read once, at the first request of
// this version of the file), key its path.
func (c *gzipCache) get(key string, f io.Reader, fi fs.FileInfo) []byte {
	if fi.Size() > gzipMaxFile || fi.Size() < gzipMin {
		return nil
	}
	c.mu.Lock()
	e := c.m[key]
	if e == nil || !sameFile(e.fi, fi) {
		if e != nil && e.counted {
			c.bytes -= int64(len(e.gz))
			e.counted = false
		}
		e = &gzipEntry{key: key, fi: fi}
		c.m[key] = e
	}
	c.mu.Unlock()
	e.once.Do(func() {
		b, err := io.ReadAll(io.LimitReader(f, gzipMaxFile+1))
		if err != nil || int64(len(b)) != fi.Size() { // changed while read: sent as it is, tried at the next request
			c.mu.Lock()
			if c.m[key] == e {
				delete(c.m, key)
			}
			c.mu.Unlock()
			return
		}
		gz := gzipBytes(b)
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.m[key] != e {
			return // replaced meanwhile
		}
		if gz != nil {
			e.gz, e.counted = gz, true
			c.bytes += int64(len(gz))
		}
		c.order = append(c.order, e)
		for c.bytes > c.max && len(c.order) > 0 {
			old := c.order[0]
			c.order = c.order[1:]
			if old.counted {
				c.bytes -= int64(len(old.gz))
				old.counted = false
				if c.m[old.key] == old {
					delete(c.m, old.key)
				}
			}
		}
		if len(c.order) > 4*len(c.m)+64 { // drop the dead entries' places
			live := c.order[:0]
			for _, x := range c.order {
				if c.m[x.key] == x {
					live = append(live, x)
				}
			}
			c.order = live
		}
	})
	return e.gz // written only inside once.Do: safe to read after it
}
