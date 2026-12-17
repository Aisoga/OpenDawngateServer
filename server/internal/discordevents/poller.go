package discordevents

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Timeout bounds every request (connecting, the answer's head, the whole answer).
	Timeout = 10 * time.Second
	// maxListBody is the longest list answer read (100 events of a few kB each are far below it).
	maxListBody = 2 << 20
	// maxBackoff is the longest wait after repeated failures; maxHold the longest wait a 429 or a bucket header can
	// ask for.
	maxBackoff = 30 * time.Minute
	maxHold    = time.Hour
	// FileName is the kept list's file in Options.Dir, beside the covers.
	FileName    = "events.json"
	fileVersion = 1
)

// Options are a Poller's surroundings.
type Options struct {
	// Dir is the folder for the kept list (FileName) and the covers; "" keeps the list in memory only and shows no
	// cover.
	Dir string
	// Logf gets one line per change of state (nil = none). No line ever holds the token.
	Logf func(format string, a ...any)
	// UserAgent is sent with each request; Discord asks a bot for "DiscordBot (<url>, <version>)" ("" = that form
	// without a project's address).
	UserAgent string
	// Client replaces the HTTP client (tests); nil = one with Timeout everywhere and no redirects.
	Client *http.Client
	// Now is the clock (nil = time.Now).
	Now func() time.Time
}

// Poller keeps a Discord server's scheduled and active events: read by its own goroutine (Start), served by Events
// and Cover from memory and the cover files. The methods of a nil *Poller answer "off": a server without the
// settings.
type Poller struct {
	s  Settings
	o  Options
	cl *http.Client

	mu       sync.RWMutex
	events   []event          // Discord's last list (or the file's), sorted
	updated  time.Time        // when Discord last answered with a list (zero: never)
	failures int              // failed reads in a row
	covers   map[string]cover // by event id

	// the goroutine's own (round)
	state, coverState string
	saveFailed        bool

	startOnce, closeOnce sync.Once
	cancel               context.CancelFunc
	done                 chan struct{}
}

// kept is the cache file: the last list as it was read, so a restart or an outage shows it.
type kept struct {
	V       int              `json:"v"`
	Guild   string           `json:"guild"`
	Updated time.Time        `json:"updated"`
	Events  []event          `json:"events"`
	Covers  map[string]cover `json:"covers"`
}

// New checks the settings and makes the poller: nil (and no error) without the settings. It reads the kept list of
// the same Discord server from Options.Dir, so the events show before Discord has answered; no request is made and
// no goroutine runs before Start.
func New(s Settings, o Options) (*Poller, error) {
	if err := s.Check(); err != nil {
		return nil, err
	}
	if !s.On() {
		return nil, nil
	}
	s.Token, s.Guild, s.Invite = strings.TrimSpace(s.Token), strings.TrimSpace(s.Guild), strings.TrimSpace(s.Invite)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.UserAgent == "" {
		o.UserAgent = "DiscordBot (https://localhost, 1)"
	}
	p := &Poller{s: s, o: o, cl: o.Client, events: []event{}, covers: map[string]cover{}, done: make(chan struct{})}
	if p.cl == nil {
		p.cl = defaultClient()
	}
	p.load()
	return p, nil
}

func defaultClient() *http.Client {
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: Timeout}).DialContext,
		TLSHandshakeTimeout: Timeout, ResponseHeaderTimeout: Timeout}
	return &http.Client{Timeout: Timeout, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// Start runs the poller's goroutine: a read at once, then one every Settings.Poll (later after a failure).
func (p *Poller) Start() {
	if p == nil {
		return
	}
	p.startOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		p.cancel = cancel
		go func() {
			defer close(p.done)
			for {
				wait := p.round(ctx)
				if ctx.Err() != nil {
					return
				}
				t := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					t.Stop()
					return
				case <-t.C:
				}
			}
		}()
	})
}

// Close stops the goroutine (the request in flight is aborted) and waits for it.
func (p *Poller) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.startOnce.Do(func() {}) // a closed poller never starts
		if p.cancel == nil {
			return
		}
		p.cancel()
		<-p.done
	})
}

func (p *Poller) logf(format string, a ...any) {
	if p.o.Logf != nil {
		p.o.Logf("discord events: "+format, a...)
	}
}

// round reads the list once (and then the covers it lacks) and returns the wait before the next round.
func (p *Poller) round(ctx context.Context) time.Duration {
	events, skipped, hold, ferr := p.fetch(ctx)
	if ctx.Err() != nil {
		return 0
	}
	if ferr != nil {
		p.mu.Lock()
		p.failures++
		n, have := p.failures, len(p.events)
		p.mu.Unlock()
		wait := max(backoff(p.s.poll(), n), hold)
		if key := "failed " + ferr.key; p.state != key {
			p.state = key
			p.logf("FAILED: %s; the last list (%s) stays, next try in %v", ferr.text, plural(have, "event"),
				wait.Round(time.Second))
		}
		return wait
	}
	live := 0
	for _, e := range events {
		if e.Live {
			live++
		}
	}
	p.mu.Lock()
	p.events, p.updated, p.failures = events, p.o.Now().UTC().Truncate(time.Second), 0
	ids := map[string]string{}
	for _, e := range events {
		ids[e.ID] = e.Image
	}
	for id, c := range p.covers {
		if ids[id] != c.Hash {
			delete(p.covers, id)
		}
	}
	p.mu.Unlock()
	if p.state != "ok" {
		what := "read from Discord"
		if p.state != "" {
			what = "works again"
		}
		left := ""
		if skipped > 0 {
			left = fmt.Sprintf(", %d left out (not readable)", skipped)
		}
		p.state = "ok"
		p.logf("%s: %s, %d live%s", what, plural(len(events), "event"), live, left)
	}
	p.loadCovers(ctx)
	p.save()
	return max(p.s.poll(), hold)
}

// backoff is the wait after the n-th failure in a row: the poll time, doubled per further failure, at most
// maxBackoff (or the poll time, if that is longer).
func backoff(poll time.Duration, n int) time.Duration {
	d := poll
	for i := 1; i < n && d < maxBackoff; i++ {
		d *= 2
	}
	return max(min(d, maxBackoff), poll)
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// fetchError is a failed read: key names its kind (a new log line only when the kind changes), text says it.
type fetchError struct{ key, text string }

// fetch asks Discord for the list. hold is a wait Discord asked for (a 429's retry_after, or the bucket's reset when
// no request is left in it).
func (p *Poller) fetch(ctx context.Context) (events []event, skipped int, hold time.Duration, ferr *fetchError) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.s.listURL(), nil)
	if err != nil {
		return nil, 0, 0, &fetchError{"request", "the request can't be made"}
	}
	req.Header.Set("Authorization", "Bot "+p.s.Token)
	req.Header.Set("User-Agent", p.o.UserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := p.cl.Do(req)
	if err != nil {
		return nil, 0, 0, &fetchError{"net", "no answer from Discord (" + cleanErr(err).Error() + ")"}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListBody+1))
	if resp.Header.Get("X-RateLimit-Remaining") == "0" {
		hold = seconds(resp.Header.Get("X-RateLimit-Reset-After"))
	}
	switch st := resp.StatusCode; {
	case st == http.StatusOK:
		if err != nil {
			return nil, 0, hold, &fetchError{"net", "the answer broke off (" + cleanErr(err).Error() + ")"}
		}
		if len(body) > maxListBody {
			return nil, 0, hold, &fetchError{"long", "an answer longer than 2 MB"}
		}
		events, skipped, err = decode(body, p.s.Guild)
		if err != nil {
			return nil, 0, hold, &fetchError{"decode", err.Error()}
		}
		return events, skipped, hold, nil
	case st == http.StatusTooManyRequests:
		var limit struct {
			RetryAfter float64 `json:"retry_after"`
		}
		wait := time.Duration(0)
		if json.Unmarshal(body, &limit) == nil {
			wait = secondsOf(limit.RetryAfter)
		}
		if wait == 0 {
			wait = seconds(resp.Header.Get("Retry-After"))
		}
		hold = max(hold, wait, time.Second)
		return nil, 0, hold, &fetchError{"429", fmt.Sprintf("Discord's rate limit (429, wait %v)", hold.Round(time.Second))}
	case st == http.StatusUnauthorized:
		return nil, 0, hold, &fetchError{"401", "Discord refuses the bot token (401): check discord_bot_token"}
	case st == http.StatusForbidden:
		return nil, 0, hold, &fetchError{"403", "the bot may not read this Discord server's events (403): is it a member of the server?"}
	case st == http.StatusNotFound:
		return nil, 0, hold, &fetchError{"404", "Discord knows no such server for this bot (404): check discord_events_guild and that the bot was invited"}
	case st >= 500:
		return nil, 0, hold, &fetchError{"5xx", fmt.Sprintf("Discord has a problem (%d)", st)}
	default:
		return nil, 0, hold, &fetchError{strconv.Itoa(st), fmt.Sprintf("Discord answered %d", st)}
	}
}

// seconds reads a number of seconds (Discord's retry_after, Retry-After and X-RateLimit-Reset-After; fractions
// allowed) as a wait of at most maxHold; 0 for anything else.
func seconds(v string) time.Duration {
	f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		return 0
	}
	return secondsOf(f)
}

func secondsOf(f float64) time.Duration {
	if math.IsNaN(f) || f <= 0 {
		return 0
	}
	if f > maxHold.Seconds() {
		return maxHold
	}
	return time.Duration(math.Ceil(f*1000)) * time.Millisecond
}

// save writes the kept list (the temporary file renamed over the old one). Without Options.Dir nothing is kept.
func (p *Poller) save() {
	if p.o.Dir == "" {
		return
	}
	p.mu.RLock()
	k := kept{V: fileVersion, Guild: p.s.Guild, Updated: p.updated, Events: p.events, Covers: map[string]cover{}}
	for id, c := range p.covers {
		if !c.Refused { // a refused cover is tried once more after a restart
			k.Covers[id] = c
		}
	}
	b, err := json.MarshalIndent(k, "", " ")
	p.mu.RUnlock()
	if err == nil {
		err = writeFile(p.o.Dir, FileName, append(b, '\n'))
	}
	if failed := err != nil; failed != p.saveFailed {
		if p.saveFailed = failed; failed {
			p.logf("the list can't be kept for a restart: %v", err)
		}
	}
}

// writeFile writes dir/name by a temporary file and a rename, so a reader never sees half a file.
func writeFile(dir, name string, b []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// load reads the kept list: only a file of this version and this Discord server; a cover whose file is gone is
// forgotten (and loaded again).
func (p *Poller) load() {
	if p.o.Dir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(p.o.Dir, FileName))
	if err != nil {
		return
	}
	var k kept
	if json.Unmarshal(b, &k) != nil || k.V != fileVersion || k.Guild != p.s.Guild || k.Updated.IsZero() {
		return
	}
	for _, e := range k.Events {
		if !isDigits(e.ID) || len(e.ID) > 20 || len(p.events) >= maxDecoded || (e.Image != "" && !okHash(e.Image)) {
			continue
		}
		p.events = append(p.events, e)
		if c, ok := k.Covers[e.ID]; ok && !c.Refused && c.Hash == e.Image && mimeOf[c.Type] != "" {
			if st, err := os.Stat(filepath.Join(p.o.Dir, coverFile(e.ID, c))); err == nil && st.Mode().IsRegular() {
				p.covers[e.ID] = c
			}
		}
	}
	sortEvents(p.events)
	p.updated = k.Updated.UTC()
	p.logf("the kept list of %s (read %s) shows until Discord answers", plural(len(p.events), "event"),
		p.updated.Format(time.RFC3339))
}
