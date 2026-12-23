package launcher

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"dawngate/server/internal/setup"
)

// The skin economy's keys: economy on when the key is missing or empty (dgserver's own default stays off, so
// Start-Server always passes it), off when it says so; each income key passed only when set, as its dgserver flag; a
// bad value is the error and left out; the store file only when given.
func TestEconomyFlags(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  Config
		want []string
	}{
		{"no key", Config{}, []string{"--economy", "on"}},
		{"nil config", nil, []string{"--economy", "on"}},
		{"empty", Config{EconomyKey: " "}, []string{"--economy", "on"}},
		{"on", Config{EconomyKey: "ON"}, []string{"--economy", "on"}},
		{"off", Config{EconomyKey: "off"}, []string{"--economy", "off"}},
		{"empty income keys", Config{"waypoints_per_minute": "", "start_waypoints": ""}, []string{"--economy", "on"}},
		{"every income key", Config{"waypoints_per_minute": "3", "waypoints_minutes_cap": "40.5", "waypoints_win": "30",
			"waypoints_first_win": "0", "waypoints_practice_factor": "1", "waypoints_min_minutes": "5",
			"waypoints_daily_cap": "300", "start_waypoints": "0"},
			[]string{"--economy", "on", "--waypoints-per-minute=3", "--waypoints-minutes-cap=40.5", "--waypoints-win=30",
				"--waypoints-first-win=0", "--waypoints-practice-factor=1", "--waypoints-min-minutes=5",
				"--waypoints-daily-cap=300", "--start-pc=0"}},
		{"off with a start balance", Config{EconomyKey: "off", "start_waypoints": "250"}, []string{"--economy", "off", "--start-pc=250"}},
		{"the skin drop's chance", Config{SkinDropChanceKey: "0.05"}, []string{"--economy", "on", "--skin-drop-chance=0.05"}},
		{"the skin drop off", Config{SkinDropChanceKey: "0", "waypoints_win": "20"},
			[]string{"--economy", "on", "--waypoints-win=20", "--skin-drop-chance=0"}},
		{"the new players", Config{NewPlayerGamesKey: "5", "waypoints_new_player": "0.5"},
			[]string{"--economy", "on", "--new-player-games=5", "--waypoints-new-player=0.5"}},
		{"the new players without the economy", Config{EconomyKey: "off", NewPlayerGamesKey: "5"},
			[]string{"--economy", "off", "--new-player-games=5"}},
		{"the skin drop forced", Config{SkinDropChanceKey: "1"}, []string{"--economy", "on", "--skin-drop-chance=1"}},
	} {
		got, err := EconomyFlags(c.cfg, "")
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, got, err, c.want)
		}
	}
	// each income key alone
	for _, k := range incomeKeys {
		got, err := EconomyFlags(Config{k.key: "7"}, "")
		if want := []string{"--economy", "on", "--" + k.flag + "=7"}; k.max == 0 && (err != nil || !reflect.DeepEqual(got, want)) {
			t.Errorf("%s = 7: %v %v", k.key, got, err)
		}
	}
	for _, c := range []struct {
		cfg  Config
		why  string
		want []string
	}{
		{Config{EconomyKey: "yes"}, "economy = yes: use on or off", []string{"--economy", "on"}},
		{Config{"waypoints_per_minute": "-1"}, "waypoints_per_minute = -1: a number of 0 or more", []string{"--economy", "on"}},
		{Config{"waypoints_win": "many"}, "waypoints_win = many", []string{"--economy", "on"}},
		{Config{"waypoints_first_win": "NaN"}, "waypoints_first_win = NaN", []string{"--economy", "on"}},
		{Config{"waypoints_minutes_cap": "Inf"}, "waypoints_minutes_cap = Inf", []string{"--economy", "on"}},
		{Config{"waypoints_practice_factor": "1.5", "waypoints_win": "20"}, "waypoints_practice_factor = 1.5: a number from 0 to 1",
			[]string{"--economy", "on", "--waypoints-win=20"}},
		{Config{"waypoints_daily_cap": "2.5"}, "waypoints_daily_cap = 2.5: a whole number", []string{"--economy", "on"}},
		{Config{"start_waypoints": "-5"}, "start_waypoints = -5: a whole number", []string{"--economy", "on"}},
		{Config{"start_waypoints": "5000000000"}, "start_waypoints = 5000000000", []string{"--economy", "on"}},
		{Config{SkinDropChanceKey: "2"}, "skin_drop_chance = 2: a number from 0 to 1", []string{"--economy", "on"}},
		{Config{SkinDropChanceKey: "-0.1"}, "skin_drop_chance = -0.1: a number of 0 or more", []string{"--economy", "on"}},
		{Config{NewPlayerGamesKey: "2.5"}, "new_player_games = 2.5: a whole number of 0 or more", []string{"--economy", "on"}},
		{Config{"waypoints_new_player": "-1"}, "waypoints_new_player = -1: a number of 0 or more", []string{"--economy", "on"}},
		{Config{SkinDropChanceKey: "often"}, "skin_drop_chance = often", []string{"--economy", "on"}},
	} {
		got, err := EconomyFlags(c.cfg, "")
		if err == nil || !strings.Contains(err.Error(), c.why) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v: %v %v, want %q and %v", c.cfg, got, err, c.why, c.want)
		}
	}
	if got, _ := EconomyFlags(Config{EconomyKey: "off"}, `D:\Release\store.ini`); !reflect.DeepEqual(got,
		[]string{"--economy", "off", `--store-file=D:\Release\store.ini`}) {
		t.Errorf("with a store file: %v", got)
	}
}

// The economy reset's keys (ECON7): economy_reset off when missing, empty or off; on passes --economy-reset, but only
// with the economy on (with economy = off it is the error and left out: Start-Server stops, This PC notes it); each
// gift key passed only when set, a bad one the error; Start-Server's line names the reset when it is on.
func TestEconomyResetFlags(t *testing.T) {
	for _, c := range []struct {
		name string
		cfg  Config
		want []string
		why  string
	}{
		{"missing", Config{}, []string{"--economy", "on"}, ""},
		{"off", Config{ResetKey: "off"}, []string{"--economy", "on"}, ""},
		{"empty", Config{ResetKey: " "}, []string{"--economy", "on"}, ""},
		{"on", Config{ResetKey: "On"}, []string{"--economy", "on", "--economy-reset"}, ""},
		{"on with the gift's keys", Config{ResetKey: "on", "economy_reset_gift": "2000", "economy_reset_gift_per_game": "0",
			"economy_reset_gift_games_cap": "600", "waypoints_win": "30"},
			[]string{"--economy", "on", "--waypoints-win=30", "--economy-reset", "--economy-reset-gift=2000",
				"--economy-reset-gift-per-game=0", "--economy-reset-gift-games-cap=600"}, ""},
		{"gift keys without the reset", Config{"economy_reset_gift": "10"}, []string{"--economy", "on", "--economy-reset-gift=10"}, ""},
		{"on with the economy off", Config{EconomyKey: "off", ResetKey: "on"}, []string{"--economy", "off"},
			"economy_reset = on needs economy = on"},
		{"a bad switch", Config{ResetKey: "yes"}, []string{"--economy", "on"}, "economy_reset = yes: use on or off"},
		{"a bad gift", Config{ResetKey: "on", "economy_reset_gift": "-1"}, []string{"--economy", "on", "--economy-reset"},
			"economy_reset_gift = -1: a whole number"},
		{"a gift too big", Config{ResetKey: "on", "economy_reset_gift_games_cap": "5000000000"},
			[]string{"--economy", "on", "--economy-reset"}, "economy_reset_gift_games_cap = 5000000000"},
	} {
		got, err := EconomyFlags(c.cfg, "")
		if !reflect.DeepEqual(got, c.want) || (c.why == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.why)) {
			t.Errorf("%s: %v %v, want %v and %q", c.name, got, err, c.want, c.why)
		}
	}
	if l := EconomyLine(Config{ResetKey: "on"}, ""); !strings.Contains(l, "; economy_reset = on: each account made before the economy is reset") {
		t.Errorf("the line with the reset: %s", l)
	}
	if l := EconomyLine(Config{}, ""); strings.Contains(l, "economy_reset") {
		t.Errorf("the line without the reset: %s", l)
	}
	// This PC follows the folder's Start-Server.ini; with Start-Client.ini's economy = off the reset is left out
	l := setup.Layout{Root: t.TempDir()}
	host := filepath.Join(t.TempDir(), "host")
	flagsOf := func(ini Config, economy string) string {
		pc := newThisPC(IO{}, l, "127.0.0.1", host, ini, &Bookmarks{}, true, true)
		pc.economy = economy
		return strings.Join(pc.flags(), " ")
	}
	ini := Config{ResetKey: "on", "economy_reset_gift": "900"}
	if f := flagsOf(ini, ""); !strings.Contains(f, "--economy on --economy-reset --economy-reset-gift=900") {
		t.Errorf("This PC with the folder's reset: %s", f)
	}
	if f := flagsOf(ini, "off"); strings.Contains(f, "--economy-reset ") || !strings.Contains(f, "--economy off") {
		t.Errorf("This PC with the economy off: %s", f)
	}
	if f := flagsOf(nil, ""); strings.Contains(f, "--economy-reset") {
		t.Errorf("This PC without an ini: %s", f)
	}
}

// store.ini beside the programs: none (no flag), a good one (its path), one whose lines don't read (the file's own
// error with its line), and a folder of that name.
func TestStoreFile(t *testing.T) {
	dir := t.TempDir()
	if p, err := StoreFile(dir); p != "" || err != nil {
		t.Errorf("absent: %q %v", p, err)
	}
	path := filepath.Join(dir, StoreFileName)
	os.WriteFile(path, []byte("\ufeff# prices\r\nprice.shaper_skin = 900\r\nForgefire Desecrator = held\r\n[custom]\r\nfixture_ember = 500\r\n"), 0o644)
	if p, err := StoreFile(dir); p != path || err != nil {
		t.Errorf("present: %q %v", p, err)
	}
	os.WriteFile(path, []byte("price.ward = 400\nprice.announcer = 500\n"), 0o644)
	if p, err := StoreFile(dir); p != "" || err == nil || !strings.Contains(err.Error(), "the store file "+path+" line 2: announcer packs are not sold") {
		t.Errorf("broken: %q %v", p, err)
	}
	os.WriteFile(path, []byte("Forgefire Desecrator = 0\n"), 0o644)
	if _, err := StoreFile(dir); err == nil || !strings.Contains(err.Error(), path+" line 1") {
		t.Errorf("a price of 0: %v", err)
	}
	os.Remove(path)
	os.Mkdir(path, 0o755)
	if p, err := StoreFile(dir); p != "" || err == nil || !strings.Contains(err.Error(), "is a folder") {
		t.Errorf("a folder: %q %v", p, err)
	}
}

// Start-Server's line about the economy: on with the first prices or the store file, the default named when the
// config file sets no economy, and off.
func TestEconomyLine(t *testing.T) {
	for _, c := range []struct {
		cfg              Config
		store            string
		want, wantNot    string
		alsoWant, alsoNo string
	}{
		{Config{EconomyKey: "on"}, "", "skin economy: on: shaper skins and wards are bought with Waypoints earned by playing; the first prices (a shaper skin 750, a ward 400; no store.ini beside the program)", "", "", "on by default"},
		{Config{}, `D:\R\store.ini`, `prices and states from D:\R\store.ini`, "", "; on by default (the config file sets no economy: economy = off switches it off)", ""},
		{Config{EconomyKey: "off"}, "", "skin economy: off (economy = off): every skin and ward is everyone's", "checked", "", ""},
		{Config{EconomyKey: "off"}, `D:\R\store.ini`, `D:\R\store.ini is checked but doesn't apply`, "", "", ""},
	} {
		l := EconomyLine(c.cfg, c.store)
		if !strings.Contains(l, c.want) || (c.wantNot != "" && strings.Contains(l, c.wantNot)) ||
			(c.alsoWant != "" && !strings.Contains(l, c.alsoWant)) || (c.alsoNo != "" && strings.Contains(l, c.alsoNo)) {
			t.Errorf("%v %q: %s", c.cfg, c.store, l)
		}
	}
}

// The template names every economy key (economy = on, the income keys empty), and both launchers know them.
func TestEconomyTemplate(t *testing.T) {
	c, err := ParseConfig(strings.NewReader(ServerConfigText), ServerConfigName)
	if err != nil {
		t.Fatal(err)
	}
	if c[EconomyKey] != "on" {
		t.Errorf("the template's economy: %q", c[EconomyKey])
	}
	if v, ok := c[ResetKey]; !ok || v != "off" {
		t.Errorf("the template's economy_reset: %q %v", v, ok)
	}
	for _, k := range append(append([]incomeKey(nil), incomeKeys...), resetKeys...) {
		if v, ok := c[k.key]; !ok || v != "" {
			t.Errorf("the template's %s: %q %v", k.key, v, ok)
		}
		if !strings.Contains(ServerConfigText, k.key) || len(c.Unknown(serverKeys...)) != 0 {
			t.Errorf("%s: not a known key", k.key)
		}
	}
	cc, err := ParseConfig(strings.NewReader(ClientConfigText), ClientConfigName)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := cc[EconomyKey]; !ok || v != "" || len(cc.Unknown(clientKeys...)) != 0 {
		t.Errorf("Start-Client.ini's economy: %q %v %v", v, ok, cc.Unknown(clientKeys...))
	}
}

// This PC runs the economy as Start-Server does: on without a Start-Server.ini or without its key, off when the
// folder's Start-Server.ini says so, Start-Client.ini's economy over both; the income keys of the folder's ini; the
// store file beside the programs only when it exists; a bad key left out. With local trust its player still owns
// every skin of their own folder (--local-trust; the map editor's Test passes the same flags with its map after).
func TestThisPCEconomyFlags(t *testing.T) {
	l := setup.Layout{Root: t.TempDir()}
	bm := &Bookmarks{}
	rel := t.TempDir()
	host := filepath.Join(rel, "host")
	flagsOf := func(ini Config, economy string) string {
		pc := newThisPC(IO{}, l, "127.0.0.1", host, ini, bm, true, true)
		pc.economy = economy
		return strings.Join(pc.flags(), " ")
	}
	has := func(f string, want ...string) bool {
		for _, w := range want {
			if !strings.Contains(f, w) {
				return false
			}
		}
		return true
	}
	if f := flagsOf(nil, ""); !has(f, "--economy on", "--local-trust") || strings.Contains(f, "--store-file") || strings.Contains(f, "--waypoints") {
		t.Errorf("no Start-Server.ini: %s", f)
	}
	if f := flagsOf(Config{"signup": "open"}, ""); !has(f, "--economy on") {
		t.Errorf("an ini without economy: %s", f)
	}
	if f := flagsOf(Config{EconomyKey: "off"}, ""); !has(f, "--economy off") {
		t.Errorf("the folder's economy = off: %s", f)
	}
	if f := flagsOf(Config{EconomyKey: "off"}, "on"); !has(f, "--economy on") || strings.Contains(f, "--economy off") {
		t.Errorf("Start-Client.ini's economy = on over the folder's off: %s", f)
	}
	if f := flagsOf(nil, "off"); !has(f, "--economy off") {
		t.Errorf("Start-Client.ini's economy = off: %s", f)
	}
	ini := Config{"waypoints_win": "40", "start_waypoints": "500", "waypoints_daily_cap": "x", "server_flags": "--waypoints-win 10"}
	if f := flagsOf(ini, ""); !has(f, "--economy on --waypoints-win=40 --start-pc=500", "--start-pc=500 --waypoints-win 10 --local-trust") || strings.Contains(f, "daily-cap") {
		t.Errorf("the folder's income keys (server_flags after them, a bad key left out): %s", f)
	}
	ini = Config{SkinDropChanceKey: "1", "waypoints_win": "40"}
	if f := flagsOf(ini, ""); !has(f, "--economy on --waypoints-win=40 --skin-drop-chance=1") {
		t.Errorf("the folder's skin drop chance: %s", f)
	}
	if f := flagsOf(Config{SkinDropChanceKey: "3"}, ""); strings.Contains(f, "skin-drop-chance") {
		t.Errorf("a bad skin drop chance passed: %s", f)
	}
	os.WriteFile(filepath.Join(rel, StoreFileName), []byte("price.ward = 300\n"), 0o644)
	if f := flagsOf(nil, ""); !has(f, "--economy on --store-file="+filepath.Join(rel, StoreFileName)) {
		t.Errorf("the store file beside the programs: %s", f)
	}
	// the map editor's Test: the same economy flags, the tested map after them
	pc := newThisPC(IO{}, l, "127.0.0.1", host, nil, bm, true, true)
	pc.SetTest(&serverTest{id: "CM_Test", level: "CM_Test", data: "D"})
	if f := strings.Join(pc.flags(), " "); !has(f, "--economy on", "--local-trust", "--map=CM_Test") {
		t.Errorf("the editor's Test: %s", f)
	}
}

// Start-Server on a release folder: a store file whose lines don't read stops it before the setup with the file's
// own line; a bad economy key stops it with the config file's name; a good store file is passed and the server's log
// shows the economy on with its prices, also when the config file has no economy key; economy = off is passed as off.
func TestStartServerEconomy(t *testing.T) {
	if testing.Short() {
		t.Skip("binds 127.0.9.1's server ports")
	}
	lockAddresses(t)
	dir := release(t)
	ini := filepath.Join(dir, ServerConfigName)
	if code, out := run(t, RunServer, dir, "--check", "--non-interactive"); code != 1 || !strings.Contains(out, "wrote "+ini) {
		t.Fatalf("--check: exit %d\n%s", code, out)
	}
	SetKey(ini, "address", testAddress)
	SetKey(ini, "web_port", "0")
	store := filepath.Join(dir, StoreFileName)
	os.WriteFile(store, []byte("# test\nprice.ward = 300\nprice.gem = 5\n"), 0o644)
	if code, out := run(t, RunServer, dir, "--non-interactive", "--setup-only"); code != 1 ||
		!strings.Contains(out, "the store file "+store+" line 3: unknown key \"price.gem\"") || strings.Contains(out, "[done]") {
		t.Errorf("a broken store file: exit %d\n%s", code, out)
	}
	os.WriteFile(store, []byte("price.ward = 300\n"), 0o644)
	SetKey(ini, "waypoints_win", "-3")
	if code, out := run(t, RunServer, dir, "--non-interactive", "--setup-only"); code != 1 || !strings.Contains(out, ini+": waypoints_win = -3") {
		t.Errorf("a bad income key: exit %d\n%s", code, out)
	}
	// no economy key at all (a config file of an earlier release): on, with the store file's prices
	raw, _ := os.ReadFile(ini)
	var keep []string
	for _, line := range strings.Split(string(raw), "\n") {
		if k := strings.TrimSpace(strings.SplitN(line, "=", 2)[0]); k != EconomyKey && k != "waypoints_win" {
			keep = append(keep, line)
		}
	}
	os.WriteFile(ini, []byte(strings.Join(keep, "\n")), 0o644)
	code, out := run(t, RunServer, dir, "--non-interactive", "--seconds", "1")
	if code != 0 || !strings.Contains(out, "skin economy: on: shaper skins and wards are bought with Waypoints earned by playing; prices and states from "+store+"; on by default") {
		t.Fatalf("no economy key, a store file: exit %d\n%s", code, out)
	}
	l := setup.Layout{Root: filepath.Join(dir, DefaultFolder)}
	logText := func() string {
		logs, _ := filepath.Glob(filepath.Join(l.Logs(), "*.log"))
		var all string
		for _, f := range logs {
			b, _ := os.ReadFile(f)
			all += string(b)
		}
		return all
	}
	if all := logText(); !strings.Contains(all, "skin economy: on") || !strings.Contains(all, "prices from "+store) ||
		!strings.Contains(all, "Waypoints from games: 2.5 a minute") {
		t.Errorf("the server's log lacks the economy on with the store file:\n%s", all)
	}
	// economy = off, without a store file
	os.Remove(store)
	SetKey(ini, EconomyKey, "off")
	os.RemoveAll(l.Logs())
	code, out = run(t, RunServer, dir, "--non-interactive", "--seconds", "1")
	if code != 0 || !strings.Contains(out, "skin economy: off (economy = off)") {
		t.Fatalf("economy = off: exit %d\n%s", code, out)
	}
	if all := logText(); !strings.Contains(all, "skin economy: off") || strings.Contains(all, "--store-file") {
		t.Errorf("the server's log with economy = off:\n%s", all)
	}
}
