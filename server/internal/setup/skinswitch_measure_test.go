package setup

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dawngate/server/internal/setup/botprofiles"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/setup/testgame"
)

// TestMeasureSkinSetSwitch measures what a server switch costs the setup when the skin set changes (the launcher's
// Play): the set's build (skinc: check, assets, string tables, effects) and the bot profiles' archive that carries
// it, for the fixture skins in turn. Only with DG_MEASURE_SKINS=1 (and the game files): go test -run
// TestMeasureSkinSetSwitch -v ./internal/setup/ with the variable set. Writes nothing.
func TestMeasureSkinSetSwitch(t *testing.T) {
	if os.Getenv("DG_MEASURE_SKINS") != "1" {
		t.Skip("set DG_MEASURE_SKINS=1 to measure")
	}
	game := testgame.Dir(t)
	fixtures := filepath.Join("..", "..", "testdata", "skins", "good")
	data, err := os.ReadFile(filepath.Join(game, filepath.FromSlash(botprofiles.Source)))
	if err != nil {
		t.Fatal(err)
	}
	for _, set := range [][]string{{"kindra_kit"}, {"kindra_fx", "kindra_geo"}, {"basko_fxrules", "kindra_kit"},
		{"kindra_kit"}} {
		var dirs []string
		for _, n := range set {
			dirs = append(dirs, filepath.Join(fixtures, n))
		}
		s := &Setup{Out: &bytes.Buffer{}, Skins: fixtures, SkinSet: &skinset.Selection{Dir: fixtures, Dirs: dirs}}
		start := time.Now()
		b := s.customSkins(game)
		if b.err != nil {
			t.Fatal(b.err)
		}
		built := time.Since(start)
		rules, _ := botprofiles.RulesFeedback()
		zap, _ := botprofiles.LocusZapSound(data)
		srcs := append(s.mapCatalogs(), rules, zap)
		if len(b.built.Skins) > 0 {
			srcs = append(srcs, b.built.Source)
		}
		if _, err := botprofiles.Build(data, srcs...); err != nil {
			t.Fatal(err)
		}
		t.Logf("set %v: %d skin(s) built in %s, with the bot profiles' archive %s (effects %d KB, string tables %d KB)",
			set, len(b.built.Skins), built.Round(time.Millisecond), time.Since(start).Round(time.Millisecond),
			len(b.built.Effects)>>10, len(b.built.Locale)>>10)
	}
}
