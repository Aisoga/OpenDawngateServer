package mods

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testDir() string { return filepath.Join("..", "..", "testdata", "mods") }

var builtIn = []Level{{Name: "SM_Map_v5", Tag: "sm"}, {Name: "MM_Map_v3", Tag: "mm"}}

// R1: the fixtures' good mods are offered with their text, host block, maps and merged rules; a mod that allows none
// of the server's maps is left out with a note; --custom-mods picks; a mod without a host copy build is noted.
func TestOfferFixtures(t *testing.T) {
	host := map[string]Installed{"tm_ranks": {Version: strings.Repeat("ab", 32),
		Levels: map[string]string{"SM_Map_v5": "SM_Map_v5_mod_tm_ranks"}}}
	got, notes := Offer(testDir(), builtIn, host, Selection{IDs: []string{"tm_ranks", "tm_nope"}})
	if len(got) != 3 || got[0].ID != "tm_maps" || got[1].ID != "tm_ranks" || got[2].ID != "tm_rules" {
		t.Fatalf("offered %v", Describe(got))
	}
	r, rr := got[1], got[2]
	if !r.Custom || rr.Custom || !r.NeedsRankGate || rr.NeedsRankGate {
		t.Errorf("custom %v %v, rankgate %v %v", r.Custom, rr.Custom, r.NeedsRankGate, rr.NeedsRankGate)
	}
	if r.Version != host["tm_ranks"].Version || r.VariantLevel("sm_map_v5") != "SM_Map_v5_mod_tm_ranks" ||
		r.VariantLevel("MM_Map_v3") != "" || rr.Version != "" {
		t.Errorf("versions %q %q, variant %q", r.Version, rr.Version, r.VariantLevel("sm_map_v5"))
	}
	if r.Host == nil || r.Host.Levelling == nil || r.Host.Levelling.MaxAbilityRank != 6 || len(r.Lines) < 5 ||
		!strings.HasPrefix(r.Lines[0], "A test mod") {
		t.Errorf("host %+v lines %q", r.Host, r.Lines)
	}
	if strings.Join(r.MapNames(), ",") != "SM_Map_v5,MM_Map_v3" {
		t.Errorf("maps %v", r.MapNames())
	}
	mr, ok := rr.Allows("sm_map_v5")
	if !ok || mr.Kills != 20 || !mr.Tuned || mr.Short == "" {
		t.Errorf("tm_rules on SM_Map_v5: %+v %v", mr, ok)
	}
	if _, ok := rr.Allows("CM_Ring"); ok {
		t.Error("tm_rules allows a map the server doesn't offer")
	}
	all := strings.Join(notes, "\n")
	for _, want := range []string{
		"mod tm_rules: no host copy version (--gms-dir's copy has no build of it); no game plays it until the host copy has it built",
		"--custom-mods names tm_nope, which the mods folder",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the notes lack %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "mod tm_ranks: no host copy version") {
		t.Errorf("tm_ranks noted without a version:\n%s", all)
	}
}

// R1: a broken package isn't offered, its finding noted (the bad fixtures, one rule each).
func TestOfferLeavesOutBroken(t *testing.T) {
	got, notes := Offer(filepath.Join(testDir(), "bad", "mod.format"), builtIn, nil, Selection{All: true})
	if len(got) != 0 || len(notes) != 1 || !strings.Contains(notes[0], "mod.format") || !strings.Contains(notes[0], "not offered") {
		t.Errorf("offered %v, notes %q", Describe(got), notes)
	}
}

// R1: the maps block "own" by the bundled maps' names.
func TestOfferMaps(t *testing.T) {
	got, _ := Offer(testDir(), append(builtIn, Level{Name: "TM_ModMap", Tag: "tmm"}), nil, Selection{All: true})
	for _, pm := range got {
		if pm.ID == "tm_maps" && strings.Join(pm.MapNames(), ",") != "TM_ModMap" {
			t.Errorf("tm_maps maps %v", pm.MapNames())
		}
	}
}

// R3/R4: the selection's syntax.
func TestParseSelection(t *testing.T) {
	for in, want := range map[string]string{"": "none", "none": "none", "ALL": "all", "tm_a, tm_b,tm_a": "tm_a, tm_b"} {
		s, err := ParseSelection(in)
		if err != nil || s.String() != want {
			t.Errorf("%q: %v %v", in, s, err)
		}
	}
	if _, err := ParseSelection("tm-a"); err == nil {
		t.Error("a bad id taken")
	}
}

// R2/R4: the version check of a client that named its mods; undecided without a list; a mod without a host version
// is held by nobody (MOD4FIX F2).
func TestCheckClient(t *testing.T) {
	v := strings.Repeat("cd", 32)
	pm := &PlayableMod{ID: "tm_ranks", Version: v, NeedsRankGate: true}
	for _, tc := range []struct {
		cm      ClientMods
		decided bool
		reason  string
	}{
		{ClientMods{}, false, ""},
		{ClientMods{Named: true}, true, ReasonMissing},
		{ClientMods{Named: true, Mods: map[string]string{"tm_ranks": "00"}}, true, ReasonVersion},
		{ClientMods{Named: true, Mods: map[string]string{"tm_ranks": v}}, true, ReasonRankGate},
		{ClientMods{Named: true, Mods: map[string]string{"tm_ranks": v}, RankGate: true}, true, ""},
	} {
		got, decided := CheckClient(pm, tc.cm)
		if decided != tc.decided || got.Reason != tc.reason || (decided && got.OK != (tc.reason == "")) {
			t.Errorf("%+v: %+v %v", tc.cm, got, decided)
		}
	}
	for _, cm := range []ClientMods{{}, {Named: true, Mods: map[string]string{"x": ""}, RankGate: true}} {
		if got, decided := CheckClient(&PlayableMod{ID: "x"}, cm); !decided || got.OK || got.Reason != ReasonUnbuilt {
			t.Errorf("without a host version, %+v: %+v %v", cm, got, decided)
		}
	}
}

// MODMAPS R1: an "own" mod is offered with its bundled map (its display name, tag and prefix), once the host copy's
// build made it; without that map in the build it isn't offered; the maps line names display names.
func TestOfferOwnMaps(t *testing.T) {
	v := strings.Repeat("ab", 32)
	host := map[string]Installed{"tm_maps": {Version: v, Levels: map[string]string{},
		Bases: map[string]bool{"tm_modmap": true}}}
	got, notes := Offer(testDir(), builtIn, host, Selection{All: true})
	var pm *PlayableMod
	for _, p := range got {
		if p.ID == "tm_maps" {
			pm = p
		}
	}
	if pm == nil {
		t.Fatalf("tm_maps not offered: %q", notes)
	}
	if strings.Join(pm.MapNames(), ",") != "TM_ModMap" || len(pm.OwnMaps) != 1 ||
		pm.OwnMaps[0] != (OwnMap{Level: "TM_ModMap", Tag: "tmmod", Display: "Mod Map", Prefix: "[Mod] "}) {
		t.Errorf("maps %v, own %+v", pm.MapNames(), pm.OwnMaps)
	}
	if o, ok := pm.OwnMap("TMMOD"); !ok || o.Level != "TM_ModMap" {
		t.Errorf("OwnMap by tag: %+v %v", o, ok)
	}
	if last := pm.Lines[len(pm.Lines)-1]; last != "Played only on its own maps: Mod Map." {
		t.Errorf("the maps line %q", last)
	}
	// the host copy's build without the map: nothing of tm_maps is playable here
	host["tm_maps"] = Installed{Version: v, Levels: map[string]string{}, Bases: map[string]bool{"sm_map_v5": true}}
	got, notes = Offer(testDir(), builtIn, host, Selection{All: true})
	for _, p := range got {
		if p.ID == "tm_maps" {
			t.Errorf("tm_maps offered without a built map: %v", p.MapNames())
		}
	}
	if !strings.Contains(strings.Join(notes, "\n"), "mod tm_maps (\"Test Own Maps\"): none of this server's maps") {
		t.Errorf("notes %q", notes)
	}
}

// MODMAPS R1: a bundled map with the name or the tag of a server's map (offered or only known) keeps its mod from
// being offered, with a line naming the map.
func TestOfferOwnMapClash(t *testing.T) {
	for _, lv := range []Level{{Name: "TM_ModMap", Tag: "other", KnownOnly: true}, {Name: "CM_Else", Tag: "tmmod"}} {
		got, notes := Offer(testDir(), append(append([]Level(nil), builtIn...), lv), nil, Selection{All: true})
		for _, p := range got {
			if p.ID == "tm_maps" {
				t.Errorf("%+v: tm_maps offered", lv)
			}
		}
		all := strings.Join(notes, "\n")
		if !strings.Contains(all, "mod tm_maps (\"Test Own Maps\"): its map TM_ModMap has the name or tag of this server's map "+lv.Name+", so it isn't offered") {
			t.Errorf("%+v: notes %q", lv, notes)
		}
	}
}

// MODMAPS R5: a mod whose maps block lists maps names them by their display names at serve time.
func TestOfferMapsLineNamed(t *testing.T) {
	dir := t.TempDir()
	mod := filepath.Join(dir, "tm_list")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "mod.json"), []byte(`{"format": 1, "id": "tm_list", "title": "List",
		"maps": ["sm", "MM_Map_v3", "unknown"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := Offer(dir, []Level{{Name: "SM_Map_v5", Tag: "sm", Display: "The Dawngate"},
		{Name: "MM_Map_v3", Tag: "mm", Display: "Anshavar Pass"}}, nil, Selection{All: true})
	if len(got) != 1 || got[0].Lines[len(got[0].Lines)-1] != "Played only on: The Dawngate, Anshavar Pass, unknown." {
		t.Errorf("%+v", got)
	}
}
