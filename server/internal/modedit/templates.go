package modedit

import (
	"encoding/json"
	"os"
	"path/filepath"

	"dawngate/server/internal/setup/modc"
)

// The starting points of a new mod: the page's templates\templates.json lists them in order, each with the one line
// the page shows and its mod, templates\<id>\mod.json.

// fromEmpty is the starting point without a mod of its own (emptyMod).
const fromEmpty = "empty"

// template is one starting point.
type template struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Line  string `json:"line"`
}

func (s *Server) templates() []template {
	out := []template{}
	if s.c.Pages == "" {
		return out
	}
	b, err := os.ReadFile(filepath.Join(s.c.Pages, "templates", "templates.json"))
	if err != nil {
		return out
	}
	var list []template
	if err := json.Unmarshal(b, &list); err != nil {
		s.c.Logf("the mod editor's templates.json: %v", err)
		return out
	}
	for _, t := range list {
		if t.ID == fromEmpty || (validID(t.ID) && isPlain(s.templateFile(t.ID))) {
			out = append(out, t)
		}
	}
	return out
}

func (s *Server) templateFile(id string) string {
	return filepath.Join(s.c.Pages, "templates", id, modc.FileName)
}

func (s *Server) templateText(id string) ([]byte, error) {
	for _, t := range s.templates() {
		if t.ID != id {
			continue
		}
		b, err := readModFile(s.templateFile(id))
		if err != nil {
			return nil, err
		}
		if p := readProblem(b); p != "" {
			return nil, refuse(422, "unreadable", "This starting point can't be read. %s", p)
		}
		return b, nil
	}
	return nil, refuse(404, "gone", "This starting point isn't there.")
}
