package web

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/tunnel"
)

// tunnelConn is a connection as the gateway's listener hands it out: its remote address is a *tunnel.Addr.
type tunnelConn struct {
	net.Conn
	addr *tunnel.Addr
}

func (c tunnelConn) RemoteAddr() net.Addr { return c.addr }

// roundTripVia is roundTrip with the server's side of the connection given a tunnel address (peer valid) or not.
func roundTripVia(t *testing.T, h *HTTP, peer netip.Addr, req string) (string, string) {
	t.Helper()
	var logBuf bytes.Buffer
	h.Log = logging.New(&logBuf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan struct{})
	go func() {
		if c, err := ln.Accept(); err == nil {
			if peer.IsValid() {
				c = tunnelConn{c, &tunnel.Addr{IP: net.IPv4(127, 0, 0, 1), Port: 50000, Session: 7, Peer: peer}}
			}
			h.ServeConn(c)
		}
		close(done)
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.Write([]byte(req))
	c.(*net.TCPConn).CloseWrite()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	resp, _ := io.ReadAll(c)
	<-done
	return string(resp), logBuf.String()
}

func launcherPost(body string) string {
	return fmt.Sprintf("POST %s HTTP/1.1\r\nHost: 127.0.0.1:18080\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
		LauncherLoginPath, len(body), body)
}

// The launcher's login check: answered only through the tunnel, with the check's result for the tunnel's peer; a
// plain connection, another method, an oversized or foreign body are refused before the check runs; the body (the
// password) is in no log line, also where the server offers no check.
func TestLauncherLoginPath(t *testing.T) {
	const secret = "made-up-secret-9"
	peer := netip.MustParseAddr("203.0.113.9")
	var calls []string
	const token = "dgt1.made-up-token-not-a-real-one-000000000000" // made up: only the shape matters here
	h := &HTTP{LauncherLogin: func(q LauncherLoginRequest, from netip.Addr) LauncherLoginAnswer {
		calls = append(calls, fmt.Sprintf("%s|%s|%s|%v|%s|%v", q.Name, q.Password, q.Token, q.Stay, q.Label, q.Logout)+
			"|"+from.String())
		if q.SeenWarning != 0 { // NP6
			calls[len(calls)-1] += fmt.Sprintf("|seen %d", q.SeenWarning)
		}
		switch {
		case q.Name == "banned":
			return LauncherLoginAnswer{Code: 0x002B, Ban: &LauncherBan{Until: "2026-12-25T19:40:00Z", Reason: "Again", Strikes: 2}}
		case q.Name == "warned" && q.SeenWarning == 0:
			return LauncherLoginAnswer{OK: true, Persona: "Kara", Warning: &LauncherWarning{ID: 7, Reason: "Spam", Strikes: 1}}
		case q.Logout && q.Token == token:
			return LauncherLoginAnswer{OK: true}
		case q.Password == secret && q.Stay:
			return LauncherLoginAnswer{OK: true, Persona: "Kara", Token: token, Days: 90}
		case q.Password == secret, q.Token == token:
			return LauncherLoginAnswer{OK: true, Persona: "Kara"}
		}
		return LauncherLoginAnswer{Code: 0x000C}
	}}
	good := launcherPost(`{"name":"kara","password":"` + secret + `"}`)
	for _, tc := range []struct {
		what, req string
		peer      netip.Addr
		status    string
		body      string
		call      string
	}{
		{"through the tunnel", good, peer, "200 OK", `{"ok":true,"persona":"Kara"}`, "kara|" + secret + "||false||false|203.0.113.9"},
		{"a wrong password", launcherPost(`{"name":"kara","password":"wrong-one-1"}`), peer, "200 OK", `{"ok":false,"code":12}`,
			"kara|wrong-one-1||false||false|203.0.113.9"},
		// LAUNCH5: stay, a kept login's check and its Log out
		{"stay", launcherPost(`{"name":"kara","password":"` + secret + `","stay":true,"label":"Desk PC"}`), peer, "200 OK",
			`{"ok":true,"persona":"Kara","token":"` + token + `","days":90}`, "kara|" + secret + "||true|Desk PC|false|203.0.113.9"},
		{"a kept login", launcherPost(`{"name":"kara","token":"` + token + `"}`), peer, "200 OK", `{"ok":true,"persona":"Kara"}`,
			"kara||" + token + "|false||false|203.0.113.9"},
		{"a Log out", launcherPost(`{"name":"kara","token":"` + token + `","logout":true}`), peer, "200 OK", `{"ok":true}`,
			"kara||" + token + "|false||true|203.0.113.9"},
		{"a token and a password", launcherPost(`{"name":"kara","password":"` + secret + `","token":"` + token + `"}`), peer,
			"400 Bad Request", "Bad Request\n", ""},
		{"a token with stay", launcherPost(`{"name":"kara","token":"` + token + `","stay":true}`), peer,
			"400 Bad Request", "Bad Request\n", ""},
		{"a Log out without a token", launcherPost(`{"name":"kara","password":"` + secret + `","logout":true}`), peer,
			"400 Bad Request", "Bad Request\n", ""},
		// NP6: a ban, a warning, and the warning seen
		{"a ban", launcherPost(`{"name":"banned","password":"` + secret + `"}`), peer, "200 OK",
			`{"ok":false,"code":43,"ban":{"until":"2026-12-25T19:40:00Z","reason":"Again","strikes":2}}`,
			"banned|" + secret + "||false||false|203.0.113.9"},
		{"a warning", launcherPost(`{"name":"warned","password":"` + secret + `"}`), peer, "200 OK",
			`{"ok":true,"persona":"Kara","warning":{"id":7,"reason":"Spam","strikes":1}}`, "warned|" + secret + "||false||false|203.0.113.9"},
		{"the warning seen", launcherPost(`{"name":"warned","password":"` + secret + `","seenWarning":7}`), peer, "200 OK",
			`{"ok":true,"persona":"Kara"}`, "warned|" + secret + "||false||false|203.0.113.9|seen 7"},
		{"the warning seen, by a kept login", launcherPost(`{"name":"warned","token":"` + token + `","seenWarning":7}`), peer, "200 OK",
			`{"ok":true,"persona":"Kara"}`, "warned||" + token + "|false||false|203.0.113.9|seen 7"},
		{"a Log out with a warning seen", launcherPost(`{"name":"kara","token":"` + token + `","logout":true,"seenWarning":7}`), peer,
			"400 Bad Request", "Bad Request\n", ""},
		{"a warning's id below 0", launcherPost(`{"name":"kara","password":"` + secret + `","seenWarning":-1}`), peer,
			"400 Bad Request", "Bad Request\n", ""},
		{"a plain connection", good, netip.Addr{}, "403 Forbidden", "Forbidden\n", ""},
		{"a GET", "GET " + LauncherLoginPath + " HTTP/1.1\r\n\r\n", peer, "405 Method Not Allowed", "Method Not Allowed\n", ""},
		{"a body over 1 KiB", launcherPost(`{"name":"kara","password":"` + strings.Repeat("x", 1100) + `"}`), peer,
			"413 Content Too Large", "Content Too Large\n", ""},
		{"another body", launcherPost(`{"name":"kara","password":"` + secret + `","remember":true}`), peer, "400 Bad Request",
			"Bad Request\n", ""},
		{"not JSON", launcherPost("name=kara&password=" + secret), peer, "400 Bad Request", "Bad Request\n", ""},
	} {
		calls = nil
		resp, log := roundTripVia(t, h, tc.peer, tc.req)
		head, body, _ := strings.Cut(resp, "\r\n\r\n")
		if !strings.HasPrefix(head, "HTTP/1.1 "+tc.status+"\r\n") || body != tc.body {
			t.Errorf("%s: %q", tc.what, resp)
		}
		if !strings.Contains(head, "\r\nCache-Control: no-store\r\n") {
			t.Errorf("%s: no Cache-Control: no-store: %q", tc.what, head)
		}
		if got := strings.Join(calls, ","); got != tc.call {
			t.Errorf("%s: the check ran as %q, want %q", tc.what, got, tc.call)
		}
		if strings.Contains(log, secret) || strings.Contains(log, "wrong-one-1") || strings.Contains(log, "password") ||
			strings.Contains(log, token) || strings.Contains(log, "made-up-token") {
			t.Errorf("%s: the log shows the body:\n%s", tc.what, log)
		}
		if !strings.Contains(log, LauncherLoginPath+" (launcher login check): ") || !strings.Contains(log, "-> "+tc.status) {
			t.Errorf("%s: log:\n%s", tc.what, log)
		}
	}
	// a server without the check (an older one answers 404 too): never the body in the log either
	resp, log := roundTripVia(t, &HTTP{}, peer, good)
	if !strings.HasPrefix(resp, "HTTP/1.1 404 Not Found\r\n") || strings.Contains(log, secret) {
		t.Errorf("without a check: %q\n%s", resp, log)
	}
	// any other path still logs its body as before (the rule is the check's path only)
	_, log = roundTripVia(t, &HTTP{}, peer, "POST /other HTTP/1.1\r\nContent-Length: 5\r\n\r\nhello")
	if !strings.Contains(log, "body 5 bytes") {
		t.Errorf("another path's body isn't logged any more:\n%s", log)
	}
}
