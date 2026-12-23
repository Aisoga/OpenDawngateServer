package dgserver

import (
	"flag"
	"os"
	"strings"
	"testing"

	"dawngate/server/internal/discordhook"
)

const hookToken = "tok3n-must-never-be-logged_0123456789abcdefghijklmnopqrstuvwxyz"

// The Discord flags: a webhook that isn't Discord's is refused at the start (exit 2), a local receiver only with the
// test aid; the error never shows the URL.
func TestDiscordFlagsChecked(t *testing.T) {
	for _, args := range [][]string{
		{"--discord-webhook=https://example.com/api/webhooks/1/" + hookToken},
		{"--discord-webhook-server=http://127.0.0.1:9/api/webhooks/1/" + hookToken},
		{"--discord-webhook-board=https://example.com/api/webhooks/1/" + hookToken},
		{"--discord-names=maybe"},
		{"--discord-result-modes=pvp,ranked"},
		{"--discord-result-style=gif"},
	} {
		if code := Run(append(args, "--print-ports"), Hooks{}); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	if code := Run([]string{"--test-discord-local", "--discord-webhook-server=http://127.0.0.1:9/api/webhooks/1/" + hookToken,
		"--discord-result-modes=practice", "--discord-names=off", "--discord-result-style=Image", "--print-ports"}, Hooks{}); code != 0 {
		t.Errorf("a local receiver with --test-discord-local: exit %d", code)
	}
}

// The queue message's flags of an earlier release are taken, change nothing, and the log says what is there now.
func TestDiscordOldFlags(t *testing.T) {
	old := []string{"--discord-webhook-queue=https://discord.com/api/webhooks/1/" + hookToken, "--discord-queue-ping=123456789012345678",
		"--discord-ping-cooldown=15m", "--discord-ping-min-wait=30s", "--discord-queue-edit=on"}
	if code := Run(append(old, "--print-ports"), Hooks{}); code != 0 {
		t.Errorf("an earlier release's flags: exit %d", code)
	}
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	o := addDiscordFlags(fs)
	if err := fs.Parse([]string{"--discord-ping-cooldown=15m", "--discord-ping-min-wait=30s", "--discord-queue-edit=on",
		"--discord-webhook-queue=", "--discord-queue-ping="}); err != nil {
		t.Fatal(err)
	}
	if n := o.oldNote(); n != "" {
		t.Errorf("a note about keys nobody set: %s", n)
	}
	fs = flag.NewFlagSet("t", flag.ContinueOnError)
	o = addDiscordFlags(fs)
	fs.Parse(old)
	s, err := o.settings()
	if n := o.oldNote(); err != nil || n == "" || strings.Contains(n, hookToken) || s.URLs != (discordhook.URLs{}) {
		t.Errorf("note %q, settings %+v, %v", n, s.URLs, err)
	}
}

// The start-up line names each event's webhook by the last digits of its id, never its token.
func TestDiscordStartLine(t *testing.T) {
	s := discordhook.DefaultSettings()
	s.URLs = discordhook.URLs{Default: "http://127.0.0.1:9/api/webhooks/123456789/" + hookToken}
	s.AllowLocal = true
	in, err := start(config{bind: "127.0.0.1", certs: testCerts(t), logDir: t.TempDir(), discord: s})
	if err != nil {
		t.Fatal(err)
	}
	path := in.log.Path
	in.stop()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	if strings.Contains(log, hookToken) {
		t.Errorf("the webhook's token is in the log:\n%s", log)
	}
	if !strings.Contains(log, "discord webhooks: board off, result on (local test receiver 127.0.0.1:9, webhook id …6789)") ||
		!strings.Contains(log, "server off") || !strings.Contains(log, "results of pvp,custom as text") {
		t.Errorf("no start-up line:\n%s", log)
	}
}
