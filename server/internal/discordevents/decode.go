package discordevents

import (
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"time"
)

// Discord's numbers (Guild Scheduled Event Status, Guild Scheduled Event Entity Types).
const (
	statusScheduled = 1
	statusActive    = 2
	// 3 completed, 4 canceled: never kept

	entityStage    = 1
	entityVoice    = 2
	entityExternal = 3
)

// maxDecoded is the most events one answer is read for (Discord allows a server 100 scheduled or active events).
const maxDecoded = 200

// apiEvent is the part of Discord's guild scheduled event object that is read. The creator (creator_id, creator: a
// user object with its name) and the channel are left out on purpose: no user name and no channel leaves the server.
type apiEvent struct {
	ID          string  `json:"id"`
	GuildID     string  `json:"guild_id"`
	Name        string  `json:"name"`
	Description *string `json:"description"`
	Start       string  `json:"scheduled_start_time"`
	End         *string `json:"scheduled_end_time"`
	Status      int     `json:"status"`
	EntityType  int     `json:"entity_type"`
	Metadata    *struct {
		Location *string `json:"location"`
	} `json:"entity_metadata"`
	UserCount  *int            `json:"user_count"`
	Image      *string         `json:"image"`
	Recurrence json.RawMessage `json:"recurrence_rule"`
}

// event is one event as it is kept (in memory and in the cache file): already cleaned, nothing of its creator.
type event struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Text       string     `json:"text"`
	Start      time.Time  `json:"start"`
	End        *time.Time `json:"end"`
	Live       bool       `json:"live"`
	Kind       string     `json:"kind"`
	Place      string     `json:"place"`
	Interested *int       `json:"interested"`
	Repeats    bool       `json:"repeats"`
	Image      string     `json:"image"` // the cover's hash at Discord ("" = none)
}

// hashRe is a cover's hash as Discord gives it (hex today; an "a_" prefix marks an animated picture elsewhere).
var hashRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func okHash(h string) bool { return hashRe.MatchString(h) }

// decode reads Discord's answer to the list request: the scheduled and active events of guild, cleaned, live ones
// first, then by start time. An event that can't be used (no id, another server's, a status or type this package
// doesn't know, a start time that can't be read) is left out and counted; only an answer that is no list at all is an
// error.
func decode(body []byte, guild string) (events []event, skipped int, err error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, 0, errors.New("an answer that is no list of events")
	}
	if len(raw) > maxDecoded {
		skipped += len(raw) - maxDecoded
		raw = raw[:maxDecoded]
	}
	seen := map[string]bool{}
	events = []event{}
	for _, r := range raw {
		var a apiEvent
		if json.Unmarshal(r, &a) != nil {
			skipped++
			continue
		}
		e, ok := a.event(guild)
		if !ok || seen[e.ID] {
			if a.Status != 3 && a.Status != 4 { // a finished event is no fault
				skipped++
			}
			continue
		}
		seen[e.ID] = true
		events = append(events, e)
	}
	sortEvents(events)
	return events, skipped, nil
}

// event is a's kept form (false: not usable).
func (a apiEvent) event(guild string) (event, bool) {
	if !isDigits(a.ID) || len(a.ID) > 20 || (a.GuildID != "" && a.GuildID != guild) {
		return event{}, false
	}
	if a.Status != statusScheduled && a.Status != statusActive {
		return event{}, false
	}
	e := event{ID: a.ID, Live: a.Status == statusActive, Interested: a.UserCount, Repeats: isSet(a.Recurrence)}
	switch a.EntityType {
	case entityStage:
		e.Kind = "stage"
	case entityVoice:
		e.Kind = "voice"
	case entityExternal:
		e.Kind = "external"
		if a.Metadata != nil && a.Metadata.Location != nil {
			e.Place = CleanLine(*a.Metadata.Location, maxPlace)
		}
	default:
		return event{}, false
	}
	start, ok := parseTime(a.Start)
	if !ok {
		return event{}, false
	}
	e.Start = start
	if a.End != nil {
		if end, ok := parseTime(*a.End); ok && end.After(start) {
			e.End = &end
		}
	}
	if e.Name = CleanLine(a.Name, maxName); e.Name == "" {
		e.Name = "Event"
	}
	if a.Description != nil {
		e.Text = CleanText(*a.Description)
	}
	if e.Interested != nil && *e.Interested < 0 {
		e.Interested = nil
	}
	if a.Image != nil && okHash(*a.Image) {
		e.Image = *a.Image
	}
	return e, true
}

// isSet reports a JSON value that is there and not null.
func isSet(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }

// parseTime reads one of Discord's ISO 8601 timestamps (with or without fractions of a second) as UTC, to the second.
func parseTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil || t.Year() < 2015 || t.Year() > 9999 {
		return time.Time{}, false
	}
	return t.UTC().Truncate(time.Second), true
}

// sortEvents orders the list: live events first, then by start time, then by id.
func sortEvents(events []event) {
	sort.SliceStable(events, func(i, j int) bool {
		a, b := events[i], events[j]
		switch {
		case a.Live != b.Live:
			return a.Live
		case !a.Start.Equal(b.Start):
			return a.Start.Before(b.Start)
		case len(a.ID) != len(b.ID):
			return len(a.ID) < len(b.ID)
		}
		return a.ID < b.ID
	})
}
