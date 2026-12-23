package gmshost

// A host machine's custom skins (SKINHOSTM). A host machine builds its own host copy's skins from its own skins folder
// (its Start-Server's custom_skins), so the main server can't know what that copy holds unless the machine says so:
//
//   - The report: the agent names its host copy's skins with their versions in agentAuth (AgentAuth.Skins, read from
//     the copy's setup record at each registration: AgentLink.Skins), at most MaxOfferedSkins, each name once, a
//     valid name and a 64-hex version (checkOfferedSkins; a bad list refuses the registration, as a bad map list
//     does). An agent that names none (an empty record, no record, the plain H2 link) holds none. The list is not in
//     the offer's proof: on the TLS link every line after the exporter-bound proof is the machine's anyway, and a
//     main server of another release then still refuses the agent for its version, not for a "wrong proof".
//   - The main server keeps it per machine (SetMachineSkins at the registration; a new registration replaces it) and
//     logs what the machine holds against its own versions (describeMachineSkins); agentReady carries its own
//     versions back (AgentReady.Skins), so the machine's log says the same from its side (DescribeOwnSkins).
//   - Blaze's skin guard asks MachineSkins when it builds a game's lists (blaze/skinguard.go): a skin enters them only
//     when every machine the game may run on holds it in the server's version.
//   - The safety net (rosterFor): every roster the manager sends a host on a host machine (createGame, updateRoster,
//     startGame) loses each custom skin (CreateGame.Skins) that machine doesn't hold in the server's version, so the
//     server never asks a host for a skin its copy lacks, whatever the order of events (a machine that registered with
//     another set between the lists and the placement). Logged once per match and skin.

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/tunnel"
)

// MaxOfferedSkins is the most skins an agentAuth may name: the session hello's bound (tunnel.MaxHelloSkins, 128), above
// a server's own list (skinlimit.ServerSkins, 32), since a host copy holds one server's set; it only bounds the line. A
// name is skinset.ValidName's (at most skinlimit.NameLen characters), a version 64 hex digits.
const MaxOfferedSkins = tunnel.MaxHelloSkins

// GameSkin is one of the server's custom skins as CreateGame.Skins names it: its name (lower case), the server's
// version (64 hex; "" = the server knows none, so no host machine's copy is vouched for) and its Noun's name as the
// roster's lists carry it.
type GameSkin struct {
	Name, Version, Asset string
}

// OfferSkins is AgentLink.Skins' list for a host copy's record (skinset.ReadGame): its skins in the record's order,
// lower case, at most MaxOfferedSkins; a skin that breaks a rule (no valid name or version, a name twice) is left
// out and named in notes.
func OfferSkins(set skinset.Set) (out []OfferedSkin, notes []string) {
	seen := map[string]bool{}
	for _, k := range set.Skins {
		name, v := strings.ToLower(strings.TrimSpace(k.Name)), strings.ToLower(strings.TrimSpace(k.Version))
		switch {
		case !skinset.ValidName(name) || !skinset.ValidVersion(v):
			notes = append(notes, fmt.Sprintf("%q %q is no skin name and version", k.Name, k.Version))
		case seen[name]:
			notes = append(notes, fmt.Sprintf("%s named twice", name))
		case len(out) >= MaxOfferedSkins:
			notes = append(notes, fmt.Sprintf("%s over the %d skins a registration names", name, MaxOfferedSkins))
		default:
			seen[name] = true
			out = append(out, OfferedSkin{Name: name, Version: v})
		}
	}
	return out, notes
}

// checkOfferedSkins is the registration's rule on an agent's skins (checkLinkOffer).
func checkOfferedSkins(skins []OfferedSkin) error {
	if len(skins) > MaxOfferedSkins {
		return fmt.Errorf("%d skins offered (at most %d)", len(skins), MaxOfferedSkins)
	}
	seen := map[string]bool{}
	for _, k := range skins {
		if !skinset.ValidName(k.Name) || k.Name != strings.ToLower(k.Name) || !skinset.ValidVersion(k.Version) {
			return fmt.Errorf("skin %q %q is not a lower-case skin name and a version of 64 hex digits", k.Name, k.Version)
		}
		if seen[k.Name] {
			return fmt.Errorf("skin %q offered twice", k.Name)
		}
		seen[k.Name] = true
	}
	return nil
}

// SetServerSkins gives the custom skins this server offers with its versions (its own host copy's record): logged
// against a host machine's at its registration and sent back in agentReady.
func (m *Manager) SetServerSkins(skins []OfferedSkin) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reg.server = append([]OfferedSkin(nil), skins...)
}

// ServerSkins are SetServerSkins' skins (a copy).
func (m *Manager) ServerSkins() []OfferedSkin {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]OfferedSkin(nil), m.reg.server...)
}

// SetMachineSkins records the skins a host machine's copy holds (its registration's; nil or empty: none). A new
// registration replaces them.
func (m *Manager) SetMachineSkins(name string, skins []OfferedSkin) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reg.skins == nil {
		m.reg.skins = map[string]map[string]string{}
	}
	held := map[string]string{}
	for _, k := range skins {
		held[k.Name] = k.Version
	}
	m.reg.skins[name] = held
}

// MachineSkins are the skins host machine name's copy holds (name -> version, a copy; empty: none, also for a machine
// that never named any).
func (m *Manager) MachineSkins(name string) map[string]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]string{}
	for k, v := range m.reg.skins[name] {
		out[k] = v
	}
	return out
}

// MachineLacks says why host machine machine's copy can't be vouched for skin (lower case) in the server's version
// ("" = it holds it): no version known here, the skin missing there, or another version there.
func MachineLacks(held map[string]string, skin, version string) string {
	theirs, ok := held[skin]
	switch {
	case version == "":
		return fmt.Sprintf("this server knows no version of %s (no record in its own host copy), so no host machine's copy is "+
			"vouched for", skin)
	case !ok:
		return fmt.Sprintf("its copy has no %s (its registration names %s)", skin, heldWords(held))
	case theirs != version:
		return fmt.Sprintf("its copy's %s is %s, not this server's version %s", skin, short(theirs), short(version))
	}
	return ""
}

func short(v string) string {
	if len(v) > 16 {
		return v[:16]
	}
	return v
}

// heldWords lists held for a log line: "a 0123456789abcdef, b ..." by name, or "none".
func heldWords(held map[string]string) string {
	if len(held) == 0 {
		return "none"
	}
	names := make([]string, 0, len(held))
	for n := range held {
		names = append(names, n)
	}
	sort.Strings(names)
	for i, n := range names {
		names[i] = n + " " + short(held[n])
	}
	return strings.Join(names, ", ")
}

// rosterFor is the roster a match's host gets: unchanged on this machine (its copy is the one the server's versions
// come from) and when the game names no custom skins; on a host machine without every skin of mt.Game.Skins in the
// server's version, those skins taken out of every entry's lists and saved choices (the player starts on the default
// skin), logged once per match, machine and skin. The entries are copied: roster stays as it was (mt.Game keeps the
// server's lists, so a restart on another machine is judged by that machine).
//
// SKINFALL: besides, each custom skin an entry's client lacks (RosterEntry.SkinsLacked, any entry's) leaves every
// list when the host can't show that client the default: its hello lacks FeatureSkinFall, or the table it gets
// (fallbackFor) has no pairs for the skin. That is SKINGUARD's everyone rule, applied here so that a host without the
// feature (an older dgsim.dll) is safe whatever lists the server built before it knew the host.
//
// M45: a host without FeatureShaperPages gets the shared perk pages only.
func (m *Manager) rosterFor(mt *Match, roster []RosterEntry, who string) []RosterEntry {
	if !mt.Supports(FeatureShaperPages) {
		roster = sharedPagesOnly(roster)
	}
	m.mu.Lock()
	skins := mt.Game.Skins
	m.mu.Unlock()
	if len(skins) == 0 {
		return roster
	}
	machine, held := m.machineHeld(mt)
	table := map[string]bool{}
	for _, f := range m.fallbackFor(mt) {
		table[f.Name] = true
	}
	lacked := map[string]bool{}
	for _, e := range roster {
		for _, n := range e.SkinsLacked {
			lacked[strings.ToLower(n)] = true
		}
	}
	drop := map[string]GameSkin{} // the Noun's name, lower case -> the skin
	whys := map[string]string{}   // the host machine's
	falls := map[string]string{}  // SKINFALL's
	for _, k := range skins {
		if machine != "" {
			if why := MachineLacks(held, k.Name, k.Version); why != "" {
				drop[strings.ToLower(k.Asset)] = k
				whys[k.Name] = why
			}
		}
		if lacked[k.Name] && !table[k.Name] {
			drop[strings.ToLower(k.Asset)] = k
			if !mt.Supports(FeatureSkinFall) {
				falls[k.Name] = fmt.Sprintf("the host's hello lacks %q (an older match host, which can't show such a client the "+
					"default skin)", FeatureSkinFall)
			} else {
				falls[k.Name] = "the game's fallback table has no pairs for it"
			}
		}
	}
	if len(drop) == 0 {
		return roster
	}
	out := make([]RosterEntry, len(roster))
	named := map[string]bool{}
	for i, e := range roster {
		out[i] = e
		if e.Skins != nil {
			out[i].Skins = map[string][]string{}
			for def, list := range e.Skins {
				var keep []string
				for _, a := range list {
					if k, ok := drop[strings.ToLower(a)]; ok {
						named[k.Name] = true
						continue
					}
					keep = append(keep, a)
				}
				if len(keep) > 0 {
					out[i].Skins[def] = keep
				}
			}
		}
		if e.SavedSkins != nil {
			out[i].SavedSkins = map[string]string{}
			for def, a := range e.SavedSkins {
				if k, ok := drop[strings.ToLower(a)]; ok {
					named[k.Name] = true
					continue
				}
				out[i].SavedSkins[def] = a
			}
		}
	}
	var lines []string
	m.mu.Lock()
	once := func(key string) bool {
		if mt.skinLogged[key] {
			return false
		}
		if mt.skinLogged == nil {
			mt.skinLogged = map[string]bool{}
		}
		mt.skinLogged[key] = true
		return true
	}
	for _, k := range skins {
		if !named[k.Name] {
			continue
		}
		if why, ok := whys[k.Name]; ok && once(machine+"|"+k.Name) {
			lines = append(lines, fmt.Sprintf("match %d (game %d): the custom skin %s taken out of the lists its host on the host "+
				"machine %s gets: %s", mt.ID, mt.Game.GameID, k.Name, machine, why))
		}
		if why, ok := falls[k.Name]; ok && once("fall|"+k.Name) {
			lines = append(lines, fmt.Sprintf("match %d (game %d): the custom skin %s taken out of every list: a client of the "+
				"game lacks it, and %s", mt.ID, mt.Game.GameID, k.Name, why))
		}
	}
	m.mu.Unlock()
	for _, l := range lines {
		m.log.Logf(who, "%s", l)
	}
	return out
}

// machineHeld is the host machine mt's host runs on and the skins its copy holds (name -> version); "" and nil on
// this machine (its copy is the one the server's versions come from) or before the placement.
func (m *Manager) machineHeld(mt *Match) (string, map[string]string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := mt.site
	if st == nil || (st.agent == nil && st.name == LocalSite) {
		return "", nil
	}
	held := map[string]string{}
	for k, v := range m.reg.skins[st.name] {
		held[k] = v
	}
	return st.name, held
}

// fallbackFor is the fallback table (SKINFALL) mt's host gets in createGame: none for a host whose hello lacks
// FeatureSkinFall (it would refuse nothing, but couldn't use it either), else the game's (CreateGame.SkinFallback)
// without the skins a host machine's copy doesn't hold in the server's version (they leave every list there anyway,
// and the host's start check would fail them).
func (m *Manager) fallbackFor(mt *Match) []SkinFallback {
	if !mt.Supports(FeatureSkinFall) {
		return nil
	}
	m.mu.Lock()
	table, skins := mt.Game.SkinFallback, mt.Game.Skins
	m.mu.Unlock()
	if len(table) == 0 {
		return nil
	}
	machine, held := m.machineHeld(mt)
	if machine == "" {
		return table
	}
	version := map[string]string{}
	for _, k := range skins {
		version[k.Name] = k.Version
	}
	var out []SkinFallback
	for _, f := range table {
		if v, ok := version[f.Name]; ok && MachineLacks(held, f.Name, v) == "" {
			out = append(out, f)
		}
	}
	return out
}

// verdictSkins are the skins a helloVerdict names (SKINFALL): of held (Events.HelloSkins' answer), those of the table
// mt's host got, sorted, each once; nil when none. A name outside the table would count for nothing at the host; it is
// left out so the verdict says only what the host can use.
func (m *Manager) verdictSkins(mt *Match, held []string) []string {
	table := map[string]bool{}
	for _, f := range m.fallbackFor(mt) {
		table[f.Name] = true
	}
	var out []string
	for _, n := range held {
		if n = strings.ToLower(n); table[n] && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// describeMachineSkins is the main server's line at a host machine's registration: which of this server's skins
// (ours) the machine's copy holds in this server's version, which it lacks, which it holds in another version (both
// versions: the same folder in another version means other game files or another build), and what else it holds.
func describeMachineSkins(name string, theirs, ours []OfferedSkin) string {
	held := map[string]string{}
	for _, k := range theirs {
		held[k.Name] = k.Version
	}
	line := fmt.Sprintf("host machine %q: its host copy's custom skins: ", name)
	if len(ours) == 0 {
		return line + fmt.Sprintf("this server offers none; the machine names %s", heldWords(held))
	}
	return line + compareSkins(held, ours, "this server's", "the machine's") +
		"; a game that may run there offers only the skins it holds in this server's version"
}

// DescribeOwnSkins is the host machine's line at its registration: its own copy's skins (own) against the main
// server's (main, agentReady's; nil from a main server before SKINHOSTM or one that offers none).
func DescribeOwnSkins(own, main []OfferedSkin) string {
	held := map[string]string{}
	for _, k := range own {
		held[k.Name] = k.Version
	}
	line := fmt.Sprintf("this host copy's custom skins: %s", heldWords(held))
	if len(main) == 0 {
		return line + "; the main server offers none (or names none)"
	}
	line += "; against the main server's: " + compareSkins(held, main, "the main server's", "this copy's")
	return line
}

// compareSkins says which of ours held holds in our version, which it lacks, which it holds in another version and
// what else it holds.
func compareSkins(held map[string]string, ours []OfferedSkin, oursIs, theirsIs string) string {
	var same, lacks, other []string
	want := map[string]bool{}
	for _, k := range ours {
		want[k.Name] = true
		v, ok := held[k.Name]
		switch {
		case !ok:
			lacks = append(lacks, k.Name)
		case v != k.Version:
			other = append(other, fmt.Sprintf("%s (%s %s, %s %s)", k.Name, theirsIs, short(v), oursIs, short(k.Version)))
		default:
			same = append(same, k.Name)
		}
	}
	var extra []string
	for n := range held {
		if !want[n] {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	words := func(l []string) string {
		if len(l) == 0 {
			return "none"
		}
		return strings.Join(l, ", ")
	}
	s := fmt.Sprintf("holds %s in %s version; lacks %s; another version: %s", words(same), oursIs, words(lacks), words(other))
	if len(other) > 0 {
		s += " (the same skin in another version: other game files or another build: copy the main server's skins folder " +
			"again and set up again)"
	}
	if len(extra) > 0 {
		s += "; besides: " + words(extra)
	}
	return s
}

// sharedPagesOnly is the roster without the shapers' own perk pages (M45); roster itself when it has none. The entries
// are copied: roster stays as it was.
func sharedPagesOnly(roster []RosterEntry) []RosterEntry {
	own := func(p PerkPage) bool { return p.Shaper != "" }
	if !slices.ContainsFunc(roster, func(e RosterEntry) bool { return slices.ContainsFunc(e.PerkPages, own) }) {
		return roster
	}
	out := slices.Clone(roster)
	for i := range out {
		out[i].PerkPages = slices.DeleteFunc(slices.Clone(out[i].PerkPages), own)
	}
	return out
}
