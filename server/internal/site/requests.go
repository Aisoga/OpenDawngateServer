package site

import (
	"math"
	"net/http"
	"strconv"
	"strings"
)

// The site's own rate of requests per address (Config.RequestRate, on with Config.Limits).
//
// What counts: every request but a file of the operator's site folder (folderFile: what a reverse proxy would serve
// from disk itself, a page's pictures, scripts and fonts) and the tracker's token API (/api/ outside /api/site/: each
// token has its own rate, DefaultAPIRate, and an invalid token is a failed login of its address; the ticket site asks
// it from one address for all of its users). Directly on the network the listener's rules bound the connections, this
// bounds the requests sent over them; behind a reverse proxy it is the only rate (each request is a new connection of
// the proxy's, so the listener's rate of new connections can't be applied: ConnLimiter).

// requestRated tells whether r takes a token of the address's request rate.
func requestRated(r *http.Request) bool {
	p := r.URL.Path
	return !(strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, sitePrefix))
}

// requestRefused takes a token of the request rate for r's address and answers 429 when there is none left (true:
// answered).
func (s *Site) requestRefused(w http.ResponseWriter, r *http.Request) bool {
	if s.reqs == nil || !requestRated(r) {
		return false
	}
	wait := s.reqs.take(clientAddr(r), s.cfg.Now())
	if wait <= 0 {
		return false
	}
	tooMany(w, r, int(math.Ceil(wait.Seconds())), "the address's request rate ("+
		strconv.FormatFloat(s.cfg.RequestRate.Burst, 'f', -1, 64)+" at once, then "+
		strconv.FormatFloat(s.cfg.RequestRate.PerMinute, 'f', -1, 64)+" a minute)")
	return true
}

// tooMany is a 429 with Retry-After (at least 1 s): JSON under /api and for /status.json (the site's scripts read the
// error and wait out the time), a line of text elsewhere.
func tooMany(w http.ResponseWriter, r *http.Request, after int, why string) {
	w.Header().Set("Retry-After", strconv.Itoa(max(after, 1)))
	text := "Too many requests from your address. Please wait a moment and try again."
	if p := r.URL.Path; p == "/api" || strings.HasPrefix(p, "/api/") || p == "/status.json" {
		apiError(w, http.StatusTooManyRequests, text)
		noteFor(w, "refused: %s", why)
		return
	}
	noteFor(w, "refused: %s", why)
	http.Error(w, text, http.StatusTooManyRequests)
}
