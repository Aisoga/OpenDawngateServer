package web

import (
	"encoding/json"
	"net/netip"
	"strings"
	"testing"
)

// The rules' path: the text as JSON, exactly as the operator wrote it; 404 without rules (no file, or a server that
// offers none), 405 for another method. A plain connection may read them too: they are no secret.
func TestLauncherRulesPath(t *testing.T) {
	text := "# Playing fair\r\n\r\n**No cheating.** <script>alert(1)</script> <a href=\"https://x.example\">here</a> & more"
	peer := netip.MustParseAddr("203.0.113.9")
	get := "GET " + LauncherRulesPath + " HTTP/1.1\r\nHost: x\r\n\r\n"
	h := &HTTP{LauncherRules: func() string { return text }}
	for _, p := range []netip.Addr{peer, {}} {
		resp, log := roundTripVia(t, h, p, get)
		head, body, _ := strings.Cut(resp, "\r\n\r\n")
		var a LauncherRulesAnswer
		if err := json.Unmarshal([]byte(body), &a); err != nil || a.Rules != text || !strings.HasPrefix(head, "HTTP/1.1 200 OK\r\n") ||
			!strings.Contains(head, "Content-Type: application/json\r\n") || !strings.Contains(head, "nosniff") {
			t.Errorf("%v: %q %v", p, resp, err)
		}
		if !strings.Contains(log, "(the server's rules) -> 200 OK") || strings.Contains(log, "cheating") {
			t.Errorf("log:\n%s", log)
		}
	}
	for what, c := range map[string]struct {
		h         *HTTP
		req, want string
	}{
		"no rules now":      {&HTTP{LauncherRules: func() string { return "" }}, get, "404 Not Found"},
		"a server without":  {&HTTP{}, get, "404 Not Found"},
		"a POST":            {h, strings.Replace(get, "GET", "POST", 1), "405 Method Not Allowed"},
		"a path beneath it": {h, strings.Replace(get, "rules", "rules/x", 1), "404 Not Found"},
	} {
		if resp, _ := roundTripVia(t, c.h, peer, c.req); !strings.HasPrefix(resp, "HTTP/1.1 "+c.want+"\r\n") || strings.Contains(resp, "cheating") {
			t.Errorf("%s: %q", what, resp)
		}
	}
}
