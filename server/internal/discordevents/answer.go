package discordevents

import (
	"net/url"
	"time"
)

// AnswerVersion is the public list's interface version ("v").
const AnswerVersion = 1

// Answer is the website's /api/site/events (interface 1):
//
//	{"v":1,"on":true,"updated":"2026-12-17T10:00:00Z","stale":false,"events":[{"id":"…","name":"…","text":"…",
//	 "start":"…","end":"…"|null,"live":false,"kind":"voice"|"stage"|"external","place":"…"|null,"interested":12|null,
//	 "repeats":false,"cover":"/api/site/events/<id>/cover?h=<hash>"|null,"link":"https://…"}]}
//
// Times are RFC 3339 in UTC. name and text are plain text: a page sets them as text, never as HTML.
type Answer struct {
	V       int     `json:"v"`
	On      bool    `json:"on"`      // false: this server shows no events (no settings)
	Updated *string `json:"updated"` // when Discord last answered (null: not yet)
	Stale   bool    `json:"stale"`   // the list is older than StalePolls poll times, or Discord never answered
	Events  []Event `json:"events"`  // live events first, then by start; at most MaxEvents
}

// Event is one event of the public list.
type Event struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Text       string  `json:"text"`
	Start      string  `json:"start"`
	End        *string `json:"end"`
	Live       bool    `json:"live"`       // Discord's status "active": started and not ended
	Kind       string  `json:"kind"`       // voice, stage (in a channel of the Discord server) or external (elsewhere)
	Place      *string `json:"place"`      // an external event's location as its organiser typed it; null otherwise
	Interested *int    `json:"interested"` // Discord's count of interested members; null when Discord sent none
	Repeats    bool    `json:"repeats"`    // the event has a recurrence rule (start is the next time)
	Cover      *string `json:"cover"`      // the server's own copy of the cover picture; null for none
	Link       string  `json:"link"`
}

// Off is the answer of a server without the settings.
func Off() Answer { return Answer{V: AnswerVersion, Events: []Event{}} }

// Events is the public list as it is now (a nil Poller: Off).
func (p *Poller) Events() any {
	if p == nil {
		return Off()
	}
	return p.answer(p.o.Now())
}

// shown is the drop-out rule: an event shows until its end time, or without one until Grace after its start time.
// One exception: an event that Discord's fresh list calls active is still running, so it shows whatever its times
// say (a voice event runs until its organiser ends it). With a stale list that is not known, and the times decide.
func shown(e event, now time.Time, stale bool) bool {
	if e.Live && !stale {
		return true
	}
	end := e.Start.Add(Grace)
	if e.End != nil {
		end = *e.End
	}
	return now.Before(end)
}

// staleLocked: the list is older than StalePolls poll times, or Discord has not answered yet and a read has failed.
func (p *Poller) staleLocked(now time.Time) bool {
	if p.updated.IsZero() {
		return p.failures > 0
	}
	return now.Sub(p.updated) > time.Duration(StalePolls)*p.s.poll()
}

func (p *Poller) answer(now time.Time) Answer {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := Answer{V: AnswerVersion, On: true, Stale: p.staleLocked(now), Events: []Event{}}
	if !p.updated.IsZero() {
		s := p.updated.UTC().Format(time.RFC3339)
		out.Updated = &s
	}
	for _, e := range p.events { // sorted: live first, then by start
		if len(out.Events) == MaxEvents {
			break
		}
		if !shown(e, now, out.Stale) {
			continue
		}
		v := Event{ID: e.ID, Name: e.Name, Text: e.Text, Start: e.Start.UTC().Format(time.RFC3339), Live: e.Live,
			Kind: e.Kind, Interested: e.Interested, Repeats: e.Repeats, Link: p.s.link(e.ID)}
		if e.End != nil {
			s := e.End.UTC().Format(time.RFC3339)
			v.End = &s
		}
		if e.Place != "" {
			s := e.Place
			v.Place = &s
		}
		if c, ok := p.covers[e.ID]; ok && !c.Refused && c.Hash == e.Image && e.Image != "" {
			s := CoverAddress(e.ID, c.Hash)
			v.Cover = &s
		}
		out.Events = append(out.Events, v)
	}
	return out
}

// CoverAddress is a cover's address on the website, with its hash so that a changed cover has a new address.
func CoverAddress(id, hash string) string {
	return "/api/site/events/" + url.PathEscape(id) + "/cover?h=" + url.QueryEscape(hash)
}
