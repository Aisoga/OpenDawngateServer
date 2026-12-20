package setup

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The options and keys of the shipped folder are copied into the copy's own once: never over settings that are there,
// never without CarrySettings or a suffix, the shipped folder untouched; a failure is a note, not a failed setup.
func TestStepGameSettings(t *testing.T) {
	root := t.TempDir()
	orig := userAppData
	defer func() { userAppData = orig }()
	userAppData = func() (string, error) { return root, nil }
	old, own := filepath.Join(root, "DawngateData", "Preferences"), filepath.Join(root, "DawngateData1", "Preferences")
	step := func(s *Setup) Status {
		s.lines = nil
		s.stepGameSettings("game settings")
		if len(s.lines) == 0 {
			return ""
		}
		return s.lines[0].Status
	}
	if st := step(&Setup{DataSuffix: "1", CarrySettings: true}); st != OK || isDir(own) {
		t.Errorf("nothing to copy: %s", st)
	}
	os.MkdirAll(filepath.Join(old, "sub"), 0o755)
	if st := step(&Setup{DataSuffix: "1", CarrySettings: true}); st != OK || isDir(own) {
		t.Errorf("an empty folder: %s", st)
	}
	for name, text := range map[string]string{"Preferences.prop": "options", "PlayerTriggers": "keys"} {
		os.WriteFile(filepath.Join(old, name), []byte(text), 0o644)
	}
	for _, s := range []*Setup{{DataSuffix: "1"}, {CarrySettings: true}} {
		if st := step(s); st != "" || isDir(own) {
			t.Errorf("suffix %q, CarrySettings %v: %s", s.DataSuffix, s.CarrySettings, st)
		}
	}
	if st := step(&Setup{DataSuffix: "1", CarrySettings: true, Check: true}); st != Stale || isDir(own) {
		t.Errorf("--check: %s", st)
	}
	if st := step(&Setup{DataSuffix: "1", CarrySettings: true}); st != Done {
		t.Errorf("the copy: %s", st)
	}
	for name, want := range map[string]string{"Preferences.prop": "options", "PlayerTriggers": "keys"} {
		for _, dir := range []string{old, own} {
			if b, _ := os.ReadFile(filepath.Join(dir, name)); string(b) != want {
				t.Errorf("%s in %s: %q", name, dir, b)
			}
		}
	}
	if left, _ := os.ReadDir(filepath.Dir(own)); len(left) != 1 {
		t.Errorf("left beside the settings: %v", left)
	}
	os.WriteFile(filepath.Join(own, "Preferences.prop"), []byte("newer"), 0o644)
	if st := step(&Setup{DataSuffix: "1", CarrySettings: true}); st != OK {
		t.Errorf("again: %s", st)
	}
	if b, _ := os.ReadFile(filepath.Join(own, "Preferences.prop")); string(b) != "newer" {
		t.Errorf("written over: %q", b)
	}
	// the target can't be made: a note
	os.WriteFile(filepath.Join(root, "DawngateData2"), []byte("a file"), 0o644)
	if st := step(&Setup{DataSuffix: "2", CarrySettings: true}); st != Note {
		t.Errorf("no target folder: %s", st)
	}
	userAppData = func() (string, error) { return "", errors.New("none") }
	if st := step(&Setup{DataSuffix: "3", CarrySettings: true}); st != Note {
		t.Errorf("no AppData: %s", st)
	}
}
