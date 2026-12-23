package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"strings"
	"time"
)

// "Call players" for the launchers (for operators: docs/hosting.md *Call players*): a launcher in the tray
// listens at LauncherListenPath for the calls of custom lobbies that want players, and says at LauncherComingPath that
// its player follows one. Both paths hold to the login check's rules (launcherlogin.go): 404 when the server doesn't
// offer them, 403 for a connection that didn't come through the tunnel, 405, 413, 400, and the body is never logged,
// since it holds a kept login's token or a ticket. Neither is an answer's ticket or join code.
//
// What is decided here is only what a request looks like; who may listen, and what a listener hears, is behind the two
// functions (blaze's calls.go).

const (
	// LauncherListenPath starts, continues and ends a launcher's listening.
	LauncherListenPath = "/dawngate/launcher/listen"
	// LauncherComingPath says that a launcher's player follows a call.
	LauncherComingPath = "/dawngate/launcher/coming"
)

// Bounds of a request.
const (
	maxLauncherCallsBody = 1024 // as the login check's: a name and a token fit many times over
	maxListenKinds       = 8
	maxListenKind        = 32
	maxListenTicket      = 128
)

// LauncherListenRequest is a listen body (JSON), one of three asks:
//   - name, token and kinds: start listening with the kept login for those kinds of calls (a kind the server doesn't
//     know is passed over, so a later launcher may ask an earlier server);
//   - ticket and after: wait for the calls with a number above after (left out: 0);
//   - ticket and stop: stop listening.
//
// Any other combination is a 400, as is a field that isn't here.
type LauncherListenRequest struct {
	Name   string   `json:"name,omitempty"`
	Token  string   `json:"token,omitempty"`
	Kinds  []string `json:"kinds,omitempty"`
	Ticket string   `json:"ticket,omitempty"`
	After  *int64   `json:"after,omitempty"`
	Stop   bool     `json:"stop,omitempty"`
}

func (q LauncherListenRequest) valid() bool {
	if q.Ticket != "" { // a wait or the stop
		return len(q.Ticket) <= maxListenTicket && q.Name == "" && q.Token == "" && q.Kinds == nil &&
			(q.After == nil || *q.After >= 0 && !q.Stop)
	}
	if q.Name == "" || q.Token == "" || q.After != nil || q.Stop || len(q.Kinds) == 0 || len(q.Kinds) > maxListenKinds {
		return false
	}
	for _, k := range q.Kinds {
		if k == "" || len(k) > maxListenKind {
			return false
		}
	}
	return true
}

// LauncherCall is a call as a launcher gets it. A custom game's: which lobby wants players, by its creator's name, its
// map and mod (from the server's own lists) and its seats as they are now, never the lobby's title, which its creator
// types freely. The PvP queue's: who waits first, how many do, and in how many seconds the match starts; it has no code.
type LauncherCall struct {
	ID       string `json:"id"`
	N        int64  `json:"n"`    // the calls count up; the launcher waits for those after the last it has
	Kind     string `json:"kind"` // "custom", "queue"
	By       string `json:"by"`
	Map      string `json:"map"` // the map's tag
	MapName  string `json:"map_name"`
	Mod      string `json:"mod"` // the mod's id ("": none)
	ModTitle string `json:"mod_title"`
	Players  int64  `json:"players"`
	Seats    int64  `json:"seats"`
	Code     string `json:"code"` // a join code of the creator's: a secret of whoever may join
	AgeS     int64  `json:"age_s"`
	StartsS  int64  `json:"starts_s,omitempty"` // the queue's (0: not known)
}

// LauncherListenAnswer is a listen answer (JSON). A start: ok with the ticket and the number to wait after, or the login
// check's error code (with the ban, when it is one). A wait: ok with the calls (maybe none) and the next number, or again when the ticket ran out (the
// launcher starts anew). A stop: ok.
type LauncherListenAnswer struct {
	OK     bool            `json:"ok"`
	Code   uint16          `json:"code,omitempty"`
	Ban    *LauncherBan    `json:"ban,omitempty"`
	Again  bool            `json:"again,omitempty"`
	Ticket string          `json:"ticket,omitempty"`
	Next   *int64          `json:"next,omitempty"`
	Calls  *[]LauncherCall `json:"calls,omitempty"`
}

// LauncherComingRequest is a coming body (JSON): the listener's ticket and the call's id.
type LauncherComingRequest struct {
	Ticket string `json:"ticket"`
	Call   string `json:"call"`
}

func (q LauncherComingRequest) valid() bool {
	return q.Ticket != "" && len(q.Ticket) <= maxListenTicket && q.Call != "" && len(q.Call) <= maxListenTicket
}

// The states of a called lobby or queue (LauncherComingAnswer.State).
const (
	CallOpen    = "open"
	CallGone    = "gone"
	CallFull    = "full"
	CallStarted = "started"
	CallPrivate = "private"
)

// LauncherComingAnswer is a coming answer (JSON): the lobby's state now, with the call as it is now when it is open; or
// again when the ticket ran out.
type LauncherComingAnswer struct {
	OK    bool          `json:"ok"`
	Again bool          `json:"again,omitempty"`
	State string        `json:"state,omitempty"`
	Call  *LauncherCall `json:"call,omitempty"`
}

// LauncherListenFunc answers a listen request from the tunnel peer from. A wait blocks until there is something to
// answer; gone is closed when the launcher's connection went (nil for a start and a stop, which don't wait).
type LauncherListenFunc func(q LauncherListenRequest, from netip.Addr, gone <-chan struct{}) LauncherListenAnswer

// LauncherComingFunc answers a coming request.
type LauncherComingFunc func(q LauncherComingRequest) LauncherComingAnswer

// launcherCallsPath is the path of the two that a request line asks for, or "".
func launcherCallsPath(line string) string {
	f := strings.Fields(line)
	if len(f) < 2 {
		return ""
	}
	switch p := urlPath(f[1]); p {
	case LauncherListenPath, LauncherComingPath:
		return p
	}
	return ""
}

// strictJSON reads body into v: one JSON value with v's fields only, and nothing after it.
func strictJSON(body []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("more after the JSON value")
	}
	return nil
}

// serveLauncherCalls answers the two paths. Its log has a line for what it refuses only, without the body: a launcher
// asks once a minute for hours, and what a listener does that matters is logged where it is decided.
func (h *HTTP) serveLauncherCalls(c net.Conn, peer, path string, req *request) {
	method := strings.Fields(req.line)[0]
	offered := h.LauncherListen != nil && h.LauncherComing != nil
	ta, status, note := launcherRefusal(c, req, offered, "no calls for players here", maxLauncherCallsBody)
	var answer any
	if status == "" {
		var listen LauncherListenRequest
		var coming LauncherComingRequest
		switch {
		case path == LauncherListenPath && strictJSON(req.body, &listen) == nil && listen.valid():
			var gone chan struct{}
			if listen.Ticket != "" && !listen.Stop {
				gone = h.watchGone(c, peer)
			}
			answer = h.LauncherListen(listen, ta.Peer, gone)
		case path == LauncherComingPath && strictJSON(req.body, &coming) == nil && coming.valid():
			answer = h.LauncherComing(coming)
		default:
			status, note = "400 Bad Request", "refused: the body isn't this path's JSON"
		}
	}
	var out []byte
	if answer != nil {
		status = "200 OK"
		out, _ = json.Marshal(answer) // plain types: can't fail
	}
	if h.launcherReply(c, peer, method, path, status, out) && note != "" {
		h.Log.Logf("http", "%s %s %s: %s -> %s", peer, oneLine(method), path, note, status)
	}
}

// watchGone lets c wait for its answer as long as that takes: it takes away the request's read deadline and returns a
// channel that is closed when the other side closes the connection, or sends anything more (a launcher sends one request
// and waits). The goroutine ends with the connection, which ServeConn closes in any case.
func (h *HTTP) watchGone(c net.Conn, peer string) chan struct{} {
	gone := make(chan struct{})
	c.SetReadDeadline(time.Time{})
	go func() {
		defer h.Log.Recover("http", peer, c)
		defer close(gone)
		var b [1]byte
		c.Read(b[:])
	}()
	return gone
}
