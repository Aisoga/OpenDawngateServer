package blaze

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"

	"dawngate/server/internal/content"
	"dawngate/server/internal/store"
)

// The website's loadout editor, the server side (LOADWEB1).
// The website (internal/site, /api/site/account/loadouts and savepage, through dgserver's siteData) reads with
// WebLoadouts what the editor draws: the account's perk pages as stored, the page limit, whether the account is in the
// game now, and the catalog of Spiritstones (perk shapes) and Sparks (gems) with the account's owned counts, their
// outlines and socket positions (content.Perk.Outline, SocketAt) and their stats. SaveWebPage stores one page the
// account has, checked as the game's updatePerkPage checks it (checkPerkPage) and more: the shapes stay on the board
// and don't overlap (content.Perk.Place, in quarter cells), every Spark fits its socket's colour, the name is what the
// perk screen's field accepts. While the account has a game session the editor only reads: the client loads its pages
// at login only (getCompleteData's PERK) and saves whole pages from its own copy (updatePerkPage), so a page changed
// under a running client would show wrong there and be overwritten by its next save.

// WebLoadoutsFormat is the format of the read's answer: a page checks it, and a change that breaks a page raises it.
const WebLoadoutsFormat = 1

// PageNameMax is the longest page name in UTF-16 code units: the perk screen's name field cuts its text at
// mLoadoutNameLength 24 (Perks.gfx _OnLoadoutNameChange; the game never calls SetLoadoutNameLength).
const PageNameMax = 24

// The read-only reasons of the read's answer (WebLoadouts.ReadOnly; "" = editable).
const (
	ReadOnlyInGame     = "inGame"     // the account has a game session now
	ReadOnlyNoOutlines = "noOutlines" // the content file has no Spiritstone outlines (rebuild it with --make-content)
)

// WebLoadouts is the read's answer.
type WebLoadouts struct {
	OK        bool      `json:"ok"`
	Format    int       `json:"format"`
	InGame    bool      `json:"inGame"`
	Editable  bool      `json:"editable"`
	ReadOnly  string    `json:"readOnly"`
	PageLimit uint32    `json:"pageLimit"`
	Board     WebBoard  `json:"board"`
	Pages     []WebPage `json:"pages"` // the shared pages, which every shaper can use
	// Shapers are the shapers' own pages (M45), by the shapers' names; absent with --shaper-pages 0. One nobody saved
	// yet is empty at version 1; savepage takes its id like any other.
	Shapers []WebShaper `json:"shapers,omitempty"`
	Stones  []WebStone  `json:"spiritstones"`
	Sparks  []WebSpark  `json:"sparks"`
	// Art is the pictures' scale and the empty sockets (LOADWEB4); nil (absent) when the server serves no loadout
	// pictures. A stone's or Spark's own picture fields are absent where it has none.
	Art *WebArt `json:"art,omitempty"`
}

// WebArt is what the read says about the loadout pictures (LOADWEB4): the board pictures' and sockets' scale and each
// socket colour's empty socket (red, green, blue, any; a colour without a picture is left out).
type WebArt struct {
	CellPixels int               `json:"cellPixels"`
	Sockets    map[string]string `json:"sockets"`
}

// WebBoard is the board's size and the page's limits.
type WebBoard struct {
	Columns   int `json:"columns"`
	Rows      int `json:"rows"`
	MaxShapes int `json:"maxShapes"`
	NameMax   int `json:"nameMax"`
}

// WebPage is one perk page as stored, with its stats and what a save of it as it is would refuse.
type WebPage struct {
	ID       uint32     `json:"id"`
	Name     string     `json:"name"`
	Version  uint32     `json:"version"`
	Shapes   []WebShape `json:"shapes"`
	Stats    WebStats   `json:"stats"`
	Problems []string   `json:"problems"`
}

// WebShaper is one shaper with its own pages, by slot.
type WebShaper struct {
	ID    uint32    `json:"id"`
	Name  string    `json:"name"`
	Pages []WebPage `json:"pages"`
}

// WebShape is a placed Spiritstone; WebGem a Spark in its socket.
type WebShape struct {
	ID       uint32   `json:"id"`
	Cell     uint8    `json:"cell"`
	Rotation uint8    `json:"rotation"`
	Gems     []WebGem `json:"gems"`
}

type WebGem struct {
	ID     uint32 `json:"id"`
	Socket uint8  `json:"socket"`
}

// WebStats is what a page gives (PageStats: the client's LoadoutManager_ComputePageStats).
type WebStats struct {
	Attributes []WebStat `json:"attributes"`
	Modifiers  []string  `json:"modifiers"`
}

// WebStat is one summed attribute: its name, the op and the value (rounded to 0.001 as the client sums).
type WebStat struct {
	ID    string  `json:"id"`
	Op    string  `json:"op"`
	Value float64 `json:"value"`
}

// WebStone is a Spiritstone of the catalog.
type WebStone struct {
	ID          uint32                  `json:"id"`
	Name        string                  `json:"name"`
	Title       string                  `json:"title"`
	ShortName   string                  `json:"shortName"`
	Description string                  `json:"description"`
	Category    string                  `json:"category"`
	MaxOwnable  uint32                  `json:"maxOwnable"`
	Owned       uint32                  `json:"owned"`
	Area        float64                 `json:"area"`
	Outline     [][][2]float32          `json:"outline"`
	Sockets     []WebSocket             `json:"sockets"`
	Attributes  []content.PerkAttribute `json:"attributes"`
	Modifiers   []string                `json:"modifiers"`
	// Passives are the game's lines for Modifiers (LOADWEB7: "Unique Passive - Hoplite: …", under the page's
	// statistics and in the stone's tooltip), absent when the content file has none.
	Passives []content.PerkPassive `json:"passives,omitempty"`
	// Icon is the list's picture (PerkShape.inventoryIcon, 64 x 64), Board the board's picture (its Shape's
	// texture, CellPixels per cell of the outline's box, drawn over the unturned box and turned with the stone):
	// addresses on the website (LOADWEB4), absent without.
	Icon  string `json:"icon,omitempty"`
	Board string `json:"board,omitempty"`
}

// WebSocket is one socket of a Spiritstone: its colour and its position in the stone's own cells.
type WebSocket struct {
	Colour string  `json:"colour"`
	X      float32 `json:"x"`
	Y      float32 `json:"y"`
}

// WebSpark is a Spark of the catalog.
type WebSpark struct {
	ID          uint32                  `json:"id"`
	Name        string                  `json:"name"`
	Title       string                  `json:"title"`
	ShortName   string                  `json:"shortName"`
	Description string                  `json:"description"`
	Colour      string                  `json:"colour"`
	MaxOwnable  uint32                  `json:"maxOwnable"`
	Owned       uint32                  `json:"owned"`
	Attributes  []content.PerkAttribute `json:"attributes"`
	Modifiers   []string                `json:"modifiers"`
	// Passives as a Spiritstone's (none in build 854: no Spark has a modifier).
	Passives []content.PerkPassive `json:"passives,omitempty"`
	// Icon is the Spark's picture in the Sparks list (Gem.texture, 64 x 64: the round gem), Symbol the glyph the
	// board draws on a socketed Spark (Gem.gemIcon, 64 x 64, transparent around it): addresses on the website
	// (LOADWEB4), absent without.
	Icon   string `json:"icon,omitempty"`
	Symbol string `json:"symbol,omitempty"`
}

// WebRefusal is a refusal of the read or the save: the HTTP status, the player's text, the request member it names
// ("" none) and, for a page the checks refuse, every problem found.
type WebRefusal struct {
	Status   int
	Text     string
	Field    string
	Problems []string
}

func (e *WebRefusal) Error() string { return e.Text }

// The refusals' texts.
const (
	webNoEditor   = "This server has no loadout editor (it runs without the game's content)."
	webNoOutlines = "This server can't check where Spiritstones go: its content file has no outlines (its operator rebuilds it)."
	webInGame     = "You are logged in to the game. Log out of the game to edit your Loadouts here."
	webNoAccount  = "Your account could not be read just now. Please try again later."
	webStoreFail  = "The page could not be saved just now. Please try again later."
)

// InGame reports whether the account has a Blaze session now: from its login (Authentication::login, sessionStarted)
// until its logout or its connection closes.
func (s *Server) InGame(userID int64) bool {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	return len(s.live.byUser[userID]) > 0
}

// webReady is nil when the server can serve the editor (content and a store), else the refusal.
func (s *Server) webReady() *WebRefusal {
	if s.Content.Empty() || s.Store == nil {
		return &WebRefusal{Status: 503, Text: webNoEditor}
	}
	return nil
}

// WebLoadouts is the read for the account userID. An account that isn't in the game gets first what its game login
// would give it (grant, withhold, ensurePages: the start items, the withheld items' removal, its perk pages), so an
// account made on the website and never logged in to the game has its pages too; each step changes nothing when
// nothing is due. While the account is in the game nothing is changed and the answer is read-only.
func (s *Server) WebLoadouts(userID int64) (WebLoadouts, *WebRefusal) {
	if r := s.webReady(); r != nil {
		return WebLoadouts{}, r
	}
	a, ok := s.Store.Account(userID)
	if !ok {
		return WebLoadouts{}, &WebRefusal{Status: 500, Text: webNoAccount}
	}
	inGame := s.InGame(userID)
	if !inGame {
		a = s.ensurePages(s.withhold(s.grant(a)))
	}
	out := WebLoadouts{OK: true, Format: WebLoadoutsFormat, InGame: inGame, PageLimit: s.pageLimit(),
		Board: WebBoard{Columns: content.BoardColumns, Rows: content.BoardRows, MaxShapes: PerkBoardCells, NameMax: PageNameMax},
		Pages: []WebPage{}, Stones: []WebStone{}, Sparks: []WebSpark{}}
	switch {
	case inGame:
		out.ReadOnly = ReadOnlyInGame
	case !s.Content.HasPerkOutlines():
		out.ReadOnly = ReadOnlyNoOutlines
	}
	out.Editable = out.ReadOnly == ""
	for _, p := range store.SharedPages(a.PerkPages) {
		out.Pages = append(out.Pages, s.webPage(p, a))
	}
	if s.Policy.ShaperPages > 0 {
		shapers, _ := pageShapers(s.Content)
		for _, it := range shapers {
			ws := WebShaper{ID: it.CatalogID, Name: pageShaperTitle(it), Pages: []WebPage{}}
			for _, p := range s.shaperPages(a, it) {
				ws.Pages = append(ws.Pages, s.webPage(p, a))
			}
			out.Shapers = append(out.Shapers, ws)
		}
	}
	out.Art = s.webArt()
	for _, p := range s.Content.Perks {
		if !s.Content.PerkListed(p) {
			continue
		}
		it, _ := s.Content.Item(p.CatalogID)
		switch p.Kind {
		case content.KindShape:
			st := WebStone{ID: p.CatalogID, Name: p.Name, Title: it.Title, ShortName: p.ShortName, Description: p.Description,
				Category: p.Category, MaxOwnable: it.MaxOwnable, Owned: ownedCount(a, s.Content, p.CatalogID), Area: p.Area(),
				Outline: p.Outline, Sockets: []WebSocket{}, Attributes: p.Attributes, Modifiers: p.Modifiers,
				Passives: p.Passives, Icon: s.loadoutArt(content.StoneIconFile(p.Name))}
			if p.Shape != "" {
				st.Board = s.loadoutArt(content.BoardFile(p.Shape))
			}
			for i, colour := range p.Sockets {
				ws := WebSocket{Colour: colour}
				if i < len(p.SocketAt) {
					ws.X, ws.Y = p.SocketAt[i][0], p.SocketAt[i][1]
				}
				st.Sockets = append(st.Sockets, ws)
			}
			if st.Outline == nil {
				st.Outline = [][][2]float32{}
			}
			if st.Attributes == nil {
				st.Attributes = []content.PerkAttribute{}
			}
			if st.Modifiers == nil {
				st.Modifiers = []string{}
			}
			out.Stones = append(out.Stones, st)
		case content.KindGem:
			sp := WebSpark{ID: p.CatalogID, Name: p.Name, Title: it.Title, ShortName: p.ShortName, Description: p.Description,
				Colour: p.Category, MaxOwnable: it.MaxOwnable, Owned: ownedCount(a, s.Content, p.CatalogID),
				Attributes: p.Attributes, Modifiers: p.Modifiers, Passives: p.Passives, Icon: s.loadoutArt(content.SparkIconFile(p.Name)),
				Symbol: s.loadoutArt(content.SparkSymbolFile(p.Name))}
			if sp.Attributes == nil {
				sp.Attributes = []content.PerkAttribute{}
			}
			if sp.Modifiers == nil {
				sp.Modifiers = []string{}
			}
			out.Sparks = append(out.Sparks, sp)
		}
	}
	return out, nil
}

// loadoutArt is a loadout picture's address on the website ("" without: Server.LoadoutArt nil or the file not served).
func (s *Server) loadoutArt(file string) string {
	if s.LoadoutArt == nil {
		return ""
	}
	return s.LoadoutArt(file)
}

// webArt is the read's art member: nil when the website serves no loadout picture at all (an older content file, a
// server without the pictures), so the editor draws outlines only.
func (s *Server) webArt() *WebArt {
	if s.LoadoutArt == nil {
		return nil
	}
	have := false
	for _, f := range s.Content.LoadoutArt() {
		if s.LoadoutArt(f.File) != "" {
			have = true
			break
		}
	}
	if !have {
		return nil
	}
	a := &WebArt{CellPixels: content.BoardCellPixels, Sockets: map[string]string{}}
	for _, colour := range []string{"red", "green", "blue", content.SocketAny} {
		if u := s.LoadoutArt(content.SocketFile(colour)); u != "" {
			a.Sockets[colour] = u
		}
	}
	return a
}

// webPage is a stored page as the read gives it: its shapes, its stats and the problems a save of it would meet.
func (s *Server) webPage(p store.PerkPage, a store.Account) WebPage {
	wp := WebPage{ID: p.ID, Name: p.Name, Version: p.Version, Shapes: []WebShape{}, Problems: []string{}}
	for _, sh := range p.Shapes {
		ws := WebShape{ID: sh.ID, Cell: sh.Cell, Rotation: sh.Rotation, Gems: []WebGem{}}
		for _, g := range sh.Gems {
			ws.Gems = append(ws.Gems, WebGem{ID: g.ID, Socket: g.Socket})
		}
		wp.Shapes = append(wp.Shapes, ws)
	}
	wp.Stats = webStats(s.Content, p)
	if s.Content.HasPerkOutlines() {
		wp.Problems = append(wp.Problems, webPageProblems(p, a, s.Content)...)
	}
	return wp
}

// webStats is PageStats by names, the values in units.
func webStats(c *content.Content, p store.PerkPage) WebStats {
	st := PageStats(c, p)
	out := WebStats{Attributes: []WebStat{}, Modifiers: []string{}}
	for _, at := range st.Attributes {
		out.Attributes = append(out.Attributes, WebStat{ID: content.AttributeName(at.Attribute), Op: content.OpName(at.Op),
			Value: float64(at.Milli) / 1000})
	}
	out.Modifiers = append(out.Modifiers, st.Modifiers...)
	return out
}

// webPageProblems is every reason a web save refuses the page's content, as the player reads it (none = it can be
// saved). The rules: at most 16 Spiritstones; each one a Spiritstone of this server's catalog, at a cell 0-15 with a
// rotation 0-3, inside the board and overlapping no other (in quarter cells, content.Perk.Place); each Spark a Spark
// of the catalog in a socket the stone has, one per socket, of the socket's colour (or the socket takes any); no more
// of an item on the page than the account owns (an alwaysOwned item: its maximum). The game's own check
// (checkPerkPage) asks the same but the board and the colours; SaveWebPage runs it too.
func webPageProblems(p store.PerkPage, a store.Account, c *content.Content) []string {
	var out []string
	if len(p.Shapes) > PerkBoardCells {
		out = append(out, fmt.Sprintf("A page holds at most %d Spiritstones (this one has %d).", PerkBoardCells, len(p.Shapes)))
	}
	used := map[uint32]uint32{}
	var order []uint32
	count := func(id uint32) {
		if used[id] == 0 {
			order = append(order, id)
		}
		used[id]++
	}
	covered := map[int]int{} // quarter -> the shape (1-based) that covers it
	for i, sh := range p.Shapes {
		n := i + 1
		count(sh.ID)
		perk, ok := c.Perk(sh.ID)
		if !ok || perk.Kind != content.KindShape {
			out = append(out, fmt.Sprintf("Spiritstone %d: %d is not a Spiritstone on this server.", n, sh.ID))
			for _, g := range sh.Gems {
				count(g.ID)
			}
			continue
		}
		name := perkTitle(c, perk)
		if sh.Cell >= PerkBoardCells || sh.Rotation > PerkMaxRotation {
			out = append(out, fmt.Sprintf("Spiritstone %d (%s): cell %d and rotation %d aren't on the board (cells 0 to 15, rotations 0 to 3).",
				n, name, sh.Cell, sh.Rotation))
		} else if pl, ok := perk.Place(sh.Cell, sh.Rotation); !ok {
			out = append(out, fmt.Sprintf("Spiritstone %d (%s): its outline is unknown.", n, name))
		} else {
			if !pl.OnBoard {
				out = append(out, fmt.Sprintf("Spiritstone %d (%s) doesn't fit on the board at cell %d, rotation %d.", n, name,
					sh.Cell, sh.Rotation))
			}
			hit := 0
			for _, q := range pl.Quarters {
				if other := covered[q]; other != 0 && hit == 0 {
					hit = other
				} else if other == 0 {
					covered[q] = n
				}
			}
			if hit != 0 {
				otherName := "?"
				if o, ok := c.Perk(p.Shapes[hit-1].ID); ok {
					otherName = perkTitle(c, o)
				}
				out = append(out, fmt.Sprintf("Spiritstone %d (%s) overlaps Spiritstone %d (%s).", n, name, hit, otherName))
			}
		}
		filled := map[uint8]bool{}
		for _, g := range sh.Gems {
			count(g.ID)
			gem, ok := c.Perk(g.ID)
			switch {
			case int(g.Socket) >= len(perk.Sockets):
				out = append(out, fmt.Sprintf("Spiritstone %d (%s) has no socket %d.", n, name, g.Socket))
			case filled[g.Socket]:
				out = append(out, fmt.Sprintf("Spiritstone %d (%s): socket %d holds two Sparks.", n, name, g.Socket))
			case !ok || gem.Kind != content.KindGem:
				out = append(out, fmt.Sprintf("Spiritstone %d (%s), socket %d: %d is not a Spark on this server.", n, name,
					g.Socket, g.ID))
			case perk.Sockets[g.Socket] != content.SocketAny && perk.Sockets[g.Socket] != gem.Category:
				out = append(out, fmt.Sprintf("Spiritstone %d (%s): socket %d takes a %s Spark, not %s (%s).", n, name, g.Socket,
					perk.Sockets[g.Socket], perkTitle(c, gem), gem.Category))
			}
			filled[g.Socket] = true
		}
	}
	for _, id := range order {
		have := ownedCount(a, c, id)
		if used[id] <= have {
			continue
		}
		what := fmt.Sprint(id)
		if perk, ok := c.Perk(id); ok {
			what = perkTitle(c, perk)
		}
		out = append(out, fmt.Sprintf("%s: %d on this page, you own %d.", what, used[id], have))
	}
	return out
}

// perkTitle is the name a player knows a perk by: its item's title, else its asset name.
func perkTitle(c *content.Content, p content.Perk) string {
	if it, ok := c.Item(p.CatalogID); ok && it.Title != "" {
		return it.Title
	}
	return p.Name
}

// CheckPageName returns the name as stored and "" when the perk screen's field would hold it, else the refusal's
// text: spaces at either end are dropped (the field drops leading spaces as they are typed and a trailing one at
// submit), then 1 to PageNameMax UTF-16 code units, no control characters. An empty name is our refusal [the client's
// handling of an empty submit wasn't read].
func CheckPageName(name string) (string, string) {
	name = strings.TrimSpace(name)
	n := len(utf16.Encode([]rune(name)))
	if n == 0 || n > PageNameMax {
		return name, fmt.Sprintf("A page's name has 1 to %d characters.", PageNameMax)
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return name, "A page's name can't hold control characters."
		}
	}
	return name, ""
}

// SaveWebPage stores page p (its ID, Name and Shapes; Version is the version the editor loaded) for the account
// userID from the website, in one store transaction: refused while the account is in the game (checked before and
// again inside the transaction), for a page the account doesn't have (no page is made here), for a version other than
// the stored one (the page changed since the editor read it), for a name the perk screen wouldn't hold, and for
// content webPageProblems or checkPerkPage refuses. The stored page keeps its status, gets the trimmed name and the
// stored version + 1, so the client's next login (getCompleteData) shows it. It returns the page as the read gives it.
func (s *Server) SaveWebPage(userID int64, p store.PerkPage) (WebPage, *WebRefusal) {
	if r := s.webReady(); r != nil {
		return WebPage{}, r
	}
	if !s.Content.HasPerkOutlines() {
		return WebPage{}, &WebRefusal{Status: 503, Text: webNoOutlines}
	}
	if s.InGame(userID) {
		return WebPage{}, &WebRefusal{Status: 409, Text: webInGame}
	}
	name, why := CheckPageName(p.Name)
	if why != "" {
		return WebPage{}, &WebRefusal{Status: 400, Text: why, Field: "name"}
	}
	var refusal *WebRefusal
	var stored store.PerkPage
	got, err := s.Store.Update(userID, func(a *store.Account) {
		refusal = nil
		if s.InGame(userID) { // a login since the first check: change nothing
			refusal = &WebRefusal{Status: 409, Text: webInGame}
			return
		}
		before := s.openShaperPage(a, p.ID) // M45: a shaper's page is stored from its first save on
		defer func() {
			if refusal != nil {
				a.PerkPages = a.PerkPages[:before]
			}
		}()
		cur := a.Page(p.ID)
		if cur == nil {
			refusal = &WebRefusal{Status: 404, Text: fmt.Sprintf("You have no page %d.", p.ID), Field: "id"}
			return
		}
		if p.Version != cur.Version {
			refusal = &WebRefusal{Status: 409, Text: fmt.Sprintf(
				"This page was changed since you loaded it (it is at version %d now). Load your Loadouts again.", cur.Version),
				Field: "version"}
			return
		}
		next := store.PerkPage{ID: cur.ID, Name: name, Version: cur.Version + 1, Status: cur.Status,
			Shapes: store.ClonePages([]store.PerkPage{p})[0].Shapes}
		if probs := webPageProblems(next, *a, s.Content); len(probs) > 0 {
			refusal = &WebRefusal{Status: 400, Text: probs[0], Field: "shapes", Problems: probs}
			return
		}
		if why := checkPerkPage(next, *a, s.Content); why != "" { // the game's own check, which the above covers
			refusal = &WebRefusal{Status: 400, Text: "The page can't be stored: " + why + ".", Field: "shapes",
				Problems: []string{why}}
			return
		}
		*cur = next
		stored = next
	})
	if err != nil {
		s.Log.Logf("blaze", "   (account %d: the website's perk page %d: %v)", userID, p.ID, err)
		if err == store.ErrNoAccount {
			return WebPage{}, &WebRefusal{Status: 500, Text: webNoAccount}
		}
		return WebPage{}, &WebRefusal{Status: 500, Text: webStoreFail}
	}
	if refusal != nil {
		return WebPage{}, refusal
	}
	s.Log.Logf("blaze", "account %d: perk page %d %q stored from the website (version %d, %d shapes)", userID, stored.ID,
		stored.Name, stored.Version, len(stored.Shapes))
	return s.webPage(stored, got), nil
}

// boardProblems is what the board check finds in a page from the game (updatePerkPage): shapes off the board and
// overlaps, by webPageProblems' texts; nil without outlines. The game's save is stored anyway (only logged): the perk
// screen prevents both while dragging (_DragShapeToGridCollision), and it isn't proven that the client never sends one.
func boardProblems(p store.PerkPage, c *content.Content) []string {
	if !c.HasPerkOutlines() {
		return nil
	}
	var out []string
	for _, why := range webPageProblems(p, store.Account{}, c) {
		if strings.Contains(why, " overlaps ") || strings.Contains(why, "doesn't fit on the board") {
			out = append(out, why)
		}
	}
	return out
}
