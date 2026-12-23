package web

import (
	"bytes"
	"fmt"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/tunnel"
)

func callsPost(path, body string) string {
	return fmt.Sprintf("POST %s HTTP/1.1\r\nHost: 127.0.0.1:18080\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", path, len(body), body)
}

// The listen and coming paths refuse what the login check refuses, take exactly their own bodies, and log no body.
func TestLauncherCallsPaths(t *testing.T) {
	const token, ticket, code = "made-up-token-1", "made-up-ticket-1", "made-up-code-1"
	peer := netip.MustParseAddr("203.0.113.9")
	var asked string
	next := int64(7)
	h := &HTTP{
		LauncherListen: func(q LauncherListenRequest, from netip.Addr, gone <-chan struct{}) LauncherListenAnswer {
			after := int64(-1)
			if q.After != nil {
				after = *q.After
			}
			asked = fmt.Sprintf("%s|%s|%v|%s|%d|%v|%v|%s", q.Name, q.Token, q.Kinds, q.Ticket, after, q.Stop, gone != nil, from)
			switch {
			case q.Stop:
				return LauncherListenAnswer{OK: true}
			case q.Ticket != "":
				return LauncherListenAnswer{OK: true, Next: &next, Calls: &[]LauncherCall{{ID: "c", N: 7, Kind: "custom", By: "Kara", Map: "m", MapName: "Map", Players: 4, Seats: 10, Code: code}}}
			case q.Token != token:
				return LauncherListenAnswer{Code: 12}
			}
			return LauncherListenAnswer{OK: true, Ticket: ticket, Next: &next}
		},
		LauncherComing: func(q LauncherComingRequest) LauncherComingAnswer {
			asked = q.Ticket + "|" + q.Call
			if q.Ticket != ticket {
				return LauncherComingAnswer{Again: true}
			}
			return LauncherComingAnswer{OK: true, State: CallFull}
		}}
	start := `{"name":"kara","token":"` + token + `","kinds":["custom"]}`
	const bad = "Bad Request\n"
	for _, tc := range []struct {
		what, path, body string
		peer             netip.Addr
		status, answer   string
		asked            string
	}{
		{"start", LauncherListenPath, start, peer, "200 OK", `{"ok":true,"ticket":"` + ticket + `","next":7}`,
			"kara|" + token + "|[custom]||-1|false|false|203.0.113.9"},
		{"start with a kind of tomorrow", LauncherListenPath, `{"name":"kara","token":"` + token + `","kinds":["custom","pvp"]}`, peer, "200 OK",
			`{"ok":true,"ticket":"` + ticket + `","next":7}`, "kara|" + token + "|[custom pvp]||-1|false|false|203.0.113.9"},
		{"a wrong token", LauncherListenPath, `{"name":"kara","token":"x","kinds":["custom"]}`, peer, "200 OK", `{"ok":false,"code":12}`,
			"kara|x|[custom]||-1|false|false|203.0.113.9"},
		{"a wait", LauncherListenPath, `{"ticket":"` + ticket + `","after":3}`, peer, "200 OK",
			`{"ok":true,"next":7,"calls":[{"id":"c","n":7,"kind":"custom","by":"Kara","map":"m","map_name":"Map","mod":"","mod_title":"","players":4,"seats":10,"code":"` + code + `","age_s":0}]}`,
			"||[]|" + ticket + "|3|false|true|203.0.113.9"},
		{"the stop", LauncherListenPath, `{"ticket":"` + ticket + `","stop":true}`, peer, "200 OK", `{"ok":true}`,
			"||[]|" + ticket + "|-1|true|false|203.0.113.9"},
		{"coming", LauncherComingPath, `{"ticket":"` + ticket + `","call":"c"}`, peer, "200 OK", `{"ok":true,"state":"full"}`, ticket + "|c"},
		{"coming, a ticket that ran out", LauncherComingPath, `{"ticket":"x","call":"c"}`, peer, "200 OK", `{"ok":false,"again":true}`, "x|c"},

		{"a plain connection", LauncherListenPath, start, netip.Addr{}, "403 Forbidden", "Forbidden\n", ""},
		{"coming, a plain connection", LauncherComingPath, `{"ticket":"t","call":"c"}`, netip.Addr{}, "403 Forbidden", "Forbidden\n", ""},
		{"over 1 KiB", LauncherListenPath, `{"ticket":"` + strings.Repeat("x", 1100) + `"}`, peer, "413 Content Too Large", "Content Too Large\n", ""},
		{"nothing", LauncherListenPath, `{}`, peer, "400 Bad Request", bad, ""},
		{"no kinds", LauncherListenPath, `{"name":"kara","token":"t"}`, peer, "400 Bad Request", bad, ""},
		{"nine kinds", LauncherListenPath, `{"name":"kara","token":"t","kinds":["1","2","3","4","5","6","7","8","9"]}`, peer, "400 Bad Request", bad, ""},
		{"a start with a ticket", LauncherListenPath, `{"name":"kara","token":"t","kinds":["custom"],"ticket":"t"}`, peer, "400 Bad Request", bad, ""},
		{"a password", LauncherListenPath, `{"name":"kara","password":"made-up-pass-1","kinds":["custom"]}`, peer, "400 Bad Request", bad, ""},
		{"a wait with the stop", LauncherListenPath, `{"ticket":"t","after":1,"stop":true}`, peer, "400 Bad Request", bad, ""},
		{"a negative number", LauncherListenPath, `{"ticket":"t","after":-1}`, peer, "400 Bad Request", bad, ""},
		{"a number too big", LauncherListenPath, `{"ticket":"t","after":99999999999999999999}`, peer, "400 Bad Request", bad, ""},
		{"a long ticket", LauncherListenPath, `{"ticket":"` + strings.Repeat("x", 129) + `"}`, peer, "400 Bad Request", bad, ""},
		{"two bodies", LauncherListenPath, `{"ticket":"t"}{"ticket":"u"}`, peer, "400 Bad Request", bad, ""},
		{"an array", LauncherListenPath, `["t"]`, peer, "400 Bad Request", bad, ""},
		{"coming without a call", LauncherComingPath, `{"ticket":"t"}`, peer, "400 Bad Request", bad, ""},
		{"coming with more", LauncherComingPath, `{"ticket":"t","call":"c","name":"kara"}`, peer, "400 Bad Request", bad, ""},
	} {
		asked = ""
		resp, log := roundTripVia(t, h, tc.peer, callsPost(tc.path, tc.body))
		head, body, _ := strings.Cut(resp, "\r\n\r\n")
		if !strings.HasPrefix(head, "HTTP/1.1 "+tc.status+"\r\n") || body != tc.answer || asked != tc.asked {
			t.Errorf("%s: %q, asked %q", tc.what, resp, asked)
		}
		if !strings.Contains(head, "\r\nCache-Control: no-store\r\n") {
			t.Errorf("%s: no Cache-Control: no-store", tc.what)
		}
		for _, s := range []string{"made-up", "kara", "ticket"} {
			if strings.Contains(log, s) {
				t.Errorf("%s: the log shows the body or the answer:\n%s", tc.what, log)
			}
		}
		if refused := tc.status != "200 OK"; refused != strings.Contains(log, "-> "+tc.status) {
			t.Errorf("%s: log:\n%s", tc.what, log)
		}
	}
	for _, path := range []string{LauncherListenPath, LauncherComingPath, LauncherLoginPath} {
		// a body announced as chunked but sent as it is: refused before anything looks at it, and not logged either
		for _, body := range []string{start + "\r\n", strings.Repeat("ab12", 16) + "\r\n"} {
			resp, log := roundTripVia(t, h, peer, "POST "+path+" HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n"+body)
			if !strings.HasPrefix(resp, "HTTP/1.1 4") || strings.Contains(log, token) || strings.Contains(log, "ab12") {
				t.Errorf("chunked, %s: %q\n%s", path, resp, log)
			}
		}
	}
	for _, path := range []string{LauncherListenPath, LauncherComingPath} {
		if resp, _ := roundTripVia(t, h, peer, "GET "+path+" HTTP/1.1\r\n\r\n"); !strings.HasPrefix(resp, "HTTP/1.1 405 ") {
			t.Errorf("GET %s: %q", path, resp)
		}
		resp, log := roundTripVia(t, &HTTP{}, peer, callsPost(path, start)) // off, as on an older server
		if !strings.HasPrefix(resp, "HTTP/1.1 404 Not Found\r\n") || strings.Contains(log, token) {
			t.Errorf("off, %s: %q\n%s", path, resp, log)
		}
	}
}

// deadlineConn notes the read deadlines the server sets.
type deadlineConn struct {
	tunnelConn
	set chan time.Time
}

func (c deadlineConn) SetReadDeadline(d time.Time) error {
	c.set <- d
	return c.tunnelConn.SetReadDeadline(d)
}

// A wait isn't cut by the request's read deadline, and hears that its launcher went.
func TestLauncherListenWaits(t *testing.T) {
	gone := make(chan bool, 1)
	h := &HTTP{Log: logging.New(&bytes.Buffer{}), LauncherComing: func(LauncherComingRequest) LauncherComingAnswer { return LauncherComingAnswer{} },
		LauncherListen: func(q LauncherListenRequest, from netip.Addr, g <-chan struct{}) LauncherListenAnswer {
			select {
			case <-g:
				gone <- true
			case <-time.After(5 * time.Second):
				gone <- false
			}
			return LauncherListenAnswer{OK: true}
		}}
	client, server := net.Pipe()
	set := make(chan time.Time, 8)
	addr := &tunnel.Addr{IP: net.IPv4(127, 0, 0, 1), Port: 50000, Session: 7, Peer: netip.MustParseAddr("203.0.113.9")}
	done := make(chan struct{})
	go func() {
		h.ServeConn(deadlineConn{tunnelConn{server, addr}, set})
		close(done)
	}()
	client.Write([]byte(callsPost(LauncherListenPath, `{"ticket":"t"}`)))
	var last time.Time
	for deadline := time.After(3 * time.Second); ; {
		select {
		case last = <-set:
		case <-deadline:
			t.Fatal("the read deadline stays")
		}
		if last.IsZero() {
			break
		}
	}
	client.Close()
	if !<-gone {
		t.Error("the wait didn't hear that the launcher went")
	}
	<-done
}
