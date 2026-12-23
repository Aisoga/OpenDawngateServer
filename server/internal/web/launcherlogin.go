package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"time"

	"dawngate/server/internal/tunnel"
)

// The launcher's login check (M38): Start-Client's launcher page asks the server whether a login name and password
// would log in before it starts the game, so a wrong password is the page's error and never a game's login screen.
// The path answers only a request that came through the tunnel (a tunnel connection's *tunnel.Addr, with the player's
// real address as the gateway saw it): a plain connection (the lanes' --plain on, a server without the tunnel) is
// refused, so the path adds no second door beside the tunnel's limits. Its body is never logged: it holds the password
// or a kept login's token (LAUNCH5), and so does its answer with stay.

// LauncherLoginPath is the launcher's login check on the HTTP port.
const LauncherLoginPath = "/dawngate/launcher/login"

// maxLauncherLoginBody bounds the check's body: a name and a password within accounts' limits fit many times over.
const maxLauncherLoginBody = 1024

// LauncherLoginRequest is the check's body (JSON). One of three asks (LAUNCH5 added the last two):
//   - name and password (stay: keep the login; label: Start-Client's name for this PC, at most 64 bytes kept): the check;
//     with stay, an answer ok carries a token, shown this once;
//   - name and token (no password): the same check by a kept login (Start-Client's restart: is it still live?);
//   - name, token and logout: the launcher's Log out ends that kept login.
//
// The first two may carry seenWarning (NP6): the id of a warning (LauncherLoginAnswer.Warning) its player has read; the
// check notes it if it passes and answers as without it. A server from before NP6 refuses a body with it (400), so a
// launcher sends it only to a server that sent a warning.
//
// Any other combination is a 400.
type LauncherLoginRequest struct {
	Name     string `json:"name"`
	Password string `json:"password,omitempty"`
	Stay     bool   `json:"stay,omitempty"`
	Label    string `json:"label,omitempty"`
	Token    string `json:"token,omitempty"`
	Logout   bool   `json:"logout,omitempty"`
	// SeenWarning is the id of a warning the player has read (0 = none).
	SeenWarning int64 `json:"seenWarning,omitempty"`
}

// valid reports whether the request is one of the three asks.
func (q LauncherLoginRequest) valid() bool {
	if q.SeenWarning < 0 || (q.SeenWarning != 0 && q.Logout) {
		return false
	}
	if q.Token != "" {
		return q.Password == "" && !q.Stay && q.Label == ""
	}
	return !q.Logout
}

// LauncherLoginAnswer is the check's answer (JSON): ok with the account's persona name, or the Blaze error code the
// game's Authentication::login would get (the same code for an unknown name and a wrong password, as there; an
// unknown, expired or ended token gets the wrong password's). With stay: the kept login's token and how many days it
// lives from its last use (no token when the server keeps none: --login-token-days 0, or This PC without passwords).
// A logout answers ok without a persona. NP6: ban with the banned code after the right password or kept login only
// (never for a wrong one, whose answer doesn't tell that the account is banned) and the persona with it, warning with ok.
type LauncherLoginAnswer struct {
	OK      bool   `json:"ok"`
	Persona string `json:"persona,omitempty"`
	Code    uint16 `json:"code,omitempty"`
	Token   string `json:"token,omitempty"`
	Days    int    `json:"days,omitempty"`

	Ban     *LauncherBan     `json:"ban,omitempty"`
	Warning *LauncherWarning `json:"warning,omitempty"`
}

// LauncherBan is a banned account's ban: until in RFC 3339, UTC ("" = no end); the reason and the number (1 to 3,
// the sum it brought) of the strike it came from, neither for one set by hand.
type LauncherBan struct {
	Until   string `json:"until,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Strikes int    `json:"strikes,omitempty"`
}

// LauncherWarning is the account's newest warning its player hasn't seen: its id (LauncherLoginRequest.SeenWarning),
// the reason and its own number (1 to 3, the sum it brought), also when a later strike followed.
type LauncherWarning struct {
	ID      int64  `json:"id"`
	Reason  string `json:"reason"`
	Strikes int    `json:"strikes"`
}

// LauncherLoginFunc answers a check from the tunnel peer from (blaze.Server.LauncherCheck behind dgserver).
type LauncherLoginFunc func(q LauncherLoginRequest, from netip.Addr) LauncherLoginAnswer

// isLauncherLogin reports whether a request line asks for the check (any method: the path's body is never logged).
func isLauncherLogin(line string) bool {
	f := strings.Fields(line)
	return len(f) >= 2 && urlPath(f[1]) == LauncherLoginPath
}

// serveLauncherLogin answers the check: 404 without one (a server that doesn't offer it), 403 for a plain connection,
// 405 for another method than POST, 413 for a body over its limit, 400 for one that isn't the request's JSON, else 200
// and the answer. The log names the peer, the result and the persona, never the body.
func (h *HTTP) serveLauncherLogin(c net.Conn, peer string, req *request) {
	method := strings.Fields(req.line)[0]
	var out []byte
	ta, status, note := launcherRefusal(c, req, h.LauncherLogin != nil, "no launcher login here", maxLauncherLoginBody)
	if status == "" {
		var in LauncherLoginRequest
		d := json.NewDecoder(bytes.NewReader(req.body))
		d.DisallowUnknownFields()
		if err := d.Decode(&in); err != nil || !in.valid() {
			status, note = "400 Bad Request", "refused: the body isn't the check's JSON"
		} else {
			a := h.LauncherLogin(in, ta.Peer)
			out, _ = json.Marshal(a)
			status = "200 OK"
			what := "the login"
			if in.Token != "" {
				what = "the kept login"
			}
			switch {
			case in.Logout && a.OK:
				note = "the kept login ended (Log out)"
			case in.Logout:
				note = fmt.Sprintf("the Log out was refused (error %#04x)", a.Code)
			case a.OK && a.Token != "":
				note = what + " would pass (persona " + oneLine(a.Persona) + "); a kept login issued"
			case a.OK:
				note = what + " would pass (persona " + oneLine(a.Persona) + ")"
			default:
				note = fmt.Sprintf("%s would be refused (error %#04x)", what, a.Code)
			}
		}
	}
	if h.launcherReply(c, peer, method, LauncherLoginPath, status, out) {
		h.Log.Logf("http", "%s %s %s (launcher login check): %s -> %s", peer, oneLine(method), LauncherLoginPath, note, status)
	}
}

// launcherRefusal is what the launcher's paths refuse before they look at the body, in this order: 404 when the server
// doesn't offer the path (offered; absent says so in the log), 403 for a connection that didn't come through the
// tunnel, 405 for another method than POST, 413 for a body over max. status "" is none, and ta the tunnel's address.
func launcherRefusal(c net.Conn, req *request, offered bool, absent string, max int64) (ta *tunnel.Addr, status, note string) {
	method := strings.Fields(req.line)[0]
	ta, tunnelled := c.RemoteAddr().(*tunnel.Addr)
	switch {
	case !offered:
		return nil, "404 Not Found", absent
	case !tunnelled:
		return nil, "403 Forbidden", "refused: not through the tunnel"
	case method != "POST":
		return nil, "405 Method Not Allowed", "refused: " + oneLine(method)
	case req.size > max:
		return nil, "413 Content Too Large", fmt.Sprintf("refused: a body of %d bytes", req.size)
	}
	return ta, "", ""
}

// launcherReply answers one of the launcher's paths: out as JSON, or (nil) the status as text. false: the connection
// went before the answer (logged).
func (h *HTTP) launcherReply(c net.Conn, peer, method, path, status string, out []byte) bool {
	ctype := "application/json"
	if out == nil {
		out, ctype = []byte(status[4:]+"\n"), "text/plain"
	}
	head := fmt.Sprintf("HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\nCache-Control: no-store\r\n"+
		"X-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n", status, ctype, len(out))
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write(append([]byte(head), out...)); err != nil {
		h.Log.Logf("http", "%s %s %s: %v", peer, oneLine(method), path, err)
		return false
	}
	return true
}
