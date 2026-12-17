package blaze

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/fire"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/progress"
	"dawngate/server/internal/store"
	"dawngate/server/internal/tdf"
)

// guidedStateLine is guided.state's line.
func guidedStateLine(on bool) string {
	return `{"event":"guided.state","data":{"on":` + strconv.FormatBool(on) + `}}`
}

// guidedServer is a server with a store in memory and one account, alpha's.
func guidedServer(t *testing.T) (*Server, int64, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	s := NewServer(logging.New(&buf), "127.0.0.1", 17502)
	s.Now = func() time.Time { return resultAt }
	a, _, err := s.Store.Login("alpha@example.com", resultAt)
	if err != nil {
		t.Fatal(err)
	}
	return s, a.UserID, &buf
}

// guidedAccount is the account's state as the store has it.
func guidedAccount(t *testing.T, s *Server, userID int64) store.Account {
	t.Helper()
	a, ok := s.Store.Account(userID)
	if !ok {
		t.Fatalf("no account %d", userID)
	}
	return a
}

// The setting's rule: automatic is on while the account's XP is 0, "on" and "off" win over the XP, and a choice equal
// to the automatic value is stored as "" (a tick before the first match, an untick after it).
func TestGuidedSetting(t *testing.T) {
	for _, c := range []struct {
		what    string
		xp      uint32
		setting string
		on      bool
		why     string
	}{
		{"a new account", 0, "", true, "automatic"},
		{"an account that finished a match", 50, "", false, "automatic"},
		{"on wins over the XP", 50, "on", true, "the player's choice"},
		{"off wins over the XP", 0, "off", false, "the player's choice"},
		{"on before the first match", 0, "on", true, "the player's choice"},
		{"a value that is none of ours", 0, "yes", true, "automatic"},
	} {
		a := store.Account{XP: c.xp, Settings: map[string]string{}}
		if c.setting != "" {
			a.Settings[SettingGuided] = c.setting
		}
		if on, why := guidedOf(a); on != c.on || why != c.why {
			t.Errorf("%s: guided %v (%s), want %v (%s)", c.what, on, why, c.on, c.why)
		}
	}
	for _, c := range []struct {
		what string
		xp   uint32
		on   bool
		want string
	}{
		{"a tick before the first match", 0, true, ""},
		{"an untick before the first match", 0, false, "off"},
		{"a tick after a match", 50, true, "on"},
		{"an untick after a match", 50, false, ""},
	} {
		if got := guidedSettingFor(store.Account{XP: c.xp}, c.on); got != c.want {
			t.Errorf("%s stores %q, want %q", c.what, got, c.want)
		}
	}
	if !ourSetting(SettingGuided) || !ourSetting(SettingGuidedBag) {
		t.Error("the guided settings are open to the client's settings calls")
	}
}

// The box unticks itself: a finished match of any mode, won or lost, turns the automatic value off (it gives account
// XP), a match the player left doesn't (no XP).
func TestGuidedAfterAMatch(t *testing.T) {
	for _, c := range []struct {
		what                   string
		flags                  uint32
		won                    bool
		practice, ranked, hold bool
	}{
		{"a won practice", 0x50C, true, true, false, false},
		{"a lost practice", 0x40C, false, true, false, false},
		{"a lost practice group's game", 0x412, false, true, false, false},
		{"a won custom game", 0x2, true, false, false, false},
		{"a lost PvP game (its rewards held for the vote)", 0x1, false, false, true, true},
	} {
		s, userID, _ := guidedServer(t)
		if on, why := guidedOf(guidedAccount(t, s, userID)); !on || why != "automatic" {
			t.Fatalf("%s: a new account is guided %v (%s)", c.what, on, why)
		}
		g := progress.Game{Descriptors: c.flags, Won: c.won, Seconds: 900}
		if _, _, err := s.applyGame(userID, g, nil, nil, c.practice, c.ranked, c.hold, nil); err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		a := guidedAccount(t, s, userID)
		if on, why := guidedOf(a); on || why != "automatic" || a.XP == 0 || a.Settings[SettingGuided] != "" {
			t.Errorf("%s: guided %v (%s) afterwards, XP %d, setting %q", c.what, on, why, a.XP, a.Settings[SettingGuided])
		}
	}
	s, userID, _ := guidedServer(t)
	if _, _, err := s.applyLeft(userID, nil, 300, false); err != nil {
		t.Fatal(err)
	}
	if on, why := guidedOf(guidedAccount(t, s, userID)); !on || why != "automatic" {
		t.Errorf("after a left match: guided %v (%s)", on, why)
	}
}

// The guided area on the channel: guided.state first in the greeting, guided.set answered with the state on every
// connection of the player (changed, unchanged or refused), the stored value only a deviation from the automatic one,
// and the client's settings calls never see or write it.
func TestGuidedSet(t *testing.T) {
	ts, _ := newCustomHostServer(t, nil)
	ui := attachUI(t, ts)
	a := ts.client("alpha@example.com")
	userID := accountOf(t, ts.s, a.id)
	stored := func() (string, bool) {
		v, ok := guidedAccount(t, ts.s, userID).Settings[SettingGuided]
		return v, ok
	}
	wantStored := func(what, want string) {
		t.Helper()
		if v, ok := stored(); v != want || ok != (want != "") {
			t.Errorf("%s: stored %q (%v), want %q", what, v, ok, want)
		}
	}
	u1 := uiConnect(t, ui, a)
	if u1.gdGreeting != guidedStateLine(true) {
		t.Errorf("a new account's greeting %q", u1.gdGreeting)
	}
	u2 := uiConnect(t, ui, a)
	both := func(on bool) {
		t.Helper()
		u1.want(guidedStateLine(on))
		u2.want(guidedStateLine(on)) // every connection of the player hears the state
	}
	for _, bad := range []string{`{}`, `{"on":1}`, `{"on":"true"}`, `{"on":null}`, `[]`, `{"off":true}`} {
		u1.call(CallGuidedSet, bad)
		both(true)
	}
	wantStored("after refused calls", "")
	// a tick while the automatic value is on: answered, nothing stored
	u1.call(CallGuidedSet, `{"on":true}`)
	both(true)
	wantStored("a tick before the first match", "")
	u1.call(CallGuidedSet, `{"on":false}`)
	both(false)
	wantStored("an untick before the first match", "off")
	u1.call(CallGuidedSet, `{"on":false}`) // the same again: still answered
	both(false)
	if u3 := uiConnect(t, ui, a); u3.gdGreeting != guidedStateLine(false) {
		t.Errorf("a new connection's greeting %q", u3.gdGreeting)
	}
	// the tick again before the first match stores automatic, not on: the box still unticks itself after the match
	u1.call(CallGuidedSet, `{"on":true}`)
	both(true)
	wantStored("a tick again before the first match", "")
	if _, _, err := ts.s.applyGame(userID, progress.Game{Descriptors: 0x50C, Seconds: 900}, nil, nil, true, false, false, nil); err != nil {
		t.Fatal(err)
	}
	u1.quiet() // nothing at the match's end: the play screen connects anew at each visit
	if u4 := uiConnect(t, ui, a); u4.gdGreeting != guidedStateLine(false) {
		t.Errorf("the greeting after a finished match %q", u4.gdGreeting)
	}
	// after the first match the player's tick is stored and stays; the untick is the automatic value again
	u1.call(CallGuidedSet, `{"on":true}`)
	both(true)
	wantStored("a tick after a match", "on")
	// EA's saveUserSettings can't write our keys, and getUserSettings doesn't send them
	payload := tdf.NewWriter().Map("USET", tdf.TypeString, tdf.TypeString, tdf.KV(SettingGuided, "off"),
		tdf.KV(SettingGuidedBag, ""), tdf.KV("Audio.Master", "0.5")).Bytes()
	a.reply(ComponentBattlegroundsAccounts, CmdBGASaveUserSettings, a.send(ComponentBattlegroundsAccounts, CmdBGASaveUserSettings, payload))
	acct := guidedAccount(t, ts.s, userID)
	if acct.Settings[SettingGuided] != "on" || acct.Settings["Audio.Master"] != "0.5" {
		t.Errorf("after saveUserSettings: %v", acct.Settings)
	}
	if _, has := acct.Settings[SettingGuidedBag]; has {
		t.Errorf("saveUserSettings wrote the bag's mark: %v", acct.Settings)
	}
	if sent := ts.s.userSettings(acct.Settings); sent[SettingGuided] != "" || sent["Audio.Master"] != "0.5" {
		t.Errorf("getUserSettings sends %v", sent)
	}
	u1.call(CallGuidedSet, `{"on":false}`)
	both(false)
	wantStored("an untick after a match", "")
	log := ts.log.String()
	for _, want := range []string{
		"guided.set: no on in the arguments",
		"guided: player " + itoa(a.id) + " chose off (stored: off)",
		"guided: player " + itoa(a.id) + " chose on (stored: automatic)",
		"guided: player " + itoa(a.id) + " chose on (stored: on)",
		"guided: player " + itoa(a.id) + " chose off (stored: automatic)",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

// With the original's first-time screen on (--ftue-required) the server has no guided area: no guided.state in the
// greeting, and guided.set is refused without an answer and stores nothing.
func TestGuidedSetFirstTimeScreen(t *testing.T) {
	ts, _ := newCustomHostServer(t, func(s *Server) { s.Policy.FTUEDone = false })
	ui := attachUI(t, ts)
	a := ts.client("alpha@example.com")
	u := uiConnect(t, ui, a)
	if u.gdGreeting != "" || !strings.HasPrefix(u.greeting, `{"event":"region.state"`) {
		t.Errorf("greeting %q, then %q", u.gdGreeting, u.greeting)
	}
	u.call(CallGuidedSet, `{"on":false}`)
	u.quiet()
	if v, ok := guidedAccount(t, ts.s, accountOf(t, ts.s, a.id)).Settings[SettingGuided]; ok {
		t.Errorf("stored %q", v)
	}
	if log := ts.log.String(); !strings.Contains(log, "guided.set: no guided area on this server") {
		t.Errorf("log:\n%s", log)
	}
}

// The flag is the server's: decideGuided sets bit 8 of a solo practice by its creator's account and clears it
// otherwise, whatever the client sent; a practice group, a custom game and a matchmade game keep their flags but
// lose a bit 8 the client sent; with
// --ftue-required (Policy.FTUEDone false) the client's bit stays.
func TestGuidedFlag(t *testing.T) {
	const played, fresh = uint32(50), uint32(0)
	for _, c := range []struct {
		what     string
		xp       uint32
		setting  string
		required bool // --ftue-required
		in, want uint32
		log      string
	}{
		{"a new account", fresh, "", false, 0x40C, 0x50C, "game 7: guided practice (automatic)"},
		{"a new account whose client sent the bit", fresh, "", false, 0x50C, 0x50C, "game 7: guided practice (automatic)"},
		{"an account that has played", played, "", false, 0x40C, 0x40C, "game 7: practice not guided (automatic)"},
		{"an account that has played, the bit sent", played, "", false, 0x50C, 0x40C,
			"game 7: practice not guided (automatic; the client sent the first-time bit itself)"},
		{"the box ticked after a match", played, "on", false, 0x40C, 0x50C, "game 7: guided practice (the player's choice)"},
		{"the box unticked before the first match", fresh, "off", false, 0x40C, 0x40C,
			"game 7: practice not guided (the player's choice)"},
		{"unticked, the bit sent", fresh, "off", false, 0x50C, 0x40C,
			"game 7: practice not guided (the player's choice; the client sent the first-time bit itself)"},
		{"a bare solo practice bit", fresh, "", false, 0x8, 0x108, "game 7: guided practice (automatic)"},
		{"a practice group", fresh, "", false, 0x412, 0x412, ""},
		{"a practice group, the bit sent", played, "", false, 0x512, 0x412,
			"game 7: no solo practice, the first-time bit the client sent is dropped"},
		{"a new account's practice group, the bit sent", fresh, "", false, 0x512, 0x412,
			"game 7: no solo practice, the first-time bit the client sent is dropped"},
		{"a custom game", fresh, "", false, 0x2, 0x2, ""},
		{"a custom game, the bit sent", played, "", false, 0x102, 0x2,
			"game 7: no solo practice, the first-time bit the client sent is dropped"},
		{"a matchmade game", fresh, "", false, 0x1, 0x1, ""},
		{"a ranked game", fresh, "", false, 0x21, 0x21, ""},
		{"a lobby with the solo practice bit", fresh, "", false, 0x10A, 0x0A,
			"game 7: practice not guided (a lobby is no solo practice; the client sent the first-time bit itself)"},
		{"--ftue-required, the first-time screen's game", played, "", true, 0x50C, 0x50C,
			"game 7: practice with the first-time bit true as the client sent it (--ftue-required)"},
		{"--ftue-required, a later game", fresh, "on", true, 0x40C, 0x40C,
			"game 7: practice with the first-time bit false as the client sent it (--ftue-required)"},
	} {
		s, userID, buf := guidedServer(t)
		s.Policy.FTUEDone = !c.required
		acct, err := s.Store.Update(userID, func(a *store.Account) {
			a.XP = c.xp
			if c.setting != "" {
				a.Settings[SettingGuided] = c.setting
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		// the session's copy of the account is the login's: the decision must read the store's
		sess := &Session{Account: store.Account{UserID: acct.UserID}}
		g := Game{ID: 7, Attrs: []tdf.Pair{tdf.KV("ExpectedPlayerCount", "1"), tdf.KV("GameFlags", strconv.FormatUint(uint64(c.in), 10))}}
		s.decideGuided(&g, sess)
		if got := g.descriptors(); got != c.want {
			t.Errorf("%s: GameFlags %#x -> %#x, want %#x", c.what, c.in, got, c.want)
		}
		if log := buf.String(); c.log == "" && strings.Contains(log, "game 7") || !strings.Contains(log, c.log) {
			t.Errorf("%s: log %q, want %q", c.what, log, c.log)
		}
	}
	// a create without the GameFlags attribute is a solo practice like any other (practiceFlags adds it), not a game
	// without flags, which the rewards would take for a PvP game
	s, userID, _ := guidedServer(t)
	bare := Game{ID: 7, Attrs: []tdf.Pair{tdf.KV("ExpectedPlayerCount", "1")}}
	practiceFlags(&bare)
	if s.decideGuided(&bare, &Session{Account: store.Account{UserID: userID}}); bare.descriptors() != 0x108 {
		t.Errorf("no GameFlags in the create: %#x, want 0x108", bare.descriptors())
	}
	// without an account store nothing decides: the client's flags stay
	s = &Server{Log: logging.New(&bytes.Buffer{}), Policy: DefaultPolicy()}
	g := Game{ID: 7, Attrs: []tdf.Pair{tdf.KV("GameFlags", "1292")}}
	if s.decideGuided(&g, nil); g.descriptors() != 0x50C {
		t.Errorf("no store: GameFlags %#x", g.descriptors())
	}
}

// setupFlags is the GameFlags attribute of a NotifyGameSetup.
func setupFlags(t *testing.T, f fire.Frame) string {
	t.Helper()
	game, ok := decode(t, f).Sub("GAME")
	if !ok {
		t.Fatal("NotifyGameSetup without GAME")
	}
	field, ok := game.Get("ATTR")
	if !ok {
		t.Fatal("NotifyGameSetup without ATTR")
	}
	for _, e := range field.Value.(*tdf.Map).Entries {
		if e.Key == "GameFlags" {
			return e.Value.(string)
		}
	}
	t.Fatal("NotifyGameSetup without GameFlags")
	return ""
}

// PRACTICE DAWNGATE through the server: the match host (createGame.descriptors) and the client (NotifyGameSetup) get
// the same flags, the server's, whatever the client's create said; a practice group and a custom game keep theirs.
func TestGuidedFlagReachesHostAndClient(t *testing.T) {
	gd := golden.Load(t)
	for _, c := range []struct {
		what    string
		xp      uint32
		setting string
		sent    string
		want    uint32
		log     string
	}{
		{"a new account", 0, "", "1036", 0x50C, "game 1: guided practice (automatic)"},
		{"an account that has played, the bit sent", 124, "", "1292", 0x40C, "game 1: practice not guided (automatic; the client sent"},
		{"the box ticked after a match", 124, "on", "1036", 0x50C, "game 1: guided practice (the player's choice)"},
		{"the box unticked before the first match", 0, "off", "1036", 0x40C, "game 1: practice not guided (the player's choice)"},
		{"a practice group", 0, "", "1042", 0x412, ""},
		{"a custom game", 0, "", "2", 0x2, ""},
	} {
		t.Run(c.what, func(t *testing.T) {
			ts, host := newCustomHostServer(t, nil)
			a := ts.client("alpha@example.com")
			if _, err := ts.s.Store.Update(accountOf(t, ts.s, a.id), func(acct *store.Account) {
				acct.XP = c.xp
				if c.setting != "" {
					acct.Settings[SettingGuided] = c.setting
				}
			}); err != nil {
				t.Fatal(err)
			}
			wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, gd, c.sent, "")))
			select {
			case cg := <-host.created:
				if uint32(cg.Descriptors) != c.want {
					t.Errorf("createGame descriptors %#x, want %#x", cg.Descriptors, c.want)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("no host")
			}
			want := strconv.FormatUint(uint64(c.want), 10)
			if got := setupFlags(t, a.note(ComponentGameManager, NotifyGameSetupID)); got != want {
				t.Errorf("NotifyGameSetup GameFlags %s, want %s", got, want)
			}
			if log := ts.log.String(); c.log == "" && strings.Contains(log, "guided") || !strings.Contains(log, c.log) {
				t.Errorf("log lacks %q:\n%s", c.log, log)
			}
		})
	}
}

// The rewards go by the server's bit, not the client's: an account that has played sends the first-time bit itself,
// wins, and gets the ordinary practice bag; the host's playerRewards say so too.
func TestGuidedFlagDecidesRewards(t *testing.T) {
	rewards := make(chan gmshost.PlayerRewards, 1)
	hs := newHostedSessionFull(t, "", "", nil, func(s *Server) {
		s.Content = loadFixtureContent(t)
		s.Rand = fixedRand(0.5)
	}, func(hs *hostedSession, h *gmshost.HostConn, p *gmshost.FakeProcess) error {
		for _, m := range []gmshost.Message{gmshost.AddPlayer{User: store.FirstPersonaID},
			gmshost.GMSUpdate{Phase: gmshost.PhaseInGame},
			gmshost.PlayerFinish{User: store.FirstPersonaID, Stats: b7cGameStats},
			gmshost.FinishGame{WinnerTeam: 1, DurationMs: 720000, Reason: "guardian"}} {
			if err := h.Send(m); err != nil {
				return err
			}
		}
		m, err := h.Recv(5 * time.Second)
		if err != nil {
			return err
		}
		rewards <- m.(gmshost.PlayerRewards)
		return nil
	})
	hs.login()
	if _, err := hs.s.Store.Update(store.FirstUserID, func(a *store.Account) { a.XP = 124 }); err != nil {
		t.Fatal(err)
	}
	hs.send(4, 0x19, 2, hs.request("creategame_request")) // GameFlags 1292: the first-time bit, sent by the client
	hs.expect(4, 0x19, fire.Reply, 2, "resetdedicatedserver_reply")
	if cg := hs.hostGot().(gmshost.CreateGame); cg.Descriptors != 0x40C {
		t.Errorf("createGame descriptors %#x, want 0x40C", cg.Descriptors)
	}
	if got := setupFlags(t, hs.next("NotifyGameSetup")); got != "1036" {
		t.Errorf("NotifyGameSetup GameFlags %s, want 1036", got)
	}
	select {
	case r := <-rewards:
		if r.Rewards.FTUE || r.Rewards.LootBag == content.AssetID("Silverish.LootBag") || len(r.Rewards.Items) != 0 {
			t.Errorf("playerRewards %+v: the first-time bag", r.Rewards)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the host got no playerRewards")
	}
	hs.waitIdle()
	acct, _ := hs.s.Store.Account(store.FirstUserID)
	if _, paid := acct.Settings[SettingGuidedBag]; paid || acct.CC != 0 {
		t.Errorf("account: settings %v, %d CC", acct.Settings, acct.CC)
	}
	hs.close()
	if log := hs.log.String(); !strings.Contains(log, "game 1: practice not guided (automatic; the client sent the first-time bit itself)") ||
		!strings.Contains(log, "FTUE false") {
		t.Errorf("log:\n%s", log)
	}
}

// The first-time bag once per account: the first guided win pays it (the Platinum bag's place in the fixture is
// "Silverish", with its perk shape and gems) and marks the account in the same update; a second guided win, and every
// later one, pays the ordinary practice bag; a lost guided game doesn't use it up; an unguided win neither pays nor
// marks.
func TestGuidedBagOnce(t *testing.T) {
	ftueBag := content.AssetID("Silverish.LootBag")
	newServer := func() (*Server, int64) {
		s, userID, _ := guidedServer(t)
		s.Content = loadFixtureContent(t)
		s.Rand = fixedRand(0.5)
		return s, userID
	}
	play := func(s *Server, userID int64, flags uint32, won bool) progress.Rewards {
		t.Helper()
		_, res, err := s.applyGame(userID, progress.Game{Descriptors: flags, Won: won, Seconds: 720}, nil, nil, true, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res.Rewards
	}
	paid := func(s *Server, userID int64) bool {
		return guidedAccount(t, s, userID).Settings[SettingGuidedBag] == "paid"
	}
	first := func(r progress.Rewards) bool { return r.LootBag == ftueBag && r.FTUE && len(r.Items) > 0 }
	ordinary := func(r progress.Rewards) bool {
		return r.LootBag != 0 && r.LootBag != ftueBag && !r.FTUE && len(r.Items) == 0
	}

	s, userID := newServer()
	if r := play(s, userID, 0x50C, false); first(r) || paid(s, userID) { // a lost guided game: the bag waits
		t.Errorf("a lost guided game: %+v, paid %v", r, paid(s, userID))
	}
	if r := play(s, userID, 0x40C, true); !ordinary(r) || paid(s, userID) { // an unguided win: no bag, no mark
		t.Errorf("an unguided win: %+v, paid %v", r, paid(s, userID))
	}
	if r := play(s, userID, 0x50C, true); !first(r) || !paid(s, userID) {
		t.Errorf("the first guided win: %+v, paid %v", r, paid(s, userID))
	}
	for i := 0; i < 2; i++ {
		if r := play(s, userID, 0x50C, true); !ordinary(r) || !paid(s, userID) {
			t.Errorf("guided win %d after the bag: %+v", i+2, r)
		}
	}
	if r := play(s, userID, 0x50C, false); r.FTUE || first(r) { // and a lost one afterwards is an ordinary game too
		t.Errorf("a lost guided game after the bag: %+v", r)
	}
	// the bag's items once: the account holds what the one bag gave
	a := guidedAccount(t, s, userID)
	for _, id := range s.Content.FTUELoot {
		if a.Items[id] != 1 {
			t.Errorf("item %#x: %d owned, want 1", id, a.Items[id])
		}
	}

	// a host that decides the rewards itself ([host] rewards = own) can't pay the bag twice either
	s, userID = newServer()
	own := &gmshost.Rewards{LootBag: ftueBag, Destiny: 12, FTUE: true, BaseRoll: 218, WinPoints: 200}
	for _, id := range s.Content.FTUELoot {
		own.Items = append(own.Items, gmshost.RewardItem{CatalogID: id})
	}
	hostGame := func() progress.Rewards {
		t.Helper()
		_, res, err := s.applyGame(userID, progress.Game{Descriptors: 0x50C, Won: true, Seconds: 720}, nil, own, true, false, false, nil)
		if err != nil {
			t.Fatal(err)
		}
		return res.Rewards
	}
	if r := hostGame(); r.LootBag != ftueBag || !r.FTUE || !paid(s, userID) {
		t.Errorf("the host's first-time rewards: %+v, paid %v", r, paid(s, userID))
	}
	if r := hostGame(); !ordinary(r) {
		t.Errorf("the host's first-time rewards a second time: %+v", r)
	}
}
