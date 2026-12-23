package blaze

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"sync"
	"time"

	"dawngate/server/internal/store"
	"dawngate/server/internal/web"
)

// "Call players" (for operators: docs/hosting.md *Call players*): the creator of a custom game presses a
// button in the lobby, and who might want to join hears of it: every launcher that listens here (Start-Client in the
// tray, web/launcherlisten.go) and every player in the Matchmaking room.
//
// One player's action reaches many others, so all of its rules are in this file and are the server's:
//
//   - who may call: lobbyCall (the lobby's creator, a lobby others can join now, one call every callEvery for an
//     account and for an address);
//   - who hears one: mayHear, asked again at the moment a call is handed out;
//   - what one says: callOf: the creator's name, the map, the mod and the seats, never the lobby's title;
//   - who listens: tickets, given for a login check by the kept login only, few, short-lived and in memory only.
//
// Locks: callPlayers.mu is the last one taken: nothing under it takes another lock, reads the store or sends. A
// waiting poll holds no lock at all.

// CallLobbyCall is the UI channel's call of the button: lobby.call {}. It has no arguments (whatever is in them is never
// read); its answer is the caller's next lobby.state.
const CallLobbyCall = "lobby.call"

// The kinds of calls: a custom game wants players; somebody waits in the PvP queue (queuecalls.go).
const (
	CallKindCustom = "custom"
	CallKindQueue  = "queue"
)

// The times and numbers.
const (
	callEvery       = 10 * time.Minute // an account's and an address's least time between two calls
	callFresh       = 3 * time.Minute  // how long a call is handed out
	callComingFor   = 3 * time.Minute  // how long the lobby shows who is on the way
	callComingEvery = 10 * time.Minute // how often a lobby hears that of the same player and call
	callTicketLife  = 10 * time.Minute
	callWait        = 50 * time.Second // a poll's wait without a call
	callListenerFor = 75 * time.Second // a listener that hasn't asked for this long is gone
	callReachMin    = 3                // the button says how many it reaches from here on
	callRefresh     = 5 * time.Second  // how often the lobbies' numbers are looked at
	// maxCallTickets bounds the tickets of an account and of the server: a full account's or server's next launcher is
	// told that the server is busy, and tries again later. A ticket is about 300 bytes.
	maxCallTicketsAccount = 4
	maxCallTickets        = 4096
)

// callListener is one launcher's listening: its ticket, whose it is and when it last asked.
type callListener struct {
	ticket        string
	account, user int64 // the account's and the persona's id
	name          string
	custom, queue bool // the kinds it asked for
	until         time.Time
	asked         time.Time
	cut           bool          // its last poll's connection went
	poll          chan struct{} // the waiting poll (nil: none); closed when a newer one takes its place
	ended         chan struct{} // closed when the ticket ends
}

// listens reports whether the listener counts for the button now: it waits, or it asked a moment ago and will again.
func (l *callListener) listens(now time.Time) bool {
	return l.custom && now.Before(l.until) && (l.poll != nil || !l.cut && now.Sub(l.asked) < callListenerFor)
}

// playerCall is one call for players. It is kept as long as its lobby is there, so a late click learns how that is now.
type playerCall struct {
	kind    string
	id      string
	n       int64
	gid     int64
	creator int64
	at      time.Time
	coming  map[int64]time.Time // when who follows it said so last (LauncherComing)
}

// callComing is a player on the way into a lobby.
type callComing struct {
	gid   int64
	name  string
	since time.Time
	until time.Time
}

// callHearer is a persona a call could reach, with who it blocked.
type callHearer struct {
	id      int64
	blocked []int64
}

// callPlayers is the state of it all, in memory: a restart forgets the tickets (the launchers start anew) and the calls.
type callPlayers struct {
	mu      sync.Mutex
	on      bool
	quit    chan struct{} // closed at the server's end: every waiting poll ends
	wait    time.Duration // callWait, callRefresh; the tests shorten them
	refresh time.Duration

	tickets map[string]*callListener
	calls   []*playerCall // oldest first
	last    int64         // the last call's number
	queueAt time.Time     // the queue's last call
	queued  bool          // the queue as it is now was called already
	wake    chan struct{} // closed and made anew at a call: every waiting poll looks
	coming  map[int64]callComing
	byUser  map[int64]time.Time  // an account's last call, by its persona
	byAddr  map[string]time.Time // an address's

	blocks    map[int64][]int64 // the block lists of those a call could reach, read once (callBlocks)
	blocksGen int64             // counts the changes of any block list, so a list read before one isn't kept after it
	hearers   []callHearer      // who a call could reach, as of hearersAt
	hearersAt time.Time
}

// StartCallPlayers turns "Call players" on: the lobby's button, the launchers' listening (LauncherListen,
// LauncherComing) and a look at the open lobbies every callRefresh. The returned stop ends every waiting poll and waits
// for the look to end. Call it after AttachUI.
func (s *Server) StartCallPlayers() (stop func()) {
	s.enableCallPlayers(callWait, callRefresh)
	c := &s.calls
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(callRefresh)
		defer t.Stop()
		for {
			select {
			case <-c.quit:
				return
			case <-t.C:
				s.callsLook()
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() { close(c.quit) })
		<-done
	}
}

// enableCallPlayers turns it on without the look's goroutine (the tests call callsLook).
func (s *Server) enableCallPlayers(wait, refresh time.Duration) {
	c := &s.calls
	c.mu.Lock()
	c.on, c.wait, c.refresh = true, wait, refresh
	c.quit, c.wake = make(chan struct{}), make(chan struct{})
	c.tickets, c.coming = map[string]*callListener{}, map[int64]callComing{}
	c.byUser, c.byAddr = map[int64]time.Time{}, map[string]time.Time{}
	c.blocks = map[int64][]int64{}
	c.mu.Unlock()
	if s.UI != nil {
		s.UI.Handle(CallLobbyCall, func(user int64, _ json.RawMessage) error { return s.lobbyCall(user) })
	}
}

func (s *Server) callsOn() bool {
	s.calls.mu.Lock()
	defer s.calls.mu.Unlock()
	return s.calls.on
}

// ---- the called lobby as it is now ----

// callLobby is a custom game's lobby as a call sees it.
type callLobby struct {
	gid         int64
	creator     int64
	creatorName string
	inside      []int64 // who is in it, and who its creator removed from it: a call is not for them
	members     []int64
	size, max   int64
	level       string
	modID, mod  string
	state       string // web.CallOpen, ...
}

// callLobbyOf looks at game gid; ok is false when it isn't a custom game the browser lists, or it ended. A running draft
// or vote counts as started: the seats are fixed, and nobody can join.
func (s *Server) callLobbyOf(gid int64) (lb callLobby, ok bool) {
	st, ok := s.joinStateOf(joinTarget{JoinTargetGame, gid})
	hg := s.hosted.get(gid)
	if !ok || hg == nil || st.kind != JoinKindCustomGame || st.inviter == 0 || st.inviterName == "" ||
		!slices.Contains(st.members, st.inviter) { // without its creator it is closing: its host ends in a moment
		return lb, false
	}
	lb = callLobby{gid: gid, creator: st.inviter, creatorName: st.inviterName, members: st.members, size: st.size, max: st.max}
	switch st.why {
	case JoinOK:
		lb.state = web.CallOpen
	case JoinFull:
		lb.state = web.CallFull
	case JoinStarted:
		lb.state = web.CallStarted
	case JoinPrivate:
		lb.state = web.CallPrivate
	default:
		lb.state = web.CallGone
	}
	hg.mu.Lock()
	defer hg.mu.Unlock()
	if hg.custom.draft != nil && (lb.state == web.CallOpen || lb.state == web.CallFull) {
		lb.state = web.CallStarted
	}
	lb.inside = slices.Clone(st.members)
	for id := range hg.custom.kicked {
		lb.inside = append(lb.inside, id)
	}
	lb.level = s.gameLevel(hg.game)
	if hg.mod != nil {
		lb.modID, lb.mod = hg.mod.ID, hg.mod.Title
	}
	return lb, true
}

// callOf is call as a launcher gets it, with the lobby's numbers as they are now and a join code whose holder is the
// lobby's creator (blaze/joincodes.go: the server's own invite in the creator's name).
func (s *Server) callOf(call *playerCall, lb callLobby) web.LauncherCall {
	tag := lb.level
	if l, ok := FindLevel(lb.level); ok {
		tag = l.Tag
	}
	return web.LauncherCall{ID: call.id, N: call.n, Kind: CallKindCustom, By: lb.creatorName, Map: tag,
		MapName: LevelDisplay(lb.level), Mod: lb.modID, ModTitle: lb.mod, Players: lb.size, Seats: lb.max,
		Code: s.joins.issue(joinTarget{JoinTargetGame, lb.gid}, lb.creator, joinState{members: lb.members}),
		AgeS: int64(max(s.Now().Sub(call.at), 0) / time.Second)}
}

// ---- who hears a call ----

// mayHear reports whether a call of lb is for persona user: not for its creator, for who is in the lobby or was removed
// from it, for who is in a match, or for who blocked the creator.
func (s *Server) mayHear(lb callLobby, user int64) bool {
	return user != lb.creator && !slices.Contains(lb.inside, user) && !s.inMatch(user) &&
		!slices.Contains(s.callBlocks(user), lb.creator)
}

// matchPlayersLocked are the players of hg when it is a match (hg.mu held): from its creation on, a custom game's only
// once its admin started it; who left isn't in it.
func (hg *hostedGame) matchPlayersLocked() []int64 {
	if hg.ended || hg.custom != nil && !hg.custom.started {
		return nil
	}
	var ids []int64
	for _, hp := range hg.players {
		if !hp.removed {
			ids = append(ids, hp.p.ID)
		}
	}
	return ids
}

// hostedGames are the games now, for a look at each without the table's lock.
func (s *Server) hostedGames() []*hostedGame {
	s.hosted.mu.Lock()
	defer s.hosted.mu.Unlock()
	games := make([]*hostedGame, 0, len(s.hosted.byID))
	for _, hg := range s.hosted.byID {
		games = append(games, hg)
	}
	return games
}

// matchPlayers are the players in a running match now.
func (s *Server) matchPlayers() map[int64]bool {
	ids := map[int64]bool{}
	for _, hg := range s.hostedGames() {
		hg.mu.Lock()
		for _, id := range hg.matchPlayersLocked() {
			ids[id] = true
		}
		hg.mu.Unlock()
	}
	return ids
}

// inMatch reports whether persona user is in a running match.
func (s *Server) inMatch(user int64) bool {
	for _, hg := range s.hostedGames() {
		hg.mu.Lock()
		in := slices.Contains(hg.matchPlayersLocked(), user)
		hg.mu.Unlock()
		if in {
			return true
		}
	}
	return false
}

// callBlocks is persona user's block list: from memory, or read from the store and kept until it changes
// (callBlocksChanged) or user can't be reached any more (callHearers).
func (s *Server) callBlocks(user int64) []int64 {
	c := &s.calls
	c.mu.Lock()
	ids, ok := c.blocks[user]
	gen := c.blocksGen
	c.mu.Unlock()
	if ok {
		return ids
	}
	if acct, _, found := s.Store.PersonaByID(user); found {
		ids = memberIDsOf(acct.Lists.Blocked)
	}
	c.mu.Lock()
	if gen == c.blocksGen {
		c.blocks[user] = ids
	}
	c.mu.Unlock()
	return ids
}

func memberIDsOf(list []store.ListMember) []int64 {
	ids := make([]int64, len(list))
	for i, m := range list {
		ids[i] = m.ID
	}
	return ids
}

// callBlocksChanged forgets persona user's block list (associationlists.go, after each change).
func (s *Server) callBlocksChanged(user int64) {
	c := &s.calls
	c.mu.Lock()
	defer c.mu.Unlock()
	c.blocksGen++
	delete(c.blocks, user)
	c.hearersAt = time.Time{}
}

// callHearers are the personas a call could reach now, each once: who listens and who is in the queue's room, without
// who is in a match. The list is made at most once every callRefresh, whoever asks.
func (s *Server) callHearers() []callHearer {
	c := &s.calls
	now := s.Now()
	c.mu.Lock()
	if age := now.Sub(c.hearersAt); !c.hearersAt.IsZero() && age >= 0 && age < c.refresh {
		defer c.mu.Unlock()
		return c.hearers
	}
	ids := map[int64]bool{}
	for _, l := range c.tickets {
		if l.listens(now) {
			ids[l.user] = true
		}
	}
	gen := c.blocksGen
	c.mu.Unlock()
	for _, m := range s.queueRoomMembers() {
		ids[m.id] = true
	}
	inMatch := s.matchPlayers()
	out := make([]callHearer, 0, len(ids))
	keep := make(map[int64][]int64, len(ids))
	for id := range ids {
		b := s.callBlocks(id)
		keep[id] = b
		if !inMatch[id] {
			out = append(out, callHearer{id: id, blocked: b})
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if gen == c.blocksGen { // else a list changed meanwhile: this one is used once, the next is made anew
		c.blocks, c.hearers, c.hearersAt = keep, out, now
	}
	return out
}

// callReach is how many players a call of lb reaches (mayHear's rules, on callHearers' list).
func (s *Server) callReach(lb callLobby) int {
	n := 0
	for _, h := range s.callHearers() {
		if h.id != lb.creator && !slices.Contains(lb.inside, h.id) && !slices.Contains(h.blocked, lb.creator) {
			n++
		}
	}
	return n
}

// ---- the button ----

// LobbyCall is lobby.state's call, for the lobby's creator only: whether players can be called now, the seconds until the
// next call, and how many it reaches (left out below callReachMin).
type LobbyCall struct {
	Can   bool  `json:"can"`
	WaitS int64 `json:"wait_s"`
	Reach int   `json:"reach,omitempty"`
}

// lobbyCallState is hg's LobbyCall and whose it is (nil: calls are off, or it isn't a custom game).
func (s *Server) lobbyCallState(hg *hostedGame) (*LobbyCall, int64) {
	if !s.callsOn() {
		return nil, 0
	}
	lb, ok := s.callLobbyOf(hg.game.ID)
	if !ok {
		return nil, 0
	}
	lc := &LobbyCall{Can: lb.state == web.CallOpen,
		WaitS: int64(math.Ceil(s.callWaitFor(lb.creator, hg.addressOf(lb.creator)).Seconds()))}
	if n := s.callReach(lb); n >= callReachMin {
		lc.Reach = n
	}
	return lc, lb.creator
}

// addressOf is the real address player id plays from ("": unknown).
func (hg *hostedGame) addressOf(id int64) string {
	hg.mu.Lock()
	defer hg.mu.Unlock()
	if hp := hg.playerLocked(id); hp != nil {
		return hp.conn.remoteIP()
	}
	return ""
}

// callWaitFor is how long persona user at address addr has to wait for the next call (0: none).
func (s *Server) callWaitFor(user int64, addr string) time.Duration {
	c := &s.calls
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waitLocked(user, addr, s.Now())
}

func (c *callPlayers) waitLocked(user int64, addr string, now time.Time) time.Duration {
	var wait time.Duration
	if t, ok := c.byUser[user]; ok {
		wait = t.Add(callEvery).Sub(now)
	}
	if t, ok := c.byAddr[addr]; ok && addr != "" {
		wait = max(wait, t.Add(callEvery).Sub(now))
	}
	return max(wait, 0)
}

// lobbyCall is the button: user calls players into the lobby it created. A call that isn't possible now changes
// nothing; either way the caller gets lobby.state.
func (s *Server) lobbyCall(user int64) error {
	hg := s.lobbyOf(user)
	if hg == nil {
		return errors.New("not in a lobby")
	}
	defer hg.sendLobbyState(user)
	lb, ok := s.callLobbyOf(hg.game.ID)
	switch {
	case !ok || lb.creator != user:
		return errors.New("not the creator of a custom game")
	case lb.state != web.CallOpen:
		return fmt.Errorf("nobody can join the lobby now (%s)", lb.state)
	}
	addr, now := hg.addressOf(user), s.Now()
	call := &playerCall{kind: CallKindCustom, id: randomJoinCode(), gid: lb.gid, creator: user, at: now}
	c := &s.calls
	c.mu.Lock()
	if wait := c.waitLocked(user, addr, now); wait > 0 {
		c.mu.Unlock()
		return fmt.Errorf("the next call is possible in %s", wait.Round(time.Second))
	}
	c.byUser[user] = now
	if addr != "" {
		c.byAddr[addr] = now
	}
	c.hearersAt = time.Time{} // counted anew for the log
	c.addLocked(call)
	c.mu.Unlock()
	line, members := s.roomCall(lb)
	s.Log.Logf("blaze", "   game %d: call %d for players by %d %q: reaches %d (listening launchers and the queue's room); %d members of "+
		"the room got: %s", lb.gid, call.n, user, lb.creatorName, s.callReach(lb), members, line)
	return nil
}

// addLocked gives the call its number and wakes every waiting poll (listenWait).
func (c *callPlayers) addLocked(call *playerCall) {
	c.last++
	call.n = c.last
	c.calls = append(c.calls, call)
	close(c.wake)
	c.wake = make(chan struct{})
}

// callText is the call's line in the queue's room.
func callText(lb callLobby) string {
	with := ""
	if lb.mod != "" {
		with = " with " + lb.mod
	}
	return fmt.Sprintf("%s is looking for players: custom game on %s%s, %d of %d. Join it from the game browser.",
		lb.creatorName, LevelDisplay(lb.level), with, lb.size, lb.max)
}

// roomCall posts the call into the queue's room, as the announcer (rooms.go), to the members it is for. It returns the
// line and how many got it (0: no such room, or nobody there).
func (s *Server) roomCall(lb callLobby) (line string, sent int) {
	line = callText(lb)
	for _, m := range s.queueRoomMembers() {
		if s.mayHear(lb, m.id) && m.conn.Push(s, ComponentMessaging, NotifyMessageID, "NotifyMessage", s.announcerLine(m.room, line)) {
			sent++
		}
	}
	return line, sent
}

// ---- who is on the way ----

// comingInto are the names of who is on the way into lb, in the order they said so.
func (s *Server) comingInto(gid int64, members []int64) []string {
	c := &s.calls
	now := s.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	var in []callComing
	for id, x := range c.coming {
		switch {
		case x.gid != gid:
		case slices.Contains(members, id):
			delete(c.coming, id) // it is there
		case now.Before(x.until):
			in = append(in, x)
		}
	}
	slices.SortFunc(in, func(a, b callComing) int { return a.since.Compare(b.since) })
	var names []string
	for _, x := range in {
		names = append(names, x.name)
	}
	return names
}

// LauncherComing is a listening launcher's "my player follows this call" (web.LauncherComingPath): how the lobby is now,
// and when the player can join it, the lobby shows that it is on the way.
func (s *Server) LauncherComing(q web.LauncherComingRequest) web.LauncherComingAnswer {
	c := &s.calls
	now := s.Now()
	c.mu.Lock()
	l := c.listenerLocked(q.Ticket, now)
	if l == nil {
		c.mu.Unlock()
		return web.LauncherComingAnswer{Again: true}
	}
	user, name := l.user, l.name
	i := slices.IndexFunc(c.calls, func(x *playerCall) bool { return x.id == q.Call })
	var call *playerCall
	if i >= 0 {
		call = c.calls[i]
	}
	c.mu.Unlock()
	if call == nil {
		return web.LauncherComingAnswer{OK: true, State: web.CallGone}
	}
	if call.kind == CallKindQueue {
		return s.queueComing(call, user)
	}
	lb, ok := s.callLobbyOf(call.gid)
	inside := slices.Contains(lb.members, user)
	switch {
	case !ok || lb.creator != call.creator:
		return web.LauncherComingAnswer{OK: true, State: web.CallGone}
	case !inside && slices.Contains(lb.inside, user), slices.Contains(s.callBlocks(user), lb.creator):
		return web.LauncherComingAnswer{OK: true, State: web.CallGone} // removed from it, or it blocked the creator: not for it
	case lb.state != web.CallOpen:
		return web.LauncherComingAnswer{OK: true, State: lb.state}
	}
	if !inside {
		// the lobby hears it once in callComingEvery, however often a launcher says it and whatever it says in between,
		// and shows it for callComingFor from then on
		c.mu.Lock()
		said, had := call.coming[user]
		tell := !had || now.Sub(said) >= callComingEvery
		if tell {
			if call.coming == nil {
				call.coming = map[int64]time.Time{}
			}
			call.coming[user] = now
			c.coming[user] = callComing{gid: lb.gid, name: name, since: now, until: now.Add(callComingFor)} // one an account: another lobby's goes
		}
		c.mu.Unlock()
		if tell {
			s.Log.Logf("blaze", "   game %d: %d %q is on the way (call %d)", lb.gid, user, name, call.n)
			if hg := s.hosted.get(lb.gid); hg != nil {
				hg.publishLobby()
			}
		}
	}
	a := s.callOf(call, lb)
	return web.LauncherComingAnswer{OK: true, State: web.CallOpen, Call: &a}
}

// ---- the listening launchers ----

// LauncherListen answers a launcher's listen request (web.LauncherListenPath) from the tunnel peer from: the start with
// the kept login, a wait for calls (it returns when there is something to say, at the latest after callWait), or the stop.
func (s *Server) LauncherListen(q web.LauncherListenRequest, from netip.Addr, gone <-chan struct{}) web.LauncherListenAnswer {
	switch {
	case q.Ticket == "":
		return s.listenStart(q, from)
	case q.Stop:
		c := &s.calls
		c.mu.Lock()
		defer c.mu.Unlock()
		if l := c.tickets[q.Ticket]; l != nil {
			c.endLocked(l)
		}
		return web.LauncherListenAnswer{OK: true}
	}
	after := int64(0)
	if q.After != nil {
		after = *q.After
	}
	return s.listenWait(q.Ticket, after, gone)
}

// listenStart gives a ticket for the kept login: LauncherCheck's check behind its limits, with its codes.
func (s *Server) listenStart(q web.LauncherListenRequest, from netip.Addr) web.LauncherListenAnswer {
	a, acct := s.launcherCheck(web.LauncherLoginRequest{Name: q.Name, Token: q.Token}, from, "launcher listening for calls")
	if !a.OK {
		return web.LauncherListenAnswer{Code: a.Code, Ban: a.Ban}
	}
	busy := web.LauncherListenAnswer{Code: errLimitServerBusy}
	if len(acct.Personas) == 0 {
		return busy
	}
	c := &s.calls
	now := s.Now()
	l := &callListener{ticket: randomJoinCode(), account: acct.UserID, user: acct.Personas[0].ID, name: acct.Personas[0].Name,
		custom: slices.Contains(q.Kinds, CallKindCustom), queue: slices.Contains(q.Kinds, CallKindQueue), until: now.Add(callTicketLife), asked: now, ended: make(chan struct{})}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endOldLocked(now)
	mine := 0
	var idle *callListener // the account's ticket nobody waits with any more, the longest unused
	for _, x := range c.tickets {
		if x.account != l.account {
			continue
		}
		mine++
		if x.poll == nil && (x.cut || now.Sub(x.asked) >= callListenerFor) && (idle == nil || x.asked.Before(idle.asked)) {
			idle = x
		}
	}
	if mine >= maxCallTicketsAccount && idle != nil { // a launcher that went without a word doesn't keep a place
		c.endLocked(idle)
		mine--
	}
	if mine >= maxCallTicketsAccount || len(c.tickets) >= maxCallTickets {
		return busy
	}
	c.tickets[l.ticket] = l
	next := c.last
	return web.LauncherListenAnswer{OK: true, Ticket: l.ticket, Next: &next}
}

// listenerLocked is the live listener with this ticket (nil: none, or it ran out).
func (c *callPlayers) listenerLocked(ticket string, now time.Time) *callListener {
	l := c.tickets[ticket]
	if l != nil && !now.Before(l.until) {
		c.endLocked(l)
		return nil
	}
	return l
}

// endLocked ends a ticket; a poll that waits with it answers at once.
func (c *callPlayers) endLocked(l *callListener) {
	if c.tickets[l.ticket] == l {
		delete(c.tickets, l.ticket)
		close(l.ended)
	}
}

func (c *callPlayers) endOldLocked(now time.Time) {
	for _, l := range c.tickets {
		if !now.Before(l.until) {
			c.endLocked(l)
		}
	}
}

// endListening ends an account's tickets at once (EndAccountSessions: banned, deactivated).
func (s *Server) endListening(account int64) {
	c := &s.calls
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, l := range c.tickets {
		if l.account == account {
			c.endLocked(l)
		}
	}
}

// listeningAccounts are the accounts with a ticket (WatchAccountStatus looks at their status too).
func (s *Server) listeningAccounts() []int64 {
	c := &s.calls
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []int64
	for _, l := range c.tickets {
		ids = append(ids, l.account)
	}
	return ids
}

// listenWait waits with a ticket for calls numbered above after. It holds no lock while it waits, and needs neither the
// store nor a login check. A second poll with the same ticket ends the first (one ticket waits once), so the waiting
// polls are never more than the tickets.
func (s *Server) listenWait(ticket string, after int64, gone <-chan struct{}) web.LauncherListenAnswer {
	c := &s.calls
	again := web.LauncherListenAnswer{Again: true}
	now := s.Now()
	c.mu.Lock()
	l := c.listenerLocked(ticket, now)
	if l == nil {
		c.mu.Unlock()
		return again
	}
	if l.poll != nil {
		close(l.poll)
	}
	mine := make(chan struct{})
	l.poll, l.asked, l.cut = mine, now, false
	after = min(after, c.last) // a number from before the server's restart
	wait, runsOut := c.wait, false
	if left := l.until.Sub(now); left <= wait {
		wait, runsOut = left, true
	}
	c.mu.Unlock()
	cut := false
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if l.poll == mine {
			l.poll, l.cut = nil, cut
		}
	}()
	t := time.NewTimer(wait)
	defer t.Stop()
	answer := func(calls []web.LauncherCall) web.LauncherListenAnswer {
		return web.LauncherListenAnswer{OK: true, Next: &after, Calls: &calls}
	}
	for {
		c.mu.Lock()
		wake := c.wake // before the look, so a call after it wakes this poll
		var fresh []*playerCall
		for _, x := range c.calls {
			if x.n > after && now.Sub(x.at) < callFresh {
				fresh = append(fresh, x)
			}
		}
		after = c.last // a call that isn't for this listener now isn't kept for later
		c.mu.Unlock()
		calls := []web.LauncherCall{}
		for _, x := range fresh {
			switch {
			case x.kind == CallKindQueue && l.queue:
				if q := s.queueNow(); q.worthCalling(s.Now()) && s.mayHearQueue(q, l.user) {
					calls = append(calls, s.queueCallOf(x, q))
				}
			case x.kind == CallKindCustom && l.custom:
				if lb, ok := s.callLobbyOf(x.gid); ok && lb.state == web.CallOpen && lb.creator == x.creator && s.mayHear(lb, l.user) {
					calls = append(calls, s.callOf(x, lb))
				}
			}
		}
		if len(calls) > 0 {
			return answer(calls)
		}
		select {
		case <-wake:
			now = s.Now()
		case <-t.C:
			if runsOut {
				c.mu.Lock()
				c.endLocked(l)
				c.mu.Unlock()
				return again
			}
			return answer(calls)
		case <-l.ended:
			return again
		case <-mine: // a newer poll took its place
			return answer(calls)
		case <-gone:
			cut = true
			return answer(calls) // nobody reads it
		case <-c.quit:
			return answer(calls)
		}
	}
}

// ---- the look at the open lobbies ----

// callsLook forgets what is over and tells the open lobbies what changed without anybody's action: how many players the
// creator's button reaches, and who isn't on the way any more. It costs nothing without an open lobby.
func (s *Server) callsLook() {
	c := &s.calls
	games := s.hostedGames()
	live := map[int64]bool{}
	for _, hg := range games {
		live[hg.game.ID] = true
	}
	now := s.Now()
	c.mu.Lock()
	c.endOldLocked(now)
	c.calls = slices.DeleteFunc(c.calls, func(x *playerCall) bool {
		if x.kind == CallKindQueue { // a late click still learns how the queue is
			return now.Sub(x.at) >= callEvery
		}
		return !live[x.gid]
	})
	for id, x := range c.coming {
		if !now.Before(x.until) || !live[x.gid] {
			delete(c.coming, id)
		}
	}
	for id, t := range c.byUser {
		if now.Sub(t) >= callEvery {
			delete(c.byUser, id)
		}
	}
	for a, t := range c.byAddr {
		if now.Sub(t) >= callEvery {
			delete(c.byAddr, a)
		}
	}
	c.mu.Unlock()
	for _, hg := range games {
		hg.mu.Lock()
		open := hg.custom != nil && hg.custom.browsable && hg.custom.ready && !hg.custom.started && !hg.ended &&
			len(hg.custom.check.members) > 0
		var members []int64
		var shown lobbyCallShown
		if open {
			shown = hg.custom.callShown
			for _, hp := range hg.players {
				if !hp.removed {
					members = append(members, hp.p.ID)
				}
			}
		}
		hg.mu.Unlock()
		if !open {
			continue
		}
		if !slices.Equal(s.comingInto(hg.game.ID, members), shown.coming) {
			hg.publishLobby() // to everybody, the creator's button with it
			continue
		}
		if lc, creator := s.lobbyCallState(hg); lc != nil && shown.sent && (lc.Can != shown.can || lc.Reach != shown.reach) {
			hg.sendLobbyState(creator)
		}
	}
}

// lobbyCallShown is what the lobby's players were told last (customLobby.callShown): the creator's button (sent: at
// all), and who is on the way.
type lobbyCallShown struct {
	sent   bool
	can    bool
	reach  int
	coming []string
}
