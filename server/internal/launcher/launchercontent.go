package launcher

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/mapdist"
	"dawngate/server/internal/pkgdist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/mapc"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/skindist"
	"dawngate/server/internal/tunnel"
)

// The launcher's content column (LAUNCH2b): the selected server's
// maps (its info facts: the offered tags with their versions; mappkgs.txt: names and sizes) and custom skins
// (skinpkgs.txt), each with its state and the player's switch (launcher.json, content.go), and the room the copy has
// for maps. Play (contentEngine.play) fetches the lists afresh through PREFETCH's session (openFetch), refuses a set of
// maps the copy can't hold before anything is downloaded, downloads what is switched on and missing with per-item
// progress (no time limit; the page's Cancel ends it), and returns LAUNCH2a's selection for the setup.
//
// A server's texts (map and skin names, titles, descriptions, delivery lines) are untrusted: cleaned (cleanLine) and
// capped here; the page puts them in with textContent only.

// The content items' states.
const (
	itemInstalled = "installed" // in the folder in the server's version
	itemUpdate    = "update"    // a delivered package in another version: Play downloads the server's
	itemDownload  = "download"  // not in the folder: Play downloads it
	itemOwn       = "own"       // the player's own package (no delivered.txt)
	itemOff       = "off"       // switched off: never downloaded, not in the game
	itemRefused   = "refused"   // can't come into the game (Why)
)

// The content column's states.
const (
	contentNone     = "none"     // nothing fetched (Note says why)
	contentFetching = "fetching" // the lists are asked for
	contentReady    = "ready"
	contentFailed   = "failed" // Error says why
)

// Caps of a server's texts in the state.
const (
	itemTitleMax = 64
	itemAboutMax = 120
	itemWhyMax   = 300
)

// errPlayCancelled ends Play's preparation at the page's Cancel.
var errPlayCancelled = errors.New("Play was cancelled: the game didn't start (what was downloaded before stays).")

// pageItem is one row of the content column.
type pageItem struct {
	Kind string `json:"kind"` // map, skin
	// Name is the switch's name: a map's name (map.json's), a skin's package name. The page shows Title.
	Name   string `json:"name"`
	Title  string `json:"title"` // "" for a skin that is counted, not named (Named false)
	About  string `json:"about"` // one line
	Size   int64  `json:"size"`  // the server's package in bytes (0: not known)
	State  string `json:"state"`
	Why    string `json:"why"` // refused's reason, or a note on the state
	On     bool   `json:"on"`
	Locked bool   `json:"locked"` // the switch can't change (skin_download = off; an own skin the server doesn't name)
	Named  bool   `json:"named"`
}

// pageDownload is one of Play's downloads.
type pageDownload struct {
	Kind  string `json:"kind"`
	Title string `json:"title"`
	Done  int64  `json:"done"`
	Size  int64  `json:"size"`
	State string `json:"state"` // downloading, done, failed
}

// pageRoom is the slot meter: maps switched on for the server, maps the copy can hold.
type pageRoom struct {
	Used int `json:"used"`
	Room int `json:"room"`
	Base int `json:"base"` // the copy's archives without folder maps
}

// pageContent is GET /api/state's content: the selected server's list.
type pageContent struct {
	Server    string         `json:"server"`
	State     string         `json:"state"`
	Note      string         `json:"note"`
	Error     string         `json:"error"`
	Maps      []pageItem     `json:"maps"`
	Skins     []pageItem     `json:"skins"`
	Counted   int            `json:"counted"`   // skins not named (LOGINNOTE2's rule until the account is known)
	SkinsOff  bool           `json:"skins_off"` // skin_download = off
	MapsOff   bool           `json:"maps_off"`  // map_download = off
	Room      *pageRoom      `json:"room"`
	Downloads []pageDownload `json:"downloads"` // Play's downloads (the last Play's until the next)
	Cancel    bool           `json:"cancel"`    // Play's downloads run: the page offers Cancel
}

// serverContent is a server's last fetch and the column made from it.
type serverContent struct {
	fetching  bool
	err       string // the fetch's failure ("": none)
	facts     map[string]string
	maps      map[string]mapdist.Entry // mappkgs.txt by tag
	mapsNote  string                   // why the server hands out no maps ("": it does)
	skins     []skindist.Entry
	skinsNote string // why it hands out no skins
	page      pageContent
}

// contentEngine is the content column and Play's downloads for the launcher.
type contentEngine struct {
	l        setup.Layout
	exeDir   string
	bm       *Bookmarks
	tunnelIP net.IP
	md       *MapDownload  // nil: map_download = off
	sd       *SkinDownload // nil: skin_download = off
	log      *logging.Log
	version  string        // "": this Start-Client's
	probe    time.Duration // 0: PrefetchProbeTimeout
	// room is the copy's room for maps (Setup.MapRoom; nil: not counted)
	room func() (base, room int, err error)
	// named says whether the account may use or buy a server's skin (LOGINNOTE2's rule; nil: no account known, every
	// server's skin is counted, not named)
	named func(tag, skin string) bool
	logf  func(format string, a ...any) // Start-Client's console (nil: none)

	buildMu sync.Mutex // one column built at a time
	mu      sync.Mutex
	servers map[string]*serverContent
	refused map[string]string // "map:<name>", "skin:<name>" → why: delivery refused it this run
	dls     []*pageDownload
	dlIndex map[string]*pageDownload
	stop    chan struct{} // Play's downloads run (nil: none)
	stopped bool
}

func (e *contentEngine) say(format string, a ...any) {
	if e.logf != nil {
		e.logf(format, a...)
	}
}

// config is the fetch's configuration for Play or a list (no deliveries).
func (e *contentEngine) config() prefetchConfig {
	return prefetchConfig{Layout: e.l, Bookmarks: e.bm, TunnelIP: e.tunnelIP, Maps: folderDialogMaps(e.exeDir), Log: e.log,
		Version: e.version, Probe: e.probe}.defaults()
}

// fetchable says whether a server's list can be asked for now ("": yes), else why not (the column's note).
func fetchable(s pageServer) string {
	switch {
	case s.Fixed:
		return ""
	case s.Status == "":
		return "Checking the server ..."
	case s.Key == "new":
		return "Review the server's key first: its maps and skins show after."
	case s.Key == "changed":
		return "This server shows another key than the one you trusted: its content isn't asked for."
	case s.VersionState == versionOther || s.VersionState == versionUnknown:
		return "This server runs another version: its content isn't asked for."
	case s.Status != "ok":
		return "The server isn't reachable: its maps and skins show when it is."
	}
	return ""
}

// page is the column for the server s (the selected one): its last fetch's column with Play's downloads. The first
// look at a server that can be asked starts its fetch.
func (e *contentEngine) page(s pageServer) *pageContent {
	e.mu.Lock()
	defer e.mu.Unlock()
	sc := e.servers[s.Tag]
	var pc pageContent
	switch {
	case sc != nil:
		pc = sc.page
		if sc.fetching && pc.State == "" {
			pc.State = contentFetching
		}
	case fetchable(s) != "":
		pc = pageContent{State: contentNone, Note: fetchable(s)}
	default:
		e.startFetch(s.Tag)
		pc = pageContent{State: contentFetching}
	}
	pc.Server = s.Tag
	pc.SkinsOff, pc.MapsOff = e.sd == nil, e.md == nil
	pc.Maps = append([]pageItem{}, pc.Maps...)
	pc.Skins = append([]pageItem{}, pc.Skins...)
	pc.Downloads = make([]pageDownload, 0, len(e.dls))
	for _, d := range e.dls {
		pc.Downloads = append(pc.Downloads, *d)
	}
	pc.Cancel = e.stop != nil && !e.stopped
	return &pc
}

// startFetch starts a server's fetch unless one runs (under e.mu).
func (e *contentEngine) startFetch(tag string) {
	if e.servers == nil {
		e.servers = map[string]*serverContent{}
	}
	sc := e.servers[tag]
	if sc == nil {
		sc = &serverContent{}
		e.servers[tag] = sc
	}
	if sc.fetching {
		return
	}
	sc.fetching = true
	go e.fetch(tag)
}

// Refresh fetches the server's list again (POST /api/content/refresh).
func (e *contentEngine) Refresh(s pageServer) error {
	if why := fetchable(s); why != "" {
		return callErr(http.StatusConflict, "%s", why)
	}
	e.mu.Lock()
	e.startFetch(s.Tag)
	e.mu.Unlock()
	return nil
}

// fetch asks a server for its lists (This PC: none) and builds its column.
func (e *contentEngine) fetch(tag string) {
	sc := &serverContent{}
	b, ok := e.bm.Find(tag)
	switch {
	case !ok || b.Tag != tag:
		sc.err = "The server isn't in the list any more."
	case tag == ThisPCTag:
	default:
		e.fetchLists(b, sc, nil)
	}
	e.mu.Lock()
	if e.servers == nil {
		e.servers = map[string]*serverContent{}
	}
	if old := e.servers[tag]; old != nil && old.page.State != "" {
		sc.page = old.page // shown until the new column is built
	}
	e.servers[tag] = sc
	e.mu.Unlock()
	e.rebuild(tag)
}

// fetchLists asks b for its facts, mappkgs.txt and skinpkgs.txt through a session of its own (fc: Play's, kept open;
// nil: one opened and closed here). A list the server doesn't hand out (404) is a note, not an error.
func (e *contentEngine) fetchLists(b Bookmark, sc *serverContent, fc *fetchConn) {
	if fc == nil {
		c := e.config()
		f := newFetchFront(c)
		known, trusted := f.trustedPin(b)
		if !trusted {
			sc.err = "Review the server's key first."
			return
		}
		var err error
		if fc, err = openFetch(c, f, b, known); err != nil {
			sc.err = cleanLine(err.Error())
			return
		}
		defer fc.Close()
	}
	sc.facts = fc.s.facts
	get := fc.f.tunnelGetter(fc.s)
	text, err := pkgdist.GetList(get, mapdist.ManifestPath, "the server's map list")
	switch {
	case errors.Is(err, pkgdist.ErrNotServed):
		sc.mapsNote = "This server doesn't hand out its maps."
	case err != nil:
		sc.mapsNote = cleanLine(err.Error())
	default:
		if sc.maps, err = mapdist.ParseManifest(text); err != nil {
			sc.mapsNote = cleanLine(err.Error())
		}
	}
	text, err = pkgdist.GetList(get, skindist.ManifestPath, "the server's skin list")
	switch {
	case errors.Is(err, pkgdist.ErrNotServed):
		sc.skinsNote = "This server doesn't hand out custom skins."
	case err != nil:
		sc.skinsNote = cleanLine(err.Error())
	default:
		if sc.skins, err = skindist.ParseManifest(text); err != nil {
			sc.skinsNote = cleanLine(err.Error())
		}
	}
}

// rebuild makes a server's column again from its last fetch, the folders and launcher.json.
func (e *contentEngine) rebuild(tag string) {
	e.buildMu.Lock()
	defer e.buildMu.Unlock()
	e.mu.Lock()
	sc := e.servers[tag]
	if sc == nil {
		e.mu.Unlock()
		return
	}
	cp := *sc
	refused := map[string]string{}
	for k, v := range e.refused {
		refused[k] = v
	}
	e.mu.Unlock()
	pc := e.build(tag, &cp, refused)
	e.mu.Lock()
	if cur := e.servers[tag]; cur != nil {
		cur.page = pc
	}
	e.mu.Unlock()
}

// build makes a server's column (no lock held).
func (e *contentEngine) build(tag string, sc *serverContent, refused map[string]string) pageContent {
	pc := pageContent{State: contentReady}
	if sc.fetching {
		pc.State = contentFetching
	}
	if sc.err != "" {
		pc.State, pc.Error = contentFailed, capText(sc.err, itemWhyMax)
		return pc
	}
	b, ok := e.bm.Find(tag)
	if !ok || b.Tag != tag {
		pc.State, pc.Error = contentFailed, "The server isn't in the list any more."
		return pc
	}
	choice, err := LoadContentChoice(e.l, b.Address)
	if err != nil {
		pc.State, pc.Error = contentFailed, capText(cleanLine(err.Error()), itemWhyMax)
		return pc
	}
	folder, _ := mapc.ReadFolder(MapsDir(e.exeDir))
	v := contentView{thisPC: tag == ThisPCTag, facts: sc.facts, maps: sc.maps, mapsServed: sc.maps != nil,
		skins: sc.skins, skinsServed: sc.skins != nil, folder: folder, skinsDir: SkinsDir(e.exeDir), copy: e.l.ClientCopy(),
		choice: choice, mapsOff: e.md == nil, skinsOff: e.sd == nil, refused: refused}
	if e.named != nil {
		v.named = func(name string) bool { return e.named(tag, name) }
	}
	pc.Maps, pc.Skins, pc.Counted = buildContent(v)
	var notes []string
	if !v.thisPC && sc.mapsNote != "" && len(pc.Maps) > 0 {
		notes = append(notes, sc.mapsNote)
	}
	if !v.thisPC && sc.maps == nil && sc.skins == nil {
		notes = append(notes, "This server lists no content.")
	}
	pc.Note = strings.Join(notes, " ")
	if e.room != nil {
		if base, room, err := e.room(); err == nil {
			pc.Room = &pageRoom{Used: mapsOn(pc.Maps), Room: max(room, 0), Base: base}
		}
	}
	return pc
}

// mapsOn counts the maps switched on.
func mapsOn(items []pageItem) int {
	n := 0
	for _, it := range items {
		if it.On {
			n++
		}
	}
	return n
}

// Switch sets one item's switch for a server (POST /api/switch) and stores it in launcher.json at once.
func (e *contentEngine) Switch(tag, kind, name string, on bool) error {
	b, ok := e.bm.Find(tag)
	if !ok || b.Tag != tag {
		return callErr(http.StatusNotFound, "No server %q in the list.", capText(tag, 20))
	}
	if kind != "map" && kind != "skin" {
		return callErr(http.StatusBadRequest, "A switch is for a map or a skin.")
	}
	if !launcherNameRE.MatchString(name) {
		return callErr(http.StatusBadRequest, "No map or skin is called that.")
	}
	if kind == "skin" && e.sd == nil && tag != ThisPCTag {
		if _, delivered, err := skinset.Delivered(filepath.Join(SkinsDir(e.exeDir), name)); delivered || err != nil ||
			!isDir(filepath.Join(SkinsDir(e.exeDir), name)) {
			return callErr(http.StatusConflict, "Skin downloads are off (skin_download = off in Start-Client.ini): "+
				"a server's skins stay off.")
		}
	}
	choice, err := LoadContentChoice(e.l, b.Address)
	if err != nil {
		return callErr(http.StatusConflict, "%v", err)
	}
	m := map[string]bool{}
	from := choice.Maps
	if kind == "skin" {
		from = choice.Skins
	}
	for k, v := range from {
		if !strings.EqualFold(k, name) {
			m[k] = v
		}
	}
	m[name] = on
	if kind == "map" {
		choice.Maps = m
	} else {
		choice.Skins = m
	}
	if err := SaveContentChoice(e.l, b.Address, choice); err != nil {
		return fmt.Errorf("The switch couldn't be stored: %v", err)
	}
	e.say("%s %s switched %s for %s", kind, name, map[bool]string{true: "on", false: "off"}[on], tag)
	e.rebuild(tag)
	return nil
}

// Cancel ends Play's downloads (POST /api/play/cancel).
func (e *contentEngine) Cancel() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.stop == nil || e.stopped {
		return callErr(http.StatusConflict, "No download runs.")
	}
	e.stopped = true
	close(e.stop)
	return nil
}

// progress records a download's bytes.
func (e *contentEngine) progress(kind, key, title string, done, size int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	d := e.dlIndex[kind+":"+key]
	if d == nil {
		d = &pageDownload{Kind: kind, Title: title, State: "downloading"}
		if e.dlIndex == nil {
			e.dlIndex = map[string]*pageDownload{}
		}
		e.dlIndex[kind+":"+key] = d
		e.dls = append(e.dls, d)
	}
	d.Done, d.Size = done, size
}

// result records an item's delivery: a refusal shows on its row until a later Play brings it.
func (e *contentEngine) result(kind, key, name string, ok bool, why string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.refused == nil {
		e.refused = map[string]string{}
	}
	if ok {
		delete(e.refused, kind+":"+strings.ToLower(name))
	} else {
		e.refused[kind+":"+strings.ToLower(name)] = capText(cleanLine(why), itemWhyMax)
	}
	if d := e.dlIndex[kind+":"+key]; d != nil {
		d.State = map[bool]string{true: "done", false: "failed"}[ok]
	}
}

// mapNames are the offered maps' names by tag: the server's list's, else the maps folder's package with that tag.
func mapNames(facts map[string]string, list map[string]mapdist.Entry, folder []mapc.Package) map[string]string {
	out := map[string]string{}
	versions := tunnel.FactMapVersions(facts)
	tags, _ := tunnel.FactMapTags(facts)
	for _, tag := range tags {
		if _, ok := versions[tag]; !ok {
			continue
		}
		if e, ok := list[tag]; ok {
			out[tag] = e.Name
		} else if p := folderByTag(folder, tag); p != nil {
			out[tag] = p.Map.Name
		}
	}
	return out
}

// play gets Play's content for the server b: its lists afresh, the slot check (before any download), the downloads of
// what is switched on and missing (per-item progress, no time limit, Cancel), then the setup's selection.
func (e *contentEngine) play(b Bookmark, out io.Writer) (ContentSetup, error) {
	e.mu.Lock()
	e.dls, e.dlIndex = nil, nil
	e.mu.Unlock()
	choice, err := LoadContentChoice(e.l, b.Address)
	if err != nil {
		return ContentSetup{}, err
	}
	name := displayName(b)
	downloads := e.sd != nil
	folder, _ := mapc.ReadFolder(MapsDir(e.exeDir))
	if b.Tag == ThisPCTag {
		var offered []string
		for _, p := range folder {
			offered = append(offered, p.Map.Name)
		}
		if err := e.checkRoom(name, offered, choice); err != nil {
			return ContentSetup{}, err
		}
		e.fetch(b.Tag)
		return PlayerContentSetup(e.exeDir, skinset.Set{Server: ThisPCName}, offered, choice, downloads)
	}
	c := e.config()
	c.Out = out
	f := newFetchFront(c)
	known, trusted := f.trustedPin(b)
	if !trusted {
		return ContentSetup{}, fmt.Errorf("%s shows a key you haven't trusted yet: review it first", name)
	}
	sc := &serverContent{}
	names := map[string]string{}
	titles := func(kind, key string) string { // a download's title on the page
		if kind == "map" {
			if p := folderByTag(folder, key); p != nil {
				return capText(cleanLine(p.Label.Display), itemTitleMax)
			}
			return firstNonEmpty(names[key], "~#"+key)
		}
		if isDir(filepath.Join(SkinsDir(e.exeDir), key)) && !skinDelivered(filepath.Join(SkinsDir(e.exeDir), key)) {
			return key
		}
		if e.named != nil && e.named(b.Tag, key) {
			return key
		}
		return "A custom skin"
	}
	if e.md != nil {
		m := *e.md
		m.Want = func(tag string) bool { n, ok := names[tag]; return ok && choice.MapOn(n) }
		m.Progress = func(tag string, done, size int64) { e.progress("map", tag, titles("map", tag), done, size) }
		m.Done = func(r mapdist.Result) {
			ok := r.Status == mapdist.Installed || r.Status == mapdist.Present
			e.result("map", r.Tag, firstNonEmpty(r.Name, names[r.Tag], r.Tag), ok, errText(r.Err))
		}
		m.Notify = func(line string) { fmt.Fprintf(out, "  maps     %s\n", cleanLine(line)) }
		c.Map = &m
	}
	if e.sd != nil {
		s := *e.sd
		s.Want = choice.SkinOn
		s.Progress = func(skin string, done, size int64) { e.progress("skin", skin, titles("skin", skin), done, size) }
		s.Done = func(r skindist.Result) {
			ok := r.Status == skindist.Installed || r.Status == skindist.Present
			e.result("skin", r.Name, r.Name, ok, errText(r.Err))
		}
		s.Notify = func(line string) { fmt.Fprintf(out, "  skins    %s\n", cleanLine(line)) }
		c.Skin = &s
	}
	fmt.Fprintf(out, "Asking %s for its maps and skins:\n", name)
	fc, err := openFetch(c, f, b, known)
	if err != nil {
		return ContentSetup{}, err
	}
	e.fetchLists(b, sc, fc)
	for k, v := range mapNames(sc.facts, sc.maps, folder) {
		names[k] = v
	}
	var offered []string
	for _, tag := range sortedKeys(names) {
		offered = append(offered, names[tag])
	}
	e.mu.Lock()
	if e.servers == nil {
		e.servers = map[string]*serverContent{}
	}
	if old := e.servers[b.Tag]; old != nil {
		sc.page = old.page
	}
	e.servers[b.Tag] = sc
	e.mu.Unlock()
	if err := e.checkRoom(name, offered, choice); err != nil {
		fc.Close()
		e.rebuild(b.Tag)
		return ContentSetup{}, err
	}
	stop := make(chan struct{})
	e.mu.Lock()
	e.stop, e.stopped = stop, false
	e.mu.Unlock()
	_, _ = fc.deliver(0, stop)
	e.mu.Lock()
	stopped := e.stopped
	e.stop = nil
	e.mu.Unlock()
	e.rebuild(b.Tag)
	if stopped {
		return ContentSetup{}, errPlayCancelled
	}
	srv := skinset.Set{Server: b.Tag + " (" + b.Gateway() + ")"} // as the delivery names it (front_skindist.go)
	for _, s := range sc.skins {
		srv.Skins = append(srv.Skins, skinset.Skin{Name: s.Name, Version: s.Version})
	}
	return PlayerContentSetup(e.exeDir, srv, offered, choice, downloads)
}

// played builds a server's column again after Play's setup (the folders and the copy changed).
func (e *contentEngine) played(tag string) { e.rebuild(tag) }

// checkRoom refuses a set of maps the copy can't hold, with the numbers (before anything is downloaded; the setup's
// own check, setup.stepMapSet, says the same).
func (e *contentEngine) checkRoom(server string, offered []string, choice ContentChoice) error {
	if e.room == nil {
		return nil
	}
	n := 0
	for _, m := range offered {
		if choice.MapOn(m) {
			n++
		}
	}
	base, room, err := e.room()
	if err != nil || n <= room {
		return err
	}
	room = max(room, 0)
	return fmt.Errorf("%d maps are switched on for %s, but your game has room for %d: switch %d off (the game holds %d "+
		"archives at most; %d are its own and this release's, %d stay free for the game's downloads)", n, server, room,
		n-room, setup.ArchiveSlots, base, setup.FreeArchiveSlots)
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func skinDelivered(dir string) bool {
	_, ok, _ := skinset.Delivered(dir)
	return ok
}

// folderByTag is the maps folder's package with the tag (nil: none).
func folderByTag(folder []mapc.Package, tag string) *mapc.Package {
	for i := range folder {
		if strings.EqualFold(folder[i].Map.Tag, tag) {
			return &folder[i]
		}
	}
	return nil
}

// deliveredMapVersion is the version a delivered map package's marker names (false: none).
func deliveredMapVersion(dir string) ([32]byte, bool) {
	var v [32]byte
	b, err := os.ReadFile(filepath.Join(dir, mapdist.MarkerFile))
	if err != nil || len(b) > 16<<10 {
		return v, false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if h, ok := strings.CutPrefix(strings.TrimSpace(line), "version "); ok {
			if raw, err := hex.DecodeString(h); err == nil && len(raw) == 32 {
				copy(v[:], raw)
				return v, true
			}
		}
	}
	return v, false
}

// skinLabel is a skin package's title and one-line description (skin.json's title and short; "" when unreadable),
// cleaned and capped.
func skinLabel(dir string) (title, about string) {
	b, err := os.ReadFile(filepath.Join(dir, "skin.json"))
	if err != nil || len(b) > 64<<10 {
		return "", ""
	}
	var s struct {
		Title string `json:"title"`
		Short string `json:"short"`
	}
	if json.NewDecoder(bytes.NewReader(b)).Decode(&s) != nil {
		return "", ""
	}
	return capText(cleanLine(strings.TrimSpace(s.Title)), itemTitleMax), capText(cleanLine(strings.TrimSpace(s.Short)), itemAboutMax)
}

// lanesText is a map's one line: its lanes.
func lanesText(p *mapc.Package) string {
	n := len(p.Map.Lanes)
	if n == 1 {
		return "1 lane"
	}
	return fmt.Sprintf("%d lanes", n)
}

// contentView is what a server's column is made of.
type contentView struct {
	thisPC      bool
	facts       map[string]string
	maps        map[string]mapdist.Entry
	mapsServed  bool
	skins       []skindist.Entry
	skinsServed bool
	folder      []mapc.Package
	skinsDir    string
	copy        string
	choice      ContentChoice
	mapsOff     bool // map_download = off
	skinsOff    bool // skin_download = off
	refused     map[string]string
	named       func(name string) bool // nil: no account known
}

// buildContent makes the rows: the offered maps in the facts' order (This PC: the maps folder's packages), then the
// server's skins in its list's order and the player's own packages it doesn't name; counted are the skins shown without
// their names (LOGINNOTE2's rule: named only when the account may use or buy them; no account known: none).
func buildContent(v contentView) (maps, skins []pageItem, counted int) {
	maps, skins = []pageItem{}, []pageItem{}
	data := filepath.Join(v.copy, "game", "Data")
	if v.thisPC {
		for i := range v.folder {
			p := &v.folder[i]
			it := pageItem{Kind: "map", Name: p.Map.Name, Title: capText(cleanLine(p.Label.Display), itemTitleMax),
				About: lanesText(p), State: itemOwn, On: v.choice.MapOn(p.Map.Name), Named: true}
			if from, ok := mapdist.DeliveredFrom(p.Dir); ok {
				it.State = itemInstalled
				if from != "" {
					it.About = capText(cleanLine(it.About+" · from "+from), itemAboutMax)
				}
			}
			if !it.On {
				it.State = itemOff
			}
			maps = append(maps, it)
		}
	} else {
		versions := tunnel.FactMapVersions(v.facts)
		tags, _ := tunnel.FactMapTags(v.facts)
		for _, tag := range tags {
			ver, ok := versions[tag]
			if !ok {
				continue // the game's own maps (no version): no switch
			}
			maps = append(maps, mapItem(v, tag, ver, data))
		}
	}
	listed := map[string]bool{}
	if !v.thisPC {
		for _, e := range v.skins {
			listed[e.Name] = true
			it := skinItem(v, e)
			if !it.Named {
				counted++
			}
			skins = append(skins, it)
		}
	}
	ents, _ := os.ReadDir(v.skinsDir)
	for _, d := range ents {
		dir := filepath.Join(v.skinsDir, d.Name())
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") || listed[d.Name()] || skinDelivered(dir) ||
			!launcherNameRE.MatchString(d.Name()) {
			continue
		}
		title, about := skinLabel(dir)
		skins = append(skins, pageItem{Kind: "skin", Name: d.Name(), Title: firstNonEmpty(title, d.Name()),
			About: firstNonEmpty(about, "Your own skin package: always in your game"), State: itemOwn, On: true,
			Locked: true, Named: true})
	}
	return maps, skins, counted
}

// mapItem is an offered map's row.
func mapItem(v contentView, tag string, ver [32]byte, data string) pageItem {
	it := pageItem{Kind: "map", Name: tag, Named: true}
	p := folderByTag(v.folder, tag)
	e, inList := v.maps[tag]
	switch {
	case inList:
		it.Name, it.Size = e.Name, e.Size
	case p != nil:
		it.Name = p.Map.Name
	}
	it.Title = it.Name
	it.About = "Not in your maps folder yet"
	if p != nil {
		it.Title, it.About = capText(cleanLine(p.Label.Display), itemTitleMax), lanesText(p)
	}
	it.On = v.choice.MapOn(it.Name)
	why := v.refused["map:"+strings.ToLower(it.Name)]
	switch {
	case !it.On:
		it.State = itemOff
	case why != "":
		it.State, it.Why = itemRefused, why
	case p == nil && !inList:
		it.State, it.Why = itemRefused, "This server doesn't hand it out: copy its map package into your maps folder."
	case p == nil && v.mapsOff:
		it.State, it.Why = itemRefused, "Map downloads are off (map_download = off in Start-Client.ini)."
	case p == nil:
		it.State = itemDownload
	case !mapdist.Delivered(p.Dir):
		it.State = itemOwn
		if got := tunnel.ReadInstalledMaps(data, p.Label.Archive); len(got) == 1 && got[0].SHA256 != ver {
			it.Why = "Your own package in another version than the server's: its games on this map refuse you."
		}
	default:
		if have, ok := deliveredMapVersion(p.Dir); ok && have == ver {
			it.State = itemInstalled
		} else if v.mapsOff || !inList {
			it.State, it.Why = itemRefused, "Another version is in your maps folder, and this one can't be downloaded."
		} else {
			it.State = itemUpdate
		}
	}
	return it
}

// skinItem is a server's skin's row.
func skinItem(v contentView, e skindist.Entry) pageItem {
	it := pageItem{Kind: "skin", Name: e.Name, Size: e.Size}
	dir := filepath.Join(v.skinsDir, e.Name)
	exists := isDir(dir)
	m, delivered, _ := skinset.Delivered(dir)
	own := exists && !delivered
	it.Named = own || (v.named != nil && v.named(e.Name))
	if it.Named {
		title, about := "", ""
		if exists {
			title, about = skinLabel(dir)
		}
		it.Title, it.About = firstNonEmpty(title, e.Name), about
	} else {
		it.About = "One of this server's skins" // the launcher doesn't learn which of them the account may use
	}
	it.On = v.choice.SkinOn(e.Name)
	why := v.refused["skin:"+strings.ToLower(e.Name)]
	switch {
	case v.skinsOff && !own:
		it.On, it.Locked, it.State = false, true, itemOff
		it.Why = "Skin downloads are off (skin_download = off in Start-Client.ini)."
	case !it.On:
		it.State = itemOff
	case why != "":
		it.State, it.Why = itemRefused, why
	case own:
		it.State = itemOwn
	case !exists:
		it.State = itemDownload
	case m.Version == e.Version:
		it.State = itemInstalled
	default:
		it.State = itemUpdate
	}
	return it
}

// ContentRefresh asks the server's list again (POST /api/content/refresh; tag "": the selected one).
func (a *launcherApp) ContentRefresh(tag string) error {
	s, err := a.contentServer(tag)
	if err != nil {
		return err
	}
	return a.game.content.Refresh(s)
}

// ContentSwitch sets an item's switch (POST /api/switch).
func (a *launcherApp) ContentSwitch(tag, kind, name string, on bool) error {
	s, err := a.contentServer(tag)
	if err != nil {
		return err
	}
	return a.failed(a.game.content.Switch(s.Tag, kind, name, on))
}

// CancelPlay ends Play's downloads (POST /api/play/cancel).
func (a *launcherApp) CancelPlay() error {
	if a.game.content == nil {
		return callErr(http.StatusConflict, "No download runs.")
	}
	a.logf("Cancel pressed")
	return a.game.content.Cancel()
}

// contentServer is the server a content call names (""; the selected one).
func (a *launcherApp) contentServer(tag string) (pageServer, error) {
	if a.game.content == nil {
		return pageServer{}, callErr(http.StatusNotImplemented, "Not in this version of the launcher.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state == launcherQuitting {
		return pageServer{}, callErr(http.StatusConflict, "The launcher is quitting.")
	}
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" {
		tag = a.selected
	}
	s, ok := a.server(tag)
	if !ok {
		return pageServer{}, callErr(http.StatusNotFound, "No server %q in the list.", capText(tag, 20))
	}
	return s, nil
}

// contentSwitchCall is POST /api/switch's body.
type contentSwitchCall struct {
	Tag  string `json:"tag"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	On   *bool  `json:"on"`
}

// parseSwitch reads POST /api/switch's body.
func parseSwitch(body []byte) (contentSwitchCall, error) {
	var c contentSwitchCall
	if err := json.Unmarshal(body, &c); err != nil || c.On == nil {
		return c, callErr(http.StatusBadRequest, "A switch needs tag, kind, name and on.")
	}
	return c, nil
}
