package blaze

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"dawngate/server/internal/mods"
)

// The create dialog's mod over the UI channel (MOD4: the create dialog's mod). The
// dialog's class (MOD7) asks which mods this player may pick and, at confirm, names the pick before the game's own
// create goes out; the server keeps it per player for that player's next custom game's create within
// CreatePickTTL, once. The channel and the Blaze connection are separate, so the class waits for the
// custom.createOptions echo before it confirms; a pick that arrives late, or never, only means a game without a mod
// (nothing that can't be undone rests on the order: ui-channel.md "Security").
//
//   - custom.mods {} -> the event custom.mods {"mods": [{id, title, lines, maps, ownMaps}]}: the offered custom mods
//     (--custom-mods) this player's client may play (holdsMod on its Blaze connection; the map is checked again at the
//     create), by id; maps (MOD7) are the name tags of the maps this server offers to custom games that the mod may be
//     played on ("sm" The Dawngate, "mm", a maps folder's, and its own maps' tags), so the dialog greys a mod the
//     picked map doesn't allow; ownMaps (MODMAPS) are the maps the mod brings, [{tag, name}] (name: the display
//     name), which the dialog adds to its map dropdown while the mod is picked.
//   - custom.setCreateOptions {"mod": "<id>" | "", "map": "<tag>" | ""} -> the event custom.createOptions {"mod",
//     "map"}: the pick kept ("" clears it). map (MODMAPS) is "" or the tag of one of that mod's own maps, which the
//     game is then played on (the dialog adds no name tag for it). An id that isn't an offered custom mod, or a map
//     that isn't one of the picked mod's own (another mod's map, a map without a mod), is refused: the answer is the
//     unchanged state. Every call is answered, also a repeated one (as guided.set).

// The calls and events.
const (
	CallCustomMods             = "custom.mods"
	EventCustomMods            = "custom.mods"
	CallCustomSetCreateOptions = "custom.setCreateOptions"
	EventCustomCreateOptions   = "custom.createOptions"
)

// CreatePickTTL is how long a pick waits for its player's create [our choice]: the dialog sends it right before its
// confirm, so a pick older than this belongs to a dialog that was closed.
const CreatePickTTL = 60 * time.Second

// CustomModsState is custom.mods' data.
type CustomModsState struct {
	Mods []CustomMod `json:"mods"`
}

// CustomMod is one mod of custom.mods: lobby.state's fields and the maps it may be played on here (MOD7).
type CustomMod struct {
	LobbyMod
	// Maps are the name tags (PlayableLevel.Tag) of the maps a custom game here may be played on (customLevelOffered,
	// or the mod's own) that the mod allows, in PlayableLevels' order; [] when none.
	Maps []string `json:"maps"`
	// OwnMaps are the maps the mod brings (MODMAPS), in its order; left out when none (a mod of MOD7's kind).
	OwnMaps []CustomOwnMap `json:"ownMaps,omitempty"`
}

// CustomOwnMap is a map a mod brings, for the create dialog's map dropdown: its tag (the pick's map) and its name.
type CustomOwnMap struct {
	Tag  string `json:"tag"`
	Name string `json:"name"`
}

// customOwnMaps are pm's own maps for custom.mods.
func customOwnMaps(pm *mods.PlayableMod) []CustomOwnMap {
	out := []CustomOwnMap{}
	for _, o := range pm.OwnMaps {
		out = append(out, CustomOwnMap{Tag: o.Tag, Name: o.Display})
	}
	return out
}

// customModMaps are the tags of the maps a custom game on this server may be played on that pm allows (its own maps
// among them).
func (s *Server) customModMaps(pm *mods.PlayableMod) []string {
	tags := []string{}
	for _, l := range PlayableLevels {
		if !s.customLevelOffered(l.Name) && !strings.EqualFold(l.Mod, pm.ID) {
			continue
		}
		if _, ok := pm.Allows(l.Name); ok {
			tags = append(tags, l.Tag)
		}
	}
	return tags
}

// CreateOptionsState is custom.createOptions' data: the mod kept for the player's next create ("" none) and the map
// of the mod's own it is played on (left out when none: the map the game's name picks).
type CreateOptionsState struct {
	Mod string `json:"mod"`
	Map string `json:"map,omitempty"`
}

// createPicks are the players' kept picks (by persona).
type createPicks struct {
	mu sync.Mutex
	m  map[int64]createPick
}

type createPick struct {
	mod string
	mp  string // the tag of one of the mod's own maps ("" none)
	at  time.Time
}

// attachModCalls registers the create dialog's calls (AttachUI).
func (s *Server) attachModCalls() {
	s.UI.Handle(CallCustomMods, func(user int64, _ json.RawMessage) error { return s.customModsCall(user) })
	s.UI.Handle(CallCustomSetCreateOptions, s.setCreateOptions)
}

// customModsCall answers custom.mods with the mods user may pick.
func (s *Server) customModsCall(user int64) error {
	var c *Conn
	if cs := s.connsOf(user); len(cs) > 0 {
		c = cs[0]
	}
	st := CustomModsState{Mods: []CustomMod{}}
	for _, pm := range s.customMods() {
		if c != nil && s.holdsMod(c, pm).ok {
			st.Mods = append(st.Mods, CustomMod{LobbyMod: *lobbyMod(pm), Maps: s.customModMaps(pm),
				OwnMaps: customOwnMaps(pm)})
		}
	}
	s.UI.Send(user, EventCustomMods, st)
	return nil
}

// setCreateOptions is custom.setCreateOptions: the pick is kept for user's next custom create (or cleared); a refused
// one keeps the last.
func (s *Server) setCreateOptions(user int64, args json.RawMessage) error {
	var a struct {
		Mod *string `json:"mod"`
		Map string  `json:"map"`
	}
	answer := func() {
		mod, mp := s.peekCreatePick(user)
		s.UI.Send(user, EventCustomCreateOptions, CreateOptionsState{Mod: mod, Map: mp})
	}
	if err := json.Unmarshal(args, &a); err != nil || a.Mod == nil {
		answer()
		return errors.New("no mod in the arguments")
	}
	id := *a.Mod
	mp := ""
	if id != "" {
		pm := s.offeredMod(id)
		if pm == nil || !pm.Custom {
			answer()
			return errors.New("not a mod this server offers to custom games")
		}
		if a.Map != "" {
			o, ok := pm.OwnMap(a.Map)
			if !ok || !strings.EqualFold(o.Tag, a.Map) {
				answer()
				return errors.New("not a map of the picked mod's own")
			}
			mp = o.Tag
		}
	} else if a.Map != "" {
		answer()
		return errors.New("a mod's map without its mod")
	}
	p := &s.picks
	p.mu.Lock()
	if p.m == nil {
		p.m = map[int64]createPick{}
	}
	if id == "" {
		delete(p.m, user)
	} else {
		p.m[user] = createPick{mod: id, mp: mp, at: s.Now()}
	}
	p.mu.Unlock()
	answer()
	return nil
}

// peekCreatePick is user's kept pick, "" when none or it is too old: the mod and the map of its own.
func (s *Server) peekCreatePick(user int64) (mod, mp string) {
	p := &s.picks
	p.mu.Lock()
	defer p.mu.Unlock()
	k, ok := p.m[user]
	if !ok || s.Now().Sub(k.at) > CreatePickTTL {
		return "", ""
	}
	return k.mod, k.mp
}

// takeCreatePick is user's kept pick for its create, used up ("" when none or too old).
func (s *Server) takeCreatePick(user int64) (mod, mp string) {
	mod, mp = s.peekCreatePick(user)
	p := &s.picks
	p.mu.Lock()
	delete(p.m, user)
	p.mu.Unlock()
	return mod, mp
}
