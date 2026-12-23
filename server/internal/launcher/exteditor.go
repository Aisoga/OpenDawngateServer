package launcher

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/appwin"
	"dawngate/server/internal/mapedit"
	"dawngate/server/internal/modedit"
	"dawngate/server/internal/setup"
)

// An editor beside the launcher (MODED3a; the map editor with MAPLAUNCH1): the mod editor and the map editor run
// through this one code, and what differs is in knownExtensions. An editor's entry on the launcher's page opens its
// window: another window of Start-Client's own, resizable, with a page server of its own (another port, another token),
// which lives as long as the window. The launcher's window is minimised when an editor's shows and comes back when the
// last open one closes. The launcher's window closed first leaves Start-Client running until the editors are closed.

// Where the editors' pages are served by default (--mod-editor-addr, --editor-addr): this PC only. Taken: the next
// ports are tried, then any free one.
const (
	DefaultModEditorAddr = "127.0.0.1:17892"
	DefaultMapEditorAddr = "127.0.0.1:17890"
	editorPorts          = 8
)

// The windows' first and smallest size (96-dpi pixels).
const (
	editorW, editorH       = 1440, 900
	editorMinW, editorMinH = 1000, 640
)

// editorURLFile: with --test-launcher-url <file> an editor's address goes to <file>.<id>.
func editorURLFile(file, id string) string { return file + "." + id }

// editorFlags are Start-Client's flags of one editor.
type editorFlags struct {
	k     knownExtension
	open  bool   // --<flag>
	addr  string // --<flag>-addr
	pages string // --<flag>-pages, resolved against the program's folder ("": the folder beside Start-Client.exe)
}

// addEditorFlags declares every editor's flags.
func addEditorFlags(fs *flag.FlagSet) (all []*editorFlags) {
	for _, k := range knownExtensions {
		f := &editorFlags{k: k}
		fs.BoolVar(&f.open, k.flag, false, "open "+k.name()+" with the launcher (the folder "+k.id+" beside Start-Client.exe)")
		fs.StringVar(&f.addr, k.flag+"-addr", k.addr, "the address "+k.name()+"'s page is served on (this PC only)")
		fs.StringVar(&f.pages, k.flag+"-pages", "", k.name()+"'s page folder, its "+extensionManifest+" beside it (default: "+k.id+
			`\web beside Start-Client.exe)`)
		all = append(all, f)
	}
	return all
}

// editorToOpen is the editor a flag opens (nil: none).
func editorToOpen(all []*editorFlags) *editorFlags {
	for _, f := range all {
		if f.open {
			return f
		}
	}
	return nil
}

// errNoLauncher is --<flag>'s refusal when this start shows no launcher.
func errNoLauncher(k knownExtension) error {
	text := fmt.Sprintf("--%s opens %s from the launcher, and this start shows no launcher "+
		"(launcher = off, picker = off, tunnel = off, --check, --setup-only or --non-interactive keep it away).", k.flag, k.name())
	if k.id == mapEditorID { // Map Editor.cmd of an earlier release starts with it: whoever reads this gave no flag
		text = strings.TrimSuffix(text, ".") + ": set launcher, picker and tunnel back in " + ClientConfigName + ", then start it again."
	}
	return errors.New(text)
}

// editorPrecheck checks the editors' flags before anything is set up. noLauncher: the flags or the ini files already
// say that this start shows no launcher.
func editorPrecheck(exeDir string, all []*editorFlags, noLauncher func() bool) error {
	var open []*editorFlags
	for _, f := range all {
		if f.open {
			open = append(open, f)
		}
	}
	if len(open) > 1 {
		return fmt.Errorf("--%s (%s) and --%s (%s) don't go together: give one of them", open[0].k.flag, open[0].k.name(),
			open[1].k.flag, open[1].k.name())
	}
	for _, f := range all {
		if _, _, err := loopbackAddr(f.k.flag+"-addr", f.addr, f.k.addr); err != nil {
			return err
		}
		if f.pages != "" {
			f.pages = Resolve(exeDir, f.pages)
		}
	}
	if len(open) > 0 && noLauncher() {
		return errNoLauncher(open[0].k)
	}
	return nil
}

// editorContext is what an editor's backend gets when the editor opens.
type editorContext struct {
	ExeDir  string               // Start-Client.exe's folder (mods\ and maps\ lie there)
	Data    string               // Start-Client's data folder (Dawngate-Data)
	Pages   string               // the extension's folder (editor.json, web\, templates\)
	Version string               // the page's version (editor.json)
	Logf    func(string, ...any) // Start-Client's log
	Tests   *launcherApp         // what plays a Test (modtest.go; nil: none)
}

// An editor's backend is the handler of every request under /api/ and of the pictures its page can't ask for with the
// token (knownExtension.withoutToken). It gets only requests that passed the page's guard: the right Host and origin,
// and else the editor's token, GET or POST, a POST's body declared as application/json and cut off at bodyMax (unless
// rawBody). One that is an io.Closer is closed with the page's server: when the editor closes, or with Start-Client when
// the page went to a browser, where one handler serves every opening.

// modEditorBackend is internal/modedit.
func modEditorBackend(c editorContext) (http.Handler, error) {
	exe, err := os.Executable()
	if err != nil {
		c.Logf("the mod editor's compiler: %v", err) // the page says that it can't check a mod
	}
	mc := modedit.Config{Exe: exe, Args: []string{"--modc"}, Mods: ModsDir(c.ExeDir),
		Copy: setup.Layout{Root: c.Data}.ClientCopy(), Data: filepath.Join(c.Data, modEditorID),
		Art: filepath.Join(c.Data, "launcher", "art"), Pages: c.Pages, Version: c.Version, Logf: c.Logf}
	if c.Tests != nil {
		mc.Test = modGame{c.Tests}
	}
	return modedit.New(mc), nil
}

// mapEditorBackend is internal/mapedit. The maps folder is made: the editor saves the player's maps there, and This PC's
// server reads it only when it is there.
func mapEditorBackend(c editorContext) (http.Handler, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	maps := MapsDir(c.ExeDir)
	if err := os.MkdirAll(maps, 0o755); err != nil {
		return nil, err
	}
	mc := mapedit.ReleaseConfig(exe, maps, setup.Layout{Root: c.Data}, c.Pages)
	if c.Tests != nil {
		mc.Game = mapGame{c.Tests}
	}
	s, err := mapedit.NewServer(mc)
	if err != nil {
		return nil, err // not s: a nil *Server in the interface isn't nil
	}
	return s, nil
}

// editorTypes are the files the page may hold, by their extension.
var editorTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8",
	".json": "application/json; charset=utf-8", ".txt": "text/plain; charset=utf-8", ".svg": "image/svg+xml",
	".png": "image/png", ".jpg": "image/jpeg", ".webp": "image/webp", ".ico": "image/x-icon",
	".ttf": "font/ttf", ".woff2": "font/woff2",
}

// editorPage serves an editor's page: the files of web\, and its backend's /api/ and pictures.
type editorPage struct {
	pageGuard
	k    knownExtension
	root *os.Root // web\: nothing outside it can be opened, not through a link either
	api  http.Handler
}

func (p *editorPage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !p.admit(w, r) {
		return
	}
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	free := p.k.withoutToken(r.URL.Path)
	if strings.HasPrefix(r.URL.Path, "/api/") && !(free && reads) {
		raw := p.k.rawBody != nil && p.k.rawBody(r)
		switch {
		case !p.hasToken(w, r):
		case r.Method != http.MethodGet && r.Method != http.MethodPost:
			p.refuse(w, r, http.StatusMethodNotAllowed, "GET or POST only")
		case r.Method == http.MethodPost && !raw && !jsonBody(r):
			p.refuse(w, r, http.StatusUnsupportedMediaType, "a JSON body")
		default:
			if !raw {
				r.Body = http.MaxBytesReader(w, r.Body, p.k.bodyMax)
			}
			p.api.ServeHTTP(w, r)
		}
		return
	}
	if !reads {
		p.refuse(w, r, http.StatusMethodNotAllowed, "GET only")
		return
	}
	if free { // an <img> can't send the token
		p.api.ServeHTTP(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	typ := editorTypes[strings.ToLower(path.Ext(name))]
	if !fs.ValidPath(name) || strings.ContainsAny(name, `\:`) || typ == "" {
		http.NotFound(w, r)
		return
	}
	f, err := p.root.Open(filepath.FromSlash(name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	b, err := io.ReadAll(f)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}

// serveEditorPage serves an extension's page on addr until the returned stop, which closes api too, as an error does.
func serveEditorPage(k knownExtension, addr string, e extension, api http.Handler, logf func(string, ...any)) (*editorPage, func(), error) {
	closeAPI := func() {
		if c, ok := api.(io.Closer); ok {
			c.Close()
		}
	}
	root, err := os.OpenRoot(e.web)
	if err != nil {
		closeAPI()
		return nil, nil, err
	}
	ln, err := listenLoopback(k.flag+"-addr", addr, k.addr, editorPorts)
	if err != nil {
		root.Close()
		closeAPI()
		return nil, nil, err
	}
	p := &editorPage{pageGuard: pageGuard{host: ln.Addr().String(), token: newLauncherToken(), header: k.header,
		name: k.name() + "'s page", logf: logf}, k: k, root: root, api: api}
	hs := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10}
	go hs.Serve(ln)
	return p, func() {
		hs.Close()
		root.Close()
		closeAPI()
	}, nil
}

// ServeModEditor serves the mod editor's page of the folder pages (editor.json, web\, templates\) without a launcher and
// a window, for tools/modedit. api makes the backend for the page's version. It gives the page's address with its token.
func ServeModEditor(addr, pages string, api func(version string) http.Handler, logf func(string, ...any)) (url string, stop func(), err error) {
	return serveEditor(extensionByID(modEditorID), addr, pages, func(v string) (http.Handler, error) { return api(v), nil }, logf)
}

// ServeMapEditor is the same for the map editor, for tools/mapedit.
func ServeMapEditor(addr, pages string, api func() (http.Handler, error), logf func(string, ...any)) (url string, stop func(), err error) {
	return serveEditor(extensionByID(mapEditorID), addr, pages, func(string) (http.Handler, error) { return api() }, logf)
}

func serveEditor(k knownExtension, addr, pages string, api func(version string) (http.Handler, error), logf func(string, ...any)) (string, func(), error) {
	if _, _, err := loopbackAddr("addr", addr, k.addr); err != nil {
		return "", nil, err
	}
	e, err := loadExtension(k, filepath.Join(pages, "web"), filepath.Join(pages, extensionManifest))
	if err != nil {
		return "", nil, err
	}
	if e.State != extensionOK {
		return "", nil, fmt.Errorf("%s: %s", e.Title, e.Line)
	}
	h, err := api(e.version)
	if err != nil {
		return "", nil, err
	}
	p, stop, err := serveEditorPage(k, addr, e, h, logf)
	if err != nil {
		return "", nil, err
	}
	return p.URL(), stop, nil
}

// windowSpec is how a page's window opens (openWindow).
type windowSpec struct {
	name    string         // the window in the log's lines
	main    bool           // the launcher's own: the console hides with it
	profile string         // Edge's profile folder, without the WebView2 runtime
	data    string         // the WebView2 engine's own folder
	browser bool           // the page is in a browser already: it opens there again, no window of ours is tried
	options appwin.Options // the window's shape; openWindow fills in the page, the folder and the test switches
	// started gets the window's process id before the window exists, revealed is called when the window shows and its
	// close will be seen (nil: nothing)
	started  func(pid int)
	revealed func()
}

// editorWindow is an editor's window (appWindow; the tests' fake).
type editorWindow interface {
	Focus()
	GameToFront(pid int, done <-chan struct{}) // gives a started game the foreground
	Ask()                                      // asks it to close: its page may say no
	Closed() <-chan struct{}
	Unseen() <-chan struct{} // closed: the page is in a browser whose close isn't seen
}

// editorOpenWindow opens an editor's window; the tests give one that opens nothing.
var editorOpenWindow = func(out io.Writer, url string, spec windowSpec) editorWindow { return openWindow(out, url, spec) }

// extEditor is one editor's life beside the launcher's.
type extEditor struct {
	k       knownExtension
	addr    string
	exeDir  string
	data    string // Start-Client's data folder
	window  bool   // open a window (false: a test client uses the page)
	urlFile string // the test hook's file for the page's address ("": none)
	out     io.Writer
	logf    func(string, ...any)
	// the launcher's window: minimised when the editor's shows; its process lets the editor's take the foreground
	minimise func()
	yield    func(pid int)
	unseenBy func(knownExtension) // the page is in a browser whose close isn't seen (launcherApp.extensionUnseen)
	closed   func(knownExtension) // the editor closed (launcherApp.extensionClosed)
	tests    *launcherApp         // what plays a Test (nil: none)

	mu     sync.Mutex
	idle   chan struct{} // nil: no editor; closed when it has closed, or its close can't be seen
	unseen bool
	win    editorWindow
	asked  bool   // Ask came before the window was there
	url    string // the running page server's address ("": none)
	stop   func() // ends the page's server
	kept   bool   // the page went to a browser once: its server runs until Start-Client ends
}

// running says whether an editor is open (or opening) whose close will be seen.
func (m *extEditor) running() bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.idle != nil && !m.unseen
}

// Idle is closed when no editor is open (or none whose close will be seen).
func (m *extEditor) Idle() <-chan struct{} {
	if m != nil {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.idle != nil {
			return m.idle
		}
	}
	c := make(chan struct{})
	close(c)
	return c
}

// Open opens the editor, or brings the open one forward. A page in a browser whose close isn't seen can't be brought
// forward, and may be gone: it opens again, at the same address.
func (m *extEditor) Open(e extension) {
	m.mu.Lock()
	if m.unseen && !m.window {
		m.mu.Unlock()
		return // a test client's page: it is served
	}
	if m.idle != nil && !m.unseen {
		w := m.win
		m.mu.Unlock()
		if w != nil {
			m.logf("%s is open: its window is brought forward", m.k.name())
			w.Focus()
		}
		return // opening: its window comes forward by itself
	}
	m.idle, m.unseen, m.asked, m.win = make(chan struct{}), false, false, nil
	m.mu.Unlock()
	m.logf("%s opens (version %s)", m.k.name(), e.version)
	go m.run(e)
}

// run is one opened editor, from its page's server to its window's close.
func (m *extEditor) run(e extension) {
	end := func() {
		m.mu.Lock()
		c := m.idle
		m.idle, m.win = nil, nil
		m.mu.Unlock()
		close(c)
		m.closed(m.k)
	}
	m.mu.Lock()
	url, kept := m.url, m.kept
	m.mu.Unlock()
	if url == "" {
		var page *editorPage
		var stop func()
		api, err := m.k.backend(editorContext{ExeDir: m.exeDir, Data: m.data, Pages: filepath.Dir(e.web),
			Version: e.version, Logf: m.logf, Tests: m.tests})
		if err == nil {
			page, stop, err = serveEditorPage(m.k, m.addr, e, api, m.logf)
		}
		if err != nil {
			m.logf("%s didn't open: %v", m.k.name(), err)
			end()
			return
		}
		url = page.URL()
		m.mu.Lock()
		m.url, m.stop = url, stop
		m.mu.Unlock()
		m.logf("%s's page: http://%s/ (%s)", m.k.name(), page.host, e.web)
		if m.urlFile != "" {
			if err := os.WriteFile(m.urlFile, []byte(url+"\n"), 0o600); err != nil {
				m.logf("the test hook's file %s: %v", m.urlFile, err)
			}
		}
	}
	if !m.window {
		m.logf("no window for %s (--non-interactive): its page waits for its calls", m.k.name())
		m.leaveOpen()
		return
	}
	dir := filepath.Join(m.data, "launcher")
	w := editorOpenWindow(m.out, url, windowSpec{name: m.k.name() + "'s window", browser: kept,
		profile: filepath.Join(dir, "edge-"+m.k.id), data: filepath.Join(dir, "webview-"+m.k.id),
		options: appwin.Options{Title: m.k.title, Class: m.k.class, Splash: true, Resizable: true, AskClose: true,
			Width: editorW, Height: editorH, MinWidth: editorMinW, MinHeight: editorMinH,
			Place: filepath.Join(dir, m.k.id+"-window.json")},
		started: m.yield,
		revealed: func() {
			m.logf("%s shows: the launcher's window is minimised", m.k.name())
			m.minimise()
		}})
	m.mu.Lock()
	m.win = w
	asked := m.asked
	m.mu.Unlock()
	if asked {
		w.Ask()
	}
	select {
	case <-w.Closed():
		if !kept { // an earlier tab may still show the page
			m.end()
		}
		m.logf("%s's window was closed", m.k.name())
		end()
	case <-w.Unseen():
		m.leaveOpen()
		m.unseenBy(m.k)
	}
}

// leaveOpen keeps the page's server for a page whose close isn't seen (in a browser): nothing waits for it, another
// click opens it again, and it ends with Start-Client.
func (m *extEditor) leaveOpen() {
	m.mu.Lock()
	m.unseen, m.kept, m.win = true, true, nil
	c := m.idle
	m.mu.Unlock()
	close(c)
}

// Focus brings the editor's window forward.
func (m *extEditor) Focus() {
	m.mu.Lock()
	w := m.win
	m.mu.Unlock()
	if w != nil {
		w.Focus()
	}
}

// GameToFront gives a Test's game the foreground, which the editor's window has.
func (m *extEditor) GameToFront(pid int, done <-chan struct{}) {
	m.mu.Lock()
	w := m.win
	m.mu.Unlock()
	if w != nil {
		w.GameToFront(pid, done)
	}
}

// Ask asks the editor to close: its page is asked first.
func (m *extEditor) Ask() {
	m.mu.Lock()
	m.asked = true
	w := m.win
	m.mu.Unlock()
	if w != nil {
		w.Ask()
	}
}

// end stops the page's server, when one runs.
func (m *extEditor) end() {
	m.mu.Lock()
	stop := m.stop
	m.stop, m.url = nil, ""
	m.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// launcherKeptAway says from the flags and the ini files that this start shows no launcher. A setting that can't be
// read is false: its own message comes later.
func launcherKeptAway(exeDir, launcherFlag, pickerFlag, tunnelFlag string, nonInteractive, other bool) bool {
	ccfg, _ := ReadConfig(filepath.Join(exeDir, ClientConfigName))
	scfg, _ := ReadConfig(filepath.Join(exeDir, ServerConfigName))
	_, e1 := launcherSetting(launcherFlag, ccfg, nonInteractive)
	_, e2 := pickerSetting(firstNonEmpty(pickerFlag, ccfg["picker"]))
	_, e3 := tunnelMode(firstNonEmpty(tunnelFlag, ccfg["tunnel"]))
	return e1 == nil && e2 == nil && e3 == nil && !launcherPageWanted(launcherFlag, ccfg, scfg, nonInteractive, other, pickerFlag, tunnelFlag)
}
