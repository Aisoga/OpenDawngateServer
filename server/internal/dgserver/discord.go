package dgserver

import (
	"flag"
	"fmt"
	"time"

	"dawngate/server/internal/discordhook"
)

// discordFlags are the --discord-... flags (the Discord channel posts by webhook; Start-Server.ini's discord_...
// keys). The webhook URLs are secrets: they are never logged (discordhook.Mask), and the flag listing (-h) shows
// only their empty defaults.
type discordFlags struct {
	s                               discordhook.Settings
	names, resultModes, resultStyle *string
	webhook, board, result, srv     *string
	old                             map[string]*string // discordOldFlags
}

// addDiscordFlags declares the flags on fs.
func addDiscordFlags(fs *flag.FlagSet) *discordFlags {
	d := &discordFlags{s: discordhook.DefaultSettings()}
	d.webhook = fs.String("discord-webhook", "", "the Discord webhook (https://discord.com/api/webhooks/<id>/<token>; keep it secret) for the match results, unless they have their own; empty = off")
	d.board = fs.String("discord-webhook-board", "", "the Discord webhook for the one live message with the queue, the open custom games and the running matches, edited in place and never notifying (a channel of its own; only this one, never --discord-webhook; empty = off)")
	d.result = fs.String("discord-webhook-result", "", "the match results' own Discord webhook (empty = --discord-webhook)")
	d.srv = fs.String("discord-webhook-server", "", "the Discord webhook for the server's status (online, going down, back after a crash); only this one, never --discord-webhook; empty = none")
	d.names = fs.String("discord-names", "on", `Discord posts show player names: on, or off ("a player")`)
	d.resultModes = fs.String("discord-result-modes", "pvp,custom", "the modes whose match results are posted, comma-separated: pvp, custom, practice (also a practice group's game); none")
	d.resultStyle = fs.String("discord-result-style", "text", "how a match result is posted: text (a row per player with the items) or image (a picture of the scoreboard drawn with the game's art beside the content file; posts the game's art to Discord)")
	fs.BoolVar(&d.s.AllowLocal, "test-discord-local", false, "test aid: also accept http://127.x.x.x:<port>/api/webhooks/<id>/<token> webhooks (a local fake receiver)")
	d.old = map[string]*string{}
	for _, name := range discordOldFlags {
		d.old[name] = fs.String(name, "", "no longer used: the live message (--discord-webhook-board) took the queue message's place")
	}
	return d
}

// discordOldFlags are the flags of the queue message and its role ping, which the live message replaced. They are still
// taken, so a Start-Server.ini or a script of an earlier release starts the server, and change nothing.
var discordOldFlags = []string{"discord-webhook-queue", "discord-queue-ping", "discord-ping-cooldown", "discord-ping-min-wait",
	"discord-queue-edit"}

// oldNote is the start-up line for an operator who still has the queue message set up ("": nothing to say).
func (d *discordFlags) oldNote() string {
	if *d.old["discord-webhook-queue"] == "" && *d.old["discord-queue-ping"] == "" {
		return ""
	}
	return "discord: the queue message and its role ping are gone (discord_webhook_queue, discord_queue_ping): the live message " +
		"in a channel of its own shows the queue (discord_webhook_board), and the launcher notifies who wants to know"
}

// settings checks the flags (the error names the flag, never a URL).
func (d *discordFlags) settings() (discordhook.Settings, error) {
	s := d.s
	s.URLs = discordhook.URLs{Default: *d.webhook, Board: *d.board, Result: *d.result, Server: *d.srv}
	var err error
	if s.Names, err = discordhook.ParseOnOff(*d.names); err != nil {
		return s, fmt.Errorf("--discord-names: %v", err)
	}
	if s.ResultModes, err = discordhook.ParseModes(*d.resultModes); err != nil {
		return s, fmt.Errorf("--discord-result-modes: %v", err)
	}
	if s.ResultStyle, err = discordhook.ParseStyle(*d.resultStyle); err != nil {
		return s, fmt.Errorf("--discord-result-style: %v", err)
	}
	if err := s.Check(); err != nil {
		return s, fmt.Errorf("--%v", err)
	}
	return s, nil
}

// discordFlush is how long a stop waits for the Discord posts still queued (the "going down" post, the live message's
// "offline").
const discordFlush = 3 * time.Second
