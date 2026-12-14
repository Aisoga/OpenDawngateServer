package site

// The loadout editor's JSON (LOADWEB1), for an operator's own pages, beside the account actions (siteaccount.go) and
// under their rules (JSON only, the origin check, the session):
//
//	GET  /api/site/account/loadouts   (or POST {})                         the editor's data: the pages, the catalog
//	POST /api/site/account/savepage   {id, version, name, shapes: [...]}   stores one page the account has
//
// The running server does the work (LoadoutData: dgserver's siteData, which asks blaze.Server.WebLoadouts and
// SaveWebPage); here are the routes, the session, the request's form and the answers. The read takes no token of the
// form rate (a page asks at every load, as me); the save takes one.

import (
	"errors"
	"fmt"
	"math"
	"net/http"

	"dawngate/server/internal/store"
)

// LoadoutData is the loadout editor's side of the running server (Config.Public, when it is one).
type LoadoutData interface {
	// Loadouts is the read's answer for the account (any value encoding/json marshals); a *LoadoutRefusal is
	// answered with its status and text.
	Loadouts(userID int64) (any, error)
	// SaveLoadoutPage stores the page (its ID, Name and Shapes; Version the version the editor loaded) and returns
	// the stored page as the read gives it; a *LoadoutRefusal is answered with its status, text, field and problems.
	SaveLoadoutPage(userID int64, p store.PerkPage) (any, error)
}

// LoadoutRefusal is a refusal of the loadout editor's read or save.
type LoadoutRefusal struct {
	Status   int
	Text     string
	Field    string   // the request member it names ("" none)
	Problems []string // every problem of a page the checks refused
}

func (e *LoadoutRefusal) Error() string { return e.Text }

// loadoutNoEditor is the answer of a server whose Public isn't a LoadoutData.
const loadoutNoEditor = "This server has no loadout editor."

type loadoutSave struct {
	ID      *int64          `json:"id"`
	Version *int64          `json:"version"`
	Name    *string         `json:"name"`
	Shapes  *[]loadoutShape `json:"shapes"`
}

type loadoutShape struct {
	ID       int64        `json:"id"`
	Cell     int64        `json:"cell"`
	Rotation int64        `json:"rotation"`
	Gems     []loadoutGem `json:"gems"`
}

type loadoutGem struct {
	ID     int64 `json:"id"`
	Socket int64 `json:"socket"`
}

// loadoutSaveRefusal is a save refusal's body: the account actions' refusal and the problems found ([] for none).
type loadoutSaveRefusal struct {
	accountRefusal
	Problems []string `json:"problems"`
}

type loadoutSaved struct {
	OK   bool `json:"ok"`
	Page any  `json:"page"`
}

// loadoutSession is the session's account (false: it answered 401 already).
func (s *Site) loadoutSession(w http.ResponseWriter, r *http.Request) (int64, bool) {
	sess := s.playerSession(r)
	if sess == nil {
		accountFail(w, http.StatusUnauthorized, "Not logged in.", nil)
		return 0, false
	}
	return sess.userID, true
}

// loadoutFail answers a LoadoutData error: a refusal with its status, text, field and problems, any other error 500.
func loadoutFail(w http.ResponseWriter, userID int64, err error) {
	var ref *LoadoutRefusal
	if !errors.As(err, &ref) {
		noteFor(w, "account %d: loadouts: %v", userID, err)
		writeJSON(w, http.StatusInternalServerError, loadoutSaveRefusal{accountRefusal: accountRefusal{Error: siteInternalFailed,
			Fields: map[string]string{}}, Problems: []string{}})
		return
	}
	noteFor(w, "account %d: refused: %s", userID, ref.Text)
	fields := map[string]string{}
	if ref.Field != "" {
		fields[ref.Field] = ref.Text
	}
	problems := ref.Problems
	if problems == nil {
		problems = []string{}
	}
	writeJSON(w, ref.Status, loadoutSaveRefusal{accountRefusal: accountRefusal{Error: ref.Text, Fields: fields}, Problems: problems})
}

// accountLoadouts is the editor's read: GET (the origin check) or POST {} (JSON too); no rate token.
func (s *Site) accountLoadouts(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !s.accountGuard(w, r, false) || !readJSON(w, r, &struct{}{}, true) {
			return
		}
	} else if ok, why := s.originOK(r); !ok {
		accountFail(w, http.StatusForbidden, "This request came from another site.", nil)
		noteFor(w, "refused: %s", why)
		return
	}
	user, ok := s.loadoutSession(w, r)
	if !ok {
		return
	}
	ld, ok := s.cfg.Public.(LoadoutData)
	if !ok {
		accountFail(w, http.StatusServiceUnavailable, loadoutNoEditor, nil)
		return
	}
	out, err := ld.Loadouts(user)
	if err != nil {
		loadoutFail(w, user, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// accountSavePage stores one perk page: the guards with a rate token, the session, the request's members and their
// ranges here, every other rule in the running server (blaze.Server.SaveWebPage).
func (s *Site) accountSavePage(w http.ResponseWriter, r *http.Request) {
	var q loadoutSave
	if !s.accountGuard(w, r, true) || !readJSON(w, r, &q, false) {
		return
	}
	user, ok := s.loadoutSession(w, r)
	if !ok {
		return
	}
	ld, ok := s.cfg.Public.(LoadoutData)
	if !ok {
		accountFail(w, http.StatusServiceUnavailable, loadoutNoEditor, nil)
		return
	}
	page, why, field := q.page()
	if why != "" {
		loadoutFail(w, user, &LoadoutRefusal{Status: http.StatusBadRequest, Text: why, Field: field})
		return
	}
	out, err := ld.SaveLoadoutPage(user, page)
	if err != nil {
		loadoutFail(w, user, err)
		return
	}
	noteFor(w, "account %d: perk page %d saved (%d Spiritstones)", user, page.ID, len(page.Shapes))
	writeJSON(w, http.StatusOK, loadoutSaved{OK: true, Page: out})
}

// page checks the request's members and ranges and makes the page; why is the refusal's text and field its member.
func (q loadoutSave) page() (p store.PerkPage, why, field string) {
	switch {
	case q.ID == nil:
		return p, "Say which page (id).", "id"
	case q.Version == nil:
		return p, "Say which version of the page you loaded (version).", "version"
	case q.Name == nil:
		return p, "Give the page's name (name).", "name"
	case q.Shapes == nil:
		return p, "List the page's Spiritstones (shapes; [] for an empty page).", "shapes"
	case *q.ID < 1 || *q.ID > math.MaxUint32:
		return p, fmt.Sprintf("You have no page %d.", *q.ID), "id"
	case *q.Version < 1 || *q.Version > math.MaxUint32:
		return p, "The page's version is 1 or more.", "version"
	}
	p = store.PerkPage{ID: uint32(*q.ID), Version: uint32(*q.Version), Name: *q.Name}
	for i, sh := range *q.Shapes {
		n := i + 1
		switch {
		case sh.ID < 1 || sh.ID > math.MaxUint32:
			return p, fmt.Sprintf("Spiritstone %d: %d is not a Spiritstone on this server.", n, sh.ID), "shapes"
		case sh.Cell < 0 || sh.Cell > 15 || sh.Rotation < 0 || sh.Rotation > 3:
			return p, fmt.Sprintf("Spiritstone %d: cell %d and rotation %d aren't on the board (cells 0 to 15, rotations 0 to 3).",
				n, sh.Cell, sh.Rotation), "shapes"
		}
		shape := store.PerkShape{ID: uint32(sh.ID), Cell: uint8(sh.Cell), Rotation: uint8(sh.Rotation)}
		for _, g := range sh.Gems {
			switch {
			case g.ID < 1 || g.ID > math.MaxUint32:
				return p, fmt.Sprintf("Spiritstone %d, socket %d: %d is not a Spark on this server.", n, g.Socket, g.ID), "shapes"
			case g.Socket < 0 || g.Socket > 255:
				return p, fmt.Sprintf("Spiritstone %d has no socket %d.", n, g.Socket), "shapes"
			}
			shape.Gems = append(shape.Gems, store.PerkGem{ID: uint32(g.ID), Socket: uint8(g.Socket)})
		}
		p.Shapes = append(p.Shapes, shape)
	}
	return p, "", ""
}
