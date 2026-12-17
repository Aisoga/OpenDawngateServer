package site

// The public read-only JSON under /api/site/ (SITEDATA): what an operator's own pages on the website's origin read with
// fetch(): GET only, no login, no cookie, no token, each answer small and cacheable for a few seconds.
//
//	/api/site/home                                  players online, matches, the queue, custom games, results, the server
//	/api/site/games?before=&n=&type=&player=        the match history, a page newest first
//	/api/site/games/{id}                            one match with its scoreboard, statistics and items
//	/api/site/leaderboard?type=&n=&q=               the main menu's Leaderboard ranking
//	/api/site/download                              the client package as /download shows it
//	/api/site/status                                /status.json's fields
//	/api/site/events                                the community's Discord events, upcoming and live
//	/api/site/events/{id}/cover?h=                  an event's cover picture, the server's own copy
//
// The site answers status and download itself; the rest comes from the running server through PublicData (dgserver
// fills it in: dgserver/sitedata.go), which decides what a player's name shows as, and the events through EventsData
// (internal/discordevents). No answer carries a login name, an
// account or persona id, an address or an e-mail address. A refusal is {"error": "<text>"} with its status. A 200 gets
// Cache-Control: public, max-age=<the endpoint's seconds> and is kept that long in memory (siteCache), so a busy page
// costs the store one query per address and period; every other answer keeps the site's no-store.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PublicData is what /api/site/ reads from the running server. Each method returns a value encoding/json marshals;
// an error that is a *DataError is answered with its status and text, any other as 500 (and logged).
type PublicData interface {
	Home() any
	Games(q GamesQuery) (any, error)
	Game(id int64) (any, error)
	Leaderboard(q LeaderboardQuery) (any, error)
}

// EventsData is what /api/site/events reads: a Discord server's scheduled events as the running server keeps them
// (internal/discordevents.Poller). Events returns the list's value for encoding/json; Cover an event's cover picture
// with its Content-Type and the hash it has in the list (ok false: none).
type EventsData interface {
	Events() any
	Cover(id string) (body []byte, contentType, hash string, ok bool)
}

// GamesQuery is /api/site/games' parameters, read and range-checked by the site.
type GamesQuery struct {
	Before int64  // matches older than this match id (0: from the newest)
	N      int    // matches per page, 1 to GamesMax
	Type   string // the game type in lower case ("" = every type; PublicData checks the value)
	Player string // a player's display name ("" = everyone's games)
}

// LeaderboardQuery is /api/site/leaderboard's parameters.
type LeaderboardQuery struct {
	Type string // the ranking's game type in lower case ("" = standard; PublicData checks the value)
	N    int    // rows, 1 to LeaderboardMax
	Q    string // a part of a display name, any case ("" = every row)
}

// The page sizes: games 20 by default and at most 50 (the in-game history's), the leaderboard 50 and at most 200 (the
// in-game Leaderboard's Top 200).
const (
	GamesPage          = 20
	GamesMax           = 50
	LeaderboardPage    = 50
	LeaderboardMax     = 200
	maxSiteNameParam   = 64 // player= and q= (a display name has at most 16 characters; a longer one is a mistake)
	siteCacheEntries   = 1024
	sitePrefix         = "/api/site/"
	siteNoPackage      = "this server hands out no client package"
	siteNoData         = "this server has no match history or leaderboard (no account store)"
	siteInternalFailed = "the server could not read its data just now"
	siteNoCover        = "no such cover"
	// a cover asked for by its current hash never changes at that address: cached for a day; without the hash (or
	// with an older one) for a minute
	eventCoverMaxAge     = "public, max-age=86400, immutable"
	eventCoverMaxAgeOdd  = "public, max-age=60"
	maxEventID, maxHashQ = 20, 64
)

// DataError is a refusal PublicData returns: the status and the {"error"} text.
type DataError struct {
	Status int
	Text   string
}

func (e *DataError) Error() string { return e.Text }

// BadRequest, NotFound and Forbidden are PublicData's usual refusals.
func BadRequest(text string) error { return &DataError{http.StatusBadRequest, text} }
func NotFound(text string) error   { return &DataError{http.StatusNotFound, text} }
func Forbidden(text string) error  { return &DataError{http.StatusForbidden, text} }

// siteEndpoint is one route: its cache time, the query parameters it takes and the answer.
type siteEndpoint struct {
	maxAge time.Duration
	params []string
	answer func(r *http.Request, q url.Values) (any, error)
}

// SiteMaxAge is each endpoint's cache time (the Cache-Control max-age and the site's own cache).
var SiteMaxAge = map[string]time.Duration{
	"home": 5 * time.Second, "games": 10 * time.Second, "games/{id}": 10 * time.Second,
	"leaderboard": 10 * time.Second, "download": 10 * time.Second, "status": 5 * time.Second,
	"events": 15 * time.Second,
}

// siteDataRoutes mounts /api/site/ (New calls it always: without Config.Public, home, games and leaderboard answer 503).
func (s *Site) siteDataRoutes(m *http.ServeMux) {
	s.siteCache = &siteCache{m: map[string]siteCached{}}
	eps := map[string]siteEndpoint{
		"home":        {params: nil, answer: s.siteHome},
		"games":       {params: []string{"before", "n", "type", "player"}, answer: s.siteGames},
		"games/{id}":  {params: nil, answer: s.siteGame},
		"leaderboard": {params: []string{"type", "n", "q"}, answer: s.siteLeaderboard},
		"download":    {params: nil, answer: s.siteDownload},
		"status":      {params: nil, answer: s.siteStatus},
		"events":      {params: nil, answer: s.siteEvents},
	}
	for name, ep := range eps {
		ep.maxAge = SiteMaxAge[name]
		m.HandleFunc("GET "+sitePrefix+name, s.siteServe(ep))
	}
	m.HandleFunc("GET "+sitePrefix+"events/{id}/cover", s.siteEventCover)
	m.HandleFunc(sitePrefix, func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, sitePrefix)
		if _, known := eps[rest]; known || isGamePath(rest) || isCoverPath(rest) {
			w.Header().Set("Allow", "GET, HEAD")
			siteError(w, http.StatusMethodNotAllowed, "only GET and HEAD")
			return
		}
		siteError(w, http.StatusNotFound, "no such data: GET /api/site/home, games, games/{id}, leaderboard, download, "+
			"status, events, events/{id}/cover")
	})
}

// isGamePath is games/<something>: the game route's path whatever the id.
func isGamePath(rest string) bool {
	id, ok := strings.CutPrefix(rest, "games/")
	return ok && id != "" && !strings.Contains(id, "/")
}

// siteServe answers one endpoint: the parameters checked (an unknown or repeated one is refused, so the cache's key
// is the whole query), the cached answer while fresh, else a new one.
func (s *Site) siteServe(ep siteEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil {
			siteError(w, http.StatusBadRequest, "the query can't be read")
			return
		}
		for k, v := range q {
			if !contains(ep.params, k) {
				siteError(w, http.StatusBadRequest, "unknown parameter "+strconv.Quote(clip(k, 32)))
				return
			}
			if len(v) > 1 {
				siteError(w, http.StatusBadRequest, "parameter "+k+" given more than once")
				return
			}
		}
		key := r.URL.Path + "?" + q.Encode()
		now := s.cfg.Now()
		body, gz, ok := s.siteCache.get(key, now)
		if !ok {
			v, err := ep.answer(r, q)
			if err != nil {
				var de *DataError
				if errors.As(err, &de) {
					siteError(w, de.Status, de.Text)
					return
				}
				noteFor(w, "site data: %v", err)
				writeJSON(w, http.StatusInternalServerError, APIError{Error: siteInternalFailed})
				return
			}
			if body, err = json.Marshal(v); err != nil {
				noteFor(w, "site data: %v", err)
				writeJSON(w, http.StatusInternalServerError, APIError{Error: siteInternalFailed})
				return
			}
			body = append(body, '\n')
			gz = s.siteCache.put(key, body, now, now.Add(ep.maxAge))
		}
		h := w.Header()
		h.Set("Content-Type", "application/json; charset=utf-8")
		h.Set("Cache-Control", fmt.Sprintf("public, max-age=%d", int(ep.maxAge/time.Second)))
		writeBody(w, http.StatusOK, body, gz)
	}
}

// siteError is a refusal: {"error": text}, no-store (the site's header), the text in the request's log line.
func siteError(w http.ResponseWriter, status int, text string) {
	noteFor(w, "refused: %s", text)
	writeJSON(w, status, APIError{Error: text})
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// clip cuts s to n bytes (a refusal quotes a parameter's name, never more than that).
func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// count reads a number parameter from 1 to most (def when missing or empty).
func count(q url.Values, name string, def, most int) (int, error) {
	v := strings.TrimSpace(q.Get(name))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 || n > most {
		return 0, BadRequest(fmt.Sprintf("%s must be a number from 1 to %d", name, most))
	}
	return n, nil
}

// nameParam reads a display-name parameter (trimmed; at most maxSiteNameParam bytes).
func nameParam(q url.Values, name string) (string, error) {
	v := strings.TrimSpace(q.Get(name))
	if len(v) > maxSiteNameParam {
		return "", BadRequest(fmt.Sprintf("%s is too long (a display name has at most 16 characters)", name))
	}
	return v, nil
}

func (s *Site) public() (PublicData, error) {
	if s.cfg.Public == nil {
		return nil, &DataError{http.StatusServiceUnavailable, siteNoData}
	}
	return s.cfg.Public, nil
}

func (s *Site) siteHome(r *http.Request, q url.Values) (any, error) {
	p, err := s.public()
	if err != nil {
		return nil, err
	}
	return p.Home(), nil
}

func (s *Site) siteGames(r *http.Request, q url.Values) (any, error) {
	p, err := s.public()
	if err != nil {
		return nil, err
	}
	var gq GamesQuery
	if v := strings.TrimSpace(q.Get("before")); v != "" {
		if gq.Before, err = strconv.ParseInt(v, 10, 64); err != nil || gq.Before < 0 {
			return nil, BadRequest("before must be a match id")
		}
	}
	if gq.N, err = count(q, "n", GamesPage, GamesMax); err != nil {
		return nil, err
	}
	gq.Type = strings.ToLower(strings.TrimSpace(q.Get("type")))
	if gq.Player, err = nameParam(q, "player"); err != nil {
		return nil, err
	}
	return p.Games(gq)
}

func (s *Site) siteGame(r *http.Request, q url.Values) (any, error) {
	p, err := s.public()
	if err != nil {
		return nil, err
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return nil, BadRequest("the id must be a match id")
	}
	return p.Game(id)
}

func (s *Site) siteLeaderboard(r *http.Request, q url.Values) (any, error) {
	p, err := s.public()
	if err != nil {
		return nil, err
	}
	var lq LeaderboardQuery
	if lq.N, err = count(q, "n", LeaderboardPage, LeaderboardMax); err != nil {
		return nil, err
	}
	lq.Type = strings.ToLower(strings.TrimSpace(q.Get("type")))
	if lq.Q, err = nameParam(q, "q"); err != nil {
		return nil, err
	}
	return p.Leaderboard(lq)
}

// SiteDownload is /api/site/download: the client package as the /download page shows it.
type SiteDownload struct {
	Available bool   `json:"available"` // the server hands out a package (Unavailable says why not)
	File      string `json:"file,omitempty"`
	Path      string `json:"path,omitempty"`    // the file's address on this site
	Version   string `json:"version,omitempty"` // the release it is made of
	// Size is the file's size in bytes once built (0: not built yet; the first download builds it)
	Size        int64  `json:"size"`
	Fingerprint string `json:"fingerprint,omitempty"` // the tunnel key's SHA-256 fingerprint the package trusts
	Unavailable string `json:"unavailable,omitempty"`
}

func (s *Site) siteDownload(r *http.Request, q url.Values) (any, error) {
	d := s.cfg.Download
	if d == nil {
		return SiteDownload{Unavailable: siteNoPackage}, nil
	}
	out := SiteDownload{File: d.File, Path: d.Path}
	if d.State != nil {
		out.Fingerprint, out.Unavailable = d.State()
	}
	if d.Info != nil {
		out.Version, out.Size = d.Info()
	}
	out.Available = out.Unavailable == ""
	if !out.Available {
		out.File, out.Path, out.Size = "", "", 0
	}
	return out, nil
}

func (s *Site) siteStatus(r *http.Request, q url.Values) (any, error) {
	st := s.statusNow()
	return StatusJSON{PlayersOnline: st.Online, MatchesRunning: st.Matches, Version: s.cfg.Version, Signup: st.Mode,
		Since: s.started.UTC().Format(time.RFC3339)}, nil
}

// siteEventsOff is /api/site/events on a server without the events' settings (discordevents.Off's JSON).
type siteEventsOff struct {
	V       int      `json:"v"`
	On      bool     `json:"on"`
	Updated *string  `json:"updated"`
	Stale   bool     `json:"stale"`
	Events  []string `json:"events"`
}

func (s *Site) siteEvents(r *http.Request, q url.Values) (any, error) {
	if s.cfg.Events == nil {
		return siteEventsOff{V: 1, Events: []string{}}, nil
	}
	return s.cfg.Events.Events(), nil
}

// isCoverPath is events/<id>/cover: the cover route's path whatever the id.
func isCoverPath(rest string) bool {
	id, ok := strings.CutPrefix(rest, "events/")
	id, ok2 := strings.CutSuffix(id, "/cover")
	return ok && ok2 && id != "" && !strings.Contains(id, "/")
}

// isEventCover says whether r asks for an event's cover (GET or HEAD): a picture like the site folder's, so it is not
// counted against the request rate (a page shows up to 25 of them at once).
func isEventCover(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, sitePrefix)
	return ok && (r.Method == http.MethodGet || r.Method == http.MethodHead) && isCoverPath(rest)
}

// siteEventCover answers /api/site/events/{id}/cover: the server's own copy of an event's cover (EventsData.Cover)
// with the picture's Content-Type and an ETag (its hash at Discord; 304 on a matching If-None-Match). The only
// parameter is h, the hash the list gave: with the current one the answer is cacheable for a day, otherwise for a
// minute (the picture is the current one either way). Anything else is a refusal as everywhere under /api/site/.
func (s *Site) siteEventCover(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		siteError(w, http.StatusBadRequest, "the query can't be read")
		return
	}
	for k, v := range q {
		if k != "h" {
			siteError(w, http.StatusBadRequest, "unknown parameter "+strconv.Quote(clip(k, 32)))
			return
		}
		if len(v) > 1 {
			siteError(w, http.StatusBadRequest, "parameter "+k+" given more than once")
			return
		}
	}
	id, asked := r.PathValue("id"), q.Get("h")
	if len(id) > maxEventID || strings.Trim(id, "0123456789") != "" || len(asked) > maxHashQ {
		siteError(w, http.StatusBadRequest, "the id must be an event id")
		return
	}
	if s.cfg.Events == nil {
		siteError(w, http.StatusNotFound, siteNoCover)
		return
	}
	body, ctype, hash, ok := s.cfg.Events.Cover(id)
	if !ok {
		siteError(w, http.StatusNotFound, siteNoCover)
		return
	}
	etag := `"` + hash + `"`
	h := w.Header()
	if asked == hash {
		h.Set("Cache-Control", eventCoverMaxAge)
	} else {
		h.Set("Cache-Control", eventCoverMaxAgeOdd)
	}
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", ctype)
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

// siteCache keeps each 200 answer until its max-age ends; at most siteCacheEntries (when full, the stale ones go,
// and if none is stale, all of them).
type siteCache struct {
	mu sync.Mutex
	m  map[string]siteCached
}

type siteCached struct {
	body  []byte
	gz    []byte // body gzipped (nil: under gzipMin or not worth it), made once when the answer is cached
	until time.Time
}

func (c *siteCache) get(key string, now time.Time) (body, gz []byte, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || !now.Before(e.until) {
		return nil, nil, false
	}
	return e.body, e.gz, true
}

// put keeps an answer until until and returns it gzipped (nil: not worth it).
func (c *siteCache) put(key string, body []byte, now, until time.Time) []byte {
	var gz []byte
	if len(body) >= gzipMin {
		gz = gzipBytes(body)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) >= siteCacheEntries {
		for k, e := range c.m {
			if !now.Before(e.until) {
				delete(c.m, k)
			}
		}
		if len(c.m) >= siteCacheEntries {
			clear(c.m)
		}
	}
	c.m[key] = siteCached{body: body, gz: gz, until: until}
	return gz
}

// drop forgets every answer (a player's name changed its visibility: the next answers show it as it is now; a browser's
// or a proxy's copy may still last its max-age).
func (c *siteCache) drop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.m)
}

// size is how many answers the cache holds (the tests').
func (c *siteCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}
