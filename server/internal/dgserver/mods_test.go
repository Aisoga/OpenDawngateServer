package dgserver

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/logging"
	"dawngate/server/internal/mods"
	"dawngate/server/internal/setup/modc"
	"dawngate/server/internal/store"
)

func modsDir() string { return filepath.Join("..", "..", "testdata", "mods") }

// R1, R3b: the start's offer: the folder's mods over the server's maps, --custom-mods' pick, --test-mod's mod (an id
// the folder doesn't offer, or --test-mod without --mods, stops the start), and the start-up lines, among them the
// note of a mod without a host copy version (the orchestrator's note 2).
func TestOfferMods(t *testing.T) {
	sel, _ := mods.ParseSelection("tm_rules")
	ranksBuilt := modSources{host: map[string]mods.Installed{"tm_ranks": {Version: strings.Repeat("b2", 32)}}}
	offered, test, notes, err := offerMods(modsDir(), sel, "tm_ranks", "", nil, "", ranksBuilt)
	if err != nil || len(offered) != 3 || test == nil || test.ID != "tm_ranks" || test.Custom || !offered[2].Custom {
		t.Fatalf("offered %s, test %v, err %v", mods.Describe(offered), test, err)
	}
	all := strings.Join(notes, "\n")
	for _, want := range []string{
		"mod tm_rules: no host copy version (--gms-dir's copy has no build of it); no game plays it until the host copy has it built",
		`mods folder ` + modsDir() + `: tm_maps "Test Own Maps" (no host copy version, maps TM_ModMap, --test-mod only); ` +
			`tm_ranks "Test Ranks" (version b2b2b2b2, maps SM_Map_v5, needs rankgate, --test-mod only); ` +
			`tm_rules "Test Rules" (no host copy version, maps SM_Map_v5, custom games); custom games may pick tm_rules (--custom-mods)`,
		`TEST: every custom and practice game is played with the mod tm_ranks ("Test Ranks") (--test-mod, a test aid)`,
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the lines lack %q:\n%s", want, all)
		}
	}
	if _, _, _, err := offerMods(modsDir(), sel, "tm_nope", "", nil, "", modSources{}); err == nil ||
		!strings.Contains(err.Error(), "--test-mod tm_nope: the mods folder") {
		t.Errorf("an unknown --test-mod: %v", err)
	}
	if _, _, _, err := offerMods("", sel, "tm_ranks", "", nil, "", modSources{}); err == nil {
		t.Error("--test-mod without --mods")
	}
	// MOD4FIX F2: --test-mod with a mod the host copy has no build of stops the start
	if _, _, _, err := offerMods(modsDir(), sel, "tm_rules", "", nil, "", ranksBuilt); err == nil ||
		err.Error() != "--test-mod tm_rules: the host copy (--gms-dir) has no build of this mod, so no game can play it "+
			"(build it into the host copy with the setup's mods step)" {
		t.Errorf("an unbuilt --test-mod: %v", err)
	}
	if got, _, notes, err := offerMods("", sel, "", "", nil, "", modSources{}); err != nil || got != nil || len(notes) != 1 {
		t.Errorf("--custom-mods without --mods: %v %q %v", got, notes, err)
	}
	// MM_Map_v3 offered (--custom-maps): every mod allows it but tm_maps (its own map only)
	offered, _, _, _ = offerMods(modsDir(), mods.Selection{All: true}, "", "", []string{"MM_Map_v3"}, "", modSources{})
	if len(offered) != 3 || strings.Join(offered[1].MapNames(), ",") != "SM_Map_v5,MM_Map_v3" {
		t.Errorf("with MM_Map_v3: %s", mods.Describe(offered))
	}
}

// R2: without a host copy nothing is known; a client without the tunnel names nothing, and a host machine without a
// host copy names no mods (MOD6 wired both: TestClientModsFromHello, TestAgentMods).
func TestModSources(t *testing.T) {
	v, notes := newModSources("")
	if v.HostMods() != nil || v.ClientMods(mods.ClientRef{}).Named || notes != nil {
		t.Error("a source answers")
	}
	if got := (config{}).agentMods(&gmshost.Agent{Log: logging.New(io.Discard)})(); got != nil {
		t.Errorf("a host machine without a host copy names %v", got)
	}
}

// madeUpHostCopy is a host copy (game\Dawngate.exe) whose manifest, written by modc's own writer, holds tm_rules with
// version v and its variant of SM_Map_v5.
func madeUpHostCopy(t *testing.T, v string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "game"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "game", "Dawngate.exe"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := modc.WriteManifest(dir, []modc.Installed{{ID: "tm_rules", Version: v, Title: "Test Rules",
		Levels: []modc.LevelVariant{{Base: "SM_Map_v5", Variant: "SM_Map_v5_mod_tm_rules",
			LevelID: content.AssetID("SM_Map_v5_mod_tm_rules.Level"), Scope: modc.ScopeMod},
			{Base: "MM_Map_v3"}}}}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The host copy's manifest (modc.ReadInstalled, the first wiring point): the offered mod gets the manifest's version
// and its variant Level per map (none for a map the build has no variant of), and createGame.mod would carry them; a
// mod the manifest lacks logs the "no host copy version" line.
func TestModSourcesManifest(t *testing.T) {
	v := strings.Repeat("c3", 32)
	src, notes := newModSources(madeUpHostCopy(t, v))
	if len(notes) != 1 || !strings.Contains(notes[0], "holds 1 built mod(s)") {
		t.Errorf("notes %q", notes)
	}
	offered, _, lines, err := offerMods(modsDir(), mods.Selection{All: true}, "", "", []string{"MM_Map_v3"}, "", src)
	if err != nil || len(offered) != 3 {
		t.Fatalf("%s %v", mods.Describe(offered), err)
	}
	rl := offered[2]
	if rl.ID != "tm_rules" || rl.Version != v || rl.VariantLevel("SM_Map_v5") != "SM_Map_v5_mod_tm_rules" ||
		rl.VariantLevel("MM_Map_v3") != "" {
		t.Errorf("tm_rules: %+v", rl)
	}
	all := strings.Join(lines, "\n")
	if !strings.Contains(all, "mod tm_ranks: no host copy version (--gms-dir's copy has no build of it); no game plays "+
		"it until the host copy has it built") || strings.Contains(all, "mod tm_rules: no host copy version") {
		t.Errorf("lines:\n%s", all)
	}
	if _, notes := newModSources(t.TempDir()); len(notes) != 1 || !strings.Contains(notes[0], "not read") {
		t.Errorf("no exe: %q", notes)
	}
}

// R6: the website's match JSON names the mod (id and title); a classic game has none.
func TestHistoryHeadMod(t *testing.T) {
	h := &history{}
	rec := store.ModRecord{ID: "tm_rules", Title: "Test Rules", Version: "ab"}.Record()
	b, _ := json.Marshal(h.head(store.Match{Kind: "custom", Mode: "custom", Level: "SM_Map_v5", Mod: rec}))
	if !strings.Contains(string(b), `"mod":{"id":"tm_rules","title":"Test Rules"}`) {
		t.Errorf("the head %s", b)
	}
	b, _ = json.Marshal(h.head(store.Match{Kind: "custom", Mode: "custom", Level: "SM_Map_v5"}))
	if strings.Contains(string(b), `"mod"`) {
		t.Errorf("a classic game's head %s", b)
	}
}
