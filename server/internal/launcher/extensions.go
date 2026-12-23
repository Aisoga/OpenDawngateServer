package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"dawngate/server/internal/mapedit"
)

// The launcher's extensions (MODED3a, MAPLAUNCH1): tools a player unpacks as a folder beside Start-Client.exe. The
// launcher knows a short list of them, the mod editor and the map editor; one whose folder is there gets an entry in the
// launcher's left column and opens in a window of its own (exteditor.go). The folder is looked at before the page's
// first state and with every refresh of the servers, never in launcherApp.State, which a waiting page evaluates every
// 40 ms.
//
// An extension's folder holds editor.json ({"version": "<its release>", "api": <number>}) and web\index.html. Its api
// is the interface between its page and this program; another number than ours greys the entry. A folder without one of
// the two files, or with a broken editor.json, counts as not installed, with one line in the log that names the file.

// ModEditorAPI is the version of the interface between the mod editor's page and this program (the window's calls in
// its window.js and the routes under /api/). It goes up when either changes incompatibly.
const ModEditorAPI = 1

// The extensions' ids, which are their folders' names beside Start-Client.exe.
const (
	modEditorID = "mod-editor"
	mapEditorID = "map-editor"
)

// oldMapEditorFolder is where the map editor's zip was unpacked up to its release 0.3, for a page in the default browser.
const oldMapEditorFolder = "editor"

// extensionManifest and extensionManifestMax: the manifest's file and the most that is read of it.
const (
	extensionManifest    = "editor.json"
	extensionManifestMax = 64 << 10
)

// knownExtension is an extension the launcher can show, and what its window and its page's server have of their own
// (exteditor.go).
type knownExtension struct {
	id, title, line string // id: its folder's name too
	api             int
	oldFolder       string // an earlier release's folder ("": none): while only that one is there, the entry says too old

	flag   string // --<flag> opens it with the launcher, --<flag>-addr and --<flag>-pages set its page's address and folder
	addr   string // the address its page is served on by default: this PC only
	header string // carries the page's token on every call
	class  string // its window's class

	withoutToken func(path string) bool   // a GET that an <img> asks for, which can't send the token
	rawBody      func(*http.Request) bool // a POST whose body isn't declared as JSON and is bounded by its route (nil: none)
	bodyMax      int64                    // the most bytes of any other body
	backend      func(editorContext) (http.Handler, error)
}

// name is the extension in a sentence: the mod editor.
func (k knownExtension) name() string { return "the " + strings.ToLower(k.title) }

var knownExtensions = []knownExtension{
	{id: modEditorID, title: "Mod editor", line: "Change shapers, items and rules", api: ModEditorAPI,
		flag: "mod-editor", addr: DefaultModEditorAddr, header: "X-Dawngate-Mod-Editor", class: "OpenDawngateModEditor",
		withoutToken: func(path string) bool { return strings.HasPrefix(path, "/art/") }, bodyMax: 4 << 20, backend: modEditorBackend},
	{id: mapEditorID, title: "Map editor", line: "Make your own maps", api: mapedit.API, oldFolder: oldMapEditorFolder,
		flag: "editor", addr: DefaultMapEditorAddr, header: "X-OpenDawngate-Map-Editor", class: "OpenDawngateMapEditor",
		withoutToken: mapedit.WithoutToken, rawBody: mapedit.RawBody, bodyMax: mapedit.MaxJSON, backend: mapEditorBackend},
}

// extensionByID is a known extension; an id of the program's own.
func extensionByID(id string) knownExtension {
	for _, k := range knownExtensions {
		if k.id == id {
			return k
		}
	}
	panic("no extension " + id)
}

// lineTooOld is the entry's line of an extension made for an earlier launcher.
const lineTooOld = "Too old for this launcher: get the new version"

// An extension's states on the page.
const (
	extensionOK  = "ok"
	extensionOld = "old" // made for an earlier launcher
	extensionNew = "new" // made for a later launcher
)

// pageExtension is an extension as the page shows it.
type pageExtension struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Line  string `json:"line"`
	State string `json:"state"`
}

// extension is one that was found.
type extension struct {
	pageExtension
	version string // editor.json's
	web     string // the folder its page is served from
}

// extensionFinder looks for the known extensions.
type extensionFinder struct {
	exeDir string
	pages  map[string]string // by id: the page's folder given by a flag (a checkout; editor.json is beside it)
	logf   func(string, ...any)

	looking sync.Mutex // one look at a time
	mu      sync.Mutex
	found   []extension
	said    map[string]string // by id: what the log said last
}

// look looks for the extensions' folders now.
func (f *extensionFinder) look() {
	if f == nil {
		return
	}
	f.looking.Lock()
	defer f.looking.Unlock()
	var found []extension
	for _, k := range knownExtensions {
		web, manifest := filepath.Join(f.exeDir, k.id, "web"), filepath.Join(f.exeDir, k.id, extensionManifest)
		folder := filepath.Dir(web)
		old := ""
		if p := f.pages[k.id]; p != "" {
			web, manifest, folder = p, filepath.Join(filepath.Dir(p), extensionManifest), p
		} else if k.oldFolder != "" && fileExists(filepath.Join(f.exeDir, k.oldFolder, extensionManifest)) {
			old = filepath.Join(f.exeDir, k.oldFolder)
		}
		say := ""
		if isDirPath(folder) {
			if e, err := loadExtension(k, web, manifest); err != nil {
				say = fmt.Sprintf("%s isn't shown: %v", k.name(), err)
			} else {
				found = append(found, e)
				say = fmt.Sprintf("%s %s is there (%s)", k.name(), e.version, folder)
				if e.State != extensionOK {
					say += ": " + e.Line
				}
			}
		} else if old != "" {
			found = append(found, extension{pageExtension: pageExtension{ID: k.id, Title: k.title, Line: lineTooOld, State: extensionOld}})
			say = fmt.Sprintf("an earlier release of %s is there (%s): %s", k.name(), old, lineTooOld)
		} else if f.said[k.id] != "" {
			say = fmt.Sprintf("%s isn't there any more (%s)", k.name(), folder)
		}
		if say != "" && f.said[k.id] != say {
			if f.said == nil {
				f.said = map[string]string{}
			}
			f.said[k.id] = say
			if f.logf != nil {
				f.logf("%s", say)
			}
		}
	}
	f.mu.Lock()
	f.found = found
	f.mu.Unlock()
}

// loadExtension reads an extension's folder.
func loadExtension(k knownExtension, web, manifest string) (extension, error) {
	e := extension{pageExtension: pageExtension{ID: k.id, Title: k.title, Line: k.line, State: extensionOK}, web: web}
	file, err := os.Open(manifest)
	if errors.Is(err, os.ErrNotExist) {
		return e, fmt.Errorf("%s is missing", manifest)
	} else if err != nil {
		return e, err
	}
	b, err := io.ReadAll(io.LimitReader(file, extensionManifestMax))
	file.Close()
	if err != nil {
		return e, fmt.Errorf("%s: %v", manifest, err)
	}
	var m struct {
		Version string `json:"version"`
		API     int    `json:"api"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return e, fmt.Errorf("%s isn't readable: %v", manifest, err)
	}
	if m.API < 1 {
		return e, fmt.Errorf("%s names no interface number (api)", manifest)
	}
	if index := filepath.Join(web, "index.html"); !fileExists(index) {
		return e, fmt.Errorf("%s is missing", index)
	}
	e.version = capText(cleanLine(m.Version), 40)
	switch {
	case m.API < k.api:
		e.State, e.Line = extensionOld, lineTooOld
	case m.API > k.api:
		e.State, e.Line = extensionNew, "Made for a newer launcher: update the launcher"
	}
	return e, nil
}

// state is the extensions for the page (nil: none).
func (f *extensionFinder) state() []pageExtension {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []pageExtension
	for _, e := range f.found {
		out = append(out, e.pageExtension)
	}
	return out
}

// find is a found extension by its id.
func (f *extensionFinder) find(id string) (extension, bool) {
	if f != nil {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, e := range f.found {
			if e.ID == id {
				return e, true
			}
		}
	}
	return extension{}, false
}

// OpenExtension opens an extension's window, or brings it forward (POST /api/extension/open): in every state in which
// the launcher's main view shows.
func (a *launcherApp) OpenExtension(id string) error {
	a.mu.Lock()
	quitting := a.state == launcherQuitting
	a.mu.Unlock()
	ed := a.editor(id)
	if quitting && ed.running() { // it is what is left of this start
		ed.Focus()
		return nil
	}
	if quitting {
		return callErr(http.StatusConflict, "The launcher is quitting.")
	}
	e, ok := a.ext.find(id)
	switch {
	case !ok && ed != nil:
		return a.failed(callErr(http.StatusNotFound, "%s isn't here: unpack its zip beside Start-Client.exe, "+
			"so that the folder %s with its %s is there.", "The "+strings.ToLower(ed.k.title), id, extensionManifest))
	case !ok:
		return callErr(http.StatusNotFound, "No extension %q.", capText(cleanLine(id), 20))
	case e.State != extensionOK:
		return callErr(http.StatusConflict, "%s: %s.", e.Title, e.Line)
	}
	a.mu.Lock()
	a.lastEditor = id
	a.mu.Unlock()
	ed.Open(e)
	return nil
}

// editor is an extension's window (nil: no such extension, or an app without them).
func (a *launcherApp) editor(id string) *extEditor {
	for _, ed := range a.editors {
		if ed.k.id == id {
			return ed
		}
	}
	return nil
}

// openEditors are the editors that are open (or opening) and whose close will be seen; the one opened last comes last.
func (a *launcherApp) openEditors() (open []*extEditor) {
	a.mu.Lock()
	last := a.lastEditor
	a.mu.Unlock()
	for _, ed := range a.editors {
		if ed.running() {
			open = append(open, ed)
		}
	}
	if len(open) > 1 && open[0].k.id == last {
		open[0], open[1] = open[1], open[0]
	}
	return open
}

// whenClosed is the log's line for a launcher that is closed while editors are open.
func whenClosed(open []*extEditor) string {
	names, do := open[0].k.name(), "does"
	for _, ed := range open[1:] {
		names, do = names+" and "+ed.k.name(), "do"
	}
	return "Start-Client ends when " + names + " " + do
}

// extensionUnseen is an editor's page in a browser whose close isn't seen: nothing waits for it. With the launcher's
// window closed before it opened and no other editor open, Start-Client ends (a game that starts or runs ends it later).
func (a *launcherApp) extensionUnseen(k knownExtension) {
	a.mu.Lock()
	gone, idle := a.quitAfter, a.state == launcherMain && a.g == nil
	a.mu.Unlock()
	if gone && idle && len(a.openEditors()) == 0 {
		a.Quit("the launcher's window was closed, and " + k.name() + " is in a browser whose close isn't seen")
	}
}

// extensionClosed is an editor's window closing: the launcher comes back when it was the last one, unless a game starts
// or runs (then nothing takes the foreground). With the launcher's window closed before, Start-Client ends.
func (a *launcherApp) extensionClosed(k knownExtension) {
	open := a.openEditors()
	a.mu.Lock()
	quitting, gone := a.state == launcherQuitting, a.quitAfter
	playing := a.g != nil || a.state == launcherStarting
	idle := a.state == launcherMain && a.g == nil
	a.mu.Unlock()
	switch {
	case quitting: // runLauncher waits for the windows and ends
	case len(open) > 0:
		a.logf("%s was closed: %s is still open", k.name(), open[0].k.name())
	case gone && idle:
		a.Quit(k.name() + " was closed, the launcher's window before it")
	case gone:
		a.logf("%s was closed: Start-Client ends when the game does", k.name())
	case playing:
		a.logf("%s was closed: the game keeps the foreground", k.name())
	case !a.watched():
		a.logf("%s was closed: the launcher stays in the tray, where its window was closed to", k.name())
	default:
		a.logf("%s was closed: back to the launcher", k.name())
		if a.game.focus != nil {
			a.game.focus()
		}
	}
}

// afterGame brings forward the window a game was started from: the launcher's, or for a Test its editor's while that is
// open.
func (a *launcherApp) afterGame(t *editorTest) {
	if t != nil {
		if ed := a.editor(t.editor); ed.running() {
			ed.Focus()
			return
		}
	}
	a.showWindow()
}
