package modc

import (
	"encoding/json"
	"testing"
)

// The version's input (the marshalled mod.json, Build's digest) and the build versions of the fixtures as the last
// interface 1 compiler made them, before the economy and items blocks: a mod without the two blocks keeps both, byte for
// byte.
var unchangedMods = []struct{ id, modJSON, version string }{
	{"tm_maps", `{"format":1,"id":"tm_maps","title":"Test Own Maps","maps":"own"}`,
		"c1f312c4426776c90d8fe9e5303427221eb8f01e778dbb2e8bc66e8180f51a1a"},
	{"tm_ranks", `{"format":1,"id":"tm_ranks","title":"Test Ranks","description":"A test mod: Q, W and E learned from the start, the ultimate ranks by itself every five levels.","interface":1,"maps":"all","levelling":{"abilityRanks":6,"ultimateRanks":4,"gate":{"k":3,"every":2},"ultimateLevels":[5,10,15,20],"startRanks":{"q":1,"w":1,"e":1}},"shapers":{"health":{"level1":1.2},"edits":[{"shapers":["alpha"],"member":"baseMovementSpeed","scale":1.05},{"member":"basePower","set":10}]},"abilities":{"resample":"linear","exceptions":[{"script":"ability_Alpha_Q_SoulTear","table":"damage","values":[60,100,140,180,220,260]},{"script":"modifier_Alpha_R_WolfPackHandler","table":"range","keep":true}]}}`,
		"756c324bc87da0ccfdcd99e5c98645c53d755dd322028a9f2384c3ab9a038df4"},
	{"tm_rules", `{"format":1,"id":"tm_rules","title":"Test Rules","rules":{"victory":{"kills":20},"respawn":{"base":8},"xp":{"speed":1.5}}}`,
		"e2468eda6a1ddfb636593776ba7d838ccc923e996527dc6ad58c7951ee78c7d2"},
}

func TestUnchangedModJSON(t *testing.T) {
	for _, u := range unchangedMods {
		b, err := json.Marshal(checkGood(t, u.id))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != u.modJSON {
			t.Errorf("%s: the version's input is\n%s\nwant\n%s", u.id, b, u.modJSON)
		}
	}
}

// TestRealUnchangedVersions: the fixtures' build versions on the untouched build (skipped without the game).
func TestRealUnchangedVersions(t *testing.T) {
	g := realGame(t)
	for _, u := range unchangedMods {
		b, err := Build(checkGood(t, u.id), g, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if b.Version != u.version {
			t.Errorf("%s: version %s, want %s", u.id, b.Version, u.version)
		}
	}
}
