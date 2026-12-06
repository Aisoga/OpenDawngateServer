package blaze

// ECON9: who may see a seat's earnings on the history page. The page (the After Action Review's MATCH STATS tab, the
// history page in the client's web view or a browser) names its player by me=, which is only what it says; the
// earnings of a game are the player's own, so they show only to a request that comes from where the player is logged
// in now: through the tunnel, the same tunnel session as one of the account's Blaze connections (the client's web view
// and its Blaze connection share the Start-Client's session); without it, the same client address as a connection of
// the account that didn't come through the tunnel. A browser on another machine never sees them; one on the player's
// own machine (or behind the same address) does while the player is logged in.

import (
	"net"
	"net/netip"
)

// tunnelSessioned is a tunnel connection's address (tunnel.Addr: its session id, without importing it here for an
// interface the HTTP side hands over as a net.Addr).
type tunnelSessioned interface{ TunnelSession() uint64 }

// LoggedInAt reports whether account user has a session now whose client is the one at from (an HTTP request's
// remote address): the same tunnel session for a tunnelled request, else the same IP address of a connection that
// didn't come through the tunnel. False for a nil or unknown address and for an account without a session.
func (s *Server) LoggedInAt(user int64, from net.Addr) bool {
	if from == nil || user == 0 {
		return false
	}
	var session uint64
	var ip netip.Addr
	if t, ok := from.(tunnelSessioned); ok {
		if session = t.TunnelSession(); session == 0 {
			return false
		}
	} else {
		ap, err := netip.ParseAddrPort(from.String())
		if err != nil {
			return false
		}
		ip = ap.Addr().Unmap()
	}
	r := &s.live
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ls := range r.byUser[user] {
		if ls.conn == nil || ls.conn.ending.Load() {
			continue
		}
		t := ls.conn.TunnelAddr()
		switch {
		case session != 0 && t != nil && t.Session == session:
			return true
		case session == 0 && t == nil && ip.IsValid() && ls.conn.Addr() == ip:
			return true
		}
	}
	return false
}
