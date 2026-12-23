package modedit

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/version"
)

// The pictures: the catalog's portraits and icons, made once for each copy and release by `modc catalog --art` (a
// second, short process, after serve is ready, so it holds up no check), and the launcher's backdrop when it has one.
// They come from the player's own copy and are never shipped.

const (
	artStamp    = "art.json"
	artFileMax  = 8 << 20
	artBackdrop = "backdrop.jpg" // /art/backdrop.jpg
)

type art struct {
	mu      sync.Mutex
	making  chan struct{} // nil: nothing is being made; closed when it has ended
	stop    chan struct{}
	stopped bool
	ready   bool
}

// artState is the state's art.
type artState struct {
	Ready    bool `json:"ready"`    // /art/<key>.png for the catalog's portrait and icon keys
	Backdrop bool `json:"backdrop"` // /art/backdrop.jpg
}

func (s *Server) artDir() string { return filepath.Join(s.c.Data, "art") }

// makeArt makes the pictures current for the copy, in the background.
func (s *Server) makeArt() {
	stamp, err := gamecontent.LauncherArtStamp(s.c.Copy)
	if err != nil {
		return
	}
	stamp = version.String() + " " + stamp
	file := filepath.Join(s.artDir(), artStamp)
	var have struct {
		Stamp string `json:"stamp"`
	}
	b, _ := os.ReadFile(file)
	json.Unmarshal(b, &have)
	a := &s.art
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ready = have.Stamp == stamp; a.ready || a.stopped || a.making != nil {
		return
	}
	making, stop := make(chan struct{}), make(chan struct{})
	a.making, a.stop = making, stop
	go func() {
		err := s.runArt(stop)
		if err == nil {
			b, _ := json.Marshal(map[string]string{"stamp": stamp})
			err = os.WriteFile(file, b, 0o644)
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if err != nil && !a.stopped {
			s.c.Logf("the mod editor's pictures: %v", err)
		}
		a.ready, a.making = err == nil, nil
		close(making)
	}()
}

func (s *Server) runArt(stop chan struct{}) error {
	if err := os.MkdirAll(s.artDir(), 0o755); err != nil {
		return err
	}
	cmd := exec.Command(s.c.Exe, append(append([]string{}, s.c.Args...), "catalog", "--json", "--art", s.artDir(), "--copy", s.c.Copy)...)
	hideWindow(cmd)
	var out, errs tail
	cmd.Stdout, cmd.Stderr = &out, &errs
	t0 := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			s.c.Logf("the mod editor's pictures: %s", errs.String())
			return err
		}
		s.c.Logf("the mod editor's pictures are made in %v: %s", time.Since(t0).Round(time.Millisecond),
			strings.Join(strings.Fields(out.String()), " "))
		return nil
	case <-stop:
		cmd.Process.Kill()
		return <-done
	}
}

// close ends the making of pictures.
func (a *art) close() {
	a.mu.Lock()
	a.stopped = true
	making := a.making
	if making != nil {
		close(a.stop)
	}
	a.mu.Unlock()
	if making != nil {
		<-making
	}
}

func (s *Server) artState() artState {
	s.art.mu.Lock()
	defer s.art.mu.Unlock()
	return artState{Ready: s.art.ready, Backdrop: s.backdrop() != ""}
}

// backdrop is the launcher's backdrop ("": it has none).
func (s *Server) backdrop() string {
	if s.c.Art == "" {
		return ""
	}
	if a := gamecontent.ReadLauncherArt(s.c.Art); a == nil || !a.Backdrop {
		return ""
	}
	return filepath.Join(s.c.Art, gamecontent.LauncherBackdrop)
}

// serveArt answers GET /art/...: the page's guard has let the request in, without a token (the pictures are the
// player's own game's, nothing private).
func (s *Server) serveArt(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/art/")
	s.art.mu.Lock()
	ready := s.art.ready
	s.art.mu.Unlock()
	var b []byte
	typ := "image/png"
	switch {
	case rest == artBackdrop:
		if f := s.backdrop(); f != "" {
			b, typ = readPicture(filepath.Dir(f), filepath.Base(f)), "image/jpeg"
		}
	case ready && fs.ValidPath(rest) && !strings.ContainsAny(rest, `\:`) && strings.HasSuffix(rest, ".png"):
		b = readPicture(s.artDir(), rest)
	}
	if b == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// readPicture reads a file below dir, never outside it (nil: none).
func readPicture(dir, rel string) []byte {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	f, err := root.Open(filepath.FromSlash(rel))
	if err != nil {
		return nil
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > artFileMax {
		return nil
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return nil
	}
	return b
}
