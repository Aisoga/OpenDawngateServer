package blaze

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// earnServer is a server with the income on at 5 a minute, 50 for a win and 120 for the first win of the day, a
// new-player bonus of 1, and a clock the test moves.
type earnServer struct {
	*tcpServer
	now  atomic.Int64
	next int64 // the next game's id
}

func newEarnServer(t *testing.T, setup func(s *Server)) *earnServer {
	es := &earnServer{next: 1}
	es.now.Store(testTime)
	es.tcpServer = newTCPServer(t, func(s *Server) {
		s.Content = loadFixtureContent(t)
		s.Rand = fixedRand(0.5)
		s.Now = func() time.Time { return time.Unix(es.now.Load(), 0) }
		s.Income.Enabled = true
		s.Income.PerMinute, s.Income.Win, s.Income.FirstWin = 5, 50, 120
		s.NewPlayers.Bonus = 1
		if setup != nil {
			setup(s)
		}
	})
	return es
}

// bonusIs makes every finished match of this test earn the new-player bonus or not, and counts how often it was asked.
func bonusIs(t *testing.T, earned bool) *int {
	asked := new(int)
	old := newPlayerBonus
	newPlayerBonus = func(hg *hostedGame) bool {
		if hg.mu.TryLock() {
			t.Error("the bonus was asked without hg.mu")
			hg.mu.Unlock()
		}
		*asked++
		return earned
	}
	t.Cleanup(func() { newPlayerBonus = old })
	return asked
}

func (es *earnServer) account(tc *tcpClient) store.Account {
	es.t.Helper()
	a, _, ok := es.s.Store.PersonaByID(tc.id)
	if !ok {
		es.t.Fatalf("no persona %d", tc.id)
	}
	return a
}

// game is a hosted game in progress of the given clients, on the two teams in turn, that started 30 minutes ago.
func (es *earnServer) game(mode string, tcs ...*tcpClient) *hostedGame {
	g := Game{ID: es.next}
	if mode == gmshost.ModePvP { // matchmade: the rewards wait for the karma vote
		g.Attrs = []tdf.Pair{tdf.KV("GameFlags", "1")}
	}
	es.next++
	start := time.Unix(es.now.Load(), 0)
	es.now.Add(30 * 60)
	hg := &hostedGame{s: es.s, game: g, mode: mode, inGameAt: start, finishes: map[int64]gmshost.PlayerFinish{}}
	for i, tc := range tcs {
		hp := &hostedPlayer{p: Player{ID: tc.id, Team: int64(i % 2)}, userID: es.account(tc).UserID, joined: true, indexed: true}
		if live := es.s.connsOf(tc.id); len(live) > 0 {
			hp.conn = live[0]
		}
		hg.players = append(hg.players, hp)
	}
	return hg
}

// finish30 is a 30-minute game's end, won by team 1 (the first client's) or 2.
func finish30(winner int) gmshost.FinishGame {
	return gmshost.FinishGame{WinnerTeam: winner, DurationMs: 30 * 60000, Reason: "guardian"}
}

// wantNotes checks that exactly these notifications came, in this order, each with the notification flag alone, and
// returns their records.
func (tc *tcpClient) wantNotes(texts ...string) []string {
	tc.t.Helper()
	var ids []string
	for _, want := range texts {
		tag, attrs := tc.systemNote()
		if tag != SystemTagBroadcast || attrs[BroadcastAttrFlags] != "1" || attrs[BroadcastAttrText] != want {
			tc.t.Errorf("%s: tag %d %v, want %q with flag 1", tc.name, tag, attrs, want)
		}
		ids = append(ids, attrs[BroadcastAttrID])
	}
	tc.settle()
	tc.none(ComponentMessaging, NotifyMessageID, 0)
	return ids
}

func waypointRows(t *testing.T, s *Server, userID int64) []store.LedgerEntry {
	return slices.DeleteFunc(ledgerOf(t, s, userID), func(e store.LedgerEntry) bool { return e.Kind != store.LedgerReward })
}

const (
	note200 = "You received 200 Waypoints for completing this match."
	note150 = "You received 150 Waypoints for completing this match."
	noteWin = "You received a bonus of 120 Waypoints for your first win of the day."
)

// The user's example: a 30-minute first win at 5/50/120 in a match with a new player pays 200 + 120 + 320 and sends
// the three texts in order; the ledger has the game's row and the bonus's, the day's sum and the seat count both; the
// loser gets the bonus too. The bonus is asked once per match. A second finish pays, stores and sends nothing.
func TestWaypointNotesFirstWin(t *testing.T) {
	es := newEarnServer(t, nil)
	asked := bonusIs(t, true)
	s := es.s
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	before, beforeB := es.account(a), es.account(b)
	hg := es.game(gmshost.ModeCustom, a, b)
	hg.persist(nil, finish30(1))
	ids := a.wantNotes(note200, noteWin, "You received a bonus of 320 Waypoints for playing with a new player.")
	if !slices.Equal(ids, []string{"140", "141", "142"}) {
		t.Errorf("records %v", ids)
	}
	b.wantNotes(note150, "You received a bonus of 150 Waypoints for playing with a new player.")
	if *asked != 1 {
		t.Errorf("the bonus was asked %d times", *asked)
	}
	after := es.account(a)
	if after.PC != before.PC+640 || es.account(b).PC != beforeB.PC+300 {
		t.Errorf("PC %d -> %d, the loser %d -> %d", before.PC, after.PC, beforeB.PC, es.account(b).PC)
	}
	rows := waypointRows(t, s, after.UserID) // newest first: the bonus, then the game
	ref := s.gameRef(1)
	if len(rows) != 2 || rows[1].Delta != 320 || rows[1].Ref != ref || rows[1].Balance != int64(before.PC)+320 ||
		rows[1].Note != "320 (30.0 minutes paid, won, the first win of the day, k 1; match 200, first win 120)" ||
		rows[0].Delta != 320 || rows[0].Ref != ref+"/new-player" || rows[0].Balance != int64(before.PC)+640 ||
		rows[0].Note != "new-player bonus (1 x the game's 320)" || rows[0].Currency != store.CurrencyWaypoints {
		t.Errorf("ledger %+v", rows)
	}
	today := s.Now().UTC().Format("2006-01-02")
	if sum, err := s.Store.LedgerDaySum(after.UserID, store.LedgerReward, store.CurrencyWaypoints, today); err != nil || sum != 640 {
		t.Errorf("the day's sum %d, %v, want 640 with the bonus", sum, err)
	}
	if e := hg.earned[a.id]; e.Waypoints != 640 {
		t.Errorf("the seat's earnings %+v", e)
	}
	hg.persist(nil, finish30(1)) // a second finish
	a.wantNotes()
	b.wantNotes()
	if again := es.account(a); again.PC != after.PC || again.XP != after.XP || len(waypointRows(t, s, after.UserID)) != 2 {
		t.Errorf("a second finish: PC %d -> %d, rows %+v", after.PC, again.PC, waypointRows(t, s, after.UserID))
	}
	want := fmt.Sprintf("account %d: game 1 Waypoints: 640 (30.0 minutes paid, won, the first win of the day, k 1; "+
		"match 200, first win 120, new-player bonus 320)\n", after.UserID)
	if log := es.log.String(); !strings.Contains(log, want) {
		t.Errorf("log lacks %q", want)
	}
}

// Without the bonus (the feature off) a loss sends one notification, a win after the day's first one too; the same
// text twice in a row takes two different records.
func TestWaypointNotesOne(t *testing.T) {
	es := newEarnServer(t, nil)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	var last string
	for i := range 2 * WaypointNoteIDs { // the same loss again and again
		hg := es.game(gmshost.ModeCustom, a, b)
		hg.persist(nil, finish30(2))
		if i < WaypointNoteIDs {
			ids := a.wantNotes(note150)
			if ids[0] == last {
				t.Errorf("loss %d reuses record %s", i+1, last)
			}
			last = ids[0]
		} else { // every record holds the text: a space at its end makes it a new one
			_, attrs := a.systemNote()
			if strings.TrimSpace(attrs[BroadcastAttrText]) != note150 || attrs[BroadcastAttrID] == last {
				t.Errorf("loss %d: %v after record %s", i+1, attrs, last)
			}
			last = attrs[BroadcastAttrID]
		}
	}
	b.settle() // bravo won them all: a second notification only for the first win of each of the two UTC days
	if n := len(b.takeAll(ComponentMessaging, NotifyMessageID, 0)); n != 2*WaypointNoteIDs+2 {
		t.Errorf("the winner got %d notifications for %d wins", n, 2*WaypointNoteIDs)
	}
}

// The ring never sends a record the text it already holds, whatever the texts, and stays in 140 to 147.
func TestWaypointRing(t *testing.T) {
	var r waypointRing
	held := map[int64]string{}
	lastID, lastText := int64(0), ""
	texts := []string{"a", "a", "b", "a", "c", "c"}
	for i := range 200 {
		text := texts[i%len(texts)]
		if i >= 100 { // one text alone from here on
			text = "a"
		}
		id, sent := r.take(text)
		if id < WaypointNoteID || id >= WaypointNoteID+WaypointNoteIDs || held[id] == sent || strings.TrimSpace(sent) != text {
			t.Fatalf("%d: %q as %q on record %d, which holds %q", i, text, sent, id, held[id])
		}
		if id == lastID && text == lastText {
			t.Fatalf("%d: %q twice in a row on record %d", i, text, id)
		}
		held[id], lastID, lastText = sent, id, text
	}
	if WaypointNoteID+WaypointNoteIDs-1 != 147 {
		t.Errorf("the last record is %d", WaypointNoteID+WaypointNoteIDs-1)
	}
}

// The texts: singular, and nothing for a source that paid nothing.
func TestWaypointTexts(t *testing.T) {
	got := waypointTexts(progress.WaypointParts{Match: 1, Bonus: 1})
	want := []string{"You received 1 Waypoint for completing this match.",
		"You received a bonus of 1 Waypoint for playing with a new player."}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if got := waypointTexts(progress.WaypointParts{}); got != nil {
		t.Errorf("nothing paid: %q", got)
	}
}

// The daily cap covers the sum and is used up in the order match, first win, bonus; so is the room left in the
// balance. The notifications name what was really paid, and a source with nothing left sends none.
func TestWaypointCapOrder(t *testing.T) {
	es := newEarnServer(t, nil)
	bonusIs(t, true)
	s := es.s
	b := es.client("bravo@example.com")
	bonusText := func(n int) string {
		return fmt.Sprintf("You received a bonus of %d Waypoints for playing with a new player.", n)
	}
	for i, c := range []struct {
		cap, room uint32 // the daily cap; the room left in the balance (0 = plenty)
		want      progress.WaypointParts
		texts     []string
	}{
		{cap: 100, want: progress.WaypointParts{Match: 100}, texts: []string{"You received 100 Waypoints for completing this match."}},
		{cap: 200, want: progress.WaypointParts{Match: 200}, texts: []string{note200}},
		{cap: 250, want: progress.WaypointParts{Match: 200, FirstWin: 50},
			texts: []string{note200, "You received a bonus of 50 Waypoints for your first win of the day."}},
		{cap: 400, want: progress.WaypointParts{Match: 200, FirstWin: 120, Bonus: 80}, texts: []string{note200, noteWin, bonusText(80)}},
		{cap: 640, want: progress.WaypointParts{Match: 200, FirstWin: 120, Bonus: 320}, texts: []string{note200, noteWin, bonusText(320)}},
		{room: 330, want: progress.WaypointParts{Match: 200, FirstWin: 120, Bonus: 10}, texts: []string{note200, noteWin, bonusText(10)}},
	} {
		s.Income.DailyCap = c.cap
		a := es.client(fmt.Sprintf("player%d@example.com", i))
		acct := es.account(a)
		if c.room > 0 {
			if _, err := s.Store.Update(acct.UserID, func(a *store.Account) { a.PC = math.MaxUint32 - c.room }); err != nil {
				t.Fatal(err)
			}
		}
		before := es.account(a).PC
		es.game(gmshost.ModeCustom, a, b).persist(nil, finish30(1))
		a.wantNotes(c.texts...)
		if got := es.account(a).PC - before; got != c.want.Sum() {
			t.Errorf("cap %d, room %d: paid %d, want %+v", c.cap, c.room, got, c.want)
		}
		rows := waypointRows(t, s, acct.UserID)
		if len(rows) != 1+min(int(c.want.Bonus), 1) || rows[len(rows)-1].Delta != int64(c.want.Match+c.want.FirstWin) {
			t.Errorf("cap %d: rows %+v", c.cap, rows)
		}
		if c.cap == 400 && (rows[0].Delta != 80 || rows[0].Note != "new-player bonus (1 x the game's 320, 240 cut)") {
			t.Errorf("cap 400: the bonus row %+v", rows[0])
		}
		if c.cap > 0 { // the bonus used the day up: the next game pays nothing and sends nothing
			es.game(gmshost.ModeCustom, a, b).persist(nil, finish30(1))
			a.wantNotes()
			if got := es.account(a).PC - before; got != c.want.Sum() {
				t.Errorf("cap %d: the day's next game paid too: %d", c.cap, got)
			}
		}
	}
}

// Who left before the end gets no Waypoints, no bonus and no notification, also when it is connected.
func TestWaypointNotesLeft(t *testing.T) {
	es := newEarnServer(t, nil)
	bonusIs(t, true)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	before := es.account(a)
	hg := es.game(gmshost.ModeCustom, a, b)
	hg.players[0].removed = true
	hg.persist(nil, finish30(1))
	a.wantNotes()
	if after := es.account(a); after.PC != before.PC || len(waypointRows(t, es.s, after.UserID)) != 0 {
		t.Errorf("a leaver: PC %d -> %d", before.PC, after.PC)
	}
	b.wantNotes(note150, "You received a bonus of 150 Waypoints for playing with a new player.")
}

// A queued game's rewards wait for the karma vote: nothing is sent at finishGame, all of it with the grant, with the
// bonus as finishGame decided it. A second grant pays and sends nothing.
func TestWaypointNotesHeld(t *testing.T) {
	es := newEarnServer(t, nil)
	asked := bonusIs(t, true)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	before := es.account(a)
	hg := es.game(gmshost.ModePvP, a, b)
	hg.persist(nil, finish30(1))
	a.wantNotes()
	h := hg.held[a.id]
	if h == nil || es.account(a).PC != before.PC {
		t.Fatalf("held %+v, PC %d -> %d", h, before.PC, es.account(a).PC)
	}
	bonusIs(t, false) // the vote doesn't decide it again
	hg.grantHeld(nil, h, "the karma vote")
	a.wantNotes(note200, noteWin, "You received a bonus of 320 Waypoints for playing with a new player.")
	hg.grantHeld(nil, h, "the host's end")
	a.wantNotes()
	if after := es.account(a); after.PC != before.PC+640 || len(waypointRows(t, es.s, after.UserID)) != 2 || *asked != 1 {
		t.Errorf("PC %d -> %d, asked %d times, rows %+v", before.PC, after.PC, *asked, waypointRows(t, es.s, after.UserID))
	}
}

// Nobody connected: paid, nothing sent. A player whose client connected again gets them on the new connection.
func TestWaypointNotesConnections(t *testing.T) {
	es := newEarnServer(t, nil)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	hg := es.game(gmshost.ModeCustom, a, b)
	a.c.Close()
	gone := time.Now().Add(5 * time.Second)
	for len(es.s.connsOf(a.id)) > 0 && time.Now().Before(gone) {
		time.Sleep(5 * time.Millisecond)
	}
	before := es.account(a)
	hg.persist(nil, finish30(1))
	if got := es.account(a).PC - before.PC; got != 320 {
		t.Errorf("not connected: paid %d", got)
	}
	log := es.log.String()
	if strings.Contains(log, fmt.Sprintf("account %d: game 1 Waypoints: 2 notification(s)", before.UserID)) ||
		!strings.Contains(log, fmt.Sprintf("account %d: game 1 Waypoints: 1 notification(s) (records 140)", es.account(b).UserID)) {
		t.Errorf("log:\n%s", log)
	}
	b.wantNotes(note150)

	hg = es.game(gmshost.ModeCustom, a, b)
	hg.players[0].conn = hg.players[1].conn // not a connection of alpha's: never used
	back := es.client("alpha@example.com")
	hg.persist(nil, finish30(1))
	back.wantNotes(note200)
	b.wantNotes(note150)
	if es.s.sys.mu.Lock(); len(es.s.sys.waypointNotes) != 2 {
		t.Errorf("%d rings", len(es.s.sys.waypointNotes))
	}
	es.s.sys.mu.Unlock()
	back.c.Close()
	for len(es.s.connsOf(a.id)) > 0 && time.Now().Before(gone) {
		time.Sleep(5 * time.Millisecond)
	}
	es.game(gmshost.ModeCustom, a, b).persist(nil, finish30(1))
	b.wantNotes(note150)
	if es.s.sys.mu.Lock(); len(es.s.sys.waypointNotes) != 1 {
		t.Errorf("%d rings after a connection's end", len(es.s.sys.waypointNotes))
	}
	es.s.sys.mu.Unlock()
}

// The income off: nothing paid, nothing sent, also in a match that earned the bonus.
func TestWaypointNotesIncomeOff(t *testing.T) {
	es := newEarnServer(t, func(s *Server) { s.Income.Enabled = false })
	bonusIs(t, true)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	before := es.account(a)
	es.game(gmshost.ModeCustom, a, b).persist(nil, finish30(1))
	a.wantNotes()
	b.wantNotes()
	if after := es.account(a); after.PC != before.PC || len(waypointRows(t, es.s, after.UserID)) != 0 {
		t.Errorf("PC %d -> %d", before.PC, after.PC)
	}
}

// A store update that fails sends nothing, at finishGame and at a held grant.
func TestWaypointNotesStoreError(t *testing.T) {
	es := newEarnServer(t, nil)
	bonusIs(t, true)
	a, b := es.client("alpha@example.com"), es.client("bravo@example.com")
	hg, held := es.game(gmshost.ModeCustom, a, b), es.game(gmshost.ModePvP, a, b)
	held.persist(nil, finish30(1))
	if err := es.s.Store.Close(); err != nil {
		t.Fatal(err)
	}
	hg.persist(nil, finish30(1))
	held.grantHeld(nil, held.held[a.id], "the karma vote")
	a.wantNotes()
	b.wantNotes()
	if log := es.log.String(); strings.Count(log, " not stored: ") < 3 || strings.Contains(log, "notification(s)") {
		t.Errorf("log:\n%s", log)
	}
}
