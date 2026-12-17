// Package site is the server's website: registration in the server's
// sign-up mode (the rules and invite codes), the player's self-service (change the password, delete the account,
// download the own data as JSON), the public status page (players online, matches running, the server's version; no
// names), the forgotten-password help (the operator resets passwords: the server never sends mail) and the
// operator's privacy and terms pages. dgserver serves it over HTTPS (--web-port; a Let's Encrypt certificate for
// --web-domain by TLS-ALPN-01 (acme.go), else a self-signed one (selfsigned.go)), or over plain HTTP on a loopback
// address behind a reverse proxy that serves the domain's HTTPS (--web-proxy; proxy.go).
//
// Server-rendered html/template pages, no script. Every form carries a CSRF token bound to a cookie (csrf.go), every
// POST passes a per-address rate (always on) and, when dgserver's limits are on (internal/limits), the same
// per-address and per-account login backoff as the game's login for the forms that check a password. The
// self-service keeps no login session: each self-service form names the account and is confirmed by its password
// (only the admin page, the issue tracker and the JSON account actions of siteaccount.go have sessions). The request log has
// one line per request (address, method, path, status, what happened) and never a request body: the plain HTTP
// logger (internal/web) hexdumps bodies, so the forms never go through it.
//
// The page names are the client's login-screen links' (internal/sitelinks): / (start), /signup, /password
// (forgotten password), /terms, /privacy; dgserver's plain HTTP port redirects /dawngate/<page> to them. With
// Config.Issues the issue tracker's pages for players are under /issues (issues.go), behind a login with the game
// account (issues_session.go); the admin page gets the tracker's part (admin_issues.go: the issues, hiding claims,
// verdicts, the API's tokens), and its JSON API for a reviewer is under /api (api.go, Bearer tokens, no cookies).
package site

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/sitelinks"
	"dawngate/server/internal/store"
)

// Limiter is the hook for dgserver's limits (*limits.Limiter has these methods; a nil one allows everything).
// Login is asked before a form checks a password (account = the login name lower-cased, "" for a registration, which
// counts only against the address's rate) and LoginDone told the result, so the website can't be used to guess
// passwords past the game's login backoff.
type Limiter interface {
	Login(addr, account string) (wait time.Duration, why string)
	LoginDone(addr, account string, ok bool)
}

// ConnLimiter is dgserver's per-address connection rule as a reverse proxy's requests see it (*limits.Limiter's
// Hold). Directly on the network the listener applies the whole rule (open connections and new ones a second) to each
// TCP connection; behind a reverse proxy every connection is the proxy's, so the site asks it for each request with
// the player's address instead: a request counts as an open connection while it runs. The rate of new connections
// isn't applied per request: a browser sends many requests over one connection, the proxy one connection each, and
// a page with its pictures, scripts and fonts (some 40 files) would run out of it at once (SITEREH found that live).
type ConnLimiter interface {
	Hold(addr string) (release func(), ok bool, why string)
}

// Status is what the public status page shows: no names.
type Status struct {
	PlayersOnline  int
	MatchesRunning int
}

// Config is a site's setup.
type Config struct {
	Store  *store.Store
	Policy accounts.Policy
	// Limits is dgserver's limiter (nil = limits off). FormRate is the site's own rate of POSTs per address,
	// always on (zero = DefaultFormRate). RequestRate is the site's own rate of requests per address to its own
	// routes, on with Limits (zero = DefaultRequestRate; requestRated says which requests count).
	Limits      Limiter
	FormRate    Rate
	RequestRate Rate
	// Status returns the live numbers (nil = none shown); Version is the server's version (Version()).
	Status  func() Status
	Version string
	// Pages is the operator's folder of page texts (privacy.html, terms.html, about.html: HTML fragments put into
	// the page as they are; "" or a missing file = the default text).
	Pages string
	// HSTS sends Strict-Transport-Security (a real certificate: --web-domain).
	HSTS bool
	// Proxy: the site runs behind a reverse proxy on a loopback address (proxy.go): a loopback peer's
	// X-Forwarded-For, X-Real-IP and X-Forwarded-Proto are trusted, nobody else's. PublicURL is the address the proxy
	// serves (https://<domain>/), where a request the proxy forwarded over plain HTTP is redirected. Conns, if set,
	// is the per-address connection rule's cap on open connections, held by each request with the player's address
	// (not by a file the site folder answers: folderFile).
	Proxy     bool
	PublicURL string
	Conns     ConnLimiter
	// Admin is the admin page under /admin (admin.go); nil = none. Policy.Live is the sign-up mode it changes.
	Admin *AdminConfig
	// EndSessions ends the account's running game sessions now (blaze.Server.EndAccountSessions) and returns how
	// many there were; why goes to the server's log. The admin page calls it when it disables, bans or deletes an
	// account, the self-service when a player deletes its own. nil = none (the next login is refused all the same).
	EndSessions func(userID int64, why string) int
	Log         func(format string, a ...any) // one line per request (nil = none)
	Now         func() time.Time
	// Download is the server's client package (dgserver --client-package; nil: none): the page /download and the
	// file at Download.Path.
	Download *Download
	// Issues turns on the issue tracker's pages for players under /issues (issues.go; dgserver --issues): the
	// store's issues (issues.Sync has filled them), a login with the game account, claims. With it the admin page
	// (Admin) gets /admin/issues and /admin/tokens, and the site serves the tracker's API under /api (api.go).
	Issues bool
	// APILimits counts the API's failed Bearer attempts per address (nil = a limiter of the site's own with
	// limits.API(), always on); APIRate is each token's request rate (zero = DefaultAPIRate).
	APILimits Limiter
	APIRate   Rate

	// PagesOff leaves out dgserver's own pages for players (/, /signup, /password, /account/..., /status, /privacy,
	// /terms, /download, /site.css; dgserver --web-pages off), for an operator whose own site has them. The endpoints
	// stay: /status.json, /api/..., the client package's file, /admin and /issues.
	PagesOff bool
	// SiteDir is the operator's own site, a folder of static files served at every address no route of the site's
	// own takes (sitedir.go; dgserver --web-site-dir; "" = none).
	SiteDir string
	// Public is the running server's data for the public JSON under /api/site/ (sitedata.go: home, games, leaderboard;
	// nil = those answer 503, status and download still answer).
	Public PublicData
	// Events is the community's Discord events for /api/site/events and the covers (sitedata.go; dgserver's
	// discordevents.Poller; nil = the list answers "on": false and every cover 404).
	Events EventsData
	// LoadoutArt is the loadout editor's pictures under /api/site/loadoutart/ (loadoutart.go; dgserver fills it from
	// the pictures beside its content file; nil = every name 404).
	LoadoutArt *LoadoutArt
}

// Download is the client package on the website.
type Download struct {
	Path, File string       // the file's URL path (/dawngate/download/<File>) and name
	Handler    http.Handler // serves the file
	// State is the tunnel key's fingerprint and why the server has no package ("" when it has one), for the page
	State func() (fingerprint, unavailable string)
	// Info is the release the package is made of and the file's size once built (0 before), for /api/site/download
	Info func() (version string, size int64)
}

// PageDownload is the client package's page.
const PageDownload = "download"

// Rate is a token bucket: PerMinute tokens a minute, at most Burst saved up.
type Rate struct {
	PerMinute float64
	Burst     float64
}

// DefaultFormRate is the POSTs one address may send: 10 at once, then one every 6 s. A player needs a handful; each
// POST may run an argon2id check (19 MiB, about 30 ms).
var DefaultFormRate = Rate{PerMinute: 10, Burst: 10}

// DefaultRequestRate is the requests one address may send to the site's own routes (the public JSON under
// /api/site/, /status.json, the account's and the rules' JSON, /admin, /issues): 300 at once, then ten a second. A page
// of the operator's site asks one to three of them (a household or a LAN party behind one address loads pages at the
// same time; the site's script waits out a short Retry-After once). Behind a reverse proxy it is the only rate on them
// (the rate of new connections counts connections, and each request is a connection of the proxy's).
var DefaultRequestRate = Rate{PerMinute: 600, Burst: 300}

// Site is the website's handler.
type Site struct {
	cfg     Config
	mux     *http.ServeMux
	key     []byte // the CSRF tokens' HMAC key (new at every start: an open form is then refused once, then works)
	pages   map[string]*template.Template
	forms   *buckets
	reqs    *buckets // RequestRate's (nil with the limits off)
	gz      *gzipCache
	started time.Time
	admin   *adminState  // nil without Config.Admin
	players *playerState // the players' sessions (siteaccount.go's login, the issue tracker's)
	api     *apiState    // the tracker's API; nil without Config.Issues
	// siteCache keeps the public JSON's answers for their max-age (sitedata.go)
	siteCache *siteCache
}

//go:embed templates/*.html static/site.css
var files embed.FS

// The page names are the client's login-screen links' (the internal/sitelinks, the one list of them: the setups
// write the links, dgserver's HTTP port serves its fallback pages and redirects there).
const (
	PageIndex    = sitelinks.Index
	PageSignup   = sitelinks.Signup
	PagePassword = sitelinks.Password
	PageTerms    = sitelinks.Terms
	PagePrivacy  = sitelinks.Privacy
)

// Pages are the client's link targets, in sitelinks' order.
var Pages = sitelinks.Pages

// New makes the site.
func New(cfg Config) (*Site, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("site: no account store")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.FormRate.PerMinute <= 0 {
		cfg.FormRate = DefaultFormRate
	}
	if cfg.Version == "" {
		cfg.Version = Version()
	}
	if cfg.RequestRate.PerMinute <= 0 {
		cfg.RequestRate = DefaultRequestRate
	}
	s := &Site{cfg: cfg, key: make([]byte, 32), pages: map[string]*template.Template{}, forms: newBuckets(cfg.FormRate),
		gz: newGzipCache(gzipCacheBytes), started: cfg.Now()}
	if cfg.Limits != nil {
		s.reqs = newBuckets(cfg.RequestRate)
	}
	if _, err := rand.Read(s.key); err != nil {
		return nil, err
	}
	base, err := template.New("layout.html").Funcs(template.FuncMap{"upper": strings.ToUpper, "rows": rowsArg}).
		ParseFS(files, "templates/layout.html")
	if err != nil {
		return nil, err
	}
	names, err := fs.Glob(files, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		page := strings.TrimSuffix(filepath.Base(n), ".html")
		if page == "layout" {
			continue
		}
		t, err := template.Must(base.Clone()).ParseFS(files, n)
		if err != nil {
			return nil, err
		}
		s.pages[page] = t
	}
	css, err := files.ReadFile("static/site.css")
	if err != nil {
		return nil, err
	}
	m := http.NewServeMux()
	page := func(pattern string, h http.HandlerFunc) { // dgserver's own pages for players (none with PagesOff)
		if !cfg.PagesOff {
			m.HandleFunc(pattern, h)
		}
	}
	page("GET /{$}", s.index)
	page("GET /"+PageSignup, s.signupForm)
	page("POST /"+PageSignup, s.signup)
	page("GET /"+PagePassword, s.passwordHelp)
	page("GET /account/password", s.changeForm)
	page("POST /account/password", s.change)
	page("GET /account/delete", s.deleteForm)
	page("POST /account/delete", s.delete)
	page("GET /account/data", s.dataForm)
	page("POST /account/data", s.data)
	page("GET /account/privacy", s.privacyForm)
	page("POST /account/privacy", s.privacyChange)
	page("GET /status", s.status)
	m.HandleFunc("GET /status.json", s.statusJSON)
	page("GET /"+PagePrivacy, s.operatorPage(PagePrivacy, "Privacy"))
	page("GET /"+PageTerms, s.operatorPage(PageTerms, "Terms of use"))
	if d := cfg.Download; d != nil {
		page("GET /"+PageDownload, s.downloadPage)
		m.Handle("GET "+d.Path, d.Handler)
	}
	if cfg.Admin != nil {
		s.admin = newAdminState(*cfg.Admin, cfg.Now)
		s.adminRoutes(m)
	}
	s.players = newPlayerState() // the players' sessions: the JSON account actions' and the issue tracker's
	if cfg.Issues {
		s.issuesRoutes(m)
		s.siteRulesRoutes(m) // the players' side as JSON under /api/site/rules (siterules.go)
		s.api = newAPIState(cfg)
		s.apiRoutes(m)
		if cfg.Admin != nil {
			s.adminIssuesRoutes(m)
		}
	}
	s.siteDataRoutes(m)    // the public JSON under /api/site/ (sitedata.go)
	s.siteAccountRoutes(m) // the players' account actions as JSON under /api/site/account/ (siteaccount.go)
	s.loadoutArtRoutes(m)  // the loadout editor's pictures under /api/site/loadoutart/ (loadoutart.go)
	style := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(css)
	}
	page("GET /site.css", style)
	m.HandleFunc("GET "+StylePath, style) // the pages' own link: the admin and issues pages keep it with PagesOff
	if cfg.SiteDir != "" {
		m.HandleFunc("/", s.siteFolder)
	} else {
		m.HandleFunc("/", s.notFound)
	}
	s.mux = m
	return s, nil
}

// StylePath is the stylesheet of dgserver's own pages (also at /site.css while they are on).
const StylePath = "/dawngate/site.css"

// notFound is dgserver's own page for an address without one.
func (s *Site) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, "message", &view{Title: "Not found", Text: "There is no page here."})
}

// maxBody bounds a form's body (the fields are short; a longer body is refused before it is read).
const maxBody = 8 << 10

// recorder keeps the status and the note for the request's log line.
type recorder struct {
	http.ResponseWriter
	status int
	note   string
	gzip   bool // the request accepts gzip (acceptsGzip): the JSON and the site folder's files may be sent compressed
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection (the download's own write deadline).
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// ServeHTTP answers one request: the security headers, the body limit, the page and the log line.
func (s *Site) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self'; "+
		"frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if s.cfg.HSTS {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
	limit := int64(maxBody)
	if s.cfg.Issues && (strings.HasPrefix(r.URL.Path, "/issues/") || strings.HasPrefix(r.URL.Path, rulesPrefix+"/")) &&
		strings.HasSuffix(r.URL.Path, "/claim") {
		limit = maxClaimBody // a claim's note may be 1,000 characters of 4 bytes each
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	rec := &recorder{ResponseWriter: w, gzip: acceptsGzip(r)}
	r, https := s.fromProxy(r)
	folder := s.folderFile(r) || isLoadoutArt(r) || isEventCover(r) // static files: no request rate, no connection held
	switch {
	case !https && s.cfg.PublicURL != "":
		rec.note = "plain HTTP at the proxy: redirected to HTTPS"
		s.toHTTPS(rec, r)
	case !folder && s.requestRefused(rec, r):
	case s.cfg.Proxy && s.cfg.Conns != nil && !folder:
		release, ok, why := s.cfg.Conns.Hold(clientAddr(r))
		if !ok {
			tooMany(rec, r, 5, "limits: "+why)
			break
		}
		s.mux.ServeHTTP(rec, r)
		release()
	default:
		s.mux.ServeHTTP(rec, r)
	}
	if s.cfg.Log != nil {
		note := ""
		if rec.note != "" {
			note = ": " + rec.note
		}
		s.cfg.Log("%s %s %s -> %d%s", clientAddr(r), r.Method, r.URL.Path, max(rec.status, 200), note)
	}
}

// noteFor puts a note into the request's log line.
// endSessions ends the account's game sessions (Config.EndSessions) and says so for a page.
func (s *Site) endSessions(userID int64, why string) string {
	if s.cfg.EndSessions == nil {
		return ""
	}
	switch n := s.cfg.EndSessions(userID, why); n {
	case 0:
		return " It wasn't logged into the game."
	case 1:
		return " Its game session ends now (the player goes back to the login screen; a match it was in loses it)."
	default:
		return fmt.Sprintf(" Its %d game sessions end now (the player goes back to the login screen; a match it was in "+
			"loses it).", n)
	}
}

func noteFor(w http.ResponseWriter, format string, a ...any) {
	if rec, ok := w.(*recorder); ok {
		rec.note = fmt.Sprintf(format, a...)
	}
}

// clientAddr is the request's source address (its IP; "" if unknown).
func clientAddr(r *http.Request) string {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return ap.Addr().Unmap().String()
	}
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return h
	}
	return r.RemoteAddr
}

func sourceAddr(r *http.Request) netip.Addr {
	a, _ := netip.ParseAddr(clientAddr(r))
	return a
}

// view is every page's data.
type view struct {
	Title   string
	Text    string // a paragraph (plain text)
	Error   string // the form's error line
	Done    string // the success line
	CSRF    string
	Mode    string // the sign-up mode
	Name    string // the form's login name (kept after an error; never a password)
	Display string
	Fields  map[string]string // field -> its error
	Rules   rules
	Status  *statusView
	HTML    template.HTML // the operator's page text
	Version string
	Pages   string     // where the operator's texts go
	Admin   *adminView // the admin pages' data (nil on the player's pages)
	// Download is the client package's link and state (nil: the server hands out none)
	Download *downloadView
	// Issues: the issue tracker is on (the nav's link); Tracker is its pages' data (nil elsewhere)
	Issues  bool
	Tracker *issuesView
}

type downloadView struct {
	Path, File, Fingerprint, Unavailable string
}

type rules struct{ MinName, MaxName, MinDisplay, MaxDisplay, MinPassword, MaxPassword int }

var theRules = rules{accounts.MinName, accounts.MaxName, accounts.MinDisplay, accounts.MaxDisplay, accounts.MinPassword,
	accounts.MaxPassword}

func (s *Site) render(w http.ResponseWriter, r *http.Request, status int, page string, v *view) {
	t := s.pages[page]
	if t == nil {
		http.Error(w, "no page "+page, http.StatusInternalServerError)
		return
	}
	v.Version, v.Mode, v.Rules, v.Issues = s.cfg.Version, s.cfg.Policy.CurrentMode().String(), theRules, s.cfg.Issues
	if d := s.cfg.Download; d != nil && v.Download == nil {
		v.Download = &downloadView{Path: d.Path, File: d.File}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := t.ExecuteTemplate(w, "layout.html", v); err != nil && s.cfg.Log != nil {
		s.cfg.Log("%s %s: template: %v", clientAddr(r), r.URL.Path, err)
	}
}

func (s *Site) index(w http.ResponseWriter, r *http.Request) {
	v := &view{Title: "Dawngate community server", HTML: s.operatorText("about")}
	if st := s.statusNow(); st != nil {
		v.Status = st
	}
	s.render(w, r, http.StatusOK, "index", v)
}

// downloadPage is the client package's page: the file, the key's fingerprint and the three steps.
func (s *Site) downloadPage(w http.ResponseWriter, r *http.Request) {
	d := s.cfg.Download
	v := &downloadView{Path: d.Path, File: d.File}
	if d.State != nil {
		v.Fingerprint, v.Unavailable = d.State()
	}
	s.render(w, r, http.StatusOK, PageDownload, &view{Title: "Download the game client", Download: v})
}

func (s *Site) passwordHelp(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "password", &view{Title: "Forgotten password"})
}

// operatorText reads the operator's page text <Pages>\<name>.html ("" when there is none).
func (s *Site) operatorText(name string) template.HTML {
	if s.cfg.Pages == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(s.cfg.Pages, name+".html"))
	if err != nil || len(b) > 256<<10 {
		return ""
	}
	return template.HTML(b) // the operator's own text, trusted as the operator's
}

func (s *Site) operatorPage(name, title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v := &view{Title: title, HTML: s.operatorText(name), Pages: s.cfg.Pages}
		s.render(w, r, http.StatusOK, name, v)
	}
}

// ---- the status page ----

type statusView struct {
	Online, Matches int
	Live            bool
	Since           string
	Mode            string
}

func (s *Site) statusNow() *statusView {
	v := &statusView{Since: s.started.UTC().Format("2006-01-02 15:04 UTC"), Mode: s.cfg.Policy.CurrentMode().String()}
	if s.cfg.Status != nil {
		st := s.cfg.Status()
		v.Online, v.Matches, v.Live = st.PlayersOnline, st.MatchesRunning, true
	}
	return v
}

func (s *Site) status(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, "status", &view{Title: "Server status", Status: s.statusNow()})
}

// StatusJSON is /status.json's answer.
type StatusJSON struct {
	PlayersOnline  int    `json:"playersOnline"`
	MatchesRunning int    `json:"matchesRunning"`
	Version        string `json:"version"`
	Signup         string `json:"signup"`
	Since          string `json:"since"`
}

func (s *Site) statusJSON(w http.ResponseWriter, r *http.Request) {
	st := s.statusNow()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(StatusJSON{PlayersOnline: st.Online, MatchesRunning: st.Matches, Version: s.cfg.Version,
		Signup: st.Mode, Since: s.started.UTC().Format(time.RFC3339)})
}

// ---- the per-address form rate ----

type bucket struct {
	tokens float64
	last   time.Time
}

type buckets struct {
	rate Rate
	mu   sync.Mutex
	m    map[string]*bucket
	tick time.Time
}

func newBuckets(r Rate) *buckets { return &buckets{rate: r, m: map[string]*bucket{}} }

// take takes a token for addr at now: 0 = allowed, else how long until the next one.
func (b *buckets) take(addr string, now time.Time) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	per := b.rate.PerMinute / 60
	if now.Sub(b.tick) > time.Minute || len(b.m) > 10000 { // forget full buckets
		b.tick = now
		for k, v := range b.m {
			if v.tokens+now.Sub(v.last).Seconds()*per >= b.rate.Burst {
				delete(b.m, k)
			}
		}
	}
	v := b.m[addr]
	if v == nil {
		v = &bucket{tokens: b.rate.Burst, last: now}
		b.m[addr] = v
	}
	v.tokens = min(b.rate.Burst, v.tokens+now.Sub(v.last).Seconds()*per)
	v.last = now
	if v.tokens >= 1 {
		v.tokens--
		return 0
	}
	return time.Duration((1 - v.tokens) / per * float64(time.Second))
}
