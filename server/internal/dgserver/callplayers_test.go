package dgserver

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/limits"
	"dawngate/server/internal/tunnel"
	"dawngate/server/internal/web"
)

// callsPC is one launcher, at a home (its public address), at a server started with "Call players" on or off.
type callsPC struct {
	t    *testing.T
	c    *tunnel.Client
	port int
}

func callsLauncher(t *testing.T, in *instance, home string) *callsPC {
	t.Helper()
	c := &tunnel.Client{Gateway: in.gateway.Addr(), Pin: in.gateway.Identity.Pin, TunnelIP: net.IPv4(127, 0, 0, 1),
		DialIP: net.ParseIP(home), External: true, Deliver: func(int, *net.UDPAddr, []byte) {}}
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return &callsPC{t, c, in.ports[3]}
}

// ask posts body to path; the returned function reads the answer: its status and its body.
func (p *callsPC) ask(path string, body any) func(v any) (int, string) {
	p.t.Helper()
	nc, err := p.c.OpenStream(p.port, &net.TCPAddr{IP: p.c.TunnelIP, Port: 40000})
	if err != nil {
		p.t.Fatal(err)
	}
	raw, _ := json.Marshal(body)
	fmt.Fprintf(nc, "POST %s HTTP/1.1\r\nHost: x\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", path, len(raw), raw)
	return func(v any) (int, string) {
		p.t.Helper()
		defer nc.Close()
		nc.SetReadDeadline(time.Now().Add(70 * time.Second))
		r, err := http.ReadResponse(bufio.NewReader(nc), nil)
		if err != nil {
			p.t.Fatal(err)
		}
		b, err := io.ReadAll(r.Body)
		if err != nil {
			p.t.Fatal(err)
		}
		if v != nil {
			if err := json.Unmarshal(b, v); err != nil {
				p.t.Fatalf("%q: %v", b, err)
			}
		}
		return r.StatusCode, string(b)
	}
}

// listen logs name in and starts listening.
func (p *callsPC) listen(name string) web.LauncherListenAnswer {
	p.t.Helper()
	var login web.LauncherLoginAnswer
	p.ask(web.LauncherLoginPath, map[string]any{"name": name, "password": testPassword, "stay": true})(&login)
	if !login.OK {
		p.t.Fatalf("login %+v", login)
	}
	var a web.LauncherListenAnswer
	if status, text := p.ask(web.LauncherListenPath, map[string]any{"name": name, "token": login.Token, "kinds": []string{"custom"}})(&a); status != 200 || !a.OK {
		p.t.Fatalf("start %d %s", status, text)
	}
	return a
}

// --call-players: a household with three launchers waits within the limits of a public server, the server's stop answers
// the waiting ones at once; off, both paths are 404.
func TestCallPlayersOption(t *testing.T) {
	lc := limits.Default()
	// instead of 24: a launcher holds its session's connection and its waiting one; two are for its short ones, which the
	// server may still count for a moment after they closed. A launcher that kept a third one would be refused
	lc.OpenPerAddr = 8
	in, err := start(config{bind: "127.0.9.60", certs: testCerts(t), logDir: t.TempDir(), tunnel: TunnelOn, plain: PlainOff,
		gmsBind: "127.0.9.61", limitsMode: limits.On, limitsCfg: &lc, callPlayers: true})
	if err != nil {
		t.Fatal(err)
	}
	defer in.close() // again after the stop below: no harm
	var waiting []func(any) (int, string)
	for i := 0; i < 3; i++ {
		pc := callsLauncher(t, in, "127.0.9.62")
		a := pc.listen(fmt.Sprintf("player%d", i))
		waiting = append(waiting, pc.ask(web.LauncherListenPath, map[string]any{"ticket": a.Ticket, "after": *a.Next}))
	}
	time.Sleep(200 * time.Millisecond)
	at := time.Now()
	in.stopCalls()
	for i, w := range waiting {
		if status, text := w(nil); status != 200 || !strings.Contains(text, `"calls":[]`) {
			t.Errorf("launcher %d at the stop: %d %s", i, status, text)
		}
	}
	if took := time.Since(at); took > 5*time.Second {
		t.Errorf("the waiting launchers got their answer %v after the stop", took)
	}
	in.stop()

	off, err := start(config{bind: "127.0.9.60", certs: testCerts(t), logDir: t.TempDir(), tunnel: TunnelOn, plain: PlainOff, gmsBind: "127.0.9.61"})
	if err != nil {
		t.Fatal(err)
	}
	defer off.stop()
	pc := callsLauncher(t, off, "127.0.9.62")
	for _, path := range []string{web.LauncherListenPath, web.LauncherComingPath} {
		if status, text := pc.ask(path, map[string]any{"ticket": "t"})(nil); status != 404 {
			t.Errorf("off, %s: %d %s", path, status, text)
		}
	}
}
