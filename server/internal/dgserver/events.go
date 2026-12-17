package dgserver

import (
	"flag"
	"fmt"
	"path/filepath"
	"time"

	"dawngate/server/internal/discordevents"
	"dawngate/server/internal/project"
	"dawngate/server/internal/version"
)

// eventsDirName is the folder in the data folder that keeps the events' list and covers.
const eventsDirName = "discord_events"

// eventsFlags are the flags of the community's Discord events on the website (Start-Server.ini's discord_bot_token,
// discord_events_guild, discord_events_poll). The bot token is a secret: it is never logged, and the flag listing
// (-h) shows only its empty default.
type eventsFlags struct {
	token, guild, base *string
	poll               *time.Duration
}

// addEventsFlags declares the flags on fs.
func addEventsFlags(fs *flag.FlagSet) *eventsFlags {
	return &eventsFlags{
		token: fs.String("discord-bot-token", "", "the token of a Discord bot that is a member of your Discord server (keep it secret): with --discord-events-guild the website's /api/site/events lists the server's scheduled events; the bot only reads; empty = none"),
		guild: fs.String("discord-events-guild", "", "the id (digits) of the Discord server whose scheduled events the website lists; needs --discord-bot-token and a website (--web-port)"),
		poll:  fs.Duration("discord-events-poll", discordevents.DefaultPoll, "how often the events are read from Discord (at least 30s)"),
		base:  fs.String("test-discord-events-base", "", "test aid, only with --test-discord-local: a local fake Discord for the events (http://127.x.x.x:<port>; its API under /api/v10, its CDN at the root)"),
	}
}

// settings checks the flags (the error names the flag, never the token).
func (e *eventsFlags) settings(allowLocal bool) (discordevents.Settings, error) {
	s := discordevents.Settings{Token: *e.token, Guild: *e.guild, Poll: *e.poll, AllowLocal: allowLocal, LocalBase: *e.base}
	if err := s.Check(); err != nil {
		return s, fmt.Errorf("--%v", err)
	}
	return s, nil
}

// openEvents makes the events' poller (not started: it shows the kept list at once) and the start-up line's text.
// Nothing is read from Discord without a website to show the events on: the poller is nil then, as without the
// settings. The events' links use --discord-invite when it is the server's own invite link (cfg.discordInvite: nil
// is the community's and "" is off, neither of which is known to belong to the events' Discord server).
func openEvents(cfg config, logf func(format string, a ...any)) (*discordevents.Poller, string, error) {
	s := cfg.events
	if cfg.discordInvite != nil {
		s.Invite = *cfg.discordInvite
	}
	if s.On() && cfg.web.port == 0 {
		return nil, "off (set, but this server has no website to show them on: --web-port)", nil
	}
	o := discordevents.Options{Logf: logf, UserAgent: "DiscordBot (" + project.Page + ", " + version.String() + ")"}
	if cfg.dataDir != "" {
		o.Dir = filepath.Join(cfg.dataDir, eventsDirName)
	}
	p, err := discordevents.New(s, o)
	if err != nil {
		return nil, "", fmt.Errorf("discord events: %v", err)
	}
	note := s.Describe()
	if p != nil {
		if o.Dir == "" {
			note += "; no data folder: the list is not kept and no cover is shown"
		} else {
			note += "; the list and the covers kept in " + o.Dir
		}
	}
	return p, note, nil
}
