package blaze

// HOME1: what the client's home page shows of the server (dgserver's home.json, internal/dgserver/home.go): the last
// finished matches and the open custom lobbies, both without player names (the website's rule). The results live in
// memory; since SITEDATA2 a start fills them from the stored match history (LoadRecentResults), so they survive a
// restart wherever the server keeps a history.

import (
	"sort"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// RecentResultsKept is how many finished matches RecentResults remembers.
const RecentResultsKept = 10

// RecentResult is one finished match without names: matchResult's mode, map, winner and length, and per team the
// humans' shapers and the bots.
type RecentResult struct {
	GameID int64
	// MatchID is the match's id in the match history (store.Match.ID, MHIST1); 0 when it wasn't stored (the store
	// refused it, or it had no seat).
	MatchID    int64
	Mode       string // gmshost.ModePvP, ModeCustom, ModePractice
	Kind       string // resultKind's: "PvP match", "Custom game", "Practice group", "Practice match"
	Level      string
	WinnerTeam int    // 1 or 2; anything else = no winner
	Reason     string // finishGame's: "guardian", "surrender", ...
	Duration   time.Duration
	At         time.Time
	Teams      [2]RecentTeam
	// Kills is the score of a map's own victory (MAPRULES5: a kill race, a time limit, sudden death): the teams' kills,
	// nil for any other end or when they aren't known
	Kills *[2]int64
	// Bindings is the Binding race's score (WINBIND-B: finishGame's bindings, each team's destructions of enemy
	// Bindings) when a map's own victory ended a match with a Binding race, else nil
	Bindings *[2]int
}

// RecentTeam is one team of a RecentResult.
type RecentTeam struct {
	// Shapers are its humans' shapers by the content's title (shaperTitle: "Fenmore"), in roster order; "" for a
	// human the host reported no result for.
	Shapers []string
	Bots    int
	// BotShapers are its bots' shapers by title (SITEDATA2), in seat order, from the seats the host reported
	// (seatStats); "" for a bot the host reported no shaper for, so there are at least Bots of them (more only when the
	// host reported more bot seats than the fill rule counts).
	BotShapers []string
}

// recentResults is a ring of the last RecentResultsKept results.
type recentResults struct {
	mu   sync.Mutex
	list []RecentResult // oldest first
}

func (r *recentResults) add(x RecentResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.list) >= RecentResultsKept {
		r.list = append(r.list[:0], r.list[len(r.list)-RecentResultsKept+1:]...)
	}
	r.list = append(r.list, x)
}

// recentResultOf drops the names of r and resolves its shapers; the bots' shapers come from seats, the match record's
// seats (historyRecord: the bots the host sent a seatStats for).
func recentResultOf(r matchResult, seats []store.MatchSeat, c *content.Content) RecentResult {
	x := RecentResult{GameID: r.GameID, Mode: r.Mode, Kind: r.Kind, Level: r.Level, WinnerTeam: r.WinnerTeam,
		Reason: r.Reason, Duration: r.Duration, At: r.At}
	if mapEndReason(r.Reason) && r.KillsKnown {
		k := r.Kills
		x.Kills = &k
	}
	if mapEndReason(r.Reason) && len(r.Bindings) == 2 { // WINBIND-B: the Binding race's score
		x.Bindings = &[2]int{r.Bindings[0], r.Bindings[1]}
	}
	for t := range x.Teams {
		x.Teams[t].Bots = r.Bots[t]
		x.Teams[t].Shapers = []string{}
	}
	for _, p := range r.Players {
		if p.Team != 1 && p.Team != 2 {
			continue
		}
		name := ""
		if p.Result {
			name = shaperTitle(p.Noun, c)
		}
		x.Teams[p.Team-1].Shapers = append(x.Teams[p.Team-1].Shapers, name)
	}
	x.Teams = botShapersOf(x.Teams, seats, c)
	return x
}

// botShapersOf sets each team's BotShapers from the bot seats (by seat), padded with "" up to the team's Bots.
func botShapersOf(teams [2]RecentTeam, seats []store.MatchSeat, c *content.Content) [2]RecentTeam {
	for t := range teams {
		teams[t].BotShapers = []string{}
	}
	for _, st := range seatOrder(seats) {
		if st.Bot && (st.Team == 1 || st.Team == 2) {
			teams[st.Team-1].BotShapers = append(teams[st.Team-1].BotShapers, shaperTitle(st.Noun, c))
		}
	}
	for t := range teams {
		for len(teams[t].BotShapers) < teams[t].Bots {
			teams[t].BotShapers = append(teams[t].BotShapers, "")
		}
	}
	return teams
}

// seatOrder is seats sorted by seat (a copy).
func seatOrder(seats []store.MatchSeat) []store.MatchSeat {
	out := append([]store.MatchSeat(nil), seats...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seat < out[j].Seat })
	return out
}

// RecentResultOfMatch is a stored match as the home page's results show it (SITEDATA2): what recentResultOf makes of
// the same match when it ends, read back from the history. The humans are its seats that aren't bots, by seat ("" for
// a shaper the store doesn't know); the bots are its bot seats, so a match stored by a host that sent no seatStats has
// none [assumed: every host since M18 sends them]. A map's own victory gives the teams' kills as the sum of their
// seats' kills (teamKillsLocked's sum) and the Binding race's score as MapRules.Destroyed.
func RecentResultOfMatch(m store.Match, c *content.Content) RecentResult {
	x := RecentResult{GameID: m.GameID, MatchID: m.ID, Mode: m.Mode, Kind: kindOfMatch(m.Kind), Level: m.Level,
		WinnerTeam: m.Winner, Reason: m.Reason, Duration: time.Duration(m.DurationMs) * time.Millisecond, At: m.Ended}
	var kills [2]int64
	for t := range x.Teams {
		x.Teams[t].Shapers = []string{}
	}
	for _, st := range seatOrder(m.Seats) {
		if st.Team != 1 && st.Team != 2 {
			continue
		}
		kills[st.Team-1] += st.Kills
		if st.Bot {
			x.Teams[st.Team-1].Bots++
		} else {
			x.Teams[st.Team-1].Shapers = append(x.Teams[st.Team-1].Shapers, shaperTitle(st.Noun, c))
		}
	}
	x.Teams = botShapersOf(x.Teams, m.Seats, c)
	if mapEndReason(m.Reason) {
		x.Kills = &kills
		if mr, err := store.ParseMapRules(m.MapRules); err == nil && mr.Destroyed != nil {
			b := *mr.Destroyed
			x.Bindings = &b
		}
	}
	return x
}

// kindOfMatch is a stored match's kind (store.Match.Kind, matchKind's) as resultKind names it.
func kindOfMatch(kind string) string {
	switch kind {
	case matchKindPvP:
		return kindPvP
	case matchKindCustom:
		return kindCustom
	case matchKindPracticeGroup:
		return kindPracticeGroup
	}
	return kindPractice
}

// LoadRecentResults fills the home page's results from the stored match history (SITEDATA2): the newest
// RecentResultsKept stored matches that ended with a result (not a game its players left, LeftGameReason: that one
// never reaches the ring), behind any result the ring already holds (a match that ended since the start), and none
// twice. Called once at the start, after the history's own setup; it returns how many it added. Without a store it
// adds none.
func (s *Server) LoadRecentResults() (int, error) {
	if s.Store == nil {
		return 0, nil
	}
	ms, err := s.Store.MatchesWhere(0, 0, RecentResultsKept, func(m store.Match) bool { return m.Reason != LeftGameReason })
	if err != nil {
		return 0, err
	}
	s.recent.mu.Lock()
	defer s.recent.mu.Unlock()
	have := map[int64]bool{}
	for _, x := range s.recent.list {
		if x.MatchID != 0 {
			have[x.MatchID] = true
		}
	}
	var old []RecentResult // oldest first, as the ring keeps them
	for i := len(ms) - 1; i >= 0; i-- {
		if !have[ms[i].ID] {
			old = append(old, RecentResultOfMatch(ms[i], s.Content))
		}
	}
	list := append(old, s.recent.list...)
	if len(list) > RecentResultsKept {
		list = list[len(list)-RecentResultsKept:]
	}
	added := len(list) - len(s.recent.list)
	s.recent.list = list
	return max(added, 0), nil
}

// RecentResults are the last finished matches with a host (at most RecentResultsKept, every mode), newest first.
func (s *Server) RecentResults() []RecentResult {
	s.recent.mu.Lock()
	defer s.recent.mu.Unlock()
	out := make([]RecentResult, len(s.recent.list))
	for i, x := range s.recent.list {
		for t := range x.Teams {
			x.Teams[t].Shapers = append([]string{}, x.Teams[t].Shapers...)
			x.Teams[t].BotShapers = append([]string{}, x.Teams[t].BotShapers...)
		}
		out[len(out)-1-i] = x
	}
	return out
}

// CustomLobby is one custom game the game browser lists.
type CustomLobby struct {
	GameID int64
	// Title is the game's name as its creator typed it, without the server's prefixes ("[Pass] ", "[Bots] ") and tags.
	Title      string
	Level      string
	Bots       bool   // bots fill the open seats when it starts (the creator's checkbox, or dgserver --custom-bots)
	Private    bool   // the browser's padlock: joining needs the password
	Started    bool   // its admin started it (the browser still lists it)
	Players    int    // the humans on its two teams
	Spectators int    // the others in it (Blaze team 2, SpectatorTeam)
	Mod        string // the title of the mod it is played with ("": none)
	Creator    string // its creator's name; the home page and the website show no names
	Seats      int    // the two teams' seats (TCAP × 2; the spectator team's don't count)
}

// CustomLobbies are the custom games the game browser lists (listedGames), by game id.
func (s *Server) CustomLobbies() []CustomLobby {
	var out []CustomLobby
	for _, lg := range s.listedGames() {
		g := lg.Game
		c := CustomLobby{GameID: g.ID, Level: s.gameLevel(g), Private: attrValue(g.Attrs, AttrPrivateMatch) == "1",
			Started: lg.State != GameStatePreGame, Seats: int(g.TeamCap) * min(len(g.TeamIDs), SpectatorTeam)}
		title := g.Name
		if l, ok := FindLevel(c.Level); ok && l.Label != "" {
			title = strings.TrimPrefix(title, l.Label)
		}
		if t, ok := strings.CutPrefix(title, BotFillPrefix); ok {
			title, c.Bots = t, true
		}
		c.Title = title
		if hg := s.hosted.get(g.ID); hg != nil {
			hg.mu.Lock()
			c.Bots = c.Bots || hg.fillTeams > 0
			c.Started = c.Started || hg.custom.started
			if hg.mod != nil {
				c.Mod = hg.mod.Title
			}
			if len(hg.custom.admins) > 0 {
				if hp := hg.playerLocked(hg.custom.admins[0]); hp != nil {
					c.Creator = hp.p.Name
				}
			}
			hg.mu.Unlock()
		}
		for _, p := range lg.Players {
			if p.Team >= 0 && p.Team < SpectatorTeam {
				c.Players++
			} else {
				c.Spectators++
			}
		}
		out = append(out, c)
	}
	return out
}
