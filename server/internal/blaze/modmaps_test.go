package blaze

import (
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/mods"
)

// MODMAPS: a mod's own maps in Blaze.

var mapsVersion = strings.Repeat("e5", 32)

// modMapsServer is a custom-host server offering tm_maps (its host build holding TM_ModMap) and tm_rules, with
// TM_ModMap a level of tm_maps' (as dgserver's offerMods makes it); trusted holds both mods, untrusted none.
func modMapsServer(t *testing.T) (*tcpServer, *customHost, string) {
	t.Helper()
	return modMapsServerWith(t, nil)
}

// modMapsServerWith is modMapsServer with setup run last on the server (its own map, the map trust).
func modMapsServerWith(t *testing.T, setup func(s *Server)) (*tcpServer, *customHost, string) {
	t.Helper()
	fv := fakeModVersions{host: map[string]mods.Installed{
		"tm_rules": {Version: rulesVersion, Levels: map[string]string{"SM_Map_v5": "SM_Map_v5_mod_tm_rules"}},
		"tm_maps":  {Version: mapsVersion, Levels: map[string]string{}, Bases: map[string]bool{"tm_modmap": true}},
	}, clients: map[netip.Addr]mods.ClientMods{}}
	all, _ := mods.Offer(filepath.Join("..", "..", "testdata", "mods"),
		[]mods.Level{{Name: HostedLevel, Tag: "sm", Display: "The Dawngate"}}, fv.host, mods.Selection{All: true})
	var offered []*mods.PlayableMod
	for _, pm := range all {
		if pm.ID == "tm_maps" || pm.ID == "tm_rules" {
			offered = append(offered, pm)
		}
	}
	if len(offered) != 2 {
		t.Fatalf("offered %s", mods.Describe(offered))
	}
	if err := ReplaceModLevels(PlayableLevel{Name: "TM_ModMap", Tag: "tmmod", Label: "[Mod] ", Display: "Mod Map",
		Mod: "tm_maps"}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ReplaceModLevels() })
	fv.clients[netip.MustParseAddr(trustedIP)] = holds(false, "tm_rules", rulesVersion, "tm_maps", mapsVersion)
	fv.clients[netip.MustParseAddr(untrustedIP)] = holds(false)
	return rulesHostServer(t, modFeatures, func(s *Server) {
		s.Mods, s.ModVersions = offered, fv
		s.MapTrust = MapTrust{All: true}
		if setup != nil {
			setup(s)
		}
	})
}

// R4: custom.mods names a mod's own maps (tags and display names) and counts them among its maps; the pick's map must
// be one of the picked mod's own: none without a mod, none of another mod's, a tag only.
func TestModMapsPick(t *testing.T) {
	ts, _, addr := modMapsServer(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomMods, "")
	got := ua.event(EventCustomMods)
	if !strings.Contains(got, `"id":"tm_maps","title":"Test Own Maps","lines":["Played only on its own maps: Mod Map."],`+
		`"maps":["tmmod"],"ownMaps":[{"tag":"tmmod","name":"Mod Map"}]}`) {
		t.Errorf("custom.mods: %s", got)
	}
	if !strings.Contains(got, `"id":"tm_rules"`) || strings.Contains(got[strings.Index(got, `"id":"tm_rules"`):], "ownMaps") ||
		!strings.Contains(got, `"maps":["sm"]`) {
		t.Errorf("custom.mods (tm_rules: The Dawngate only, no own maps): %s", got)
	}
	for _, refused := range []string{`{"mod":"","map":"tmmod"}`, `{"mod":"tm_rules","map":"tmmod"}`,
		`{"mod":"tm_maps","map":"TM_ModMap"}`, `{"mod":"tm_maps","map":"sm"}`} {
		ua.call(CallCustomSetCreateOptions, refused)
		ua.want(`{"event":"custom.createOptions","data":{"mod":""}}`)
	}
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_maps","map":"tmmod"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_maps","map":"tmmod"}}`)
	// a refused pick keeps the last
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_rules","map":"tmmod"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_maps","map":"tmmod"}}`)
	ua.call(CallCustomSetCreateOptions, `{"mod":""}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":""}}`)
}

// R4, R5, R6, R3: the create with {mod, map}: createGame plays the mod's map with the mod (no variant: the base map),
// the browser's name has the map's prefix and the mod's, the LevelId the map's; a joiner without the mod is refused with
// the mod's text alone (the map check lets the mod's decide); the history's row keeps the map.
func TestModMapsCreate(t *testing.T) {
	ts, host, addr := modMapsServer(t)
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_maps","map":"tmmod"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_maps","map":"tmmod"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Friday")))
	cg := <-host.created
	if cg.Level != "TM_ModMap" || cg.Mod == nil || cg.Mod.ID != "tm_maps" || cg.Mod.Version != mapsVersion || cg.Mod.Level != "" {
		t.Fatalf("createGame level %s mod %+v", cg.Level, cg.Mod)
	}
	game, _ := decode(t, a.note(ComponentGameManager, NotifyGameSetupID)).Sub("GAME")
	if name, _ := game.Str("GNAM"); name != "[Mod] [Test Own Maps] Friday" {
		t.Errorf("GNAM %q", name)
	}
	if v := attrValue(stringMap(game, "ATTR"), AttrLevelID); v != strconv.FormatUint(uint64(LevelAssetID("TM_ModMap")), 10) {
		t.Errorf("the game's LevelId %q", v)
	}
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	wantError(t, "B joins", b.gm(CmdGameManagerJoinGame, golden.Bytes(t, decodeCase(t, g, "joingame_browser_request"))),
		ErrMapFilesMissing)
	if text := b.mapNote(); text != `You can't join "[Mod] [Test Own Maps] Friday": it plays with the mod Test Own Maps, and `+
		`your game doesn't have it at this server's version. Switch the mod on in the launcher and restart the game.` {
		t.Errorf("the refusal's text %q", text)
	}
	log := ts.log.String()
	for _, want := range []string{
		"game 1: map TM_ModMap (LevelId " + strconv.FormatUint(uint64(LevelAssetID("TM_ModMap")), 10) +
			"; the create dialog's pick: a map of the mod tm_maps)",
		"game 1 plays on TM_ModMap: its creator 2000000001 may play it (map check: the map comes with the mod tm_maps, whose check decides)",
		"joinGame: game 1: player 2000000002 refused: the game plays with the mod tm_maps",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
	hg := ts.s.hosted.get(1)
	hg.mu.Lock()
	m, _ := hg.matchLocked(gmshost.FinishGame{WinnerTeam: 1, DurationMs: 60000, Reason: "guardian"}, time.Now())
	hg.mu.Unlock()
	if m.Level != "TM_ModMap" || LevelDisplay(m.Level) != "Mod Map" {
		t.Errorf("the row's level %q (%q)", m.Level, LevelDisplay(m.Level))
	}
}

// R3, R4: a creator whose game lacks the mod gets neither the mod nor its map: the game goes on the server's map, and
// the System line says both. A typed tag of a mod's map is no map tag (it stays in the name).
func TestModMapsCreateWithoutMod(t *testing.T) {
	ts, host, addr := modMapsServer(t)
	g := golden.Load(t)
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	ub := uiConnect(t, addr, b)
	ub.call(CallCustomMods, "")
	if got := ub.event(EventCustomMods); strings.Contains(got, "tm_maps") {
		t.Errorf("custom.mods offers tm_maps to a game without it: %s", got)
	}
	ub.call(CallCustomSetCreateOptions, `{"mod":"tm_maps","map":"tmmod"}`)
	ub.want(`{"event":"custom.createOptions","data":{"mod":"tm_maps","map":"tmmod"}}`)
	wantReply(t, "create", b.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Late~#tmmod")))
	cg := <-host.created
	if cg.Level != HostedLevel || cg.Mod != nil {
		t.Fatalf("createGame level %s mod %+v", cg.Level, cg.Mod)
	}
	if text := b.mapNote(); text != "Your game is created without the mod Test Own Maps: your game doesn't have it at this "+
		"server's version. Switch the mod on in the launcher and restart the game. It is played on The Dawngate instead." {
		t.Errorf("the creator's line %q", text)
	}
	game, _ := decode(t, b.note(ComponentGameManager, NotifyGameSetupID)).Sub("GAME")
	if name, _ := game.Str("GNAM"); name != "Late~#tmmod" {
		t.Errorf("GNAM %q (a mod's map takes no name tag)", name)
	}
}

// The review's F1 (MODMAPS-70ae960e): a mod's map that loses its mod sends the game to the server's map, and that level
// goes through the creator's map check like any other. The server's map is MM_Map_v3 (an archive); the creator is a
// direct client --trust-maps doesn't name, without the mod, who picks {tm_maps, its map}: the game is on SM_Map_v5, and
// the creator is told both, the map check's line and the mod's line naming The Dawngate.
func TestModMapsLostModMapCheck(t *testing.T) {
	ts, host, addr := modMapsServerWith(t, func(s *Server) { s.Level, s.MapTrust = "MM_Map_v3", MapTrust{} })
	g := golden.Load(t)
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	ub := uiConnect(t, addr, b)
	ub.call(CallCustomSetCreateOptions, `{"mod":"tm_maps","map":"tmmod"}`)
	ub.want(`{"event":"custom.createOptions","data":{"mod":"tm_maps","map":"tmmod"}}`)
	wantReply(t, "create", b.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Lost")))
	cg := <-host.created
	if cg.Level != HostedLevel || cg.Mod != nil {
		t.Fatalf("createGame level %s mod %+v (want SM_Map_v5 without the mod)", cg.Level, cg.Mod)
	}
	if ms := ts.s.HostedMatches(); len(ms) != 1 || ms[0].Level != HostedLevel {
		t.Errorf("the game's level: %+v", ms)
	}
	first, second := b.mapNote(), b.mapNote()
	if !strings.HasPrefix(first, "Your game plays on The Dawngate instead of Anshavar Pass") {
		t.Errorf("the map check's line %q", first)
	}
	// (a second line of the same record is numbered: " (2)")
	if !strings.HasPrefix(second, "Your game is created without the mod Test Own Maps: your game doesn't have it at this "+
		"server's version. Switch the mod on in the launcher and restart the game. It is played on The Dawngate instead.") {
		t.Errorf("the mod's line %q", second)
	}
	log := ts.log.String()
	for _, want := range []string{
		"game 1: created without the mod tm_maps (the creator's pick)",
		"game 1: SM_Map_v5 instead of MM_Map_v3: its creator 2000000001 may lack the map's files",
		"game 1: map SM_Map_v5 (LevelId 2490188286; the create dialog's pick: a map of the mod tm_maps, but the game goes " +
			"without the mod, so the server's map MM_Map_v3, but its creator's copy may lack its files (map check), so SM_Map_v5)",
	} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %q:\n%s", want, log)
		}
	}
}

// F1's control: the same creator on the same server with no pick ends on SM_Map_v5 too, with the map check's line only.
func TestModMapsLostModMapCheckControl(t *testing.T) {
	ts, host, _ := modMapsServerWith(t, func(s *Server) { s.Level, s.MapTrust = "MM_Map_v3", MapTrust{} })
	g := golden.Load(t)
	b := ts.clientFrom("bravo@example.com", untrustedIP)
	wantReply(t, "create", b.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Plain")))
	cg := <-host.created
	if cg.Level != HostedLevel || cg.Mod != nil {
		t.Fatalf("createGame level %s mod %+v", cg.Level, cg.Mod)
	}
	if note := b.mapNote(); !strings.HasPrefix(note, "Your game plays on The Dawngate instead of Anshavar Pass") {
		t.Errorf("the map check's line %q", note)
	}
}

// F1's good case on the same server: a creator who holds the mod (and is trusted) gets the mod's map with the mod.
func TestModMapsLostModMapCheckGood(t *testing.T) {
	ts, host, addr := modMapsServerWith(t, func(s *Server) { s.Level = "MM_Map_v3" })
	g := golden.Load(t)
	a := ts.clientFrom("alpha@example.com", trustedIP)
	ua := uiConnect(t, addr, a)
	ua.call(CallCustomSetCreateOptions, `{"mod":"tm_maps","map":"tmmod"}`)
	ua.want(`{"event":"custom.createOptions","data":{"mod":"tm_maps","map":"tmmod"}}`)
	wantReply(t, "create", a.gm(CmdGameManagerResetDedicatedServer, createRequest(t, g, "2", "Good")))
	cg := <-host.created
	if cg.Level != "TM_ModMap" || cg.Mod == nil || cg.Mod.ID != "tm_maps" {
		t.Fatalf("createGame level %s mod %+v", cg.Level, cg.Mod)
	}
	if ms := ts.s.HostedMatches(); len(ms) != 1 || ms[0].Level != "TM_ModMap" {
		t.Errorf("the game's level: %+v", ms)
	}
}
