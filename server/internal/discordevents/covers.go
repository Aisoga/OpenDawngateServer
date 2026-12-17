package discordevents

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
)

// A cover is asked from Discord's CDN as a PNG at most coverSize pixels wide (the CDN's size parameter takes a power
// of two from 16 to 4096) and kept only if it is at most MaxCover bytes and a PNG, JPEG or WebP picture by its first
// bytes (whatever the answer's Content-Type says).
const (
	coverFormat = "png"
	coverSize   = 1024
	MaxCover    = 4 << 20
)

// cover is what is known of one event's cover: the hash it was loaded for and its kind, or that it was refused.
type cover struct {
	Hash    string `json:"hash"`
	Type    string `json:"type,omitempty"` // png, jpg or webp
	Refused bool   `json:"refused,omitempty"`
}

// mimeOf is the Content-Type a kept cover is served with.
var mimeOf = map[string]string{"png": "image/png", "jpg": "image/jpeg", "webp": "image/webp"}

// coverFileRe matches this package's own files in its folder (a cover, or one being written): nothing else there is
// ever deleted.
var coverFileRe = regexp.MustCompile(`^[0-9]{1,20}_[A-Za-z0-9_]{1,64}\.(png|jpg|webp)(\.tmp)?$`)

func coverFile(id string, c cover) string { return id + "_" + c.Hash + "." + c.Type }

// sniff names a picture's kind by its first bytes ("" = none of the three).
func sniff(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		return "jpg"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "webp"
	}
	return ""
}

// loadCovers loads the cover of each event that has one and whose current picture isn't known yet: each once. A
// refused one (too big, no picture, not there) is remembered and the event shows without a cover; a network failure,
// a 429 or a 5xx ends this round's loading and the rest is tried in the next round. Files of covers no event uses any
// more are removed.
func (p *Poller) loadCovers(ctx context.Context) {
	if p.o.Dir == "" {
		return
	}
	p.mu.RLock()
	var todo []event
	for _, e := range p.events {
		if e.Image != "" && p.covers[e.ID].Hash != e.Image {
			todo = append(todo, e)
		}
	}
	p.mu.RUnlock()
	state := ""
	for _, e := range todo {
		if ctx.Err() != nil {
			return
		}
		data, kind, refused, err := p.fetchCover(ctx, e.ID, e.Image)
		c := cover{Hash: e.Image, Type: kind}
		if err == nil && refused == "" {
			err = writeFile(p.o.Dir, coverFile(e.ID, c), data)
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			state = err.Error()
			break
		}
		if refused != "" {
			c = cover{Hash: e.Image, Refused: true}
			p.logf("the cover of event %s is not shown: %s", e.ID, refused)
		}
		p.mu.Lock()
		p.covers[e.ID] = c
		p.mu.Unlock()
	}
	if state != p.coverState {
		if p.coverState = state; state != "" {
			p.logf("covers: %s; tried again with the next read", state)
		} else {
			p.logf("covers: loaded again")
		}
	}
	p.sweep()
}

// fetchCover asks the CDN for one cover. refused says why the picture is not used (final for this hash); err is a
// failure worth another try. The request carries no token.
func (p *Poller) fetchCover(ctx context.Context, id, hash string) (data []byte, kind, refused string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.s.coverURL(id, hash), nil)
	if err != nil {
		return nil, "", "", errors.New("the request can't be made")
	}
	req.Header.Set("User-Agent", p.o.UserAgent)
	resp, err := p.cl.Do(req)
	if err != nil {
		return nil, "", "", fmt.Errorf("no answer from Discord's CDN (%v)", cleanErr(err))
	}
	defer resp.Body.Close()
	switch st := resp.StatusCode; {
	case st == http.StatusOK:
	case st == http.StatusTooManyRequests || st >= 500:
		return nil, "", "", fmt.Errorf("Discord's CDN answered %d", st)
	default: // 404, 403, 415, a redirect (never followed), …
		return nil, "", fmt.Sprintf("Discord's CDN answered %d", st), nil
	}
	if resp.ContentLength > MaxCover {
		return nil, "", "larger than 4 MB", nil
	}
	data, err = io.ReadAll(io.LimitReader(resp.Body, MaxCover+1))
	if err != nil {
		return nil, "", "", fmt.Errorf("a cover's download broke off (%v)", cleanErr(err))
	}
	if len(data) > MaxCover {
		return nil, "", "larger than 4 MB", nil
	}
	if kind = sniff(data); kind == "" {
		return nil, "", "neither a PNG, a JPEG nor a WebP picture", nil
	}
	return data, kind, "", nil
}

// sweep removes the cover files no kept event uses (an event that ended, a cover that changed).
func (p *Poller) sweep() {
	entries, err := os.ReadDir(p.o.Dir)
	if err != nil {
		return
	}
	p.mu.RLock()
	used := map[string]bool{}
	for id, c := range p.covers {
		if !c.Refused {
			used[coverFile(id, c)] = true
		}
	}
	p.mu.RUnlock()
	for _, e := range entries {
		if name := e.Name(); e.Type().IsRegular() && coverFileRe.MatchString(name) && !used[name] {
			os.Remove(filepath.Join(p.o.Dir, name))
		}
	}
}

// Cover is the kept cover of the event id: the picture, its Content-Type and the hash it has at Discord (the "h" of
// its address in the list). ok is false for an event without one.
func (p *Poller) Cover(id string) (body []byte, contentType, hash string, ok bool) {
	if p == nil || p.o.Dir == "" {
		return nil, "", "", false
	}
	p.mu.RLock()
	c, known := p.covers[id]
	p.mu.RUnlock()
	if !known || c.Refused || mimeOf[c.Type] == "" {
		return nil, "", "", false
	}
	b, err := os.ReadFile(filepath.Join(p.o.Dir, coverFile(id, c)))
	if err != nil || len(b) == 0 || len(b) > MaxCover {
		return nil, "", "", false
	}
	return b, mimeOf[c.Type], c.Hash, true
}
