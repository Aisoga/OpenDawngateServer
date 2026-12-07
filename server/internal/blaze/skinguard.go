package blaze

// The skin guard. A custom skin is built into a player copy by Start-Client's setup (the server's delivered set and the
// player's own packages; a skin delivered at a login is installed only at Start-Client's next start), so a client in a
// game may lack a skin another player of that game could pick, and a client that draws a skin whose files it lacks may
// crash. So a custom skin is used in a game only when every human client of it holds the server's version:
//
//   - What a client holds: its tunnel session hello names its copy's skins with their versions (the copy's setup record,
//     read when the game started: tunnel.Addr.Skins); a Start-Client from before the guard, or one that names none,
//     holds none. A client without the tunnel holds what --client-skins names for its address (a test aid), else the
//     host copy's every skin when --trust-skins trusts its address, else none.
//   - The version: per skin, the hello's against the server's (SkinVersions: the host copy's record). A skin the
//     server knows no version of is held only by a trusted direct client.
//   - The lists (gameSkinGuard): when a game's shaper select lists are built (createGame's for a practice or matchmade
//     game, each lobby change's and the start's for a custom game), a custom skin that one human client of the game
//     (a player or a spectator) lacks is withheld from everyone in it: it enters nobody's list and a saved choice of it
//     falls back to the default (the account keeps the choice). Logged once per game and skin with the accounts that
//     lack it. A skin is withheld too when the game's match host runs (or may run) on a host machine whose
//     registration doesn't name it in the server's version (SKINHOSTM: hostLacks), logged with the machine.
//   - A later joiner (skinJoinRefused): once a game started (a matchmade or practice game from its creation, a custom
//     game from its start), a client that lacks a custom skin in its lists (skinsInUse: the host doesn't tell which
//     was picked, so every one offered counts) is refused, as the map guard refuses one without the map (the error
//     0x0131 and the System message). In a custom game's lobby a joiner is let in and the lists are built again.
//   - SkinsRequired (skins_required = on): join and queue are refused to a client that lacks any skin the server
//     offers, for operators who prefer "restart once" over "no skins this game".
//
// What a player sees of a withheld skin: nothing but the missing card on the skin page (no message: the guard has no
// notice that fits a skin someone else lacks); a refused join or queue: the map guard's error and System line.

import (
	"encoding/hex"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"sync"

	"dawngate/server/internal/content"
	"dawngate/server/internal/gmshost"
	"dawngate/server/internal/matchmaker"
	"dawngate/server/internal/setup/skinset"
	"dawngate/server/internal/tunnel"
)

// skinStats are the guard's counters for its log lines: games with a skin withheld, joins and queues refused.
type skinStats struct {
	mu                   sync.Mutex
	games, joins, queues int
}

func (st *skinStats) add(games, joins, queues int) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.games += games
	st.joins += joins
	st.queues += queues
	return fmt.Sprintf("the skin guard so far: %d game(s) with a skin withheld, %d join(s) and %d queue(s) refused",
		st.games, st.joins, st.queues)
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

// gameSkinGuard is the guard at a game's list building: the custom skins (lower-cased names) not every human client of
// the game (players: its players and spectators) holds in the server's version, or every one when the server can't
// vouch for the match host's copy (mt: the game's match, nil before it is placed). Each withheld skin is logged once
// per game with the accounts that lack it (hg nil: the services' tests, logged each time).
func (s *Server) gameSkinGuard(hg *hostedGame, players []*hostedPlayer, mt *gmshost.Match) map[string]bool {
	customs := s.customSkins()
	if len(customs) == 0 {
		return nil
	}
	gid, want := int64(0), ""
	if hg != nil {
		hg.mu.Lock()
		gid, want = hg.game.ID, hg.want
		hg.mu.Unlock()
	}
	lacking := map[string]bool{}
	var lines []string
	hostLack := s.hostLacks(mt, want, customs)
	humans := guardPlayers(hg, players)
	for _, it := range customs {
		name := strings.ToLower(it.Name)
		if why, ok := hostLack[name]; ok {
			lacking[name] = true
			if hg.logOnce("host|" + name) {
				lines = append(lines, fmt.Sprintf("skin guard: game %d: %s (%q) withheld from everyone in it: %s",
					gid, name, skinTitle(it), why))
			}
			continue
		}
		for _, p := range humans {
			chk := s.holdsSkin(p.conn, name, skinTitle(it))
			if chk.ok {
				continue
			}
			lacking[name] = true
			if hg.logOnce(fmt.Sprintf("%s|%d", name, p.id)) {
				who := "player"
				if p.viewer {
					who = "spectator"
				}
				lines = append(lines, fmt.Sprintf("skin guard: game %d: %s (%q) withheld from everyone in it: %s %d %q lacks it: %s",
					gid, name, skinTitle(it), who, p.id, p.name, chk.why))
			}
		}
	}
	if len(lacking) > 0 && hg.logOnce("game") {
		lines = append(lines, s.skinStats.add(1, 0, 0))
	}
	for _, l := range lines {
		s.Log.Logf("blaze", "   %s", l)
	}
	return lacking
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

// skinJoinRefused is the guard at a join into game gid (its name): with SkinsRequired every offered skin, else once the
// game started the custom skins in use there; false when the client holds them all (or none is in use), else true
// after the error reply was set (ErrMapFilesMissing, the map guard's), logged and told to the player.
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
	refuse := func(need []content.Item, titles, whys []string, rule, text string) bool {
		s.Log.Logf("blaze", "   joinGame: game %d: player %d refused: %s, and %s (skin guard); error reply %#04x; %s", gid, me, rule,
			strings.Join(whys, "; "), ErrMapFilesMissing, s.skinStats.add(0, 1, 0))
		text += " " + s.skinFix(r.Conn, lowerNames(need))
		conn := r.Conn
		r.After(func() { s.tellMap(conn, text) })
		r.Fail(ErrMapFilesMissing)
		return true
	}
	if s.SkinsRequired {
		if titles, whys, _ := s.missingSkins(r.Conn, customs); len(titles) > 0 {
			return refuse(customs, titles, whys, "this server requires its custom skins (--skins-required)",
				fmt.Sprintf("You can't join %s: this server requires its custom skins, and your copy of Dawngate doesn't have "+
					"%s in this server's version.", what, joinTitles(titles)))
		}
	}
	hg.mu.Lock()
	started := hg.custom == nil || hg.custom.started
	inUse, final, hasMatch := hg.skinsInUse, hg.skinsFinal, hg.match != nil
	hg.mu.Unlock()
	if !started {
		return false // a lobby: its lists are built again with the joiner
	}
	var need []content.Item
	for _, it := range customs {
		// the start's lists not recorded yet (being built): every custom skin counts, until they are
		if inUse[strings.ToLower(it.Name)] || (!final && hasMatch) {
			need = append(need, it)
		}
	}
	titles, whys, _ := s.missingSkins(r.Conn, need)
	if len(titles) == 0 {
		if len(need) > 0 {
			s.Log.Logf("blaze", "   joinGame: game %d: player %d may join (skin guard: it holds the custom skins in use there: %s)",
				gid, me, strings.Join(lowerNames(need), ", "))
		}
		return false
	}
	return refuse(need, titles, whys, "a custom skin is in use there",
		fmt.Sprintf("You can't join %s: it uses the custom skin %s, and your copy of Dawngate doesn't have it in this "+
			"server's version.", what, joinTitles(titles)))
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

// skinQueueRefused is SkinsRequired at a PvP queue request (ticket t: its owner and a party's members): each member
// must hold every offered skin. Otherwise the request gets ErrMapFilesMissing (the client's pop-up), each member who
// lacks one is told, and the owner too when the one who lacks it is another member.
func (s *Server) skinQueueRefused(r *Request, t *matchmaker.Ticket) bool {
	if !s.SkinsRequired {
		return false
	}
	customs := s.customSkins()
	if len(customs) == 0 {
		return false
	}
	ms := t.Data.(*mmSession)
	var out, others, whys []string
	for i, m := range ms.members {
		titles, why, _ := s.missingSkins(m.conn, customs)
		if len(titles) == 0 {
			continue
		}
		out = append(out, t.Players[i].Name)
		whys = append(whys, fmt.Sprintf("player %d: %s", t.Players[i].ID, strings.Join(why, "; ")))
		text := fmt.Sprintf("You can't queue: this server requires its custom skins, and your copy of Dawngate doesn't have %s "+
			"in this server's version. %s", joinTitles(titles), s.skinFix(m.conn, lowerNames(customs)))
		if i > 0 {
			others = append(others, t.Players[i].Name)
			text = fmt.Sprintf("%s's party can't queue with you: this server requires its custom skins, and your copy of Dawngate "+
				"doesn't have %s in this server's version. %s", t.Players[0].Name, joinTitles(titles), s.skinFix(m.conn, lowerNames(customs)))
		}
		conn := m.conn
		r.After(func() { s.tellMap(conn, text) })
	}
	if len(out) == 0 {
		return false
	}
	if len(others) > 0 {
		text := fmt.Sprintf("This server requires its custom skins, which the copies of %s don't have in this server's version; "+
			"they close the game and start it again with Start-Client.exe, which installs them.", strings.Join(others, ", "))
		owner := ms.members[0].conn
		r.After(func() { s.tellMap(owner, text) })
	}
	s.Log.Logf("blaze", "   matchmaking for %d refused: this server requires its custom skins (--skins-required), and %s "+
		"lack(s) them (%s) (skin guard); error reply %#04x; %s", t.Players[0].ID, strings.Join(out, ", "), strings.Join(whys, "; "),
		ErrMapFilesMissing, s.skinStats.add(0, 0, 1))
	r.Fail(ErrMapFilesMissing)
	return true
}

// DescribeSkinGuard is the guard's start-up line: the versions it checks, the direct clients, skins_required.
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
	line := "skin guard: a custom skin is offered in a game only when every client of it holds the server's version"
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
	if s.SkinsRequired {
		line += "; skins required: join and queue refused to a client without every one (--skins-required)"
	}
	return line
}
