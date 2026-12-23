package dgserver

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/discordhook"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/matchmaker"
)

// The live message in Discord (--discord-webhook-board; for operators: docs/hosting.md *Discord channel posts*): one
// message in a channel of its own that always shows who queues, the open custom games and the running matches. It is
// edited, never posted again, so it notifies nobody. Its id is kept in the data folder, so the next start goes on with
// the same message. A clean stop leaves "offline" in it; after a crash it shows the last state until the next start.

// boardFile holds the message's id in the data folder.
const boardFile = "discord_board.json"

const (
	boardLook      = 5 * time.Second  // how often the server's state is looked at
	boardEvery     = 10 * time.Second // the least time between two edits
	boardHeadEvery = 2 * time.Minute  // the same when only the number of players online changed
	boardRetryMin  = time.Minute      // after an edit that didn't reach Discord, doubling
	boardRetryMax  = time.Hour
	boardLines     = 8 // the most lobbies and the most matches listed: Discord takes 4096 characters
)

const (
	boardColor    = 0xD9A441
	boardColorOff = 0x7B7279
)

// boardHook is what the board needs of its webhook (*discordhook.Hook; a fake in the tests).
type boardHook interface {
	Edit(*discordhook.Ref, discordhook.Message)
}

// boardSource is what the board is made of (boardSourceOf: the Blaze server's).
type boardSource struct {
	online, inMatches func() int
	queue             func() (st matchmaker.QueueState, ok bool) // ok false without a matchmaker
	botsFill          func() bool
	lobbies           func() []blaze.CustomLobby
	matches           func() []blaze.HostedMatch
}

func boardSourceOf(bz *blaze.Server) boardSource {
	return boardSource{online: bz.OnlineUsers, inMatches: bz.PlayersInMatches,
		queue: func() (matchmaker.QueueState, bool) {
			if bz.MM == nil {
				return matchmaker.QueueState{}, false
			}
			return bz.MM.Snapshot(gmshost.ModePvP), true
		},
		botsFill: func() bool { return bz.Hosts != nil && bz.MMBots },
		lobbies:  bz.CustomLobbies, matches: bz.HostedMatches}
}

// boardText is the message's text: the line with the players online, and the rest. Times are Discord's own markup, which
// counts by itself in every reader's Discord. A lobby's title is never in it (its creator types it freely); names are
// left out without names. What has a mod says which.
func boardText(src boardSource, names bool) (head, body string) {
	head = "**" + count(src.online(), "player") + " online**"
	if n := src.inMatches(); n > 0 {
		head += fmt.Sprintf(", %d in a match", n)
	}
	var b strings.Builder
	if st, ok := src.queue(); ok {
		b.WriteString("**PvP queue**\n" + boardQueue(st, src.botsFill(), names) + "\n\n")
	}
	var lobbies, matches []string
	practice := 0
	for _, l := range src.lobbies() {
		if !l.Started {
			lobbies = append(lobbies, boardLobby(l, names))
		}
	}
	for _, m := range src.matches() {
		switch {
		case m.Lobby:
		case m.Mode == gmshost.ModePractice:
			practice++
		default:
			matches = append(matches, boardMatch(m))
		}
	}
	b.WriteString("**Open custom games**\n" + boardList(lobbies) + "\n\n**Running matches**\n")
	if practice > 0 {
		matches = append(matches, count(practice, "practice match"))
	}
	b.WriteString(boardList(matches))
	return head, b.String()
}

func boardList(lines []string) string {
	if len(lines) == 0 {
		return "none"
	}
	if n := len(lines) - boardLines; n > 0 {
		lines = append(lines[:boardLines:boardLines], fmt.Sprintf("and %d more", n))
	}
	return strings.Join(lines, "\n")
}

func boardQueue(st matchmaker.QueueState, bots, names bool) string {
	if st.Players == 0 {
		return "nobody is waiting"
	}
	who := count(st.Players, "player")
	if names {
		var parts []string
		for _, t := range st.Tickets {
			p := discordhook.Escape(t.Players[0].Name)
			if n := len(t.Players) - 1; n > 0 {
				p += fmt.Sprintf(" + %d", n)
			}
			parts = append(parts, p)
		}
		who = strings.Join(parts, ", ")
	}
	s := fmt.Sprintf("%s · %d of %d", who, st.Players, st.Capacity)
	switch {
	case st.Players >= st.Capacity:
		return s + " · starting now"
	case st.StartsAt.IsZero():
		return s + " · waiting for more players"
	}
	s += " · starts " + discordhook.Timestamp(st.StartsAt, "R")
	if bots {
		s += ", bots fill the open seats"
	}
	return s
}

func boardLobby(l blaze.CustomLobby, names bool) string {
	who := "A custom game"
	if names && l.Creator != "" {
		who = discordhook.Escape(l.Creator) + "'s game"
	}
	s := who + boardWhere(l.Level, l.Mod) + fmt.Sprintf(" · %d of %d", l.Players, l.Seats)
	if l.Private {
		s += " · needs a password"
	}
	return s
}

func boardMatch(m blaze.HostedMatch) string {
	humans, bots := 0, m.Bots[0]+m.Bots[1]
	for _, p := range m.Players {
		if !p.Left && p.Team >= 0 && p.Team <= 1 {
			humans++
		}
	}
	s := m.Kind + boardWhere(m.Level, m.Mod) + " · " + count(humans, "player")
	if bots > 0 {
		s += " + " + count(bots, "bot")
	}
	if m.InGameAt.IsZero() {
		return s + " · starting"
	}
	return s + " · started " + discordhook.Timestamp(m.InGameAt, "R")
}

// boardWhere is a game's map and mod.
func boardWhere(level, mod string) string {
	s := " · " + discordhook.Escape(blaze.LevelDisplay(level))
	if mod != "" {
		s += " · mod: **" + discordhook.Escape(mod) + "**"
	}
	return s
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	if strings.HasSuffix(what, "match") {
		return fmt.Sprintf("%d %ses", n, what)
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// discordBoard keeps the message. A nil one does nothing.
type discordBoard struct {
	src   boardSource
	names bool
	hook  boardHook
	ref   *discordhook.Ref
	now   func() time.Time

	mu         sync.Mutex
	head, body string // as last sent
	sentAt     time.Time
	retry      time.Duration // after a failure: the wait, and until when
	retryAt    time.Time
	stop, done chan struct{}
}

// boardState is boardFile's content: the message, and the webhook that posted it (only that one can edit it).
type boardState struct {
	Webhook string `json:"webhook"`
	Message string `json:"message"`
}

// startBoard starts the message's keeper (nil without a webhook for it). dir is the data folder ("": each start posts a
// new message).
func startBoard(dir string, hook *discordhook.Hook, set discordhook.Settings, src boardSource, log *logging.Log) *discordBoard {
	if hook == nil {
		return nil
	}
	webhook := discordhook.WebhookID(set.URLs.For(discordhook.Board))
	path, id := "", ""
	if dir != "" {
		path = filepath.Join(dir, boardFile)
		var st boardState
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &st) == nil && st.Webhook == webhook {
			id = st.Message
		}
	}
	ref := hook.Keep(id, func(id string) {
		log.Logf("stub", "discord board: message %s", id)
		if path == "" {
			return
		}
		b, _ := json.Marshal(boardState{Webhook: webhook, Message: id})
		err := os.WriteFile(path+".tmp", append(b, '\n'), 0o644)
		if err == nil {
			err = os.Rename(path+".tmp", path)
		}
		if err != nil {
			log.Logf("stub", "discord board: %s can't be written, so the next start posts a new message: %v", boardFile, err)
		}
	})
	b := &discordBoard{src: src, names: set.Names, hook: hook, ref: ref, now: time.Now, stop: make(chan struct{}),
		done: make(chan struct{})}
	go b.run(boardLook)
	return b
}

func (b *discordBoard) run(every time.Duration) {
	defer close(b.done)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		b.look()
		select {
		case <-b.stop:
			return
		case <-t.C:
		}
	}
}

// look edits the message when what it should show has changed, or didn't reach Discord.
func (b *discordBoard) look() {
	head, body := boardText(b.src, b.names)
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	failed := b.ref.Failed()
	switch {
	case !failed:
		b.retry, b.retryAt = 0, time.Time{}
	case b.retryAt.IsZero():
		b.retry = min(max(2*b.retry, boardRetryMin), boardRetryMax)
		b.retryAt = now.Add(b.retry)
		return
	case now.Before(b.retryAt):
		return
	}
	since := now.Sub(b.sentAt)
	switch {
	case failed || b.sentAt.IsZero():
	case body != b.body && since >= boardEvery:
	case head != b.head && since >= boardHeadEvery:
	default:
		return
	}
	b.retryAt = time.Time{}
	b.head, b.body, b.sentAt = head, body, now
	b.send(head+"\n\n"+body, boardColor)
}

func (b *discordBoard) send(text string, color int) {
	e := discordhook.Embed{Title: "What's being played", Description: text, Color: color,
		Footer: &discordhook.Footer{Text: "Last change"}}
	e.At(b.now())
	b.hook.Edit(b.ref, discordhook.Message{Embeds: []discordhook.Embed{e}, Silent: true})
}

// end stops looking. offline leaves "offline" in the message; the webhook's own end sends it.
func (b *discordBoard) end(offline bool) {
	if b == nil {
		return
	}
	select {
	case <-b.stop:
		return
	default:
	}
	close(b.stop)
	<-b.done
	if offline {
		b.send("The server is offline.", boardColorOff)
	}
}
