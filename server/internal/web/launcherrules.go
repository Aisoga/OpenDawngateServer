package web

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"time"
	"unicode/utf8"
)

// The server's rules for the launcher (NP7): the operator's text, which Start-Client asks for through the tunnel and
// shows in a dialog of its own. The server hands the text out as it is; the launcher makes no HTML of it.

// LauncherRulesPath is where the launcher asks for the server's rules on the HTTP port (GET; 404 without rules).
const LauncherRulesPath = "/dawngate/launcher/rules"

// MaxLauncherRules is the longest text of rules, in bytes.
const MaxLauncherRules = 16 << 10

// LauncherRulesAnswer is the answer's JSON: the rules' text (UTF-8; lines "# Heading", paragraphs separated by an empty
// line, **bold** inside them; anything else is plain text).
type LauncherRulesAnswer struct {
	Rules string `json:"rules"`
}

// CheckLauncherRules says why a text can't be a server's rules (nil: it can). The server checks its file with it, the
// launcher what a server sent.
func CheckLauncherRules(text string) error {
	switch {
	case len(text) > MaxLauncherRules:
		return fmt.Errorf("it is longer than %d bytes", MaxLauncherRules)
	case !utf8.ValidString(text):
		return fmt.Errorf("it isn't UTF-8 text")
	case strings.ContainsFunc(text, func(r rune) bool { return r < ' ' && r != '\n' && r != '\r' && r != '\t' || r == 0x7F }):
		return fmt.Errorf("it holds control characters (not a plain text file)")
	case strings.TrimSpace(text) == "":
		return fmt.Errorf("it is empty")
	}
	return nil
}

// isLauncherRules reports whether a request line asks for the rules.
func isLauncherRules(line string) bool {
	f := strings.Fields(line)
	return len(f) >= 2 && urlPath(f[1]) == LauncherRulesPath
}

// serveLauncherRules answers the rules: 405 for another method than GET, 404 without rules, else 200 and the JSON.
func (h *HTTP) serveLauncherRules(c net.Conn, peer string, req *request) {
	const who = "http"
	method := strings.Fields(req.line)[0]
	status, ctype, out := "404 Not Found", "text/plain", []byte("Not Found\n")
	if method != "GET" {
		status, out = "405 Method Not Allowed", []byte("Method Not Allowed\n")
	} else if h.LauncherRules != nil {
		if text := h.LauncherRules(); text != "" {
			status, ctype = "200 OK", "application/json"
			out, _ = json.Marshal(LauncherRulesAnswer{Rules: text})
		}
	}
	head := fmt.Sprintf("HTTP/1.1 %s\r\nContent-Type: %s\r\nContent-Length: %d\r\nCache-Control: no-store\r\n"+
		"X-Content-Type-Options: nosniff\r\nConnection: close\r\n\r\n", status, ctype, len(out))
	c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write(append([]byte(head), out...)); err != nil {
		h.Log.Logf(who, "%s %s %s: %v", peer, oneLine(method), LauncherRulesPath, err)
		return
	}
	h.Log.Logf(who, "%s %s %s (the server's rules) -> %s", peer, oneLine(method), LauncherRulesPath, status)
}
