package dgserver

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"sync"

	"dawngate/server/internal/logging"
	"dawngate/server/internal/web"
)

// The server's rules (NP7): the operator's rules.txt (--rules-file), which the launcher shows
// (web.LauncherRulesPath). The file is read at every ask (at most 16 KB, and a launcher asks once a start), so a changed,
// new or deleted file counts at once, without a restart. A file that can't be used means no rules and a log line that
// says why, once per change.

// rulesFile is the file and what the last look at it found.
type rulesFile struct {
	path string
	log  *logging.Log

	mu   sync.Mutex
	said string // the last line logged
	last string // the text of the last look
}

// launcherRules is web.HTTP's LauncherRules for the file path (nil without one); it looks at the file once at the start.
func launcherRules(path string, log *logging.Log) func() string {
	if path == "" {
		return nil
	}
	f := &rulesFile{path: path, log: log}
	f.text()
	return f.text
}

// text is the rules now ("" = none).
func (f *rulesFile) text() string {
	text, err := readRules(f.path)
	line := ""
	switch {
	case errors.Is(err, fs.ErrNotExist):
		line = fmt.Sprintf("rules: none (there is no %s): the launcher shows no Rules button", f.path)
	case err != nil:
		line = fmt.Sprintf("WARNING: rules: %s can't be used: %v: the launcher shows no Rules button", f.path, err)
	default:
		line = fmt.Sprintf("rules: %s (%d bytes), shown by the launcher", f.path, len(text))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if line != f.said || text != f.last {
		f.said, f.last = line, text
		f.log.Log("stub", line)
	}
	return text
}

// readRules reads and checks a file of rules (web.CheckLauncherRules). A byte order mark at its start is dropped.
func readRules(path string) (string, error) {
	r, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer r.Close()
	const bom = "\xEF\xBB\xBF"
	b, err := io.ReadAll(io.LimitReader(r, web.MaxLauncherRules+int64(len(bom))+1))
	if err != nil {
		return "", err
	}
	text := strings.TrimPrefix(string(b), bom)
	if err := web.CheckLauncherRules(text); err != nil {
		return "", err
	}
	return text, nil
}
