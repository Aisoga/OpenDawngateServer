package launcher

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"dawngate/server/internal/accounts"
	"dawngate/server/internal/tunnel"
)

// Listening for calls (M49): while the launcher has its tray
// icon, it holds one tunnel session of its own to every server with a kept login and asks there for the calls its
// player wants to hear of. What the player switched off isn't listened for, so the server's count of who hears a call
// is honest; during a match nothing is.
//
// Everything a server sends is untrusted: capped, cleaned, and never more than words in a notification and a join code
// for that same server.

// The server's paths.
const (
	listenPath = "/dawngate/launcher/listen"
	comingPath = "/dawngate/launcher/coming"
)

// The listener's times (the tests shorten them).
var (
	listenPollWait  = 50 * time.Second // the server's wait; an answer takes at most this and listenSlack
	listenSlack     = 20 * time.Second
	listenRetryMin  = 5 * time.Second
	listenRetryMax  = 5 * time.Minute
	listenLookEvery = 30 * time.Second // the list of servers looked at again (a login elsewhere, a pause's end)
)

// Bounds of what a server may answer.
const (
	maxListenAnswer = 64 << 10
	maxListenCalls  = 20
)

// playerCall is a call for players, as the server words it.
type playerCall struct {
	ID       string `json:"id"`
	N        int64  `json:"n"`
	Kind     string `json:"kind"`
	By       string `json:"by"`
	Map      string `json:"map"`
	MapName  string `json:"map_name"`
	Mod      string `json:"mod"`
	ModTitle string `json:"mod_title"`
	Players  int    `json:"players"`
	Seats    int    `json:"seats"`
	Code     string `json:"code"`
	AgeS     int    `json:"age_s"`
	StartsS  int    `json:"starts_s"` // the queue's: the seconds until its match starts (0: not known)
}

// clean makes a server's words safe to show; false: it isn't a call this launcher can use.
func (c *playerCall) clean() bool {
	words := func(s string, n int) string {
		return capText(strings.TrimSpace(cleanLine(strings.Map(func(r rune) rune {
			if unicode.Is(unicode.Cf, r) { // it changes how what follows is read (the direction, for one)
				return -1
			}
			return r
		}, s))), n)
	}
	c.By, c.MapName, c.ModTitle = words(c.By, 32), words(c.MapName, 48), words(c.ModTitle, 48)
	c.Map, c.Mod = words(c.Map, 64), words(c.Mod, 64)
	k, ok := noteKindOf(c.Kind)
	if c.Kind != noteQueue && c.Code == "" || c.StartsS < 0 || c.StartsS > 24*3600 {
		return false
	}
	return ok && k.Calls && c.ID != "" && len(c.ID) <= 64 && len(c.Code) <= 128 && c.By != "" &&
		c.Players >= 0 && c.Players <= 100 && c.Seats >= 0 && c.Seats <= 100
}

type listenAnswer struct {
	OK    bool   `json:"ok"`
	Code  uint16 `json:"code"`
	Again bool   `json:"again"`
	Ban   *struct {
		Until string `json:"until"`
	} `json:"ban"`
	Ticket string       `json:"ticket"`
	Next   int64        `json:"next"`
	Calls  []playerCall `json:"calls"`
}

// comingAnswer is the server's answer to a click: the lobby as it is now.
type comingAnswer struct {
	OK    bool       `json:"ok"`
	Again bool       `json:"again"`
	State string     `json:"state"` // open, gone, full, started, private
	Call  playerCall `json:"call"`
}

// listenServer is a server to listen to.
type listenServer struct {
	Tag     string
	Name    string
	Address string
}

// listenLine is a tunnel session kept for listening (frontLine; the tests' fakes).
type listenLine interface {
	// post sends body to path and returns the answer's status and body; ctx's end cuts it off.
	post(ctx context.Context, path string, body any, wait time.Duration) (int, []byte, error)
	Close()
}

// callServers is what the listener needs of the front.
type callServers interface {
	// listenServers are the servers with a kept login (This PC never).
	listenServers() []listenServer
	// listenLogin is a server's kept login.
	listenLogin(address string) (name, token string, ok bool)
	// listenOpen opens a session (code: the front's, why there is none).
	listenOpen(address string) (listenLine, uint16, error)
	// listenLoginDead deletes a kept login the server refused.
	listenLoginDead(address string, code uint16)
}

// callListener listens to the servers.
type callListener struct {
	front callServers
	kinds func() []string           // the kinds of calls wanted now (none: listen to nobody)
	muted func(address string) bool // the player switched this server's calls off
	got   func(listenServer, playerCall)
	logf  func(format string, a ...any)

	wake chan struct{}
	all  sync.WaitGroup // every server's listening, the ended ones' last words too

	mu    sync.Mutex
	lines map[string]string     // by address: why nothing comes from it now ("": it is listened to)
	older map[string]bool       // servers without calls: not asked again in this run
	on    map[string]*listening // the ones that run
}

// listening is one server's.
type listening struct {
	srv    listenServer
	kinds  string
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	line   listenLine
	ticket string
}

func newCallListener(front callServers, logf func(string, ...any)) *callListener {
	return &callListener{front: front, logf: logf, wake: make(chan struct{}, 1), lines: map[string]string{},
		older: map[string]bool{}, on: map[string]*listening{}}
}

// look asks for the list of servers to be looked at now (a setting, a login, a match's start or end).
func (l *callListener) look() {
	if l == nil {
		return
	}
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// run listens until ctx ends; it returns when every session is closed.
func (l *callListener) run(ctx context.Context) {
	t := time.NewTicker(listenLookEvery)
	defer t.Stop()
	for {
		l.sync(ctx)
		select {
		case <-ctx.Done():
			l.stopAll()
			return
		case <-l.wake:
		case <-t.C:
		}
	}
}

func (l *callListener) stopAll() {
	l.mu.Lock()
	var all []*listening
	for a, s := range l.on {
		all = append(all, s)
		delete(l.on, a)
	}
	l.mu.Unlock()
	for _, s := range all {
		s.cancel()
	}
	l.all.Wait()
}

// sync starts and ends listening so that exactly the wanted servers are listened to.
func (l *callListener) sync(ctx context.Context) {
	want := map[string]listenServer{}
	kinds := l.kinds()
	if len(kinds) > 0 && ctx.Err() == nil {
		for _, s := range l.front.listenServers() {
			if !l.muted(s.Address) {
				want[strings.ToLower(s.Address)] = s
			}
		}
	}
	key := strings.Join(kinds, ",")
	l.mu.Lock()
	var end []*listening
	for a, s := range l.on {
		ended := false
		select {
		case <-s.done:
			ended = true
		default:
		}
		if _, ok := want[a]; !ok || s.kinds != key || ended {
			end = append(end, s)
			delete(l.on, a)
		}
	}
	for a := range l.lines {
		if _, ok := want[a]; !ok {
			delete(l.lines, a)
		}
	}
	for a, srv := range want {
		if l.on[a] != nil || l.older[a] {
			continue
		}
		c, cancel := context.WithCancel(ctx)
		s := &listening{srv: srv, kinds: key, cancel: cancel, done: make(chan struct{})}
		l.on[a] = s
		l.all.Add(1)
		go l.listen(c, s, kinds)
	}
	l.mu.Unlock()
	for _, s := range end {
		s.cancel()
	}
}

// setLine notes why nothing comes from a server ("": it is listened to).
func (l *callListener) setLine(s *listening, line string) {
	l.mu.Lock()
	was, had := l.lines[strings.ToLower(s.srv.Address)]
	l.lines[strings.ToLower(s.srv.Address)] = line
	l.mu.Unlock()
	if !had || was != line {
		if line == "" {
			line = "listening for calls"
		}
		l.logf("calls on %s: %s", s.srv.Tag, line)
	}
}

// line is why nothing comes from a server now ("": it is listened to, or it isn't wanted).
func (l *callListener) line(address string) string {
	if l == nil {
		return ""
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.lines[strings.ToLower(address)]
}

const (
	lineNoCalls = "This server has no calls for players yet."
	lineUpdate  = "This server runs another version: update the launcher."
	lineNoReach = "Not reachable now. The launcher keeps trying."
	lineBanned  = "No calls while your ban there lasts."
)

// errListenOver ends one server's listening for this run or until its login is there again.
var errListenOver = errors.New("over")

// errListenBanned: a ban with an end keeps the account from listening. The kept login lives on (keptLoginDead), so it is
// asked again now and then.
var errListenBanned = errors.New("banned for a while")

// listen is one server's listening until its context ends.
func (l *callListener) listen(ctx context.Context, s *listening, kinds []string) {
	defer l.all.Done()
	defer close(s.done)
	defer s.cancel()
	wait := listenRetryMin
	for ctx.Err() == nil {
		line, code, err := l.front.listenOpen(s.srv.Address)
		if err == nil && code == 0 {
			t0 := time.Now()
			s.mu.Lock()
			s.line = line
			s.mu.Unlock()
			err = l.talk(ctx, s, line, kinds)
			s.mu.Lock()
			s.line, s.ticket = nil, ""
			s.mu.Unlock()
			line.Close()
			if errors.Is(err, errListenOver) {
				return
			}
			if time.Since(t0) > listenRetryMax { // it held for a while: tried again soon
				wait = listenRetryMin
			}
		}
		if ctx.Err() != nil {
			return
		}
		switch {
		case code == FrontErrVersion:
			l.setLine(s, lineUpdate)
			wait = listenRetryMax
		case errors.Is(err, errListenBanned):
			l.setLine(s, lineBanned)
			wait, err = listenRetryMax, nil // the line's log entry says it once
		default:
			l.setLine(s, lineNoReach)
		}
		if err != nil {
			l.logf("calls on %s: %v", s.srv.Tag, err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait/2 + rand.N(wait/2+1)): // spread: a server that restarts gets its launchers back bit by bit
		}
		wait = min(2*wait, listenRetryMax)
	}
}

// talk listens over one session: the ticket with the kept login, then the polls. It ends with an error, or when ctx does.
func (l *callListener) talk(ctx context.Context, s *listening, line listenLine, kinds []string) error {
	for {
		name, token, ok := l.front.listenLogin(s.srv.Address)
		if !ok {
			return errListenOver // logged out: sync starts it again with the next login
		}
		var a listenAnswer
		status, err := l.ask(ctx, line, listenPath, map[string]any{"name": name, "token": token, "kinds": kinds}, loginCheckTimeout, &a)
		switch {
		case ctx.Err() != nil:
			return nil
		case err != nil:
			return err
		case status == http.StatusNotFound:
			l.mu.Lock()
			l.older[strings.ToLower(s.srv.Address)] = true
			l.mu.Unlock()
			l.setLine(s, lineNoCalls)
			return errListenOver
		case status != http.StatusOK:
			return fmt.Errorf("the server answered %d", status)
		case !a.OK && a.Code == accounts.CodeBanned && a.Ban != nil && a.Ban.Until != "":
			return errListenBanned
		case !a.OK && keptLoginDead(a.Code):
			l.front.listenLoginDead(s.srv.Address, a.Code)
			return errListenOver
		case !a.OK:
			return fmt.Errorf("the server refused to listen (error %#04x)", a.Code)
		case a.Ticket == "" || len(a.Ticket) > 128:
			return errors.New("the server gave no ticket")
		}
		s.mu.Lock()
		s.ticket = a.Ticket
		s.mu.Unlock()
		l.setLine(s, "")
		if err := l.poll(ctx, s, line, a.Ticket, a.Next); err != nil || ctx.Err() != nil {
			return err
		}
	}
}

// poll waits for calls with a ticket until it runs out (nil), the session fails, or ctx ends (the server is told).
func (l *callListener) poll(ctx context.Context, s *listening, line listenLine, ticket string, next int64) error {
	for {
		var a listenAnswer
		t0 := time.Now()
		status, err := l.ask(ctx, line, listenPath, map[string]any{"ticket": ticket, "after": next}, listenPollWait+listenSlack, &a)
		switch {
		case ctx.Err() != nil:
			stop, done := context.WithTimeout(context.Background(), 3*time.Second)
			l.ask(stop, line, listenPath, map[string]any{"ticket": ticket, "stop": true}, 3*time.Second, &a)
			done()
			return nil
		case err != nil:
			return err
		case status != http.StatusOK:
			return fmt.Errorf("the server answered %d", status)
		case a.Again:
			return nil
		case !a.OK:
			return errors.New("the server ended the listening")
		}
		next = max(next, a.Next)
		for i, c := range a.Calls {
			if i < maxListenCalls && c.clean() {
				l.got(s.srv, c)
			}
		}
		if time.Since(t0) < time.Second { // a server that answers at once every time isn't asked in a circle
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

// coming tells the server that the player follows a call, and gets the lobby as it is now.
func (l *callListener) coming(ctx context.Context, address, id string) (comingAnswer, error) {
	l.mu.Lock()
	s := l.on[strings.ToLower(address)]
	l.mu.Unlock()
	var line listenLine
	ticket := ""
	if s != nil {
		s.mu.Lock()
		line, ticket = s.line, s.ticket
		s.mu.Unlock()
	}
	if line == nil || ticket == "" {
		return comingAnswer{}, errors.New("the server isn't listened to now")
	}
	var a comingAnswer
	status, err := l.ask(ctx, line, comingPath, map[string]any{"ticket": ticket, "call": id}, loginCheckTimeout, &a)
	switch {
	case err != nil:
		return a, err
	case status != http.StatusOK || !a.OK:
		return a, fmt.Errorf("the server answered %d", status)
	case a.State == "open" && !a.Call.clean():
		return a, errors.New("the server's answer isn't a call")
	}
	return a, nil
}

func (l *callListener) ask(ctx context.Context, line listenLine, path string, body any, wait time.Duration, into any) (int, error) {
	status, b, err := line.post(ctx, path, body, wait)
	if err != nil || status != http.StatusOK {
		return status, err
	}
	if err := json.Unmarshal(b, into); err != nil {
		return status, fmt.Errorf("the answer: %v", err)
	}
	return status, nil
}

// frontLine is a tunnel session of the front's for listening.
type frontLine struct {
	c    *tunnel.Client
	port int
	src  *net.TCPAddr
}

func (fl *frontLine) Close() { fl.c.Close() }

func (fl *frontLine) post(ctx context.Context, path string, body any, wait time.Duration) (int, []byte, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	up, err := fl.c.OpenStream(fl.port, fl.src)
	if err != nil {
		return 0, nil, err
	}
	defer up.Close()
	defer context.AfterFunc(ctx, func() { up.Close() })()
	up.SetDeadline(time.Now().Add(wait))
	var req bytes.Buffer
	fmt.Fprintf(&req, "POST %s HTTP/1.1\r\nHost: dawngate\r\nContent-Type: application/json\r\nContent-Length: %d\r\n"+
		"Connection: close\r\n\r\n", path, len(b))
	req.Write(b)
	if _, err := up.Write(req.Bytes()); err != nil {
		return 0, nil, err
	}
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(up, maxListenAnswer)), nil)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
}

func (f *Front) listenServers() []listenServer {
	var out []listenServer
	for _, b := range f.Bookmarks.List() {
		if b.Tag == ThisPCTag {
			continue
		}
		if k, ok := f.keptFor(b); ok && accounts.IsToken(k.Token) {
			out = append(out, listenServer{Tag: b.Tag, Name: displayName(b), Address: b.Address})
		}
	}
	return out
}

// listenBookmark is the server in the list with the address.
func (f *Front) listenBookmark(address string) (Bookmark, bool) {
	for _, b := range f.Bookmarks.List() {
		if b.Tag != ThisPCTag && strings.EqualFold(b.Address, address) {
			return b, true
		}
	}
	return Bookmark{}, false
}

func (f *Front) listenLogin(address string) (name, token string, ok bool) {
	b, ok := f.listenBookmark(address)
	if !ok {
		return "", "", false
	}
	k, ok := f.keptFor(b)
	return k.Name, k.Token, ok
}

func (f *Front) listenOpen(address string) (listenLine, uint16, error) {
	b, ok := f.listenBookmark(address)
	if !ok {
		return nil, FrontErrUnknownServer, nil
	}
	start, code := f.launcherTunnel(b, "listening for calls")
	if code != 0 {
		return nil, code, nil
	}
	c, err := start()
	if err != nil {
		return nil, FrontErrUnreachable, err
	}
	return &frontLine{c: c, port: f.Ports.HTTP, src: &net.TCPAddr{IP: f.TunnelIP, Port: 1}}, 0, nil
}

func (f *Front) listenLoginDead(address string, code uint16) {
	b, ok := f.listenBookmark(address)
	if !ok {
		return
	}
	if err := deleteKeptLogin(KeptLoginPath(f.Layout, b.Address)); err != nil {
		f.logf("launcher: the kept login for %s: %v", b.Tag, err)
	}
	f.logf("launcher: %s refused the kept login (error %#04x) while listening for calls: deleted", b.Tag, code)
}
