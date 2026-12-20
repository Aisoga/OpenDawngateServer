package launcher

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/redirector"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/certs"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/version"
)

// the encrypted tunnel, on by default for every server (tunnel = auto). Start-Server runs the gateway and no
// plain listener of the services (dgserver --plain off), its match hosts on a loopback address of their own
// (HostsAddress); Start-Client tunnels to it: the player copy is patched for the tunnel address (127.0.0.1, the local
// profile) with a certificate set of this PC's own (the game's TLS to the redirector ends in Start-Client), and the
// gateway's key is pinned: given by the operator (--gateway-pin), this PC's own server's (read from its folder), or
// confirmed by the player (the front's confirm once: front.go trustKey). tunnel = off keeps the direct path (the
// developers' option: the lanes, captures, research).

// The tunnel's modes in Start-Server.ini and Start-Client.ini (and --tunnel).
const (
	TunnelAuto = "auto"
	TunnelOn   = "on"
	TunnelOff  = "off"
)

// DefaultTunnelAddress is where the client side of the tunnel listens and the game connects unless told otherwise: a
// test lane's, and a player's under Wine. A player's Start-Client chooses one of OwnTunnelAddresses (ownclient.go).
const DefaultTunnelAddress = "127.0.0.1"

// GatewayPinFile is the trusted gateway key's file in Dawngate-Data\servers\<address>\.
const GatewayPinFile = "gateway.pin"

// tunnelMode checks a tunnel = value ("" = auto).
func tunnelMode(v string) (string, error) {
	switch v = strings.ToLower(strings.TrimSpace(v)); v {
	case "":
		return TunnelAuto, nil
	case TunnelAuto, TunnelOn, TunnelOff:
		return v, nil
	case "yes", "true":
		return TunnelOn, nil
	case "no", "false":
		return TunnelOff, nil
	}
	return "", fmt.Errorf("tunnel = %s: use auto, on or off", v)
}

// tunnelFor says whether a server address takes the tunnel in a mode: auto and on always (every profile, every
// address: this PC's own server too), off never (the developers' option: a direct path with the plain ports).
func tunnelFor(mode, address string) bool {
	return mode != TunnelOff
}

// HostsAddress is the loopback address a Start-Server with the tunnel runs its match hosts' GMS ports on (dgserver
// --gms-bind): never the address a Start-Client's front uses on this PC (127.0.0.N, its game ports 10042-10051 among
// them), so a Start-Server and a Start-Client run side by side on one PC. A server on 127.0.0.N takes 127.0.N.10 (on
// 127.0.0.1: 127.0.1.10), one on another loopback address (a test's) that address itself, and one on a LAN or public
// address 127.0.1.10: the hosts are reached only through the gateway, so they listen on no network address.
func HostsAddress(bind string) string {
	ip := net.ParseIP(bind).To4()
	switch {
	case ip == nil || !ip.IsLoopback():
		return "127.0.1.10"
	case ip[1] == 0 && ip[2] == 0:
		return fmt.Sprintf("127.0.%d.10", ip[3])
	}
	return ip.String()
}

// gatewayPort reads a gateway_port = value ("" = tunnel.DefaultPort).
func gatewayPort(v string) (int, error) {
	if strings.TrimSpace(v) == "" {
		return tunnel.DefaultPort, nil
	}
	p, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || p < 1 || p > 65535 {
		return 0, fmt.Errorf("gateway_port = %s: a port number 1-65535", v)
	}
	return p, nil
}

// TrustedGateway is where Start-Client keeps a server's gateway key pin once the player confirmed it.
func TrustedGateway(l setup.Layout, server string) string {
	return filepath.Join(serverDir(l, server), GatewayPinFile)
}

// TunnelCerts is the folder of this PC's own redirector certificate set for the tunnel address (CN = that address):
// the game's TLS to the redirector ends in Start-Client with it, so its CA is the one the player copy carries.
func TunnelCerts(l setup.Layout, tunnelIP string) string {
	return filepath.Join(l.Root, "certs", "tunnel-"+tunnelIP)
}

// TrustGateway decides whether to trust the gateway key a server presented (trust on first use, as TrustCA; the
// operator's Start-Server window shows the fingerprint).
func TrustGateway(server string, served tunnel.Pin, o TrustOptions) (Trust, error) {
	return trustOnFirstUse(server, []byte(served.String()+"\n"), func(b []byte) string {
		p, err := tunnel.ParsePin(string(b))
		if err != nil {
			return "(unreadable)"
		}
		return p.Fingerprint()
	}, firstUse{noun: "tunnel key fingerprint", changed: "another tunnel key", short: "tunnel key"}, o)
}

// gatewayAddress is where the tunnel connects for a server: its address, or, when this PC's own Start-Server serves
// that address from another one (a public address behind a router, bind =), the bind address (a router may not take
// its own public address from inside).
func gatewayAddress(server string, port int, scfg Config) string {
	host := server
	if scfg != nil && scfg["address"] == server && scfg["bind"] != "" {
		host = scfg["bind"]
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// GatewayPinKey is Start-Client.ini's gateway_pin: the tunnel key of the ini's server, as its operator handed it out.
const GatewayPinKey = "gateway_pin"

// iniPinSource names Start-Client.ini's gateway_pin in messages.
const iniPinSource = ClientConfigName + "'s " + GatewayPinKey

// checkIniGatewayPin refuses a gateway_pin that isn't a key, or one without the server it belongs to.
func checkIniGatewayPin(ccfg Config) error {
	v := ccfg[GatewayPinKey]
	if v == "" {
		return nil
	}
	if _, err := tunnel.ParsePin(v); err != nil {
		return fmt.Errorf("%s: %s = %s: %v", ClientConfigName, GatewayPinKey, v, err)
	}
	if ccfg["server"] == "" {
		return fmt.Errorf("%s: %s is the tunnel key of the server set there: set server = to that server's address, or empty %s",
			ClientConfigName, GatewayPinKey, GatewayPinKey)
	}
	return nil
}

// iniGatewayPin is Start-Client.ini's gateway_pin (checked by checkIniGatewayPin) for the ini's server, whose list
// entry or trust store is address: used as --gateway-pin is when no key or the same one is trusted for that server.
// A key that differs from the one trusted before is not taken (""): the server's key then meets the trusted one as
// without the ini's key (the KEY CHANGED path).
func iniGatewayPin(o IO, l setup.Layout, ccfg Config, address string) string {
	p, err := tunnel.ParsePin(ccfg[GatewayPinKey])
	if ccfg[GatewayPinKey] == "" || err != nil {
		return ""
	}
	if raw, err := os.ReadFile(TrustedGateway(l, address)); err == nil {
		if known, err := tunnel.ParsePin(strings.TrimSpace(string(raw))); err == nil && !tunnel.SamePin(known, p) {
			fmt.Fprintf(o.Out, "  note: %s (%s) isn't the key trusted for %s before (%s): not taken; the server's key is "+
				"checked against the trusted one\n", iniPinSource, p.Fingerprint(), address, known.Fingerprint())
			return ""
		}
	}
	return p.String()
}

// trustIniGatewayPin stores Start-Client.ini's gateway_pin as the trusted key of the ini's server in the picker's list
// (address: its entry's address) when none is stored yet (iniGatewayPin); check changes nothing.
func trustIniGatewayPin(o IO, l setup.Layout, ccfg Config, address string, check bool) error {
	pin := iniGatewayPin(o, l, ccfg, address)
	store := TrustedGateway(l, address)
	if pin == "" || check {
		return nil
	}
	if _, err := os.Stat(store); err == nil {
		return nil // the same key is trusted already
	}
	if err := os.MkdirAll(filepath.Dir(store), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(store, []byte(pin+"\n"), 0o644); err != nil {
		return err
	}
	p, _ := tunnel.ParsePin(pin)
	fmt.Fprintf(o.Out, "  picker   %s's tunnel key %s trusted (%s)\n", address, p.Fingerprint(), iniPinSource)
	return nil
}

// trustedGatewayPin probes the gateway and returns its key once trusted: the one stored before, a pin given with
// --gateway-pin or Start-Client.ini's gateway_pin (pinFrom names it; no question), or one the player confirms. A
// server of another version, or of none it can tell, is refused first (versionMismatch).
func trustedGatewayPin(o IO, in *bufio.Reader, l setup.Layout, server, gw, pinFlag, pinFrom string, trust bool) (tunnel.Pin, error) {
	info, err := tunnel.ProbeInfo(gw, 5*time.Second, nil)
	served := info.Pin
	if err != nil {
		return served, fmt.Errorf("no Dawngate tunnel answers at %s: %v\nIs Start-Server.exe running there (its window says "+
			"\"The server runs\" and names the tunnel), and does its router forward TCP and UDP %s to it?", gw, err, portOf(gw))
	}
	if err := versionMismatch(server, info.Version, info.VersionErr); err != nil {
		return served, err
	}
	if pinFlag != "" {
		want, err := tunnel.ParsePin(pinFlag)
		if err != nil {
			return served, err
		}
		if !tunnel.SamePin(want, served) {
			return served, fmt.Errorf("the server at %s presents the tunnel key %s, not the one given with %s (%s)",
				gw, served.Fingerprint(), pinFrom, want.Fingerprint())
		}
		trust = true
	}
	var ask func(string) (bool, error)
	if o.Interactive {
		ask = func(q string) (bool, error) {
			a, err := Prompt(in, o.Out, "\n  "+q)
			return strings.EqualFold(a, "y") || strings.EqualFold(a, "yes"), err
		}
	}
	t, err := TrustGateway(server, served, TrustOptions{Store: TrustedGateway(l, server), Accept: trust, Ask: ask})
	if err != nil {
		return served, err
	}
	switch t {
	case TrustNew:
		fmt.Fprintf(o.Out, "  trusting the server's tunnel key %s from now on (%s)\n", served.Fingerprint(), TrustedGateway(l, server))
	case TrustChanged:
		fmt.Fprintf(o.Out, "  trusting the server's new tunnel key %s\n", served.Fingerprint())
	}
	return served, nil
}

// versionMismatch is Start-Client's refusal of a server whose version isn't its own (nil: the same). It names both
// versions; a server that names none (a release before the version check) is refused too.
func versionMismatch(server, served string, why error) error {
	own := version.String()
	switch {
	case version.Same(own, served):
		return nil
	case served == "":
		return fmt.Errorf("the server %s doesn't tell its version (%v), so this Start-Client (version %s) doesn't play on it:\n"+
			"it plays only on servers of its own version. Ask the server's operator which release it runs, and use that "+
			"release's Start-Client.exe.", server, why, own)
	}
	return fmt.Errorf("the server %s runs version %s, this Start-Client is version %s: both need the same version.\n"+
		"Use the Start-Client.exe of the server's release (ask its operator), or ask them to update the server.", server, served, own)
}

func portOf(hostport string) string {
	_, p, _ := net.SplitHostPort(hostport)
	return p
}

// tunnelCertSet returns this PC's certificate set for the tunnel address (made on first use): the CA modulus the
// player copy gets and the TLS configuration that ends the game's redirector TLS.
func tunnelCertSet(l setup.Layout, tunnelIP string, check bool) ([]byte, *tls.Config, error) {
	dir := TunnelCerts(l, tunnelIP)
	if _, err := certs.Check(dir, tunnelIP); err != nil {
		if check {
			return nil, nil, fmt.Errorf("the tunnel's certificates (%s): %v", dir, err)
		}
		if !errors.Is(err, certs.ErrNoSet) {
			if err := os.RemoveAll(dir); err != nil { // our own set for our own PC: made anew, nobody pinned it
				return nil, nil, err
			}
		}
		if _, err := certs.Make(dir, tunnelIP); err != nil {
			return nil, nil, fmt.Errorf("making the tunnel's certificates in %s: %w", dir, err)
		}
	}
	ca, err := os.ReadFile(filepath.Join(dir, certs.CAModulusFile))
	if err != nil {
		return nil, nil, err
	}
	cfg, err := redirector.TLSConfig(dir)
	if err != nil {
		return nil, nil, err
	}
	return ca, cfg, nil
}

// startTunnel runs the client side of the tunnel for the game: its log in Dawngate-Data\logs\tunnel-<time>.log.
// skinsOff (skin_download = off) is said in the session hello (no login notice about skins).
func startTunnel(o IO, l setup.Layout, gw string, pin tunnel.Pin, tunnelIP string, tlsCfg *tls.Config,
	skinsOff bool) (*tunnel.Client, func(), error) {
	var log *logging.Log
	var f *os.File
	if err := os.MkdirAll(l.Logs(), 0o755); err == nil {
		if f, err = os.Create(filepath.Join(l.Logs(), "tunnel-"+time.Now().Format("20060102-150405")+".log")); err == nil {
			log = logging.New(f)
		}
	}
	c := &tunnel.Client{Log: log, Gateway: gw, Pin: pin, TunnelIP: net.ParseIP(tunnelIP), RedirectorTLS: tlsCfg,
		AllowTCP: DefaultFrontPorts.TCP(), Maps: InstalledMaps(l.ClientCopy(), folderDialogMaps(o.ExeDir)),
		Skins: tunnel.ReadInstalledSkins(l.ClientCopy()), SkinDownloadsOff: skinsOff, // the copy's skins as the game starts
		Mods: InstalledMods(l.ClientCopy()), RankGate: setup.CopyHasRankGate(l.ClientCopy())} // and its mods (MOD6)
	// The HTTP port stays open to every program here: this path has no front, so the login screen's links reach the server
	// on it, in the player's browser. A hostile web page can still use that one port under picker = off.
	guard := newGameGuard(l.ClientCopy(), func(format string, a ...any) {
		if log != nil {
			log.Logf("tunnel", format, a...)
		}
	})
	c.AcceptConn = func(port int, lc net.Conn) bool { return port == HTTPPort || guard.allows(port, lc) }
	// a match on a host machine in another region (the server's away message): the front's away sessions on this one
	// client (front_away.go; since PREF5, so this path says the version 4 hello and its player's games may leave home)
	away := awayWithoutFront(log, c, 10*time.Second)
	closeAll := func() {
		away.Close()
		c.Close()
		if f != nil {
			f.Close()
		}
	}
	if err := c.Start(); err != nil {
		if f != nil {
			f.Close()
		}
		if errors.Is(err, tunnel.ErrTCPPort) { // this path has no port mapping: a server's own Blaze or QoS port ends here
			err = fmt.Errorf("%w; the server picker (picker = auto, the default) plays on a server with its own port numbers", err)
		}
		return nil, nil, err
	}
	if c.WaitUDP(3 * time.Second) {
		fmt.Fprintf(o.Out, "  tunnel   to %s (key %s): ready, UDP works (%s)\n", gw, pin.Fingerprint(), c.UDPEchoAfter().Round(time.Millisecond))
	} else {
		fmt.Fprintf(o.Out, "  WARNING: the tunnel to %s works for TCP, but no UDP answer came back within 3 s: the matches\n"+
			"  would fail. The server's router must forward UDP %s too (not only TCP).\n", gw, portOf(gw))
	}
	return c, closeAll, nil
}
