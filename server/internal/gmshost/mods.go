package gmshost

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"dawngate/server/internal/setup/modc"
)

// Mods on the match host (MOD4: mods in dgserver, the host's control line). A game with a mod carries
// createGame's Mod: modc.HostMod (the id, title, version, rankgate, the levelling tables) and the variant Level the
// host loads instead of createGame's level (the Blaze LevelId and everything that shows a map keep the base map).
//
//   - Only a host whose hello names FeatureMods gets it: gameFor leaves it out for any other (logged), and dgserver
//     refuses such a host's custom game START (blaze: a finding). A mod that needs rankgate needs a host whose hello
//     names FeatureRankGate too (dgserver's finding; the host's own check is MOD5's). A mod with an economy block needs
//     one that names FeatureModEconomy, one whose economy.xp states minions or workers one that names FeatureModXPKinds
//     too, a mod with an items block one that names FeatureModItems, one whose economy block sells permanent stats one
//     that names FeatureModPermanent: for any other the whole mod is left out, never only the block.
//   - A host machine names its host copy's mods with their versions in agentAuth (AgentAuth.Mods, AgentLink.Mods; at
//     most MaxOfferedMods, each id once; a bad list refuses the registration, as a bad skin list does). The manager
//     keeps them per machine (SetMachineMods) and never places a modded game on a machine whose copy lacks the mod in
//     the game's version (pickSite, awaySite: FellBackMod). This machine's copy is the server's own, where the version
//     comes from. A mod without a version (no build in that copy) is never sent: Start and StartIn refuse such a game
//     with an error (checkGameMod; MOD4FIX).

// FeatureMods is the host feature for createGame's Mod.
const FeatureMods = "mods"

// FeatureRankGate is the host feature that says the host copy's exe has the rankgate patch (the rankgate
// patch site), which a mod with a levelling block needs (modc.Mod.NeedsRankGate).
const FeatureRankGate = "rankgate"

// FeatureModEconomy is the host feature for createGame's Mod.Economy (modc.Economy: experience, the death timer, the base
// speed, the power level and takedown vim).
const FeatureModEconomy = "modeconomy"

// FeatureModXPKinds is the host feature for economy.xp's minions and workers (modc.EconomyXP, interface 3: the lane
// minions' and the well workers' experience factors), which a host without it would ignore (M41).
const FeatureModXPKinds = "modxpkinds"

// FeatureModItems is the host feature for createGame's Mod.Items: the host plays the mod's own items and refuses the
// game when its copy lacks any of them.
const FeatureModItems = "moditems"

// FeatureModPermanent is the host feature for the economy block's permanentStats (modc.PermanentStats).
const FeatureModPermanent = "modpermanent"

// MissingModFeature is the first feature a host lacks that playing the mod needs ("": none): FeatureMods, and
// FeatureModEconomy for a mod with an economy block, FeatureModXPKinds for one whose economy.xp states minions or
// workers, FeatureModItems for one with an items block, FeatureModPermanent for one that sells permanent stats.
func MissingModFeature(h *modc.HostMod, supports func(feature string) bool) string {
	switch {
	case h == nil:
	case !supports(FeatureMods):
		return FeatureMods
	case h.Economy != nil && !supports(FeatureModEconomy):
		return FeatureModEconomy
	case h.Economy != nil && h.Economy.XP != nil && (h.Economy.XP.Minions != nil || h.Economy.XP.Workers != nil) &&
		!supports(FeatureModXPKinds):
		return FeatureModXPKinds
	case h.Items && !supports(FeatureModItems):
		return FeatureModItems
	case h.Economy != nil && h.Economy.PermanentStats != nil && !supports(FeatureModPermanent):
		return FeatureModPermanent
	}
	return ""
}

// GameMod is createGame's mod: modc's host block (its Version the host copy's build, "" when unknown) and Level, the
// variant Level's name for the game's map in the host copy's manifest ("" when the mod has none for the map).
type GameMod struct {
	modc.HostMod
	Level string `json:"level"`
}

// MaxOfferedMods is the most mods an agentAuth may name [our choice; a server offers a handful].
const MaxOfferedMods = 64

// OfferedMod is a mod and its build's version (64 lower-case hex) as a host machine's agentAuth names them.
type OfferedMod struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

var (
	modIDRE      = regexp.MustCompile(`\A[a-z0-9_]{2,24}\z`)
	modVersionRE = regexp.MustCompile(`\A[0-9a-f]{64}\z`)
)

// checkOfferedMods is the registration's rule on an agent's mods (checkLinkOffer).
func checkOfferedMods(ms []OfferedMod) error {
	if len(ms) > MaxOfferedMods {
		return fmt.Errorf("%d mods offered (at most %d)", len(ms), MaxOfferedMods)
	}
	seen := map[string]bool{}
	for _, k := range ms {
		if !modIDRE.MatchString(k.ID) || !modVersionRE.MatchString(k.Version) {
			return fmt.Errorf("mod %q %q is not a mod id and a version of 64 lower-case hex digits", k.ID, k.Version)
		}
		if seen[k.ID] {
			return fmt.Errorf("mod %q offered twice", k.ID)
		}
		seen[k.ID] = true
	}
	return nil
}

// SetMachineMods records the mods a host machine's copy holds (its registration's; nil or empty: none). A new
// registration replaces them.
func (m *Manager) SetMachineMods(name string, ms []OfferedMod) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reg.mods == nil {
		m.reg.mods = map[string]map[string]string{}
	}
	held := map[string]string{}
	for _, k := range ms {
		held[k.ID] = k.Version
	}
	m.reg.mods[name] = held
}

// MachineMods are the mods host machine name's copy holds (id -> version, a copy; empty: none).
func (m *Manager) MachineMods(name string) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for k, v := range m.reg.mods[name] {
		out[k] = v
	}
	return out
}

// siteLacksMod says why site s can't run a game with mod (m.mu held; "" = it can): this machine always can (its copy
// is where the version comes from); a host machine when its registration named the mod in the game's version.
func (m *Manager) siteLacksMod(s *site, mod *GameMod) string {
	if mod == nil || (s.agent == nil && s.name == LocalSite) {
		return ""
	}
	theirs, ok := m.reg.mods[s.name][mod.ID]
	switch {
	case mod.Version == "":
		return fmt.Sprintf("the server knows no version of mod %s, so no host machine's copy is vouched for", mod.ID)
	case !ok:
		return fmt.Sprintf("its copy has no mod %s", mod.ID)
	case theirs != mod.Version:
		return fmt.Sprintf("its copy's mod %s is %s, not the server's %s", mod.ID, short(theirs), short(mod.Version))
	}
	return ""
}

// describeMachineMods is the registration's log line of a machine's mods: "host machine na1: mods tm_ranks 1a2b3c4d"
// or "none".
func describeMachineMods(name string, ms []OfferedMod) string {
	if len(ms) == 0 {
		return fmt.Sprintf("host machine %s: no mods (a game with a mod never runs there)", name)
	}
	var parts []string
	for _, k := range ms {
		parts = append(parts, k.ID+" "+short(k.Version))
	}
	sort.Strings(parts)
	return fmt.Sprintf("host machine %s: mods %s", name, strings.Join(parts, ", "))
}

// checkGameMod refuses createGame's mod without a version (MOD4FIX): the host copy has no build of it, so no host could
// play it and nothing could vouch for a host machine's copy. Start and StartIn build no game with one.
func checkGameMod(mod *GameMod) error {
	if mod != nil && mod.Version == "" {
		return fmt.Errorf("gmshost: createGame's mod %s has no version (the host copy has no build of it); the game "+
			"isn't started", mod.ID)
	}
	return nil
}

// modFor is createGame's Mod for mt's host (gameFor): nil for a host whose hello lacks a feature the mod needs
// (MissingModFeature; logged).
func (m *Manager) modFor(mt *Match, mod *GameMod, who string) *GameMod {
	if mod == nil {
		return nil
	}
	if lacks := MissingModFeature(&mod.HostMod, mt.Supports); lacks != "" {
		m.log.Logf(who, "match %d: the mod %s (%q) left out of createGame: the host's hello lacks %q; the game plays "+
			"without it", mt.ID, mod.ID, mod.Title, lacks)
		return nil
	}
	return mod
}
