package blaze

// The skin guard. A custom skin is built into a player copy by Start-Client's setup (the server's delivered set and the
// player's own packages; a skin delivered at a login is installed only at Start-Client's next start), so a client in a
// game may lack a skin another player of that game could pick, and a client that draws a skin whose files it lacks may
// crash. So no client is ever sent a reference to a custom skin whose files it lacks:
//
//   - What a client holds: its tunnel session hello names its copy's skins with their versions (the copy's setup record,
//     read when the game started: tunnel.Addr.Skins); a Start-Client from before the guard, or one that names none,
//     holds none. A client without the tunnel holds what --client-skins names for its address (a test aid), else the
//     host copy's every skin when --trust-skins trusts its address, else none.
//   - The version: per skin, the hello's against the server's (SkinVersions: the host copy's record). A skin the
//     server knows no version of is held only by a trusted direct client.
//   - The default skin (SKINFALL): a match host whose hello names gmshost.FeatureSkinFall rewrites, per connection,
//     every id of a skin the connection's client lacks to its twin, the shaper's default (createGame's SkinFallback,
//     from SkinFallback: the host copy's table; helloVerdict's Skins: what the connection's client holds, helloSkins).
//     So a custom skin enters a player's list (gameSkinGuard, at each build of a game's shaper select lists) when the
//     player's own client holds it and the host can show it as the default to the others: its pairs are in the game's
//     table (hostedGame.skinTable) and the host names the feature (known once it said hello; before it, gmshost's
//     rosterFor applies the rule below to every roster it sends a host without the feature). Logged once per game,
//     skin and client that lacks it.
//   - The everyone rule (SKINGUARD's, for a skin without pairs in the game's table, or a host without the feature): a
//     custom skin that one human client of the game (a player or a spectator) lacks is withheld from everyone in it:
//     it enters nobody's list and a saved choice of it falls back to the default (the account keeps the choice).
//   - The host machine (SKINHOSTM: hostLacks): a skin is withheld from everyone when the game's match host runs (or
//     may run) on a host machine whose registration doesn't name it in the server's version, logged with the machine.
//   - A later joiner (skinJoinRefused): once a game started (a matchmade or practice game from its creation, a custom
//     game from its start), a client that lacks a custom skin in its lists the host can't show it as the default
//     (skinsInUse: the host doesn't tell which was picked, so every one offered counts) is refused, as the map guard
//     refuses one without the map (the error 0x0131 and the System message). A joiner the host can show the default
//     is let in; in a custom game's lobby every joiner is, and the lists are built again.
//
// What a player sees: an owner whose client holds the skin plays it; a client without the files sees the default on
// every unit that wears it; a skin withheld from everyone: nothing but the missing card on the skin page (no message:
// no notice fits a skin someone else lacks); a refused join: the map guard's error and System line.

import (
	"encoding/hex"
	"fmt"
	"maps"
	"net/netip"
	"sort"
	"strings"
	"sync"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/tunnel"
)

// skinStats are the guard's counters for its log lines: games with a client shown a default (SKINFALL), games with a
// skin withheld from everyone (of them for a host machine), joins refused.
type skinStats struct {
	mu                       sync.Mutex
	fall, all, machine, join int
}

func (st *skinStats) add(fall, all, machine, join int) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.fall += fall
	st.all += all
	st.machine += machine
	st.join += join
	return fmt.Sprintf("the skin fallback so far: %d game(s) with a client shown a default, %d game(s) with a skin withheld "+
		"from everyone (%d for a host machine), %d join(s) refused", st.fall, st.all, st.machine, st.join)
}

// ParseSkinTrust reads --trust-skins: "none" or "" (none), "all", or comma-separated addresses and networks, as
// --trust-maps.
func ParseSkinTrust(s string) (MapTrust, error) { return parseTrust("--trust-skins", s) }

// ParseClientSkins reads --client-skins: comma-separated "<address>=<skin>:<version hex>+<skin>:<hex>..." (an address
// with nothing after "=" holds none), e.g. "127.0.0.4=kindra_kit:952b...,127.0.4.2=". "" = none.
func ParseClientSkins(s string) (map[netip.Addr][]tunnel.InstalledSkin, error) {
	out := map[netip.Addr][]tunnel.InstalledSkin{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		addr, list, ok := strings.Cut(part, "=")
		a, err := netip.ParseAddr(strings.TrimSpace(addr))
		if !ok || err != nil {
			return nil, fmt.Errorf("--client-skins: %q is no <address>=<skin>:<version>+... (an address and its skins)", part)
		}
		var set skinset.Set
		for _, k := range strings.Split(list, "+") {
			if k = strings.TrimSpace(k); k == "" {
				continue
			}
			name, v, ok := strings.Cut(k, ":")
			name, v = strings.ToLower(strings.TrimSpace(name)), strings.ToLower(strings.TrimSpace(v))
			if !ok || !skinset.ValidName(name) || !skinset.ValidVersion(v) {
				return nil, fmt.Errorf("--client-skins: %q is no <skin>:<version in 64 hex digits>", k)
			}
			set.Skins = append(set.Skins, skinset.Skin{Name: name, Version: v})
		}
		out[a.Unmap()] = tunnel.SkinsOf(set)
	}
	return out, nil
}

// skinCheck is the guard's answer for one client and one skin: ok when it holds the server's version, why for the
// log, tell for the player (what its copy has), kind the case that decided it (LOGINNOTE: the login's notice tells
// only skinAbsent and skinOtherVersion, so nothing matches on the texts).
type skinCheck struct {
	ok        bool
	why, tell string
	kind      skinKind
}

// skinKind is the case of a skinCheck.
type skinKind int

const (
	skinNoConn       skinKind = iota // no connection to ask (the services' tests), and not --trust-skins all
	skinHeld                         // ok: the server's version, or trusted by --trust-skins
	skinAbsent                       // the copy's list (the tunnel hello, --client-skins) doesn't name the skin
	skinOtherVersion                 // the copy has another version of it
	skinOldHello                     // a Start-Client from before the guard: its hello names no skins
	skinNoTunnel                     // a client without the tunnel that neither --client-skins nor --trust-skins names
	skinNoVersion                    // the server knows no version of the skin
)

// holdsSkin reports whether c's client holds the custom skin name (lower case) in the server's version.
func (s *Server) holdsSkin(c *Conn, name, title string) skinCheck {
	if c == nil { // no connection (the services' tests): only --trust-skins all vouches
		if s.SkinTrust.All {
			return skinCheck{ok: true, why: "trusted by --trust-skins all", kind: skinHeld}
		}
		return skinCheck{why: "no connection to ask", tell: "can't be checked", kind: skinNoConn}
	}
	var skins []tunnel.InstalledSkin
	var how string
	named := false
	if t := c.TunnelAddr(); t != nil {
		skins, named = t.Skins()
		how = "its Start-Client's tunnel hello"
		if !named {
			return skinCheck{why: "its Start-Client names no skins (a release before the skin guard), so it holds none",
				tell: "may not have it: your Start-Client is older than this server's release", kind: skinOldHello}
		}
	} else {
		a := c.Addr()
		if a.IsValid() {
			skins, named = s.ClientSkins[a.Unmap()]
			how = "--client-skins for " + a.Unmap().String()
		}
		if !named {
			if s.SkinTrust.trusts(a) {
				return skinCheck{ok: true, why: fmt.Sprintf("a client without the tunnel from %s, trusted by --trust-skins "+
					"to hold the host copy's skins", a), kind: skinHeld}
			}
			return skinCheck{why: fmt.Sprintf("a client without the tunnel from %s, which --trust-skins (%s) doesn't name, so it "+
				"holds none", a, s.SkinTrust), tell: "can't be checked: you are connected without the tunnel", kind: skinNoTunnel}
		}
	}
	want, known := s.SkinVersions[name]
	if !known {
		return skinCheck{why: fmt.Sprintf("the server knows no version of %s (the host copy has no record of its skins), so only "+
			"--trust-skins vouches", name), tell: "can't be checked", kind: skinNoVersion}
	}
	server := tunnel.InstalledSkin{Name: name, Version: want}
	for _, k := range skins {
		if k.Name != name {
			continue
		}
		if k.Version == want {
			return skinCheck{ok: true, why: fmt.Sprintf("its copy's %s is the server's version %s (%s)", name, server.Short(), how),
				kind: skinHeld}
		}
		return skinCheck{why: fmt.Sprintf("its copy's %s is %s, not the server's version %s (%s)", name, k.Short(),
			server.Short(), how), tell: "has another version of " + title, kind: skinOtherVersion}
	}
	return skinCheck{why: fmt.Sprintf("its copy has no %s (%s names %s)", name, how, tunnel.SkinsWords(skins)),
		tell: "doesn't have " + title, kind: skinAbsent}
}

// customSkins are the server's custom skins by name (sorted), with their titles.
func (s *Server) customSkins() []content.Item {
	items := s.Content.CustomSkinItems()
	sort.Slice(items, func(i, j int) bool { return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name) })
	return items
}

func skinTitle(it content.Item) string {
	if it.Title != "" {
		return it.Title
	}
	return it.Name
}

// hostLacks are the custom skins (lower-cased names, of customs) the server can't vouch for in the match host's copy,
// each with why: none for a host on this machine (its copy's record gave SkinVersions); on a host machine each skin its
// registration doesn't name in the server's version (SKINHOSTM: gmshost.Manager.MachineSkins). mt nil: where the game
// will run isn't known yet (createGame's lists are built before the placement), so a skin must be held by every host
// machine the game may be placed on (want: the region it is wanted in, gmshost.Manager.MachinesFor: the home region's
// machines, and the wanted region's besides, which StartIn tries first; a fallback lands at home).
func (s *Server) hostLacks(mt *gmshost.Match, want string, customs []content.Item) map[string]string {
	if s.Hosts == nil || len(customs) == 0 {
		return nil
	}
	var machines []string
	how := "it may run on the host machine %s, and "
	if mt != nil {
		site, _, _, _ := mt.Placement()
		if site == "" || site == gmshost.LocalSite {
			return nil
		}
		machines, how = []string{site}, "its match host runs on the host machine %s, and "
	} else {
		machines = s.Hosts.MachinesFor(want)
	}
	out := map[string]string{}
	for _, mach := range machines {
		held := s.Hosts.MachineSkins(mach)
		for _, it := range customs {
			name, version := strings.ToLower(it.Name), ""
			if v, ok := s.SkinVersions[name]; ok {
				version = hex.EncodeToString(v[:])
			}
			why := gmshost.MachineLacks(held, name, version)
			if why == "" {
				continue
			}
			why = fmt.Sprintf(how, mach) + why
			if prev, ok := out[name]; ok {
				why = prev + "; " + why
			}
			out[name] = why
		}
	}
	return out
}

// gameSkins are a game's CreateGame.Skins: the server's custom skins with its versions and Noun names, so the host
// manager never sends a host machine's host a skin that machine lacks (gmshost/skins.go rosterFor, SKINHOSTM).
func (s *Server) gameSkins() []gmshost.GameSkin {
	var out []gmshost.GameSkin
	for _, it := range s.customSkins() {
		k := gmshost.GameSkin{Name: strings.ToLower(it.Name), Asset: it.Asset}
		if v, ok := s.SkinVersions[k.Name]; ok {
			k.Version = hex.EncodeToString(v[:])
		}
		out = append(out, k)
	}
	return out
}

// guardPlayer is a human client of a game as the guard sees it.
type guardPlayer struct {
	conn   *Conn
	id     int64
	name   string
	viewer bool
}

// guardPlayers are players' humans still in the game (hg.mu taken here: their fields are the game's).
func guardPlayers(hg *hostedGame, players []*hostedPlayer) []guardPlayer {
	if hg != nil {
		hg.mu.Lock()
		defer hg.mu.Unlock()
	}
	var out []guardPlayer
	for _, hp := range players {
		if hp == nil || hp.removed {
			continue
		}
		out = append(out, guardPlayer{conn: hp.conn, id: hp.p.ID, name: hp.p.Name, viewer: hp.p.Team == SpectatorTeam})
	}
	return out
}

// skinRule is what the guard decided at one build of a game's lists (gameSkinGuard).
type skinRule struct {
	all   map[string]bool           // withheld from everyone: a host machine lacks it, or the everyone rule
	own   map[int64]map[string]bool // SKINFALL, by persona: the skins its own client lacks, withheld from it alone
	lacks map[int64][]string        // by persona: every custom skin its client lacks (sorted): RosterEntry.SkinsLacked
}

// lackingFor are the custom skins (lower-cased names) withheld from persona id's lists: everyone's and its own.
func (r skinRule) lackingFor(id int64) map[string]bool {
	if len(r.own[id]) == 0 {
		return r.all
	}
	out := maps.Clone(r.all)
	if out == nil {
		out = map[string]bool{}
	}
	for n := range r.own[id] {
		out[n] = true
	}
	return out
}

// fallbackTable is createGame's SkinFallback (SKINFALL): per custom skin the server offers (by name), its pairs from
// the host copy's table (SkinFallback), as asset ids. A skin without pairs, or with a pair the host would refuse (an
// id 0, an asset equal to its twin), is left out: it has no table, so the everyone rule applies to it. Nil when none.
func (s *Server) fallbackTable() []gmshost.SkinFallback {
	var out []gmshost.SkinFallback
	for _, it := range s.customSkins() {
		name := strings.ToLower(it.Name)
		pairs := s.SkinFallback[name]
		if len(pairs) == 0 {
			continue
		}
		f := gmshost.SkinFallback{Name: name}
		for _, p := range pairs {
			if p.AssetID == 0 || p.TwinID == 0 || p.AssetID == p.TwinID {
				f.Pairs = nil
				break
			}
			f.Pairs = append(f.Pairs, [2]uint32{p.AssetID, p.TwinID})
		}
		if len(f.Pairs) > 0 {
			out = append(out, f)
		}
	}
	return out
}

// setSkinTable records which skins createGame's table carries.
func (hg *hostedGame) setSkinTable(table []gmshost.SkinFallback) {
	if hg == nil {
		return
	}
	hg.mu.Lock()
	defer hg.mu.Unlock()
	hg.skinTable = nil
	for _, f := range table {
		if hg.skinTable == nil {
			hg.skinTable = map[string]bool{}
		}
		hg.skinTable[f.Name] = true
	}
}

// showsDefault says whether the game's match host can show custom skin name (lower case) as the shaper's default to a
// client that lacks it (SKINFALL): the skin's pairs are in createGame's table and the host names the feature (mt nil:
// not placed yet, so not known: gmshost's rosterFor decides for every roster it sends; a host that hasn't said hello
// yet doesn't name it). Else why not, for the log.
func (s *Server) showsDefault(hg *hostedGame, mt *gmshost.Match, name string) (bool, string) {
	inTable := false
	if hg != nil {
		hg.mu.Lock()
		inTable = hg.skinTable[name]
		hg.mu.Unlock()
	}
	switch {
	case !inTable:
		return false, "the host copy's fallback table has no pairs for it, so no client can be shown the default instead"
	case mt != nil && !mt.Supports(gmshost.FeatureSkinFall):
		return false, fmt.Sprintf("its match host doesn't name the %s feature (an older match host), so it can't show the "+
			"default instead", gmshost.FeatureSkinFall)
	}
	return true, ""
}

// gameSkinGuard is the guard at a game's list building (players: its human players and spectators; mt: the game's
// match, nil before it is placed). Per custom skin: withheld from everyone when the server can't vouch for the match
// host's copy (hostLacks); else, when the host can show it as the default (showsDefault), withheld only from each
// player whose own client lacks it (the others are shown the default); else withheld from everyone when one human
// client lacks it (SKINGUARD's everyone rule). Logged once per game, skin and client (hg nil: the services' tests,
// logged each time), with the counter once per game and kind.
func (s *Server) gameSkinGuard(hg *hostedGame, players []*hostedPlayer, mt *gmshost.Match) skinRule {
	rule := skinRule{all: map[string]bool{}, own: map[int64]map[string]bool{}, lacks: map[int64][]string{}}
	customs := s.customSkins()
	if len(customs) == 0 {
		return rule
	}
	gid, want := int64(0), ""
	if hg != nil {
		hg.mu.Lock()
		gid, want = hg.game.ID, hg.want
		hg.mu.Unlock()
	}
	var lines []string
	var fell, withheld, machine bool
	hostLack := s.hostLacks(mt, want, customs)
	humans := guardPlayers(hg, players)
	for _, it := range customs {
		name := strings.ToLower(it.Name)
		var lackers []guardPlayer
		var whys []string
		for _, p := range humans {
			if chk := s.holdsSkin(p.conn, name, skinTitle(it)); !chk.ok {
				lackers = append(lackers, p)
				whys = append(whys, chk.why)
				rule.lacks[p.id] = append(rule.lacks[p.id], name)
			}
		}
		if why, ok := hostLack[name]; ok {
			rule.all[name], machine = true, true
			if hg.logOnce("host|" + name) {
				lines = append(lines, fmt.Sprintf("skin guard: game %d: %s (%q) withheld from everyone in it: %s",
					gid, name, skinTitle(it), why))
			}
			continue
		}
		if len(lackers) == 0 {
			continue
		}
		ok, whyNot := s.showsDefault(hg, mt, name)
		if !ok {
			rule.all[name], withheld = true, true
			for i, p := range lackers {
				if hg.logOnce(fmt.Sprintf("%s|%d", name, p.id)) {
					lines = append(lines, fmt.Sprintf("skin fallback: game %d: %s (%q) withheld from everyone in it: %s lacks it: "+
						"%s; and %s", gid, name, skinTitle(it), p.words(), whys[i], whyNot))
				}
			}
			continue
		}
		fell = true
		newLacker := false
		for _, p := range lackers {
			if !p.viewer {
				if rule.own[p.id] == nil {
					rule.own[p.id] = map[string]bool{}
				}
				rule.own[p.id][name] = true
			}
			if hg.logOnce(fmt.Sprintf("fall|%s|%d", name, p.id)) {
				newLacker = true
			}
		}
		if newLacker {
			lines = append(lines, s.fallbackLine(gid, it, humans, lackers, whys))
		}
	}
	fall, all, mach := 0, 0, 0
	if fell && hg.logOnce("count|fall") {
		fall = 1
	}
	if (withheld || machine) && hg.logOnce("count|all") {
		all = 1
	}
	if machine && hg.logOnce("count|machine") {
		mach = 1
	}
	if fall+all+mach > 0 {
		lines = append(lines, s.skinStats.add(fall, all, mach, 0))
	}
	for _, l := range lines {
		s.Log.Logf("blaze", "   %s", l)
	}
	for id := range rule.lacks {
		sort.Strings(rule.lacks[id])
	}
	return rule
}

// fallbackLine is the operator's line for a skin the host shows as the default to the clients that lack it: who may
// get it in their list (the players whose client holds it) and who is shown the default.
func (s *Server) fallbackLine(gid int64, it content.Item, humans, lackers []guardPlayer, whys []string) string {
	lacks := map[int64]bool{}
	for _, p := range lackers {
		lacks[p.id] = true
	}
	var offered []string
	for _, p := range humans {
		if !p.viewer && !lacks[p.id] {
			offered = append(offered, fmt.Sprintf("%d %q", p.id, p.name))
		}
	}
	if len(offered) == 0 {
		offered = []string{"nobody"}
	}
	var shown, reasons []string
	for i, p := range lackers {
		shown = append(shown, p.words())
		reasons = append(reasons, fmt.Sprintf("%q: %s", p.name, whys[i]))
	}
	return fmt.Sprintf("skin fallback: game %d: %s (%q) offered to %s; shown as the default to %s (lack it: %s)", gid,
		strings.ToLower(it.Name), skinTitle(it), strings.Join(offered, ", "), strings.Join(shown, ", "),
		strings.Join(reasons, "; "))
}

// words names the client for a log line: `player 2000000002 "bravo"` (or spectator).
func (p guardPlayer) words() string {
	who := "player"
	if p.viewer {
		who = "spectator"
	}
	return fmt.Sprintf("%s %d %q", who, p.id, p.name)
}

// logOnce reports whether key wasn't logged for the game yet (and marks it); a nil game always logs.
func (hg *hostedGame) logOnce(key string) bool {
	if hg == nil {
		return true
	}
	hg.mu.Lock()
	defer hg.mu.Unlock()
	if hg.skinLogged[key] {
		return false
	}
	if hg.skinLogged == nil {
		hg.skinLogged = map[string]bool{}
	}
	hg.skinLogged[key] = true
	return true
}

// customSkinsIn are the custom skins (lower-cased names) a roster's lists offer or preselect.
func (s *Server) customSkinsIn(roster []gmshost.RosterEntry) map[string]bool {
	byAsset := map[string]string{}
	for _, it := range s.Content.CustomSkinItems() {
		byAsset[strings.ToLower(it.Asset)] = strings.ToLower(it.Name)
	}
	out := map[string]bool{}
	for _, e := range roster {
		for _, list := range e.Skins {
			for _, a := range list {
				if n, ok := byAsset[strings.ToLower(a)]; ok {
					out[n] = true
				}
			}
		}
		for _, a := range e.SavedSkins {
			if n, ok := byAsset[strings.ToLower(a)]; ok {
				out[n] = true
			}
		}
	}
	return out
}

// setSkinsInUse records the custom skins of the lists the game's start went out with.
func (hg *hostedGame) setSkinsInUse(in map[string]bool) {
	if hg == nil {
		return
	}
	hg.mu.Lock()
	hg.skinsInUse, hg.skinsFinal = in, true
	hg.mu.Unlock()
}

// clearSkinsInUse forgets them (a custom game's lobby builds its lists again).
func (hg *hostedGame) clearSkinsInUse() {
	if hg == nil {
		return
	}
	hg.mu.Lock()
	hg.skinsInUse, hg.skinsFinal = nil, false
	hg.mu.Unlock()
}

// missingSkins are those of skins (custom skin items) c's client doesn't hold, with the checks' answers.
func (s *Server) missingSkins(c *Conn, skins []content.Item) (titles []string, whys []string, tells []string) {
	for _, it := range skins {
		chk := s.holdsSkin(c, strings.ToLower(it.Name), skinTitle(it))
		if !chk.ok {
			titles = append(titles, skinTitle(it))
			whys = append(whys, strings.ToLower(it.Name)+": "+chk.why)
			tells = append(tells, chk.tell)
		}
	}
	return titles, whys, tells
}

// skinFix is the player's fix: Start-Client downloads the server's skins at the login (skin delivery hands out every
// one of names), else the packages are copied by hand; a client without the tunnel plays through Start-Client.
func (s *Server) skinFix(c *Conn, names []string) string {
	if c != nil && c.TunnelAddr() == nil {
		return "Play through Start-Client.exe, which tells the server which skins your copy has."
	}
	served := s.SkinServed != nil && len(names) > 0
	for _, n := range names {
		served = served && s.SkinServed(n)
	}
	if served {
		return "Start-Client downloads this server's skins when you log in: close the game and start it again with " +
			"Start-Client.exe, which installs them."
	}
	return "Copy this server's skin packages into the skins folder beside Start-Client.exe, then close the game and " +
		"start it again with Start-Client.exe, which installs them."
}

func lowerNames(items []content.Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = strings.ToLower(it.Name)
	}
	return out
}

// skinJoinRefused is the guard at a join into game gid (its name): once the game started, the custom skins in use there
// that its match host can't show the joiner as the default (showsDefault: a host without the feature, a skin without
// pairs in the game's table); false when the client holds them all (or none is in use), else true after the error
// reply was set (ErrMapFilesMissing, the map guard's), logged and told to the player. A joiner that lacks a skin the
// host shows as the default is let in (its verdict names what it holds: helloSkins).
func (s *Server) skinJoinRefused(r *Request, hg *hostedGame, gid int64, gname string) bool {
	customs := s.customSkins()
	if len(customs) == 0 {
		return false
	}
	what := "this game"
	if gname != "" {
		what = fmt.Sprintf("%q", gname)
	}
	me := personaOf(r.Conn)
	hg.mu.Lock()
	started := hg.custom == nil || hg.custom.started
	inUse, final, mt := hg.skinsInUse, hg.skinsFinal, hg.match
	hg.mu.Unlock()
	if !started {
		return false // a lobby: its lists are built again with the joiner
	}
	var need, shown []content.Item
	for _, it := range customs {
		name := strings.ToLower(it.Name)
		// the start's lists not recorded yet (being built): every custom skin counts, until they are
		if !inUse[name] && (final || mt == nil) {
			continue
		}
		if ok, _ := s.showsDefault(hg, mt, name); ok && mt != nil {
			shown = append(shown, it)
			continue
		}
		need = append(need, it)
	}
	if _, whys, _ := s.missingSkins(r.Conn, shown); len(whys) > 0 {
		s.Log.Logf("blaze", "   joinGame: game %d: player %d may join: its match host shows it the default for %s (skin fallback)",
			gid, me, strings.Join(whys, "; "))
	}
	titles, whys, _ := s.missingSkins(r.Conn, need)
	if len(titles) == 0 {
		if len(need) > 0 {
			s.Log.Logf("blaze", "   joinGame: game %d: player %d may join (skin guard: it holds the custom skins in use there: %s)",
				gid, me, strings.Join(lowerNames(need), ", "))
		}
		return false
	}
	s.Log.Logf("blaze", "   joinGame: game %d: player %d refused: a custom skin is in use there, and %s (skin guard); error reply "+
		"%#04x; %s", gid, me, strings.Join(whys, "; "), ErrMapFilesMissing, s.skinStats.add(0, 0, 0, 1))
	text := fmt.Sprintf("You can't join %s: it uses the custom skin %s, and your copy of Dawngate doesn't have it in this "+
		"server's version. %s", what, joinTitles(titles), s.skinFix(r.Conn, lowerNames(need)))
	conn := r.Conn
	r.After(func() { s.tellMap(conn, text) })
	r.Fail(ErrMapFilesMissing)
	return true
}

func joinTitles(t []string) string {
	switch len(t) {
	case 0:
		return ""
	case 1:
		return t[0]
	}
	return strings.Join(t[:len(t)-1], ", ") + " and " + t[len(t)-1]
}

// helloSkins answers gmshost's Events.HelloSkins (SKINFALL): the custom skins with a fallback table (SkinFallback)
// that the client behind a verifyHello holds in the server's version, for the host's helloVerdict (gmshost names only
// those of the game's table, and only to a host with the feature). The client is the claimed persona's Blaze
// connection behind the GMS address: the tunnel session's login (TunnelFlow), a direct login from the same IP (every
// loopback address counting as one), or for a host machine's match gateway (REGION5's away session, whose session
// hello names no skins) the persona's every login at home. Several connections (two clients of one account): only
// what each of them holds. None found: none (the host shows that connection the default for every skin).
func (s *Server) helloSkins(mt *gmshost.Match, v gmshost.VerifyHello) []string {
	if len(s.SkinFallback) == 0 {
		return nil
	}
	conns, how := s.helloConns(mt, v)
	titles := map[string]string{}
	for _, it := range s.customSkins() {
		titles[strings.ToLower(it.Name)] = skinTitle(it)
	}
	var held, lacks []string
	for name := range s.SkinFallback {
		ok := len(conns) > 0
		why := "no login of it found behind " + v.Addr
		for _, c := range conns {
			if chk := s.holdsSkin(c, name, titles[name]); !chk.ok {
				ok, why = false, chk.why
				break
			}
		}
		if ok {
			held = append(held, name)
		} else {
			lacks = append(lacks, name+": "+why)
		}
	}
	sort.Strings(held)
	sort.Strings(lacks)
	line := fmt.Sprintf("   match %d: verifyHello: %s (player %d, %s): holds %s", mt.ID, v.Addr, v.User, how, describeList(held))
	if len(lacks) > 0 {
		line += "; lacks " + strings.Join(lacks, "; ")
	}
	s.Log.Logf("blaze", "%s (skin fallback)", line)
	return held
}

// helloConns are the Blaze connections of persona v.User behind GMS address v.Addr (helloSkins), and how they were
// found.
func (s *Server) helloConns(mt *gmshost.Match, v gmshost.VerifyHello) ([]*Conn, string) {
	return s.helloConnsAt(v, s.gatedMatch(mt))
}

// helloConnsAt is helloConns for a match that runs on a host machine with a match gateway (away) or not.
func (s *Server) helloConnsAt(v gmshost.VerifyHello, away bool) ([]*Conn, string) {
	all := s.connsOf(v.User)
	if away { // REGION5: the away session's skins are its home session's
		return all, "its logins at home (a host machine's match gateway)"
	}
	ap, err := netip.ParseAddrPort(v.Addr)
	if err != nil {
		return nil, "a bad address"
	}
	var out []*Conn
	if s.TunnelFlow != nil {
		if id, flow := s.TunnelFlow(ap); flow {
			for _, c := range all {
				if t := c.TunnelAddr(); t != nil && t.Session == id {
					out = append(out, c)
				}
			}
			return out, "its tunnel session's login"
		}
	}
	from := ap.Addr().Unmap()
	for _, c := range all {
		if c.TunnelAddr() != nil {
			continue
		}
		if a := c.Addr(); a == from || a.IsLoopback() && from.IsLoopback() {
			out = append(out, c)
		}
	}
	return out, "its direct login"
}

func describeList(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}

// DescribeSkinGuard is the guard's start-up line: the rule, the versions it checks, the direct clients.
func (s *Server) DescribeSkinGuard() string {
	customs := s.customSkins()
	if len(customs) == 0 {
		return "skin guard: no custom skins offered"
	}
	var known, unknown []string
	for _, it := range customs {
		n := strings.ToLower(it.Name)
		if v, ok := s.SkinVersions[n]; ok {
			known = append(known, tunnel.InstalledSkin{Name: n, Version: v}.Name+" "+tunnel.InstalledSkin{Version: v}.Short())
		} else {
			unknown = append(unknown, n)
		}
	}
	line := "skin guard: a custom skin enters a player's lists when its own client holds the server's version; a client that " +
		"lacks it is shown the shaper's default skin (a skin without a fallback table, or a match host without the feature: " +
		"offered only when every client of the game holds it)"
	if len(known) > 0 {
		line += "; by version: " + strings.Join(known, ", ") + " (the host copy's record)"
	}
	if len(unknown) > 0 {
		line += "; no version known of " + strings.Join(unknown, ", ") + " (no record in the host copy): held only by clients " +
			"--trust-skins trusts"
	}
	line += fmt.Sprintf("; clients without the tunnel: --trust-skins %s", s.SkinTrust)
	if len(s.ClientSkins) > 0 {
		var parts []string
		for a, l := range s.ClientSkins {
			parts = append(parts, a.String()+": "+tunnel.SkinsWords(l))
		}
		sort.Strings(parts)
		line += "; TEST: --client-skins (a test aid) " + strings.Join(parts, "; ")
	}
	return line
}
