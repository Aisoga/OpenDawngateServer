package launcher

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"dawngate/server/internal/economy"
)

// The skin economy's keys (Start-Server.ini; This PC reads the folder's, and Start-Client.ini's economy wins there):
//   - economy: on (the default, also when the key is missing or empty: the released programs run the economy, while
//     dgserver's own default stays off) or off;
//   - the Waypoints income's numbers, each passed to dgserver only when set (empty: dgserver's defaults);
//   - start_waypoints: a new account's Waypoints (dgserver --start-pc; empty: 100 with the economy on);
//   - skin_drop_chance: a game's chance of a ward skin in the post-game's loot (dgserver --skin-drop-chance; empty:
//     0.02, 0 = off);
//   - economy_reset: on passes --economy-reset, the one-time reset of the accounts made before the economy with its
//     Waypoints gift (off when missing or empty; on needs the economy on, else Start-Server stops), and the gift's
//     numbers economy_reset_gift, economy_reset_gift_per_game, economy_reset_gift_games_cap, each only when set.
//
// The store file store.ini beside the programs is passed as --store-file only when it exists: dgserver stops at a
// missing file the flag names.
const (
	EconomyKey        = "economy"
	StartWaypointsKey = "start_waypoints"
	ResetKey          = "economy_reset"
	// StoreFileName is the operator's store file beside Start-Server.exe (and Start-Client.exe, for This PC).
	StoreFileName = "store.ini"
)

// incomeKey is one Waypoints income key and its dgserver flag.
type incomeKey struct {
	key, flag string
	whole     bool    // a whole number (0 or more) instead of a decimal one
	max       float64 // the largest value (0: none)
}

// incomeKeys are the Waypoints income keys in the template's order.
var incomeKeys = []incomeKey{
	{key: "waypoints_per_minute", flag: "waypoints-per-minute"},
	{key: "waypoints_minutes_cap", flag: "waypoints-minutes-cap"},
	{key: "waypoints_win", flag: "waypoints-win"},
	{key: "waypoints_first_win", flag: "waypoints-first-win"},
	{key: "waypoints_practice_factor", flag: "waypoints-practice-factor", max: 1},
	{key: "waypoints_min_minutes", flag: "waypoints-min-minutes"},
	{key: "waypoints_daily_cap", flag: "waypoints-daily-cap", whole: true},
	{key: StartWaypointsKey, flag: "start-pc", whole: true},
	{key: SkinDropChanceKey, flag: "skin-drop-chance", max: 1},
}

// SkinDropChanceKey is a finished game's chance of a ward skin in the post-game's loot (dgserver --skin-drop-chance,
// 0 to 1; empty: dgserver's 0.02), passed like the income keys.
const SkinDropChanceKey = "skin_drop_chance"

// NewPlayerGamesKey is how many full 5v5 matches end being a new player (dgserver --new-player-games; 0: nobody is new).
const NewPlayerGamesKey = "new_player_games"

// newPlayerKeys are the new players' keys in the template's order, passed like the income keys: new_player_games, and
// waypoints_new_player, the bonus of a full match with a new player as a multiple of the match's Waypoints.
var newPlayerKeys = []incomeKey{
	{key: NewPlayerGamesKey, flag: "new-player-games", whole: true},
	{key: "waypoints_new_player", flag: "waypoints-new-player"},
}

// resetKeys are the economy reset's gift keys in the template's order (after economy_reset).
var resetKeys = []incomeKey{
	{key: "economy_reset_gift", flag: "economy-reset-gift", whole: true},
	{key: "economy_reset_gift_per_game", flag: "economy-reset-gift-per-game", whole: true},
	{key: "economy_reset_gift_games_cap", flag: "economy-reset-gift-games-cap", whole: true},
}

func init() {
	serverKeys = append(serverKeys, EconomyKey, ResetKey)
	for _, k := range slices.Concat(incomeKeys, newPlayerKeys, resetKeys) {
		serverKeys = append(serverKeys, k.key)
	}
	clientKeys = append(clientKeys, EconomyKey)
}

// economySetting reads economy (Start-Server.ini, Start-Client.ini, --economy): on (also empty) or off.
func economySetting(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("%s = %s: use on or off", EconomyKey, strings.TrimSpace(v))
}

// resetSetting reads economy_reset: off (also empty or missing) or on.
func resetSetting(v string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "off":
		return false, nil
	case "on":
		return true, nil
	}
	return false, fmt.Errorf("%s = %s: use on or off", ResetKey, strings.TrimSpace(v))
}

// checkIncomeValue reads one income key's value as dgserver would take it, with dgserver's limits.
func checkIncomeValue(k incomeKey, v string) error {
	if k.whole {
		if _, err := strconv.ParseUint(v, 10, 32); err != nil {
			return fmt.Errorf("%s = %s: a whole number of 0 or more", k.key, v)
		}
		return nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return fmt.Errorf("%s = %s: a number of 0 or more, such as 2.5", k.key, v)
	}
	if k.max > 0 && f > k.max {
		return fmt.Errorf("%s = %s: a number from 0 to %g", k.key, v, k.max)
	}
	return nil
}

// EconomyFlags are dgserver's flags for the economy keys of cfg: --economy on (unless economy = off), each income key
// that is set as its flag, the new players' keys the same way (they work with the economy off too), --economy-reset when economy_reset = on (only with the economy on: with it off the key is
// the error), each reset gift key that is set, and --store-file=<storeFile> when storeFile isn't "". They come before
// server_flags, which can override them. A key with a bad value is left out and its error returned (the first; Start-Server stops at it,
// This PC notes it).
func EconomyFlags(cfg Config, storeFile string) ([]string, error) {
	var first error
	keep := func(err error) {
		if first == nil {
			first = err
		}
	}
	on, err := economySetting(cfg[EconomyKey])
	if err != nil {
		keep(err)
		on = true
	}
	flags := []string{"--economy", map[bool]string{true: "on", false: "off"}[on]}
	for _, k := range slices.Concat(incomeKeys, newPlayerKeys) {
		v := strings.TrimSpace(cfg[k.key])
		if v == "" {
			continue
		}
		if err := checkIncomeValue(k, v); err != nil {
			keep(err)
			continue
		}
		flags = append(flags, "--"+k.flag+"="+v)
	}
	reset, err := resetSetting(cfg[ResetKey])
	if err != nil {
		keep(err)
	} else if reset && !on {
		keep(fmt.Errorf("%s = on needs %s = on: the reset takes away the skins and wards the economy sells (left out)",
			ResetKey, EconomyKey))
	} else if reset {
		flags = append(flags, "--economy-reset")
	}
	for _, k := range resetKeys {
		v := strings.TrimSpace(cfg[k.key])
		if v == "" {
			continue
		}
		if err := checkIncomeValue(k, v); err != nil {
			keep(err)
			continue
		}
		flags = append(flags, "--"+k.flag+"="+v)
	}
	if storeFile != "" {
		flags = append(flags, "--store-file="+storeFile)
	}
	return flags, first
}

// StoreFile is the store file beside the programs (exeDir\store.ini) when it exists, "" when it doesn't. A file
// that exists but can't be read, or whose lines don't read (economy.ReadStoreFile: the syntax, with the file's line),
// is the error; its names are checked by dgserver against the content at its start.
func StoreFile(exeDir string) (string, error) {
	path := filepath.Join(exeDir, StoreFileName)
	fi, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("the store file %s: %v", path, err)
	}
	if fi.IsDir() {
		return "", fmt.Errorf("the store file %s is a folder, not a file", path)
	}
	if _, err := economy.ReadStoreFile(path); err != nil {
		return "", fmt.Errorf("the store file %v", err)
	}
	return path, nil
}

// EconomyLine is what Start-Server prints about the skin economy after the setup (cfg already checked).
func EconomyLine(cfg Config, storeFile string) string {
	on, _ := economySetting(cfg[EconomyKey])
	if !on {
		line := "skin economy: off (economy = off): every skin and ward is everyone's"
		if storeFile != "" {
			line += "; " + storeFile + " is checked but doesn't apply"
		}
		return line
	}
	line := "skin economy: on: shaper skins and wards are bought with Waypoints earned by playing; "
	if storeFile != "" {
		line += "prices and states from " + storeFile
	} else {
		line += "the first prices (a shaper skin 750, a ward 400; no " + StoreFileName + " beside the program)"
	}
	if strings.TrimSpace(cfg[EconomyKey]) == "" {
		line += "; on by default (the config file sets no economy: economy = off switches it off)"
	}
	if reset, _ := resetSetting(cfg[ResetKey]); reset {
		line += "; economy_reset = on: each account made before the economy is reset to the default skins and wards " +
			"at its next login and gets its Waypoints gift, once"
	}
	return line
}
