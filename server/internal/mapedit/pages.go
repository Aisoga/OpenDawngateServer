package mapedit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"dawngate/server/internal/version"
)

// API is the version of the interface between the page and this backend (the routes, their arguments and replies).
// The page's editor.json names the one it was made for; the launcher greys the entry of a page with another
// (launcher's knownExtensions), and LoadPages refuses it (VersionError). It goes up when a route or a reply changes incompatibly (removed, renamed, another meaning); a new route or a new member old
// pages ignore keeps it. 2 (editor 0.2.0, release v0.14): the page's templates and its new tools write map.json
// members an older mapc refuses (a shape's height, the ground's auto rules "lanes" and "edge", a scatter along
// "area"), and the page asks /api/ground and /api/bake with ?derived=0, so a page of 2 needs this backend's mapc.
// 3 (editor 0.3.0, release v0.22): the page's Map > Rules window writes the map's "rules" block (and its victory's
// "bindings", its "lobbyPreset"), which an older mapc refuses as an unknown member, so a map saved with rules would
// fail every check and Test there; the routes /api/tuning and /api/rules are additive (the page falls back).
// 4 (editor 0.4.0, the first release after v1.3): the launcher opens the page in a window of its own (its strip talks to
// that window), every call but the pictures' and models' GETs carries the page's token, a Test is the launcher's Play on
// This PC with the phases and texts of TestStatus and its map is checked before the answer, and POST /api/show/{pkg} is
// new. The editor's folder is map-editor\ with the page in web\: an older page isn't served at all.
const API = 4

// ManifestFile is the page's manifest: {"version": "<the page's release>", "api": <API it was made for>}.
const ManifestFile = "editor.json"

// Manifest is the page's editor.json.
type Manifest struct {
	Version string `json:"version"`
	API     int    `json:"api"`
}

// Pages is where the page, its templates and its manifest are.
type Pages struct {
	Web       string // the page's own files (index.html, the scripts), which the caller serves
	Templates string // the template packages New from template offers beside the maps folder's
	Manifest  Manifest
}

// VersionError is a page made for another API than this backend's.
type VersionError struct {
	Page    Manifest
	Backend int    // API
	Release string // this program's release (version.String())
}

func (e *VersionError) Error() string {
	return fmt.Sprintf("the map editor's page (version %s) is made for editor interface %d, but this program "+
		"(release %s) has interface %d: use the map editor made for this release", orUnknown(e.Page.Version),
		e.Page.API, e.Release, e.Backend)
}

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

// LoadPages reads the editor's folder: web\index.html, templates\ and editor.json in it, as the zip unpacks
// map-editor\ and as a checkout of the page's repository has them. A missing or unreadable editor.json is an error, a
// page made for another API a *VersionError.
func LoadPages(dir string) (*Pages, error) {
	if dir == "" {
		return nil, errors.New("no folder of the map editor given")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	p := &Pages{Web: filepath.Join(abs, "web"), Templates: filepath.Join(abs, "templates")}
	if !isFile(filepath.Join(p.Web, "index.html")) {
		return nil, fmt.Errorf("%s: no map editor here (no web%cindex.html)", abs, filepath.Separator)
	}
	manifest := filepath.Join(abs, ManifestFile)
	b, err := os.ReadFile(manifest)
	if err != nil {
		return nil, fmt.Errorf("the map editor's %s: %v", ManifestFile, err)
	}
	if err := json.Unmarshal(b, &p.Manifest); err != nil {
		return nil, fmt.Errorf("%s: %v", manifest, err)
	}
	if p.Manifest.API != API {
		return p, &VersionError{Page: p.Manifest, Backend: API, Release: version.String()}
	}
	return p, nil
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// PageError is what is wrong with the editor's folder (none, no page, no manifest, another API), or nil.
func (s *Server) PageError() error { return s.pageErr }
