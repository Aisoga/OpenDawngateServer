package dgserver

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dawngate/server/internal/blaze"
	"dawngate/server/internal/golden"
	"dawngate/server/internal/tdf"
)

// ECON1: --economy and --store-file. Off (the default) the catalog's VERS is "1" and a store file is only checked;
// on, VERS is the table's hash and the start-up log says what is sold; a store file naming something it can't set,
// or one that is missing, stops the start; a line about a custom skin that isn't loaded is a note.
func TestEconomyFlags(t *testing.T) {
	data := t.TempDir()
	cfg := config{bind: "127.0.0.1", certs: testCerts(t), dataDir: data, policy: blaze.DefaultPolicy()}
	if err := makeContent(filepath.Join(golden.Dir(), "assetdata"), cfg.contentFile()); err != nil {
		t.Fatal(err)
	}
	file := func(text string) string {
		p := filepath.Join(t.TempDir(), "store.ini")
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := file("Frost Ember = 1200\n[custom]\nnot_loaded = 900\n")
	for _, tc := range []struct {
		name      string
		on        bool
		reset     bool // ECON7: --economy-reset
		store     string
		vers      string // "" = the hash (8 hex digits)
		logs      []string
		stopsWith string
	}{
		{name: "off", vers: "1", logs: []string{"skin economy: off:"}},
		{name: "off with a file", store: good, vers: "1", logs: []string{"the economy is off"}},
		{name: "on", on: true, logs: []string{"skin economy: on: 1 cosmetics sold", "the first prices",
			"Waypoints from games: 2.5 a minute up to 45 minutes", // ECON4: the income comes with the economy
			"economy reset: off: accounts made before the economy keep their skins and wards (--economy-reset switches it on; its gift: 1500 Waypoints + 30 for each finished game (at most 3000 for the games))"}},
		{name: "on with the reset", on: true, reset: true, logs: []string{"economy reset: ON: at its next login, once, an " +
			"account made before the economy loses its shipped skins and wards that aren't everyone's and gets 1500 Waypoints + 30"}},
		{name: "on with a file", on: true, store: good,
			logs: []string{"prices from " + good, `skin economy: ` + good + ` line 3: no custom skin "not_loaded"`}},
		{name: "a typo", on: true, store: file("Frost Embr = 1200\n"), stopsWith: `no shipped item "Frost Embr"`},
		{name: "a syntax error", store: file("Frost Ember\n"), stopsWith: "no `name = value` line"},
		{name: "missing", on: true, store: filepath.Join(t.TempDir(), "store.ini"), stopsWith: "--store-file:"},
	} {
		c := cfg
		c.logDir, c.economy, c.storeFile = t.TempDir(), tc.on, tc.store
		c.income = blaze.DefaultIncome()
		c.income.Enabled = tc.on // as Run sets it from --economy
		c.reset = blaze.DefaultEconomyReset()
		c.reset.Enabled = tc.reset
		in, err := start(c)
		if tc.stopsWith != "" {
			if err == nil {
				in.stop()
				t.Errorf("%s: started", tc.name)
			} else if !strings.Contains(err.Error(), tc.stopsWith) {
				t.Errorf("%s: %v, want %q", tc.name, err, tc.stopsWith)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		bc, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", in.ports[1]))
		if err != nil {
			t.Fatal(err)
		}
		call(t, bc, 1, 0x28, 0, tdf.NewWriter().String("MAIL", "player@example.com").String("PASS", testPassword).Bytes())
		cat := call(t, bc, 0x820, 0x02, 1, nil)
		vers, _ := cat.Str("VERS")
		bc.Close()
		in.stop()
		if tc.vers != "" && vers != tc.vers || tc.vers == "" && (len(vers) != 8 || vers == "1") {
			t.Errorf("%s: VERS %q", tc.name, vers)
		}
		log := serverLog(t, c.logDir)
		for _, w := range tc.logs {
			if !strings.Contains(log, w) {
				t.Errorf("%s: no %q in the log", tc.name, w)
			}
		}
	}
}
