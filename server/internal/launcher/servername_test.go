package launcher

import (
	"bytes"
	"crypto/tls"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/certs"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/version"
)

// The server-name tests' addresses: the players' tunnel addresses (no lane uses them) and the server machine's
// address before and after a move of the machine (Start-Server.ini's address, IPv4 only; documentation addresses,
// never dialled). The gateway itself listens on 127.0.0.1 at a port the system picks, because only there does a
// second name (localhost, through the system's own resolver, no hosts file) reach the same address.
const (
	nameLocalA  = "127.0.9.86"
	nameLocalB  = "127.0.9.87"
	nameAddrOld = "203.0.113.20"
	nameAddrNew = "203.0.113.21"
)

// startNamedGateway serves a tunnel gateway with the key in dir on 127.0.0.1 until the test ends; agents gets the
// host machines' links (nil: refused).
func startNamedGateway(t *testing.T, dir string, agents func(*tls.Conn, string)) *tunnel.Gateway {
	t.Helper()
	id, _, err := tunnel.LoadOrCreateIdentity(dir)
	if err != nil {
		t.Fatal(err)
	}
	g := &tunnel.Gateway{Identity: id, Agents: agents}
	if err := g.Start("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(g.Close)
	return g
}

// nameLogin is a login screen's LOGIN to the server of the list named name (the front's connect: the probe, the
// version, the key, the tunnel session); the session is closed at once. nil or the front's error.
func nameLogin(f *Front, name string, port int) error {
	s, err := f.connect(Bookmark{Tag: "srv", Address: name, GatewayPort: port})
	if err != nil {
		return err
	}
	s.c.Close()
	return nil
}

// SERVERNAME: the name a player dials is the player's alone. The gateway never sees it (TLS 1.3 with the fixed SNI
// dawngate-gateway, the key pinned, no name check), and Start-Client keeps the pin per name in its list
// (servers\<name>\gateway.pin). So one server under two names (here localhost and 127.0.0.1; on the main server
// the earlier name and opendawngate.com, both pointing at its IPv4 address) serves both with the same key: a player
// who pinned it under one name keeps playing, a new player pins the same key under the other. The key lives in
// certs\<address>\ (Start-Server.ini's address, an IPv4 address), so a new name changes nothing on the server. When
// the machine itself moves to another address, carrying gateway_cert.pem and gateway_key.pem (only those two) into
// certs\<new address>\ keeps the key: the setup makes the new TLS 1.1 set beside them, and a player who pinned the
// key under any name sees no KEY CHANGED. A host machine's link (main_server, main_pin) reaches the gateway under
// either name too.
func TestServerNameIsTheClients(t *testing.T) {
	if testing.Short() {
		t.Skip("binds a gateway on 127.0.0.1 at a port the system picks")
	}
	lockAddresses(t)
	if ips, err := net.LookupIP("localhost"); err != nil || !containsIP(ips, "127.0.0.1") {
		t.Skipf("localhost doesn't resolve to 127.0.0.1 here: %v %v", ips, err)
	}
	// the server as it runs: its setup made certs\<address> (the TLS 1.1 set, CN = the address), its first start the
	// gateway key beside it
	srv := setup.Layout{Root: filepath.Join(t.TempDir(), "server", DefaultFolder)}
	oldCerts := srv.Certs(nameAddrOld)
	if _, err := certs.Make(oldCerts, nameAddrOld); err != nil {
		t.Fatal(err)
	}
	agentPeers := make(chan string, 4)
	agents := func(c *tls.Conn, peer string) { agentPeers <- peer; c.Close() }
	g := startNamedGateway(t, oldCerts, agents)
	pin, port := g.Identity.Pin, g.Port()
	front := func(local string) (*Front, setup.Layout) {
		l := setup.Layout{Root: filepath.Join(t.TempDir(), "player", DefaultFolder)}
		return &Front{Layout: l, TunnelIP: net.ParseIP(local), ConnectTimeout: 5 * time.Second, Version: version.String()}, l
	}
	trusted := func(l setup.Layout, name string) string {
		b, err := os.ReadFile(TrustedGateway(l, name))
		if err != nil {
			t.Fatalf("servers\\%s\\gateway.pin: %v", name, err)
		}
		return strings.TrimSpace(string(b))
	}

	// (a) an existing player: the earlier name in the list, its key confirmed once (the first login shows it, the
	// second trusts it), then every later login plays
	fa, la := front(nameLocalA)
	if err := nameLogin(fa, "localhost", port); asFrontError(err).code != FrontErrNewKey {
		t.Fatalf("the first login under the earlier name: %v", err)
	}
	for i := 0; i < 2; i++ {
		if err := nameLogin(fa, "localhost", port); err != nil {
			t.Fatalf("login %d under the earlier name: %v", i+2, err)
		}
	}
	if trusted(la, "localhost") != pin.String() {
		t.Fatal("the earlier name's pin isn't the gateway's key")
	}

	// (b) a new player under the other name: the same key, confirmed once under that name
	fb, lb := front(nameLocalB)
	if err := nameLogin(fb, "127.0.0.1", port); asFrontError(err).code != FrontErrNewKey ||
		!strings.Contains(err.Error(), pin.Fingerprint()) {
		t.Fatalf("the first login under the other name: %v", err)
	}
	if err := nameLogin(fb, "127.0.0.1", port); err != nil {
		t.Fatalf("the second login under the other name: %v", err)
	}
	if trusted(lb, "127.0.0.1") != pin.String() {
		t.Fatal("the other name's pin isn't the same key")
	}
	// the existing player adds the other name too: the same key, still confirmed once (the pin is per name)
	if err := nameLogin(fa, "127.0.0.1", port); asFrontError(err).code != FrontErrNewKey {
		t.Fatalf("the existing player's first login under the other name: %v", err)
	}

	// (c) a host machine: main_server under either name, main_pin the same key
	for _, name := range []string{"localhost", "127.0.0.1"} {
		c, err := tunnel.DialAgent(t.Context(), net.JoinHostPort(name, strconv.Itoa(port)), pin, 5*time.Second)
		if err != nil {
			t.Fatalf("a host machine's link through %s: %v", name, err)
		}
		c.Close()
		select {
		case <-agentPeers:
		case <-time.After(5 * time.Second):
			t.Fatalf("the gateway didn't take the host machine's link through %s", name)
		}
	}

	// the machine moves to another address: the whole old folder copied is refused by the setup's check (CN), and its
	// advice (delete the folder) would make a new key; carrying only the two gateway files keeps the key
	whole := filepath.Join(t.TempDir(), "whole")
	for _, f := range append(append([]string{}, certs.Files...), tunnel.CertFile, tunnel.KeyFile) {
		copyFile(t, filepath.Join(oldCerts, f), filepath.Join(whole, f))
	}
	if _, err := certs.Check(whole, nameAddrNew); err == nil || !strings.Contains(err.Error(), "is for CN "+nameAddrOld+", not "+nameAddrNew) {
		t.Fatalf("the old set under the new address: %v", err)
	}
	newCerts := srv.Certs(nameAddrNew)
	for _, f := range []string{tunnel.CertFile, tunnel.KeyFile} {
		copyFile(t, filepath.Join(oldCerts, f), filepath.Join(newCerts, f))
	}
	if _, err := certs.Check(newCerts, nameAddrNew); err == nil || !strings.Contains(err.Error(), "no complete certificate set") {
		t.Fatalf("the new folder before the setup: %v", err) // the setup's stepCerts: ErrNoSet, so it makes the set
	}
	if _, err := certs.Make(newCerts, nameAddrNew); err != nil {
		t.Fatal(err)
	}
	if info, err := certs.Check(newCerts, nameAddrNew); err != nil || info.CN != nameAddrNew {
		t.Fatalf("the new set: %+v %v", info, err)
	}
	for _, f := range []string{tunnel.CertFile, tunnel.KeyFile} {
		a, _ := os.ReadFile(filepath.Join(oldCerts, f))
		b, _ := os.ReadFile(filepath.Join(newCerts, f))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Fatalf("%s changed by the setup's new set", f)
		}
	}
	g.Close()
	g2 := startNamedGateway(t, newCerts, agents)
	if g2.Identity.Pin != pin {
		t.Fatalf("the carried key's pin %s, was %s", g2.Identity.Pin.Fingerprint(), pin.Fingerprint())
	}
	if err := nameLogin(fa, "localhost", g2.Port()); err != nil {
		t.Fatalf("the existing player after the move with the key carried: %v", err)
	}
	if err := nameLogin(fb, "127.0.0.1", g2.Port()); err != nil {
		t.Fatalf("the new player after the move with the key carried: %v", err)
	}

	// without the key carried (a fresh certs\<new address>): every player meets KEY CHANGED
	g2.Close()
	g3 := startNamedGateway(t, filepath.Join(t.TempDir(), "fresh"), nil)
	if err := nameLogin(fa, "localhost", g3.Port()); asFrontError(err).code != FrontErrKeyChanged {
		t.Fatalf("a new key: %v", err)
	}
}

func containsIP(ips []net.IP, want string) bool {
	for _, ip := range ips {
		if ip.String() == want {
			return true
		}
	}
	return false
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, b, 0o600); err != nil {
		t.Fatal(err)
	}
}
