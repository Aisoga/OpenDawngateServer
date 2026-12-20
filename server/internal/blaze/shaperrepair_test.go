package blaze

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/store"
)

// repairWorld is a server whose games are played through persist, historyMatch and countLeftGame, as a live one's. Two
// of them play the same games: one with v1.2's host, which reports a mod's variant Nouns, one with a host that reports
// the game's own.
type repairWorld struct {
	t    *testing.T
	s    *Server
	v12  bool
	now  time.Time
	path string // the database ("" = in memory)
	game int64
}

// repairSeat is one player of a repairGame. finish is the base of playerFinish's noun ("" = the host sent none), seat
// that of its seatStats ("" = none).
type repairSeat struct {
	finish, seat string
	team         int64
	role         int64
	kills        int64
	left         bool
}

// repairGame is one game of alpha (seat 0) and bravo (seat 5), with a bot (seat 6) when bot names its shaper.
type repairGame struct {
	mod      string // the mod's id, "" for a classic game
	mode     string
	flags    string
	unrated  bool
	left     bool // both left it: it never finished
	daysAgo  int
	winner   int
	bot      string
	players  [2]repairSeat
	stranger bool // the seatStats at bravo's seat are another user's (the seat's player was replaced)
}

func newRepairWorld(t *testing.T, v12 bool, path string, now time.Time) *repairWorld {
	t.Helper()
	w := &repairWorld{t: t, v12: v12, now: now, path: path, game: 100}
	var buf bytes.Buffer
	w.s = NewServer(logging.New(&buf), "127.0.0.1", 17502)
	if path != "" {
		w.open()
	}
	w.s.Content, w.s.Rand = loadFixtureContent(t), rand.New(rand.NewSource(1))
	for _, n := range []string{"alpha", "bravo"} {
		if _, _, err := w.s.Store.Login(n+"@example.com", now); err != nil {
			t.Fatal(err)
		}
	}
	// v1.2's own first start has made the recount
	if _, err := RecountUnrated(w.s.Store, w.s.Content, now); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *repairWorld) open() {
	st, err := store.Open(w.path)
	if err != nil {
		w.t.Fatal(err)
	}
	w.s.Store = st
	w.t.Cleanup(func() { st.Close() })
}

// noun is the key the world's host reports for a base Noun in a game of mod.
func (w *repairWorld) noun(base, mod string) int64 {
	if w.v12 && mod != "" {
		base = modc.VariantName(base, mod)
	}
	return int64(content.AssetID(base + ".Noun"))
}

func (w *repairWorld) play(g repairGame) {
	w.t.Helper()
	w.game++
	end := w.now.AddDate(0, 0, -g.daysAgo)
	w.s.Now = func() time.Time { return end }
	hg := resultGame(g.mode, g.flags, 0, g.mode == gmshost.ModeCustom, []resultSeat{{name: "alpha"}, {name: "bravo"}})
	hg.s, hg.game.ID, hg.inGameAt, hg.seatStats = w.s, w.game, end.Add(-20*time.Minute), map[int]gmshost.SeatStats{}
	if g.mod != "" {
		hg.mod = &mods.PlayableMod{ID: g.mod, Title: "A Test Mod", Version: "ab"}
	}
	if g.unrated {
		hg.custom.unrated = true
	}
	for i, p := range g.players {
		hp := hg.players[i]
		_, per, ok := w.s.Store.PersonaByName(hp.p.Name)
		if !ok {
			w.t.Fatal("no persona")
		}
		acct, _, _ := w.s.Store.PersonaByID(per.ID)
		hp.p.ID, hp.p.Team, hp.userID, hp.atStart, hp.index, hp.indexed = per.ID, p.team, acct.UserID, true, i*5, true
		hp.removed = p.left || g.left
		hp.leftAt = end.Add(time.Duration(-5*i) * time.Minute)
		if p.finish != "" {
			st := map[string]int64{"kills": p.kills, "deaths": 1, "assists": 2, "creeps": 30, "gold": 4000, "durationMs": 1200000,
				"role": p.role, "noun": w.noun(p.finish, g.mod)}
			hg.finishes[per.ID] = gmshost.PlayerFinish{User: per.ID, Stats: st}
		}
		if p.seat != "" {
			ss := gmshost.SeatStats{Index: i * 5, User: per.ID, Team: int(p.team) + 1, Noun: w.noun(p.seat, g.mod), Role: int(p.role),
				Stats: map[string]int64{"damageDealt": 1000, "kills": p.kills}}
			if g.stranger && i == 1 {
				ss.User = 2000077777
			}
			hg.seatStats[i*5] = ss
		}
	}
	if g.bot != "" {
		hg.seatStats[6] = gmshost.SeatStats{Index: 6, Bot: true, Team: 2, Noun: w.noun(g.bot, g.mod), Role: 2,
			Stats: map[string]int64{"damageDealt": 500}}
	}
	if g.left {
		hg.abandoned = true
		hg.countLeftGame(gmshost.Outcome{Ready: true})
		return
	}
	f := gmshost.FinishGame{WinnerTeam: g.winner, DurationMs: 1200000, Reason: "guardian"}
	hg.persist(nil, f)
	if hg.storeMatch(hg.historyMatch(f)) == 0 {
		w.t.Fatal("not stored")
	}
}

// state is everything the store keeps that a repair could change: both accounts and every match with its seats.
func (w *repairWorld) state() (as []store.Account, ms []store.Match) {
	w.t.Helper()
	for _, n := range []string{"alpha", "bravo"} {
		a, _, ok := w.s.Store.PersonaByName(n)
		if !ok {
			w.t.Fatal("no account")
		}
		as = append(as, a)
	}
	list, err := w.s.Store.RecentMatches(0, 100)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, m := range list {
		full, ok, err := w.s.Store.Match(m.ID)
		if !ok || err != nil {
			w.t.Fatal(ok, err)
		}
		ms = append(ms, full)
	}
	return as, ms
}

// same compares two worlds' states.
func sameState(t *testing.T, what string, got, want *repairWorld) {
	t.Helper()
	ga, gm := got.state()
	wa, wm := want.state()
	for i := range wa {
		if !reflect.DeepEqual(ga[i], wa[i]) {
			t.Errorf("%s: account %d\n got %+v\nwant %+v", what, wa[i].UserID, ga[i], wa[i])
		}
	}
	for i := range wm {
		if i >= len(gm) || !reflect.DeepEqual(gm[i], wm[i]) {
			t.Errorf("%s: match %d\n got %+v\nwant %+v", what, wm[i].ID, gm[i], wm[i])
		}
	}
}

// repairGames are modded games of every kind, and a classic one whose noun nobody knows.
func repairGames() []repairGame {
	custom := gmshost.ModeCustom
	return []repairGame{
		{mod: "tm_old", mode: custom, flags: "2", unrated: true, daysAgo: 30, winner: 1, bot: "ghost",
			players: [2]repairSeat{{"ember", "ember", 0, 1, 9, false}, {"stone", "stone", 1, 2, 3, false}}},
		// a skin, a bot in a skin
		{mod: "tm_old", mode: custom, flags: "2", daysAgo: 3, winner: 2, bot: "ghost_mist",
			players: [2]repairSeat{{"ember_frost", "ember_frost", 0, 1, 4, false}, {"stone", "stone", 1, 2, 7, false}}},
		{mod: "tm_old", mode: custom, flags: "2", unrated: true, daysAgo: 2, winner: 1,
			players: [2]repairSeat{{"stone", "stone", 0, 3, 5, false}, {"ember", "ember", 1, 4, 1, false}}},
		{mod: "tm_old", mode: gmshost.ModePractice, flags: "1292", daysAgo: 1, winner: 1, bot: "stone",
			players: [2]repairSeat{{"stone", "", 0, 2, 2, false}, {"ember", "", 0, 1, 3, false}}},
		// abandoned: the seats' nouns come from the seatStats
		{mod: "tm_old", mode: custom, flags: "2", left: true, daysAgo: 1,
			players: [2]repairSeat{{"", "ember", 0, 1, 0, true}, {"", "stone", 1, 2, 0, true}}},
		// bravo left before the end, the host still sent its playerFinish
		{mod: "tm_old", mode: custom, flags: "2", daysAgo: 1, winner: 2,
			players: [2]repairSeat{{"ember", "ember", 0, 1, 1, false}, {"stone", "stone", 1, 2, 2, true}}},
		// a mod that is no longer installed (the repair reads no mod folder at all)
		{mod: "tm_gone", mode: custom, flags: "2", daysAgo: 0, winner: 1, bot: "stone",
			players: [2]repairSeat{{"ember", "ember", 0, 1, 6, false}, {"ember_frost", "ember_frost", 1, 2, 0, false}}},
		// classic: a noun the content doesn't know, the very key of a mod's variant
		{mode: custom, flags: "2", winner: 2, bot: "ember_mod_tm_old",
			players: [2]repairSeat{{"ember_mod_tm_old", "ember_mod_tm_old", 0, 1, 1, false}, {"stone", "stone", 1, 2, 2, false}}},
	}
}

// The repair makes of v1.2's database the one the same games leave with a host that reports the game's own Nouns: both
// accounts whole (shaper numbers of all time and by day; wins, XP, rewards, roles, ratings as they were) and every
// stored match, its seats' stats too. The classic match stays. A second run finds the mark and changes nothing.
func TestRepairModShapers(t *testing.T) {
	now := time.Unix(b7dNow, 0)
	v12, right := newRepairWorld(t, true, "", now), newRepairWorld(t, false, "", now)
	for _, g := range repairGames() {
		v12.play(g)
		right.play(g)
	}
	before, _ := v12.state()
	if wa, _ := right.state(); reflect.DeepEqual(before[0], wa[0]) || before[0].Stats[progress.PlayerStats]["PLAYED"] != "8" {
		t.Fatalf("v1.2's games are no different: %+v", before[0])
	}
	// without the content nothing is done and nothing marked
	if _, err := RepairModShapers(v12.s.Store, nil, now); !errors.Is(err, errRepairContent) {
		t.Errorf("without the content: %v", err)
	}
	if _, _, found, _ := v12.s.Store.Setting(ModShaperRepairKey); found {
		t.Error("marked without the content")
	}

	rep, err := RepairModShapers(v12.s.Store, v12.s.Content, now)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Matches != 7 || rep.Seats != 18 || rep.Left != 0 || rep.Uncounted != 0 || rep.Accounts != 2 || rep.Missing != 0 {
		t.Errorf("report %+v", rep)
	}
	if s := rep.String(); !strings.HasPrefix(s, "7 matches with a mod, 18 seats repaired, 0 left for good, 2 accounts changed, at ") ||
		!strings.Contains(s, " ms") {
		t.Errorf("the log's text: %s", s)
	}
	after, ms := v12.state()
	sameState(t, "repaired", v12, right)
	if got := after[0].History.Shapers[0x10000001]; got.Games != 5 || got.Wins != 2 {
		t.Errorf("alpha's ember games %+v", got)
	}
	if after[0].XP != before[0].XP || after[0].History.Ranked != before[0].History.Ranked ||
		!reflect.DeepEqual(after[0].Stats, before[0].Stats) || !reflect.DeepEqual(after[0].Items, before[0].Items) {
		t.Errorf("more than the shapers changed:\n got %+v\nwant %+v", after[0], before[0])
	}
	if s := ms[0].Seats[0]; s.Noun != content.AssetID("ember_mod_tm_old.Noun") || ms[0].Mod != "" {
		t.Errorf("the classic match's seat: %+v", s)
	}

	again, err := RepairModShapers(v12.s.Store, v12.s.Content, now.Add(time.Hour))
	if err != nil || !again.Already || again.Mark != rep.Mark || !strings.HasPrefix(again.String(), "repaired before (7 matches") {
		t.Errorf("second run: %+v %v", again, err)
	}
	sameState(t, "second run", v12, right)
}

// A failure in the middle (a seat, an account's numbers, the mark at the very end) leaves the database as it was and
// unmarked; the next start repairs it.
func TestRepairModShapersAllOrNothing(t *testing.T) {
	now := time.Unix(b7dNow, 0)
	dir := t.TempDir()
	v12 := newRepairWorld(t, true, filepath.Join(dir, "v12.db"), now)
	same, right := newRepairWorld(t, true, "", now), newRepairWorld(t, false, "", now)
	for _, g := range repairGames() {
		v12.play(g)
		same.play(g)
		right.play(g)
	}
	db, err := sql.Open("sqlite", v12.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, trigger := range []string{
		`BEFORE UPDATE OF noun ON match_seats WHEN NEW.match_id = 4`,
		`BEFORE INSERT ON history_shapers WHEN NEW.user_id = 1000000002`,
		`BEFORE INSERT ON server_settings`,
	} {
		if _, err := db.Exec(`CREATE TRIGGER repair_fails ` + trigger + ` BEGIN SELECT RAISE(ABORT, 'repair test'); END`); err != nil {
			t.Fatal(err)
		}
		if _, err := RepairModShapers(v12.s.Store, v12.s.Content, now); err == nil || !strings.Contains(err.Error(), "repair test") {
			t.Errorf("%s: %v", trigger, err)
		}
		if _, _, found, _ := v12.s.Store.Setting(ModShaperRepairKey); found {
			t.Errorf("%s: marked", trigger)
		}
		sameState(t, trigger, v12, same)
		if _, err := db.Exec(`DROP TRIGGER repair_fails`); err != nil {
			t.Fatal(err)
		}
	}
	// the server stopped and started again
	v12.s.Store.Close()
	v12.open()
	if rep, err := RepairModShapers(v12.s.Store, v12.s.Content, now); err != nil || rep.Seats != 18 {
		t.Fatalf("after the failures: %+v %v", rep, err)
	}
	sameState(t, "after the failures", v12, right)
}

// The ways a finished v1.2 match lacks the noun playerFinish named, or has another than its seat: the seats get their
// names back, the accounts stay as they are and are counted apart.
func TestRepairModShapersWithoutFinish(t *testing.T) {
	now := time.Unix(b7dNow, 0)
	w := newRepairWorld(t, true, "", now)
	game := repairGame{mod: "tm_old", mode: gmshost.ModeCustom, flags: "2", winner: 1,
		players: [2]repairSeat{{"ember", "ember", 0, 1, 5, false}, {"", "stone", 1, 2, 2, true}}}
	w.play(game) // 1: a leaver the host sent no playerFinish for
	game.players[1] = repairSeat{"ember", "stone", 1, 2, 2, false}
	w.play(game) // 2: playerFinish and seatStats name different shapers
	game.players[1], game.stranger = repairSeat{"stone", "ember", 1, 2, 2, false}, true
	w.play(game) // 3: the seat's statistics are another user's (replaced): playerFinish's noun is the seat's, so certain
	game.players[1] = repairSeat{"", "ember", 1, 2, 2, false}
	w.play(game) // 4: replaced, and no playerFinish: the seat names no noun at all
	// a host that crashed before finishGame stores nothing, its players gone or not
	hg := resultGame(gmshost.ModeCustom, "2", 0, true, []resultSeat{{name: "alpha"}})
	hg.s, hg.inGameAt, hg.abandoned = w.s, now.Add(-20*time.Minute), true
	hg.players[0].atStart, hg.players[0].removed = true, true
	hg.countLeftGame(gmshost.Outcome{Ready: true, Error: &gmshost.GMSError{Code: 1}})

	before, stored := w.state()
	if len(stored) != 4 {
		t.Fatalf("%d matches stored", len(stored))
	}
	rep, err := RepairModShapers(w.s.Store, w.s.Content, now)
	if err != nil || rep.Matches != 4 || rep.Seats != 7 || rep.Uncounted != 2 || rep.Left != 0 || rep.Accounts != 2 ||
		!strings.Contains(rep.String(), ", 2 repaired seats not added to their account (what the game counted isn't certain), ") {
		t.Errorf("report %+v %v", rep, err)
	}
	after, ms := w.state()
	ember, stone := content.AssetID("ember.Noun"), content.AssetID("stone.Noun")
	for i, want := range []uint32{0, stone, stone, stone} { // newest first
		if s := ms[i].Seats[1]; s.Noun != want || ms[i].Seats[0].Noun != ember {
			t.Errorf("match %d: seats %#x %#x, want %#x %#x", ms[i].ID, ms[i].Seats[0].Noun, s.Noun, ember, want)
		}
	}
	if n := ms[2].Seats[1].Stats["noun"]; n != int64(ember) {
		t.Errorf("match 2's playerFinish noun %#x", n)
	}
	if h := after[0].History.Shapers; len(h) != 1 || h[0x10000001] != (store.GamesWon{Games: 4, Wins: 4}) {
		t.Errorf("alpha: %+v", h)
	}
	if h := after[1].History.Shapers; len(h) != 1 || h[0x10000002].Games != 1 {
		t.Errorf("bravo (match 3 alone is certain): %+v", h)
	}
	if !reflect.DeepEqual(after[1].Stats, before[1].Stats) {
		t.Errorf("bravo's stats %v, before %v", after[1].Stats, before[1].Stats)
	}
}

// What is left for good: a skin the content lacks, a key two base Nouns share (tm_cpvpztvbb and tm_yiybeoimn have the
// same FNV-1, so their variants do for every mod), a seat whose match has a broken mod record. The log's text names at
// most ten, by match, seat, noun and mod, never a player. A missing account is left out.
func TestRepairModShapersLeft(t *testing.T) {
	now := time.Unix(b7dNow, 0)
	w := newRepairWorld(t, true, "", now)
	c := w.s.Content
	a, b := content.AssetID("tm_cpvpztvbb.Noun"), content.AssetID("tm_yiybeoimn.Noun")
	if a != b {
		t.Fatal("no collision")
	}
	for i, n := range []string{"tm_cpvpztvbb", "tm_yiybeoimn"} {
		c.Items = append(c.Items, content.Item{CatalogID: uint32(0x1F000001 + i), Name: n, Asset: n + ".Noun", ItemType: content.ItemShaperSkin,
			Shaper: "PC_Ember"})
	}
	insert := func(mod, noun string, user int64) {
		t.Helper()
		id := content.AssetID(noun + ".Noun")
		if _, err := w.s.Store.InsertMatch(store.Match{Kind: matchKindCustom, Mode: "custom", Level: "SM_Map_v5", Winner: 1, Reason: "guardian",
			Started: now, Ended: now, DurationMs: 600000, Mod: mod, Seats: []store.MatchSeat{{Seat: 3, PersonaID: 2000000001, UserID: user,
				Team: 1, Noun: id, Role: 1, Won: true, Stats: map[string]int64{"noun": int64(id)}}}}); err != nil {
			t.Fatal(err)
		}
	}
	rec := store.ModRecord{ID: "tm_old", Title: "A Test Mod"}.Record()
	insert(rec, "tm_cpvpztvbb_mod_tm_old", 1000000001)
	insert("{broken", "ember_mod_tm_old", 1000000001)
	insert(rec, "ember_mod_tm_other", 1000000001) // another mod's variant
	for i := 0; i < 9; i++ {
		insert(rec, fmt.Sprintf("ember_gone%d_mod_tm_old", i), 1000000001)
	}
	insert(rec, "ember_mod_tm_old", 1000099999) // an account that no longer exists
	insert(rec, "ember", 1000000001)            // a mod without variant Nouns: known
	before, ms := w.state()
	rep, err := RepairModShapers(w.s.Store, c, now)
	if err != nil || rep.Matches != 14 || rep.Seats != 1 || rep.Left != 12 || rep.Accounts != 0 || rep.Missing != 1 || len(rep.Examples) != 10 {
		t.Errorf("report %+v %v", rep, err)
	}
	s := rep.String()
	first := fmt.Sprintf("; left for good, for example: match 1 seat 3 noun %#x mod \"tm_old\", match 2 seat 3 noun ",
		content.AssetID("tm_cpvpztvbb_mod_tm_old.Noun"))
	if !strings.Contains(s, "12 left for good, 0 accounts changed, 1 accounts no longer exist, at ") || !strings.Contains(s, first) ||
		strings.Contains(s, "alpha") || strings.Contains(s, "\n") {
		t.Errorf("the log's text: %s", s)
	}
	after, now2 := w.state()
	if !reflect.DeepEqual(after, before) || !reflect.DeepEqual(now2[2:], ms[2:]) || now2[1].Seats[0].Noun != content.AssetID("ember.Noun") {
		t.Error("more changed than the one seat")
	}
}

// The repair waits for the recount of the Unrated games: without its mark nothing is done or marked. An empty database
// is marked at once, with or without the content.
func TestRepairModShapersOrder(t *testing.T) {
	now := time.Unix(b7dNow, 0)
	st := store.New()
	if _, err := RepairModShapers(st, loadFixtureContent(t), now); !errors.Is(err, errRepairRecount) {
		t.Errorf("before the recount: %v", err)
	}
	if _, _, found, _ := st.Setting(ModShaperRepairKey); found {
		t.Error("marked before the recount")
	}
	if _, err := RecountUnrated(st, nil, now); err != nil {
		t.Fatal(err)
	}
	if rep, err := RepairModShapers(st, nil, now); err != nil || rep.Already || rep.Matches != 0 {
		t.Errorf("an empty database: %+v %v", rep, err)
	}
	if v, _, found, _ := st.Setting(ModShaperRepairKey); !found || !strings.HasPrefix(v, "0 matches with a mod, 0 seats repaired") {
		t.Errorf("the mark %q %v", v, found)
	}
}

// BenchmarkRepairModShapers is the repair on a made-up database larger than the live one (434 accounts, 4,000 matches of
// ten people with a timeline and sources, accounts with 500 items, on disk); every match with a mod, the worst case, or one in ten.
//
//	go test ./internal/blaze -run NONE -bench RepairModShapers -benchtime 1x
func BenchmarkRepairModShapers(b *testing.B) {
	for _, every := range []int{1, 10} {
		b.Run(fmt.Sprintf("one in %d", every), func(b *testing.B) {
			now := time.Unix(b7dNow, 0)
			c := loadFixtureContent(b)
			for i := 0; i < 150; i++ { // build 854's number of shapers and skins
				n := fmt.Sprintf("made_up_skin_%d", i)
				c.Items = append(c.Items, content.Item{CatalogID: uint32(0x1F000001 + i), Name: n, Asset: n + ".Noun",
					ItemType: content.ItemShaperSkin, Shaper: "PC_Ember"})
			}
			path := filepath.Join(b.TempDir(), "big.db")
			st, err := store.Open(path)
			if err != nil {
				b.Fatal(err)
			}
			for i := 0; i < 434; i++ {
				a, _, err := st.Login(fmt.Sprintf("p%d@example.com", i), now)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := st.Update(a.UserID, func(a *store.Account) { // an account with a full Collection
					for id := uint32(1); id <= 500; id++ {
						a.Items[id] = 1
					}
				}); err != nil {
					b.Fatal(err)
				}
			}
			timeline := []byte(`{"gold":[` + strings.Repeat(`12345,`, 5000) + `0]}`) // 30 KB
			sources := []byte(`[` + strings.Repeat(`{"kind":"ability","slot":1,"id":0,"damage":12345,"heal":0},`, 20) + `{}]`)
			mod := store.ModRecord{ID: "tm_old", Title: "A Test Mod", Version: "0123456789abcdef"}.Record()
			for i := 0; i < 4000; i++ {
				end := now.Add(-time.Duration(4000-i) * 10 * time.Minute)
				m := store.Match{GameID: int64(i), Kind: matchKindCustom, Mode: "custom", Level: "SM_Map_v5", Winner: 1, Reason: "guardian",
					Started: end.Add(-30 * time.Minute), Ended: end, DurationMs: 1800000, Timeline: timeline}
				noun := fmt.Sprintf("made_up_skin_%d", i%150)
				if i%every == 0 {
					m.Mod, noun = mod, modc.VariantName(noun, "tm_old")
				}
				id := content.AssetID(noun + ".Noun")
				for s := 0; s < 10; s++ {
					u := int64((i*7 + s*41) % 434)
					m.Seats = append(m.Seats, store.MatchSeat{Seat: s, PersonaID: 2000000001 + u, UserID: 1000000001 + u, Team: 1 + s/5, Noun: id,
						Role: 1 + s%4, Won: s < 5, Kills: 3, Sources: sources, Stats: map[string]int64{"noun": int64(id), "kills": 3, "deaths": 2,
							"assists": 1, "creeps": 100, "gold": 9000, "durationMs": 1800000, "damageDealt": 12345, "healingDone": 99}})
				}
				if _, err := st.InsertMatch(m); err != nil {
					b.Fatal(err)
				}
			}
			if _, err := RecountUnrated(st, c, now); err != nil {
				b.Fatal(err)
			}
			st.Close() // a start: the database opened anew
			if st, err = store.Open(path); err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				rep, err := RepairModShapers(st, c, now)
				if err != nil {
					b.Fatal(err)
				}
				b.Log(rep)
			}
		})
	}
}
