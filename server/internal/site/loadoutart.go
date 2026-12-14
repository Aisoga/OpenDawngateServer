package site

// The loadout editor's pictures (LOADWEB4): the game's Spiritstone, Spark and socket pictures as small PNGs, which the
// server's setup writes beside its content file from the operator's own game copy (never shipped), served under
// /api/site/loadoutart/<file>. The editor's read (/api/site/account/loadouts) names each picture by this address, so
// any operator's site finds them on its own origin. They change only when the setup writes them anew, so they are
// cacheable (a day, with an ETag), and like the site folder's files they take nothing of the address's request rate
// and hold no connection behind the reverse proxy (a page loads up to some 150 of them at once).

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// LoadoutArtPath is the pictures' folder on the website.
const LoadoutArtPath = sitePrefix + "loadoutart/"

// loadoutArtMaxAge is a picture's cache lifetime in seconds: a day (a new setup's pictures show within that).
const loadoutArtMaxAge = "86400"

// LoadoutArt is the pictures the site serves: Names are the file names in Dir it answers ("stone_Adventurer.png");
// every other name is 404.
type LoadoutArt struct {
	Dir   string
	Names map[string]bool
}

// loadoutArtName is a picture's file name: letters, digits and "_", then ".png" (asset names have nothing else).
var loadoutArtName = regexp.MustCompile(`^[A-Za-z0-9_]{1,100}\.png$`)

// URL is the picture's address on the website ("" when the site doesn't serve that name).
func (a *LoadoutArt) URL(file string) string {
	if a == nil || !a.Names[file] || !loadoutArtName.MatchString(file) {
		return ""
	}
	return LoadoutArtPath + file
}

// isLoadoutArt says whether r asks for a picture (GET or HEAD under LoadoutArtPath): not rated, no connection held.
func isLoadoutArt(r *http.Request) bool {
	return (r.Method == http.MethodGet || r.Method == http.MethodHead) && strings.HasPrefix(r.URL.Path, LoadoutArtPath)
}

func (s *Site) loadoutArtRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+LoadoutArtPath+"{file}", s.loadoutArt)
	m.HandleFunc(LoadoutArtPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			siteError(w, http.StatusMethodNotAllowed, "only GET and HEAD")
			return
		}
		siteError(w, http.StatusNotFound, "no such picture")
	})
}

// loadoutArt answers one picture: a listed name as image/png with Cache-Control public for a day and an ETag (the
// file's SHA-256, 8 bytes in hex; 304 on a matching If-None-Match), anything else 404 with the site's no-store.
func (s *Site) loadoutArt(w http.ResponseWriter, r *http.Request) {
	a := s.cfg.LoadoutArt
	name := r.PathValue("file")
	if a.URL(name) == "" {
		siteError(w, http.StatusNotFound, "no such picture")
		return
	}
	b, err := os.ReadFile(filepath.Join(a.Dir, name))
	if err != nil {
		noteFor(w, "loadout picture: %v", err)
		siteError(w, http.StatusNotFound, "no such picture")
		return
	}
	sum := sha256.Sum256(b)
	etag := `"` + hex.EncodeToString(sum[:8]) + `"`
	h := w.Header()
	h.Set("Cache-Control", "public, max-age="+loadoutArtMaxAge)
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "image/png")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		w.Write(b)
	}
}
