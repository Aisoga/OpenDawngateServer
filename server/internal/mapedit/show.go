package mapedit

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// Show a folder: the ground's export and Build write into folders the player then wants to open.
//
//	POST /api/show/{pkg} {"what": "ground"}  the folder with this map's exported ground
//	                     {"what": "build"}   Build's output folder, which holds this map's archive beside the others'
//
// 404 when the export or Build wrote none for this map.

func (s *Server) routesShow() { s.handle("POST /api/show/{pkg}", s.show) }

func (s *Server) show(w http.ResponseWriter, r *http.Request) {
	pkg, dir := s.pkgDir(w, r)
	if pkg == "" {
		return
	}
	var q struct{ What string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&q); err != nil {
		fail(w, http.StatusBadRequest, "%v", err)
		return
	}
	var folder, made, none string
	switch q.What {
	case "ground":
		folder, none = s.exportDir(pkg), "This map's ground wasn't exported yet. Export it first."
		made = folder
	case "build":
		name, _ := mapNamesOf(dir)
		folder, none = s.c.Out, "This map wasn't built yet. Build it first."
		made = filepath.Join(folder, "zz_"+name+".snap") // mapc's archive (mapc.File)
	default:
		fail(w, http.StatusBadRequest, "what %q: ground or build", q.What)
		return
	}
	if _, err := os.Stat(made); err != nil {
		fail(w, http.StatusNotFound, "%s", none)
		return
	}
	if err := s.c.Show(folder); err != nil {
		fail(w, http.StatusInternalServerError, "The folder %s didn't open: %v.", folder, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"ok": true})
}
