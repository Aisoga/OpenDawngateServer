package launcher

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/dgserver"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/setup/certs"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/skindist"
	"dawngate/server/internal/tunnel"
)

// skinFixture is a good skin package of server/testdata/skins.
func skinFixture(name string) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..", "testdata", "skins", "good", name)
}

// copyTree copies src into dst.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// testSkinVersion stands for a skin's build: the SHA-256 of "build <name>".
func testSkinVersion(name string) string {
	h := sha256.Sum256([]byte("build " + name))
	return hex.EncodeToString(h[:])
}

// skinVerifier stands for the compiler against the copy: the rules that need no game, testSkinVersion as the build.
func skinVerifier(string) skindist.Verifier {
	return func(dir string) (skindist.Checked, error) {
		p, fs := skinc.Load(dir)
		if skinc.Errors(fs) > 0 {
			return skindist.Checked{}, os.ErrInvalid
		}
		c := skindist.Checked{Version: testSkinVersion(p.Name), Title: p.Spec.Title}
		for n := range p.Files {
			c.Files = append(c.Files, n)
		}
		return c, nil
	}
}

// serveSkins starts a dgserver with the tunnel on address, a skins folder with kindra_kit and kindra_fx and a made-up
// host copy (no game files) whose record holds both (testSkinVersion); it returns the gateway and its pin.
func serveSkins(t *testing.T, address string, extra ...string) (string, tunnel.Pin) {
	t.Helper()
	skins := t.TempDir()
	host := filepath.Join(t.TempDir(), "Dawngate")
	os.MkdirAll(filepath.Join(host, "game"), 0o755)
	os.WriteFile(filepath.Join(host, "game", "Dawngate.exe"), nil, 0o644)
	var rec skinset.Set
	for _, n := range []string{"kindra_kit", "kindra_fx"} {
		copyTree(t, skinFixture(n), filepath.Join(skins, n))
		rec.Skins = append(rec.Skins, skinset.Skin{Name: n, Version: testSkinVersion(n)})
	}
	if err := skinset.WriteCopy(host, rec); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "certs")
	if _, err := certs.Make(dir, address); err != nil {
		t.Fatal(err)
	}
	stop, started, done := make(chan struct{}), make(chan dgserver.Info, 1), make(chan int, 1)
	go func() {
		done <- dgserver.Run(append([]string{"--bind", address, "--certs", dir, "--log", t.TempDir(), "--data", "",
			"--broadcast-file", "", "--tunnel", "on", "--gateway-port", "0", "--skins", skins, "--gms-dir", host,
			"--gms-control-bind", address}, extra...), dgserver.Hooks{Stop: stop,
			Started: func(i dgserver.Info) { started <- i }, StartFailed: func(error) { started <- dgserver.Info{} }})
	}()
	info := <-started
	if info.GatewayPort == 0 {
		t.Fatal("dgserver didn't start with a gateway")
	}
	t.Cleanup(func() {
		close(stop)
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("dgserver didn't stop")
		}
	})
	pin, err := tunnel.PinFromCertFile(filepath.Join(dir, "gateway_cert.pem"))
	if err != nil {
		t.Fatal(err)
	}
	return net.JoinHostPort(address, strconv.Itoa(info.GatewayPort)), pin
}

// deliverSkinsOnce runs the front's skin delivery for a session to gw (tag) and waits for it.
func deliverSkinsOnce(t *testing.T, f *Front, gw, tag string, pin tunnel.Pin) {
	t.Helper()
	c := &tunnel.Client{Gateway: gw, Pin: pin, TunnelIP: net.ParseIP("127.0.0.1"), External: true,
		Deliver: func(int, *net.UDPAddr, []byte) {}}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	host, port, _ := net.SplitHostPort(gw)
	p, _ := strconv.Atoi(port)
	f.deliverSkins(&frontSession{b: Bookmark{Tag: tag, Address: host, GatewayPort: p}, c: c})
	f.WaitSkinDelivery()
}

// TestFrontSkinDelivery: a real dgserver hands out the skins its host copy's record holds through its tunnel; at a
// login the front fetches both into the skins folder (the lines say to restart) and records the server's set; the
// next login finds them there (a restart still due); once the copy's record holds them, nothing is said; This PC is
// never asked, and a server with --serve-skins off hands out none (the record stays).
func TestFrontSkinDelivery(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.95's and 127.0.9.96's ports")
	}
	lockAddresses(t)
	gw, pin := serveSkins(t, "127.0.9.95")
	copyDir := filepath.Join(t.TempDir(), "Dawngate")
	os.MkdirAll(filepath.Join(copyDir, "game", "Data"), 0o755)
	skins := t.TempDir()
	var mu sync.Mutex
	var lines []string
	var log bytes.Buffer
	f := &Front{Log: logging.New(&log), listCopy: copyDir, Ports: DefaultFrontPorts, TunnelIP: net.ParseIP("127.0.0.1"),
		SkinDownload: &SkinDownload{Dir: skins, Limits: skindist.DefaultLimits(), Verify: skinVerifier,
			Notify: func(l string) { mu.Lock(); lines = append(lines, l); mu.Unlock() }}}
	deliverSkinsOnce(t, f, gw, "srv", pin)
	for _, n := range []string{"kindra_kit", "kindra_fx"} {
		if m, ok, _ := skinset.Delivered(filepath.Join(skins, n)); !ok || m.Version != testSkinVersion(n) {
			t.Errorf("%s not delivered (%+v)\n%s", n, m, log.String())
		}
	}
	all := strings.Join(lines, "\n")
	for _, want := range []string{"srv: downloading kindra_kit (", "Fixture Kindra (kindra_kit) from srv: downloaded and " +
		"checked into " + filepath.Join(skins, "kindra_kit") + "; close the game and start Start-Client.exe again to install it",
		"kindra_fx from srv: downloaded and checked"} {
		if !strings.Contains(all, want) {
			t.Errorf("no line %q in\n%s", want, all)
		}
	}
	last, ok, _ := skinset.ReadServer(skins)
	if !ok || !strings.HasPrefix(last.Server, "srv (") || strings.Join(last.Names(), ",") != "kindra_kit,kindra_fx" {
		t.Errorf("last_server.txt %+v", last)
	}

	lines = nil
	deliverSkinsOnce(t, f, gw, "srv", pin)
	if all := strings.Join(lines, "\n"); strings.Count(all, "this server's version is in the skins folder already") != 2 {
		t.Errorf("again:\n%s", all)
	}
	skinset.WriteCopy(copyDir, skinset.Set{Server: last.Server, Skins: last.Skins}) // the next start installed them
	lines = nil
	deliverSkinsOnce(t, f, gw, "srv", pin)
	if len(lines) != 0 || !strings.Contains(log.String(), "installed in this server's version") {
		t.Errorf("installed:\n%s", strings.Join(lines, "\n"))
	}
	lines = nil
	deliverSkinsOnce(t, f, gw, ThisPCTag, pin)
	if len(lines) != 0 {
		t.Errorf("This PC was asked:\n%s", strings.Join(lines, "\n"))
	}

	gwOff, pinOff := serveSkins(t, "127.0.9.96", "--serve-skins", "off")
	lines = nil
	deliverSkinsOnce(t, f, gwOff, "off", pinOff)
	if len(lines) != 0 || !strings.Contains(log.String(), "off: the server doesn't hand out its skins") {
		t.Errorf("serve-skins off:\n%s", strings.Join(lines, "\n"))
	}
	if again, _, _ := skinset.ReadServer(skins); !again.Equal(last) || again.Server != last.Server {
		t.Errorf("a server without skins changed last_server.txt: %+v", again)
	}
}

// TestSkinDownloadSetting: on by default (the leftovers of an interrupted run removed), off by the key or the flag
// (the flag wins), a bad value refused.
func TestSkinDownloadSetting(t *testing.T) {
	exe := t.TempDir()
	os.MkdirAll(filepath.Join(exe, "skins", ".incoming", "kindra_kit-12", "kindra_kit"), 0o755)
	var out bytes.Buffer
	sd, why, err := skinDownloadSetting("", Config{}, exe, &out)
	if err != nil || sd == nil || sd.Dir != filepath.Join(exe, "skins") || !strings.Contains(why, "skin_download = off") {
		t.Errorf("default: %+v %q %v", sd, why, err)
	}
	if _, err := os.Stat(filepath.Join(exe, "skins", ".incoming")); err == nil {
		t.Error(".incoming is left")
	}
	if sd, why, err := skinDownloadSetting("", Config{SkinDownloadKey: "off"}, exe, &out); sd != nil || err != nil ||
		!strings.Contains(why, "off") {
		t.Errorf("off: %+v %q %v", sd, why, err)
	}
	if sd, _, err := skinDownloadSetting("on", Config{SkinDownloadKey: "off"}, exe, &out); sd == nil || err != nil {
		t.Errorf("the flag wins: %v", err)
	}
	if _, _, err := skinDownloadSetting("", Config{SkinDownloadKey: "maybe"}, exe, &out); err == nil {
		t.Error("a bad value passed")
	}
	if f := ServeSkinsFlags(Config{ServeSkinsKey: "off"}); strings.Join(f, " ") != "--serve-skins=off" {
		t.Errorf("ServeSkinsFlags %q", f)
	}
}
