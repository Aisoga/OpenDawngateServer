package launcher

// The history page's item icons through the front (MITEMS4). The page (Start-Client's own history.html, front_scrub.go)
// asks ".../common/itemicons/<item>.png" beside itself; until MITEMS4 the front answered that from its built-in answers
// (404), so on the released path the page showed its letter boxes while a lane without the front showed the server's
// icons. The pictures come from the current session's server, but a server's bytes never reach the game's 2011 WebKit
// as they are: the front fetches the file over the tunnel, decodes it with Go's PNG decoder (bounded in bytes and
// pixels) and gives the game its own new encoding of the picture. So the game decodes only PNGs Start-Client wrote.
//
// Since ICONLOAD the pictures come from the player's own copy first (ownIcons): a full match shows up to about a hundred
// icons, each fetch over the tunnel is a connection of its own, and a public server takes one new connection a second
// from an address beyond a burst of 30 (limits.Config.Accept), so the rest stayed letters and the player's next
// connections were refused too. Only an icon the copy doesn't have (a server's own item, a copy that can't be read)
// is fetched, at a pace that leaves the game most of that allowance (iconRate, iconBurst).

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/web"
)

const (
	// iconMaxBytes is the largest icon file the front takes from a server (the setup's 64 x 64 icons are 5-15 KB).
	iconMaxBytes = 256 << 10
	// iconMaxSide is the largest picture side the front decodes (the setup's are 64; build 854's textures 256).
	iconMaxSide = 256
	// iconCacheMax is how many icons a session keeps (build 854 has 106 match items).
	iconCacheMax = 512
	// iconFetchTime bounds one icon's fetch over the tunnel.
	iconFetchTime = 15 * time.Second
	// iconLogMax is how many lines about refused or failed icons a session writes.
	iconLogMax = 10
	// iconRate and iconBurst pace a session's icon fetches (a second, saved up): under the public server's 1 and 30 new
	// connections per address, which the game's own connections (a login takes about 10) and a household share.
	iconRate, iconBurst = 0.5, 10
	// ownIconWait bounds a request's wait for the copy's icons being read, ownIconRetry how soon a failed read is
	// tried again.
	ownIconWait, ownIconRetry = 10 * time.Second, time.Minute
)

// iconFile is what an icon's file name may be: the server's names are match item names (dgserver's iconName).
var iconFile = regexp.MustCompile(`^[A-Za-z0-9_]{1,80}\.png$`)

// isItemIconRequest says whether a request path is under the icons' folder (web.ItemIconsPart).
func isItemIconRequest(path string) bool { return strings.Contains(path, web.ItemIconsPart) }

// itemIconFile is the file a path under the icons' folder asks for ("" when it isn't a plain icon file name).
func itemIconFile(path string) string {
	i := strings.LastIndex(path, web.ItemIconsPart)
	if i < 0 {
		return ""
	}
	if name := path[i+len(web.ItemIconsPart):]; iconFile.MatchString(name) {
		return name
	}
	return ""
}

// ownIcons are the item icons of the player copy (gamecontent.ItemIcons), read once: done closes when png or err is set.
type ownIcons struct {
	copy string
	done chan struct{}
	png  map[string][]byte // by file name
	err  error
	at   time.Time // when a read failed
}

// readOwnIcons is gamecontent.ItemIcons (a test replaces it).
var readOwnIcons = gamecontent.ItemIcons

// ownIconSet starts reading the player copy's icons unless that is done or under way (about half a second for build 854,
// off the caller's goroutine): the history page's request starts it, so they are there when it asks for the first one.
// nil: no copy (a front without one, or the map editor's Test is setting it up) and none read before.
func (f *Front) ownIconSet() *ownIcons {
	f.listMu.Lock()
	copy := f.listCopy
	f.listMu.Unlock()
	f.iconMu.Lock()
	defer f.iconMu.Unlock()
	o := f.icons
	if copy == "" {
		return o
	}
	if o != nil && o.copy == copy {
		select {
		case <-o.done:
			if o.err == nil || time.Since(o.at) < ownIconRetry {
				return o
			}
		default:
			return o
		}
	}
	o = &ownIcons{copy: copy, done: make(chan struct{})}
	f.icons = o
	go func() {
		defer close(o.done)
		defer func() {
			if p := recover(); p != nil {
				o.png, o.err, o.at = nil, fmt.Errorf("panic: %v", p), time.Now()
			}
			if o.err != nil {
				f.logf("item icons of the player copy: %v (the server's are used)", o.err)
			}
		}()
		t0 := time.Now()
		if o.png, o.err = readOwnIcons(copy); o.err != nil {
			o.at = time.Now()
			return
		}
		f.logf("item icons: %d read from the player copy in %v", len(o.png), time.Since(t0).Round(time.Millisecond))
	}()
	return o
}

// ownIcon is the player copy's icon by file name (nil: none).
func (f *Front) ownIcon(name string) []byte {
	o := f.ownIconSet()
	if o == nil {
		return nil
	}
	t := time.NewTimer(ownIconWait)
	defer t.Stop()
	select {
	case <-o.done:
		return o.png[name]
	case <-t.C:
	case <-f.done:
	}
	return nil
}

// isHistoryPage says whether a request path is the history page's (front.go's serveHTTP reads the icons ahead then).
func isHistoryPage(path string) bool { return strings.HasSuffix(path, "/common/history.html") }

// iconEntry is one icon of a session's cache: done closes when png is known (nil: the server has none, or it was
// refused; with final false it wasn't answered).
type iconEntry struct {
	done  chan struct{}
	png   []byte
	final bool
}

// serveItemIcon answers the game's request for an item icon: the player copy's picture, else the current session's,
// re-encoded, as image/png with an ETag (304 on a match; Cache-Control no-cache, since the same URL means another
// server's icon after a switch), 404 (no such icon, a refused file, no session) or 503 (not fetched now: the pace, a
// failed stream). The page shows its letter until it has the picture and asks a few times again.
func (f *Front) serveItemIcon(c net.Conn, br *bufio.Reader) {
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	c.SetReadDeadline(time.Time{})
	var body []byte
	final := true
	if name := itemIconFile(pathOf(req.RequestURI)); name != "" && (req.Method == http.MethodGet || req.Method == http.MethodHead) {
		if body = f.ownIcon(name); body == nil {
			if s := f.current(); s != nil {
				body, final = s.itemIcon(name, func() ([]byte, bool) { return f.fetchItemIcon(s, name) })
			}
		}
	}
	head := "HTTP/1.1 404 Not Found\r\nContent-Type: text/plain; charset=utf-8\r\n"
	if body == nil {
		if !final {
			head = "HTTP/1.1 503 Service Unavailable\r\nContent-Type: text/plain; charset=utf-8\r\n"
		}
		body = []byte("no such item icon\n")
	} else {
		sum := sha256.Sum256(body)
		etag := `"` + hex.EncodeToString(sum[:8]) + `"`
		if req.Header.Get("If-None-Match") == etag {
			head, body = "HTTP/1.1 304 Not Modified\r\n", nil
		} else {
			head = "HTTP/1.1 200 OK\r\nContent-Type: image/png\r\n"
		}
		head += "Cache-Control: no-cache\r\nETag: " + etag + "\r\n"
	}
	head += fmt.Sprintf("Content-Length: %d\r\nX-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n", len(body))
	out := []byte(head)
	if req.Method != http.MethodHead {
		out = append(out, body...)
	}
	c.SetWriteDeadline(time.Now().Add(30 * time.Second))
	c.Write(out)
}

// itemIcon is the session's icon by file name, fetched once (fetch's second result says whether its answer is final:
// a transient failure is tried again at the next request). Concurrent requests for one name share one fetch.
func (s *frontSession) itemIcon(name string, fetch func() ([]byte, bool)) ([]byte, bool) {
	s.iconMu.Lock()
	if e, ok := s.icons[name]; ok {
		s.iconMu.Unlock()
		<-e.done
		return e.png, e.final
	}
	e := &iconEntry{done: make(chan struct{})}
	cached := len(s.icons) < iconCacheMax
	if cached {
		if s.icons == nil {
			s.icons = map[string]*iconEntry{}
		}
		s.icons[name] = e
	}
	s.iconMu.Unlock()
	b, final := fetch()
	e.png, e.final = b, final
	if cached && !final {
		s.iconMu.Lock()
		delete(s.icons, name)
		s.iconMu.Unlock()
	}
	close(e.done)
	return b, final
}

// iconLog writes a line about an icon, at most iconLogMax per session.
func (f *Front) iconLog(s *frontSession, format string, a ...any) {
	s.iconMu.Lock()
	s.iconLines++
	n := s.iconLines
	s.iconMu.Unlock()
	if n <= iconLogMax {
		more := ""
		if n == iconLogMax {
			more = " (no more lines about item icons for this login)"
		}
		f.logf("item icon from %s: "+format+more, append([]any{s.b.Tag}, a...)...)
	}
}

// fetchItemIcon asks the session's server for an icon over the tunnel and returns the front's own encoding of it (nil:
// none) and whether that answer is final (false: the stream or the read failed; asked again next time).
func (f *Front) fetchItemIcon(s *frontSession, name string) ([]byte, bool) {
	s.iconMu.Lock()
	now := s.iconPace.take(time.Now(), iconRate, iconBurst)
	first := !now && !s.iconPaced
	s.iconPaced = s.iconPaced || !now
	s.iconMu.Unlock()
	if !now {
		if first {
			f.iconLog(s, "%s: later, more than %d asked at once (at most one every %v then)", name, iconBurst,
				time.Duration(float64(time.Second)/iconRate))
		}
		return nil, false
	}
	raw, status, err := f.tunnelGet(s, "common/itemicons/"+name, iconMaxBytes, iconFetchTime)
	switch {
	case errors.Is(err, errIconTooLarge):
		f.iconLog(s, "%s: refused: %v", name, err)
		return nil, true
	case err != nil:
		f.iconLog(s, "%s: %v", name, err)
		return nil, false
	case status == http.StatusNotFound:
		return nil, true
	case status != http.StatusOK:
		f.iconLog(s, "%s: the server answered %d", name, status)
		return nil, true
	}
	clean, err := cleanPNG(raw)
	if err != nil {
		f.iconLog(s, "%s: refused: %v", name, err)
		return nil, true
	}
	return clean, true
}

var errIconTooLarge = errors.New("the file is larger than an icon")

// tunnelGet asks the session's server's HTTP port for one path over the tunnel (a stream like the game's own, the request
// with Connection: close) and reads at most max bytes of the answer's body within limit.
func (f *Front) tunnelGet(s *frontSession, path string, max int64, limit time.Duration) ([]byte, int, error) {
	c, err := s.c.OpenStream(s.serverPort(f, f.Ports.HTTP), &net.TCPAddr{IP: f.TunnelIP, Port: 0})
	if err != nil {
		return nil, 0, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(limit))
	req, _ := http.NewRequest(http.MethodGet, "http://dawngate/"+path, nil)
	req.Close = true
	if err := req.Write(c); err != nil {
		return nil, 0, err
	}
	head := &headLimit{r: c, left: maxResponseHead}
	resp, err := http.ReadResponse(bufio.NewReader(head), req)
	head.off = true
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(b)) > max {
		return nil, resp.StatusCode, errIconTooLarge
	}
	return b, resp.StatusCode, nil
}

// cleanPNG decodes a server's PNG (its size read first, so a huge picture is refused before it is decoded) and encodes
// the picture anew: what reaches the game is Go's encoder's output, whatever the file held besides the pixels.
func cleanPNG(b []byte) ([]byte, error) { return cleanPNGSide(b, iconMaxSide) }

// cleanPNGSide is cleanPNG for a picture of at most side pixels a side (MOD6: a mod's card, modc.MaxCardSide).
func cleanPNGSide(b []byte, side int) ([]byte, error) {
	cfg, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("not a PNG: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > side || cfg.Height > side {
		return nil, fmt.Errorf("%d x %d pixels, more than %d a side", cfg.Width, cfg.Height, side)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("not a PNG: %w", err)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
