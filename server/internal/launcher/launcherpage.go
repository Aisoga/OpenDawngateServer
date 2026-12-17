package launcher

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync/atomic"
	"time"
)

// The launcher's page (LAUNCH1): Start-Client serves it on a loopback port of its own and
// opens it in an app window (appwindow_*.go). The page is static (launcherweb/, embedded: the markup, its style, its
// script and the two OFL fonts with their licences); everything it shows comes from GET /api/state, everything it
// does goes through POST /api/<call> (launcherapp.go).
//
// The guard, for every request: the exact Host 127.0.0.1:<port> (DNS rebinding), no Sec-Fetch-Site but none,
// same-origin or nothing (another site's request is refused, a GET too), no Service-Worker header, an Origin only of
// the page itself; for /api/ also this run's token in the header X-Dawngate-Launcher (32 random bytes, handed to the
// window in the URL's fragment, which no request line carries: a page of another origin can't set the header
// without a CORS preflight, which is never granted) and a POST's body as application/json (at most 16 KB). The
// answers carry a CSP without inline script, nosniff, no-store and no framing.

// DefaultLauncherAddr is where the launcher's page is served (--launcher-addr): this PC only. A fixed port keeps the
// page's origin (Edge's storage for it) the same from start to start, and lets a second Start-Client find the first.
const DefaultLauncherAddr = "127.0.0.1:17880"

// launcherTokenHeader carries the run's token on every /api/ call.
const launcherTokenHeader = "X-Dawngate-Launcher"

// launcherCSP is the page's Content-Security-Policy: its own files only, no inline script or style.
const launcherCSP = "default-src 'self'; img-src 'self' data:; style-src 'self'; font-src 'self'; frame-ancestors 'none'; " +
	"form-action 'none'; base-uri 'none'"

// launcherMarker is POST /focus's answer: a second Start-Client knows the first one by it.
const launcherMarker = "OpenDawngate launcher"

// launcherBodyMax bounds a call's body.
const launcherBodyMax = 16 << 10

//go:embed launcherweb
var launcherWeb embed.FS

// launcherFiles are the page's files by path, with their types.
var launcherFiles = map[string]string{
	"/":                               "text/html; charset=utf-8",
	"/launcher.css":                   "text/css; charset=utf-8",
	"/launcher.js":                    "text/javascript; charset=utf-8",
	"/fonts/Cinzel.ttf":               "font/ttf",
	"/fonts/AlegreyaSans-Regular.ttf": "font/ttf",
	"/fonts/AlegreyaSans-Bold.ttf":    "font/ttf",
	"/fonts/OFL_cinzel.txt":           "text/plain; charset=utf-8",
	"/fonts/OFL_alegreyasans.txt":     "text/plain; charset=utf-8",
}

// launcherLater are the page's calls that later versions add: answered 501 until then (none left: the
// content list and its switches came with LAUNCH2b, the login with LAUNCH4b). The first start's calls are serveFirst's
// (firstCalls: 409 in main).
var launcherLater = map[string]bool{}

// launcherPage is the page's HTTP handler.
type launcherPage struct {
	host  string // the exact Host: 127.0.0.1:<port>
	token string
	app   *launcherApp
	files fs.FS
	logf  func(format string, a ...any) // nil: none
	// first is the first start's state while the page runs before main (launcherfirst.go; app is nil then), next the
	// main page it was handed over to (every request goes there from then on)
	first *firstPhase
	next  atomic.Pointer[launcherPage]
	// refused counts the requests the guard refused (the first ones are logged)
	refused atomic.Int64
}

// newLauncherToken is a run's token: 32 random bytes as hex.
func newLauncherToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func newLauncherPage(host, token string, app *launcherApp, logf func(string, ...any)) *launcherPage {
	sub, err := fs.Sub(launcherWeb, "launcherweb")
	if err != nil {
		panic(err)
	}
	return &launcherPage{host: host, token: token, app: app, files: sub, logf: logf}
}

// URL is the page's address for the window, the token in its fragment.
func (p *launcherPage) URL() string { return "http://" + p.host + "/#t=" + p.token }

func (p *launcherPage) refuse(w http.ResponseWriter, r *http.Request, code int, why string) {
	if n := p.refused.Add(1); n <= 20 && p.logf != nil {
		p.logf("page: %s %s refused: %s", r.Method, cleanLine(r.URL.Path), why)
	}
	http.Error(w, why, code)
}

// guard is the checks every request passes ("" = allowed, else why not).
func (p *launcherPage) guard(r *http.Request) string {
	if r.Host != p.host {
		return "wrong host"
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
	default:
		return "another site"
	}
	if r.Header.Get("Service-Worker") != "" {
		return "no service workers"
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+p.host {
		return "foreign origin"
	}
	return ""
}

func (p *launcherPage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if n := p.next.Load(); n != nil {
		n.ServeHTTP(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Security-Policy", launcherCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	if why := p.guard(r); why != "" {
		p.refuse(w, r, http.StatusForbidden, why)
		return
	}
	if p.serveFirst(w, r) { // the first start's state and calls (launcherfirst.go)
		return
	}
	switch {
	case r.URL.Path == "/focus":
		if r.Method != http.MethodPost || !jsonBody(r) {
			p.refuse(w, r, http.StatusMethodNotAllowed, "POST with a JSON body")
			return
		}
		p.app.Focus()
		launcherReply(w, http.StatusOK, map[string]any{"ok": true, "launcher": launcherMarker})
	case strings.HasPrefix(r.URL.Path, "/api/"):
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(launcherTokenHeader)), []byte(p.token)) != 1 {
			p.refuse(w, r, http.StatusForbidden, "no token")
			return
		}
		p.api(w, r)
	default:
		p.static(w, r)
	}
}

// jsonBody says whether a request's body is declared as JSON.
func jsonBody(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}

func (p *launcherPage) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		p.refuse(w, r, http.StatusMethodNotAllowed, "GET only")
		return
	}
	if r.URL.Path == "/emblem" { // the project's emblem, when it has one (launcherart.go)
		serveEmblem(w, r)
		return
	}
	if p.app != nil && p.app.art.serve(w, r) { // the copy's art and the skins' cards (launcherart.go)
		return
	}
	typ, ok := launcherFiles[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	b, err := fs.ReadFile(p.files, path.Clean(name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

func launcherReply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	b, _ := json.Marshal(v)
	w.Write(b)
}

// launcherCallError is a call's refusal with its HTTP status.
type launcherCallError struct {
	code int
	msg  string
}

func (e *launcherCallError) Error() string { return e.msg }

func callErr(code int, format string, a ...any) error {
	return &launcherCallError{code: code, msg: fmt.Sprintf(format, a...)}
}

// The state's long poll: GET /api/state?after=<mark> answers as soon as the state differs from the one the page
// holds (its mark is the header X-Dawngate-State of the answer it got), else after stateWait with the same state. So a
// change shows on the page at once, and a progress bar moves as its numbers do. Without after it answers at once.
const (
	launcherStateHeader = "X-Dawngate-State"
	stateWait           = 25 * time.Second
)

// stateTick is how often a waiting poll looks at the state again.
var stateTick = 40 * time.Millisecond

// serveState answers GET /api/state for whichever page serves now (the first start's, then main: a waiting poll
// follows the hand-over).
func (p *launcherPage) serveState(w http.ResponseWriter, r *http.Request) {
	after := r.URL.Query().Get("after")
	deadline := time.Now().Add(stateWait)
	for {
		q := p
		for n := q.next.Load(); n != nil; n = q.next.Load() {
			q = n
		}
		var v any
		if q.first != nil {
			v = q.first.State()
		} else {
			v = q.app.State()
		}
		b, _ := json.Marshal(v)
		sum := sha256.Sum256(b)
		mark := hex.EncodeToString(sum[:8])
		if after == "" || after != mark || !time.Now().Before(deadline) {
			w.Header().Set(launcherStateHeader, mark)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Write(b)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(stateTick):
		}
	}
}

// api answers the page's calls.
func (p *launcherPage) api(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/state" {
		if r.Method != http.MethodGet {
			p.refuse(w, r, http.StatusMethodNotAllowed, "GET only")
			return
		}
		p.serveState(w, r)
		return
	}
	if r.Method != http.MethodPost {
		p.refuse(w, r, http.StatusMethodNotAllowed, "POST only")
		return
	}
	if !jsonBody(r) {
		p.refuse(w, r, http.StatusUnsupportedMediaType, "a JSON body")
		return
	}
	var req struct {
		Tag     string `json:"tag"`
		Address string `json:"address"`
		Name    string `json:"name"`
		Key     string `json:"key"`
		// the login (launcheraccount.go): the password goes to the check and the run's memory, never into a log
		Password string `json:"password"`
		Stay     bool   `json:"stay"`
		Page     string `json:"page"`
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, launcherBodyMax+1))
	if err != nil || len(body) > launcherBodyMax {
		p.refuse(w, r, http.StatusRequestEntityTooLarge, "the body is too big")
		return
	}
	if len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			launcherReply(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "The call's body isn't JSON."})
			return
		}
	}
	var res map[string]any
	switch r.URL.Path {
	case "/api/select":
		err = p.app.Select(req.Tag)
	case "/api/add":
		var tag string
		if tag, err = p.app.Add(req.Address, req.Name); err == nil {
			res = map[string]any{"tag": tag}
		}
	case "/api/remove":
		err = p.app.Remove(req.Tag)
	case "/api/trust":
		err = p.app.Trust(req.Tag, req.Key)
	case "/api/play":
		err = p.app.Play()
	case "/api/game/close":
		err = p.app.CloseGame()
	case "/api/quit":
		p.app.Quit("the page's Quit")
	case "/api/login":
		err = p.app.Login(req.Tag, req.Name, req.Password, req.Stay)
	case "/api/logout":
		err = p.app.Logout(req.Tag)
	case "/api/link":
		var u string
		if u, err = p.app.Link(req.Tag, req.Page); err == nil {
			res = map[string]any{"url": u}
		}
	case "/api/content/refresh":
		err = p.app.ContentRefresh(req.Tag)
	case "/api/switch":
		var sw contentSwitchCall
		if sw, err = parseSwitch(body); err == nil {
			err = p.app.ContentSwitch(sw.Tag, sw.Kind, sw.Name, *sw.On)
		}
	case "/api/play/cancel":
		err = p.app.CancelPlay()
	default:
		if launcherLater[r.URL.Path] {
			launcherReply(w, http.StatusNotImplemented, map[string]any{"ok": false, "error": "Not in this version of the launcher."})
			return
		}
		http.NotFound(w, r)
		return
	}
	if err != nil {
		code := http.StatusConflict
		var ce *launcherCallError
		if errors.As(err, &ce) {
			code = ce.code
		}
		launcherReply(w, code, map[string]any{"ok": false, "error": cleanLine(err.Error())})
		return
	}
	if res == nil {
		res = map[string]any{}
	}
	res["ok"] = true
	launcherReply(w, http.StatusOK, res)
}

// serveLauncherPage listens on addr (a loopback address) and serves the page until the returned stop. A port in use
// by another program falls back to a free one on the same address (port 0: the page's origin, and so Edge's storage
// for it, differs for that run). A running launcher of Start-Client's own is found before (focusRunningLauncher).
func serveLauncherPage(addr string, mk func(host string) *launcherPage) (*launcherPage, func(), error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, nil, fmt.Errorf("--launcher-addr %s: %v (an address with a port, such as %s)", addr, err, DefaultLauncherAddr)
	}
	if ip := net.ParseIP(host).To4(); ip == nil || !ip.IsLoopback() {
		return nil, nil, fmt.Errorf("--launcher-addr %s: a loopback address such as %s", addr, DefaultLauncherAddr)
	}
	ln, err := net.Listen("tcp4", addr)
	if err != nil {
		ln, err = net.Listen("tcp4", net.JoinHostPort(host, "0"))
		if err != nil {
			return nil, nil, fmt.Errorf("the launcher's page can't be served on %s: %v", host, err)
		}
	}
	p := mk(ln.Addr().String())
	hs := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10}
	go hs.Serve(ln)
	return p, func() { hs.Close() }, nil
}

// focusRunningLauncher asks a launcher at addr to bring its window forward: true when one answered as Start-Client's
// launcher (a second start then ends).
func focusRunningLauncher(addr string) bool {
	allowForeground() // the running launcher may then take the foreground, which this program has
	c := &http.Client{Timeout: 3 * time.Second}
	req, err := http.NewRequest(http.MethodPost, "http://"+addr+"/focus", strings.NewReader("{}"))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var a struct {
		Launcher string `json:"launcher"`
	}
	return resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&a) == nil &&
		a.Launcher == launcherMarker
}
