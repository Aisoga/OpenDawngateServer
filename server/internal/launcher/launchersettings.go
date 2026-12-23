package launcher

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/setup"
)

// The launcher's settings (M49): what the window's X does, the start with Windows, and
// which notifications the player wants. They are kept in <Dawngate-Data>\launcher\settings.json; what the player never
// set stays out of the file, so a later version may still choose its default. The start with Windows is Windows' own
// setting (autostart.go) and isn't in the file.

// launcherSettingsFile is the settings' file in <Dawngate-Data>\launcher.
const launcherSettingsFile = "settings.json"

// What the window's X does without a game (launcherPrefs.Close; "": not asked yet).
const (
	closeToTray = "tray"
	closeQuits  = "quit"
)

// noteKind is a kind of notification. Every kind has its switch in the settings: the page and the tests go through
// noteKinds, and a notification of a kind that isn't in it is never shown (launcherNotes.may).
type noteKind struct {
	ID    string
	Label string
	Help  string
	On    bool // without the player's choice; what a server sends is off: the player asks for it
	Calls bool // a server sends it: listened for (listen.go) under the id the server knows it by
}

// The kinds' ids.
const (
	noteMatch  = "match"  // the match the player waits for starts
	noteCustom = "custom" // a custom game's creator calls players
	noteQueue  = "queue"  // somebody waits in the PvP queue
)

// noteKinds are the notifications there are, in the settings' order.
var noteKinds = []noteKind{
	{ID: noteMatch, Label: "Your match is starting", Help: "While the game is behind other windows.", On: true},
	{ID: noteCustom, Label: "Players wanted for a custom game", Help: "When somebody in a custom game lobby calls for players.",
		Calls: true},
	{ID: noteQueue, Label: "Somebody waits in the PvP queue", Help: "When a player starts to queue for a PvP match.", Calls: true},
}

func noteKindOf(id string) (noteKind, bool) {
	for _, k := range noteKinds {
		if k.ID == id {
			return k, true
		}
	}
	return noteKind{}, false
}

// launcherPrefs is the settings' file.
type launcherPrefs struct {
	Close  string          `json:"close,omitempty"`
	Notes  *bool           `json:"notifications,omitempty"`
	Sound  *bool           `json:"sound,omitempty"`
	Kinds  map[string]bool `json:"kinds,omitempty"`
	Muted  []string        `json:"muted_servers,omitempty"` // by address, as their folders
	Paused int64           `json:"paused_until,omitempty"`  // Unix seconds
}

// launcherSettings keeps them.
type launcherSettings struct {
	file string
	auto *autostart       // the start with Windows (nil: not offered)
	now  func() time.Time // nil: time.Now

	mu      sync.Mutex
	read    bool
	p       launcherPrefs
	changed []func() // called after each change, without the lock
}

func newLauncherSettings(file string, auto *autostart) *launcherSettings {
	return &launcherSettings{file: file, auto: auto}
}

// launcherSettingsFor are this start's settings; in a test lane the start with Windows is a value nothing reads.
func launcherSettingsFor(o IO, l setup.Layout, test bool) *launcherSettings {
	return newLauncherSettings(filepath.Join(l.Root, "launcher", launcherSettingsFile),
		newAutostart(filepath.Join(o.ExeDir, "Start-Client.exe"), test))
}

func (s *launcherSettings) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// load reads the file once (under s.mu). A file that doesn't parse counts as none; the next change replaces it.
func (s *launcherSettings) load() {
	if s.read {
		return
	}
	s.read = true
	b, err := os.ReadFile(s.file)
	if err != nil || len(b) > 64<<10 {
		return
	}
	var p launcherPrefs
	if json.Unmarshal(b, &p) == nil {
		if p.Close != closeToTray && p.Close != closeQuits {
			p.Close = ""
		}
		s.p = p
	}
}

// change changes the settings and keeps them; an error is the file's (they hold for this run anyway).
func (s *launcherSettings) change(f func(p *launcherPrefs)) error {
	s.mu.Lock()
	s.load()
	f(&s.p)
	b, err := json.MarshalIndent(s.p, "", "  ")
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(s.file), 0o755); err == nil {
			tmp := s.file + ".new"
			if err = os.WriteFile(tmp, append(b, '\n'), 0o600); err == nil {
				err = os.Rename(tmp, s.file)
			}
		}
	}
	tell := slices.Clone(s.changed)
	s.mu.Unlock()
	for _, f := range tell {
		f()
	}
	return err
}

// onChange calls f after each change.
func (s *launcherSettings) onChange(f func()) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.changed = append(s.changed, f)
	s.mu.Unlock()
}

func (s *launcherSettings) get() launcherPrefs {
	if s == nil {
		return launcherPrefs{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	p := s.p
	p.Muted = slices.Clone(p.Muted)
	kinds := map[string]bool{}
	for k, v := range p.Kinds {
		kinds[k] = v
	}
	p.Kinds = kinds
	return p
}

// onClose is what the window's X does ("": not asked yet).
func (s *launcherSettings) onClose() string { return s.get().Close }

func (p launcherPrefs) notesOn() bool { return p.Notes == nil || *p.Notes }
func (p launcherPrefs) soundOn() bool { return p.Sound == nil || *p.Sound }

func (p launcherPrefs) kindOn(k noteKind) bool {
	if on, ok := p.Kinds[k.ID]; ok {
		return on
	}
	return k.On
}

// silent reports whether no notification at all is shown now: all off, paused, or every kind off.
func (p launcherPrefs) silent(now time.Time) bool {
	_, paused := p.pausedUntil(now)
	return paused || !p.notesOn() || !p.anyKind()
}

func (p launcherPrefs) anyKind() bool { return slices.ContainsFunc(noteKinds, p.kindOn) }

func (p launcherPrefs) muted(address string) bool {
	return slices.ContainsFunc(p.Muted, func(a string) bool { return strings.EqualFold(a, address) })
}

func (p launcherPrefs) pausedUntil(now time.Time) (time.Time, bool) {
	t := time.Unix(p.Paused, 0)
	return t, p.Paused != 0 && t.After(now)
}

// pauseTimes are the pauses offered: for an hour, and until six in the next morning (until then an evening isn't over).
func pauseTime(what string, now time.Time) (time.Time, bool) {
	switch what {
	case "hour":
		return now.Add(time.Hour), true
	case "tomorrow":
		t := time.Date(now.Year(), now.Month(), now.Day(), 6, 0, 0, 0, now.Location())
		if !t.After(now) {
			t = time.Date(now.Year(), now.Month(), now.Day()+1, 6, 0, 0, 0, now.Location())
		}
		return t, true
	case "off":
		return time.Time{}, true
	}
	return time.Time{}, false
}

// pageSettings is the settings for the page (pageState.Settings; left out: a launcher without a tray icon, which has
// nothing to set).
type pageSettings struct {
	Close     string           `json:"close"` // "": the first X asks
	Autostart *bool            `json:"autostart,omitempty"`
	Notes     bool             `json:"notifications"`
	Sound     bool             `json:"sound"`
	Kinds     []pageNoteKind   `json:"kinds"`
	Servers   []pageNoteServer `json:"servers"` // whose calls are listened for
	Paused    string           `json:"paused"`  // until when, in words ("": not paused)
}

type pageNoteKind struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Help  string `json:"help"`
	On    bool   `json:"on"`
	Calls bool   `json:"calls"` // the question at the first X offers it
}

type pageNoteServer struct {
	Tag  string `json:"tag"`
	Name string `json:"name"`
	On   bool   `json:"on"`
	Line string `json:"line"` // why nothing comes from it now ("": it is listened to, or needs no word)
}

// page is the settings for the page; servers are those with a kept login, by their address (On is filled in here).
func (s *launcherSettings) page(servers []pageNoteServer, address func(tag string) string) *pageSettings {
	if s == nil {
		return nil
	}
	p, now := s.get(), s.clock()
	out := &pageSettings{Close: p.Close, Notes: p.notesOn(), Sound: p.soundOn(), Servers: []pageNoteServer{}}
	if s.auto != nil {
		on := s.auto.on()
		out.Autostart = &on
	}
	for _, k := range noteKinds {
		out.Kinds = append(out.Kinds, pageNoteKind{ID: k.ID, Label: k.Label, Help: k.Help, On: p.kindOn(k), Calls: k.Calls})
	}
	for _, sv := range servers {
		sv.On = !p.muted(address(sv.Tag))
		out.Servers = append(out.Servers, sv)
	}
	if t, ok := p.pausedUntil(now); ok {
		out.Paused = pausedText(t, now)
	}
	return out
}

func pausedText(t, now time.Time) string {
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return "until " + t.Format("15:04")
	}
	return "until tomorrow, " + t.Format("15:04")
}

// settingsChange is POST /api/settings' body: what is there is changed.
type settingsChange struct {
	Close     *string `json:"close"`
	Autostart *bool   `json:"autostart"`
	Notes     *bool   `json:"notifications"`
	Sound     *bool   `json:"sound"`
	Pause     *string `json:"pause"` // hour, tomorrow, off
	Kind      *struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	} `json:"kind"`
	Kinds  map[string]bool `json:"kinds"` // several at once
	Server *struct {
		Tag string `json:"tag"`
		On  bool   `json:"on"`
	} `json:"server"`
}

// SetSettings changes the launcher's settings (POST /api/settings, the tray icon's menu).
func (a *launcherApp) SetSettings(c settingsChange) error {
	s := a.settings
	if s == nil {
		return callErr(http.StatusConflict, "This launcher keeps no settings.")
	}
	if c.Close != nil && *c.Close != closeToTray && *c.Close != closeQuits {
		return callErr(http.StatusBadRequest, "close is %s or %s.", closeToTray, closeQuits)
	}
	kinds := map[string]bool{}
	for id, on := range c.Kinds {
		kinds[id] = on
	}
	if c.Kind != nil {
		kinds[c.Kind.ID] = c.Kind.On
	}
	for id := range kinds {
		if _, ok := noteKindOf(id); !ok {
			return callErr(http.StatusNotFound, "No notification %q.", capText(cleanLine(id), 20))
		}
	}
	address := ""
	if c.Server != nil {
		b, ok := a.servers.launcherFind(strings.ToLower(strings.TrimSpace(c.Server.Tag)))
		if !ok {
			return callErr(http.StatusNotFound, "No server %q in the list.", capText(c.Server.Tag, 20))
		}
		address = b.Address
	}
	var pause time.Time
	if c.Pause != nil {
		var ok bool
		if pause, ok = pauseTime(*c.Pause, s.clock()); !ok {
			return callErr(http.StatusBadRequest, "pause is hour, tomorrow or off.")
		}
	}
	if c.Autostart != nil {
		if s.auto == nil {
			return callErr(http.StatusConflict, "This launcher can't be started with Windows.")
		}
		if err := s.auto.set(*c.Autostart); err != nil {
			a.logf("the start with Windows wasn't changed: %v", err)
			return callErr(http.StatusInternalServerError, "Windows didn't take the change: %v", err)
		}
		a.logf("start with Windows: %s", onOffWord(*c.Autostart))
	}
	err := s.change(func(p *launcherPrefs) {
		if c.Close != nil {
			p.Close = *c.Close
		}
		if c.Notes != nil {
			p.Notes = c.Notes
		}
		if c.Sound != nil {
			p.Sound = c.Sound
		}
		for id, on := range kinds {
			if p.Kinds == nil {
				p.Kinds = map[string]bool{}
			}
			p.Kinds[id] = on
		}
		if c.Server != nil {
			p.Muted = slices.DeleteFunc(p.Muted, func(a string) bool { return strings.EqualFold(a, address) })
			if !c.Server.On {
				p.Muted = append(p.Muted, address)
			}
		}
		if c.Pause != nil {
			p.Paused = 0
			if !pause.IsZero() {
				p.Paused = pause.Unix()
			}
		}
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		a.logf("the settings aren't kept: %v (they hold until the launcher ends)", err)
	}
	return nil
}

func onOffWord(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
