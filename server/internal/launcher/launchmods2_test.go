package launcher

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup"
	"dawngate/server/internal/setup/modc"
)

// writeMod writes a mod folder dir/id with the mod.json text.
func writeMod(t *testing.T, dir, id, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id, modc.FileName), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// leftBy builds a mods folder's mods as the copy's setup does (modc.BuildModSet on the setup's own game of a made-up
// copy) and returns what the set left out.
func leftBy(t *testing.T, player string, m *setup.Setup, dir string) []modc.Left {
	t.Helper()
	pkgs, errs := modc.ReadFolder(dir)
	if len(errs) != 0 {
		t.Fatalf("the mods folder: %v", errs)
	}
	g, err := m.ModGame(player)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	_, left, err := modc.BuildModSet(pkgs, g, nil)
	if err != nil {
		t.Fatal(err)
	}
	return left
}

// TestSetupLeftTexts (LAUNCHMODS2 R1, finding F2): a mod that Play's setup leaves out shows a fixed plain sentence per
// reason on its row (no id, hex, rule id or text of the mod's files), the setup's own reason goes to Start-Client's
// output, cleaned of control characters. The rules, collision and limit reasons are modc's real ones (a build on a
// made-up copy); the skin clash's text is set.go's format (a skin's catalog id needs a custom skin built to collide).
func TestSetupLeftTexts(t *testing.T) {
	player, man := madeUpCopy(t)
	s := &setup.Setup{Out: &bytes.Buffer{}, Manifest: man}
	type tcase struct {
		name, id, why string
		want          setupWhy
	}
	var cases []tcase

	// its build fails a rule: an edit names a shaper the copy doesn't have
	dir := t.TempDir()
	writeMod(t, dir, "tm_who", `{"format": 1, "id": "tm_who", "title": "Who", "shapers": {"edits": [{"shapers": ["nobody"], "member": "basePower", "scale": 2}]}}`)
	if l := leftBy(t, player, s, dir); len(l) == 1 {
		cases = append(cases, tcase{"rules", l[0].ID, l[0].Why, setupWhyRules})
	} else {
		t.Fatalf("rules: left %+v", l)
	}
	// two mods whose variant Nouns share a catalog id (modc's TestSafety pair): the later is left out, and its sentence
	// names the other mod by its title (MODFIX2: a hostile id may sort first)
	dir = t.TempDir()
	for _, id := range []string{"tm_c23400", "tm_c3226"} {
		writeMod(t, dir, id, `{"format": 1, "id": "`+id+`", "title": "C", "shapers": {"health": {"level1": 1.1}}}`)
	}
	if l := leftBy(t, player, s, dir); len(l) == 1 && l[0].ID == "tm_c3226" {
		cases = append(cases, tcase{"collide", l[0].ID, l[0].Why, setupWhyTogether})
	} else {
		t.Fatalf("collide: left %+v", l)
	}
	// one mod over the copy's limit
	dir = t.TempDir()
	for i := 0; i <= modc.MaxInstalledMods; i++ {
		id := "tm_n" + string(rune('a'+i))
		writeMod(t, dir, id, `{"format": 1, "id": "`+id+`", "title": "N", "rules": {"gold": {"start": 600}}}`)
	}
	if l := leftBy(t, player, s, dir); len(l) == 1 {
		cases = append(cases, tcase{"too many", l[0].ID, l[0].Why, setupWhyTooMany})
	} else {
		t.Fatalf("too many: left %+v", l)
	}
	// a variant's catalog id is a custom skin's (set.go's text)
	cases = append(cases, tcase{"skin", "tm_skin", "its variants' catalog ids collide: " +
		fmt.Sprintf("%s's catalog id 0x%08X is the custom skin %s's", "alpha_mod_tm_skin", modc.VariantCatalogID("alpha_mod_tm_skin"),
			"alpha_x.CollectionItem"), setupWhySkin})
	// a text it doesn't know (another release's record), with a control character
	cases = append(cases, tcase{"other", "tm_odd", "something new\x1b[31m happened", setupWhyOther})

	// set.go still gives the texts setupWhyOf sorts by
	src, err := os.ReadFile(filepath.Join("..", "setup", "modc", "set.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"a copy holds at most %d mods"`, `"its build fails %d rule(s), first: %s"`,
		`"its variants' catalog ids collide: "`, `"%s's catalog id 0x%08X is the custom skin %s's"`} {
		if !bytes.Contains(src, []byte(s)) {
			t.Errorf("modc's set.go lacks the reason %s", s)
		}
	}

	var log bytes.Buffer
	var mu sync.Mutex
	e := &contentEngine{logf: func(format string, a ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(&log, "  launcher "+format+"\n", a...)
	}}
	var left []modc.Left
	for _, c := range cases {
		left = append(left, modc.Left{ID: c.id, Why: c.why})
	}
	e.built("srv", left, map[string]string{"tm_built": "v"})

	mods := t.TempDir()
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	for _, c := range cases {
		writeMod(t, mods, c.id, `{"format": 1, "id": "`+c.id+`", "title": "Some Title"}`)
	}
	rows := buildMods(false, nil, mods, copyDir, DefaultContentChoice(), e.refused)
	seen := map[string]bool{}
	for _, c := range cases {
		if got := setupWhyOf(c.why); got != c.want {
			t.Errorf("%s: %q sorted as %d, want %d", c.name, c.why, got, c.want)
		}
		want := setupLeftText(c.why)
		if c.want == setupWhyTogether && want != `This mod can't be used together with "C", so it isn't built into your `+
			`game. Switch one of the two off.` {
			t.Errorf("%s: the sentence %q doesn't name the other mod", c.name, want)
		}
		if seen[want] {
			t.Errorf("%s: the sentence %q is another reason's", c.name, want)
		}
		seen[want] = true
		if e.refused["mod:"+c.id] != want {
			t.Errorf("%s: the row's reason %q, want %q", c.name, e.refused["mod:"+c.id], want)
		}
		if r := itemByName(rows, c.id); r.State != itemRefused || r.Why != want {
			t.Errorf("%s: row %+v", c.name, r)
		}
		for _, bad := range []string{c.id, "0x", "shapers.", "catalog id", "Not built:", "nobody", "\x1b", "alpha", "Some Title"} {
			if strings.Contains(want, bad) {
				t.Errorf("%s: the sentence %q holds %q", c.name, want, bad)
			}
		}
		if !strings.HasSuffix(want, ".") || len(want) > itemWhyMax {
			t.Errorf("%s: not one plain sentence: %q", c.name, want)
		}
		if !strings.Contains(log.String(), "  launcher mods "+c.id+" not built into your game: "+cleanLine(c.why)+"\n") {
			t.Errorf("%s: the setup's reason isn't in Start-Client's output:\n%s", c.name, log.String())
		}
	}
	if strings.ContainsRune(log.String(), 0x1b) || !strings.Contains(log.String(), "something new?[31m happened") {
		t.Errorf("the output isn't cleaned:\n%q", log.String())
	}
	if !strings.Contains(setupWhyText[setupWhyTooMany], fmt.Sprintf("at most %d mods", modc.MaxInstalledMods)) {
		t.Errorf("the limit's sentence: %q", setupWhyText[setupWhyTooMany])
	}
	// a later build that takes the mod clears its reason
	e.built("srv", nil, map[string]string{"tm_who": "v"})
	if _, ok := e.refused["mod:tm_who"]; ok {
		t.Error("a built mod keeps its reason")
	}
}

// TestContentWordsOwnModOnly (LAUNCHMODS2 R2, finding F1): a server that answers 404 for the mod list, a mods folder
// that holds only the player's own mod: the page's fetching line and Play's line say "maps and skins" (what the server
// hands out); the column's heading names mods, since the player's own mod is a row of the list.
func TestContentWordsOwnModOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.99's ports")
	}
	lockAddresses(t)
	gw, pin := serveContent(t, "127.0.9.99", t.TempDir())
	r := newContentRig(t, gw, pin)
	r.e.md, r.e.sd = nil, nil
	dir := ModsDir(r.exe)
	copyTree(t, modFixture("tm_rules"), filepath.Join(dir, "tm_rules")) // the player's own (no delivery marker)
	r.e.mo = &ModDownload{Dir: dir, Limits: moddist.DefaultLimits(), Verify: func(string) (moddist.Verifier, func()) {
		return func(d string) (moddist.Checked, error) {
			t.Errorf("a mod was verified: %s", d)
			return moddist.Checked{}, fmt.Errorf("none")
		}, func() {}
	}}
	pc := r.e.page(r.srv()) // the first look: the fetch starts, no row yet
	if pc.State != contentFetching || len(pc.Mods) != 0 || pc.ModsKnown {
		t.Errorf("while the first fetch runs (the fetching line): state %s, rows %d, mods known %v", pc.State, len(pc.Mods),
			pc.ModsKnown)
	}
	pc = r.waitReady(t)
	r.e.mu.Lock()
	note := r.e.servers["srv"].modsNote
	r.e.mu.Unlock()
	if note != "This server hands out no mods." {
		t.Fatalf("the server's mod list: %q", note)
	}
	if own := itemByName(pc.Mods, "tm_rules"); len(pc.Mods) != 1 || own.State != itemOwn || !pc.ModsKnown {
		t.Errorf("the column (its heading names mods: a row is shown): %+v (mods known %v)", pc.Mods, pc.ModsKnown)
	}
	if w := r.e.listWords("srv"); w != "maps and skins" {
		t.Errorf("listWords with only the player's own mod: %q", w)
	}
	if _, err := r.e.play(r.b, r.out); err != nil {
		t.Fatalf("Play: %v\n%s", err, r.out)
	}
	out := r.out.String()
	if !strings.Contains(out, "Asking "+r.b.Address+" for its maps and skins:") || strings.Contains(out, "skins and mods") {
		t.Errorf("Play's first line:\n%s", out)
	}
	if pc = r.e.page(r.srv()); len(pc.Mods) != 1 || !pc.ModsKnown {
		t.Errorf("after Play: %+v (mods known %v)", pc.Mods, pc.ModsKnown)
	}
	if w := r.e.listWords("srv"); w != "maps and skins" {
		t.Errorf("listWords after Play: %q", w)
	}
}

// TestModBuildingWithoutSize (LAUNCHMODS2 R3a): a mod sent without a Content-Length (size -1) still says "building"
// once its download has finished and its build starts: the state comes from the build's start (the delivery's verifier,
// ModDownload.Building), not from a byte count; all its bytes in alone don't make it "building".
func TestModBuildingWithoutSize(t *testing.T) {
	src := filepath.Join(t.TempDir(), "tm_rules")
	copyTree(t, modFixture("tm_rules"), src)
	pkg, err := moddist.FolderPackage(src, "tm_rules")
	if err != nil {
		t.Fatal(err)
	}
	var bundle bytes.Buffer
	if _, err := pkg.WriteTo(&bundle); err != nil {
		t.Fatal(err)
	}
	sum, size, err := pkg.Hash()
	if err != nil {
		t.Fatal(err)
	}
	v := strings.Repeat("ab", 32)
	list := moddist.FormatManifest([]moddist.Entry{{ID: "tm_rules", Size: size, SHA256: sum, Version: v, Title: "Test Rules"}})
	get := func(path string) (io.ReadCloser, int64, int, error) {
		switch path {
		case moddist.ManifestPath:
			return io.NopCloser(strings.NewReader(list)), int64(len(list)), http.StatusOK, nil
		case moddist.PackagePrefix + "tm_rules":
			return io.NopCloser(bytes.NewReader(bundle.Bytes())), -1, http.StatusOK, nil // no Content-Length
		}
		return io.NopCloser(strings.NewReader("")), 0, http.StatusNotFound, nil
	}
	e := &contentEngine{servers: map[string]*serverContent{"srv": {}}}
	state := func() pageDownload {
		for _, d := range e.page(pageServer{Tag: "srv", Fixed: true}).Downloads {
			if d.Kind == "mod" && d.Name == "tm_rules" {
				return d
			}
		}
		return pageDownload{}
	}
	var before, during pageDownload
	verify := buildingVerifier(func(string) (moddist.Checked, error) {
		during = state()
		return moddist.Checked{Version: v, Title: "Test Rules"}, nil
	}, func(id string) {
		before = state()
		e.building("mod", id)
	})
	d := &moddist.Delivery{ModsDir: ModsDir(t.TempDir()), Server: "srv (127.0.0.1:1)", Limits: moddist.DefaultLimits(),
		Get: progressGetter(get, moddist.PackagePrefix, func(id string, done, size int64) {
			e.progress("mod", id, id, "Test Rules", done, size)
		}), Verify: verify}
	_, rs, err := d.Run()
	if err != nil || len(rs) != 1 || rs[0].Status != moddist.Installed {
		t.Fatalf("the delivery: %+v, %v", rs, err)
	}
	if before.State != "downloading" || before.Size != -1 || before.Done != size {
		t.Errorf("all bytes in, before the build: %+v (want downloading, size -1, done %d)", before, size)
	}
	if during.State != "building" {
		t.Errorf("while it builds: %+v", during)
	}
	e.result("mod", "tm_rules", "tm_rules", true, "")
	if s := state(); s.State != "done" {
		t.Errorf("after its result: %+v", s)
	}
	// bytes alone never say building (a size given, all in)
	e.progress("mod", "tm_other", "tm_other", "Other", 10, 10)
	for _, dl := range e.page(pageServer{Tag: "srv", Fixed: true}).Downloads {
		if dl.Name == "tm_other" && dl.State != "downloading" {
			t.Errorf("a byte count made it %s", dl.State)
		}
	}
}
