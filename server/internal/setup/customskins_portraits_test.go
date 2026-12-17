package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/skinc"
	"dawngate/server/internal/setup/skins"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/snap"
	"dawngate/server/internal/setup/testgame"
)

// COLLSKIN: with Skins a portrait cache that lacks a custom skin's picture, or was baked before the bot profiles'
// archive, is removed (a check calls it stale); one holding every skin's picture and newer than the archive stays, as
// does any cache without Skins; no cache is fine. The Documents folder's name is the copy exe's (the pristine exe:
// "Dawngate").
func TestStepSkinsPortraits(t *testing.T) {
	exe, err := os.ReadFile(filepath.Join(testgame.Dir(t), "game", "Dawngate.exe"))
	if err != nil {
		t.Fatal(err)
	}
	copy := t.TempDir()
	if err := os.MkdirAll(filepath.Join(copy, "game", "Data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(copy, "game", "Dawngate.exe"), exe, 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(copy, filepath.FromSlash(botprofiles.Rel))
	if err := os.WriteFile(archive, []byte("archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	docs := t.TempDir()
	old := documentsFolder
	documentsFolder = func() (string, error) { return docs, nil }
	defer func() { documentsFolder = old }()
	cache := filepath.Join(docs, "Dawngate", PortraitCache)
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		t.Fatal(err)
	}
	writeCache := func(withSkins bool, at time.Time) {
		files := []snap.File{{Name: "portraits/shadow_assassin.tga", Data: []byte("tga")}}
		if withSkins {
			for _, s := range testSkinList {
				files = append(files, snap.File{Name: skins.PortraitName(s), Data: []byte("tga")})
			}
		}
		if err := os.WriteFile(cache, snap.Pack(files), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(cache, at, at); err != nil {
			t.Fatal(err)
		}
	}
	run := func(skinsOn, check bool) Status {
		s := &Setup{Out: &bytes.Buffer{}, Check: check}
		if skinsOn {
			withSkins(s, copy, &skinc.Built{Skins: testSkinList})
		}
		s.stepSkinsPortraits("cards", copy)
		return s.lines[len(s.lines)-1].Status
	}
	there := func() bool { _, err := os.Stat(cache); return err == nil }
	later := time.Now().Add(time.Hour)
	earlier := time.Now().Add(-time.Hour)

	if st := run(true, false); st != OK { // no cache: the client bakes one
		t.Errorf("no cache: %v", st)
	}
	writeCache(false, later) // baked before the skins were installed
	if st := run(false, false); st != OK || !there() {
		t.Errorf("without skins: %v, there %v", st, there())
	}
	if st := run(true, true); st != Stale || !there() {
		t.Errorf("check, no skin pictures: %v, there %v", st, there())
	}
	if st := run(true, false); st != Done || there() {
		t.Errorf("no skin pictures: %v, there %v", st, there())
	}
	writeCache(true, later) // the client's new bake
	if st := run(true, false); st != OK || !there() {
		t.Errorf("baked with the skins: %v, there %v", st, there())
	}
	writeCache(true, earlier) // the skins' archive written after the bake
	if st := run(true, true); st != Stale {
		t.Errorf("check, older than the archive: %v", st)
	}
	if st := run(true, false); st != Done || there() {
		t.Errorf("older than the archive: %v, there %v", st, there())
	}
	if err := os.WriteFile(cache, []byte("not a snap"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st := run(true, false); st != Done || there() {
		t.Errorf("a broken cache: %v, there %v", st, there())
	}

	// SKINDIST2: a set that differs from the copy's record resets even a current cache (a skin of another version, or
	// none left: two to none); the same set as recorded keeps it
	changed := func(list []content.CustomSkin, old, now skinset.Set, check bool) Status {
		s := &Setup{Out: &bytes.Buffer{}, Check: check, Skins: "skins", skinBuilds: map[string]*skinBuild{copy: {
			built: newProducts(&skinc.Built{Skins: list}), set: now, old: old, hadOld: true}}}
		s.stepSkinsPortraits("cards", copy)
		return s.lines[len(s.lines)-1].Status
	}
	v := func(c string) string { return strings.Repeat(c, 64) }
	both := skinset.Set{Skins: []skinset.Skin{{Name: testSkinList[0].Name, Version: v("a")}, {Name: testSkinList[1].Name, Version: v("b")}}}
	other := skinset.Set{Skins: []skinset.Skin{{Name: testSkinList[0].Name, Version: v("a")}, {Name: testSkinList[1].Name, Version: v("c")}}}
	writeCache(true, later)
	if st := changed(testSkinList, both, both, false); st != OK || !there() {
		t.Errorf("the recorded set: %v, there %v", st, there())
	}
	if st := changed(testSkinList, both, other, true); st != Stale || !there() {
		t.Errorf("check, another version: %v, there %v", st, there())
	}
	if st := changed(testSkinList, both, other, false); st != Done || there() {
		t.Errorf("another version: %v, there %v", st, there())
	}
	writeCache(true, later)
	if st := changed(nil, both, skinset.Set{}, false); st != Done || there() {
		t.Errorf("two to none: %v, there %v", st, there())
	}
	if st := changed(nil, both, skinset.Set{}, false); st != OK {
		t.Errorf("two to none, no cache: %v", st)
	}
}
