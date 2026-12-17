package skinset

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Left is a package (or a name) left out of a set before the build, and why.
type Left struct {
	Name string
	Why  string
}

// Selection is the set a setup builds into a copy: the package folders in the five-skin cap's order, the versions some
// of them must build to (a delivered skin: the server's), the packages and names left out before the build, and for a
// player copy the server whose delivered skins are in it.
type Selection struct {
	Dir    string            // the skins folder
	Dirs   []string          // the packages to check and build, in the cap's order
	Want   map[string]string // name → the version its build must give (else it is left out)
	Left   []Left            // left out before the build (the setup's SKIPPED lines)
	Server string            // ForPlayer: the server of last_server.txt whose skins are in the set ("": none)
}

// packages are the skins folder's package folders by name (sub-folders not starting with a dot) and whether each is
// delivered (with its marker); a missing folder is none.
type pkg struct {
	name, dir string
	delivered bool
	marker    Marker
	markerErr error
}

func packages(dir string) ([]pkg, error) {
	ents, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []pkg
	for _, e := range ents {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := pkg{name: e.Name(), dir: filepath.Join(dir, e.Name())}
		p.marker, p.delivered, p.markerErr = Delivered(p.dir)
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out, nil
}

// ForServer is Start-Server's set from its skins folder (dir) and Start-Server.ini's custom_skins (names: nil for on,
// every package by name; else these packages in this order, the order of the five-skin cap). A package the delivery
// put there (delivered.txt: a player's Start-Client on the same folder) is not the operator's and is left out; a name
// without a package and a package the list doesn't name are left out with their reasons.
func ForServer(dir string, names []string) (Selection, error) {
	sel := Selection{Dir: dir}
	all, err := packages(dir)
	if err != nil {
		return sel, err
	}
	byName := map[string]pkg{}
	for _, p := range all {
		byName[strings.ToLower(p.name)] = p
	}
	take := func(p pkg) {
		if p.delivered {
			sel.Left = append(sel.Left, Left{p.name, "a delivered package (" + MarkerFile + "): a server offers only its " +
				"operator's own packages; delete " + filepath.Join(p.dir, MarkerFile) + " to make it yours"})
			return
		}
		sel.Dirs = append(sel.Dirs, p.dir)
	}
	if names == nil {
		for _, p := range all {
			take(p)
		}
		return sel, nil
	}
	named := map[string]bool{}
	for _, n := range names {
		named[strings.ToLower(n)] = true
		p, ok := byName[strings.ToLower(n)]
		if !ok {
			sel.Left = append(sel.Left, Left{n, "custom_skins names it, but " + dir + " has no such package"})
			continue
		}
		take(p)
	}
	for _, p := range all {
		if !named[strings.ToLower(p.name)] {
			sel.Left = append(sel.Left, Left{p.name, "not named in custom_skins"})
		}
	}
	return sel, nil
}

// ForPlayer is Start-Client's set for the player copy from its skins folder (dir): the skins of the server last
// logged in to that offers skins (last_server.txt, in its order; each a package of the folder, a delivered one with
// the server's version as the version its build must give), then the player's own packages (no delivered.txt) by
// name. A delivered package that server doesn't offer is left out (it belongs to another server's set: it comes back
// when that server is the last one again); without last_server.txt every delivered package is. A server that offers
// none never writes the record, so the copy keeps the last set.
func ForPlayer(dir string) (Selection, error) { return forPlayer(dir, true) }

// ForPlayerOwn is ForPlayer for a player who turned skin downloads off (Start-Client's skin_download = off): the
// player's own packages only, by name (or in last_server.txt's order where it names them); every delivered package is
// left out and stays in the folder untouched, so the copy holds none of a server's delivered skins (the server then
// shows them as the shaper's default skin) until downloads are on again.
func ForPlayerOwn(dir string) (Selection, error) { return forPlayer(dir, false) }

// ForPlayerChoice is Start-Client's set for the player copy when the launcher chose the content for one server
// (M38): the server's skins in its skinpkgs.txt order (srv: its name and the skins with their versions, as the
// delivery records them in last_server.txt) less those the player switched off for it (off; nil: none), then the
// player's own packages by name, as ForPlayer. downloads false is ForPlayerOwn's rule (skin_download = off: no
// delivered package). A switched-off skin's package stays in the skins folder; the copy holds it again when it is
// switched on. srv without skins: the player's own packages alone (the server offers none).
func ForPlayerChoice(dir string, srv Set, off func(name string) bool, downloads bool) (Selection, error) {
	return forPlayerFrom(dir, srv, len(srv.Skins) > 0, nil, downloads, off)
}

// ForCopy is the set a player copy holds already (rec: the copy's record, ReadCopy), taken from the skins folder dir
// again: the record's skins in its order, each a package of the folder (a delivered one with the recorded version as
// the version its build must give, as ForPlayer's), under the record's server. A recorded skin whose package is gone
// from the folder is left out, and so is every package the record doesn't name. Start-Client's launcher builds it at
// its start (and for --check): the copy keeps what the last Play installed, and the next Play installs the selected
// server's set (ForPlayerChoice), so the two don't undo each other. An empty record (or none: the zero Set) is no
// skin at all.
func ForCopy(dir string, rec Set) (Selection, error) {
	sel := Selection{Dir: dir, Server: rec.Server, Want: map[string]string{}}
	all, err := packages(dir)
	if err != nil {
		return sel, err
	}
	byName := map[string]pkg{}
	for _, p := range all {
		byName[p.name] = p
	}
	used := map[string]bool{}
	for _, k := range rec.Skins {
		p, ok := byName[k.Name]
		if !ok {
			sel.Left = append(sel.Left, Left{k.Name, "in the game copy, but its package is gone from " + dir +
				" (the launcher's Play installs the selected server's skins)"})
			continue
		}
		used[p.name] = true
		sel.Dirs = append(sel.Dirs, p.dir)
		if p.delivered {
			sel.Want[p.name] = k.Version
		}
	}
	for _, p := range all {
		if !used[p.name] {
			sel.Left = append(sel.Left, Left{p.name, keptWhy})
		}
	}
	return sel, nil
}

// keptWhy is the reason a package is left out by ForCopy.
const keptWhy = "not in the game copy now: the launcher's Play installs the selected server's skins and your own"

// switchedOffWhy is the reason a skin is left out by ForPlayerChoice's off.
const switchedOffWhy = "switched off for %s in the launcher; the package stays in the skins folder"

// downloadsOffWhy is the reason a delivered package is left out by ForPlayerOwn.
const downloadsOffWhy = "a server's skin (delivered by %s): skin downloads are off (skin_download = off), so the game " +
	"holds none of a server's skins; the package stays in the skins folder"

func forPlayer(dir string, delivered bool) (Selection, error) {
	last, haveLast, lastErr := ReadServer(dir)
	return forPlayerFrom(dir, last, haveLast, lastErr, delivered, nil)
}

// forPlayerFrom is forPlayer with the server's set given (last: last_server.txt's, or the launcher's server's) and
// the names the player switched off (off: nil for none).
func forPlayerFrom(dir string, last Set, haveLast bool, lastErr error, delivered bool, off func(name string) bool) (Selection, error) {
	sel := Selection{Dir: dir}
	all, err := packages(dir)
	if err != nil {
		return sel, err
	}
	if lastErr != nil {
		sel.Left = append(sel.Left, Left{"", fmt.Sprintf("%v: the delivered skins are left out", lastErr)})
	}
	byName := map[string]pkg{}
	for _, p := range all {
		byName[p.name] = p
	}
	used := map[string]bool{}
	if haveLast {
		if delivered {
			sel.Server = last.Server
		}
		sel.Want = map[string]string{}
		for _, k := range last.Skins {
			p, ok := byName[k.Name]
			if !delivered && (!ok || p.delivered) {
				continue // downloads off: no server's skin (a delivered package is left out below)
			}
			if off != nil && off(k.Name) {
				used[k.Name] = true // a package of that name stays in the folder, out of this set
				sel.Left = append(sel.Left, Left{k.Name, fmt.Sprintf(switchedOffWhy, last.Server)})
				continue
			}
			if !ok {
				sel.Left = append(sel.Left, Left{k.Name, fmt.Sprintf("offered by %s, not in %s yet (the skin delivery "+
					"brings it; then Start-Client's next start builds it)", last.Server, dir)})
				continue
			}
			used[p.name] = true
			sel.Dirs = append(sel.Dirs, p.dir)
			if p.delivered { // a package the player made keeps its own version (the guard compares it with the server's)
				sel.Want[p.name] = k.Version
			}
		}
	}
	for _, p := range all {
		if used[p.name] {
			continue
		}
		if !p.delivered {
			sel.Dirs = append(sel.Dirs, p.dir)
			continue
		}
		from := p.marker.Server
		if from == "" {
			from = "a server"
		}
		why := fmt.Sprintf("delivered by %s, which is not the last server you logged in to that offers skins", from)
		if !delivered {
			why = fmt.Sprintf(downloadsOffWhy, from)
		} else if !haveLast {
			why = fmt.Sprintf("delivered by %s; no server's set is recorded (%s)", from, ServerFile)
		} else if last.Server != "" {
			why = fmt.Sprintf("delivered by %s; the game holds the skins of %s, the last server you logged in to that "+
				"offers skins", from, last.Server)
		}
		sel.Left = append(sel.Left, Left{p.name, why})
	}
	return sel, nil
}

// ParseCustomSkins reads Start-Server.ini's custom_skins: "" or on (every package of the skins folder, by name), off
// (none: the setup removes them from both copies and the server offers none), or the package names in order
// (comma-separated: only these are offered, and this order decides the five-skin cap).
func ParseCustomSkins(v string) (on bool, names []string, err error) {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "", "on", "all":
		return true, nil, nil
	case "off", "none":
		return false, nil, nil
	}
	names, err = parseNames(v, "custom_skins")
	return err == nil, names, err
}

// ParseSkinsFree reads Start-Server.ini's skins_free: "" (none), all, or names (comma-separated).
func ParseSkinsFree(v string) (all bool, names []string, err error) {
	v = strings.TrimSpace(v)
	switch strings.ToLower(v) {
	case "", "none", "off":
		return false, nil, nil
	case "all":
		return true, nil, nil
	}
	names, err = parseNames(v, "skins_free")
	return false, names, err
}

func parseNames(v, key string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, f := range strings.Split(v, ",") {
		n := strings.ToLower(strings.TrimSpace(f))
		if n == "" {
			return nil, fmt.Errorf("%s %q: an empty name (names are comma-separated)", key, v)
		}
		if !ValidName(n) {
			return nil, fmt.Errorf("%s: %q is no skin package's name (<shaper>_<skin>: a-z, 0-9 and _)", key, n)
		}
		if seen[n] {
			return nil, fmt.Errorf("%s: %s twice", key, n)
		}
		seen[n] = true
		out = append(out, n)
	}
	return out, nil
}
