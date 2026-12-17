package blaze

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/rules"
	"dawngate/server/internal/store"
)

// LOBBYKEEP: a custom game's lobby opens with its creator's last settings (lobbykeep.go).

// keepCreate creates a custom game as email's account on ts and returns the client and the game once its host is ready
// (the n-th game of the server).
func keepCreate(t *testing.T, ts *tcpServer, host *customHost, email string, n int64) (*tcpClient, *hostedGame) {
	t.Helper()
	g := golden.Load(t)
	a := ts.client(email)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, golden.Bytes(t, decodeCase(t, g, "resetdedicatedserver_custom_request"))))
	<-host.created
	a.note(ComponentGameManager, NotifyGameSetupID)
	return a, ts.s.hosted.get(n)
}

// keptOf is the stored LobbyKeep setting of the account behind persona.
func keptOf(t *testing.T, ts *tcpServer, persona int64) string {
	t.Helper()
	a, _, ok := ts.s.Store.PersonaByID(persona)
	if !ok {
		t.Fatalf("no account of persona %d", persona)
	}
	return a.Settings[SettingLobbyKeep]
}

// seedKept stores value as email's LobbyKeep setting (the account made by a login first).
func seedKept(t *testing.T, ts *tcpServer, email, value string) {
	t.Helper()
	c := ts.client(email)
	a, _, ok := ts.s.Store.PersonaByID(c.id)
	if !ok {
		t.Fatalf("no account for %s", email)
	}
	if _, err := ts.s.Store.Update(a.UserID, func(a *store.Account) {
		if a.Settings == nil {
			a.Settings = map[string]string{}
		}
		a.Settings[SettingLobbyKeep] = value
	}); err != nil {
		t.Fatal(err)
	}
	c.c.Close()
}

// gameUnrated is the lobby's Rated toggle (true: the admin's Unrated).
func gameUnrated(hg *hostedGame) bool {
	hg.mu.Lock()
	defer hg.mu.Unlock()
	return hg.custom.unrated
}

// The start keeps what was played: the rules and the Rated toggle, for the creator only; a lobby the admin changed
// without starting stores nothing. The value opens the creator's next lobby with them (the browser's [Unrated] and
// lobby.state agree).
func TestLobbyKeepSavedAtStartLoadedAtCreate(t *testing.T) {
	g := golden.Load(t)
	ts, host, addr := rulesHostServer(t, allHostFeatures, nil)
	a, _ := keepCreate(t, ts, host, "alpha@example.com", 1)
	if err := ts.s.lobbySetRules(a.id, []byte(`{"rules":{"shop":"onDeath","itemPool":"basics"},"rated":false}`)); err != nil {
		t.Fatal(err)
	}
	if v := keptOf(t, ts, a.id); v != "" {
		t.Fatalf("stored before the start: %s", v)
	}
	ua := uiConnect(t, addr, a)
	ua.call(CallLobbyEnter, "")
	ua.drain()
	wantReply(t, "A starts", a.gm(CmdGameManagerAdvanceGameState, golden.Bytes(t, decodeCase(t, g, "advancegamestate_request"))))
	hostNext[gmshost.StartGame](t, host)
	want := `{"rules":{"itemPool":"basics","pick":"blind","shaperPool":"all","shop":"onDeath","victory":"guardian"},"rated":false}`
	var got string
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got = keptOf(t, ts, a.id); got != "" {
			break
		}
	}
	if got != want {
		t.Fatalf("stored %s, want %s", got, want)
	}
	wantLog(t, ts, "game 1: its settings kept for its creator's next custom game (account ")
	// the client's settings calls never see it, and can't write it
	if !ourSetting(SettingLobbyKeep) {
		t.Error("LobbyKeep is no setting of ours")
	}

	// the next create of this account (here on a second server with the stored value) opens with them
	ts2, host2, addr2 := rulesHostServer(t, allHostFeatures, nil)
	seedKept(t, ts2, "alpha@example.com", got)
	a2, hg2 := keepCreate(t, ts2, host2, "alpha@example.com", 1)
	want2 := keepWith(rules.Standard(), rules.Shop, "onDeath", rules.ItemPool, "basics")
	c, from, name := gameRules(hg2)
	if c != want2 || from != keptFrom || !gameUnrated(hg2) || !strings.HasPrefix(name, UnratedPrefix+"[Custom rules] ") {
		t.Errorf("rules %+v from %q, unrated %v, name %q", c, from, gameUnrated(hg2), name)
	}
	wantLog(t, ts2, "game 1: the lobby starts with the settings of its creator's last custom game: Shop on Death, Basic items only",
		"game 1: unrated, as the settings of its creator's last custom game")
	ua2 := uiConnect(t, addr2, a2)
	ua2.call(CallLobbyEnter, "")
	ua2.want(catalogLine(t))
	ua2.want(stateWithRules(rulesPartRated(want2, false, false, true, true), a2.name))
}

// keepWith is rules' with for the tests: c with the category/option pairs set.
func keepWith(c rules.Combination, kv ...string) rules.Combination {
	b, _ := json.Marshal(c)
	m := map[string]string{}
	_ = json.Unmarshal(b, &m)
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	out, _ := rules.Lenient(m)
	return out
}

// A stored option the catalog no longer has, or the new lobby's checks refuse (here the bots of --custom-bots), goes
// back to its default alone; the create isn't refused.
func TestLobbyKeepInvalid(t *testing.T) {
	ts, host, _ := rulesHostServer(t, allHostFeatures, func(s *Server) { s.CustomBots = true })
	seedKept(t, ts, "alpha@example.com",
		`{"rules":{"pick":"random","shaperPool":"all","shop":"onDeath","itemPool":"gone","victory":"bind1"},"rated":true}`)
	_, hg := keepCreate(t, ts, host, "alpha@example.com", 1)
	c, from, _ := gameRules(hg)
	if want := keepWith(rules.Standard(), rules.Pick, "random", rules.Victory, "bind1"); c != want || from != keptFrom {
		t.Errorf("rules %+v from %q, want %+v", c, from, want)
	}
	if gameUnrated(hg) {
		t.Error("unrated")
	}
	wantLog(t, ts, `game 1: the settings of its creator's last custom game: itemPool "gone" isn't used: the catalog has no such option any more`,
		"game 1: the settings of its creator's last custom game (All Random, Shop on Death, First Binding): shop isn't used: the lobby's checks refuse it (shop: Shop on Death can't be played with bots yet")
	hg.mu.Lock()
	fs := hg.rulesFindingsLocked()
	hg.mu.Unlock()
	if len(fs) != 0 {
		t.Errorf("findings %+v", fs)
	}

	// a value that isn't JSON at all: today's start
	ts2, host2, _ := rulesHostServer(t, allHostFeatures, nil)
	seedKept(t, ts2, "alpha@example.com", `not json`)
	if c, from, _ := gameRules(func() *hostedGame { _, hg := keepCreate(t, ts2, host2, "alpha@example.com", 1); return hg }()); c != rules.Standard() || from != "" {
		t.Errorf("not json: %+v from %q", c, from)
	}
}

// A host without maprules2 can't play the kept win condition: at gameReady only that goes back to its default.
func TestLobbyKeepOldHost(t *testing.T) {
	ts, host, _ := rulesHostServer(t, []string{gmshost.FeatureRules, gmshost.FeatureRules2, gmshost.FeatureMapRules}, nil)
	seedKept(t, ts, "alpha@example.com", `{"rules":{"pick":"random","victory":"bind1"},"rated":false}`)
	_, hg := keepCreate(t, ts, host, "alpha@example.com", 1)
	c, _, name := gameRules(hg)
	if want := keepWith(rules.Standard(), rules.Pick, "random"); c != want || strings.Contains(name, "[Bind 1]") || !gameUnrated(hg) {
		t.Errorf("rules %+v, name %q, unrated %v", c, name, gameUnrated(hg))
	}
	wantLog(t, ts, "game 1: the settings of its creator's last custom game (All Random, First Binding): victory isn't used: the lobby's checks refuse it with this match host")
}

// A map's suggested lobby setup wins for the rules; the kept Rated toggle still applies. On a map with its own win
// condition the kept win condition drops, the rest stays, and the toggle (which decides nothing there) isn't applied.
func TestLobbyKeepMapWins(t *testing.T) {
	withLevels(t, suggestLevel, tunedLevel)
	ts, host, _ := rulesHostServer(t, allHostFeatures, func(s *Server) {
		s.Level, s.MapTrust = suggestLevel.Name, MapTrust{All: true}
	})
	seedKept(t, ts, "alpha@example.com", `{"rules":{"shop":"onDeath","itemPool":"basics"},"rated":false}`)
	_, hg := keepCreate(t, ts, host, "alpha@example.com", 1)
	want, _ := rules.Parse(suggestLevel.LobbyPreset)
	if c, from, _ := gameRules(hg); c != want.Normal() || !strings.HasPrefix(from, "the map's suggested lobby setup") || !gameUnrated(hg) {
		t.Errorf("rules %+v from %q, unrated %v", c, from, gameUnrated(hg))
	}

	ts2, host2, _ := rulesHostServer(t, allHostFeatures, func(s *Server) {
		s.Level, s.MapTrust = tunedLevel.Name, MapTrust{All: true}
	})
	seedKept(t, ts2, "alpha@example.com", `{"rules":{"shop":"onDeath","victory":"race10"},"rated":false}`)
	_, hg2 := keepCreate(t, ts2, host2, "alpha@example.com", 1)
	c, from, name := gameRules(hg2)
	if c != keepWith(rules.Standard(), rules.Shop, "onDeath") || from != keptFrom || gameUnrated(hg2) || strings.Contains(name, UnratedPrefix) {
		t.Errorf("a victory map: rules %+v from %q, unrated %v, name %q", c, from, gameUnrated(hg2), name)
	}
}

// Another account's kept settings don't touch a lobby; an account with nothing kept gets today's start: the same
// lobby.state, byte for byte, and the same name as on a server where nobody has anything kept.
func TestLobbyKeepPerAccount(t *testing.T) {
	start := func(seed bool) (state, name string) {
		ts, host, addr := rulesHostServer(t, allHostFeatures, nil)
		if seed {
			seedKept(t, ts, "alpha@example.com", `{"rules":{"pick":"draft"},"rated":false}`)
		}
		b, hg := keepCreate(t, ts, host, "bravo@example.com", 1)
		u := uiConnect(t, addr, b)
		u.call(CallLobbyEnter, "")
		u.want(catalogLine(t))
		state = u.event("lobby.state")
		if want := stateWithRules(rulesPart(rules.Standard(), false, true, true), b.name); state != want {
			t.Errorf("seed %v: state\n%s\nwant\n%s", seed, state, want)
		}
		_, from, name := gameRules(hg)
		if from != "" || gameUnrated(hg) || strings.Contains(ts.log.String(), "creator's last custom game") {
			t.Errorf("seed %v: from %q, unrated %v", seed, from, gameUnrated(hg))
		}
		return state, name
	}
	state0, name0 := start(false)
	state1, name1 := start(true)
	if state0 != state1 || name0 != name1 {
		t.Errorf("another account's settings changed the lobby:\n%s %q\n%s %q", state0, name0, state1, name1)
	}
}
