package dgserver

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/web"
)

// rules.txt: none at the start, then made, changed and deleted while the server runs, each counting at the next ask; a
// file that can't be used gives no rules and a log line that says why, once per change.
func TestRulesFile(t *testing.T) {
	if launcherRules("", nil) != nil {
		t.Error("rules without --rules-file")
	}
	path := filepath.Join(t.TempDir(), "rules.txt")
	var buf bytes.Buffer
	rules := launcherRules(path, logging.New(&buf))
	step := func(what, content, want, line string) {
		t.Helper()
		if content != "" {
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if got := rules(); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
		if log := buf.String(); strings.Count(log, line) != 1 {
			t.Errorf("%s: the log lacks %q once:\n%s", what, line, log)
		}
		buf.Reset()
		if rules(); buf.Len() != 0 {
			t.Errorf("%s: logged again without a change:\n%s", what, buf.String())
		}
	}
	step("no file", "", "", "rules: none (there is no "+path+")")
	step("made", "# Fair\n\nBe **decent**.\n", "# Fair\n\nBe **decent**.\n", "(23 bytes), shown by the launcher")
	step("changed, the same length", "# Fair\n\nBe **friends**\n", "# Fair\n\nBe **friends**\n", "shown by the launcher")
	step("a byte order mark", "\xEF\xBB\xBF# Fäir\r\n", "# Fäir\r\n", "shown by the launcher")
	full := strings.Repeat("x", web.MaxLauncherRules)
	step("exactly 16 KB", full, full, "(16384 bytes), shown")
	step("over 16 KB", full+"x", "", "WARNING: rules: "+path+" can't be used: it is longer than 16384 bytes")
	step("16 KB behind a mark", "\xEF\xBB\xBF"+full, full, "shown by the launcher")
	step("not UTF-8", "# Regeln f\xFCr alle", "", "can't be used: it isn't UTF-8 text")
	step("UTF-16", "#\x00 \x00R\x00", "", "can't be used: it holds control characters")
	step("empty", " \r\n", "", "can't be used: it is empty")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	step("deleted", "", "", "rules: none (there is no ")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	step("a folder", "", "", "can't be used: ")
}

// The release's example can be used as it is.
func TestRulesExample(t *testing.T) {
	text, err := readRules(filepath.Join("..", "..", "..", "re", "scripts", "release", "rules.example.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Playing fair", "# New players", "# Strikes", "**Second strike:** a 3-day ban."} {
		if !strings.Contains(text, want) {
			t.Errorf("the example lacks %q", want)
		}
	}
}
