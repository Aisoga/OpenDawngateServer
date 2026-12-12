package site

import (
	"bytes"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// slowFile is the size above which a site file gets a write deadline of its own (writeTime): the website's server
// cuts every answer after its WriteTimeout (60 s), which a file of some MB over a slow line can need.
const slowFile = 1 << 20

// writeTime is how long a file of size bytes may take: the server's minute plus 32 KiB/s, at most 30 min.
func writeTime(size int64) time.Duration {
	return min(time.Minute+time.Duration(size/(32<<10))*time.Second, 30*time.Minute)
}

// The operator's own site (Config.SiteDir, dgserver --web-site-dir): a folder of static files the website serves at
// every address no route of dgserver's own takes. Clean addresses: / is index.html, /x is the file x, else x.html,
// else x/index.html. GET and HEAD only. A miss gets the folder's 404.html with the status 404. The folder is opened
// anew for each request, so an operator switches a release by pointing a link (current -> a release's folder) at
// another folder, without a restart.
//
// Never served: a name with an element that starts with a dot (.git, .env), a path outside the folder (fs.ValidPath
// on os.DirFS, filepath.IsLocal: no "..", no backslash, no drive or stream name, no device name on Windows), anything
// but a regular file, and the addresses dgserver keeps for itself (reservedPrefixes), which get dgserver's own 404.

// SiteCSP is the Content-Security-Policy of the site folder's files: the folder's own scripts, styles, pictures,
// fonts, audio and video and requests, nothing from another origin, no inline script.
const SiteCSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"media-src 'self'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// siteAssets is the folder's part whose files never change under their name (a build puts a hash into each name):
// browsers may keep them for a year. Everything else is checked with the server at each use (no-cache).
const siteAssets = "/assets/"

// reservedPrefixes are dgserver's own addresses: the site folder never answers under them, also when the feature
// behind one is off (a folder's api.html or admin/ is never served).
var reservedPrefixes = []string{"/api", "/admin", "/issues", "/status.json", "/dawngate"}

func reserved(p string) bool {
	for _, x := range reservedPrefixes {
		if p == x || strings.HasPrefix(p, x+"/") {
			return true
		}
	}
	return false
}

// siteTypes are the content types of a site's usual files. mime.TypeByExtension alone isn't enough: on Windows it
// reads the registry, where another program may have mapped .js to text/plain, which a browser refuses as a script
// under nosniff.
var siteTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".json": "application/json", ".map": "application/json", ".webmanifest": "application/manifest+json",
	".txt": "text/plain; charset=utf-8", ".xml": "application/xml", ".svg": "image/svg+xml",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".avif": "image/avif", ".ico": "image/x-icon", ".woff": "font/woff", ".woff2": "font/woff2", ".ttf": "font/ttf",
	".otf": "font/otf", ".wasm": "application/wasm", ".pdf": "application/pdf", ".mp4": "video/mp4",
	".webm": "video/webm", ".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav",
	".m4a": "audio/mp4", ".gltf": "model/gltf+json", ".glb": "model/gltf-binary", ".bin": "application/octet-stream",
	".csv": "text/csv; charset=utf-8",
}

func siteType(name string) string {
	ext := strings.ToLower(path.Ext(name))
	if t, ok := siteTypes[ext]; ok {
		return t
	}
	return mime.TypeByExtension(ext) // "" = http.ServeContent sniffs the first bytes
}

// siteName is the folder's file name for a request's path ("" for /), and whether the path may be served at all.
func siteName(p string) (string, bool) {
	name := strings.Trim(p, "/")
	if name == "" {
		return "", true
	}
	if strings.ContainsAny(name, "\\:\x00") || !fs.ValidPath(name) || !filepath.IsLocal(filepath.FromSlash(name)) {
		return "", false
	}
	for _, el := range strings.Split(name, "/") {
		if strings.HasPrefix(el, ".") {
			return "", false
		}
	}
	return name, true
}

// openSiteFile opens name in the folder if it is a regular file.
func openSiteFile(dir fs.FS, name string) (fs.File, fs.FileInfo, bool) {
	f, err := dir.Open(name)
	if err != nil {
		return nil, nil, false
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		f.Close()
		return nil, nil, false
	}
	return f, fi, true
}

// folderFile tells whether the site folder answers r: a GET or HEAD outside the reserved prefixes that no route of
// dgserver's own takes (the mux picks the catch-all "/"). Behind the reverse proxy such a request doesn't hold one of
// the address's open connections (Config.Conns), and in either mode it takes nothing of the address's request rate
// (requestRefused): a page of the operator's site loads its pictures, scripts and fonts at once (the home page some 50
// files, the items list over 100), the proxy forwards each over a connection of its own, and a file from the folder
// costs no more than the proxy's own static files would (an open and a stat; a text file's compressed copy is kept,
// gzipCache). A reverse proxy buffers the answer, so a slow player holds the proxy's connection, not the site's.
func (s *Site) folderFile(r *http.Request) bool {
	if s.cfg.SiteDir == "" || (r.Method != http.MethodGet && r.Method != http.MethodHead) || reserved(r.URL.Path) {
		return false
	}
	_, pattern := s.mux.Handler(r)
	return pattern == "/"
}

// siteFolder answers a request from the site folder (the catch-all route with Config.SiteDir).
func (s *Site) siteFolder(w http.ResponseWriter, r *http.Request) {
	if reserved(r.URL.Path) {
		s.notFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", SiteCSP)
	h.Set("Cache-Control", "no-cache")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed.", http.StatusMethodNotAllowed)
		return
	}
	dir := os.DirFS(s.cfg.SiteDir) // anew for each request: the folder may be a link switched to another release
	name, ok := siteName(r.URL.Path)
	var tries []string
	switch {
	case !ok:
		noteFor(w, "site folder: refused path")
	case name == "":
		tries = []string{"index.html"}
	default:
		tries = []string{name, name + ".html", name + "/index.html"}
	}
	for _, n := range tries {
		f, fi, ok := openSiteFile(dir, n)
		if !ok {
			continue
		}
		defer f.Close()
		if strings.HasPrefix(r.URL.Path, siteAssets) {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		if t := siteType(n); t != "" {
			h.Set("Content-Type", t)
		}
		rs, ok := f.(io.ReadSeeker) // os.DirFS's files are *os.File
		if !ok {
			noteFor(w, "site folder: %s can't seek", n)
			http.Error(w, "The file can't be read.", http.StatusInternalServerError)
			return
		}
		if fi.Size() > slowFile { // directly on the network a slow player needs longer than the server's write timeout
			http.NewResponseController(w).SetWriteDeadline(time.Now().Add(writeTime(fi.Size())))
		}
		if compressible(n) {
			h.Add("Vary", "Accept-Encoding")
			if rec, ok := w.(*recorder); ok && rec.gzip && r.Header.Get("Range") == "" {
				if gz := s.gz.get(filepath.Join(s.cfg.SiteDir, filepath.FromSlash(n)), rs, fi); gz != nil {
					h.Set("Content-Encoding", "gzip")
					h.Set("Content-Length", strconv.Itoa(len(gz))) // ServeContent leaves it out with an encoding
					h.Set("Etag", etagFor(fi, true))
					http.ServeContent(w, r, n, fi.ModTime(), bytes.NewReader(gz))
					return
				}
			}
		}
		h.Set("Etag", etagFor(fi, false))
		http.ServeContent(w, r, n, fi.ModTime(), rs)
		return
	}
	s.siteNotFound(w, dir)
}

// siteNotFound answers a miss with the folder's 404.html (or a line of text without one), status 404.
func (s *Site) siteNotFound(w http.ResponseWriter, dir fs.FS) {
	h := w.Header()
	h.Set("Cache-Control", "no-cache")
	if f, fi, ok := openSiteFile(dir, "404.html"); ok && fi.Size() <= 1<<20 {
		defer f.Close()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Length", strconv.FormatInt(fi.Size(), 10))
		w.WriteHeader(http.StatusNotFound)
		io.Copy(w, io.LimitReader(f, fi.Size())) // streamed: a flood of misses allocates nothing per request
		return
	}
	http.Error(w, "Not found.", http.StatusNotFound)
}
