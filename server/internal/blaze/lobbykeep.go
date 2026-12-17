package blaze

import (
	"encoding/json"
	"strings"

	"dawngate/server/internal/rules"
	"dawngate/server/internal/store"
)

// A custom game's lobby opens with its creator's last settings (LOBBYKEEP, 2026-12-14, a player's suggestion). When a
// custom game with rules (a browsable one with a match host: rulesOnLocked) starts, its creator's account keeps the
// lobby's rules and the Rated toggle as they were at the start (sendStart: what was played, not a lobby left before
// START), in the account setting SettingLobbyKeep (JSON keptLobby; ours: the client's settings calls never see it). Its
// next custom game's lobby starts with them:
//   - the rules after a map's suggested lobby setup (RULES6: a map's suggestion is a whole lobby setup, so it wins
//     whole) and before the server's default_rules; --test-rules still wins over everything;
//   - each stored option the catalog no longer has, or the lobby's checks refuse in the new game (the map's own win
//     condition, the bots, the server's pools and shaper select, at gameReady the match host's features), drops back
//     to its default, logged; the others stay (rules.Lenient, rules.Fit); the create is never refused;
//   - the Rated toggle in every lobby whose rating it decides: not on a map with its own win condition (there the game
//     is unrated whatever the toggle says, and the panel greys it). It is stored only from a game whose rating it
//     decided (no map victory, no lobby win condition), so such a game keeps the toggle of the game before.
//
// The bots aren't kept: the create dialog's bot checkbox (BOTBOX) asks for them at every create. A practice group's
// game, matchmaking, practice and a lobby without a match host neither store nor read anything.

// SettingLobbyKeep is the account setting holding the settings of the account's last custom game (keptLobby's JSON).
// Only the start of a custom game writes it: saveUserSettings drops it, getUserSettings leaves it out.
const SettingLobbyKeep = "LobbyKeep"

// keptFrom is customLobby.rulesFrom for rules that came from the creator's last custom game.
const keptFrom = "the settings of its creator's last custom game"

// keptLobby is SettingLobbyKeep's value: the rules by category id, and the Rated toggle (nil: never stored from a
// game whose rating it decided, so the default, rated).
type keptLobby struct {
	Rules map[string]string `json:"rules"`
	Rated *bool             `json:"rated,omitempty"`
}

// keptLobbyOf is user's (an account's user id) kept settings; ok false when it has none (or they don't parse).
func (s *Server) keptLobbyOf(user int64) (k keptLobby, ok bool) {
	if s.Store == nil {
		return k, false
	}
	a, found := s.Store.Account(user)
	if !found {
		return k, false
	}
	v := a.Settings[SettingLobbyKeep]
	if v == "" || json.Unmarshal([]byte(v), &k) != nil {
		return keptLobby{}, false
	}
	return k, true
}

// keptRules is the rules part of k for a new lobby judged in ctx: the stored options the catalog still has and the
// checks allow, the others at their defaults; each dropped one is logged.
func (s *Server) keptRules(gid int64, k keptLobby, ctx rules.Context) rules.Combination {
	c, unknown := rules.Lenient(k.Rules)
	for _, cat := range unknown {
		s.Log.Logf("blaze", "   game %d: %s: %s %q isn't used: the catalog has no such option any more; the default "+
			"instead", gid, keptFrom, cat, clipLog(k.Rules[cat]))
	}
	fitted, dropped := rules.Fit(c, ctx)
	if len(dropped) > 0 {
		s.Log.Logf("blaze", "   game %d: %s (%s): %s isn't used: the lobby's checks refuse it (%s); the default "+
			"instead", gid, keptFrom, rules.Describe(c), strings.Join(dropped, ", "),
			rules.DescribeFindings(rules.Check(c, ctx)))
	}
	return fitted
}

// clipLog is a stored value for a log line, at most 32 bytes.
func clipLog(v string) string {
	if len(v) > 32 {
		return v[:32] + "..."
	}
	return v
}

// keepLobbyLocked is what a custom game's start stores for its creator (hg.mu held): the creator's account (0: nothing
// to store: no rules, or the creator is no longer in the game) and the value.
func (hg *hostedGame) keepLobbyLocked() (user int64, k keptLobby) {
	if !hg.rulesOnLocked() || len(hg.custom.admins) == 0 {
		return 0, k
	}
	for _, hp := range hg.players {
		if hp.p.ID == hg.custom.admins[0] && !hp.removed {
			user = hp.userID
		}
	}
	if user == 0 {
		return 0, k
	}
	c := hg.custom.rules.Normal()
	k.Rules = map[string]string{}
	for _, cat := range rules.Categories() {
		k.Rules[cat.ID] = c.Get(cat.ID)
	}
	if !hg.mapRules.Victory() && c.Goal().IsZero() { // the toggle decided the rating
		rated := !hg.custom.unrated
		k.Rated = &rated
	}
	return user, k
}

// keepLobby stores a started custom game's settings for its creator (keepLobbyLocked's), keeping the stored Rated
// toggle when this game's didn't decide its rating. Logged when the stored value changes.
func (hg *hostedGame) keepLobby() {
	s := hg.s
	hg.mu.Lock()
	user, k := hg.keepLobbyLocked()
	gid := hg.game.ID
	hg.mu.Unlock()
	if user == 0 || s.Store == nil {
		return
	}
	old, had := s.keptLobbyOf(user)
	if k.Rated == nil && had {
		k.Rated = old.Rated
	}
	b, err := json.Marshal(k)
	if err != nil {
		return
	}
	a, ok := s.Store.Account(user)
	if !ok || a.Settings[SettingLobbyKeep] == string(b) {
		return
	}
	set := map[string]string{SettingLobbyKeep: string(b)}
	if fit, why := settingsFit(a.Settings, set); !fit { // access.go: the account's settings are at their limit
		s.Log.Logf("blaze", "   game %d: its settings aren't kept for account %d: its settings are full (%s)", gid, user, why)
		return
	}
	if _, err := s.Store.Update(user, func(a *store.Account) {
		if a.Settings == nil {
			a.Settings = map[string]string{}
		}
		a.Settings[SettingLobbyKeep] = string(b)
	}); err != nil {
		s.Log.Logf("blaze", "   game %d: its settings aren't kept for account %d: %v", gid, user, err)
		return
	}
	s.Log.Logf("blaze", "   game %d: its settings kept for its creator's next custom game (account %d): %s", gid, user, b)
}
