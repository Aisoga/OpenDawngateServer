package launcher

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawngate/server/cmd/assets"
	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/modc"
)

// The launcher's pictures (LAUNCH6a): the game's art from the player's own copy, the skins' cards
// and the project's emblem; with the copy's art also its login music (LOGINMUSIC, launchermusic.go).
//
//   - The copy's art (gamecontent.WriteLauncherArt): the main page's backdrop, the Starting screen's and the shapers'
//     portraits, extracted into <Dawngate-Data>\launcher\art when the launcher starts and the folder isn't the copy's
//     (art.json's stamp), off the page's goroutine; the page shows them once GET /api/state's art says so and keeps
//     its plain look until then, without a copy (the first start) and when the extraction fails. Never in the release.
//   - A skin's card: the skins folder's <skin>\card.png (a server's package: untrusted) decoded and encoded anew as
//     the front's item icons are (cleanPNG: at most 256 KB, 256 x 256), else the portrait of the shaper its skin.json
//     names, else nothing (the page's glyph stays).
//   - The emblem: server/cmd/assets' emblem.svg or emblem.png when the repository holds one (the project's own mark,
//     embedded); without it the page shows the wordmark alone.
//
// Every picture is served under the page's guard (launcherPage.ServeHTTP) with a fixed type, nosniff and CORP
// same-origin; static files need no token (they hold nothing private).

const (
	launcherArtFileMax = 8 << 20 // a backdrop, portrait or music file served
	launcherCardsMax   = 64      // skin cards kept in memory
	launcherArtWait    = 30 * time.Second
)

// launcherArt is the launcher's pictures from the player's copy.
type launcherArt struct {
	dir      string // <Dawngate-Data>\launcher\art
	copy     string // the player copy (its Dawngate folder)
	skinsDir string // the skins folder beside the programs
	modsDir  string // the mods folder beside the programs (MOD6: a mod's card; "": none)

	// make is gamecontent.WriteLauncherArt (a test replaces it)
	make func(gameDir, dir string, stop <-chan struct{}) (*gamecontent.LauncherArtInfo, error)

	once sync.Once
	stop chan struct{}
	done chan struct{} // closed when the extraction ended (or never started)

	mu    sync.Mutex
	info  *gamecontent.LauncherArtInfo // nil: no art (yet)
	cards map[string]artCard
}

// artCard is a skin's re-encoded card, by its card.png's size and time.
type artCard struct {
	size int64
	mod  time.Time
	png  []byte
}

func newLauncherArt(dir, copy, skinsDir string) *launcherArt {
	return &launcherArt{dir: dir, copy: copy, skinsDir: skinsDir, make: gamecontent.WriteLauncherArt,
		stop: make(chan struct{}), done: make(chan struct{}), cards: map[string]artCard{}}
}

// start makes the art current off the caller's goroutine: a current folder is used as it is (about 10 ms), else the
// pictures are extracted anew (about a second for build 854). Its lines go to logf.
func (a *launcherArt) start(logf func(string, ...any)) {
	if a == nil {
		return
	}
	a.once.Do(func() {
		go func() {
			defer close(a.done)
			defer func() {
				if p := recover(); p != nil {
					logf("art from the game copy: %v (the page keeps its plain look)", p)
				}
			}()
			if a.copy == "" || !gamecontent.IsGameDir(a.copy) {
				return
			}
			if gamecontent.LauncherArtCurrent(a.copy, a.dir) {
				a.load(gamecontent.ReadLauncherArt(a.dir))
				return
			}
			t0 := time.Now()
			info, err := a.make(a.copy, a.dir, a.stop)
			if err != nil {
				logf("art from the game copy: %v (the page keeps its plain look)", err)
				return
			}
			logf("art from the game copy: %s in %v", artSummary(info), time.Since(t0).Round(time.Millisecond))
			a.load(info)
		}()
	})
}

func artSummary(i *gamecontent.LauncherArtInfo) string {
	var parts []string
	if i.Backdrop {
		parts = append(parts, "the backdrop")
	}
	if i.Starting {
		parts = append(parts, "the Starting screen's")
	}
	return strings.Join(append(parts, fmt.Sprintf("%d portraits", len(i.Portraits))), ", ")
}

func (a *launcherArt) load(info *gamecontent.LauncherArtInfo) {
	a.mu.Lock()
	a.info = info
	a.mu.Unlock()
}

// wait waits for the extraction (Play's setup and the end of the launcher wait, so nothing reads the copy or writes
// the folder then); at most launcherArtWait.
func (a *launcherArt) wait() {
	if a == nil {
		return
	}
	a.once.Do(func() { close(a.done) }) // never started: nothing to wait for
	t := time.NewTimer(launcherArtWait)
	defer t.Stop()
	select {
	case <-a.done:
	case <-t.C:
	}
}

// end stops an extraction that runs and waits for it.
func (a *launcherArt) end() {
	if a == nil {
		return
	}
	select {
	case <-a.stop:
	default:
		close(a.stop)
	}
	a.wait()
}

// pageArt is GET /api/state's art: what of the copy's art the page may show.
type pageArt struct {
	Backdrop bool `json:"backdrop"` // /art/backdrop.jpg
	Starting bool `json:"starting"` // /art/starting.jpg
	Music    bool `json:"music"`    // /art/login_music.ogg
	// Portraits are /art/portraits/<class>.png by every name a shaper is known by (lower case letters and digits:
	// its class without PC_, its display name, its default skin's key)
	Portraits map[string]string `json:"portraits"`
}

// state is the page's art (nil: none).
func (a *launcherArt) state() *pageArt {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	info := a.info
	a.mu.Unlock()
	if info == nil {
		return nil
	}
	p := &pageArt{Backdrop: info.Backdrop, Starting: info.Starting, Music: info.Music, Portraits: map[string]string{}}
	for _, s := range info.Portraits {
		for _, k := range s.Keys {
			if _, ok := p.Portraits[k]; !ok {
				p.Portraits[k] = "art/portraits/" + s.Class + ".png"
			}
		}
	}
	return p
}

// serve answers GET /art/...: false when the path isn't the art's.
func (a *launcherArt) serve(w http.ResponseWriter, r *http.Request) bool {
	if !strings.HasPrefix(r.URL.Path, "/art/") {
		return false
	}
	var body []byte
	typ := "image/png"
	if a != nil {
		a.mu.Lock()
		info := a.info
		a.mu.Unlock()
		rest := strings.TrimPrefix(r.URL.Path, "/art/")
		switch {
		case strings.HasPrefix(rest, "mods/") && strings.HasSuffix(rest, ".png"): // the mods folder's, not the copy's art
			body = a.modCard(strings.TrimSuffix(strings.TrimPrefix(rest, "mods/"), ".png"))
		case info == nil:
		case rest == gamecontent.LauncherBackdrop && info.Backdrop, rest == gamecontent.LauncherStarting && info.Starting:
			body, typ = a.file(rest), "image/jpeg"
		case rest == gamecontent.LauncherMusic && info.Music: // ServeContent answers the audio element's ranges
			body, typ = a.file(rest), "audio/ogg"
		case strings.HasPrefix(rest, "portraits/"):
			body = a.portrait(info, strings.TrimSuffix(strings.TrimPrefix(rest, "portraits/"), ".png"), rest)
		case strings.HasPrefix(rest, "skins/") && strings.HasSuffix(rest, ".png"):
			body = a.skinCard(info, strings.TrimSuffix(strings.TrimPrefix(rest, "skins/"), ".png"))
		}
	}
	if body == nil {
		http.NotFound(w, r)
		return true
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
	return true
}

// file is a file of the art folder (nil: none, or larger than a picture).
func (a *launcherArt) file(rel string) []byte {
	f := filepath.Join(a.dir, filepath.FromSlash(rel))
	st, err := os.Lstat(f)
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || st.Size() > launcherArtFileMax {
		return nil
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	return b
}

// portrait is a listed shaper's portrait (rest is its path under /art/).
func (a *launcherArt) portrait(info *gamecontent.LauncherArtInfo, class, rest string) []byte {
	if !gamecontent.LauncherClassRE.MatchString(class) {
		return nil
	}
	for _, p := range info.Portraits {
		if p.Class == class {
			return a.file(rest)
		}
	}
	return nil
}

// modCard is a mod's card.png for its row (MOD6), re-encoded as the skins' cards are (nil: none, or not a mod id).
func (a *launcherArt) modCard(id string) []byte {
	if !moddist.ValidID(id) || a.modsDir == "" {
		return nil
	}
	return a.cleanCard("mod:"+id, filepath.Join(a.modsDir, id, "card.png"), modc.MaxCardBytes, modc.MaxCardSide)
}

// withMods gives the art the mods folder for the mods' cards.
func (a *launcherArt) withMods(dir string) *launcherArt {
	a.modsDir = dir
	return a
}

// cleanCard is a card file re-encoded (cleanPNGSide), kept by key while its size and time stay (nil: none, over max
// bytes or side pixels a side, not a picture).
func (a *launcherArt) cleanCard(key, card string, max int64, side int) []byte {
	st, err := os.Lstat(card)
	if err != nil || !st.Mode().IsRegular() || st.Size() > max {
		return nil
	}
	a.mu.Lock()
	c, ok := a.cards[key]
	a.mu.Unlock()
	if ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
		return c.png
	}
	raw, err := os.ReadFile(card)
	if err != nil {
		return nil
	}
	clean, err := cleanPNGSide(raw, side)
	if err != nil {
		return nil
	}
	a.mu.Lock()
	if len(a.cards) >= launcherCardsMax {
		a.cards = map[string]artCard{}
	}
	a.cards[key] = artCard{size: st.Size(), mod: st.ModTime(), png: clean}
	a.mu.Unlock()
	return clean
}

// skinCard is a skin's picture for its row: its card.png re-encoded, else its shaper's portrait (nil: neither).
func (a *launcherArt) skinCard(info *gamecontent.LauncherArtInfo, name string) []byte {
	if !launcherNameRE.MatchString(name) || a.skinsDir == "" {
		return nil
	}
	dir := filepath.Join(a.skinsDir, name)
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return nil
	}
	card := filepath.Join(dir, "card.png")
	if st, err := os.Lstat(card); err == nil && st.Mode().IsRegular() && st.Size() <= iconMaxBytes {
		a.mu.Lock()
		c, ok := a.cards[name]
		a.mu.Unlock()
		if ok && c.size == st.Size() && c.mod.Equal(st.ModTime()) {
			return c.png
		}
		if raw, err := os.ReadFile(card); err == nil {
			if clean, err := cleanPNG(raw); err == nil {
				a.mu.Lock()
				if len(a.cards) >= launcherCardsMax {
					a.cards = map[string]artCard{}
				}
				a.cards[name] = artCard{size: st.Size(), mod: st.ModTime(), png: clean}
				a.mu.Unlock()
				return clean
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "skin.json"))
	if err != nil || len(b) > 64<<10 {
		return nil
	}
	var s struct {
		Shaper string `json:"shaper"`
	}
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	if class := info.PortraitFor(s.Shaper); class != "" {
		return a.file("portraits/" + class + ".png")
	}
	return nil
}

// emblemFS is where the emblem is looked for (a test replaces it).
var emblemFS fs.FS = assets.FS

// emblem is the project's emblem from server/cmd/assets (nil: the repository holds none) with its type.
func emblem() ([]byte, string) {
	for _, e := range []struct{ name, typ string }{{"emblem.svg", "image/svg+xml"}, {"emblem.png", "image/png"}} {
		if b, err := fs.ReadFile(emblemFS, e.name); err == nil && len(b) > 0 {
			return b, e.typ
		}
	}
	return nil, ""
}

// serveEmblem answers GET /emblem: the emblem, or 404 (the page shows the wordmark alone).
func serveEmblem(w http.ResponseWriter, r *http.Request) {
	b, typ := emblem()
	if b == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b))
}
