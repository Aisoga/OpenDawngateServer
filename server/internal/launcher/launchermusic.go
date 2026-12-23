package launcher

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The login music (LOGINMUSIC). The game played its login screen's music while the player logged in; the launcher
// logs in for it, so the game's login screen hides under its cover and the music was never heard. The launcher now
// plays it: the copy's art holds it as Ogg Vorbis (gamecontent.LauncherMusic, served as /art/login_music.ogg), the page
// plays it while the launcher shows (main, and while Play prepares) and fades it out when the game starts. The
// speaker button in the window's strip turns it off and on; the choice is kept in <Dawngate-Data>\launcher\music.txt
// ("off"; no file: on), so every launcher start and every page (the window, the browser fallback) follows it.

// launcherMusicFile is the switch's file in <Dawngate-Data>\launcher.
const launcherMusicFile = "music.txt"

// launcherMusic is the music's switch.
type launcherMusic struct {
	file string

	mu   sync.Mutex
	read bool
	off  bool
}

func newLauncherMusic(file string) *launcherMusic { return &launcherMusic{file: file} }

// on says whether the player wants the music (on without a switch: a test's app).
func (m *launcherMusic) on() bool {
	if m == nil {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.read {
		m.read = true
		b, err := os.ReadFile(m.file)
		m.off = err == nil && strings.EqualFold(strings.TrimSpace(string(b)), "off")
	}
	return !m.off
}

// set turns the music on or off and keeps the choice; an error is the file's (the switch holds for this run anyway).
func (m *launcherMusic) set(on bool) error {
	if m == nil {
		return errors.New("This launcher keeps no music setting.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.read, m.off = true, !on
	var err error
	if on {
		if err = os.Remove(m.file); errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else if err = os.MkdirAll(filepath.Dir(m.file), 0o755); err == nil {
		err = os.WriteFile(m.file, []byte("off\n"), 0o600)
	}
	return err
}
