package setup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The game keeps a player's options (Preferences.prop) and keys (PlayerTriggers) in %APPDATA%\DawngateData\Preferences;
// a copy with a DataSuffix uses %APPDATA%\DawngateData<X>\Preferences.
const (
	gameDataFolder    = "DawngateData"
	gamePreferences   = "Preferences"
	gameSettingsLimit = 4 << 20 // a file larger than this is none of the game's settings
)

// userAppData is the user's roaming AppData folder (the tests give their own with %APPDATA%).
var userAppData = os.UserConfigDir

// stepGameSettings (CarrySettings) copies the settings of the shipped folder into the suffix's own, once: a folder that
// has settings already keeps them, and the shipped one is only read (another client may still use it). Nothing here
// stops the game: without a copy it starts with its own defaults.
func (s *Setup) stepGameSettings(step string) bool {
	if !s.CarrySettings || s.DataSuffix == "" {
		return true
	}
	root, err := userAppData()
	if err != nil {
		return s.report(Note, step, fmt.Sprintf("no AppData folder (%v): the game starts with its default options", err))
	}
	src := filepath.Join(root, gameDataFolder, gamePreferences)
	dst := filepath.Join(root, gameDataFolder+s.DataSuffix, gamePreferences)
	if isDir(dst) {
		return s.report(OK, step, dst)
	}
	files, err := settingsFiles(src)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(files) == 0) {
		return s.report(OK, step, "none yet: the game writes them to "+dst)
	}
	if err == nil && s.Check {
		return s.report(Stale, step, fmt.Sprintf("%s: not there yet; copied from %s at the next start", dst, src))
	}
	if err == nil {
		err = copySettings(src, dst, files)
	}
	if err != nil {
		return s.report(Note, step, fmt.Sprintf("%s not copied (%v): the game starts with its default options", src, err))
	}
	return s.report(Done, step, fmt.Sprintf("%s: copied from %s (%s)", dst, src, strings.Join(files, ", ")))
}

// settingsFiles are the names of the settings files in dir.
func settingsFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && fi.Mode().IsRegular() && fi.Size() <= gameSettingsLimit {
			files = append(files, e.Name())
		}
	}
	return files, nil
}

// copySettings copies files from src into a folder beside dst that then takes dst's name, so dst is never there with
// only some of them.
func copySettings(src, dst string, files []string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dst), gamePreferences+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(src, f))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tmp, f), b, 0o644); err != nil {
			return err
		}
	}
	return os.Rename(tmp, dst)
}
