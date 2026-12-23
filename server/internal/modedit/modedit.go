// Package modedit is the mod editor's backend: the page's calls under /api/ and its pictures under /art/. It lists,
// opens, checks, saves, copies and deletes mods (a folder with a mod.json, format 1) in the mods folder beside the
// program, keeps drafts of unsaved work, and never changes a mod that came from a server (moddist.Delivered).
//
// What a mod may say is the compiler's business alone, reached as one child process, `modc serve` (Config.Exe with
// Config.Args: Start-Client.exe --modc in a release); compiler.go has its life. A check works on a copy of the mod in
// a scratch folder (scratch.go), so an unsaved document never touches the mods folder. A save keeps the bytes and the
// layout of everything that didn't change (mapedit/textjson).
//
// The program that serves the page makes the guard: this package gets only requests of the page itself (/api/ with its
// token, /art/ without, since an <img> can't send one). Close ends the compiler and removes the scratch folder.
package modedit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"dawngate/server/internal/version"
)

// API is the version of the page's calls (editor.json's "api"; the launcher compares it): it goes up when a call, a
// member or an error code changes incompatibly.
const API = 1

// bodyMax bounds a call's body (a mod.json holds at most 1 MB).
const bodyMax = 4 << 20

// Config is where the backend finds its inputs and keeps its own files.
type Config struct {
	Exe     string   // the compiler's program (Start-Client.exe itself in a release)
	Args    []string // the arguments before modc's own (["--modc"])
	Mods    string   // the mods folder beside the program; made when the first mod is
	Copy    string   // the player's game copy (the folder that holds game\Data); only read
	Data    string   // the backend's own folder (Dawngate-Data\mod-editor): drafts, deleted mods, pictures, scratch
	Art     string   // the launcher's pictures (Dawngate-Data\launcher\art) for the backdrop ("": none)
	Pages   string   // the page's folder, which holds templates\ ("": no starting points)
	Version string   // the page's version (editor.json)
	Test    Game     // what plays a Test (test.go); nil: Test is off
	Logf    func(string, ...any)
}

// Server is the backend of one opened editor.
type Server struct {
	c       Config
	mux     *http.ServeMux
	comp    *compiler
	scratch *scratch
	stage   string // <mods>\.mod-editor\<pid>: new mods and saves before their rename, on the mods folder's own volume
	art     art
	labels  labels

	files  sync.Mutex     // held while a mod's folder, a draft or a deleted mod is changed
	sent   map[string]int // how many drafts of a mod have come (settleDraft)
	saving map[string]int // the calls that have a mod's document under way (draftsFrom)
	stop   sync.Once
}

// apiError is a refusal: the HTTP status, a code for the page and a sentence for the player.
type apiError struct {
	status int
	code   string
	msg    string
}

func (e *apiError) Error() string { return e.msg }

func refuse(status int, code, format string, a ...any) error {
	return &apiError{status, code, fmt.Sprintf(format, a...)}
}

// New starts the backend: the compiler starts in the background, so the first state is answered at once.
func New(c Config) *Server {
	if c.Logf == nil {
		c.Logf = func(string, ...any) {}
	}
	s := &Server{c: c, mux: http.NewServeMux(), scratch: &scratch{dir: ownDir(filepath.Join(c.Data, "work"))},
		stage: ownDir(filepath.Join(c.Mods, stageDir)), sent: map[string]int{}, saving: map[string]int{}}
	os.Remove(filepath.Join(c.Mods, stageDir)) // left empty by a program that was ended
	s.finishMoves()
	s.comp = newCompiler(c.Exe, c.Args, c.Copy, c.Logf)
	s.comp.up = s.makeArt
	s.comp.start()
	for route, call := range map[string]func(*http.Request) (any, error){
		"GET /api/state":               s.state,
		"GET /api/catalog":             s.catalog,
		"GET /api/mod/{id}":            s.open,
		"GET /api/folder/{id}":         s.folder,
		"POST /api/check/{id}":         s.check,
		"POST /api/save/{id}":          s.save,
		"POST /api/new":                s.newMod,
		"POST /api/copy/{id}":          s.copyMod,
		"POST /api/delete/{id}":        s.deleteMod,
		"POST /api/undelete":           s.undelete,
		"POST /api/draft/{id}":         s.putDraft,
		"POST /api/draft/{id}/drop":    s.dropDraft,
		"POST /api/draft/{id}/restore": s.restoreDraft,
		"POST /api/test/{id}":          s.startTest,
		"GET /api/test":                s.testStatus,
		"POST /api/test-stop":          s.stopTest,
		"POST /api/zip/{id}":           s.zipMod,
		"POST /api/zip-show/{id}":      s.showZip,
	} {
		s.mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			v, err := call(r)
			s.answer(w, r, v, err)
		})
	}
	s.mux.HandleFunc("GET /art/", s.serveArt)
	return s
}

// Close ends the compiler's processes and removes the scratch folder.
func (s *Server) Close() error {
	var err error
	s.stop.Do(func() {
		s.comp.close()
		s.art.close()
		s.files.Lock()
		defer s.files.Unlock()
		err = errors.Join(os.RemoveAll(s.scratch.dir), os.RemoveAll(s.stage))
		os.Remove(filepath.Dir(s.scratch.dir))
		os.Remove(filepath.Dir(s.stage))
	})
	return err
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, bodyMax)
	s.mux.ServeHTTP(w, r)
}

func (s *Server) answer(w http.ResponseWriter, r *http.Request, v any, err error) {
	status := http.StatusOK
	if err != nil {
		if r.Context().Err() != nil {
			return // the page is gone
		}
		var a *apiError
		if !errors.As(err, &a) {
			s.c.Logf("the mod editor: %s %s: %v", r.Method, r.URL.Path, err)
			a = &apiError{500, "failed", fileSentence(err)}
		}
		m := map[string]any{"ok": false, "code": a.code, "error": a.msg}
		var bad *mistake
		if errors.As(err, &bad) {
			m["finding"] = bad.finding
		}
		status, v = a.status, m
	}
	b, ok := v.(json.RawMessage)
	if !ok {
		if b, err = json.Marshal(v); err != nil {
			s.c.Logf("the mod editor: %s: %v", r.URL.Path, err)
			status, b = 500, []byte(`{"ok":false,"code":"failed","error":"Something went wrong in the mod editor. Try it again."}`)
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	w.Write(b)
}

// fileSentence says a file system's error to a player; the log has the error itself.
func fileSentence(err error) string {
	switch {
	case errors.Is(err, os.ErrPermission), isInUse(err):
		return "Windows didn't allow it: a file of the mod is open in another program or write-protected. Close that " +
			"program and try it again."
	case errors.Is(err, os.ErrNotExist):
		return "The mod's folder or a file in it is gone. Go back to your mods and look again."
	}
	return "The mod's files couldn't be read or written. Look at the free space on the disk and try it again."
}

// body reads a call's JSON.
func body[T any](r *http.Request) (v T, err error) {
	b, err := io.ReadAll(r.Body)
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	if err != nil {
		var big *http.MaxBytesError
		if errors.As(err, &big) {
			return v, refuse(413, "large", "This mod is too large to save: a mod.json holds at most 1 MB.")
		}
		return v, refuse(400, "request", "The editor's page sent something its backend doesn't understand.")
	}
	return v, nil
}

// pageState is GET /api/state.
type pageState struct {
	API       int           `json:"api"`
	Version   string        `json:"version"` // the page's
	Release   string        `json:"release"` // this program's
	Compiler  compilerState `json:"compiler"`
	Mods      []modInfo     `json:"mods"`
	Drafts    []draftInfo   `json:"drafts"` // of mods that are gone
	Templates []template    `json:"templates"`
	Art       artState      `json:"art"`
	Test      testState     `json:"test"`
}

type compilerState struct {
	State   string `json:"state"` // starting, ready, off
	Message string `json:"message,omitempty"`
}

func (s *Server) state(*http.Request) (any, error) {
	st := pageState{API: API, Version: s.c.Version, Release: version.String(), Templates: s.templates(), Art: s.artState(),
		Test: s.testState()}
	st.Compiler.State, st.Compiler.Message = s.comp.state()
	drafts := s.drafts()
	st.Mods = s.mods(drafts)
	st.Drafts = []draftInfo{}
	have := map[string]bool{}
	for _, m := range st.Mods {
		have[m.ID] = true
	}
	for _, d := range drafts {
		if !have[d.ID] {
			st.Drafts = append(st.Drafts, d)
		}
	}
	return st, nil
}

func (s *Server) catalog(r *http.Request) (any, error) {
	if b := s.comp.knownCatalog(); b != nil { // a running check holds it up for nothing
		return b, nil
	}
	v, err := s.comp.run(r.Context(), "", true, func(p *process) (any, error) {
		return s.comp.readCatalog(p)
	})
	if err != nil {
		return nil, s.comp.failed(err)
	}
	return v, nil
}
