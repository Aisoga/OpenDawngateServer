package moviepatch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/gamecontent"
	"dawngate/server/internal/setup/localepatch"
	"dawngate/server/internal/setup/roletip"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// The made-up content (server/testdata/collection/content.json) and what both twins make of it: its item list, and a
// made-up code.snap (the synth movie) with the tags "OURTAGS" through the Collection spec. re/scripts/test_picker.py
// pins the same hashes (COLLECTION_LIST_SHA, COLLECTION_SYNTH_SHA).
const (
	collectionList  = "60ed944ce678df5c0caea1bf3ff28d8f8f6ebce6f392082d3158fd1c78a5f9ea"
	collectionSynth = "1285191cb22c588e30ece5118dd0dccd9722fc8884035446e36765454f20e955"
	// the same with a second class, tags "MORETAGS" as LobbyReady at 2001/2001
	collectionSynthTwo = "847d79f8cf761672d8e5ec55ef4ae69325502ed30e11f20bb59bcec6cc76e629"
)

func madeUpContent(t *testing.T) *content.Content {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "collection", "content.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c content.Content
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

func TestItemList(t *testing.T) {
	c := madeUpContent(t)
	got := string(ItemList(c, false))
	// by kind (basic, advanced, legendary, consumable, spell, then any other), cost, title in bytes; no cheat items
	// (the flag, Consumable_Debug_*, a name with "cheat"), no row with a tab; no title: the name; icons with slashes.
	// The filter tags first (none with a space; tabs in titles as spaces), each item's details after it: stat lines
	// (without parts the attribute's name), passives and actives as runs (a bad colour plain, a line end the pair
	// "n", ""), the cooldown rounded half up, from/into only to listed items (not the cheat item Zeta), the tags.
	// The group (COLLITEMS10): a spell's own (Blink: Utility, whatever its tags); any other item's the filter groups
	// holding one of its tags, in the filters' order (Beta's MaxHealth, Power: "Offense / Defense"), else empty
	// (content's group ignored: Gamma, Potion; a tag of no filter: Delta's Aura; a spaced tag is no tag).
	want := "dawngate-collitems\t2\n" +
		"filter\tOffense\tPower\tPower\n" +
		"filter\tOffense\tLifeDrain\tLifeDrain\n" +
		"filter\tDefense\tMaxHealth\tHealth Points\n" +
		"item\tItem_Gamma\tGamma\tbasic\t350\t\tUI/Icons/ShopIcons/textures/gamma.dds\n" +
		"item\tItem_Alpha\tAlpha\tbasic\t400\tOffense\tUI/Icons/ShopIcons/textures/alpha.dds\n" +
		"stat\t#55FF55\t+20\t\t Power\n" +
		"stat\t\tLifeDrain\n" +
		"passive\tunique\tSpark\t\tHits \t#ffff99\tburn\t\t.\tn\t\t\tTwice over.\n" +
		"into\tItem_Beta\n" +
		"tags\tPower LifeDrain OffensiveEffect\n" +
		"item\tItem_Delta\tDelta\tbasic\t400\t\tUI/Icons/ShopIcons/textures/delta.dds\n" +
		"tags\tAura\n" +
		"item\tItem_Eta\tÉta\tbasic\t400\t\t\n" +
		"item\tItem_Beta\tBeta\tadvanced\t1200\tOffense / Defense\tUI/Icons/ShopIcons/textures/beta.dds\n" +
		"passive\tstackable\t\t\tPlain text only.\n" +
		"passive\t\t\n" +
		"from\tItem_Alpha\n" +
		"into\tItem_Epsilon\n" +
		"tags\tMaxHealth Power\n" +
		"item\tItem_Epsilon\tItem_Epsilon\tlegendary\t3100\t\tUI/Icons/ShopIcons/textures/epsilon.dds\n" +
		"from\tItem_Beta\n" +
		"item\tConsumable_Potion\tPotion\tconsumable\t50\t\tUI/Icons/ShopIcons/textures/potion.dds\n" +
		"active\tunique\t\t3\t\tHeals 150 Health.\n" +
		"item\tSpell_Blink\tBlink\tspell\t0\tUtility\tUI/Icons/ShopIcons/textures/blink.dds\n" +
		"active\t\tFlash Step\t0\t#FFFFFF\tTeleports\t\t.\n" +
		"tags\tPower\n" +
		"item\tItem_Kappa\tKappa\tmythic\t10\t\t\n" +
		"end\n"
	if got != want {
		t.Errorf("the item list:\n%s\nwant:\n%s", got, want)
	}
	checkGroups(t, []byte(got), false)
	if s := sum([]byte(got)); s != collectionList {
		t.Errorf("the item list's SHA-256 %s; patch_login_movie.py's: %s", s, collectionList)
	}
	if d := string(ItemList(c, true)); d != strings.Replace(want, "\n", "\ndebug\t1\n", 1) {
		t.Errorf("with debug:\n%s", d)
	}
	if e := string(ItemList(&content.Content{}, false)); e != "dawngate-collitems\t2\nend\n" {
		t.Errorf("no items: %q", e)
	}
}

// checkGroups reads an item list as the class does and checks each item's group against the shop's filters
// (COLLITEMS10): a spell keeps its own (one of Offense, Utility, Defense); any other item's group is the filter groups
// whose tags its tags line holds, in the filter lines' order, joined by " / ". The real game (real) also needs items of
// every group, of all three and of none.
func checkGroups(t *testing.T, list []byte, real bool) {
	t.Helper()
	var order []string
	byTag := map[string]string{}
	type entry struct{ name, kind, group, tags string }
	var items []*entry
	for _, l := range strings.Split(string(list), "\n") {
		f := strings.Split(l, "\t")
		switch f[0] {
		case "filter":
			if !slices.Contains(order, f[1]) {
				order = append(order, f[1])
			}
			byTag[f[2]] = f[1]
		case "item":
			items = append(items, &entry{name: f[1], kind: f[3], group: f[5]})
		case "tags":
			items[len(items)-1].tags = f[1]
		}
	}
	seen := map[string]int{}
	for _, it := range items {
		seen[it.group]++
		if it.kind == "spell" {
			if !slices.Contains([]string{"Offense", "Utility", "Defense"}, it.group) {
				t.Errorf("spell %s: group %q", it.name, it.group)
			}
			continue
		}
		in := map[string]bool{}
		for _, tag := range strings.Fields(it.tags) {
			if g, ok := byTag[tag]; ok {
				in[g] = true
			}
		}
		var want []string
		for _, g := range order {
			if in[g] {
				want = append(want, g)
			}
		}
		if w := strings.Join(want, " / "); it.group != w {
			t.Errorf("%s (%s, tags %q): group %q, the shop's filters say %q", it.name, it.kind, it.tags, it.group, w)
		}
	}
	if !real {
		return
	}
	for _, g := range []string{"Offense", "Utility", "Defense", "Offense / Utility / Defense", ""} {
		if seen[g] == 0 {
			t.Errorf("no item of group %q (groups: %v)", g, seen)
		}
	}
	t.Logf("groups: %v", seen)
}

func TestCollectionTags(t *testing.T) {
	// DefineSprite 2000, DoABC "collectionitems", SymbolClass 2000 -> CollectionItems, PlaceObject3 at depth 2000
	sp := Collection
	tags, err := tagsOf(sp.Tags, 0, len(sp.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(sp.Tags) {
		t.Fatalf("collection_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := sp.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00collectionitems\x00")) {
		t.Errorf("DoABC %x…: not lazy and named collectionitems", d[:16])
	}
	if !bytes.Contains(sp.Tags, []byte("Collection/dgitems.json")) || !bytes.Contains(sp.Tags, []byte("dawngate-collitems\t2")) {
		t.Error("the class doesn't read its item list, Collection/dgitems.json")
	}
	ps, err := pairs(sp.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{sp.CharID, sp.Class}) {
		t.Errorf("SymbolClass %+v, %v: want %d -> %s", ps, err, sp.CharID, sp.Class)
	}
	d := sp.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(sp.Depth, sp.CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, sp.CharID, sp.Depth)
	}
	// without an item list the archive isn't made; with one it holds the movie and the list
	m := synth()
	source := snap.Pack([]snap.File{{Name: sp.MoviePath, Data: m}})
	if _, err := sp.Build(source); err == nil || !strings.Contains(err.Error(), "no item list") {
		t.Errorf("without an item list: %v", err)
	}
	withOurs := sp
	withOurs.Tags = []byte("OURTAGS")
	withOurs.More = nil
	withOurs.ItemList = ItemList(madeUpContent(t), false)
	out, err := withOurs.Build(source)
	if err != nil {
		t.Fatal(err)
	}
	arc, err := snap.Parse(out)
	if err != nil || len(arc.Entries) != 6 || arc.Entries[0].Name != sp.MoviePath || arc.Entries[1].Name != ItemsPath ||
		arc.Entries[2].Name != ChannelPath || arc.Entries[3].Name != RoleVimSettingsPath ||
		arc.Entries[4].Name != HudScaleSettingsPath || arc.Entries[5].Name != WelcomeTipSettingsPath {
		t.Fatalf("the archive: %v, %d entries", err, len(arc.Entries))
	}
	// the role-vim tooltip's default settings: no script package (the role vim step's archive says otherwise)
	if b, err := arc.Read(arc.Entries[3]); err != nil || string(b) != "dawngate-rolevim\t1\npackage\t0\nend\n" {
		t.Errorf("the role-vim settings in the archive %q, %v", b, err)
	}
	// the HUD scale's settings: on
	if b, err := arc.Read(arc.Entries[4]); err != nil || string(b) != "dawngate-hudscale\t1\non\t1\nend\n" {
		t.Errorf("the HUD scale's settings in the archive %q, %v", b, err)
	}
	// the Welcome tip opener's settings: on
	if b, err := arc.Read(arc.Entries[5]); err != nil || string(b) != "dawngate-welcometip\t1\non\t1\nend\n" {
		t.Errorf("the Welcome tip opener's settings in the archive %q, %v", b, err)
	}
	if b, err := arc.Read(arc.Entries[2]); err != nil || string(b) != "dawngate-channel\t1\nhost\t127.0.0.1\nport\t10039\nend\n" {
		t.Errorf("the channel file in the archive %q, %v", b, err)
	}
	if b, err := arc.Read(arc.Entries[1]); err != nil || !bytes.Equal(b, withOurs.ItemList) {
		t.Errorf("the item list in the archive %q, %v", b, err)
	}
	if got := sum(out); got != collectionSynth {
		t.Errorf("a made-up Collection archive: %d bytes, %s; patch_login_movie.py's: %s", len(out), got, collectionSynth)
	}
	// with a second class (a Part of More): both tag sets in order, both ids and depths checked
	two := withOurs
	two.More = []Part{{Class: "LobbyReady", CharID: 2001, Depth: 2001, Tags: []byte("MORETAGS")}}
	out, err = two.Build(source)
	if err != nil {
		t.Fatal(err)
	}
	if got := sum(out); got != collectionSynthTwo {
		t.Errorf("a made-up two-class archive: %d bytes, %s; patch_login_movie.py's: %s", len(out), got, collectionSynthTwo)
	}
	movie, err := two.PatchMovie(m)
	if err != nil || !bytes.Contains(inflate(t, movie[8:]), []byte("OURTAGSMORETAGS")) {
		t.Errorf("the two classes' tags not in order: %v", err)
	}
	clash := two
	clash.More = []Part{{Class: "Second", CharID: 2000, Depth: 2001, Tags: []byte("X")}}
	if _, err := clash.PatchMovie(m); err != nil {
		t.Errorf("a Part's id is checked against the movie only: %v", err)
	}
	// a movie that has a Part's class already is refused (the real tags: their SymbolClass names it)
	real := Collection
	real.ItemList = withOurs.ItemList
	patched, err := real.PatchMovie(m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := real.PatchMovie(patched); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("a movie with the classes already: %v", err)
	}
	other := two
	other.Class, other.CharID, other.Depth = "Other", 3000, 3000
	if _, err := other.PatchMovie(patched); err == nil || !strings.Contains(err.Error(), "LobbyReady") {
		t.Errorf("a movie with LobbyReady already: %v", err)
	}
}

func TestLobbyTags(t *testing.T) {
	// DefineSprite 2001, DoABC "lobbyready", SymbolClass 2001 -> LobbyReady, PlaceObject3 at depth 2001
	p := Collection.More[0]
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("lobby_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00lobbyready\x00")) {
		t.Errorf("DoABC %x…: not lazy and named lobbyready", d[:16])
	}
	if !bytes.Contains(p.Tags, []byte("lobby.setReady")) || !bytes.Contains(p.Tags, []byte("customMatchLobby")) ||
		!bytes.Contains(p.Tags, []byte("Channel/dgchannel.json")) {
		t.Error("the class doesn't set the ready state over the UI channel in the custom lobby")
	}
	if !bytes.Contains(p.Tags, []byte("server isn't available right now, so this game runs in ")) { // M27
		t.Error("the class doesn't word lobby.state's region notice")
	}
	if !bytes.Contains(p.Tags, []byte("Server: ")) || !bytes.Contains(p.Tags, []byte("region.state")) ||
		bytes.Contains(p.Tags, []byte("North America")) { // PREF3: the server's names, none of its own
		t.Error("the class doesn't draw the server line from the server's region names")
	}
	if bytes.Contains(p.Tags, []byte("~#")) {
		t.Error("the class still writes into the chat")
	}
	// the map's own rules in the rules panel (RulesPanel, the same ABC): the summary's line, the greyed Rated
	// WINLOBBY: a category the server fixes (the win condition on a map with its own) is greyed whole
	for _, want := range []string{"mapText", "mapUnrated", "mapReason", "Map: ", "This map: ", "fixedNote"} {
		if !bytes.Contains(p.Tags, []byte(want)) {
			t.Errorf("the rules panel lacks %q (the map's own rules)", want)
		}
	}
	// the new players (NewPlayers, NewBoard, Sprout in the same ABC): the calls, the client's own popup, the scoreboard,
	// and the child of a row that PowerBoard's number is
	for _, want := range []string{"newPlayers", "lobby.setNewVisible", "lobby.agreeNew", "Show that I'm new", "new-player rule",
		"I agree", "CreateBinaryPopup", "maxis.Hud.Scoreboard", "maxis::MainMenuUI", "dgPower"} {
		if !bytes.Contains(p.Tags, []byte(want)) {
			t.Errorf("the class lacks %q (the new players)", want)
		}
	}
	if !bytes.Contains(PowerBoardTags, []byte("dgPower")) {
		t.Error("PowerBoard's number has not the name NewBoard looks for")
	}
	// the draft's sounds and team chat (DraftSound, compiled into the same ABC): the chat manager reached only from the
	// draft's events, while the lobby shows; never an UnMute of the player's shaper-select music
	for _, want := range []string{"Play_Music_Shaper_Select", "Stop_Music_Shaper_Select", "Global.OnInteractEvent",
		"SwitchToChannel", "maxis.chat.manager.ChatManager"} {
		if !bytes.Contains(p.Tags, []byte(want)) {
			t.Errorf("the class lacks %q (the draft's sounds and team chat)", want)
		}
	}
	// the music's speaker button is gone (the user's word of 2026-11-11): no switch, no call for it
	for _, gone := range []string{"draft.music", "musicOff"} {
		if bytes.Contains(p.Tags, []byte(gone)) {
			t.Errorf("the class still has %q (the removed music switch)", gone)
		}
	}
	if bytes.Contains(p.Tags, []byte("UnMute_")) {
		t.Error("the class unmutes the shaper-select music")
	}
	// the chat only for the automatic team channel during the draft (the user's decision of 2026-11-11): the custom
	// lobby window's SwitchToChannel, nothing that sends, writes, reads or joins
	if bytes.Count(p.Tags, []byte("customGameChatWindow")) != 1 || bytes.Count(p.Tags, []byte("SwitchToChannel")) != 1 {
		t.Error("the class reaches the chat other than by the one channel switch")
	}
	for _, bad := range []string{"SendMessage", "SendChat", "AppendMessage", "m_chatText", "htmlText", "JoinRoom",
		"GetChatChannel", "OnChatMemberMessage", "m_currChannel", "MaxisChat"} {
		if bytes.Contains(p.Tags, []byte(bad)) {
			t.Errorf("the class uses the chat's %s", bad)
		}
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2001, "LobbyReady"}) || p.Class != "LobbyReady" || p.CharID != 2001 {
		t.Errorf("SymbolClass %+v, %v: want 2001 -> LobbyReady", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2001, 2001), []byte{0})) || p.Depth != 2001 {
		t.Errorf("PlaceObject3 %x: not character 2001 at depth 2001 without a name", d)
	}
}

func TestLeaderboardTags(t *testing.T) {
	// DefineSprite 2002, DoABC "leaderboardrating", SymbolClass 2002 -> LeaderboardRating, PlaceObject3 at depth 2002
	p := Collection.More[1]
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("leaderboard_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00leaderboardrating\x00")) {
		t.Errorf("DoABC %x…: not lazy and named leaderboardrating", d[:16])
	}
	if !bytes.Contains(p.Tags, []byte("<dgr r='")) || !bytes.Contains(p.Tags, []byte("^FE_Leaderboard!0x5e70d001")) {
		t.Error("the class doesn't read the server's tag or name the column's locale line")
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2002, "LeaderboardRating"}) || p.Class != "LeaderboardRating" ||
		p.CharID != 2002 {
		t.Errorf("SymbolClass %+v, %v: want 2002 -> LeaderboardRating", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2002, 2002), []byte{0})) || p.Depth != 2002 {
		t.Errorf("PlaceObject3 %x: not character 2002 at depth 2002 without a name", d)
	}
}

func TestProfileTags(t *testing.T) {
	// DefineSprite 2003, DoABC "profilemodes", SymbolClass 2003 -> ProfileModes, PlaceObject3 at depth 2003
	p := Collection.More[2]
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("profile_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00profilemodes\x00")) {
		t.Errorf("DoABC %x…: not lazy and named profilemodes", d[:16])
	}
	// the channel's call and event, the screen's component, its native and the game's tab (GameTabs, shared with the
	// Leaderboard's class)
	// and the Statistics panel's box of boxes, whose new boxes get their place as reveal place (PROFILE2c)
	for _, s := range []string{"profile.select", "profile.state", "playerProfile", "search", "Tab000", "Standard",
		"All Modes", "myStatsRoot", "layoutElementAdded", "contentAppearanceIndex",
		// the Career panel's list of every shaper (PROFILE4): the chart it hides, its data, the sort tabs, the scroll bar
		"gameStatsChartView", "chartContent", "iconContent", "shaperStatusList", "ChartBars", "Most played",
		"Win rate", "MSCScrollBar003", "img://"} {
		if !bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class lacks %q", s)
		}
	}
	// the tab's label is "Standard" alone (the user's word, PROFILE2c)
	if bytes.Contains(p.Tags, []byte("and PvP")) {
		t.Errorf("the class still names the tab \"Standard (and PvP)\"")
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2003, "ProfileModes"}) || p.Class != "ProfileModes" || p.CharID != 2003 {
		t.Errorf("SymbolClass %+v, %v: want 2003 -> ProfileModes", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2003, 2003), []byte{0})) || p.Depth != 2003 {
		t.Errorf("PlaceObject3 %x: not character 2003 at depth 2003 without a name", d)
	}
}

func TestRoleVimTags(t *testing.T) {
	// DefineSprite 2004, DoABC "rolevimtip", SymbolClass 2004 -> RoleVimTip, PlaceObject3 at depth 2004
	p := Collection.More[3]
	if p.Class != "RoleVimTip" || p.CharID != 2004 || p.Depth != 2004 || !bytes.Equal(p.Tags, RoleVimTags) {
		t.Fatalf("the fifth Part: %s %d/%d", p.Class, p.CharID, p.Depth)
	}
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("roletip_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00rolevimtip\x00")) {
		t.Errorf("DoABC %x…: not lazy and named rolevimtip", d[:16])
	}
	// the script it asks for, the game's call, its settings file and the package line, the panel and its role icon,
	// the tooltip's own classes (no addHorizontalRule: the rule belongs to the last part line, no line of its own)
	for _, s := range []string{"modifier_DG_RoleVim", "dgrolevim", "Global.GetAbilityDescription", "Collection/dgrolevim.json",
		"dawngate-rolevim\t1", "package", "maxis.Hud.ShaperPanel", "mcRole", "mRollOverType", "Tooltip", "applyData",
		"maxis.ToolTipData", "maxis.LineFormatData", "REMOVED_FROM_STAGE",
		// the game's placement and slide-in: the tooltip placed again for its new size (ROLETIP6)
		"PositionToolTip", "mTooltipAlign", "com.greensock.TweenLite", "killTweensOf"} {
		if !bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class lacks %q", s)
		}
	}
	// no socket, no UI channel, no chat: nothing in a match that could take the client down
	for _, s := range []string{"Socket", "ServerChannel", "Channel/dgchannel.json", "ChatManager", "XMLSocket"} {
		if bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class holds %q", s)
		}
	}
	// its English fallbacks are the HUD lines the locale step adds
	for id := uint32(0x5E70C102); id <= 0x5E70C10E; id++ {
		line, ok := localepatch.HUDLines[id]
		key := fmt.Sprintf("^HUD!0x%08x", id)
		if !ok || !bytes.Contains(p.Tags, []byte(key)) || !bytes.Contains(p.Tags, []byte(line)) {
			t.Errorf("%s: the line %q (in the locale step: %v) not in the class with its key", key, line, ok)
		}
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2004, "RoleVimTip"}) {
		t.Errorf("SymbolClass %+v, %v: want 2004 -> RoleVimTip", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2004, 2004), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character 2004 at depth 2004 without a name", d)
	}
}

func TestItemSetsTags(t *testing.T) {
	// DefineSprite 2008, DoABC "itemsets", SymbolClass 2008 -> ItemSets, PlaceObject3 at depth 2008
	p := Collection.More[7]
	if p.Class != "ItemSets" || p.CharID != 2008 || p.Depth != 2008 || !bytes.Equal(p.Tags, ItemSetsTags) {
		t.Fatalf("the ninth Part: %s %d/%d", p.Class, p.CharID, p.Depth)
	}
	abc := partABC(t, p, "itemsets")
	// the calls, and how it knows a match: its loading screen, the game's own answer, the match HUD
	for _, s := range []string{"itemsets.get", "itemsets.recommended",
		"itemsets.state", "itemsets.done", "LoadingScreen", "Global.IsLocalUserPlayingGame", "ShaperPanel",
		"MaxisChat.GetLocalUser", "Channel/dgchannel.json"} {
		if !bytes.Contains(abc, []byte(s)) {
			t.Errorf("the class lacks %q", s)
		}
	}
}

// partABC is one class file of a movie: the four tags of its part, checked (DefineSprite, DoABC lazy and named name,
// SymbolClass, PlaceObject3 at its depth without a name), and the DoABC tag's content.
func partABC(t *testing.T, p Part, name string) []byte {
	t.Helper()
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("%s: %d tags, %v", p.Class, len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("%s, tag %d: code %d, want %d", p.Class, i, tags[i].code, code)
		}
	}
	abc := p.Tags[tags[1].start:tags[1].end]
	if !bytes.HasPrefix(abc, []byte("\x01\x00\x00\x00"+name+"\x00")) {
		t.Errorf("%s: DoABC %x…: not lazy and named %s", p.Class, abc[:16], name)
	}
	if ps, err := pairs(p.Tags, tags[2].start, tags[2].end); err != nil || len(ps) != 1 || ps[0] != (pair{p.CharID, p.Class}) {
		t.Errorf("SymbolClass %+v, %v: want %d -> %s", ps, err, p.CharID, p.Class)
	}
	if d := p.Tags[tags[3].start:tags[3].end]; !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(p.Depth, p.CharID), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character %d at depth %d without a name", d, p.CharID, p.Depth)
	}
	return abc
}

func TestPowerBoardTags(t *testing.T) {
	// DefineSprite 2007, DoABC "powerboard", SymbolClass 2007 -> PowerBoard, PlaceObject3 at depth 2007
	p := Collection.More[6]
	if p.Class != "PowerBoard" || p.CharID != 2007 || p.Depth != 2007 || !bytes.Equal(p.Tags, PowerBoardTags) {
		t.Fatalf("the eighth Part: %s %d/%d", p.Class, p.CharID, p.Depth)
	}
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("powerboard_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00powerboard\x00")) {
		t.Errorf("DoABC %x…: not lazy and named powerboard", d[:16])
	}
	// its script (after one of the game's own), the two settings lines, what it changes, the tooltip's text with its key
	for _, s := range []string{roletip.PowerDisplay, "modifier_Item_Legendary_OnTookMagicalDamage_StoreDamage", "dgpower",
		"Global.GetAbilityDescription", "Collection/dgrolevim.json", "dawngate-rolevim\t1", "package", "power",
		"maxis.Hud.Scoreboard", "mcBlue", "mcRed", "mcName", "mcKills", "REMOVED_FROM_STAGE", "^HUD!0x5e70c110",
		localepatch.HUDLines[0x5E70C110]} {
		if !bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class lacks %q", s)
		}
	}
	// no socket, no UI channel, no chat: nothing in a match that could take the client down
	for _, s := range []string{"Socket", "ServerChannel", "Channel/dgchannel.json", "ChatManager"} {
		if bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class holds %q", s)
		}
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2007, "PowerBoard"}) {
		t.Errorf("SymbolClass %+v, %v: want 2007 -> PowerBoard", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2007, 2007), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character 2007 at depth 2007 without a name", d)
	}
}

func TestWelcomeTipTags(t *testing.T) {
	// DefineSprite 2006, DoABC "welcometip", SymbolClass 2006 -> WelcomeTip, PlaceObject3 at depth 2006
	p := Collection.More[5]
	if p.Class != "WelcomeTip" || p.CharID != 2006 || p.Depth != 2006 || !bytes.Equal(p.Tags, WelcomeTipTags) {
		t.Fatalf("the seventh Part: %s %d/%d", p.Class, p.CharID, p.Depth)
	}
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("welcometip_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00welcometip\x00")) {
		t.Errorf("DoABC %x…: not lazy and named welcometip", d[:16])
	}
	// the one call it makes (the tip entry's own click call), what it looks for, its settings and the marker the play
	// screen's class writes
	for _, s := range []string{"GameTips.OnTipSelected", "maxis.Hud::GameTips", "TipStackEntry", "mcTipScreen",
		"mcSelectButton", "popups", "Collection/dgwelcometip.json", "dawngate-welcometip", "dgWelcomeTip"} {
		if !bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class lacks %q", s)
		}
	}
	// no socket, no UI channel, no chat; no listener on a game object (its only listeners are its own frame's and its
	// settings loader's), no other call into the tips (it never pages, closes or removes one) and no synthetic click
	for _, s := range []string{"Socket", "ServerChannel", "Channel/dgchannel.json", "ChatManager", "XMLSocket",
		"OnNextCloseSelected", "OnPrevSelected", "OnTipStackClosed", "OnTipScreenClosed", "dispatchEvent",
		"MouseEvent", "ButtonEvent", "REMOVED_FROM_STAGE"} {
		if bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class holds %q", s)
		}
	}
	if n := bytes.Count(p.Tags, []byte("addEventListener")); n != 1 {
		t.Errorf("addEventListener is named %d times in the class's constants, want once", n)
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2006, "WelcomeTip"}) {
		t.Errorf("SymbolClass %+v, %v: want 2006 -> WelcomeTip", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2006, 2006), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character 2006 at depth 2006 without a name", d)
	}
	if got := string(WelcomeTipSettings()); got != "dawngate-welcometip\t1\non\t1\nend\n" {
		t.Errorf("the settings %q", got)
	}
	// the play screen's class names the same marker
	if !bytes.Contains(MatchType.Tags, []byte("dgWelcomeTip")) {
		t.Errorf("the play screen's class doesn't name the opener's marker")
	}
}

func TestHudScaleTags(t *testing.T) {
	// DefineSprite 2005, DoABC "hudscale", SymbolClass 2005 -> HudScale, PlaceObject3 at depth 2005
	p := Collection.More[4]
	if p.Class != "HudScale" || p.CharID != 2005 || p.Depth != 2005 || !bytes.Equal(p.Tags, HudScaleTags) {
		t.Fatalf("the sixth Part: %s %d/%d", p.Class, p.CharID, p.Depth)
	}
	tags, err := tagsOf(p.Tags, 0, len(p.Tags))
	if err != nil || len(tags) != 4 || tags[3].end != len(p.Tags) {
		t.Fatalf("hudscale_tags.hex: %d tags, %v", len(tags), err)
	}
	for i, code := range []int{39, 82, 76, 70} {
		if tags[i].code != code {
			t.Errorf("tag %d: code %d, want %d", i, tags[i].code, code)
		}
	}
	if d := p.Tags[tags[1].start:tags[1].end]; !bytes.HasPrefix(d, []byte("\x01\x00\x00\x00hudscale\x00")) {
		t.Errorf("DoABC %x…: not lazy and named hudscale", d[:16])
	}
	// the option it reads, the dialog it watches, its settings, the canvases and the globals it sets, the matrices
	for _, s := range []string{"Options.GetGameSettings", "Options.IsShown", "OptionHudScaleBit0", "OptionHudScaleBit1",
		"OptionHudScaleBit2", "Collection/dghudscale.json", "dawngate-hudscale", "res1920x1080", "saveResolution",
		"currentStageResolution", "hud2", "hud3", "ShaperPanel", "mcRightSide", "dgPauseLine", "transform", "matrix",
		"concatenatedMatrix", "RENDER", "EXIT_FRAME"} {
		if !bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class lacks %q", s)
		}
	}
	// no socket, no UI channel, no chat, and never a part's own layout call (a layout in every frame)
	for _, s := range []string{"Socket", "ServerChannel", "Channel/dgchannel.json", "ChatManager", "XMLSocket",
		"PositionOnScreen", "setSize"} {
		if bytes.Contains(p.Tags, []byte(s)) {
			t.Errorf("the class holds %q", s)
		}
	}
	ps, err := pairs(p.Tags, tags[2].start, tags[2].end)
	if err != nil || len(ps) != 1 || ps[0] != (pair{2005, "HudScale"}) {
		t.Errorf("SymbolClass %+v, %v: want 2005 -> HudScale", ps, err)
	}
	d := p.Tags[tags[3].start:tags[3].end]
	if !bytes.Equal(d, cat([]byte{0x06, 0}, u16s(2005, 2005), []byte{0})) {
		t.Errorf("PlaceObject3 %x: not character 2005 at depth 2005 without a name", d)
	}
	if got := string(HudScaleSettings()); got != "dawngate-hudscale\t1\non\t1\nend\n" {
		t.Errorf("the settings %q", got)
	}
}

// roleVimArchive is zz_RoleVim.snap's SHA-256 (re/scripts/test_picker.py pins the same, ROLEVIM_ARCHIVE_SHA).
const roleVimArchive = "08ba414990e837447e797e3cb44a5f748129e529e2ea0efa1884b9dcd5198380"

func TestRoleVimArchive(t *testing.T) {
	if got := string(RoleVimSettings(true)); got != "dawngate-rolevim\t1\npackage\t1\npower\t1\nend\n" {
		t.Errorf("the settings with the package: %q", got)
	}
	out := RoleVimArchive()
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 1 || a.Entries[0].Name != RoleVimSettingsPath {
		t.Fatalf("zz_RoleVim.snap: %v, %+v", err, a)
	}
	if b, err := a.Read(a.Entries[0]); err != nil || !bytes.Equal(b, RoleVimSettings(true)) {
		t.Errorf("its settings %q, %v", b, err)
	}
	// the game's file depot takes a path's entry from the archive mounted last (alphabetically, without regard to
	// case): the step's archive must sort after the front end's
	if !(strings.ToLower(filepath.Base(RoleVimArchiveRel)) > strings.ToLower(filepath.Base(Collection.Rel))) {
		t.Errorf("%s sorts before %s", RoleVimArchiveRel, Collection.Rel)
	}
	if got := sum(out); got != roleVimArchive {
		t.Errorf("zz_RoleVim.snap: %d bytes, %s; patch_login_movie.py's: %s", len(out), got, roleVimArchive)
	}
}

// The player's own code.snap of build 854 with the item list of its own game data (skipped without the game files).
func TestBuildCollection854(t *testing.T) {
	raw, err := os.ReadFile(testgame.Data(t, "code.snap"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := gamecontent.Build(testgame.Dir(t))
	if err != nil {
		t.Fatal(err)
	}
	sp := Collection
	sp.ItemList = ItemList(c, false)
	if n := bytes.Count(sp.ItemList, []byte("\nitem\t")); n < 100 {
		t.Errorf("the item list holds %d items", n)
	}
	checkGroups(t, sp.ItemList, true)
	out, err := sp.Build(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := snap.Parse(out)
	if err != nil || len(a.Entries) != 6 || a.Entries[0].Name != sp.MoviePath || a.Entries[1].Name != ItemsPath ||
		a.Entries[2].Name != ChannelPath || a.Entries[3].Name != RoleVimSettingsPath ||
		a.Entries[4].Name != HudScaleSettingsPath || a.Entries[5].Name != WelcomeTipSettingsPath {
		t.Fatalf("the archive: %v, %d entries", err, len(a.Entries))
	}
	movie, err := a.Read(a.Entries[0])
	if err != nil {
		t.Fatal(err)
	}
	s, err := scan(inflate(t, movie[8:]))
	if err != nil || !s.names["CollectionItems"] || !s.ids[2000] || !s.depths[2000] || !s.names["LobbyReady"] ||
		!s.ids[2001] || !s.depths[2001] || !s.names["LeaderboardRating"] || !s.ids[2002] || !s.depths[2002] ||
		!s.names["ProfileModes"] || !s.ids[2003] || !s.depths[2003] || !s.names["RoleVimTip"] || !s.ids[2004] ||
		!s.depths[2004] || !s.names["HudScale"] || !s.ids[2005] || !s.depths[2005] || !s.names["WelcomeTip"] ||
		!s.ids[2006] || !s.depths[2006] || !s.names["PowerBoard"] || !s.ids[2007] || !s.depths[2007] ||
		!s.names["ItemSets"] || !s.ids[2008] || !s.depths[2008] {
		t.Errorf("the patched movie: %v", err)
	}
	// for a byte-for-byte comparison with the Python twin: the archive, and beside it the content it was made from
	// (<out>.content.json, what the setup's content step writes), which the twin reads
	if p := os.Getenv("DAWNGATE_COLLECTION_OUT"); p != "" {
		js, err := c.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, out, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p+".content.json", js, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
