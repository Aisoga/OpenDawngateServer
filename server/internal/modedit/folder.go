package modedit

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"net/http"
	"os"
	"path/filepath"

	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/modc"
)

// mapInfo is a map a mod's "maps" can name.
type mapInfo struct {
	Tag     string `json:"tag"`  // what the page writes
	Name    string `json:"name"` // the map's other name in a mod.json
	Display string `json:"display"`
}

// folderInfo is GET /api/folder/{id}: what stands beside a mod's mod.json, and the maps it can be played on.
type folderInfo struct {
	Maps []mapInfo `json:"maps"`           // the game's two, then the packages of the maps folder beside the mods folder
	Own  []mapInfo `json:"own"`            // the mod's own maps
	Card string    `json:"card,omitempty"` // its picture (card.png) as a data URL; none when the format refuses it
}

func (s *Server) folder(r *http.Request) (any, error) {
	id, _, err := s.mod(r)
	if err != nil {
		return nil, err
	}
	dir := s.modDir(id)
	if _, err := listFolder(dir); err != nil { // nothing is read through a link
		return nil, err
	}
	f := folderInfo{Maps: []mapInfo{{"sm", "SM_Map_v5", "The Dawngate"}, {"mm", "MM_Map_v3", "Anshavar Pass"}},
		Own: mapsIn(filepath.Join(dir, modc.MapsDir)), Card: card(filepath.Join(dir, modc.CardName))}
	// the launcher has both folders beside its program (launcher.MapsDir, ModsDir)
	f.Maps = append(f.Maps, mapsIn(filepath.Join(filepath.Dir(filepath.Clean(s.c.Mods)), mapc.FolderName))...)
	return f, nil
}

// mapsIn lists the map packages of a folder, without the ones the server would leave out.
func mapsIn(dir string) []mapInfo {
	out := []mapInfo{}
	pkgs, _ := mapc.ReadFolder(dir)
	for _, p := range pkgs {
		m := mapInfo{p.Map.Tag, p.Map.Name, p.Map.Display}
		if m.Display == "" {
			m.Display = m.Name
		}
		out = append(out, m)
	}
	return out
}

// card reads a mod's picture: a plain file that is a PNG within the format's limits (rule mod.card), else "".
func card(p string) string {
	st, err := os.Lstat(p)
	if err != nil || !st.Mode().IsRegular() || st.Size() > modc.MaxCardBytes {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) > modc.MaxCardBytes {
		return ""
	}
	c, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || min(c.Width, c.Height) < modc.MinCardSide || max(c.Width, c.Height) > modc.MaxCardSide {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}
