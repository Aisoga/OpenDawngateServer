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

// fakeSkins hands out one package, "kindra_kit"; block holds each write until it is closed.
type fakeSkins struct {
	block chan struct{}
}

func (fakeSkins) Manifest() []byte {
	return []byte("kindra_kit 11 " + strings.Repeat("ab", 32) + " " + strings.Repeat("cd", 32) + "\n")
}

func (f fakeSkins) Package(name string) (int64, func(io.Writer) error, bool) {
	if name != "kindra_kit" {
		return 0, nil, false
	}
	return 11, func(w io.Writer) error {
		if f.block != nil {
			<-f.block
		}
		_, err := w.Write([]byte("DGSK-bundle"))
		return err
	}, true
}

// TestSkinDist: skin delivery's list, a package with its length, an unknown or odd name 404, HEAD, POST refused; the
// fifth download at once busy while the map downloads keep their own slots; without Skins its paths are 404, and the
// map paths stay the maps'.
func TestSkinDist(t *testing.T) {
	var log bytes.Buffer
	fs := fakeSkins{}
	h := &HTTP{Log: logging.New(&log), Skins: fs, Maps: fakeMaps{}}
	if r, b := mapGet(t, h, "GET", "/"+SkinPackagesPath); r.StatusCode != 200 || b != string(fs.Manifest()) {
		t.Errorf("the list: %d %q", r.StatusCode, b)
	}
	if r, b := mapGet(t, h, "GET", "/"+SkinPackagePrefix+"kindra_kit"); r.StatusCode != 200 || b != "DGSK-bundle" ||
		r.ContentLength != 11 || r.Header.Get("Content-Type") != "application/octet-stream" {
		t.Errorf("the package: %d %q %d", r.StatusCode, b, r.ContentLength)
	}
	if r, b := mapGet(t, h, "GET", "/"+MapPackagePrefix+"ring"); r.StatusCode != 200 || b != "DGMP-bundle" {
		t.Errorf("the map beside it: %d %q", r.StatusCode, b)
	}
	for _, want := range []string{"-> 200 OK, sending the skin package (11 bytes)", "the skin package kindra_kit sent",
		"(the skin packages' list)"} {
		if !strings.Contains(log.String(), want) {
			t.Errorf("no %q in the log: %s", want, log.String())
		}
	}
	for _, p := range []string{"kindra_other", "../kindra_kit", "kindra_kit/"} {
		if r, b := mapGet(t, h, "GET", "/"+SkinPackagePrefix+p); r.StatusCode != 404 || !strings.Contains(b, "that skin") {
			t.Errorf("%s: %d %q", p, r.StatusCode, b)
		}
	}
	if r, b := mapGet(t, h, "HEAD", "/"+SkinPackagePrefix+"kindra_kit"); r.StatusCode != 200 || b != "" {
		t.Errorf("HEAD: %d %q", r.StatusCode, b)
	}
	if r, _ := mapGet(t, h, "POST", "/"+SkinPackagesPath); r.StatusCode != 405 {
		t.Errorf("POST: %d", r.StatusCode)
	}

	busy := fakeSkins{block: make(chan struct{})}
	hb := &HTTP{Log: logging.New(io.Discard), Skins: busy, Maps: fakeMaps{}}
	var held []net.Conn
	for i := 0; i < SkinDownloads; i++ {
		c, s := net.Pipe()
		go hb.ServeConn(s)
		c.Write([]byte("GET /" + SkinPackagePrefix + "kindra_kit HTTP/1.1\r\n\r\n"))
		if _, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	if r, b := mapGet(t, hb, "GET", "/"+SkinPackagePrefix+"kindra_kit"); r.StatusCode != 503 || !strings.Contains(b, "Busy handing out skins") {
		t.Errorf("the fifth: %d %q", r.StatusCode, b)
	}
	if r, _ := mapGet(t, hb, "GET", "/"+MapPackagePrefix+"ring"); r.StatusCode != 200 {
		t.Errorf("a map while the skins are busy: %d", r.StatusCode)
	}
	close(busy.block)
	for _, c := range held {
		io.Copy(io.Discard, c)
		c.Close()
	}

	none := &HTTP{Log: logging.New(io.Discard), Maps: fakeMaps{}}
	if r, _ := mapGet(t, none, "GET", "/"+SkinPackagesPath); r.StatusCode != 404 {
		t.Errorf("without Skins: %d", r.StatusCode)
	}
}
