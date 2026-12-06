package blaze

import (
	"net"
	"testing"

	"dawngate/server/internal/tunnel"
)

// ECON9: a seat's earnings show only to a request from where the account is logged in now.
func TestLoggedInAt(t *testing.T) {
	s := &Server{}
	tcp := func(ip string, port int) net.Addr { return &net.TCPAddr{IP: net.ParseIP(ip), Port: port} }
	lo := net.ParseIP("127.0.0.1").To4()
	tun := func(session uint64) *tunnel.Addr {
		a := tunnel.FakeSessionAddr(lo, 10041, "rel", true)
		a.Session = session
		return a
	}

	plain := &Conn{nc: addrConn{a: tcp("203.0.113.5", 50000)}}
	tunnelled := &Conn{tun: tun(7)}
	s.sessionStarted(plain, 1)
	s.sessionStarted(tunnelled, 2)

	for _, c := range []struct {
		name string
		user int64
		from net.Addr
		want bool
	}{
		{"the account's own address, another port (the web view's connection)", 1, tcp("203.0.113.5", 51234), true},
		{"an IPv4-mapped form of it", 1, tcp("::ffff:203.0.113.5", 1), true},
		{"another address", 1, tcp("203.0.113.6", 50000), false},
		{"another account at that address", 3, tcp("203.0.113.5", 50000), false},
		{"the tunnel session of the account", 2, tun(7), true},
		{"another tunnel session", 2, tun(8), false},
		{"a tunnelled request for a plain session", 1, tun(7), false},
		{"a plain request for a tunnelled session (its loopback address)", 2, tcp("127.0.0.1", 10041), false},
		{"no address", 1, nil, false},
		{"no account", 0, tcp("203.0.113.5", 1), false},
		{"tunnel session 0", 2, tun(0), false},
	} {
		if got := s.LoggedInAt(c.user, c.from); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	// a session that ends (logout or a closed connection) or is being ended shows nothing more
	tunnelled.ending.Store(true)
	if s.LoggedInAt(2, tun(7)) {
		t.Error("a session being ended still counts")
	}
	plain.endSession(true)
	if s.LoggedInAt(1, tcp("203.0.113.5", 51234)) {
		t.Error("an ended session still counts")
	}
}
