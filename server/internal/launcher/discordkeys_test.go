package launcher

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/dgserver"
)

// Start-Server.ini's match_history_names key: in the template, on, and known, passed as --match-history-names, which
// dgserver accepts (and refuses a bad value); none from a file without it (dgserver's default, on).
func TestMatchHistoryNamesKey(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(serverKeys, "match_history_names") {
		t.Error("match_history_names isn't a known key")
	}
	if got := strings.Join(MatchHistoryFlags(cfg), " "); got != "--match-history-names=on" {
		t.Errorf("the template's flag: %s", got)
	}
	for _, v := range []string{"off", "on"} {
		if code := dgserver.Run(append(MatchHistoryFlags(Config{"match_history_names": v}), "--print-ports"), dgserver.Hooks{}); code != 0 {
			t.Errorf("match_history_names = %s: exit %d", v, code)
		}
	}
	if code := dgserver.Run(append(MatchHistoryFlags(Config{"match_history_names": "maybe"}), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("match_history_names = maybe: exit %d", code)
	}
	if f := MatchHistoryFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// Start-Server.ini's Discord keys: each one in the template and known, each set one dgserver's flag of the same
// name, the template's defaults accepted by dgserver, an empty key not passed.
func TestDiscordFlags(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range discordKeys {
		if _, ok := cfg[k]; !ok || !slices.Contains(serverKeys, k) {
			t.Errorf("key %s: in the template %v, known %v", k, ok, slices.Contains(serverKeys, k))
		}
	}
	for _, k := range discordOldKeys {
		if _, ok := cfg[k]; ok || !slices.Contains(serverKeys, k) {
			t.Errorf("the old key %s: in the template %v, known %v", k, ok, slices.Contains(serverKeys, k))
		}
	}
	f := DiscordFlags(cfg)
	want := "--discord-names=on --discord-result-modes=pvp,custom --discord-result-style=text --discord-invite=community --discord-events-poll=2m"
	if got := strings.Join(f, " "); got != want {
		t.Errorf("the template's flags:\n got %s\nwant %s", got, want)
	}
	if code := dgserver.Run(append(f, "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("dgserver refuses the template's Discord flags (exit %d)", code)
	}
	cfg["discord_webhook_server"] = " https://discord.com/api/webhooks/1/t "
	cfg["discord_webhook_board"] = "https://discord.com/api/webhooks/2/t"
	cfg["discord_queue_ping"] = "123" // a file of an earlier release
	cfg["discord_result_style"] = "image"
	f = DiscordFlags(cfg)
	if !slices.Contains(f, "--discord-webhook-server=https://discord.com/api/webhooks/1/t") || !slices.Contains(f, "--discord-queue-ping=123") ||
		!slices.Contains(f, "--discord-webhook-board=https://discord.com/api/webhooks/2/t") ||
		!slices.Contains(f, "--discord-result-style=image") {
		t.Errorf("flags %v", f)
	}
	if code := dgserver.Run(append(f, "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("dgserver refuses %v (exit %d)", f, code)
	}
	// the events' keys: the bot token and the server id as dgserver's flags, checked by dgserver
	cfg["discord_bot_token"], cfg["discord_events_guild"], cfg["discord_events_poll"] = " MTIz.abc_DEF-123 ", "1000000000000000001", "5m"
	f = DiscordFlags(cfg)
	if !slices.Contains(f, "--discord-bot-token=MTIz.abc_DEF-123") || !slices.Contains(f, "--discord-events-guild=1000000000000000001") ||
		!slices.Contains(f, "--discord-events-poll=5m") {
		t.Errorf("flags %v", f)
	}
	if code := dgserver.Run(append(f, "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("dgserver refuses %v (exit %d)", f, code)
	}
	cfg["discord_events_guild"] = "my server"
	if code := dgserver.Run(append(DiscordFlags(cfg), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("a server id that is no number: exit %d", code)
	}
	cfg["discord_events_guild"] = "1000000000000000001"
	cfg["discord_webhook"] = "https://example.com/api/webhooks/1/t"
	if code := dgserver.Run(append(DiscordFlags(cfg), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("a webhook elsewhere than Discord: exit %d", code)
	}
}

// Start-Server.ini's players-online count keys: in the template and known, passed as dgserver's flags of the same
// names, which dgserver accepts; a file without them (an earlier release's) passes none (dgserver's defaults).
func TestOnlineCountFlags(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range onlineCountKeys {
		if _, ok := cfg[k]; !ok || !slices.Contains(serverKeys, k) {
			t.Errorf("key %s: in the template %v, known %v", k, ok, slices.Contains(serverKeys, k))
		}
	}
	f := OnlineCountFlags(cfg)
	if got, want := strings.Join(f, " "), "--online-count=on --online-count-every=30s"; got != want {
		t.Errorf("the template's flags:\n got %s\nwant %s", got, want)
	}
	if code := dgserver.Run(append(f, "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("dgserver refuses the template's flags (exit %d)", code)
	}
	if code := dgserver.Run(append(OnlineCountFlags(Config{"online_count": "maybe"}), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("online_count = maybe: exit %d", code)
	}
	if f := OnlineCountFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// Start-Server.ini's call_players key: in the template, on, and known, passed as --call-players, which dgserver accepts
// (and refuses a bad value); none from a file without it (dgserver's default, on).
func TestCallPlayersKey(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(serverKeys, "call_players") {
		t.Error("call_players isn't a known key")
	}
	f := CallPlayersFlags(cfg)
	if got := strings.Join(f, " "); got != "--call-players=on" {
		t.Errorf("the template's flag: %s", got)
	}
	for _, c := range []struct {
		flags []string
		code  int
	}{{f, 0}, {[]string{"--call-players=off"}, 0}, {[]string{"--call-players=maybe"}, 2}} {
		if code := dgserver.Run(append(c.flags, "--print-ports"), dgserver.Hooks{}); code != c.code {
			t.Errorf("%v: exit %d, want %d", c.flags, code, c.code)
		}
	}
	if f := CallPlayersFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// Start-Server.ini's halloween key: in the template, off, and known, passed as --halloween, which dgserver accepts (and
// refuses a bad value); none from a file without it (dgserver's default, off).
func TestHalloweenKey(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(serverKeys, "halloween") {
		t.Error("halloween isn't a known key")
	}
	f := HalloweenFlags(cfg)
	if got := strings.Join(f, " "); got != "--halloween=off" {
		t.Errorf("the template's flag: %s", got)
	}
	for _, v := range []string{"off", "on"} {
		if code := dgserver.Run(append(HalloweenFlags(Config{"halloween": v}), "--print-ports"), dgserver.Hooks{}); code != 0 {
			t.Errorf("halloween = %s: exit %d", v, code)
		}
	}
	if code := dgserver.Run(append(HalloweenFlags(Config{"halloween": "pumpkins"}), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("halloween = pumpkins: exit %d", code)
	}
	if f := HalloweenFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// Start-Server.ini's chat_rooms key: in the template with dgserver's default and known, passed as --chat-rooms, which
// dgserver accepts (and refuses a bad value); none from a file without it.
func TestChatRoomsKey(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(serverKeys, "chat_rooms") || cfg["chat_rooms"] != blaze.DefaultChatRooms {
		t.Errorf("chat_rooms: known %v, template %q", slices.Contains(serverKeys, "chat_rooms"), cfg["chat_rooms"])
	}
	f := ChatRoomsFlags(cfg)
	if got, want := strings.Join(f, " "), "--chat-rooms="+blaze.DefaultChatRooms; got != want {
		t.Errorf("flags: got %s, want %s", got, want)
	}
	if code := dgserver.Run(append(f, "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("dgserver refuses the template's chat_rooms (exit %d)", code)
	}
	if code := dgserver.Run(append(ChatRoomsFlags(Config{"chat_rooms": "a:1"}), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("chat_rooms = a:1: exit %d", code)
	}
	if f := ChatRoomsFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// Start-Server.ini's map and custom_maps keys: in the template (SM_Map_v5, none), known, passed as --map and
// --custom-maps, which dgserver accepts (and refuses a map it can't host); none from a file without them.
func TestMapKeys(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"map", "custom_maps"} {
		if !slices.Contains(serverKeys, k) {
			t.Errorf("%s isn't a known key", k)
		}
	}
	if got := strings.Join(MapFlags(cfg), " "); got != "--map=SM_Map_v5" {
		t.Errorf("the template's flags: %s", got)
	}
	good := Config{"map": "MM_Map_v3", "custom_maps": "MM_Map_v3, SM_Map_v5"}
	if got := strings.Join(MapFlags(good), " "); got != "--map=MM_Map_v3 --custom-maps=MM_Map_v3, SM_Map_v5" {
		t.Errorf("flags: %s", got)
	}
	if code := dgserver.Run(append(MapFlags(good), "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("%v: exit %d", good, code)
	}
	for _, bad := range []Config{{"map": "TA_Map_v1"}, {"custom_maps": "MM_Map_v3, Hero_testArena"}} {
		if code := dgserver.Run(append(MapFlags(bad), "--print-ports"), dgserver.Hooks{}); code != 2 {
			t.Errorf("%v: exit %d, want 2", bad, code)
		}
	}
	if f := MapFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// RULES6: rule_presets and default_rules become dgserver's --rule-presets and --default-rules; the template leaves both
// empty (no flags), an older file without them too; dgserver takes the flags.
func TestRulesKeys(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"rule_presets", "default_rules"} {
		if !slices.Contains(serverKeys, k) {
			t.Errorf("%s isn't a known key", k)
		}
		if _, ok := cfg[k]; !ok {
			t.Errorf("the template lacks %s", k)
		}
	}
	if f := RulesFlags(cfg); len(f) != 0 {
		t.Errorf("the template's flags: %v", f)
	}
	good := Config{"rule_presets": "presets.txt", "default_rules": "draft"}
	if got := strings.Join(RulesFlags(good), " "); got != "--rule-presets=presets.txt --default-rules=draft" {
		t.Errorf("flags: %s", got)
	}
	if code := dgserver.Run(append(RulesFlags(good), "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("%v: exit %d", good, code)
	}
	if f := RulesFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}

// PAUSE1: Start-Server.ini's pause keys: in the template with dgserver's defaults, known, passed as dgserver's flags of
// the same names, which dgserver accepts (and refuses a bad value); none from a file without them.
func TestPauseKeys(t *testing.T) {
	cfg, _, err := LoadOrCreate(filepath.Join(t.TempDir(), ServerConfigName), ServerConfigText)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range pauseKeys {
		if !slices.Contains(serverKeys, k) {
			t.Errorf("%s isn't a known key", k)
		}
	}
	f := PauseFlags(cfg)
	if got := strings.Join(f, " "); got != "--pause=on --pause-per-team=3 --pause-other-after=60s --pause-max=5m --pause-countdown=3" {
		t.Errorf("the template's flags: %s", got)
	}
	if code := dgserver.Run(append(f, "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("the template's flags: exit %d", code)
	}
	if code := dgserver.Run(append(PauseFlags(Config{"pause": "off", "pause_max": "0"}), "--print-ports"), dgserver.Hooks{}); code != 0 {
		t.Errorf("off: exit %d", code)
	}
	if code := dgserver.Run(append(PauseFlags(Config{"pause_countdown": "30"}), "--print-ports"), dgserver.Hooks{}); code != 2 {
		t.Errorf("pause_countdown = 30: exit %d", code)
	}
	if f := PauseFlags(Config{"address": "127.0.0.1"}); len(f) != 0 {
		t.Errorf("an older file: %v", f)
	}
}
