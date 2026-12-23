package launcher

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/moddist"
	"dawngate/server/internal/setup/modc"
)

// TestOwnModCheckReason (MODFIX R3): the setup leaves out two mods of the folder that fail their check (modc.ReadFolder's
// errors under their ids, as setup.customMods gives them): the player's own one's row says what is wrong, with the
// first finding's rule and message ("Your mod has a mistake: …. modc check lists all of them.") and no longer "Not built
// into your game yet: Play builds it."; a server's delivered one keeps the fixed sentence of a broken rule. A long
// message with a control character is cleaned and cut, the sentence's end kept.
func TestOwnModCheckReason(t *testing.T) {
	exe := t.TempDir()
	dir := ModsDir(exe)
	copyTree(t, modFixture(filepath.Join("bad", "levelling.points", "tm_bad")), filepath.Join(dir, "tm_bad")) // own
	copyTree(t, modFixture(filepath.Join("bad", "mod.format", "tm_bad")), filepath.Join(dir, "tm_dlv"))
	os.WriteFile(filepath.Join(dir, "tm_dlv", modc.FileName), []byte(`{"format": 2, "id": "tm_dlv", "title": "Delivered"}`),
		0o644)
	p, _ := moddist.FolderPackage(filepath.Join(dir, "tm_dlv"), "tm_dlv")
	sum, _, _ := p.Hash()
	if err := moddist.WriteMarker(dir, moddist.Marker{Server: "srv", ID: "tm_dlv", Package: sum,
		Version: strings.Repeat("ab", 32)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, ok := moddist.Delivered(dir, "tm_dlv"); !ok {
		t.Fatal("tm_dlv isn't delivered")
	}
	copyDir := t.TempDir()
	os.MkdirAll(filepath.Join(copyDir, "game"), 0o755)
	choice := DefaultContentChoice()
	e := &contentEngine{exeDir: exe, logf: func(string, ...any) {}}

	rows := buildMods(true, nil, dir, copyDir, choice, e.refused)
	if r := itemByName(rows, "tm_bad"); r.State != itemOwn || r.Why != "" { // MODTEXT: no note on the build
		t.Fatalf("before Play: %+v", r)
	}

	// the setup's reasons (setup.customMods: "left out: " + ReadFolder's error, under the folder's id)
	_, errs := modc.ReadFolder(dir)
	var left []modc.Left
	for _, err := range errs {
		var cf *modc.CheckFailed
		if !errors.As(err, &cf) {
			t.Fatalf("not a failed check: %v", err)
		}
		left = append(left, modc.Left{ID: cf.Folder, Why: "left out: " + err.Error()})
	}
	if len(left) != 2 {
		t.Fatalf("left %+v", left)
	}
	e.built("srv", left, nil)
	rows = buildMods(true, nil, dir, copyDir, choice, e.refused)
	own := itemByName(rows, "tm_bad")
	want := "Your mod has a mistake: levelling.points: at level 2 a player has had 4 points but the gate opens only 3 " +
		"ranks by then: a point that can't be spent at the level it is granted (a bot then asserts in the game, " +
		"LabsPlayer.cpp 1054); grant it later or open the gate earlier. modc check lists all of them."
	if own.State != itemRefused || own.Why != want {
		t.Errorf("the own mod's row: %+v\nwant %q", own, want)
	}
	if dlv := itemByName(rows, "tm_dlv"); dlv.State != itemRefused || dlv.Why != setupWhyText[setupWhyRules] {
		t.Errorf("the delivered mod's row: %+v", dlv)
	}

	// cleaned and cut: the sentence ends as always and fits the row
	long := fmt.Sprintf("left out: mod tm_bad (%s): 2 rule(s) fail, first: mod.text: the title\x1b[31m %s.", dir,
		strings.Repeat("is far too long ", 40))
	got, ok := ownCheckText(long, "")
	if !ok || !strings.HasPrefix(got, "Your mod has a mistake: mod.text: the title?[31m is far too long") ||
		!strings.HasSuffix(got, ". modc check lists all of them.") || len([]rune(got)) < itemWhyMax-20 ||
		len([]rune(got)) > itemWhyMax || strings.ContainsRune(got, 0x1b) {
		t.Errorf("a long reason: %q (%d runes)", got, len([]rune(got)))
	}
	if _, ok := ownCheckText("its build fails 1 rule(s), first: error build.maps (maps): the mod may be played on no map", ""); ok {
		t.Error("a build's reason read as a failed check")
	}

	// a mod.json that can't be read: the mod editor's sentence, not the parser's words (MODED7)
	for text, want := range map[string]string{
		"{\"format\": 1,\n\"id\": \"tm_bad\",\n\"title\" \"B\"}": "Your mod can't be read. Its mod.json is cut off or has a typing mistake near line 3.",
		`{"format": 1, "id": "tm_bad", "title": 5}`:              "Your mod can't be read. Its mod.json has a mistake near line 1: a text belongs there.",
		`{"format": 2, "id": "tm_bad", "title": "B"}`:            "Your mod can't be read. It is made for another version of the mod format.",
	} {
		os.WriteFile(filepath.Join(dir, "tm_bad", modc.FileName), []byte(text), 0o644)
		_, errs := modc.ReadFolder(dir)
		e.built("srv", []modc.Left{{ID: "tm_bad", Why: "left out: " + errs[0].Error()}}, nil)
		if got := itemByName(buildMods(true, nil, dir, copyDir, choice, e.refused), "tm_bad"); got.State != itemRefused || got.Why != want {
			t.Errorf("%s: %+v\nwant %q", text, got, want)
		}
	}

	// a later Play that builds it clears the reason
	e.built("srv", nil, map[string]string{"tm_bad": "v"})
	if _, ok := e.refused["mod:tm_bad"]; ok {
		t.Error("a built mod keeps its reason")
	}
}
