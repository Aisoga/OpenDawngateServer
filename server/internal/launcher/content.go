package launcher

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/skinset"
)

// The launcher's content per server (M38): which of a server's maps and custom skins the player allows into the game,
// kept per server address in Dawngate-Data\servers\<address>\launcher.json beside the server's gateway.pin, and the
// setup's selection made from it at Play (PlayerContentSetup): the player copy then holds only that server's switched-on
// maps and skins (setup.Setup.MapSet, skinset.ForPlayerChoice), and the session hello says the launcher chose
// (Front.ContentChosen, the hello's flagContentChosen), so the server's login notice stays quiet and its map refusal
// names the launcher.

// LauncherFile is a server's choices in its folder under Dawngate-Data\servers.
const LauncherFile = "launcher.json"

// launcherFormat is launcher.json's format number.
const launcherFormat = 1

// ContentChoice is a server's launcher.json: a switch per map (map.json's name), per custom skin (its package name)
// and per mod (its id; MOD6), whether an item without a switch is on (NewItems: the player's default for what the
// server adds later), and the login name last used there.
type ContentChoice struct {
	Maps     map[string]bool
	Skins    map[string]bool
	Mods     map[string]bool
	NewItems bool
	Login    string
}

// DefaultContentChoice is the choice of a server without launcher.json: everything on [the user's default to
// confirm: a trusted server's items start switched on, as without the launcher].
func DefaultContentChoice() ContentChoice { return ContentChoice{NewItems: true} }

// MapOn says whether the map name is switched on (no switch: NewItems). Names match in any case.
func (c ContentChoice) MapOn(name string) bool { return c.on(c.Maps, name) }

// SkinOn says whether the custom skin name is switched on (no switch: NewItems).
func (c ContentChoice) SkinOn(name string) bool { return c.on(c.Skins, name) }

// ModOn says whether the mod id is switched on (no switch: NewItems).
func (c ContentChoice) ModOn(id string) bool { return c.on(c.Mods, id) }

func (c ContentChoice) on(m map[string]bool, name string) bool {
	if v, ok := m[name]; ok {
		return v
	}
	for k, v := range m {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return c.NewItems
}

// contentJSON is launcher.json's form.
type contentJSON struct {
	Format   int             `json:"format"`
	Maps     map[string]bool `json:"maps"`
	Skins    map[string]bool `json:"skins"`
	Mods     map[string]bool `json:"mods,omitempty"` // MOD6; a file of an earlier release has none
	NewItems *bool           `json:"new_items,omitempty"`
	Login    string          `json:"login,omitempty"`
}

// serverFolderRE is a server address that can name its folder under servers\ (a host name or an IPv4 address; no
// path separators, no drive, no "..").
var serverFolderRE = regexp.MustCompile(`\A[A-Za-z0-9][A-Za-z0-9._-]{0,252}\z`)

// LauncherChoicePath is a server's launcher.json (server: its address, as for TrustedGateway).
func LauncherChoicePath(l setup.Layout, server string) (string, error) {
	if !serverFolderRE.MatchString(server) || strings.Contains(server, "..") {
		return "", fmt.Errorf("%q can't name a server's folder", server)
	}
	return filepath.Join(l.Root, "servers", server, LauncherFile), nil
}

// LoadContentChoice reads a server's launcher.json: DefaultContentChoice without one; a file that doesn't read (not
// JSON, another format, an unknown key, a name that is no map or skin name) is the error, which names the file.
func LoadContentChoice(l setup.Layout, server string) (ContentChoice, error) {
	path, err := LauncherChoicePath(l, server)
	if err != nil {
		return ContentChoice{}, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultContentChoice(), nil
	}
	if err != nil {
		return ContentChoice{}, err
	}
	c, err := parseContentChoice(raw)
	if err != nil {
		return ContentChoice{}, fmt.Errorf("%s: %v (fix or delete the file: its switches then start on)", path, err)
	}
	return c, nil
}

// launcherNameRE is a switch's name: a map name (mapc: A-Z, a-z, 0-9, _), a skin package name or a mod id (a-z, 0-9,
// _).
var launcherNameRE = regexp.MustCompile(`\A[A-Za-z0-9_]{1,64}\z`)

func parseContentChoice(raw []byte) (ContentChoice, error) {
	if len(raw) > 256<<10 {
		return ContentChoice{}, errors.New("larger than 256 KB")
	}
	var f contentJSON
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return ContentChoice{}, err
	}
	if dec.More() {
		return ContentChoice{}, errors.New("more than one JSON value")
	}
	if f.Format != launcherFormat {
		return ContentChoice{}, fmt.Errorf("format %d (this Start-Client reads format %d)", f.Format, launcherFormat)
	}
	for what, m := range map[string]map[string]bool{"maps": f.Maps, "skins": f.Skins, "mods": f.Mods} {
		for k := range m {
			if !launcherNameRE.MatchString(k) {
				return ContentChoice{}, fmt.Errorf("%s: %q is no name", what, k)
			}
		}
	}
	if strings.ContainsAny(f.Login, "\r\n\x00") || len(f.Login) > 256 {
		return ContentChoice{}, errors.New("login: not a login name")
	}
	c := ContentChoice{Maps: f.Maps, Skins: f.Skins, Mods: f.Mods, NewItems: true, Login: f.Login}
	if f.NewItems != nil {
		c.NewItems = *f.NewItems
	}
	return c, nil
}

// SaveContentChoice writes a server's launcher.json whole, through launcher.json.tmp renamed over it.
func SaveContentChoice(l setup.Layout, server string, c ContentChoice) error {
	path, err := LauncherChoicePath(l, server)
	if err != nil {
		return err
	}
	for _, m := range []map[string]bool{c.Maps, c.Skins, c.Mods} {
		for k := range m {
			if !launcherNameRE.MatchString(k) {
				return fmt.Errorf("%q is no map, skin or mod name", k)
			}
		}
	}
	nonNil := func(m map[string]bool) map[string]bool {
		if m == nil {
			return map[string]bool{}
		}
		return m
	}
	ni := c.NewItems
	var ms map[string]bool
	if len(c.Mods) > 0 {
		ms = c.Mods
	}
	raw, err := json.MarshalIndent(contentJSON{Format: launcherFormat, Maps: nonNil(c.Maps), Skins: nonNil(c.Skins),
		Mods: ms, NewItems: &ni, Login: c.Login}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ContentSetup is the player copy's setup of maps, skins and mods for one server chosen in the launcher.
type ContentSetup struct {
	SkinsDir string
	SkinSet  *skinset.Selection
	MapSet   *setup.MapSelection
	// ModsDir and ModSet are the mods folder and the mods switched on (MOD6: PlayerModChoice; nil: the copy's setup keeps
	// its own choice of mods)
	ModsDir string
	ModSet  *setup.ModSelection
}

// PlayerContentSetup makes the setup's selection for the launcher's server (server: its name for the lines, as the
// delivery names it in last_server.txt): skins = the server's skin list (srvSkins: its skinpkgs.txt names and
// versions, in order) less the switched-off ones, then the player's own packages (skinset.ForPlayerChoice; downloads
// false: skin_download = off, the own packages only); maps = the server's offered maps (offered: their names; This
// PC: the maps folder's packages) that are switched on. With downloads on and a server that offers skins it first
// writes the skins folder's last_server.txt for that server, as the login's delivery does, so a start without the
// launcher afterwards builds the same server's skins.
func PlayerContentSetup(exeDir string, srvSkins skinset.Set, offered []string, c ContentChoice, downloads bool) (ContentSetup, error) {
	dir := SkinsDir(exeDir)
	if downloads && len(srvSkins.Skins) > 0 {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return ContentSetup{}, fmt.Errorf("the skins folder %s: %v", dir, err)
		}
		if err := skinset.WriteServer(dir, srvSkins); err != nil {
			return ContentSetup{}, fmt.Errorf("the skins folder's record of %s: %v", srvSkins.Server, err)
		}
	}
	sel, err := skinset.ForPlayerChoice(dir, srvSkins, func(n string) bool { return !c.SkinOn(n) }, downloads)
	if err != nil {
		return ContentSetup{}, fmt.Errorf("the skins folder %s: %v", dir, err)
	}
	maps := &setup.MapSelection{Server: srvSkins.Server, Names: []string{}}
	for _, m := range offered {
		if c.MapOn(m) {
			maps.Names = append(maps.Names, m)
		}
	}
	return ContentSetup{SkinsDir: dir, SkinSet: &sel, MapSet: maps}, nil
}

// Apply gives a player copy's setup the launcher's content (Skins, SkinSet, MapSet, and with a ModSet Mods and ModSet).
func (cs ContentSetup) Apply(s *setup.Setup) {
	setupSkins(s, cs.SkinsDir, cs.SkinSet)
	s.MapSet = cs.MapSet
	if cs.ModSet != nil {
		s.Mods, s.ModSet = cs.ModsDir, cs.ModSet
	}
}

// PlayerModChoice is the launcher's mods for a server (R3, R4): its list's mods (srv: their ids and versions, the
// server's name as the delivery names it) that are switched on and delivered from it in its version, then the
// player's own mods (no marker) that are switched on (the setup keeps modc's limit of a copy's mods). A switched-off
// mod is left out, and the setup takes it out of the copy at this build. Delivered mods of other servers are left out.
func PlayerModChoice(exeDir string, srv moddist.LastServer, c ContentChoice) *setup.ModSelection {
	dir := ModsDir(exeDir)
	sel := &setup.ModSelection{IDs: []string{}}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		id := e.Name()
		if !e.IsDir() || strings.HasPrefix(id, ".") || !moddist.ValidID(id) || !c.ModOn(id) {
			continue
		}
		m, delivered := moddist.Delivered(dir, id)
		if !delivered || (m.Server == srv.Server && lastVersion(srv, id) == m.Version) {
			sel.IDs = append(sel.IDs, id)
		}
	}
	return sel
}
