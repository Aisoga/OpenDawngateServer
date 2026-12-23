package launcher

import (
	"slices"
	"strings"
)

// discordKeys are Start-Server.ini's Discord keys, each dgserver's flag of the same name (discord_webhook →
// --discord-webhook).
var discordKeys = []string{"discord_webhook", "discord_webhook_board", "discord_webhook_result", "discord_webhook_server",
	"discord_names", "discord_result_modes", "discord_result_style", "discord_invite", "discord_bot_token", "discord_events_guild",
	"discord_events_poll"}

// discordOldKeys are the keys of the queue message and its role ping, which a file of an earlier release may still have:
// dgserver takes them, changes nothing and says so in its log.
var discordOldKeys = []string{"discord_webhook_queue", "discord_queue_ping", "discord_ping_cooldown", "discord_ping_min_wait",
	"discord_queue_edit"}

// onlineCountKeys are Start-Server.ini's keys of the players-online count in the main menu's marquee, each dgserver's
// flag of the same name (online_count → --online-count).
var onlineCountKeys = []string{"online_count", "online_count_every"}

// DiscordFlags are dgserver's flags for the Discord keys that are set (an empty key keeps dgserver's default; every
// webhook is off by default). They come before server_flags. dgserver checks the values; its error names the flag,
// never the URL, and its log names a webhook only by the last digits of its id.
func DiscordFlags(cfg Config) []string {
	return keyFlags(cfg, slices.Concat(discordKeys, discordOldKeys))
}

// OnlineCountFlags are dgserver's flags for the players-online count's keys that are set (an empty or missing key, as
// in a file from an earlier release, keeps dgserver's default: on, 30s). They come before server_flags; dgserver
// checks the values.
func OnlineCountFlags(cfg Config) []string { return keyFlags(cfg, onlineCountKeys) }

// CallPlayersFlags is dgserver's --call-players for the call_players key when it is set (an empty or missing key, as in
// a file from an earlier release, keeps dgserver's default: on).
func CallPlayersFlags(cfg Config) []string { return keyFlags(cfg, []string{"call_players"}) }

// ChatRoomsFlags is dgserver's --chat-rooms for the chat_rooms key when it is set (an empty or missing key, as in a
// file from an earlier release, keeps dgserver's default rooms). It comes before server_flags; dgserver checks it.
func ChatRoomsFlags(cfg Config) []string { return keyFlags(cfg, []string{"chat_rooms"}) }

// MatchHistoryFlags is dgserver's --match-history-names for the match_history_names key when it is set (an empty or
// missing key, as in a file from an earlier release, keeps dgserver's default: on). It comes before server_flags;
// dgserver checks it.
func MatchHistoryFlags(cfg Config) []string { return keyFlags(cfg, []string{"match_history_names"}) }

// ratingKeys are Start-Server.ini's skill rating and Leaderboard keys, each dgserver's flag of the same name:
// rating_leaderboard (the Leaderboard ranks by the rating), show_rating (players see their rating in the main menu's
// profile box), leaderboard_active_games and leaderboard_active_days (the Leaderboard lists only the players with that
// many rated games in those days).
var ratingKeys = []string{"rating_leaderboard", "show_rating", "leaderboard_active_games", "leaderboard_active_days"}

// RatingFlags are dgserver's --rating-leaderboard, --show-rating, --leaderboard-active-games and
// --leaderboard-active-days for the keys that are set (an empty or missing key, as in a file from an earlier release,
// keeps dgserver's default: on, on, 3 and 28). They come before server_flags; dgserver checks them.
func RatingFlags(cfg Config) []string { return keyFlags(cfg, ratingKeys) }

// MatchRecordFlags is dgserver's --match-record for the match_record key when it is set (an empty or missing key, as
// in a file from an earlier release, keeps dgserver's default: off). It comes before server_flags; dgserver checks
// it.
func MatchRecordFlags(cfg Config) []string { return keyFlags(cfg, []string{"match_record"}) }

// HalloweenFlags is dgserver's --halloween for the halloween key when it is set (an empty or missing key, as in a file
// from an earlier release, keeps dgserver's default: off). It comes before server_flags; dgserver checks it.
func HalloweenFlags(cfg Config) []string { return keyFlags(cfg, []string{"halloween"}) }

// pauseKeys are Start-Server.ini's pause keys (PAUSE1), each dgserver's flag of the same name (pause_per_team →
// --pause-per-team).
var pauseKeys = []string{"pause", "pause_per_team", "pause_other_after", "pause_max", "pause_countdown"}

// PauseFlags are dgserver's pause flags for the pause keys that are set (an empty or missing key, as in a file from an
// earlier release, keeps dgserver's default: on, 3 per team, 60s, 5m, 3). They come before server_flags; dgserver
// checks them.
func PauseFlags(cfg Config) []string { return keyFlags(cfg, pauseKeys) }

// IssuesFlags is dgserver's --issues for the issues key when it is set (an empty or missing key, as in a file from an
// earlier release, keeps dgserver's default: off). It comes before server_flags; dgserver checks it.
func IssuesFlags(cfg Config) []string { return keyFlags(cfg, []string{"issues"}) }

// MapFlags are dgserver's --map and --custom-maps for the map and custom_maps keys that are set (an empty or missing
// key, as in a file from an earlier release, keeps dgserver's default: SM_Map_v5, no other map for custom games). They
// come before server_flags; dgserver checks them.
func MapFlags(cfg Config) []string { return keyFlags(cfg, []string{"map", "custom_maps"}) }

// RulesFlags are dgserver's --rule-presets and --default-rules for the rule_presets and default_rules keys that are set
// (an empty or missing key, as in a file from an earlier release, keeps dgserver's default: the built-in presets, every
// lobby on the standard game). They come before server_flags; dgserver reads the file and checks the id at its start.
func RulesFlags(cfg Config) []string { return keyFlags(cfg, []string{"rule_presets", "default_rules"}) }

// keyFlags are "--<key with dashes>=<value>" for each of keys that cfg sets.
func keyFlags(cfg Config, keys []string) []string {
	var f []string
	for _, k := range keys {
		if v := strings.TrimSpace(cfg[k]); v != "" {
			f = append(f, "--"+strings.ReplaceAll(k, "_", "-")+"="+v)
		}
	}
	return f
}

// noDiscordFlags turn every webhook and the events' bot off: Start-Client's server for This PC never posts to Discord
// and never reads from it, whatever Start-Server.ini's server_flags say (later flags win).
func noDiscordFlags() []string {
	var f []string
	for _, k := range discordKeys {
		if strings.HasPrefix(k, "discord_webhook") || k == "discord_bot_token" || k == "discord_events_guild" {
			f = append(f, "--"+strings.ReplaceAll(k, "_", "-")+"=")
		}
	}
	return f
}
