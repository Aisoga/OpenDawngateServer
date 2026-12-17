package dgserver

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/discordevents"
	"dawngate/server/internal/site"
)

const eventsToken = "MTIz.b0t-tok3n-must-never-be-logged_0123456789abcdefghijklmnopqrstuvwxyz"

// The events' flags: checked at the start (exit 2), the test aid only with --test-discord-local, and off again when
// a later flag empties them (Start-Client's This PC server).
func TestEventsFlagsChecked(t *testing.T) {
	for _, args := range [][]string{
		{"--discord-bot-token=" + eventsToken},
		{"--discord-events-guild=1000000000000000001"},
		{"--discord-bot-token=" + eventsToken, "--discord-events-guild=my-server"},
		{"--discord-bot-token=Bot " + eventsToken, "--discord-events-guild=1"},
		{"--discord-bot-token=" + eventsToken, "--discord-events-guild=1", "--discord-events-poll=10s"},
		{"--discord-bot-token=" + eventsToken, "--discord-events-guild=1", "--test-discord-events-base=http://127.0.0.1:9"},
		{"--test-discord-events-base=http://127.0.0.1:9"},
		{"--test-discord-local", "--test-discord-events-base=http://example.org:9"},
		{"--test-discord-local", "--discord-bot-token=" + eventsToken, "--discord-events-guild=1", "--discord-events-poll=10s"},
	} {
		if code := Run(append(args, "--print-ports"), Hooks{}); code != 2 {
			t.Errorf("%v: exit %d", args[len(args)-1], code)
		}
	}
	for _, args := range [][]string{
		{"--discord-bot-token=" + eventsToken, "--discord-events-guild=1000000000000000001"},
		{"--discord-bot-token=" + eventsToken, "--discord-events-guild=1", "--discord-events-poll=30s", "--discord-invite=https://discord.gg/abc123"},
		{"--test-discord-local", "--test-discord-events-base=http://127.0.0.1:9", "--discord-bot-token=" + eventsToken, "--discord-events-guild=1",
			"--discord-events-poll=1s"},
		{"--discord-events-poll=10s"}, // off: not looked at
		// This PC: whatever came before, the last flags switch the events off
		{"--discord-bot-token=" + eventsToken, "--discord-events-guild=1", "--discord-bot-token=", "--discord-events-guild="},
	} {
		if code := Run(append(args, "--print-ports"), Hooks{}); code != 0 {
			t.Errorf("%v: exit %d", args[len(args)-1], code)
		}
	}
}

// The start-up line without a website, without the settings, and without a data folder.
func TestEventsStartLine(t *testing.T) {
	on := discordevents.Settings{Token: eventsToken, Guild: "1000000000000000001", Poll: time.Hour, AllowLocal: true, LocalBase: "http://127.0.0.1:9"}
	for want, cfg := range map[string]config{
		"discord events: off (no --discord-bot-token with --discord-events-guild)":                    {},
		"discord events: off (set, but this server has no website to show them on: --web-port)":       {events: on},
		"discord events: off (no --discord-bot-token with --discord-events-guild)\n":                  {web: websiteConfig{port: 1}},
		"read every 1h0m0s with the bot token (not shown), local test API 127.0.0.1:9; links to disc": {events: on, web: websiteConfig{port: 1}},
	} {
		p, note, err := openEvents(cfg, nil)
		if err != nil || (p != nil) != (cfg.events.On() && cfg.web.port != 0) || !strings.Contains("discord events: "+note+"\n", want) ||
			strings.Contains(note, "tok3n") {
			t.Errorf("%q: poller %v, %v, note %q", want, p != nil, err, note)
		}
		if p != nil && !strings.HasSuffix(note, "; no data folder: the list is not kept and no cover is shown") {
			t.Errorf("without a data folder: %q", note)
		}
	}
	bad := on
	bad.Guild = "x"
	if _, _, err := openEvents(config{events: bad, web: websiteConfig{port: 1}}, nil); err == nil || strings.Contains(err.Error(), "tok3n") {
		t.Errorf("a bad server id: %v", err)
	}
}

// The whole way: dgserver with its website reads a (local, fake) Discord's events and serves them at /api/site/events
// with the covers, kept in the data folder; the log names the Discord server and never the token. A server without the
// settings answers "on": false in the same shape.
func TestEventsOnWebsite(t *testing.T) {
	now := time.Now().UTC()
	list := fmt.Sprintf(`[
	 {"id":"11","guild_id":"1000000000000000001","channel_id":"5","creator_id":"80351110224678912","name":"Game night","description":"Ask <@80351110224678912> in <#5>",
	  "scheduled_start_time":%q,"scheduled_end_time":null,"privacy_level":2,"status":2,"entity_type":2,"entity_id":null,"entity_metadata":null,
	  "creator":{"id":"80351110224678912","username":"organiser_login","global_name":"The Organiser"},"user_count":4,"image":null,"recurrence_rule":null},
	 {"id":"12","guild_id":"1000000000000000001","channel_id":null,"name":"Tournament","description":null,
	  "scheduled_start_time":%q,"scheduled_end_time":%q,"privacy_level":2,"status":1,"entity_type":3,"entity_id":null,
	  "entity_metadata":{"location":"The arena"},"user_count":20,"image":"c0ffee00c0ffee00c0ffee00c0ffee00","recurrence_rule":null},
	 {"id":"13","guild_id":"1000000000000000001","channel_id":null,"name":"Over","scheduled_start_time":%q,"scheduled_end_time":%q,
	  "privacy_level":2,"status":1,"entity_type":3,"entity_id":null,"entity_metadata":{"location":"x"},"recurrence_rule":null}]`,
		now.Add(-30*time.Minute).Format(time.RFC3339), now.Add(24*time.Hour).Format(time.RFC3339), now.Add(27*time.Hour).Format(time.RFC3339),
		now.Add(-5*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour).Format(time.RFC3339))
	cover := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 100)...)
	var mu sync.Mutex
	var auth []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		auth = append(auth, r.URL.Path+" "+r.Header.Get("Authorization")+" "+r.Header.Get("User-Agent"))
		mu.Unlock()
		switch r.URL.Path {
		case "/api/v10/guilds/1000000000000000001/scheduled-events":
			w.Write([]byte(list))
		case "/guild-events/12/c0ffee00c0ffee00c0ffee00c0ffee00.png":
			w.Write(cover)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()

	data := t.TempDir()
	invite := "https://discord.gg/abc123"
	cfg := config{bind: "127.0.0.1", certs: testCerts(t), logDir: t.TempDir(), dataDir: data, discordInvite: &invite,
		events: discordevents.Settings{Token: eventsToken, Guild: "1000000000000000001", Poll: time.Second, AllowLocal: true, LocalBase: fake.URL}}
	in := startWeb(t, &cfg)
	defer in.stop()
	c := webClient(t, data)
	base := "https://127.0.0.1:" + strconv.Itoa(cfg.web.port)
	get := func(path string) (int, []byte, http.Header) {
		res, err := c.Get(base + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, b, res.Header
	}
	// the first read is done once the list's file is written (after the covers); only then the site is asked, since it
	// keeps an answer for its max-age
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(data, eventsDirName, discordevents.FileName)); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no kept list after 20 s")
		}
	}
	code, body, hdr := get("/api/site/events")
	if code != 200 || hdr.Get("Cache-Control") != "public, max-age=15" || hdr.Get("Content-Type") != "application/json; charset=utf-8" {
		t.Fatalf("/api/site/events: %d %s %v", code, body, hdr)
	}
	var a discordevents.Answer
	if err := json.Unmarshal(body, &a); err != nil || a.V != 1 || !a.On || len(a.Events) != 2 {
		t.Fatalf("the list: %v %s", err, body)
	}
	for _, private := range []string{"organiser", "Organiser", "80351110224678912", "creator", "tok3n", "channel_id"} {
		if strings.Contains(string(body), private) {
			t.Errorf("%q is in the list: %s", private, body)
		}
	}
	if e := a.Events[0]; e.ID != "11" || !e.Live || e.Kind != "voice" || e.Text != "Ask @member in #channel" || *e.Interested != 4 || e.Place != nil ||
		e.Link != "https://discord.gg/abc123?event=11" || e.Cover != nil || e.End != nil {
		t.Errorf("the live event: %+v", e)
	}
	e := a.Events[1]
	if e.ID != "12" || e.Live || e.Kind != "external" || *e.Place != "The arena" || *e.Cover != "/api/site/events/12/cover?h=c0ffee00c0ffee00c0ffee00c0ffee00" ||
		e.End == nil || a.Stale || a.Updated == nil {
		t.Errorf("the upcoming event: %+v (%+v)", e, a)
	}
	code, body, hdr = get(*e.Cover)
	if code != 200 || string(body) != string(cover) || hdr.Get("Content-Type") != "image/png" || hdr.Get("Cache-Control") != "public, max-age=86400, immutable" {
		t.Errorf("the cover: %d, %d bytes, %v", code, len(body), hdr)
	}
	if code, _, _ := get("/api/site/events/11/cover"); code != 404 {
		t.Errorf("a cover of an event without one: %d", code)
	}
	// the data folder keeps the list and the cover
	for _, name := range []string{discordevents.FileName, "12_c0ffee00c0ffee00c0ffee00c0ffee00.png"} {
		if _, err := os.Stat(filepath.Join(data, eventsDirName, name)); err != nil {
			t.Errorf("the data folder: %v", err)
		}
	}
	// the requests: the token only to the API, Discord's User-Agent form on both
	mu.Lock()
	for _, line := range auth {
		api := strings.HasPrefix(line, "/api/")
		if api != strings.Contains(line, " Bot "+eventsToken+" ") || !strings.Contains(line, " DiscordBot (https://") {
			t.Errorf("a request to the fake Discord: %s", strings.ReplaceAll(line, eventsToken, "<token>"))
		}
	}
	mu.Unlock()
	path := in.log.Path
	in.stop()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	log := string(b)
	if strings.Contains(log, "tok3n") || strings.Contains(log, "MTIz") {
		t.Errorf("the bot token is in the log:\n%s", log)
	}
	for _, want := range []string{"discord events: server id 1000000000000000001 read every 1s with the bot token (not shown), local test API 127.0.0.1:",
		"; links by the server's invite; the list and the covers kept in " + filepath.Join(data, eventsDirName),
		"discord events: read from Discord: 3 events, 1 live"} {
		if !strings.Contains(log, want) {
			t.Errorf("the log lacks %q:\n%s", want, log)
		}
	}

	// a restart with Discord gone: the kept list and cover show at once
	fake.Close()
	cfg.logDir = t.TempDir()
	in2 := startWeb(t, &cfg)
	defer in2.stop()
	base = "https://127.0.0.1:" + strconv.Itoa(cfg.web.port)
	code, body, _ = get("/api/site/events")
	var kept discordevents.Answer
	if json.Unmarshal(body, &kept); code != 200 || len(kept.Events) != 2 || kept.Events[1].Cover == nil || *kept.Updated != *a.Updated {
		t.Errorf("after a restart without Discord: %d %s", code, body)
	}
	if code, body, _ := get(*kept.Events[1].Cover); code != 200 || string(body) != string(cover) {
		t.Errorf("the kept cover after a restart: %d", code)
	}
}

// A server without the events' settings answers interface 1's "off" list, the same bytes as discordevents.Off.
func TestEventsOffOnWebsite(t *testing.T) {
	data := t.TempDir()
	cfg := config{bind: "127.0.0.1", certs: testCerts(t), logDir: t.TempDir(), dataDir: data}
	in := startWeb(t, &cfg)
	defer in.stop()
	res, err := webClient(t, data).Get("https://127.0.0.1:" + strconv.Itoa(cfg.web.port) + "/api/site/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	want, _ := json.Marshal(discordevents.Off())
	if res.StatusCode != 200 || string(body) != string(want)+"\n" || string(want) != `{"v":1,"on":false,"updated":null,"stale":false,"events":[]}` {
		t.Errorf("without the settings: %d %s", res.StatusCode, body)
	}
	if _, err := os.Stat(filepath.Join(data, eventsDirName)); err == nil {
		t.Error("a folder for the events without the settings")
	}
}

// webClient is a browser that trusts the website's self-signed certificate (the PEM in <data>\site).
func webClient(t *testing.T, data string) *http.Client {
	t.Helper()
	pemBytes, err := os.ReadFile(filepath.Join(data, "site", site.SelfSignedFile))
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		t.Fatal("no certificate in the PEM")
	}
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
}
