package modc

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestManifestRoundTrip is R4: a build's record written and read back (ReadInstalled) gives the same Go values;
// the text is the documented grammar.
func TestManifestRoundTrip(t *testing.T) {
	g := madeUpGame(t)
	g.Maps = []FolderMap{madeUpFolderMap(t, g)}
	g.Skins = madeUpSkins(t, g)
	a := build(t, checkGood(t, "tm_ranks"), g, Options{Extra: []ExtraFile{{Rel: "game/Data/DG_Mod_tm_ranks.package", Data: []byte("x")}}})
	b := build(t, tempMod(t, "tm_win", `{"format": 1, "id": "tm_win", "title": "Win Fast", "rules": {"victory": {"kills": 15}}}`), g, Options{})
	recs := []Installed{a.Record(), b.Record()}
	copy := t.TempDir()
	if _, ok, err := ReadInstalled(copy); ok || err != nil {
		t.Fatalf("a copy without a manifest: %v %v", ok, err)
	}
	if err := WriteManifest(copy, recs); err != nil {
		t.Fatal(err)
	}
	back, ok, err := ReadInstalled(copy)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if !reflect.DeepEqual(back, recs) {
		t.Errorf("read back:\n%+v\nwrote:\n%+v", back, recs)
	}
	text, _ := os.ReadFile(ManifestPath(copy))
	t.Logf("%s", text)
	for _, want := range []string{"format 1\nmod tm_ranks " + a.Version + " 1 Test Ranks\n",
		"level SM_Map_v5 SM_Map_v5_mod_tm_ranks 2040468115 mod\n", "level CM_Made CM_Made_mod_tm_ranks ",
		"noun alpha alpha_mod_tm_ranks mod\n", "noun alpha_tm alpha_tm_mod_tm_ranks " + a.Nouns[2].Scope + "\n",
		"file game/Data/DG_Mod_tm_ranks.package 2d711642b726b04401627ca9fbac32f5c8530fb1903cc4db02258717921a4881\nend\n",
		"mod tm_win " + b.Version + " 0 Win Fast\nlevel SM_Map_v5 - - -\nlevel CM_Made - - -\nend\n"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the manifest lacks %q", want)
		}
	}
	if filepath.Base(ManifestPath(copy)) != "DG_Mods.txt" || filepath.Base(filepath.Dir(ManifestPath(copy))) != "game" {
		t.Errorf("the manifest's place %s", ManifestPath(copy))
	}
	if err := RemoveManifest(copy); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ReadInstalled(copy); ok {
		t.Errorf("removed, still read")
	}
}

// TestManifestStrict: ParseManifest refuses every way out of the grammar.
func TestManifestStrict(t *testing.T) {
	v := strings.Repeat("ab", 32)
	good := "# c\nformat 1\nmod tm_a " + v + " 1 A b\nlevel SM_Map_v5 SM_Map_v5_mod_tm_a 3269775439 mod\n" +
		"level MM_Map_v3 - - -\nnoun alpha alpha_mod_tm_a " + v + "\nfile game/Data/DG_Mod_tm_a-lua.package " + v + "\nend\n"
	if LevelID("SM_Map_v5_mod_tm_a") != 3269775439 {
		t.Fatalf("LevelID %d", LevelID("SM_Map_v5_mod_tm_a"))
	}
	if _, err := ParseManifest([]byte(good)); err != nil {
		t.Fatalf("the good manifest: %v", err)
	}
	for name, bad := range map[string]string{
		"no line end":        strings.TrimSuffix(good, "\n"),
		"CRLF":               strings.ReplaceAll(good, "\n", "\r\n"),
		"no format":          "mod tm_a " + v + " 1 A\nend\n",
		"format 2":           "format 2\n",
		"no end":             strings.TrimSuffix(good, "end\n"),
		"bad id":             strings.Replace(good, "mod tm_a ", "mod Tm-a ", 1),
		"bad version":        strings.Replace(good, "mod tm_a "+v, "mod tm_a abc", 1),
		"rankgate 2":         strings.Replace(good, " 1 A b", " 2 A b", 1),
		"no title":           strings.Replace(good, " 1 A b\n", " 1\n", 1),
		"another variant":    strings.Replace(good, "SM_Map_v5_mod_tm_a 3269775439", "SM_Map_v5_mod_tm_b 3269775439", 1),
		"another LevelId":    strings.Replace(good, "3269775439", "3269775438", 1),
		"half a none":        strings.Replace(good, "level MM_Map_v3 - - -", "level MM_Map_v3 - - mod", 1),
		"a bad scope":        strings.Replace(good, "3269775439 mod", "3269775439 all", 1),
		"another noun":       strings.Replace(good, "noun alpha alpha_mod_tm_a", "noun alpha beta_mod_tm_a", 1),
		"a file elsewhere":   strings.Replace(good, "game/Data/DG_Mod_tm_a-lua.package", "game/Data/AssetData.snap", 1),
		"another mod's file": strings.Replace(good, "DG_Mod_tm_a-lua", "DG_Mod_tm_b", 1),
		"two spaces":         strings.Replace(good, "noun alpha", "noun  alpha", 1),
		"a tab":              strings.Replace(good, "noun alpha", "noun\talpha", 1),
		"twice":              good + strings.TrimPrefix(good, "# c\nformat 1\n"),
		"out of order":       strings.Replace(good, "tm_a", "tm_b", -1) + strings.TrimPrefix(good, "# c\nformat 1\n"),
		"a line outside":     strings.Replace(good, "format 1\n", "format 1\nnoun a a_mod_x mod\n", 1),
		"an unknown line":    strings.Replace(good, "end\n", "skin x\nend\n", 1),
	} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Errorf("%s: read", name)
		}
	}
	if ExtraPath("C:/copy", "game/Data/DG_Mod_tm_a.package") == "" || ExtraPath("C:/copy", "game/Data/../x.package") != "" {
		t.Errorf("ExtraPath")
	}
}
