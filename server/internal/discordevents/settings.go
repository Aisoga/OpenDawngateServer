// Package discordevents reads a Discord server's scheduled events with a bot token and keeps the upcoming and live ones
// for the website's public JSON (/api/site/events): a community's events on its own site. Read-only: one GET of
// Discord's list every few minutes and one GET per cover picture from Discord's CDN; nothing is ever written to
// Discord. Stdlib only.
//
// Discord's side, from its developer documentation (Guild Scheduled Event; Reference: Image Formats, Message
// Formatting; Rate Limits):
//
//	GET https://discord.com/api/v10/guilds/<server id>/scheduled-events?with_user_count=true
//	    Authorization: Bot <token>     User-Agent: DiscordBot (<url>, <version>)
//	    → a list of events: id, guild_id, channel_id, name (1-100), description (1-1000), scheduled_start_time,
//	      scheduled_end_time, status (1 scheduled, 2 active, 3 completed, 4 canceled), entity_type (1 stage, 2 voice,
//	      3 external), entity_metadata.location, user_count, image (the cover's hash), recurrence_rule, creator
//	GET https://cdn.discordapp.com/guild-events/<event id>/<image hash>.png?size=<a power of two>
//	429 → {"retry_after": <seconds>} (also the Retry-After header); X-RateLimit-Remaining / -Reset-After per answer
//
// The poller never slows the server: its own goroutine, 10 s timeouts, no redirects, a 429's wait obeyed, failures
// backed off, one log line per change of state. The bot token is a secret: it is sent only to the API (never to the
// CDN) and appears in no log line and no error.
package discordevents

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// DefaultPoll is how often Discord's list is read; MinPoll is the shortest setting.
	DefaultPoll = 2 * time.Minute
	MinPoll     = 30 * time.Second
	// minLocalPoll is the shortest setting against a local test API (Settings.LocalBase).
	minLocalPoll = time.Second
	// DefaultAPI and DefaultCDN are Discord's addresses, the only ones without the test aid.
	DefaultAPI = "https://discord.com/api/v10"
	DefaultCDN = "https://cdn.discordapp.com"
	// Grace is how long an event without an end time is shown after its start time when nothing newer says it is
	// still running (Discord itself cancels an event that never started "after a few hours").
	Grace = 3 * time.Hour
	// MaxEvents is the most events the public list holds.
	MaxEvents = 25
	// StalePolls: the list is "stale" once it is older than this many poll intervals.
	StalePolls = 3
)

// Settings are the events' settings (dgserver's --discord-bot-token, --discord-events-guild, --discord-events-poll).
type Settings struct {
	// Token is the bot's token (a secret; "" with an empty Guild = off).
	Token string
	// Guild is the Discord server's id (digits).
	Guild string
	// Poll is the time between two reads of the list (0 = DefaultPoll).
	Poll time.Duration
	// Invite is the server's own invite link (https://discord.gg/<code> or https://discord.com/invite/<code>; "" =
	// none): with one, an event's link is the invite with ?event=<id>, which also works for a visitor who is not a
	// member yet.
	Invite string
	// AllowLocal is the test aid (--test-discord-local): only with it LocalBase may be set.
	AllowLocal bool
	// LocalBase is a local fake Discord, http://127.x.x.x:<port>: its API under /api/v10, its CDN at the root. Never
	// usable without AllowLocal.
	LocalBase string
}

// On reports whether the events are set (after Check: both the token and the server id).
func (s Settings) On() bool {
	return strings.TrimSpace(s.Token) != "" && strings.TrimSpace(s.Guild) != ""
}

var (
	botTokenRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,200}$`)
	inviteRe   = regexp.MustCompile(`^https://(?:discord\.gg|discord\.com/invite)/([A-Za-z0-9-]{2,32})$`)
)

// Check validates the settings. Its errors begin with the flag's name without the dashes ("discord-events-guild: …")
// and never contain the token.
func (s Settings) Check() error {
	token, guild := strings.TrimSpace(s.Token), strings.TrimSpace(s.Guild)
	if s.LocalBase != "" {
		if !s.AllowLocal {
			return errors.New("test-discord-events-base: only with --test-discord-local (a test aid)")
		}
		if err := checkLocalBase(s.LocalBase); err != nil {
			return fmt.Errorf("test-discord-events-base: %v", err)
		}
	}
	if token == "" && guild == "" {
		return nil
	}
	if guild == "" {
		return errors.New("discord-events-guild: missing (the events need the bot token and the Discord server's id)")
	}
	if token == "" {
		return errors.New("discord-bot-token: missing (the events need the bot token and the Discord server's id)")
	}
	if !isDigits(guild) || len(guild) > 20 {
		return errors.New("discord-events-guild: a Discord server's id is digits only (in Discord with Developer Mode on: right-click the server, Copy Server ID)")
	}
	switch {
	case len(token) > 4 && strings.EqualFold(token[:4], "bot "):
		return errors.New(`discord-bot-token: leave out the word "Bot" (only the token itself)`)
	case !botTokenRe.MatchString(token):
		return errors.New("discord-bot-token: not a bot token (copy it again from the application's Bot page in Discord's Developer Portal)")
	}
	if s.Poll != 0 && s.Poll < s.minPoll() {
		return fmt.Errorf("discord-events-poll: at least %v", s.minPoll())
	}
	return nil
}

func (s Settings) minPoll() time.Duration {
	if s.AllowLocal && s.LocalBase != "" {
		return minLocalPoll
	}
	return MinPoll
}

func (s Settings) poll() time.Duration {
	if s.Poll <= 0 {
		return DefaultPoll
	}
	return s.Poll
}

// apiBase and cdnBase are where the requests go: Discord's own addresses, or with the test aid the local fake's.
func (s Settings) apiBase() string {
	if s.AllowLocal && s.LocalBase != "" {
		return strings.TrimRight(s.LocalBase, "/") + "/api/v10"
	}
	return DefaultAPI
}

func (s Settings) cdnBase() string {
	if s.AllowLocal && s.LocalBase != "" {
		return strings.TrimRight(s.LocalBase, "/")
	}
	return DefaultCDN
}

// listURL is the list's address; coverURL a cover's (id digits, hash checked by okHash: nothing else reaches a URL).
func (s Settings) listURL() string {
	return s.apiBase() + "/guilds/" + strings.TrimSpace(s.Guild) + "/scheduled-events?with_user_count=true"
}

func (s Settings) coverURL(id, hash string) string {
	return fmt.Sprintf("%s/guild-events/%s/%s.%s?size=%d", s.cdnBase(), id, hash, coverFormat, coverSize)
}

// link is an event's address for a visitor: the server's invite with ?event=<id> when it has its own invite link,
// else Discord's address of the event (which opens only for a member of the server).
func (s Settings) link(id string) string {
	if m := inviteRe.FindStringSubmatch(strings.TrimSpace(s.Invite)); m != nil {
		return "https://discord.gg/" + m[1] + "?event=" + id
	}
	return "https://discord.com/events/" + strings.TrimSpace(s.Guild) + "/" + id
}

// Describe is the start-up line's text after "discord events: ": the server id, never the token.
func (s Settings) Describe() string {
	if !s.On() {
		return "off (no --discord-bot-token with --discord-events-guild)"
	}
	text := fmt.Sprintf("server id %s read every %v with the bot token (not shown)", strings.TrimSpace(s.Guild), s.poll())
	if s.AllowLocal && s.LocalBase != "" {
		if u, err := url.Parse(s.LocalBase); err == nil {
			text += ", local test API " + u.Host
		}
	}
	if inviteRe.MatchString(strings.TrimSpace(s.Invite)) {
		return text + "; links by the server's invite"
	}
	return text + "; links to discord.com/events (members only: set --discord-invite to the server's own invite)"
}

// checkLocalBase accepts http://127.x.x.x:<port> only.
func checkLocalBase(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("not an address")
	}
	if u.Scheme != "http" || !isLoopback4(u.Hostname()) || u.Port() == "" {
		return errors.New("only http://127.x.x.x:<port> (a local fake Discord)")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || strings.Trim(u.Path, "/") != "" {
		return errors.New("only http://127.x.x.x:<port>, without a path, query or user")
	}
	return nil
}

// isLoopback4 reports whether host is a literal loopback IPv4 address (no name: a local fake needs no DNS).
func isLoopback4(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.To4() != nil && ip.IsLoopback()
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// cleanErr strips the request's address from an HTTP client error (a *url.Error's text is `Get "<url>": <cause>`).
func cleanErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return fmt.Errorf("timed out: %w", ue.Err)
		}
		return ue.Err
	}
	return err
}
