package modedit

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"dawngate/server/internal/mapedit/textjson"
	"dawngate/server/internal/setup/modc"
)

// A draft is a mod's unsaved document, kept in <Data>\drafts\<id>.json until the mod is saved or the player throws it
// away. One whose mod is gone stays and is offered as a new mod.

const draftMax = 5 << 20 // a call's body and the names around it

// draft is a draft's file, and the opened mod's draft.
type draft struct {
	Title string          `json:"title"`
	Base  string          `json:"base"` // the SHA-256 of the mod.json it was begun on
	Saved time.Time       `json:"saved"`
	Doc   json.RawMessage `json:"doc"`
}

// draftInfo is a draft in the state's list.
type draftInfo struct {
	ID    string    `json:"id"`
	Title string    `json:"title"`
	Saved time.Time `json:"saved"`
}

func (s *Server) draftDir() string           { return filepath.Join(s.c.Data, "drafts") }
func (s *Server) draftFile(id string) string { return filepath.Join(s.draftDir(), id+".json") }

// readDraft is a mod's draft (nil: none that reads).
func (s *Server) readDraft(id string) *draft {
	file := s.draftFile(id)
	if st, err := os.Lstat(file); err != nil || !st.Mode().IsRegular() || st.Size() > draftMax {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	var d draft
	if json.Unmarshal(b, &d) != nil || len(d.Doc) == 0 {
		return nil
	}
	return &d
}

func (s *Server) removeDraft(id string) {
	if err := os.Remove(s.draftFile(id)); err != nil && !os.IsNotExist(err) {
		s.c.Logf("the mod editor: the draft of %s: %v", id, err)
	}
}

// draftsFrom begins a call that takes a mod's document away for a while (a save, a draft brought back): sent is for
// settleDraft, end ends it. Until then a draft that equals the file is kept too, since the file is about to change.
func (s *Server) draftsFrom(id string) (sent int, end func()) {
	s.files.Lock()
	defer s.files.Unlock()
	s.saving[id]++
	return s.sent[id], func() {
		s.files.Lock()
		defer s.files.Unlock()
		s.saving[id]--
	}
}

// settleDraft ends a mod's draft after text was written: the draft from before the call goes, and so does one equal to
// what was written (doc: as the page sent it). One that arrived meanwhile is newer work: it stays, begun on the new
// file. The caller holds s.files.
func (s *Server) settleDraft(id string, sent int, text, doc []byte) {
	if s.sent[id] == sent {
		s.removeDraft(id)
		return
	}
	d := s.readDraft(id)
	if d == nil {
		return
	}
	if sameJSON(d.Doc, text) || sameJSON(d.Doc, doc) {
		s.removeDraft(id)
		return
	}
	d.Base = sum(text)
	if err := s.writeDraft(id, *d); err != nil { // it stays with its old base: the page shows it as begun on another file
		s.c.Logf("the mod editor: the draft of %s: %v", id, err)
	}
}

func sameJSON(a, b []byte) bool {
	x, err := textjson.Parse(a)
	if err != nil {
		return false
	}
	y, err := textjson.Parse(b)
	return err == nil && textjson.Equal(x, y)
}

func (s *Server) writeDraft(id string, d draft) error {
	if err := os.MkdirAll(s.draftDir(), 0o755); err != nil {
		return err
	}
	tmp := s.draftFile(id) + ".tmp"
	if err := writeSynced(tmp, marshal(d)); err != nil {
		return err
	}
	return os.Rename(tmp, s.draftFile(id))
}

// drafts lists every draft, the newest first.
func (s *Server) drafts() []draftInfo {
	out := []draftInfo{}
	ents, _ := os.ReadDir(s.draftDir())
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || !validID(id) {
			continue
		}
		if d := s.readDraft(id); d != nil {
			out = append(out, draftInfo{id, d.Title, d.Saved})
		}
	}
	slices.SortStableFunc(out, func(a, b draftInfo) int { return b.Saved.Compare(a.Saved) })
	return out
}

// draftKept is POST /api/draft/{id}: whether there is a draft now (a document equal to the saved mod needs none).
type draftKept struct {
	Draft bool `json:"draft"`
}

func (s *Server) putDraft(r *http.Request) (any, error) {
	id, err := checkedID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	q, err := body[struct {
		Doc  json.RawMessage `json:"doc"`
		Base string          `json:"base"`
	}](r)
	if err != nil {
		return nil, err
	}
	doc, err := textjson.Parse(q.Doc)
	if err != nil || doc.Kind != 'o' {
		return nil, refuse(400, "request", "The editor's page sent something its backend doesn't understand.")
	}
	s.files.Lock()
	defer s.files.Unlock()
	if _, err := os.Lstat(filepath.Join(s.modDir(id), modc.FileName)); !errors.Is(err, fs.ErrNotExist) { // gone: the work is kept all the same
		if err := s.own(id); err != nil {
			return nil, err
		}
		if file, err := s.readMod(id); err == nil && s.saving[id] == 0 && sameJSON(file, q.Doc) {
			s.removeDraft(id)
			return draftKept{false}, nil
		}
	}
	s.sent[id]++
	d := draft{Title: id, Base: q.Base, Saved: time.Now().UTC().Truncate(time.Second), Doc: q.Doc}
	if t := doc.Member("title"); t != nil && t.Str != "" {
		d.Title = t.Str
	}
	if old := s.readDraft(id); old != nil && old.Base == d.Base {
		if sameJSON(old.Doc, q.Doc) {
			return draftKept{true}, nil
		}
	}
	return draftKept{true}, s.writeDraft(id, d)
}

func (s *Server) dropDraft(r *http.Request) (any, error) {
	id, err := checkedID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	s.files.Lock()
	defer s.files.Unlock()
	if err := os.Remove(s.draftFile(id)); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return draftKept{false}, nil
}

// there says whether the state lists a mod of this id: a folder with a mod.json.
func (s *Server) there(id string) bool {
	st, err := os.Lstat(s.modDir(id))
	return err == nil && st.IsDir() && isPlain(filepath.Join(s.modDir(id), modc.FileName))
}

// restoreDraft makes a new mod of the draft of a mod that is gone: under the same id, or under another when a folder
// without a mod.json has its place.
func (s *Server) restoreDraft(r *http.Request) (any, error) {
	id, err := checkedID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	sent, end := s.draftsFrom(id)
	defer end()
	noDraft := refuse(404, "gone", "There is no unsaved work of this mod any more.")
	d := s.readDraft(id)
	if d == nil {
		return nil, noDraft
	}
	if s.there(id) {
		return nil, refuse(409, "exists", "The mod of this unsaved work is there: open it to go on.")
	}
	// the document's own bytes in the layout of a new file
	text, err := textjson.Merge([]byte("{}\n"), d.Doc)
	if err == nil {
		text, err = textjson.SetMembers(text, map[string]string{"id": quoted(id)}, []string{"id"})
	}
	if err != nil {
		return nil, err
	}
	v, err := s.askVet(r, id, text)
	if err == nil {
		err = v.unreadable()
	}
	if err != nil {
		return nil, err
	}
	s.files.Lock()
	defer s.files.Unlock()
	if s.there(id) {
		return nil, refuse(409, "exists", "The mod of this unsaved work is there: open it to go on.")
	}
	if s.readDraft(id) == nil { // brought back or thrown away by another call
		return nil, noDraft
	}
	as := id
	if exists(s.modDir(id)) {
		as = newID(d.Title, s.taken())
		if v.text, err = textjson.SetMembers(v.text, map[string]string{"id": quoted(as)}, []string{"id"}); err != nil {
			return nil, err
		}
	}
	if err := s.add(as, func(dir string) error { return writeSynced(filepath.Join(dir, modc.FileName), v.text) }); err != nil {
		return nil, err
	}
	if as == id {
		s.settleDraft(id, sent, v.text, d.Doc)
	} else if s.sent[id] == sent { // a newer one stays offered
		s.removeDraft(id)
	}
	return made{ID: as}, nil
}
