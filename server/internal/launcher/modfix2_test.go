package launcher

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// TestModsFailedLine (MODFIX2 R4): when the copy's mods could not be built as a whole (setup.ModsFailed), the launcher
// says so in one line (Start-Client's output and its log), cleaned; nothing when they could.
func TestModsFailedLine(t *testing.T) {
	var log bytes.Buffer
	e := &contentEngine{logf: func(format string, a ...any) { fmt.Fprintf(&log, format+"\n", a...) }}
	e.modsFailed("")
	if log.Len() != 0 {
		t.Errorf("a line without a failure: %q", log.String())
	}
	e.modsFailed("the mods could not be built: a fault\x1b[31m")
	want := "mods your mods could not be built (the mods could not be built: a fault?[31m); the game is set up without them\n"
	if log.String() != want || strings.ContainsRune(log.String(), 0x1b) {
		t.Errorf("the line %q, want %q", log.String(), want)
	}
}
