package launcher

import (
	"crypto/subtle"
	"fmt"
	"mime"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
)

// What the launcher's page and an extension's page (exteditor.go) share: the guard every request passes, the
// headers of every answer and the loopback listener. Each page has an address and a token of its own and takes its
// token in a header of its own, so neither can call the other's API: another port is another origin (refused by
// Sec-Fetch-Site and Origin), and it doesn't hold the token.

// launcherCSP is the pages' Content-Security-Policy: their own files only, no inline script or style.
const launcherCSP = "default-src 'self'; img-src 'self' data:; style-src 'self'; font-src 'self'; frame-ancestors 'none'; " +
	"form-action 'none'; base-uri 'none'"

// pageGuard is a page's address, token and refusals.
type pageGuard struct {
	host   string // the exact Host: 127.0.0.1:<port>
	token  string
	header string                        // the header that carries the token on every /api/ call
	name   string                        // the page in the log's lines
	logf   func(format string, a ...any) // nil: none
	// refused counts the requests the guard refused (the first ones are logged)
	refused atomic.Int64
}

// URL is the page's address for the window, the token in its fragment.
func (p *pageGuard) URL() string { return "http://" + p.host + "/#t=" + p.token }

func (p *pageGuard) refuse(w http.ResponseWriter, r *http.Request, code int, why string) {
	if n := p.refused.Add(1); n <= 20 && p.logf != nil {
		p.logf("%s: %s %s refused: %s", p.name, r.Method, cleanLine(r.URL.Path), why)
	}
	http.Error(w, why, code)
}

// guard is the checks every request passes ("" = allowed, else why not).
func (p *pageGuard) guard(r *http.Request) string {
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

// admit sets the answer's headers and lets a request in, or refuses it (false).
func (p *pageGuard) admit(w http.ResponseWriter, r *http.Request) bool {
	h := w.Header()
	h.Set("Content-Security-Policy", launcherCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	if why := p.guard(r); why != "" {
		p.refuse(w, r, http.StatusForbidden, why)
		return false
	}
	return true
}

// hasToken lets an /api/ call with this run's token in, or refuses it (false).
func (p *pageGuard) hasToken(w http.ResponseWriter, r *http.Request) bool {
	if subtle.ConstantTimeCompare([]byte(r.Header.Get(p.header)), []byte(p.token)) != 1 {
		p.refuse(w, r, http.StatusForbidden, "no token")
		return false
	}
	return true
}

// jsonBody says whether a request's body is declared as JSON.
func jsonBody(r *http.Request) bool {
	t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && t == "application/json"
}

// loopbackAddr checks a page's address (the flag's): a loopback IPv4 address with a port.
func loopbackAddr(flag, addr, def string) (host string, port int, err error) {
	host, ps, err := net.SplitHostPort(addr)
	if err == nil {
		port, err = strconv.Atoi(ps)
	}
	if err != nil || port < 0 || port > 65535 {
		return "", 0, fmt.Errorf("--%s %s: %v (an address with a port, such as %s)", flag, addr, err, def)
	}
	if ip := net.ParseIP(host).To4(); ip == nil || !ip.IsLoopback() {
		return "", 0, fmt.Errorf("--%s %s: a loopback address such as %s", flag, addr, def)
	}
	return host, port, nil
}

// listenLoopback listens for a page on addr, when that port is taken on one of the next ones, else on any free one of
// the same address (the page's origin, and so the browser engine's storage for it, differs for that run).
func listenLoopback(flag, addr, def string, next int) (net.Listener, error) {
	host, port, err := loopbackAddr(flag, addr, def)
	if err != nil {
		return nil, err
	}
	for i := 0; i <= next && port+i <= 65535; i++ {
		ln, err := net.Listen("tcp4", net.JoinHostPort(host, strconv.Itoa(port+i)))
		if err == nil {
			return ln, nil
		}
	}
	return net.Listen("tcp4", net.JoinHostPort(host, "0"))
}
