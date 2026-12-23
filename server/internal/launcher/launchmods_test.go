package launcher

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/skindist"
)

// TestModRowsListTitle (LAUNCHMODS R1): before a mod is downloaded its row shows the server's list's title and first
// description line (not its id), cleaned and capped as server text; a list without a line shows none; once the mod is
// in the mods folder, its mod.json's title and lines win.
func TestModRowsListTitle(t *testing.T) {
	exe := t.TempDir()
	dir := ModsDir(exe)
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	v := strings.Repeat("ab", 32)
	text := moddist.FormatManifest([]moddist.Entry{
		{ID: "quiet_hour", Size: 2048, Version: v, Title: "The Quiet Hour", Line: "A story the game never told."},
		{ID: "tm_bare", Size: 10, Version: v, Title: "Bare"},
		{ID: "tm_long", Size: 10, Version: v, Title: strings.Repeat("T", 24), Line: strings.Repeat("l", 200)}})
	list, err := moddist.ParseManifest(text)
	if err != nil {
		t.Fatal(err)
	}
	rows := buildMods(false, list, dir, copyDir, DefaultContentChoice(), nil)
	if len(rows) != 3 {
		t.Fatalf("rows %+v", rows)
	}
	if r := rows[0]; r.Name != "quiet_hour" || r.Title != "The Quiet Hour" || r.State != itemDownload ||
		strings.Join(r.Lines, "|") != "A story the game never told." || r.About != "" || r.Why != "" {
		t.Errorf("before the download: %+v", r)
	}
	if r := rows[1]; r.Title != "Bare" || len(r.Lines) != 0 {
		t.Errorf("no line: %+v", r)
	}
	if r := rows[2]; r.Title != strings.Repeat("T", 24) || len(r.Lines) != 1 || r.Lines[0] != strings.Repeat("l", 200) {
		t.Errorf("at the limits: %+v", r)
	}
	// server text is cleaned and capped on the row whatever the entry holds (the list's parser refuses such texts)
	rows = buildMods(false, []moddist.Entry{{ID: "tm_x", Version: v, Title: "Bad\x07title" + strings.Repeat("t", 80),
		Line: "line\x1b[31m" + strings.Repeat("l", 300)}}, dir, copyDir, DefaultContentChoice(), nil)
	if r := rows[0]; !strings.HasPrefix(r.Title, "Bad?title") || len([]rune(r.Title)) != itemTitleMax ||
		!strings.HasPrefix(r.Lines[0], "line?[31m") || len([]rune(r.Lines[0])) != modLineMax {
		t.Errorf("cleaned: %+v", r)
	}
	// an entry without a title (a hand-made list): the id
	rows = buildMods(false, []moddist.Entry{{ID: "tm_y", Version: v}}, dir, copyDir, DefaultContentChoice(), nil)
	if rows[0].Title != "tm_y" {
		t.Errorf("no title: %+v", rows[0])
	}
	// in the folder: mod.json's title and description (tm_rules has none: no line, no generated one)
	copyTree(t, modFixture("tm_rules"), filepath.Join(dir, "tm_rules"))
	rows = buildMods(false, []moddist.Entry{{ID: "tm_rules", Version: v, Title: "Server Title", Line: "Server line"}}, dir,
		copyDir, DefaultContentChoice(), nil)
	if r := rows[0]; r.Title != "Test Rules" || len(r.Lines) != 0 {
		t.Errorf("in the folder: %+v", r)
	}
}

// TestSkinBarsByIdentity (LAUNCHMODS R5): two skins that the page titles alike ("A custom skin": counted, not named)
// each get their own download, under the name of their own row; the page finds a row's bar by kind and name, never by
// title.
func TestSkinBarsByIdentity(t *testing.T) {
	v := strings.Repeat("cd", 32)
	maps, skins, counted := buildContent(contentView{skinsDir: t.TempDir(), copy: t.TempDir(), choice: DefaultContentChoice(),
		skins: []skindist.Entry{{Name: "kindra_a", Size: 10, Version: v}, {Name: "kindra_b", Size: 20, Version: v}}})
	if len(maps) != 0 || len(skins) != 2 || counted != 2 || skins[0].Named || skins[1].Named {
		t.Fatalf("rows %+v", skins)
	}
	e := &contentEngine{servers: map[string]*serverContent{"a": {}}}
	// as play's skin hook reports them: the delivery's key is the skin's name, the dock's title "A custom skin"
	e.progress("skin", "kindra_a", "kindra_a", "A custom skin", 4, 10)
	e.progress("skin", "kindra_b", "kindra_b", "A custom skin", 5, 20)
	e.result("skin", "kindra_a", "kindra_a", true, "")
	dls := e.page(pageServer{Tag: "a", Fixed: true}).Downloads
	if len(dls) != 2 {
		t.Fatalf("downloads %+v", dls)
	}
	bar := map[string]pageDownload{}
	for _, d := range dls {
		if d.Title != "A custom skin" {
			t.Errorf("a counted skin's download is titled %q", d.Title)
		}
		bar[d.Kind+"|"+d.Name] = d
	}
	for _, it := range skins {
		if _, ok := bar[it.Kind+"|"+it.Name]; !ok {
			t.Errorf("row %s has no download of its own: %+v", it.Name, dls)
		}
	}
	if bar["skin|kindra_a"].State != "done" || bar["skin|kindra_b"].State != "downloading" || bar["skin|kindra_b"].Done != 5 {
		t.Errorf("each bar its own: %+v", dls)
	}
	pageKeysByIdentity(t)
}

// pageKeysByIdentity: launcher.js keys a row's bar by kind and name and finds it by a download's kind and name; no bar
// is keyed by a title.
func pageKeysByIdentity(t *testing.T) {
	t.Helper()
	js, err := launcherWeb.ReadFile("launcherweb/launcher.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(js)
	for _, want := range []string{`bars[it.kind + "|" + it.name] =`, `bars[d.kind + "|" + d.name]`, `seen[d.kind + "|" + d.name]`} {
		if !strings.Contains(s, want) {
			t.Errorf("launcher.js lacks %s", want)
		}
	}
	if regexp.MustCompile(`bars\[[^\]]*(title|itemTitle)`).MatchString(s) {
		t.Error("launcher.js keys a bar by a title")
	}
}

// TestModPlayUpdateAndRefusal (LAUNCHMODS R5, R2, R4, R3): a real Play against a real dgserver offering tm_rules and
// tm_ranks. tm_rules is in the mods folder delivered from this server in an older version (its row: Update, titled
// by its mod.json, not its id): Play's download is under the row's name, so its bar is the row's; while it builds
// the download says "building"; it ends installed. tm_ranks's host build is another version than the player's: the
// row's reason is the plain sentence, the versions only in Play's lines. Play's first line names mods.
func TestModPlayUpdateAndRefusal(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.98's ports")
	}
	lockAddresses(t)
	player, m := madeUpCopy(t)
	newSetup := func() *setup.Setup { return &setup.Setup{Out: &bytes.Buffer{}, Manifest: m} }
	g, err := newSetup().ModGame(player)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := newSetup().ModScripts(player)
	if err != nil {
		t.Fatal(err)
	}
	serverMods := t.TempDir()
	var recs []modc.Installed
	for _, id := range []string{"tm_ranks", "tm_rules"} {
		copyTree(t, modFixture(id), filepath.Join(serverMods, id))
		_, mod := modc.Check(filepath.Join(serverMods, id))
		b, _, err := modc.BuildMod(mod, g, gs)
		if err != nil {
			t.Fatal(err)
		}
		rec := b.Record()
		if id == "tm_ranks" {
			rec.Version = strings.Repeat("cd", 32) // the host's build: not what the player's copy gives
		}
		recs = append(recs, rec)
	}
	g.Close()
	gw, pin := serveModsFrom(t, "127.0.9.98", serverMods, recs)

	r := newContentRig(t, gw, pin)
	r.e.md, r.e.sd = nil, nil
	dir := ModsDir(r.exe)
	// tm_rules delivered from this server in an older version (its folder as that version: "kills": 25)
	old := filepath.Join(dir, "tm_rules")
	copyTree(t, modFixture("tm_rules"), old)
	p := filepath.Join(old, modc.FileName)
	b, _ := os.ReadFile(p)
	os.WriteFile(p, bytes.Replace(b, []byte(`"kills": 20`), []byte(`"kills": 25`), 1), 0o644)
	pkg, _ := moddist.FolderPackage(old, "tm_rules")
	sum, _, _ := pkg.Hash()
	moddist.WriteMarker(dir, moddist.Marker{Server: "srv (" + gw + ")", ID: "tm_rules", Package: sum,
		Version: strings.Repeat("ab", 32)}, time.Now())

	var mu sync.Mutex
	building := map[string]string{} // a mod's download state while its build runs
	r.e.mo = &ModDownload{Dir: dir, Limits: moddist.DefaultLimits(), Verify: func(string) (moddist.Verifier, func()) {
		v, done := setupVerifier(newSetup(), player)
		return func(d string) (moddist.Checked, error) {
			id := filepath.Base(d)
			for _, dl := range r.e.page(r.srv()).Downloads {
				if dl.Kind == "mod" && dl.Name == id {
					mu.Lock()
					building[id] = dl.State
					mu.Unlock()
				}
			}
			return v(d)
		}, done
	}}
	pc := r.waitReady(t)
	row := itemByName(pc.Mods, "tm_rules")
	if row.State != itemUpdate || row.Title != "Test Rules" || !pc.ModsKnown {
		t.Fatalf("before Play: %+v (mods known %v)", pc.Mods, pc.ModsKnown)
	}
	if ranks := itemByName(pc.Mods, "tm_ranks"); ranks.State != itemDownload || ranks.Title == "tm_ranks" || len(ranks.Lines) != 1 {
		t.Errorf("tm_ranks before its download (the list's title and line): %+v", ranks)
	}
	if _, err := r.e.play(r.b, r.out); err != nil {
		t.Fatalf("Play: %v\n%s", err, r.out)
	}
	pc = r.e.page(r.srv())
	bars := map[string]pageDownload{}
	for _, d := range pc.Downloads {
		bars[d.Kind+"|"+d.Name] = d
	}
	up, ok := bars[row.Kind+"|"+row.Name]
	if !ok || up.State != "done" || up.Title != "Test Rules" {
		t.Errorf("the update's download isn't the row's: %+v", pc.Downloads)
	}
	mu.Lock()
	if building["tm_rules"] != "building" || building["tm_ranks"] != "building" {
		t.Errorf("the downloads' state while the mods build: %v", building)
	}
	mu.Unlock()
	if m, ok := moddist.Delivered(dir, "tm_rules"); !ok || m.Version != recs[1].Version {
		t.Errorf("tm_rules not updated: %+v\n%s", m, r.out)
	}
	if got := itemByName(pc.Mods, "tm_rules"); got.State != itemInstalled {
		t.Errorf("tm_rules after Play: %+v", got)
	}
	ranks := itemByName(pc.Mods, "tm_ranks")
	want := "This mod can't be built to match the server's on this PC. Ask the server's operator."
	if ranks.State != itemRefused || ranks.Why != want || bars["mod|tm_ranks"].State != "failed" {
		t.Errorf("tm_ranks refused: %+v", ranks)
	}
	out := r.out.String()
	if !strings.Contains(out, "not the server's cdcdcdcdcdcdcdcd") {
		t.Errorf("the versions aren't in Play's lines:\n%s", out)
	}
	if !strings.Contains(out, "Asking "+r.b.Address+" for its maps, skins and mods:") {
		t.Errorf("Play's first line:\n%s", out)
	}
}

// TestContentWordsWithoutMods (LAUNCHMODS R3): a server without mods reads as before: its column says it has none
// known and Play's line names maps and skins only; the mods folder's last server record naming it with mods (a
// server seen with mods before) is what names them before the first fetch.
func TestContentWordsWithoutMods(t *testing.T) {
	fx := newPrefetchFixture(t, "127.0.0.1:1", [32]byte{})
	exe := t.TempDir()
	e := &contentEngine{l: fx.l, exeDir: exe, bm: fx.bm, mo: &ModDownload{Dir: ModsDir(exe)}}
	if w := e.listWords("srv"); w != "maps and skins" {
		t.Errorf("no mods known: %q", w)
	}
	b, _ := fx.bm.Find("srv")
	moddist.WriteServer(ModsDir(exe), moddist.LastServer{Server: "other (1.2.3.4:42128)",
		Mods: []moddist.Entry{{ID: "tm_rules", Version: strings.Repeat("ab", 32)}}})
	if w := e.listWords("srv"); w != "maps and skins" {
		t.Errorf("another server's record: %q", w)
	}
	moddist.WriteServer(ModsDir(exe), moddist.LastServer{Server: b.Tag + " (" + b.Gateway() + ")",
		Mods: []moddist.Entry{{ID: "tm_rules", Version: strings.Repeat("ab", 32)}}})
	if w := e.listWords("srv"); w != "maps, skins and mods" {
		t.Errorf("this server's record: %q", w)
	}
	e.mo = nil
	if w := e.listWords("srv"); w != "maps and skins" {
		t.Errorf("without mod delivery: %q", w)
	}
	// the page: the heading and the fetching line take their words from mods_known; the static heading is today's
	html, _ := launcherWeb.ReadFile("launcherweb/index.html")
	js, _ := launcherWeb.ReadFile("launcherweb/launcher.js")
	if !strings.Contains(string(html), `<h2 class="cap" id="ctitle">Maps and skins</h2>`) ||
		!strings.Contains(string(html), "What is switched off is never downloaded.") {
		t.Error("index.html's heading or hint changed")
	}
	if !strings.Contains(string(js), `c && c.mods_known ? "maps, skins and mods" : "maps and skins"`) ||
		!strings.Contains(string(js), `" for its " + what`) {
		t.Error("launcher.js doesn't name mods by mods_known")
	}
}

// TestRefusalRowWraps (LAUNCHMODS R4): a refused row's reason is drawn with the class "why", which wraps instead of
// ending in an ellipsis; the other lines keep theirs.
func TestRefusalRowWraps(t *testing.T) {
	css, _ := launcherWeb.ReadFile("launcherweb/launcher.css")
	js, _ := launcherWeb.ReadFile("launcherweb/launcher.js")
	rule := regexp.MustCompile(`(?m)^\.it \.d\.why \{[^}]*\}`).Find(css)
	if !strings.Contains(string(rule), "white-space: normal") || strings.Contains(string(rule), "ellipsis") {
		t.Errorf(".it .d.why: %q", rule)
	}
	if !strings.Contains(string(js), `it.state === "refused" ? "d why" : "d"`) {
		t.Error("launcher.js doesn't give a refusal's line the class why")
	}
}
