package launcher

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"dawngate/server/internal/web"
)

// The server's rules (NP7): Start-Server hands rules.txt beside it to its server, whose web.LauncherRulesPath answers the
// text; the launcher asks for it through the tunnel once the server is selected, and the page's Rules button shows it in
// a dialog of its own (launcherweb/launcher.js makes text nodes of it, never HTML).

// RulesFileName is the operator's rules beside Start-Server.
const RulesFileName = "rules.txt"

// RulesFileFlags are dgserver's --rules-file for the rules beside the programs. The path is passed whether the file is
// there or not: the server looks at every ask, so a file made while it runs counts.
func RulesFileFlags(exeDir string) []string {
	return []string{"--rules-file=" + filepath.Join(exeDir, RulesFileName)}
}

// launcherRuleBook is a server list that can ask a server for its rules (Front; the tests' fakes).
type launcherRuleBook interface {
	// launcherRules is the server's rules ("" = it has none); ok false when it couldn't be asked.
	launcherRules(tag string) (text string, ok bool)
}

func (f *Front) launcherRules(tag string) (string, bool) {
	b, ok := f.launcherFind(tag)
	if !ok || b.Tag == ThisPCTag {
		return "", ok
	}
	text, err := f.fetchRules(b)
	if err != nil {
		f.logf("launcher rules of %s: %v", b.Tag, err)
		return "", false
	}
	return text, true
}

// fetchRules asks server b for its rules through the tunnel ("" when it answers 404: none, or a release before them).
func (f *Front) fetchRules(b Bookmark) (string, error) {
	open, code := f.launcherDial(b, "launcher rules")
	if code != 0 {
		return "", errors.New(loginCodeText(code, b.Tag))
	}
	up, done, err := open()
	if err != nil {
		return "", err
	}
	defer done()
	defer up.Close()
	up.SetDeadline(time.Now().Add(loginCheckTimeout))
	if _, err := fmt.Fprintf(up, "GET %s HTTP/1.1\r\nHost: dawngate\r\nConnection: close\r\n\r\n", web.LauncherRulesPath); err != nil {
		return "", err
	}
	// a text of 16 KB is at most 6 times as long in JSON (\u003c)
	resp, err := http.ReadResponse(bufio.NewReader(io.LimitReader(up, 8*web.MaxLauncherRules)), nil)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return "", nil
	default:
		return "", fmt.Errorf("the server answered %s", resp.Status)
	}
	var a web.LauncherRulesAnswer
	if err := json.NewDecoder(resp.Body).Decode(&a); err != nil {
		return "", fmt.Errorf("the answer: %v", err)
	}
	if err := web.CheckLauncherRules(a.Rules); err != nil {
		return "", fmt.Errorf("the server's text: %v", err)
	}
	return a.Rules, nil
}

// rulesTries bounds how often a selected server that couldn't be asked is asked again (at the list's next probes).
const rulesTries = 3

// lookUp asks the selected server for what the page shows of it beside its content: its rules, and whether the login
// saved for it still lives (checkSaved). Called after each probe of the list and at a selection; both run in goroutines
// of their own, so a slow server holds up neither the page nor Play.
func (a *launcherApp) lookUp() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state != launcherMain {
		return
	}
	s, ok := a.server(a.selected)
	if !ok || s.Fixed || fetchable(s) != "" {
		return
	}
	a.askRules(s.Tag)
	a.checkSaved(s)
}

// askRules asks a server for its rules unless it was asked in this run (under a.mu).
func (a *launcherApp) askRules(tag string) {
	book, ok := a.servers.(launcherRuleBook)
	if !ok || a.rulesAsked[tag] >= rulesTries {
		return
	}
	if a.rulesAsked == nil {
		a.rulesAsked, a.rules = map[string]int{}, map[string]string{}
	}
	tries := a.rulesAsked[tag] + 1
	a.rulesAsked[tag] = rulesTries // not asked twice at once
	go func() {
		text, ok := book.launcherRules(tag)
		a.mu.Lock()
		defer a.mu.Unlock()
		if !ok {
			a.rulesAsked[tag] = tries
			return
		}
		a.rules[tag] = text
	}()
}

// refreshRules asks the server's rules again (the page's Refresh); the ones known stay until the answer.
func (a *launcherApp) refreshRules(tag string) {
	a.mu.Lock()
	delete(a.rulesAsked, tag)
	a.mu.Unlock()
	a.lookUp()
}
