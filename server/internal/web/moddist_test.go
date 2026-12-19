package web

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"

	"dawngate/server/internal/logging"
)

// fakeMods hands out one mod, "tm_rules"; block holds each write until it is closed.
type fakeMods struct {
	block chan struct{}
}

func (fakeMods) Manifest() []byte {
	return []byte("tm_rules 11 " + strings.Repeat("ab", 32) + " " + strings.Repeat("cd", 32) + "\n")
}

func (f fakeMods) Package(id string) (int64, func(io.Writer) error, bool) {
	if id != "tm_rules" {
		return 0, nil, false
	}
	return 11, func(w io.Writer) error {
		if f.block != nil {
			<-f.block
		}
		_, err := w.Write([]byte("DGMD-bundle"))
		return err
	}, true
}

// TestModDist (R1): mod delivery's list and a bundle with its length on the HTTP port, an unknown id 404, the fifth
// download at once busy (ModDownloads, counted apart from the skins'), without Mods its paths 404 while the skins'
// stay the skins'.
func TestModDist(t *testing.T) {
	var log bytes.Buffer
	fm := fakeMods{}
	h := &HTTP{Log: logging.New(&log), Mods: fm, Skins: fakeSkins{}}
	if r, b := mapGet(t, h, "GET", "/"+ModPackagesPath); r.StatusCode != 200 || b != string(fm.Manifest()) {
		t.Errorf("the list: %d %q", r.StatusCode, b)
	}
	if r, b := mapGet(t, h, "GET", "/"+ModPackagePrefix+"tm_rules"); r.StatusCode != 200 || b != "DGMD-bundle" ||
		r.ContentLength != 11 {
		t.Errorf("the bundle: %d %q %d", r.StatusCode, b, r.ContentLength)
	}
	if r, b := mapGet(t, h, "GET", "/"+SkinPackagePrefix+"kindra_kit"); r.StatusCode != 200 || b != "DGSK-bundle" {
		t.Errorf("the skin beside it: %d %q", r.StatusCode, b)
	}
	if !strings.Contains(log.String(), "sending the mod package (11 bytes)") {
		t.Errorf("the log: %s", log.String())
	}
	for _, p := range []string{"tm_other", "../tm_rules", "tm_rules/"} {
		if r, b := mapGet(t, h, "GET", "/"+ModPackagePrefix+p); r.StatusCode != 404 || !strings.Contains(b, "that mod") {
			t.Errorf("%s: %d %q", p, r.StatusCode, b)
		}
	}
	busy := fakeMods{block: make(chan struct{})}
	hb := &HTTP{Log: logging.New(io.Discard), Mods: busy, Skins: fakeSkins{}}
	var held []net.Conn
	for i := 0; i < ModDownloads; i++ {
		c, s := net.Pipe()
		go hb.ServeConn(s)
		c.Write([]byte("GET /" + ModPackagePrefix + "tm_rules HTTP/1.1\r\n\r\n"))
		if _, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	if r, b := mapGet(t, hb, "GET", "/"+ModPackagePrefix+"tm_rules"); r.StatusCode != 503 || !strings.Contains(b, "Busy handing out mods") {
		t.Errorf("the fifth: %d %q", r.StatusCode, b)
	}
	if r, _ := mapGet(t, hb, "GET", "/"+SkinPackagePrefix+"kindra_kit"); r.StatusCode != 200 {
		t.Errorf("a skin while the mods are busy: %d", r.StatusCode)
	}
	close(busy.block)
	for _, c := range held {
		io.Copy(io.Discard, c)
		c.Close()
	}
	none := &HTTP{Log: logging.New(io.Discard), Skins: fakeSkins{}}
	if r, _ := mapGet(t, none, "GET", "/"+ModPackagesPath); r.StatusCode != 404 {
		t.Errorf("without Mods: %d", r.StatusCode)
	}
}
