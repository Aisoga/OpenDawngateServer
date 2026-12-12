package web

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every web-content path the client requests gets its built-in answer, whatever the DRC version and
// locale, in origin form and as an absolute URL.
func TestBuiltinWebContent(t *testing.T) {
	cases := []struct {
		target, ctype string
		body          []byte
	}{
		{"/battlegrounds_test/live/www/client/1/en-us/dynamic_strings/dynamic_strings.xml", "text/xml", DynamicStrings()},
		{"/battlegrounds_test/live/www/client/1/en-us/dynamic_lore/dynamic_lore.snap", "application/octet-stream", DynamicLoreSnap()},
		{"/battlegrounds_test/live/www/client/1/common/home.html", "text/html", HomePage()},
		{"http://127.0.0.1:18080/battlegrounds_test/live/www/client/7/de-de/dynamic_strings/dynamic_strings.xml?x=1", "text/xml", DynamicStrings()},
		{"/battlegrounds_test/live/www/client/7/common/home.html", "text/html", HomePage()},
		{"/battlegrounds_test/live/www/client/1/common/history.html", "text/html", HistoryPage()},
		{"/battlegrounds_test/live/www/client/1/common/history.html?embed=1&latest=1", "text/html", HistoryPage()},
	}
	for _, c := range cases {
		resp, log := roundTrip(t, &HTTP{}, "GET "+c.target+" HTTP/1.1\r\nhost: 127.0.0.1:18080\r\n"+
			"user-agent: ProtoHttp 1.3/DS 8.18.11.0 (Windows)\r\naccept: */*\r\n\r\n")
		head := fmt.Sprintf("HTTP/1.1 200 OK\r\nContent-Type: %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n", c.ctype, len(c.body))
		if resp != head+string(c.body) {
			t.Errorf("%s: response %q...", c.target, resp[:min(len(resp), 120)])
		}
		if want := fmt.Sprintf("[http] -> 200 OK, %d bytes (built-in)\n", len(c.body)); !strings.Contains(log, want) {
			t.Errorf("%s: log lacks %q:\n%s", c.target, want, log)
		}
	}
	// other paths under the web root stay 404
	if resp, _ := roundTrip(t, &HTTP{}, "GET /battlegrounds_test/live/www/client/1/en-us/other.xml HTTP/1.1\r\n\r\n"); !strings.HasPrefix(resp, "HTTP/1.1 404") {
		t.Errorf("unknown path: %q", resp)
	}
}

// A --www file of the same path wins over the built-in answer.
func TestWWWOverridesWebContent(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "battlegrounds_test", "live", "www", "client", "1", "en-us", "dynamic_strings", "dynamic_strings.xml")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte("<DynamicStrings/>"), 0o644)
	resp, _ := roundTrip(t, &HTTP{WWW: root}, "GET /battlegrounds_test/live/www/client/1/en-us/dynamic_strings/dynamic_strings.xml HTTP/1.1\r\n\r\n")
	if !strings.HasSuffix(resp, "\r\n\r\n<DynamicStrings/>") {
		t.Errorf("response %q", resp)
	}
}

// dgserver --write-www writes every built-in answer where the client asks for it, so the same bytes
// come back from --www.
func TestWriteBuiltins(t *testing.T) {
	root := t.TempDir()
	files, err := WriteBuiltins(root)
	if err != nil || len(files) != len(Builtins) {
		t.Fatalf("WriteBuiltins: %v, %v", files, err)
	}
	h := &HTTP{WWW: root}
	for _, b := range Builtins {
		resp, log := roundTrip(t, h, "GET /"+b.Path+" HTTP/1.1\r\n\r\n")
		if !strings.HasSuffix(resp, "\r\n\r\n"+string(b.Body)) || !strings.Contains(log, " bytes from "+root) {
			t.Errorf("%s: not served from the written file:\n%s", b.Path, log)
		}
		if !strings.HasSuffix("/"+b.Path, b.Suffix) {
			t.Errorf("%s does not end with its suffix %s", b.Path, b.Suffix)
		}
	}
}

// xmlElement is one start element with its depth (root = 1).
type xmlElement struct {
	depth int
	name  string
	attrs map[string]string
	text  string // character data directly inside the element
}

func parseXML(b []byte) ([]xmlElement, error) {
	d := xml.NewDecoder(bytes.NewReader(b))
	var out []xmlElement
	var open []int // indexes into out
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		switch tok := tok.(type) {
		case xml.StartElement:
			e := xmlElement{depth: len(open) + 1, name: tok.Name.Local, attrs: map[string]string{}}
			for _, a := range tok.Attr {
				e.attrs[a.Name.Local] = a.Value
			}
			out = append(out, e)
			open = append(open, len(out)-1)
		case xml.EndElement:
			open = open[:len(open)-1]
		case xml.CharData:
			if len(open) > 0 {
				out[open[len(open)-1]].text += string(tok)
			}
		}
	}
}

// wcstoul with base 0, as the client parses tableId and instanceId (0x00833D40).
func parseID(s string) (uint32, bool) {
	v, err := strconv.ParseUint(strings.TrimSpace(s), 0, 64)
	return uint32(v), err == nil
}

// checkDynamicStrings applies the client's rules (DynamicStrings_OnStartElement 0x00539570): entries
// are DynamicString elements at depth 2 with non-zero tableId and instanceId and one line of text. It
// returns the number of entries and the problems found.
func checkDynamicStrings(b []byte) (int, []string) {
	elems, err := parseXML(b)
	if err != nil {
		return 0, []string{err.Error()}
	}
	n, problems := 0, []string(nil)
	for _, e := range elems {
		if e.depth == 1 && e.name != "DynamicStrings" {
			problems = append(problems, fmt.Sprintf("root %q", e.name))
		}
		if e.depth == 2 && strings.EqualFold(e.name, "DynamicString") {
			table, ok1 := parseID(e.attrs["tableId"])
			inst, ok2 := parseID(e.attrs["instanceId"])
			if !ok1 || !ok2 || table == 0 || inst == 0 {
				problems = append(problems, fmt.Sprintf("entry %v: tableId and instanceId must be non-zero numbers", e.attrs))
			}
			if strings.ContainsAny(e.text, "\r\n") {
				problems = append(problems, fmt.Sprintf("entry %v: text spans lines (the client keeps only the last piece)", e.attrs))
			}
			n++
		}
	}
	return n, problems
}

// checkDynamicLore applies DynamicLore_OnStartElement's rules (0x0053D1C0): DynamicLore > Votes > Vote,
// every Vote with five non-empty attributes.
func checkDynamicLore(b []byte) (int, []string) {
	elems, err := parseXML(b)
	if err != nil {
		return 0, []string{err.Error()}
	}
	n, problems := 0, []string(nil)
	path := map[int]string{}
	for _, e := range elems {
		path[e.depth] = strings.ToLower(e.name)
		if e.depth == 1 && path[1] != "dynamiclore" {
			problems = append(problems, fmt.Sprintf("root %q", e.name))
		}
		if e.depth == 3 && path[2] == "votes" && path[3] == "vote" {
			for _, a := range []string{"name", "cardtexta", "cardtextb", "cardimga", "cardimgb"} {
				if e.attrs[a] == "" {
					problems = append(problems, fmt.Sprintf("vote %v lacks %s (\"incomplete dynamic lore vote entry\")", e.attrs, a))
				}
			}
			n++
		}
	}
	return n, problems
}

func TestDynamicStringsXML(t *testing.T) {
	if n, problems := checkDynamicStrings(DynamicStrings()); n != 0 || problems != nil {
		t.Errorf("%d entries (ours has none), problems %v", n, problems)
	}
	// the checker itself: a valid entry passes, broken ones fail
	ok := `<DynamicStrings><DynamicString tableId="0x41bbc437" instanceId="16">Hello</DynamicString></DynamicStrings>`
	if n, problems := checkDynamicStrings([]byte(ok)); n != 1 || problems != nil {
		t.Errorf("valid entry: %d, %v", n, problems)
	}
	for _, bad := range []string{
		`<DynamicStrings><DynamicString tableId="0" instanceId="16">x</DynamicString></DynamicStrings>`,
		`<DynamicStrings><DynamicString tableId="0x1" instanceId="16">a` + "\n" + `b</DynamicString></DynamicStrings>`,
		`<DynamicStrings><DynamicString>`,
	} {
		if _, problems := checkDynamicStrings([]byte(bad)); problems == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if !bytes.HasPrefix(DynamicStrings(), []byte(`<?xml version="1.0" encoding="utf-8"?>`)) {
		t.Error("no XML declaration")
	}
}

func TestDynamicLoreXML(t *testing.T) {
	if n, problems := checkDynamicLore(DynamicLoreXML()); n != 0 || problems != nil {
		t.Errorf("%d votes (ours has none), problems %v", n, problems)
	}
	if _, problems := checkDynamicLore([]byte(`<DynamicLore><Votes><Vote name="a" cardtexta="b"/></Votes></DynamicLore>`)); problems == nil {
		t.Error("an incomplete vote passed")
	}
	full := `<DynamicLore><Votes><Vote name="v" cardtexta="a" cardtextb="b" cardimga="c" cardimgb="d"/></Votes></DynamicLore>`
	if n, problems := checkDynamicLore([]byte(full)); n != 1 || problems != nil {
		t.Errorf("complete vote: %d, %v", n, problems)
	}
}

// The home page defines the hooks the client calls, uses only the native Client object, polls the relative
// home.json, loads nothing from another host (only the client's own game:// pictures) and keeps to what the
// client's web view runs (no bind, no flexbox, no unprefixed gradients).
func TestHomePage(t *testing.T) {
	page := string(HomePage())
	for _, want := range []string{
		"function onLivingLoreVoteUpdate()", "function onRegionKillswitchEuUpdate()", "function onWebVersionUpdate()",
		`clientCall("requestMainMenuContent", content)`, "<!DOCTYPE html>", `"home.json?n="`, "JSON.parse(",
		"show(playContent)", "playContent = 5", "playContent = 9", "return show(12);", "return show(10);",
		"return show(11);", "return show(0);", "return show(2);", "not run by Waystone Games or Electronic Arts",
		// MHIST3: the match history in the same view, a stored result's match by its id (0: no link)
		`location.href = "history.html" + where;`, `openHistory("#match=" + id)`, "r.matchId > 0", `return openHistory('');">Recent games</a>`,
		// MAPRULES5: a map's own victory with its score (home.json's kills)
		`" won the kill race" + score`, `" won on time" + score`, `" won in sudden death"`,
		// WINBIND-B: the Binding race's score (home.json's bindings)
		`" won the Binding race" + bind`, `" won on time with more Bindings" + bind`,
		// HOMEUI: the link boxes; a server may only name an invite of Discord's own
		`d.server.discord == null`, homeInvite, homeOpenLink,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("home.html lacks %q", want)
		}
	}
	// The two addresses the page knows, each only as the constant that openLink checks; everything else goes by the
	// rules (no address at all). Nothing navigates the view but history.html, and only openLink leaves the game.
	rest := page
	for _, a := range []string{`var GITHUB = "https://github.com/Aisoga/OpenDawngateServer";`, `var DISCORD = "https://discord.gg/Yhptg3QJUH";`} {
		if strings.Count(rest, a) != 1 {
			t.Errorf("home.html: %q must be there once", a)
		}
		rest = strings.Replace(rest, a, "", 1)
	}
	for what, n := range map[string]int{"openExternalBrowser\"": 1, "location": 1, "location.href = \"history.html\"": 1, "href=": 0, "window.open": 0, "<iframe": 0, "<form": 0,
		".title = ": 0, " title=": 0} { // no tooltip on the link boxes (the user, 2026-12-11)
		if got := strings.Count(page, what); got != n {
			t.Errorf("home.html: %q %d times, want %d", what, got, n)
		}
	}
	checkPageRules(t, "home.html", rest)
}

// The home page's way out of the game (HOMEUI): Client.openExternalBrowser, which hands the address to ShellExecute,
// gets the project's page or a Discord invite, whatever home.json says.
const (
	homeInvite   = `var INVITE = /^https:\/\/(discord\.gg|discord\.com\/invite)\/[A-Za-z0-9-]{2,32}$/;`
	homeOpenLink = `if (url === GITHUB || INVITE.test(url)) { clientCall("openExternalBrowser", url); }`
)

// checkPageRules are the rules of every page the client's web view shows: self-contained (no other host, no
// served fonts or style sheets; url() only the client's game:// pictures), ES5 without bind, no flexbox or unprefixed
// gradients, server text never as HTML, ASCII with LF.
//
// The one url() a page may build from data is the history page's item icon: the path itemicons/<icon>.png from
// game.json's icon, set only after the page checked that it is a plain file name under itemicons/ of its own origin.
const (
	sameOriginIcon      = `" + path + "`
	sameOriginIconGuard = `var ICON_PATH = /^itemicons\/[A-Za-z0-9_]+\.png$/;`
	sameOriginIconCheck = `if (path && ICON_PATH.test(path)) {`
)

func checkPageRules(t *testing.T, name, page string) {
	t.Helper()
	for _, bad := range []string{"http://", "https://", "src=", "<link", "@import", "@font-face", ".bind(",
		"display: flex", "display:flex", "linear-gradient(to ", "innerHTML", "const ", "let ", "=>"} {
		if strings.Contains(page, bad) {
			t.Errorf("%s contains %q (self-contained, ES5, text never as HTML)", name, bad)
		}
	}
	for _, m := range regexp.MustCompile(`url\(([^)]*)\)`).FindAllStringSubmatch(page, -1) {
		switch {
		case strings.HasPrefix(m[1], "game://UI/XHTML/labs/images/"):
		case m[1] == sameOriginIcon && strings.Contains(page, sameOriginIconGuard) && strings.Contains(page, sameOriginIconCheck):
			// the item icons: a path from game.json, used only when it is a plain itemicons/ file
		default:
			t.Errorf("%s: url(%s): only the client's own game:// pictures and checked same-origin icons", name, m[1])
		}
	}
	for i, c := range page {
		if c > 0x7E || (c < 0x20 && c != '\n') {
			t.Fatalf("%s: character %U at %d (keep it ASCII, LF)", name, c, i)
		}
	}
}

// historyCatalogue is every key of the stats catalogue (the match host's seat lines, gms/core/stats) that the history
// page must label; a package that adds a key adds it here and its label in the page's LABELS. The per-kind crowd
// control keys (ccCaused<Kind>Ms, ccEndured<Kind>Ms) are labelled by CC_KINDS.
var historyCatalogue = []string{"kills", "deaths", "assists", "creeps", "gold", "level",
	"damageDealt", "damageDealtPhysical", "damageDealtMagical", "damageDealtTrue", "damageOverload", "largestHit", "overkill",
	"damageToShapers", "damageToMinions", "damageToJungle", "damageToObjectives", "damageToStructures", "damageToGuardian",
	"damageToWells", "damageToWorkers", "damageToPets",
	"damageTaken", "damageTakenPhysical", "damageTakenMagical", "damageTakenTrue", "damageTakenFromShapers",
	"damageTakenFromNpcs", "damageAbsorbed", "shieldingDone",
	"killsShapers", "killsMinions", "killsJungle", "killsObjectives", "killsStructures", "killsGuardian", "killsWells",
	"killsWorkers", "killsPets", "timeDeadMs", "wellsCaptured",
	"goldTotal", "goldFromTower", "goldFromPlayerKill", "goldFromAssist", "goldFromMinion", "goldFromJungle",
	"goldFromObjective", "goldFromWorkers", "goldFromWellPassive", "goldFromWellBounty", "goldStart", "goldPassive",
	"goldCheat", "goldUnknown", "goldRole", "xpTotal", "xpFromTower", "xpFromPlayerKill", "xpFromAssist", "xpFromMinion",
	"xpFromJungle", "xpFromObjective", "xpFromWorkers", "xpPassive", "xpRole", "xpCheat", "xpUnknown",
	"goldRoleGladiatorLastHit", "goldRoleGladiatorStored", "goldRoleTacticianProximity", "goldRoleTacticianHarass",
	"goldRolePredatorKill", "goldRolePredatorAssist", "goldRolePredatorWorkers", "xpRolePredator", "goldRoleHunterProc",
	"damageRoleHunterBonus", "healRoleHunter", "goldRoleOther", "healingDone", "healingSelf", "healingAllies", "healingOther",
	"healingReceived", "lifeDrain", "overheal", "ccCausedMs", "ccEnduredMs", "wardsPlaced"}

// historyFinishKeys is every playerFinish.stats key the host sends (gms/engine/death.cpp LogPlayerFinish), which
// dgserver stores with the seat's stats (blaze/matchhistory.go mergeStats). historyHidden is the part of them the
// page shows otherwise or that means nothing to a player (MHIST3b): its HIDDEN; the rest needs a label. The seat's
// purchasesDropped (the purchases past the stored 150) is hidden too: the Items tab shows it as a note.
// historyDropped are keys the host sent once and no longer does (WARDSTAT: a ward can't be hit or killed in build
// 854, so they were always 0); an older stored match may still hold them, so the page keeps them in HIDDEN.
var (
	historyFinishKeys = []string{"won", "team", "kills", "deaths", "assists", "creeps", "gold", "level", "bestStreak",
		"doubleKills", "tripleKills", "tetraKills", "omniKills", "durationMs", "noun", "role"}
	historyHidden  = []string{"won", "team", "durationMs", "noun", "role", "purchasesDropped"}
	historyDropped = []string{"damageToWards", "killsWards", "wardsDestroyed"}
)

// The history page (MHIST3): the page rules, the data it reads beside it with the player as me=, its views and
// tabs, the AAR's embed and latest modes, the links back, the "not recorded" state, and a label for every catalogue key.
func TestHistoryPage(t *testing.T) {
	page := string(HistoryPage())
	checkPageRules(t, "history.html", page)
	for _, want := range []string{
		// ICONLOAD: an icon that failed is asked again, a bounded number of times
		"img.onerror = function () { picAnswered(e, false); };", "e.tries >= PIC_TRIES", "loadPic(pic, path);",
		"<!DOCTYPE html>", `"games.json?player="`, `"game.json?id="`, `"&me=" + encodeURIComponent(ME)`,
		`clientCall("getLocalPlayerName")`, "JSON.parse(", `param("embed") == "1"`, `param("latest") == "1"`,
		`location.hash = "match=" + id`, `/match=(\d+)/`, "nextBefore", "LOAD MORE", `location.href = "home.html"`,
		"&lt; Recent games", "Not recorded for this match.", "body.embed",
		`name: "Overview"`, `name: "Damage"`, `name: "Healing"`, `name: "Vim & XP"`, `name: "Crowd control"`,
		`name: "Vision & objectives"`, `name: "Timeline"`, "My games", "All games", `"Wins"`, `"Losses"`,
		"function onLivingLoreVoteUpdate()", "d.watched > id", `"Watched match"`,
		"not run by Waystone Games or Electronic Arts",
		// PROFILE1: the mode tabs in the user's order, All Modes the default, filtered by the server (type=); the
		// review's latest match also an Unrated one; RECENTGAMES: the lists' too, also from a v0.26 server, marked
		`[["practice", "Practice"], ["standard", "Standard"], ["draft", "Draft"], ["custom", "Custom"],
                   ["all", "All Modes"]]`, `type: "all"`, `"&type=" + L.type`, `<div id="modeTabs"></div>`,
		`"&n=1&unrated=1"`, `"&unrated=1";`, `if (m.unrated || m.mapUnrated) { line.appendChild(make("span", "tag", "unrated")); }`,
		"unratedBadge(m, head.firstChild)", "unratedBadge(m, line)",
		// MAPRULES5: a map's own victory in words with its score, the map's rules as a badge on the row and the match
		`t + " the kill race " + killScore(m)`, `t + " in sudden death"`, `if (m.mapRules) { line.appendChild(make("span", "tag", m.mapRules)); }`,
		"mapBadge(m, cell(tr,", "mapBadge(m, line)",
		// WINBIND-B: the Binding race's score (the head's bindings)
		`t + " the Binding race" + (b ? " " + b : "")`, `t + " on time with more Bindings " + b`, `"the Binding race"`,
		// ECON9: the player's own earnings in the match head (only the non-zero parts, only from the own seat's
		// earned), and the bounded re-read of a held game's while the answer says earnings and the seat has none
		`return me && me.earned ? me.earned : null;`,
		`if (e && e.waypoints > 0) { parts.push("+" + num(e.waypoints) + " Waypoints"); }`,
		`if (e && e.destiny > 0) { parts.push("+" + num(e.destiny) + " Destiny"); }`, `return parts.join(SEP);`,
		`!d.earnings || !mySeat(d.match) || earnedOf(d.match) || M.earnTries >= EARN_TRIES`,
		`d.serverTime - d.match.ended + (now() - M.gotAt) / 1000 > EARN_WINDOW_SEC`, `setTimeout(function () {`,
		`var EARN_WAIT_MS = 5000;`, `var EARN_TRIES = 24;`, `waitForEarned(id);`, `span.id = "matchEarned";`,
		`title.className = "head " + o.cls;
    renderEarned();`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("history.html lacks %q", want)
		}
	}
	labels := page[strings.Index(page, "var LABELS = {"):]
	labels = labels[:strings.Index(labels, "};")]
	for _, key := range historyCatalogue {
		if !regexp.MustCompile(`\b` + key + `: "`).MatchString(labels) {
			t.Errorf("history.html: no label for the catalogue key %s", key)
		}
	}
	// MHIST3b: every key a seat can carry is labelled or deliberately hidden, never both, so nothing the host
	// sends lands under Other stats as a raw name.
	hidden := page[strings.Index(page, "var HIDDEN = {"):]
	hidden = hidden[:strings.Index(hidden, "};")]
	labelled := func(key string) bool { return regexp.MustCompile(`\b` + key + `: "`).MatchString(labels) }
	isHidden := func(key string) bool { return regexp.MustCompile(`\b` + key + `: 1\b`).MatchString(hidden) }
	for _, key := range append(append([]string{}, historyHidden...), historyDropped...) {
		if !isHidden(key) {
			t.Errorf("history.html: the bookkeeping or dropped key %s isn't in HIDDEN", key)
		}
	}
	for _, key := range append(append(append([]string{}, historyCatalogue...), historyFinishKeys...), historyDropped...) {
		if labelled(key) == isHidden(key) {
			t.Errorf("history.html: the key %s is labelled %v and hidden %v (want exactly one)", key, labelled(key), isHidden(key))
		}
	}
	// The host's literal keys (gms: m.stats["..."]) are all known here; skipped where gms/ isn't beside server/.
	if files, _ := filepath.Glob(filepath.Join("..", "..", "..", "gms", "*", "*", "*.cpp")); len(files) > 0 {
		more, _ := filepath.Glob(filepath.Join("..", "..", "..", "gms", "*", "*.cpp"))
		re := regexp.MustCompile(`stats\["([A-Za-z0-9]+)"\]`)
		for _, f := range append(files, more...) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range re.FindAllStringSubmatch(string(b), -1) {
				if !labelled(m[1]) && !isHidden(m[1]) {
					t.Errorf("history.html: %s writes the stat %s, which is neither labelled nor hidden", f, m[1])
				}
			}
		}
	}
	for _, want := range []string{`id="bottomHome" onclick="return goHome();"`, `id="bottomBack" onclick="return showList();"`,
		"function bottomNav(inMatch)", `title: "Kill streaks"`} {
		if !strings.Contains(page, want) {
			t.Errorf("history.html lacks %q", want)
		}
	}
	// MITEMS3: the items column (slots 0-5, then the spells 6-8) and the Items tab; the icon's url() only right after
	// its path check, once; purchasesDropped is the tab's note, never a row
	for _, want := range []string{`{ id: "items", name: "Items", narrow: true }`, `hr.appendChild(make("th", "lab", "ITEMS"))`,
		"var SLOTS = 11, ITEM_SLOTS = 6, SPELL_SLOTS = 3;", "for (var i = 0; i < ITEM_SLOTS + SPELL_SLOTS; i++) {",
		`var path = it.icon ? "itemicons/" + it.icon + ".png" : "";`, `box.appendChild(document.createTextNode((name || "?").charAt(0)));`,
		`var BUY_KINDS = { buy: "", sell: "Sold", undo: "Undone (refunded)" };`, `"Purchase order"`, `"At the end of the match"`,
		"list(pick.purchases)", "list(s.items)", `} else if (tab.id == "items") {`, "#tabs a.narrow", "body.embed #tabs a.narrow",
		"purchasesDropped: 1,"} {
		if !strings.Contains(page, want) {
			t.Errorf("history.html lacks %q", want)
		}
	}
	// MITEMS4: the item tooltip by mouse events from game.json's itemInfo, in one box placed inside the view, on the
	// Overview's boxes, the tiles and the purchase rows; no title attribute on an item (the timeline's bars keep theirs)
	for _, want := range []string{`<div id="itemTip"></div>`, "M.data.match, all = m && m.itemInfo", "node.onmouseover = function ()",
		"node.onmouseout = function (e)", "e.relatedTarget || e.toElement", "node.onmousemove = function ()",
		"document.onmousemove = onDocMove;", "anchor.getBoundingClientRect()",
		"de.clientWidth || window.innerWidth", "if (y < 4) { y = r.bottom + gap; }", "tipOn(box, slots[i], box);",
		"tipOn(tile, slots[k], tbox);", "tipOn(tr, x, rbox, tr);", `{ unique: "Unique Passive", stackable: "Stackable Passive" }`,
		`act.kind == "unique" ? "UNIQUE ACTIVE" : "ACTIVE"`, `"Cooldown: " + seconds(act.cooldown)`, `make("span", "tc", "Cost: ")`,
		`{ Basic: "#33cc00", Advanced: "#0066ff", Legendary: "#9932ff" }`, `var TIP_COLOR = /^#[0-9A-Fa-f]{6}$/;`,
		`String(p.t == null ? "" : p.t).split("\n")`, "window.onscroll = hideTip;", "background: rgba(0, 0, 0, .86); border: 1px solid #484848;"} {
		if !strings.Contains(page, want) {
			t.Errorf("history.html lacks %q", want)
		}
	}
	if titles := regexp.MustCompile(`\.title = `).FindAllStringIndex(page, -1); len(titles) != 1 || !strings.HasPrefix(page[titles[0][0]-1:], "b.title = clock(") {
		t.Errorf("history.html: a title attribute besides the timeline bar's (%d)", len(titles))
	}
	// the one url() from data is showPic's, which only the icon loader calls: with a path it was given right after the
	// check, or that path with a retry's number (ICONLOAD)
	check, use := strings.Index(page, sameOriginIconCheck), strings.Index(page, "loadPic(pic, path);")
	if strings.Count(page, "url(\" + ") != 1 || strings.Count(page, "loadPic(") != 2 || check < 0 || use < check || use-check > 120 {
		t.Errorf("history.html: the icon's path must go to loadPic once, right after its check (check %d, loadPic %d)", check, use)
	}
	for want, n := range map[string]int{"showPic(": 3, "showPic(pic, e.at);": 1, "showPic(e.pics[i], e.at);": 1, ".at = ": 1,
		`round[i].at = round[i].path + "?try=" + round[i].tries;`: 1, ".src = ": 1, "img.src = e.at;": 1, "at: path,": 1} {
		if strings.Count(page, want) != n {
			t.Errorf("history.html: %q %d times, want %d (an icon's URL only from its checked path)", want, strings.Count(page, want), n)
		}
	}
	for _, kind := range []string{"Stun", "Root", "Slow", "Fear", "Silence", "Knockback", "Pin", "Suppression"} {
		if !strings.Contains(page, kind+": \"") {
			t.Errorf("history.html: no label for the crowd-control kind %s", kind)
		}
	}
}
