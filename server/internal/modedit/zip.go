package modedit

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// Upload packs a mod into <Data>\to-send\<id>.zip: one folder <id>\ with the files that a server gives to its players
// (moddist.CheckName), which is unpacked into the server's mods folder. Nothing is sent.

// showFile opens Explorer with a file selected; a test replaces it.
var showFile = explorer

// zipped is POST /api/zip/{id}.
type zipped struct {
	File string   `json:"file"`           // the zip's name
	Left []string `json:"left,omitempty"` // the files of the folder that a mod can't hold, so they aren't in it
}

func (s *Server) zipPath(id string) string { return filepath.Join(s.c.Data, "to-send", id+".zip") }

// zipMod packs the mod as it is on the disk (the page saves first), when nothing in it has to be fixed.
func (s *Server) zipMod(r *http.Request) (any, error) {
	q, err := body[struct {
		Base string `json:"base"` // the saved mod's sha256: another file on the disk is refused ("": not asked)
	}](r)
	if err != nil {
		return nil, err
	}
	id, file, err := s.mod(r)
	if err != nil {
		return nil, err
	}
	if err := s.own(id); err != nil {
		return nil, err
	}
	if q.Base != "" && q.Base != sum(file) {
		return nil, changedOnDisk()
	}
	if p := readProblem(file); p != "" {
		return nil, refuse(422, "unreadable", "This mod can't be uploaded. %s", p)
	}
	v, err := s.comp.run(r.Context(), "", true, func(p *process) (any, error) { return s.playable(p, id, file) })
	if err != nil {
		return nil, s.comp.failed(err)
	}
	t := v.(playable)
	if t.finding != nil {
		return nil, &mistake{refuse(422, "errors", "One thing has to be fixed before you can upload this."), t.finding}
	}
	s.files.Lock()
	defer s.files.Unlock()
	if now, err := s.readMod(id); err != nil {
		return nil, err
	} else if sum(now) != sum(file) {
		return nil, changedOnDisk()
	}
	list, err := listFolder(s.modDir(id))
	if err != nil {
		return nil, err
	}
	if len(list) > modc.MaxPackageFiles {
		return nil, errTooBig
	}
	z := zipped{File: id + ".zip"}
	p := &moddist.Package{ID: id, Files: []pkgdist.Source{pkgdist.BytesSource(modc.FileName, t.text)}}
	for _, f := range list {
		if f.dir {
			continue
		}
		if moddist.CheckName(f.rel) != nil {
			if s.mapNames(id, f.rel) {
				return nil, refuse(422, "name", "The map needs the picture %s, but a server can't send it under this name: "+
					"use only the letters a to z, digits, - and _, and change the name in the map too.", f.rel)
			}
			z.Left = append(z.Left, f.rel)
			continue
		}
		p.Files = append(p.Files, pkgdist.FileSource(s.modDir(id), f.rel, f.size))
	}
	if err := p.Check(moddist.DefaultLimits()); err != nil {
		return nil, refuse(422, "limit", "This mod is too large for a server: %v.", err)
	}
	return z, writeZip(s.zipPath(id), p)
}

// mapNames says whether one of the mod's own maps names a picture in its map.json.
func (s *Server) mapNames(id, rel string) bool {
	parts := strings.SplitN(rel, "/", 3)
	if len(parts) < 3 || !strings.EqualFold(filepath.Ext(rel), ".png") {
		return false
	}
	b, err := os.ReadFile(filepath.Join(s.modDir(id), parts[0], parts[1], mapc.FileName))
	return err != nil || bytes.Contains(b, []byte(`"`+parts[2]+`"`))
}

// writeZip writes the package under a name of its own first, so a zip that is there stays until the new one is whole.
func writeZip(file string, p *moddist.Package) (err error) {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(file), ".zip-*")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	w, now := zip.NewWriter(f), time.Now()
	for _, src := range p.Files {
		if err = addFile(w, p.ID+"/"+src.Name, src, now); err != nil {
			break
		}
	}
	if err == nil {
		err = w.Close()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), file)
	}
	return err
}

func addFile(w *zip.Writer, name string, src pkgdist.Source, now time.Time) error {
	in, err := src.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return err
}

// showZip is POST /api/zip-show/{id}: Explorer with the mod's zip selected.
func (s *Server) showZip(r *http.Request) (any, error) {
	id, err := checkedID(r.PathValue("id"))
	if err != nil {
		return nil, err
	}
	file, err := filepath.Abs(s.zipPath(id))
	if err != nil {
		return nil, err
	}
	if st, err := os.Lstat(file); errors.Is(err, fs.ErrNotExist) || err == nil && !st.Mode().IsRegular() {
		return nil, refuse(404, "gone", "The zip isn't there any more. Press Upload again.")
	} else if err != nil {
		return nil, err
	}
	if err := showFile(file); err != nil {
		s.c.Logf("the mod editor: Explorer for %s: %v", file, err)
		return nil, refuse(500, "failed", "Explorer couldn't be opened. The zip is in the folder %s.", strings.TrimSuffix(filepath.Dir(file), `\`))
	}
	return map[string]any{"shown": id + ".zip"}, nil
}
